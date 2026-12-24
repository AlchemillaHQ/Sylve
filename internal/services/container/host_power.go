// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package container

import (
	"context"
	"math"
	"slices"
	"sync"
	"time"

	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
	"github.com/alchemillahq/sylve/internal/logger"
)

const (
	hostStopConcurrency = 8
	hostStopGrace       = 15 * time.Second
)

var hostStopKillTimeout = 30 * time.Second

type hostContainerStopOps interface {
	records(ctx context.Context, ocids []uint) ([]containerModels.Container, error)
	running(ctx context.Context, ocid uint) (bool, error)
	stop(ctx context.Context, ocid uint, timeout uint) error
	kill(ctx context.Context, ocid uint) error
	lock(ctx context.Context, force <-chan struct{}, ocid uint) func()
	finished(ocid uint)
}

type serviceHostContainerStopOps struct {
	service *Service
}

func (o serviceHostContainerStopOps) records(ctx context.Context, ocids []uint) ([]containerModels.Container, error) {
	return o.service.migrationRecords(ctx, ocids)
}

func (o serviceHostContainerStopOps) running(ctx context.Context, ocid uint) (bool, error) {
	running, err := o.service.RunningMembers(ctx, []uint{ocid})
	if err != nil {
		return false, err
	}
	return slices.Contains(running, ocid), nil
}

func (o serviceHostContainerStopOps) stop(ctx context.Context, ocid uint, timeout uint) error {
	record, err := o.service.record(ctx, ocid)
	if err != nil {
		return err
	}
	return o.service.stop(ctx, record, timeout)
}

func (o serviceHostContainerStopOps) kill(ctx context.Context, ocid uint) error {
	record, err := o.service.record(ctx, ocid)
	if err != nil {
		return err
	}
	return o.service.stop(ctx, record, 0)
}

func (o serviceHostContainerStopOps) lock(ctx context.Context, force <-chan struct{}, ocid uint) func() {
	return powerServiceInterfaces.LockUnlessForced(ctx, o.service.guestLock(ocid), force)
}

func (o serviceHostContainerStopOps) finished(ocid uint) {
	o.service.changed(ocid)
}

func (s *Service) SetStartAdmission(fn func() error) {
	s.startAdmitFn = fn
}

func (s *Service) admitStart() error {
	if s.startAdmitFn == nil {
		return nil
	}
	return s.startAdmitFn()
}

func (s *Service) RunningForHost(ctx context.Context) ([]uint, error) {
	var ocids []uint
	if err := s.DB.WithContext(ctx).Model(&containerModels.Container{}).
		Where("runtime_id <> ''").Order("oc_id").Pluck("oc_id", &ocids).Error; err != nil {
		return nil, err
	}
	if len(ocids) == 0 {
		return nil, nil
	}
	return s.RunningMembers(ctx, ocids)
}

func (s *Service) StopForHost(
	ctx context.Context,
	requests []powerServiceInterfaces.StopRequest,
	force <-chan struct{},
) []powerServiceInterfaces.StopResult {
	return stopContainersForHost(ctx, serviceHostContainerStopOps{service: s}, requests, force, hostStopConcurrency)
}

func stopContainersForHost(
	ctx context.Context,
	ops hostContainerStopOps,
	requests []powerServiceInterfaces.StopRequest,
	force <-chan struct{},
	concurrency int,
) []powerServiceInterfaces.StopResult {
	results := make([]powerServiceInterfaces.StopResult, len(requests))
	slots := make(chan struct{}, max(concurrency, 1))
	var wg sync.WaitGroup
	for _, unit := range hostStopUnits(ops, requests) {
		wg.Add(1)
		go func(unit []int) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			for _, i := range unit {
				results[i] = stopContainerForHost(ctx, ops, requests[i], force)
			}
		}(unit)
	}
	wg.Wait()
	return results
}

func hostStopUnits(ops hostContainerStopOps, requests []powerServiceInterfaces.StopRequest) [][]int {
	index := make(map[uint]int, len(requests))
	ocids := make([]uint, 0, len(requests))
	for i, request := range requests {
		index[request.ID] = i
		ocids = append(ocids, request.ID)
	}
	lookup, cancel := context.WithTimeout(context.Background(), hostStopKillTimeout)
	records, err := ops.records(lookup, ocids)
	cancel()
	if err != nil {
		logger.L.Warn().Err(err).Msg("host_power_container_stack_lookup_failed")
	}
	slices.Reverse(records)

	grouped := make([]bool, len(requests))
	stacks := map[string]int{}
	var units [][]int
	for _, record := range records {
		i, ok := index[record.OCID]
		if !ok || record.Stack == "" || grouped[i] {
			continue
		}
		grouped[i] = true
		unit, ok := stacks[record.Stack]
		if !ok {
			unit = len(units)
			stacks[record.Stack] = unit
			units = append(units, nil)
		}
		units[unit] = append(units[unit], i)
	}
	for i := range requests {
		if !grouped[i] {
			units = append(units, []int{i})
		}
	}
	return units
}

func stopContainerForHost(
	ctx context.Context,
	ops hostContainerStopOps,
	request powerServiceInterfaces.StopRequest,
	force <-chan struct{},
) powerServiceInterfaces.StopResult {
	result := powerServiceInterfaces.StopResult{ID: request.ID, Outcome: powerServiceInterfaces.StopOutcomeStopped}
	unlock := ops.lock(ctx, force, request.ID)
	defer unlock()

	if running, err := hostContainerRunning(ops, request.ID); err == nil && !running {
		result.Outcome = powerServiceInterfaces.StopOutcomeAlreadyStopped
		return result
	}

	window := powerServiceInterfaces.GracefulWindow(ctx, request.Timeout)
	if window > 0 && !powerServiceInterfaces.Forced(ctx, force) {
		stopCtx, stop := powerServiceInterfaces.GracefulContext(ctx, force, window+hostStopGrace)
		err := ops.stop(stopCtx, request.ID, uint(math.Ceil(window.Seconds())))
		interrupted := stopCtx.Err() != nil
		stop()
		if err == nil && !interrupted {
			ops.finished(request.ID)
			return result
		}
	}

	killCtx, cancel := context.WithTimeout(context.Background(), hostStopKillTimeout)
	err := ops.kill(killCtx, request.ID)
	cancel()
	if err != nil {
		if running, runningErr := hostContainerRunning(ops, request.ID); runningErr != nil || running {
			return powerServiceInterfaces.StopResult{ID: request.ID, Err: err}
		}
	}
	result.Outcome = powerServiceInterfaces.StopOutcomeForced
	ops.finished(request.ID)
	return result
}

func hostContainerRunning(ops hostContainerStopOps, ocid uint) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), hostStopKillTimeout)
	defer cancel()
	return ops.running(ctx, ocid)
}
