// SPDX-License-Identifier: BSD-2-Clause

package zelta

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	"github.com/alchemillahq/sylve/internal/testutil/zfstest"
)

func TestRemapMigratedVMMetadataPoolsMovesOnlyTheVMsOwnDatasets(t *testing.T) {
	meta := &restoredVMMetadata{
		VM: vmModels.VM{RID: 40, Storages: []vmModels.Storage{
			{Type: vmModels.VMStorageTypeZVol, Pool: "tank", Dataset: vmModels.VMStorageDataset{Pool: "tank", Name: "tank/sylve/virtual-machines/40/zvol-1"}},
			{Type: vmModels.VMStorageTypeRaw, Pool: "tank"},
			{Type: vmModels.VMStorageTypeZVol, Pool: "fast", Dataset: vmModels.VMStorageDataset{Pool: "fast", Name: "fast/sylve/virtual-machines/40/zvol-3"}},
			{Type: vmModels.VMStorageTypeFilesystem, Pool: "tank", Dataset: vmModels.VMStorageDataset{Pool: "tank", Name: "tank/shares/media"}},
			{Type: vmModels.VMStorageTypeDiskImage, Pool: "tank"},
			{Type: vmModels.VMStorageTypeZVol, Pool: "tank", Dataset: vmModels.VMStorageDataset{Pool: "tank", Name: "tank/sylve/virtual-machines/400/zvol-6"}},
		}},
		Snapshots: []vmModels.VMSnapshot{{RootDatasets: []string{"tank/sylve/virtual-machines/40", "fast/sylve/virtual-machines/40"}}},
	}

	remapMigratedVMMetadataPools(meta, map[string]string{"tank": "data"})

	want := []struct{ pool, dataset string }{
		{"data", "data/sylve/virtual-machines/40/zvol-1"},
		{"data", ""},
		{"fast", "fast/sylve/virtual-machines/40/zvol-3"},
		{"tank", "tank/shares/media"},
		{"tank", ""},
		{"tank", "tank/sylve/virtual-machines/400/zvol-6"},
	}
	for i, storage := range meta.VM.Storages {
		if storage.Pool != want[i].pool || storage.Dataset.Name != want[i].dataset {
			t.Errorf("storage %d = pool %q dataset %q, want pool %q dataset %q",
				i, storage.Pool, storage.Dataset.Name, want[i].pool, want[i].dataset)
		}
		if storage.Dataset.Name != "" && storage.Dataset.Pool != storage.Pool {
			t.Errorf("storage %d dataset pool = %q, storage pool = %q", i, storage.Dataset.Pool, storage.Pool)
		}
	}
	if roots := meta.Snapshots[0].RootDatasets; !slices.Equal(roots, []string{
		"data/sylve/virtual-machines/40", "fast/sylve/virtual-machines/40",
	}) {
		t.Fatalf("snapshot roots = %v", roots)
	}
}

func TestRebaseMigratedJailFstabFollowsTheNewRootMountpoint(t *testing.T) {
	mountPoint := t.TempDir()
	t.Cleanup(func() { _ = exec.Command("chflags", "-R", "noschg", mountPoint).Run() })
	meta := &restoredJailMetadata{
		Jail: jailModels.Jail{
			CTID:  23,
			Fstab: "/srv/media /tank/sylve/jails/23/mnt/media nullfs ro 0 0\n/srv/other /elsewhere nullfs ro 0 0",
		},
		RootMountpoint: "/tank/sylve/jails/23",
	}
	svc := &Service{}

	if err := svc.rebaseMigratedJailFstab(meta, mountPoint); err != nil {
		t.Fatal(err)
	}
	want := "/srv/media " + mountPoint + "/mnt/media nullfs ro 0 0\n/srv/other /elsewhere nullfs ro 0 0"
	if meta.Jail.Fstab != want {
		t.Fatalf("fstab = %q, want %q", meta.Jail.Fstab, want)
	}

	raw, err := os.ReadFile(filepath.Join(mountPoint, ".sylve", "jail.json"))
	if err != nil {
		t.Fatal(err)
	}
	var written struct {
		Fstab          string `json:"fstab"`
		RootMountpoint string `json:"rootMountpoint"`
	}
	if err := json.Unmarshal(raw, &written); err != nil {
		t.Fatal(err)
	}
	if written.Fstab != want || written.RootMountpoint != mountPoint {
		t.Fatalf("jail.json fstab = %q, root mountpoint = %q", written.Fstab, written.RootMountpoint)
	}

	meta.RootMountpoint = mountPoint
	meta.Jail.Fstab = "/srv/media /unchanged nullfs ro 0 0"
	if err := svc.rebaseMigratedJailFstab(meta, mountPoint); err != nil || meta.Jail.Fstab != "/srv/media /unchanged nullfs ro 0 0" {
		t.Fatalf("same mountpoint changed fstab to %q (err %v)", meta.Jail.Fstab, err)
	}
}

func TestRemapMigratedVMMetadataPoolsCollapsesMergedSnapshotRoots(t *testing.T) {
	meta := &restoredVMMetadata{
		VM:        vmModels.VM{RID: 40},
		Snapshots: []vmModels.VMSnapshot{{RootDatasets: []string{"tank/sylve/virtual-machines/40", "fast/sylve/virtual-machines/40"}}},
	}
	remapMigratedVMMetadataPools(meta, map[string]string{"tank": "data", "fast": "data"})
	if roots := meta.Snapshots[0].RootDatasets; !slices.Equal(roots, []string{"data/sylve/virtual-machines/40"}) {
		t.Fatalf("snapshot roots = %v", roots)
	}
}

func TestIntegrationMergeMigratedVMRootsMovesStagedDisksIntoRoot(t *testing.T) {
	pool, client := zfstest.DedicatedPool(t)
	root := pool + "/sylve/virtual-machines/731"
	staging := root + ".merge-1"
	zfstest.EnsureDataset(t, client, root+"/raw-1")
	zfstest.EnsureDataset(t, client, staging+"/raw-2")
	if _, err := client.ZFS.CreateVolume(t.Context(), staging+"/zvol-3", 1<<20, nil); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("zfs", "snapshot", "-r", staging+"@svms_before_1").CombinedOutput(); err != nil {
		t.Fatalf("snapshot staging: %v\n%s", err, output)
	}

	svc := &Service{GZFS: client}
	stagings := []MigrationStaging{{Source: "fast/sylve/virtual-machines/731", Root: root, Staging: staging}}
	if warnings, err := svc.MergeMigratedVMRoots(t.Context(), 731, []string{root}, stagings); err != nil || len(warnings) != 0 {
		t.Fatalf("merge: warnings %v, err %v", warnings, err)
	}
	for _, name := range []string{root + "/raw-1", root + "/raw-2", root + "/zvol-3", root + "/raw-2@svms_before_1", root + "/zvol-3@svms_before_1"} {
		if output, err := exec.Command("zfs", "list", "-H", "-t", "all", name).CombinedOutput(); err != nil {
			t.Errorf("%s missing after merge: %v\n%s", name, err, output)
		}
	}
	if exec.Command("zfs", "list", "-H", staging).Run() == nil {
		t.Errorf("staging %s still exists", staging)
	}
	if _, err := svc.MergeMigratedVMRoots(t.Context(), 731, []string{root}, stagings); err != nil {
		t.Fatalf("retried merge: %v", err)
	}
}

// Issue #261: zvol-14 on zroot (boot) and on nvme (data), with nvme mapped to
// zroot. nvme sorts first, so its disk lands in the root and the boot disk is
// staged. The test pool plays zroot.
func sameNamedDisksLayout(t *testing.T) (svc *Service, pool, root string, stagings []MigrationStaging) {
	t.Helper()
	pool, client := zfstest.DedicatedPool(t)
	root = pool + "/sylve/virtual-machines/301"
	staging := root + ".merge-1"
	zfstest.EnsureVolume(t, client, root+"/zvol-14", 8)
	zfstest.EnsureVolume(t, client, staging+"/zvol-14", 4)

	svc = &Service{GZFS: client}
	disk := func(pool string) vmModels.Storage {
		name := pool + "/sylve/virtual-machines/301/zvol-14"
		return vmModels.Storage{ID: 14, Type: vmModels.VMStorageTypeZVol, Pool: pool,
			Dataset: vmModels.VMStorageDataset{Pool: pool, Name: name}}
	}
	meta := &restoredVMMetadata{VM: vmModels.VM{RID: 301, Name: "vm-301", Storages: []vmModels.Storage{disk(pool), disk("nvme")}}}
	if err := svc.writeVMMetadataToDataset(t.Context(), root, meta); err != nil {
		t.Fatal(err)
	}
	return svc, pool, root, []MigrationStaging{{Source: root, Root: root, Staging: staging}}
}

func requireVolumeSize(t *testing.T, dataset string, megabytes int) {
	t.Helper()
	output, err := exec.Command("zfs", "get", "-Hp", "-o", "value", "volsize", dataset).CombinedOutput()
	if err != nil {
		t.Fatalf("volsize of %s: %v\n%s", dataset, err, output)
	}
	if got, want := strings.TrimSpace(string(output)), strconv.Itoa(megabytes<<20); got != want {
		t.Fatalf("volsize of %s = %s, want %s", dataset, got, want)
	}
}

func requireSameNamedDisksMerged(t *testing.T, svc *Service, pool, root string, stagings []MigrationStaging) {
	t.Helper()
	requireVolumeSize(t, root+"/zvol-14", 8)
	requireVolumeSize(t, root+"/zvol-15", 4)
	if exec.Command("zfs", "list", "-H", stagings[0].Staging).Run() == nil {
		t.Fatalf("staging %s still exists", stagings[0].Staging)
	}
	_, meta, err := svc.readMigratedVMMetadata(t.Context(), 301, []string{root})
	if err != nil {
		t.Fatal(err)
	}
	remapMigratedVMMetadataPools(meta, map[string]string{"nvme": pool})
	var names []string
	for _, storage := range meta.VM.Storages {
		names = append(names, storage.Dataset.Name)
	}
	if !slices.Equal(names, []string{root + "/zvol-15", root + "/zvol-14"}) {
		t.Fatalf("boot and data disks after import = %v", names)
	}
}

func TestIntegrationMergeMigratedVMRootsRenamesSameNamedDisk(t *testing.T) {
	svc, pool, root, stagings := sameNamedDisksLayout(t)

	warnings, err := svc.MergeMigratedVMRoots(t.Context(), 301, []string{root}, stagings)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if want := "warning_migrated_disk_renamed: " + root + "/zvol-14 -> " + root + "/zvol-15"; !slices.Equal(warnings, []string{want}) {
		t.Fatalf("warnings = %v, want %s", warnings, want)
	}
	requireSameNamedDisksMerged(t, svc, pool, root, stagings)

	if warnings, err := svc.MergeMigratedVMRoots(t.Context(), 301, []string{root}, stagings); err != nil || len(warnings) != 0 {
		t.Fatalf("retried merge: warnings %v, err %v", warnings, err)
	}
	requireSameNamedDisksMerged(t, svc, pool, root, stagings)
}

func TestIntegrationMergeMigratedVMRootsResumesAfterMetadataUpdate(t *testing.T) {
	svc, pool, root, stagings := sameNamedDisksLayout(t)
	// As if an earlier attempt stopped after updating vm.json.
	if err := svc.renameMigratedVMMetadataDisks(t.Context(), 301, []string{root}, map[string]string{
		root + "/zvol-14": root + "/zvol-15",
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.MergeMigratedVMRoots(t.Context(), 301, []string{root}, stagings); err != nil {
		t.Fatalf("resumed merge: %v", err)
	}
	requireSameNamedDisksMerged(t, svc, pool, root, stagings)
}
