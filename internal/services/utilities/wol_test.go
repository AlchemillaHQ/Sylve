// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package utilities

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestWoLDedupWindow(t *testing.T) {
	d := newWoLDedup(time.Second)
	mac := [6]byte{0xf6, 0x94, 0xa4, 0xb3, 0xaa, 0x77}
	other := [6]byte{0xf6, 0x94, 0xa4, 0xb3, 0xaa, 0x78}
	start := time.Now()

	for _, step := range []struct {
		name string
		mac  [6]byte
		at   time.Duration
		want bool
	}{
		{"first packet", mac, 0, true},
		{"same packet on another interface", mac, 10 * time.Millisecond, false},
		{"another mac", other, 20 * time.Millisecond, true},
		{"a dropped repeat does not extend the window", mac, 999 * time.Millisecond, false},
		{"same mac once the window has passed", mac, time.Second, true},
	} {
		if got := d.allow(step.mac, start.Add(step.at)); got != step.want {
			t.Fatalf("%s: allow = %v, want %v", step.name, got, step.want)
		}
	}
}

func TestWoLDedupForgetsExpiredMACs(t *testing.T) {
	d := newWoLDedup(time.Second)
	start := time.Now()

	for i := range 100 {
		d.allow([6]byte{0x02, 0, 0, 0, 0, byte(i)}, start)
	}
	d.allow([6]byte{0x02, 0, 0, 0, 1, 0}, start.Add(time.Second))

	if n := len(d.lastSeen); n != 1 {
		t.Fatalf("lastSeen holds %d MACs after the window passed, want 1", n)
	}
}

// Every interface listener sees the same broadcast at about the same time.
func TestWoLDedupConcurrentListeners(t *testing.T) {
	d := newWoLDedup(time.Second)
	mac := [6]byte{0xf6, 0x94, 0xa4, 0xb3, 0xaa, 0x77}
	now := time.Now()

	var allowed atomic.Int32
	var wg sync.WaitGroup
	for listener := range 32 {
		wg.Go(func() {
			if d.allow(mac, now) {
				allowed.Add(1)
			}
			for i := range 200 {
				d.allow([6]byte{0x02, byte(listener), byte(i)}, now)
			}
		})
	}
	wg.Wait()

	if n := allowed.Load(); n != 1 {
		t.Fatalf("one broadcast was handled %d times, want 1", n)
	}
}
