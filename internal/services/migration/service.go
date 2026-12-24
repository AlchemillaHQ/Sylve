// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package migration

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alchemillahq/gzfs"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	libvirtServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/libvirt"
	migrationIface "github.com/alchemillahq/sylve/internal/interfaces/services/migration"
	"github.com/alchemillahq/sylve/internal/logger"
	networkAttachment "github.com/alchemillahq/sylve/internal/network/attachment"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/alchemillahq/sylve/internal/services/jail"
	"github.com/alchemillahq/sylve/internal/services/libvirt"
	"github.com/alchemillahq/sylve/pkg/utils"
	"gorm.io/gorm"
)

const (
	migrationSnapPrefix = "sylve-migrate"

	PhasePreflight         = "preflight"
	PhaseInitialReplicaton = "initial_replication"
	PhaseStopSource        = "stop_source"
	PhaseFinalSync         = "final_sync"
	PhaseOwnershipTransfer = "ownership_transfer"
	PhaseStartTarget       = "start_target"
	PhasePolicyAdjustment  = "policy_adjustment"
	PhaseCleanupSource     = "cleanup_source"
	PhaseFinalize          = "finalize"
)

var (
	ErrMigrationInProgress     = fmt.Errorf("migration_in_progress")
	ErrTargetNodeOffline       = fmt.Errorf("target_node_offline")
	ErrTargetNodeInMaintenance = fmt.Errorf("target_node_in_maintenance")
	ErrTargetAlreadyHasGuest   = fmt.Errorf("target_already_has_guest")
	ErrCancelNotAllowed        = fmt.Errorf("cancel_not_allowed_in_current_phase")
	ErrNotMigrationTask        = fmt.Errorf("not_a_migration_task")

	errMigrationCancelled = errors.New("migration_cancelled")
)

type migrationPayload struct {
	TargetNodeUUID     string            `json:"targetNodeUuid"`
	TargetPools        map[string]string `json:"targetPools,omitempty"`
	OperationToken     string            `json:"operationToken,omitempty"`
	OriginalRunning    *bool             `json:"originalRunning,omitempty"`
	Phase              string            `json:"phase"`
	PhaseMessage       string            `json:"phaseMessage"`
	Warnings           []string          `json:"warnings,omitempty"`
	SourceDatasetRoots []string          `json:"sourceDatasetRoots,omitempty"`
	Members            []uint            `json:"members,omitempty"`
	Stack              string            `json:"stack,omitempty"`
	Running            []uint            `json:"running,omitempty"`
	GuestName          string            `json:"guestName,omitempty"`
}

func (s *Service) guestName(ctx context.Context, task taskModels.GuestLifecycleTask) string {
	query := s.DB.WithContext(ctx).Limit(1)
	switch task.GuestType {
	case taskModels.GuestTypeVM:
		var vm vmModels.VM
		if query.Select("name").Where("rid = ?", task.GuestID).Find(&vm).Error == nil {
			return vm.Name
		}
	case taskModels.GuestTypeJail:
		var jail jailModels.Jail
		if query.Select("name").Where("ct_id = ?", task.GuestID).Find(&jail).Error == nil {
			return jail.Name
		}
	case taskModels.GuestTypeContainer:
		var record containerModels.Container
		if query.Where("oc_id = ?", task.GuestID).Find(&record).Error == nil {
			if record.Stack != "" {
				return cmp.Or(record.StackTitle, record.Stack)
			}
			return cmp.Or(record.Title, record.Name)
		}
	}
	return ""
}

type guestWorkloadGurad interface {
	AcquireGuestLock(guestType string, guestID uint, operation string) (bool, string)
	ReleaseGuestLock(guestType string, guestID uint)
	AcquireGuestMigrationInterlock(ctx context.Context, guestType string, guestID uint, targetNodeID string, taskID uint, token string) error
	WaitGuestMigrationInterlockAcquired(ctx context.Context, guestType string, guestID uint, targetNodeID string, token string) error
	PrepareGuestBackupJobRunnerRebind(ctx context.Context, guestType string, guestID uint, targetNodeID string, token string) error
	SealGuestMigrationInterlock(ctx context.Context, guestType string, guestID uint, token string) error
	WaitGuestMigrationInterlockApplied(ctx context.Context, guestType string, guestID uint, targetNodeID string, token string) error
	MoveGuestIdentityOwner(ctx context.Context, guestType string, guestID uint, targetNodeID string, token string) error
	AbortGuestMigrationInterlock(ctx context.Context, guestType string, guestID uint, token string) error
	CompleteGuestMigrationInterlock(ctx context.Context, guestType string, guestID uint, targetNodeID string, token string) error
	MigrateGuestOwnership(ctx context.Context, guestType string, guestID uint, newOwnerNodeID string, operationToken ...string) error
}

type Service struct {
	DB            *gorm.DB
	TelemetryDB   *gorm.DB
	Cluster       *cluster.Service
	Libvirt       *libvirt.Service
	Jail          *jail.Service
	Container     containerServiceInterfaces.MigrationService
	GZFS          *gzfs.Client
	WorkloadGuard guestWorkloadGurad

	activeMu     sync.Mutex
	active       map[uint]struct{}
	cutoverMu    sync.Mutex
	mutationGate interface {
		EnterMutation(context.Context) (context.Context, func(), error)
	}

	preCutoverSnapshotCleanup func(context.Context, taskModels.GuestLifecycleTask, migrationPayload) error
}

func (s *Service) SetMutationAdmission(gate interface {
	EnterMutation(context.Context) (context.Context, func(), error)
}) {
	s.mutationGate = gate
}

func (s *Service) enterMutation(ctx context.Context) (context.Context, func(), error) {
	if s == nil || s.mutationGate == nil {
		return ctx, func() {}, nil
	}
	return s.mutationGate.EnterMutation(ctx)
}

func NewService(
	db *gorm.DB,
	telemetryDB *gorm.DB,
	clusterSvc *cluster.Service,
	libvirtSvc *libvirt.Service,
	jailSvc *jail.Service,
	gzfsClient *gzfs.Client,
	workloadGuard guestWorkloadGurad,
) *Service {
	return &Service{
		DB:            db,
		TelemetryDB:   telemetryDB,
		Cluster:       clusterSvc,
		Libvirt:       libvirtSvc,
		Jail:          jailSvc,
		GZFS:          gzfsClient,
		WorkloadGuard: workloadGuard,
		active:        make(map[uint]struct{}),
	}
}

func (s *Service) writeTransferProgress(taskID uint, dataset string, phase string, totalBytes, sentBytes uint64) {
	if taskID == 0 || dataset == "" {
		return
	}

	pct := uint64(0)
	if totalBytes > 0 {
		pct = sentBytes * 100 / totalBytes
		if pct > 100 {
			pct = 100
		}
	}

	msg := fmt.Sprintf("%s: %s (%d%%)", phase, dataset, pct)
	s.updateTaskDB(taskID, map[string]any{"message": msg})
}

func (s *Service) getActiveTaskForGuest(guestType string, guestID uint) (*taskModels.GuestLifecycleTask, error) {
	var task taskModels.GuestLifecycleTask
	tx := s.DB.
		Where("guest_type = ? AND guest_id = ? AND status IN ?", guestType, guestID, []string{
			taskModels.LifecycleTaskStatusQueued,
			taskModels.LifecycleTaskStatusRunning,
		}).
		Order("created_at DESC").
		Order("id DESC").
		Limit(1).
		Find(&task)
	if tx.Error != nil {
		return nil, tx.Error
	}
	if tx.RowsAffected == 0 {
		return nil, nil
	}
	return &task, nil
}

func (s *Service) ValidateMigration(ctx context.Context, req migrationIface.MigrateRequest) (*migrationIface.ValidateResult, error) {
	result := &migrationIface.ValidateResult{Allowed: true}
	if !clusterModels.ValidMigrationGuestType(req.GuestType) {
		result.Allowed = false
		result.Reasons = append(result.Reasons, "unsupported_guest_type")
		return result, nil
	}

	detail := s.Cluster.Detail()
	if detail == nil || strings.TrimSpace(detail.NodeID) == "" {
		result.Allowed = false
		result.Reasons = append(result.Reasons, "local_node_id_unavailable")
		return result, nil
	}
	localNodeID := strings.TrimSpace(detail.NodeID)
	if err := s.Cluster.RequireGuestPlacement(
		ctx,
		req.GuestType,
		req.GuestID,
		localNodeID,
	); err != nil {
		result.Allowed = false
		result.Reasons = append(result.Reasons, fmt.Sprintf("guest_identity_source_placement_invalid: %v", err))
		return result, nil
	}

	req.TargetNodeUUID = strings.TrimSpace(req.TargetNodeUUID)
	if req.TargetNodeUUID == localNodeID {
		result.Allowed = false
		result.Reasons = append(result.Reasons, "target_is_source_node")
		return result, nil
	}

	var targetNode clusterModels.ClusterNode
	if err := s.DB.Where("node_uuid = ?", req.TargetNodeUUID).First(&targetNode).Error; err != nil {
		result.Allowed = false
		result.Reasons = append(result.Reasons, "target_node_not_found")
		return result, nil
	}

	if strings.ToLower(targetNode.Status) != "online" {
		result.Allowed = false
		result.Reasons = append(result.Reasons, "target_node_offline")
		return result, nil
	}

	if err := s.requireTargetNotInMaintenance(req.TargetNodeUUID); err != nil {
		result.Allowed = false
		result.Reasons = append(result.Reasons, err.Error())
		return result, nil
	}

	if err := s.requireReplicationDisabledForMigration(ctx, req.GuestType, req.GuestID); err != nil {
		result.Allowed = false
		result.Reasons = append(result.Reasons, err.Error())
		return result, nil
	}

	if err := s.requireTargetGuestRecordAbsent(ctx, targetNode, req.GuestID); err != nil {
		result.Allowed = false
		result.Reasons = append(result.Reasons, err.Error())
		return result, nil
	}

	active, err := s.getActiveTaskForGuest(req.GuestType, req.GuestID)
	if err != nil {
		result.Allowed = false
		result.Reasons = append(result.Reasons, fmt.Sprintf("active_task_lookup_failed: %v", err))
		return result, nil
	}
	if active != nil && active.Action == "migrate" {
		result.Allowed = false
		result.Reasons = append(result.Reasons, "migration_already_in_progress")
		return result, nil
	}
	if active != nil {
		result.Allowed = false
		result.Reasons = append(result.Reasons, fmt.Sprintf("guest_has_active_lifecycle_task: %s", active.Action))
		return result, nil
	}

	var runningReplicationCount int64
	if err := s.DB.Model(&clusterModels.ReplicationEvent{}).
		Where("guest_type = ? AND guest_id = ? AND status = ?", req.GuestType, req.GuestID, "running").
		Count(&runningReplicationCount).Error; err != nil {
		result.Allowed = false
		result.Reasons = append(result.Reasons, fmt.Sprintf("replication_event_lookup_failed: %v", err))
		return result, nil
	}
	if runningReplicationCount > 0 {
		result.Allowed = false
		result.Reasons = append(result.Reasons, "guest_has_running_replication_event")
		return result, nil
	}

	if s.hasRunningBackupEventForGuest(req.GuestType, req.GuestID) {
		result.Allowed = false
		result.Reasons = append(result.Reasons, "guest_has_running_backup_event")
		return result, nil
	}

	if err := s.Cluster.CheckGuestBackupTargetsForMigration(
		ctx, req.GuestType, req.GuestID, req.TargetNodeUUID,
	); err != nil {
		result.Allowed = false
		result.Reasons = append(result.Reasons, err.Error())
		return result, nil
	}

	req.TargetPools = normalizeTargetPools(req.TargetPools)
	var reasons []string
	switch req.GuestType {
	case taskModels.GuestTypeVM:
		reasons = s.validateVMPreflight(ctx, req.GuestID, targetNode)
	case taskModels.GuestTypeJail:
		reasons = s.validateJailPreflight(ctx, req.GuestID, targetNode)
	case taskModels.GuestTypeContainer:
		members, err := s.migrationGuestIDs(ctx, req.GuestType, req.GuestID)
		if err != nil {
			result.Allowed = false
			result.Reasons = append(result.Reasons, fmt.Sprintf("container_source_check_failed: %v", err))
			return result, nil
		}
		reasons = append(s.containerMemberReasons(ctx, members, req.GuestID, targetNode),
			s.validateContainerPreflight(ctx, req.GuestID, targetNode, req.TargetPools)...)
	}
	poolReasons, guestPools, nodePools := s.targetPoolPreflight(ctx, req.GuestType, req.GuestID, targetNode, req.TargetPools)
	result.GuestPools, result.TargetNodePools = guestPools, nodePools
	for _, reason := range append(reasons, poolReasons...) {
		if strings.HasPrefix(strings.ToLower(reason), "warning_") {
			result.Warnings = append(result.Warnings, reason)
		} else {
			result.Allowed = false
			result.Reasons = append(result.Reasons, reason)
		}
	}

	return result, nil
}

func (s *Service) validateVMPreflight(ctx context.Context, rid uint, targetNode clusterModels.ClusterNode) []string {
	var vm vmModels.VM
	if err := s.DB.
		Preload("Storages").
		Preload("Storages.Dataset").
		Preload("Networks").
		Preload("CPUPinning").
		Where("rid = ?", rid).First(&vm).Error; err != nil {
		return []string{fmt.Sprintf("vm_not_found: %v", err)}
	}

	reasons := s.vmConfigPreflightReasons(vm, targetNode)
	return append(reasons, s.vmTargetPreflightReasons(ctx, vm, targetNode)...)
}

func collectVMISOUUIDs(storages []vmModels.Storage) ([]string, map[string]string) {
	uuids := make([]string, 0)
	nameByUUID := make(map[string]string)
	seen := make(map[string]struct{})

	for _, st := range storages {
		if !st.Enable {
			continue
		}
		if st.Type != vmModels.VMStorageTypeDiskImage {
			continue
		}
		uuid := strings.TrimSpace(st.DownloadUUID)
		if uuid == "" {
			continue
		}
		if _, ok := seen[uuid]; ok {
			continue
		}
		seen[uuid] = struct{}{}
		uuids = append(uuids, uuid)

		name := strings.TrimSpace(st.Name)
		if name == "" {
			name = uuid
		}
		nameByUUID[uuid] = name
	}

	return uuids, nameByUUID
}

func (s *Service) vmConfigPreflightReasons(vm vmModels.VM, targetNode clusterModels.ClusterNode) []string {
	var reasons []string

	if len(vm.PCIDevices) > 0 {
		reasons = append(reasons, "warning_pci_passthrough_not_migrated")
	}
	if len(vm.CPUPinning) > 0 {
		reasons = append(reasons, "warning_cpu_pinning_reset")
	}

	if targetNode.Memory > 0 && vm.RAM > 0 {
		usage := targetNode.MemoryUsage
		if usage < 0 {
			usage = 0
		}
		if usage > 100 {
			usage = 100
		}
		freeBytes := targetNode.Memory - uint64(float64(targetNode.Memory)*usage/100.0)
		if freeBytes < uint64(vm.RAM) {
			reasons = append(reasons, fmt.Sprintf("warning_target_insufficient_memory: needs %d bytes, ~%d free", vm.RAM, freeBytes))
		}
	}

	return reasons
}

var (
	resolveMigrationVMNetworkAttachment = libvirt.ResolveEffectiveVMNetworkAttachment
	resolveMigrationVMNetworkIdentity   = libvirt.ResolveVMNetworkIdentity
)

type vmTargetProbe struct {
	BootRequirement *libvirtServiceInterfaces.VMBootRequirement `json:"bootRequirement,omitempty"`
	RID             uint                                        `json:"rid"`
	MediaUUIDs      []string                                    `json:"mediaUuids"`
	VNCPort         int                                         `json:"vncPort"`
	Switches        []networkAttachment.NamedContract           `json:"switches"`
	FsDatasets      []string                                    `json:"fsDatasets"`
}

type vmTargetResult struct {
	networkAttachment.TargetResult
	BootErrors             []string `json:"bootErrors"`
	MissingMedia           []string `json:"missingMedia"`
	VNCPortInUse           bool     `json:"vncPortInUse"`
	MissingFsDatasets      []string `json:"missingFsDatasets"`
	VirtualizationDisabled bool     `json:"virtualizationDisabled"`
}

type jailTargetProbe struct {
	Networks []networkAttachment.NamedContract `json:"networks"`
}

type jailTargetResult = networkAttachment.TargetResult

var resolveMigrationJailNetworkAttachment = func(
	db *gorm.DB,
	network *jailModels.Network,
) (networkAttachment.Contract, error) {
	contract, _, err := jail.ResolveEffectiveNetworkAttachment(db, network)
	return contract, err
}

func (s *Service) requireTargetNotInMaintenance(targetNodeUUID string) error {
	maintenance, err := clusterModels.NodeMaintenanceFor(s.DB, targetNodeUUID)
	if err != nil {
		return fmt.Errorf("target_maintenance_lookup_failed: %w", err)
	}
	if maintenance != nil {
		return ErrTargetNodeInMaintenance
	}
	return nil
}

func (s *Service) requireTargetGuestRecordAbsent(
	ctx context.Context,
	targetNode clusterModels.ClusterNode,
	guestID uint,
) error {
	entry, err := s.remoteTargetGuestRecord(ctx, targetNode, guestID)
	if err != nil {
		return fmt.Errorf("target_guest_record_check_failed: %w", err)
	}
	if entry == nil {
		return nil
	}

	guestType := strings.ToLower(strings.TrimSpace(entry.GuestType))
	if guestType == "" {
		guestType = "unknown"
	}
	return fmt.Errorf(
		"%w: guest_id=%d guest_type=%s",
		ErrTargetAlreadyHasGuest,
		guestID,
		guestType,
	)
}

// remoteTargetGuestRecord reads the target node's authenticated, DB-only
// identity inventory. VM RIDs and jail CTIDs deliberately share one numeric
// namespace, so either record type blocks migration of the requested ID.
func (s *Service) remoteTargetGuestRecord(
	ctx context.Context,
	targetNode clusterModels.ClusterNode,
	guestID uint,
) (*cluster.GuestIdentityInventoryEntry, error) {
	if s == nil || s.Cluster == nil {
		return nil, fmt.Errorf("cluster_service_unavailable")
	}
	targetNodeID := strings.TrimSpace(targetNode.NodeUUID)
	if targetNodeID == "" {
		return nil, fmt.Errorf("target_identity_inventory_node_unknown")
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	snapshot, err := cluster.CallNode[struct{}, cluster.GuestIdentityInventorySnapshot](
		ctx, s.Cluster, targetNodeID, "guest-identity-inventory", struct{}{},
	)
	if err != nil {
		return nil, fmt.Errorf("target_identity_inventory_request_failed: %w", err)
	}
	if strings.TrimSpace(snapshot.NodeID) != targetNodeID {
		return nil, fmt.Errorf(
			"target_identity_inventory_node_mismatch: expected=%s actual=%s",
			targetNodeID,
			strings.TrimSpace(snapshot.NodeID),
		)
	}
	canonical := cluster.BuildGuestIdentityInventoryReport(snapshot.Report.Entries)
	if !reflect.DeepEqual(snapshot.Report.Entries, canonical.Entries) {
		return nil, fmt.Errorf("target_identity_inventory_entries_not_canonical")
	}
	if snapshot.Report.Digest != canonical.Digest {
		return nil, fmt.Errorf("target_identity_inventory_digest_mismatch")
	}

	for i := range snapshot.Report.Entries {
		entry := &snapshot.Report.Entries[i]
		if strings.TrimSpace(entry.NodeID) != targetNodeID {
			return nil, fmt.Errorf(
				"target_identity_inventory_entry_node_mismatch: expected=%s actual=%s guest_id=%d",
				targetNodeID,
				strings.TrimSpace(entry.NodeID),
				entry.GuestID,
			)
		}
		if entry.GuestID == guestID {
			return entry, nil
		}
	}
	return nil, nil
}

func (s *Service) buildVMTargetProbe(vm vmModels.VM) (vmTargetProbe, map[string]string, error) {
	uuids, nameByUUID := collectVMISOUUIDs(vm.Storages)

	probe := vmTargetProbe{
		RID:             vm.RID,
		MediaUUIDs:      uuids,
		BootRequirement: libvirt.VMBootRequirement(vm),
	}
	if vm.VNCEnabled {
		probe.VNCPort = vm.VNCPort
	}

	seenSwitch := make(map[string]int)
	for _, net := range vm.Networks {
		identityOnly := !net.Enable
		var contract networkAttachment.Contract
		var resErr error
		if identityOnly {
			contract, resErr = resolveMigrationVMNetworkIdentity(s.DB, net.SwitchType, net.SwitchID)
		} else {
			contract, resErr = resolveMigrationVMNetworkAttachment(s.DB, net.SwitchType, net.SwitchID)
		}
		if resErr != nil {
			return probe, nameByUUID, fmt.Errorf(
				"failed_to_resolve_source_switch_for_preflight: switch=%s:%d: %w",
				net.SwitchType,
				net.SwitchID,
				resErr,
			)
		}
		key := contract.SwitchType + "|" + contract.SwitchName
		entry := networkAttachment.NamedContract{
			Name: contract.SwitchName, Attachment: contract, IdentityOnly: identityOnly,
		}
		if index, ok := seenSwitch[key]; ok {
			if !identityOnly && probe.Switches[index].IdentityOnly {
				probe.Switches[index] = entry
			}
			continue
		}
		seenSwitch[key] = len(probe.Switches)
		probe.Switches = append(probe.Switches, entry)
	}

	seenFs := make(map[string]struct{})
	for _, st := range vm.Storages {
		if !st.Enable || st.Type != vmModels.VMStorageTypeFilesystem {
			continue
		}
		ds := strings.TrimSpace(st.Dataset.Name)
		if ds == "" {
			continue
		}
		if _, ok := seenFs[ds]; ok {
			continue
		}
		seenFs[ds] = struct{}{}
		probe.FsDatasets = append(probe.FsDatasets, ds)
	}

	return probe, nameByUUID, nil
}

func (s *Service) vmTargetPreflightReasons(ctx context.Context, vm vmModels.VM, targetNode clusterModels.ClusterNode) []string {
	probe, nameByUUID, probeErr := s.buildVMTargetProbe(vm)
	if probeErr != nil {
		return []string{probeErr.Error()}
	}
	result, err := s.remoteCheckVMTarget(ctx, targetNode, probe)
	if err != nil {
		return []string{fmt.Sprintf("target_check_failed: %v", err)}
	}
	if result.VirtualizationDisabled {
		return []string{"target_virtualization_disabled"}
	}
	if probe.BootRequirement != nil && len(result.BootErrors) > 0 {
		return result.BootErrors
	}

	var reasons []string
	for _, uuid := range result.MissingMedia {
		name := strings.TrimSpace(nameByUUID[uuid])
		if name == "" {
			name = uuid
		}
		reasons = append(reasons, fmt.Sprintf("warning_target_missing_iso: %s", name))
	}
	for _, sw := range result.MissingSwitches {
		reasons = append(reasons, fmt.Sprintf("target_missing_switch: %s", sw))
	}
	for _, sw := range result.IncompatibleSwitches {
		reasons = append(reasons, fmt.Sprintf("target_incompatible_switch: %s", sw))
	}
	for _, ds := range result.MissingFsDatasets {
		reasons = append(reasons, fmt.Sprintf("warning_9p_share_not_migrated: %s", ds))
	}
	if result.VNCPortInUse {
		reasons = append(reasons, fmt.Sprintf("warning_target_vnc_port_in_use: %d", probe.VNCPort))
	}

	return reasons
}

func (s *Service) remoteCheckVMTarget(ctx context.Context, targetNode clusterModels.ClusterNode, probe vmTargetProbe) (vmTargetResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return cluster.CallNode[vmTargetProbe, vmTargetResult](ctx, s.Cluster, targetNode.NodeUUID, "migration-check-vm-target", probe)
}

func (s *Service) buildJailTargetProbe(jailID uint) (jailTargetProbe, []string, error) {
	var probe jailTargetProbe
	var networks []jailModels.Network
	if err := s.DB.Session(&gorm.Session{SkipHooks: true}).
		Where("jid = ?", jailID).
		Order("id ASC").
		Find(&networks).Error; err != nil {
		return probe, nil, fmt.Errorf("jail_network_lookup_failed: %w", err)
	}

	networks, hostInterfaces := jail.SplitHostInterfaceNetworks(networks)
	for index := range networks {
		network := &networks[index]
		contract, err := resolveMigrationJailNetworkAttachment(s.DB, network)
		if err != nil {
			return probe, nil, fmt.Errorf("network_%d_source_switch_incompatible: %w", index+1, err)
		}
		probe.Networks = append(probe.Networks, networkAttachment.NamedContract{
			Name:       strings.TrimSpace(network.Name),
			Attachment: contract,
		})
	}

	return probe, hostInterfaces, nil
}

func (s *Service) remoteCheckJailTarget(
	ctx context.Context,
	targetNode clusterModels.ClusterNode,
	probe jailTargetProbe,
) (jailTargetResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return cluster.CallNode[jailTargetProbe, jailTargetResult](ctx, s.Cluster, targetNode.NodeUUID, "migration-check-jail-target", probe)
}

func (s *Service) validateJailPreflight(ctx context.Context, ctID uint, targetNode clusterModels.ClusterNode) []string {
	var reasons []string
	var sourceJail jailModels.Jail
	if err := s.DB.Select("id", "resource_limits", "cores").Where("ct_id = ?", ctID).First(&sourceJail).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return []string{"jail_not_found"}
		}
		return []string{fmt.Sprintf("jail_lookup_failed: %v", err)}
	}
	resourceLimits := sourceJail.ResourceLimits == nil || *sourceJail.ResourceLimits
	if resourceLimits && sourceJail.Cores > 0 && targetNode.CPU > 0 && sourceJail.Cores > targetNode.CPU {
		return []string{fmt.Sprintf(
			"target_cpu_capacity_insufficient: requested=%d available=%d",
			sourceJail.Cores,
			targetNode.CPU,
		)}
	}

	probe, hostInterfaces, probeErr := s.buildJailTargetProbe(sourceJail.ID)
	if probeErr != nil {
		return append(reasons, probeErr.Error())
	}
	for _, name := range hostInterfaces {
		reasons = append(reasons, fmt.Sprintf("warning_host_interface_not_migrated: %s", name))
	}
	if len(probe.Networks) > 0 {
		result, checkErr := s.remoteCheckJailTarget(ctx, targetNode, probe)
		if checkErr != nil {
			reasons = append(reasons, fmt.Sprintf("target_check_failed: %v", checkErr))
		} else {
			for _, sw := range result.MissingSwitches {
				reasons = append(reasons, fmt.Sprintf("target_missing_switch: %s", sw))
			}
			for _, sw := range result.IncompatibleSwitches {
				reasons = append(reasons, fmt.Sprintf("target_incompatible_switch: %s", sw))
			}
		}
	}

	return reasons
}

func hardMigrationPreflightReasons(reasons []string) []string {
	hard := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(reason)), "warning_") {
			continue
		}
		hard = append(hard, reason)
	}
	return hard
}

// phaseFinalCutoverRevalidation repeats target capability checks after the
// potentially long initial transfer and proves that every expected staged root
// exists on both sides. Only after this succeeds may the durable guard seal and
// the source be stopped.
func (s *Service) phaseFinalCutoverRevalidation(
	ctx context.Context,
	mp *migrationPayload,
	task taskModels.GuestLifecycleTask,
	roots []string,
) error {
	if ctx == nil || mp == nil || len(roots) == 0 || s.Cluster == nil || s.GZFS == nil || s.GZFS.ZFS == nil {
		return fmt.Errorf("migration_cutover_revalidation_unavailable")
	}

	var targetNode clusterModels.ClusterNode
	if err := s.DB.Where("node_uuid = ?", mp.TargetNodeUUID).First(&targetNode).Error; err != nil {
		return fmt.Errorf("target_node_not_found: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(targetNode.Status), "online") {
		return ErrTargetNodeOffline
	}
	if err := s.requireTargetNotInMaintenance(mp.TargetNodeUUID); err != nil {
		return err
	}
	if err := s.Cluster.CheckGuestBackupTargetsForMigration(
		ctx, task.GuestType, task.GuestID, mp.TargetNodeUUID,
	); err != nil {
		return err
	}
	if err := s.requireTargetGuestRecordAbsent(ctx, targetNode, task.GuestID); err != nil {
		return fmt.Errorf("migration_cutover_target_revalidation_failed: %w", err)
	}

	var reasons []string
	switch task.GuestType {
	case taskModels.GuestTypeVM:
		var vm vmModels.VM
		if err := s.DB.Preload("Storages").Preload("Storages.Dataset").
			Preload("Networks").Preload("CPUPinning").
			Where("rid = ?", task.GuestID).First(&vm).Error; err != nil {
			return fmt.Errorf("vm_not_found_for_cutover_revalidation: %w", err)
		}
		reasons = append(reasons, s.vmConfigPreflightReasons(vm, targetNode)...)
		reasons = append(reasons, s.vmTargetPreflightReasons(ctx, vm, targetNode)...)
	case taskModels.GuestTypeJail:
		reasons = append(reasons, s.validateJailPreflight(ctx, task.GuestID, targetNode)...)
	case taskModels.GuestTypeContainer:
		reasons = append(reasons, s.containerMemberReasons(ctx, mp.Members, task.GuestID, targetNode)...)
		reasons = append(reasons, s.validateContainerPreflight(ctx, task.GuestID, targetNode, mp.TargetPools)...)
	default:
		return fmt.Errorf("unsupported_guest_type: %s", task.GuestType)
	}
	poolReasons, _, _ := s.targetPoolPreflight(ctx, task.GuestType, task.GuestID, targetNode, mp.TargetPools)
	reasons = append(reasons, poolReasons...)
	if hard := hardMigrationPreflightReasons(reasons); len(hard) != 0 {
		return fmt.Errorf("migration_cutover_target_revalidation_failed: %s", strings.Join(hard, "; "))
	}

	for _, root := range TargetDatasetRoots(roots, mp.TargetPools) {
		if !migrationRootAllowed(task, mp, root.Source) {
			return fmt.Errorf("migration_cutover_dataset_root_invalid: %s", root.Source)
		}
		if _, err := s.GZFS.ZFS.Get(ctx, root.Source, false); err != nil {
			return fmt.Errorf("migration_cutover_source_dataset_unavailable_%s: %w", root.Source, err)
		}
		info, err := s.targetDataset(ctx, targetNode.NodeUUID, migrationTargetRequest(task, "", root.Receive))
		if err != nil {
			return fmt.Errorf("migration_cutover_target_dataset_check_failed_%s: %w", root.Receive, err)
		}
		if !info.Exists {
			return fmt.Errorf("migration_cutover_target_dataset_missing: %s", root.Receive)
		}
	}

	return nil
}

func (s *Service) ExecuteMigration(ctx context.Context, taskID uint) (retErr error) {
	if ctx == nil {
		ctx = context.Background()
	}
	admittedCtx, release, err := s.enterMutation(ctx)
	if err != nil {
		return err
	}
	defer release()
	ctx = admittedCtx
	if !s.beginMigrationExecution(taskID) {
		return &migrationRecoveryPendingError{cause: ErrMigrationInProgress}
	}
	defer s.endMigrationExecution(taskID)

	task := taskModels.GuestLifecycleTask{}
	if err := s.DB.First(&task, taskID).Error; err != nil {
		return err
	}
	// A late lifecycle delivery must not reopen or overwrite a task that was
	// already closed by receipt-based finalize recovery.
	if task.Status == taskModels.LifecycleTaskStatusSuccess {
		return nil
	}
	if task.GuestType == taskModels.GuestTypeJail && s.Jail != nil {
		releasePackage, err := s.Jail.ReserveSystemOperation(ctx, task.GuestID)
		if err != nil {
			return err
		}
		defer releasePackage()
	}

	var mp migrationPayload
	if strings.TrimSpace(task.Payload) != "" {
		if err := json.Unmarshal([]byte(task.Payload), &mp); err != nil {
			s.updateTaskFailed(taskID, fmt.Sprintf("invalid_payload: %v", err))
			return err
		}
	}
	mp.TargetPools = normalizeTargetPools(mp.TargetPools)
	// A finalize checkpoint with no remaining cutover operation is historical
	// completion recovery, not a new migration attempt. Reconcile it before the
	// current-policy gate: once Complete removed the durable guard, a user may
	// legitimately re-enable replication before this task result is persisted.
	if handled, err := s.reconcileOperationAbsentFinalizeTask(ctx, task, mp); handled {
		if err != nil {
			s.updateTaskRecoveryPending(taskID, err.Error())
			return &migrationRecoveryPendingError{cause: err}
		}
		return nil
	}
	// Protection is authoritative even when the task payload or cluster
	// identity is damaged. New or still-guarded migrations fail closed for a
	// protected guest.
	if err := s.requireReplicationDisabledForMigration(ctx, task.GuestType, task.GuestID); err != nil {
		s.updateTaskFailed(taskID, err.Error())
		return err
	}
	sourceNodeID := ""
	if s.Cluster != nil {
		sourceNodeID = strings.TrimSpace(s.Cluster.LocalNodeID())
	}
	if sourceNodeID == "" {
		err := fmt.Errorf("local_node_id_unavailable")
		s.updateTaskFailed(taskID, err.Error())
		return err
	}
	operationToken, err := bindMigrationOperationToken(&mp, sourceNodeID, taskID)
	if err != nil {
		s.updateTaskFailed(taskID, err.Error())
		return err
	}
	operation, err := s.exactMigrationOperationForTask(task, mp.TargetNodeUUID, operationToken)
	if err != nil {
		s.updateTaskFailed(taskID, err.Error())
		return err
	}
	interlockSealed := operation != nil && operation.State == clusterModels.ReplicationGuestOperationCutover
	if operation != nil && strings.TrimSpace(mp.TargetNodeUUID) == "" {
		mp.TargetNodeUUID = strings.TrimSpace(operation.TargetNodeID)
	}
	defer func() {
		if !interlockSealed || retErr == nil {
			return
		}
		s.updateTaskRecoveryPending(taskID, retErr.Error())
		retErr = &migrationRecoveryPendingError{cause: retErr}
	}()

	if task.Status == taskModels.LifecycleTaskStatusSuccess && !interlockSealed {
		return nil
	}
	if task.Status == taskModels.LifecycleTaskStatusFailed && !interlockSealed {
		return nil
	}
	if operation != nil && operation.State != clusterModels.ReplicationGuestOperationPreCutover &&
		operation.State != clusterModels.ReplicationGuestOperationCutover {
		return fmt.Errorf("invalid_migration_operation_state: %s", operation.State)
	}
	if strings.TrimSpace(mp.TargetNodeUUID) == "" {
		err := fmt.Errorf("migration_target_node_required")
		s.updateTaskFailed(taskID, err.Error())
		return err
	}

	if s.WorkloadGuard == nil {
		err := fmt.Errorf("migration_workload_guard_unavailable")
		s.updateTaskFailed(taskID, err.Error())
		return err
	}
	if acquired, existing := s.WorkloadGuard.AcquireGuestLock(
		task.GuestType, task.GuestID, fmt.Sprintf("migration:%d", taskID),
	); !acquired {
		reason := fmt.Sprintf("guest_locked_by: %s", existing)
		s.updateTaskFailed(taskID, reason)
		return fmt.Errorf("%s", reason)
	}
	defer s.WorkloadGuard.ReleaseGuestLock(task.GuestType, task.GuestID)

	if interlockSealed {
		s.updateTaskDB(taskID, map[string]any{
			"status":      taskModels.LifecycleTaskStatusRunning,
			"finished_at": nil,
			"message":     "migration_recovery_resuming",
		})
		if err := s.WorkloadGuard.WaitGuestMigrationInterlockApplied(
			ctx, task.GuestType, task.GuestID, mp.TargetNodeUUID, operationToken,
		); err != nil {
			return fmt.Errorf("migration_interlock_recovery_barrier_failed: %w", err)
		}
		if len(mp.SourceDatasetRoots) == 0 {
			return fmt.Errorf("migration_recovery_source_dataset_roots_missing")
		}
		releaseMembers, err := s.lockMembers(task, &mp)
		if err != nil {
			return err
		}
		defer releaseMembers()
		if task.GuestType == taskModels.GuestTypeContainer && mp.Phase != PhaseFinalize {
			if err := s.sealMembers(ctx, task, &mp, operationToken); err != nil {
				return err
			}
		}
		return s.executeSealedMigration(ctx, task, &mp, operationToken)
	}

	now := time.Now().UTC()
	s.updateTaskDB(taskID, map[string]any{
		"status":     taskModels.LifecycleTaskStatusRunning,
		"started_at": now,
		"message":    "migration_starting",
	})

	mp.Phase = PhasePreflight
	mp.PhaseMessage = "validating_migration_prerequisites"
	s.updateTaskPhase(taskID, mp)

	// Marks a cancelled task finished. It's registered before the pre-cutover
	// cleanup below, so it runs after that has released the interlock.
	defer func() {
		if errors.Is(retErr, errMigrationCancelled) {
			retErr = s.finishCancelledMigration(taskID, mp)
		}
	}()

	if err := s.checkCancelled(taskID); err != nil {
		return s.handleCancel(taskID, mp)
	}

	if err := s.phasePreflight(ctx, &mp, task); err != nil {
		s.updateTaskFailed(taskID, err.Error())
		return err
	}
	releaseMembers, err := s.lockMembers(task, &mp)
	if err != nil {
		s.updateTaskFailed(taskID, err.Error())
		return err
	}
	defer releaseMembers()
	if err := s.persistTaskPhase(taskID, mp); err != nil {
		s.updateTaskFailed(taskID, err.Error())
		return fmt.Errorf("migration_preflight_checkpoint_failed: %w", err)
	}

	if err := s.checkCancelled(taskID); err != nil {
		return s.handleCancel(taskID, mp)
	}
	guards := migrationGuards(task, &mp, operationToken)
	var acquired []migrationGuard
	defer func() {
		if interlockSealed || len(acquired) == 0 {
			return
		}
		abortCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if mp.Phase == PhaseInitialReplicaton && len(mp.SourceDatasetRoots) > 0 {
			if err := s.runPreCutoverSnapshotCleanup(abortCtx, task, mp); err != nil {
				logger.L.Error().Err(err).
					Str("guest_type", task.GuestType).
					Uint("guest_id", task.GuestID).
					Uint("task_id", taskID).
					Msg("migration_pre_cutover_snapshot_cleanup_failed")
				return
			}
		}
		for _, guard := range acquired {
			if err := s.abortPreCutoverInterlockConvergently(
				abortCtx, task.GuestType, guard.id, guard.token,
			); err != nil {
				logger.L.Error().Err(err).
					Str("guest_type", task.GuestType).
					Uint("guest_id", guard.id).
					Uint("task_id", taskID).
					Msg("migration_pre_cutover_interlock_abort_failed")
			}
		}
	}()
	for _, guard := range guards {
		if err := s.WorkloadGuard.AcquireGuestMigrationInterlock(
			ctx, task.GuestType, guard.id, mp.TargetNodeUUID, taskID, guard.token,
		); err != nil {
			s.updateTaskFailed(taskID, err.Error())
			return fmt.Errorf("migration_interlock_acquire_failed: %w", err)
		}
		acquired = append(acquired, guard)
	}
	for _, guard := range guards {
		if err := s.WorkloadGuard.WaitGuestMigrationInterlockAcquired(
			ctx, task.GuestType, guard.id, mp.TargetNodeUUID, guard.token,
		); err != nil {
			s.updateTaskFailed(taskID, err.Error())
			return fmt.Errorf("migration_interlock_acquire_barrier_failed: %w", err)
		}
	}
	if err := s.checkCancelled(taskID); err != nil {
		return s.handleCancel(taskID, mp)
	}
	for _, guard := range guards {
		if err := s.WorkloadGuard.PrepareGuestBackupJobRunnerRebind(
			ctx, task.GuestType, guard.id, mp.TargetNodeUUID, guard.token,
		); err != nil {
			s.updateTaskFailed(taskID, err.Error())
			return fmt.Errorf("migration_backup_job_rebind_plan_failed: %w", err)
		}
	}

	roots, err := s.resolveGuestDatasets(ctx, task.GuestType, task.GuestID)
	if err != nil {
		s.updateTaskFailed(taskID, err.Error())
		return fmt.Errorf("migration_initial_dataset_resolution_failed: %w", err)
	}
	roots = filterParentDatasets(normalizedMigrationDatasetRootManifest(roots))
	if len(roots) == 0 {
		err := fmt.Errorf("migration_initial_source_dataset_roots_missing")
		s.updateTaskFailed(taskID, err.Error())
		return err
	}
	for _, root := range roots {
		if !migrationRootAllowed(task, &mp, root) {
			err := fmt.Errorf("migration_initial_dataset_root_invalid: %s", root)
			s.updateTaskFailed(taskID, err.Error())
			return err
		}
	}
	mp.SourceDatasetRoots = append([]string(nil), roots...)
	mp.Phase = PhaseInitialReplicaton
	mp.PhaseMessage = "replicating_datasets_to_target"
	if err := s.persistTaskPhase(taskID, mp); err != nil {
		s.updateTaskFailed(taskID, err.Error())
		return fmt.Errorf("migration_initial_replication_checkpoint_failed: %w", err)
	}

	if err := s.phaseInitialReplication(ctx, &mp, task); err != nil {
		if isExplicitMigrationCancellation(err) {
			return s.handleCancel(taskID, mp)
		}
		s.updateTaskFailed(taskID, err.Error())
		return err
	}

	currentRoots, err := s.resolveGuestDatasets(ctx, task.GuestType, task.GuestID)
	if err != nil {
		s.updateTaskFailed(taskID, err.Error())
		return fmt.Errorf("migration_cutover_dataset_resolution_failed: %w", err)
	}
	currentRoots = filterParentDatasets(normalizedMigrationDatasetRootManifest(currentRoots))
	if len(currentRoots) == 0 {
		err := fmt.Errorf("migration_cutover_source_dataset_roots_missing")
		s.updateTaskFailed(taskID, err.Error())
		return err
	}
	if !sameMigrationDatasetRootManifest(roots, currentRoots) {
		err := fmt.Errorf("migration_cutover_source_dataset_roots_changed")
		s.updateTaskFailed(taskID, err.Error())
		return err
	}
	mp.PhaseMessage = "revalidating_target_before_cutover"
	if err := s.persistTaskPhase(taskID, mp); err != nil {
		s.updateTaskFailed(taskID, err.Error())
		return fmt.Errorf("migration_cutover_checkpoint_persist_failed: %w", err)
	}
	if err := s.phaseFinalCutoverRevalidation(ctx, &mp, task, currentRoots); err != nil {
		s.updateTaskFailed(taskID, err.Error())
		return err
	}

	s.cutoverMu.Lock()
	if err := s.checkCancelled(taskID); err != nil {
		s.cutoverMu.Unlock()
		return s.handleCancel(taskID, mp)
	}
	if err := s.WorkloadGuard.SealGuestMigrationInterlock(
		ctx, task.GuestType, task.GuestID, operationToken,
	); err != nil {
		s.cutoverMu.Unlock()
		s.updateTaskFailed(taskID, err.Error())
		return fmt.Errorf("migration_interlock_seal_failed: %w", err)
	}
	interlockSealed = true
	if err := s.sealMembers(ctx, task, &mp, operationToken); err != nil {
		s.cutoverMu.Unlock()
		s.updateTaskFailed(taskID, err.Error())
		return err
	}
	mp.Phase = PhaseStopSource
	mp.PhaseMessage = "stopping_guest_on_source"
	if err := s.persistTaskPhase(taskID, mp); err != nil {
		s.cutoverMu.Unlock()
		return fmt.Errorf("migration_stop_source_checkpoint_failed: %w", err)
	}
	s.cutoverMu.Unlock()

	return s.executeSealedMigration(ctx, task, &mp, operationToken)
}

func bindMigrationOperationToken(mp *migrationPayload, localNodeID string, taskID uint) (string, error) {
	localNodeID = strings.TrimSpace(localNodeID)
	if mp == nil || localNodeID == "" || taskID == 0 {
		return "", fmt.Errorf("migration_operation_token_binding_invalid")
	}
	expected := fmt.Sprintf("migration:%s:%d", localNodeID, taskID)
	if strings.TrimSpace(mp.OperationToken) != "" && mp.OperationToken != expected {
		return "", fmt.Errorf("migration_operation_token_mismatch")
	}
	mp.OperationToken = expected
	return expected, nil
}

func (s *Service) executeSealedMigration(
	ctx context.Context,
	task taskModels.GuestLifecycleTask,
	mp *migrationPayload,
	operationToken string,
) error {
	if mp == nil || len(mp.SourceDatasetRoots) == 0 {
		return fmt.Errorf("migration_source_dataset_roots_missing")
	}
	if strings.TrimSpace(operationToken) == "" || mp.OperationToken != operationToken {
		return fmt.Errorf("migration_operation_token_mismatch")
	}

	if migrationPhaseAtOrBefore(mp.Phase, PhaseStopSource) {
		mp.Phase = PhaseStopSource
		mp.PhaseMessage = "stopping_guest_on_source"
		if err := s.persistTaskPhase(task.ID, *mp); err != nil {
			return fmt.Errorf("migration_stop_source_checkpoint_failed: %w", err)
		}
		if err := s.phaseStopSource(ctx, mp, task); err != nil {
			s.updateTaskFailed(task.ID, err.Error())
			return err
		}
	}

	if migrationPhaseAtOrBefore(mp.Phase, PhaseFinalSync) {
		mp.Phase = PhaseFinalSync
		mp.PhaseMessage = "performing_final_incremental_sync"
		if err := s.persistTaskPhase(task.ID, *mp); err != nil {
			return fmt.Errorf("migration_final_sync_checkpoint_failed: %w", err)
		}
		if err := s.phaseFinalSync(ctx, mp, task); err != nil {
			s.updateTaskFailed(task.ID, err.Error())
			return err
		}
	}

	if mp.Phase == PhaseStartTarget || migrationPhaseAtOrBefore(mp.Phase, PhaseOwnershipTransfer) {
		mp.Phase = PhaseOwnershipTransfer
		mp.PhaseMessage = "transferring_guest_identity"
		if err := s.persistTaskPhase(task.ID, *mp); err != nil {
			return fmt.Errorf("migration_ownership_transfer_checkpoint_failed: %w", err)
		}
		if err := s.phaseOwnershipTransfer(ctx, mp, task, operationToken); err != nil {
			s.updateTaskFailed(task.ID, err.Error())
			return fmt.Errorf("migration_ownership_transfer_failed: %w", err)
		}
	}

	if migrationPhaseAtOrBefore(mp.Phase, PhaseStartTarget) {
		mp.Phase = PhaseStartTarget
		mp.PhaseMessage = "importing_stopped_guest_on_target"
		if mp.OriginalRunning != nil && *mp.OriginalRunning {
			mp.PhaseMessage = "starting_guest_on_target"
		}
		if err := s.persistTaskPhase(task.ID, *mp); err != nil {
			return fmt.Errorf("migration_start_target_checkpoint_failed: %w", err)
		}
		if err := s.phaseStartTarget(ctx, mp, task, operationToken); err != nil {
			s.updateTaskFailed(task.ID, err.Error())
			return err
		}
	}

	if migrationPhaseAtOrBefore(mp.Phase, PhasePolicyAdjustment) {
		mp.Phase = PhasePolicyAdjustment
		mp.PhaseMessage = "adjusting_cluster_policies"
		if err := s.persistTaskPhase(task.ID, *mp); err != nil {
			return fmt.Errorf("migration_policy_adjustment_checkpoint_failed: %w", err)
		}
		if err := s.phasePolicyAdjustment(ctx, mp, task, operationToken); err != nil {
			s.updateTaskFailed(task.ID, err.Error())
			return fmt.Errorf("migration_policy_adjustment_failed: %w", err)
		}
	}

	if migrationPhaseAtOrBefore(mp.Phase, PhaseCleanupSource) {
		mp.Phase = PhaseCleanupSource
		mp.PhaseMessage = "cleaning_up_source_guest"
		if err := s.persistTaskPhase(task.ID, *mp); err != nil {
			return fmt.Errorf("migration_source_cleanup_checkpoint_failed: %w", err)
		}
		if err := s.phaseCleanupSource(ctx, mp, task); err != nil {
			s.updateTaskFailed(task.ID, err.Error())
			return fmt.Errorf("migration_source_cleanup_failed: %w", err)
		}
		verify := func() error {
			return s.verifyMigrationSourceCleanup(ctx, task.GuestType, task.GuestID, mp.SourceDatasetRoots)
		}
		if task.GuestType == taskModels.GuestTypeContainer {
			verify = func() error { return s.verifyContainerSourceCleanup(ctx, task, mp) }
		}
		if err := verify(); err != nil {
			s.updateTaskFailed(task.ID, err.Error())
			return fmt.Errorf("migration_source_cleanup_unverified: %w", err)
		}
	}

	mp.Phase = PhaseFinalize
	mp.PhaseMessage = "finalizing_migration"
	if err := s.persistTaskPhase(task.ID, *mp); err != nil {
		return fmt.Errorf("migration_finalize_checkpoint_failed: %w", err)
	}
	guards := migrationGuards(task, mp, operationToken)
	slices.Reverse(guards)
	for _, guard := range guards {
		if err := s.WorkloadGuard.CompleteGuestMigrationInterlock(
			ctx, task.GuestType, guard.id, mp.TargetNodeUUID, guard.token,
		); err != nil {
			s.updateTaskFailed(task.ID, err.Error())
			return fmt.Errorf("migration_interlock_complete_failed: %w", err)
		}
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		err := s.waitForExactMigrationOperationAbsent(releaseCtx, task.GuestType, guard.id, guard.token)
		cancel()
		if err != nil {
			return fmt.Errorf("migration_interlock_complete_unconfirmed: %w", err)
		}
	}

	finishedAt := time.Now().UTC()
	s.updateTaskDB(task.ID, map[string]any{
		"status":      taskModels.LifecycleTaskStatusSuccess,
		"finished_at": finishedAt,
		"message":     "migration_completed",
		"error":       "",
	})
	return nil
}

func migrationPhaseAtOrBefore(current, target string) bool {
	order := map[string]int{
		PhaseStopSource:        0,
		PhaseFinalSync:         1,
		PhaseOwnershipTransfer: 2,
		PhaseStartTarget:       3,
		PhasePolicyAdjustment:  4,
		PhaseCleanupSource:     5,
		PhaseFinalize:          6,
	}
	currentRank, ok := order[current]
	if !ok {
		currentRank = 0
	}
	targetRank, ok := order[target]
	return ok && currentRank <= targetRank
}

func (s *Service) CancelMigration(ctx context.Context, taskID uint) error {
	s.cutoverMu.Lock()
	defer s.cutoverMu.Unlock()

	var task taskModels.GuestLifecycleTask
	if err := s.DB.First(&task, taskID).Error; err != nil {
		return err
	}

	if task.Action != "migrate" {
		return ErrNotMigrationTask
	}
	if task.Status == taskModels.LifecycleTaskStatusSuccess || task.Status == taskModels.LifecycleTaskStatusFailed {
		return ErrCancelNotAllowed
	}

	var mp migrationPayload
	if strings.TrimSpace(task.Payload) != "" {
		if err := json.Unmarshal([]byte(task.Payload), &mp); err != nil {
			return err
		}
	}

	var operation clusterModels.ReplicationGuestOperation
	operationResult := s.DB.WithContext(ctx).
		Where("guest_type = ? AND guest_id = ?", task.GuestType, task.GuestID).
		Limit(1).
		Find(&operation)
	if operationResult.Error != nil {
		return fmt.Errorf("migration_cancellation_guard_lookup_failed: %w", operationResult.Error)
	}
	if operationResult.RowsAffected == 1 {
		expectedToken := fmt.Sprintf("migration:%s:%d", strings.TrimSpace(operation.OwnerNodeID), task.ID)
		if operation.Operation != clusterModels.ReplicationGuestOperationMigration ||
			operation.TaskID != task.ID || strings.TrimSpace(operation.OwnerNodeID) == "" ||
			strings.TrimSpace(operation.Token) != expectedToken ||
			strings.TrimSpace(operation.TargetNodeID) != strings.TrimSpace(mp.TargetNodeUUID) {
			return fmt.Errorf("migration_cancellation_guard_mismatch")
		}
		if operation.State == clusterModels.ReplicationGuestOperationCutover {
			return ErrCancelNotAllowed
		}
		if operation.State != clusterModels.ReplicationGuestOperationPreCutover {
			return fmt.Errorf("migration_cancellation_guard_state_invalid: %s", operation.State)
		}
	}

	switch mp.Phase {
	case "", PhasePreflight, PhaseInitialReplicaton:
		now := time.Now().UTC()
		result := s.DB.WithContext(ctx).Model(&taskModels.GuestLifecycleTask{}).
			Where("id = ? AND status IN ?", taskID, []string{
				taskModels.LifecycleTaskStatusQueued,
				taskModels.LifecycleTaskStatusRunning,
			}).Updates(map[string]any{
			"override_requested": true,
			"updated_at":         now,
			"message":            "cancellation_requested",
		})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrCancelNotAllowed
		}
		return nil
	default:
		return ErrCancelNotAllowed
	}
}

func (s *Service) checkCancelled(taskID uint) error {
	var task taskModels.GuestLifecycleTask
	if err := s.DB.First(&task, taskID).Error; err != nil {
		return err
	}
	if !task.OverrideRequested {
		return nil
	}
	var mp migrationPayload
	if strings.TrimSpace(task.Payload) != "" {
		if err := json.Unmarshal([]byte(task.Payload), &mp); err != nil {
			return err
		}
	}
	switch mp.Phase {
	case "", PhasePreflight, PhaseInitialReplicaton:
		return fmt.Errorf("migration_cancelled")
	default:
		return nil
	}
}

// handleCancel stops a migration the user cancelled. The task stays running
// until ExecuteMigration's deferred pre-cutover cleanup has released the
// migration interlock; finishCancelledMigration then marks it cancelled, so a
// retry can't start while this operation still holds the guest.
func (s *Service) handleCancel(taskID uint, mp migrationPayload) error {
	mp.PhaseMessage = "cancellation_requested"
	s.updateTaskPhase(taskID, mp)
	return errMigrationCancelled
}

func (s *Service) finishCancelledMigration(taskID uint, mp migrationPayload) error {
	mp.PhaseMessage = "migration_cancelled"
	s.updateTaskPhase(taskID, mp)

	finishedAt := time.Now().UTC()
	if err := s.DB.Model(&taskModels.GuestLifecycleTask{}).Where("id = ?", taskID).Updates(map[string]any{
		"status":      taskModels.LifecycleTaskStatusFailed,
		"finished_at": finishedAt,
		"message":     "migration_cancelled",
		"error":       "cancelled_by_user",
	}).Error; err != nil {
		return err
	}
	return &migrationTaskResultPersistedError{cause: errMigrationCancelled}
}

func (s *Service) updateTaskPhase(taskID uint, mp migrationPayload) {
	if err := s.persistTaskPhase(taskID, mp); err != nil {
		logger.L.Warn().Err(err).Uint("task_id", taskID).Msg("migration_task_phase_update_failed")
	}
}

func (s *Service) persistTaskPhase(taskID uint, mp migrationPayload) error {
	if len(mp.SourceDatasetRoots) != 0 &&
		(strings.TrimSpace(mp.OperationToken) == "" ||
			mp.OperationToken != strings.TrimSpace(mp.OperationToken)) {
		return fmt.Errorf("migration_operation_token_required")
	}
	b, err := json.Marshal(mp)
	if err != nil {
		return err
	}
	result := s.DB.Model(&taskModels.GuestLifecycleTask{}).Where("id = ?", taskID).Updates(map[string]any{
		"message": mp.PhaseMessage,
		"payload": string(b),
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("migration_task_not_found")
	}
	return nil
}

func (s *Service) updateTaskFailed(taskID uint, errMsg string) {
	finishedAt := time.Now().UTC()
	s.updateTaskDB(taskID, map[string]any{
		"status":      taskModels.LifecycleTaskStatusFailed,
		"finished_at": finishedAt,
		"message":     "migration_failed",
		"error":       errMsg,
	})
}

func (s *Service) updateTaskRecoveryPending(taskID uint, errMsg string) {
	s.updateTaskDB(taskID, map[string]any{
		"status":      taskModels.LifecycleTaskStatusRunning,
		"finished_at": nil,
		"message":     "migration_recovery_pending",
		"error":       errMsg,
	})
}

func (s *Service) updateTaskDB(taskID uint, updates map[string]any) {
	if err := s.DB.Model(&taskModels.GuestLifecycleTask{}).Where("id = ?", taskID).Updates(updates).Error; err != nil {
		logger.L.Warn().Err(err).Uint("task_id", taskID).Msg("migration_task_update_failed")
	}
}

func (s *Service) hasRunningBackupEventForGuest(guestType string, guestID uint) bool {
	var runningEvents []clusterModels.BackupEvent
	if err := s.DB.
		Where("status = ?", "running").
		Find(&runningEvents).Error; err != nil {
		return false
	}

	for _, event := range runningEvents {
		if s.backupEventReferencesGuest(event, guestType, guestID) {
			return true
		}
	}

	return false
}

func (s *Service) backupEventReferencesGuest(event clusterModels.BackupEvent, guestType string, guestID uint) bool {
	if guestType == taskModels.GuestTypeVM && event.Mode == clusterModels.BackupJobModeVM {
		if isCanonicalMigrationGuestDataset(event.SourceDataset, guestType, guestID) {
			return true
		}
	}

	if guestType == taskModels.GuestTypeJail && event.Mode == clusterModels.BackupJobModeJail {
		if isCanonicalMigrationGuestDataset(event.SourceDataset, guestType, guestID) ||
			isCanonicalMigrationGuestDataset(event.TargetEndpoint, guestType, guestID) {
			return true
		}
	}

	if guestType == taskModels.GuestTypeContainer && event.Mode == clusterModels.BackupJobModeContainer {
		return clusterModels.ContainerBackupRootID(event.SourceDataset) == guestID
	}

	return false
}

func (s *Service) resolveGuestDatasets(ctx context.Context, guestType string, guestID uint) ([]string, error) {
	switch guestType {
	case taskModels.GuestTypeVM:
		return s.resolveVMDatasets(ctx, guestID)
	case taskModels.GuestTypeJail:
		return s.resolveJailDatasets(ctx, guestID)
	case taskModels.GuestTypeContainer:
		return s.resolveContainerDatasets(ctx, guestID)
	default:
		return nil, fmt.Errorf("unsupported_guest_type: %s", guestType)
	}
}

// isCanonicalMigrationGuestDataset matches only Sylve's canonical per-guest
// dataset root or one of its descendants. Splitting the path into components
// keeps guest 1 distinct from adjacent IDs such as 10 and 11.
//
// Snapshot suffixes are ignored for ownership matching so both
// "pool/sylve/.../1@snap" and "pool/sylve/.../1/child@snap" belong to guest 1.
// A remote endpoint prefix such as "host:pool" is also valid as the first
// component because the canonical Sylve hierarchy still begins immediately
// below it.
func isCanonicalMigrationGuestDataset(name string, guestType string, guestID uint) bool {
	if guestID == 0 {
		return false
	}

	guestDir := ""
	switch strings.ToLower(strings.TrimSpace(guestType)) {
	case taskModels.GuestTypeVM:
		guestDir = "virtual-machines"
	case taskModels.GuestTypeJail:
		guestDir = "jails"
	default:
		return false
	}

	datasetName := strings.TrimSpace(name)
	if snapshotAt := strings.IndexByte(datasetName, '@'); snapshotAt >= 0 {
		datasetName = datasetName[:snapshotAt]
	}
	parts := strings.Split(datasetName, "/")
	if len(parts) < 4 || parts[0] == "" || parts[1] != "sylve" || parts[2] != guestDir {
		return false
	}
	if parts[3] != strconv.FormatUint(uint64(guestID), 10) {
		return false
	}

	root := strings.Join(parts[:4], "/")
	return datasetName == root || strings.HasPrefix(datasetName, root+"/")
}

func (s *Service) verifyMigrationSourceCleanup(ctx context.Context, guestType string, guestID uint, expectedRoots ...[]string) error {
	if guestID == 0 || s.DB == nil || s.GZFS == nil || s.GZFS.ZFS == nil {
		return fmt.Errorf("migration_source_cleanup_verification_unavailable")
	}
	var metadataCount int64
	switch guestType {
	case taskModels.GuestTypeVM:
		if err := s.DB.Model(&vmModels.VM{}).Where("rid = ?", guestID).Count(&metadataCount).Error; err != nil {
			return err
		}
	case taskModels.GuestTypeJail:
		if err := s.DB.Model(&jailModels.Jail{}).Where("ct_id = ?", guestID).Count(&metadataCount).Error; err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported_guest_type: %s", guestType)
	}
	if metadataCount != 0 {
		return fmt.Errorf("migration_source_guest_metadata_still_present")
	}
	if len(expectedRoots) != 0 {
		if err := verifyMigrationDatasetRootsAbsent(ctx, expectedRoots[0], func(root string) bool {
			return isCanonicalMigrationGuestDataset(root, guestType, guestID)
		}); err != nil {
			return err
		}
	}

	datasets, err := s.GZFS.ZFS.List(ctx, true)
	if err != nil {
		return fmt.Errorf("migration_source_dataset_verification_failed: %w", err)
	}
	residue := make([]string, 0)
	for _, dataset := range datasets {
		if dataset == nil {
			continue
		}
		name := strings.TrimSpace(dataset.Name)
		if isCanonicalMigrationGuestDataset(name, guestType, guestID) {
			residue = append(residue, name)
		}
	}
	if len(residue) != 0 {
		sort.Strings(residue)
		return fmt.Errorf("migration_source_datasets_still_present: %s", strings.Join(residue, ","))
	}
	return nil
}

func verifyMigrationDatasetRootsAbsent(ctx context.Context, roots []string, allowed func(string) bool) error {
	roots = filterParentDatasets(append([]string(nil), roots...))
	if len(roots) == 0 {
		return fmt.Errorf("migration_source_dataset_roots_missing")
	}
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if !allowed(root) {
			return fmt.Errorf("migration_source_dataset_root_invalid: %s", root)
		}
		pool := strings.SplitN(root, "/", 2)[0]
		if err := requireMigrationSourcePoolImported(ctx, pool); err != nil {
			return err
		}
		output, err := utils.RunCommandWithContext(ctx, "zfs", "list", "-H", "-o", "name", root)
		if err == nil {
			return fmt.Errorf("migration_source_datasets_still_present: %s", strings.TrimSpace(output))
		}
		combined := strings.ToLower(strings.TrimSpace(output + " " + err.Error()))
		if !strings.Contains(combined, "dataset does not exist") {
			return fmt.Errorf("migration_source_dataset_absence_unproven_%s: %w", root, err)
		}
		// Close the export race around the failed dataset lookup. An exported or
		// otherwise unavailable pool must retain the cutover guard.
		if err := requireMigrationSourcePoolImported(ctx, pool); err != nil {
			return err
		}
	}
	return nil
}

func requireMigrationSourcePoolImported(ctx context.Context, pool string) error {
	pool = strings.TrimSpace(pool)
	if pool == "" || strings.Contains(pool, ":") {
		return fmt.Errorf("migration_source_pool_name_invalid: %s", pool)
	}
	output, err := utils.RunCommandWithContext(ctx, "zpool", "list", "-H", "-o", "name", pool)
	if err != nil || strings.TrimSpace(output) != pool {
		if err == nil {
			err = fmt.Errorf("unexpected_pool_result: %s", strings.TrimSpace(output))
		}
		return fmt.Errorf("migration_source_pool_unavailable_%s: %w", pool, err)
	}
	return nil
}

func (s *Service) resolveVMDatasets(ctx context.Context, rid uint) ([]string, error) {
	var vm vmModels.VM
	if err := s.DB.Preload("Storages").Preload("Storages.Dataset").Where("rid = ?", rid).First(&vm).Error; err != nil {
		return nil, err
	}

	seen := make(map[string]bool)
	var datasets []string

	for _, st := range vm.Storages {
		if st.Type == vmModels.VMStorageTypeDiskImage {
			continue
		}
		pool := strings.TrimSpace(st.Pool)
		if pool == "" {
			continue
		}
		root := fmt.Sprintf("%s/sylve/virtual-machines/%d", pool, rid)
		if seen[root] {
			continue
		}
		seen[root] = true
		datasets = append(datasets, root)
	}

	if s.GZFS == nil || s.GZFS.ZFS == nil {
		return datasets, nil
	}

	list, listErr := s.GZFS.ZFS.List(ctx, true)
	if listErr == nil {
		for _, ds := range list {
			if ds == nil {
				continue
			}
			name := strings.TrimSpace(ds.Name)
			if isCanonicalMigrationGuestDataset(name, taskModels.GuestTypeVM, rid) && !seen[name] {
				seen[name] = true
				datasets = append(datasets, name)
			}
		}
	}

	return datasets, nil
}

func (s *Service) resolveJailDatasets(ctx context.Context, ctID uint) ([]string, error) {
	var pools []string
	if err := s.DB.Raw("SELECT DISTINCT pool FROM jail_storages WHERE jid = (SELECT id FROM jails WHERE ct_id = ?)", ctID).Scan(&pools).Error; err != nil {
		return nil, err
	}

	seen := make(map[string]bool)
	var datasets []string

	for _, pool := range pools {
		pool = strings.TrimSpace(pool)
		if pool == "" {
			continue
		}
		root := fmt.Sprintf("%s/sylve/jails/%d", pool, ctID)
		if seen[root] {
			continue
		}
		seen[root] = true
		datasets = append(datasets, root)
	}

	if s.GZFS == nil || s.GZFS.ZFS == nil {
		return datasets, nil
	}

	list, listErr := s.GZFS.ZFS.List(ctx, true)
	if listErr == nil {
		for _, ds := range list {
			if ds == nil {
				continue
			}
			name := strings.TrimSpace(ds.Name)
			if isCanonicalMigrationGuestDataset(name, taskModels.GuestTypeJail, ctID) && !seen[name] {
				seen[name] = true
				datasets = append(datasets, name)
			}
		}
	}

	return datasets, nil
}
