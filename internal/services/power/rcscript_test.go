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
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func shippedScript(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/rc.d.sylve.53cb565b")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func previousHookScript(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/rc.d.sylve.919ab0f9")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func useRealRCScript(h *harness, content []byte) {
	h.t.Helper()
	h.service.readFile = os.ReadFile
	if err := os.MkdirAll(filepath.Dir(h.service.rcPath), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if content == nil {
		return
	}
	if err := os.WriteFile(h.service.rcPath, content, 0o555); err != nil {
		h.t.Fatal(err)
	}
}

func backups(t *testing.T, h *harness) []string {
	t.Helper()
	entries, err := os.ReadDir(h.service.backupDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, entry := range entries {
		names = append(names, filepath.Join(h.service.backupDir, entry.Name()))
	}
	return names
}

func TestEmbeddedRCScriptMatchesInstaller(t *testing.T) {
	installer, err := os.ReadFile("../../../installer/backend/internal/assets/rcd/sylve")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(installer, rcScript) {
		t.Fatal("internal/services/power/rcd/sylve differs from the installer's copy")
	}
	if !bytes.Contains(rcScript, []byte(rcHookMarker)) {
		t.Fatal("the embedded script doesn't run the shutdown hook")
	}
	digest := sha256.Sum256(shippedScript(t))
	if !shippedRCScripts[hex.EncodeToString(digest[:])] {
		t.Fatal("the shipped installer script isn't recognised")
	}
}

func TestPortRCScriptMatchesEmbedded(t *testing.T) {
	port, err := os.ReadFile("../../../contrib/port/sysutils/sylve/files/sylve.in")
	if err != nil {
		t.Fatal(err)
	}
	expanded := strings.NewReplacer("%%PREFIX%%", "/usr/local", "%%ETCDIR%%", "/usr/local/etc/sylve").Replace(string(port))
	embedded := string(rcScript)
	if start := strings.Index(embedded, "#\n# Vendored by"); start >= 0 {
		if end := strings.Index(embedded[start:], "\n\n"); end >= 0 {
			embedded = embedded[:start] + embedded[start+end+1:]
		}
	}
	if expanded != embedded {
		t.Fatal("contrib/port/sysutils/sylve/files/sylve.in differs from internal/services/power/rcd/sylve")
	}
}

func TestRCScriptStates(t *testing.T) {
	for _, test := range []struct {
		name    string
		content []byte
		owner   string
		err     error
		want    string
	}{
		{name: "missing", want: RCScriptMissing},
		{name: "current", content: rcScript, owner: "sysutils/sylve", want: RCScriptCurrent},
		{name: "package", content: shippedScript(t), owner: "sysutils/sylve", want: RCScriptPackage},
		{name: "outdated", content: shippedScript(t), want: RCScriptOutdated},
		{name: "outdated hook script", content: previousHookScript(t), want: RCScriptOutdated},
		{name: "hook script edited", content: append(previousHookScript(t), "# local tweak\n"...), want: RCScriptModified},
		{name: "modified", content: append(shippedScript(t), "# local tweak\n"...), want: RCScriptModified},
		{name: "unknown", content: shippedScript(t), err: errors.New("pkg locked"), want: RCScriptUnknown},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newHarness(t)
			useRealRCScript(h, test.content)
			h.service.pkgOwner = func(_ context.Context, path string) (string, error) {
				if path != h.service.rcPath {
					t.Fatalf("asked pkg about %s", path)
				}
				return test.owner, test.err
			}
			script := h.service.RCScript(context.Background())
			if script.State != test.want {
				t.Fatalf("state = %s, want %s", script.State, test.want)
			}
			if (len(script.Diff) > 0) != (test.content != nil && test.want != RCScriptCurrent) {
				t.Fatalf("diff = %v", script.Diff)
			}
			status, err := h.service.Status(context.Background())
			if err != nil || status.Console.Script != test.want {
				t.Fatalf("status console script = %q (%v), want %s", status.Console.Script, err, test.want)
			}
		})
	}
}

func TestRefreshRCScriptReplacesTheShippedScript(t *testing.T) {
	h := newHarness(t)
	old := shippedScript(t)
	useRealRCScript(h, old)
	if status, _ := h.service.Status(context.Background()); status.Console.Script != RCScriptOutdated {
		t.Fatalf("before: %s", status.Console.Script)
	}

	h.service.RefreshRCScript(context.Background())

	data, err := os.ReadFile(h.service.rcPath)
	if err != nil || !bytes.Equal(data, rcScript) {
		t.Fatalf("script not replaced (%v)", err)
	}
	if info, _ := os.Stat(h.service.rcPath); info.Mode().Perm() != 0o555 {
		t.Fatalf("mode = %v", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(filepath.Dir(h.service.rcPath))
	if len(entries) != 1 {
		t.Fatalf("rc.d holds %d files; a leftover temp file would run as a service", len(entries))
	}
	saved := backups(t, h)
	if len(saved) != 1 {
		t.Fatalf("backups = %v", saved)
	}
	if data, _ := os.ReadFile(saved[0]); !bytes.Equal(data, old) {
		t.Fatal("backup doesn't hold the old script")
	}
	if status, _ := h.service.Status(context.Background()); status.Console.Script != RCScriptCurrent {
		t.Fatalf("after: %s (stale console info)", status.Console.Script)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.notifications) != 1 || h.notifications[0].Severity != "info" || h.notifications[0].Metadata["backup"] != saved[0] {
		t.Fatalf("notifications = %+v", h.notifications)
	}
}

func TestRefreshRCScriptLeavesOtherScriptsAlone(t *testing.T) {
	for _, test := range []struct {
		name    string
		content []byte
		owner   string
		jailed  bool
	}{
		{name: "modified", content: append(shippedScript(t), "# local tweak\n"...)},
		{name: "package", content: shippedScript(t), owner: "sysutils/sylve"},
		{name: "jailed", content: shippedScript(t), jailed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newHarness(t)
			useRealRCScript(h, test.content)
			h.service.pkgOwner = func(context.Context, string) (string, error) { return test.owner, nil }
			h.service.jailed = func() bool { return test.jailed }
			h.service.RefreshRCScript(context.Background())
			if data, _ := os.ReadFile(h.service.rcPath); !bytes.Equal(data, test.content) {
				t.Fatal("script was rewritten")
			}
			if saved := backups(t, h); len(saved) != 0 {
				t.Fatalf("backups = %v", saved)
			}
			if len(h.notifications) != 0 {
				t.Fatalf("notifications = %+v", h.notifications)
			}
		})
	}
}

func TestInstallRCScript(t *testing.T) {
	t.Run("modified", func(t *testing.T) {
		h := newHarness(t)
		old := append(shippedScript(t), "# local tweak\n"...)
		useRealRCScript(h, old)
		update, err := h.service.InstallRCScript(context.Background())
		if err != nil || update.State != RCScriptCurrent || update.BackupPath == "" {
			t.Fatalf("update = %+v, err = %v", update, err)
		}
		if data, _ := os.ReadFile(h.service.rcPath); !bytes.Equal(data, rcScript) {
			t.Fatal("script not replaced")
		}
		if data, _ := os.ReadFile(update.BackupPath); !bytes.Equal(data, old) {
			t.Fatal("backup doesn't hold the edited script")
		}
		again, err := h.service.InstallRCScript(context.Background())
		if err != nil || again.BackupPath != "" || again.State != RCScriptCurrent {
			t.Fatalf("second install = %+v, %v", again, err)
		}
		if len(backups(t, h)) != 1 {
			t.Fatal("an up-to-date script was backed up again")
		}
	})
	for _, test := range []struct {
		name     string
		content  []byte
		owner    string
		ownerErr error
		jailed   bool
		want     error
	}{
		{name: "package", content: shippedScript(t), owner: "sysutils/sylve", want: ErrRCScriptPackage},
		{name: "missing", want: ErrRCScriptMissing},
		{name: "unknown", content: shippedScript(t), ownerErr: errors.New("pkg locked"), want: ErrRCScriptUnknown},
		{name: "jailed", content: shippedScript(t), jailed: true, want: ErrUnsupported},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newHarness(t)
			useRealRCScript(h, test.content)
			h.service.pkgOwner = func(context.Context, string) (string, error) { return test.owner, test.ownerErr }
			h.service.jailed = func() bool { return test.jailed }
			if _, err := h.service.InstallRCScript(context.Background()); !errors.Is(err, test.want) {
				t.Fatalf("err = %v, want %v", err, test.want)
			}
			if data, _ := os.ReadFile(h.service.rcPath); !bytes.Equal(data, test.content) {
				t.Fatal("script was rewritten")
			}
			if saved := backups(t, h); len(saved) != 0 {
				t.Fatalf("backups = %v", saved)
			}
		})
	}
}

func TestDiffLines(t *testing.T) {
	got := diffLines("a\nb\nc\n", "a\nB\nc\nd\n")
	want := []DiffLine{
		{Op: DiffSame, Text: "a"},
		{Op: DiffRemove, Text: "b"},
		{Op: DiffAdd, Text: "B"},
		{Op: DiffSame, Text: "c"},
		{Op: DiffAdd, Text: "d"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("diff = %+v", got)
	}

	before := "x\n1\n2\n3\n4\n5\n6\n7\n8\n9\ny\n"
	after := "X\n1\n2\n3\n4\n5\n6\n7\n8\n9\nY\n"
	got = diffLines(before, after)
	want = []DiffLine{
		{Op: DiffRemove, Text: "x"},
		{Op: DiffAdd, Text: "X"},
		{Op: DiffSame, Text: "1"},
		{Op: DiffSame, Text: "2"},
		{Op: DiffSame, Text: "3"},
		{Op: DiffGap, Count: 3},
		{Op: DiffSame, Text: "7"},
		{Op: DiffSame, Text: "8"},
		{Op: DiffSame, Text: "9"},
		{Op: DiffRemove, Text: "y"},
		{Op: DiffAdd, Text: "Y"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("collapsed diff = %+v", got)
	}
}

func TestRCScriptLiftsTheShutdownWatchdog(t *testing.T) {
	if _, err := exec.LookPath("pkill"); err != nil {
		t.Skip("pkill is not available")
	}
	script := filepath.Join(t.TempDir(), "sylve")
	if err := os.WriteFile(script, rcScript, 0o644); err != nil {
		t.Fatal(err)
	}
	const harness = `
sylve_command=/bin/echo
sylve_args=
eval "$(sed -n '/^sylve_stopprecmd()/,/^}/p' "$1")"
rc_shutdown=$2
if [ "$3" = watchdog ]; then
	sleep 30 && echo watchdog_fired &
	_rcshutdown_watchdog=$!
	until pgrep -P ${_rcshutdown_watchdog} >/dev/null; do sleep 0.05; done
fi
[ -n "$4" ] && sylve_shutdown_timeout=$4
[ -n "$5" ] && rcshutdown_timeout=$5
sylve_stopprecmd
if [ -n "${_rcshutdown_watchdog}" ]; then
	wait ${_rcshutdown_watchdog}
	echo watchdog_gone
fi
`
	for _, test := range []struct {
		name                                        string
		shutdown, watchdog, budget, rcTimeout, want string
	}{
		{"watchdog lifted, Sylve picks the budget", "reboot", "watchdog", "", "", "host shutdown-guests --budget 0\nwatchdog_gone"},
		{"watchdog lifted, the admin's budget", "reboot", "watchdog", "200", "", "host shutdown-guests --budget 200\nwatchdog_gone"},
		{"no watchdog to lift", "reboot", "", "", "90", "host shutdown-guests --budget 60"},
		{"no watchdog, a short rc timeout", "reboot", "", "", "20", "host shutdown-guests --budget 10"},
		{"not a host shutdown", "", "", "", "", ""},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		output, err := exec.CommandContext(ctx, "/bin/sh", "-c", harness, "sh", script, test.shutdown, test.watchdog, test.budget, test.rcTimeout).CombinedOutput()
		cancel()
		got := strings.TrimSpace(strings.ReplaceAll(string(output), "Terminated\n", ""))
		if err != nil || got != test.want {
			t.Errorf("%s: output %q, err %v, want %q", test.name, output, err, test.want)
		}
	}
}
