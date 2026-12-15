// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"errors"
	"slices"
	"testing"
)

func TestResetFirewallStates(t *testing.T) {
	for _, test := range []struct {
		name    string
		enabled bool
		output  string
		failed  error
		cleared int
		wantErr error
		calls   []string
	}{
		{name: "flushes every state", enabled: true, output: "42 states cleared\n", cleared: 42,
			calls: []string{"/sbin/pfctl -F states"}},
		{name: "unreadable count still succeeds", enabled: true, output: "", cleared: 0,
			calls: []string{"/sbin/pfctl -F states"}},
		{name: "pf failure is reported", enabled: true, failed: errors.New("no pf"),
			calls: []string{"/sbin/pfctl -F states"}},
		{name: "firewall off leaves pf alone", enabled: false, wantErr: ErrFirewallNotEnabled,
			calls: []string{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			svc, _ := newFirewallCheckService(t, test.enabled)
			calls := stubFirewallCommands(t, func(string, ...string) (string, error) {
				return test.output, test.failed
			})

			cleared, err := svc.ResetFirewallStates()
			switch {
			case test.wantErr != nil:
				if !errors.Is(err, test.wantErr) {
					t.Fatalf("err = %v, want %v", err, test.wantErr)
				}
			case test.failed != nil:
				if !errors.Is(err, test.failed) {
					t.Fatalf("err = %v, want it to wrap %v", err, test.failed)
				}
			case err != nil || cleared != test.cleared:
				t.Fatalf("cleared = %d err = %v, want %d", cleared, err, test.cleared)
			}
			if !slices.Equal(*calls, test.calls) {
				t.Fatalf("commands = %q, want %q", *calls, test.calls)
			}
		})
	}
}
