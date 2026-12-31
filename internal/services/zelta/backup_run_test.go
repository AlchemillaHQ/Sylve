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
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/testutil/zfstest"
)

type backupRunFixture struct {
	t      *testing.T
	svc    *Service
	job    clusterModels.BackupJob
	source string
	active string
}

func newBackupRunFixture(t *testing.T, name string) *backupRunFixture {
	t.Helper()
	zfstest.SkipIfUnavailable(t)
	hostKey := requireLocalhostBackupSSH(t)
	poolName, client, cleanup := zfstest.SharedPool(t)
	t.Cleanup(cleanup)
	source := poolName + "/source/" + name
	zfstest.EnsureDataset(t, client, source+"/child")
	zfstest.EnsureDataset(t, client, poolName+"/target")
	for _, dataset := range []string{poolName + "/source", source, source + "/child", poolName + "/target"} {
		if output, err := exec.Command("zfs", "set", "mountpoint=legacy", dataset).CombinedOutput(); err != nil {
			t.Fatalf("set legacy mountpoint on %s: %v: %s", dataset, err, output)
		}
	}
	extractZeltaToTemp(t)

	svc := newRunBackupJobTestDB(t)
	svc.GZFS = client
	target := clusterModels.BackupTarget{
		ID: 71, Name: name, SSHHost: "root@localhost", BackupRoot: poolName + "/target", Enabled: true,
	}
	if err := svc.DB.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	seedBackupTargetHostTrust(t, svc.DB, &target, hostKey)
	job := clusterModels.BackupJob{
		ID: 71, Name: name, Mode: clusterModels.BackupJobModeDataset, TargetID: target.ID,
		SourceDataset: source, Recursive: true, CronExpr: "0 0 * * *", Enabled: true,
	}
	if err := svc.DB.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	destSuffix := datasetDestSuffix("", source)
	return &backupRunFixture{
		t: t, svc: svc, job: job, source: source,
		active: remoteActiveDatasetForSuffix(target.BackupRoot, destSuffix),
	}
}

func (f *backupRunFixture) run() clusterModels.BackupEvent {
	f.t.Helper()
	f.svc.queuedJobs = make(map[uint]struct{})
	f.svc.runningJobs = make(map[uint]struct{})
	f.svc.runningWorkloadOp = make(map[string]string)
	var loaded clusterModels.BackupJob
	if err := f.svc.DB.Preload("Target").First(&loaded, f.job.ID).Error; err != nil {
		f.t.Fatal(err)
	}
	if err := f.svc.runBackupJob(context.Background(), &loaded); err != nil {
		f.t.Fatalf("backup failed: %v\n%s", err, dumpLatestBackupEvent(f.t, f.svc.DB))
	}
	var event clusterModels.BackupEvent
	if err := f.svc.DB.Order("id desc").First(&event).Error; err != nil {
		f.t.Fatal(err)
	}
	return event
}

func TestIntegrationRunBackupJobSkipsUnchangedSource(t *testing.T) {
	f := newBackupRunFixture(t, "skip")
	prefix := backupSnapshotPrefixForJob(f.job.ID)

	f.run()
	event := f.run()
	if event.Status != "success" || !strings.Contains(event.Output, "backup_unchanged_since: ") {
		t.Fatalf("unchanged run: status=%q output=%q", event.Status, event.Output)
	}
	for _, dataset := range []string{f.source, f.source + "/child", f.active, f.active + "/child"} {
		requireBackupSnapshotCount(t, dataset, prefix, 1)
	}

	changeDataset(t, f.source+"/child")
	event = f.run()
	if strings.Contains(event.Output, "backup_unchanged_since") {
		t.Fatalf("changed run was skipped: %q", event.Output)
	}
	for _, dataset := range []string{f.source, f.source + "/child", f.active, f.active + "/child"} {
		requireBackupSnapshotCount(t, dataset, prefix, 2)
	}

	latest := ""
	for _, snapshot := range listZFSSnapshots(t, f.active) {
		if strings.HasPrefix(snapshot, f.active+"@") {
			latest = snapshot
		}
	}
	if output, err := exec.Command("zfs", "inherit", backupCommitPropertyManifest, latest).CombinedOutput(); err != nil {
		t.Fatalf("clear commit on %s: %v: %s", latest, err, output)
	}
	event = f.run()
	if strings.Contains(event.Output, "backup_unchanged_since") {
		t.Fatalf("run skipped although the target lost the last commit: %q", event.Output)
	}
	requireBackupSnapshotCount(t, f.active, prefix, 3)
}

func TestLiveReceiveDatasetMatchesOnlyReceivesIntoJobDatasets(t *testing.T) {
	active := "tank/backups/src/j-abc/active"
	for _, tc := range []struct {
		line string
		want string
	}{
		{"zfs recv -v -s -u -x mountpoint -o readonly=on " + active, active},
		{"sh -c zfs recv -v -s '" + active + "/child'", active},
		{"/sbin/zfs receive -s " + active, active},
		{"zfs send -i " + active + "@a " + active + "@b", ""},
		{"zfs recv -v " + active + "2", ""},
		{"zfs recv -v tank/backups/other/j-abc/active", ""},
		{"grep recv " + active, ""},
	} {
		processes := "/sbin/init\n" + tc.line + "\nsshd: root@notty\n"
		if got := liveReceiveDataset(processes, []string{"", active}); got != tc.want {
			t.Fatalf("liveReceiveDataset(%q) = %q, want %q", tc.line, got, tc.want)
		}
	}
}

func TestIsBackupReceiveBusyError(t *testing.T) {
	for message, want := range map[string]bool{
		`zelta_failed: exit status 2: error: cannot receive resume stream: destination tank/a/active contains partially-complete state from "zfs receive -s".: tank/a/active`: true,
		"zelta_failed: exit status 2: error: cannot receive incremental stream: dataset is busy":                                                                              true,
		"cannot destroy 'tank/a/active/%recv': dataset is busy":                                                                                                               false,
		"cannot receive incremental stream: destination tank/a/active space quota exceeded.":                                                                                  false,
	} {
		if got := isBackupReceiveBusyError(errors.New(message)); got != want {
			t.Fatalf("isBackupReceiveBusyError(%q) = %v, want %v", message, got, want)
		}
	}
	if isBackupReceiveBusyError(nil) {
		t.Fatal("nil error reported as busy")
	}
}

func TestDeferBackupJobKeepsTheReservationUntilTheRetry(t *testing.T) {
	svc := &Service{queuedJobs: make(map[uint]struct{}), runningJobs: make(map[uint]struct{})}
	payload := backupJobPayload{JobID: 9, OperationToken: "backup:node:token", HolderNodeID: "node"}
	var sent []backupJobPayload
	var enqueueErr error
	svc.backupJobEnqueueAfter = func(_ context.Context, payload backupJobPayload, delay time.Duration) error {
		if delay != backupReceiveRetryDelay {
			t.Fatalf("delay = %s, want %s", delay, backupReceiveRetryDelay)
		}
		sent = append(sent, payload)
		return enqueueErr
	}

	if err := svc.deferBackupJob(context.Background(), payload); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || sent[0] != payload {
		t.Fatalf("deferred payloads = %+v", sent)
	}
	if svc.reserveJob(payload.JobID) {
		t.Fatal("deferred job lost its reservation")
	}
	if err := svc.deferBackupJob(context.Background(), payload); err != nil || len(sent) != 1 {
		t.Fatalf("second defer while reserved: err=%v sent=%+v", err, sent)
	}

	svc.releaseReservedJob(payload.JobID)
	enqueueErr = errors.New("queue unavailable")
	if err := svc.deferBackupJob(context.Background(), payload); err == nil {
		t.Fatal("enqueue failure was swallowed")
	}
	if !svc.reserveJob(payload.JobID) {
		t.Fatal("failed defer kept the reservation")
	}
}

func writeRandomData(t *testing.T, dataset string, megabytes int) {
	t.Helper()
	dir := t.TempDir()
	if output, err := exec.Command("mount", "-t", "zfs", dataset, dir).CombinedOutput(); err != nil {
		t.Fatalf("mount %s: %v: %s", dataset, err, output)
	}
	defer exec.Command("umount", dir).Run()
	if output, err := exec.Command(
		"dd", "if=/dev/urandom", "of="+dir+"/random.bin", "bs=1m", fmt.Sprintf("count=%d", megabytes),
	).CombinedOutput(); err != nil {
		t.Fatalf("write %s: %v: %s", dataset, err, output)
	}
}

func TestIntegrationRunBackupJobFinishesInterruptedReceive(t *testing.T) {
	f := newBackupRunFixture(t, "resume")
	prefix := backupSnapshotPrefixForJob(f.job.ID)
	f.run()

	var base string
	for _, snapshot := range listZFSSnapshots(t, f.source) {
		if strings.HasPrefix(snapshot, f.source+"@"+prefix) {
			base = snapshot
		}
	}
	writeRandomData(t, f.source, 8)
	partial := f.source + "@" + backupSnapshotNameForJob(f.job.ID)
	if output, err := exec.Command("zfs", "snapshot", partial).CombinedOutput(); err != nil {
		t.Fatalf("snapshot %s: %v: %s", partial, err, output)
	}
	pipeline := fmt.Sprintf("zfs send -i %s %s | head -c 1048576 | zfs receive -s %s", base, partial, f.active)
	if output, err := exec.Command("sh", "-c", pipeline).CombinedOutput(); err == nil {
		t.Fatalf("truncated receive succeeded: %s", output)
	}
	token, err := exec.Command("zfs", "get", "-H", "-o", "value", "receive_resume_token", f.active).Output()
	if err != nil || strings.TrimSpace(string(token)) == "-" {
		t.Fatalf("no resume token on %s: %q %v", f.active, token, err)
	}

	changeDataset(t, f.source)
	event := f.run()
	if event.Status != "success" || !strings.Contains(event.Output, "resuming transfer") {
		t.Fatalf("resumed run: status=%q output=%q", event.Status, event.Output)
	}
	requireBackupSnapshotCount(t, f.active, prefix, 3)
	token, err = exec.Command("zfs", "get", "-H", "-o", "value", "receive_resume_token", f.active).Output()
	if err != nil || strings.TrimSpace(string(token)) != "-" {
		t.Fatalf("resume token left on %s: %q %v", f.active, token, err)
	}
}

func TestIntegrationRunBackupJobDefersWhileTargetReceives(t *testing.T) {
	f := newBackupRunFixture(t, "busy")
	prefix := backupSnapshotPrefixForJob(f.job.ID)
	first := f.run()
	changeDataset(t, f.source)

	receive := exec.Command("zfs", "receive", "-s", f.active+"/child")
	stdin, err := receive.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := receive.Start(); err != nil {
		t.Fatal(err)
	}
	finish := sync.OnceFunc(func() {
		stdin.Close()
		_ = receive.Wait()
	})
	t.Cleanup(finish)

	var job clusterModels.BackupJob
	if err := f.svc.DB.Preload("Target").First(&job, f.job.ID).Error; err != nil {
		t.Fatal(err)
	}
	err = f.svc.runBackupJob(context.Background(), &job)
	if !errors.Is(err, errBackupReceiveInProgress) || !strings.Contains(err.Error(), f.active) {
		t.Fatalf("run during a live receive: %v", err)
	}
	var latest clusterModels.BackupEvent
	if err := f.svc.DB.Order("id desc").First(&latest).Error; err != nil || latest.ID != first.ID {
		t.Fatalf("deferred run left event %d (first %d): %v", latest.ID, first.ID, err)
	}
	requireBackupSnapshotCount(t, f.source, prefix, 1)

	finish()
	if event := f.run(); event.Status != "success" {
		t.Fatalf("run after the receive ended: status=%q output=%q", event.Status, event.Output)
	}
	requireBackupSnapshotCount(t, f.active, prefix, 2)
}

func TestIntegrationRunBackupJobClonesDivergedTargetFromSharedSnapshot(t *testing.T) {
	f := newBackupRunFixture(t, "rollback")
	prefix := backupSnapshotPrefixForJob(f.job.ID)

	f.run()
	for i := 0; i < 2; i++ {
		changeDataset(t, f.source)
		f.run()
	}
	var local []string
	for _, snapshot := range listZFSSnapshots(t, f.source) {
		if strings.HasPrefix(snapshot, f.source+"@") {
			local = append(local, snapshot)
		}
	}
	if len(local) != 3 {
		t.Fatalf("expected 3 backup snapshots, got %v", local)
	}
	for _, dataset := range []string{f.source, f.source + "/child"} {
		if output, err := exec.Command("zfs", "rollback", "-r", dataset+local[0][strings.Index(local[0], "@"):]).CombinedOutput(); err != nil {
			t.Fatalf("rollback %s: %v: %s", dataset, err, output)
		}
	}
	changeDataset(t, f.source)

	event := f.run()
	if !strings.Contains(event.Output, "backup_reseed_cloned_from: ") {
		t.Fatalf("diverged target was not cloned: %q", event.Output)
	}
	for _, dataset := range []string{f.active, f.active + "/child"} {
		requireBackupSnapshotCount(t, dataset, prefix, 2)
	}
	archives := listActiveGenerations(t, f.active)
	if len(archives) != 1 {
		t.Fatalf("expected one archive generation, got %v", archives)
	}
	origin, err := exec.Command("zfs", "get", "-H", "-o", "value", "origin", archives[0]).Output()
	if err != nil || !strings.HasPrefix(strings.TrimSpace(string(origin)), f.active+"@") {
		t.Fatalf("archive %s origin = %q (%v), want a snapshot of %s", archives[0], origin, err, f.active)
	}
	requireBackupSnapshotCount(t, archives[0], prefix, 2)

	changeDataset(t, f.source)
	event = f.run()
	if strings.Contains(event.Output, "auto_archived_target_dataset") {
		t.Fatalf("follow-up run reseeded again: %q", event.Output)
	}
	requireBackupSnapshotCount(t, f.active, prefix, 3)
}

func TestIntegrationRunRestoreJobCopiesLocalSnapshot(t *testing.T) {
	f := newBackupRunFixture(t, "localrestore")
	pool, _, _ := strings.Cut(f.source, "/")
	for _, dataset := range []string{pool + "/source", f.source, f.source + "/child"} {
		if output, err := exec.Command("zfs", "inherit", "mountpoint", dataset).CombinedOutput(); err != nil {
			t.Fatalf("inherit mountpoint on %s: %v: %s", dataset, err, output)
		}
	}
	f.run()
	changeDataset(t, f.source)
	f.run()

	var points []string
	for _, snapshot := range listZFSSnapshots(t, f.source) {
		if strings.HasPrefix(snapshot, f.source+"@") {
			points = append(points, snapshot[strings.Index(snapshot, "@"):])
		}
	}
	if len(points) != 2 {
		t.Fatalf("expected 2 backup points, got %v", points)
	}
	wantGUID := restoreZFSSnapshotGUID(t, f.source+"/child", strings.TrimPrefix(points[0], "@"))

	var job clusterModels.BackupJob
	if err := f.svc.DB.Preload("Target").First(&job, f.job.ID).Error; err != nil {
		t.Fatal(err)
	}
	event := runQueuedTestRestoreJob(t, context.Background(), f.svc, &job, points[0])
	if event.Status != "success" {
		t.Fatalf("restore failed: %s\n%s", event.Error, event.Output)
	}
	if !strings.Contains(event.Output, "restore_source_local: "+f.source+points[0]) {
		t.Fatalf("restore did not use the local snapshot: %q", event.Output)
	}
	if got := restoreZFSSnapshotGUID(t, f.source+"/child", strings.TrimPrefix(points[0], "@")); got != wantGUID {
		t.Fatalf("restored child snapshot GUID = %q, want %q", got, wantGUID)
	}
	if restoreZFSSnapshotExists(t, f.source, strings.TrimPrefix(points[1], "@")) {
		t.Fatalf("restore kept the later point %s", points[1])
	}
}

func TestIntegrationRunBackupJobPrunesOldArchivedGenerations(t *testing.T) {
	f := newBackupRunFixture(t, "gens")
	f.run()
	changeDataset(t, f.source)
	f.run()
	first := ""
	for _, snapshot := range listZFSSnapshots(t, f.source) {
		if strings.HasPrefix(snapshot, f.source+"@") {
			first = snapshot[strings.Index(snapshot, "@"):]
			break
		}
	}
	diverge := func() {
		for _, dataset := range []string{f.source, f.source + "/child"} {
			if output, err := exec.Command("zfs", "rollback", "-r", dataset+first).CombinedOutput(); err != nil {
				t.Fatalf("rollback %s: %v: %s", dataset, err, output)
			}
		}
		changeDataset(t, f.source)
		f.run()
		changeDataset(t, f.source)
		f.run()
	}
	diverge()
	diverge()
	archives := listActiveGenerations(t, f.active)
	if len(archives) != 2 {
		t.Fatalf("expected 2 archived generations, got %v", archives)
	}

	if err := f.svc.DB.Model(&clusterModels.BackupJob{}).Where("id = ?", f.job.ID).
		Update("prune_keep_generations", 1).Error; err != nil {
		t.Fatal(err)
	}
	changeDataset(t, f.source)
	if event := f.run(); strings.Contains(event.Output, "backup_generation_pruned") {
		t.Fatalf("archive pruned with target pruning off: %q", event.Output)
	}
	if kept := listActiveGenerations(t, f.active); len(kept) != 2 {
		t.Fatalf("archives with target pruning off = %v, want both kept", kept)
	}

	if err := f.svc.DB.Model(&clusterModels.BackupJob{}).Where("id = ?", f.job.ID).
		Update("prune_target", true).Error; err != nil {
		t.Fatal(err)
	}
	changeDataset(t, f.source)
	event := f.run()
	if !strings.Contains(event.Output, "backup_generation_pruned: "+archives[0]) {
		t.Fatalf("oldest archive was not pruned: %q", event.Output)
	}
	if remaining := listActiveGenerations(t, f.active); len(remaining) != 1 || remaining[0] != archives[1] {
		t.Fatalf("remaining archives = %v, want [%s]", remaining, archives[1])
	}
	changeDataset(t, f.source)
	if event := f.run(); event.Status != "success" {
		t.Fatalf("backup after pruning an archive: %s %q", event.Status, event.Error)
	}
}
