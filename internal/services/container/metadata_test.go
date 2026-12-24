// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package container

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	nfsModels "github.com/alchemillahq/sylve/internal/db/models/nfs"
	sambaModels "github.com/alchemillahq/sylve/internal/db/models/samba"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	"github.com/alchemillahq/sylve/internal/testutil"
	"github.com/alchemillahq/sylve/internal/testutil/zfstest"
	storagezfs "github.com/alchemillahq/sylve/pkg/storage/zfs"
)

func writeMetadataFile(t *testing.T, root string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".sylve"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, metadataFile), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestMetadataKeepsTheContainerButNotWhatOnlyThisNodeKnows(t *testing.T) {
	network := &containerModels.Network{ID: 3, Name: "app", Bridge: "sylc3", Subnet: "10.89.3.0/24", Gateway: "10.89.3.1"}
	record := containerModels.Container{ID: 12, OCID: 7, Name: "db", Title: "Database", Pool: "tank",
		Image: "docker.io/library/postgres:17", ImageDigest: "sha256:abc", OS: "linux",
		Env:       []containerModels.EnvVar{{Name: "POSTGRES_PASSWORD", Value: "secret"}},
		NetworkID: &network.ID, Network: network, IP: "10.89.3.7",
		Ports:   []containerModels.Port{{Protocol: "tcp", HostPort: 5432, ContainerPort: 5432}},
		Mounts:  []containerModels.Mount{{Type: containerModels.MountVolume, Source: "data", Target: "/var/lib/postgresql/data", GUID: "42"}},
		Restart: "always", StopTimeout: 30, StartAtBoot: true, Stack: "app", StackTitle: "App", Service: "db",
		RuntimeID: "abc123", CreationPending: true, UpdateDigest: "sha256:def", UpdatedAt: time.Now()}

	data, err := marshalMetadata(record)
	if err != nil {
		t.Fatal(err)
	}
	for _, local := range []string{"abc123", "sha256:def"} {
		if strings.Contains(string(data), local) {
			t.Fatalf("container.json holds %s, which only this node knows or which changes on its own", local)
		}
	}
	root := t.TempDir()
	writeMetadataFile(t, root, data)
	metadata, err := readMetadata(root)
	if err != nil {
		t.Fatal(err)
	}
	want := record
	want.ID, want.RuntimeID, want.CreationPending, want.UpdateDigest, want.UpdatedAt = 0, "", false, "", time.Time{}
	if metadata.Version != metadataVersion || !reflect.DeepEqual(metadata.Container, want) {
		t.Fatalf("read back\n%+v\nwant\n%+v", metadata.Container, want)
	}
	again, _ := marshalMetadata(metadata.Container)
	if string(again) != string(data) {
		t.Fatal("writing what was read must not change the file")
	}
}

func TestReadMetadataRejectsWhatItCannotTrust(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "container.json")
	valid, _ := marshalMetadata(containerModels.Container{OCID: 7, Name: "db", Pool: "tank", Image: "postgres"})
	if err := os.WriteFile(outside, valid, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		setup func(root string)
		want  string
	}{
		"missing": {func(string) {}, "container_metadata_unreadable"},
		"garbage": {func(root string) { writeMetadataFile(t, root, []byte("{")) }, "container_metadata_invalid"},
		"newer": {func(root string) {
			writeMetadataFile(t, root, []byte(`{"version": 2, "container": {"ocId": 7, "name": "db", "pool": "tank", "image": "postgres"}}`))
		}, "container_metadata_version_unsupported"},
		"no image": {func(root string) {
			writeMetadataFile(t, root, []byte(`{"version": 1, "container": {"ocId": 7, "name": "db", "pool": "tank"}}`))
		}, "container_metadata_invalid"},
		"link out": {func(root string) {
			if err := os.MkdirAll(filepath.Join(root, ".sylve"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(root, metadataFile)); err != nil {
				t.Fatal(err)
			}
		}, "container_metadata_unreadable"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			test.setup(root)
			if _, err := readMetadata(root); err == nil || !strings.HasPrefix(err.Error(), test.want) {
				t.Fatalf("got %v, want %s", err, test.want)
			}
		})
	}
}

func newSourcesService(t *testing.T) *Service {
	t.Helper()
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{}, &jailModels.Jail{}, &jailModels.Storage{},
		&vmModels.VM{}, &vmModels.Storage{}, &vmModels.VMStorageDataset{},
		&models.User{}, &models.Group{}, &sambaModels.SambaShare{}, &nfsModels.NFSShare{})
	if err := containerModels.Migrate(db); err != nil {
		t.Fatal(err)
	}
	return &Service{DB: db, DataDir: t.TempDir()}
}

func dataset(source, guid string) containerModels.Mount {
	return containerModels.Mount{Type: containerModels.MountDataset, Source: source, Target: "/" + guid, GUID: guid}
}

func TestSourcesLeaveOutPathsAndDatasetsSharedWithOthers(t *testing.T) {
	service := newSourcesService(t)
	db := service.DB
	for _, row := range []any{
		&containerModels.Container{OCID: 7, Name: "app", Pool: "tank", Image: "app", Mounts: []containerModels.Mount{
			{Type: containerModels.MountVolume, Source: "data", Target: "/data", GUID: "vol"},
			{Type: containerModels.MountPath, Source: "/srv/media", Target: "/media"},
			dataset("tank/pg", "own"),
			dataset("tank/sylve/containers/7/data", "vol"),
			dataset("tank/borrowed", "other"),
			dataset("tank/jaildata", "jail"),
			dataset("tank/vmfs", "vm"),
			dataset("tank/smb", "smb"),
			dataset("tank/nfs", "nfs"),
			dataset("tank/sylve/jails/105", "jailroot"),
			dataset("tank/sylve", "sylve"),
		}},
		&containerModels.Container{OCID: 9, Name: "other", Pool: "tank", Image: "other", Mounts: []containerModels.Mount{dataset("tank/borrowed", "other")}},
		&jailModels.Jail{CTID: 105, Name: "j105", Storages: []jailModels.Storage{{Pool: "tank", GUID: "jail", Name: "tank/jaildata"}}},
		&vmModels.VM{RID: 100, Name: "vm100", Storages: []vmModels.Storage{{Type: vmModels.VMStorageTypeFilesystem,
			Dataset: vmModels.VMStorageDataset{Pool: "tank", Name: "tank/vmfs", GUID: "vm"}}}},
		&sambaModels.SambaShare{Name: "media", Dataset: "smb"},
		&nfsModels.NFSShare{NFSShareConfig: nfsModels.NFSShareConfig{Dataset: "nfs", Clients: []string{}}},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	got, err := service.sources(t.Context(), 7)
	if err != nil {
		t.Fatal(err)
	}
	want := Sources{Members: []uint{7},
		Datasets: []Source{{Name: "tank/sylve/containers/7", Recursive: true}, {Name: "tank/pg"}},
		Skipped: []containerModels.Skipped{
			{OCID: 7, Source: "/srv/media", Reason: SkippedPath},
			{OCID: 7, Source: "tank/borrowed", Reason: SkippedShared, By: "container:9"},
			{OCID: 7, Source: "tank/jaildata", Reason: SkippedShared, By: "jail:105"},
			{OCID: 7, Source: "tank/vmfs", Reason: SkippedShared, By: "vm:100"},
			{OCID: 7, Source: "tank/smb", Reason: SkippedShared, By: "samba:media"},
			{OCID: 7, Source: "tank/nfs", Reason: SkippedShared, By: "nfs"},
			{OCID: 7, Source: "tank/sylve/jails/105", Reason: SkippedShared, By: "sylve:jails/105"},
			{OCID: 7, Source: "tank/sylve", Reason: SkippedShared, By: "sylve"},
		}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sources\n%+v\nwant\n%+v", got, want)
	}
}

func TestIntegrationContainerDatasetOutlivesItOnlyWithVolumes(t *testing.T) {
	pool, client := zfstest.DedicatedPool(t)
	service := newSourcesService(t)
	service.GZFS = client
	ctx := t.Context()
	if _, err := storagezfs.EnsureContainerNamespace(ctx, client, pool); err != nil {
		t.Fatal(err)
	}
	volume := []containerModels.Mount{{Type: containerModels.MountVolume, Source: "data", Target: "/data"}}
	records := map[uint]containerModels.Container{
		1: {OCID: 1, Name: "bare", Pool: pool, Image: "busybox"},
		2: {OCID: 2, Name: "kept", Pool: pool, Image: "busybox", Mounts: volume},
		3: {OCID: 3, Name: "gone", Pool: pool, Image: "busybox", Mounts: volume},
	}
	for ocid, record := range records {
		if err := service.DB.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
		if err := service.adopt(ctx, ocid); err != nil {
			t.Fatal(err)
		}
		root, err := client.ZFS.Get(ctx, containerModels.VolumesDataset(pool, ocid), false)
		if err != nil {
			t.Fatal(err)
		}
		mountpoint, err := storagezfs.FilesystemMountpoint(root)
		if err != nil {
			t.Fatal(err)
		}
		if metadata, err := readMetadata(mountpoint); err != nil || metadata.Container.Name != record.Name {
			t.Fatal("adopting must create the dataset and write container.json", ocid, metadata.Container.Name, err)
		}
		if len(record.Mounts) > 0 {
			if _, err := client.ZFS.CreateFilesystem(ctx, root.Name+"/data", nil); err != nil {
				t.Fatal(err)
			}
		}
	}

	for ocid, volumes := range map[uint]bool{1: false, 2: false, 3: true} {
		if err := service.deleteDataset(ctx, records[ocid], volumes); err != nil {
			t.Fatal(err)
		}
	}
	for ocid, kept := range map[uint]bool{1: false, 2: true, 3: false} {
		dataset, _ := client.ZFS.Get(ctx, containerModels.VolumesDataset(pool, ocid), false)
		if (dataset != nil) != kept {
			t.Fatalf("container %d: dataset kept %v, want %v", ocid, dataset != nil, kept)
		}
	}
}

func TestStacksGoWholeWithTheirFolders(t *testing.T) {
	service := newSourcesService(t)
	for _, record := range []containerModels.Container{
		{OCID: 20, Name: "web", Pool: "tank", Image: "web", Stack: "app", Mounts: []containerModels.Mount{
			dataset("tank/sylve/stacks/app/html", "html"), dataset("tank/both", "both")}},
		{OCID: 21, Name: "db", Pool: "tank", Image: "db", Stack: "app", Mounts: []containerModels.Mount{
			dataset("tank/sylve/stacks/app/data/pg", "pg"), dataset("tank/both", "both"),
			{Type: containerModels.MountVolume, Source: "cache", Target: "/cache", GUID: "cache"}}},
		{OCID: 22, Name: "alone", Pool: "tank", Image: "alone"},
	} {
		if err := service.DB.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
	}
	want := Sources{Members: []uint{20, 21}, Datasets: []Source{
		{Name: "tank/sylve/containers/20", Recursive: true}, {Name: "tank/sylve/containers/21", Recursive: true},
		{Name: "tank/sylve/stacks/app", Recursive: true}, {Name: "tank/both"}}}
	for _, ocid := range []uint{20, 21} {
		got, err := service.sources(t.Context(), ocid)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("sources of %d\n%+v (%v)\nwant\n%+v", ocid, got, err, want)
		}
	}
}
