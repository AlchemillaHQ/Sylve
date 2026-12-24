// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package libvirt

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/alchemillahq/gzfs"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	utilitiesModels "github.com/alchemillahq/sylve/internal/db/models/utilities"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	clusterServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/cluster"
	libvirtServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/libvirt"

	clusterService "github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/alchemillahq/sylve/internal/testutil"
	"gorm.io/gorm"
)

func testCreateRequest(rid uint, vncPort int) libvirtServiceInterfaces.CreateVMRequest {
	return libvirtServiceInterfaces.CreateVMRequest{
		Name:                 fmt.Sprintf("vm-%d", rid),
		RID:                  &rid,
		Description:          "test vm",
		StorageType:          libvirtServiceInterfaces.StorageTypeNone,
		StorageEmulationType: libvirtServiceInterfaces.AHCIHDStorageEmulation,
		SwitchName:           "none",
		CPUSockets:           1,
		CPUCores:             1,
		CPUThreads:           1,
		RAM:                  1024 * 1024 * 512,
		VNCPort:              vncPort,
		VNCPassword:          "test-password",
		VNCResolution:        "640x480",
		StartOrder:           0,
		TimeOffset:           libvirtServiceInterfaces.TimeOffsetUTC,
	}
}

type vmCreatePrecheckZFSRunner struct {
	existing map[string]struct{}
}

func (r *vmCreatePrecheckZFSRunner) Run(_ context.Context, _ io.Reader, stdout, _ io.Writer, _ string, args ...string) error {
	datasetName := ""
	recursive := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "list", "-p", "-j":
			continue
		case "-r":
			recursive = true
			continue
		case "-o", "-t":
			i++
			continue
		default:
			if strings.HasPrefix(args[i], "-") {
				continue
			}
			datasetName = args[i]
		}
	}

	if stdout == nil {
		return nil
	}

	datasets := make(map[string]string)

	switch {
	case datasetName == "":
		for existing := range r.existing {
			datasets[existing] = existing
		}
	case recursive:
		prefix := datasetName + "/"
		for existing := range r.existing {
			if existing == datasetName || strings.HasPrefix(existing, prefix) {
				datasets[existing] = existing
			}
		}
	default:
		if _, ok := r.existing[datasetName]; ok {
			datasets[datasetName] = datasetName
		}
	}

	if len(datasets) > 0 {
		builder := strings.Builder{}
		builder.WriteString(`{"output_version":{"name":"zfs","vers_major":0,"vers_minor":0},"datasets":{`)
		i := 0
		for name := range datasets {
			if i > 0 {
				builder.WriteString(",")
			}
			builder.WriteString(fmt.Sprintf(
				`"%s":{"name":"%s","pool":"%s","properties":{"guid":{"value":"1"},"mountpoint":{"value":"/"},"used":{"value":"0"},"available":{"value":"0"},"referenced":{"value":"0"},"compressratio":{"value":"1.00x"}}}`,
				name,
				name,
				strings.SplitN(strings.TrimPrefix(name, "/"), "/", 2)[0],
			))
			i++
		}
		builder.WriteString("}}")

		_, err := io.WriteString(stdout, builder.String())
		return err
	}

	_, err := io.WriteString(stdout, `{"output_version":{"name":"zfs","vers_major":0,"vers_minor":0},"datasets":{}}`)
	return err
}

func newVMCreatePrecheckTestService(db *gorm.DB, pools []string, existingDatasets []string) *Service {
	poolList := make([]*gzfs.ZPool, 0, len(pools))
	for _, pool := range pools {
		poolList = append(poolList, &gzfs.ZPool{Name: pool})
	}

	existing := make(map[string]struct{}, len(existingDatasets))
	for _, dataset := range existingDatasets {
		existing[dataset] = struct{}{}
	}

	return &Service{
		DB:     db,
		System: storageTestSystemService{pools: poolList},
		GZFS: gzfs.NewClient(gzfs.Options{
			Runner: &vmCreatePrecheckZFSRunner{existing: existing},
		}),
		getVMMMaxCPUsFn: func() (int64, error) { return 64, nil },
		hostMemoryFn:    func() (uint64, error) { return 64 << 30, nil },
	}
}

func TestValidateCreateVCPULimit(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())
	tests := []struct {
		name     string
		sockets  int
		cores    int
		threads  int
		maxCPUs  int64
		readErr  error
		wantCode string
	}{
		{name: "below limit", sockets: 1, cores: 8, threads: 2, maxCPUs: 64},
		{name: "at limit", sockets: 2, cores: 8, threads: 4, maxCPUs: 64},
		{name: "custom host limit", sockets: 1, cores: 100, threads: 1, maxCPUs: 100},
		{name: "too many sockets", sockets: 65, cores: 1, threads: 1, maxCPUs: 64, wantCode: "vm_vcpu_limit_exceeded"},
		{name: "too many cores", sockets: 1, cores: 65, threads: 1, maxCPUs: 64, wantCode: "vm_vcpu_limit_exceeded"},
		{name: "too many threads", sockets: 1, cores: 1, threads: 65, maxCPUs: 64, wantCode: "vm_vcpu_limit_exceeded"},
		{name: "combined topology exceeds limit", sockets: 4, cores: 4, threads: 8, maxCPUs: 64, wantCode: "vm_vcpu_limit_exceeded"},
		{name: "overflowing topology", sockets: math.MaxInt, cores: 2, threads: 2, maxCPUs: 64, wantCode: "vm_vcpu_limit_exceeded"},
		{name: "sysctl read fails", sockets: 1, cores: 1, threads: 1, readErr: errors.New("sysctl failed"), wantCode: "vm_cpu_limit_unavailable"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testutil.NewSQLiteTestDB(t, &vmModels.VM{}, &vmModels.VMStorageDataset{})
			svc := newVMCreatePrecheckTestService(db, nil, nil)
			svc.getVMMMaxCPUsFn = func() (int64, error) { return tt.maxCPUs, tt.readErr }
			req := testCreateRequest(518, 0)
			disabled := false
			req.VNCEnabled = &disabled
			req.CPUSockets, req.CPUCores, req.CPUThreads = tt.sockets, tt.cores, tt.threads

			err := svc.validateCreate(req, context.Background())
			if tt.wantCode == "" {
				if err != nil {
					t.Fatalf("valid topology rejected: %v", err)
				}
			} else if err == nil || !strings.HasPrefix(err.Error(), tt.wantCode+":") {
				t.Fatalf("validation error = %v, want %s", err, tt.wantCode)
			}
			if tt.wantCode == "vm_vcpu_limit_exceeded" && !strings.Contains(err.Error(), fmt.Sprintf("max=%d", tt.maxCPUs)) {
				t.Fatalf("limit missing from validation error: %v", err)
			}
			if tt.readErr != nil && !errors.Is(err, tt.readErr) {
				t.Fatalf("sysctl error was not preserved: %v", err)
			}
		})
	}
}

func TestVMRAMLeavesHostReserve(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())
	db := testutil.NewSQLiteTestDB(t, &vmModels.VM{}, &vmModels.VMStorageDataset{}, &vmModels.VMTemplate{})
	svc := newVMCreatePrecheckTestService(db, nil, nil)
	svc.hostMemoryFn = func() (uint64, error) { return 4 << 30, nil }
	req := testCreateRequest(520, 0)
	disabled := false
	req.VNCEnabled = &disabled

	req.RAM = 3<<30 + 1
	if err := svc.validateCreate(req, context.Background()); err == nil || err.Error() != "memory_limit_exceeds_host_capacity" {
		t.Fatalf("create error = %v, want memory_limit_exceeds_host_capacity", err)
	}
	if err := svc.ModifyRAM(520, req.RAM); err == nil || err.Error() != "memory_limit_exceeds_host_capacity" {
		t.Fatalf("modify error = %v, want memory_limit_exceeds_host_capacity", err)
	}
	template := vmModels.VMTemplate{Name: "big", CPUSockets: 1, CPUCores: 1, CPUThreads: 1, RAM: req.RAM}
	if err := db.Create(&template).Error; err != nil {
		t.Fatalf("failed to seed template: %v", err)
	}
	err := svc.PreflightCreateVMsFromTemplate(context.Background(), template.ID, libvirtServiceInterfaces.CreateFromTemplateRequest{RID: 520})
	if err == nil || err.Error() != "memory_limit_exceeds_host_capacity" {
		t.Fatalf("template preflight error = %v, want memory_limit_exceeds_host_capacity", err)
	}

	req.RAM = 3 << 30
	if err := svc.validateCreate(req, context.Background()); err != nil {
		t.Fatalf("create within the reserve rejected: %v", err)
	}
	if err := svc.ModifyRAM(520, req.RAM); err == nil || !strings.HasPrefix(err.Error(), "vm_not_found") {
		t.Fatalf("modify error = %v, want vm_not_found past the RAM check", err)
	}

	svc.hostMemoryFn = func() (uint64, error) { return 0, errors.New("sysctl failed") }
	if err := svc.validateCreate(req, context.Background()); err == nil || !strings.HasPrefix(err.Error(), "failed_to_read_host_memory") {
		t.Fatalf("create error = %v, want failed_to_read_host_memory", err)
	}
}

func TestCreateVMRejectsVCPULimitBeforeProvisioning(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())
	db := testutil.NewSQLiteTestDB(t, &vmModels.VM{}, &vmModels.VMStorageDataset{})
	svc := newVMCreatePrecheckTestService(db, nil, nil)
	checker := &guestIdentityCheckerStub{}
	svc.SetGuestIdentityAvailabilityChecker(checker)
	req := testCreateRequest(519, 0)
	req.CPUCores = 65

	err := svc.CreateVM(req, context.Background())
	if err == nil || !strings.HasPrefix(err.Error(), "vm_vcpu_limit_exceeded:") {
		t.Fatalf("create error = %v, want vm_vcpu_limit_exceeded", err)
	}
	if len(checker.batches) != 0 {
		t.Fatalf("guest ID check ran before CPU limit validation: %v", checker.batches)
	}
	var count int64
	if err := db.Model(&vmModels.VM{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("VM rows after rejected create = %d, want 0", count)
	}
}

func TestValidateCreateRejectsIncompatibleSwitch(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())
	db := testutil.NewSQLiteTestDB(t,
		&vmModels.VM{}, &vmModels.VMStorageDataset{},
		&networkModels.StandardSwitch{}, &networkModels.ManualSwitch{},
	)
	svc := newVMCreatePrecheckTestService(db, nil, nil)
	sw := networkModels.StandardSwitch{
		Name: "filtered-without-default", BridgeName: "bridge-create-test", VLANFiltering: true,
	}
	if err := db.Create(&sw).Error; err != nil {
		t.Fatal(err)
	}
	request := testCreateRequest(731, 5900)
	vncEnabled := false
	request.VNCEnabled = &vncEnabled
	request.SwitchName = sw.Name
	request.SwitchEmulationType = "virtio"
	if err := svc.validateCreate(request, context.Background()); err == nil || !strings.Contains(err.Error(), "default_access_vlan") {
		t.Fatalf("preflight must reject filtered VM attachment without a default VLAN, got %v", err)
	}
	vid := 10
	if err := db.Model(&sw).Update("default_access_vlan", vid).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.validateCreate(request, context.Background()); err != nil {
		t.Fatalf("compatible switch rejected during preflight: %v", err)
	}
}

type vmCreateSwitchDriftCoordinator struct {
	clusterServiceInterfaces.GuestIdentityCoordinator
	drift    func() error
	released bool
}

func (c *vmCreateSwitchDriftCoordinator) ReserveGuestIdentities(
	context.Context, string, []uint,
) (clusterServiceInterfaces.GuestIdentityReservation, error) {
	return clusterServiceInterfaces.GuestIdentityReservation{}, c.drift()
}

func (c *vmCreateSwitchDriftCoordinator) ReleaseGuestIdentities(
	context.Context, clusterServiceInterfaces.GuestIdentityReservation,
) error {
	c.released = true
	return nil
}

func TestCreateVMRevalidatesSwitchBeforePersistingAttachments(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())
	db := testutil.NewSQLiteTestDB(t,
		&vmModels.VM{}, &vmModels.VMStorageDataset{}, &vmModels.Network{},
		&networkModels.StandardSwitch{}, &networkModels.ManualSwitch{}, &networkModels.Object{},
	)
	svc := newVMCreatePrecheckTestService(db, nil, nil)
	vid := 10
	sw := networkModels.StandardSwitch{
		Name: "filtered-create-drift", BridgeName: "bridge-create-drift",
		VLANFiltering: true, DefaultAccessVLAN: &vid,
	}
	if err := db.Create(&sw).Error; err != nil {
		t.Fatal(err)
	}
	coordinator := &vmCreateSwitchDriftCoordinator{drift: func() error {
		return db.Model(&sw).Update("default_access_vlan", nil).Error
	}}
	svc.guestIdentityCoordinator = coordinator
	request := testCreateRequest(732, 5900)
	vncEnabled := false
	request.VNCEnabled = &vncEnabled
	request.SwitchName = sw.Name
	request.SwitchEmulationType = "virtio"
	if err := svc.CreateVM(request, context.Background()); err == nil || !strings.Contains(err.Error(), "default_access_vlan") {
		t.Fatalf("create must reject incompatible switch drift after preflight, got %v", err)
	}
	if !coordinator.released {
		t.Error("guest identity reservation was not released")
	}
	for _, model := range []any{&vmModels.VM{}, &vmModels.Network{}, &networkModels.Object{}} {
		var count int64
		if err := db.Model(model).Count(&count).Error; err != nil || count != 0 {
			t.Errorf("failed preflight must not persist %T: count=%d err=%v", model, count, err)
		}
	}
}

func TestValidateCreate_FailsWhenISONotResolvable(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())

	db := testutil.NewSQLiteTestDB(
		t,
		&vmModels.VM{},
		&vmModels.VMStorageDataset{},
		&utilitiesModels.Downloads{},
		&utilitiesModels.DownloadedFile{},
	)
	svc := newVMCreatePrecheckTestService(db, nil, nil)

	download := utilitiesModels.Downloads{
		UUID:     "iso-missing",
		Path:     "/unused/missing.iso",
		Name:     "missing.iso",
		Type:     utilitiesModels.DownloadTypePath,
		URL:      "https://example.invalid/missing.iso",
		Progress: 100,
		Size:     1024,
		UType:    utilitiesModels.DownloadUTypeOther,
		Status:   utilitiesModels.DownloadStatusDone,
	}
	if err := db.Create(&download).Error; err != nil {
		t.Fatalf("failed to seed download row: %v", err)
	}

	req := testCreateRequest(510, 59010)
	req.ISO = download.UUID

	err := svc.validateCreate(req, context.Background())
	if err == nil || !strings.Contains(err.Error(), "image_not_resolvable") {
		t.Fatalf("expected image_not_resolvable error, got %v", err)
	}
}

func TestValidateCreate_FailsWhenStaleRootDatasetExists(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &vmModels.VM{}, &vmModels.VMStorageDataset{})
	svc := newVMCreatePrecheckTestService(
		db,
		[]string{"tank"},
		[]string{"tank/sylve/virtual-machines/511"},
	)

	req := testCreateRequest(511, 59011)
	err := svc.validateCreate(req, context.Background())
	if err == nil || !strings.Contains(err.Error(), "vm_create_stale_artifacts_detected") {
		t.Fatalf("expected stale artifact error, got %v", err)
	}
}

func TestValidateCreate_FailsWhenStaleStorageDatasetRowsExist(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &vmModels.VM{}, &vmModels.VMStorageDataset{})
	svc := newVMCreatePrecheckTestService(db, nil, nil)

	stale := vmModels.VMStorageDataset{
		Pool: "tank",
		Name: "tank/sylve/virtual-machines/512/raw-1",
		GUID: "guid-512",
	}
	if err := db.Create(&stale).Error; err != nil {
		t.Fatalf("failed to seed stale storage dataset row: %v", err)
	}

	req := testCreateRequest(512, 59012)
	err := svc.validateCreate(req, context.Background())
	if err == nil || !strings.Contains(err.Error(), "vm_create_stale_artifacts_detected") {
		t.Fatalf("expected stale artifact error, got %v", err)
	}
}

func TestValidateCreate_FailsWhenStaleZFSDatasetsExistWithoutDBRows(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &vmModels.VM{}, &vmModels.VMStorageDataset{})
	svc := newVMCreatePrecheckTestService(
		db,
		[]string{"tank"},
		[]string{"tank/sylve/virtual-machines/513.raw-1"},
	)

	req := testCreateRequest(513, 59013)
	err := svc.validateCreate(req, context.Background())
	if err == nil || !strings.Contains(err.Error(), "vm_create_stale_artifacts_detected") {
		t.Fatalf("expected stale artifact error, got %v", err)
	}
}

func TestCreateVMStopsBeforeProvisioningWhenGuestIDCheckFails(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &vmModels.VM{}, &vmModels.VMStorageDataset{})
	svc := newVMCreatePrecheckTestService(db, nil, nil)
	checker := &guestIdentityCheckerStub{err: fmt.Errorf("guest_id_already_in_use")}
	svc.SetGuestIdentityAvailabilityChecker(checker)

	req := testCreateRequest(516, 0)
	vncEnabled := false
	req.VNCEnabled = &vncEnabled
	req.VNCBind = "127.0.0.1"
	req.VNCPassword = ""
	req.VNCResolution = ""

	err := svc.CreateVM(req, context.Background())
	if err == nil || !strings.Contains(err.Error(), "guest_id_already_in_use") {
		t.Fatalf("guest identity rejection error = %v", err)
	}
	if len(checker.batches) != 1 || !slices.Equal(checker.batches[0], []uint{516}) {
		t.Fatalf("identity batches = %v, want one [516] batch", checker.batches)
	}
	var count int64
	if err := db.Model(&vmModels.VM{}).Count(&count).Error; err != nil {
		t.Fatalf("count VMs: %v", err)
	}
	if count != 0 {
		t.Fatalf("VM rows after rejected create = %d, want 0", count)
	}
}

func newStandaloneGuestIdentityCoordinator(t *testing.T, db *gorm.DB, nodeID string) *clusterService.Service {
	t.Helper()
	identity := clusterService.NewClusterService(db, nil, nil).(*clusterService.Service)
	identity.NodeID = nodeID
	if err := identity.ReopenMutations(); err != nil {
		t.Fatal(err)
	}
	return identity
}

func TestCreateVMFailureReleasesStandaloneGuestIdentityAfterRollback(t *testing.T) {
	db := testutil.NewSQLiteTestDB(
		t,
		&clusterModels.Cluster{},
		&vmModels.VM{},
		&vmModels.VMStorageDataset{},
		&jailModels.Jail{},
		&networkModels.StandardSwitch{},
		&networkModels.ManualSwitch{},
	)
	if err := containerModels.Migrate(db); err != nil {
		t.Fatal(err)
	}
	svc := newVMCreatePrecheckTestService(db, nil, nil)
	identity := newStandaloneGuestIdentityCoordinator(t, db, "standalone-node")
	svc.SetGuestIdentityCoordinator(identity)

	req := testCreateRequest(517, 0)
	vncEnabled := false
	req.VNCEnabled = &vncEnabled
	req.VNCBind = "127.0.0.1"
	req.VNCPassword = ""
	req.VNCResolution = ""
	req.SwitchName = "missing-switch"
	req.SwitchEmulationType = "virtio-net"

	err := svc.CreateVM(req, context.Background())
	if err == nil || !strings.Contains(err.Error(), "switch_not_found") {
		t.Fatalf("post-reservation create error = %v", err)
	}
	reused, err := identity.ReserveGuestIdentities(
		context.Background(), clusterModels.ReplicationGuestTypeJail, []uint{517},
	)
	if err != nil {
		t.Fatalf("reuse ID after VM rollback: %v", err)
	}
	if err := identity.ReleaseGuestIdentities(context.Background(), reused); err != nil {
		t.Fatalf("release reuse probe: %v", err)
	}
}

func TestCleanupFailedVMCreate_RemovesAutoMACAndStaleDatasetRows(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())

	db := testutil.NewSQLiteTestDB(
		t,
		&vmModels.VM{},
		&vmModels.Network{},
		&vmModels.Storage{},
		&vmModels.VMStats{},
		&vmModels.VMCPUPinning{},
		&vmModels.VMStorageDataset{},
		&jailModels.Network{},
		&networkModels.Object{},
		&networkModels.ObjectEntry{},
		&networkModels.ObjectResolution{},
		&networkModels.StandardSwitch{},
		&networkModels.ManualSwitch{},
		&networkModels.DHCPRange{},
		&networkModels.DHCPStaticLease{},
	)
	svc := &Service{DB: db}

	const rid uint = 900

	autoMAC := networkModels.Object{Name: "auto-mac-900", Type: "Mac"}
	if err := db.Create(&autoMAC).Error; err != nil {
		t.Fatalf("failed to seed auto MAC object: %v", err)
	}
	if err := db.Create(&networkModels.ObjectEntry{ObjectID: autoMAC.ID, Value: "02:00:00:00:09:00"}).Error; err != nil {
		t.Fatalf("failed to seed auto MAC entry: %v", err)
	}
	if err := db.Create(&networkModels.ObjectResolution{ObjectID: autoMAC.ID, ResolvedIP: "192.0.2.90"}).Error; err != nil {
		t.Fatalf("failed to seed auto MAC resolution: %v", err)
	}

	userMAC := networkModels.Object{Name: "user-mac-900", Type: "Mac"}
	if err := db.Create(&userMAC).Error; err != nil {
		t.Fatalf("failed to seed user MAC object: %v", err)
	}
	if err := db.Create(&networkModels.ObjectEntry{ObjectID: userMAC.ID, Value: "02:00:00:00:09:01"}).Error; err != nil {
		t.Fatalf("failed to seed user MAC entry: %v", err)
	}

	staleDataset := vmModels.VMStorageDataset{
		Pool: "tank",
		Name: "tank/sylve/virtual-machines/900/raw-1",
		GUID: "guid-stale-900",
	}
	if err := db.Create(&staleDataset).Error; err != nil {
		t.Fatalf("failed to seed stale vm_storage_datasets row: %v", err)
	}

	svc.cleanupFailedVMCreate(rid, []uint{autoMAC.ID})

	var autoObjectCount int64
	if err := db.Model(&networkModels.Object{}).Where("id = ?", autoMAC.ID).Count(&autoObjectCount).Error; err != nil {
		t.Fatalf("failed to count auto MAC object rows: %v", err)
	}
	if autoObjectCount != 0 {
		t.Fatalf("expected auto-created MAC object to be deleted, found %d rows", autoObjectCount)
	}

	var autoEntryCount int64
	if err := db.Model(&networkModels.ObjectEntry{}).Where("object_id = ?", autoMAC.ID).Count(&autoEntryCount).Error; err != nil {
		t.Fatalf("failed to count auto MAC entry rows: %v", err)
	}
	if autoEntryCount != 0 {
		t.Fatalf("expected auto-created MAC entries to be deleted, found %d rows", autoEntryCount)
	}

	var autoResolutionCount int64
	if err := db.Model(&networkModels.ObjectResolution{}).Where("object_id = ?", autoMAC.ID).Count(&autoResolutionCount).Error; err != nil {
		t.Fatalf("failed to count auto MAC resolution rows: %v", err)
	}
	if autoResolutionCount != 0 {
		t.Fatalf("expected auto-created MAC resolutions to be deleted, found %d rows", autoResolutionCount)
	}

	var userObjectCount int64
	if err := db.Model(&networkModels.Object{}).Where("id = ?", userMAC.ID).Count(&userObjectCount).Error; err != nil {
		t.Fatalf("failed to count user MAC object rows: %v", err)
	}
	if userObjectCount != 1 {
		t.Fatalf("expected user-selected MAC object to remain, found %d rows", userObjectCount)
	}

	var staleDatasetCount int64
	if err := db.Model(&vmModels.VMStorageDataset{}).Where("id = ?", staleDataset.ID).Count(&staleDatasetCount).Error; err != nil {
		t.Fatalf("failed to count stale vm_storage_datasets rows: %v", err)
	}
	if staleDatasetCount != 0 {
		t.Fatalf("expected stale vm_storage_datasets row to be deleted, found %d rows", staleDatasetCount)
	}
}

func TestValidateCreate_AllowsDisabledVNCWithZeroPort(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &vmModels.VM{}, &vmModels.VMStorageDataset{})
	svc := newVMCreatePrecheckTestService(db, nil, nil)

	req := testCreateRequest(514, 0)
	disabled := false
	req.VNCEnabled = &disabled
	req.VNCBind = "127.0.0.1"
	req.VNCResolution = ""
	req.VNCPassword = ""

	if err := svc.validateCreate(req, context.Background()); err != nil {
		t.Fatalf("expected disabled VNC create validation to pass, got %v", err)
	}
}

func TestValidateCreateLeavesAZeroVNCPortToCreate(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())
	db := testutil.NewSQLiteTestDB(t, &vmModels.VM{}, &vmModels.VMStorageDataset{})
	svc := newVMCreatePrecheckTestService(db, nil, nil)

	req := testCreateRequest(521, 0)
	req.VNCBind = "127.0.0.1"
	if err := svc.validateCreate(req, context.Background()); err != nil {
		t.Fatalf("VNC on with port 0: %v", err)
	}

	req.VNCPort = -1
	if err := svc.validateCreate(req, context.Background()); err == nil || err.Error() != "vnc_port_must_be_between_1_and_65535" {
		t.Fatalf("VNC on with port -1: %v", err)
	}
}

func TestClaimNewVMVNCPort(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &vmModels.VM{})
	svc := &Service{DB: db}
	for _, vm := range []vmModels.VM{
		{RID: 1, Name: "running", VNCEnabled: true, VNCPort: 5900},
		{RID: 2, Name: "stopped", VNCEnabled: true, VNCPort: 5901},
	} {
		if err := db.Create(&vm).Error; err != nil {
			t.Fatalf("seed VM %s: %v", vm.Name, err)
		}
	}

	port, err := svc.claimNewVMVNCPort(0)
	if err != nil || port <= 5901 || port > 65535 {
		t.Fatalf("auto port = %d, %v; want a free port above 5901", port, err)
	}

	if _, err := svc.claimNewVMVNCPort(5901); err == nil || err.Error() != "vnc_port_already_in_use_by_another_vm" {
		t.Fatalf("taken port error = %v, want vnc_port_already_in_use_by_another_vm", err)
	}

	if port, err := svc.claimNewVMVNCPort(6100); err != nil || port != 6100 {
		t.Fatalf("free requested port = %d, %v; want 6100", port, err)
	}
}

func TestValidateCreate_FailsWhenVNCBindInvalid(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &vmModels.VM{}, &vmModels.VMStorageDataset{})
	svc := newVMCreatePrecheckTestService(db, nil, nil)

	req := testCreateRequest(515, 59015)
	req.VNCBind = "invalid-bind-value"

	err := svc.validateCreate(req, context.Background())
	if err == nil || !strings.Contains(err.Error(), "invalid_vnc_bind_ip") {
		t.Fatalf("expected invalid_vnc_bind_ip error, got %v", err)
	}
}

func TestValidateCreateChecksTheVNCBindOnlyWithVNCOn(t *testing.T) {
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())
	db := testutil.NewSQLiteTestDB(t, &vmModels.VM{}, &vmModels.VMStorageDataset{})
	svc := newVMCreatePrecheckTestService(db, nil, nil)

	req := testCreateRequest(519, 0)
	off := false
	req.VNCEnabled = &off
	req.VNCBind = "not-an-address"
	if err := svc.validateCreate(req, context.Background()); err != nil {
		t.Fatalf("VNC off with a bad bind address: %v", err)
	}

	on := true
	req.VNCEnabled = &on
	req.VNCPort = 65000
	if err := svc.validateCreate(req, context.Background()); err == nil || err.Error() != "invalid_vnc_bind_ip" {
		t.Fatalf("VNC on with a bad bind address: %v", err)
	}
}
