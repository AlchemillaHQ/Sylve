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
	"strings"
	"testing"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
)

func TestBackupOutputErrorCode(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   string
	}{
		{"up to date", "source and target: up-to-date", ""},
		{"up to date alt", "No datasets to backup, source and target are up-to-date", ""},
		{"no source", "error: No source: tank/data does not exist", backupErrorSourceMissing},
		{"no source snapshot", "error: No source snapshot found", backupErrorSourceSnapshotMissing},
		{"target diverged", "error: Target has diverged from source", backupErrorTargetDiverged},
		{"target diverged alt", "Target diverged after last sync", backupErrorTargetDiverged},
		{"target local writes", "error: Target has local writes preventing sync", backupErrorTargetLocalWrites},
		{"no snapshot diverged", "No snapshot; target diverged", backupErrorTargetDiverged},
		{"no common snapshot", "No common snapshot (diverged)", backupErrorTargetDiverged},
		{"unknown", "something completely unexpected happened", ""},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := backupOutputErrorCode(tt.output); got != tt.want {
				t.Fatalf("backupOutputErrorCode(%q) = %q, want %q", tt.output, got, tt.want)
			}
		})
	}
}

func TestIsJobAlreadyRunningErr(t *testing.T) {
	if isJobAlreadyRunningErr(nil) {
		t.Fatal("nil should not be already_running")
	}
	if isJobAlreadyRunningErr(errReplicationPolicyTransitionAlreadyRunning) {
		t.Log("transition error contains already_running, detected correctly")
	} else {
		t.Fatal("transition error should be detected as already_running")
	}
	if isJobAlreadyRunningErr(errors.New("restore_destination_already_running: dataset=pool/ds holder=pool")) {
		t.Fatal("a busy restore destination is a real failure, not a duplicate run")
	}
}

func TestBuildRetentionPruneCandidates(t *testing.T) {
	snapshots := []SnapshotInfo{
		{Name: "pool/ds@bk_2025-01-01", ShortName: "@bk_2025-01-01", Dataset: "pool/ds"},
		{Name: "pool/ds@bk_2025-01-02", ShortName: "@bk_2025-01-02", Dataset: "pool/ds"},
		{Name: "pool/ds@bk_2025-01-03", ShortName: "@bk_2025-01-03", Dataset: "pool/ds"},
	}
	candidates := buildRetentionPruneCandidates(snapshots, 1, nil, "bk")
	if len(candidates) != 2 {
		t.Fatalf("keep 1 of 3 → 2 prune candidates, got %d: %v", len(candidates), candidates)
	}

	candidates = buildRetentionPruneCandidates(snapshots, 5, nil, "bk")
	if len(candidates) != 0 {
		t.Fatalf("keep 5 of 3 → 0 prune candidates, got %d", len(candidates))
	}

	candidates = buildRetentionPruneCandidates(nil, 1, nil, "bk")
	if len(candidates) != 0 {
		t.Fatal("nil snapshots should return empty")
	}
}

func TestDatasetLineageBaseSuffixForDataset(t *testing.T) {
	if s := datasetLineageBaseSuffixForDataset("tank/backups", "tank/backups/jails/42_gen-5"); s != "jails/42" {
		t.Fatalf("rotated: %q", s)
	}
	if s := datasetLineageBaseSuffixForDataset("tank/backups", "tank/backups/data"); s != "data" {
		t.Fatalf("plain: %q", s)
	}
}

func TestShouldAutoRotateBackupErrorCode(t *testing.T) {
	if !shouldAutoRotateBackupErrorCode(backupErrorTargetDiverged) {
		t.Fatal("target diverged should auto-rotate")
	}
	if !shouldAutoRotateBackupErrorCode(backupErrorTargetLocalWrites) {
		t.Fatal("target local writes should auto-rotate")
	}
	if shouldAutoRotateBackupErrorCode(backupErrorSourceMissing) {
		t.Fatal("source missing should not auto-rotate")
	}
	if shouldAutoRotateBackupErrorCode("") {
		t.Fatal("empty should not auto-rotate")
	}
}

func TestIsBKSnapshotShortName(t *testing.T) {
	if !isBKSnapshotShortName("bk_2025-01-01_12.00.00", "bk") {
		t.Fatal("bk prefix should match")
	}
	if !isBKSnapshotShortName("@bk_2025-01-01_12.00.00", "bk") {
		t.Fatal("@bk prefix should match after trimming @")
	}
	if isBKSnapshotShortName("ha_2025-01-01", "bk") {
		t.Fatal("ha prefix should not match bk")
	}
	if !isBKSnapshotShortName("bk_2025-01-01", "") {
		t.Fatal("empty prefix should default to bk_")
	}
	if !isBKSnapshotShortName("custom_pref_2025", "custom_pref") {
		t.Fatal("custom prefix should match")
	}
}

func TestBackupSnapshotPrefixForJob(t *testing.T) {
	if got := backupSnapshotPrefixForJob(0); got != "bk" {
		t.Fatalf("zero jobID: got %q", got)
	}
	got := backupSnapshotPrefixForJob(100)
	if should := "bk_j" + compactIDToken(100); got != should {
		t.Fatalf("expected %q, got %q", should, got)
	}
}

func TestCompactIDToken(t *testing.T) {
	if got := compactIDToken(0); got != "0" {
		t.Fatalf("zero: got %q", got)
	}
	if got := compactIDToken(10); got != "a" {
		t.Fatalf("10 = a in base36: got %q", got)
	}
	if got := compactIDToken(36); got != "10" {
		t.Fatalf("36 = 10 in base36: got %q", got)
	}
}

func TestTargetGenerationDatasetCandidate(t *testing.T) {
	tok := "abc123"

	candidate := targetGenerationDatasetCandidate("pool/dataset", tok, 0)
	if candidate != "pool/dataset_gen-abc123" {
		t.Fatalf("first attempt: got %q", candidate)
	}

	candidate = targetGenerationDatasetCandidate("pool/dataset", tok, 2)
	if candidate != "pool/dataset_gen-abc123-2" {
		t.Fatalf("third attempt: got %q", candidate)
	}

	candidate = targetGenerationDatasetCandidate("", tok, 0)
	if candidate != "" {
		t.Fatalf("empty active: got %q", candidate)
	}

	candidate = targetGenerationDatasetCandidate("pool/dataset", "", 0)
	if candidate == "" {
		t.Fatal("empty token should use timestamp")
	}
}

func TestAutoDestSuffix(t *testing.T) {
	got := autoDestSuffix("zroot/jails/my-jail")
	if !strings.Contains(got, "my-jail") {
		t.Fatalf("jail dataset should contain my-jail, got %q", got)
	}

	got = autoDestSuffix("zroot/virtual-machines/my-vm")
	if !strings.Contains(got, "my-vm") {
		t.Fatalf("vm dataset should contain my-vm, got %q", got)
	}

	got = autoDestSuffix("tank/data/db")
	if got == "" {
		t.Fatal("generic dataset should produce a suffix")
	}
}

func TestParseHumanSizeBytes(t *testing.T) {
	val, ok := parseHumanSizeBytes("1.5", "K", "")
	if !ok || val != 1500 {
		t.Fatalf("1.5K: got %d ok=%v", val, ok)
	}

	val, ok = parseHumanSizeBytes("20", "M", "")
	if !ok || val != 20000000 {
		t.Fatalf("20M: got %d ok=%v", val, ok)
	}

	val, ok = parseHumanSizeBytes("2.5", "G", "i")
	if !ok || val != 2684354560 {
		t.Fatalf("2.5Gi: got %d ok=%v", val, ok)
	}

	val, ok = parseHumanSizeBytes("abc", "K", "")
	if ok {
		t.Fatal("non-numeric should fail")
	}
}

func TestParseTotalBytesFromOutput(t *testing.T) {
	output := `{"replicationSize": "1048576"}`
	result := parseTotalBytesFromOutput(output)
	if result == nil || *result != 1048576 {
		t.Fatalf("replicationSize: got %v", result)
	}

	output = "syncing: 20 MiB"
	result = parseTotalBytesFromOutput(output)
	if result == nil {
		t.Fatal("syncing 20 MiB should parse")
	}
	if *result < 10000000 {
		t.Fatalf("syncing 20 MiB should be ~20MB, got %d", *result)
	}

	result = parseTotalBytesFromOutput("")
	if result != nil {
		t.Fatal("empty output should return nil")
	}
}

func TestGetBackupEventProgressReportsFinalizingTransfer(t *testing.T) {
	svc := newRunBackupJobTestDB(t)
	event := clusterModels.BackupEvent{
		Mode:   "jail",
		Status: "running",
		Output: "{\"replicationSize\": \"100000000\"}\nbackup_phase: finalizing\n",
	}
	if err := svc.DB.Create(&event).Error; err != nil {
		t.Fatalf("create event: %v", err)
	}

	progress, err := svc.GetBackupEventProgress(context.Background(), event.ID)
	if err != nil {
		t.Fatalf("get progress: %v", err)
	}
	if progress.Phase != "finalizing" {
		t.Fatalf("phase = %q, want finalizing", progress.Phase)
	}
	if progress.TotalBytes == nil || *progress.TotalBytes != 100000000 {
		t.Fatalf("total bytes = %v, want 100000000", progress.TotalBytes)
	}
	if progress.MovedBytes == nil || *progress.MovedBytes != 100000000 {
		t.Fatalf("moved bytes = %v, want 100000000", progress.MovedBytes)
	}
	if progress.ProgressPercent == nil || *progress.ProgressPercent != 100 {
		t.Fatalf("progress percent = %v, want 100", progress.ProgressPercent)
	}
}

func TestGetBackupEventProgressSkipsTargetLookupForFinishedEvents(t *testing.T) {
	svc := newRunBackupJobTestDB(t)
	target := clusterModels.BackupTarget{Name: "offline", SSHHost: "root@192.0.2.1", BackupRoot: "tank/backups"}
	if err := svc.DB.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	job := clusterModels.BackupJob{Name: "nightly", TargetID: target.ID, Mode: "dataset", SourceDataset: "tank/db"}
	if err := svc.DB.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"success", "failed", "interrupted"} {
		event := clusterModels.BackupEvent{
			JobID: &job.ID, Mode: "dataset", Status: status,
			TargetEndpoint: "root@192.0.2.1:tank/backups/db", Output: "notice: syncing 1 datasets",
		}
		if err := svc.DB.Create(&event).Error; err != nil {
			t.Fatal(err)
		}
		progress, err := svc.GetBackupEventProgress(context.Background(), event.ID)
		if err != nil {
			t.Fatal(err)
		}
		if progress.ProgressDataset != "" || progress.Event.Output != event.Output {
			t.Fatalf("%s event: progress dataset %q, output %q", status, progress.ProgressDataset, progress.Event.Output)
		}
	}
}

func TestListLocalBackupEventsSearchMatchesJobAndTargetNames(t *testing.T) {
	svc := newRunBackupJobTestDB(t)
	target := clusterModels.BackupTarget{Name: "offsite_vault", SSHHost: "backup", BackupRoot: "tank/backups"}
	if err := svc.DB.Create(&target).Error; err != nil {
		t.Fatalf("create target: %v", err)
	}
	job := clusterModels.BackupJob{Name: "nightly-db", TargetID: target.ID, Mode: "dataset", SourceDataset: "tank/db"}
	if err := svc.DB.Create(&job).Error; err != nil {
		t.Fatalf("create job: %v", err)
	}
	events := []clusterModels.BackupEvent{
		{JobID: &job.ID, Mode: "dataset", Status: "success", SourceDataset: "tank/db"},
		{Mode: "dataset", Status: "failed", SourceDataset: "tank/other"},
	}
	if err := svc.DB.Create(&events).Error; err != nil {
		t.Fatalf("create events: %v", err)
	}

	for search, want := range map[string]int64{"nightly": 1, "offsite_vault": 1, "offsite%": 0, "tank": 2} {
		page, err := svc.ListLocalBackupEventsPaginated(1, 25, "", "", 0, search, nil)
		if err != nil {
			t.Fatalf("search %q: %v", search, err)
		}
		if page.Total != want {
			t.Fatalf("search %q matched %d events, want %d", search, page.Total, want)
		}
	}
}

func TestJailDestSuffixForSource(t *testing.T) {
	cases := []struct {
		name       string
		configured string
		jailRoot   string
		want       string
	}{
		{"lineage tail remapped under jail root", "jails/10/j-exsj2r/active", "zapp/sylve/jails/10", "zapp/sylve/jails/10/j-exsj2r/active"},
		{"empty suffix returns jail root", "", "zapp/sylve/jails/10", "zapp/sylve/jails/10"},
		{"suffix equals jail root", "zapp/sylve/jails/10", "zapp/sylve/jails/10", "zapp/sylve/jails/10"},
		{"job- lineage tail remapped", "jails/10/job-abc/active", "zapp/sylve/jails/10", "zapp/sylve/jails/10/job-abc/active"},
		{"empty jail root returns configured", "anything", "", "anything"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := jailDestSuffixForSource(tc.configured, tc.jailRoot); got != tc.want {
				t.Fatalf("jailDestSuffixForSource(%q, %q) = %q, want %q", tc.configured, tc.jailRoot, got, tc.want)
			}
		})
	}
}

func TestVMDestSuffixForSource(t *testing.T) {
	cases := []struct {
		name       string
		configured string
		vmSource   string
		want       string
	}{
		{"empty suffix returns vm root", "", "pool/sylve/virtual-machines/100", "pool/sylve/virtual-machines/100"},
		{"empty suffix preserves child rel", "", "pool/sylve/virtual-machines/100/disk0", "pool/sylve/virtual-machines/100/disk0"},
		{"lineage tail remapped under vm root", "virtual-machines/100/j-x/active", "pool/sylve/virtual-machines/100", "pool/sylve/virtual-machines/100/j-x/active"},
		{"lineage tail remapped with child rel", "virtual-machines/100/j-x/active", "pool/sylve/virtual-machines/100/disk0", "pool/sylve/virtual-machines/100/j-x/active/disk0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := vmDestSuffixForSource(tc.configured, tc.vmSource); got != tc.want {
				t.Fatalf("vmDestSuffixForSource(%q, %q) = %q, want %q", tc.configured, tc.vmSource, got, tc.want)
			}
		})
	}
}

func TestParseMovedBytesCountsFinishedStreamsUntilTheSummary(t *testing.T) {
	running := "info: syncing: 4M for pool/vm@bk\ninfo: 2.00K incremental stream received in 0.1 seconds\n" +
		"info: syncing: 4M for pool/vm/disk0@bk\ninfo: 1M full stream received in 2 seconds"
	if got := parseMovedBytesFromOutput(running); got == nil || *got != 2_000+1_000_000 {
		t.Fatalf("moved while running = %v, want %d", got, 2_000+1_000_000)
	}
	if got := parseMovedBytesFromOutput(running + "\nnotice: 3M sent, 2 streams received in 2 seconds"); got == nil || *got != 3_000_000 {
		t.Fatalf("moved after summary = %v, want %d", got, 3_000_000)
	}
}
