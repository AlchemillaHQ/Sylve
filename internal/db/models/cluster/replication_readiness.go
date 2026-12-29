// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"fmt"
	"strings"

	"gorm.io/gorm"
)

const ReplicationReadinessClockProtocol = 10

func RegisterReplicationReadinessHandlers(f *FSMDispatcher) {
	OnSince(f, ReplicationReadinessClockProtocol, "replication_target_readiness", "update_v3", updateReplicationTargetReadinessV3)
}

func updateReplicationTargetReadinessV3(db *gorm.DB, update *ReplicationTargetReadinessUpdate) error {
	if update == nil {
		return fmt.Errorf("replication_target_readiness_required")
	}
	return applyReplicationTargetReadinessOrdered(db, update, strings.TrimSpace(update.Committed), true)
}
