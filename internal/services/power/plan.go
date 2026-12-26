// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package power

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/alchemillahq/sylve/internal/db/models"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	"github.com/alchemillahq/sylve/internal/logger"
)

const (
	defaultVMTimeoutSeconds        = 30
	defaultJailTimeoutSeconds      = 120
	jailTimeoutMarginSeconds       = 15
	defaultContainerTimeoutSeconds = 10
)

var guestTypeOrder = []string{taskModels.GuestTypeContainer, taskModels.GuestTypeVM, taskModels.GuestTypeJail}

type PlannedGuest struct {
	GuestType      string            `json:"guestType"`
	GuestID        uint              `json:"guestId"`
	Name           string            `json:"name"`
	StartOrder     int               `json:"startOrder"`
	StartAtBoot    bool              `json:"startAtBoot"`
	Step           int               `json:"step"`
	TimeoutSec     int               `json:"timeoutSeconds"`
	Plan           string            `json:"plan"`
	Running        bool              `json:"running"`
	PolicyID       *uint             `json:"policyId,omitempty"`
	TargetNodeID   string            `json:"targetNodeId,omitempty"`
	TargetPools    map[string]string `json:"targetPools,omitempty"`
	HandoffTargets []string          `json:"handoffTargets,omitempty"`
	Note           string            `json:"note,omitempty"`

	stack string
}

func guestTypeRank(guestType string) int {
	for i, candidate := range guestTypeOrder {
		if candidate == guestType {
			return i
		}
	}
	return len(guestTypeOrder)
}

func (s *Service) inventory(ctx context.Context, tolerant bool) ([]PlannedGuest, error) {
	planned := []PlannedGuest{}
	for _, guestType := range guestTypeOrder {
		runtime := s.runtimes[guestType]
		if runtime == nil {
			continue
		}
		ids, err := runtime.RunningForHost(ctx)
		if err != nil {
			if tolerant {
				logger.L.Warn().Err(err).Str("guest_type", guestType).Msg("host_power_inventory_failed")
				continue
			}
			return nil, fmt.Errorf("%s_inventory_failed: %w", guestType, err)
		}
		if len(ids) == 0 {
			continue
		}
		guests, err := s.describe(ctx, guestType, ids)
		if err != nil {
			return nil, err
		}
		planned = append(planned, guests...)
	}
	assignSteps(planned, 1)
	return planned, nil
}

func (s *Service) describe(ctx context.Context, guestType string, ids []uint) ([]PlannedGuest, error) {
	known := map[uint]PlannedGuest{}
	switch guestType {
	case taskModels.GuestTypeContainer:
		var records []containerModels.Container
		if err := s.DB.WithContext(ctx).Where("oc_id IN ?", ids).Find(&records).Error; err != nil {
			return nil, err
		}
		for _, record := range records {
			timeout := int(record.StopTimeout)
			if timeout <= 0 {
				timeout = defaultContainerTimeoutSeconds
			}
			known[record.OCID] = PlannedGuest{Name: record.Name, StartOrder: record.StartOrder, StartAtBoot: record.StartAtBoot, TimeoutSec: timeout,
				stack: strings.TrimSpace(record.Stack)}
		}
	case taskModels.GuestTypeVM:
		var records []vmModels.VM
		if err := s.DB.WithContext(ctx).Where("rid IN ?", ids).Find(&records).Error; err != nil {
			return nil, err
		}
		for _, record := range records {
			timeout := record.ShutdownWaitTime
			if timeout <= 0 {
				timeout = defaultVMTimeoutSeconds
			}
			known[record.RID] = PlannedGuest{Name: record.Name, StartOrder: record.StartOrder, StartAtBoot: record.StartAtBoot, TimeoutSec: timeout}
		}
	case taskModels.GuestTypeJail:
		var records []jailModels.Jail
		if err := s.DB.WithContext(ctx).Where("ct_id IN ?", ids).Find(&records).Error; err != nil {
			return nil, err
		}
		for _, record := range records {
			timeout := record.ExecTimeout
			if timeout <= 0 {
				timeout = defaultJailTimeoutSeconds
			}
			known[record.CTID] = PlannedGuest{
				Name:        record.Name,
				StartOrder:  record.StartOrder,
				StartAtBoot: record.StartAtBoot != nil && *record.StartAtBoot,
				TimeoutSec:  timeout + jailTimeoutMarginSeconds,
			}
		}
	}

	guests := make([]PlannedGuest, 0, len(ids))
	for _, id := range ids {
		guest, ok := known[id]
		if !ok {
			guest = PlannedGuest{Name: fmt.Sprintf("#%d", id), TimeoutSec: defaultTimeoutSeconds(guestType)}
		}
		guest.GuestType, guest.GuestID = guestType, id
		guest.Plan, guest.Running = models.PowerGuestPlanStop, true
		guests = append(guests, guest)
	}
	return guests, nil
}

func defaultTimeoutSeconds(guestType string) int {
	switch guestType {
	case taskModels.GuestTypeVM:
		return defaultVMTimeoutSeconds
	case taskModels.GuestTypeJail:
		return jailTimeoutMarginSeconds
	default:
		return defaultContainerTimeoutSeconds
	}
}

func assignSteps(guests []PlannedGuest, first int) int {
	sort.SliceStable(guests, func(i, j int) bool {
		a, b := guests[i], guests[j]
		if rankA, rankB := guestTypeRank(a.GuestType), guestTypeRank(b.GuestType); rankA != rankB {
			return rankA < rankB
		}
		if a.StartOrder != b.StartOrder {
			return a.StartOrder > b.StartOrder
		}
		return a.GuestID > b.GuestID
	})
	step := first - 1
	for i := range guests {
		if i == 0 || guests[i].GuestType != guests[i-1].GuestType || guests[i].StartOrder != guests[i-1].StartOrder {
			step++
		}
		guests[i].Step = step
	}
	return step
}

func estimateSeconds(guests []PlannedGuest) int {
	type unit struct {
		step  int
		stack string
		index int
	}
	units := map[unit]int{}
	for i, guest := range guests {
		key := unit{step: guest.Step, stack: guest.stack, index: i}
		if guest.stack != "" {
			key.index = -1
		}
		units[key] += guest.TimeoutSec
	}
	longest := map[int]int{}
	for key, seconds := range units {
		longest[key.step] = max(longest[key.step], seconds)
	}
	total := 0
	for _, seconds := range longest {
		total += seconds
	}
	return total
}
