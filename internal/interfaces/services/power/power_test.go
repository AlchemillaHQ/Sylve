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
	"sync"
	"testing"
	"time"
)

func TestLockUnlessForced(t *testing.T) {
	var mu sync.Mutex
	unlock := LockUnlessForced(context.Background(), &mu, nil)
	if mu.TryLock() {
		t.Fatal("free mutex wasn't taken")
	}
	unlock()

	mu.Lock()
	defer mu.Unlock()
	force := make(chan struct{})
	time.AfterFunc(30*time.Millisecond, func() { close(force) })
	started := time.Now()
	LockUnlessForced(context.Background(), &mu, force)()
	if time.Since(started) > 5*time.Second {
		t.Fatal("force didn't release the wait")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	LockUnlessForced(ctx, &mu, nil)()
	if ctx.Err() == nil {
		t.Fatal("returned before the deadline while the mutex was held")
	}
}

func TestGracefulWindow(t *testing.T) {
	if got := GracefulWindow(context.Background(), time.Minute); got != time.Minute {
		t.Fatalf("no deadline = %s", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if got := GracefulWindow(ctx, time.Minute); got > time.Second || got <= 0 {
		t.Fatalf("deadline-capped window = %s", got)
	}
	expired, cancelExpired := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelExpired()
	if got := GracefulWindow(expired, time.Minute); got != 0 {
		t.Fatalf("expired window = %s", got)
	}
}
