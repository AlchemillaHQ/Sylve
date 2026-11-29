// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	libvirtServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/libvirt"
	"github.com/alchemillahq/sylve/pkg/network/iface"
	"gorm.io/gorm"
)

type testFirewall struct {
	broken      bool
	validations int
}

func breakFirewallForTest(t *testing.T, db *gorm.DB) *testFirewall {
	t.Helper()
	if err := db.Create(&models.BasicSettings{Services: []models.AvailableService{models.Firewall}}).Error; err != nil {
		t.Fatalf("enable firewall: %v", err)
	}
	if err := db.Create(&networkModels.FirewallAdvancedSettings{}).Error; err != nil {
		t.Fatalf("seed firewall settings: %v", err)
	}
	previousRCPath := firewallRCConfPath
	firewallRCConfPath = filepath.Join(t.TempDir(), "rc.conf")
	t.Cleanup(func() { firewallRCConfPath = previousRCPath })

	firewall := &testFirewall{broken: true}
	previousRunCommand := firewallRunCommand
	firewallRunCommand = func(command string, args ...string) (string, error) {
		if command == "/sbin/pfctl" && len(args) > 0 && args[0] == "-nf" {
			firewall.validations++
			if firewall.broken {
				return "", fmt.Errorf("forced pf validation failure")
			}
		}
		if command == "/sbin/pfctl" && len(args) > 0 && args[0] == "-si" {
			return "Status: Enabled", nil
		}
		return "", nil
	}
	t.Cleanup(func() { firewallRunCommand = previousRunCommand })
	return firewall
}

type objectEditLibvirt struct {
	libvirtServiceInterfaces.LibvirtServiceInterface
	active     bool
	changes    []string
	failChange error
}

func (f *objectEditLibvirt) IsVirtualizationEnabled() bool { return true }

func (f *objectEditLibvirt) IsDomainInactive(uint) (bool, error) { return !f.active, nil }

func (f *objectEditLibvirt) FindAndChangeMAC(rid uint, from, to string) error {
	f.changes = append(f.changes, fmt.Sprintf("%d:%s>%s", rid, from, to))
	return f.failChange
}

func objectValues(t *testing.T, db *gorm.DB, id uint) []string {
	t.Helper()
	var object networkModels.Object
	if err := db.Preload("Entries").First(&object, id).Error; err != nil {
		t.Fatalf("reload object %d: %v", id, err)
	}
	values := make([]string, 0, len(object.Entries))
	for _, entry := range object.Entries {
		values = append(values, entry.Value)
	}
	return values
}

func seedSwitchForTest(t *testing.T, db *gorm.DB) uint {
	t.Helper()
	sw := networkModels.StandardSwitch{Name: "lab", BridgeName: "vm-lab", MTU: 1500, DisableIPv6: true}
	if err := db.Create(&sw).Error; err != nil {
		t.Fatalf("seed switch: %v", err)
	}
	return sw.ID
}

func seedVMMACObject(t *testing.T, db *gorm.DB) networkModels.Object {
	t.Helper()
	mac := networkModels.Object{Name: "web-mac", Type: "Mac", Entries: []networkModels.ObjectEntry{{Value: "58:9c:fc:00:00:01"}}}
	if err := db.Create(&mac).Error; err != nil {
		t.Fatalf("seed MAC object: %v", err)
	}
	vm := networkServiceTestVM{RID: 105, Name: "web"}
	if err := db.Create(&vm).Error; err != nil {
		t.Fatalf("seed VM: %v", err)
	}
	if err := db.Create(&vmModels.Network{VMID: vm.ID, MacID: &mac.ID, SwitchID: seedSwitchForTest(t, db)}).Error; err != nil {
		t.Fatalf("seed VM network: %v", err)
	}
	return mac
}

func TestEditObjectChangesAVMMACAndRevertsItWhenALaterStepFails(t *testing.T) {
	svc, db := newDHCPObjectEditServiceForTest(t)
	mac := seedVMMACObject(t, db)
	libvirt := &objectEditLibvirt{}
	svc.LibVirt = libvirt

	if err := svc.EditObject(mac.ID, mac.Name, "Mac", []string{"58:9c:fc:00:00:02"}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"105:58:9c:fc:00:00:01>58:9c:fc:00:00:02"}; !slices.Equal(libvirt.changes, want) {
		t.Fatalf("VM MAC changes = %v, want %v", libvirt.changes, want)
	}

	breakFirewallForTest(t, db)
	libvirt.changes = nil
	if err := svc.EditObject(mac.ID, mac.Name, "Mac", []string{"58:9c:fc:00:00:03"}); err == nil {
		t.Fatal("the edit succeeded although pf could not be applied")
	}
	want := []string{"105:58:9c:fc:00:00:02>58:9c:fc:00:00:03", "105:58:9c:fc:00:00:03>58:9c:fc:00:00:02"}
	if !slices.Equal(libvirt.changes, want) {
		t.Fatalf("VM MAC changes = %v, want the change and its revert %v", libvirt.changes, want)
	}
	if values := objectValues(t, db, mac.ID); !slices.Equal(values, []string{"58:9c:fc:00:00:02"}) {
		t.Fatalf("object values = %v, want the previous MAC", values)
	}
}

func TestEditObjectKeepsTheOldMACWhenTheVMCannotChange(t *testing.T) {
	svc, db := newDHCPObjectEditServiceForTest(t)
	mac := seedVMMACObject(t, db)
	libvirt := &objectEditLibvirt{failChange: errors.New("libvirt unavailable")}
	svc.LibVirt = libvirt

	if err := svc.EditObject(mac.ID, mac.Name, "Mac", []string{"58:9c:fc:00:00:02"}); !errors.Is(err, libvirt.failChange) {
		t.Fatalf("edit returned %v, want the libvirt failure", err)
	}
	if values := objectValues(t, db, mac.ID); !slices.Equal(values, []string{"58:9c:fc:00:00:01"}) {
		t.Fatalf("object values = %v, want the old MAC kept", values)
	}

	libvirt.failChange, libvirt.active, libvirt.changes = nil, true, nil
	err := svc.EditObject(mac.ID, mac.Name, "Mac", []string{"58:9c:fc:00:00:02"})
	if NetworkObjectErrorCode(err) != "network_object_active_vm_conflict" || len(libvirt.changes) != 0 {
		t.Fatalf("editing the MAC of a running VM returned %v after changes %v", err, libvirt.changes)
	}
	if values := objectValues(t, db, mac.ID); !slices.Equal(values, []string{"58:9c:fc:00:00:01"}) {
		t.Fatalf("object values = %v, want the old MAC kept", values)
	}
}

func TestEditObjectNotifiesJailsOnlyAfterTheChangeIsApplied(t *testing.T) {
	svc, db := newDHCPObjectEditServiceForTest(t)
	host := networkModels.Object{Name: "jail-ip", Type: "Host", Entries: []networkModels.ObjectEntry{{Value: "192.0.2.20"}}}
	if err := db.Create(&host).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&jailModels.Network{JailID: 7, Name: "net0", SwitchID: seedSwitchForTest(t, db), IPv4ID: &host.ID}).Error; err != nil {
		t.Fatal(err)
	}
	var notified [][]uint
	svc.OnJailObjectUpdate = func(ids []uint) { notified = append(notified, ids) }
	firewall := breakFirewallForTest(t, db)

	if err := svc.EditObject(host.ID, host.Name, "Host", []string{"192.0.2.21"}); err == nil {
		t.Fatal("the edit succeeded although pf could not be applied")
	}
	if len(notified) != 0 {
		t.Fatalf("jails were told about a change that was rolled back: %v", notified)
	}
	if values := objectValues(t, db, host.ID); !slices.Equal(values, []string{"192.0.2.20"}) {
		t.Fatalf("object values = %v, want the old address", values)
	}

	firewall.broken = false
	if err := svc.EditObject(host.ID, host.Name, "Host", []string{"192.0.2.21"}); err != nil {
		t.Fatal(err)
	}
	if len(notified) != 1 || !slices.Equal(notified[0], []uint{7}) {
		t.Fatalf("jail notifications = %v, want jail 7 once", notified)
	}
}

func TestEditObjectChecksEveryUserBeforeChangingAnything(t *testing.T) {
	svc, db := newDHCPObjectEditServiceForTest(t)
	network := networkModels.Object{Name: "lab-net", Type: "Network", Entries: []networkModels.ObjectEntry{{Value: "192.0.2.10/24"}}}
	if err := db.Create(&network).Error; err != nil {
		t.Fatal(err)
	}
	switchModel := networkModels.StandardSwitch{Name: "lab", BridgeName: "vm-lab", MTU: 1500, NetworkID: &network.ID, DisableIPv6: true}
	if err := db.Create(&switchModel).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&jailModels.Network{JailID: 7, Name: "net0", SwitchID: switchModel.ID, IPv4ID: &network.ID}).Error; err != nil {
		t.Fatal(err)
	}
	transitions := 0
	stubSyncFunctions(t, syncStubSet{
		ifaceGet: func(name string) (*iface.Interface, error) { return &iface.Interface{Name: name}, nil },
		editBridge: func(previous, desired networkModels.StandardSwitch) error {
			transitions++
			return nil
		},
	})

	err := svc.EditObject(network.ID, network.Name, "Network", []string{"192.0.2.10/24", "198.51.100.10/24"})
	if NetworkObjectErrorCode(err) != "network_object_jail_requires_one_value" {
		t.Fatalf("edit returned %v, want network_object_jail_requires_one_value", err)
	}
	if transitions != 0 {
		t.Fatal("the switch was changed before the edit was refused")
	}
	if values := objectValues(t, db, network.ID); !slices.Equal(values, []string{"192.0.2.10/24"}) {
		t.Fatalf("object values = %v, want them unchanged", values)
	}
}

func TestObjectRefreshDueToleratesTickJitter(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time {
		at := now.Add(-d)
		return &at
	}
	for _, tc := range []struct {
		name     string
		last     *time.Time
		interval uint
		want     bool
	}{
		{"never refreshed", nil, 300, true},
		{"refreshed just after the previous tick", ago(298 * time.Second), 300, true},
		{"refreshed a full interval ago", ago(300 * time.Second), 300, true},
		{"refreshed half an interval ago", ago(150 * time.Second), 300, false},
		{"longer interval", ago(300 * time.Second), 600, false},
		{"default interval", ago(299 * time.Second), 0, true},
	} {
		if got := objectRefreshDue(tc.last, tc.interval, now); got != tc.want {
			t.Errorf("%s: due = %t, want %t", tc.name, got, tc.want)
		}
	}
}

func TestObjectListReportsWhatDynamicObjectsResolveTo(t *testing.T) {
	svc, db := newDHCPObjectEditServiceForTest(t)
	previousResolver := refreshNetworkObjectFQDN
	t.Cleanup(func() { refreshNetworkObjectFQDN = previousResolver })
	refreshNetworkObjectFQDN = func(context.Context, string) ([]string, error) {
		return []string{"192.0.2.40", "198.51.100.40"}, nil
	}
	siteID, err := svc.CreateObject("site", "FQDN", []string{"example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateObject("web", "Port", []string{"80"}); err != nil {
		t.Fatal(err)
	}
	list := networkModels.Object{Name: "blocklist", Type: "List", Entries: []networkModels.ObjectEntry{{Value: "https://lists.example/block.txt"}}}
	if err := db.Create(&list).Error; err != nil {
		t.Fatal(err)
	}
	listed := make([]string, 1500)
	for i := range listed {
		listed[i] = fmt.Sprintf("10.%d.%d.1", i/256, i%256)
	}
	if err := storeListSnapshot(db, list.ID, "checksum", listed); err != nil {
		t.Fatal(err)
	}

	objects, err := svc.GetObjects()
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]*uint{}
	for _, object := range objects {
		counts[object.Name] = object.ResolvedCount
	}
	if counts["site"] == nil || *counts["site"] != 2 || counts["blocklist"] == nil || *counts["blocklist"] != 1500 || counts["web"] != nil {
		t.Fatalf("resolved counts = site %v, blocklist %v, web %v", counts["site"], counts["blocklist"], counts["web"])
	}

	values, total, err := svc.ResolvedObjectValues(list.ID)
	if err != nil || len(values) != maxResolvedObjectValues || total != 1500 || values[0] != listed[0] {
		t.Fatalf("list values = %d of %d, %v", len(values), total, err)
	}
	values, total, err = svc.ResolvedObjectValues(siteID)
	if err != nil || total != 2 || !slices.Contains(values, "198.51.100.40") {
		t.Fatalf("FQDN values = %v (%d), %v", values, total, err)
	}
	if _, _, err := svc.ResolvedObjectValues(9999); !errors.Is(err, ErrNetworkObjectNotFound) {
		t.Fatalf("missing object returned %v", err)
	}
}

func TestEditObjectKeepsSwitchPortsAndBridgeMACWhenItRollsBack(t *testing.T) {
	svc, db := newDHCPObjectEditServiceForTest(t)
	network := networkModels.Object{Name: "lab-net", Type: "Network", Entries: []networkModels.ObjectEntry{{Value: "192.0.2.10/24"}}}
	bridgeMAC := networkModels.Object{Name: "lab-mac", Type: "Mac", Entries: []networkModels.ObjectEntry{{Value: "58:9c:fc:00:00:10"}}}
	if err := db.Create(&network).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&bridgeMAC).Error; err != nil {
		t.Fatal(err)
	}
	sw := networkModels.StandardSwitch{
		Name:              "lab",
		BridgeName:        "vm-lab",
		MTU:               1500,
		NetworkID:         &network.ID,
		DisableIPv6:       true,
		BridgeMACMode:     networkModels.StandardSwitchMACModeObject,
		BridgeMACObjectID: &bridgeMAC.ID,
	}
	if err := db.Create(&sw).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&networkModels.NetworkPort{Name: "em1", SwitchID: sw.ID}).Error; err != nil {
		t.Fatal(err)
	}
	bridge := &iface.Interface{Name: "vm-lab", Ether: "58:9c:fc:00:00:10", BridgeMembers: []iface.BridgeMember{{Name: "em1"}}}
	var detached []string
	stubSyncFunctions(t, syncStubSet{
		ifaceGet: func(string) (*iface.Interface, error) { return bridge, nil },
		editBridge: func(previous, desired networkModels.StandardSwitch) error {
			if _, err := desiredStandardSwitchMAC(desired); err != nil {
				return err
			}
			removals, _ := standardSwitchMemberMutations(previous, desired, bridge)
			for _, removal := range removals {
				detached = append(detached, removal.portName)
			}
			return nil
		},
	})
	breakFirewallForTest(t, db)

	err := svc.EditObject(network.ID, network.Name, "Network", []string{"192.0.2.20/24"})
	if err == nil || strings.Contains(err.Error(), "rollback_failed") {
		t.Fatalf("edit returned %v, want the pf failure with a clean rollback", err)
	}
	if len(detached) != 0 {
		t.Fatalf("the edit detached switch ports %v", detached)
	}
}
