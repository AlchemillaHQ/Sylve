// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alchemillahq/sylve/internal/db/models"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	infoModels "github.com/alchemillahq/sylve/internal/db/models/info"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	"github.com/alchemillahq/sylve/internal/testutil"
	"gorm.io/gorm"
)

type networkServiceTestVM struct {
	ID   uint `gorm:"primaryKey"`
	RID  uint `gorm:"column:rid"`
	Name string
}

func (networkServiceTestVM) TableName() string { return "vms" }

type networkServiceTestJail struct {
	ID   uint `gorm:"primaryKey"`
	CTID uint `gorm:"column:ct_id"`
	Name string
}

func (networkServiceTestJail) TableName() string { return "jails" }

func newNetworkServiceTestDB(t *testing.T, migrateModels ...any) *gorm.DB {
	models := append([]any{}, migrateModels...)
	models = append(models,
		&networkServiceTestVM{},
		&vmModels.Network{},
		&networkServiceTestJail{},
		&jailModels.Network{},
		&containerModels.Network{},
		&networkModels.StandardSwitch{},
		&networkModels.StandardSwitchAddress{},
		&networkModels.HostInterfaceL3{},
		&networkModels.HostInterfaceL3Address{},
		&networkModels.PendingApply{},
		&networkModels.ObjectListSnapshot{},
		&infoModels.FirewallRuleDelta{},
		&infoModels.FirewallRuleCounterTotal{},
	)
	return testutil.NewSQLiteTestDB(t, models...)
}

func TestMain(m *testing.M) {
	root, err := os.MkdirTemp("", "sylve-network-test-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	useFirewallFiles(root)
	run := firewallRunCommand
	firewallRunCommand = func(command string, args ...string) (string, error) {
		if !readOnlyFirewallCommand(command, args) {
			return "", fmt.Errorf("unstubbed host change in test: %s %s", command, strings.Join(args, " "))
		}
		return run(command, args...)
	}
	code := m.Run()
	_ = os.RemoveAll(root)
	os.Exit(code)
}

func useFirewallFiles(root string) {
	pfMainConfPath = filepath.Join(root, "pf.conf")
	pfBackupConfPath = filepath.Join(root, "pf.conf.pre-sylve")
	pfSylveDir = filepath.Join(root, "pf.sylve")
	pfObjectTablesPath = filepath.Join(pfSylveDir, "object-tables.conf")
	pfObjectTableEntriesDir = filepath.Join(pfSylveDir, "entries")
	pfNatRulesPath = filepath.Join(pfSylveDir, "nat-rules.conf")
	pfTrafficRulesPath = filepath.Join(pfSylveDir, "traffic-rules.conf")
	firewallRCConfPath = filepath.Join(root, "rc.conf")
}

func sandboxFirewallFiles(t *testing.T) {
	t.Helper()
	previous := []string{pfMainConfPath, pfBackupConfPath, pfSylveDir, pfObjectTablesPath,
		pfObjectTableEntriesDir, pfNatRulesPath, pfTrafficRulesPath, firewallRCConfPath}
	t.Cleanup(func() {
		pfMainConfPath, pfBackupConfPath, pfSylveDir, pfObjectTablesPath = previous[0], previous[1], previous[2], previous[3]
		pfObjectTableEntriesDir, pfNatRulesPath, pfTrafficRulesPath, firewallRCConfPath = previous[4], previous[5], previous[6], previous[7]
	})
	useFirewallFiles(t.TempDir())
}

func readOnlyFirewallCommand(command string, args []string) bool {
	switch command {
	case "/sbin/kldstat":
		return true
	case "/sbin/sysctl":
		return len(args) == 2 && args[0] == "-n"
	case "/sbin/ifconfig":
		return len(args) == 1
	case "/sbin/route":
		return len(args) > 1 && args[0] == "-n" && args[1] == "get"
	case "/sbin/pfctl":
		switch {
		case len(args) == 0:
			return false
		case args[0] == "-nf" || args[0] == "-si" || args[0] == "-s":
			return true
		case args[0] == "-q":
			return len(args) == 2 && strings.HasPrefix(args[1], "-s")
		case args[0] == "-t":
			return len(args) == 4 && args[2] == "-T" && args[3] == "show"
		case args[0] == "-a":
			return len(args) == 3 && strings.HasPrefix(args[2], "-vvs")
		}
	}
	return false
}

func seedFirewallBaseline(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.AutoMigrate(&models.BasicSettings{}, &networkModels.FirewallAdvancedSettings{},
		&networkModels.FirewallTrafficRule{}, &networkModels.FirewallNATRule{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&networkModels.FirewallAdvancedSettings{}).Error; err != nil {
		t.Fatal(err)
	}
}

func newNetworkServiceForTest(t *testing.T, migrateModels ...any) (*Service, *gorm.DB) {
	t.Helper()

	db := newNetworkServiceTestDB(t, migrateModels...)
	t.Cleanup(SetPFDevicePathForTest(filepath.Join(t.TempDir(), "pf")))
	previousFIBCount := getNetFIBCountFunc
	getNetFIBCountFunc = func() (int64, error) { return 8, nil }
	t.Cleanup(func() { getNetFIBCountFunc = previousFIBCount })
	return &Service{
		DB:                    db,
		TelemetryDB:           db,
		firewallTelemetry:     newFirewallTelemetryRuntime(),
		wireGuardUDPPortInUse: func(int) bool { return false },
	}, db
}

func seedFilteredStandardSwitchInterface(t *testing.T) *Service {
	t.Helper()

	svc, db := newNetworkServiceForTest(t, &networkModels.StandardSwitch{})
	switches := []networkModels.StandardSwitch{
		{Name: "filtered", BridgeName: "vm-filtered", VLANFiltering: true},
		{Name: "ordinary", BridgeName: "vm-ordinary", VLANFiltering: false},
	}
	if err := db.Create(&switches).Error; err != nil {
		t.Fatalf("seed Standard Switches: %v", err)
	}
	return svc
}
