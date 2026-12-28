// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package watchdog

import (
	"fmt"
	"math/bits"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const DevicePath = "/dev/fido"

const (
	ioctlSetTimeout          = 0x80085735
	ioctlSetPretimeout       = 0x80085739
	ioctlSetPretimeoutAction = 0x80045730
	ioctlSetSoft             = 0x80045731
	ioctlSetSoftTimeoutAct   = 0x80045732
)

const (
	ActionPanic = 0x01
	ActionLog   = 0x04
)

type Device interface {
	SetTimeout(time.Duration) error
	SetPretimeout(time.Duration) error
	SetPretimeoutAction(int) error
	SetSoftTimeoutAction(int) error
	SetSoft(bool) error
	Close() error
}

type device struct {
	file *os.File
}

func Open() (Device, error) {
	file, err := os.OpenFile(DevicePath, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	return &device{file: file}, nil
}

func ToSbintime(d time.Duration) int64 {
	if d <= 0 {
		return 0
	}
	seconds := int64(d / time.Second)
	rest := uint64(d % time.Second)
	hi, lo := bits.Mul64(rest, 1<<32)
	fraction, _ := bits.Div64(hi, lo, uint64(time.Second))
	return seconds<<32 | int64(fraction)
}

func LegacyDuration(d time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}
	return time.Duration(uint64(1) << bits.Len64(uint64(d)))
}

func (d *device) ioctl(request uintptr, arg unsafe.Pointer) error {
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, d.file.Fd(), request, uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}

func (d *device) setSbt(request uintptr, value time.Duration) error {
	sbt := ToSbintime(value)
	return d.ioctl(request, unsafe.Pointer(&sbt))
}

func (d *device) setInt(request uintptr, value int32) error {
	return d.ioctl(request, unsafe.Pointer(&value))
}

func (d *device) SetTimeout(timeout time.Duration) error {
	if err := d.setSbt(ioctlSetTimeout, timeout); err != nil {
		return fmt.Errorf("watchdog_set_timeout_failed: %w", err)
	}
	return nil
}

func (d *device) SetPretimeout(pretimeout time.Duration) error {
	if err := d.setSbt(ioctlSetPretimeout, pretimeout); err != nil {
		return fmt.Errorf("watchdog_set_pretimeout_failed: %w", err)
	}
	return nil
}

func (d *device) SetPretimeoutAction(action int) error {
	if err := d.setInt(ioctlSetPretimeoutAction, int32(action)); err != nil {
		return fmt.Errorf("watchdog_set_pretimeout_action_failed: %w", err)
	}
	return nil
}

func (d *device) SetSoftTimeoutAction(action int) error {
	if err := d.setInt(ioctlSetSoftTimeoutAct, int32(action)); err != nil {
		return fmt.Errorf("watchdog_set_soft_timeout_action_failed: %w", err)
	}
	return nil
}

func (d *device) SetSoft(enabled bool) error {
	value := int32(0)
	if enabled {
		value = 1
	}
	if err := d.setInt(ioctlSetSoft, value); err != nil {
		return fmt.Errorf("watchdog_set_soft_failed: %w", err)
	}
	return nil
}

func (d *device) Close() error {
	if d == nil || d.file == nil {
		return nil
	}
	return d.file.Close()
}

func Armed() (bool, error) {
	value, err := unix.SysctlUint32("hw.watchdog.wd_last_u")
	if err != nil {
		return false, err
	}
	return value != 0, nil
}
