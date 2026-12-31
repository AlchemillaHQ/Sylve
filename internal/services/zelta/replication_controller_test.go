// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"bytes"
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	libvirtServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/libvirt"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/internal/testutil"
	"github.com/rs/zerolog"
)

func TestFailoverWarningsAreDeduplicatedUntilOwnerRecovers(t *testing.T) {
	svc := &Service{}
	if !svc.reserveFailoverWarning(17, "node-a", "owner_unreachable") {
		t.Fatal("first warning should be emitted")
	}
	if svc.reserveFailoverWarning(17, "node-a", "owner_unreachable") {
		t.Fatal("duplicate warning should be suppressed")
	}
	if !svc.reserveFailoverWarning(17, "node-a", "no_healthy_target") {
		t.Fatal("a different warning reason should be emitted")
	}
	if !svc.reserveFailoverWarning(17, "node-b", "owner_unreachable") {
		t.Fatal("a different owner should define a different outage warning")
	}

	svc.clearFailoverWarnings(17)
	if !svc.reserveFailoverWarning(17, "node-a", "owner_unreachable") {
		t.Fatal("warning should be emitted again after owner recovery clears the outage")
	}
}

func TestCrashRecoveryAttemptsConfiguredRestartCountBeforeFailover(t *testing.T) {
	const limit = 3
	for observation := uint64(1); observation <= limit; observation++ {
		if !shouldAttemptLocalCrashRestart(observation, limit) {
			t.Fatalf("observation %d should attempt a local restart", observation)
		}
	}
	for _, observation := range []uint64{limit + 1, limit + 2} {
		if shouldAttemptLocalCrashRestart(observation, limit) {
			t.Fatalf("observation %d should retry failover instead of restarting locally", observation)
		}
	}
}

func TestCrashRecoveryLoadsTargetsAndRetriesWithoutRepeatedWarnings(t *testing.T) {
	installZeltaCounterCache(t)
	database := newZeltaServiceTestDB(t, &clusterModels.ReplicationPolicy{}, &clusterModels.ReplicationPolicyTarget{},
		&clusterModels.ReplicationLease{}, &clusterModels.ClusterNode{}, &jailModels.Jail{})
	policy := clusterModels.ReplicationPolicy{ID: 71, Name: "crash-recovery", GuestType: clusterModels.ReplicationGuestTypeJail,
		GuestID: 101, SourceNodeID: "owner", ActiveNodeID: "owner", OwnerEpoch: 1, Enabled: true,
		CrashRecovery: true, CrashRestartMax: 1, FailoverMode: clusterModels.ReplicationFailoverAutoSafe, CronExpr: "* * * * *"}
	if err := seedReplicationPolicy(database, &policy, []clusterModels.ReplicationPolicyTarget{{NodeID: "target", Weight: 100}}); err != nil {
		t.Fatal(err)
	}
	lease := clusterModels.ReplicationLease{PolicyID: policy.ID, OwnerNodeID: "owner", OwnerEpoch: 1, Version: 2, ExpiresAt: time.Now().Add(time.Hour)}
	for _, row := range []any{&lease, &clusterModels.ClusterNode{NodeUUID: "target", Status: "offline"}, &jailModels.Jail{CTID: policy.GuestID, Name: "crashed"}} {
		if err := database.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	service := newTestZeltaService(database)
	service.Cluster = newTestClusterService(database, "owner")
	jail := &stubJailService{}
	service.Jail = jail
	grantTestReplicationAuthority(t, service, lease)
	badgerCounterSet(badgerCrashKey(policy.ID), 1)
	var output bytes.Buffer
	previous := logger.L
	logger.L = zerolog.New(&output)
	t.Cleanup(func() { logger.L = previous })

	for _, status := range []string{"offline", "offline", "online", "online"} {
		if err := database.Model(&clusterModels.ClusterNode{}).Where("node_uuid = ?", "target").Update("status", status).Error; err != nil {
			t.Fatal(err)
		}
		service.clearFailoverWarnings(policy.ID)
		if err := service.recoverCrashedReplicationGuests(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	for _, message := range []string{"replication_crash_recovery_no_failover_target", "replication_crash_recovery_failover_enqueue_failed"} {
		if count := strings.Count(output.String(), message); count != 1 {
			t.Fatalf("%s logged %d times, want 1: %s", message, count, output.String())
		}
	}
	if strings.Contains(output.String(), "initiating_failover") || badgerCounterGet(badgerCrashKey(policy.ID)) != 2 {
		t.Fatalf("failed enqueue claimed success or reset the restart budget: %s", output.String())
	}
	jail.running = true
	if err := service.recoverCrashedReplicationGuests(t.Context()); err != nil {
		t.Fatal(err)
	}
	if count := badgerCounterGet(badgerCrashKey(policy.ID)); count != 0 {
		t.Fatalf("recovered guest retained crash count %d", count)
	}
	jail.running = false
	badgerCounterSet(badgerCrashKey(policy.ID), 1)
	if err := database.Model(&clusterModels.ClusterNode{}).Where("node_uuid = ?", "target").Update("status", "offline").Error; err != nil {
		t.Fatal(err)
	}
	if err := service.recoverCrashedReplicationGuests(t.Context()); err != nil {
		t.Fatal(err)
	}
	if count := strings.Count(output.String(), "replication_crash_recovery_no_failover_target"); count != 2 {
		t.Fatalf("new crash did not emit a new warning: %s", output.String())
	}
}

func TestCrashRecoveryLeavesGuestsHeldByAPowerOperation(t *testing.T) {
	installZeltaCounterCache(t)
	database := newZeltaServiceTestDB(t, &clusterModels.ReplicationPolicy{}, &clusterModels.ReplicationPolicyTarget{},
		&clusterModels.ReplicationLease{}, &clusterModels.ClusterNode{}, &jailModels.Jail{})
	policy := clusterModels.ReplicationPolicy{ID: 72, Name: "held", GuestType: clusterModels.ReplicationGuestTypeJail,
		GuestID: 102, SourceNodeID: "owner", ActiveNodeID: "owner", OwnerEpoch: 1, Enabled: true,
		CrashRecovery: true, CrashRestartMax: 1, FailoverMode: clusterModels.ReplicationFailoverAutoSafe, CronExpr: "* * * * *"}
	if err := seedReplicationPolicy(database, &policy, []clusterModels.ReplicationPolicyTarget{{NodeID: "target", Weight: 100}}); err != nil {
		t.Fatal(err)
	}
	lease := clusterModels.ReplicationLease{PolicyID: policy.ID, OwnerNodeID: "owner", OwnerEpoch: 1, Version: 2, ExpiresAt: time.Now().Add(time.Hour)}
	for _, row := range []any{&lease, &clusterModels.ClusterNode{NodeUUID: "target", Status: "offline"}, &jailModels.Jail{CTID: policy.GuestID, Name: "held"}} {
		if err := database.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	service := newTestZeltaService(database)
	service.Cluster = newTestClusterService(database, "owner")
	service.Jail = &stubJailService{}
	grantTestReplicationAuthority(t, service, lease)
	held := true
	service.SetHostPowerHold(func(guestType string, guestID uint) bool {
		return held && guestType == clusterModels.ReplicationGuestTypeJail && guestID == policy.GuestID
	})

	badgerCounterSet(badgerCrashKey(policy.ID), 1)
	if err := service.recoverCrashedReplicationGuests(t.Context()); err != nil {
		t.Fatal(err)
	}
	if count := badgerCounterGet(badgerCrashKey(policy.ID)); count != 0 {
		t.Fatalf("a guest held by a power operation counted as crashed: %d", count)
	}
	held = false
	badgerCounterSet(badgerCrashKey(policy.ID), 1)
	if err := service.recoverCrashedReplicationGuests(t.Context()); err != nil {
		t.Fatal(err)
	}
	if count := badgerCounterGet(badgerCrashKey(policy.ID)); count != 2 {
		t.Fatalf("released guest crash count = %d, want 2", count)
	}
}

func TestPoolHealthCounterIsScopedByPolicyAndPool(t *testing.T) {
	left := replicationPoolHealthCounterKey(1, "zroot")
	right := replicationPoolHealthCounterKey(2, "zroot")
	otherPool := replicationPoolHealthCounterKey(1, "tank")
	if left == right || left == otherPool || right == otherPool {
		t.Fatalf("pool health keys must be unique per policy and pool: %q %q %q", left, right, otherPool)
	}
}

func TestReplicationGuestPoolsLoadsJailStorages(t *testing.T) {
	database := testutil.NewSQLiteTestDB(t, &jailModels.Jail{}, &jailModels.Storage{})
	jail := jailModels.Jail{CTID: 107, Name: "pool-health-jail", Hostname: "pool-health-jail"}
	if err := database.Create(&jail).Error; err != nil {
		t.Fatalf("create jail: %v", err)
	}
	storages := []jailModels.Storage{
		{JailID: jail.ID, Pool: "zroot", GUID: "pool-health-zroot", Name: "root", IsBase: true},
		{JailID: jail.ID, Pool: "tank", GUID: "pool-health-tank", Name: "data"},
		{JailID: jail.ID, Pool: "zroot", GUID: "pool-health-zroot-home", Name: "home"},
	}
	if err := database.Create(&storages).Error; err != nil {
		t.Fatalf("create jail storages: %v", err)
	}

	svc := &Service{DB: database}
	pools, err := svc.replicationGuestPools(&clusterModels.ReplicationPolicy{
		GuestType: clusterModels.ReplicationGuestTypeJail,
		GuestID:   jail.CTID,
	})
	if err != nil {
		t.Fatalf("load jail pools: %v", err)
	}
	if want := []string{"tank", "zroot"}; !reflect.DeepEqual(pools, want) {
		t.Fatalf("jail pools = %v, want %v", pools, want)
	}
}

type guestPoweroffVMStub struct {
	libvirtServiceInterfaces.LibvirtServiceInterface
	reason   libvirtServiceInterfaces.DomainStateReason
	actions  []string
	recorded []string
}

func (s *guestPoweroffVMStub) IsDomainShutOff(uint) (bool, error) { return true, nil }

func (s *guestPoweroffVMStub) DomainShutoffReason(uint) (libvirtServiceInterfaces.DomainStateReason, error) {
	return s.reason, nil
}

func (s *guestPoweroffVMStub) SetActionDate(_ vmModels.VM, action string) error {
	s.recorded = append(s.recorded, action)
	return nil
}

func (s *guestPoweroffVMStub) LvVMAction(_ vmModels.VM, action string) error {
	s.actions = append(s.actions, action)
	return nil
}

func TestCrashRecoveryLeavesAGuestPoweredOffFromInsideStopped(t *testing.T) {
	for _, tc := range []struct {
		reason      libvirtServiceInterfaces.DomainStateReason
		wantRecord  []string
		wantActions []string
		wantCount   uint64
	}{
		{reason: libvirtServiceInterfaces.DomainReasonShutoffShutdown, wantRecord: []string{"shutdown"}, wantCount: 0},
		{reason: libvirtServiceInterfaces.DomainReasonShutoffCrashed, wantActions: []string{"start"}, wantCount: 1},
		{reason: libvirtServiceInterfaces.DomainReasonUnknown, wantActions: []string{"start"}, wantCount: 1},
	} {
		t.Run(string(tc.reason), func(t *testing.T) {
			installZeltaCounterCache(t)
			database := newZeltaServiceTestDB(t, &clusterModels.ReplicationPolicy{}, &clusterModels.ReplicationPolicyTarget{},
				&clusterModels.ReplicationLease{}, &clusterModels.ClusterNode{}, &vmModels.VM{},
				&vmModels.VMStorageDataset{}, &vmModels.Storage{}, &vmModels.Network{}, &vmModels.VMCPUPinning{})
			policy := clusterModels.ReplicationPolicy{ID: 73, Name: "poweroff", GuestType: clusterModels.ReplicationGuestTypeVM,
				GuestID: 173, SourceNodeID: "owner", ActiveNodeID: "owner", OwnerEpoch: 1, Enabled: true,
				CrashRecovery: true, CrashRestartMax: 3, FailoverMode: clusterModels.ReplicationFailoverAutoSafe, CronExpr: "* * * * *"}
			if err := seedReplicationPolicy(database, &policy, []clusterModels.ReplicationPolicyTarget{{NodeID: "target", Weight: 100}}); err != nil {
				t.Fatal(err)
			}
			lease := clusterModels.ReplicationLease{PolicyID: policy.ID, OwnerNodeID: "owner", OwnerEpoch: 1, Version: 2, ExpiresAt: time.Now().Add(time.Hour)}
			for _, row := range []any{&lease, &vmModels.VM{RID: policy.GuestID, Name: "poweroff"}} {
				if err := database.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			service := newTestZeltaService(database)
			service.Cluster = newTestClusterService(database, "owner")
			vm := &guestPoweroffVMStub{reason: tc.reason}
			service.VM = vm
			service.localFilesystemDatasetLister = func(context.Context) ([]string, error) { return nil, nil }
			grantTestReplicationAuthority(t, service, lease)
			defer service.replicationCountersDelete(policy.ID)

			if err := service.recoverCrashedReplicationGuests(t.Context()); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(vm.recorded, tc.wantRecord) || !reflect.DeepEqual(vm.actions, tc.wantActions) {
				t.Fatalf("recorded %v and acted %v, want %v and %v", vm.recorded, vm.actions, tc.wantRecord, tc.wantActions)
			}
			if got := badgerCounterGet(badgerCrashKey(policy.ID)); got != tc.wantCount {
				t.Fatalf("crash count = %d, want %d", got, tc.wantCount)
			}
		})
	}
}
