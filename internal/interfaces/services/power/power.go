// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package powerServiceInterfaces

import (
	"context"
	"errors"
	"sync"
	"time"
)

var (
	ErrHostPowerOperationActive = errors.New("node_power_operation_active")
	ErrNodeInMaintenance        = errors.New("node_in_maintenance")
)

func Refusal(err error) (string, bool) {
	for _, refusal := range []error{ErrHostPowerOperationActive, ErrNodeInMaintenance} {
		if errors.Is(err, refusal) {
			return refusal.Error(), true
		}
	}
	return "", false
}

const (
	StopOutcomeStopped        = "stopped"
	StopOutcomeForced         = "forced"
	StopOutcomeAlreadyStopped = "already_stopped"
)

type StopRequest struct {
	ID      uint
	Timeout time.Duration
}

type StopResult struct {
	ID      uint
	Outcome string
	Err     error
}

type GuestRuntime interface {
	RunningForHost(ctx context.Context) ([]uint, error)
	StopForHost(ctx context.Context, requests []StopRequest, force <-chan struct{}) []StopResult
}

func LockUnlessForced(ctx context.Context, mu *sync.Mutex, force <-chan struct{}) func() {
	for {
		if mu.TryLock() {
			return mu.Unlock
		}
		select {
		case <-ctx.Done():
			return func() {}
		case <-force:
			return func() {}
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func Forced(ctx context.Context, force <-chan struct{}) bool {
	if ctx.Err() != nil {
		return true
	}
	select {
	case <-force:
		return true
	default:
		return false
	}
}

func GracefulContext(ctx context.Context, force <-chan struct{}, timeout time.Duration) (context.Context, context.CancelFunc) {
	stopCtx, stop := context.WithTimeout(ctx, timeout)
	go func() {
		select {
		case <-force:
			stop()
		case <-stopCtx.Done():
		}
	}()
	return stopCtx, stop
}

func GracefulWindow(ctx context.Context, timeout time.Duration) time.Duration {
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining < timeout {
			timeout = remaining
		}
	}
	return max(timeout, 0)
}
