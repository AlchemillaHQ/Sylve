// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2027 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import "time"

var fsmLegacyCorpusBuilders = map[int]func(*fsmCorpusBuilder){
	5:  fsmLegacyCorpusProtocol05,
	10: fsmLegacyCorpusReplication,
}

type fsmLegacyCorpusState struct {
	fences       map[string]uint64
	jail         ReplicationPolicy
	jailTargets  []ReplicationPolicyTarget
	jailRevision uint64
	vm           ReplicationPolicy
	vmRevision   uint64
}

type fsmLegacyCorpusMove struct {
	run    string
	begin  ReplicationPolicyTransitionBegin
	commit ReplicationOwnershipTransitionPayload
}

func (s *fsmLegacyCorpusState) fence(b *fsmCorpusBuilder, node, state string) {
	s.fences[node]++
	b.add("cluster_node_fence", "set", NodeFence{
		NodeID: node, Mode: NodeFenceModeSoftware, State: state, Drivers: "ichwd", EffectiveMs: 17000,
		Kernel: "16.0-CURRENT", Generation: s.fences[node],
	})
}

func fsmLegacyCorpusReady(policyID uint, node string, epoch uint64, at time.Time, generation string, datasets int, committed, run string) ReplicationTargetReadinessUpdate {
	update := fsmLegacyCorpusReadiness(policyID, node, epoch, at, generation, datasets, run)
	update.Committed = committed
	return update
}

func fsmLegacyCorpusNotReady(policyID uint, node string, epoch uint64, at time.Time, generation string, required, completed int, lastError, committed string) ReplicationTargetReadinessUpdate {
	return ReplicationTargetReadinessUpdate{
		PolicyID: policyID, NodeID: node, ExpectedOwnerEpoch: epoch, EvaluatedAt: at,
		GenerationID: generation, ManifestHash: generation + "-manifest",
		RequiredDatasetCount: required, CompletedDatasetCount: completed,
		LastError: lastError, Committed: committed,
	}
}

func fsmLegacyCorpusReplication(b *fsmCorpusBuilder) {
	s := &fsmLegacyCorpusState{fences: map[string]uint64{}}
	fsmLegacyCorpusSetup(b, s)
	fsmLegacyCorpusPolicyLifecycle(b, s)
	fsmLegacyCorpusPlannedMove(b, s)
	fsmLegacyCorpusForcedMoves(b, s)
	fsmLegacyCorpusDisable(b, s)
}

func fsmLegacyCorpusSetup(b *fsmCorpusBuilder, s *fsmLegacyCorpusState) {
	for _, node := range []string{fsmCorpusNodeA, fsmCorpusNodeB, fsmCorpusNodeC} {
		s.fence(b, node, NodeFenceStateStandby)
	}
	b.add("guest_identity", "claim", GuestIdentityClaimSet{OwnerNodeID: fsmCorpusNodeA, Entries: []GuestIdentityEntry{
		{GuestKind: ReplicationGuestTypeJail, GuestID: fsmLegacyCorpusJailGuest},
	}})
	b.add("guest_identity", "claim", GuestIdentityClaimSet{OwnerNodeID: fsmCorpusNodeC, Entries: []GuestIdentityEntry{
		{GuestKind: ReplicationGuestTypeVM, GuestID: fsmLegacyCorpusVMGuest},
	}})
}

func fsmLegacyCorpusPolicyLifecycle(b *fsmCorpusBuilder, s *fsmLegacyCorpusState) {
	s.jail = ReplicationPolicy{
		ID: fsmLegacyCorpusJailPolicy, Name: "corpus-legacy-jail", Description: "jail 4101 protected on B and C",
		GuestType: ReplicationGuestTypeJail, GuestID: fsmLegacyCorpusJailGuest,
		SourceNodeID: fsmCorpusNodeA, ActiveNodeID: fsmCorpusNodeA, OwnerEpoch: 1,
		SourceMode: ReplicationSourceModeFollowActive, FailbackMode: ReplicationFailbackManual,
		FailoverMode: ReplicationFailoverAutoSafe, CronExpr: "*/15 * * * *",
		CrashRecovery: true, CrashRestartMax: 3, PoolHealthCheck: true, PoolCapacityPct: 90, PoolDegradedFailover: true,
		Enabled: true, ProtectionState: ReplicationProtectionStateInitializing,
		NextRunAt: fsmLegacyCorpusTime(b.at().Truncate(15 * time.Minute).Add(15 * time.Minute)),
	}
	s.jailTargets = []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeB, Weight: 100}, {NodeID: fsmCorpusNodeC, Weight: 50}}

	zone := s.jail
	zone.GuestType = "zone"
	b.reject("replication_policy", "create", ReplicationPolicyPayload{Policy: zone, Targets: s.jailTargets})
	unowned := s.jail
	unowned.OwnerEpoch = 0
	b.reject("replication_policy", "create", ReplicationPolicyPayload{Policy: unowned, Targets: s.jailTargets})
	b.reject("replication_policy", "create", ReplicationPolicyPayload{Policy: s.jail, Targets: []ReplicationPolicyTarget{
		{NodeID: fsmCorpusNodeB}, {NodeID: " " + fsmCorpusNodeB + " "},
	}})
	b.add("replication_policy", "create", ReplicationPolicyPayload{Policy: s.jail, Targets: s.jailTargets})

	b.reject("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(s.jail, fsmCorpusNodeA, 1, 1, b.at().Add(30*time.Second), "acquired"),
		fsmLegacyCorpusLease(s.jail, fsmCorpusNodeB, 1, 2, b.at().Add(30*time.Second), "renew"),
	})
	b.add("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(s.jail, fsmCorpusNodeA, 1, 1, b.at().Add(30*time.Second), "acquired"),
	})
	b.wait(10 * time.Second)
	missing := s.jail
	missing.ID = 4999
	b.add("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(s.jail, fsmCorpusNodeA, 1, 3, b.at().Add(30*time.Second), "renew"),
		fsmLegacyCorpusLease(missing, fsmCorpusNodeA, 1, 1, b.at().Add(30*time.Second), "renew"),
		fsmLegacyCorpusLease(s.jail, fsmCorpusNodeA, 1, 2, b.at().Add(30*time.Second), "renew"),
	})
	b.add("replication_lease", "upsert_batch", []ReplicationLease{})
	b.add("replication_lease", "upsert_batch", nil)
	wrongGuest := fsmLegacyCorpusLease(s.jail, fsmCorpusNodeA, 1, 4, b.at().Add(30*time.Second), "renew")
	wrongGuest.GuestID = 4999
	b.reject("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(s.jail, fsmCorpusNodeA, 1, 4, b.at().Add(30*time.Second), "renew"),
		wrongGuest,
	})

	restore := ReplicationGuestOperationAcquire{
		GuestType: ReplicationGuestTypeJail, GuestID: fsmLegacyCorpusJailGuest, Operation: ReplicationGuestOperationRestore,
		Token: "corpus-legacy-restore-4101", OwnerNodeID: fsmCorpusNodeA, TaskID: 4501, AcquiredAt: b.at(),
	}
	b.add("replication_guest_operation", "acquire", restore)
	b.reject("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(s.jail, fsmCorpusNodeA, 1, 4, b.at().Add(30*time.Second), "renew"),
	})
	b.reject("replication_policy", "update", ReplicationPolicyPayload{Policy: s.jail, Targets: s.jailTargets, ExpectedOwnerEpoch: 1})
	b.reject("replication_policy", "create", ReplicationPolicyPayload{Policy: s.jail, Targets: s.jailTargets})
	b.add("replication_guest_operation", "abort", ReplicationGuestOperationTransition{
		GuestType: ReplicationGuestTypeJail, GuestID: fsmLegacyCorpusJailGuest, Operation: ReplicationGuestOperationRestore,
		Token: restore.Token, OccurredAt: b.at(),
	})
	b.add("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(s.jail, fsmCorpusNodeA, 1, 4, b.at().Add(30*time.Second), "renew"),
	})

	firstB := fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeB, 1, b.at(), "corpus-legacy-4101-g1", 2, "", "")
	b.add("replication_target_readiness", "update", firstB)
	b.add("replication_target_readiness", "update", firstB)
	b.add("replication_target_readiness", "update", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-legacy-4101-g1", 2, "", ""))
	b.reject("replication_target_readiness", "update", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeB, 1, firstB.EvaluatedAt.Add(-time.Second), "corpus-legacy-4101-g0", 2, "", ""))
	conflicting := firstB
	conflicting.Ready = false
	conflicting.LastError = "a different assessment at the same instant"
	b.reject("replication_target_readiness", "update", conflicting)
	b.reject("replication_target_readiness", "update", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeB, 2, b.at(), "corpus-legacy-4101-g1", 2, "", ""))
	b.reject("replication_target_readiness", "update", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeA, 1, b.at(), "corpus-legacy-4101-g1", 2, "", ""))
	b.reject("replication_target_readiness", "update", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeB, 1, b.at(), "corpus-legacy-4101-g1", 2, "", "corpus-legacy-run-none"))
	b.reject("replication_target_readiness", "update", fsmLegacyCorpusNotReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-legacy-4101-g1", 1, 2, "counts", ""))
	stale := fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-legacy-4101-g1", 2, "", "")
	stale.ReadyUntil = fsmLegacyCorpusTime(stale.EvaluatedAt)
	b.reject("replication_target_readiness", "update", stale)
	ignored := fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-legacy-4101-g2", 2, "", "")
	ignored.Committed = "rewind"
	b.add("replication_target_readiness", "update", ignored)
	rewind := fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-legacy-4101-g2", 2, "", "")
	rewind.Committed = "rewind"
	b.reject("replication_target_readiness", "update_v2", rewind)
	b.add("replication_target_readiness", "update_v2", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeB, 1, b.at(), "corpus-legacy-4101-g2", 2, ReplicationTargetCommittedRecord, ""))
	b.reject("replication_target_readiness", "update_v2", fsmLegacyCorpusNotReady(s.jail.ID, fsmCorpusNodeB, 1, b.at(), "corpus-legacy-4101-g3", 2, 1, "partial", ReplicationTargetCommittedRecord))
	b.add("replication_target_readiness", "update_v2", fsmLegacyCorpusNotReady(s.jail.ID, fsmCorpusNodeB, 1, b.at(),
		"corpus-legacy-4101-g3", 2, 0, "replication_generation_promoting", ReplicationTargetCommittedPromoting))
	b.wait(40 * time.Second)
	b.add("replication_target_readiness", "update_v2", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeB, 1, b.at(), "corpus-legacy-4101-g3", 2, ReplicationTargetCommittedRecord, ""))
	b.add("replication_target_readiness", "update_v3", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-legacy-4101-g3", 2, ReplicationTargetCommittedRecord, ""))
	b.reject("replication_target_readiness", "update", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeC, 1, b.at().Add(-5*time.Second), "corpus-legacy-4101-g3", 2, "", ""))
	b.add("replication_target_readiness", "update", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-legacy-4101-g3", 2, "", ""))
	b.add("replication_target_readiness", "update_v3", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeC, 1, b.at().Add(-2*time.Second), "corpus-legacy-4101-g3", 2, "", ""))

	edited := s.jail
	edited.Description = "jail 4101 protected on B and C, edited by an older build"
	edited.CrashRestartMax = 5
	edited.PoolCapacityPct = 85
	b.reject("replication_policy", "update", ReplicationPolicyPayload{Policy: edited, Targets: s.jailTargets})
	b.reject("replication_policy", "update", ReplicationPolicyPayload{Policy: edited, Targets: s.jailTargets, ExpectedOwnerEpoch: 2})
	moved := edited
	moved.GuestID = 4999
	b.reject("replication_policy", "update", ReplicationPolicyPayload{Policy: moved, Targets: s.jailTargets, ExpectedOwnerEpoch: 1})
	b.reject("replication_policy", "update", ReplicationPolicyPayload{Policy: edited, ExpectedOwnerEpoch: 1, Targets: []ReplicationPolicyTarget{
		{NodeID: fsmCorpusNodeB, RequiredDatasetCount: 1, CompletedDatasetCount: 2},
	}})
	b.add("replication_policy", "update", ReplicationPolicyPayload{Policy: edited, Targets: s.jailTargets, ExpectedOwnerEpoch: 1})
	s.jailRevision++
	s.jailTargets = []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeB, Weight: 100}, {NodeID: fsmCorpusNodeC, Weight: 100}}
	b.add("replication_policy", "update", ReplicationPolicyPayload{Policy: edited, Targets: s.jailTargets, ExpectedOwnerEpoch: 1})
	s.jailRevision++
	s.jail = edited

	recreated := s.jail
	recreated.Description = "jail 4101 saved again through create by an older build"
	recreated.PoolDegradedFailover = false
	b.add("replication_policy", "create", ReplicationPolicyPayload{Policy: recreated, Targets: s.jailTargets})
	s.jail = recreated
	b.add("replication_target_readiness", "update", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-legacy-4101-g4", 2, "", ""))
}

func fsmLegacyCorpusPlannedMove(b *fsmCorpusBuilder, s *fsmLegacyCorpusState) {
	occurrence := *s.jail.NextRunAt
	fsmLegacyCorpusWaitUntil(b, occurrence)
	runToken := "corpus-legacy-run-4001-1"
	b.add("replication_policy_schedule", "decide", ReplicationPolicyScheduleDecision{
		PolicyID: s.jail.ID, ExpectedScheduleRevision: s.jailRevision, ExpectedOwnerEpoch: 1,
		ExpectedNextRunAt: fsmLegacyCorpusTime(occurrence), NextRunAt: fsmLegacyCorpusTime(occurrence.Add(15 * time.Minute)),
		DecidedAt: b.at(), ClaimToken: runToken, HolderNodeID: fsmCorpusNodeA, Scheduled: true,
		OccurrenceAt: fsmLegacyCorpusTime(occurrence), PublishAfter: fsmLegacyCorpusTime(b.at()),
	})
	s.jailRevision++
	s.jail.NextRunAt = fsmLegacyCorpusTime(occurrence.Add(15 * time.Minute))
	b.add("replication_policy_schedule", "start", ReplicationRunOperationTransition{
		PolicyID: s.jail.ID, Token: runToken, HolderNodeID: fsmCorpusNodeA, OccurredAt: b.at(),
	})

	runID := "corpus-legacy-move-4001-1"
	transition := fsmLegacyCorpusTransition(runID, "planned_move", fsmCorpusNodeA, fsmCorpusNodeB, 1, b.at())
	transition.OriginalRunning = fsmLegacyCorpusBool(true)
	begin := ReplicationPolicyTransitionBegin{
		PolicyID: s.jail.ID, ExpectedOwnerEpoch: 1, Transition: transition, ProtectionState: ReplicationProtectionStateSuspended,
	}
	unfenced := begin
	unfenced.ExpectedOwnerEpoch = 0
	b.reject("replication_policy_transition", "begin", unfenced)
	idle := begin
	idle.Transition.State = ReplicationTransitionStateNone
	b.reject("replication_policy_transition", "begin", idle)
	drifted := begin
	drifted.Transition.OwnerEpoch = 2
	b.reject("replication_policy_transition", "begin", drifted)
	unprotected := begin
	unprotected.ProtectionState = ReplicationProtectionStateUnprotected
	b.reject("replication_policy_transition", "begin", unprotected)
	b.add("replication_policy_transition", "begin", begin)
	b.add("replication_policy_transition", "begin", begin)
	s.jailRevision++
	competing := begin
	competing.Transition.RunID = "corpus-legacy-move-4001-competing"
	b.reject("replication_policy_transition", "begin", competing)
	retargeted := begin
	retargeted.Transition.TargetNodeID = fsmCorpusNodeC
	b.reject("replication_policy_transition", "begin", retargeted)

	b.reject("replication_policy", "update", ReplicationPolicyPayload{Policy: s.jail, Targets: s.jailTargets, ExpectedOwnerEpoch: 1})
	b.reject("replication_policy", "create", ReplicationPolicyPayload{Policy: s.jail, Targets: s.jailTargets})
	b.reject("replication_target_readiness", "update", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-legacy-4101-g5", 2, "", ""))
	b.reject("replication_target_readiness", "update_v2", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-legacy-4101-g5", 2, ReplicationTargetCommittedRecord, runID))
	b.add("replication_target_readiness", "update_v2", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeB, 1, b.at(), "corpus-legacy-4101-g5", 2, ReplicationTargetCommittedRecord, runID))

	transition.DemotedAt = fsmLegacyCorpusTime(b.at())
	b.add("replication_policy_transition", "update", replicationPolicyTransitionUpdate{PolicyID: s.jail.ID, Transition: transition})
	transition.State = ReplicationTransitionStateCatchup
	transition.CatchupAt = fsmLegacyCorpusTime(b.at())
	b.add("replication_policy_transition", "update", replicationPolicyTransitionUpdate{PolicyID: s.jail.ID, Transition: transition})
	b.add("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(s.jail, fsmCorpusNodeA, 1, 5, b.at().Add(30*time.Second), "renew"),
	})

	promoted := transition
	promoted.State = ReplicationTransitionStatePromoting
	promoted.OwnerEpoch = 2
	promoted.PromotedAt = fsmLegacyCorpusTime(b.at())
	commit := ReplicationOwnershipTransitionPayload{
		PolicyID: s.jail.ID, ExpectedActiveNodeID: fsmCorpusNodeA, ExpectedOwnerEpoch: 1,
		ExpectedTransitionRunID: runID, ActiveNodeID: fsmCorpusNodeB,
		SourceNodeID: fsmLegacyCorpusString(fsmCorpusNodeB), OwnerEpoch: 2, ReplaceTargets: true,
		Targets:    []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeA, Weight: 100}, {NodeID: fsmCorpusNodeC, Weight: 100}},
		Lease:      fsmLegacyCorpusLease(s.jail, fsmCorpusNodeB, 2, 1, b.at().Add(30*time.Second), "planned_move"),
		Transition: promoted, ProtectionState: ReplicationProtectionStateSuspended,
	}
	skipped := commit
	skipped.OwnerEpoch = 3
	skipped.Transition.OwnerEpoch = 3
	b.reject("replication_ownership_transition", "commit", skipped)
	wrongOwner := commit
	wrongOwner.ExpectedActiveNodeID = fsmCorpusNodeC
	b.reject("replication_ownership_transition", "commit", wrongOwner)
	staleLease := commit
	staleLease.Lease = fsmLegacyCorpusLease(s.jail, fsmCorpusNodeA, 2, 1, b.at().Add(30*time.Second), "planned_move")
	b.reject("replication_ownership_transition", "commit", staleLease)
	selfTarget := commit
	selfTarget.Targets = []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeB}, {NodeID: fsmCorpusNodeC}}
	b.reject("replication_ownership_transition", "commit", selfTarget)
	foreignRun := commit
	foreignRun.ExpectedTransitionRunID = "corpus-legacy-move-4001-other"
	foreignRun.Transition.RunID = foreignRun.ExpectedTransitionRunID
	b.reject("replication_ownership_transition", "commit", foreignRun)
	b.add("replication_ownership_transition", "commit", commit)
	s.jailRevision++
	b.reject("replication_ownership_transition", "commit", commit)
	s.jail.ActiveNodeID, s.jail.SourceNodeID, s.jail.OwnerEpoch = fsmCorpusNodeB, fsmCorpusNodeB, 2
	s.jailTargets = commit.Targets

	b.reject("replication_target_readiness", "update", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeA, 1, b.at(), "corpus-legacy-4101-g6", 2, "", ""))
	b.add("replication_policy_transition", "update", fsmLegacyCorpusCompleted(s.jail.ID, promoted, ReplicationTransitionStateCompleted, b.at()))
	s.jailRevision++
	b.add("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(s.jail, fsmCorpusNodeA, 1, 6, b.at().Add(30*time.Second), "renew"),
		fsmLegacyCorpusLease(s.jail, fsmCorpusNodeB, 2, 2, b.at().Add(30*time.Second), "renew"),
	})
	b.add("replication_target_readiness", "update", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeA, 2, b.at(), "corpus-legacy-4101-g6", 2, "", ""))
	b.add("replication_target_readiness", "update_v2", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeC, 2, b.at(), "corpus-legacy-4101-g6", 2, ReplicationTargetCommittedRecord, ""))
}

func fsmLegacyCorpusForcedMove(b *fsmCorpusBuilder, s *fsmLegacyCorpusState, run, from, to string, epoch uint64, generation string, targets []string) fsmLegacyCorpusMove {
	transition := fsmLegacyCorpusTransition(run, "owner_lost", from, to, epoch, b.at())
	transition.AllowUnsafe = true
	transition.TriggerValidationRun = true
	transition.GenerationID = generation
	transition.GenerationOwnerEpoch = epoch
	transition.GenerationManifest = generation + "-manifest"
	transition.GenerationRootCount = 1
	promoted := transition
	promoted.State = ReplicationTransitionStatePromoting
	promoted.OwnerEpoch = epoch + 1
	promoted.PromotedAt = fsmLegacyCorpusTime(b.at().Add(3 * time.Second))
	replacements := make([]ReplicationPolicyTarget, 0, len(targets))
	for _, node := range targets {
		replacements = append(replacements, ReplicationPolicyTarget{NodeID: node, Weight: 100})
	}
	return fsmLegacyCorpusMove{
		run: run,
		begin: ReplicationPolicyTransitionBegin{
			PolicyID: s.vm.ID, ExpectedOwnerEpoch: epoch, Transition: transition, ProtectionState: ReplicationProtectionStateSuspended,
		},
		commit: ReplicationOwnershipTransitionPayload{
			PolicyID: s.vm.ID, ExpectedActiveNodeID: from, ExpectedOwnerEpoch: epoch,
			ExpectedTransitionRunID: run, ActiveNodeID: to, SourceNodeID: fsmLegacyCorpusString(to),
			OwnerEpoch: epoch + 1, ReplaceTargets: true, Targets: replacements,
			Lease:      fsmLegacyCorpusLease(s.vm, to, epoch+1, 1, b.at().Add(time.Minute), "owner_lost"),
			Transition: promoted, ProtectionState: ReplicationProtectionStateSuspended,
		},
	}
}

func fsmLegacyCorpusForcedMoves(b *fsmCorpusBuilder, s *fsmLegacyCorpusState) {
	next := b.at().Truncate(5 * time.Minute).Add(5 * time.Minute)
	s.vm = ReplicationPolicy{
		ID: fsmLegacyCorpusVMPolicy, Name: "corpus-legacy-vm", Description: "vm 4102 with forced failover",
		GuestType: ReplicationGuestTypeVM, GuestID: fsmLegacyCorpusVMGuest,
		SourceNodeID: fsmCorpusNodeC, ActiveNodeID: fsmCorpusNodeC, OwnerEpoch: 1,
		SourceMode: ReplicationSourceModeFollowActive, FailbackMode: ReplicationFailbackManual,
		FailoverMode: ReplicationFailoverAutoForce, CronExpr: "*/5 * * * *",
		CrashRecovery: true, CrashRestartMax: 3, PoolHealthCheck: true, PoolCapacityPct: 90,
		Enabled: true, ProtectionState: ReplicationProtectionStateInitializing, NextRunAt: fsmLegacyCorpusTime(next),
	}
	b.add("replication_policy", "create", ReplicationPolicyPayload{Policy: s.vm, Targets: []ReplicationPolicyTarget{
		{NodeID: fsmCorpusNodeA, Weight: 100}, {NodeID: fsmCorpusNodeB, Weight: 100},
	}})
	b.add("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(s.vm, fsmCorpusNodeC, 1, 1, b.at().Add(30*time.Second), "acquired"),
	})
	b.add("replication_target_readiness", "update_v2", fsmLegacyCorpusReady(s.vm.ID, fsmCorpusNodeA, 1, b.at(), "corpus-legacy-4102-g1", 1, ReplicationTargetCommittedRecord, ""))
	b.add("replication_target_readiness", "update", fsmLegacyCorpusReady(s.vm.ID, fsmCorpusNodeB, 1, b.at(), "corpus-legacy-4102-g1", 1, "", ""))

	fsmLegacyCorpusWaitUntil(b, next)
	runToken := "corpus-legacy-run-4002-1"
	b.add("replication_policy_schedule", "decide", ReplicationPolicyScheduleDecision{
		PolicyID: s.vm.ID, ExpectedScheduleRevision: s.vmRevision, ExpectedOwnerEpoch: 1,
		ExpectedNextRunAt: fsmLegacyCorpusTime(next), NextRunAt: fsmLegacyCorpusTime(next.Add(5 * time.Minute)),
		DecidedAt: b.at(), ClaimToken: runToken, HolderNodeID: fsmCorpusNodeC, Scheduled: true,
		OccurrenceAt: fsmLegacyCorpusTime(next), PublishAfter: fsmLegacyCorpusTime(b.at()),
	})
	s.vmRevision++
	b.add("replication_policy_schedule", "start", ReplicationRunOperationTransition{
		PolicyID: s.vm.ID, Token: runToken, HolderNodeID: fsmCorpusNodeC, OccurredAt: b.at(),
	})
	leaseExpiry := b.at().Add(30 * time.Second)
	b.add("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(s.vm, fsmCorpusNodeC, 1, 2, leaseExpiry, "renew"),
	})
	b.wait(2 * time.Minute)

	first := fsmLegacyCorpusForcedMove(b, s, "corpus-legacy-force-4002-1", fsmCorpusNodeC, fsmCorpusNodeA, 1,
		"corpus-legacy-4102-g1", []string{fsmCorpusNodeB, fsmCorpusNodeC})
	incomplete := first.begin
	incomplete.Transition.GenerationRootCount = 0
	b.reject("replication_policy_transition", "begin", incomplete)
	b.add("replication_policy_transition", "begin", first.begin)
	s.vmRevision++
	regenerated := first.commit
	regenerated.Transition.GenerationID = "corpus-legacy-4102-g0"
	b.reject("replication_ownership_transition", "commit_v2", regenerated)
	unexpired := first.commit
	unexpired.PreviousLeaseExpiresAtOrBefore = fsmLegacyCorpusTime(leaseExpiry.Add(-time.Second))
	b.reject("replication_ownership_transition", "commit_v2", unexpired)
	changedVersion := first.commit
	changedVersion.ExpectedPreviousLeaseVersion = fsmLegacyCorpusUint(1)
	b.reject("replication_ownership_transition", "commit_v2", changedVersion)
	first.commit.ExpectedPreviousLeaseVersion = fsmLegacyCorpusUint(2)
	first.commit.PreviousLeaseExpiresAtOrBefore = fsmLegacyCorpusTime(b.at())
	b.add("replication_ownership_transition", "commit_v2", first.commit)
	s.vmRevision++
	s.vm.ActiveNodeID, s.vm.SourceNodeID, s.vm.OwnerEpoch = fsmCorpusNodeA, fsmCorpusNodeA, 2
	b.add("replication_policy_transition", "update", fsmLegacyCorpusCompleted(s.vm.ID, first.commit.Transition, ReplicationTransitionStateCompleted, b.at()))
	s.vmRevision++

	b.add("replication_target_readiness", "update_v2", fsmLegacyCorpusReady(s.vm.ID, fsmCorpusNodeB, 2, b.at(), "corpus-legacy-4102-g2", 1, ReplicationTargetCommittedRecord, ""))
	b.add("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(s.vm, fsmCorpusNodeA, 2, 2, b.at().Add(30*time.Second), "renew"),
	})
	b.wait(2 * time.Minute)
	second := fsmLegacyCorpusForcedMove(b, s, "corpus-legacy-force-4002-2", fsmCorpusNodeA, fsmCorpusNodeB, 2,
		"corpus-legacy-4102-g2", []string{fsmCorpusNodeA, fsmCorpusNodeC})
	b.add("replication_policy_transition", "begin", second.begin)
	s.vmRevision++
	b.reject("replication_ownership_transition", "commit_v3", second.commit)
	confirmed := second.commit
	confirmed.OwnerOffConfirmed = true
	s.fence(b, fsmCorpusNodeA, NodeFenceStateArmed)
	b.add("replication_ownership_transition", "commit_v3", second.commit)
	s.vmRevision++
	b.reject("replication_ownership_transition", "commit_v3", confirmed)
	s.vm.ActiveNodeID, s.vm.SourceNodeID, s.vm.OwnerEpoch = fsmCorpusNodeB, fsmCorpusNodeB, 3

	rolledBack := second.commit.Transition
	rolledBack.State = ReplicationTransitionStateRollingBack
	rolledBack.SourceNodeID, rolledBack.TargetNodeID = fsmCorpusNodeB, fsmCorpusNodeA
	rolledBack.OwnerEpoch = 4
	rolledBack.Error = "corpus-legacy: B could not start vm 4102"
	rollback := ReplicationOwnershipTransitionPayload{
		PolicyID: s.vm.ID, ExpectedActiveNodeID: fsmCorpusNodeB, ExpectedOwnerEpoch: 3,
		ExpectedTransitionRunID: second.run, ActiveNodeID: fsmCorpusNodeA,
		SourceNodeID: fsmLegacyCorpusString(fsmCorpusNodeA), OwnerEpoch: 4,
		Lease:      fsmLegacyCorpusLease(s.vm, fsmCorpusNodeA, 4, 1, b.at().Add(time.Minute), "rollback"),
		Transition: rolledBack, ProtectionState: ReplicationProtectionStateSuspended,
	}
	wrongDirection := rollback
	wrongDirection.Transition.SourceNodeID, wrongDirection.Transition.TargetNodeID = fsmCorpusNodeA, fsmCorpusNodeB
	b.reject("replication_ownership_transition", "commit", wrongDirection)
	b.add("replication_ownership_transition", "commit", rollback)
	s.vmRevision++
	s.vm.ActiveNodeID, s.vm.SourceNodeID, s.vm.OwnerEpoch = fsmCorpusNodeA, fsmCorpusNodeA, 4
	b.add("replication_policy_transition", "update", fsmLegacyCorpusCompleted(s.vm.ID, rolledBack, ReplicationTransitionStateFailed, b.at()))
	s.vmRevision++
	b.add("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(s.vm, fsmCorpusNodeB, 3, 2, b.at().Add(30*time.Second), "late_renew"),
		fsmLegacyCorpusLease(s.vm, fsmCorpusNodeA, 4, 2, b.at().Add(30*time.Second), "renew"),
	})
	s.fence(b, fsmCorpusNodeA, NodeFenceStateStandby)
}

func fsmLegacyCorpusDisable(b *fsmCorpusBuilder, s *fsmLegacyCorpusState) {
	disabled := s.jail
	disabled.Enabled = false
	disabled.NextRunAt = nil
	b.add("replication_policy", "update", ReplicationPolicyPayload{Policy: disabled, Targets: s.jailTargets, ExpectedOwnerEpoch: 2})
	s.jailRevision++
	b.add("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(disabled, fsmCorpusNodeB, 2, 3, b.at().Add(30*time.Second), "renew"),
	})
	b.reject("replication_target_readiness", "update", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeA, 2, b.at(), "corpus-legacy-4101-g7", 2, "", ""))
	b.reject("replication_policy_transition", "begin", ReplicationPolicyTransitionBegin{
		PolicyID: s.jail.ID, ExpectedOwnerEpoch: 2,
		Transition: fsmLegacyCorpusTransition("corpus-legacy-move-4001-2", "planned_move", fsmCorpusNodeB, fsmCorpusNodeA, 2, b.at()),
	})

	enabled := disabled
	enabled.Enabled = true
	enabled.ProtectionState = ReplicationProtectionStateInitializing
	enabled.NextRunAt = fsmLegacyCorpusTime(b.at().Truncate(15 * time.Minute).Add(15 * time.Minute))
	b.add("replication_policy", "create", ReplicationPolicyPayload{Policy: enabled, Targets: s.jailTargets})
	s.jail = enabled
	b.add("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(s.jail, fsmCorpusNodeB, 2, 3, b.at().Add(30*time.Second), "acquired"),
	})
	b.add("replication_target_readiness", "update", fsmLegacyCorpusReady(s.jail.ID, fsmCorpusNodeA, 2, b.at(), "corpus-legacy-4101-g7", 2, "", ""))
}
