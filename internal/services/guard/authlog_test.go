// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package guard

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type followerFixture struct {
	path   string
	lines  chan string
	mu     sync.Mutex
	states []string
	done   chan error
}

func startFollower(t *testing.T, create bool) *followerFixture {
	t.Helper()
	f := &followerFixture{
		path:  filepath.Join(t.TempDir(), "auth.log"),
		lines: make(chan string, 64),
		done:  make(chan error, 1),
	}
	if create {
		if err := os.WriteFile(f.path, []byte("old line before the follower started\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		f.done <- followLog(ctx, f.path, func(line string) { f.lines <- line }, func(state string) {
			f.mu.Lock()
			f.states = append(f.states, state)
			f.mu.Unlock()
		})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-f.done:
			if err != nil {
				t.Errorf("follower: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("follower didn't stop")
		}
	})
	want := authLogOK
	if !create {
		want = authLogMissing
	}
	f.waitForState(t, want)
	return f
}

func (f *followerFixture) waitForState(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		got := len(f.states) > 0 && f.states[len(f.states)-1] == want
		f.mu.Unlock()
		if got {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("follower never reached state %q (got %v)", want, f.states)
}

func (f *followerFixture) expect(t *testing.T, want ...string) {
	t.Helper()
	for _, line := range want {
		select {
		case got := <-f.lines:
			if got != line {
				t.Fatalf("got line %q, want %q", got, line)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for %q", line)
		}
	}
}

func (f *followerFixture) expectNothing(t *testing.T) {
	t.Helper()
	select {
	case got := <-f.lines:
		t.Fatalf("unexpected line %q", got)
	case <-time.After(100 * time.Millisecond):
	}
}

func appendTo(t *testing.T, path, text string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

func TestFollowLogReadsAppendedLinesFromTheEnd(t *testing.T) {
	f := startFollower(t, true)
	appendTo(t, f.path, "one\ntw")
	f.expect(t, "one")
	f.expectNothing(t)
	appendTo(t, f.path, "o\nthree\n")
	f.expect(t, "two", "three")
}

func TestFollowLogKeepsReadingTheRotatedFileUntilSyslogdMovesOn(t *testing.T) {
	f := startFollower(t, true)
	syslogd, err := os.OpenFile(f.path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syslogd.Close()

	if _, err := syslogd.WriteString("before rotation\n"); err != nil {
		t.Fatal(err)
	}
	f.expect(t, "before rotation")

	if err := os.Rename(f.path, f.path+".0"); err != nil {
		t.Fatal(err)
	}
	appendTo(t, f.path, "")
	if _, err := syslogd.WriteString("after rename, before reopen\n"); err != nil {
		t.Fatal(err)
	}
	f.expect(t, "after rename, before reopen")

	appendTo(t, f.path, "in the new file\n")
	f.expect(t, "in the new file")
	if err := os.Remove(f.path + ".0"); err != nil {
		t.Fatal(err)
	}
	appendTo(t, f.path, "still following\n")
	f.expect(t, "still following")
}

func TestFollowLogStartsOverAfterTruncation(t *testing.T) {
	f := startFollower(t, true)
	appendTo(t, f.path, "first\n")
	f.expect(t, "first")
	if err := os.Truncate(f.path, 0); err != nil {
		t.Fatal(err)
	}
	appendTo(t, f.path, "after truncation\n")
	f.expect(t, "after truncation")
}

func TestFollowLogWaitsForAMissingLog(t *testing.T) {
	f := startFollower(t, false)
	appendTo(t, f.path, "first line of a new log\n")
	f.expect(t, "first line of a new log")
	f.waitForState(t, authLogOK)
}

func TestFollowLogDropsOverlongLines(t *testing.T) {
	f := startFollower(t, true)
	appendTo(t, f.path, strings.Repeat("x", maxLogLineBytes+1))
	appendTo(t, f.path, strings.Repeat("y", 100)+"\nnext\n")
	f.expect(t, "next")
}
