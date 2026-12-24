// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package cmd

import (
	"testing"
	"time"
)

func TestHostShutdownWaitIsAlwaysBounded(t *testing.T) {
	original := initShutdownTimeout
	t.Cleanup(func() { initShutdownTimeout = original })
	initShutdownTimeout = func() int { return 300 }

	if got := hostShutdownWait(60); got != 75*time.Second {
		t.Fatalf("wait for a 60 s budget = %s", got)
	}
	if got := hostShutdownWait(0); got != 285*time.Second {
		t.Fatalf("wait for an automatic budget = %s, want init's timeout less the headroom", got)
	}
	initShutdownTimeout = func() int { return 20 }
	if got := hostShutdownWait(0); got != 25*time.Second {
		t.Fatalf("wait with a tiny init timeout = %s", got)
	}
}
