// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package hostupdates

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	"github.com/alchemillahq/sylve/pkg/pkgmanager"
	"github.com/alchemillahq/sylve/pkg/sylveupdate"
	"github.com/google/uuid"
)

func fixtureArch() string {
	if runtime.GOARCH == "arm64" {
		return "aarch64"
	}
	return runtime.GOARCH
}

func hostFixture(upgrade func(args []string) string) func(io.Writer) *pkgmanager.Client {
	return func(log io.Writer) *pkgmanager.Client {
		client := pkgmanager.NewHostClient(log)
		client.HostOSVersion = func() (uint32, error) { return 1600001, nil }
		client.RunCommand = func(_ context.Context, args []string) (pkgmanager.Result, error) {
			switch {
			case slices.Contains(args, "-N"), slices.Contains(args, "update"):
				return pkgmanager.Result{}, nil
			case slices.Contains(args, "which"):
				return pkgmanager.Result{Stdout: "base/FreeBSD-runtime\n"}, nil
			case slices.Contains(args, "query") && slices.Contains(args, "-a"):
				return pkgmanager.Result{Stdout: "FreeBSD-runtime\t16.snap20261019120000\tbase/FreeBSD-runtime\tbase\t10\t0\t0\n" +
					"FreeBSD-clibs\t16.snap20261019120000\tbase/FreeBSD-clibs\tbase\t10\t0\t0\n" +
					"FreeBSD-old\t16.snap20261019120000\tbase/FreeBSD-old\tbase\t10\t0\t0\n" +
					"pkg\t2.9.4\tports-mgmt/pkg\tbase\t10\t0\t0\n" +
					"app\t1\tmisc/app\tbase\t10\t0\t0\n"}, nil
			case slices.Contains(args, "query"):
				return pkgmanager.Result{Stdout: "FreeBSD-runtime\t16.snap20261019120000\tbase/FreeBSD-runtime\tFreeBSD:16:" + fixtureArch() + "\t/\tFreeBSD_version\t1600001\n"}, nil
			case slices.Contains(args, "-vv"):
				return pkgmanager.Result{Stdout: "Repositories:\n  base: {\n    url: \"pkg+https://pkg.freebsd.org/base_latest\",\n    enabled: yes\n  }\n"}, nil
			case slices.Contains(args, "audit"):
				return pkgmanager.Result{Stdout: "{\"pkg_count\":0,\"packages\":{}}\n"}, nil
			case slices.Contains(args, "upgrade"):
				return pkgmanager.Result{Stdout: upgrade(args)}, nil
			}
			return pkgmanager.Result{}, fmt.Errorf("unexpected command: %v", args)
		}
		return client
	}
}

func runCheck(t *testing.T, s *Service) models.HostUpdateOperation {
	t.Helper()
	one := uint(1)
	op := models.HostUpdateOperation{UUID: uuid.NewString(), Action: "check", Active: &one}
	if err := s.DB.Create(&op).Error; err != nil {
		t.Fatal(err)
	}
	s.execute(op, nil)
	if err := s.DB.First(&op, op.ID).Error; err != nil {
		t.Fatal(err)
	}
	return op
}

const pkgFirstPlan = "The following 1 package(s) will be affected (of 1 checked):\n\nInstalled packages to be UPGRADED:\n\tpkg: 2.9.4 -> 2.9.5 [base]\n\nNumber of packages to be upgraded: 1\n"

func TestCheckListsEveryUpdateWhenPkgGoesFirst(t *testing.T) {
	s := testService(t)
	s.probe = func() error { return nil }
	s.client = hostFixture(func(args []string) string {
		if args[len(args)-1] == "pkg" {
			return pkgFirstPlan
		}
		return "The following 2 package(s) will be affected (of 5 checked):\n\nInstalled packages to be UPGRADED:\n\tpkg: 2.9.4 -> 2.9.5 [base]\n\tapp: 1 -> 2 [base]\n\nNumber of packages to be upgraded: 2\n"
	})
	op := runCheck(t, s)
	state, err := s.state()
	if err != nil || op.Status != "success" || len(state.Available.Changes) != 2 || state.AvailableBlocked != "" {
		t.Fatalf("the pending pkg upgrade hid the other update: %+v %+v %v", op, state.Available, err)
	}
	view, err := s.Get(t.Context())
	if err != nil || !view.ManagerPending {
		t.Fatalf("pkg-first not reported: %+v %v", view, err)
	}
	var event models.HostUpdateEvent
	if err = s.DB.Where("kind = ?", "system.updates.available.host").First(&event).Error; err != nil || !strings.HasPrefix(event.Body, "2 package changes are available") {
		t.Fatalf("notification counted only pkg: %+v %v", event, err)
	}
}

func TestPkgFirstPreviewListsEverything(t *testing.T) {
	s := testService(t)
	s.probe = func() error { return nil }
	fixture, catalogs := hostFixture(func(args []string) string {
		if args[len(args)-1] == "pkg" {
			return pkgFirstPlan
		}
		return "The following 2 package(s) will be affected (of 5 checked):\n\nInstalled packages to be UPGRADED:\n\tpkg: 2.9.4 -> 2.9.5 [base]\n\tapp: 1 -> 2 [base]\n\nNumber of packages to be upgraded: 2\n"
	}), fixtureCatalog(t, "base")
	s.client = func(log io.Writer) *pkgmanager.Client {
		client := fixture(log)
		client.CatalogRoot = catalogs
		return client
	}
	one := uint(1)
	op := models.HostUpdateOperation{UUID: uuid.NewString(), Action: "packages-preview", Active: &one}
	if err := s.DB.Create(&op).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.readOperation(t.Context(), &op, nil, io.Discard); err != nil || op.PlanID == "" {
		t.Fatalf("preview: %+v %v", op, err)
	}
	job, err := s.Job(t.Context(), op.ID)
	if err != nil || job.Plan == nil || len(job.Plan.Transaction.Changes) != 2 || len(job.Plan.Selection) != 0 || job.Plan.Manager == nil || len(job.Plan.Manager.Changes) != 1 || job.Plan.Manager.Changes[0].Name != "pkg" {
		t.Fatalf("the preview didn't list everything with pkg first: %+v %v", job.Plan, err)
	}
	state, err := s.state()
	if err != nil || len(state.Available.Changes) != 2 {
		t.Fatalf("the preview replaced the full list: %+v %v", state.Available, err)
	}
}

func TestPkgFirstApplyUpgradesPkgThenTheRest(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprintf("rest changed=%v", changed), func(t *testing.T) {
			repository, dir := "ports", t.TempDir()
			catalogs := fixtureCatalog(t, repository)
			s := testService(t)
			s.probe = func() error { return nil }
			s.restart = func() {}
			done := func(name string) bool {
				_, err := os.Stat(filepath.Join(dir, name+"-upgraded"))
				return err == nil
			}
			version := func(name string) string {
				switch {
				case name == "pkg" && done("pkg"):
					return "2.9.4"
				case name == "pkg":
					return "2.8.4"
				case name == "app" && done("app"):
					return "2"
				case name == "app":
					return "1"
				}
				return "15.0"
			}
			origins := map[string]string{"FreeBSD-clibs": "base/FreeBSD-clibs", "FreeBSD-runtime": "base/FreeBSD-runtime", "pkg": "ports-mgmt/pkg", "app": "misc/app"}
			metadata := func(name, version string) string {
				prefix := "/usr/local"
				if strings.HasPrefix(name, "FreeBSD-") {
					prefix = "/"
				}
				return fmt.Sprintf("%s\t%s\t%s\tFreeBSD:15:%s\t%s\tFreeBSD_version\t1500000\n", name, version, origins[name], fixtureArch(), prefix)
			}
			upgrade := func(lines ...string) string {
				return fmt.Sprintf("The following %d package(s) will be affected (of 4 checked):\n\nInstalled packages to be UPGRADED:\n%s\nNumber of packages to be upgraded: %d\n", len(lines), strings.Join(lines, ""), len(lines))
			}
			pkgLine, appLine := "\tpkg: 2.8.4 -> 2.9.4 [ports]\n", "\tapp: 1 -> 2 [ports]\n"
			archive := []byte("fixture archive")
			sum := sha256.Sum256(archive)
			script := "#!/bin/sh\ncase \"$*\" in\n*\" pkg\") step=pkg ;;\n*) step=app ;;\nesac\ncat \"" + dir + "/$step.plan\"\nprintf 'Proceed with this action? [y/N]: '\nread answer\n[ \"$answer\" = y ] || exit 1\ntouch \"" + dir + "/$step-upgraded\"\n"
			if err := errors.Join(
				os.Mkdir(filepath.Join(dir, "All"), 0755),
				os.WriteFile(filepath.Join(dir, "All", "pkg-2.9.4.pkg"), archive, 0644),
				os.WriteFile(filepath.Join(dir, "All", "app-2.pkg"), archive, 0644),
				os.WriteFile(filepath.Join(dir, "pkg.plan"), []byte(upgrade(pkgLine)), 0600),
				os.WriteFile(filepath.Join(dir, "app.plan"), []byte(upgrade(appLine)), 0600),
				os.WriteFile(filepath.Join(dir, "pkg-static"), []byte(script), 0700),
			); err != nil {
				t.Fatal(err)
			}
			s.client = func(log io.Writer) *pkgmanager.Client {
				client := pkgmanager.NewHostClient(log)
				client.Binary, client.CatalogRoot = filepath.Join(dir, "pkg-static"), catalogs
				client.HostOSVersion = func() (uint32, error) { return 1500000, nil }
				client.RunCommand = func(_ context.Context, args []string) (pkgmanager.Result, error) {
					query, last, format := slices.Contains(args, "query"), args[len(args)-1], args[len(args)-2]
					switch {
					case slices.Contains(args, "-N"), slices.Contains(args, "update"):
						return pkgmanager.Result{}, nil
					case slices.Contains(args, "which"):
						return pkgmanager.Result{Stdout: "base/FreeBSD-runtime\n"}, nil
					case slices.Contains(args, "-vv"):
						return pkgmanager.Result{Stdout: "Repositories:\n" + repository + ": {\nurl: \"file://" + dir + "\",\nenabled: yes\n}\n"}, nil
					case slices.Contains(args, "upgrade") && last == "pkg" && done("pkg"):
						return pkgmanager.Result{Stdout: "Your packages are up to date.\n"}, nil
					case slices.Contains(args, "upgrade") && last == "pkg":
						return pkgmanager.Result{Stdout: upgrade(pkgLine)}, nil
					case slices.Contains(args, "upgrade") && done("pkg") && changed:
						return pkgmanager.Result{Stdout: upgrade("\tapp: 1 -> 3 [ports]\n")}, nil
					case slices.Contains(args, "upgrade") && done("pkg"):
						return pkgmanager.Result{Stdout: upgrade(appLine)}, nil
					case slices.Contains(args, "upgrade"):
						return pkgmanager.Result{Stdout: upgrade(appLine, pkgLine)}, nil
					case slices.Contains(args, "search"):
						index := strings.LastIndex(last, "-")
						name, to := last[:index], last[index+1:]
						return pkgmanager.Result{Stdout: fmt.Sprintf(`[{"name":%q,"version":%q,"repopath":"All/%s-%s.pkg","sum":%q,"pkgsize":%d}]`, name, to, name, to, hex.EncodeToString(sum[:]), len(archive))}, nil
					case slices.Contains(args, "audit"):
						return pkgmanager.Result{ExitCode: 1, Stderr: "fixture audit unavailable"}, nil
					case query && slices.Contains(args, "-a"):
						var inventory strings.Builder
						for _, name := range []string{"FreeBSD-clibs", "FreeBSD-runtime", "app", "pkg"} {
							fmt.Fprintf(&inventory, "%s\t%s\t%s\t%s\t10\t0\t0\n", name, version(name), origins[name], repository)
						}
						return pkgmanager.Result{Stdout: inventory.String()}, nil
					case query && (last == "%Fp" || format == "%Fp"):
						return pkgmanager.Result{Stdout: "/usr/local/share/fixture\n"}, nil
					case query && slices.Contains(args, "-F"):
						base := strings.TrimSuffix(filepath.Base(args[slices.Index(args, "-F")+1]), ".pkg")
						index := strings.LastIndex(base, "-")
						return pkgmanager.Result{Stdout: metadata(base[:index], base[index+1:])}, nil
					case query && last == "FreeBSD-runtime":
						return pkgmanager.Result{Stdout: metadata(last, "15.0")}, nil
					}
					t.Errorf("unexpected command: %v", args)
					return pkgmanager.Result{}, errors.New("unexpected_command")
				}
				return client
			}
			preview := models.HostUpdateOperation{UUID: uuid.NewString(), Action: "packages-preview"}
			if err := s.DB.Create(&preview).Error; err != nil {
				t.Fatal(err)
			}
			if err := s.readOperation(t.Context(), &preview, nil, io.Discard); err != nil {
				t.Fatal(err)
			}
			op := models.HostUpdateOperation{UUID: uuid.NewString(), Action: "packages-apply", PlanID: preview.PlanID}
			if err := s.DB.Create(&op).Error; err != nil {
				t.Fatal(err)
			}
			if err := s.DB.Model(&models.HostUpdatePlan{}).Where("id = ?", op.PlanID).Update("applied_operation_id", op.ID).Error; err != nil {
				t.Fatal(err)
			}
			s.jobID = op.ID
			message, err := s.apply(t.Context(), &op, io.Discard)
			if !done("pkg") {
				t.Fatalf("pkg was not upgraded first: %q %v", message, err)
			}
			if changed {
				if code(err) != "host_update_plan_changed_after_pkg" || !errors.As(err, new(onlyManager)) || done("app") || message != "pkg was upgraded. The remaining packages were not installed; preview them again." {
					t.Fatalf("a different plan from the new pkg was installed or misreported: %q %v app=%v", message, err, done("app"))
				}
				return
			}
			if err != nil || !done("app") || op.Phase != "auditing" || !strings.HasPrefix(message, "Update complete.") {
				t.Fatalf("the remaining packages were not installed in the same run: %q %v app=%v phase=%s", message, err, done("app"), op.Phase)
			}
		})
	}
}

func TestUpdatesSylveCannotInstallStayVisible(t *testing.T) {
	s := testService(t)
	s.probe = func() error { return nil }
	s.client = hostFixture(func(args []string) string {
		if args[len(args)-1] == "pkg" {
			return "Your packages are up to date.\n"
		}
		return "The following 2 package(s) will be affected (of 5 checked):\n\nInstalled packages to be REMOVED:\n\tFreeBSD-old: 16.snap20261019120000\n\nInstalled packages to be UPGRADED:\n\tapp: 1 -> 2 [base]\n\nNumber of packages to be removed: 1\nNumber of packages to be upgraded: 1\n"
	})
	op := runCheck(t, s)
	state, err := s.state()
	if err != nil || op.Status != "success" || state.CheckedAt == nil || len(state.Available.Changes) != 2 || state.FailureCount != 0 || state.CheckError != "" {
		t.Fatalf("a base removal blocked the check: %+v %+v %v", op, state, err)
	}
	if code(errors.New(state.AvailableBlocked)) != "host_base_transaction_unsupported" || !strings.Contains(state.AvailableBlocked, "FreeBSD-old") {
		t.Fatalf("blocked reason: %q", state.AvailableBlocked)
	}
	var event models.HostUpdateEvent
	if err = s.DB.Where("kind = ?", "system.updates.available.host").First(&event).Error; err != nil || !strings.Contains(event.Body, "remove or downgrade a base package (FreeBSD-old)") || !strings.Contains(event.Body, "command line") {
		t.Fatalf("notification did not explain the block: %+v %v", event, err)
	}
}

func TestStalePlanSaysNothingWasInstalled(t *testing.T) {
	s := testService(t)
	s.probe = func() error { return nil }
	ran := false
	s.client = hostFixture(func([]string) string {
		ran = true
		return "Your packages are up to date.\n"
	})
	if err := s.DB.Model(&models.HostUpdateState{ID: 1}).Updates(map[string]any{"check_inventory_hash": "known", "audit_inventory_hash": "known"}).Error; err != nil {
		t.Fatal(err)
	}
	one := uint(1)
	op := models.HostUpdateOperation{UUID: uuid.NewString(), Action: "packages-apply", Active: &one, PlanID: uuid.NewString()}
	if err := s.DB.Create(&op).Error; err != nil {
		t.Fatal(err)
	}
	plan := models.HostUpdatePlan{ID: op.PlanID, Kind: "packages", InventoryHash: "what-the-user-approved", ExecutableHash: s.runningDigest, ExpiresAt: time.Now().Add(time.Minute), AppliedOperationID: &op.ID}
	if err := s.DB.Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	s.execute(op, nil)
	if err := s.DB.First(&op, op.ID).Error; err != nil {
		t.Fatal(err)
	}
	state, err := s.state()
	if err != nil || ran || op.Status != "failed" || op.Error != "host_update_plan_stale" || op.Result != nothingInstalled || state.CheckInventoryHash != "known" || state.AuditInventoryHash != "known" {
		t.Fatalf("a stale plan was reported as a possible change: %+v %+v %v", op, state, err)
	}
	var event models.HostUpdateEvent
	if err = s.DB.Where("kind = ?", "system.updates.operation.host").First(&event).Error; err != nil || event.Title != "Host update not installed" || event.Severity != "info" || !strings.HasPrefix(event.Body, nothingInstalled) {
		t.Fatalf("notification: %+v %v", event, err)
	}
}

func TestApplyCanBeStoppedUntilPkgIsToldToProceed(t *testing.T) {
	s := testService(t)
	s.probe = func() error { return nil }
	entered := make(chan struct{}, 1)
	s.client = func(log io.Writer) *pkgmanager.Client {
		client := pkgmanager.NewHostClient(log)
		client.RunCommand = func(ctx context.Context, _ []string) (pkgmanager.Result, error) {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-ctx.Done()
			return pkgmanager.Result{}, context.Cause(ctx)
		}
		return client
	}
	s.installed = func(context.Context) sylveupdate.Installed {
		return sylveupdate.Installed{Mode: "package", SHA256: s.runningDigest, Path: s.executable, Version: s.version}
	}
	plan := models.HostUpdatePlan{ID: uuid.NewString(), Kind: "packages", ExecutableHash: s.runningDigest, ExpiresAt: time.Now().Add(time.Minute)}
	if err := s.DB.Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	job, err := s.Start(t.Context(), "packages-apply", Request{PlanID: plan.ID, Acknowledge: true}, "tester")
	if err != nil || job.Plan == nil || job.Plan.ID != plan.ID || job.Plan.ExpiresIn <= 0 {
		t.Fatalf("start: %+v %v", job, err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("pre-flight not reached")
	}
	if _, err = s.Cancel(t.Context(), job.ID); err != nil {
		t.Fatalf("an apply that hadn't installed anything couldn't be stopped: %v", err)
	}
	if err = s.confirm(job.ID); !errors.Is(err, errCancelled) {
		t.Fatalf("pkg could still be told to proceed after a stop: %v", err)
	}
	job = waitJob(t, s, job.ID)
	if job.Status != "cancelled" || job.Result != nothingInstalled || eventCount(t, s, "operation") != 0 {
		t.Fatalf("stopped apply: %+v", job)
	}
	s.jobMu.Lock()
	s.jobID, s.cancelJob, s.committed, s.stopping = 99, func(error) {}, false, false
	s.jobMu.Unlock()
	if err = s.confirm(99); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Cancel(t.Context(), 99); err == nil || code(err) != "host_update_not_cancellable" {
		t.Fatalf("an install pkg had started was cancellable: %v", err)
	}
}

func TestStalledDownloadStopsBeforeInstalling(t *testing.T) {
	s := testService(t)
	s.probe = func() error { return nil }
	s.stallLimit, s.stallCheck, s.cacheDirectory = 100*time.Millisecond, 10*time.Millisecond, t.TempDir()
	s.client = func(log io.Writer) *pkgmanager.Client {
		client := pkgmanager.NewHostClient(log)
		client.RunCommand = func(ctx context.Context, _ []string) (pkgmanager.Result, error) {
			<-ctx.Done()
			return pkgmanager.Result{}, context.Cause(ctx)
		}
		return client
	}
	s.installed = func(context.Context) sylveupdate.Installed {
		return sylveupdate.Installed{Mode: "package", SHA256: s.runningDigest, Path: s.executable, Version: s.version}
	}
	plan := models.HostUpdatePlan{ID: uuid.NewString(), Kind: "packages", ExecutableHash: s.runningDigest, ExpiresAt: time.Now().Add(time.Minute)}
	if err := s.DB.Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	job, err := s.Start(t.Context(), "packages-apply", Request{PlanID: plan.ID, Acknowledge: true}, "tester")
	if err != nil {
		t.Fatal(err)
	}
	job = waitJob(t, s, job.ID)
	if job.Status != "failed" || code(errors.New(job.Error)) != "host_update_stalled" || job.Result != nothingInstalled {
		t.Fatalf("stalled apply: %+v", job)
	}
}

func TestStallWatchdogCountsCacheGrowthAsProgress(t *testing.T) {
	s := testService(t)
	s.stallLimit, s.stallCheck, s.cacheDirectory = 500*time.Millisecond, 10*time.Millisecond, t.TempDir()
	s.jobID = 7
	watch := s.watch(t.Context(), 7, io.Discard)
	defer watch.stop()
	file := filepath.Join(s.cacheDirectory, "All", "big.pkg")
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	for i := range 50 {
		if err := os.WriteFile(file, make([]byte, i+1), 0644); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := context.Cause(watch.ctx); err != nil {
		t.Fatalf("a growing download was treated as stalled: %v", err)
	}
	select {
	case <-watch.ctx.Done():
	case <-time.After(5 * time.Second):
	}
	if err := context.Cause(watch.ctx); !errors.Is(err, errStalled) {
		t.Fatalf("a quiet download wasn't stopped: %v", err)
	}
}

func TestRebootStaysRequiredUntilTheHostRestarts(t *testing.T) {
	s := testService(t)
	boot := "first"
	s.bootID = func() (string, error) { return boot, nil }
	s.requireReboot()
	view, err := s.Get(t.Context())
	if err != nil || !view.RebootRequired || view.RebootRequiredAt == nil {
		t.Fatalf("reboot not reported: %+v %v", view, err)
	}
	boot = "second"
	if view, err = s.Get(t.Context()); err != nil || view.RebootRequired || view.RebootRequiredAt != nil {
		t.Fatalf("reboot still reported after restarting: %+v %v", view, err)
	}
}

func TestOldBootEnvironmentsArePruned(t *testing.T) {
	s := testService(t)
	var destroyed []string
	s.command = func(_ context.Context, _ string, args ...string) (string, error) {
		switch args[0] {
		case "list":
			return strings.Join([]string{
				"default\t-\t-\t480K\t2026-05-13 11:38",
				"sylve-before-1\t-\t-\t1G\t2026-06-01 10:00",
				"sylve-before-2\tR\t-\t1G\t2026-06-02 10:00",
				"sylve-before-3\t-\t-\t1G\t2026-06-03 10:00",
				"current\tN\t/\t64G\t2026-06-04 10:00",
				"sylve-before-4\t-\t-\t1G\t2026-06-05 10:00",
				"sylve-before-5\t-\t-\t1G\t2026-06-06 10:00",
				"sylve-before-6\t-\t-\t1G\t2026-06-07 10:00",
			}, "\n"), nil
		case "destroy":
			destroyed = append(destroyed, args[len(args)-1])
			return "", nil
		}
		return "", fmt.Errorf("unexpected: %v", args)
	}
	s.pruneBootEnvironments(t.Context(), io.Discard)
	if !slices.Equal(destroyed, []string{"sylve-before-1", "sylve-before-3"}) {
		t.Fatalf("destroyed %v", destroyed)
	}
}

func TestIntervalScheduleKeepsItsTime(t *testing.T) {
	anchor := time.Date(2026, time.December, 1, 17, 42, 31, 0, time.UTC)
	for _, test := range []struct {
		now, want time.Time
	}{
		{anchor.Add(30 * time.Second), anchor.Add(24 * time.Hour)},
		{anchor.Add(24*time.Hour + 3*time.Minute), anchor.Add(48 * time.Hour)},
		{anchor.Add(5*24*time.Hour + time.Hour), anchor.Add(6 * 24 * time.Hour)},
	} {
		if got := nextIntervalRun(anchor, 24*time.Hour, test.now); !got.Equal(test.want) {
			t.Fatalf("at %s: next %s, want %s", test.now, got, test.want)
		}
	}
	s := testService(t)
	due := time.Now().UTC().Add(-90 * time.Second)
	if err := s.DB.Model(&models.HostUpdateState{ID: 1}).Updates(map[string]any{"next_check_at": due, "schedule_anchor": due.Add(-48 * time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.schedule(); err != nil {
		t.Fatal(err)
	}
	var op models.HostUpdateOperation
	if err := s.DB.First(&op).Error; err != nil {
		t.Fatal(err)
	}
	waitJob(t, s, op.ID)
	state, err := s.state()
	if err != nil || !state.NextCheckAt.Equal(due.Add(24*time.Hour)) {
		t.Fatalf("the schedule drifted: due %s, next %v %v", due, state.NextCheckAt, err)
	}
}

func TestBusyCronCheckRetriesBeforeItsNextOccurrence(t *testing.T) {
	s := testService(t)
	past := time.Now().UTC().Add(-time.Minute)
	daily := fmt.Sprintf("0 %d * * *", (time.Now().Hour()+6)%24)
	if err := s.DB.Model(&models.HostUpdateState{ID: 1}).Updates(map[string]any{"cron_expr": daily, "next_check_at": past}).Error; err != nil {
		t.Fatal(err)
	}
	one := uint(1)
	if err := s.DB.Create(&models.HostUpdateOperation{UUID: uuid.NewString(), Active: &one, Action: "audit"}).Error; err != nil {
		t.Fatal(err)
	}
	before := time.Now().UTC()
	if err := s.schedule(); err != nil {
		t.Fatal(err)
	}
	state, err := s.state()
	if err != nil || state.NextCheckAt == nil || state.NextCheckAt.Before(before.Add(14*time.Minute)) || state.NextCheckAt.After(time.Now().Add(16*time.Minute)) {
		t.Fatalf("a skipped daily check waits until tomorrow: %+v %v", state.NextCheckAt, err)
	}
}

func TestChecksWaitForAnOpenPreview(t *testing.T) {
	s := testService(t)
	expires := time.Now().UTC().Add(8 * time.Minute)
	plan := models.HostUpdatePlan{ID: uuid.NewString(), Kind: "packages", ExpiresAt: expires}
	if err := s.DB.Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.schedule(); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := s.DB.Model(&models.HostUpdateOperation{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("a check started while a preview was open: %d %v", count, err)
	}
	state, err := s.state()
	if err != nil || state.NextCheckAt == nil || state.NextCheckAt.Before(expires) {
		t.Fatalf("check not postponed past the preview: %+v %v", state.NextCheckAt, err)
	}
}

func TestViewCachesPkgAndSkipsItDuringJobs(t *testing.T) {
	s := testService(t)
	var probes atomic.Int32
	s.viewTTL, s.stamp = time.Minute, func() string { return "unchanged" }
	s.probe = func() error {
		probes.Add(1)
		return errors.New("fixture_probe_disabled")
	}
	for range 2 {
		if view, err := s.Get(t.Context()); err != nil || view.Reason != "fixture_probe_disabled" {
			t.Fatalf("view: %+v %v", view, err)
		}
	}
	if probes.Load() != 1 {
		t.Fatalf("pkg ran for every view: %d", probes.Load())
	}
	s.stamp = func() string { return "changed" }
	if _, err := s.Get(t.Context()); err != nil || probes.Load() != 2 {
		t.Fatalf("a changed package database used the cache: %d %v", probes.Load(), err)
	}
	s.installed = func(context.Context) sylveupdate.Installed {
		t.Error("pkg ran while a job was active")
		return sylveupdate.Installed{}
	}
	one := uint(1)
	if err := s.DB.Create(&models.HostUpdateOperation{UUID: uuid.NewString(), Active: &one, Action: "packages-apply"}).Error; err != nil {
		t.Fatal(err)
	}
	s.stamp = func() string { return "during the job" }
	if view, err := s.Get(t.Context()); err != nil || view.ActiveJob == nil || probes.Load() != 2 {
		t.Fatalf("view during a job: %+v %d %v", view, probes.Load(), err)
	}
}

func TestStartRejectsFieldsTheActionWouldIgnore(t *testing.T) {
	s := testService(t)
	plan := models.HostUpdatePlan{ID: uuid.NewString(), Kind: "sylve", ExpiresAt: time.Now().Add(time.Minute)}
	if err := s.DB.Create(&plan).Error; err != nil {
		t.Fatal(err)
	}
	for action, request := range map[string]Request{
		"packages-apply": {PlanID: plan.ID, Acknowledge: true, Packages: []string{"app"}},
		"sylve-apply":    {PlanID: plan.ID, Acknowledge: true, BootEnvironment: true},
		"check":          {BootEnvironment: true},
	} {
		if _, err := s.Start(t.Context(), action, request, "tester"); err == nil || code(err) != "invalid_host_update_request" {
			t.Fatalf("%s accepted %+v: %v", action, request, err)
		}
	}
	var count int64
	if err := s.DB.Model(&models.HostUpdateOperation{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("rejected requests queued work: %d %v", count, err)
	}
}

func TestErrorCodesAreStable(t *testing.T) {
	for err, want := range map[error]string{
		context.DeadlineExceeded:                   "host_update_timeout",
		fmt.Errorf("x: %w", context.Canceled):      "host_update_cancelled",
		errors.New("database is locked"):           "internal_error",
		errors.New("record not found"):             "internal_error",
		errors.New("host_update_plan_stale"):       "host_update_plan_stale",
		notInstalled{errors.New("pkg_missing: x")}: "pkg_missing",
	} {
		if got := ErrorCode(err); got != want {
			t.Fatalf("%v: %s, want %s", err, got, want)
		}
	}
	if text := errorText(errors.New("database is locked")); text != "internal_error: database is locked" {
		t.Fatalf("error text %q", text)
	}
}
