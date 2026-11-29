// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package iscsi

import (
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	iscsiModels "github.com/alchemillahq/sylve/internal/db/models/iscsi"
)

func TestSavedExtraTargetConfigReadsWithoutWaitingForChanges(t *testing.T) {
	svc := newTargetTestService(t)
	if text, err := svc.SavedExtraTargetConfig(); err != nil || text != "" {
		t.Fatalf("SavedExtraTargetConfig before any save = %q, %v; want an empty text", text, err)
	}
	var rows int64
	if err := svc.DB.Model(&iscsiModels.ISCSISettings{}).Count(&rows).Error; err != nil || rows != 0 {
		t.Fatalf("reading the saved text created %d settings rows, %v", rows, err)
	}
	extra := `portal-group user { listen 127.0.0.1:49222 } target iqn.extra { portal-group user }`
	if _, err := svc.SetExtraTargetConfig(&extra); err != nil {
		t.Fatal(err)
	}

	svc.mutationMu.Lock()
	defer svc.mutationMu.Unlock()
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		text, err := svc.SavedExtraTargetConfig()
		done <- result{text, err}
	}()
	select {
	case got := <-done:
		if got.err != nil || got.text != extra {
			t.Fatalf("SavedExtraTargetConfig = %q, %v; want the saved text", got.text, got.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("reading the saved text waited for a running change")
	}
}

func TestConfigStatusSaysWhetherCtldIsRunning(t *testing.T) {
	svc := newTargetTestService(t)
	if err := svc.CreateTarget("iqn.2026-11.example:disk", "", "None", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	reason := func(config *iscsiModels.ISCSIConfig) string {
		if config.ReasonCode == nil {
			return ""
		}
		return *config.ReasonCode
	}
	config, err := svc.GetConfig()
	if err != nil || config.ApplyStatus != "checked" || reason(config) != "" {
		t.Fatalf("a running target service reported %+v, %v", config, err)
	}

	if _, err := svc.runtime.run(t.Context(), "", "/usr/sbin/service", "ctld", "onestop"); err != nil {
		t.Fatal(err)
	}
	config, err = svc.GetConfig()
	if err != nil || config.ApplyStatus != "pending" || reason(config) != "target_service_stopped" {
		t.Fatalf("a stopped ctld reported %s (%s), %v; want pending with target_service_stopped", config.ApplyStatus, reason(config), err)
	}

	if _, err := svc.runtime.run(t.Context(), "", "/usr/sbin/service", "ctld", "onestart"); err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.Model(&models.BasicSettings{}).Where("1 = 1").Update("services", "[]").Error; err != nil {
		t.Fatal(err)
	}
	config, err = svc.GetConfig()
	if err != nil || config.ApplyStatus != "pending" || reason(config) != "target_stop_pending" {
		t.Fatalf("ctld running with iSCSI off reported %s (%s), %v; want pending with target_stop_pending", config.ApplyStatus, reason(config), err)
	}
}
