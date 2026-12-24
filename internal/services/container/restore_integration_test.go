// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package container

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	"github.com/alchemillahq/sylve/internal/services/startup"
	"github.com/alchemillahq/sylve/internal/testutil"
	"github.com/alchemillahq/sylve/internal/testutil/zfstest"
	storagezfs "github.com/alchemillahq/sylve/pkg/storage/zfs"
)

func TestIntegrationContainerRestoreRealPodman(t *testing.T) {
	if testing.Short() || os.Geteuid() != 0 {
		t.Skip("requires root on FreeBSD")
	}
	if _, err := os.Stat(podmanBinary); err != nil {
		t.Skip("podman is not installed")
	}
	pool, client := zfstest.DedicatedPool(t)
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(runDir, pool)) })
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
	if err := containerModels.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.BasicSettings{Pools: []string{pool}, Services: []models.AvailableService{models.Containers}}).Error; err != nil {
		t.Fatal(err)
	}
	service := &Service{DB: db, GZFS: client, DataDir: t.TempDir(), PrepareHost: (&startup.Service{}).PrepareContainerHost}
	t.Cleanup(func() { service.ReleasePool(pool) })
	ctx := t.Context()
	if err := service.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}

	const ocid, local = 9201, "localhost/sylve-itest"
	if err := service.PullImage(ctx, pool, "docker.io/library/busybox:1.36", "linux"); err != nil {
		t.Fatal(err)
	}
	if err := service.api(ctx, pool, "tag", http.MethodPost, "/images/docker.io%2Flibrary%2Fbusybox:1.36/tag?repo="+url.QueryEscape(local)+"&tag=1", nil, nil); err != nil {
		t.Fatal(err)
	}
	spec := containerServiceInterfaces.Spec{Image: local + ":1", OS: "linux", Network: containerServiceInterfaces.HostNetwork,
		Command: []string{"sleep", "600"}, Env: []containerModels.EnvVar{{Name: "STATE", Value: "backed-up"}},
		Mounts: []containerModels.Mount{{Type: containerModels.MountVolume, Source: "data", Target: "/data"}}}
	if err := service.Create(ctx, containerServiceInterfaces.CreateRequest{OCID: ocid, Name: "restore-web", Pool: pool,
		StartAfterCreate: true, Spec: spec}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = service.delete(context.Background(), ocid, true, true) })
	root := containerModels.VolumesDataset(pool, ocid)
	mountpoint := func(name string) string {
		dataset, err := client.ZFS.Get(ctx, name, false)
		if err != nil {
			t.Fatal(err)
		}
		path, err := storagezfs.FilesystemMountpoint(dataset)
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	writeData := func(value string) {
		if err := os.WriteFile(filepath.Join(mountpoint(root+"/data"), "file"), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	readData := func() string {
		data, err := os.ReadFile(filepath.Join(mountpoint(root+"/data"), "file"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	running := func() bool {
		for range 50 {
			if detail, _ := service.Get(ctx, ocid); detail.Runtime != nil && detail.Runtime.State == "running" {
				return true
			}
			time.Sleep(200 * time.Millisecond)
		}
		return false
	}
	zfs := func(args ...string) {
		if output, err := exec.Command("zfs", args...).CombinedOutput(); err != nil {
			t.Fatalf("zfs %v: %v: %s", args, err, output)
		}
	}
	swap := func() {
		zfs("rollback", "-r", root+"@bk1")
		zfs("rollback", "-r", root+"/data@bk1")
	}

	writeData("v1")
	if err := service.PrepareBackup(ctx, ocid, true); err != nil {
		t.Fatal(err)
	}
	created, _ := service.record(ctx, ocid)
	createdImage, err := service.inspectImage(ctx, pool, digestRef(created.Image, created.ImageDigest))
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(mountpoint(root), imageArchives, archiveName(created.ImageDigest))
	if info, err := os.Stat(archive); err != nil || info.Size() == 0 {
		t.Fatalf("image archive %s: %v", archive, err)
	}
	zfs("snapshot", "-r", root+"@bk1")
	backup := filepath.Join(mountpoint(root), ".zfs", "snapshot", "bk1")
	members := []containerServiceInterfaces.RestoreMember{{OCID: ocid, Source: ocid, Pool: pool, Root: backup}}

	t.Run("in place over a running container", func(t *testing.T) {
		changed := spec
		changed.Env = []containerModels.EnvVar{{Name: "STATE", Value: "changed"}}
		if err := service.Update(ctx, ocid, changed); err != nil {
			t.Fatal(err)
		}
		writeData("v2")
		restore, err := service.PrepareRestore(ctx, containerServiceInterfaces.RestoreRequest{Members: members})
		if err != nil {
			t.Fatal(err)
		}
		if err := restore.Stop(ctx); err != nil {
			t.Fatal(err)
		}
		swap()
		if _, err := restore.Apply(ctx); err != nil {
			t.Fatal(err)
		}
		record, _ := service.record(ctx, ocid)
		if record.Env[0].Value != "backed-up" || readData() != "v1" || record.ImageDigest != created.ImageDigest || !running() {
			t.Fatalf("restored env=%v data=%q digest=%s running=%v", record.Env, readData(), record.ImageDigest, running())
		}
	})

	t.Run("a name taken by another container blocks it", func(t *testing.T) {
		if err := service.Delete(ctx, ocid, false); err != nil {
			t.Fatal(err)
		}
		other := spec
		if err := service.Create(ctx, containerServiceInterfaces.CreateRequest{OCID: 9202, Name: "restore-web", Pool: pool, Spec: other}); err != nil {
			t.Fatal(err)
		}
		_, err := service.PrepareRestore(ctx, containerServiceInterfaces.RestoreRequest{Members: members})
		if err == nil || !strings.Contains(err.Error(), "container_name_already_in_use") {
			t.Fatalf("restore over a taken name: %v", err)
		}
		if err := service.Delete(ctx, 9202, true); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("deleted container comes back with its image from the backup", func(t *testing.T) {
		images, err := service.ListImages(ctx, pool)
		if err != nil {
			t.Fatal(err)
		}
		for _, image := range images {
			if err := service.api(ctx, pool, "rmi", http.MethodDelete, "/images/"+image.ID+"?force=true", nil, nil); err != nil {
				t.Fatal(err)
			}
		}
		restore, err := service.PrepareRestore(ctx, containerServiceInterfaces.RestoreRequest{Members: members})
		if err != nil {
			t.Fatal(err)
		}
		if err := restore.Stop(ctx); err != nil {
			t.Fatal(err)
		}
		swap()
		notes, err := restore.Apply(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(notes, func(note string) bool { return strings.HasPrefix(note, "restore-web: image loaded from the backup") }) ||
			!slices.Contains(notes, "restore-web: restored stopped") {
			t.Fatalf("notes: %v", notes)
		}
		record, err := service.record(ctx, ocid)
		if err != nil || record.RuntimeID == "" || record.ImageDigest == "" || readData() != "v1" {
			t.Fatalf("restored record %+v: %v", record, err)
		}
		image, err := service.inspectImage(ctx, pool, digestRef(record.Image, record.ImageDigest))
		if err != nil || image.ID != createdImage.ID {
			t.Fatalf("restored image %+v (%v), want id %s", image, err, createdImage.ID)
		}
		if err := service.Action(ctx, ocid, "start"); err != nil || !running() {
			t.Fatalf("restored container does not start: %v", err)
		}
	})

	t.Run("a copy runs next to the original", func(t *testing.T) {
		const copyID = 9301
		copyRoot := containerModels.VolumesDataset(pool, copyID)
		zfs("clone", root+"@bk1", copyRoot)
		zfs("clone", root+"/data@bk1", copyRoot+"/data")
		t.Cleanup(func() { _ = service.delete(context.Background(), copyID, true, true) })
		restore, err := service.PrepareRestore(ctx, containerServiceInterfaces.RestoreRequest{New: true, Copy: &containerServiceInterfaces.RestoreCopy{},
			Members: []containerServiceInterfaces.RestoreMember{{OCID: copyID, Source: ocid, Pool: pool, Root: backup}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := restore.Stop(ctx); err != nil {
			t.Fatal(err)
		}
		notes, err := restore.Apply(ctx)
		if err != nil {
			t.Fatal(err)
		}
		copied, err := service.record(ctx, copyID)
		if err != nil || copied.Name != "restore-web-restore" || copied.StartAtBoot || copied.RuntimeID == "" ||
			!slices.Contains(notes, "restore-web-restore: restored stopped") {
			t.Fatalf("copy %+v notes %v: %v", copied, notes, err)
		}
		data, err := os.ReadFile(filepath.Join(mountpoint(copyRoot+"/data"), "file"))
		if err != nil || string(data) != "v1" || !running() {
			t.Fatalf("copy data %q (%v), original running=%v", data, err, running())
		}
		if _, err := service.PrepareRestore(ctx, containerServiceInterfaces.RestoreRequest{New: true,
			Members: []containerServiceInterfaces.RestoreMember{{OCID: ocid, Source: ocid, Pool: pool, Root: backup}}}); err == nil ||
			!strings.Contains(err.Error(), "container_restore_id_in_use") {
			t.Fatalf("restoring over an existing container from a target: %v", err)
		}
	})
}
