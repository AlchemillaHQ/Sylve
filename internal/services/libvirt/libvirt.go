// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package libvirt

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/alchemillahq/gzfs"
	"github.com/alchemillahq/sylve/internal/db/models"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	"github.com/alchemillahq/sylve/internal/downloadstorage"
	clusterServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/cluster"
	libvirtServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/libvirt"
	systemServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/system"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/internal/metrics"
	networkAttachment "github.com/alchemillahq/sylve/internal/network/attachment"
	"github.com/alchemillahq/sylve/pkg/utils"

	"github.com/digitalocean/go-libvirt"
	"gorm.io/gorm"
)

var _ libvirtServiceInterfaces.LibvirtServiceInterface = (*Service)(nil)

const minimumLibvirtVersion uint64 = 12_005_000

type Service struct {
	DB              *gorm.DB
	DownloadStorage *downloadstorage.Resolver

	System systemServiceInterfaces.SystemServiceInterface

	connMu      sync.RWMutex
	reconnectMu sync.Mutex
	Conn        *libvirt.Libvirt
	uri         string

	actionMutex              sync.Mutex
	crudMutex                sync.Mutex
	vmTemplateTargetCreateMu sync.Mutex
	startAdmitFn             func() error

	vmUsageSource        vmUsageDomainSource
	metricsCache         metrics.Cache[metrics.VM]
	vmUsageRetentionMu   sync.Mutex
	lastVMUsageRetention time.Time
	vmIOMu               sync.Mutex
	vmIO                 map[uint]vmIOReading
	objsetMu             sync.Mutex
	objsets              map[string]objsetEntry
	objsetResolver       func(dataset string) (uint64, error)

	isDomainShutOffFn func(rid uint) (bool, error)
	getVMMMaxCPUsFn   func() (int64, error)
	hostMemoryFn      func() (uint64, error)
	libvirtVersionFn  func() (uint64, error)

	leftPanelRefreshEmitterMu sync.RWMutex
	leftPanelRefreshEmitter   func(reason string)

	guestIdentityAvailabilityChecker clusterServiceInterfaces.GuestIdentityAvailabilityChecker
	guestIdentityCoordinator         clusterServiceInterfaces.GuestIdentityCoordinator
	mutationGate                     interface {
		EnterMutation(context.Context) (context.Context, func(), error)
	}

	preflightCreateVMTemplateFn func(
		ctx context.Context,
		templateID uint,
		req libvirtServiceInterfaces.CreateFromTemplateRequest,
	) (vmTemplateCreatePlan, error)
	createVMTemplateTargetFn func(
		ctx context.Context,
		template vmModels.VMTemplate,
		target vmTemplateCreateTarget,
		poolByStorageID map[uint]string,
		req libvirtServiceInterfaces.CreateFromTemplateRequest,
	) error
	cleanupVMTemplateTargetFn func(ctx context.Context, rid uint)

	GZFS *gzfs.Client
}

func (s *Service) SetMutationAdmission(gate interface {
	EnterMutation(context.Context) (context.Context, func(), error)
}) {
	s.mutationGate = gate
}

func (s *Service) SetGuestIdentityAvailabilityChecker(
	checker clusterServiceInterfaces.GuestIdentityAvailabilityChecker,
) {
	s.guestIdentityAvailabilityChecker = checker
}

func (s *Service) SetGuestIdentityCoordinator(
	coordinator clusterServiceInterfaces.GuestIdentityCoordinator,
) {
	s.guestIdentityCoordinator = coordinator
	s.guestIdentityAvailabilityChecker = coordinator
}

func NewLibvirtService(db *gorm.DB, system systemServiceInterfaces.SystemServiceInterface, gzfs *gzfs.Client) libvirtServiceInterfaces.LibvirtServiceInterface {
	skeleton := &Service{
		DownloadStorage: downloadstorage.New(db, gzfs),
		DB:              db,
		System:          system,
		Conn:            nil,
		GZFS:            gzfs,
		uri:             "bhyve:///system",
	}

	var basicSettings models.BasicSettings

	err := db.First(&basicSettings).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return skeleton
		} else {
			logger.L.Fatal().Err(err).Msg("failed to check basic settings")
		}
	} else {
		if !slices.Contains(basicSettings.Services, models.Virtualization) {
			logger.L.Debug().Msg("Virtualization not enabled, skipping libvirt initialization")
			return skeleton
		}
	}

	// Defer connection establishment until startup checks or first VM operation.
	// At this stage libvirtd may not have been onestart'ed yet.
	logger.L.Debug().Msg("Virtualization enabled, deferring libvirt connection initialization")

	return skeleton
}

func (s *Service) CheckVersion() error {
	_, err := s.ensureConnection()
	return err
}

func validateLibvirtVersion(version uint64) error {
	if version >= minimumLibvirtVersion {
		return nil
	}
	return fmt.Errorf(
		"unsupported_libvirt_version: requires >= %s, found %s",
		formatLibvirtVersion(minimumLibvirtVersion),
		formatLibvirtVersion(version),
	)
}

func formatLibvirtVersion(version uint64) string {
	return fmt.Sprintf("%d.%d.%d", version/1_000_000, (version/1_000)%1_000, version%1_000)
}

func (s *Service) IsVirtualizationEnabled() bool {
	var basicSettings models.BasicSettings
	err := s.DB.First(&basicSettings).Error

	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return false
		} else {
			return false
		}
	} else {
		if !slices.Contains(basicSettings.Services, models.Virtualization) {
			return false
		}
	}

	return true
}

func (s *Service) requireConnection() error {
	_, err := s.ensureConnection()
	return err
}

func (s *Service) conn() *libvirt.Libvirt {
	if s == nil {
		return nil
	}

	s.connMu.RLock()
	defer s.connMu.RUnlock()

	return s.Conn
}

func (s *Service) setConn(conn *libvirt.Libvirt) {
	s.connMu.Lock()
	defer s.connMu.Unlock()

	s.Conn = conn
}

func (s *Service) connect() (*libvirt.Libvirt, uint64, error) {
	if s == nil {
		return nil, 0, fmt.Errorf("libvirt_not_initialized")
	}

	uri, err := url.Parse(s.uri)
	if err != nil {
		return nil, 0, fmt.Errorf("invalid_libvirt_uri: %w", err)
	}

	conn, err := libvirt.ConnectToURI(uri)
	if err != nil {
		return nil, 0, err
	}

	version, err := conn.ConnectGetLibVersion()
	if err != nil {
		_ = conn.Disconnect()
		return nil, 0, fmt.Errorf("failed_to_retrieve_libvirt_version: %w", err)
	}
	if err := validateLibvirtVersion(version); err != nil {
		_ = conn.Disconnect()
		return nil, 0, err
	}

	return conn, version, nil
}

func (s *Service) ensureConnection() (*libvirt.Libvirt, error) {
	if s == nil {
		return nil, fmt.Errorf("libvirt_not_initialized")
	}

	conn := s.conn()
	if conn != nil {
		if version, err := conn.ConnectGetLibVersion(); err == nil {
			if err := validateLibvirtVersion(version); err != nil {
				return nil, err
			}
			return conn, nil
		}
	}

	return s.reconnect()
}

func (s *Service) reconnect() (*libvirt.Libvirt, error) {
	s.reconnectMu.Lock()
	defer s.reconnectMu.Unlock()

	current := s.conn()
	if current != nil {
		if version, err := current.ConnectGetLibVersion(); err == nil {
			if err := validateLibvirtVersion(version); err != nil {
				return nil, err
			}
			return current, nil
		}
	}

	conn, version, err := s.connect()
	if err != nil {
		return nil, err
	}

	oldConn := s.conn()
	s.setConn(conn)

	if oldConn != nil && oldConn != conn {
		_ = oldConn.Disconnect()
	}

	logger.L.Info().Msgf("Reconnected to libvirt version: %d", version)

	return conn, nil
}

func (s *Service) WriteVMJson(rid uint) error {
	return s.writeVMJsonWithDB(s.DB, rid)
}

func (s *Service) writeVMJsonWithDB(db *gorm.DB, rid uint) error {
	if rid == 0 {
		return fmt.Errorf("invalid_resource_id")
	}
	if db == nil {
		return fmt.Errorf("db_not_initialized")
	}

	var vm vmModels.VM
	if err := db.
		Preload("CPUPinning").
		Preload("Storages").
		Preload("Storages.Dataset").
		Preload("Networks").
		Preload("Networks.AddressObj").
		Preload("Networks.AddressObj.Entries").
		Preload("Networks.AddressObj.Resolutions").
		Preload("Snapshots", func(query *gorm.DB) *gorm.DB {
			return query.Order("created_at ASC, id ASC")
		}).
		Where("rid = ?", rid).
		First(&vm).Error; err != nil {
		return fmt.Errorf("failed_to_get_vm_by_rid: %w", err)
	}

	for i := range vm.Networks {
		vm.Networks[i].Attachment = nil
		var contract networkAttachment.Contract
		var err error
		if vm.Networks[i].Enable {
			contract, err = ResolveDesiredVMNetworkAttachment(
				db, vm.Networks[i].SwitchType, vm.Networks[i].SwitchID,
			)
		} else {
			contract, err = ResolveVMNetworkIdentity(
				db, vm.Networks[i].SwitchType, vm.Networks[i].SwitchID,
			)
		}
		if err != nil {
			return fmt.Errorf("failed_to_resolve_vm_network_switch_for_metadata: %w", err)
		}
		vm.Networks[i].Attachment = &contract
		vm.Networks[i].StandardSwitch = nil
		vm.Networks[i].ManualSwitch = nil
	}

	for i := range vm.Storages {
		if vm.Storages[i].Type == vmModels.VMStorageTypeDiskImage {
			// Removable media is replicated as metadata inside vm.json, but a
			// legacy pool hint must never make it a ZFS output root.
			vm.Storages[i].Pool = ""
			vm.Storages[i].DatasetID = nil
			vm.Storages[i].Dataset = vmModels.VMStorageDataset{}
			continue
		}
		if vm.Storages[i].Dataset.Name == "" {
			continue
		}
		switch vm.Storages[i].Type {
		case vmModels.VMStorageTypeRaw:
			if id := storageIDFromDataset(vm.Storages[i].Dataset.Name, "raw"); id != 0 {
				vm.Storages[i].ID = uint(id)
			}
		case vmModels.VMStorageTypeZVol:
			if id := storageIDFromDataset(vm.Storages[i].Dataset.Name, "zvol"); id != 0 {
				vm.Storages[i].ID = uint(id)
			}
		}
	}

	// Runtime state would rewrite the file, and dirty the dataset, on every start and stop.
	vm.StartedAt, vm.StoppedAt, vm.IntentionallyStopped, vm.UpdatedAt = nil, nil, false, time.Time{}
	vmJsonData, err := json.MarshalIndent(vm, "", "  ")
	if err != nil {
		return fmt.Errorf("failed_to_marshal_vm_to_json: %w", err)
	}

	configDir, err := s.GetVMConfigDirectory(rid)
	if err != nil {
		return fmt.Errorf("failed_to_get_vm_config_directory: %w", err)
	}

	filesToCopy := []string{
		fmt.Sprintf("%d_vars.fd", rid),
		fmt.Sprintf("%d_csmwrap_vars.fd", rid),
		fmt.Sprintf("%d_tpm.log", rid),
		fmt.Sprintf("%d_tpm.state", rid),
	}

	copyFile := func(src, dst string) error {
		data, err := os.ReadFile(src)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		return utils.WriteFileIfChanged(dst, data, 0644)
	}

	outputDirectories, err := s.resolveVMJSONOutputDirectories(context.Background(), vm)
	if err != nil {
		return err
	}
	for _, sylveDir := range outputDirectories {
		vmJsonPath := filepath.Join(sylveDir, "vm.json")

		if err := os.MkdirAll(sylveDir, 0755); err != nil {
			return fmt.Errorf("failed_to_create_directory_%s: %w", sylveDir, err)
		}

		if err := utils.WriteFileIfChanged(vmJsonPath, vmJsonData, 0644); err != nil {
			return fmt.Errorf("failed_to_write_vm_json_to_%s: %w", vmJsonPath, err)
		}

		for _, filename := range filesToCopy {
			srcPath := filepath.Join(configDir, filename)
			dstPath := filepath.Join(sylveDir, filename)

			if err := copyFile(srcPath, dstPath); err != nil {
				return fmt.Errorf("failed_to_copy_%s: %w", filename, err)
			}
		}

	}

	return nil
}

func (s *Service) resolveVMJSONOutputDirectories(
	ctx context.Context,
	vm vmModels.VM,
) ([]string, error) {
	pools := vmJSONOutputPools(vm.Storages)
	directories := make([]string, 0, len(pools))
	for _, pool := range pools {
		directory, err := s.resolveVMJSONOutputDirectory(ctx, vm, pool)
		if err != nil {
			return nil, fmt.Errorf("failed_to_resolve_vm_json_output_directory_%s: %w", pool, err)
		}
		directories = append(directories, directory)
	}
	return directories, nil
}

func (s *Service) resolveVMJSONOutputDirectory(
	ctx context.Context,
	vm vmModels.VM,
	pool string,
) (string, error) {
	datasetName := fmt.Sprintf("%s/sylve/virtual-machines", pool)
	appendRID := true
	for _, storage := range vm.Storages {
		if vmStoragePoolName(storage) != pool {
			continue
		}
		if storage.Type == vmModels.VMStorageTypeRaw || storage.Type == vmModels.VMStorageTypeZVol {
			datasetName = fmt.Sprintf("%s/%d", datasetName, vm.RID)
			appendRID = false
			break
		}
	}

	mountpoint, err := s.resolveFilesystemDatasetMountpoint(ctx, datasetName)
	if err != nil {
		return "", err
	}
	if appendRID {
		mountpoint = filepath.Join(mountpoint, fmt.Sprintf("%d", vm.RID))
	}

	return filepath.Join(mountpoint, ".sylve"), nil
}

func vmStoragePoolName(storage vmModels.Storage) string {
	pool := strings.TrimSpace(storage.Pool)
	if pool == "" {
		pool = strings.TrimSpace(storage.Dataset.Pool)
	}
	if pool == "" {
		datasetName := strings.TrimSpace(storage.Dataset.Name)
		if slash := strings.Index(datasetName, "/"); slash > 0 {
			pool = strings.TrimSpace(datasetName[:slash])
		}
	}
	return pool
}

func vmJSONOutputPools(storages []vmModels.Storage) []string {
	seen := make(map[string]struct{})
	pools := make([]string, 0, len(storages))
	for _, storage := range storages {
		if storage.Type == vmModels.VMStorageTypeDiskImage {
			continue
		}
		pool := vmStoragePoolName(storage)
		if pool == "" {
			continue
		}
		if _, exists := seen[pool]; exists {
			continue
		}
		seen[pool] = struct{}{}
		pools = append(pools, pool)
	}
	return pools
}
