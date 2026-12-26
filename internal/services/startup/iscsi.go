// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package startup

import (
	"context"
	"errors"
	"time"

	"github.com/alchemillahq/sylve/pkg/utils"
)

func ensureISCSIInitiatorDaemon(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, err := utils.RunCommandWithInputContext(ctx, "", "/usr/sbin/service", "iscsid", "onestatus"); err == nil {
		return nil
	}
	if _, err := utils.RunCommandWithInputContext(ctx, "", "/usr/sbin/service", "iscsid", "onestart"); err != nil {
		return errors.New("failed_to_start_initiator_service")
	}
	return nil
}
