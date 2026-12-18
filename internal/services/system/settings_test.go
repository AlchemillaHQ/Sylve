// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package system

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alchemillahq/gzfs"
	"github.com/alchemillahq/sylve/internal/db/models"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	nfsModels "github.com/alchemillahq/sylve/internal/db/models/nfs"
	utilitiesModels "github.com/alchemillahq/sylve/internal/db/models/utilities"
	"github.com/alchemillahq/sylve/internal/downloadstorage"
	systemServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/system"
	"github.com/alchemillahq/sylve/internal/services/directoryservices"
	"github.com/alchemillahq/sylve/internal/services/nfs"
	"github.com/alchemillahq/sylve/internal/testutil"
	"gorm.io/gorm"
)

func hasService(services []models.AvailableService, wanted models.AvailableService) bool {
	for _, service := range services {
		if service == wanted {
			return true
		}
	}

	return false
}

func TestEnsureMdnsEnabledIsIdempotent(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
	if err := db.Create(&models.BasicSettings{
		Services: []models.AvailableService{models.SambaServer},
	}).Error; err != nil {
		t.Fatalf("failed to create basic settings: %v", err)
	}

	service := &Service{DB: db}
	if err := service.WithServiceSettingsLock(func() error {
		return db.Transaction(func(tx *gorm.DB) error {
			if err := service.EnsureMdnsEnabled(tx); err != nil {
				return err
			}
			return service.EnsureMdnsEnabled(tx)
		})
	}); err != nil {
		t.Fatalf("failed to ensure mDNS is enabled: %v", err)
	}

	var current models.BasicSettings
	if err := db.First(&current).Error; err != nil {
		t.Fatalf("failed to load basic settings: %v", err)
	}

	mdnsCount := 0
	for _, enabledService := range current.Services {
		if enabledService == models.Mdns {
			mdnsCount++
		}
	}
	if mdnsCount != 1 {
		t.Fatalf("expected one mDNS service entry, got %d", mdnsCount)
	}
}

func TestSetServiceEnabledMdnsRebuildsAfterPersistingState(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
	settings := models.BasicSettings{Services: []models.AvailableService{models.SambaServer}}
	if err := db.Create(&settings).Error; err != nil {
		t.Fatalf("failed to create basic settings: %v", err)
	}

	var rebuildStates []bool
	service := &Service{
		DB: db,
		MdnsRebuild: func() error {
			var current models.BasicSettings
			if err := db.First(&current).Error; err != nil {
				return err
			}
			rebuildStates = append(rebuildStates, hasService(current.Services, models.Mdns))
			return nil
		},
	}

	if changed, err := service.SetServiceEnabled(t.Context(), models.Mdns, true, nil); err != nil || !changed {
		t.Fatalf("enabling mdns failed: %v", err)
	}
	if changed, err := service.SetServiceEnabled(t.Context(), models.Mdns, false, nil); err != nil || !changed {
		t.Fatalf("disabling mdns failed: %v", err)
	}

	if len(rebuildStates) != 2 || !rebuildStates[0] || rebuildStates[1] {
		t.Fatalf("expected rebuilds after enable and disable persistence, got %v", rebuildStates)
	}
}

func TestSetServiceEnabledMdnsRestoresStateAfterRebuildFailure(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
	settings := models.BasicSettings{Services: []models.AvailableService{models.SambaServer}}
	if err := db.Create(&settings).Error; err != nil {
		t.Fatalf("failed to create basic settings: %v", err)
	}

	calls := 0
	var rebuildStates []bool
	service := &Service{
		DB: db,
		MdnsRebuild: func() error {
			var current models.BasicSettings
			if err := db.First(&current).Error; err != nil {
				return err
			}
			rebuildStates = append(rebuildStates, hasService(current.Services, models.Mdns))
			calls++
			if calls == 1 {
				return errors.New("responder unavailable")
			}
			return nil
		},
	}

	if _, err := service.SetServiceEnabled(t.Context(), models.Mdns, true, nil); err == nil {
		t.Fatal("expected mdns rebuild failure")
	}

	var current models.BasicSettings
	if err := db.First(&current).Error; err != nil {
		t.Fatalf("failed to load basic settings: %v", err)
	}
	if hasService(current.Services, models.Mdns) {
		t.Fatalf("mdns remained enabled after failed rebuild: %v", current.Services)
	}
	if len(rebuildStates) != 2 || !rebuildStates[0] || rebuildStates[1] {
		t.Fatalf("expected failed enable then restored disabled state, got %v", rebuildStates)
	}
}

func TestSetServiceEnabledNoOpDoesNotApplyRuntimeState(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
	settings := models.BasicSettings{Services: []models.AvailableService{models.DHCPServer}}
	if err := db.Create(&settings).Error; err != nil {
		t.Fatalf("failed to create basic settings: %v", err)
	}

	runtimeCalls := 0
	service := &Service{
		DB: db,
		dhcpServiceStateApply: func(bool) error {
			runtimeCalls++
			return nil
		},
	}

	changed, err := service.SetServiceEnabled(t.Context(), models.DHCPServer, true, nil)
	if err != nil {
		t.Fatalf("setting current state failed: %v", err)
	}
	if changed || runtimeCalls != 0 {
		t.Fatalf("changed=%v runtime calls=%d; want unchanged with no runtime call", changed, runtimeCalls)
	}
}

func TestNFSDisableLeavesManualRuntimeAlone(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{}, &nfsModels.NFSRuntime{})
	if err := db.Create(&models.BasicSettings{Services: []models.AvailableService{models.Jails, models.NFS}}).Error; err != nil {
		t.Fatal(err)
	}
	service := &Service{DB: db, NFS: nfs.NewService(db)}
	apply := func(context.Context, models.AvailableService, bool) error {
		t.Fatal("NFS must use its own serialized runtime applier")
		return nil
	}
	for _, wantChanged := range []bool{true, false} {
		if changed, err := service.SetServiceEnabled(t.Context(), models.NFS, false, apply); err != nil || changed != wantChanged {
			t.Fatalf("toggle changed=%t error=%v", changed, err)
		}
		var settings models.BasicSettings
		if err := db.First(&settings).Error; err != nil {
			t.Fatal(err)
		}
		if hasService(settings.Services, models.NFS) || !hasService(settings.Services, models.Jails) {
			t.Fatalf("incorrect service state: %v", settings.Services)
		}
	}
}

type delayedNFSRuntime struct {
	*nfs.Service
	reconcile func(context.Context) error
}

func (s delayedNFSRuntime) Reconcile(ctx context.Context) error { return s.reconcile(ctx) }

func TestNativeNFSApplyDoesNotHoldSharedSettingsLockOrRollBackOtherServices(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
			if err := db.Create(&models.BasicSettings{}).Error; err != nil {
				t.Fatal(err)
			}
			entered, release := make(chan struct{}), make(chan struct{})
			service := &Service{DB: db, NFS: delayedNFSRuntime{Service: nfs.NewService(db), reconcile: func(context.Context) error {
				close(entered)
				<-release
				if fail {
					return nfs.ErrApplyFailed
				}
				return nil
			}}}
			nfsDone := make(chan error, 1)
			go func() { _, err := service.SetServiceEnabled(t.Context(), models.NFS, true, nil); nfsDone <- err }()
			<-entered
			otherDone := make(chan error, 1)
			go func() { _, err := service.SetServiceEnabled(t.Context(), models.Jails, true, nil); otherDone <- err }()
			select {
			case err := <-otherDone:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(2 * time.Second):
				t.Error("native NFS apply blocked unrelated service settings")
			}
			close(release)
			if err := <-nfsDone; (err != nil) != fail {
				t.Fatalf("NFS reconcile error=%v, want failure=%t", err, fail)
			}
			var settings models.BasicSettings
			if err := db.First(&settings).Error; err != nil {
				t.Fatal(err)
			}
			if !hasService(settings.Services, models.NFS) || !hasService(settings.Services, models.Jails) {
				t.Fatalf("NFS reconciliation overwrote another service's intent: %v", settings.Services)
			}
		})
	}
}

func TestSetServiceEnabledPreservesOrderAndAppliesDesiredState(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
	settings := models.BasicSettings{Services: []models.AvailableService{models.Jails, models.SambaServer}}
	if err := db.Create(&settings).Error; err != nil {
		t.Fatalf("failed to create basic settings: %v", err)
	}

	var runtimeStates []bool
	service := &Service{DB: db}
	apply := func(_ context.Context, gotService models.AvailableService, enabled bool) error {
		if gotService != models.Firewall {
			t.Fatalf("runtime service = %q; want firewall", gotService)
		}
		runtimeStates = append(runtimeStates, enabled)
		return nil
	}

	if changed, err := service.SetServiceEnabled(t.Context(), models.Firewall, true, apply); err != nil || !changed {
		t.Fatalf("enabling firewall changed=%v err=%v", changed, err)
	}
	if changed, err := service.SetServiceEnabled(t.Context(), models.Firewall, false, apply); err != nil || !changed {
		t.Fatalf("disabling firewall changed=%v err=%v", changed, err)
	}

	var current models.BasicSettings
	if err := db.First(&current).Error; err != nil {
		t.Fatalf("failed to load basic settings: %v", err)
	}
	if len(current.Services) != 2 || current.Services[0] != models.Jails || current.Services[1] != models.SambaServer {
		t.Fatalf("service ordering changed: %v", current.Services)
	}
	if len(runtimeStates) != 2 || !runtimeStates[0] || runtimeStates[1] {
		t.Fatalf("runtime states = %v; want [true false]", runtimeStates)
	}
}

func TestSetServiceEnabledAppliesISCSIRuntimeState(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
	if err := db.Create(&models.BasicSettings{}).Error; err != nil {
		t.Fatalf("failed to create basic settings: %v", err)
	}

	called := false
	service := &Service{DB: db}
	changed, err := service.SetServiceEnabled(t.Context(), models.ISCSI, true,
		func(_ context.Context, gotService models.AvailableService, enabled bool) error {
			called = true
			if gotService != models.ISCSI || !enabled {
				t.Fatalf("runtime state = %q/%t, want iscsi/true", gotService, enabled)
			}
			return nil
		})
	if err != nil || !changed || !called {
		t.Fatalf("changed=%t called=%t err=%v", changed, called, err)
	}
}

func TestSetServiceEnabledRestoresExternalRuntimeStateAfterFailure(t *testing.T) {
	for _, targetService := range []models.AvailableService{models.Firewall, models.WireGuard} {
		t.Run(string(targetService), func(t *testing.T) {
			db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
			settings := models.BasicSettings{Services: []models.AvailableService{targetService}}
			if err := db.Create(&settings).Error; err != nil {
				t.Fatalf("failed to create basic settings: %v", err)
			}

			var runtimeStates []bool
			apply := func(_ context.Context, service models.AvailableService, enabled bool) error {
				if service != targetService {
					t.Fatalf("runtime service = %q; want %q", service, targetService)
				}
				runtimeStates = append(runtimeStates, enabled)
				if !enabled {
					return errors.New("runtime disable failed")
				}
				return nil
			}

			service := &Service{DB: db}
			_, stateErr := service.SetServiceEnabled(t.Context(), targetService, false, apply)
			if stateErr == nil {
				t.Fatal("expected runtime failure")
			}

			var current models.BasicSettings
			if err := db.First(&current).Error; err != nil {
				t.Fatalf("failed to load basic settings: %v", err)
			}
			if !hasService(current.Services, targetService) {
				t.Fatalf("%s was not restored after runtime failure: %v", targetService, current.Services)
			}
			if len(runtimeStates) != 2 || runtimeStates[0] || !runtimeStates[1] {
				t.Fatalf("runtime states = %v; want failed false then restored true", runtimeStates)
			}
			if code := SettingsErrorCode(stateErr); code != "service_runtime_update_failed" {
				t.Fatalf("settings error code = %q", code)
			}
		})
	}
}

func TestSetServiceEnabledFailedFirewallEnableDoesNotDisableIndependentPF(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
	if err := db.Create(&models.BasicSettings{}).Error; err != nil {
		t.Fatal(err)
	}
	var states []bool
	applyFailure := errors.New("PF candidate rejected; previous policy left running")
	service := &Service{DB: db}
	_, err := service.SetServiceEnabled(t.Context(), models.Firewall, true,
		func(_ context.Context, _ models.AvailableService, enabled bool) error {
			states = append(states, enabled)
			return applyFailure
		})
	if !errors.Is(err, applyFailure) || !reflect.DeepEqual(states, []bool{true}) {
		t.Fatalf("failed first enable must not invoke disable: states=%v err=%v", states, err)
	}
	var settings models.BasicSettings
	if err := db.First(&settings).Error; err != nil || hasService(settings.Services, models.Firewall) {
		t.Fatalf("firewall database flag not restored: %+v err=%v", settings, err)
	}
}

func TestSetServiceEnabledRestoresDHCPRuntimeStateAfterFailure(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
	if err := db.Create(&models.BasicSettings{
		Services: []models.AvailableService{models.DHCPServer},
	}).Error; err != nil {
		t.Fatalf("failed to create basic settings: %v", err)
	}

	var runtimeStates []bool
	service := &Service{
		DB: db,
		dhcpServiceStateApply: func(enabled bool) error {
			runtimeStates = append(runtimeStates, enabled)
			if !enabled {
				return errors.New("dnsmasq stop failed")
			}
			return nil
		},
	}
	if _, err := service.SetServiceEnabled(t.Context(), models.DHCPServer, false, nil); err == nil {
		t.Fatal("expected DHCP runtime failure")
	}

	var current models.BasicSettings
	if err := db.First(&current).Error; err != nil {
		t.Fatalf("failed to load basic settings: %v", err)
	}
	if !hasService(current.Services, models.DHCPServer) {
		t.Fatalf("DHCP was not restored after runtime failure: %v", current.Services)
	}
	if len(runtimeStates) != 2 || runtimeStates[0] || !runtimeStates[1] {
		t.Fatalf("runtime states = %v; want failed false then restored true", runtimeStates)
	}
}

func TestSetServiceEnabledSerializesConcurrentDesiredStateRequests(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
	if err := db.Create(&models.BasicSettings{}).Error; err != nil {
		t.Fatalf("failed to create basic settings: %v", err)
	}

	service := &Service{DB: db}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := service.SetServiceEnabled(context.Background(), models.Jails, true, nil)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent state request failed: %v", err)
		}
	}

	var current models.BasicSettings
	if err := db.First(&current).Error; err != nil {
		t.Fatalf("failed to load basic settings: %v", err)
	}
	if !hasService(current.Services, models.Jails) {
		t.Fatalf("jails was not enabled: %v", current.Services)
	}
}

func TestNormalizeUsablePoolsTrimsAndDeduplicates(t *testing.T) {
	got := normalizeUsablePools([]string{" tank ", "", "zroot", "tank", " zroot "})
	if len(got) != 2 || got[0] != "tank" || got[1] != "zroot" {
		t.Fatalf("normalized pools = %v; want [tank zroot]", got)
	}
}

type settingsPoolRunner struct {
	created   map[string]bool
	destroyed []string
	guids     map[string]string
}

func newSettingsPoolRunner() *settingsPoolRunner {
	return &settingsPoolRunner{created: map[string]bool{}}
}

func (r *settingsPoolRunner) writeJSON(stdout io.Writer, value any) error {
	if stdout == nil {
		return nil
	}
	return json.NewEncoder(stdout).Encode(value)
}

func (r *settingsPoolRunner) Run(
	_ context.Context,
	_ io.Reader,
	stdout io.Writer,
	_ io.Writer,
	name string,
	args ...string,
) error {
	if name == "zpool" && len(args) > 0 && args[0] == "list" {
		return r.writeJSON(stdout, map[string]any{
			"output_version": map[string]any{"command": "zpool list"},
			"pools": map[string]any{"tank": map[string]any{
				"name": "tank",
				"properties": map[string]any{
					"altroot": map[string]any{"value": "-"},
				},
			}},
		})
	}
	if name != "zfs" || len(args) == 0 {
		return fmt.Errorf("unexpected command: %s %v", name, args)
	}

	switch args[0] {
	case "list":
		// gzfs appends -j after the dataset name for JSON output.
		datasetName := args[len(args)-2]
		datasets := map[string]any{}
		if datasetName == "tank" || r.created[datasetName] {
			guid := datasetName + "-guid"
			if r.guids[datasetName] != "" {
				guid = r.guids[datasetName]
			}
			datasets[datasetName] = map[string]any{
				"name": datasetName,
				"type": string(gzfs.DatasetTypeFilesystem),
				"pool": "tank",
				"properties": map[string]any{
					"guid":       map[string]any{"value": guid},
					"mountpoint": map[string]any{"value": "/mnt/" + datasetName},
				},
			}
		}
		return r.writeJSON(stdout, map[string]any{
			"output_version": map[string]any{"command": "zfs list"},
			"datasets":       datasets,
		})
	case "create":
		datasetName := args[len(args)-1]
		r.created[datasetName] = true
		return nil
	case "destroy":
		if len(args) != 2 {
			return fmt.Errorf("bootstrap must not destroy recursively")
		}
		datasetName := args[len(args)-1]
		r.destroyed = append(r.destroyed, datasetName)
		delete(r.created, datasetName)
		return nil
	default:
		return fmt.Errorf("unexpected zfs command: %v", args)
	}
}

func TestBootstrapRollbackDoesNotDeleteReplacedDataset(t *testing.T) {
	runner := newSettingsPoolRunner()
	runner.created["tank/sylve/containers"] = true
	client := gzfs.NewClient(gzfs.Options{Runner: runner})
	dataset, err := client.ZFS.Get(t.Context(), "tank/sylve/containers", false)
	if err != nil {
		t.Fatal(err)
	}
	runner.guids = map[string]string{dataset.Name: "replacement-guid"}
	if err := cleanupCreatedDatasets(t.Context(), client, []*gzfs.Dataset{dataset}); err == nil || len(runner.destroyed) != 0 {
		t.Fatal("bootstrap rollback deleted a replacement dataset")
	}
}

func TestAddUsablePoolsCleansCreatedDatasetsWhenPersistenceFails(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{}, &utilitiesModels.Downloads{}, &utilitiesModels.Upload{})
	if err := db.Create(&models.BasicSettings{}).Error; err != nil {
		t.Fatalf("failed to seed basic settings: %v", err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register(
		"force_basic_settings_update_failure",
		func(tx *gorm.DB) {
			if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "basic_settings" {
				tx.AddError(errors.New("forced settings persistence failure"))
			}
		},
	); err != nil {
		t.Fatalf("failed to install update callback: %v", err)
	}

	runner := newSettingsPoolRunner()
	service := &Service{
		DB: db,
		GZFS: gzfs.NewClient(gzfs.Options{
			Runner: runner,
		}),
	}

	err := service.AddUsablePools(t.Context(), []string{"tank"})
	if err == nil {
		t.Fatal("expected settings persistence failure")
	}
	if code := SettingsErrorCode(err); code != "usable_pools_update_failed" {
		t.Fatalf("error code = %q; want usable_pools_update_failed", code)
	}

	wantDestroyed := []string{
		"tank/sylve/downloads",
		"tank/sylve/bootstraps",
		"tank/sylve/jails",
		"tank/sylve/virtual-machines",
		"tank/sylve",
	}
	if !reflect.DeepEqual(runner.destroyed, wantDestroyed) {
		t.Fatalf("destroyed datasets = %v; want %v", runner.destroyed, wantDestroyed)
	}

	var current models.BasicSettings
	if err := db.First(&current).Error; err != nil {
		t.Fatalf("failed to reload basic settings: %v", err)
	}
	if len(current.Pools) != 0 {
		t.Fatalf("persisted pools = %v; want none", current.Pools)
	}
}

func TestManagedPoolRemovalRejectsReceivingAndStagedUploads(t *testing.T) {
	database := testutil.NewSQLiteTestDB(t, &models.BasicSettings{}, &utilitiesModels.Downloads{}, &utilitiesModels.Upload{})
	if err := database.Create(&models.BasicSettings{Pools: []string{"tank"}}).Error; err != nil {
		t.Fatal(err)
	}
	resolver := downloadstorage.New(database, nil)
	service := &Service{DB: database, DownloadStorage: resolver}
	release := resolver.ReadLock("tank")
	err := service.AddUsablePools(t.Context(), nil)
	release()
	if !errors.Is(err, downloadstorage.ErrInUse) {
		t.Fatalf("receiving upload was orphaned: %v", err)
	}
	if err := database.Create(&utilitiesModels.Upload{ID: "upload", Scope: utilitiesModels.UploadScopeDownloader, DownloadStorage: utilitiesModels.DownloadStorage{StoragePool: "tank"}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.checkPoolUsage(t.Context(), "tank"); !errors.Is(err, downloadstorage.ErrInUse) {
		t.Fatalf("staged upload was orphaned: %v", err)
	}
}

func TestPoolBootstrapDoesNotRecreateReferencedDownloadStorage(t *testing.T) {
	for _, upload := range []bool{false, true} {
		t.Run(fmt.Sprintf("upload=%t", upload), func(t *testing.T) {
			database := testutil.NewSQLiteTestDB(t, &utilitiesModels.Downloads{}, &utilitiesModels.Upload{})
			binding := utilitiesModels.DownloadStorage{StoragePool: "tank", StorageRoot: "/mnt/tank/sylve/downloads", StoragePoolGUID: "pool", StorageDatasetGUID: "dataset"}
			var record any = &utilitiesModels.Downloads{DownloadStorage: binding, UUID: "download", URL: "source", Path: "/mnt/tank/sylve/downloads/path/file.iso"}
			if upload {
				record = &utilitiesModels.Upload{DownloadStorage: binding, ID: "upload", Scope: utilitiesModels.UploadScopeDownloader}
			}
			if err := database.Create(record).Error; err != nil {
				t.Fatal(err)
			}
			runner := newSettingsPoolRunner()
			service := &Service{DB: database, GZFS: gzfs.NewClient(gzfs.Options{Runner: runner})}
			if _, err := service.ensureSylveDatasetsOnPool(t.Context(), "tank"); !errors.Is(err, downloadstorage.ErrInUse) {
				t.Fatalf("referenced storage was recreated: %v", err)
			}
			if len(runner.created) != 0 {
				t.Fatalf("bootstrap mutated referenced namespace: %v", runner.created)
			}
		})
	}
}

func TestPoolBootstrapFencesReceivingUploads(t *testing.T) {
	database := testutil.NewSQLiteTestDB(t, &models.BasicSettings{}, &utilitiesModels.Downloads{}, &utilitiesModels.Upload{})
	if err := database.Create(&models.BasicSettings{Pools: []string{"tank"}}).Error; err != nil {
		t.Fatal(err)
	}
	resolver := downloadstorage.New(database, nil)
	service := &Service{DB: database, DownloadStorage: resolver}
	defer resolver.ReadLock("tank")()
	if errs := service.Initialize(t.Context(), systemServiceInterfaces.InitializeRequest{}); len(errs) != 1 || !errors.Is(errs[0], downloadstorage.ErrInUse) {
		t.Fatalf("initialization orphaned a receiving upload: %v", errs)
	}
	if _, err := service.ApplyBootstrapSettings(t.Context(), systemServiceInterfaces.BootstrapSettingsRequest{Pools: []string{"tank"}}); !errors.Is(err, downloadstorage.ErrInUse) {
		t.Fatalf("bootstrap raced a receiving upload: %v", err)
	}
}

func TestInitializeCannotDeregisterDownloadStorage(t *testing.T) {
	database := testutil.NewSQLiteTestDB(t, &models.BasicSettings{}, &utilitiesModels.Downloads{}, &utilitiesModels.Upload{})
	settings := models.BasicSettings{Pools: []string{"tank"}}
	if err := database.Create(&settings).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&utilitiesModels.Downloads{DownloadStorage: utilitiesModels.DownloadStorage{StoragePool: "tank"}, UUID: "download", URL: "source", Path: "payload"}).Error; err != nil {
		t.Fatal(err)
	}
	service := &Service{DB: database, DownloadStorage: downloadstorage.New(database, nil)}
	if errs := service.Initialize(t.Context(), systemServiceInterfaces.InitializeRequest{}); len(errs) != 1 || !errors.Is(errs[0], downloadstorage.ErrInUse) {
		t.Fatalf("initialization orphaned download storage: %v", errs)
	}
	if err := database.First(&settings).Error; err != nil || len(settings.Pools) != 1 || settings.Pools[0] != "tank" || settings.Initialized {
		t.Fatalf("blocked initialization changed settings: %+v %v", settings, err)
	}
}

type readyContainerRuntime struct{}

func (readyContainerRuntime) Reconcile(context.Context) error { return nil }

const missingPodman = "podman_not_installed: missing /usr/local/bin/podman (pkg install podman cni-dnsname)"

type missingPodmanRuntime struct{}

func (missingPodmanRuntime) Reconcile(context.Context) error { return errors.New(missingPodman) }

func TestContainersStayDisabledWithoutPodman(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
	if err := containerModels.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.BasicSettings{Services: []models.AvailableService{models.Firewall}}).Error; err != nil {
		t.Fatal(err)
	}
	service := &Service{DB: db, Containers: missingPodmanRuntime{}}
	_, err := service.SetServiceEnabled(t.Context(), models.Containers, true, nil)
	if ClassifySettingsError(err) != SettingsErrorConflict || SettingsErrorCode(err) != missingPodman {
		t.Fatal("the missing package must reach the caller", err)
	}
	var settings models.BasicSettings
	if err := db.First(&settings).Error; err != nil || serviceIsEnabled(settings.Services, models.Containers) {
		t.Fatal("containers were enabled without podman", settings.Services, err)
	}
}

func TestContainersToggleReappliesTheFirewall(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
	if err := containerModels.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.BasicSettings{Services: []models.AvailableService{models.Firewall}}).Error; err != nil {
		t.Fatal(err)
	}
	service := &Service{DB: db, Containers: readyContainerRuntime{}}
	var applied []bool
	apply := func(_ context.Context, changed models.AvailableService, enabled bool) error {
		if changed != models.Containers {
			t.Fatal("unexpected service", changed)
		}
		applied = append(applied, enabled)
		return nil
	}
	for _, enabled := range []bool{true, true, false} {
		if _, err := service.SetServiceEnabled(t.Context(), models.Containers, enabled, apply); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(applied, []bool{true, false}) {
		t.Fatal("the firewall's container rules must follow the service, once per change", applied)
	}
}

func TestGuardNeedsTheFirewall(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
	if err := db.Create(&models.BasicSettings{}).Error; err != nil {
		t.Fatal(err)
	}
	rebuilds := 0
	service := &Service{DB: db, GuardRebuild: func() error { rebuilds++; return nil }}

	_, err := service.SetServiceEnabled(t.Context(), models.Guard, true, nil)
	if ClassifySettingsError(err) != SettingsErrorConflict || SettingsErrorCode(err) != "guard_firewall_required" || rebuilds != 0 {
		t.Fatal("Guard must not turn on without the firewall", err, rebuilds)
	}

	firewallApplied := false
	apply := func(context.Context, models.AvailableService, bool) error { firewallApplied = true; return nil }
	if _, err := service.SetServiceEnabled(t.Context(), models.Firewall, true, apply); err != nil {
		t.Fatal(err)
	}
	if changed, err := service.SetServiceEnabled(t.Context(), models.Guard, true, nil); err != nil || !changed || rebuilds != 1 {
		t.Fatal("turning Guard on must rebuild it", changed, err, rebuilds)
	}

	firewallApplied = false
	_, err = service.SetServiceEnabled(t.Context(), models.Firewall, false, apply)
	if ClassifySettingsError(err) != SettingsErrorConflict || SettingsErrorCode(err) != "guard_firewall_required" || firewallApplied {
		t.Fatal("the firewall must stay on while Guard is on", err, firewallApplied)
	}

	if _, err := service.SetServiceEnabled(t.Context(), models.Guard, false, nil); err != nil {
		t.Fatal(err)
	}
	if changed, err := service.SetServiceEnabled(t.Context(), models.Firewall, false, apply); err != nil || !changed || !firewallApplied {
		t.Fatal("the firewall must turn off once Guard is off", changed, err, firewallApplied)
	}
}

func TestInitializationNeedsTheFirewallForGuard(t *testing.T) {
	_, errs := normalizeInitializeRequest(systemServiceInterfaces.InitializeRequest{
		Pools:    []string{"tank"},
		Services: []models.AvailableService{models.Guard},
	})
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "guard_firewall_required") {
		t.Fatalf("expected guard_firewall_required, got %v", errs)
	}
}

func TestSetServiceEnabledSambaAppliesRuntimeStateAndProtectsDirectoryMembership(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
	if err := db.Create(&models.BasicSettings{}).Error; err != nil {
		t.Fatal(err)
	}
	var applied []bool
	directoryJoined := false
	rebuilds := 0
	service := &Service{
		DB:          db,
		MdnsRebuild: func() error { rebuilds++; return nil },
		SambaServiceStateApply: func(_ context.Context, enabled bool) error {
			applied = append(applied, enabled)
			return nil
		},
		SambaServiceStopCheck: func() error {
			if directoryJoined {
				return errors.New("samba_required_by_active_directory")
			}
			return nil
		},
	}

	if changed, err := service.SetServiceEnabled(t.Context(), models.SambaServer, true, nil); err != nil || !changed {
		t.Fatalf("enabling Samba returned changed=%t err=%v", changed, err)
	}
	directoryJoined = true
	changed, err := service.SetServiceEnabled(t.Context(), models.SambaServer, false, nil)
	if changed || ClassifySettingsError(err) != SettingsErrorConflict || SettingsErrorCode(err) != "samba_required_by_active_directory" {
		t.Fatalf("disabling Samba while joined returned changed=%t err=%v; want a conflict", changed, err)
	}
	var current models.BasicSettings
	if err := db.First(&current).Error; err != nil || !hasService(current.Services, models.SambaServer) {
		t.Fatalf("a refused disable changed the saved services: %v %v", current.Services, err)
	}
	directoryJoined = false
	if changed, err := service.SetServiceEnabled(t.Context(), models.SambaServer, false, nil); err != nil || !changed {
		t.Fatalf("disabling Samba returned changed=%t err=%v", changed, err)
	}
	if len(applied) != 2 || !applied[0] || applied[1] {
		t.Fatalf("runtime applies = %v; want enable then disable", applied)
	}
	if rebuilds != 2 {
		t.Fatalf("mDNS was rebuilt %d times; want once per Samba change so its adverts follow the service", rebuilds)
	}

	service.SambaServiceStateApply = func(_ context.Context, enabled bool) error {
		if enabled {
			return fmt.Errorf("%w: roll back the interrupted directory services restore before starting Samba", directoryservices.ErrConflict)
		}
		return nil
	}
	changed, err = service.SetServiceEnabled(t.Context(), models.SambaServer, true, nil)
	if changed || ClassifySettingsError(err) != SettingsErrorConflict || SettingsErrorCode(err) != "directory_restore_pending" {
		t.Fatalf("enabling Samba during a directory restore returned changed=%t err=%v; want a conflict", changed, err)
	}
	if err := db.First(&current).Error; err != nil || hasService(current.Services, models.SambaServer) {
		t.Fatalf("a refused enable left Samba saved as enabled: %v %v", current.Services, err)
	}
}

func TestDisablingDHCPStopsDnsmasqThroughTheNetworkService(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{})
	if err := db.Create(&models.BasicSettings{Services: []models.AvailableService{models.DHCPServer}}).Error; err != nil {
		t.Fatal(err)
	}
	var applied []bool
	service := &Service{DB: db, DHCPServiceApply: func(enabled bool) error {
		applied = append(applied, enabled)
		return nil
	}}
	if _, err := service.SetServiceEnabled(t.Context(), models.DHCPServer, false, nil); err != nil {
		t.Fatal(err)
	}
	if len(applied) != 1 || applied[0] {
		t.Fatalf("applied = %v, want one stop", applied)
	}
	if err := (&Service{}).ToggleDHCPServer(false); err == nil {
		t.Fatal("toggling without the network service must fail")
	}
}
