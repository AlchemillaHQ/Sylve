// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2027 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import "time"

const (
	fsmLegacyCorpusJailPolicy uint = 4001
	fsmLegacyCorpusVMPolicy   uint = 4002
	fsmLegacyCorpusJailGuest  uint = 4101
	fsmLegacyCorpusVMGuest    uint = 4102
)

type fsmLegacyCorpusProtocol05State struct {
	jail         ReplicationPolicy
	jailTargets  []ReplicationPolicyTarget
	jailRevision uint64
	vm           ReplicationPolicy
	vmRevision   uint64
}

func fsmLegacyCorpusTime(value time.Time) *time.Time {
	return &value
}

func fsmLegacyCorpusBool(value bool) *bool {
	return &value
}

func fsmLegacyCorpusUint(value uint64) *uint64 {
	return &value
}

func fsmLegacyCorpusString(value string) *string {
	return &value
}

func fsmLegacyCorpusWaitUntil(b *fsmCorpusBuilder, at time.Time) {
	if gap := at.Sub(b.at()); gap > 0 {
		b.wait(gap)
	}
}

func fsmLegacyCorpusLease(policy ReplicationPolicy, owner string, epoch, version uint64, expires time.Time, reason string) ReplicationLease {
	return ReplicationLease{
		PolicyID: policy.ID, GuestType: policy.GuestType, GuestID: policy.GuestID, OwnerNodeID: owner,
		OwnerEpoch: epoch, Version: version, ExpiresAt: expires, LastReason: reason, LastActor: owner,
	}
}

func fsmLegacyCorpusReadiness(policyID uint, node string, epoch uint64, at time.Time, generation string, datasets int, run string) ReplicationTargetReadinessUpdate {
	return ReplicationTargetReadinessUpdate{
		PolicyID: policyID, NodeID: node, ExpectedOwnerEpoch: epoch, EvaluatedAt: at, Ready: true,
		GenerationID: generation, ManifestHash: generation + "-manifest",
		RequiredDatasetCount: datasets, CompletedDatasetCount: datasets,
		LastVerifiedAt: fsmLegacyCorpusTime(at), ReadyUntil: fsmLegacyCorpusTime(at.Add(45 * time.Minute)),
		TransitionRunID: run,
	}
}

func fsmLegacyCorpusTransition(run, reason, from, to string, epoch uint64, at time.Time) ReplicationPolicyTransition {
	return ReplicationPolicyTransition{
		State: ReplicationTransitionStateDemoting, RunID: run, Reason: reason,
		SourceNodeID: from, TargetNodeID: to, OwnerEpoch: epoch,
		RequestedAt: fsmLegacyCorpusTime(at), OriginalSourceNodeID: from,
	}
}

func fsmLegacyCorpusCompleted(policyID uint, transition ReplicationPolicyTransition, state string, at time.Time) replicationPolicyTransitionUpdate {
	transition.State = state
	transition.CompletedAt = fsmLegacyCorpusTime(at)
	return replicationPolicyTransitionUpdate{PolicyID: policyID, Transition: transition}
}

func fsmLegacyCorpusProtocol05(b *fsmCorpusBuilder) {
	s := &fsmLegacyCorpusProtocol05State{}
	b.add("guest_identity", "claim", GuestIdentityClaimSet{OwnerNodeID: fsmCorpusNodeA, Entries: []GuestIdentityEntry{
		{GuestKind: ReplicationGuestTypeJail, GuestID: fsmLegacyCorpusJailGuest},
	}})
	b.add("guest_identity", "claim", GuestIdentityClaimSet{OwnerNodeID: fsmCorpusNodeC, Entries: []GuestIdentityEntry{
		{GuestKind: ReplicationGuestTypeVM, GuestID: fsmLegacyCorpusVMGuest},
	}})
	fsmLegacyCorpusProtocol05Lifecycle(b, s)
	fsmLegacyCorpusProtocol05PlannedMove(b, s)
	fsmLegacyCorpusProtocol05ForcedMove(b, s)
	fsmLegacyCorpusProtocol05Disable(b, s)
}

func fsmLegacyCorpusProtocol05Lifecycle(b *fsmCorpusBuilder, s *fsmLegacyCorpusProtocol05State) {
	s.jail = ReplicationPolicy{
		ID: fsmLegacyCorpusJailPolicy, Name: "corpus-legacy-jail", Description: "jail 4101 protected on B and C",
		GuestType: ReplicationGuestTypeJail, GuestID: fsmLegacyCorpusJailGuest,
		SourceNodeID: fsmCorpusNodeA, ActiveNodeID: fsmCorpusNodeA, OwnerEpoch: 1,
		SourceMode: ReplicationSourceModeFollowActive, FailbackMode: ReplicationFailbackManual,
		FailoverMode: ReplicationFailoverAutoSafe, CronExpr: "*/15 * * * *",
		CrashRecovery: true, CrashRestartMax: 3, PoolHealthCheck: true, PoolCapacityPct: 90,
		Enabled: true, ProtectionState: ReplicationProtectionStateInitializing,
		NextRunAt: fsmLegacyCorpusTime(b.at().Truncate(15 * time.Minute).Add(15 * time.Minute)),
	}
	s.jailTargets = []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeB, Weight: 100}, {NodeID: fsmCorpusNodeC, Weight: 50}}
	zone := s.jail
	zone.GuestType = "zone"
	b.reject("replication_policy", "create", ReplicationPolicyPayload{Policy: zone, Targets: s.jailTargets})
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
	b.add("replication_lease", "upsert_batch", nil)

	restore := ReplicationGuestOperationAcquire{
		GuestType: ReplicationGuestTypeJail, GuestID: fsmLegacyCorpusJailGuest, Operation: ReplicationGuestOperationRestore,
		Token: "corpus-legacy-restore-4101", OwnerNodeID: fsmCorpusNodeA, TaskID: 4501, AcquiredAt: b.at(),
	}
	b.add("replication_guest_operation", "acquire", restore)
	b.reject("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(s.jail, fsmCorpusNodeA, 1, 4, b.at().Add(30*time.Second), "renew"),
	})
	b.reject("replication_policy", "update", ReplicationPolicyPayload{Policy: s.jail, Targets: s.jailTargets, ExpectedOwnerEpoch: 1})
	b.add("replication_guest_operation", "abort", ReplicationGuestOperationTransition{
		GuestType: ReplicationGuestTypeJail, GuestID: fsmLegacyCorpusJailGuest, Operation: ReplicationGuestOperationRestore,
		Token: restore.Token, OccurredAt: b.at(),
	})

	firstB := fsmLegacyCorpusReadiness(s.jail.ID, fsmCorpusNodeB, 1, b.at(), "corpus-legacy-4101-g1", 2, "")
	b.add("replication_target_readiness", "update", firstB)
	b.add("replication_target_readiness", "update", firstB)
	b.add("replication_target_readiness", "update", fsmLegacyCorpusReadiness(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-legacy-4101-g1", 2, ""))
	b.reject("replication_target_readiness", "update", fsmLegacyCorpusReadiness(s.jail.ID, fsmCorpusNodeB, 1, firstB.EvaluatedAt.Add(-time.Second), "corpus-legacy-4101-g0", 2, ""))
	conflicting := firstB
	conflicting.Ready = false
	conflicting.LastError = "a different assessment at the same instant"
	b.reject("replication_target_readiness", "update", conflicting)
	b.reject("replication_target_readiness", "update", fsmLegacyCorpusReadiness(s.jail.ID, fsmCorpusNodeB, 2, b.at(), "corpus-legacy-4101-g1", 2, ""))
	b.reject("replication_target_readiness", "update", fsmLegacyCorpusReadiness(s.jail.ID, fsmCorpusNodeA, 1, b.at(), "corpus-legacy-4101-g1", 2, ""))

	edited := s.jail
	edited.Description = "jail 4101 protected on B and C, edited by an older build"
	edited.CrashRestartMax = 5
	b.reject("replication_policy", "update", ReplicationPolicyPayload{Policy: edited, Targets: s.jailTargets, ExpectedOwnerEpoch: 2})
	b.add("replication_policy", "update", ReplicationPolicyPayload{Policy: edited, Targets: s.jailTargets, ExpectedOwnerEpoch: 1})
	s.jailRevision++
	s.jailTargets = []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeB, Weight: 100}, {NodeID: fsmCorpusNodeC, Weight: 100}}
	b.add("replication_policy", "update", ReplicationPolicyPayload{Policy: edited, Targets: s.jailTargets, ExpectedOwnerEpoch: 1})
	s.jailRevision++
	s.jail = edited
	recreated := s.jail
	recreated.Description = "jail 4101 saved again through create"
	recreated.CrashRecovery = false
	b.add("replication_policy", "create", ReplicationPolicyPayload{Policy: recreated, Targets: s.jailTargets})
	s.jail = recreated
	b.add("replication_target_readiness", "update", fsmLegacyCorpusReadiness(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-legacy-4101-g4", 2, ""))
}

func fsmLegacyCorpusProtocol05PlannedMove(b *fsmCorpusBuilder, s *fsmLegacyCorpusProtocol05State) {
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
	b.add("replication_policy_schedule", "start", ReplicationRunOperationTransition{
		PolicyID: s.jail.ID, Token: runToken, HolderNodeID: fsmCorpusNodeA, OccurredAt: b.at(),
	})

	runID := "corpus-legacy-move-4001-1"
	transition := fsmLegacyCorpusTransition(runID, "planned_move", fsmCorpusNodeA, fsmCorpusNodeB, 1, b.at())
	transition.OriginalRunning = fsmLegacyCorpusBool(true)
	begin := ReplicationPolicyTransitionBegin{
		PolicyID: s.jail.ID, ExpectedOwnerEpoch: 1, Transition: transition, ProtectionState: ReplicationProtectionStateSuspended,
	}
	idle := begin
	idle.Transition.State = ReplicationTransitionStateNone
	b.reject("replication_policy_transition", "begin", idle)
	b.add("replication_policy_transition", "begin", begin)
	b.add("replication_policy_transition", "begin", begin)
	s.jailRevision++
	competing := begin
	competing.Transition.RunID = "corpus-legacy-move-4001-competing"
	b.reject("replication_policy_transition", "begin", competing)
	b.reject("replication_target_readiness", "update", fsmLegacyCorpusReadiness(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-legacy-4101-g5", 2, ""))
	b.add("replication_target_readiness", "update", fsmLegacyCorpusReadiness(s.jail.ID, fsmCorpusNodeB, 1, b.at(), "corpus-legacy-4101-g5", 2, runID))
	transition.DemotedAt = fsmLegacyCorpusTime(b.at())
	b.add("replication_policy_transition", "update", replicationPolicyTransitionUpdate{PolicyID: s.jail.ID, Transition: transition})
	transition.State = ReplicationTransitionStateCatchup
	transition.CatchupAt = fsmLegacyCorpusTime(b.at())
	b.add("replication_policy_transition", "update", replicationPolicyTransitionUpdate{PolicyID: s.jail.ID, Transition: transition})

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
	wrongOwner := commit
	wrongOwner.ExpectedActiveNodeID = fsmCorpusNodeC
	b.reject("replication_ownership_transition", "commit", wrongOwner)
	b.add("replication_ownership_transition", "commit", commit)
	s.jailRevision++
	b.reject("replication_ownership_transition", "commit", commit)
	s.jail.ActiveNodeID, s.jail.SourceNodeID, s.jail.OwnerEpoch = fsmCorpusNodeB, fsmCorpusNodeB, 2
	s.jailTargets = commit.Targets
	b.add("replication_policy_transition", "update", fsmLegacyCorpusCompleted(s.jail.ID, promoted, ReplicationTransitionStateCompleted, b.at()))
	s.jailRevision++
	b.add("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(s.jail, fsmCorpusNodeA, 1, 6, b.at().Add(30*time.Second), "renew"),
		fsmLegacyCorpusLease(s.jail, fsmCorpusNodeB, 2, 2, b.at().Add(30*time.Second), "renew"),
	})
	b.add("replication_target_readiness", "update", fsmLegacyCorpusReadiness(s.jail.ID, fsmCorpusNodeA, 2, b.at(), "corpus-legacy-4101-g6", 2, ""))
}

func fsmLegacyCorpusProtocol05ForcedMove(b *fsmCorpusBuilder, s *fsmLegacyCorpusProtocol05State) {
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
	b.add("replication_target_readiness", "update", fsmLegacyCorpusReadiness(s.vm.ID, fsmCorpusNodeA, 1, b.at(), "corpus-legacy-4102-g1", 1, ""))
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

	run := "corpus-legacy-force-4002-1"
	forced := fsmLegacyCorpusTransition(run, "owner_lost", fsmCorpusNodeC, fsmCorpusNodeA, 1, b.at())
	forced.AllowUnsafe = true
	forced.TriggerValidationRun = true
	forced.GenerationID, forced.GenerationOwnerEpoch = "corpus-legacy-4102-g1", 1
	forced.GenerationManifest, forced.GenerationRootCount = "corpus-legacy-4102-g1-manifest", 1
	b.add("replication_policy_transition", "begin", ReplicationPolicyTransitionBegin{
		PolicyID: s.vm.ID, ExpectedOwnerEpoch: 1, Transition: forced, ProtectionState: ReplicationProtectionStateSuspended,
	})
	s.vmRevision++
	promoted := forced
	promoted.State = ReplicationTransitionStatePromoting
	promoted.OwnerEpoch = 2
	promoted.PromotedAt = fsmLegacyCorpusTime(b.at().Add(3 * time.Second))
	commit := ReplicationOwnershipTransitionPayload{
		PolicyID: s.vm.ID, ExpectedActiveNodeID: fsmCorpusNodeC, ExpectedOwnerEpoch: 1,
		ExpectedTransitionRunID: run, ActiveNodeID: fsmCorpusNodeA, SourceNodeID: fsmLegacyCorpusString(fsmCorpusNodeA),
		OwnerEpoch: 2, ReplaceTargets: true, Targets: []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeB, Weight: 100}, {NodeID: fsmCorpusNodeC, Weight: 100}},
		Lease:      fsmLegacyCorpusLease(s.vm, fsmCorpusNodeA, 2, 1, b.at().Add(time.Minute), "owner_lost"),
		Transition: promoted, ProtectionState: ReplicationProtectionStateSuspended,
	}
	unexpired := commit
	unexpired.PreviousLeaseExpiresAtOrBefore = fsmLegacyCorpusTime(leaseExpiry.Add(-time.Second))
	b.reject("replication_ownership_transition", "commit", unexpired)
	commit.ExpectedPreviousLeaseVersion = fsmLegacyCorpusUint(2)
	commit.PreviousLeaseExpiresAtOrBefore = fsmLegacyCorpusTime(b.at())
	b.add("replication_ownership_transition", "commit", commit)
	s.vmRevision++

	rolledBack := promoted
	rolledBack.State = ReplicationTransitionStateRollingBack
	rolledBack.SourceNodeID, rolledBack.TargetNodeID = fsmCorpusNodeA, fsmCorpusNodeC
	rolledBack.OwnerEpoch = 3
	rolledBack.Error = "corpus-legacy: A could not start vm 4102"
	b.add("replication_ownership_transition", "commit", ReplicationOwnershipTransitionPayload{
		PolicyID: s.vm.ID, ExpectedActiveNodeID: fsmCorpusNodeA, ExpectedOwnerEpoch: 2,
		ExpectedTransitionRunID: run, ActiveNodeID: fsmCorpusNodeC, SourceNodeID: fsmLegacyCorpusString(fsmCorpusNodeC),
		OwnerEpoch: 3, Lease: fsmLegacyCorpusLease(s.vm, fsmCorpusNodeC, 3, 1, b.at().Add(time.Minute), "rollback"),
		Transition: rolledBack, ProtectionState: ReplicationProtectionStateSuspended,
	})
	s.vmRevision++
	b.add("replication_policy_transition", "update", fsmLegacyCorpusCompleted(s.vm.ID, rolledBack, ReplicationTransitionStateFailed, b.at()))
}

func fsmLegacyCorpusProtocol05Disable(b *fsmCorpusBuilder, s *fsmLegacyCorpusProtocol05State) {
	disabled := s.jail
	disabled.Enabled = false
	disabled.NextRunAt = nil
	b.add("replication_policy", "update", ReplicationPolicyPayload{Policy: disabled, Targets: s.jailTargets, ExpectedOwnerEpoch: 2})
	b.add("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(disabled, fsmCorpusNodeB, 2, 3, b.at().Add(30*time.Second), "renew"),
	})
	b.reject("replication_target_readiness", "update", fsmLegacyCorpusReadiness(s.jail.ID, fsmCorpusNodeA, 2, b.at(), "corpus-legacy-4101-g7", 2, ""))
	enabled := disabled
	enabled.Enabled = true
	enabled.ProtectionState = ReplicationProtectionStateInitializing
	enabled.NextRunAt = fsmLegacyCorpusTime(b.at().Truncate(15 * time.Minute).Add(15 * time.Minute))
	b.add("replication_policy", "create", ReplicationPolicyPayload{Policy: enabled, Targets: s.jailTargets})
	b.add("replication_lease", "upsert_batch", []ReplicationLease{
		fsmLegacyCorpusLease(enabled, fsmCorpusNodeB, 2, 3, b.at().Add(30*time.Second), "acquired"),
	})
}
