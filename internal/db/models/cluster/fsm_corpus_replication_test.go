// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"strings"
	"time"
)

const (
	fsmCorpusReplicationJailPolicy     uint = 3001
	fsmCorpusReplicationVMPolicy       uint = 3002
	fsmCorpusReplicationMigratedPolicy uint = 3003
	fsmCorpusReplicationJailGuest      uint = 3101
	fsmCorpusReplicationVMGuest        uint = 3102
	fsmCorpusReplicationMigratedGuest  uint = 3103
)

type fsmCorpusReplicationState struct {
	fences       map[string]uint64
	target       BackupTarget
	daily        BackupJob
	legacy       BackupJob
	vmJob        BackupJob
	jail         ReplicationPolicy
	jailRevision uint64
	jailNext     time.Time
	vm           ReplicationPolicy
	vmRevision   uint64
	migrated     ReplicationPolicy
}

func fsmCorpusReplicationTime(value time.Time) *time.Time {
	return &value
}

func fsmCorpusReplicationBool(value bool) *bool {
	return &value
}

func fsmCorpusReplicationUint(value uint64) *uint64 {
	return &value
}

func fsmCorpusReplicationString(value string) *string {
	return &value
}

func fsmCorpusReplicationWaitUntil(b *fsmCorpusBuilder, at time.Time) {
	if gap := at.Sub(b.at()); gap > 0 {
		b.wait(gap)
	}
}

func (s *fsmCorpusReplicationState) fence(b *fsmCorpusBuilder, node, mode, state string) {
	s.fences[node]++
	drivers := "ichwd"
	if mode == NodeFenceModeHardware {
		drivers = "ipmi"
	}
	b.add("cluster_node_fence", "set", NodeFence{
		NodeID: node, Mode: mode, State: state, Drivers: drivers, EffectiveMs: 17000,
		Kernel: "16.0-CURRENT", Generation: s.fences[node],
	})
}

func fsmCorpusReplicationLease(policy ReplicationPolicy, owner string, epoch, version uint64, expires time.Time, reason string) ReplicationLease {
	return ReplicationLease{
		PolicyID: policy.ID, GuestType: policy.GuestType, GuestID: policy.GuestID, OwnerNodeID: owner,
		OwnerEpoch: epoch, Version: version, ExpiresAt: expires, LastReason: reason, LastActor: owner,
	}
}

func fsmCorpusReplicationReady(policyID uint, node string, epoch uint64, at time.Time, generation string, datasets int, committed, run string) ReplicationTargetReadinessUpdate {
	return ReplicationTargetReadinessUpdate{
		PolicyID: policyID, NodeID: node, ExpectedOwnerEpoch: epoch, EvaluatedAt: at, Ready: true,
		GenerationID: generation, ManifestHash: generation + "-manifest",
		RequiredDatasetCount: datasets, CompletedDatasetCount: datasets,
		LastVerifiedAt: fsmCorpusReplicationTime(at), ReadyUntil: fsmCorpusReplicationTime(at.Add(45 * time.Minute)),
		TransitionRunID: run, Committed: committed,
	}
}

func fsmCorpusReplicationNotReady(policyID uint, node string, epoch uint64, at time.Time, generation string, required, completed int, lastError, committed string) ReplicationTargetReadinessUpdate {
	update := ReplicationTargetReadinessUpdate{
		PolicyID: policyID, NodeID: node, ExpectedOwnerEpoch: epoch, EvaluatedAt: at,
		GenerationID: generation, RequiredDatasetCount: required, CompletedDatasetCount: completed,
		LastError: lastError, Committed: committed,
	}
	if generation != "" {
		update.ManifestHash = generation + "-manifest"
	}
	return update
}

func fsmCorpusReplicationEvent(id uint, policy ReplicationPolicy, run, status, message, source, target string, at time.Time) ReplicationTransitionEvent {
	policyID := policy.ID
	return ReplicationTransitionEvent{
		ID: id, PolicyID: &policyID, TransitionRunID: run, EventType: "failover", Status: status,
		Message: message, SourceNodeID: source, TargetNodeID: target, GuestType: policy.GuestType,
		GuestID: policy.GuestID, StartedAt: at, CreatedAt: at, UpdatedAt: at,
	}
}

func fsmCorpusReplicationWithGeneration(transition ReplicationPolicyTransition, generation string, epoch uint64, roots int) ReplicationPolicyTransition {
	transition.GenerationID = generation
	transition.GenerationOwnerEpoch = epoch
	transition.GenerationManifest = generation + "-manifest"
	transition.GenerationRootCount = roots
	return transition
}

func fsmCorpusReplicationPlanItem(job BackupJob) BackupJobRunnerRebindPlanItem {
	return BackupJobRunnerRebindPlanItem{
		JobID: job.ID, ExpectedRunnerID: job.RunnerNodeID, ExpectedFingerprint: BackupJobConfigurationFingerprint(&job),
	}
}

func fsmCorpusReplicationCompleted(transition ReplicationPolicyTransition, at time.Time) replicationPolicyTransitionUpdate {
	transition.State = ReplicationTransitionStateCompleted
	transition.CompletedAt = fsmCorpusReplicationTime(at)
	return replicationPolicyTransitionUpdate{Transition: transition}
}

func fsmCorpusReplication(b *fsmCorpusBuilder) {
	s := &fsmCorpusReplicationState{fences: map[string]uint64{}}
	fsmCorpusReplicationSetup(b, s)
	fsmCorpusReplicationLifecycle(b, s)
	fsmCorpusReplicationSafeMove(b, s)
	fsmCorpusReplicationHA(b, s)
	fsmCorpusReplicationFailedFailover(b, s)
	fsmCorpusReplicationGuestOperations(b, s)
	fsmCorpusReplicationMigration(b, s)
	fsmCorpusReplicationForcedRecovery(b, s)
	fsmCorpusReplicationDeletion(b, s)
}

func fsmCorpusReplicationSetup(b *fsmCorpusBuilder, s *fsmCorpusReplicationState) {
	s.fence(b, fsmCorpusNodeA, NodeFenceModeSoftware, NodeFenceStateStandby)
	s.fence(b, fsmCorpusNodeB, NodeFenceModeHardware, NodeFenceStateStandby)
	s.fence(b, fsmCorpusNodeC, NodeFenceModeSoftware, NodeFenceStateStandby)

	b.add("guest_identity", "claim", GuestIdentityClaimSet{OwnerNodeID: fsmCorpusNodeA, Entries: []GuestIdentityEntry{
		{GuestKind: ReplicationGuestTypeJail, GuestID: fsmCorpusReplicationJailGuest},
		{GuestKind: ReplicationGuestTypeVM, GuestID: fsmCorpusReplicationMigratedGuest},
	}})
	b.add("guest_identity", "claim", GuestIdentityClaimSet{OwnerNodeID: fsmCorpusNodeC, Entries: []GuestIdentityEntry{
		{GuestKind: ReplicationGuestTypeVM, GuestID: fsmCorpusReplicationVMGuest},
	}})

	s.target = BackupTarget{
		ID: 3201, Name: "corpus-rep-target", SSHHost: "backup@203.0.113.40", SSHPort: 22,
		SSHKey: "corpus-rep-login-key", BackupRoot: "tank/corpus-rep", Description: "replication corpus target", Enabled: true,
	}
	b.add("backup_target", "create_v3", fsmCorpusBackupsCreate(s.target, fsmCorpusBackupsHostKey(b, 0x31), b.at()))

	nightly := b.at().Truncate(24 * time.Hour).Add(27 * time.Hour)
	s.daily = BackupJob{
		ID: 3211, Name: "corpus-rep-jail-daily", TargetID: s.target.ID, RunnerNodeID: fsmCorpusNodeA,
		Mode: BackupJobModeJail, SourceDataset: "tank/sylve/jails/3101", JailRootDataset: "tank/sylve/jails/3101",
		DestSuffix: "jails/3101/daily", PruneKeepLast: 7, PruneTarget: true, Recursive: true,
		CronExpr: "0 3 * * *", Enabled: true, NextRunAt: fsmCorpusReplicationTime(nightly),
	}
	s.legacy = BackupJob{
		ID: 3212, Name: "corpus-rep-jail-legacy", TargetID: s.target.ID, RunnerNodeID: fsmCorpusNodeA,
		Mode: BackupJobModeJail, SourceDataset: "tank/sylve/jails/3101", JailRootDataset: "tank/sylve/jails/3101",
		DestSuffix: "jails/3101/legacy", PruneKeepLast: 3, CronExpr: "30 3 * * *", Enabled: true,
		NextRunAt: fsmCorpusReplicationTime(nightly.Add(30 * time.Minute)),
	}
	s.vmJob = BackupJob{
		ID: 3213, Name: "corpus-rep-vm-nightly", TargetID: s.target.ID, RunnerNodeID: fsmCorpusNodeA,
		Mode: BackupJobModeVM, SourceDataset: "tank/sylve/virtual-machines/3103", DestSuffix: "virtual-machines/3103",
		PruneKeepGenerations: 3, StopBeforeBackup: true, IncludeImages: true, Recursive: true,
		CronExpr: "0 4 * * *", Enabled: true, NextRunAt: fsmCorpusReplicationTime(nightly.Add(time.Hour)),
	}
	jailFence := BackupJobPlacementFence{GuestType: ReplicationGuestTypeJail, GuestID: fsmCorpusReplicationJailGuest, RunnerNodeID: fsmCorpusNodeA}
	vmFence := BackupJobPlacementFence{GuestType: ReplicationGuestTypeVM, GuestID: fsmCorpusReplicationMigratedGuest, RunnerNodeID: fsmCorpusNodeA}
	b.add("backup_job", "create", BackupJobCommandPayload{Job: s.daily, PlacementFence: &jailFence})
	b.add("backup_job", "create", BackupJobCommandPayload{Job: s.legacy, PlacementFence: &jailFence})
	b.add("backup_job", "create", BackupJobCommandPayload{Job: s.vmJob, PlacementFence: &vmFence})
}

func fsmCorpusReplicationLifecycle(b *fsmCorpusBuilder, s *fsmCorpusReplicationState) {
	start := b.at()
	s.jailNext = start.Truncate(15 * time.Minute).Add(15 * time.Minute)
	s.jail = ReplicationPolicy{
		ID: fsmCorpusReplicationJailPolicy, Name: "corpus-rep-jail", Description: "jail 3101 protected on B and C",
		GuestType: ReplicationGuestTypeJail, GuestID: fsmCorpusReplicationJailGuest,
		SourceNodeID: fsmCorpusNodeA, ActiveNodeID: fsmCorpusNodeA, OwnerEpoch: 1,
		SourceMode: ReplicationSourceModeFollowActive, FailbackMode: ReplicationFailbackManual,
		FailoverMode: ReplicationFailoverAutoSafe, CronExpr: "*/15 * * * *",
		CrashRecovery: true, CrashRestartMax: 3, PoolHealthCheck: true, PoolCapacityPct: 90,
		Enabled: true, ProtectionState: ReplicationProtectionStateInitializing,
		NextRunAt: fsmCorpusReplicationTime(s.jailNext),
	}
	targets := []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeB, Weight: 100}, {NodeID: fsmCorpusNodeC, Weight: 50}}

	zone := s.jail
	zone.GuestType = "zone"
	b.reject("replication_policy", "create_v2", ReplicationPolicyPayload{Policy: zone, Targets: targets})
	unowned := s.jail
	unowned.OwnerEpoch = 0
	b.reject("replication_policy", "create_v2", ReplicationPolicyPayload{Policy: unowned, Targets: targets})
	b.reject("replication_policy", "create_v2", ReplicationPolicyPayload{Policy: s.jail, Targets: []ReplicationPolicyTarget{
		{NodeID: fsmCorpusNodeB}, {NodeID: " " + fsmCorpusNodeB + " "},
	}})
	b.add("replication_policy", "create_v2", ReplicationPolicyPayload{Policy: s.jail, Targets: targets})

	b.reject("replication_lease", "upsert", fsmCorpusReplicationLease(s.jail, fsmCorpusNodeB, 1, 1, b.at().Add(30*time.Second), "renew"))
	b.reject("replication_lease", "upsert", fsmCorpusReplicationLease(s.jail, fsmCorpusNodeA, 2, 1, b.at().Add(30*time.Second), "renew"))
	wrongGuest := fsmCorpusReplicationLease(s.jail, fsmCorpusNodeA, 1, 1, b.at().Add(30*time.Second), "renew")
	wrongGuest.GuestID = 3999
	b.reject("replication_lease", "upsert", wrongGuest)
	b.reject("replication_lease", "upsert", fsmCorpusReplicationLease(s.jail, fsmCorpusNodeA, 1, 1, time.Time{}, "renew"))
	b.add("replication_lease", "upsert", fsmCorpusReplicationLease(s.jail, fsmCorpusNodeA, 1, 1, b.at().Add(30*time.Second), "acquired"))
	missing := s.jail
	missing.ID = 3999
	b.add("replication_lease", "upsert_batch_v2", []ReplicationLease{
		fsmCorpusReplicationLease(s.jail, fsmCorpusNodeA, 1, 2, b.at().Add(30*time.Second), "renew"),
		fsmCorpusReplicationLease(missing, fsmCorpusNodeA, 1, 1, b.at().Add(30*time.Second), "renew"),
		fsmCorpusReplicationLease(s.jail, fsmCorpusNodeA, 1, 1, b.at().Add(30*time.Second), "renew"),
	})
	b.wait(10 * time.Second)
	b.add("replication_lease", "upsert_batch_v2", []ReplicationLease{
		fsmCorpusReplicationLease(s.jail, fsmCorpusNodeA, 1, 3, b.at().Add(30*time.Second), "renew"),
		fsmCorpusReplicationLease(s.jail, fsmCorpusNodeB, 1, 4, b.at().Add(30*time.Second), "renew"),
	})

	firstB := fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeB, 1, b.at(), "corpus-rep-3101-g1", 2, ReplicationTargetCommittedRecord, "")
	b.add("replication_target_readiness", "update_v3", firstB)
	b.add("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-rep-3101-g1", 2, ReplicationTargetCommittedRecord, ""))
	b.add("replication_target_readiness", "update_v3", firstB)
	older := fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeB, 1, firstB.EvaluatedAt.Add(-time.Second), "corpus-rep-3101-g0", 2, ReplicationTargetCommittedRecord, "")
	b.reject("replication_target_readiness", "update_v3", older)
	conflicting := firstB
	conflicting.LastError = "a different assessment at the same instant"
	conflicting.Ready = false
	conflicting.Committed = ""
	b.reject("replication_target_readiness", "update_v3", conflicting)
	b.reject("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeB, 2, b.at(), "corpus-rep-3101-g1", 2, "", ""))
	b.reject("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeB, 1, b.at(), "corpus-rep-3101-g1", 2, "", "corpus-rep-run-none"))
	b.reject("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeA, 1, b.at(), "corpus-rep-3101-g1", 2, "", ""))
	b.reject("replication_target_readiness", "update_v3", fsmCorpusReplicationNotReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-rep-3101-g1", 2, 1, "partial", ReplicationTargetCommittedRecord))
	bogus := fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-rep-3101-g1", 2, "", "")
	bogus.Committed = "rewind"
	b.reject("replication_target_readiness", "update_v3", bogus)
	stale := fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-rep-3101-g1", 2, "", "")
	stale.ReadyUntil = fsmCorpusReplicationTime(stale.EvaluatedAt)
	b.reject("replication_target_readiness", "update_v3", stale)

	fsmCorpusReplicationWaitUntil(b, s.jailNext)
	firstToken := "corpus-rep-run-3001-1"
	second := s.jailNext.Add(15 * time.Minute)
	claim := ReplicationPolicyScheduleDecision{
		PolicyID: s.jail.ID, ExpectedScheduleRevision: s.jailRevision, ExpectedOwnerEpoch: 1,
		ExpectedNextRunAt: fsmCorpusReplicationTime(s.jailNext), NextRunAt: fsmCorpusReplicationTime(second),
		DecidedAt: b.at(), ClaimToken: firstToken, HolderNodeID: fsmCorpusNodeA, Scheduled: true,
		OccurrenceAt: fsmCorpusReplicationTime(s.jailNext), PublishAfter: fsmCorpusReplicationTime(b.at()),
	}
	unfenced := claim
	unfenced.ExpectedOwnerEpoch = 0
	b.reject("replication_policy_schedule", "decide", unfenced)
	withoutOccurrence := claim
	withoutOccurrence.OccurrenceAt = nil
	b.reject("replication_policy_schedule", "decide", withoutOccurrence)
	wrongHolder := claim
	wrongHolder.HolderNodeID = fsmCorpusNodeB
	b.reject("replication_policy_schedule", "decide", wrongHolder)
	staleRevision := claim
	staleRevision.ExpectedScheduleRevision = 7
	b.reject("replication_policy_schedule", "decide", staleRevision)
	b.add("replication_policy_schedule", "decide", claim)
	b.add("replication_policy_schedule", "decide", claim)
	s.jailRevision++
	firstRevision := s.jailRevision
	s.jailNext = second
	overlap := claim
	overlap.ExpectedScheduleRevision = s.jailRevision
	overlap.ExpectedNextRunAt = fsmCorpusReplicationTime(second)
	overlap.NextRunAt = fsmCorpusReplicationTime(second.Add(15 * time.Minute))
	overlap.ClaimToken = "corpus-rep-run-3001-overlap"
	b.reject("replication_policy_schedule", "decide", overlap)

	run := ReplicationRunOperationTransition{PolicyID: s.jail.ID, Token: firstToken, HolderNodeID: fsmCorpusNodeA, OccurredAt: b.at()}
	wrongToken := run
	wrongToken.Token = "corpus-rep-run-3001-unknown"
	b.reject("replication_policy_schedule", "start", wrongToken)
	b.add("replication_policy_schedule", "start", run)
	run.OccurredAt = b.at()
	b.reject("replication_policy_schedule", "start", run)

	b.add("replication_target_readiness", "update_v3", fsmCorpusReplicationNotReady(s.jail.ID, fsmCorpusNodeB, 1, b.at(),
		"corpus-rep-3101-g1", 2, 2, "replication_generation_attempt_in_progress", ""))
	b.add("replication_target_readiness", "update_v3", fsmCorpusReplicationNotReady(s.jail.ID, fsmCorpusNodeB, 1, b.at(),
		"corpus-rep-3101-g2", 2, 0, "replication_generation_promoting", ReplicationTargetCommittedPromoting))
	b.wait(40 * time.Second)
	b.add("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeB, 1, b.at(), "corpus-rep-3101-g2", 2, ReplicationTargetCommittedRecord, ""))
	b.wait(20 * time.Second)
	b.add("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-rep-3101-g2", 2, ReplicationTargetCommittedRecord, ""))

	result := ReplicationPolicyRunResult{
		PolicyID: s.jail.ID, Token: firstToken, HolderNodeID: fsmCorpusNodeA, ScheduleRevision: firstRevision,
		OwnerEpoch: 1, CompletedAt: b.at(), LastStatus: "success", NextRunAt: fsmCorpusReplicationTime(second),
	}
	wrongResult := result
	wrongResult.ScheduleRevision = firstRevision + 1
	b.reject("replication_policy_schedule", "complete", wrongResult)
	runningStatus := result
	runningStatus.LastStatus = "running"
	b.reject("replication_policy_schedule", "complete", runningStatus)
	b.add("replication_policy_schedule", "complete", result)
	b.add("replication_policy_schedule", "complete", result)
	rewritten := result
	rewritten.LastStatus = "failed"
	b.reject("replication_policy_schedule", "complete", rewritten)
	s.jailRevision++

	fsmCorpusReplicationWaitUntil(b, s.jailNext)
	secondToken := "corpus-rep-run-3001-2"
	third := s.jailNext.Add(15 * time.Minute)
	b.add("replication_policy_schedule", "decide", ReplicationPolicyScheduleDecision{
		PolicyID: s.jail.ID, ExpectedScheduleRevision: s.jailRevision, ExpectedOwnerEpoch: 1,
		ExpectedNextRunAt: fsmCorpusReplicationTime(s.jailNext), NextRunAt: fsmCorpusReplicationTime(third),
		DecidedAt: b.at(), ClaimToken: secondToken, HolderNodeID: fsmCorpusNodeA, Scheduled: true,
		OccurrenceAt: fsmCorpusReplicationTime(s.jailNext), PublishAfter: fsmCorpusReplicationTime(b.at()),
	})
	s.jailRevision++
	s.jailNext = third
	b.add("replication_policy_schedule", "start", ReplicationRunOperationTransition{
		PolicyID: s.jail.ID, Token: secondToken, HolderNodeID: fsmCorpusNodeA, OccurredAt: b.at(),
	})
	b.wait(2 * time.Minute)
	abandon := ReplicationRunOperationAbandon{PolicyID: s.jail.ID, Token: secondToken, OwnerEpoch: 1}
	b.reject("replication_policy_schedule", "abandon", abandon)
	b.reject("replication_policy_schedule", "abandon", ReplicationRunOperationAbandon{PolicyID: s.jail.ID, Token: secondToken, OwnerEpoch: 2})
	b.add("replication_policy_schedule", "abandon", ReplicationRunOperationAbandon{PolicyID: s.jail.ID, Token: "corpus-rep-run-3001-unknown", OwnerEpoch: 1})
	s.fence(b, fsmCorpusNodeA, NodeFenceModeSoftware, NodeFenceStateArmed)
	b.add("replication_policy_schedule", "abandon", abandon)
	b.add("replication_policy_schedule", "abandon", abandon)
	s.fence(b, fsmCorpusNodeA, NodeFenceModeSoftware, NodeFenceStateStandby)

	b.add("replication_policy", "state_update", replicationPolicyState{
		ID: s.jail.ID, LastRunAt: fsmCorpusReplicationTime(b.at()), LastStatus: "interrupted",
		LastError: "corpus-rep: run abandoned after its holder was fenced", NextRunAt: fsmCorpusReplicationTime(s.jailNext),
	})
	b.add("replication_policy", "state_update", replicationPolicyState{LastStatus: "ignored"})

	protect := ReplicationPolicyProtectionStateUpdate{PolicyID: s.jail.ID, ExpectedOwnerEpoch: 1, State: ReplicationProtectionStateSuspended}
	b.reject("replication_policy_protection_state", "update", ReplicationPolicyProtectionStateUpdate{PolicyID: s.jail.ID, ExpectedOwnerEpoch: 1, State: "paused"})
	b.reject("replication_policy_protection_state", "update", ReplicationPolicyProtectionStateUpdate{PolicyID: s.jail.ID, ExpectedOwnerEpoch: 2, State: ReplicationProtectionStateArmed})
	b.reject("replication_policy_protection_state", "update", ReplicationPolicyProtectionStateUpdate{PolicyID: s.jail.ID, ExpectedOwnerEpoch: 1, State: ReplicationProtectionStateUnprotected})
	b.add("replication_policy_protection_state", "update", protect)
	s.jailRevision++
	protect.State = " Armed "
	b.add("replication_policy_protection_state", "update", protect)
	s.jailRevision++

	edited := s.jail
	edited.Description = "jail 3101 protected on B and C, C promoted to full weight"
	edited.CrashRestartMax = 5
	edited.PoolCapacityPct = 85
	edited.NextRunAt = fsmCorpusReplicationTime(s.jailNext)
	editedTargets := []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeB, Weight: 100}, {NodeID: fsmCorpusNodeC, Weight: 100}}
	b.reject("replication_policy", "update_v2", ReplicationPolicyPayload{Policy: edited, Targets: editedTargets})
	b.reject("replication_policy", "update_v2", ReplicationPolicyPayload{Policy: edited, Targets: editedTargets, ExpectedOwnerEpoch: 2})
	moved := edited
	moved.GuestID = 3999
	b.reject("replication_policy", "update_v2", ReplicationPolicyPayload{Policy: moved, Targets: editedTargets, ExpectedOwnerEpoch: 1})
	b.reject("replication_policy", "update_v2", ReplicationPolicyPayload{Policy: edited, ExpectedOwnerEpoch: 1, Targets: []ReplicationPolicyTarget{
		{NodeID: fsmCorpusNodeB, RequiredDatasetCount: 1, CompletedDatasetCount: 2},
	}})
	b.add("replication_policy", "update_v2", ReplicationPolicyPayload{Policy: edited, Targets: editedTargets, ExpectedOwnerEpoch: 1})
	s.jailRevision++
	s.jail = edited
	b.add("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-rep-3101-g2", 2, ReplicationTargetCommittedRecord, ""))
}

func fsmCorpusReplicationSafeMove(b *fsmCorpusBuilder, s *fsmCorpusReplicationState) {
	runID := "corpus-rep-move-3001-1"
	requested := b.at()
	transition := ReplicationPolicyTransition{
		State: ReplicationTransitionStateDemoting, RunID: runID, Reason: "planned_move",
		SourceNodeID: fsmCorpusNodeA, TargetNodeID: fsmCorpusNodeB, OwnerEpoch: 1,
		RequestedAt: fsmCorpusReplicationTime(requested), TriggerValidationRun: true,
		OriginalRunning: fsmCorpusReplicationBool(true), OriginalSourceNodeID: fsmCorpusNodeA,
	}
	begin := ReplicationPolicyTransitionBegin{
		PolicyID: s.jail.ID, ExpectedOwnerEpoch: 1, Transition: transition, ProtectionState: ReplicationProtectionStateSuspended,
	}
	b.add("replication_transition_event", "create", fsmCorpusReplicationEvent(3401, s.jail, runID, "demoting",
		"corpus-rep: planned move of jail 3101 to B", fsmCorpusNodeA, fsmCorpusNodeB, b.at()))
	b.reject("replication_transition_event", "create", ReplicationTransitionEvent{EventType: "failover", Status: "demoting"})

	unfenced := begin
	unfenced.ExpectedOwnerEpoch = 0
	b.reject("replication_policy_transition", "begin_v2", unfenced)
	idle := begin
	idle.Transition.State = ReplicationTransitionStateNone
	b.reject("replication_policy_transition", "begin_v2", idle)
	drifted := begin
	drifted.Transition.OwnerEpoch = 2
	b.reject("replication_policy_transition", "begin_v2", drifted)
	unprotected := begin
	unprotected.ProtectionState = ReplicationProtectionStateUnprotected
	b.reject("replication_policy_transition", "begin_v2", unprotected)
	b.add("replication_policy_transition", "begin_v2", begin)
	b.add("replication_policy_transition", "begin_v2", begin)
	s.jailRevision++
	competing := begin
	competing.Transition.RunID = "corpus-rep-move-3001-competing"
	b.reject("replication_policy_transition", "begin_v2", competing)
	retargeted := begin
	retargeted.Transition.TargetNodeID = fsmCorpusNodeC
	b.reject("replication_policy_transition", "begin_v2", retargeted)

	b.reject("replication_ha", "disarm", ReplicationHAChange{RequestedBy: "alicia@sylve", Reason: "corpus-rep: mid-move"})
	b.reject("replication_policy", "update_v2", ReplicationPolicyPayload{Policy: s.jail, ExpectedOwnerEpoch: 1, Targets: []ReplicationPolicyTarget{
		{NodeID: fsmCorpusNodeB, Weight: 100}, {NodeID: fsmCorpusNodeC, Weight: 100},
	}})
	b.reject("replication_policy_protection_state", "update", ReplicationPolicyProtectionStateUpdate{
		PolicyID: s.jail.ID, ExpectedOwnerEpoch: 1, State: ReplicationProtectionStateDeleting,
	})
	b.reject("replication_lease", "relinquish", ReplicationLeaseRelinquish{
		PolicyID: s.jail.ID, OwnerNodeID: fsmCorpusNodeA, OwnerEpoch: 1, GuestStopped: true, Reason: "planned_move",
	})

	plan := BackupJobRunnerRebindPlan{
		Token: runID, Kind: BackupJobRunnerRebindKindFailover, GuestType: ReplicationGuestTypeJail,
		GuestID: fsmCorpusReplicationJailGuest, OldRunnerNodeID: fsmCorpusNodeA, NewRunnerNodeID: fsmCorpusNodeB,
		Items: []BackupJobRunnerRebindPlanItem{fsmCorpusReplicationPlanItem(s.legacy), fsmCorpusReplicationPlanItem(s.daily)},
	}
	incomplete := plan
	incomplete.Items = plan.Items[1:]
	b.reject("backup_job_runner_rebind", "prepare", incomplete)
	sameNode := plan
	sameNode.NewRunnerNodeID = fsmCorpusNodeA
	b.reject("backup_job_runner_rebind", "prepare", sameNode)
	b.add("backup_job_runner_rebind", "prepare", plan)
	b.add("backup_job_runner_rebind", "prepare", plan)
	b.reject("backup_job_runner_rebind", "ready", BackupJobRunnerRebindReady{Token: runID})

	b.add("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeB, 1, b.at(), "corpus-rep-3101-g3", 2, ReplicationTargetCommittedRecord, runID))
	b.reject("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeC, 1, b.at(), "corpus-rep-3101-g3", 2, ReplicationTargetCommittedRecord, runID))

	transition.DemotedAt = fsmCorpusReplicationTime(b.at())
	b.add("replication_policy_transition", "update", replicationPolicyTransitionUpdate{PolicyID: s.jail.ID, Transition: transition})
	mismatched := transition
	mismatched.TargetNodeID = fsmCorpusNodeC
	b.reject("replication_policy_transition", "update", replicationPolicyTransitionUpdate{PolicyID: s.jail.ID, Transition: mismatched})
	forgetful := transition
	forgetful.RequestedAt = nil
	b.reject("replication_policy_transition", "update", replicationPolicyTransitionUpdate{PolicyID: s.jail.ID, Transition: forgetful})
	transition.State = ReplicationTransitionStateCatchup
	transition.CatchupAt = fsmCorpusReplicationTime(b.at())
	b.add("replication_policy_transition", "update", replicationPolicyTransitionUpdate{PolicyID: s.jail.ID, Transition: transition})
	backwards := transition
	backwards.State = ReplicationTransitionStateDemoting
	b.reject("replication_policy_transition", "update", replicationPolicyTransitionUpdate{PolicyID: s.jail.ID, Transition: backwards})
	catchup := fsmCorpusReplicationEvent(3401, s.jail, runID, "demoting", "corpus-rep: catching B up before cutover", fsmCorpusNodeA, fsmCorpusNodeB, requested)
	catchup.UpdatedAt = b.at()
	b.add("replication_transition_event", "update", catchup)
	b.add("replication_lease", "upsert_batch_v2", []ReplicationLease{
		fsmCorpusReplicationLease(s.jail, fsmCorpusNodeA, 1, 5, b.at().Add(30*time.Second), "renew"),
	})

	promoted := transition
	promoted.State = ReplicationTransitionStatePromoting
	promoted.OwnerEpoch = 2
	promoted.PromotedAt = fsmCorpusReplicationTime(b.at())
	commit := ReplicationOwnershipTransitionPayload{
		PolicyID: s.jail.ID, ExpectedActiveNodeID: fsmCorpusNodeA, ExpectedOwnerEpoch: 1,
		ExpectedTransitionRunID: runID, BackupJobRunnerRebindToken: runID, ActiveNodeID: fsmCorpusNodeB,
		SourceNodeID: fsmCorpusReplicationString(fsmCorpusNodeB), OwnerEpoch: 2, ReplaceTargets: true,
		Targets:    []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeA, Weight: 100}, {NodeID: fsmCorpusNodeC, Weight: 100}},
		Lease:      fsmCorpusReplicationLease(s.jail, fsmCorpusNodeB, 2, 1, b.at().Add(30*time.Second), "planned_move"),
		Transition: promoted, ProtectionState: ReplicationProtectionStateSuspended,
	}
	skipped := commit
	skipped.OwnerEpoch = 3
	skipped.Transition.OwnerEpoch = 3
	b.reject("replication_ownership_transition", "commit_v4", skipped)
	foreignToken := commit
	foreignToken.BackupJobRunnerRebindToken = "corpus-rep-move-3001-other"
	b.reject("replication_ownership_transition", "commit_v4", foreignToken)
	wrongOwner := commit
	wrongOwner.ExpectedActiveNodeID = fsmCorpusNodeC
	b.reject("replication_ownership_transition", "commit_v4", wrongOwner)
	staleLease := commit
	staleLease.Lease = fsmCorpusReplicationLease(s.jail, fsmCorpusNodeA, 2, 1, b.at().Add(30*time.Second), "planned_move")
	b.reject("replication_ownership_transition", "commit_v4", staleLease)
	selfTarget := commit
	selfTarget.Targets = []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeB}, {NodeID: fsmCorpusNodeC}}
	b.reject("replication_ownership_transition", "commit_v4", selfTarget)
	unexpired := commit
	unexpired.PreviousLeaseExpiresAtOrBefore = fsmCorpusReplicationTime(b.at())
	b.reject("replication_ownership_transition", "commit_v4", unexpired)
	claimed := commit
	claimed.Claim = true
	b.reject("replication_ownership_transition", "commit_v4", claimed)
	b.add("replication_ownership_transition", "commit_v4", commit)
	s.jailRevision++
	b.reject("replication_ownership_transition", "commit_v4", commit)
	s.jail.ActiveNodeID, s.jail.SourceNodeID, s.jail.OwnerEpoch = fsmCorpusNodeB, fsmCorpusNodeB, 2

	b.add("backup_job_runner_rebind", "ready", BackupJobRunnerRebindReady{Token: runID})
	b.reject("backup_job_runner_rebind", "apply", BackupJobRunnerRebindApply{
		Token: runID, JobID: s.daily.ID, ExpectedFingerprint: BackupJobConfigurationFingerprint(&s.daily),
	})
	b.reject("backup_job", "update", BackupJobCommandPayload{Job: s.daily})
	b.reject("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeB, 1, b.at(), "corpus-rep-3101-g3", 2, "", runID))
	promotingEvent := fsmCorpusReplicationEvent(3401, s.jail, runID, "promoting", "corpus-rep: B promoted", fsmCorpusNodeA, fsmCorpusNodeB, requested)
	promotingEvent.UpdatedAt = b.at()
	b.add("replication_transition_event", "update", promotingEvent)

	completed := fsmCorpusReplicationCompleted(promoted, b.at())
	completed.PolicyID = s.jail.ID
	b.add("replication_policy_transition", "update", completed)
	s.jailRevision++
	late := completed
	late.Transition.Error = "a late checkpoint for the finished run"
	b.add("replication_policy_transition", "update", late)
	done := fsmCorpusReplicationEvent(3401, s.jail, runID, "success", "corpus-rep: jail 3101 now runs on B", fsmCorpusNodeA, fsmCorpusNodeB, requested)
	done.CompletedAt = fsmCorpusReplicationTime(b.at())
	done.UpdatedAt = b.at()
	b.add("replication_transition_event", "update", done)
	s.jail.TransitionState = ReplicationTransitionStateCompleted

	b.add("backup_job_runner_rebind", "pending", BackupJobRunnerRebindPending{
		Token: runID, JobID: s.legacy.ID, Reason: "corpus-rep: waiting for B to validate the legacy job",
	})
	b.reject("backup_job_runner_rebind", "pending", BackupJobRunnerRebindPending{Token: runID})
	b.reject("backup_job_runner_rebind", "apply", BackupJobRunnerRebindApply{
		Token: runID, JobID: s.daily.ID, ExpectedFingerprint: BackupJobConfigurationFingerprint(&s.legacy),
	})
	previous := BackupJobPlacementFence{
		GuestType: ReplicationGuestTypeJail, GuestID: fsmCorpusReplicationJailGuest, RunnerNodeID: fsmCorpusNodeA,
		PolicyPresent: true, PolicyID: s.jail.ID, PolicyEnabled: true, PolicySourceNodeID: fsmCorpusNodeB,
		PolicyActiveNodeID: fsmCorpusNodeB, PolicyOwnerEpoch: 2, PolicyTransitionState: ReplicationTransitionStateCompleted,
		PolicyTransitionRunID: runID, PolicyTransitionSourceNodeID: fsmCorpusNodeA,
		PolicyTransitionTargetNodeID: fsmCorpusNodeB, PolicyTransitionOwnerEpoch: 2,
	}
	next := previous
	next.RunnerNodeID = fsmCorpusNodeB
	receipt := fsmCorpusBackupsReady(s.target, fsmCorpusNodeB, 1, b.at())
	b.add("backup_job_runner_rebind", "apply", BackupJobRunnerRebindApply{
		Token: runID, JobID: s.daily.ID, ExpectedFingerprint: BackupJobConfigurationFingerprint(&s.daily),
		FriendlySource: " corpus-rep jail 3101 ", PlacementFence: &next, PreviousPlacementFence: &previous,
		TargetReadiness: &receipt,
	})
	s.daily.RunnerNodeID = fsmCorpusNodeB
	b.reject("backup_job_runner_rebind", "repair", BackupJobRunnerRebindRepair{
		Token: runID, JobID: s.legacy.ID, ExpectedFingerprint: BackupJobConfigurationFingerprint(&s.legacy), Reason: "  ",
	})
	b.add("backup_job_runner_rebind", "repair", BackupJobRunnerRebindRepair{
		Token: runID, JobID: s.legacy.ID, ExpectedFingerprint: BackupJobConfigurationFingerprint(&s.legacy),
		Reason: "corpus-rep: jail backups must be recursive",
	})
	b.add("backup_job_runner_rebind", "apply", BackupJobRunnerRebindApply{
		Token: runID, JobID: s.legacy.ID, ExpectedFingerprint: BackupJobConfigurationFingerprint(&s.legacy),
	})
	s.legacy.RunnerNodeID = fsmCorpusNodeB
	s.legacy.Recursive = true
	s.legacy.FriendlySrc = "corpus-rep jail 3101"
	b.add("backup_job", "update", BackupJobCommandPayload{Job: s.legacy, PlacementFence: &next})

	b.reject("replication_lease", "relinquish", ReplicationLeaseRelinquish{
		PolicyID: s.jail.ID, OwnerNodeID: fsmCorpusNodeA, OwnerEpoch: 1, GuestStopped: true, Reason: "late_relinquish",
	})
	b.add("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeA, 2, b.at(), "corpus-rep-3101-g4", 2, ReplicationTargetCommittedRecord, ""))
	b.add("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeC, 2, b.at(), "corpus-rep-3101-g4", 2, ReplicationTargetCommittedRecord, ""))
	b.add("replication_lease", "upsert_batch_v2", []ReplicationLease{
		fsmCorpusReplicationLease(s.jail, fsmCorpusNodeA, 1, 6, b.at().Add(30*time.Second), "renew"),
		fsmCorpusReplicationLease(s.jail, fsmCorpusNodeB, 2, 2, b.at().Add(30*time.Second), "renew"),
	})
}

func fsmCorpusReplicationHA(b *fsmCorpusBuilder, s *fsmCorpusReplicationState) {
	begin := ReplicationPolicyTransitionBegin{
		PolicyID: s.jail.ID, ExpectedOwnerEpoch: 2, ProtectionState: ReplicationProtectionStateSuspended,
		Transition: ReplicationPolicyTransition{
			State: ReplicationTransitionStateDemoting, RunID: "corpus-rep-move-3001-disarmed", Reason: "planned_move",
			SourceNodeID: fsmCorpusNodeB, TargetNodeID: fsmCorpusNodeC, OwnerEpoch: 2,
			RequestedAt: fsmCorpusReplicationTime(b.at()),
		},
	}
	b.reject("replication_ha", "disarm", ReplicationHAChange{Mode: "sideways"})
	b.reject("replication_ha", "disarm", ReplicationHAChange{RequestedBy: strings.Repeat("r", replicationHATextMaxBytes+1)})
	b.add("replication_ha", "arming", ReplicationHAChange{RequestedBy: "leader"})
	b.add("replication_ha", "arm", ReplicationHAChange{RequestedBy: "leader"})
	b.add("replication_ha", "disarm", ReplicationHAChange{RequestedBy: " alicia@sylve ", Reason: " corpus-rep: switch maintenance "})
	b.reject("replication_policy_transition", "begin_v2", begin)
	b.reject("replication_ha", "arm", ReplicationHAChange{RequestedBy: "leader"})
	b.add("replication_ha", "disarm", ReplicationHAChange{Mode: ReplicationHAModeIgnore, RequestedBy: "alicia@sylve", Reason: "corpus-rep: quorum drill"})
	b.reject("replication_ha", "arming", ReplicationHAChange{RequestedBy: "alicia@sylve", Reason: strings.Repeat("q", replicationHATextMaxBytes+1)})
	b.add("replication_ha", "arming", ReplicationHAChange{RequestedBy: "alicia@sylve", Reason: "corpus-rep: drill over"})
	begin.Transition.RequestedAt = fsmCorpusReplicationTime(b.at())
	b.reject("replication_policy_transition", "begin_v2", begin)
	b.add("replication_ha", "arm", ReplicationHAChange{RequestedBy: "leader", Reason: "corpus-rep: every node reported"})
	b.add("replication_ha", "arm", ReplicationHAChange{RequestedBy: "leader"})
}

func fsmCorpusReplicationFailedFailover(b *fsmCorpusBuilder, s *fsmCorpusReplicationState) {
	runID := "corpus-rep-move-3001-2"
	requested := b.at()
	transition := ReplicationPolicyTransition{
		State: ReplicationTransitionStateDemoting, RunID: runID, Reason: "planned_move",
		SourceNodeID: fsmCorpusNodeB, TargetNodeID: fsmCorpusNodeC, OwnerEpoch: 2,
		RequestedAt: fsmCorpusReplicationTime(requested), OriginalRunning: fsmCorpusReplicationBool(true),
		OriginalSourceNodeID: fsmCorpusNodeB,
	}
	b.add("replication_policy_transition", "begin_v2", ReplicationPolicyTransitionBegin{
		PolicyID: s.jail.ID, ExpectedOwnerEpoch: 2, Transition: transition, ProtectionState: ReplicationProtectionStateSuspended,
	})
	s.jailRevision++
	b.add("replication_transition_event", "create", fsmCorpusReplicationEvent(3402, s.jail, runID, "demoting",
		"corpus-rep: planned move of jail 3101 to C", fsmCorpusNodeB, fsmCorpusNodeC, requested))
	b.add("backup_job_runner_rebind", "prepare", BackupJobRunnerRebindPlan{
		Token: runID, Kind: BackupJobRunnerRebindKindFailover, GuestType: ReplicationGuestTypeJail,
		GuestID: fsmCorpusReplicationJailGuest, OldRunnerNodeID: fsmCorpusNodeB, NewRunnerNodeID: fsmCorpusNodeC,
		Items: []BackupJobRunnerRebindPlanItem{fsmCorpusReplicationPlanItem(s.daily), fsmCorpusReplicationPlanItem(s.legacy)},
	})

	abort := ReplicationPolicyTransitionAbort{PolicyID: s.jail.ID, RunID: runID, ExpectedOwnerEpoch: 2, Error: " corpus-rep: catchup to C failed "}
	b.reject("replication_policy_transition", "abort", abort)
	b.reject("replication_policy_transition", "abort", ReplicationPolicyTransitionAbort{PolicyID: s.jail.ID, RunID: "corpus-rep-move-3001-1", ExpectedOwnerEpoch: 2})
	transition.DemotedAt = fsmCorpusReplicationTime(b.at())
	b.add("replication_policy_transition", "update", replicationPolicyTransitionUpdate{PolicyID: s.jail.ID, Transition: transition})
	b.reject("replication_policy_transition", "abort", ReplicationPolicyTransitionAbort{PolicyID: s.jail.ID, RunID: runID, ExpectedOwnerEpoch: 3})

	rebindAbort := BackupJobRunnerRebindAbort{Token: runID, Reason: "failover_aborted"}
	b.reject("backup_job_runner_rebind", "abort", rebindAbort)
	b.reject("backup_job_runner_rebind", "abort", BackupJobRunnerRebindAbort{Token: runID})
	b.add("replication_policy_transition", "abort", abort)
	b.add("replication_policy_transition", "abort", abort)
	b.add("backup_job_runner_rebind", "abort", rebindAbort)
	b.add("backup_job_runner_rebind", "abort", rebindAbort)
	b.reject("backup_job_runner_rebind", "ready", BackupJobRunnerRebindReady{Token: runID})

	rolledBack := transition
	rolledBack.State = ReplicationTransitionStateRollingBack
	rolledBack.Error = "corpus-rep: catchup to C failed"
	b.add("replication_policy_transition", "update", replicationPolicyTransitionUpdate{PolicyID: s.jail.ID, Transition: rolledBack})
	failed := rolledBack
	failed.State = ReplicationTransitionStateFailed
	failed.CompletedAt = fsmCorpusReplicationTime(b.at())
	b.add("replication_policy_transition", "update", replicationPolicyTransitionUpdate{PolicyID: s.jail.ID, Transition: failed})
	s.jailRevision++
	b.reject("replication_policy_transition", "abort", abort)
	failedEvent := fsmCorpusReplicationEvent(3402, s.jail, runID, "failed", "corpus-rep: move to C rolled back", fsmCorpusNodeB, fsmCorpusNodeC, requested)
	failedEvent.Error = "corpus-rep: catchup to C failed"
	failedEvent.CompletedAt = fsmCorpusReplicationTime(b.at())
	failedEvent.UpdatedAt = b.at()
	b.add("replication_transition_event", "update", failedEvent)
	s.jail.TransitionState = ReplicationTransitionStateFailed

	b.add("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeA, 2, b.at(), "corpus-rep-3101-g5", 2, ReplicationTargetCommittedRecord, ""))
	b.add("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeC, 2, b.at(), "corpus-rep-3101-g5", 2, ReplicationTargetCommittedRecord, ""))
}

func fsmCorpusReplicationGuestOperations(b *fsmCorpusBuilder, s *fsmCorpusReplicationState) {
	restore := ReplicationGuestOperationAcquire{
		GuestType: " Jail ", GuestID: fsmCorpusReplicationJailGuest, Operation: ReplicationGuestOperationRestore,
		Token: "corpus-rep-restore-3101", OwnerNodeID: fsmCorpusNodeB, TaskID: 3501, AcquiredAt: b.at(),
	}
	snapshot := restore
	snapshot.Operation = "snapshot"
	b.reject("replication_guest_operation", "acquire", snapshot)
	scoped := restore
	scoped.TargetNodeID = fsmCorpusNodeC
	b.reject("replication_guest_operation", "acquire", scoped)
	b.reject("replication_guest_operation", "acquire", ReplicationGuestOperationAcquire{
		GuestType: ReplicationGuestTypeJail, GuestID: fsmCorpusReplicationJailGuest, Operation: ReplicationGuestOperationMigration,
		Token: "corpus-rep-migrate-3101", OwnerNodeID: fsmCorpusNodeB, TargetNodeID: fsmCorpusNodeC, TaskID: 3502, AcquiredAt: b.at(),
	})
	b.add("replication_guest_operation", "acquire", restore)
	b.add("replication_guest_operation", "acquire", restore)
	competing := restore
	competing.Token = "corpus-rep-restore-3101-competing"
	competing.TaskID = 3503
	b.reject("replication_guest_operation", "acquire", competing)
	b.reject("replication_policy", "update_v2", ReplicationPolicyPayload{Policy: s.jail, ExpectedOwnerEpoch: 2, Targets: []ReplicationPolicyTarget{
		{NodeID: fsmCorpusNodeA, Weight: 100}, {NodeID: fsmCorpusNodeC, Weight: 100},
	}})
	b.add("replication_lease", "upsert_batch_v2", []ReplicationLease{
		fsmCorpusReplicationLease(s.jail, fsmCorpusNodeB, 2, 3, b.at().Add(30*time.Second), "renew"),
	})
	b.reject("replication_lease", "upsert", fsmCorpusReplicationLease(s.jail, fsmCorpusNodeB, 2, 4, b.at().Add(30*time.Second), "renew"))

	release := ReplicationGuestOperationTransition{
		GuestType: ReplicationGuestTypeJail, GuestID: fsmCorpusReplicationJailGuest, Operation: ReplicationGuestOperationRestore,
		Token: restore.Token, OccurredAt: b.at(),
	}
	b.reject("replication_guest_operation", "seal", release)
	completeRestore := release
	completeRestore.TargetNodeID = fsmCorpusNodeB
	b.reject("replication_guest_operation", "complete", completeRestore)
	wrongToken := release
	wrongToken.Token = competing.Token
	b.reject("replication_guest_operation", "abort", wrongToken)
	b.add("replication_guest_operation", "abort", release)
	b.add("replication_guest_operation", "abort", release)

	emergency := ReplicationGuestOperationAcquire{
		GuestType: ReplicationGuestTypeJail, GuestID: fsmCorpusReplicationJailGuest, Operation: ReplicationGuestOperationEmergencyRestore,
		Token: "corpus-rep-emergency-3101", OwnerNodeID: fsmCorpusNodeB, AcquiredAt: b.at(),
	}
	withTask := emergency
	withTask.TaskID = 3504
	b.reject("replication_guest_operation", "acquire", withTask)
	b.add("replication_guest_operation", "acquire", emergency)
	abandon := ReplicationGuestOperationAbandon{
		GuestType: ReplicationGuestTypeJail, GuestID: fsmCorpusReplicationJailGuest, Token: emergency.Token, Reason: "corpus-rep: holder stopped",
	}
	b.reject("replication_guest_operation", "abandon", abandon)
	b.reject("replication_guest_operation", "abandon", ReplicationGuestOperationAbandon{
		GuestType: ReplicationGuestTypeJail, GuestID: fsmCorpusReplicationJailGuest, Token: restore.Token,
	})
	b.reject("replication_node", "freeze", ReplicationNodeFreeze{NodeID: fsmCorpusNodeB, Reason: strings.Repeat("z", replicationHATextMaxBytes+1)})
	b.add("replication_node", "freeze", ReplicationNodeFreeze{
		NodeID: fsmCorpusNodeB, Reason: " sylve_stop ", BootID: " boot-b-1 ", RunningPolicies: "3001, 3001,0,x",
	})
	b.add("replication_node", "freeze", ReplicationNodeFreeze{
		NodeID: fsmCorpusNodeB, Reason: "host_power_reboot", BootID: "boot-b-1", RunningPolicies: "3001", GuestsVerifiedStopped: true,
	})
	b.add("replication_guest_operation", "abandon", abandon)
	b.reject("replication_guest_operation", "abandon", abandon)
	b.reject("replication_node", "unfreeze", ReplicationNodeUnfreeze{NodeID: " "})
	b.add("replication_node", "unfreeze", ReplicationNodeUnfreeze{NodeID: fsmCorpusNodeB})

	b.reject("replication_policy_target", "remove", ReplicationPolicyTargetRemoval{PolicyID: s.jail.ID, NodeID: fsmCorpusNodeB})
	b.reject("replication_policy_target", "remove", ReplicationPolicyTargetRemoval{PolicyID: s.jail.ID, NodeID: fsmCorpusNodeC})
	b.add("replication_policy_target", "remove", ReplicationPolicyTargetRemoval{PolicyID: s.jail.ID, NodeID: " " + fsmCorpusNodeA + " "})
}

func fsmCorpusReplicationMigration(b *fsmCorpusBuilder, s *fsmCorpusReplicationState) {
	s.migrated = ReplicationPolicy{
		ID: fsmCorpusReplicationMigratedPolicy, Name: "corpus-rep-vm-migrating", Description: "vm 3103 protected on B",
		GuestType: ReplicationGuestTypeVM, GuestID: fsmCorpusReplicationMigratedGuest,
		SourceNodeID: fsmCorpusNodeA, ActiveNodeID: fsmCorpusNodeA, OwnerEpoch: 1,
		SourceMode: ReplicationSourceModeFollowActive, FailbackMode: ReplicationFailbackManual,
		FailoverMode: ReplicationFailoverManual, CronExpr: "0 * * * *",
		CrashRecovery: true, CrashRestartMax: 3, PoolHealthCheck: true, PoolCapacityPct: 90,
		Enabled: true, ProtectionState: ReplicationProtectionStateInitializing,
		NextRunAt: fsmCorpusReplicationTime(b.at().Truncate(time.Hour).Add(time.Hour)),
	}
	b.add("replication_policy", "create_v2", ReplicationPolicyPayload{Policy: s.migrated, Targets: []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeB}}})
	b.add("replication_lease", "upsert", fsmCorpusReplicationLease(s.migrated, fsmCorpusNodeA, 1, 1, b.at().Add(30*time.Second), "acquired"))

	firstToken := "corpus-rep-migrate-3103-1"
	acquire := ReplicationGuestOperationAcquire{
		GuestType: ReplicationGuestTypeVM, GuestID: fsmCorpusReplicationMigratedGuest, Operation: ReplicationGuestOperationMigration,
		Token: firstToken, OwnerNodeID: fsmCorpusNodeA, TargetNodeID: fsmCorpusNodeB, TaskID: 3601, AcquiredAt: b.at(),
	}
	b.reject("replication_guest_operation", "acquire", acquire)
	disabled := s.migrated
	disabled.Enabled = false
	disabled.NextRunAt = nil
	b.add("replication_policy", "update_v2", ReplicationPolicyPayload{Policy: disabled, ExpectedOwnerEpoch: 1, Targets: []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeB}}})
	s.migrated = disabled
	b.add("replication_lease", "upsert", fsmCorpusReplicationLease(s.migrated, fsmCorpusNodeA, 1, 2, b.at().Add(30*time.Second), "renew"))
	sameNode := acquire
	sameNode.TargetNodeID = fsmCorpusNodeA
	b.reject("replication_guest_operation", "acquire", sameNode)
	acquire.AcquiredAt = b.at()
	b.add("replication_guest_operation", "acquire", acquire)
	b.add("backup_job_runner_rebind", "prepare", BackupJobRunnerRebindPlan{
		Token: firstToken, Kind: BackupJobRunnerRebindKindMigration, GuestType: ReplicationGuestTypeVM,
		GuestID: fsmCorpusReplicationMigratedGuest, OldRunnerNodeID: fsmCorpusNodeA, NewRunnerNodeID: fsmCorpusNodeB,
		Items: []BackupJobRunnerRebindPlanItem{fsmCorpusReplicationPlanItem(s.vmJob)},
	})
	b.add("replication_guest_operation", "abort", ReplicationGuestOperationTransition{
		GuestType: ReplicationGuestTypeVM, GuestID: fsmCorpusReplicationMigratedGuest, Operation: ReplicationGuestOperationMigration,
		Token: firstToken, OccurredAt: b.at(),
	})

	token := "corpus-rep-migrate-3103-2"
	acquire.Token = token
	acquire.TaskID = 3602
	acquire.AcquiredAt = b.at()
	b.add("replication_guest_operation", "acquire", acquire)
	stale := acquire
	stale.Token = firstToken
	stale.TaskID = 3601
	b.reject("replication_guest_operation", "acquire", stale)
	b.reject("replication_policy", "create_v2", ReplicationPolicyPayload{Policy: ReplicationPolicy{
		ID: 3009, Name: "corpus-rep-vm-shadow", GuestType: ReplicationGuestTypeVM, GuestID: fsmCorpusReplicationMigratedGuest,
		SourceNodeID: fsmCorpusNodeA, ActiveNodeID: fsmCorpusNodeA, OwnerEpoch: 1, CronExpr: "0 * * * *",
	}})
	plan := BackupJobRunnerRebindPlan{
		Token: token, Kind: BackupJobRunnerRebindKindMigration, GuestType: ReplicationGuestTypeVM,
		GuestID: fsmCorpusReplicationMigratedGuest, OldRunnerNodeID: fsmCorpusNodeA, NewRunnerNodeID: fsmCorpusNodeB,
		Items: []BackupJobRunnerRebindPlanItem{fsmCorpusReplicationPlanItem(s.vmJob)},
	}
	b.add("backup_job_runner_rebind", "prepare", plan)
	reworded := plan
	reworded.Items = []BackupJobRunnerRebindPlanItem{{JobID: s.vmJob.ID, ExpectedRunnerID: fsmCorpusNodeA, ExpectedFingerprint: "corpus-rep-not-the-fingerprint"}}
	b.reject("backup_job_runner_rebind", "prepare", reworded)
	b.reject("backup_job_runner_rebind", "ready", BackupJobRunnerRebindReady{Token: token})

	seal := ReplicationGuestOperationTransition{
		GuestType: ReplicationGuestTypeVM, GuestID: fsmCorpusReplicationMigratedGuest, Operation: ReplicationGuestOperationMigration,
		Token: token, OccurredAt: b.at(),
	}
	b.reject("replication_guest_operation", "seal", ReplicationGuestOperationTransition{
		GuestType: ReplicationGuestTypeVM, GuestID: fsmCorpusReplicationMigratedGuest, Operation: ReplicationGuestOperationMigration, Token: token,
	})
	b.add("replication_guest_operation", "seal", seal)
	b.add("replication_guest_operation", "seal", seal)
	b.reject("replication_guest_operation", "abort", seal)
	b.reject("replication_guest_operation", "abandon", ReplicationGuestOperationAbandon{
		GuestType: ReplicationGuestTypeVM, GuestID: fsmCorpusReplicationMigratedGuest, Token: token, Reason: "corpus-rep: stuck",
	})

	b.add("backup_job_runner_rebind", "ready", BackupJobRunnerRebindReady{Token: token})
	complete := seal
	complete.TargetNodeID = fsmCorpusNodeB
	complete.OccurredAt = b.at()
	b.reject("replication_guest_operation", "complete", complete)
	b.reject("backup_job", "update", BackupJobCommandPayload{Job: s.vmJob})
	b.add("backup_job_runner_rebind", "pending", BackupJobRunnerRebindPending{
		Token: token, JobID: s.vmJob.ID, Reason: "corpus-rep: waiting for vm 3103 on B",
	})
	previous := BackupJobPlacementFence{
		GuestType: ReplicationGuestTypeVM, GuestID: fsmCorpusReplicationMigratedGuest, RunnerNodeID: fsmCorpusNodeA,
		PolicyPresent: true, PolicyID: s.migrated.ID, PolicySourceNodeID: fsmCorpusNodeA, PolicyActiveNodeID: fsmCorpusNodeA,
		PolicyOwnerEpoch: 1, PolicyTransitionState: ReplicationTransitionStateNone,
		OperationPresent: true, Operation: ReplicationGuestOperationMigration, OperationState: ReplicationGuestOperationCutover,
		OperationToken: token, OperationOwnerNodeID: fsmCorpusNodeA, OperationTargetNodeID: fsmCorpusNodeB, OperationTaskID: 3602,
	}
	next := previous
	next.RunnerNodeID = fsmCorpusNodeB
	misplaced := next
	misplaced.OperationState = ReplicationGuestOperationPreCutover
	b.reject("backup_job_runner_rebind", "apply", BackupJobRunnerRebindApply{
		Token: token, JobID: s.vmJob.ID, ExpectedFingerprint: BackupJobConfigurationFingerprint(&s.vmJob),
		PlacementFence: &misplaced, PreviousPlacementFence: &previous,
	})
	planned := BackupJobConfigurationFingerprint(&s.vmJob)
	b.add("backup_job_runner_rebind", "apply", BackupJobRunnerRebindApply{
		Token: token, JobID: s.vmJob.ID, ExpectedFingerprint: planned,
		FriendlySource: "corpus-rep vm 3103", PlacementFence: &next, PreviousPlacementFence: &previous,
	})
	s.vmJob.RunnerNodeID = fsmCorpusNodeB
	b.add("backup_job_runner_rebind", "repair", BackupJobRunnerRebindRepair{
		Token: token, JobID: s.vmJob.ID, ExpectedFingerprint: planned, Reason: "corpus-rep: duplicate decision after the item was rebound",
	})
	b.reject("replication_guest_operation", "complete", complete)

	reassign := ReplicationDisabledOwnerReassignment{
		PolicyID: s.migrated.ID, ExpectedActiveNodeID: fsmCorpusNodeA, ExpectedOwnerEpoch: 1,
		ActiveNodeID: fsmCorpusNodeB, SourceNodeID: fsmCorpusNodeB, OwnerEpoch: 2,
		Targets: []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeA, Weight: 100}},
		RunID:   "corpus-rep-migrate-owner-3103", OperationToken: token, OccurredAt: b.at(),
	}
	unaudited := reassign
	unaudited.RunID = ""
	b.reject("replication_ownership_transition", "reassign_disabled", unaudited)
	foreign := reassign
	foreign.OperationToken = firstToken
	b.reject("replication_ownership_transition", "reassign_disabled", foreign)
	selfTarget := reassign
	selfTarget.Targets = []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeB}}
	b.reject("replication_ownership_transition", "reassign_disabled", selfTarget)
	b.add("replication_ownership_transition", "reassign_disabled", reassign)
	b.add("replication_ownership_transition", "reassign_disabled", reassign)
	s.migrated.ActiveNodeID, s.migrated.SourceNodeID, s.migrated.OwnerEpoch = fsmCorpusNodeB, fsmCorpusNodeB, 2

	wrongTarget := complete
	wrongTarget.TargetNodeID = fsmCorpusNodeC
	b.reject("replication_guest_operation", "complete", wrongTarget)
	complete.OccurredAt = b.at()
	b.add("replication_guest_operation", "complete", complete)
	replay := complete
	replay.OccurredAt = b.at()
	b.add("replication_guest_operation", "complete", replay)
	replay.TargetNodeID = fsmCorpusNodeC
	b.reject("replication_guest_operation", "complete", replay)

	reenabled := s.migrated
	reenabled.Enabled = true
	reenabled.ProtectionState = ReplicationProtectionStateInitializing
	reenabled.NextRunAt = fsmCorpusReplicationTime(b.at().Truncate(time.Hour).Add(time.Hour))
	b.add("replication_policy", "update_v2", ReplicationPolicyPayload{Policy: reenabled, ExpectedOwnerEpoch: 2, Targets: []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeA}}})
	s.migrated = reenabled
	b.add("replication_lease", "upsert", fsmCorpusReplicationLease(s.migrated, fsmCorpusNodeB, 2, 1, b.at().Add(30*time.Second), "acquired"))
	b.reject("replication_policy_target", "remove", ReplicationPolicyTargetRemoval{PolicyID: s.migrated.ID, NodeID: fsmCorpusNodeA})
	b.add("replication_policy_target", "remove", ReplicationPolicyTargetRemoval{PolicyID: s.migrated.ID, NodeID: fsmCorpusNodeC})
}

func fsmCorpusReplicationForcedRecovery(b *fsmCorpusBuilder, s *fsmCorpusReplicationState) {
	next := b.at().Truncate(5 * time.Minute).Add(5 * time.Minute)
	s.vm = ReplicationPolicy{
		ID: fsmCorpusReplicationVMPolicy, Name: "corpus-rep-vm", Description: "vm 3102 with forced failover",
		GuestType: ReplicationGuestTypeVM, GuestID: fsmCorpusReplicationVMGuest,
		SourceNodeID: fsmCorpusNodeC, ActiveNodeID: fsmCorpusNodeC, OwnerEpoch: 1,
		SourceMode: ReplicationSourceModeFollowActive, FailbackMode: ReplicationFailbackManual,
		FailoverMode: ReplicationFailoverAutoForce, CronExpr: "*/5 * * * *",
		CrashRecovery: true, CrashRestartMax: 3, PoolHealthCheck: true, PoolCapacityPct: 90, PoolDegradedFailover: true,
		Enabled: true, ProtectionState: ReplicationProtectionStateInitializing, NextRunAt: fsmCorpusReplicationTime(next),
	}
	b.add("replication_policy", "create_v2", ReplicationPolicyPayload{Policy: s.vm, Targets: []ReplicationPolicyTarget{
		{NodeID: fsmCorpusNodeA, Weight: 100}, {NodeID: fsmCorpusNodeB, Weight: 100},
	}})
	b.add("replication_lease", "upsert", fsmCorpusReplicationLease(s.vm, fsmCorpusNodeC, 1, 1, b.at().Add(30*time.Second), "acquired"))
	b.add("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.vm.ID, fsmCorpusNodeA, 1, b.at(), "corpus-rep-3102-g1", 1, ReplicationTargetCommittedRecord, ""))
	b.add("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.vm.ID, fsmCorpusNodeB, 1, b.at(), "corpus-rep-3102-g1", 1, ReplicationTargetCommittedRecord, ""))
	b.reject("cluster_node_fence", "set", NodeFence{NodeID: fsmCorpusNodeC, Mode: NodeFenceModeSoftware, State: NodeFenceStateArmed, EffectiveMs: 17000, Generation: s.fences[fsmCorpusNodeC]})
	s.fence(b, fsmCorpusNodeC, NodeFenceModeSoftware, NodeFenceStateArmed)

	fsmCorpusReplicationWaitUntil(b, next)
	runToken := "corpus-rep-run-3002-1"
	b.add("replication_policy_schedule", "decide", ReplicationPolicyScheduleDecision{
		PolicyID: s.vm.ID, ExpectedScheduleRevision: s.vmRevision, ExpectedOwnerEpoch: 1,
		ExpectedNextRunAt: fsmCorpusReplicationTime(next), NextRunAt: fsmCorpusReplicationTime(next.Add(5 * time.Minute)),
		DecidedAt: b.at(), ClaimToken: runToken, HolderNodeID: fsmCorpusNodeC, Scheduled: true,
		OccurrenceAt: fsmCorpusReplicationTime(next), PublishAfter: fsmCorpusReplicationTime(b.at()),
	})
	s.vmRevision++
	b.add("replication_policy_schedule", "start", ReplicationRunOperationTransition{
		PolicyID: s.vm.ID, Token: runToken, HolderNodeID: fsmCorpusNodeC, OccurredAt: b.at(),
	})
	leaseExpiry := b.at().Add(30 * time.Second)
	b.add("replication_lease", "upsert_batch_v2", []ReplicationLease{
		fsmCorpusReplicationLease(s.vm, fsmCorpusNodeC, 1, 2, leaseExpiry, "renew"),
	})
	b.wait(2 * time.Minute)

	forced := fsmCorpusReplicationForcedMove(b, s, fsmCorpusReplicationMove{
		run: "corpus-rep-force-3102-1", from: fsmCorpusNodeC, to: fsmCorpusNodeA, epoch: 1,
		generation: "corpus-rep-3102-g1", reason: "owner_lost", eventID: 3411,
		targets: []string{fsmCorpusNodeB, fsmCorpusNodeC},
	})
	incomplete := forced.begin
	incomplete.Transition.GenerationRootCount = 0
	b.reject("replication_policy_transition", "begin_v2", incomplete)
	b.add("replication_policy_transition", "begin_v2", forced.begin)
	s.vmRevision++
	changedVersion := forced.commit
	changedVersion.ExpectedPreviousLeaseVersion = fsmCorpusReplicationUint(1)
	b.reject("replication_ownership_transition", "commit_v4", changedVersion)
	unexpired := forced.commit
	unexpired.PreviousLeaseExpiresAtOrBefore = fsmCorpusReplicationTime(leaseExpiry.Add(-time.Second))
	b.reject("replication_ownership_transition", "commit_v4", unexpired)
	regenerated := forced.commit
	regenerated.Transition = fsmCorpusReplicationWithGeneration(regenerated.Transition, "corpus-rep-3102-g0", 1, 1)
	b.reject("replication_ownership_transition", "commit_v4", regenerated)
	forced.commit.ExpectedPreviousLeaseVersion = fsmCorpusReplicationUint(2)
	forced.commit.PreviousLeaseExpiresAtOrBefore = fsmCorpusReplicationTime(b.at())
	b.add("replication_ownership_transition", "commit_v4", forced.commit)
	s.vmRevision++
	fsmCorpusReplicationFinishForcedMove(b, s, forced)

	b.add("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.vm.ID, fsmCorpusNodeB, 2, b.at(), "corpus-rep-3102-g2", 1, ReplicationTargetCommittedRecord, ""))
	b.add("replication_lease", "upsert_batch_v2", []ReplicationLease{
		fsmCorpusReplicationLease(s.vm, fsmCorpusNodeA, 2, 2, b.at().Add(30*time.Second), "renew"),
	})
	b.wait(2 * time.Minute)
	unfenced := fsmCorpusReplicationForcedMove(b, s, fsmCorpusReplicationMove{
		run: "corpus-rep-force-3102-2", from: fsmCorpusNodeA, to: fsmCorpusNodeB, epoch: 2,
		generation: "corpus-rep-3102-g2", reason: "owner_lost", eventID: 3412,
		targets: []string{fsmCorpusNodeA, fsmCorpusNodeC},
	})
	b.add("replication_policy_transition", "begin_v2", unfenced.begin)
	s.vmRevision++
	b.reject("replication_node", "freeze", ReplicationNodeFreeze{NodeID: fsmCorpusNodeA, Reason: "sylve_stop"})
	b.reject("replication_ownership_transition", "commit_v4", unfenced.commit)
	confirmed := unfenced.begin
	confirmed.OwnerOffConfirmed = true
	b.add("replication_policy_transition", "begin_v2", confirmed)
	unfenced.commit.OwnerOffConfirmed = true
	b.add("replication_ownership_transition", "commit_v4", unfenced.commit)
	s.vmRevision++
	fsmCorpusReplicationFinishForcedMove(b, s, unfenced)

	b.add("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.vm.ID, fsmCorpusNodeA, 3, b.at(), "corpus-rep-3102-g3", 1, ReplicationTargetCommittedRecord, ""))
	b.add("replication_node", "freeze", ReplicationNodeFreeze{
		NodeID: fsmCorpusNodeB, Reason: "host_power_off", BootID: "boot-b-2", RunningPolicies: "3002", GuestsVerifiedStopped: true,
	})
	claim := fsmCorpusReplicationForcedMove(b, s, fsmCorpusReplicationMove{
		run: "corpus-rep-claim-3102-3", from: fsmCorpusNodeB, to: fsmCorpusNodeA, epoch: 3,
		generation: "corpus-rep-3102-g3", reason: "claim", eventID: 3413,
		targets: []string{fsmCorpusNodeB, fsmCorpusNodeC},
	})
	b.reject("replication_policy_transition", "begin_v2", claim.begin)
	claim.begin.Claim = true
	b.add("replication_policy_transition", "begin_v2", claim.begin)
	s.vmRevision++
	b.reject("replication_ownership_transition", "commit_v4", claim.commit)
	claim.commit.Claim = true
	b.add("replication_ownership_transition", "commit_v4", claim.commit)
	s.vmRevision++
	fsmCorpusReplicationFinishForcedMove(b, s, claim)
	b.add("replication_node", "unfreeze", ReplicationNodeUnfreeze{NodeID: fsmCorpusNodeB})

	b.add("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.vm.ID, fsmCorpusNodeC, 4, b.at(), "corpus-rep-3102-g4", 1, ReplicationTargetCommittedRecord, ""))
	b.add("replication_lease", "upsert_batch_v2", []ReplicationLease{
		fsmCorpusReplicationLease(s.vm, fsmCorpusNodeA, 4, 2, b.at().Add(30*time.Second), "renew"),
	})
	relinquish := ReplicationLeaseRelinquish{
		PolicyID: s.vm.ID, OwnerNodeID: fsmCorpusNodeA, OwnerEpoch: 4, GuestStopped: true, Reason: " pool_tank_faulted ",
	}
	running := relinquish
	running.GuestStopped = false
	b.reject("replication_lease", "relinquish", running)
	b.reject("replication_lease", "relinquish", ReplicationLeaseRelinquish{PolicyID: s.vm.ID, OwnerNodeID: fsmCorpusNodeB, OwnerEpoch: 4, GuestStopped: true})
	b.add("replication_lease", "relinquish", relinquish)
	b.add("replication_lease", "relinquish", relinquish)
	b.add("replication_lease", "upsert_batch_v2", []ReplicationLease{
		fsmCorpusReplicationLease(s.vm, fsmCorpusNodeA, 4, 3, b.at().Add(30*time.Second), "renew"),
	})
	reclaim := ReplicationLeaseRelinquish{PolicyID: s.vm.ID, OwnerNodeID: fsmCorpusNodeA, OwnerEpoch: 4, Reason: "pool_recovered", Reclaim: true}
	b.add("replication_lease", "relinquish", reclaim)
	b.add("replication_lease", "upsert_batch_v2", []ReplicationLease{
		fsmCorpusReplicationLease(s.vm, fsmCorpusNodeA, 4, 4, b.at().Add(30*time.Second), "renew"),
	})
	relinquish.Reason = "pool_tank_faulted"
	b.add("replication_lease", "relinquish", relinquish)

	handoff := fsmCorpusReplicationForcedMove(b, s, fsmCorpusReplicationMove{
		run: "corpus-rep-force-3102-4", from: fsmCorpusNodeA, to: fsmCorpusNodeC, epoch: 4,
		generation: "corpus-rep-3102-g4", reason: "pool_degraded", eventID: 3414,
		targets: []string{fsmCorpusNodeA, fsmCorpusNodeB},
	})
	b.add("replication_policy_transition", "begin_v2", handoff.begin)
	s.vmRevision++
	b.add("replication_ownership_transition", "commit_v4", handoff.commit)
	s.vmRevision++
	fsmCorpusReplicationFinishForcedMove(b, s, handoff)

	b.add("replication_guest_operation", "acquire", ReplicationGuestOperationAcquire{
		GuestType: ReplicationGuestTypeVM, GuestID: fsmCorpusReplicationVMGuest, Operation: ReplicationGuestOperationRestore,
		Token: "corpus-rep-restore-3102", OwnerNodeID: fsmCorpusNodeC, TaskID: 3701, AcquiredAt: b.at(),
	})
	b.wait(5 * time.Minute)
	forceDelete := ReplicationPolicyForceDelete{
		PolicyID: s.vm.ID, ExpectedOwnerEpoch: 5, RequestedBy: " alicia@sylve ", Reason: " corpus-rep: node C was lost with vm 3102 ",
	}
	b.reject("replication_policy", "force_delete", ReplicationPolicyForceDelete{PolicyID: s.vm.ID, ExpectedOwnerEpoch: 4})
	b.reject("replication_policy", "delete", commandID{ID: s.vm.ID})
	b.add("replication_policy", "force_delete", forceDelete)
	b.reject("replication_policy", "force_delete", forceDelete)
	b.add("replication_lease", "upsert", fsmCorpusReplicationLease(s.vm, fsmCorpusNodeC, 5, 2, b.at().Add(30*time.Second), "renew"))
	b.reject("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.vm.ID, fsmCorpusNodeA, 5, b.at(), "corpus-rep-3102-g5", 1, "", ""))
}

type fsmCorpusReplicationMove struct {
	run        string
	from       string
	to         string
	epoch      uint64
	generation string
	reason     string
	eventID    uint
	targets    []string
	begin      ReplicationPolicyTransitionBegin
	commit     ReplicationOwnershipTransitionPayload
}

func fsmCorpusReplicationForcedMove(b *fsmCorpusBuilder, s *fsmCorpusReplicationState, move fsmCorpusReplicationMove) fsmCorpusReplicationMove {
	transition := fsmCorpusReplicationWithGeneration(ReplicationPolicyTransition{
		State: ReplicationTransitionStateDemoting, RunID: move.run, Reason: move.reason,
		SourceNodeID: move.from, TargetNodeID: move.to, OwnerEpoch: move.epoch,
		RequestedAt: fsmCorpusReplicationTime(b.at()), AllowUnsafe: true, TriggerValidationRun: true,
		OriginalSourceNodeID: move.from,
	}, move.generation, move.epoch, 1)
	move.begin = ReplicationPolicyTransitionBegin{
		PolicyID: s.vm.ID, ExpectedOwnerEpoch: move.epoch, Transition: transition, ProtectionState: ReplicationProtectionStateSuspended,
	}
	promoted := transition
	promoted.State = ReplicationTransitionStatePromoting
	promoted.OwnerEpoch = move.epoch + 1
	promoted.PromotedAt = fsmCorpusReplicationTime(b.at().Add(3 * time.Second))
	targets := make([]ReplicationPolicyTarget, 0, len(move.targets))
	for _, node := range move.targets {
		targets = append(targets, ReplicationPolicyTarget{NodeID: node, Weight: 100})
	}
	move.commit = ReplicationOwnershipTransitionPayload{
		PolicyID: s.vm.ID, ExpectedActiveNodeID: move.from, ExpectedOwnerEpoch: move.epoch,
		ExpectedTransitionRunID: move.run, ActiveNodeID: move.to, SourceNodeID: fsmCorpusReplicationString(move.to),
		OwnerEpoch: move.epoch + 1, ReplaceTargets: true, Targets: targets,
		Lease:      fsmCorpusReplicationLease(s.vm, move.to, move.epoch+1, 1, b.at().Add(time.Minute), move.reason),
		Transition: promoted, ProtectionState: ReplicationProtectionStateSuspended,
	}
	return move
}

func fsmCorpusReplicationFinishForcedMove(b *fsmCorpusBuilder, s *fsmCorpusReplicationState, move fsmCorpusReplicationMove) {
	s.vm.ActiveNodeID, s.vm.SourceNodeID, s.vm.OwnerEpoch = move.to, move.to, move.epoch+1
	completed := fsmCorpusReplicationCompleted(move.commit.Transition, b.at())
	completed.PolicyID = s.vm.ID
	b.add("replication_policy_transition", "update", completed)
	s.vmRevision++
	event := fsmCorpusReplicationEvent(move.eventID, s.vm, move.run, "active", "corpus-rep: vm 3102 forced onto "+move.to, move.from, move.to, *move.begin.Transition.RequestedAt)
	event.CompletedAt = fsmCorpusReplicationTime(b.at())
	event.UpdatedAt = b.at()
	b.add("replication_transition_event", "create", event)
}

func fsmCorpusReplicationDeletion(b *fsmCorpusBuilder, s *fsmCorpusReplicationState) {
	deleting := ReplicationPolicyProtectionStateUpdate{PolicyID: s.jail.ID, ExpectedOwnerEpoch: 2, State: ReplicationProtectionStateDeleting}
	b.reject("replication_policy", "delete", commandID{ID: s.jail.ID})
	b.add("replication_policy_protection_state", "update", deleting)
	s.jailRevision++
	b.reject("replication_policy_protection_state", "update", ReplicationPolicyProtectionStateUpdate{PolicyID: s.jail.ID, ExpectedOwnerEpoch: 2, State: ReplicationProtectionStateArmed})
	b.reject("replication_policy", "update_v2", ReplicationPolicyPayload{Policy: s.jail, ExpectedOwnerEpoch: 2, Targets: []ReplicationPolicyTarget{{NodeID: fsmCorpusNodeC, Weight: 100}}})
	b.reject("replication_target_readiness", "update_v3", fsmCorpusReplicationReady(s.jail.ID, fsmCorpusNodeC, 2, b.at(), "corpus-rep-3101-g6", 2, "", ""))
	b.reject("replication_policy_transition", "begin_v2", ReplicationPolicyTransitionBegin{
		PolicyID: s.jail.ID, ExpectedOwnerEpoch: 2, Transition: ReplicationPolicyTransition{
			State: ReplicationTransitionStateDemoting, RunID: "corpus-rep-move-3001-3", SourceNodeID: fsmCorpusNodeB,
			TargetNodeID: fsmCorpusNodeC, OwnerEpoch: 2, RequestedAt: fsmCorpusReplicationTime(b.at()),
		},
	})
	b.reject("replication_protection_state", "cancel_delete", ReplicationPolicyCancelDelete{PolicyID: s.jail.ID, ExpectedOwnerEpoch: 1})
	b.add("replication_protection_state", "cancel_delete", ReplicationPolicyCancelDelete{PolicyID: s.jail.ID, ExpectedOwnerEpoch: 2})
	b.reject("replication_protection_state", "cancel_delete", ReplicationPolicyCancelDelete{PolicyID: s.jail.ID, ExpectedOwnerEpoch: 2})

	resumed := b.at().Truncate(15 * time.Minute).Add(15 * time.Minute)
	b.add("replication_policy_schedule", "decide", ReplicationPolicyScheduleDecision{
		PolicyID: s.jail.ID, ExpectedScheduleRevision: s.jailRevision, ExpectedOwnerEpoch: 2,
		ExpectedNextRunAt: fsmCorpusReplicationTime(s.jailNext), NextRunAt: fsmCorpusReplicationTime(resumed),
		DecidedAt: b.at(), SetRuntime: true, LastRunAt: fsmCorpusReplicationTime(b.at()),
		LastStatus: " Blocked ", LastError: " corpus-rep: runs missed while the policy moved ",
	})
	s.jailRevision++
	s.jailNext = resumed
	fsmCorpusReplicationWaitUntil(b, s.jailNext)
	runToken := "corpus-rep-run-3001-3"
	b.add("replication_policy_schedule", "decide", ReplicationPolicyScheduleDecision{
		PolicyID: s.jail.ID, ExpectedScheduleRevision: s.jailRevision, ExpectedOwnerEpoch: 2,
		ExpectedNextRunAt: fsmCorpusReplicationTime(s.jailNext), NextRunAt: fsmCorpusReplicationTime(s.jailNext.Add(15 * time.Minute)),
		DecidedAt: b.at(), ClaimToken: runToken, HolderNodeID: fsmCorpusNodeB, Scheduled: true,
		OccurrenceAt: fsmCorpusReplicationTime(s.jailNext), PublishAfter: fsmCorpusReplicationTime(b.at()),
	})
	s.jailRevision++
	runRevision := s.jailRevision
	b.add("replication_policy_protection_state", "update", deleting)
	s.jailRevision++
	b.reject("replication_policy", "delete", commandID{ID: s.jail.ID})
	b.reject("replication_policy_schedule", "start", ReplicationRunOperationTransition{
		PolicyID: s.jail.ID, Token: runToken, HolderNodeID: fsmCorpusNodeB, OccurredAt: b.at(),
	})
	b.add("replication_policy_schedule", "complete", ReplicationPolicyRunResult{
		PolicyID: s.jail.ID, Token: runToken, HolderNodeID: fsmCorpusNodeB, ScheduleRevision: runRevision,
		OwnerEpoch: 2, CompletedAt: b.at(), LastStatus: "interrupted", LastError: "corpus-rep: policy is being deleted",
		NextRunAt: fsmCorpusReplicationTime(s.jailNext.Add(15 * time.Minute)),
	})
	b.add("replication_policy", "delete", commandID{ID: s.jail.ID})
	b.reject("replication_policy", "delete", commandID{ID: s.jail.ID})
	b.add("replication_policy", "delete", commandID{})
	b.add("replication_lease", "upsert_batch_v2", []ReplicationLease{
		fsmCorpusReplicationLease(s.jail, fsmCorpusNodeB, 2, 9, b.at().Add(30*time.Second), "renew"),
		{},
	})
	b.add("replication_lease", "upsert_batch_v2", nil)
}
