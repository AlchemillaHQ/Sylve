// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package jail

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/alchemillahq/sylve/internal/config"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
	"github.com/alchemillahq/sylve/internal/logger"
	"gorm.io/gorm"
)

const hostStopConcurrency = 4

var hostStopEmergencyTimeout = 30 * time.Second

type jailHostTarget struct {
	ctID uint
	name string
	conf string
	jail *jailModels.Jail
}

type hostJailStopOps interface {
	prepare(ctID uint) (jailHostTarget, error)
	running(ctx context.Context, name string) (bool, error)
	remove(ctx context.Context, target jailHostTarget) error
	emergency(ctx context.Context, name string) error
	finished(target jailHostTarget)
}

type serviceHostJailStopOps struct {
	service *Service
}

func (o serviceHostJailStopOps) prepare(ctID uint) (jailHostTarget, error) {
	s := o.service
	jailsPath, err := config.GetJailsPath()
	if err != nil {
		return jailHostTarget{}, fmt.Errorf("failed to get jails path: %w", err)
	}
	target := jailHostTarget{
		ctID: ctID,
		name: s.GetCTIDHash(ctID),
		conf: fmt.Sprintf("%s/%d/%d.conf", jailsPath, ctID, ctID),
	}
	var record jailModels.Jail
	err = s.DB.First(&record, "ct_id = ?", ctID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return target, nil
	}
	if err != nil {
		return target, err
	}
	if err := s.syncJailExecTimeoutConfig(&record); err != nil {
		logger.L.Warn().Err(err).Uint("ct_id", ctID).Msg("host_power_jail_exec_timeout_sync_failed")
	}
	target.jail = &record
	return target, nil
}

func (o serviceHostJailStopOps) running(ctx context.Context, name string) (bool, error) {
	runtimes, err := o.service.readJailRuntimesContext(ctx)
	if err != nil {
		return false, err
	}
	_, ok := runtimes[name]
	return ok, nil
}

func (o serviceHostJailStopOps) remove(ctx context.Context, target jailHostTarget) error {
	output, err := exec.CommandContext(ctx, "/usr/sbin/jail", "-f", target.conf, "-r", target.name).CombinedOutput()
	if err != nil && !strings.Contains(string(output), "not found") && !strings.Contains(string(output), "No such process") {
		return fmt.Errorf("jail_remove_failed: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

func (o serviceHostJailStopOps) emergency(ctx context.Context, name string) error {
	return emergencyStopJailRuntimesWithOps(ctx, hostEmergencyJailRuntimeOps{service: o.service}, func(candidate string) bool {
		return candidate == name
	})
}

func (o serviceHostJailStopOps) finished(target jailHostTarget) {
	s := o.service
	if target.jail != nil {
		if err := s.cleanupJailEpairsIfStopped(*target.jail); err != nil {
			logger.L.Warn().Err(err).Uint("ct_id", target.ctID).Msg("jail_epair_cleanup_incomplete")
		}
		if err := s.DB.Model(&jailModels.Jail{}).Where("ct_id = ?", target.ctID).Update("stopped_at", time.Now().UTC()).Error; err != nil {
			logger.L.Warn().Err(err).Uint("ct_id", target.ctID).Msg("host_power_jail_stop_record_failed")
		}
	}
	s.emitLeftPanelRefresh(fmt.Sprintf("jail_stop_%d", target.ctID))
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
	runtimes, err := s.readJailRuntimesContext(ctx)
	if err != nil {
		return nil, err
	}
	ctIDs := make([]uint, 0, len(runtimes))
	for name := range runtimes {
		if ctID, ok := managedJailRuntimeCTID(name); ok {
			ctIDs = append(ctIDs, ctID)
		}
	}
	sort.Slice(ctIDs, func(i, j int) bool { return ctIDs[i] < ctIDs[j] })
	return ctIDs, nil
}

func (s *Service) StopForHost(
	ctx context.Context,
	requests []powerServiceInterfaces.StopRequest,
	force <-chan struct{},
) []powerServiceInterfaces.StopResult {
	if len(requests) == 0 {
		return nil
	}
	unlock := powerServiceInterfaces.LockUnlessForced(ctx, &s.actionMutex, force)
	defer unlock()
	return stopJailsForHost(ctx, serviceHostJailStopOps{service: s}, requests, force, hostStopConcurrency)
}

func stopJailsForHost(
	ctx context.Context,
	ops hostJailStopOps,
	requests []powerServiceInterfaces.StopRequest,
	force <-chan struct{},
	concurrency int,
) []powerServiceInterfaces.StopResult {
	results := make([]powerServiceInterfaces.StopResult, len(requests))
	targets := make([]jailHostTarget, len(requests))
	for i, request := range requests {
		results[i].ID = request.ID
		target, err := ops.prepare(request.ID)
		if err != nil {
			results[i].Err = err
			continue
		}
		targets[i] = target
	}

	slots := make(chan struct{}, max(concurrency, 1))
	var wg sync.WaitGroup
	for i := range requests {
		if results[i].Err != nil {
			continue
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			results[i] = stopJailForHost(ctx, ops, targets[i], requests[i], force)
		}(i)
	}
	wg.Wait()
	return results
}

func stopJailForHost(
	ctx context.Context,
	ops hostJailStopOps,
	target jailHostTarget,
	request powerServiceInterfaces.StopRequest,
	force <-chan struct{},
) powerServiceInterfaces.StopResult {
	result := powerServiceInterfaces.StopResult{ID: request.ID, Outcome: powerServiceInterfaces.StopOutcomeStopped}
	if running, err := hostJailRunning(ops, target.name); err == nil && !running {
		result.Outcome = powerServiceInterfaces.StopOutcomeAlreadyStopped
		if target.jail != nil {
			ops.finished(target)
		}
		return result
	}

	window := powerServiceInterfaces.GracefulWindow(ctx, request.Timeout)
	interrupted := true
	if target.jail != nil && window > 0 && !powerServiceInterfaces.Forced(ctx, force) {
		stopCtx, stop := powerServiceInterfaces.GracefulContext(ctx, force, window)
		err := ops.remove(stopCtx, target)
		interrupted = stopCtx.Err() != nil
		stop()
		if err != nil && !interrupted {
			logger.L.Warn().Err(err).Uint("ct_id", target.ctID).Msg("host_power_jail_graceful_stop_failed")
		}
	}

	if running, err := hostJailRunning(ops, target.name); err == nil && !running {
		if interrupted && target.jail != nil {
			result.Outcome = powerServiceInterfaces.StopOutcomeForced
		}
		ops.finished(target)
		return result
	}

	emergencyCtx, cancel := context.WithTimeout(context.Background(), hostStopEmergencyTimeout)
	err := ops.emergency(emergencyCtx, target.name)
	cancel()
	if err != nil {
		return powerServiceInterfaces.StopResult{ID: request.ID, Err: err}
	}
	ops.finished(target)
	result.Outcome = powerServiceInterfaces.StopOutcomeForced
	return result
}

func hostJailRunning(ops hostJailStopOps, name string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), hostStopEmergencyTimeout)
	defer cancel()
	return ops.running(ctx, name)
}
