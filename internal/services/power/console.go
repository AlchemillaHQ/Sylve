// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package power

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/alchemillahq/sylve/internal/logger"
)

const (
	RCScriptPath               = "/usr/local/etc/rc.d/sylve"
	rcHookMarker               = "shutdown-guests"
	initShutdownTimeoutOID     = "kern.init_shutdown_timeout"
	defaultInitShutdownTimeout = 120
	initShutdownReserve        = 60
	shutdownBudgetGrace        = 15
	minimumShutdownBudget      = 10
	consoleInfoTTL             = 30 * time.Second
	shutdownTimeoutInterval    = time.Minute
)

type ConsoleInfo struct {
	Script string `json:"script"`
}

func (s *Service) consoleInfo(ctx context.Context) ConsoleInfo {
	s.consoleMu.Lock()
	defer s.consoleMu.Unlock()
	if !s.consoleAt.IsZero() && s.now().Sub(s.consoleAt) < consoleInfoTTL {
		return s.consoleCache
	}
	info := ConsoleInfo{}
	info.Script, _ = s.inspectRCScript(ctx)
	s.consoleCache, s.consoleAt = info, s.now()
	return info
}

func (s *Service) forgetConsoleInfo() {
	s.consoleMu.Lock()
	s.consoleAt = time.Time{}
	s.consoleMu.Unlock()
}

func (s *Service) initShutdownTimeout() int {
	if s.sysctlInt != nil {
		if value, err := s.sysctlInt(initShutdownTimeoutOID); err == nil && value > 0 {
			return int(value)
		}
	}
	return defaultInitShutdownTimeout
}

func (s *Service) worstCaseSeconds(ctx context.Context) int {
	guests, err := s.inventory(ctx, true)
	if err != nil {
		return 0
	}
	return estimateSeconds(guests)
}

func (s *Service) automaticShutdownBudget(ctx context.Context) time.Duration {
	ceiling := s.initShutdownTimeout() - initShutdownReserve/2
	budget := ceiling
	probeCtx, cancel := context.WithTimeout(ctx, s.budgetProbe)
	defer cancel()
	worst := make(chan int, 1)
	go func() {
		guests, err := s.inventory(probeCtx, true)
		if err != nil {
			worst <- -1
			return
		}
		worst <- estimateSeconds(guests)
	}()
	select {
	case seconds := <-worst:
		if seconds >= 0 {
			budget = min(seconds+shutdownBudgetGrace, ceiling)
		}
	case <-probeCtx.Done():
		logger.L.Warn().Int("seconds", ceiling).Msg("host_power_shutdown_budget_probe_timed_out")
	}
	return time.Duration(max(budget, minimumShutdownBudget)) * time.Second
}

func (s *Service) EnsureInitShutdownTimeout(ctx context.Context) {
	if s.isJailed() || s.setSysctlInt == nil {
		return
	}
	if _, data := s.inspectRCScript(ctx); !bytes.Contains(data, []byte(rcHookMarker)) {
		return
	}
	need := s.worstCaseSeconds(ctx)
	if budget := s.rcInt("sylve_shutdown_timeout", 0); budget > need {
		need = budget
	}
	need += initShutdownReserve
	current := s.initShutdownTimeout()
	if need <= current {
		return
	}
	if err := s.setSysctlInt(initShutdownTimeoutOID, need); err != nil {
		logger.L.Warn().Err(err).Int("seconds", need).Msg("host_power_init_shutdown_timeout_raise_failed")
		return
	}
	logger.L.Info().Int("from", current).Int("to", need).Msg("host_power_init_shutdown_timeout_raised")
}

func (s *Service) WatchShutdownTimeout(ctx context.Context) {
	ticker := time.NewTicker(shutdownTimeoutInterval)
	defer ticker.Stop()
	for {
		s.EnsureInitShutdownTimeout(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) rcInt(name string, fallback int) int {
	if s.command == nil {
		return fallback
	}
	output, err := s.command("/usr/sbin/sysrc", "-n", name)
	if err != nil {
		return fallback
	}
	value, err := strconv.Atoi(strings.TrimSpace(output))
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}
