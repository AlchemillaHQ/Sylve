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
	"os"
	"testing"
)

func rebootedTargetRecoveryForTest(t *testing.T, override func(command string, args []string) (string, error, bool)) (*Service, *fakeTargetRuntime, *int) {
	t.Helper()
	svc, fixture, state, before := newFailedTargetStartForTest(t)
	saveFailedTargetStartForTest(t, svc, state, before)
	run := svc.runtime.run
	removals := 0
	svc.runtime.run = func(ctx context.Context, input, command string, args ...string) (string, error) {
		if command == "/usr/sbin/ctladm" && args[0] == "port" {
			removals++
		}
		if command == "/sbin/sysctl" {
			return "a later boot", nil
		}
		if override != nil {
			if out, err, ok := override(command, args); ok {
				return out, err
			}
		}
		return run(ctx, input, command, args...)
	}
	return svc, fixture, &removals
}

func TestTargetRecoveryClearsARecordThatARebootLeftStale(t *testing.T) {
	svc, fixture, removals := rebootedTargetRecoveryForTest(t, nil)
	fixture.live = nil
	if err := svc.recoverTargetPorts(t.Context()); err != nil || *removals != 0 {
		t.Fatalf("recovery after a reboot returned %v with %d removals; want the stale record cleared", err, *removals)
	}
	if _, err := os.Stat(svc.targetRecoveryPath()); !os.IsNotExist(err) {
		t.Fatal("a recovery record from an earlier boot was kept although nothing it describes exists")
	}
}

func TestTargetRecoveryKeepsEvidenceThatOutlivedABootChange(t *testing.T) {
	for _, tc := range []struct {
		name     string
		live     bool
		override func(command string, args []string) (string, error, bool)
	}{
		{name: "recorded ports remain", live: true, override: func(command string, args []string) (string, error, bool) {
			if command == "/usr/sbin/ctladm" && args[0] == "devlist" {
				return "<ctllunlist/>", nil, true
			}
			return "", nil, false
		}},
		{name: "a named LUN remains", live: true, override: func(command string, args []string) (string, error, bool) {
			if command == "/usr/sbin/ctladm" && args[0] == "portlist" {
				return "<ctlportlist/>", nil, true
			}
			return "", nil, false
		}},
		{name: "ctld is running", override: func(command string, _ []string) (string, error, bool) {
			if command == "/bin/pgrep" {
				return "23942", nil, true
			}
			return "", nil, false
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, fixture, removals := rebootedTargetRecoveryForTest(t, tc.override)
			if !tc.live {
				fixture.live = nil
			}
			if err := svc.recoverTargetPorts(t.Context()); err == nil || *removals != 0 {
				t.Fatalf("recovery returned %v with %d removals; want it refused", err, *removals)
			}
			if _, err := os.Stat(svc.targetRecoveryPath()); err != nil {
				t.Fatal("recovery discarded evidence of objects that may still exist")
			}
		})
	}
}
