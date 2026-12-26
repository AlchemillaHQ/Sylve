// SPDX-License-Identifier: BSD-2-Clause

package startup

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/pkg/utils"
)

func TestISCSIInitiatorStartupHasSharedDeadline(t *testing.T) {
	t.Cleanup(utils.SetCommandWithContextForTest(func(string, ...string) *exec.Cmd {
		return exec.Command("/bin/sh", "-c", "sleep 5 & wait")
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := ensureISCSIInitiatorDaemon(ctx)
	if err == nil || strings.Contains(err.Error(), "sleep") || time.Since(start) > time.Second {
		t.Fatalf("unbounded or unsafe startup result: %v", err)
	}
}
