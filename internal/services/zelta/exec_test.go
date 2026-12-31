// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestZeltaFailureDiagnosticKeepsFailureLines(t *testing.T) {
	if got := zeltaFailureDiagnostic("  info: short\n"); got != "info: short" {
		t.Fatalf("short output = %q", got)
	}

	noise := strings.Repeat("info: checking properties for tank/src/child\n", 200)
	failure := "error: cannot receive incremental stream: destination tank/dst space quota exceeded."
	warning := "info: warning: cannot send 'tank/src@snap': signal received"
	got := zeltaFailureDiagnostic(noise + failure + "\n" + noise + warning + "\n{\"replicationErrorCode\": 1}")
	if got != failure+"\n"+warning {
		t.Fatalf("long output = %q", got)
	}

	tail := noise + "notice: last line"
	got = zeltaFailureDiagnostic(tail)
	if !strings.HasPrefix(got, "...") || !strings.HasSuffix(got, "notice: last line") || len(got) != 4096+3 {
		t.Fatalf("long output without failures kept %d bytes: %q...", len(got), got[:40])
	}
}

func TestRunZeltaCancelKillsChildProcesses(t *testing.T) {
	dir := t.TempDir()
	ZeltaInstallDir = dir
	t.Cleanup(func() { ZeltaInstallDir = "" })
	pidFile := filepath.Join(dir, "child.pid")
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nsleep 60 &\necho $! > " + pidFile + "\nwait\n"
	if err := os.WriteFile(filepath.Join(dir, "bin", "zelta"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := runZeltaWithEnvStreaming(ctx, nil, nil, "backup")
		done <- err
	}()

	var pid int
	for deadline := time.Now().Add(5 * time.Second); pid == 0; {
		if data, err := os.ReadFile(pidFile); err == nil {
			pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		}
		if time.Now().After(deadline) {
			t.Fatal("fake zelta did not start its child")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("zelta run did not return after cancel")
	}

	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; {
		if time.Now().After(deadline) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("child %d still running after cancel", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
