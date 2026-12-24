// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package power

import (
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
)

func (s *Service) HoldsStopped(guestType string, guestID uint) bool {
	if s.bootID == nil || guestID == 0 {
		return false
	}
	bootID, err := s.bootID()
	if err != nil || bootID == "" {
		return false
	}
	var stop struct {
		Action     string
		Status     string
		FinishedAt *time.Time
	}
	err = s.DB.Model(&models.PowerOperationGuest{}).
		Select("power_operations.action AS action, power_operations.status AS status, power_operation_guests.finished_at AS finished_at").
		Joins("JOIN power_operations ON power_operations.id = power_operation_guests.operation_id").
		Where("power_operations.boot_id = ? AND power_operations.active IS NULL", bootID).
		Where("power_operation_guests.guest_type = ? AND power_operation_guests.guest_id = ?", guestType, guestID).
		Where("power_operation_guests.plan = ? AND power_operation_guests.status = ?", models.PowerGuestPlanStop, models.PowerGuestStatusDone).
		Where("power_operation_guests.result IN ?", []string{powerServiceInterfaces.StopOutcomeStopped, powerServiceInterfaces.StopOutcomeForced}).
		Order("power_operation_guests.finished_at DESC").Limit(1).Scan(&stop).Error
	if err != nil || stop.FinishedAt == nil {
		return false
	}
	switch stop.Status {
	case models.PowerStatusCancelled, models.PowerStatusFailed, models.PowerStatusInterrupted:
	case models.PowerStatusSuccess:
		if stop.Action != models.PowerActionDrain {
			return false
		}
	default:
		return false
	}
	started := s.guestStartedAt(guestType, guestID)
	return started == nil || !started.After(*stop.FinishedAt)
}

func stoppedByOperation(guest models.PowerOperationGuest) bool {
	return guest.Status == models.PowerGuestStatusDone &&
		(guest.Result == powerServiceInterfaces.StopOutcomeStopped || guest.Result == powerServiceInterfaces.StopOutcomeForced)
}

func (s *Service) guestStartedAt(guestType string, guestID uint) *time.Time {
	switch guestType {
	case taskModels.GuestTypeVM:
		var vm vmModels.VM
		if s.DB.Select("started_at").Where("rid = ?", guestID).Limit(1).Find(&vm).Error == nil {
			return vm.StartedAt
		}
	case taskModels.GuestTypeJail:
		var jail jailModels.Jail
		if s.DB.Select("started_at").Where("ct_id = ?", guestID).Limit(1).Find(&jail).Error == nil {
			return jail.StartedAt
		}
	}
	return nil
}
