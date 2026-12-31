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
	"time"

	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
)

const ReplicationReadinessClockProtocol = 10

const replicationTargetMinimumFreshness = 5 * time.Minute

func ReplicationTargetReadyUntil(cronExpr string, verifiedAt time.Time) time.Time {
	verifiedAt = verifiedAt.UTC()
	window := replicationTargetMinimumFreshness
	if schedule, err := cron.ParseStandard(strings.TrimSpace(cronExpr)); err == nil {
		next := schedule.Next(verifiedAt)
		interval := next.Sub(verifiedAt)
		if following := schedule.Next(next); following.Sub(next) > interval {
			interval = following.Sub(next)
		}
		if interval > 0 && 2*interval > window {
			window = 2 * interval
		}
	}
	return verifiedAt.Add(window)
}

func refreshReplicationTargetFreshness(target *ReplicationPolicyTarget, cronExpr string) {
	if target.LastVerifiedAt != nil && target.ReadyUntil != nil {
		readyUntil := ReplicationTargetReadyUntil(cronExpr, *target.LastVerifiedAt)
		target.ReadyUntil = &readyUntil
	}
	if target.CommittedVerifiedAt != nil && target.CommittedReadyUntil != nil {
		committedReadyUntil := ReplicationTargetReadyUntil(cronExpr, *target.CommittedVerifiedAt)
		target.CommittedReadyUntil = &committedReadyUntil
	}
}

func RegisterReplicationReadinessHandlers(f *FSMDispatcher) {
	OnSince(f, ReplicationReadinessClockProtocol, "replication_target_readiness", "update_v3", updateReplicationTargetReadinessV3)
}

func updateReplicationTargetReadinessV3(db *gorm.DB, update *ReplicationTargetReadinessUpdate) error {
	if update == nil {
		return fmt.Errorf("replication_target_readiness_required")
	}
	return applyReplicationTargetReadinessOrdered(db, update, strings.TrimSpace(update.Committed))
}
