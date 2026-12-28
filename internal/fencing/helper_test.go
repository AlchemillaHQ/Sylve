// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package fencing

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/pkg/watchdog"
)

type fakeDevice struct {
	soft        []bool
	timeouts    []time.Duration
	pretimeouts []time.Duration
	preActions  []int
	softActions []int
}

func (d *fakeDevice) SetTimeout(timeout time.Duration) error {
	d.timeouts = append(d.timeouts, timeout)
	return nil
}

func (d *fakeDevice) SetPretimeout(pretimeout time.Duration) error {
	d.pretimeouts = append(d.pretimeouts, pretimeout)
	return nil
}

func (d *fakeDevice) SetPretimeoutAction(action int) error {
	d.preActions = append(d.preActions, action)
	return nil
}

func (d *fakeDevice) SetSoftTimeoutAction(action int) error {
	d.softActions = append(d.softActions, action)
	return nil
}

func (d *fakeDevice) SetSoft(enabled bool) error {
	d.soft = append(d.soft, enabled)
	return nil
}

func (d *fakeDevice) Close() error { return nil }

type fakeHost struct {
	device    *fakeDevice
	attached  map[string]bool
	loaded    []string
	watchdogd bool
	armed     bool
	sysctls   map[string]int
	boot      string
}

func (h *fakeHost) ops() hostOps {
	return hostOps{
		loadModule: func(module string) error {
			h.loaded = append(h.loaded, module)
			return nil
		},
		driverAttached:   func(driver string) bool { return h.attached[driver] },
		watchdogdRunning: func() bool { return h.watchdogd },
		watchdogArmed:    func() (bool, error) { return h.armed, nil },
		openDevice:       func() (watchdog.Device, error) { return h.device, nil },
		readInt: func(name string) (int, error) {
			value, ok := h.sysctls[name]
			if !ok {
				return 0, errors.New("unknown sysctl")
			}
			return value, nil
		},
		writeInt: func(name string, value int) error {
			h.sysctls[name] = value
			return nil
		},
		bootID:    func() (string, error) { return h.boot, nil },
		osRelease: func() string { return "16.0-CURRENT" },
	}
}

func newFakeHost() *fakeHost {
	return &fakeHost{
		device:   &fakeDevice{},
		attached: map[string]bool{},
		sysctls:  map[string]int{sysctlDebuggerOnPanic: 1, sysctlPanicRebootWait: 15},
		boot:     "boot-1",
	}
}

func newTestHelper(t *testing.T, host *fakeHost, statePath string) (*helper, *int64) {
	t.Helper()
	h := newHelper(host.ops(), statePath)
	clock := int64(1_000_000_000)
	h.now = func() int64 { return clock }
	if err := h.init(); err != nil {
		t.Fatalf("init: %v", err)
	}
	return h, &clock
}

func TestHelperSoftwareModeSetsSoftAndPanicActions(t *testing.T) {
	host := newFakeHost()
	h, _ := newTestHelper(t, host, filepath.Join(t.TempDir(), "state.json"))
	if h.state.Mode != ModeSoftware {
		t.Fatalf("mode = %s", h.state.Mode)
	}
	if len(host.device.soft) != 1 || !host.device.soft[0] {
		t.Fatalf("SETSOFT must be issued before the first pat: %v", host.device.soft)
	}
	want := watchdog.ActionPanic | watchdog.ActionLog
	if len(host.device.preActions) != 1 || host.device.preActions[0] != want {
		t.Fatalf("the soft timeout reads the pretimeout action, which must panic: %v", host.device.preActions)
	}
	if len(host.device.timeouts) != 0 {
		t.Fatal("init must not pat the watchdog")
	}
	if len(host.loaded) != len(HardwareDrivers) {
		t.Fatalf("drivers loaded = %v", host.loaded)
	}
}

func TestHelperHardwareModeSkipsSoftAndArmsPretimeout(t *testing.T) {
	host := newFakeHost()
	host.attached["ichwd"] = true
	h, _ := newTestHelper(t, host, filepath.Join(t.TempDir(), "state.json"))
	if h.state.Mode != ModeHardware || len(host.device.soft) != 0 {
		t.Fatalf("mode=%s soft=%v", h.state.Mode, host.device.soft)
	}
	response := h.handle(Request{Op: OpArm, TimeoutMs: DefaultTimeout.Milliseconds(), PatUntilNs: 5_000_000_000})
	if !response.OK {
		t.Fatal(response.Error)
	}
	if len(host.device.pretimeouts) != 1 || host.device.pretimeouts[0] != hardwarePreBefore {
		t.Fatalf("hardware mode must panic before the hardware reset: %v", host.device.pretimeouts)
	}
	if response.Status.EffectiveMs != (2 * watchdog.LegacyDuration(DefaultTimeout)).Milliseconds() {
		t.Fatalf("ichwd resets on the second expiry of the rounded timeout, effective=%d", response.Status.EffectiveMs)
	}
}

func TestHelperPatsOnlyUntilTheDeadline(t *testing.T) {
	host := newFakeHost()
	h, clock := newTestHelper(t, host, filepath.Join(t.TempDir(), "state.json"))
	if response := h.handle(Request{Op: OpArm, PatUntilNs: *clock + 3_000_000_000}); !response.OK {
		t.Fatal(response.Error)
	}
	if host.sysctls[sysctlDebuggerOnPanic] != 0 || host.sysctls[sysctlPanicRebootWait] != 0 {
		t.Fatalf("panic sysctls not set while armed: %v", host.sysctls)
	}
	armPats := len(host.device.timeouts)
	*clock += 1_000_000_000
	h.patOnce()
	*clock += 3_000_000_000
	h.patOnce()
	h.patOnce()
	if got := len(host.device.timeouts) - armPats; got != 1 {
		t.Fatalf("pats after arming = %d, want 1 (none past the deadline)", got)
	}
	if response := h.handle(Request{Op: OpPat, PatUntilNs: *clock + 2_000_000_000}); !response.OK {
		t.Fatal(response.Error)
	}
	h.patOnce()
	if got := len(host.device.timeouts) - armPats; got != 2 {
		t.Fatalf("a new deadline must resume patting, pats = %d", got)
	}
	if response := h.handle(Request{Op: OpExit}); response.OK {
		t.Fatal("the helper must not exit while armed")
	}
	if response := h.handle(Request{Op: OpDisarm}); !response.OK {
		t.Fatal(response.Error)
	}
	if last := host.device.timeouts[len(host.device.timeouts)-1]; last != 0 {
		t.Fatalf("disarm must set a zero timeout, got %s", last)
	}
	if host.sysctls[sysctlDebuggerOnPanic] != 1 || host.sysctls[sysctlPanicRebootWait] != 15 {
		t.Fatalf("panic sysctls not restored: %v", host.sysctls)
	}
	h.patOnce()
	if last := host.device.timeouts[len(host.device.timeouts)-1]; last != 0 {
		t.Fatal("a disarmed helper must not pat")
	}
}

func TestHelperRestartKeepsModeAndWaitsForADeadline(t *testing.T) {
	host := newFakeHost()
	statePath := filepath.Join(t.TempDir(), "state.json")
	first, clock := newTestHelper(t, host, statePath)
	if response := first.handle(Request{Op: OpArm, PatUntilNs: *clock + 10_000_000_000}); !response.OK {
		t.Fatal(response.Error)
	}
	host.armed = true
	host.device.soft = nil

	restarted, _ := newTestHelper(t, host, statePath)
	if restarted.state.Mode != ModeSoftware || !restarted.state.Armed {
		t.Fatalf("restarted helper lost its state: %+v", restarted.state)
	}
	if len(host.device.soft) != 0 {
		t.Fatal("SETSOFT is only accepted while disarmed; a restarted helper must not repeat it")
	}
	pats := len(host.device.timeouts)
	restarted.patOnce()
	if len(host.device.timeouts) != pats {
		t.Fatal("a restarted helper must not pat until Sylve sends a deadline")
	}
	if restarted.state.SavedDebuggerOnPanic == nil || *restarted.state.SavedDebuggerOnPanic != 1 {
		t.Fatal("the original panic sysctls must survive a helper restart")
	}
}

func TestHelperReportsConflicts(t *testing.T) {
	host := newFakeHost()
	host.watchdogd = true
	h, _ := newTestHelper(t, host, filepath.Join(t.TempDir(), "state.json"))
	if h.state.Mode != ModeNone || h.state.Reason != ReasonWatchdogdRunning {
		t.Fatalf("watchdogd conflict not reported: %+v", h.state)
	}
	if response := h.handle(Request{Op: OpArm, PatUntilNs: 1}); response.OK {
		t.Fatal("arming must fail without a usable watchdog")
	}

	other := newFakeHost()
	other.armed = true
	h, _ = newTestHelper(t, other, filepath.Join(t.TempDir(), "state.json"))
	if h.state.Mode != ModeNone || h.state.Reason != ReasonWatchdogInUse {
		t.Fatalf("a watchdog armed by someone else must be reported: %+v", h.state)
	}
	if len(other.device.soft) != 0 {
		t.Fatal("SETSOFT must not be tried on an armed watchdog")
	}
}

func TestEffectiveTimeout(t *testing.T) {
	legacy := watchdog.LegacyDuration(DefaultTimeout)
	if legacy != time.Duration(1<<34) {
		t.Fatalf("17 s must round to 2^34 ns for legacy drivers, got %s", legacy)
	}
	cases := []struct {
		mode    string
		drivers []string
		want    time.Duration
	}{
		{ModeSoftware, nil, DefaultTimeout},
		{ModeHardware, []string{"ipmi"}, legacy + ipmiLatency},
		{ModeHardware, []string{"ipmi", "ichwd"}, 2 * legacy},
		{ModeNone, nil, 0},
	}
	for _, test := range cases {
		if got := EffectiveTimeout(test.mode, test.drivers, DefaultTimeout); got != test.want {
			t.Fatalf("%s %v: effective = %s, want %s", test.mode, test.drivers, got, test.want)
		}
	}
	if got := watchdog.ToSbintime(17 * time.Second); got != 17<<32 {
		t.Fatalf("sbintime(17s) = %d", got)
	}
}
