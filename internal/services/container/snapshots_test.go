// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package container

import (
	"slices"
	"strings"
	"testing"

	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	"github.com/alchemillahq/sylve/internal/testutil/zfstest"
	storagezfs "github.com/alchemillahq/sylve/pkg/storage/zfs"
)

func TestDigestRefDropsTheTag(t *testing.T) {
	for image, want := range map[string]string{
		"docker.io/library/postgres:17":        "docker.io/library/postgres@sha256:abc",
		"localhost:5000/app":                   "localhost:5000/app@sha256:abc",
		"localhost:5000/app:1.2":               "localhost:5000/app@sha256:abc",
		"nginx":                                "nginx@sha256:abc",
		"docker.io/library/redis:7@sha256:old": "docker.io/library/redis@sha256:abc",
	} {
		if got := digestRef(image, "sha256:abc"); got != want {
			t.Errorf("digestRef(%q) = %q, want %q", image, got, want)
		}
	}
}

func TestImagesKeptForSnapshotsMatchAnyOfTheirDigests(t *testing.T) {
	kept := map[string]bool{"sha256:index": true}
	for image, want := range map[*podmanImage]bool{
		{Digest: "sha256:index"}: true,
		{Digest: "sha256:manifest", RepoDigests: []string{"docker.io/library/alpine@sha256:index"}}: true,
		{Digest: "sha256:other", RepoDigests: []string{"docker.io/library/alpine@sha256:other"}}:    false,
	} {
		if got := image.hasDigest(kept); got != want {
			t.Errorf("%+v kept = %v, want %v", *image, got, want)
		}
	}
}

func TestRollbackRefusesSettingsThisNodeCantRun(t *testing.T) {
	service := newTestService(t)
	network := containerModels.Network{Name: "default", Bridge: "sylc1", Subnet: "10.89.0.0/24", Gateway: "10.89.0.1"}
	if err := service.DB.Create(&network).Error; err != nil {
		t.Fatal(err)
	}
	member := containerModels.Container{OCID: 7, Name: "app", Pool: "tank", Image: "x", OS: "linux", NetworkID: &network.ID}
	for _, record := range []*containerModels.Container{&member, {OCID: 9, Name: "other", Pool: "tank", Image: "x"}} {
		if err := service.DB.Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func(change func(*containerModels.Container)) containerModels.Container {
		restored := member
		restored.ID, restored.Network, restored.NetworkID = 0, &containerModels.Network{Name: "default"}, nil
		restored.Mounts = []containerModels.Mount{{Type: containerModels.MountPath, Source: t.TempDir(), Target: "/data"}}
		restored.Annotations = map[string]string{"org.freebsd.jail.allow.mlock": "true"}
		if change != nil {
			change(&restored)
		}
		return restored
	}

	restored, err := service.checkRestored(t.Context(), member, snapshot(nil))
	if err != nil || restored.ID != member.ID || restored.NetworkID == nil || *restored.NetworkID != network.ID || restored.Restart != "no" {
		t.Fatalf("valid snapshot = %+v, %v", restored, err)
	}
	for name, test := range map[string]struct {
		change func(*containerModels.Container)
		want   string
	}{
		"missing folder":   {func(c *containerModels.Container) { c.Mounts[0].Source = "/nonexistent/folder" }, "invalid_mount_path"},
		"sylve's own data": {func(c *containerModels.Container) { c.Mounts[0].Source = service.DataDir }, "invalid_mount_path"},
		"bad annotation":   {func(c *containerModels.Container) { c.Annotations = map[string]string{"bad key": "1"} }, "invalid_annotation"},
		"network gone":     {func(c *containerModels.Container) { c.Network = &containerModels.Network{Name: "gone"} }, "container_snapshot_network_missing: gone"},
		"too many cores":   {func(c *containerModels.Container) { c.Cores = 1 << 20 }, "invalid_cores"},
		"name taken":       {func(c *containerModels.Container) { c.Name = "other" }, "container_name_already_in_use"},
	} {
		if _, err := service.checkRestored(t.Context(), member, snapshot(test.change)); err == nil || !strings.HasPrefix(err.Error(), test.want) {
			t.Errorf("%s: %v, want %s", name, err, test.want)
		}
	}
}

func TestSnapshotRequestsAreTrimmedAndBounded(t *testing.T) {
	for req, want := range map[containerServiceInterfaces.SnapshotRequest]string{
		{Name: "  "}:                     "snapshot_name_required",
		{Name: strings.Repeat("a", 129)}: "snapshot_name_too_long",
		{Name: "ok", Description: strings.Repeat("a", 4097)}: "snapshot_description_too_long",
		{Name: " before upgrade "}:                           "",
	} {
		err := validateSnapshotRequest(&req)
		if got := ""; err != nil {
			got = err.Error()
			if got != want {
				t.Errorf("%q: got %s, want %s", req.Name, got, want)
			}
		} else if want != "" || req.Name != "before upgrade" {
			t.Errorf("%q: got no error and name %q, want %s", req.Name, req.Name, want)
		}
	}
}

func TestStackWideWorkWaitsForNoMember(t *testing.T) {
	service := &Service{}
	busy := service.guestLock(21)
	busy.Lock()
	if _, err := service.lockOthers(20, []uint{20, 21, 22}); err == nil || !strings.HasPrefix(err.Error(), "container_stack_busy") {
		t.Fatal("a member running its own task must make stack-wide work fail fast", err)
	}
	if !service.guestLock(22).TryLock() {
		t.Fatal("a failed attempt must release the members it took")
	}
	service.guestLock(22).Unlock()
	busy.Unlock()
	release, err := service.lockOthers(20, []uint{20, 21, 22})
	if err != nil {
		t.Fatal(err)
	}
	if service.guestLock(21).TryLock() || !service.guestLock(20).TryLock() {
		t.Fatal("the other members are held, the holder's own lock is left to its task")
	}
	service.guestLock(20).Unlock()
	release()
}

func TestIntegrationContainerSnapshotsCoverTheStack(t *testing.T) {
	pool, client := zfstest.DedicatedPool(t)
	service := newSourcesService(t)
	service.GZFS = client
	ctx := t.Context()
	if _, err := storagezfs.EnsureContainerNamespace(ctx, client, pool); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"/extra", "/sylve/stacks", "/sylve/stacks/app", "/sylve/stacks/app/data"} {
		if _, err := client.ZFS.CreateFilesystem(ctx, pool+name, nil); err != nil {
			t.Fatal(err)
		}
	}
	records := []containerModels.Container{
		{OCID: 1, Name: "web", Pool: pool, Image: "busybox", ImageDigest: "sha256:aaa", Stack: "app", AutoSnapshot: true,
			Mounts: []containerModels.Mount{dataset(pool+"/sylve/stacks/app/data", "folder"), dataset(pool+"/extra", "extra")}},
		{OCID: 2, Name: "db", Pool: pool, Image: "postgres", ImageDigest: "sha256:bbb", Stack: "app",
			Mounts: []containerModels.Mount{{Type: containerModels.MountVolume, Source: "data", Target: "/data"}}},
	}
	for i := range records {
		if err := service.DB.Create(&records[i]).Error; err != nil {
			t.Fatal(err)
		}
		if err := service.DB.Model(&records[i]).Update("auto_snapshot", records[i].OCID == 1).Error; err != nil {
			t.Fatal(err)
		}
		if err := service.adopt(ctx, records[i].OCID); err != nil {
			t.Fatal(err)
		}
	}
	records[1].AutoSnapshot = false
	if _, err := client.ZFS.CreateFilesystem(ctx, containerModels.VolumesDataset(pool, 2)+"/data", nil); err != nil {
		t.Fatal(err)
	}
	exists := func(snapshot containerModels.Snapshot) []bool {
		found := make([]bool, len(snapshot.Datasets))
		for i, name := range snapshot.Datasets {
			dataset, _ := client.ZFS.Get(ctx, name+"@"+snapshot.SnapshotName, false)
			found[i] = dataset != nil
		}
		return found
	}

	first, err := service.takeSnapshot(ctx, 1, "First", "before changes", false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{pool + "/extra", pool + "/sylve/containers/1", pool + "/sylve/containers/2", pool + "/sylve/containers/2/data",
		pool + "/sylve/stacks/app", pool + "/sylve/stacks/app/data"}
	if !slices.Equal(first.Members, []uint{1, 2}) || !slices.Equal(first.Datasets, want) || slices.Contains(exists(first), false) {
		t.Fatalf("a stack snapshot takes every member's datasets at once: %v %v %v", first.Members, first.Datasets, exists(first))
	}
	if !strings.HasPrefix(first.SnapshotName, "scs_First_") || len(first.Images) != 2 || first.Images[1].Digest != "sha256:bbb" {
		t.Fatal("unexpected snapshot record", first.SnapshotName, first.Images)
	}
	if listed, err := service.ListSnapshots(ctx, 2); err != nil || len(listed) != 1 || listed[0].ID != first.ID {
		t.Fatal("every member lists its stack's snapshots", listed, err)
	}

	if err := service.DB.Model(&records[1]).Update("title", "Changed").Error; err != nil {
		t.Fatal(err)
	}
	service.refreshMetadata(ctx, 2)
	if restored, err := service.restoredRecord(ctx, records[1], first.SnapshotName); err != nil || restored.Title != "" || restored.ID != records[1].ID {
		t.Fatal("rolling back reads the settings saved in the snapshot", restored.Title, err)
	}

	var autos []containerModels.Snapshot
	for range 5 {
		if err := service.snapshotBeforeUpdate(ctx, 1, records[:1]); err != nil {
			t.Fatal(err)
		}
		latest, _ := service.ListSnapshots(ctx, 1)
		autos = append(autos, latest[len(latest)-1])
	}
	if err := service.snapshotBeforeUpdate(ctx, 2, records[1:]); err != nil {
		t.Fatal(err)
	}
	listed, _ := service.ListSnapshots(ctx, 1)
	if len(listed) != 1+autoSnapshotsKept || listed[0].ID != first.ID || !listed[1].Auto || listed[1].ID != autos[2].ID {
		t.Fatal("only the last automatic snapshots are kept, and only for containers that want them", len(listed))
	}
	if slices.Contains(exists(autos[0]), true) || slices.Contains(exists(autos[4]), false) {
		t.Fatal("pruned automatic snapshots leave no ZFS snapshots behind")
	}

	if err := service.deleteSnapshot(ctx, first); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(exists(first), true) {
		t.Fatal("deleting a snapshot destroys it on every dataset")
	}
	service.forgetSnapshots(ctx, 2)
	if left, _ := service.ListSnapshots(ctx, 1); len(left) != 0 || slices.Contains(exists(autos[4]), true) {
		t.Fatal("a deleted member takes its stack's snapshots with it", len(left))
	}
}
