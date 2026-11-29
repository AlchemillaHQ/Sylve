// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package iscsi

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	iscsiModels "github.com/alchemillahq/sylve/internal/db/models/iscsi"
)

func countReloads(svc *Service) *int {
	reloads := 0
	run := svc.runtime.run
	svc.runtime.run = func(ctx context.Context, input, command string, args ...string) (string, error) {
		if command == "/usr/sbin/service" && len(args) == 2 && args[0] == "ctld" && (args[1] == "onestart" || args[1] == "onereload") {
			reloads++
		}
		return run(ctx, input, command, args...)
	}
	return &reloads
}

func missingBacking(svc *Service, missing ...string) {
	stat := svc.backingStat
	svc.backingStat = func(path string) (os.FileInfo, error) {
		for _, zvol := range missing {
			if path == "/dev/zvol/"+zvol {
				return nil, os.ErrNotExist
			}
		}
		return stat(path)
	}
}

func TestTargetNamesAreSavedLowercaseAndUniqueIgnoringCase(t *testing.T) {
	svc := newTargetTestService(t)
	if err := svc.CreateTarget("IQN.2026-01.Example:Disk", "", "None", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	var saved iscsiModels.ISCSITarget
	if err := svc.DB.First(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if saved.TargetName != "iqn.2026-01.example:disk" {
		t.Fatalf("saved name = %q; want it in lowercase", saved.TargetName)
	}
	if err := svc.CreateTarget("iqn.2026-01.example:DISK", "", "None", "", "", "", ""); !errors.Is(err, ErrConflict) || err.Error() != "target_with_name_exists" {
		t.Fatalf("a name differing only in case returned %v; want target_with_name_exists", err)
	}
	if err := svc.DB.Create(&iscsiModels.ISCSITarget{TargetName: "IQN.2026-01.Example:Legacy", AuthMethod: "None"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.CreateTarget("iqn.2026-01.example:legacy", "", "None", "", "", "", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("a name matching a mixed-case saved name returned %v; want a conflict", err)
	}
	config, err := svc.GenerateTargetConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(config, `target "iqn.2026-01.example:legacy"`) || strings.Contains(config, "Legacy") {
		t.Fatalf("ctl.conf does not use the lowercase name ctld uses:\n%s", config)
	}
}

func TestDeleteTargetSeesSessionsOfMixedCaseNames(t *testing.T) {
	svc := newTargetTestService(t)
	target := iscsiModels.ISCSITarget{TargetName: "IQN.2026-01.Example:Active", AuthMethod: "None"}
	if err := svc.DB.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	svc.runtime.run = func(_ context.Context, _, command string, args ...string) (string, error) {
		return "<ctlislist><connection><initiator>iqn.client</initiator><target>iqn.2026-01.example:active</target></connection></ctlislist>", nil
	}
	if err := svc.DeleteTarget(target.ID); !errors.Is(err, ErrConflict) || err.Error() != "target_has_active_connections" {
		t.Fatalf("deleting a mixed-case target with a session returned %v; want target_has_active_connections", err)
	}
}

func TestSaveTargetAppliesPortalsAndLUNsInOneChange(t *testing.T) {
	svc := newTargetTestService(t)
	reloads := countReloads(svc)
	portals := []iscsiModels.ISCSITargetPortal{{Address: "192.0.2.10"}}
	luns := []iscsiModels.ISCSITargetLUN{{LUNNumber: 0, ZVol: "tank/vol0"}, {LUNNumber: 1, ZVol: "tank/vol1"}}
	if err := svc.SaveTarget(0, TargetInput{TargetName: "iqn.2026-01.example:disk", Portals: &portals, LUNs: &luns}); err != nil {
		t.Fatal(err)
	}
	if *reloads != 1 {
		t.Fatalf("creating a target with portals and LUNs reloaded ctld %d times; want once", *reloads)
	}
	targets, err := svc.GetTargets()
	if err != nil || len(targets) != 1 || len(targets[0].Portals) != 1 || targets[0].Portals[0].Port != 3260 || len(targets[0].LUNs) != 2 {
		t.Fatalf("saved targets = %+v, %v; want one target with one portal on 3260 and two LUNs", targets, err)
	}
	created := targets[0]
	keptPortal := created.Portals[0].ID
	var keptLUN uint
	for _, lun := range created.LUNs {
		if lun.ZVol == "tank/vol1" {
			keptLUN = lun.ID
		}
	}

	*reloads = 0
	portals = []iscsiModels.ISCSITargetPortal{{Address: "192.0.2.10", Port: 3260}, {Address: "192.0.2.11", Port: 3260}}
	luns = []iscsiModels.ISCSITargetLUN{{LUNNumber: 1, ZVol: "tank/vol1"}, {LUNNumber: 2, ZVol: "tank/vol2"}}
	if err := svc.SaveTarget(created.ID, TargetInput{TargetName: created.TargetName, Alias: "Disks", Portals: &portals, LUNs: &luns}); err != nil {
		t.Fatal(err)
	}
	if *reloads != 1 {
		t.Fatalf("updating portals and LUNs reloaded ctld %d times; want once", *reloads)
	}
	targets, _ = svc.GetTargets()
	updated := targets[0]
	if len(updated.Portals) != 2 || len(updated.LUNs) != 2 || updated.Alias != "Disks" {
		t.Fatalf("updated target = %+v; want two portals, two LUNs and the new alias", updated)
	}
	for _, portal := range updated.Portals {
		if portal.Address == "192.0.2.10" && portal.ID != keptPortal {
			t.Fatal("an unchanged portal was recreated")
		}
	}
	for _, lun := range updated.LUNs {
		if lun.ZVol == "tank/vol0" {
			t.Fatal("a removed LUN is still saved")
		}
		if lun.ZVol == "tank/vol1" && lun.ID != keptLUN {
			t.Fatal("an unchanged LUN was recreated")
		}
	}

	if err := svc.UpdateTarget(created.ID, created.TargetName, "Renamed", "None", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	targets, _ = svc.GetTargets()
	if len(targets[0].Portals) != 2 || len(targets[0].LUNs) != 2 {
		t.Fatal("an update without portals or LUNs dropped them")
	}
}

func TestSaveTargetChecksPortalsAndLUNsBeforeCommitting(t *testing.T) {
	svc := newTargetTestService(t)
	other := iscsiModels.ISCSITarget{TargetName: "iqn.2026-01.example:other", AuthMethod: "None"}
	if err := svc.DB.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.Create(&iscsiModels.ISCSITargetLUN{TargetID: other.ID, LUNNumber: 0, ZVol: "tank/taken"}).Error; err != nil {
		t.Fatal(err)
	}
	target := iscsiModels.ISCSITarget{TargetName: "iqn.2026-01.example:disk", Alias: "Before", AuthMethod: "None"}
	if err := svc.DB.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	missingBacking(svc, "tank/gone")
	for _, tc := range []struct {
		name    string
		portals []iscsiModels.ISCSITargetPortal
		luns    []iscsiModels.ISCSITargetLUN
		want    string
	}{
		{"duplicate portals", []iscsiModels.ISCSITargetPortal{{Address: "192.0.2.10"}, {Address: "192.0.2.10", Port: 3260}}, nil, "portal_already_exists"},
		{"bad portal", []iscsiModels.ISCSITargetPortal{{Address: "storage.example"}}, nil, "portal_address_must_be_an_ip_address"},
		{"duplicate LUN numbers", nil, []iscsiModels.ISCSITargetLUN{{LUNNumber: 0, ZVol: "tank/a"}, {LUNNumber: 0, ZVol: "tank/b"}}, "lun_number_already_in_use"},
		{"duplicate volumes", nil, []iscsiModels.ISCSITargetLUN{{LUNNumber: 0, ZVol: "tank/a"}, {LUNNumber: 1, ZVol: "tank/a"}}, "zvol_already_in_use"},
		{"volume of another target", nil, []iscsiModels.ISCSITargetLUN{{LUNNumber: 0, ZVol: "tank/taken"}}, "zvol_already_in_use"},
		{"LUN number out of range", nil, []iscsiModels.ISCSITargetLUN{{LUNNumber: 1024, ZVol: "tank/a"}}, "lun_number_must_be_between_0_and_1023"},
		{"missing volume", nil, []iscsiModels.ISCSITargetLUN{{LUNNumber: 0, ZVol: "tank/gone"}}, "zvol_backing_not_available"},
	} {
		input := TargetInput{TargetName: target.TargetName, Alias: "After"}
		if tc.portals != nil {
			input.Portals = &tc.portals
		}
		if tc.luns != nil {
			input.LUNs = &tc.luns
		}
		if err := svc.SaveTarget(target.ID, input); err == nil || err.Error() != tc.want {
			t.Errorf("%s: SaveTarget returned %v; want %s", tc.name, err, tc.want)
		}
	}
	var saved iscsiModels.ISCSITarget
	if err := svc.DB.Preload("Portals").Preload("LUNs").First(&saved, target.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Alias != "Before" || len(saved.Portals) != 0 || len(saved.LUNs) != 0 {
		t.Fatalf("a rejected save changed the target: %+v", saved)
	}
}

func TestSaveTargetKeepsAMissingVolumeItAlreadyHas(t *testing.T) {
	svc := newTargetTestService(t)
	target := iscsiModels.ISCSITarget{TargetName: "iqn.2026-01.example:disk", AuthMethod: "None"}
	if err := svc.DB.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.Create(&iscsiModels.ISCSITargetLUN{TargetID: target.ID, LUNNumber: 0, ZVol: "tank/gone"}).Error; err != nil {
		t.Fatal(err)
	}
	missingBacking(svc, "tank/gone")
	luns := []iscsiModels.ISCSITargetLUN{{LUNNumber: 0, ZVol: "tank/gone"}}
	err := svc.SaveTarget(target.ID, TargetInput{TargetName: target.TargetName, Alias: "Kept", LUNs: &luns})
	if !errors.Is(err, ErrApplyFailed) {
		t.Fatalf("saving a target whose volume is gone returned %v; want it saved but not applied", err)
	}
	var saved iscsiModels.ISCSITarget
	if err := svc.DB.First(&saved, target.ID).Error; err != nil || saved.Alias != "Kept" {
		t.Fatalf("the change was not saved: %+v, %v", saved, err)
	}
}

func TestTargetViewsReportLUNAvailability(t *testing.T) {
	svc := newTargetTestService(t)
	target := iscsiModels.ISCSITarget{TargetName: "iqn.2026-01.example:disk", AuthMethod: "None"}
	if err := svc.DB.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	for number, zvol := range []string{"tank/here", "tank/gone"} {
		if err := svc.DB.Create(&iscsiModels.ISCSITargetLUN{TargetID: target.ID, LUNNumber: number, ZVol: zvol}).Error; err != nil {
			t.Fatal(err)
		}
	}
	missingBacking(svc, "tank/gone")
	views, err := svc.TargetViews()
	if err != nil || len(views) != 1 || len(views[0].LUNs) != 2 {
		t.Fatalf("TargetViews returned %+v, %v", views, err)
	}
	for _, lun := range views[0].LUNs {
		if lun.Available != (lun.ZVol == "tank/here") {
			t.Errorf("LUN on %s available = %t", lun.ZVol, lun.Available)
		}
	}
	encoded, err := json.Marshal(views[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(encoded), `"luns"`) != 1 || !strings.Contains(string(encoded), `"available":false`) {
		t.Fatalf("the view does not encode one luns list with availability: %s", encoded)
	}
}

func TestSaveTargetPortalsCannotCollideWithExtraConfig(t *testing.T) {
	svc := newTargetTestService(t)
	extra := `portal-group reserved { listen 127.0.0.1:49222 } target iqn.user { portal-group reserved }`
	if _, err := svc.SetExtraTargetConfig(&extra); err != nil {
		t.Fatal(err)
	}
	portals := []iscsiModels.ISCSITargetPortal{{Address: "127.0.0.1", Port: 49222}}
	if err := svc.SaveTarget(0, TargetInput{TargetName: "iqn.managed", Portals: &portals}); !errors.Is(err, ErrConflict) {
		t.Fatalf("a new target on a listener reserved by the extra config returned %v; want a conflict", err)
	}
	if err := svc.CreateTarget("iqn.managed", "", "None", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	var target iscsiModels.ISCSITarget
	if err := svc.DB.First(&target).Error; err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(svc.targetPath())
	if err := svc.SaveTarget(target.ID, TargetInput{TargetName: target.TargetName, Portals: &portals}); !errors.Is(err, ErrConflict) {
		t.Fatalf("moving a target onto a reserved listener returned %v; want a conflict", err)
	}
	after, _ := os.ReadFile(svc.targetPath())
	var count int64
	svc.DB.Model(&iscsiModels.ISCSITargetPortal{}).Count(&count)
	if count != 0 || string(after) != string(before) {
		t.Fatal("a rejected save changed the database or ctl.conf")
	}
}
