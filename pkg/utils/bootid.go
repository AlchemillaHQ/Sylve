// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package utils

import (
	"encoding/hex"
	"fmt"

	"golang.org/x/sys/unix"
)

func HostBootID() (string, error) {
	if id, err := unix.SysctlRaw("kern.boot_id"); err == nil && len(id) > 0 {
		return hex.EncodeToString(id), nil
	}
	boot, err := unix.SysctlTimeval("kern.boottime")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("boottime:%d", boot.Sec), nil
}
