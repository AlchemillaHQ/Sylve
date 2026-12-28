// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package fencing

import (
	"time"

	"github.com/alchemillahq/sylve/pkg/watchdog"
	"golang.org/x/sys/unix"
)

const (
	ModeSoftware = "software"
	ModeHardware = "hardware"
	ModeNone     = "none"
)

const (
	OpStatus = "status"
	OpArm    = "arm"
	OpPat    = "pat"
	OpDisarm = "disarm"
	OpExit   = "exit"
)

const (
	ReasonWatchdogdRunning = "watchdogd_running"
	ReasonWatchdogInUse    = "watchdog_in_use"
	ReasonDeviceMissing    = "watchdog_device_missing"
	ReasonSetSoftFailed    = "watchdog_soft_mode_failed"
	ReasonActionFailed     = "watchdog_panic_action_failed"
)

const (
	DefaultTimeout    = 17 * time.Second
	hardwarePreBefore = 4 * time.Second
	patInterval       = time.Second
	ipmiLatency       = 2 * time.Second
)

var driverMultipliers = map[string]int{
	"ichwd":   2,
	"amdsbwd": 2,
	"wdatwd":  2,
	"ipmi":    1,
}

var HardwareDrivers = []string{"ichwd", "amdsbwd", "wdatwd", "ipmi"}

type Request struct {
	Op         string `json:"op"`
	TimeoutMs  int64  `json:"timeoutMs,omitempty"`
	PatUntilNs int64  `json:"patUntilNs,omitempty"`
	Test       bool   `json:"test,omitempty"`
}

type Status struct {
	PID             int      `json:"pid"`
	BootID          string   `json:"bootId"`
	Mode            string   `json:"mode"`
	Drivers         []string `json:"drivers"`
	Reason          string   `json:"reason,omitempty"`
	Armed           bool     `json:"armed"`
	Test            bool     `json:"test,omitempty"`
	TimeoutMs       int64    `json:"timeoutMs"`
	EffectiveMs     int64    `json:"effectiveMs"`
	PatUntilNs      int64    `json:"patUntilNs"`
	LastPatNs       int64    `json:"lastPatNs"`
	NowNs           int64    `json:"nowNs"`
	Memlocked       bool     `json:"memlocked"`
	DebuggerOnPanic int      `json:"debuggerOnPanic"`
	PanicRebootWait int      `json:"panicRebootWait"`
	LastError       string   `json:"lastError,omitempty"`
}

type Response struct {
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Status Status `json:"status"`
}

func MonotonicNow() int64 {
	var ts unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_MONOTONIC, &ts); err != nil {
		return 0
	}
	return ts.Nano()
}

func MonotonicDeadline(deadline time.Time) int64 {
	if deadline.IsZero() {
		return 0
	}
	return MonotonicNow() + time.Until(deadline).Nanoseconds()
}

func EffectiveTimeout(mode string, drivers []string, timeout time.Duration) time.Duration {
	switch mode {
	case ModeSoftware:
		return timeout
	case ModeHardware:
		effective := timeout - hardwarePreBefore
		legacy := watchdog.LegacyDuration(timeout)
		for _, driver := range drivers {
			multiplier, ok := driverMultipliers[driver]
			if !ok {
				multiplier = 2
			}
			candidate := legacy * time.Duration(multiplier)
			if driver == "ipmi" {
				candidate += ipmiLatency
			}
			effective = max(effective, candidate)
		}
		return effective
	default:
		return 0
	}
}
