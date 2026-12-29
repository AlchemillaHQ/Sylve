// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	jailServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/jail"
	libvirtServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/libvirt"
	clusterService "github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/alchemillahq/sylve/internal/testutil"
)

type failingReplicationVMMetadataWriter struct {
	libvirtServiceInterfaces.LibvirtServiceInterface
	calls int
	rid   uint
	err   error
}

type replicationJailMetadataWriter struct {
	jailServiceInterfaces.JailServiceInterface
	calls int
	ctid  uint
	err   error
}

func (s *replicationJailMetadataWriter) WriteJailJSON(ctid uint) error {
	s.calls++
	s.ctid = ctid
	return s.err
}

func (s *failingReplicationVMMetadataWriter) WriteVMJson(rid uint) error {
	s.calls++
	s.rid = rid
	return s.err
}

func readyReplicationTarget(nodeID, generation string, epoch uint64, verifiedAt, readyUntil time.Time, weight int) clusterModels.ReplicationPolicyTarget {
	return clusterModels.ReplicationPolicyTarget{
		NodeID:                nodeID,
		Weight:                weight,
		Ready:                 true,
		GenerationID:          generation,
		OwnerEpoch:            epoch,
		ManifestHash:          "manifest-" + generation,
		RequiredDatasetCount:  2,
		CompletedDatasetCount: 2,
		LastVerifiedAt:        &verifiedAt,
		ReadyUntil:            &readyUntil,
	}
}

func TestUnsupportedVMStorageInvalidatesPriorTargetReadiness(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t,
		&clusterModels.ReplicationPolicy{},
		&clusterModels.ReplicationPolicyTarget{},
	)
	now := time.Now().UTC().Add(-time.Hour)
	readyUntil := now.Add(2 * time.Hour)
	policy := clusterModels.ReplicationPolicy{
		ID: 81, Name: "legacy-filesystem", GuestType: clusterModels.ReplicationGuestTypeVM,
		GuestID: 8101, SourceNodeID: "node-a", ActiveNodeID: "node-a", OwnerEpoch: 3,
		Enabled: true, ProtectionState: clusterModels.ReplicationProtectionStateArmed,
	}
	if err := db.Create(&policy).Error; err != nil {
		t.Fatalf("create policy: %v", err)
	}
	policy.Targets = []clusterModels.ReplicationPolicyTarget{
		readyReplicationTarget("node-b", "generation-81", policy.OwnerEpoch, now, readyUntil, 100),
	}
	policy.Targets[0].PolicyID = policy.ID
	if err := db.Create(&policy.Targets).Error; err != nil {
		t.Fatalf("create ready target: %v", err)
	}

	svc := &Service{DB: db, Cluster: newTestClusterService(db, "")}
	svc.setReplicationRuntimeClock(&fakeReplicationRuntimeClock{now: time.Now().UTC().Add(time.Hour)})
	if err := svc.invalidateReplicationPolicyTargetReadiness(
		&policy, errReplicationVMFilesystemStorageUnsupported,
	); err != nil {
		t.Fatalf("invalidate readiness: %v", err)
	}

	var target clusterModels.ReplicationPolicyTarget
	if err := db.Where("policy_id = ? AND node_id = ?", policy.ID, "node-b").First(&target).Error; err != nil {
		t.Fatalf("reload target: %v", err)
	}
	if target.Ready || target.LastError != errReplicationVMFilesystemStorageUnsupported.Error() {
		t.Fatalf("stale target readiness survived: ready=%v error=%q", target.Ready, target.LastError)
	}
	var updated clusterModels.ReplicationPolicy
	if err := db.First(&updated, policy.ID).Error; err != nil {
		t.Fatalf("reload policy: %v", err)
	}
	if updated.ProtectionState != clusterModels.ReplicationProtectionStateDegraded {
		t.Fatalf("protection state=%q, want degraded", updated.ProtectionState)
	}
}

func TestReplicationRunMetadataRefreshFailureInvalidatesReadinessBeforeDiscovery(t *testing.T) {
	database := newZeltaServiceTestDB(
		t,
		&clusterModels.ReplicationPolicy{},
		&clusterModels.ReplicationPolicyTarget{},
	)
	writerErr := errors.New("vm.json disk full")
	writer := &failingReplicationVMMetadataWriter{err: writerErr}
	service := newTestZeltaService(database)
	service.Cluster = clusterService.NewClusterService(database, nil, nil).(*clusterService.Service)
	service.VM = writer
	policy := clusterModels.ReplicationPolicy{
		ID: 804, Name: "dirty-metadata", GuestType: clusterModels.ReplicationGuestTypeVM,
		GuestID: 110, OwnerEpoch: 3, Enabled: true,
	}
	if err := database.Create(&policy).Error; err != nil {
		t.Fatalf("create policy: %v", err)
	}
	target := clusterModels.ReplicationPolicyTarget{
		PolicyID: policy.ID, NodeID: "hera", OwnerEpoch: policy.OwnerEpoch,
		Ready: true, GenerationID: "old-generation", ManifestHash: "old-manifest",
		RequiredDatasetCount: 1, CompletedDatasetCount: 1,
	}
	if err := database.Create(&target).Error; err != nil {
		t.Fatalf("create target: %v", err)
	}
	policy.Targets = []clusterModels.ReplicationPolicyTarget{target}

	err := service.refreshReplicationSourceMetadataForRun(&policy)
	if !errors.Is(err, writerErr) || !strings.Contains(err.Error(), "replication_vm_metadata_refresh_failed") {
		t.Fatalf("metadata refresh failure was not propagated: %v", err)
	}
	if writer.calls != 1 || writer.rid != policy.GuestID {
		t.Fatalf("unexpected vm.json refresh calls=%d rid=%d", writer.calls, writer.rid)
	}
	var reloaded clusterModels.ReplicationPolicyTarget
	if err := database.First(&reloaded, target.ID).Error; err != nil {
		t.Fatalf("reload target: %v", err)
	}
	if reloaded.Ready || !strings.Contains(reloaded.LastError, "replication_vm_metadata_refresh_failed") {
		t.Fatalf("dirty vm.json left target ready: %+v", reloaded)
	}
}

func TestRefreshGuestMetadataIncludesJails(t *testing.T) {
	writer := &replicationJailMetadataWriter{}
	service := &Service{Jail: writer}
	if err := service.refreshGuestMetadata(clusterModels.ReplicationGuestTypeJail, 117); err != nil {
		t.Fatalf("refresh jail metadata: %v", err)
	}
	if writer.calls != 1 || writer.ctid != 117 {
		t.Fatalf("unexpected jail.json refresh calls=%d ctid=%d", writer.calls, writer.ctid)
	}
}

func TestNextReplicationLeaseVersionIsMonotonicAcrossClockRegression(t *testing.T) {
	now := time.Unix(100, 0).UTC()
	clockVersion := uint64(now.UnixNano())

	got, err := nextReplicationLeaseVersion(now, clockVersion+50)
	if err != nil {
		t.Fatal(err)
	}
	if got != clockVersion+51 {
		t.Fatalf("version = %d, want %d", got, clockVersion+51)
	}

	if _, err := nextReplicationLeaseVersion(now, math.MaxUint64); err == nil {
		t.Fatal("expected exhausted lease version to fail")
	}
}

func TestForceFailoverSelectionRequiresCompleteGenerationAndUsesFreshest(t *testing.T) {
	now := time.Unix(2_000_000_000, 0).UTC()
	s := &Service{}
	s.setReplicationRuntimeClock(&fakeReplicationRuntimeClock{now: now})
	older := now.Add(-2 * time.Hour)
	newer := now.Add(-time.Hour)
	expired := now.Add(-time.Minute)
	policy := &clusterModels.ReplicationPolicy{
		OwnerEpoch: 4,
		Targets: []clusterModels.ReplicationPolicyTarget{
			readyReplicationTarget("node-old", "old", 4, older, expired, 500),
			readyReplicationTarget("node-new", "new", 4, newer, expired, 10),
			{NodeID: "node-partial", Weight: 1000, Ready: true, OwnerEpoch: 4, RequiredDatasetCount: 2, CompletedDatasetCount: 1},
		},
	}
	nodes := map[string]clusterModels.ClusterNode{
		"node-old":     {NodeUUID: "node-old", Status: "online"},
		"node-new":     {NodeUUID: "node-new", Status: "online"},
		"node-partial": {NodeUUID: "node-partial", Status: "online"},
	}

	got, err := s.selectFailoverTargetWithReadiness(policy, "owner", nodes, true, true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "node-new" {
		t.Fatalf("selected %q, want freshest complete node-new", got)
	}

	if _, err := s.selectFailoverTargetWithReadiness(policy, "owner", nodes, true, false); err == nil {
		t.Fatal("expected safe freshness gate to reject expired generations")
	}
}

func TestReplicationTargetGenerationRequiresWholeManifest(t *testing.T) {
	now := time.Now().UTC()
	target := readyReplicationTarget("node-b", "g1", 7, now, now.Add(time.Hour), 100)
	if !replicationTargetEligibleForPromotion(&target, 7, now, false) {
		t.Fatal("complete fresh target should be eligible")
	}
	target.CompletedDatasetCount = 1
	if replicationTargetEligibleForPromotion(&target, 7, now, true) {
		t.Fatal("force mode must not accept a partial multi-dataset generation")
	}
}

func TestRotatedReplicationTargetsInvalidateOldReadiness(t *testing.T) {
	now := time.Now().UTC()
	policy := &clusterModels.ReplicationPolicy{
		ID: 9,
		Targets: []clusterModels.ReplicationPolicyTarget{
			readyReplicationTarget("node-b", "g1", 2, now, now.Add(time.Hour), 200),
			readyReplicationTarget("node-c", "g1", 2, now, now.Add(time.Hour), 100),
		},
	}
	rotated := rotatedReplicationPolicyTargets(policy, "node-a", "node-b", 3)
	if len(rotated) != 2 {
		t.Fatalf("rotated target count = %d, want 2", len(rotated))
	}
	for _, target := range rotated {
		if target.NodeID == "node-b" {
			t.Fatal("new owner must not remain a replication target")
		}
		if target.Ready || target.OwnerEpoch != 3 || target.LastError != "awaiting_post_transition_validation" {
			t.Fatalf("target readiness was not invalidated: %+v", target)
		}
	}
}

func TestReplicationManifestHashBindsEveryRootAndEpoch(t *testing.T) {
	manifest := []ReplicationSnapshotManifestEntry{
		{SourceDataset: "pool-a/vm/1", SnapshotName: "ha_g1", SnapshotGUID: "11"},
		{SourceDataset: "pool-b/vm/1", SnapshotName: "ha_g1", SnapshotGUID: "22"},
	}
	first := replicationSnapshotManifestHash(1, 3, "g1", manifest)
	second := replicationSnapshotManifestHash(1, 3, "g1", manifest)
	if first == "" || first != second {
		t.Fatalf("manifest hash is not deterministic: %q vs %q", first, second)
	}
	changed := append([]ReplicationSnapshotManifestEntry{}, manifest...)
	changed[1].SnapshotGUID = "23"
	if first == replicationSnapshotManifestHash(1, 3, "g1", changed) {
		t.Fatal("manifest hash did not bind the second dataset GUID")
	}
	if first == replicationSnapshotManifestHash(1, 4, "g1", manifest) {
		t.Fatal("manifest hash did not bind the owner epoch")
	}
}

func TestReplicationGenerationSnapshotNameBoundsLongIDs(t *testing.T) {
	const policyID = uint(987654321)
	name, err := replicationGenerationSnapshotName(
		policyID,
		"replication-987654321-"+strings.Repeat("a", 106),
	)
	if err != nil {
		t.Fatal(err)
	}
	ownership, owned := parseReplicationPolicySnapshotOwnership(name)
	if len(name) > 128 || !owned || ownership.PolicyID != policyID || ownership.Kind != "replication" {
		t.Fatalf("invalid bounded snapshot name %q", name)
	}
	if strings.HasPrefix(name, haSnapPrefix) && !strings.HasPrefix(name, "ha_replication-987654321-") {
		t.Fatalf("shortened snapshot lost policy ownership: %q", name)
	}
	if len(ownership.Suffix) != 32 {
		t.Fatalf("shortened suffix=%q, want 32 hex characters", ownership.Suffix)
	}

	catchupName, err := replicationGenerationSnapshotName(
		policyID,
		"catchup-987654321-"+strings.Repeat("b", 110),
	)
	if err != nil {
		t.Fatal(err)
	}
	catchupOwnership, owned := parseReplicationPolicySnapshotOwnership(catchupName)
	if !owned || catchupOwnership.PolicyID != policyID || catchupOwnership.Kind != "catchup" ||
		len(catchupName) > 128 {
		t.Fatalf("invalid bounded catch-up snapshot name %q", catchupName)
	}

	opaqueName, err := replicationGenerationSnapshotName(policyID, strings.Repeat("c", 128))
	if err != nil {
		t.Fatal(err)
	}
	opaqueOwnership, owned := parseReplicationPolicySnapshotOwnership(opaqueName)
	if !owned || opaqueOwnership.PolicyID != policyID || opaqueOwnership.Kind != "replication" ||
		strings.HasPrefix(opaqueName, "ha_") && !strings.HasPrefix(opaqueName, "ha_replication-987654321-") {
		t.Fatalf("opaque generation lost ownership in %q", opaqueName)
	}
}

func TestReplicationCatchupGenerationIDIsStableAndPolicyAddressable(t *testing.T) {
	const policyID = uint(77)
	first, err := replicationCatchupGenerationID(policyID, "failover-77-token")
	if err != nil {
		t.Fatal(err)
	}
	second, err := replicationCatchupGenerationID(policyID, "failover-77-token")
	if err != nil || first != second {
		t.Fatalf("catch-up generation is not stable: first=%q second=%q err=%v", first, second, err)
	}
	name, err := replicationGenerationSnapshotName(policyID, first)
	if err != nil {
		t.Fatal(err)
	}
	ownership, owned := parseReplicationPolicySnapshotOwnership(name)
	if !owned || ownership.PolicyID != policyID || ownership.Kind != "catchup" {
		t.Fatalf("catch-up generation snapshot ownership=%+v owned=%t name=%q", ownership, owned, name)
	}

	longRunID := strings.Repeat("r", 128)
	shortened, err := replicationCatchupGenerationID(policyID, longRunID)
	if err != nil || len(shortened) > 128 || !strings.HasPrefix(shortened, "catchup-77-") {
		t.Fatalf("bounded catch-up generation=%q err=%v", shortened, err)
	}
}

func TestBindReplicationTransitionGenerationAcceptsCanonicalAndLegacyCatchup(t *testing.T) {
	const (
		policyID = uint(77)
		epoch    = uint64(5)
		runID    = "failover-77-token"
	)
	canonical, err := replicationCatchupGenerationID(policyID, runID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, tc := range []struct {
		name       string
		generation string
		wantErr    bool
	}{
		{name: "canonical catch-up", generation: canonical},
		{name: "legacy exact transition run", generation: runID},
		{name: "unrelated generation", generation: "catchup-77-other-run", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policy := &clusterModels.ReplicationPolicy{
				ID: policyID, OwnerEpoch: epoch,
				Targets: []clusterModels.ReplicationPolicyTarget{
					readyReplicationTarget("node-b", tc.generation, epoch, now, now.Add(time.Hour), 100),
				},
			}
			transition := &clusterModels.ReplicationPolicyTransition{RunID: runID}
			err := bindReplicationTransitionGenerationEvidence(policy, "node-b", transition, true)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "generation_run_mismatch") {
					t.Fatalf("unrelated generation error=%v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("bind generation evidence: %v", err)
			}
			if transition.GenerationID != tc.generation {
				t.Fatalf("bound generation=%q, want %q", transition.GenerationID, tc.generation)
			}
		})
	}
}

func TestReplicationLifecycleBlocksRunsAndNewTransitions(t *testing.T) {
	policy := &clusterModels.ReplicationPolicy{
		Enabled:         true,
		ProtectionState: clusterModels.ReplicationProtectionStateDeleting,
		TransitionState: clusterModels.ReplicationTransitionStateCompleted,
	}
	if replicationPolicyAllowsRuns(policy) || replicationPolicyAcceptsNewTransition(policy) {
		t.Fatal("deleting policy must reject runs and ownership transitions")
	}
	policy.ProtectionState = clusterModels.ReplicationProtectionStateDegraded
	if !replicationPolicyAllowsRuns(policy) || !replicationPolicyAcceptsNewTransition(policy) {
		t.Fatal("degraded terminal policy should remain runnable and movable")
	}
	policy.TransitionState = clusterModels.ReplicationTransitionStateRollingBack
	if replicationPolicyAllowsRuns(policy) || replicationPolicyAcceptsNewTransition(policy) {
		t.Fatal("rolling-back policy must remain durably locked")
	}
}

func TestReplicationLineagePathsAreNeverActiveGuestRoots(t *testing.T) {
	for _, dataset := range []string{
		"zroot/sylve/virtual-machines/100_gen-run-a",
		"zroot/sylve/virtual-machines/100_previous-run-a",
		"tank/sylve/jails/42_gen-run-b/root",
	} {
		if !isReplicationLineageDatasetPath(dataset) {
			t.Fatalf("lineage path was accepted as active: %s", dataset)
		}
	}
	for _, dataset := range []string{
		"zroot/sylve/virtual-machines/100",
		"tank/sylve/jails/42",
		"fast_gen-pool/sylve/virtual-machines/100",
		"tank/sylve/jails/archive_gen-data/42",
	} {
		if isReplicationLineageDatasetPath(dataset) {
			t.Fatalf("active root was classified as lineage: %s", dataset)
		}
	}
}

func TestReplicationLeaseRenewalEligibilityPreservesOnlyAuthoritativeOwner(t *testing.T) {
	policy := &clusterModels.ReplicationPolicy{
		ID:              1,
		Enabled:         true,
		ActiveNodeID:    "node-a",
		OwnerEpoch:      3,
		TransitionState: clusterModels.ReplicationTransitionStateDemoting,
	}
	if !replicationPolicyAllowsLeaseRenewal(policy) {
		t.Fatal("safe demotion must retain the previous owner's lease for rollback")
	}
	policy.TransitionAllowUnsafe = true
	if replicationPolicyAllowsLeaseRenewal(policy) {
		t.Fatal("unsafe demotion must allow the unreachable owner's lease to expire")
	}
	policy.TransitionState = clusterModels.ReplicationTransitionStatePromoting
	if !replicationPolicyAllowsLeaseRenewal(policy) {
		t.Fatal("the committed target lease must renew while promotion is recovering")
	}
	policy.ProtectionState = clusterModels.ReplicationProtectionStateDeleting
	if !replicationPolicyAllowsLeaseRenewal(policy) {
		t.Fatal("deletion must retain authority until cleanup has acknowledged")
	}
	policy.Enabled = false
	if replicationPolicyAllowsLeaseRenewal(policy) {
		t.Fatal("disabled policies do not own a renewable protection lease")
	}
}

func TestOwnershipCommitErrorIsReconciledFromPolicyAndLease(t *testing.T) {
	policy := &clusterModels.ReplicationPolicy{
		ActiveNodeID:         "node-b",
		OwnerEpoch:           8,
		TransitionRunID:      "run-1",
		TransitionState:      clusterModels.ReplicationTransitionStatePromoting,
		TransitionOwnerEpoch: 8,
	}
	lease := &clusterModels.ReplicationLease{OwnerNodeID: "node-b", OwnerEpoch: 8}
	if got := classifyReplicationOwnershipCommit(policy, lease, "node-a", "node-b", 7, 8, "run-1"); got != replicationOwnershipCommitApplied {
		t.Fatalf("committed state classified as %v", got)
	}

	policy.ActiveNodeID = "node-a"
	policy.OwnerEpoch = 7
	policy.TransitionState = clusterModels.ReplicationTransitionStateCatchup
	if got := classifyReplicationOwnershipCommit(policy, lease, "node-a", "node-b", 7, 8, "run-1"); got != replicationOwnershipCommitNotApplied {
		t.Fatalf("unchanged predecessor classified as %v", got)
	}

	policy.TransitionState = clusterModels.ReplicationTransitionStateFailed
	if got := classifyReplicationOwnershipCommit(policy, lease, "node-a", "node-b", 7, 8, "run-1"); got != replicationOwnershipCommitAmbiguous {
		t.Fatalf("terminal/mixed state classified as %v", got)
	}
}

func TestForceCutoverMarginCoversSupervisedRestartAndColdFence(t *testing.T) {
	const supervisedRestartDelay = 5 * time.Second
	requiredMargin := supervisedRestartDelay + replicationProcessFenceTimeout
	if replicationLeaseExpirySafetyMargin <= requiredMargin {
		t.Fatalf(
			"force cutover margin %s must exceed restart and cold-fence window %s",
			replicationLeaseExpirySafetyMargin,
			requiredMargin,
		)
	}
}

func TestReplicationLeaseAuthorityRequiresPostStartVersion(t *testing.T) {
	start := time.Date(2026, time.July, 11, 8, 0, 0, 0, time.UTC)
	clock := &fakeReplicationRuntimeClock{now: start}
	service := &Service{}
	service.setReplicationRuntimeClock(clock)
	lease := &clusterModels.ReplicationLease{
		PolicyID: 7, OwnerNodeID: "node-a", OwnerEpoch: 9,
		Version: 40, ExpiresAt: start.Add(100 * 365 * 24 * time.Hour),
	}

	if service.observeReplicationLeaseAuthority(7, "node-a", 9, lease) {
		t.Fatal("startup lease version granted authority")
	}
	if service.observeReplicationLeaseAuthority(7, "node-a", 9, lease) {
		t.Fatal("repeated startup lease version granted authority")
	}
	lease.Version = 41
	lease.ExpiresAt = start.Add(-100 * 365 * 24 * time.Hour)
	if !service.observeReplicationLeaseAuthority(7, "node-a", 9, lease) {
		t.Fatal("newer lease version did not grant authority")
	}
}

func TestReplicationLeaseAuthorityRepeatedVersionDoesNotExtendDeadline(t *testing.T) {
	start := time.Date(2026, time.July, 11, 9, 0, 0, 0, time.UTC)
	clock := &fakeReplicationRuntimeClock{now: start}
	service := &Service{}
	service.setReplicationRuntimeClock(clock)
	lease := &clusterModels.ReplicationLease{PolicyID: 8, OwnerNodeID: "node-a", OwnerEpoch: 3, Version: 10}

	if service.observeReplicationLeaseAuthority(8, "node-a", 3, lease) {
		t.Fatal("baseline version granted authority")
	}
	lease.Version = 11
	if !service.observeReplicationLeaseAuthority(8, "node-a", 3, lease) {
		t.Fatal("advanced version did not grant authority")
	}
	service.replicationFenceMu.Lock()
	deadline := service.replicationLeaseAuthorities[8].authorityDeadline
	service.replicationFenceMu.Unlock()

	clock.Sleep(replicationLeaseTTL - time.Second)
	if !service.observeReplicationLeaseAuthority(8, "node-a", 3, lease) {
		t.Fatal("authority expired before its local deadline")
	}
	service.replicationFenceMu.Lock()
	repeatedDeadline := service.replicationLeaseAuthorities[8].authorityDeadline
	service.replicationFenceMu.Unlock()
	if !repeatedDeadline.Equal(deadline) {
		t.Fatalf("repeated version extended deadline: got %s want %s", repeatedDeadline, deadline)
	}

	clock.Sleep(time.Second)
	if service.observeReplicationLeaseAuthority(8, "node-a", 3, lease) {
		t.Fatal("repeated version revived expired authority")
	}
	lease.Version = 12
	if !service.observeReplicationLeaseAuthority(8, "node-a", 3, lease) {
		t.Fatal("new version did not refresh expired authority")
	}
}

func TestReplicationLeaseAuthorityDelayedOrUnavailableStateFailsClosed(t *testing.T) {
	start := time.Date(2026, time.July, 11, 10, 0, 0, 0, time.UTC)
	service := &Service{}
	service.setReplicationRuntimeClock(&fakeReplicationRuntimeClock{now: start})
	lease := &clusterModels.ReplicationLease{PolicyID: 9, OwnerNodeID: "node-a", OwnerEpoch: 4, Version: 20}

	if service.observeReplicationLeaseAuthority(9, "node-a", 4, lease) {
		t.Fatal("baseline version granted authority")
	}
	lease.Version = 22
	if !service.observeReplicationLeaseAuthority(9, "node-a", 4, lease) {
		t.Fatal("newer version did not grant authority")
	}
	lease.Version = 21
	if service.observeReplicationLeaseAuthority(9, "node-a", 4, lease) {
		t.Fatal("delayed older version retained authority")
	}
	lease.Version = 22
	if service.observeReplicationLeaseAuthority(9, "node-a", 4, lease) {
		t.Fatal("last accepted version restored invalidated authority")
	}
	lease.Version = 23
	if !service.observeReplicationLeaseAuthority(9, "node-a", 4, lease) {
		t.Fatal("fresh version did not restore authority")
	}
	service.invalidateAllReplicationLeaseAuthorities()
	if service.observeReplicationLeaseAuthority(9, "node-a", 4, lease) {
		t.Fatal("cached version restored authority after local state became unavailable")
	}
	lease.Version = 24
	if !service.observeReplicationLeaseAuthority(9, "node-a", 4, lease) {
		t.Fatal("post-failure version did not restore authority")
	}
}

func TestDurableReplicationFenceObservationDoesNotRestoreAuthority(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())
	want := map[uint]replicationFenceObservation{
		7: {
			Policy: clusterModels.ReplicationPolicy{
				ID: 7, GuestType: clusterModels.ReplicationGuestTypeVM, GuestID: 700,
				ActiveNodeID: "node-a", OwnerEpoch: 3, Enabled: true,
			},
		},
	}
	if err := persistDurableReplicationFenceObservations(want); err != nil {
		t.Fatalf("persist observations: %v", err)
	}
	got, err := loadDurableReplicationFenceObservations()
	if err != nil {
		t.Fatalf("load observations: %v", err)
	}
	observation, ok := got[7]
	if !ok || observation.Policy.GuestID != 700 {
		t.Fatalf("observation mismatch: %+v", got)
	}

	service := &Service{}
	service.replaceReplicationFenceCache(got)
	lease := &clusterModels.ReplicationLease{PolicyID: 7, OwnerNodeID: "node-a", OwnerEpoch: 3, Version: 50}
	if service.observeReplicationLeaseAuthority(7, "node-a", 3, lease) {
		t.Fatal("durable observation restored process-local authority")
	}
}

func completeReplicationTarget(nodeID string, epoch uint64) clusterModels.ReplicationPolicyTarget {
	now := time.Now().UTC()
	readyUntil := now.Add(time.Hour)
	return clusterModels.ReplicationPolicyTarget{
		NodeID: nodeID, Ready: true, OwnerEpoch: epoch, GenerationID: "gen-1", ManifestHash: "hash",
		RequiredDatasetCount: 1, CompletedDatasetCount: 1, LastVerifiedAt: &now, ReadyUntil: &readyUntil,
	}
}

func TestReplicationOwnerRunsUnfencedOnlyWhileNothingIsPromotable(t *testing.T) {
	dataPath := t.TempDir()
	t.Setenv("SYLVE_DATA_PATH", dataPath)
	policy := &clusterModels.ReplicationPolicy{
		ID: 7, ActiveNodeID: "node-a", OwnerEpoch: 2,
		Targets: []clusterModels.ReplicationPolicyTarget{{NodeID: "node-b"}},
	}
	service := &Service{}
	if !service.replicationOwnerMayRunUnfenced(policy) {
		t.Fatal("a new policy's owner was fenced")
	}
	policy.Targets[0] = completeReplicationTarget("node-b", 1)
	if !service.replicationOwnerMayRunUnfenced(policy) {
		t.Fatal("a generation from an earlier epoch made the policy promotable")
	}
	policy.Targets[0] = completeReplicationTarget("node-b", 2)
	if service.replicationOwnerMayRunUnfenced(policy) {
		t.Fatal("ran unfenced with a promotable target")
	}

	policy.Targets[0] = clusterModels.ReplicationPolicyTarget{NodeID: "node-b"}
	lease := &clusterModels.ReplicationLease{PolicyID: 7, OwnerNodeID: "node-a", OwnerEpoch: 2, Version: 10}
	service.observeReplicationLeaseAuthority(7, "node-a", 2, lease)
	lease.Version = 11
	if !service.observeReplicationLeaseAuthority(7, "node-a", 2, lease) {
		t.Fatal("renewal did not grant authority")
	}
	for name, s := range map[string]*Service{"running": service, "restarted": {}} {
		if s.replicationOwnerMayRunUnfenced(policy) {
			t.Fatalf("%s: ran unfenced at an epoch it held authority at", name)
		}
	}
	policy.OwnerEpoch = 3
	if !(&Service{}).replicationOwnerMayRunUnfenced(policy) {
		t.Fatal("authority at an earlier epoch fenced the new one")
	}

	if err := os.WriteFile(filepath.Join(dataPath, replicationAuthorityEpochFile), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if (&Service{}).replicationOwnerMayRunUnfenced(policy) {
		t.Fatal("an unreadable authority record did not count as held")
	}
}

type recordingFenceGuestDriver struct {
	disposableReplicationGuestDriver
	fenced  []uint
	retired []bool
}

func (d *recordingFenceGuestDriver) selfFence(_ context.Context, policyID uint, _ uint, _, _, _ string, retire bool) {
	d.fenced = append(d.fenced, policyID)
	d.retired = append(d.retired, retire)
}

func TestSelfFenceLeavesANewPolicysGuestRunning(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())
	db := newZeltaServiceTestDB(t,
		&clusterModels.ReplicationPolicy{}, &clusterModels.ReplicationPolicyTarget{},
		&clusterModels.ReplicationLease{}, &clusterModels.ReplicationGuestOperation{}, &vmModels.VM{},
	)
	const guestID = 9901
	if err := db.Create(&vmModels.VM{RID: guestID, Name: "protected"}).Error; err != nil {
		t.Fatal(err)
	}
	policy := clusterModels.ReplicationPolicy{
		ID: 71, Name: "new", GuestType: clusterModels.ReplicationGuestTypeVM, GuestID: guestID,
		SourceNodeID: "node-a", ActiveNodeID: "node-a", OwnerEpoch: 1, Enabled: true,
		ProtectionState: clusterModels.ReplicationProtectionStateInitializing,
		Targets:         []clusterModels.ReplicationPolicyTarget{{NodeID: "node-b"}},
	}
	if err := db.Create(&policy).Error; err != nil {
		t.Fatal(err)
	}
	service := newTestZeltaService(db)
	service.Cluster = newTestClusterService(db, "node-a")
	driver := &recordingFenceGuestDriver{}
	service.replicationGuestDriverFactory = func(string) (replicationGuestDriver, error) { return driver, nil }

	_ = service.selfFenceExpiredLeasesForLocalNode(t.Context(), "node-a")
	if len(driver.fenced) != 0 {
		t.Fatalf("a new policy's guest was fenced: %v", driver.fenced)
	}

	target := completeReplicationTarget("node-b", 1)
	if err := db.Model(&clusterModels.ReplicationPolicyTarget{}).Where("policy_id = ?", policy.ID).
		Updates(&target).Error; err != nil {
		t.Fatal(err)
	}
	_ = service.selfFenceExpiredLeasesForLocalNode(t.Context(), "node-a")
	if len(driver.fenced) != 1 {
		t.Fatalf("a promotable policy without a lease wasn't fenced: %v", driver.fenced)
	}
}

func TestSelfFenceUnfencesTheOwnersGuestOnceItsPolicyIsDeleted(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())
	db := newZeltaServiceTestDB(t,
		&clusterModels.ReplicationPolicy{}, &clusterModels.ReplicationPolicyTarget{},
		&clusterModels.ReplicationLease{}, &clusterModels.ReplicationGuestOperation{}, &vmModels.VM{},
	)
	policy := func(id uint, owner string, enabled bool) clusterModels.ReplicationPolicy {
		return clusterModels.ReplicationPolicy{
			ID: id, Name: "p", GuestType: clusterModels.ReplicationGuestTypeVM, GuestID: 9900 + id,
			SourceNodeID: owner, ActiveNodeID: owner, OwnerEpoch: 1, Enabled: enabled,
			ProtectionState: clusterModels.ReplicationProtectionStateInitializing,
			Targets:         []clusterModels.ReplicationPolicyTarget{{NodeID: "node-c"}},
		}
	}
	deleted, foreign, disabled, live := policy(81, "node-a", true), policy(82, "node-b", true),
		policy(83, "node-a", false), policy(84, "node-a", true)
	for _, kept := range []*clusterModels.ReplicationPolicy{&disabled, &live} {
		if err := db.Create(kept).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Model(&disabled).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}

	service := newTestZeltaService(db)
	service.Cluster = newTestClusterService(db, "node-a")
	service.replicationGuestDriverFactory = func(string) (replicationGuestDriver, error) {
		return &recordingFenceGuestDriver{}, nil
	}
	service.replaceReplicationFenceCache(map[uint]replicationFenceObservation{
		81: {Policy: deleted}, 82: {Policy: foreign}, 83: {Policy: disabled}, 84: {Policy: live},
	})
	var unfenced []uint
	failure := errors.New("zfs busy")
	service.replicationGuestUnfencer = func(_ context.Context, policy *clusterModels.ReplicationPolicy) error {
		unfenced = append(unfenced, policy.ID)
		return failure
	}

	err := service.selfFenceExpiredLeasesForLocalNode(t.Context(), "node-a")
	if !errors.Is(err, failure) || len(unfenced) != 1 || unfenced[0] != 81 {
		t.Fatalf("first pass unfenced %v, err %v", unfenced, err)
	}
	if _, kept := service.snapshotReplicationFenceCache()[81]; !kept {
		t.Fatal("a failed unfence wasn't kept for a retry")
	}

	failure = nil
	_ = service.selfFenceExpiredLeasesForLocalNode(t.Context(), "node-a")
	if len(unfenced) != 2 || unfenced[1] != 81 {
		t.Fatalf("the retry unfenced %v", unfenced)
	}
	if _, kept := service.snapshotReplicationFenceCache()[81]; kept {
		t.Fatal("an unfenced deleted policy stayed observed")
	}

	_ = service.selfFenceExpiredLeasesForLocalNode(t.Context(), "node-a")
	if len(unfenced) != 2 {
		t.Fatalf("a finished unfence ran again: %v", unfenced)
	}
}

func TestSelfFenceKeepsTheOldOwnersRecordUntilTheMoveCompletes(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())
	db := newZeltaServiceTestDB(t,
		&clusterModels.ReplicationPolicy{}, &clusterModels.ReplicationPolicyTarget{},
		&clusterModels.ReplicationLease{}, &clusterModels.ReplicationGuestOperation{}, &vmModels.VM{},
	)
	const guestID = 9902
	if err := db.Create(&vmModels.VM{RID: guestID, Name: "moving"}).Error; err != nil {
		t.Fatal(err)
	}
	policy := clusterModels.ReplicationPolicy{
		ID: 72, Name: "moving", GuestType: clusterModels.ReplicationGuestTypeVM, GuestID: guestID,
		SourceNodeID: "node-b", ActiveNodeID: "node-b", OwnerEpoch: 2, Enabled: true,
		TransitionState: clusterModels.ReplicationTransitionStatePromoting,
		Targets:         []clusterModels.ReplicationPolicyTarget{{NodeID: "node-a"}},
	}
	if err := db.Create(&policy).Error; err != nil {
		t.Fatal(err)
	}
	service := newTestZeltaService(db)
	service.Cluster = newTestClusterService(db, "node-a")
	driver := &recordingFenceGuestDriver{}
	service.replicationGuestDriverFactory = func(string) (replicationGuestDriver, error) { return driver, nil }

	_ = service.selfFenceExpiredLeasesForLocalNode(t.Context(), "node-a")
	if len(driver.retired) != 1 || driver.retired[0] {
		t.Fatalf("the old owner must stay fenced but keep its record while promoting: %v", driver.retired)
	}
	if err := db.Model(&clusterModels.ReplicationPolicy{}).Where("id = ?", policy.ID).
		Update("transition_state", clusterModels.ReplicationTransitionStateCompleted).Error; err != nil {
		t.Fatal(err)
	}
	_ = service.selfFenceExpiredLeasesForLocalNode(t.Context(), "node-a")
	if len(driver.retired) != 2 || !driver.retired[1] {
		t.Fatalf("once the move completes the old owner retires its record: %v", driver.retired)
	}
}
