// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"fmt"
	"strings"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
)

func TestReplicationTransferProgressParsesSendVerbose(t *testing.T) {
	start := time.Now().Add(-time.Hour)
	progress := newReplicationTransferProgress(start)
	header := "full\ttank/jails/1@ha_replication-1-a-1\t609711112\nsize\t609711112\n"
	if _, err := progress.Write([]byte(header + "10:28:42\t60234904\ttank/jails/1@ha_replication-1-a-1\n10:28:4")); err != nil {
		t.Fatal(err)
	}
	moved, total := progress.snapshotBytes()
	if moved != 60234904 || total != 609711112 {
		t.Fatalf("moved=%d total=%d", moved, total)
	}
	if idle := progress.idleFor(time.Now()); idle > time.Minute {
		t.Fatalf("bytes moving must reset the idle clock, idle=%s", idle)
	}
	stuck := time.Now()
	progress.mu.Lock()
	progress.changedAt = stuck.Add(-10 * time.Minute)
	progress.mu.Unlock()
	if _, err := progress.Write([]byte("3\t60234904\ttank/jails/1@ha_replication-1-a-1\n")); err != nil {
		t.Fatal(err)
	}
	if idle := progress.idleFor(stuck); idle < 9*time.Minute {
		t.Fatalf("a repeated byte count is not progress, idle=%s", idle)
	}
	output := progress.output()
	if strings.Contains(output, "10:28:4") || !strings.Contains(output, "size\t609711112") ||
		!strings.Contains(output, "full\ttank/jails/1@ha_replication-1-a-1\t609711112") {
		t.Fatalf("output keeps the header and drops per-second lines: %q", output)
	}
}

func TestReplicationFailureBackoffCountsLeadingFailures(t *testing.T) {
	db := newZeltaServiceTestDB(t, &clusterModels.ReplicationEvent{})
	service := newTestZeltaService(db)
	policyID := uint(9)
	record := func(status string) {
		t.Helper()
		now := time.Now().UTC()
		if err := db.Create(&clusterModels.ReplicationEvent{
			EventType: "replication", Status: status, PolicyID: &policyID, StartedAt: now, CompletedAt: &now,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	record(replicationEventStatusFailed)
	record(replicationEventStatusSuccess)
	record(replicationEventStatusFailed)
	if got := service.replicationFailureBackoff(policyID); got != 5*time.Minute {
		t.Fatalf("a success resets the backoff, got %s", got)
	}
	record(replicationEventStatusFailed)
	if got := service.replicationFailureBackoff(policyID); got != 10*time.Minute {
		t.Fatalf("second failure in a row waits 10 min, got %s", got)
	}
	record(replicationEventStatusFailed)
	record(replicationEventStatusFailed)
	if got := service.replicationFailureBackoff(policyID); got != 30*time.Minute {
		t.Fatalf("third and later failures wait 30 min, got %s", got)
	}
	if got := service.replicationFailureBackoff(99); got != 5*time.Minute {
		t.Fatalf("a failure with no recorded event waits 5 min, got %s", got)
	}
}

func TestRetentionKeepsALaggingTargetsLastSnapshot(t *testing.T) {
	policy := &clusterModels.ReplicationPolicy{ID: 41, Targets: []clusterModels.ReplicationPolicyTarget{
		{NodeID: "node-a", GenerationID: "replication-41-zz-1"},
		{NodeID: "node-b", GenerationID: "replication-41-a00-2", CommittedGenerationID: "replication-41-a00-2"},
	}}
	lagging, err := replicationGenerationSnapshotName(41, "replication-41-a00-2")
	if err != nil {
		t.Fatal(err)
	}
	common := []string{lagging}
	for i := 0; i < 69; i++ {
		common = append(common, fmt.Sprintf("ha_replication-41-b%02d-1", i))
	}
	protected := otherTargetsLastSnapshots(policy, "node-a")
	stale := replicationRetentionStale(common, defaultReplicationPruneKeepLast, protected)
	if len(stale) != len(common)-defaultReplicationPruneKeepLast-1 {
		t.Fatalf("stale=%d, want %d", len(stale), len(common)-defaultReplicationPruneKeepLast-1)
	}
	for _, name := range stale {
		if name == lagging {
			t.Fatal("retention for node-a destroyed node-b's last common snapshot; node-b would need a full reseed")
		}
	}
	if _, own := otherTargetsLastSnapshots(policy, "node-b")[lagging]; own {
		t.Fatal("a target's own snapshots are not protected from its own retention")
	}
}
