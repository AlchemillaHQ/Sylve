// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package guard

import (
	"net/netip"
	"time"
)

const maxTrackedAddresses = 65536

type counterKey struct {
	protection string
	prefix     netip.Prefix
}

type failureCounter struct {
	failures map[counterKey][]time.Time
}

func (c *failureCounter) add(key counterKey, now time.Time, window time.Duration, limit int) int {
	if c.failures == nil {
		c.failures = map[counterKey][]time.Time{}
	}
	recent := c.failures[key]
	if recent == nil && len(c.failures) >= maxTrackedAddresses {
		c.prune(now, func(string) time.Duration { return window })
		if len(c.failures) >= maxTrackedAddresses {
			return 0
		}
	}

	kept := make([]time.Time, 0, min(len(recent)+1, limit))
	for _, at := range recent {
		if now.Sub(at) < window {
			kept = append(kept, at)
		}
	}
	kept = append(kept, now)
	if len(kept) > limit {
		kept = kept[len(kept)-limit:]
	}
	c.failures[key] = kept
	return len(kept)
}

func (c *failureCounter) forget(key counterKey) {
	delete(c.failures, key)
}

func (c *failureCounter) prune(now time.Time, window func(protection string) time.Duration) {
	for key, recent := range c.failures {
		if len(recent) == 0 || now.Sub(recent[len(recent)-1]) >= window(key.protection) {
			delete(c.failures, key)
		}
	}
}

func (c *failureCounter) reset() {
	c.failures = nil
}
