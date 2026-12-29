// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"bytes"
	"crypto/ed25519"
	"math"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type fsmCorpusBackupsState struct {
	primary         BackupTarget
	provisioned     BackupTarget
	retried         BackupTarget
	primaryHostKey  string
	replacementKey  string
	provisionedKey  string
	retriedKey      string
	primaryRevision uint64
	dataset         BackupJob
	guest           BackupJob
	guestFence      BackupJobPlacementFence
	receipts        []time.Time
	pendingRestore  fsmCorpusBackupsRestore
}

type fsmCorpusBackupsOperation struct {
	jobID     uint
	token     string
	operation string
	holder    string
	request   string
}

func (o fsmCorpusBackupsOperation) acquire(revision uint64, at time.Time, requireEnabled bool) BackupJobOperationAcquire {
	return BackupJobOperationAcquire{
		HostKeyRevision: revision, JobID: o.jobID, Token: o.token, Operation: o.operation,
		HolderNodeID: o.holder, RequestPayload: o.request, AcquiredAt: at, RequireEnabledTarget: requireEnabled,
	}
}

func (o fsmCorpusBackupsOperation) transition(revision uint64, at time.Time) BackupJobOperationTransition {
	return BackupJobOperationTransition{
		HostKeyRevision: revision, JobID: o.jobID, Token: o.token, Operation: o.operation,
		HolderNodeID: o.holder, RequestPayload: o.request, OccurredAt: at, RequireEnabledTarget: true,
	}
}

type fsmCorpusBackupsRestore struct {
	token       string
	targetID    uint
	holder      string
	destination string
	request     string
}

func (r fsmCorpusBackupsRestore) acquire(revision uint64, at time.Time) BackupTargetRestoreOperationAcquire {
	return BackupTargetRestoreOperationAcquire{
		HostKeyRevision: revision, Token: r.token, TargetID: r.targetID, HolderNodeID: r.holder,
		DestinationDataset: r.destination, RequestPayload: r.request, AcquiredAt: at, RequireEnabledTarget: true,
	}
}

func (r fsmCorpusBackupsRestore) transition(revision uint64, at time.Time) BackupTargetRestoreOperationTransition {
	return BackupTargetRestoreOperationTransition{
		HostKeyRevision: revision, Token: r.token, TargetID: r.targetID, HolderNodeID: r.holder,
		DestinationDataset: r.destination, RequestPayload: r.request, OccurredAt: at, RequireEnabledTarget: true,
	}
}

func fsmCorpusBackupsHostKey(b *fsmCorpusBuilder, seed byte) string {
	b.t.Helper()
	private := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
	key, err := ssh.NewPublicKey(private.Public())
	if err != nil {
		b.t.Fatalf("corpus host key: %v", err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

func fsmCorpusBackupsEndpoint(b *fsmCorpusBuilder, target BackupTarget) string {
	b.t.Helper()
	endpoint, err := BackupTargetSSHEndpointFingerprint(&target)
	if err != nil {
		b.t.Fatalf("corpus endpoint for target %d: %v", target.ID, err)
	}
	return endpoint
}

func fsmCorpusBackupsTime(value time.Time) *time.Time {
	return &value
}

func fsmCorpusBackupsWaitUntil(b *fsmCorpusBuilder, at time.Time) {
	if gap := at.Sub(b.at()); gap > 0 {
		b.wait(gap)
	}
}

func fsmCorpusBackupsCreate(target BackupTarget, hostKey string, at time.Time) BackupTargetCreateV3 {
	return BackupTargetCreateV3{
		BackupTargetCreateV2: BackupTargetCreateV2{
			Target:              BackupTargetToReplicationPayload(target),
			ProposedFingerprint: BackupTargetConfigurationFingerprint(&target),
		},
		HostKey:    hostKey,
		OccurredAt: at,
	}
}

func fsmCorpusBackupsUpdate(existing, proposed BackupTarget, kind string) BackupTargetUpdateV2 {
	update := BackupTargetUpdateV2{
		TargetID:            existing.ID,
		Kind:                kind,
		ExpectedFingerprint: BackupTargetConfigurationFingerprint(&existing),
		ProposedFingerprint: BackupTargetConfigurationFingerprint(&proposed),
		Name:                proposed.Name,
		Description:         proposed.Description,
		Enabled:             proposed.Enabled,
	}
	if kind == BackupTargetUpdateKindRotateKey {
		update.SSHKey = proposed.SSHKey
	}
	return update
}

func fsmCorpusBackupsPrepare(token string, target BackupTarget, hostKey string, at time.Time) BackupTargetProvisionPrepare {
	return BackupTargetProvisionPrepare{
		HostKey:             hostKey,
		OccurredAt:          at,
		Token:               token,
		Target:              BackupTargetToReplicationPayload(target),
		ProposedFingerprint: BackupTargetConfigurationFingerprint(&target),
	}
}

func fsmCorpusBackupsProvisionResult(token string, target BackupTarget, failure string) BackupTargetProvisionTransition {
	return BackupTargetProvisionTransition{
		Token:               token,
		TargetID:            target.ID,
		ProposedFingerprint: BackupTargetConfigurationFingerprint(&target),
		Error:               failure,
	}
}

func fsmCorpusBackupsTrust(b *fsmCorpusBuilder, target BackupTarget, expected uint64, key string, at time.Time) BackupTargetSSHHostTrustChange {
	b.t.Helper()
	return BackupTargetSSHHostTrustChange{
		TargetID:            target.ID,
		EndpointFingerprint: fsmCorpusBackupsEndpoint(b, target),
		ExpectedRevision:    expected,
		PublicKey:           key,
		OccurredAt:          at,
	}
}

func fsmCorpusBackupsReady(target BackupTarget, node string, revision uint64, at time.Time) BackupTargetNodeReadinessUpdate {
	return BackupTargetNodeReadinessUpdate{
		HostKeyRevision:     revision,
		TargetID:            target.ID,
		NodeID:              node,
		TargetFingerprint:   BackupTargetConnectivityFingerprint(&target),
		ValidationSucceeded: true,
		LastVerifiedAt:      at,
		ReadyUntil:          fsmCorpusBackupsTime(at.Add(15 * time.Minute)),
	}
}

func fsmCorpusBackupsNotReady(target BackupTarget, node string, revision uint64, at time.Time, lastError string) BackupTargetNodeReadinessUpdate {
	return BackupTargetNodeReadinessUpdate{
		HostKeyRevision:   revision,
		TargetID:          target.ID,
		NodeID:            node,
		TargetFingerprint: BackupTargetConnectivityFingerprint(&target),
		LastVerifiedAt:    at,
		LastError:         lastError,
	}
}

func fsmCorpusBackupsClaim(job BackupJob, revision uint64, token, holder string, next, at time.Time) BackupJobScheduleDecision {
	return BackupJobScheduleDecision{
		HostKeyRevision:          revision,
		JobID:                    job.ID,
		ExpectedScheduleRevision: job.ScheduleRevision,
		ExpectedNextRunAt:        job.NextRunAt,
		NextRunAt:                fsmCorpusBackupsTime(next),
		DecidedAt:                at,
		ClaimToken:               token,
		HolderNodeID:             holder,
		OccurrenceAt:             fsmCorpusBackupsTime(*job.NextRunAt),
		PublishAfter:             fsmCorpusBackupsTime(at),
	}
}

func fsmCorpusBackupsRunResult(job BackupJob, token string, revision uint64, status, lastError string, next, at time.Time) BackupJobRunResult {
	encrypted := status == "success"
	return BackupJobRunResult{
		JobID:            job.ID,
		Token:            token,
		HolderNodeID:     job.RunnerNodeID,
		ScheduleRevision: revision,
		CompletedAt:      at,
		LastStatus:       status,
		LastError:        lastError,
		NextRunAt:        fsmCorpusBackupsTime(next),
		Encrypted:        &encrypted,
	}
}

func fsmCorpusBackups(b *fsmCorpusBuilder) {
	s := &fsmCorpusBackupsState{
		primaryHostKey: fsmCorpusBackupsHostKey(b, 0x21),
		replacementKey: fsmCorpusBackupsHostKey(b, 0x22),
		provisionedKey: fsmCorpusBackupsHostKey(b, 0x23),
		retriedKey:     fsmCorpusBackupsHostKey(b, 0x24),
	}
	fsmCorpusBackupsTargetCreate(b, s)
	fsmCorpusBackupsProvision(b, s)
	fsmCorpusBackupsHostTrust(b, s)
	fsmCorpusBackupsReadiness(b, s)
	fsmCorpusBackupsTargetMetadata(b, s)
	fsmCorpusBackupsJobCreate(b, s)
	fsmCorpusBackupsJobRuntime(b, s)
	fsmCorpusBackupsJobOperations(b, s)
	fsmCorpusBackupsSchedule(b, s)
	fsmCorpusBackupsRetention(b, s)
	fsmCorpusBackupsJobUpdate(b, s)
	fsmCorpusBackupsRestores(b, s)
	fsmCorpusBackupsTeardown(b, s)
}

func fsmCorpusBackupsTargetCreate(b *fsmCorpusBuilder, s *fsmCorpusBackupsState) {
	s.primary = BackupTarget{
		ID: 2001, Name: "corpus-primary", SSHHost: "backup@203.0.113.10", SSHPort: 22,
		SSHKey: "corpus-login-key-primary-1", BackupRoot: "tank/corpus", Description: "primary target", Enabled: true,
	}
	b.reject("backup_target", "create_v3", fsmCorpusBackupsCreate(s.primary, "", b.at()))
	b.reject("backup_target", "create_v3", fsmCorpusBackupsCreate(s.primary, "ssh-ed25519 corpus-not-base64", b.at()))
	withoutLoginKey := s.primary
	withoutLoginKey.SSHKey = ""
	b.reject("backup_target", "create_v3", fsmCorpusBackupsCreate(withoutLoginKey, s.primaryHostKey, b.at()))
	mismatched := fsmCorpusBackupsCreate(s.primary, s.primaryHostKey, b.at())
	mismatched.ProposedFingerprint = BackupTargetConfigurationFingerprint(&withoutLoginKey)
	b.reject("backup_target", "create_v3", mismatched)
	unsafeHost := s.primary
	unsafeHost.SSHHost = "-oProxyCommand=sh"
	b.reject("backup_target", "create_v3", fsmCorpusBackupsCreate(unsafeHost, s.primaryHostKey, b.at()))

	create := fsmCorpusBackupsCreate(s.primary, s.primaryHostKey, b.at())
	b.add("backup_target", "create_v3", create)
	b.add("backup_target", "create_v3", create)
	s.primaryRevision = 1

	redescribed := s.primary
	redescribed.Description = "a different target under the same id"
	b.reject("backup_target", "create_v3", fsmCorpusBackupsCreate(redescribed, s.primaryHostKey, b.at()))
	renumbered := s.primary
	renumbered.ID = 2009
	b.reject("backup_target", "create_v3", fsmCorpusBackupsCreate(renumbered, s.primaryHostKey, b.at()))
}

func fsmCorpusBackupsProvision(b *fsmCorpusBuilder, s *fsmCorpusBackupsState) {
	s.provisioned = BackupTarget{
		ID: 2002, Name: "corpus-provisioned", SSHHost: "zfs@198.51.100.20", SSHPort: 2222,
		SSHKey: "corpus-login-key-provisioned", BackupRoot: "pool/corpus/provisioned", CreateBackupRoot: true,
		Description: "created by root provisioning", Enabled: true,
	}
	token := "corpus-provision-2002"
	b.reject("backup_target_provision", "prepare_v2", fsmCorpusBackupsPrepare(token, s.provisioned, "", b.at()))
	unauthorized := s.provisioned
	unauthorized.CreateBackupRoot = false
	b.reject("backup_target_provision", "prepare_v2", fsmCorpusBackupsPrepare(token, unauthorized, s.provisionedKey, b.at()))
	mismatched := fsmCorpusBackupsPrepare(token, s.provisioned, s.provisionedKey, b.at())
	mismatched.ProposedFingerprint = BackupTargetConfigurationFingerprint(&unauthorized)
	b.reject("backup_target_provision", "prepare_v2", mismatched)
	takenID := s.provisioned
	takenID.ID = s.primary.ID
	b.reject("backup_target_provision", "prepare_v2", fsmCorpusBackupsPrepare(token, takenID, s.provisionedKey, b.at()))
	takenName := s.provisioned
	takenName.Name = s.primary.Name
	b.reject("backup_target_provision", "prepare_v2", fsmCorpusBackupsPrepare(token, takenName, s.provisionedKey, b.at()))

	prepare := fsmCorpusBackupsPrepare(token, s.provisioned, s.provisionedKey, b.at())
	b.add("backup_target_provision", "prepare_v2", prepare)
	b.add("backup_target_provision", "prepare_v2", prepare)
	changed := s.provisioned
	changed.Description = "changed while provisioning"
	b.reject("backup_target_provision", "prepare_v2", fsmCorpusBackupsPrepare(token, changed, s.provisionedKey, b.at()))
	b.reject("backup_target_provision", "prepare_v2", fsmCorpusBackupsPrepare("corpus-provision-2002-second", s.provisioned, s.provisionedKey, b.at()))
	b.reject("backup_target", "create_v3", fsmCorpusBackupsCreate(s.provisioned, s.provisionedKey, b.at()))

	complete := fsmCorpusBackupsProvisionResult(token, s.provisioned, "")
	b.reject("backup_target_provision", "complete", fsmCorpusBackupsProvisionResult("corpus-provision-unknown", s.provisioned, ""))
	b.reject("backup_target_provision", "complete", fsmCorpusBackupsProvisionResult(token, changed, ""))
	b.reject("backup_target_provision", "fail", complete)
	b.add("backup_target_provision", "complete", complete)
	b.add("backup_target_provision", "complete", complete)
	b.reject("backup_target_provision", "fail", fsmCorpusBackupsProvisionResult(token, s.provisioned, "failed after completion"))
	b.add("backup_target_provision", "prepare_v2", prepare)

	s.retried = BackupTarget{
		ID: 2003, Name: "corpus-retried", SSHHost: "backup@192.0.2.30", SSHPort: 22,
		SSHKey: "corpus-login-key-retried", BackupRoot: "tank/corpus/retried", CreateBackupRoot: true, Enabled: true,
	}
	first := fsmCorpusBackupsPrepare("corpus-provision-2003-first", s.retried, s.retriedKey, b.at())
	b.add("backup_target_provision", "prepare_v2", first)
	failed := fsmCorpusBackupsProvisionResult(first.Token, s.retried, "zfs create tank/corpus/retried: permission denied")
	b.add("backup_target_provision", "fail", failed)
	b.add("backup_target_provision", "fail", failed)
	b.reject("backup_target_provision", "fail", fsmCorpusBackupsProvisionResult(first.Token, s.retried, "a different failure"))
	b.reject("backup_target_provision", "complete", fsmCorpusBackupsProvisionResult(first.Token, s.retried, ""))
	second := fsmCorpusBackupsPrepare("corpus-provision-2003-second", s.retried, s.retriedKey, b.at())
	b.add("backup_target_provision", "prepare_v2", second)
	b.add("backup_target_provision", "complete", fsmCorpusBackupsProvisionResult(second.Token, s.retried, ""))
}

func fsmCorpusBackupsHostTrust(b *fsmCorpusBuilder, s *fsmCorpusBackupsState) {
	b.reject("backup_target_ssh_host_trust", "initialize_all_v1", BackupTargetSSHHostTrustChange{})
	b.add("backup_target_ssh_host_trust", "initialize_all_v1", BackupTargetSSHHostTrustChange{OccurredAt: b.at()})
	b.add("backup_target_ssh_host_trust", "initialize_all_v1", BackupTargetSSHHostTrustChange{OccurredAt: b.at()})

	b.add("backup_target_ssh_host_trust", "initialize_v1", fsmCorpusBackupsTrust(b, s.primary, 0, "", b.at()))
	b.reject("backup_target_ssh_host_trust", "initialize_v1", fsmCorpusBackupsTrust(b, s.primary, 0, s.replacementKey, b.at()))
	wrongEndpoint := fsmCorpusBackupsTrust(b, s.primary, 0, "", b.at())
	wrongEndpoint.EndpointFingerprint = fsmCorpusBackupsEndpoint(b, s.provisioned)
	b.reject("backup_target_ssh_host_trust", "initialize_v1", wrongEndpoint)

	b.reject("backup_target_ssh_host_trust", "install_v1", fsmCorpusBackupsTrust(b, s.primary, 1, s.replacementKey, b.at()))
	b.reject("backup_target_ssh_host_trust", "install_v1", fsmCorpusBackupsTrust(b, s.primary, 1, "ssh-ed25519 AAAA", b.at()))
	b.reject("backup_target_ssh_host_trust", "install_v1", fsmCorpusBackupsTrust(b, s.primary, math.MaxUint64, s.replacementKey, b.at()))
	b.reject("backup_target_ssh_host_trust", "reset_v1", fsmCorpusBackupsTrust(b, s.primary, 1, s.replacementKey, b.at()))
}

func fsmCorpusBackupsReadiness(b *fsmCorpusBuilder, s *fsmCorpusBackupsState) {
	b.add("backup_target_readiness", "update_v2", fsmCorpusBackupsReady(s.primary, fsmCorpusNodeA, 1, b.at()))
	b.add("backup_target_readiness", "update_v2", fsmCorpusBackupsNotReady(s.primary, fsmCorpusNodeB, 1, b.at(),
		"ssh: connect to host 203.0.113.10 port 22: connection refused"))
	b.add("backup_target_readiness", "update_v2", fsmCorpusBackupsReady(s.primary, fsmCorpusNodeA, 1, b.at()))
	b.reject("backup_target_readiness", "update_v2", fsmCorpusBackupsReady(s.primary, fsmCorpusNodeC, 0, b.at()))
	b.reject("backup_target_readiness", "update_v2", fsmCorpusBackupsReady(s.primary, fsmCorpusNodeC, 7, b.at()))
	wrongFingerprint := fsmCorpusBackupsReady(s.primary, fsmCorpusNodeC, 1, b.at())
	wrongFingerprint.TargetFingerprint = BackupTargetConnectivityFingerprint(&s.provisioned)
	b.reject("backup_target_readiness", "update_v2", wrongFingerprint)
	expired := fsmCorpusBackupsReady(s.primary, fsmCorpusNodeC, 1, b.at())
	expired.ReadyUntil = fsmCorpusBackupsTime(expired.LastVerifiedAt.Add(-time.Minute))
	b.reject("backup_target_readiness", "update_v2", expired)
	b.reject("backup_target_readiness", "update_v2", fsmCorpusBackupsNotReady(s.primary, fsmCorpusNodeC, 1, b.at(), "  "))

	reset := fsmCorpusBackupsTrust(b, s.primary, 1, "", b.at())
	b.add("backup_target_ssh_host_trust", "reset_v1", reset)
	b.add("backup_target_ssh_host_trust", "reset_v1", reset)
	b.reject("backup_target_ssh_host_trust", "reset_v1", fsmCorpusBackupsTrust(b, s.primary, 1, "", b.at()))
	b.reject("backup_target_readiness", "update_v2", fsmCorpusBackupsReady(s.primary, fsmCorpusNodeA, 2, b.at()))
	b.reject("backup_target_readiness", "update_v2", fsmCorpusBackupsReady(s.primary, fsmCorpusNodeA, 1, b.at()))
	b.add("backup_target_readiness", "update_v2", fsmCorpusBackupsNotReady(s.primary, fsmCorpusNodeA, 2, b.at(),
		"backup_target_host_key_unlearned"))

	install := fsmCorpusBackupsTrust(b, s.primary, 2, s.replacementKey+" root@corpus-backup", b.at())
	b.add("backup_target_ssh_host_trust", "install_v1", install)
	b.add("backup_target_ssh_host_trust", "install_v1", install)
	s.primaryRevision = 3

	b.add("backup_target_readiness", "update_v2", fsmCorpusBackupsReady(s.primary, fsmCorpusNodeA, s.primaryRevision, b.at()))
	b.add("backup_target_readiness", "update_v2", fsmCorpusBackupsReady(s.primary, fsmCorpusNodeB, s.primaryRevision, b.at()))
	b.add("backup_target_readiness", "update_v2", fsmCorpusBackupsReady(s.provisioned, fsmCorpusNodeA, 1, b.at()))
}

func fsmCorpusBackupsTargetMetadata(b *fsmCorpusBuilder, s *fsmCorpusBackupsState) {
	renamed := s.primary
	renamed.Name = "corpus-primary-renamed"
	renamed.Description = "renamed primary target"
	update := fsmCorpusBackupsUpdate(s.primary, renamed, BackupTargetUpdateKindMetadata)

	missingTarget := update
	missingTarget.TargetID = 2999
	b.reject("backup_target", "update_v2", missingTarget)
	unknownKind := update
	unknownKind.Kind = "rename"
	b.reject("backup_target", "update_v2", unknownKind)
	smuggled := update
	smuggled.Description = "not what was fingerprinted"
	b.reject("backup_target", "update_v2", smuggled)
	clashing := s.primary
	clashing.Name = s.provisioned.Name
	b.reject("backup_target", "update_v2", fsmCorpusBackupsUpdate(s.primary, clashing, BackupTargetUpdateKindMetadata))
	rotated := s.primary
	rotated.SSHKey = "corpus-login-key-primary-2"
	rotated.Enabled = false
	b.reject("backup_target", "update_v2", fsmCorpusBackupsUpdate(s.primary, rotated, BackupTargetUpdateKindRotateKey))

	b.add("backup_target", "update_v2", update)
	b.add("backup_target", "update_v2", update)
	concurrent := s.primary
	concurrent.Description = "an edit based on the old name"
	b.reject("backup_target", "update_v2", fsmCorpusBackupsUpdate(s.primary, concurrent, BackupTargetUpdateKindMetadata))
	s.primary = renamed
}

func fsmCorpusBackupsJobCreate(b *fsmCorpusBuilder, s *fsmCorpusBackupsState) {
	s.dataset = BackupJob{
		ID: 2101, Name: "corpus-dataset", TargetID: s.primary.ID, RunnerNodeID: fsmCorpusNodeA,
		Mode: BackupJobModeDataset, SourceDataset: "tank/data", DestSuffix: "data", PruneKeepLast: 7,
		PruneTarget: true, Recursive: true, CronExpr: "0 * * * *", Enabled: true,
		NextRunAt: fsmCorpusBackupsTime(fsmCorpusEpoch.Add(time.Hour)),
	}
	receipt := fsmCorpusBackupsReady(s.primary, fsmCorpusNodeA, s.primaryRevision, b.at())

	invalidMode := s.dataset
	invalidMode.Mode = "zvol"
	b.reject("backup_job", "create", BackupJobCommandPayload{Job: invalidMode})
	otherRunner := fsmCorpusBackupsReady(s.primary, fsmCorpusNodeB, s.primaryRevision, b.at())
	b.reject("backup_job", "create", BackupJobCommandPayload{Job: s.dataset, TargetReadiness: &otherRunner})
	unreachable := fsmCorpusBackupsNotReady(s.primary, fsmCorpusNodeA, s.primaryRevision, b.at(), "permission denied (publickey)")
	b.reject("backup_job", "create", BackupJobCommandPayload{Job: s.dataset, TargetReadiness: &unreachable})
	staleTrust := fsmCorpusBackupsReady(s.primary, fsmCorpusNodeA, 1, b.at())
	b.reject("backup_job", "create", BackupJobCommandPayload{Job: s.dataset, TargetReadiness: &staleTrust})
	b.add("backup_job", "create", BackupJobCommandPayload{Job: s.dataset, TargetReadiness: &receipt})

	s.guest = BackupJob{
		ID: 2102, Name: "corpus-vm", TargetID: s.primary.ID, RunnerNodeID: fsmCorpusNodeB,
		Mode: BackupJobModeVM, SourceDataset: "tank/sylve/virtual-machines/2201", DestSuffix: "vm-2201",
		PruneKeepGenerations: 3, StopBeforeBackup: true, IncludeImages: true, CronExpr: "30 2 * * *", Enabled: true,
		NextRunAt: fsmCorpusBackupsTime(fsmCorpusEpoch.Add(2*time.Hour + 30*time.Minute)),
	}
	s.guestFence = BackupJobPlacementFence{GuestType: ReplicationGuestTypeVM, GuestID: 2201, RunnerNodeID: fsmCorpusNodeB}
	wrongRunner := s.guestFence
	wrongRunner.RunnerNodeID = fsmCorpusNodeC
	b.reject("backup_job", "create", BackupJobCommandPayload{Job: s.guest, PlacementFence: &wrongRunner})
	replicated := s.guestFence
	replicated.PolicyPresent = true
	replicated.PolicyID = 2301
	replicated.PolicyEnabled = true
	replicated.PolicySourceNodeID = fsmCorpusNodeB
	b.reject("backup_job", "create", BackupJobCommandPayload{Job: s.guest, PlacementFence: &replicated})
	wrongGuest := s.guestFence
	wrongGuest.GuestType = ReplicationGuestTypeJail
	b.reject("backup_job", "create", BackupJobCommandPayload{Job: s.guest, PlacementFence: &wrongGuest})
	b.add("backup_job", "create", BackupJobCommandPayload{Job: s.guest, PlacementFence: &s.guestFence})

	recreated := s.dataset
	recreated.Name = "corpus-dataset-recreated"
	recreated.PruneKeepLast = 14
	b.add("backup_job", "create", BackupJobCommandPayload{Job: recreated})
	s.dataset = recreated
}

func fsmCorpusBackupsJobRuntime(b *fsmCorpusBuilder, s *fsmCorpusBackupsState) {
	b.add("backup_job_friendly_source", "update", backupJobFriendlySource{
		JobIDs: []uint{s.dataset.ID, s.guest.ID, s.dataset.ID, 0}, FriendlySrc: "  Corpus data  ",
	})
	s.dataset.FriendlySrc = "Corpus data"
	s.guest.FriendlySrc = "Corpus data"
	b.reject("backup_job_friendly_source", "update", backupJobFriendlySource{JobIDs: []uint{s.dataset.ID}, FriendlySrc: "   "})
	b.add("backup_job_friendly_source", "update", backupJobFriendlySource{JobIDs: []uint{0, 0}, FriendlySrc: "nobody"})

	encrypted := true
	ranAt := b.at()
	next := fsmCorpusEpoch.Add(2 * time.Hour)
	b.add("backup_job_state", "update", backupJobState{
		JobID: s.dataset.ID, LastRunAt: &ranAt, LastStatus: "Success", NextRunAt: &next, Encrypted: &encrypted,
	})
	s.dataset.NextRunAt = &next
	s.dataset.Encrypted = true
	b.reject("backup_job_state", "update", backupJobState{LastRunAt: &ranAt, LastStatus: "success", NextRunAt: &next})
	b.reject("backup_job_state", "update", backupJobState{JobID: s.dataset.ID, LastRunAt: &ranAt, LastStatus: "  ", NextRunAt: &next})
	b.reject("backup_job_state", "update", backupJobState{JobID: s.dataset.ID, LastRunAt: &ranAt, LastStatus: "partial", NextRunAt: &next})
	guestRanAt := b.at()
	b.add("backup_job_state", "update", backupJobState{
		JobID: s.guest.ID, LastRunAt: &guestRanAt, LastStatus: " FAILED ", LastError: "  zfs send: broken pipe  ",
		NextRunAt: s.guest.NextRunAt,
	})
	b.add("backup_job_state", "update", backupJobState{JobID: 2998, LastStatus: "blocked"})
	nextOnly := fsmCorpusEpoch.Add(3 * time.Hour)
	b.add("backup_job_state", "update", backupJobState{JobID: s.dataset.ID, NextRunOnly: true, NextRunAt: &nextOnly})
	s.dataset.NextRunAt = &nextOnly
}

func fsmCorpusBackupsJobOperations(b *fsmCorpusBuilder, s *fsmCorpusBackupsState) {
	manual := fsmCorpusBackupsOperation{
		jobID: s.dataset.ID, token: "corpus-backup-2101-manual", operation: BackupJobOperationBackup,
		holder: fsmCorpusNodeA, request: `{"trigger":"manual"}`,
	}
	b.reject("backup_job_operation", "acquire_v2", manual.acquire(0, b.at(), true))
	snapshot := manual
	snapshot.operation = "snapshot"
	b.reject("backup_job_operation", "acquire_v2", snapshot.acquire(s.primaryRevision, b.at(), true))
	wrongHolder := manual
	wrongHolder.holder = fsmCorpusNodeB
	b.reject("backup_job_operation", "acquire_v2", wrongHolder.acquire(s.primaryRevision, b.at(), true))
	b.reject("backup_job_operation", "acquire_v2", manual.acquire(2, b.at(), true))

	acquire := manual.acquire(s.primaryRevision, b.at(), true)
	b.add("backup_job_operation", "acquire_v2", acquire)
	s.dataset.ScheduleRevision++
	b.add("backup_job_operation", "acquire_v2", acquire)
	competing := manual
	competing.token = "corpus-backup-2101-competing"
	b.reject("backup_job_operation", "acquire_v2", competing.acquire(s.primaryRevision, b.at(), true))

	b.add("backup_job_schedule", "decide_v2", BackupJobScheduleDecision{
		JobID: s.dataset.ID, ExpectedScheduleRevision: s.dataset.ScheduleRevision,
		ExpectedNextRunAt: s.dataset.NextRunAt, NextRunAt: s.dataset.NextRunAt, DecidedAt: b.at(),
	})
	s.dataset.ScheduleRevision++

	b.reject("backup_job_operation", "start_v2", competing.transition(s.primaryRevision, b.at()))
	b.reject("backup_job_operation", "start_v2", manual.transition(0, b.at()))
	b.add("backup_job_operation", "start_v2", manual.transition(s.primaryRevision, b.at()))
	b.add("backup_job_operation", "start_v2", manual.transition(s.primaryRevision, b.at()))
	b.reject("backup_target_ssh_host_trust", "reset_v1", fsmCorpusBackupsTrust(b, s.primary, s.primaryRevision, "", b.at()))
	b.reject("backup_job", "delete", commandID{ID: s.dataset.ID})
	b.reject("backup_job_operation", "abort", manual.transition(s.primaryRevision, b.at()))
	b.reject("backup_job_operation", "release", manual.transition(s.primaryRevision, b.at()))
	b.add("backup_job_operation", "finish", manual.transition(s.primaryRevision, b.at()))
	b.add("backup_job_operation", "finish", manual.transition(s.primaryRevision, b.at()))
	b.reject("backup_job_operation", "start_v2", manual.transition(s.primaryRevision, b.at()))
	b.add("backup_job_operation", "release", manual.transition(s.primaryRevision, b.at()))
	b.add("backup_job_operation", "release", manual.transition(s.primaryRevision, b.at()))
	b.reject("backup_job_operation", "start_v2", manual.transition(s.primaryRevision, b.at()))

	restore := fsmCorpusBackupsOperation{
		jobID: s.dataset.ID, token: "corpus-restore-2101-manual", operation: BackupJobOperationRestore,
		holder: fsmCorpusNodeA, request: `{"snapshot":"tank/corpus/data@corpus-1","destination":"tank/data-restored"}`,
	}
	b.add("backup_job_operation", "acquire_v2", restore.acquire(s.primaryRevision, b.at(), true))
	s.dataset.ScheduleRevision++
	b.reject("backup_job_operation", "abort", competing.transition(s.primaryRevision, b.at()))
	b.add("backup_job_operation", "abort", restore.transition(s.primaryRevision, b.at()))
}

func fsmCorpusBackupsSchedule(b *fsmCorpusBuilder, s *fsmCorpusBackupsState) {
	coalesced := fsmCorpusEpoch.Add(4 * time.Hour)
	coalesce := BackupJobScheduleDecision{
		JobID: s.dataset.ID, ExpectedScheduleRevision: s.dataset.ScheduleRevision,
		ExpectedNextRunAt: s.dataset.NextRunAt, NextRunAt: &coalesced, DecidedAt: b.at(),
		SetRuntime: true, LastRunAt: fsmCorpusBackupsTime(b.at()), LastStatus: "Blocked", LastError: " missed while a restore held the job ",
	}
	stale := coalesce
	stale.ExpectedScheduleRevision--
	b.reject("backup_job_schedule", "decide_v2", stale)
	badStatus := coalesce
	badStatus.LastStatus = "pending"
	b.reject("backup_job_schedule", "decide_v2", badStatus)
	b.add("backup_job_schedule", "decide_v2", coalesce)
	s.dataset.ScheduleRevision++
	s.dataset.NextRunAt = &coalesced

	fsmCorpusBackupsWaitUntil(b, *s.dataset.NextRunAt)
	firstToken := "corpus-schedule-2101-1"
	firstNext := fsmCorpusEpoch.Add(5 * time.Hour)
	claim := fsmCorpusBackupsClaim(s.dataset, s.primaryRevision, firstToken, fsmCorpusNodeA, firstNext, b.at())
	withoutTrust := claim
	withoutTrust.HostKeyRevision = 0
	b.reject("backup_job_schedule", "decide_v2", withoutTrust)
	withoutOccurrence := claim
	withoutOccurrence.OccurrenceAt = nil
	b.reject("backup_job_schedule", "decide_v2", withoutOccurrence)
	wrongHolder := claim
	wrongHolder.HolderNodeID = fsmCorpusNodeB
	b.reject("backup_job_schedule", "decide_v2", wrongHolder)
	staleTrust := claim
	staleTrust.HostKeyRevision = 2
	b.reject("backup_job_schedule", "decide_v2", staleTrust)
	b.add("backup_job_schedule", "decide_v2", claim)
	b.add("backup_job_schedule", "decide_v2", claim)
	s.dataset.ScheduleRevision++
	s.dataset.NextRunAt = fsmCorpusBackupsTime(firstNext)
	firstRevision := s.dataset.ScheduleRevision
	b.reject("backup_job_schedule", "decide_v2", fsmCorpusBackupsClaim(s.dataset, s.primaryRevision, "corpus-schedule-2101-overlap",
		fsmCorpusNodeA, firstNext.Add(time.Hour), b.at()))
	reused := claim
	reused.JobID = s.guest.ID
	b.reject("backup_job_schedule", "decide_v2", reused)

	first := fsmCorpusBackupsOperation{jobID: s.dataset.ID, token: firstToken, operation: BackupJobOperationBackup, holder: fsmCorpusNodeA}
	b.add("backup_job_operation", "start_v2", first.transition(s.primaryRevision, b.at()))
	b.add("backup_job_operation", "finish", first.transition(s.primaryRevision, b.at()))
	result := fsmCorpusBackupsRunResult(s.dataset, firstToken, firstRevision, "success", "", firstNext, b.at())
	wrongToken := result
	wrongToken.Token = "corpus-schedule-2101-unknown"
	b.reject("backup_job_schedule", "complete", wrongToken)
	wrongRevision := result
	wrongRevision.ScheduleRevision--
	b.reject("backup_job_schedule", "complete", wrongRevision)
	runningStatus := result
	runningStatus.LastStatus = "running"
	b.reject("backup_job_schedule", "complete", runningStatus)
	b.add("backup_job_schedule", "complete", result)
	b.add("backup_job_schedule", "complete", result)
	rewritten := result
	rewritten.LastStatus = "failed"
	b.reject("backup_job_schedule", "complete", rewritten)
	s.dataset.ScheduleRevision++
	s.receipts = append(s.receipts, result.CompletedAt)

	fsmCorpusBackupsWaitUntil(b, *s.dataset.NextRunAt)
	secondToken := "corpus-schedule-2101-2"
	secondNext := fsmCorpusEpoch.Add(6 * time.Hour)
	b.add("backup_job_schedule", "decide_v2", fsmCorpusBackupsClaim(s.dataset, s.primaryRevision, secondToken, fsmCorpusNodeA, secondNext, b.at()))
	s.dataset.ScheduleRevision++
	secondRevision := s.dataset.ScheduleRevision
	edited := s.dataset
	edited.CronExpr = "15 * * * *"
	edited.NextRunAt = fsmCorpusBackupsTime(fsmCorpusEpoch.Add(6*time.Hour + 15*time.Minute))
	b.add("backup_job", "update", BackupJobCommandPayload{Job: edited})
	edited.ScheduleRevision++
	s.dataset = edited
	second := fsmCorpusBackupsOperation{jobID: s.dataset.ID, token: secondToken, operation: BackupJobOperationBackup, holder: fsmCorpusNodeA}
	b.reject("backup_job_operation", "start_v2", second.transition(s.primaryRevision, b.at()))
	superseded := fsmCorpusBackupsRunResult(s.dataset, secondToken, secondRevision, "interrupted", "superseded by a job edit", secondNext, b.at())
	b.add("backup_job_schedule", "complete", superseded)
	s.receipts = append(s.receipts, superseded.CompletedAt)

	fsmCorpusBackupsWaitUntil(b, *s.dataset.NextRunAt)
	thirdToken := "corpus-schedule-2101-3"
	thirdNext := fsmCorpusEpoch.Add(7*time.Hour + 15*time.Minute)
	b.add("backup_job_schedule", "decide_v2", fsmCorpusBackupsClaim(s.dataset, s.primaryRevision, thirdToken, fsmCorpusNodeA, thirdNext, b.at()))
	s.dataset.ScheduleRevision++
	thirdRevision := s.dataset.ScheduleRevision
	third := fsmCorpusBackupsOperation{jobID: s.dataset.ID, token: thirdToken, operation: BackupJobOperationBackup, holder: fsmCorpusNodeA}
	b.add("backup_job_operation", "start_v2", third.transition(s.primaryRevision, b.at()))
	b.wait(10 * time.Minute)
	failed := fsmCorpusBackupsRunResult(s.dataset, thirdToken, thirdRevision, "failed", "zfs receive: out of space", thirdNext, b.at())
	b.add("backup_job_schedule", "complete", failed)
	s.dataset.ScheduleRevision++
	s.dataset.NextRunAt = fsmCorpusBackupsTime(thirdNext)
	s.dataset.Encrypted = false
	s.receipts = append(s.receipts, failed.CompletedAt)
}

func fsmCorpusBackupsRetention(b *fsmCorpusBuilder, s *fsmCorpusBackupsState) {
	keepAll := ReplicatedRetentionDecision{
		ScheduledRunReceiptCutoff: fsmCorpusEpoch, ScheduledRunReceiptMaxRows: 100,
		GuestOperationReceiptCutoff: fsmCorpusEpoch, GuestOperationReceiptMaxRows: 100,
		ReplicationTransitionCutoff: fsmCorpusEpoch, ReplicationTransitionMaxRows: 100,
	}
	withoutCap := keepAll
	withoutCap.ScheduledRunReceiptMaxRows = 0
	b.reject("replicated_retention", "apply", withoutCap)
	withoutCutoff := keepAll
	withoutCutoff.GuestOperationReceiptCutoff = time.Time{}
	b.reject("replicated_retention", "apply", withoutCutoff)
	b.add("replicated_retention", "apply", keepAll)
	expireFirst := keepAll
	expireFirst.ScheduledRunReceiptCutoff = s.receipts[0].Add(time.Second)
	b.add("replicated_retention", "apply", expireFirst)
	capped := keepAll
	capped.ScheduledRunReceiptMaxRows = 1
	b.add("replicated_retention", "apply", capped)
}

func fsmCorpusBackupsJobUpdate(b *fsmCorpusBuilder, s *fsmCorpusBackupsState) {
	moved := s.guest
	moved.RunnerNodeID = fsmCorpusNodeC
	moved.CronExpr = "45 2 * * *"
	previous := s.guestFence
	next := BackupJobPlacementFence{GuestType: ReplicationGuestTypeVM, GuestID: 2201, RunnerNodeID: fsmCorpusNodeC}
	receipt := fsmCorpusBackupsReady(s.primary, fsmCorpusNodeC, s.primaryRevision, b.at())

	invalidMode := moved
	invalidMode.Mode = "bhyve"
	b.reject("backup_job", "update", BackupJobCommandPayload{Job: invalidMode})
	ghost := moved
	ghost.ID = 2998
	b.reject("backup_job", "update", BackupJobCommandPayload{Job: ghost})
	b.reject("backup_job", "update", BackupJobCommandPayload{Job: moved, PlacementFence: &next, PreviousPlacementFence: &next, TargetReadiness: &receipt})
	elsewhere := fsmCorpusBackupsReady(s.primary, fsmCorpusNodeA, s.primaryRevision, b.at())
	b.reject("backup_job", "update", BackupJobCommandPayload{Job: moved, PlacementFence: &next, PreviousPlacementFence: &previous, TargetReadiness: &elsewhere})
	b.add("backup_job", "update", BackupJobCommandPayload{Job: moved, PlacementFence: &next, PreviousPlacementFence: &previous, TargetReadiness: &receipt})
	s.guest = moved
	s.guestFence = next
}

func fsmCorpusBackupsRestores(b *fsmCorpusBuilder, s *fsmCorpusBackupsState) {
	restore := fsmCorpusBackupsRestore{
		token: "corpus-target-restore-2002-a", targetID: s.provisioned.ID, holder: fsmCorpusNodeA,
		destination: "tank/restored/vm-2201", request: `{"remoteDataset":"pool/corpus/provisioned/vm-2201","snapshot":"corpus-1"}`,
	}
	b.reject("backup_target_restore_operation", "acquire_v2", restore.acquire(0, b.at()))
	b.reject("backup_target_restore_operation", "acquire_v2", restore.acquire(2, b.at()))
	pool := restore
	pool.destination = "tank"
	b.reject("backup_target_restore_operation", "acquire_v2", pool.acquire(1, b.at()))
	withoutRequest := restore
	withoutRequest.request = "  "
	b.reject("backup_target_restore_operation", "acquire_v2", withoutRequest.acquire(1, b.at()))

	acquire := restore.acquire(1, b.at())
	b.add("backup_target_restore_operation", "acquire_v2", acquire)
	b.add("backup_target_restore_operation", "acquire_v2", acquire)
	altered := restore
	altered.request = `{"remoteDataset":"pool/corpus/provisioned/vm-2201","snapshot":"corpus-2"}`
	b.reject("backup_target_restore_operation", "acquire_v2", altered.acquire(1, b.at()))
	descendant := restore
	descendant.token = "corpus-target-restore-2002-b"
	descendant.destination = "tank/restored/vm-2201/disk0"
	b.reject("backup_target_restore_operation", "acquire_v2", descendant.acquire(1, b.at()))
	ancestor := descendant
	ancestor.destination = "/tank/restored/"
	b.reject("backup_target_restore_operation", "acquire_v2", ancestor.acquire(1, b.at()))
	sibling := restore
	sibling.token = "corpus-target-restore-2002-b"
	sibling.holder = fsmCorpusNodeB
	b.add("backup_target_restore_operation", "acquire_v2", sibling.acquire(1, b.at()))

	b.reject("backup_target_restore_operation", "finish", restore.transition(1, b.at()))
	b.reject("backup_target_restore_operation", "release", restore.transition(1, b.at()))
	b.reject("backup_target_restore_operation", "start_v2", restore.transition(0, b.at()))
	b.reject("backup_target_restore_operation", "start_v2", altered.transition(1, b.at()))
	b.add("backup_target_restore_operation", "start_v2", restore.transition(1, b.at()))
	b.reject("backup_target_restore_operation", "start_v2", restore.transition(1, b.at()))
	b.add("backup_target_restore_operation", "requeue", restore.transition(1, b.at()))
	b.add("backup_target_restore_operation", "requeue", restore.transition(1, b.at()))
	b.add("backup_target_restore_operation", "start_v2", restore.transition(1, b.at()))
	b.reject("backup_target_restore_operation", "abort", restore.transition(1, b.at()))
	b.reject("backup_target_ssh_host_trust", "reset_v1", fsmCorpusBackupsTrust(b, s.provisioned, 1, "", b.at()))
	b.add("backup_target_restore_operation", "finish", restore.transition(1, b.at()))
	b.add("backup_target_restore_operation", "finish", restore.transition(1, b.at()))
	b.reject("backup_target_restore_operation", "requeue", restore.transition(1, b.at()))
	b.add("backup_target_restore_operation", "release", restore.transition(1, b.at()))
	b.add("backup_target_restore_operation", "release", restore.transition(1, b.at()))
	b.add("backup_target_restore_operation", "abort", restore.transition(1, b.at()))
	b.reject("backup_target_restore_operation", "start_v2", restore.transition(1, b.at()))
	b.reject("backup_target_restore_operation", "requeue", restore.transition(1, b.at()))

	unknown := restore
	unknown.token = "corpus-target-restore-unknown"
	b.reject("backup_target_restore_operation", "start_v2", unknown.transition(1, b.at()))
	b.add("backup_target_restore_operation", "abort", unknown.transition(1, b.at()))
	b.add("backup_target_restore_operation", "abort", sibling.transition(1, b.at()))

	again := restore
	again.token = "corpus-target-restore-2002-c"
	b.add("backup_target_restore_operation", "acquire_v2", again.acquire(1, b.at()))
	s.pendingRestore = again
}

func fsmCorpusBackupsTeardown(b *fsmCorpusBuilder, s *fsmCorpusBackupsState) {
	disabled := s.primary
	disabled.Enabled = false
	b.add("backup_target", "update_v2", fsmCorpusBackupsUpdate(s.primary, disabled, BackupTargetUpdateKindDisable))
	s.primary = disabled

	offline := fsmCorpusBackupsOperation{
		jobID: s.dataset.ID, token: "corpus-backup-2101-offline", operation: BackupJobOperationBackup,
		holder: fsmCorpusNodeA, request: `{"trigger":"manual"}`,
	}
	b.reject("backup_job_operation", "acquire_v2", offline.acquire(s.primaryRevision, b.at(), true))
	b.reject("backup_job_schedule", "decide_v2", fsmCorpusBackupsClaim(s.dataset, s.primaryRevision, "corpus-schedule-2101-disabled",
		fsmCorpusNodeA, s.dataset.NextRunAt.Add(time.Hour), b.at()))
	b.add("backup_job_operation", "acquire_v2", offline.acquire(s.primaryRevision, b.at(), false))
	s.dataset.ScheduleRevision++
	b.reject("backup_job_operation", "start_v2", offline.transition(s.primaryRevision, b.at()))

	rotated := s.primary
	rotated.SSHKey = "corpus-login-key-primary-2"
	rotate := fsmCorpusBackupsUpdate(s.primary, rotated, BackupTargetUpdateKindRotateKey)
	b.reject("backup_target", "update_v2", rotate)
	b.add("backup_job_operation", "abort", offline.transition(s.primaryRevision, b.at()))
	b.add("backup_target", "update_v2", rotate)
	b.add("backup_target", "update_v2", rotate)
	b.reject("backup_target_readiness", "update_v2", fsmCorpusBackupsReady(s.primary, fsmCorpusNodeA, s.primaryRevision, b.at()))
	s.primary = rotated
	b.add("backup_target_readiness", "update_v2", fsmCorpusBackupsReady(s.primary, fsmCorpusNodeA, s.primaryRevision, b.at()))

	enabled := s.primary
	enabled.Enabled = true
	b.add("backup_target", "update_v2", fsmCorpusBackupsUpdate(s.primary, enabled, BackupTargetUpdateKindEnable))
	s.primary = enabled
	b.reject("backup_target", "delete_v2", commandID{ID: s.primary.ID})
	disabled = s.primary
	disabled.Enabled = false
	b.add("backup_target", "update_v2", fsmCorpusBackupsUpdate(s.primary, disabled, BackupTargetUpdateKindDisable))
	s.primary = disabled
	b.reject("backup_target", "delete_v2", commandID{ID: s.primary.ID})

	paused := s.dataset
	paused.Enabled = false
	b.add("backup_job", "update", BackupJobCommandPayload{Job: paused})
	paused.ScheduleRevision++
	s.dataset = paused
	b.reject("backup_job_schedule", "decide_v2", fsmCorpusBackupsClaim(s.dataset, s.primaryRevision, "corpus-schedule-2101-paused",
		fsmCorpusNodeA, s.dataset.NextRunAt.Add(time.Hour), b.at()))
	b.add("backup_job", "delete", commandID{ID: s.dataset.ID})
	b.reject("backup_job", "delete", commandID{ID: s.dataset.ID})
	b.add("backup_job", "delete", commandID{})
	b.add("backup_job", "delete", commandID{ID: s.guest.ID})
	b.add("backup_target", "delete_v2", commandID{ID: s.primary.ID})
	b.reject("backup_target", "delete_v2", commandID{ID: s.primary.ID})
	b.add("backup_target", "delete_v2", commandID{})

	retiring := s.provisioned
	retiring.Enabled = false
	b.add("backup_target", "update_v2", fsmCorpusBackupsUpdate(s.provisioned, retiring, BackupTargetUpdateKindDisable))
	s.provisioned = retiring
	late := s.pendingRestore
	late.token = "corpus-target-restore-2002-late"
	late.destination = "tank/restored/late"
	b.reject("backup_target_restore_operation", "acquire_v2", late.acquire(1, b.at()))
	b.reject("backup_target_restore_operation", "start_v2", s.pendingRestore.transition(1, b.at()))
	b.reject("backup_target", "delete_v2", commandID{ID: s.provisioned.ID})
	b.add("backup_target_restore_operation", "abort", s.pendingRestore.transition(1, b.at()))
	b.add("backup_target", "delete_v2", commandID{ID: s.provisioned.ID})

	retired := s.retried
	retired.Enabled = false
	b.add("backup_target", "update_v2", fsmCorpusBackupsUpdate(s.retried, retired, BackupTargetUpdateKindDisable))
	b.add("backup_target", "delete_v2", commandID{ID: retired.ID})

	b.add("replicated_retention", "apply", ReplicatedRetentionDecision{
		ScheduledRunReceiptCutoff: s.receipts[len(s.receipts)-1].Add(time.Second), ScheduledRunReceiptMaxRows: 100,
		GuestOperationReceiptCutoff: fsmCorpusEpoch, GuestOperationReceiptMaxRows: 100,
		ReplicationTransitionCutoff: fsmCorpusEpoch, ReplicationTransitionMaxRows: 100,
	})
}
