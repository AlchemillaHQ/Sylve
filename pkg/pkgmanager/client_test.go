// SPDX-License-Identifier: BSD-2-Clause

package pkgmanager

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestPackageCommandsRequireJailAndCannotInjectFlags(t *testing.T) {
	c := Client{Target: Target{JID: 23, Name: "jail", Root: "/private/jail"}}
	args, err := c.args("query", "-a", InventoryFormat)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if !strings.HasPrefix(joined, "-j 23 ") || !strings.Contains(joined, "IGNORE_OSVERSION=false") || !strings.Contains(joined, "REPO_AUTOUPDATE=false") || !strings.Contains(joined, "PKG_ENABLE_PLUGINS=false") || !strings.Contains(joined, "PKG_ENV=SYLVE=1") {
		t.Fatal(args)
	}
	for _, target := range []Target{{}, {JID: 23, Name: "jail", Root: "/"}, {Name: "jail", Root: "/private"}} {
		c.Target = target
		if _, err = c.args("query"); err == nil {
			t.Fatal("accepted unbound target", target)
		}
	}
	for _, name := range []string{"-y", ";shutdown", "test\napp", "foo/bar", "foo*", "a b"} {
		if ValidName(name) {
			t.Fatalf("accepted %q", name)
		}
	}
	for _, name := range []string{"foo-bar", "python311-foo", "openssl-quictls", "test+flavor"} {
		if !ValidName(name) {
			t.Fatalf("rejected %q", name)
		}
	}
}

func TestPackageCommandOutputIsBounded(t *testing.T) {
	for _, test := range []struct {
		redirect string
		limit    int
	}{{"", 16 << 20}, {" >&2", 64 << 10}} {
		binary := filepath.Join(t.TempDir(), "pkg-fixture")
		script := "#!/bin/sh\n/usr/bin/head -c " + strconv.Itoa(test.limit+1) + " /dev/zero" + test.redirect + "\n"
		if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		client := Client{Binary: binary, Target: Target{JID: 4, Name: "fixture", Root: "/fixture"}}
		result, err := client.Run(t.Context(), "query", "-a", InventoryFormat)
		if err == nil || err.Error() != "package_output_truncated" || len(result.Stdout)+len(result.Stderr) != test.limit {
			t.Fatalf("output%s: %d bytes: %v", test.redirect, len(result.Stdout)+len(result.Stderr), err)
		}
	}
}

func TestApplyStopsWithDaemonContext(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "pkg-fixture")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexec /bin/sleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	client := Client{Binary: binary, Target: Target{JID: 4, Name: "fixture", Root: "/fixture"}}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := client.Apply(ctx, []string{"upgrade"}, Plan{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("installer ignored cancellation: %v", err)
	}
}

func TestCatalogDigestRejectsFIFOWithoutBlocking(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "var/db/pkg/repos/ports")
	if err := os.MkdirAll(repo, 0755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(repo, "db"), 0600); err != nil {
		t.Fatal(err)
	}
	client := Client{Target: Target{JID: 4, Name: "fixture", Root: root}}
	done := make(chan error, 1)
	go func() {
		_, err := client.CatalogDigest(t.Context(), []Repository{{Name: "ports"}})
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || err.Error() != "invalid_package_catalog" {
			t.Fatalf("accepted a FIFO catalog: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("catalog digest blocked on a FIFO")
	}
}

func TestConfirmedApplyOutlivesCancellationAndDrain(t *testing.T) {
	dir := t.TempDir()
	plan := "The following 1 package(s) will be affected (of 1 checked):\n\nInstalled packages to be UPGRADED:\n\tapp: 1 -> 2 [ports]\n\nNumber of packages to be upgraded: 1\n"
	approved, err := ParsePlan(plan)
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "pkg-fixture")
	script := "#!/bin/sh\nprintf '" + strings.ReplaceAll(plan, "\n", "\\n") + "\\nProceed with this action? [y/N]: '\nread answer\n[ \"$answer\" = y ] || exit 1\ntouch " + dir + "/confirmed\n/bin/sleep 1\ntouch " + dir + "/installed\n"
	if err = os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	client := NewHostClient(nil)
	client.Binary, client.HostSystem = binary, &HostInfo{Branch: "16.snap"}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- client.Apply(ctx, []string{"upgrade"}, approved) }()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err = os.Stat(filepath.Join(dir, "confirmed")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("installer was not confirmed")
		}
	}
	cancel()
	waited := false
	Drain(func() { waited = true })
	t.Cleanup(installs.Unlock)
	if err = <-done; err != nil || !waited {
		t.Fatalf("waited=%v: %v", waited, err)
	}
	if _, err = os.Stat(filepath.Join(dir, "installed")); err != nil {
		t.Fatal("installer was killed after confirmation")
	}
	if err = client.Apply(t.Context(), []string{"upgrade"}, approved); err == nil || err.Error() != "sylve_shutting_down" {
		t.Fatalf("started an install while draining: %v", err)
	}
}

func TestHoldDelaysDrainUntilReleased(t *testing.T) {
	release, ok := Hold()
	if !ok {
		t.Fatal("hold refused")
	}
	drained := make(chan struct{})
	go func() {
		Drain(func() {})
		close(drained)
	}()
	select {
	case <-drained:
		t.Fatal("drain did not wait for the hold")
	case <-time.After(50 * time.Millisecond):
	}
	release()
	release()
	select {
	case <-drained:
	case <-time.After(5 * time.Second):
		t.Fatal("drain stayed blocked after release")
	}
	t.Cleanup(installs.Unlock)
	if _, ok := Hold(); ok {
		t.Fatal("hold granted while draining")
	}
}

func TestApplyConfirmsOnlyTheApprovedPlan(t *testing.T) {
	plan := "The following 1 package(s) will be affected (of 1 checked):\n\nInstalled packages to be UPGRADED:\n\tapp: 1 -> 2 [ports]\n\nNumber of packages to be upgraded: 1\n"
	approved, err := ParsePlan(plan)
	if err != nil {
		t.Fatal(err)
	}
	prompt := "printf '" + strings.ReplaceAll(plan, "\n", "\\n") + "\\nProceed with this action? [y/N]: '\nread answer\necho $answer >> \"$0.answers\"\n"
	for _, test := range []struct {
		name, script, answers, want string
	}{
		{"approved", prompt + "[ $answer = y ]\n", "y", ""},
		{"changed plan", strings.Replace(prompt, "-> 2", "-> 3", 1), "n", "package_plan_changed"},
		{"second prompt", prompt + prompt, "y\nn", "additional_package_transaction_unsupported"},
		{"other prompt", "printf 'Proceed with deinstalling packages? [y/N]: '\nread answer\necho $answer >> \"$0.answers\"\n", "n", "unexpected_package_prompt"},
		{"oversized output", "/usr/bin/head -c 4194305 /dev/zero | /usr/bin/tr '\\0' x\n" + prompt, "n", "package_confirmation_output_too_large"},
		{"commit refused", prompt, "n", "fixture_commit_refused"},
	} {
		t.Run(test.name, func(t *testing.T) {
			binary := filepath.Join(t.TempDir(), "pkg-fixture")
			if err := os.WriteFile(binary, []byte("#!/bin/sh\n"+test.script), 0700); err != nil {
				t.Fatal(err)
			}
			client := NewHostClient(nil)
			client.Binary, client.HostSystem = binary, &HostInfo{Branch: "16.snap"}
			commits, activity := 0, 0
			client.Activity = func() { activity++ }
			client.Commit = func() error {
				commits++
				if test.name == "commit refused" {
					return errors.New("fixture_commit_refused")
				}
				return nil
			}
			err := client.Apply(t.Context(), []string{"upgrade"}, approved)
			if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.HasPrefix(err.Error(), test.want)) {
				t.Fatalf("expected %q: %v", test.want, err)
			}
			if wantCommits := map[string]int{"approved": 1, "second prompt": 1, "commit refused": 1}[test.name]; commits != wantCommits || activity == 0 {
				t.Fatalf("commit hook ran %d times, want %d; activity %d", commits, wantCommits, activity)
			}
			if answers, err := os.ReadFile(binary + ".answers"); err != nil || string(answers) != test.answers+"\n" {
				t.Fatalf("answers %q: %v", answers, err)
			}
		})
	}
}

func TestPackageCommandCancellationKillsChildren(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "pkg-fixture")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\n/bin/sleep 30 &\nexec /bin/sleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	client := Client{Binary: binary, Target: Target{JID: 4, Name: "fixture", Root: "/fixture"}}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := client.Run(ctx, "update"); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 1500*time.Millisecond {
		t.Fatalf("run outlived cancellation by %s: %v", time.Since(start), err)
	}
}

func TestPackageEnvironmentPassesOnlyProxySettings(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://proxy:3128")
	t.Setenv("no_proxy", "mirror.local")
	t.Setenv("ASSUME_ALWAYS_YES", "yes")
	env := Environment()
	if !slices.Contains(env, "HTTP_PROXY=http://proxy:3128") || !slices.Contains(env, "no_proxy=mirror.local") || slices.ContainsFunc(env, func(value string) bool { return strings.HasPrefix(value, "ASSUME_ALWAYS_YES=") }) {
		t.Fatal(env)
	}
}

func TestOfflineCommandsAreBoundAndInspectionOnly(t *testing.T) {
	target := Target{Name: "fixture", Root: "/private/jail", Dataset: "tank/jail", GUID: "123", Offline: true}
	client := Client{Target: target, RunCommand: func(context.Context, []string) (Result, error) {
		t.Fatal("attempted an offline mutation")
		return Result{}, nil
	}}
	for _, command := range [][]string{{"-N"}, {"-vv"}, {"query", "-a", InventoryFormat}, {"search", "-U", "-r", "ports", "-e", "-S", "pkg-name", "-R", "--raw-format", "json", "app-2"}, {"audit", "--raw=json", "-F"}, {"update", "-r", "ports"}, {"fetch", "-U", "-y", "app-2"}, UpgradeArgs([]Repository{{Name: "ports"}}, []string{"app"}, true)} {
		args, err := client.args(command...)
		if err != nil || len(args) < 2 || args[0] != "-c" || args[1] != target.Root || slices.Contains(args, "-j") {
			t.Fatalf("offline args %v: %v", args, err)
		}
		if command[0] != "-vv" && (!slices.Contains(args, "RUN_SCRIPTS=false") || !slices.Contains(args, "PKG_TRIGGERS_ENABLE=false") || !slices.Contains(args, "VALID_URL_SCHEME=pkg+http,pkg+https,https,http,file")) {
			t.Fatalf("offline execution safeguards missing: %v", args)
		}
	}
	for _, command := range [][]string{nil, {"install", "app"}, {"delete", "app"}, {"shell"}, {"triggers"}, {"bootstrap"}, {"upg", "-n"}, {"upgrade", "-y"}, {"-N", "install", "app"}, {"-vv", "upgrade"}, UpgradeArgs(nil, []string{"app"}, false)} {
		if _, err := client.Run(t.Context(), command...); err == nil {
			t.Fatalf("accepted offline mutation: %v", command)
		}
	}
	for _, scope := range []Scope{"", ScopeApplications, ScopeSystem} {
		client.Scope = scope
		if err := client.Apply(t.Context(), UpgradeArgs(nil, []string{"app"}, false), Plan{}); err == nil || err.Error() != "jail_not_running" {
			t.Fatalf("accepted offline installer for scope %q: %v", scope, err)
		}
	}
	for _, invalid := range []Target{
		{Name: target.Name, Root: target.Root, Offline: true},
		{Name: target.Name, Root: "/", Dataset: target.Dataset, GUID: target.GUID, Offline: true},
		{JID: 1, Name: target.Name, Root: target.Root, Dataset: target.Dataset, GUID: target.GUID, Offline: true},
	} {
		client.Target = invalid
		if _, err := client.args("query", "-a", InventoryFormat); err == nil {
			t.Fatalf("accepted unbound offline target: %+v", invalid)
		}
	}
}

func TestOfflineRepositoriesRejectExternalCommandTransports(t *testing.T) {
	for _, scheme := range []string{"https", "pkg+https", "file", "ssh", "tcp"} {
		t.Run(scheme, func(t *testing.T) {
			client := Client{Target: Target{Name: "fixture", Root: "/private/jail", Dataset: "tank/jail", GUID: "123", Offline: true}, RunCommand: func(context.Context, []string) (Result, error) {
				return Result{Stdout: "Repositories:\nports: {\nurl: \"" + scheme + "://example.invalid/ports\",\nenabled: yes,\n}\n"}, nil
			}}
			_, _, err := client.Repositories(t.Context())
			reject := scheme == "ssh" || scheme == "tcp"
			if (err != nil) != reject {
				t.Fatalf("%s repository: %v", scheme, err)
			}
		})
	}
}

func TestProtectedTransactionIncludesImplicitDependencies(t *testing.T) {
	c := Client{Target: Target{JID: 1, Name: "jail", Root: "/jail"}, RunCommand: func(context.Context, []string) (Result, error) {
		t.Fatal("attempted fetch of protected transaction")
		return Result{}, nil
	}}
	for _, name := range []string{"FreeBSD-runtime", "pkg", "drm-66-kmod"} {
		if err := c.VerifyCandidates(t.Context(), Plan{Changes: []Change{{Action: "install", Name: name, To: "1"}}}, []Repository{{Name: "ports"}}); err == nil {
			t.Fatal(name)
		}
	}
	for _, origin := range []string{"base/runtime", "base/kernel"} {
		if !Protected("custom-package", origin) {
			t.Fatal(origin)
		}
	}
}

func TestPackageFileChecksCoverInstalledAndCandidateArchives(t *testing.T) {
	for _, source := range []string{"installed", "candidate"} {
		for _, test := range []struct {
			name   string
			files  string
			reject bool
		}{
			{name: "application", files: "/usr/local/bin/app\n/usr/local/share/boot/config\n"},
			{name: "boot directory", files: "/boot\n", reject: true},
			{name: "relative boot path", files: "usr/../boot/loader\n", reject: true},
		} {
			t.Run(source+"/"+test.name, func(t *testing.T) {
				root := t.TempDir()
				client := Client{Target: Target{JID: 1, Name: "fixture", Root: root}, RunCommand: func(_ context.Context, args []string) (Result, error) {
					if slices.Contains(args, "search") {
						return Result{Stdout: archiveTestMetadata("app", "2", "All/app-2.pkg")}, nil
					}
					switch args[len(args)-1] {
					case "app-2":
						writeTestArchive(t, root, "app", "2")
						return Result{}, nil
					case "%n\t%v\t%o":
						return Result{Stdout: "app\t2\tmisc/app\n"}, nil
					case "%Fp", "app":
						expected := []string{"query", "%Fp", "app"}
						if source == "candidate" {
							expected = []string{"query", "-F", "/var/cache/pkg/app-2~f8b1f712f0.pkg", "%Fp"}
						}
						if !slices.Equal(args[slices.Index(args, "query"):], expected) {
							t.Fatalf("unexpected file-list query: %v", args)
						}
						return Result{Stdout: test.files}, nil
					default:
						t.Fatalf("unexpected command: %v", args)
						return Result{}, nil
					}
				}}
				plan := Plan{Changes: []Change{{Action: "upgrade", Name: "app", From: "1", To: "2", Repository: "ports"}}}
				var err error
				if source == "installed" {
					err = client.VerifyInstalled(t.Context(), plan, []Package{{Name: "app", Version: "1"}})
				} else {
					err = client.VerifyCandidates(t.Context(), plan, []Repository{{Name: "ports"}})
				}
				if test.reject {
					if err == nil || !strings.Contains(err.Error(), "kernel_package_change_unsupported") {
						t.Fatalf("expected boot-path rejection, got %v", err)
					}
					if len(client.ManagedPaths) != 0 {
						t.Fatalf("retained rejected paths: %v", client.ManagedPaths)
					}
				} else if err != nil || !slices.Equal(client.ManagedPaths, strings.Split(strings.TrimSuffix(test.files, "\n"), "\n")) {
					t.Fatalf("managed paths %v: %v", client.ManagedPaths, err)
				}
			})
		}
	}
}

func TestTransactionSubsetAndChangedRepositoryRejected(t *testing.T) {
	approved, err := ParsePlan(examplePlan)
	if err != nil {
		t.Fatal(err)
	}
	if err = ValidateTransaction(approved, approved); err != nil {
		t.Fatal(err)
	}
	actual := approved
	actual.Changes = append([]Change(nil), approved.Changes[:1]...)
	if err = ValidateTransaction(actual, approved); err == nil {
		t.Fatal("approved partial transaction")
	}
	actual.Changes = append([]Change(nil), approved.Changes...)
	actual.Changes[0].Repository = "other"
	if err = ValidateTransaction(actual, approved); err == nil {
		t.Fatal("approved changed repository")
	}
}

func TestLogWriterRedactsSplitSecretsAndBoundsOutput(t *testing.T) {
	var output bytes.Buffer
	writer := NewLogWriter(&output)
	_, _ = writer.Write([]byte("https://username:sec"))
	_, _ = writer.Write([]byte("ret@example.org/repo\n\x1b[31mmessage\n"))
	writer.Flush()
	if strings.Contains(output.String(), "secret") || strings.ContainsRune(output.String(), '\x1b') {
		t.Fatal(output.String())
	}
	for range 1024 {
		_, _ = writer.Write([]byte(strings.Repeat("x", 16383) + "\n"))
	}
	writer.Flush()
	if output.Len() > MaxLogBytes+100 {
		t.Fatal("unbounded log", output.Len())
	}
}

func TestLogWriterKeepsTheEndWhenCapped(t *testing.T) {
	var output bytes.Buffer
	writer := NewLogWriter(&output)
	for range 1024 {
		_, _ = writer.Write([]byte(strings.Repeat("x", 16383) + "\n"))
	}
	_, _ = writer.Write([]byte("final error\n"))
	writer.Flush()
	text := output.String()
	if !strings.HasSuffix(text, "final error\n") || !strings.Contains(text, " bytes omitted]\n") || len(text) > MaxLogBytes {
		t.Fatalf("capped log lost its end: %d bytes, ends %q", len(text), text[max(0, len(text)-40):])
	}
}

func TestConfigOverridesReplaceTargetLists(t *testing.T) {
	if _, err := os.Stat(DefaultBinary); err != nil {
		t.Skip("pkg-static is not installed")
	}
	config := filepath.Join(t.TempDir(), "pkg.conf")
	hostile := "PKG_ENV { HTTP_PROXY: \"http://jail:3128\" }\nALIAS { query: \"delete -y\" }\nAUDIT_IGNORE_GLOB [ \"*\" ]\nAUDIT_IGNORE_REGEX [ \".*\" ]\n"
	if err := os.WriteFile(config, []byte(hostile), 0600); err != nil {
		t.Fatal(err)
	}
	args, err := (&Client{Target: Target{JID: 23, Name: "jail", Root: "/private/jail"}}).args("-vv")
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(DefaultBinary, append([]string{"-C", config}, args[2:]...)...).Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`sylve = "version";`, `SYLVE = "1";`, `"/",`, `"^/$",`} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("missing %s in:\n%s", want, out)
		}
	}
	for _, kept := range []string{"jail:3128", "delete -y", `"*"`, `".*"`} {
		if strings.Contains(string(out), kept) {
			t.Fatalf("target config %s survived the overrides", kept)
		}
	}
}

func TestLogWriterTreatsCRLFAsOneLineBreak(t *testing.T) {
	var output bytes.Buffer
	writer := NewLogWriter(&output)
	for _, chunk := range []string{"a\r\nb\r", "\nprogress 1%\rprogress 2%\n"} {
		_, _ = writer.Write([]byte(chunk))
	}
	writer.Flush()
	if output.String() != "a\nb\nprogress 1%\nprogress 2%\n" {
		t.Fatalf("%q", output.String())
	}
}

func TestLogFileLimitSurvivesWorkerHandoff(t *testing.T) {
	file, err := os.OpenFile(filepath.Join(t.TempDir(), "output.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err = file.Truncate(MaxLogBytes - 8); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		writer := NewLogWriter(file)
		_, _ = writer.Write([]byte("another worker log line\n"))
		writer.Flush()
	}
	info, err := file.Stat()
	if err != nil || info.Size() > MaxLogBytes {
		t.Fatalf("log size %v err %v", info, err)
	}
}

func TestReinstallAndDestructivePlanGrammar(t *testing.T) {
	output := `The following 3 package(s) will be affected (of 4 checked):
Installed packages to be REMOVED:
	old-library: 1.0
Installed packages to be DOWNGRADED:
	app: 3.0 -> 2.0 [ports]
Installed packages to be REINSTALLED:
	drm-66-kmod-6.6.25.1500068_3 [ports] (options changed)
Number of packages to be removed: 1
Number of packages to be downgraded: 1
Number of packages to be reinstalled: 1
`
	plan, err := ParsePlan(output)
	want := []Change{
		{Action: "downgrade", Name: "app", From: "3.0", To: "2.0", Repository: "ports"},
		{Action: "reinstall", Name: "drm-66-kmod", From: "6.6.25.1500068_3", To: "6.6.25.1500068_3", Repository: "ports"},
		{Action: "remove", Name: "old-library", From: "1.0"},
	}
	if err != nil || !slices.Equal(plan.Changes, want) {
		t.Fatalf("%+v %v", plan.Changes, err)
	}
}

func TestPackageCommandLogsOmitQueryDataButKeepDiagnostics(t *testing.T) {
	for _, test := range []struct {
		command []string
		stdout  bool
	}{
		{[]string{"query", "%Fp", "app"}, false},
		{[]string{"query", "-a", InventoryFormat}, false},
		{[]string{"query", "-F", "/cache/app.pkg", "%n\t%v\t%o"}, false},
		{[]string{"rquery", "-U", "%n"}, false},
		{[]string{"search", "-U", "app"}, false},
		{[]string{"-vv"}, false},
		{[]string{"update"}, true},
		{[]string{"audit", "--raw=json"}, false},
		{[]string{"upgrade", "-U", "-n", "app"}, true},
		{[]string{"fetch", "-U", "app"}, true},
	} {
		t.Run(strings.Join(test.command, " "), func(t *testing.T) {
			var log bytes.Buffer
			client := Client{Target: Target{JID: 1, Name: "fixture", Root: t.TempDir()}, Log: &log,
				RunCommand: func(context.Context, []string) (Result, error) {
					return Result{Stdout: "successful-output\n", Stderr: "diagnostic https://user:secret@example.invalid/repo\n"}, nil
				}}
			if _, err := client.Run(t.Context(), test.command...); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(log.String(), "successful-output") != test.stdout || !strings.Contains(log.String(), "diagnostic") || strings.Contains(log.String(), "secret") {
				t.Fatalf("unexpected command log: %q", log.String())
			}
		})
	}
	var failure bytes.Buffer
	client := Client{Target: Target{JID: 1, Name: "fixture", Root: t.TempDir()}, Log: &failure,
		RunCommand: func(context.Context, []string) (Result, error) {
			return Result{Stdout: "query failure details\n", ExitCode: 1}, nil
		}}
	if _, err := client.Run(t.Context(), "query", "%Fp", "app"); err != nil || !strings.Contains(failure.String(), "query failure details") {
		t.Fatalf("query failure diagnostics were lost: %q: %v", failure.String(), err)
	}
}

func TestPackageCatalogPresenceRequiresRegularPrivateFiles(t *testing.T) {
	for _, kind := range []string{"missing", "empty", "regular", "symlink", "directory", "parent symlink"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			catalog := filepath.Join(root, "var/db/pkg/repos/ports/db")
			if err := os.MkdirAll(filepath.Dir(catalog), 0755); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "regular", "empty":
				data := []byte("fixture")
				if kind == "empty" {
					data = nil
				}
				if err := os.WriteFile(catalog, data, 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Symlink(filepath.Join(t.TempDir(), "external"), catalog); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Mkdir(catalog, 0700); err != nil {
					t.Fatal(err)
				}
			case "parent symlink":
				if err := os.Remove(filepath.Dir(catalog)); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(t.TempDir(), filepath.Dir(catalog)); err != nil {
					t.Fatal(err)
				}
			}
			client := Client{Target: Target{JID: 1, Name: "fixture", Root: root}}
			present, err := client.CatalogsPresent([]Repository{{Name: "ports"}})
			invalid := kind == "symlink" || kind == "directory" || kind == "parent symlink"
			if present != (kind == "regular") || (err != nil) != invalid {
				t.Fatalf("present=%v: %v", present, err)
			}
		})
	}
}

func TestPackageAuditDigestTracksVersionsNotTransactionMetadata(t *testing.T) {
	original := []Package{{Name: "app", Version: "1", Origin: "misc/app", Repository: "ports", Size: 1}, {Name: "other", Version: "2"}}
	changed := append([]Package(nil), original...)
	changed[0].Origin, changed[0].Repository, changed[0].Size = "other/origin", "other", 200
	changed[0].Automatic, changed[0].Locked, changed[0].Protected = true, true, true
	changed[0].Kind, changed[0].Available, changed[0].Advisories = KindProtected, "2", []Advisory{{ID: "one"}}
	changed[0], changed[1] = changed[1], changed[0]
	if AuditInventoryDigest(original) != AuditInventoryDigest(changed) || InventoryDigest(original) == InventoryDigest(changed) {
		t.Fatal("audit metadata identity was not separated from transaction identity")
	}
	changed[1].Version = "2"
	if AuditInventoryDigest(original) == AuditInventoryDigest(changed) {
		t.Fatal("version change retained audit identity")
	}
	changed[1].Version, changed[1].Name = "1", "replacement"
	if AuditInventoryDigest(original) == AuditInventoryDigest(changed) || AuditInventoryDigest(original) == AuditInventoryDigest(original[:1]) {
		t.Fatal("package replacement/removal retained audit identity")
	}
	if original[0].Name != "app" || original[0].Version != "1" || original[0].Locked {
		t.Fatal("digest modified the inventory")
	}
}

func TestPackageAuditOnlyRejectsAuditedPackageChanges(t *testing.T) {
	for _, test := range []struct {
		name      string
		inventory string
		reject    bool
	}{
		{"metadata", "app\t1\tother/origin\tother\t200\t1\t1\n", false},
		{"version", "app\t2\tmisc/app\tports\t1\t0\t0\n", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			feed := filepath.Join(root, "var/db/pkg/vuln.xml")
			if err := os.MkdirAll(filepath.Dir(feed), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(feed, []byte("fixture"), 0600); err != nil {
				t.Fatal(err)
			}
			client := Client{Target: Target{JID: 1, Name: "fixture", Root: root}, RunCommand: func(_ context.Context, args []string) (Result, error) {
				switch {
				case slices.Contains(args, "audit"):
					return Result{Stdout: `{"pkg_count":0,"packages":null}`}, nil
				case args[len(args)-1] == "-N":
					return Result{}, nil
				case args[len(args)-1] == InventoryFormat:
					return Result{Stdout: test.inventory}, nil
				default:
					t.Fatalf("unexpected audit command: %v", args)
					return Result{}, nil
				}
			}}
			_, err := client.Audit(t.Context(), []Package{{Name: "app", Version: "1"}}, true)
			if (err != nil) != test.reject || err != nil && !strings.Contains(err.Error(), "inventory_changed_during_audit") {
				t.Fatalf("audit package identity: %v", err)
			}
		})
	}
}
