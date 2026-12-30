// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package fencing

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/alchemillahq/sylve/pkg/utils"
	"github.com/alchemillahq/sylve/pkg/utils/sysctl"
	"github.com/alchemillahq/sylve/pkg/watchdog"
	"golang.org/x/sys/unix"
)

type hostOps struct {
	loadModule       func(string) error
	driverAttached   func(string) bool
	watchdogdRunning func() bool
	watchdogArmed    func() (bool, error)
	openDevice       func() (watchdog.Device, error)
	readInt          func(string) (int, error)
	writeInt         func(string, int) error
	bootID           func() (string, error)
	osRelease        func() string
}

func runQuiet(name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Run()
}

func defaultHostOps() hostOps {
	return hostOps{
		loadModule: func(module string) error {
			return runQuiet("/sbin/kldload", "-n", module)
		},
		driverAttached: func(driver string) bool {
			value, err := unix.Sysctl("dev." + driver + ".0.%driver")
			return err == nil && strings.TrimSpace(value) == driver
		},
		watchdogdRunning: WatchdogdRunning,
		watchdogArmed:    watchdog.Armed,
		openDevice:       watchdog.Open,
		readInt: func(name string) (int, error) {
			value, err := unix.SysctlUint32(name)
			return int(int32(value)), err
		},
		writeInt: func(name string, value int) error {
			return sysctl.SetInt32(name, int32(value))
		},
		bootID:    utils.HostBootID,
		osRelease: OSRelease,
	}
}

func WatchdogdRunning() bool {
	return runQuiet("/bin/pgrep", "-x", "watchdogd") == nil
}

func OSRelease() string {
	value, err := unix.Sysctl("kern.osrelease")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(value)
}

func OSBranch(release string) int {
	major, _, _ := strings.Cut(strings.TrimSpace(release), ".")
	value, err := strconv.Atoi(major)
	if err != nil {
		return 0
	}
	return value
}

func detectDrivers(ops hostOps) []string {
	drivers := make([]string, 0, len(HardwareDrivers))
	for _, driver := range HardwareDrivers {
		_ = ops.loadModule(driver)
		if ops.driverAttached(driver) {
			drivers = append(drivers, driver)
		}
	}
	return drivers
}
