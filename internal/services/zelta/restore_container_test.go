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
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	"github.com/alchemillahq/sylve/internal/testutil"
	"github.com/alchemillahq/sylve/internal/testutil/zfstest"
)

type fakeContainerBackups struct {
	t        *testing.T
	pool     string
	members  []uint
	stack    string
	read     map[uint]string
	request  containerServiceInterfaces.RestoreRequest
	stopped  int
	applied  int
	aborted  int
	applyErr error
}

func (f *fakeContainerBackups) FreeOCIDs(_ context.Context, from uint, count int) ([]uint, error) {
	ids := []uint{}
	for id := from; len(ids) < count; id++ {
		if !slices.Contains(f.members, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (f *fakeContainerBackups) roots() []string {
	roots := []string{}
	for _, ocid := range f.members {
		roots = append(roots, containerModels.VolumesDataset(f.pool, ocid))
	}
	return append(roots, f.pool+"/sylve/stacks/"+f.stack)
}

func (f *fakeContainerBackups) BackupSources(context.Context, uint) (containerServiceInterfaces.BackupSources, error) {
	return containerServiceInterfaces.BackupSources{Members: f.members, Datasets: f.roots(),
		Skipped: []containerModels.Skipped{{OCID: f.members[0], Source: "tank/media", Reason: "outside"}}}, nil
}

func (f *fakeContainerBackups) PrepareBackup(context.Context, uint, bool) error {
	for _, ocid := range f.members {
		data, _ := json.Marshal(map[string]any{"version": 1, "container": map[string]any{"ocId": ocid, "name": fmt.Sprintf("c%d", ocid)}})
		dir := filepath.Join(datasetMountpoint(f.t, containerModels.VolumesDataset(f.pool, ocid)), ".sylve")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "container.json"), data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeContainerBackups) StopForBackup(context.Context, uint) (func(context.Context) error, error) {
	return func(context.Context) error { return nil }, nil
}

func (f *fakeContainerBackups) CheckBackupSnapshot(_ context.Context, members []uint, snapshot string) error {
	for _, ocid := range members {
		path := filepath.Join(datasetMountpoint(f.t, containerModels.VolumesDataset(f.pool, ocid)), ".zfs", "snapshot", snapshot, ".sylve", "container.json")
		if _, err := os.Stat(path); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeContainerBackups) PrepareRestore(_ context.Context, req containerServiceInterfaces.RestoreRequest) (containerServiceInterfaces.Restore, error) {
	f.read, f.request = map[uint]string{}, req
	for _, member := range req.Members {
		if !strings.Contains(member.Root, ".restoring") {
			return nil, fmt.Errorf("restore read %s instead of the received copy", member.Root)
		}
		if err := os.WriteFile(filepath.Join(member.Root, "write-test"), nil, 0o600); err == nil {
			return nil, fmt.Errorf("received copy %s is writable", member.Root)
		}
		data, err := os.ReadFile(filepath.Join(member.Root, ".sylve", "container.json"))
		if err != nil {
			return nil, err
		}
		if !strings.Contains(string(data), fmt.Sprintf(`"ocId":%d`, member.Source)) {
			return nil, fmt.Errorf("member %d read the settings of another container: %s", member.OCID, data)
		}
		f.read[member.OCID] = string(data)
	}
	return fakeContainerRestore{f}, nil
}

type fakeContainerRestore struct{ f *fakeContainerBackups }

func (r fakeContainerRestore) Members() []uint             { return r.f.members }
func (r fakeContainerRestore) Stop(context.Context) error  { r.f.stopped++; return nil }
func (r fakeContainerRestore) Abort(context.Context) error { r.f.aborted++; return nil }
func (r fakeContainerRestore) Apply(context.Context) ([]string, error) {
	r.f.applied++
	return []string{"applied"}, r.f.applyErr
}

func datasetMountpoint(t *testing.T, dataset string) string {
	t.Helper()
	output, err := exec.Command("zfs", "get", "-H", "-o", "value", "mountpoint", dataset).Output()
	if err != nil {
		t.Fatalf("mountpoint of %s: %v", dataset, err)
	}
	return strings.TrimSpace(string(output))
}

func datasetMounted(t *testing.T, dataset string) bool {
	t.Helper()
	output, err := exec.Command("zfs", "get", "-H", "-o", "value", "mounted", dataset).Output()
	if err != nil {
		t.Fatalf("mounted of %s: %v", dataset, err)
	}
	return strings.TrimSpace(string(output)) == "yes"
}

func writeDatasetFile(t *testing.T, dataset, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(datasetMountpoint(t, dataset), "file"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readDatasetFile(t *testing.T, dataset string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(datasetMountpoint(t, dataset), "file"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestContainerRestoreRootsComeFromOneContainerOrStack(t *testing.T) {
	anchor := "tank/sylve/containers/5"
	for _, test := range []struct {
		roots []string
		ok    bool
	}{
		{[]string{anchor}, true},
		{[]string{anchor, "tank/sylve/containers/6", "tank/sylve/stacks/web"}, true},
		{[]string{"tank/sylve/containers/6"}, false},
		{[]string{anchor, "other/sylve/containers/6"}, false},
		{[]string{anchor, "tank/sylve/jails/6"}, false},
		{[]string{anchor, "tank/sylve/stacks/a", "tank/sylve/stacks/b"}, false},
		{[]string{anchor, "tank/sylve/containers/images"}, false},
		{[]string{anchor, "tank/sylve/containers/5/data"}, false},
	} {
		_, err := containerRestoreRoots(backupCommitMetadata{Roots: test.roots}, anchor)
		if (err == nil) != test.ok {
			t.Errorf("roots %v: err = %v, want ok=%v", test.roots, err, test.ok)
		}
	}
}

func TestContainerRestoreFencesEveryStackMember(t *testing.T) {
	svc := &Service{DB: testutil.NewSQLiteTestDB(t, &clusterModels.ReplicationGuestOperation{})}
	svc.Cluster = newTestClusterService(svc.DB, "")

	tokens := map[string]uint{}
	fences := make([]*restoreGuestFence, 0, 64)
	for ocid := uint(9001); ocid <= 9064; ocid++ {
		fence, err := svc.acquireRestoreGuestFence(t.Context(), clusterModels.BackupJobModeContainer, ocid, 4)
		if err != nil {
			t.Fatalf("acquire restore fence for container %d: %v", ocid, err)
		}
		if fence == nil {
			t.Fatalf("no restore fence for container %d", ocid)
		}
		if other, ok := tokens[fence.token]; ok {
			t.Fatalf("containers %d and %d share restore token %q", other, ocid, fence.token)
		}
		tokens[fence.token] = ocid
		fences = append(fences, fence)
	}
	for _, fence := range fences {
		if err := fence.release(); err != nil {
			t.Fatalf("release restore fence for container %d: %v", fence.guestID, err)
		}
	}

	var count int64
	if err := svc.DB.Model(&clusterModels.ReplicationGuestOperation{}).Count(&count).Error; err != nil {
		t.Fatalf("count restore fences: %v", err)
	}
	if count != 0 {
		t.Fatalf("released restore fences were retained: %d", count)
	}
}

func TestIntegrationContainerStackBackupAndRestore(t *testing.T) {
	zfstest.SkipIfUnavailable(t)
	hostKey := requireLocalhostBackupSSH(t)
	pool, client, cleanup := zfstest.SharedPool(t)
	t.Cleanup(cleanup)
	extractZeltaToTemp(t)

	fake := &fakeContainerBackups{t: t, pool: pool, members: []uint{9001, 9002}, stack: "itest"}
	volume := containerModels.VolumesDataset(pool, 9001) + "/data"
	folder := pool + "/sylve/stacks/itest/db"
	for _, dataset := range []string{volume, containerModels.VolumesDataset(pool, 9002), folder, pool + "/target"} {
		zfstest.EnsureDataset(t, client, dataset)
	}
	if output, err := exec.Command("zfs", "set", "mountpoint=legacy", pool+"/target").CombinedOutput(); err != nil {
		t.Fatalf("legacy target: %v: %s", err, output)
	}
	writeDatasetFile(t, volume, "v1")
	writeDatasetFile(t, folder, "v1")

	svc := newZeltaServiceTestDB(t, &clusterModels.BackupJob{}, &clusterModels.BackupJobOperation{},
		&clusterModels.ScheduledRunReceipt{}, &clusterModels.ScheduledRunResultOutbox{}, &clusterModels.BackupTarget{},
		&clusterModels.BackupEvent{}, &containerModels.Container{})
	service := &Service{DB: svc, Cluster: newTestClusterService(svc, ""), GZFS: client, Container: fake,
		queuedJobs: map[uint]struct{}{}, runningJobs: map[uint]struct{}{}, runningWorkloadOp: map[string]string{}}
	if err := svc.Create(&containerModels.Container{OCID: 9001, Name: "c9001", Pool: pool, Image: "img", Stack: "itest"}).Error; err != nil {
		t.Fatal(err)
	}
	target := clusterModels.BackupTarget{ID: 81, Name: "containers", SSHHost: "root@localhost", BackupRoot: pool + "/target", Enabled: true}
	if err := svc.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	seedBackupTargetHostTrust(t, svc, &target, hostKey)
	anchor := containerModels.VolumesDataset(pool, 9001)
	tail := "j-" + strconv.FormatUint(81, 36) + "/active"
	job := clusterModels.BackupJob{ID: 81, Name: "stack", Mode: clusterModels.BackupJobModeContainer, TargetID: target.ID,
		SourceDataset: anchor, DestSuffix: anchor + "/" + tail, Recursive: true, CronExpr: "0 0 * * *", Enabled: true}
	if err := svc.Create(&job).Error; err != nil {
		t.Fatal(err)
	}
	loadJob := func() *clusterModels.BackupJob {
		var loaded clusterModels.BackupJob
		if err := svc.Preload("Target").First(&loaded, job.ID).Error; err != nil {
			t.Fatal(err)
		}
		return &loaded
	}

	if err := service.runBackupJob(context.Background(), loadJob()); err != nil {
		t.Fatalf("backup: %v\n%s", err, dumpLatestBackupEvent(t, svc))
	}
	event := clusterModels.BackupEvent{}
	if err := svc.Order("id desc").First(&event).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(event.Output, "container_backup_skipped: ocid=9001 source=tank/media reason=outside") ||
		!strings.Contains(event.Output, "container_dataset_backup_start[3/3]") {
		t.Fatalf("backup output: %s", event.Output)
	}
	var point string
	for _, snapshot := range listZFSSnapshots(t, anchor) {
		if name, ok := strings.CutPrefix(snapshot, anchor+"@"); ok && strings.HasPrefix(name, "bk_") {
			point = name
		}
	}
	for _, root := range fake.roots() {
		remote := pool + "/target/" + root + "/" + tail
		metadata, err := service.getRemoteBackupCommitMetadata(context.Background(), &target, remote+"@"+point)
		if err != nil {
			t.Fatalf("commit on %s: %v", remote, err)
		}
		if !slices.Equal(metadata.Roots, fake.roots()) {
			t.Fatalf("commit roots %v, want %v", metadata.Roots, fake.roots())
		}
	}

	writeDatasetFile(t, volume, "v2")
	writeDatasetFile(t, folder, "v2")
	restored := runQueuedTestRestoreJob(t, context.Background(), service, loadJob(), "@"+point)
	if restored.Status != "success" {
		t.Fatalf("restore failed: %s\n%s", restored.Error, restored.Output)
	}
	if got := readDatasetFile(t, volume) + readDatasetFile(t, folder); got != "v1v1" {
		t.Fatalf("restored data = %q", got)
	}
	if fake.stopped != 1 || fake.applied != 1 || fake.aborted != 0 || len(fake.read) != 2 ||
		!strings.Contains(fake.read[9002], `"ocId":9002`) {
		t.Fatalf("container service calls: stopped=%d applied=%d aborted=%d read=%v", fake.stopped, fake.applied, fake.aborted, fake.read)
	}
	if !datasetMounted(t, volume) || !datasetMounted(t, folder) || !strings.Contains(restored.Output, "container_restore_note: applied") {
		t.Fatalf("restored datasets not mounted or notes missing:\n%s", restored.Output)
	}

	writeDatasetFile(t, volume, "v3")
	writeDatasetFile(t, folder, "v3")
	fake.applyErr = errors.New("apply failed on purpose")
	failed := runQueuedTestRestoreJob(t, context.Background(), service, loadJob(), "@"+point)
	if failed.Status == "success" || !strings.Contains(failed.Error, "apply failed on purpose") {
		t.Fatalf("failed apply: status=%s error=%s", failed.Status, failed.Error)
	}
	if got := readDatasetFile(t, volume) + readDatasetFile(t, folder); got != "v3v3" {
		t.Fatalf("data after rolled back restore = %q", got)
	}
	if fake.aborted != 1 || !datasetMounted(t, volume) || !datasetMounted(t, folder) {
		t.Fatalf("rollback: aborted=%d volume mounted=%v folder mounted=%v", fake.aborted, datasetMounted(t, volume), datasetMounted(t, folder))
	}
	output, err := exec.Command("zfs", "list", "-H", "-r", "-o", "name", pool+"/sylve").Output()
	if err != nil || strings.Contains(string(output), ".restoring") || strings.Contains(string(output), "_restore-backup-") {
		t.Fatalf("restore left datasets behind (%v):\n%s", err, output)
	}

	fake.applyErr = nil
	payload := restoreFromTargetPayload{TargetID: target.ID, RemoteDataset: pool + "/target/" + anchor + "/" + tail, Snapshot: "@" + point,
		DestinationDataset: containerModels.VolumesDataset(pool, 9101), ContainerCopy: true, ContainerStack: "itcopy"}
	execution := restoreExecution{OperationID: "test-container-copy"}
	if err := service.runQueuedRestore(context.Background(), execution, restoreEventSpec{SourceDataset: "copy", TargetEndpoint: "test"},
		func() error { return nil }, func(ctx context.Context) error { return service.runRestoreFromTarget(ctx, &target, payload) }); err != nil {
		t.Fatal(err)
	}
	var copied clusterModels.BackupEvent
	if err := svc.Where("operation_id = ?", execution.OperationID).First(&copied).Error; err != nil {
		t.Fatal(err)
	}
	if copied.Status != "success" {
		t.Fatalf("copy failed: %s\n%s", copied.Error, copied.Output)
	}
	copyVolume := containerModels.VolumesDataset(pool, 9101) + "/data"
	copyFolder := pool + "/sylve/stacks/itcopy/db"
	if got := readDatasetFile(t, copyVolume) + readDatasetFile(t, copyFolder) + readDatasetFile(t, volume); got != "v1v1v3" {
		t.Fatalf("copy data + original = %q", got)
	}
	sources := map[uint]uint{}
	for _, member := range fake.request.Members {
		sources[member.OCID] = member.Source
	}
	if !fake.request.New || fake.request.Copy == nil || fake.request.Copy.Stack != "itcopy" || sources[9101] != 9001 || sources[9102] != 9002 {
		t.Fatalf("copy request: new=%v copy=%+v sources=%v", fake.request.New, fake.request.Copy, sources)
	}
	if !datasetMounted(t, copyVolume) || !datasetMounted(t, copyFolder) {
		t.Fatalf("copy datasets not mounted")
	}

	again := runQueuedTestRestoreJob(t, context.Background(), service, loadJob(), "@"+point)
	if again.Status != "success" {
		t.Fatalf("in-place restore after the copy: %s\n%s", again.Error, again.Output)
	}
}
