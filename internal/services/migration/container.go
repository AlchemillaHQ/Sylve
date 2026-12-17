// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package migration

import (
	"context"
	"fmt"
	"slices"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	"github.com/alchemillahq/sylve/internal/services/cluster"
)

type ContainerTargetRequest struct {
	GuestID        uint                                       `json:"guestId"`
	OperationToken string                                     `json:"operationToken"`
	Target         containerServiceInterfaces.MigrationTarget `json:"target"`
}

func ContainerMemberToken(token string, anchor, ocid uint) string {
	if ocid == anchor {
		return token
	}
	return fmt.Sprintf("%s:%d", token, ocid)
}

type migrationGuard struct {
	id    uint
	token string
}

func migrationGuards(task taskModels.GuestLifecycleTask, mp *migrationPayload, token string) []migrationGuard {
	guards := []migrationGuard{{id: task.GuestID, token: token}}
	if task.GuestType != taskModels.GuestTypeContainer || mp == nil {
		return guards
	}
	for _, ocid := range mp.Members {
		if ocid != task.GuestID {
			guards = append(guards, migrationGuard{id: ocid, token: ContainerMemberToken(token, task.GuestID, ocid)})
		}
	}
	return guards
}

func (s *Service) lockMembers(task taskModels.GuestLifecycleTask, mp *migrationPayload) (func(), error) {
	var locked []uint
	release := func() {
		for _, ocid := range locked {
			s.WorkloadGuard.ReleaseGuestLock(task.GuestType, ocid)
		}
	}
	for _, guard := range migrationGuards(task, mp, "")[1:] {
		if acquired, existing := s.WorkloadGuard.AcquireGuestLock(
			task.GuestType, guard.id, fmt.Sprintf("migration:%d", task.ID),
		); !acquired {
			release()
			return nil, fmt.Errorf("guest_locked_by: %s", existing)
		}
		locked = append(locked, guard.id)
	}
	return release, nil
}

func (s *Service) sealMembers(ctx context.Context, task taskModels.GuestLifecycleTask, mp *migrationPayload, token string) error {
	guards := migrationGuards(task, mp, token)
	for _, guard := range guards[1:] {
		if err := s.WorkloadGuard.SealGuestMigrationInterlock(ctx, task.GuestType, guard.id, guard.token); err != nil {
			return fmt.Errorf("migration_interlock_seal_failed: %w", err)
		}
	}
	for _, guard := range guards {
		if err := s.WorkloadGuard.WaitGuestMigrationInterlockApplied(
			ctx, task.GuestType, guard.id, mp.TargetNodeUUID, guard.token,
		); err != nil {
			return fmt.Errorf("migration_interlock_apply_barrier_failed: %w", err)
		}
	}
	return nil
}

func (s *Service) verifyContainerSourceCleanup(ctx context.Context, task taskModels.GuestLifecycleTask, mp *migrationPayload) error {
	if len(mp.Members) == 0 || s.DB == nil {
		return fmt.Errorf("migration_source_cleanup_verification_unavailable")
	}
	var count int64
	if err := s.DB.WithContext(ctx).Model(&containerModels.Container{}).Where("oc_id IN ?", mp.Members).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return fmt.Errorf("migration_source_guest_metadata_still_present")
	}
	return verifyMigrationDatasetRootsAbsent(ctx, mp.SourceDatasetRoots, func(root string) bool {
		return migrationRootAllowed(task, mp, root)
	})
}

func (s *Service) ContainerAnchor(ctx context.Context, ocid uint) (uint, error) {
	source, err := s.containerSource(ctx, ocid)
	if err != nil {
		return 0, err
	}
	return slices.Min(source.Members), nil
}

func (s *Service) containerSource(ctx context.Context, ocid uint) (containerServiceInterfaces.MigrationSource, error) {
	if s.Container == nil {
		return containerServiceInterfaces.MigrationSource{}, fmt.Errorf("container_service_unavailable")
	}
	source, err := s.Container.MigrationSource(ctx, ocid)
	if err == nil && len(source.Members) == 0 {
		err = fmt.Errorf("container_not_found")
	}
	return source, err
}

func (s *Service) migrationGuestIDs(ctx context.Context, guestType string, guestID uint) ([]uint, error) {
	if guestType != taskModels.GuestTypeContainer {
		return []uint{guestID}, nil
	}
	source, err := s.containerSource(ctx, guestID)
	return source.Members, err
}

func (s *Service) resolveContainerDatasets(ctx context.Context, ocid uint) ([]string, error) {
	source, err := s.containerSource(ctx, ocid)
	return source.Roots, err
}

func migrationRootAllowed(task taskModels.GuestLifecycleTask, mp *migrationPayload, root string) bool {
	if task.GuestType != taskModels.GuestTypeContainer {
		return isCanonicalMigrationGuestDataset(root, task.GuestType, task.GuestID)
	}
	if mp == nil {
		return false
	}
	if ocid := clusterModels.ContainerBackupRootID(root); ocid != 0 {
		return slices.Contains(mp.Members, ocid)
	}
	name := clusterModels.ContainerStackRootName(root)
	return name != "" && name == mp.Stack
}

func migrationTargetRequest(task taskModels.GuestLifecycleTask, token, dataset string) TargetDatasetRequest {
	request := TargetDatasetRequest{GuestType: task.GuestType, GuestID: task.GuestID, OperationToken: token, Dataset: dataset}
	if task.GuestType == taskModels.GuestTypeContainer {
		if ocid := clusterModels.ContainerBackupRootID(dataset); ocid != 0 {
			request.GuestID = ocid
			if token != "" {
				request.OperationToken = ContainerMemberToken(token, task.GuestID, ocid)
			}
		}
	}
	return request
}

func (s *Service) validateContainerPreflight(
	ctx context.Context,
	ocid uint,
	targetNode clusterModels.ClusterNode,
	pools map[string]string,
) []string {
	source, err := s.containerSource(ctx, ocid)
	if err != nil {
		return []string{fmt.Sprintf("container_source_check_failed: %v", err)}
	}
	reasons := append([]string(nil), source.Blockers...)
	callCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	result, err := cluster.CallNode[containerServiceInterfaces.MigrationTarget, []string](
		callCtx, s.Cluster, targetNode.NodeUUID, "migration-check-container-target", source.Target.MapPools(pools),
	)
	if err != nil {
		return append(reasons, fmt.Sprintf("target_check_failed: %v", err))
	}
	return append(reasons, result...)
}

func (s *Service) prepareContainerTarget(ctx context.Context, mp *migrationPayload, task taskModels.GuestLifecycleTask) error {
	source, err := s.containerSource(ctx, task.GuestID)
	if err != nil {
		return err
	}
	mp.PhaseMessage = "preparing_target: pulling images"
	s.updateTaskPhase(task.ID, *mp)
	callCtx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	_, err = cluster.CallNode[ContainerTargetRequest, struct{}](callCtx, s.Cluster, mp.TargetNodeUUID, "migration-prepare-container-target",
		ContainerTargetRequest{GuestID: task.GuestID, OperationToken: mp.OperationToken, Target: source.Target.MapPools(mp.TargetPools)})
	if err != nil {
		return fmt.Errorf("target_container_prepare_failed: %w", err)
	}
	return nil
}

func (s *Service) containerMemberReasons(
	ctx context.Context,
	members []uint,
	anchor uint,
	targetNode clusterModels.ClusterNode,
) []string {
	var reasons []string
	for _, ocid := range members {
		if ocid == anchor {
			continue
		}
		if err := s.Cluster.RequireGuestPlacement(ctx, taskModels.GuestTypeContainer, ocid, s.Cluster.LocalNodeID()); err != nil {
			reasons = append(reasons, fmt.Sprintf("guest_identity_source_placement_invalid: %d: %v", ocid, err))
		}
		if err := s.requireTargetGuestRecordAbsent(ctx, targetNode, ocid); err != nil {
			reasons = append(reasons, err.Error())
		}
		if active, err := s.getActiveTaskForGuest(taskModels.GuestTypeContainer, ocid); err != nil {
			reasons = append(reasons, fmt.Sprintf("active_task_lookup_failed: %v", err))
		} else if active != nil {
			reasons = append(reasons, fmt.Sprintf("guest_has_active_lifecycle_task: %d: %s", ocid, active.Action))
		}
		if s.hasRunningBackupEventForGuest(taskModels.GuestTypeContainer, ocid) {
			reasons = append(reasons, "guest_has_running_backup_event")
		}
		if err := s.Cluster.CheckGuestBackupTargetsForMigration(ctx, taskModels.GuestTypeContainer, ocid, targetNode.NodeUUID); err != nil {
			reasons = append(reasons, err.Error())
		}
	}
	return reasons
}

func (s *Service) containerImport(ctx context.Context, mp *migrationPayload, task taskModels.GuestLifecycleTask, request *targetMigrationImportRequest) error {
	source, err := s.containerSource(ctx, task.GuestID)
	if err != nil {
		return err
	}
	if !slices.Equal(source.Members, mp.Members) {
		return fmt.Errorf("migration_container_members_changed")
	}
	request.Members = append([]uint(nil), mp.Members...)
	request.Running = append([]uint{}, mp.Running...)
	request.Networks = source.Target.Networks
	return nil
}
