// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
)

func authorityTestService(t *testing.T) (*Service, *clusterModels.ReplicationPolicy) {
	t.Helper()
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())
	db := newZeltaServiceTestDB(t)
	service := newTestZeltaService(db)
	service.Cluster.NodeID = "node-a"
	policy := &clusterModels.ReplicationPolicy{
		ID: 51, Name: "authority", GuestType: clusterModels.ReplicationGuestTypeJail, GuestID: 51,
		SourceNodeID: "node-a", ActiveNodeID: "node-a", OwnerEpoch: 4, CronExpr: "* * * * *", Enabled: true,
	}
	if err := db.Create(policy).Error; err != nil {
		t.Fatal(err)
	}
	service.fencing.authorities = map[uint]replicationTokenAuthority{
		policy.ID: {ownerEpoch: 4, version: 1, deadline: time.Now().Add(time.Minute)},
	}
	return service, policy
}

func TestLeaseReadFailureKeepsAuthority(t *testing.T) {
	service, policy := authorityTestService(t)
	if err := service.DB.Migrator().DropTable(&clusterModels.ReplicationLease{}); err != nil {
		t.Fatal(err)
	}
	err := service.validateLocalReplicationPolicyLease(policy)
	if !errors.Is(err, errReplicationAuthorityReadFailed) {
		t.Fatalf("an unreadable lease row is a read failure, not lost authority: %v", err)
	}
	if !service.replicationTokenAuthorityValid(policy.ID, 4) {
		t.Fatal("a transient read failure must not drop authority; the fencing loop would stop the guest")
	}
}

func TestTransferMonitorReadFailureIsNotAuthorityLoss(t *testing.T) {
	service, policy := authorityTestService(t)
	if err := service.DB.Migrator().DropTable(&clusterModels.ReplicationPolicy{}); err != nil {
		t.Fatal(err)
	}
	if err := service.currentReplicationTransferAuthority(policy.ID, 4, ""); !errors.Is(err, errReplicationAuthorityReadFailed) {
		t.Fatalf("an unreadable policy row is a read failure: %v", err)
	}
}

func TestAuthorityEpochMustBeDurableBeforeAuthority(t *testing.T) {
	service, policy := authorityTestService(t)
	path, err := replicationAuthorityEpochPath()
	if err != nil {
		t.Fatal(err)
	}
	service.replicationAuthorityEpochs = map[uint]uint64{}
	if err := os.MkdirAll(filepath.Join(path, "blocked"), 0o755); err != nil {
		t.Fatal(err)
	}
	service.replicationFenceMu.Lock()
	durable := service.recordReplicationAuthorityEpochLocked(policy.ID, 4)
	recorded := service.replicationAuthorityEpochs[policy.ID]
	service.replicationFenceMu.Unlock()
	if durable || recorded != 0 {
		t.Fatalf("a failed persist must not record the epoch in memory: durable=%v recorded=%d", durable, recorded)
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	service.replicationFenceMu.Lock()
	durable = service.recordReplicationAuthorityEpochLocked(policy.ID, 4)
	recorded = service.replicationAuthorityEpochs[policy.ID]
	service.replicationFenceMu.Unlock()
	if !durable || recorded != 4 {
		t.Fatalf("a successful persist records the epoch: durable=%v recorded=%d", durable, recorded)
	}
}

func TestFencePassListsDatasetsOnce(t *testing.T) {
	service := &Service{}
	calls := 0
	service.localFilesystemDatasetLister = func(context.Context) ([]string, error) {
		calls++
		return []string{"tank/sylve/jails/1"}, nil
	}
	ctx := withReplicationDatasetListing(context.Background())
	for range 3 {
		if names, err := service.listLocalFilesystemDatasets(ctx); err != nil || len(names) != 1 {
			t.Fatalf("listing = %v %v", names, err)
		}
	}
	if calls != 1 {
		t.Fatalf("one fence pass must list datasets once, listed %d times", calls)
	}
	forgetReplicationDatasetListing(ctx)
	if _, err := service.listLocalFilesystemDatasets(ctx); err != nil || calls != 2 {
		t.Fatalf("a rename must force a fresh listing: calls=%d err=%v", calls, err)
	}
	if _, err := service.listLocalFilesystemDatasets(context.Background()); err != nil || calls != 3 {
		t.Fatalf("outside a pass every call lists: calls=%d err=%v", calls, err)
	}
}

func TestFenceObservationsWrittenOnlyWhenChanged(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())
	service := &Service{}
	observations := map[uint]replicationFenceObservation{7: {Policy: clusterModels.ReplicationPolicy{ID: 7}}}
	if err := service.persistReplicationFenceObservations(observations); err != nil {
		t.Fatal(err)
	}
	path, err := replicationFenceObservationPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := service.persistReplicationFenceObservations(observations); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unchanged observations must not be rewritten: %v", err)
	}
	observations[8] = replicationFenceObservation{Policy: clusterModels.ReplicationPolicy{ID: 8}}
	if err := service.persistReplicationFenceObservations(observations); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("changed observations must be written: %v", err)
	}
}

func TestEmergencyReadonlyRestoreNeedsOwnershipAndAuthority(t *testing.T) {
	service, policy := authorityTestService(t)
	policies := []clusterModels.ReplicationPolicy{*policy}
	if !service.emergencyReadonlyRestoreAllowed(nil, clusterModels.ReplicationGuestTypeJail, policy.GuestID) {
		t.Fatal("an unprotected guest's emergency fence is restored")
	}
	if !service.emergencyReadonlyRestoreAllowed(policies, clusterModels.ReplicationGuestTypeJail, policy.GuestID) {
		t.Fatal("the owner with valid authority restores its guest")
	}
	service.fencing.authorities = nil
	if service.emergencyReadonlyRestoreAllowed(policies, clusterModels.ReplicationGuestTypeJail, policy.GuestID) {
		t.Fatal("an owner without authority must leave the guest fenced")
	}
	policies[0].ActiveNodeID = "node-b"
	if service.emergencyReadonlyRestoreAllowed(policies, clusterModels.ReplicationGuestTypeJail, policy.GuestID) {
		t.Fatal("a non-owner must never make the guest writable again")
	}
}

type gracefulStopJailStub struct {
	stubJailService
	running        bool
	forceErr       error
	emergencyCalls int
}

func (s *gracefulStopJailStub) IsJailRunning(uint) (bool, error) { return s.running, nil }

func (s *gracefulStopJailStub) ForceStopJail(uint) error { return s.forceErr }

func (s *gracefulStopJailStub) EmergencyStopJailRuntime(uint) error {
	s.emergencyCalls++
	s.running = false
	return nil
}

func TestJailDemoteFallsBackWhenShutdownFails(t *testing.T) {
	jail := &gracefulStopJailStub{running: true, forceErr: errors.New("jail: aaafk: /etc/rc.shutdown: failed")}
	service := &Service{Jail: jail, replicationJailMountCleaner: func(context.Context, uint) error { return nil }}
	if err := service.stopLocalJailIfPresent(context.Background(), 140); err != nil {
		t.Fatalf("a jail whose rc.shutdown fails must still be stopped: %v", err)
	}
	if jail.emergencyCalls != 1 || jail.running {
		t.Fatalf("emergency stop calls=%d running=%v", jail.emergencyCalls, jail.running)
	}

	clean := &gracefulStopJailStub{running: true}
	service.Jail = &cleanStopJailStub{gracefulStopJailStub: clean}
	if err := service.stopLocalJailIfPresent(context.Background(), 140); err != nil || clean.emergencyCalls != 0 {
		t.Fatalf("a clean shutdown needs no emergency stop: calls=%d err=%v", clean.emergencyCalls, err)
	}
}

type cleanStopJailStub struct {
	*gracefulStopJailStub
}

func (s *cleanStopJailStub) ForceStopJail(uint) error {
	s.running = false
	return nil
}
