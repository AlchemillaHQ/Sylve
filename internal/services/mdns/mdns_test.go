// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package mdns

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	mdnsModels "github.com/alchemillahq/sylve/internal/db/models/mdns"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	sambaModels "github.com/alchemillahq/sylve/internal/db/models/samba"
	mdnsInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/mdns"
	"github.com/alchemillahq/sylve/internal/testutil"
	dnssd "github.com/alchemillahq/sylve/pkg/network/mdns"
	"gorm.io/gorm"
)

type fakeServiceHandle struct {
	service dnssd.Service
}

func (h *fakeServiceHandle) UpdateText(map[string]string, dnssd.Responder) {}

func (h *fakeServiceHandle) Service() dnssd.Service {
	return h.service
}

type fakeResponder struct {
	started   chan struct{}
	stopped   chan struct{}
	closed    chan struct{}
	readyErr  error
	exit      chan struct{}
	startOnce sync.Once
	stopOnce  sync.Once
	closeOnce sync.Once

	mu      sync.Mutex
	running bool
	addErr  error
	added   []string
	removed []string
}

func newFakeResponder() *fakeResponder {
	return &fakeResponder{
		started: make(chan struct{}),
		stopped: make(chan struct{}),
		closed:  make(chan struct{}),
	}
}

func (r *fakeResponder) Add(service dnssd.Service) (dnssd.ServiceHandle, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running {
		if err := r.addErr; err != nil {
			r.addErr = nil
			return nil, err
		}
		r.added = append(r.added, service.Name)
	}
	return &fakeServiceHandle{service: service}, nil
}

func (r *fakeResponder) Remove(handle dnssd.ServiceHandle) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.removed = append(r.removed, handle.Service().Name)
}

func (r *fakeResponder) changes() ([]string, []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.added...), append([]string(nil), r.removed...)
}

func (r *fakeResponder) Respond(ctx context.Context) error {
	return r.respond(ctx, nil)
}

func (r *fakeResponder) RespondReady(ctx context.Context, ready chan<- error) error {
	return r.respond(ctx, ready)
}

func (r *fakeResponder) respond(ctx context.Context, ready chan<- error) error {
	if r.readyErr != nil {
		if ready != nil {
			ready <- r.readyErr
		}
		return r.readyErr
	}
	r.mu.Lock()
	r.running = true
	r.mu.Unlock()
	r.startOnce.Do(func() { close(r.started) })
	if ready != nil {
		ready <- nil
	}
	select {
	case <-ctx.Done():
	case <-r.exit:
		return errors.New("responder exited")
	}
	r.stopOnce.Do(func() { close(r.stopped) })
	return ctx.Err()
}

func (r *fakeResponder) Debug(context.Context, dnssd.ReadFunc) {}

func (r *fakeResponder) Close() {
	r.closeOnce.Do(func() { close(r.closed) })
}

func waitForSignal(t *testing.T, signal <-chan struct{}, name string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s", name)
	}
}

type mdnsMutationFixture struct {
	db       *gorm.DB
	service  *Service
	settings mdnsModels.MdnsSettings
	records  []mdnsModels.MdnsRecord
	initial  *fakeResponder
}

func newMDNSMutationFixture(t *testing.T, responders ...*fakeResponder) *mdnsMutationFixture {
	t.Helper()
	previousInterfaceByName := mdnsInterfaceByName
	mdnsInterfaceByName = func(name string) (*net.Interface, error) {
		return &net.Interface{Name: name, Index: 1}, nil
	}
	t.Cleanup(func() { mdnsInterfaceByName = previousInterfaceByName })

	db := testutil.NewSQLiteTestDB(
		t,
		&models.BasicSettings{},
		&mdnsModels.MdnsSettings{},
		&mdnsModels.MdnsRecord{},
		&networkModels.StandardSwitch{},
		&sambaModels.SambaSettings{},
		&sambaModels.SambaShare{},
	)
	if err := db.Create(&models.BasicSettings{
		Services: []models.AvailableService{models.Mdns},
	}).Error; err != nil {
		t.Fatalf("seed basic settings: %v", err)
	}
	settings := mdnsModels.MdnsSettings{Interfaces: "em0", Hostname: "old-host"}
	if err := db.Create(&settings).Error; err != nil {
		t.Fatalf("seed mDNS settings: %v", err)
	}
	records := []mdnsModels.MdnsRecord{
		{Name: "printer", Type: "_ipp._tcp", Port: 631, Txt: map[string]*string{"note": txtValue("old")}},
		{Name: "scanner", Type: "_scanner._tcp", Port: 8080},
	}
	if err := db.Create(&records).Error; err != nil {
		t.Fatalf("seed mDNS records: %v", err)
	}

	nextResponder := 0
	service := &Service{
		DB: db,
		responderFactory: func() (dnssd.Responder, error) {
			if nextResponder >= len(responders) {
				return nil, errors.New("unexpected responder factory call")
			}
			responder := responders[nextResponder]
			nextResponder++
			return responder, nil
		},
	}
	if err := service.Rebuild(); err != nil {
		t.Fatalf("initial mDNS rebuild: %v", err)
	}
	waitForSignal(t, responders[0].started, "initial responder startup")

	t.Cleanup(func() {
		service.mu.Lock()
		_, _ = service.unpublishLocked()
		service.mu.Unlock()
	})

	return &mdnsMutationFixture{
		db:       db,
		service:  service,
		settings: settings,
		records:  records,
		initial:  responders[0],
	}
}

func assertResponderRollback(
	t *testing.T,
	fixture *mdnsMutationFixture,
	attempted, restored *fakeResponder,
) {
	t.Helper()

	waitForSignal(t, restored.started, "restored responder startup")
	if attempted.readyErr == nil {
		waitForSignal(t, attempted.stopped, "attempted responder shutdown")
	}
	waitForSignal(t, attempted.closed, "attempted responder close")
	waitForSignal(t, fixture.initial.stopped, "initial responder shutdown")
	waitForSignal(t, fixture.initial.closed, "initial responder close")
	if fixture.service.responder != restored {
		t.Fatal("rollback did not install the restored responder")
	}
}

type mdnsMutationTestCase struct {
	name      string
	restarts  bool
	operation string
	schema    string
	mutate    func(*mdnsMutationFixture) error
	assertDB  func(*testing.T, *mdnsMutationFixture)
}

func mdnsMutationTestCases() []mdnsMutationTestCase {
	return []mdnsMutationTestCase{
		{
			name:      "settings",
			restarts:  true,
			operation: "update",
			schema:    "MdnsSettings",
			mutate: func(fixture *mdnsMutationFixture) error {
				return fixture.service.SetSettings("em1", "new-host")
			},
			assertDB: func(t *testing.T, fixture *mdnsMutationFixture) {
				var settings mdnsModels.MdnsSettings
				if err := fixture.db.First(&settings, fixture.settings.ID).Error; err != nil {
					t.Fatalf("reload mDNS settings: %v", err)
				}
				if settings.Interfaces != fixture.settings.Interfaces || settings.Hostname != fixture.settings.Hostname {
					t.Fatalf("failed settings mutation changed the database: %+v", settings)
				}
			},
		},
		{
			name:      "create record",
			operation: "create",
			schema:    "MdnsRecord",
			mutate: func(fixture *mdnsMutationFixture) error {
				_, err := fixture.service.CreateRecord("new-service", "_new._tcp", 9999, map[string]*string{}, "")
				return err
			},
			assertDB: func(t *testing.T, fixture *mdnsMutationFixture) {
				var count int64
				if err := fixture.db.Model(&mdnsModels.MdnsRecord{}).
					Where("name = ? AND type = ?", "new-service", "_new._tcp").
					Count(&count).Error; err != nil {
					t.Fatalf("count created mDNS record: %v", err)
				}
				if count != 0 {
					t.Fatalf("failed create left %d records in the database", count)
				}
			},
		},
		{
			name:      "update record",
			operation: "update",
			schema:    "MdnsRecord",
			mutate: func(fixture *mdnsMutationFixture) error {
				return fixture.service.UpdateRecord(
					fixture.records[0].ID,
					"renamed-printer",
					"_printer._tcp",
					9100,
					map[string]*string{"note": txtValue("new")},
					"em1",
				)
			},
			assertDB: func(t *testing.T, fixture *mdnsMutationFixture) {
				var record mdnsModels.MdnsRecord
				if err := fixture.db.First(&record, fixture.records[0].ID).Error; err != nil {
					t.Fatalf("reload updated mDNS record: %v", err)
				}
				original := fixture.records[0]
				if record.Name != original.Name || record.Type != original.Type ||
					record.Port != original.Port || record.Interfaces != original.Interfaces ||
					!slices.Equal(txtEntries(record.Txt), txtEntries(original.Txt)) {
					t.Fatalf("failed update changed the database: %+v", record)
				}
			},
		},
		{
			name:      "delete record",
			operation: "delete",
			schema:    "MdnsRecord",
			mutate: func(fixture *mdnsMutationFixture) error {
				return fixture.service.DeleteRecord(fixture.records[0].ID)
			},
			assertDB: func(t *testing.T, fixture *mdnsMutationFixture) {
				var record mdnsModels.MdnsRecord
				if err := fixture.db.First(&record, fixture.records[0].ID).Error; err != nil {
					t.Fatalf("failed delete removed the database record: %v", err)
				}
			},
		},
	}
}

func registerMDNSPersistenceFailure(
	t *testing.T,
	db *gorm.DB,
	operation, schema string,
	injected error,
) {
	t.Helper()

	callbackName := "test:fail_mdns_" + operation + "_" + schema
	callback := func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Name == schema {
			tx.AddError(injected)
		}
	}

	var err error
	switch operation {
	case "create":
		err = db.Callback().Create().Before("gorm:create").Register(callbackName, callback)
	case "update":
		err = db.Callback().Update().Before("gorm:update").Register(callbackName, callback)
	case "delete":
		err = db.Callback().Delete().Before("gorm:delete").Register(callbackName, callback)
	default:
		t.Fatalf("unsupported callback operation %q", operation)
	}
	if err != nil {
		t.Fatalf("register persistence failure callback: %v", err)
	}

	t.Cleanup(func() {
		switch operation {
		case "create":
			_ = db.Callback().Create().Remove(callbackName)
		case "update":
			_ = db.Callback().Update().Remove(callbackName)
		case "delete":
			_ = db.Callback().Delete().Remove(callbackName)
		}
	})
}

func TestGetSettingsDoesNotCreateMissingSettings(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &mdnsModels.MdnsSettings{})
	service := &Service{DB: db}

	_, err := service.GetSettings()
	if err == nil || !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected wrapped record-not-found error, got %v", err)
	}

	var count int64
	if err := db.Model(&mdnsModels.MdnsSettings{}).Count(&count).Error; err != nil {
		t.Fatalf("count mDNS settings: %v", err)
	}
	if count != 0 {
		t.Fatalf("GET settings created %d rows, want 0", count)
	}
}

func TestValidateRecordInputClassifiesInvalidRecords(t *testing.T) {
	previousInterfaceByName := mdnsInterfaceByName
	mdnsInterfaceByName = func(name string) (*net.Interface, error) {
		if name == "em0" {
			return &net.Interface{Name: name, Index: 1}, nil
		}
		return nil, errors.New("not found")
	}
	t.Cleanup(func() { mdnsInterfaceByName = previousInterfaceByName })

	tests := []struct {
		name       string
		recordName string
		recordType string
		port       int
		txt        map[string]*string
		interfaces string
	}{
		{name: "missing name", recordType: "_test._tcp", port: 1234},
		{name: "invalid type", recordName: "test", recordType: "test", port: 1234},
		{name: "invalid port", recordName: "test", recordType: "_test._tcp", port: 0},
		{name: "invalid TXT key", recordName: "test", recordType: "_test._tcp", port: 1234, txt: map[string]*string{"bad=key": txtValue("value")}},
		{name: "oversized TXT entry", recordName: "test", recordType: "_test._tcp", port: 1234, txt: map[string]*string{"key": txtValue(strings.Repeat("x", 252))}},
		{name: "missing interface", recordName: "test", recordType: "_test._tcp", port: 1234, interfaces: "missing0"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateRecordInput(test.recordName, test.recordType, test.port, test.txt, test.interfaces)
			if err == nil || !errors.Is(err, ErrInvalidRecord) {
				t.Fatalf("expected ErrInvalidRecord, got %v", err)
			}
		})
	}
}

func TestValidateSettingsInputClassifiesInvalidSettings(t *testing.T) {
	previousInterfaceByName := mdnsInterfaceByName
	mdnsInterfaceByName = func(string) (*net.Interface, error) { return nil, errors.New("not found") }
	t.Cleanup(func() { mdnsInterfaceByName = previousInterfaceByName })

	for _, test := range []struct {
		name       string
		interfaces string
		hostname   string
	}{
		{name: "missing interface", interfaces: "missing0"},
		{name: "invalid hostname", hostname: "bad_host"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateSettingsInput(test.interfaces, test.hostname)
			if err == nil || !errors.Is(err, ErrInvalidSettings) {
				t.Fatalf("expected ErrInvalidSettings, got %v", err)
			}
		})
	}
}

func TestMissingRecordMutationsReturnNotFound(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &mdnsModels.MdnsRecord{})
	service := &Service{DB: db}

	updateErr := service.UpdateRecord(42, "test", "_test._tcp", 1234, map[string]*string{}, "")
	if updateErr == nil || !errors.Is(updateErr, ErrRecordNotFound) {
		t.Fatalf("expected update to return ErrRecordNotFound, got %v", updateErr)
	}

	deleteErr := service.DeleteRecord(42)
	if deleteErr == nil || !errors.Is(deleteErr, ErrRecordNotFound) {
		t.Fatalf("expected delete to return ErrRecordNotFound, got %v", deleteErr)
	}
}

func TestCreateRecordRejectsDuplicateIdentity(t *testing.T) {
	db := testutil.NewSQLiteTestDB(
		t,
		&models.BasicSettings{},
		&mdnsModels.MdnsRecord{},
	)
	if err := db.Create(&models.BasicSettings{}).Error; err != nil {
		t.Fatalf("seed basic settings: %v", err)
	}
	existing := mdnsModels.MdnsRecord{Name: "printer", Type: "_ipp._tcp", Port: 631}
	if err := db.Create(&existing).Error; err != nil {
		t.Fatalf("seed mDNS record: %v", err)
	}

	service := &Service{DB: db}
	_, err := service.CreateRecord("printer", "_ipp._tcp", 8631, map[string]*string{}, "")
	if err == nil || !errors.Is(err, ErrRecordConflict) {
		t.Fatalf("expected duplicate create to return ErrRecordConflict, got %v", err)
	}
	_, err = service.CreateRecord("Printer", "_ipp._tcp", 8631, map[string]*string{}, "")
	if err == nil || !errors.Is(err, ErrRecordConflict) {
		t.Fatalf("expected case-insensitive duplicate create to return ErrRecordConflict, got %v", err)
	}

	created, err := service.CreateRecord("printer", "_printer._tcp", 9100, map[string]*string{}, "")
	if err != nil {
		t.Fatalf("same name with a different type should be allowed: %v", err)
	}
	if created.ID == 0 {
		t.Fatal("expected the distinct record to be persisted")
	}

	directDuplicate := mdnsModels.MdnsRecord{Name: existing.Name, Type: existing.Type, Port: 9999}
	if err := db.Create(&directDuplicate).Error; err == nil {
		t.Fatal("expected the database identity index to reject a duplicate")
	}
}

func TestBuildMdnsServicesDeduplicatesIdentityCaseInsensitively(t *testing.T) {
	records := []mdnsInterfaces.MdnsRecordWithManaged{
		{MdnsRecord: mdnsModels.MdnsRecord{Name: "Printer", Type: "_ipp._tcp", Port: 631}},
		{MdnsRecord: mdnsModels.MdnsRecord{Name: "printer", Type: "_ipp._tcp", Port: 8631}},
	}
	services, err := buildMdnsServices(records, mdnsModels.MdnsSettings{})
	if err != nil {
		t.Fatalf("build mDNS services: %v", err)
	}
	if len(services) != 1 {
		t.Fatalf("case-insensitive duplicate produced %d services", len(services))
	}
}

func TestUpdateRecordRejectsDuplicateIdentity(t *testing.T) {
	db := testutil.NewSQLiteTestDB(
		t,
		&models.BasicSettings{},
		&mdnsModels.MdnsRecord{},
	)
	if err := db.Create(&models.BasicSettings{}).Error; err != nil {
		t.Fatalf("seed basic settings: %v", err)
	}
	first := mdnsModels.MdnsRecord{Name: "printer", Type: "_ipp._tcp", Port: 631}
	second := mdnsModels.MdnsRecord{Name: "scanner", Type: "_scanner._tcp", Port: 8080}
	if err := db.Create(&first).Error; err != nil {
		t.Fatalf("seed first mDNS record: %v", err)
	}
	if err := db.Create(&second).Error; err != nil {
		t.Fatalf("seed second mDNS record: %v", err)
	}

	service := &Service{DB: db}
	err := service.UpdateRecord(second.ID, first.Name, first.Type, 9100, map[string]*string{}, "")
	if err == nil || !errors.Is(err, ErrRecordConflict) {
		t.Fatalf("expected duplicate update to return ErrRecordConflict, got %v", err)
	}

	var unchanged mdnsModels.MdnsRecord
	if err := db.First(&unchanged, second.ID).Error; err != nil {
		t.Fatalf("reload second mDNS record: %v", err)
	}
	if unchanged.Name != second.Name || unchanged.Type != second.Type || unchanged.Port != second.Port {
		t.Fatalf("conflicting update changed the record: %+v", unchanged)
	}

	if err := service.UpdateRecord(first.ID, first.Name, first.Type, 8631, map[string]*string{}, ""); err != nil {
		t.Fatalf("updating a record without changing its identity failed: %v", err)
	}
}

func TestRecordMutationsRejectManagedIdentity(t *testing.T) {
	db := testutil.NewSQLiteTestDB(
		t,
		&models.BasicSettings{},
		&mdnsModels.MdnsRecord{},
		&sambaModels.SambaSettings{},
		&sambaModels.SambaShare{},
	)
	if err := db.Create(&models.BasicSettings{Services: []models.AvailableService{models.SambaServer}}).Error; err != nil {
		t.Fatalf("seed basic settings: %v", err)
	}
	if err := db.Create(&sambaModels.SambaSettings{}).Error; err != nil {
		t.Fatalf("seed Samba settings: %v", err)
	}
	if err := db.Create(&sambaModels.SambaShare{Name: "documents", Dataset: "tank/documents", Enabled: true}).Error; err != nil {
		t.Fatalf("seed Samba share: %v", err)
	}
	userRecord := mdnsModels.MdnsRecord{Name: "custom", Type: "_custom._tcp", Port: 1234}
	if err := db.Create(&userRecord).Error; err != nil {
		t.Fatalf("seed user mDNS record: %v", err)
	}

	hostname := systemHostname()
	service := &Service{DB: db}
	var err error
	_, err = service.CreateRecord(hostname, "_smb._tcp", 1445, map[string]*string{}, "")
	if err == nil || !errors.Is(err, ErrRecordConflict) {
		t.Fatalf("expected managed create conflict, got %v", err)
	}

	err = service.UpdateRecord(userRecord.ID, hostname, "_smb._tcp", 1445, map[string]*string{}, "")
	if err == nil || !errors.Is(err, ErrRecordConflict) {
		t.Fatalf("expected managed update conflict, got %v", err)
	}

	var unchanged mdnsModels.MdnsRecord
	if err := db.First(&unchanged, userRecord.ID).Error; err != nil {
		t.Fatalf("reload user mDNS record: %v", err)
	}
	if unchanged.Name != userRecord.Name || unchanged.Type != userRecord.Type {
		t.Fatalf("managed conflict changed the user record: %+v", unchanged)
	}
}

func TestGatherManagedRecordsForAppleSambaShares(t *testing.T) {
	db := testutil.NewSQLiteTestDB(
		t,
		&models.BasicSettings{},
		&mdnsModels.MdnsSettings{},
		&mdnsModels.MdnsRecord{},
		&sambaModels.SambaSettings{},
		&sambaModels.SambaShare{},
	)

	if err := db.Create(&sambaModels.SambaSettings{AppleExtensions: true}).Error; err != nil {
		t.Fatalf("failed to create samba settings: %v", err)
	}
	if err := db.Create(&models.BasicSettings{Services: []models.AvailableService{models.SambaServer}}).Error; err != nil {
		t.Fatalf("failed to create basic settings: %v", err)
	}
	if err := db.Create(&sambaModels.SambaShare{Name: "documents", Dataset: "dataset-1"}).Error; err != nil {
		t.Fatalf("failed to create samba share: %v", err)
	}
	if err := db.Create(&sambaModels.SambaShare{Name: "backups", Dataset: "dataset-2", TimeMachine: true}).Error; err != nil {
		t.Fatalf("failed to create time machine share: %v", err)
	}

	service := &Service{DB: db}
	records, err := service.gatherManagedRecords(db, "zeus")
	if err != nil {
		t.Fatalf("gathering managed records failed: %v", err)
	}

	byType := make(map[string]mdnsModels.MdnsRecord, len(records))
	for _, record := range records {
		byType[record.Type] = record.MdnsRecord
	}

	smb, ok := byType["_smb._tcp"]
	if !ok || smb.Port != 445 {
		t.Fatalf("expected SMB record on port 445, got %+v", smb)
	}
	if smb.Txt == nil || len(smb.Txt) != 0 {
		t.Fatalf("expected SMB TXT to be an empty object, got %#v", smb.Txt)
	}
	payload, err := json.Marshal(smb)
	if err != nil {
		t.Fatalf("failed to marshal SMB record: %v", err)
	}
	if !bytes.Contains(payload, []byte(`"txt":{}`)) {
		t.Fatalf("expected SMB TXT to serialize as an object, got %s", payload)
	}

	device, ok := byType["_device-info._tcp"]
	if !ok || !slices.Equal(txtEntries(device.Txt), []string{"model=RackMac"}) {
		t.Fatalf("expected Apple device-info record, got %+v", device)
	}

	adisk, ok := byType["_adisk._tcp"]
	if !ok || !slices.Contains(txtEntries(adisk.Txt), "dk0=adVN=backups,adVF=0x82") {
		t.Fatalf("expected Time Machine adisk record, got %+v", adisk)
	}
}

func TestGatherManagedRecordsSkipsDisabledSambaShares(t *testing.T) {
	db := testutil.NewSQLiteTestDB(
		t,
		&models.BasicSettings{},
		&mdnsModels.MdnsSettings{},
		&mdnsModels.MdnsRecord{},
		&sambaModels.SambaSettings{},
		&sambaModels.SambaShare{},
	)
	if err := db.Create(&models.BasicSettings{Services: []models.AvailableService{models.SambaServer}}).Error; err != nil {
		t.Fatalf("failed to create basic settings: %v", err)
	}
	if err := db.Create(&sambaModels.SambaSettings{AppleExtensions: true}).Error; err != nil {
		t.Fatalf("failed to create samba settings: %v", err)
	}
	share := sambaModels.SambaShare{Name: "backups", Dataset: "missing", Enabled: true, TimeMachine: true}
	if err := db.Create(&share).Error; err != nil {
		t.Fatalf("failed to create samba share: %v", err)
	}
	if err := db.Model(&share).Update("enabled", false).Error; err != nil {
		t.Fatalf("failed to disable samba share: %v", err)
	}

	records, err := (&Service{DB: db}).gatherManagedRecords(db, "zeus")
	if err != nil {
		t.Fatalf("gathering managed records failed: %v", err)
	}
	if len(records) != 0 {
		t.Fatalf("disabled share produced service records: %+v", records)
	}
}

func TestGatherManagedRecordsHonorsAutomaticAdvertisingToggle(t *testing.T) {
	db := testutil.NewSQLiteTestDB(
		t,
		&models.BasicSettings{},
		&sambaModels.SambaSettings{},
		&sambaModels.SambaShare{},
	)
	if err := db.Create(&models.BasicSettings{Services: []models.AvailableService{models.SambaServer}}).Error; err != nil {
		t.Fatalf("failed to create basic settings: %v", err)
	}
	settings := sambaModels.SambaSettings{}
	if err := db.Create(&settings).Error; err != nil {
		t.Fatalf("failed to create samba settings: %v", err)
	}
	if err := db.Model(&settings).Update("advertise_mdns", false).Error; err != nil {
		t.Fatalf("failed to disable automatic advertising: %v", err)
	}
	if err := db.Create(&sambaModels.SambaShare{Name: "documents", Dataset: "tank/documents", Enabled: true}).Error; err != nil {
		t.Fatalf("failed to create samba share: %v", err)
	}

	records, err := (&Service{DB: db}).gatherManagedRecords(db, "zeus")
	if err != nil {
		t.Fatalf("gathering managed records failed: %v", err)
	}
	if len(records) != 0 {
		t.Fatalf("automatic advertising toggle produced managed records: %+v", records)
	}
}

func TestGatherManagedRecordsOrdersMultipleTimeMachineShares(t *testing.T) {
	db := testutil.NewSQLiteTestDB(
		t,
		&models.BasicSettings{},
		&sambaModels.SambaSettings{},
		&sambaModels.SambaShare{},
	)
	if err := db.Create(&models.BasicSettings{Services: []models.AvailableService{models.SambaServer}}).Error; err != nil {
		t.Fatalf("failed to create basic settings: %v", err)
	}
	if err := db.Create(&sambaModels.SambaSettings{AppleExtensions: true}).Error; err != nil {
		t.Fatalf("failed to create samba settings: %v", err)
	}
	for _, share := range []sambaModels.SambaShare{
		{Name: "zeta", Dataset: "tank/zeta", Enabled: true, TimeMachine: true},
		{Name: "alpha", Dataset: "tank/alpha", Enabled: true, TimeMachine: true},
	} {
		if err := db.Create(&share).Error; err != nil {
			t.Fatalf("failed to create share %q: %v", share.Name, err)
		}
	}

	records, err := (&Service{DB: db}).gatherManagedRecords(db, "zeus")
	if err != nil {
		t.Fatalf("gathering managed records failed: %v", err)
	}
	for _, record := range records {
		if record.Type == "_adisk._tcp" {
			if !slices.Equal(txtEntries(record.Txt), []string{"dk0=adVN=alpha,adVF=0x82", "dk1=adVN=zeta,adVF=0x82", "sys=waMa=0,adVF=0x100"}) {
				t.Fatalf("unexpected deterministic adisk records: %#v", record.Txt)
			}
			return
		}
	}
	t.Fatal("missing _adisk._tcp record")
}

func TestGetRecordsSkipsManagedRecordsWhenSambaIsDisabled(t *testing.T) {
	db := testutil.NewSQLiteTestDB(
		t,
		&models.BasicSettings{},
		&mdnsModels.MdnsSettings{},
		&mdnsModels.MdnsRecord{},
		&sambaModels.SambaSettings{},
		&sambaModels.SambaShare{},
	)

	if err := db.Create(&models.BasicSettings{Services: []models.AvailableService{models.Mdns}}).Error; err != nil {
		t.Fatalf("failed to create basic settings: %v", err)
	}
	if err := db.Create(&sambaModels.SambaSettings{AppleExtensions: true}).Error; err != nil {
		t.Fatalf("failed to create samba settings: %v", err)
	}
	if err := db.Create(&sambaModels.SambaShare{Name: "backups", Dataset: "dataset-1", TimeMachine: true}).Error; err != nil {
		t.Fatalf("failed to create samba share: %v", err)
	}
	if err := db.Create(&mdnsModels.MdnsRecord{Name: "custom", Type: "_custom._tcp", Port: 1234}).Error; err != nil {
		t.Fatalf("failed to create user mDNS record: %v", err)
	}

	service := &Service{DB: db}
	records, err := service.GetRecords()
	if err != nil {
		t.Fatalf("getting mDNS records failed: %v", err)
	}

	if len(records) != 1 {
		t.Fatalf("expected only the user-created record, got %d records", len(records))
	}
	if records[0].Managed || records[0].Name != "custom" {
		t.Fatalf("unexpected record while Samba is disabled: %+v", records[0])
	}
}

func TestGetRecordsReportsPublishedState(t *testing.T) {
	db := testutil.NewSQLiteTestDB(
		t,
		&models.BasicSettings{},
		&mdnsModels.MdnsRecord{},
	)
	if err := db.Create(&models.BasicSettings{Services: []models.AvailableService{models.Mdns}}).Error; err != nil {
		t.Fatalf("failed to create basic settings: %v", err)
	}
	for _, record := range []mdnsModels.MdnsRecord{
		{Name: "active-service", Type: "_active._tcp", Port: 1234},
		{Name: "pending-service", Type: "_pending._tcp", Port: 5678},
	} {
		if err := db.Create(&record).Error; err != nil {
			t.Fatalf("failed to create user record: %v", err)
		}
	}

	running := newFakeResponder()
	service := &Service{
		DB:        db,
		responder: running,
		published: map[string]publishedService{
			recordIdentity("active-service", "_active._tcp"): {
				handle: &fakeServiceHandle{service: dnssd.Service{Name: "active-service (2)", Host: "zeus-2"}},
			},
		},
	}
	records, err := service.GetRecords()
	if err != nil {
		t.Fatalf("getting mDNS records failed: %v", err)
	}
	if len(records) != 2 || !records[0].Active || records[1].Active || records[0].AdvertisedName != "active-service (2)" {
		t.Fatalf("unexpected published state: %+v", records)
	}

	service.responderExited.Store(true)
	if records, err = service.GetRecords(); err != nil || records[0].Active {
		t.Fatalf("a stopped responder still reported active records: %+v err=%v", records, err)
	}
}

func TestPublishLockedReplacesRunningResponder(t *testing.T) {
	first := newFakeResponder()
	second := newFakeResponder()
	responders := []dnssd.Responder{first, second}
	factoryCalls := 0

	service := &Service{
		responderFactory: func() (dnssd.Responder, error) {
			responder := responders[factoryCalls]
			factoryCalls++
			return responder, nil
		},
	}
	t.Cleanup(func() {
		service.mu.Lock()
		_, _ = service.unpublishLocked()
		service.mu.Unlock()
	})
	records := []mdnsInterfaces.MdnsRecordWithManaged{{
		MdnsRecord: mdnsModels.MdnsRecord{
			Name: "test",
			Type: "_test._tcp",
			Port: 1234,
		},
	}}

	if _, err := service.publishLocked(records, mdnsModels.MdnsSettings{}); err != nil {
		t.Fatalf("first publish failed: %v", err)
	}
	waitForSignal(t, first.started, "first responder startup")

	if _, err := service.publishLocked(records, mdnsModels.MdnsSettings{}); err != nil {
		t.Fatalf("second publish failed: %v", err)
	}
	waitForSignal(t, second.started, "second responder startup")

	if factoryCalls != 2 {
		t.Fatalf("expected a fresh responder for each publish, got %d factory calls", factoryCalls)
	}
	if service.responder != second {
		t.Fatal("second publish did not install the replacement responder")
	}
	select {
	case <-first.stopped:
	default:
		t.Fatal("first responder was not stopped before replacement")
	}
	select {
	case <-first.closed:
	default:
		t.Fatal("first responder was not closed before replacement")
	}
}

func publishedKeys(service *Service) map[string]string {
	service.mu.Lock()
	defer service.mu.Unlock()
	keys := make(map[string]string, len(service.published))
	for identity, published := range service.published {
		keys[identity] = published.key
	}
	return keys
}

func assertPublishedInPlace(t *testing.T, fixture *mdnsMutationFixture, before map[string]string) {
	t.Helper()
	if fixture.service.responder != fixture.initial {
		t.Fatal("a record change replaced the running responder")
	}
	select {
	case <-fixture.initial.stopped:
		t.Fatal("a record change stopped the running responder")
	default:
	}
	if after := publishedKeys(fixture.service); !reflect.DeepEqual(after, before) {
		t.Fatalf("published records after rollback = %v, want %v", after, before)
	}
}

func TestMutationsDoNotPersistWhenResponderActivationFails(t *testing.T) {
	for _, test := range mdnsMutationTestCases() {
		if test.operation == "delete" {
			continue
		}
		t.Run(test.name, func(t *testing.T) {
			injected := errors.New("injected responder registration failure")
			initial := newFakeResponder()
			if !test.restarts {
				fixture := newMDNSMutationFixture(t, initial)
				before := publishedKeys(fixture.service)
				initial.mu.Lock()
				initial.addErr = injected
				initial.mu.Unlock()

				if err := test.mutate(fixture); !errors.Is(err, injected) {
					t.Fatalf("mutation error = %v, want injected activation failure", err)
				}
				test.assertDB(t, fixture)
				assertPublishedInPlace(t, fixture, before)
				return
			}

			attempted := newFakeResponder()
			attempted.readyErr = injected
			restored := newFakeResponder()
			fixture := newMDNSMutationFixture(t, initial, attempted, restored)

			err := test.mutate(fixture)
			if err == nil || !errors.Is(err, injected) {
				t.Fatalf("mutation error = %v, want injected activation failure", err)
			}
			test.assertDB(t, fixture)
			assertResponderRollback(t, fixture, attempted, restored)
		})
	}
}

func TestMutationsRestoreResponderWhenPersistenceFails(t *testing.T) {
	for _, test := range mdnsMutationTestCases() {
		t.Run(test.name, func(t *testing.T) {
			injected := errors.New("injected database persistence failure")
			initial := newFakeResponder()
			attempted := newFakeResponder()
			restored := newFakeResponder()
			fixture := newMDNSMutationFixture(t, initial, attempted, restored)
			before := publishedKeys(fixture.service)
			registerMDNSPersistenceFailure(
				t,
				fixture.db,
				test.operation,
				test.schema,
				injected,
			)

			err := test.mutate(fixture)
			if err == nil || !errors.Is(err, injected) {
				t.Fatalf("mutation error = %v, want injected persistence failure", err)
			}
			test.assertDB(t, fixture)
			if test.restarts {
				assertResponderRollback(t, fixture, attempted, restored)
			} else {
				assertPublishedInPlace(t, fixture, before)
			}
		})
	}
}

func TestRebuildRestoresPreviousActiveStateAfterActivationFailure(t *testing.T) {
	injected := errors.New("injected responder registration failure")
	initial := newFakeResponder()
	attempted := newFakeResponder()
	attempted.readyErr = injected
	restored := newFakeResponder()
	fixture := newMDNSMutationFixture(t, initial, attempted, restored)

	if err := fixture.db.Model(&mdnsModels.MdnsSettings{}).
		Where("id = ?", fixture.settings.ID).
		Update("hostname", "externally-changed-host").Error; err != nil {
		t.Fatalf("change persisted settings before rebuild: %v", err)
	}

	err := fixture.service.Rebuild()
	if err == nil || !errors.Is(err, injected) {
		t.Fatalf("rebuild error = %v, want injected activation failure", err)
	}
	assertResponderRollback(t, fixture, attempted, restored)
	if fixture.service.activeState == nil ||
		fixture.service.activeState.settings.Hostname != fixture.settings.Hostname {
		t.Fatalf("rebuild did not restore the previous active state: %+v", fixture.service.activeState)
	}

	var persisted mdnsModels.MdnsSettings
	if err := fixture.db.First(&persisted, fixture.settings.ID).Error; err != nil {
		t.Fatalf("reload externally changed settings: %v", err)
	}
	if persisted.Hostname != "externally-changed-host" {
		t.Fatalf("failed rebuild changed persisted settings: %+v", persisted)
	}
}

func TestPublishValidatesAllServicesBeforeStoppingResponder(t *testing.T) {
	initial := newFakeResponder()
	service := &Service{
		responderFactory: func() (dnssd.Responder, error) {
			return initial, nil
		},
	}
	t.Cleanup(func() {
		service.mu.Lock()
		_, _ = service.unpublishLocked()
		service.mu.Unlock()
	})

	valid := []mdnsInterfaces.MdnsRecordWithManaged{{
		MdnsRecord: mdnsModels.MdnsRecord{Name: "valid", Type: "_valid._tcp", Port: 1234},
	}}
	if _, err := service.publishLocked(valid, mdnsModels.MdnsSettings{}); err != nil {
		t.Fatalf("publish valid service: %v", err)
	}
	waitForSignal(t, initial.started, "initial responder startup")

	invalid := append(valid, mdnsInterfaces.MdnsRecordWithManaged{
		MdnsRecord: mdnsModels.MdnsRecord{Type: "_invalid._tcp", Port: 1234},
	})
	changed, err := service.publishLocked(invalid, mdnsModels.MdnsSettings{})
	if err == nil {
		t.Fatal("expected invalid service to fail before responder replacement")
	}
	if changed {
		t.Fatal("invalid service reported a responder state change")
	}
	if service.responder != initial {
		t.Fatal("invalid service displaced the running responder")
	}
	select {
	case <-initial.stopped:
		t.Fatal("invalid service stopped the running responder")
	default:
	}
	select {
	case <-initial.closed:
		t.Fatal("invalid service closed the running responder")
	default:
	}
}

func TestMDNSMutationsRejectFilteredStandardSwitchBaseInterface(t *testing.T) {
	previousInterfaceByName := mdnsInterfaceByName
	mdnsInterfaceByName = func(name string) (*net.Interface, error) {
		return &net.Interface{Name: name, Index: 1}, nil
	}
	t.Cleanup(func() { mdnsInterfaceByName = previousInterfaceByName })

	db := testutil.NewSQLiteTestDB(t, &networkModels.StandardSwitch{})
	if err := db.Create(&networkModels.StandardSwitch{
		Name:          "tenant",
		BridgeName:    "vm-tenant",
		VLANFiltering: true,
	}).Error; err != nil {
		t.Fatalf("create filtered Standard Switch: %v", err)
	}
	service := &Service{DB: db}

	if err := service.SetSettings("vm-tenant", ""); !errors.Is(err, ErrInvalidSettings) || ErrorCode(err) != "mdns_interface_layer2_only" {
		t.Fatalf("expected invalid settings error, got %v", err)
	}
	if _, err := service.CreateRecord(
		"printer",
		"_ipp._tcp",
		631,
		nil,
		"vm-tenant",
	); !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("expected invalid record error, got %v", err)
	}
}

func TestMDNSInterfaceReferenceDatabaseFailureIsNotInvalidInput(t *testing.T) {
	previousInterfaceByName := mdnsInterfaceByName
	mdnsInterfaceByName = func(name string) (*net.Interface, error) {
		return &net.Interface{Name: name, Index: 1}, nil
	}
	t.Cleanup(func() { mdnsInterfaceByName = previousInterfaceByName })

	service := &Service{DB: testutil.NewSQLiteTestDB(t)}
	err := service.SetSettings("em0", "")
	if err == nil {
		t.Fatal("expected missing Standard Switch schema to fail closed")
	}
	if errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("database validation failure was misclassified as invalid settings: %v", err)
	}
}

func TestRebuildKeepsTheRunningResponderWhenNothingChanged(t *testing.T) {
	initial := newFakeResponder()
	changed := newFakeResponder()
	fixture := newMDNSMutationFixture(t, initial, changed)

	if err := fixture.service.Rebuild(); err != nil {
		t.Fatalf("an unchanged rebuild failed: %v", err)
	}
	if fixture.service.responder != initial {
		t.Fatal("an unchanged rebuild replaced the running responder")
	}
	select {
	case <-initial.stopped:
		t.Fatal("an unchanged rebuild stopped the running responder")
	default:
	}

	if err := fixture.db.Model(&mdnsModels.MdnsRecord{}).
		Where("id = ?", fixture.records[0].ID).
		Update("port", 632).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Rebuild(); err != nil {
		t.Fatalf("a changed rebuild failed: %v", err)
	}
	if fixture.service.responder != initial {
		t.Fatal("a changed record replaced the running responder")
	}
	if added, removed := initial.changes(); !reflect.DeepEqual(added, []string{"printer"}) || !reflect.DeepEqual(removed, []string{"printer"}) {
		t.Fatalf("a changed record was not republished in place: added=%v removed=%v", added, removed)
	}
}

func TestRebuildRestartsAResponderThatExited(t *testing.T) {
	initial := newFakeResponder()
	initial.exit = make(chan struct{})
	replacement := newFakeResponder()
	fixture := newMDNSMutationFixture(t, initial, replacement)

	close(initial.exit)
	deadline := time.Now().Add(2 * time.Second)
	for !fixture.service.responderExited.Load() {
		if time.Now().After(deadline) {
			t.Fatal("the responder exit was not noticed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := fixture.service.Rebuild(); err != nil {
		t.Fatalf("rebuild after an exit failed: %v", err)
	}
	waitForSignal(t, replacement.started, "replacement responder startup")
	if fixture.service.responder != replacement {
		t.Fatal("an exited responder was not replaced")
	}
}

func TestRecordChangesApplyInPlaceAndSettingsRestart(t *testing.T) {
	initial := newFakeResponder()
	restarted := newFakeResponder()
	fixture := newMDNSMutationFixture(t, initial, restarted)

	if _, err := fixture.service.CreateRecord("new-service", "_new._tcp", 9999, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.DeleteRecord(fixture.records[1].ID); err != nil {
		t.Fatal(err)
	}
	added, removed := initial.changes()
	if fixture.service.responder != initial || !reflect.DeepEqual(added, []string{"new-service"}) || !reflect.DeepEqual(removed, []string{"scanner"}) {
		t.Fatalf("record changes: responder replaced=%v added=%v removed=%v", fixture.service.responder != initial, added, removed)
	}

	if err := fixture.service.SetSettings("em1", "nas"); err != nil {
		t.Fatal(err)
	}
	waitForSignal(t, restarted.started, "restarted responder")
	waitForSignal(t, initial.closed, "previous responder close")
	if fixture.service.responder != restarted {
		t.Fatal("a settings change did not restart the responder")
	}
}

func TestMutationsReportErrorCodes(t *testing.T) {
	previousInterfaceByName := mdnsInterfaceByName
	mdnsInterfaceByName = func(name string) (*net.Interface, error) {
		if name == "em0" {
			return &net.Interface{Name: name, Index: 1}, nil
		}
		return nil, errors.New("not found")
	}
	t.Cleanup(func() { mdnsInterfaceByName = previousInterfaceByName })

	for _, test := range []struct {
		code       string
		name       string
		recordType string
		port       int
		txt        map[string]*string
		interfaces string
	}{
		{code: "mdns_record_name_required", name: "   ", recordType: "_ipp._tcp", port: 631},
		{code: "mdns_record_name_invalid", name: "Bad\tName", recordType: "_ipp._tcp", port: 631},
		{code: "mdns_record_name_too_long", name: strings.Repeat("é", 32), recordType: "_ipp._tcp", port: 631},
		{code: "mdns_record_type_invalid", name: "Printer", recordType: "_a-very-long-service._tcp", port: 631},
		{code: "mdns_record_type_invalid", name: "Printer", recordType: "_my--printer._tcp", port: 631},
		{code: "mdns_record_type_invalid", name: "Printer", recordType: "_1234._tcp", port: 631},
		{code: "mdns_record_port_invalid", name: "Printer", recordType: "_ipp._tcp", port: 70000},
		{code: "mdns_record_txt_key_invalid", name: "Printer", recordType: "_ipp._tcp", port: 631, txt: map[string]*string{"café": txtValue("x")}},
		{code: "mdns_record_txt_key_duplicate", name: "Printer", recordType: "_ipp._tcp", port: 631, txt: map[string]*string{"Path": txtValue("/"), "path": txtValue("/x")}},
		{code: "mdns_record_txt_entry_too_long", name: "Printer", recordType: "_ipp._tcp", port: 631, txt: map[string]*string{"note": txtValue(strings.Repeat("x", 251))}},
		{code: "mdns_record_txt_too_long", name: "Printer", recordType: "_ipp._tcp", port: 631, txt: map[string]*string{"a": txtValue(strings.Repeat("x", 250)), "b": txtValue(strings.Repeat("x", 250)), "c": txtValue(strings.Repeat("x", 250)), "d": txtValue(strings.Repeat("x", 250)), "e": txtValue(strings.Repeat("x", 250)), "f": txtValue(strings.Repeat("x", 250))}},
		{code: "mdns_interface_not_found", name: "Printer", recordType: "_ipp._tcp", port: 631, interfaces: "em0,gone0"},
	} {
		_, err := (&Service{}).CreateRecord(test.name, test.recordType, test.port, test.txt, test.interfaces)
		if ErrorCode(err) != test.code || !errors.Is(err, ErrInvalidRecord) {
			t.Fatalf("%q/%q: err=%v, want %s", test.name, test.recordType, err, test.code)
		}
	}

	for _, hostname := range []string{"zeus.local", "-zeus", "zeus_1"} {
		if err := (&Service{}).SetSettings("", hostname); ErrorCode(err) != "mdns_hostname_invalid" {
			t.Fatalf("hostname %q: err=%v", hostname, err)
		}
	}
	if err := (&Service{}).SetSettings("gone0", ""); ErrorCode(err) != "mdns_interface_not_found" || !errors.Is(err, ErrInvalidSettings) {
		t.Fatalf("missing interface: err=%v", err)
	}
}

func TestRecordInputIsNormalized(t *testing.T) {
	fixture := newMDNSMutationFixture(t, newFakeResponder())
	created, err := fixture.service.CreateRecord("  Office Printer  ", " _IPP._TCP ", 631, map[string]*string{"pdl": txtValue("application/pdf")}, " em0 , em0 ")
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "Office Printer" || created.Type != "_ipp._tcp" || created.Interfaces != "em0" {
		t.Fatalf("created %+v", created)
	}
	if _, err := fixture.service.CreateRecord("office printer", "_ipp._tcp", 632, nil, ""); ErrorCode(err) != "mdns_record_conflict" {
		t.Fatalf("a duplicate with different case: err=%v", err)
	}
}

func TestSettingsReportTheRunningState(t *testing.T) {
	previousHostname := mdnsSystemHostname
	mdnsSystemHostname = func() (string, error) { return "zeus.example.com", nil }
	t.Cleanup(func() { mdnsSystemHostname = previousHostname })

	initial := newFakeResponder()
	initial.exit = make(chan struct{})
	fixture := newMDNSMutationFixture(t, initial)
	fixture.service.mu.Lock()
	for identity, published := range fixture.service.published {
		renamed := published.handle.Service()
		renamed.Host = "old-host-2"
		published.handle = &fakeServiceHandle{service: renamed}
		fixture.service.published[identity] = published
	}
	fixture.service.mu.Unlock()
	mdnsInterfaceByName = func(name string) (*net.Interface, error) {
		if name == "em0" {
			return nil, errors.New("not found")
		}
		return &net.Interface{Name: name}, nil
	}

	settings, err := fixture.service.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.SystemHostname != "zeus" || !settings.Running || settings.AdvertisedHostname != "old-host-2" ||
		settings.Error != "" || !reflect.DeepEqual(settings.MissingInterfaces, []string{"em0"}) {
		t.Fatalf("running settings = %+v", settings)
	}

	close(initial.exit)
	deadline := time.Now().Add(2 * time.Second)
	for !fixture.service.responderExited.Load() {
		if time.Now().After(deadline) {
			t.Fatal("the responder exit was not noticed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	settings, err = fixture.service.GetSettings()
	if err != nil || settings.Running || settings.AdvertisedHostname != "" || !strings.Contains(settings.Error, "responder exited") {
		t.Fatalf("stopped settings = %+v err=%v", settings, err)
	}
}

func TestManagedRecordsUseTheAdvertisedHostname(t *testing.T) {
	previousHostname := mdnsSystemHostname
	mdnsSystemHostname = func() (string, error) { return "zeus.example.com", nil }
	t.Cleanup(func() { mdnsSystemHostname = previousHostname })

	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{}, &mdnsModels.MdnsSettings{}, &mdnsModels.MdnsRecord{}, &sambaModels.SambaSettings{}, &sambaModels.SambaShare{})
	for _, row := range []any{
		&models.BasicSettings{Services: []models.AvailableService{models.SambaServer}},
		&sambaModels.SambaSettings{},
		&sambaModels.SambaShare{Name: "documents", Dataset: "tank/documents", Enabled: true},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	service := &Service{DB: db}
	settings := mdnsModels.MdnsSettings{}
	if err := db.Create(&settings).Error; err != nil {
		t.Fatal(err)
	}
	records, err := service.GetRecords()
	if err != nil || len(records) != 1 || records[0].Name != "zeus" {
		t.Fatalf("managed records with the system hostname: %+v err=%v", records, err)
	}

	if err := db.Model(&settings).Update("hostname", "nas").Error; err != nil {
		t.Fatal(err)
	}
	records, err = service.GetRecords()
	if err != nil || len(records) != 1 || records[0].Name != "nas" {
		t.Fatalf("managed records with an mDNS hostname: %+v err=%v", records, err)
	}
	prepared, err := buildMdnsServices(records, mdnsModels.MdnsSettings{})
	if err != nil || prepared[0].service.Host != "zeus" {
		t.Fatalf("advertised host = %+v err=%v", prepared, err)
	}
}

func TestHostnameChangesRenameManagedRecords(t *testing.T) {
	initial := newFakeResponder()
	restarted := newFakeResponder()
	fixture := newMDNSMutationFixture(t, initial, restarted)
	for _, row := range []any{
		&sambaModels.SambaSettings{},
		&sambaModels.SambaShare{Name: "documents", Dataset: "tank/documents", Enabled: true},
	} {
		if err := fixture.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	var basic models.BasicSettings
	if err := fixture.db.First(&basic).Error; err != nil {
		t.Fatal(err)
	}
	basic.Services = append(basic.Services, models.SambaServer)
	if err := fixture.db.Save(&basic).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Rebuild(); err != nil {
		t.Fatal(err)
	}
	if _, ok := publishedKeys(fixture.service)[recordIdentity("old-host", "_smb._tcp")]; !ok {
		t.Fatalf("published before the change: %v", publishedKeys(fixture.service))
	}

	if err := fixture.service.SetSettings("em0", "nas"); err != nil {
		t.Fatal(err)
	}
	waitForSignal(t, restarted.started, "restarted responder")
	if _, ok := publishedKeys(fixture.service)[recordIdentity("nas", "_smb._tcp")]; !ok {
		t.Fatalf("published after the change: %v", publishedKeys(fixture.service))
	}
}

func TestRecordsSavedBeforeTheRulesReportTheirProblem(t *testing.T) {
	fixture := newMDNSMutationFixture(t, newFakeResponder())
	legacy := []mdnsModels.MdnsRecord{
		{Name: "Old Port", Type: "_ipp._tcp", Port: 0},
		{Name: "Old Type", Type: "_my_service._tcp", Port: 80},
		{Name: "Old TXT", Type: "_http._tcp", Port: 80, Txt: map[string]*string{"a=b": txtValue("c")}},
		{Name: "Upper", Type: "_HTTP._TCP", Port: 81},
	}
	if err := fixture.db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Rebuild(); err != nil {
		t.Fatal(err)
	}

	records, err := fixture.service.GetRecords()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"printer":  "",
		"scanner":  "",
		"Old Port": "mdns_record_port_invalid",
		"Old Type": "mdns_record_type_invalid",
		"Old TXT":  "mdns_record_txt_key_invalid",
		"Upper":    "",
	}
	if len(records) != len(want) {
		t.Fatalf("records = %+v", records)
	}
	for _, record := range records {
		if record.Problem != want[record.Name] || !record.Active {
			t.Errorf("%s: problem = %q, active = %v; want %q, active", record.Name, record.Problem, record.Active, want[record.Name])
		}
	}
}

func TestTXTKeysWithoutAValue(t *testing.T) {
	fixture := newMDNSMutationFixture(t, newFakeResponder())
	created, err := fixture.service.CreateRecord("Office Printer", "_ipp._tcp", 631, map[string]*string{"color": nil, "note": txtValue("")}, "")
	if err != nil {
		t.Fatal(err)
	}
	var stored mdnsModels.MdnsRecord
	if err := fixture.db.First(&stored, created.ID).Error; err != nil {
		t.Fatal(err)
	}
	if value, ok := stored.Txt["color"]; !ok || value != nil || stored.Txt["note"] == nil || *stored.Txt["note"] != "" {
		t.Fatalf("stored TXT = %#v", stored.Txt)
	}
	publishedEntries := func() []string {
		fixture.service.mu.Lock()
		defer fixture.service.mu.Unlock()
		return fixture.service.published[recordIdentity("Office Printer", "_ipp._tcp")].handle.Service().TextEntries
	}
	if entries := publishedEntries(); !slices.Equal(entries, []string{"color", "note="}) {
		t.Fatalf("published TXT entries = %q", entries)
	}
	if err := fixture.service.UpdateRecord(created.ID, created.Name, created.Type, created.Port, map[string]*string{"color": txtValue(""), "note": txtValue("")}, ""); err != nil {
		t.Fatal(err)
	}
	if entries := publishedEntries(); !slices.Equal(entries, []string{"color=", "note="}) {
		t.Fatalf("published TXT entries after giving color an empty value = %q", entries)
	}

	key := strings.Repeat("k", 255)
	if _, err := fixture.service.CreateRecord("Bare", "_ipp._tcp", 631, map[string]*string{key: nil}, ""); err != nil {
		t.Fatalf("a 255-byte key without a value: %v", err)
	}
	if _, err := fixture.service.CreateRecord("Empty", "_ipp._tcp", 631, map[string]*string{key: txtValue("")}, ""); ErrorCode(err) != "mdns_record_txt_entry_too_long" {
		t.Fatalf("a 255-byte key with an empty value: %v", err)
	}
}

func TestEveryInterfaceSkipsWireGuard(t *testing.T) {
	records := []mdnsInterfaces.MdnsRecordWithManaged{{MdnsRecord: mdnsModels.MdnsRecord{Name: "Box", Type: "_ssh._tcp", Port: 22}}}
	everywhere, err := buildMdnsServices(records, mdnsModels.MdnsSettings{Hostname: "zeus"})
	if err != nil {
		t.Fatal(err)
	}
	service := everywhere[0].service
	for name, visible := range map[string]bool{"wgs0": false, "wgc3": false, "wg0": false, "em0": true, "bridge0": true, "wgcx": true} {
		if service.IsVisibleAtInterface(name) != visible {
			t.Errorf("%s: visible = %v, want %v", name, !visible, visible)
		}
	}

	picked, err := buildMdnsServices(records, mdnsModels.MdnsSettings{Hostname: "zeus", Interfaces: "wgs0"})
	if err != nil {
		t.Fatal(err)
	}
	if !picked[0].service.IsVisibleAtInterface("wgs0") {
		t.Fatal("a picked WireGuard interface was skipped")
	}
}
