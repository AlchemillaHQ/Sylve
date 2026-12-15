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
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/alchemillahq/sylve/internal/db"
	"github.com/alchemillahq/sylve/internal/db/models"
	infoModels "github.com/alchemillahq/sylve/internal/db/models/info"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/pkg/pkgmanager"
	"github.com/alchemillahq/sylve/pkg/sylveupdate"
	"golang.org/x/sys/unix"
	"gorm.io/gorm"
)

type applyResult struct {
	reboot          bool
	bootEnvironment string
	executableHash  string
	installing      bool
	commits         int
	managerDone     bool
	release         func()
}

type onlyManager struct{ error }

func (e onlyManager) Unwrap() error { return e.error }

type watchdog struct {
	ctx  context.Context
	last atomic.Int64
	stop func()
}

func (w *watchdog) touch() {
	w.last.Store(time.Now().UnixNano())
}

func (s *Service) watch(parent context.Context, id uint, log io.Writer) *watchdog {
	ctx, cancel := context.WithCancelCause(parent)
	w := &watchdog{ctx: ctx}
	w.touch()
	done := make(chan struct{})
	w.stop = sync.OnceFunc(func() {
		close(done)
		cancel(nil)
	})
	if s.stallCheck <= 0 || s.stallLimit <= 0 {
		return w
	}
	go func() {
		ticker := time.NewTicker(s.stallCheck)
		defer ticker.Stop()
		size, warned := s.cacheBytes(), false
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
			}
			if current := s.cacheBytes(); current != size {
				size = current
				w.touch()
			}
			if time.Since(time.Unix(0, w.last.Load())) < s.stallLimit {
				warned = false
				continue
			}
			s.jobMu.Lock()
			committed := s.jobID == id && s.committed
			if !committed {
				s.stopping = true
				cancel(errStalled)
			}
			s.jobMu.Unlock()
			if !committed {
				return
			}
			if !warned {
				_, _ = fmt.Fprintf(log, "pkg hasn't made progress for %s. A package script may be waiting for input; Sylve won't stop pkg while it installs.\n", s.stallLimit)
				warned = true
			}
		}
	}()
	return w
}

func (s *Service) cacheBytes() int64 {
	var total int64
	if s.cacheDirectory == "" {
		return 0
	}
	_ = filepath.WalkDir(s.cacheDirectory, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}

func hostBootID() (string, error) {
	if id, err := unix.SysctlRaw("kern.boot_id"); err == nil && len(id) > 0 {
		return hex.EncodeToString(id), nil
	}
	boot, err := unix.SysctlTimeval("kern.boottime")
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("boottime:%d", boot.Sec), nil
}

func (s *Service) requireReboot() {
	if s.bootID == nil {
		return
	}
	boot, err := s.bootID()
	if err != nil {
		logger.L.Warn().Err(err).Msg("host_update_boot_id_unavailable")
		return
	}
	updates := map[string]any{"reboot_required": true, "reboot_required_at": time.Now().UTC(), "reboot_boot_id": boot}
	if err = s.DB.Model(&models.HostUpdateState{ID: 1}).Updates(updates).Error; err != nil {
		logger.L.Warn().Err(err).Msg("host_update_reboot_persistence_failed")
	}
}

func (s *Service) testRun(ctx context.Context, binary string, release sylveupdate.Candidate) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	output, err := s.command(ctx, binary, "--version", "--json")
	if err != nil {
		return fmt.Errorf("release_binary_failed_to_start: %w", err)
	}
	var identity struct {
		Version string `json:"version"`
		Commit  string `json:"commit"`
		BuiltAt string `json:"builtAt"`
	}
	if err = json.Unmarshal([]byte(output), &identity); err != nil {
		return fmt.Errorf("release_binary_failed_to_start: unexpected version output")
	}
	built, builtErr := sylveupdate.ParseBuildTime(identity.BuiltAt)
	target, targetErr := sylveupdate.ParseBuildTime(release.BuiltAt)
	if identity.Version != release.Version || identity.Commit != release.Commit || builtErr != nil || targetErr != nil || !built.Equal(target) {
		return fmt.Errorf("release_binary_identity_mismatch")
	}
	return nil
}

func (s *Service) pruneBootEnvironments(ctx context.Context, log io.Writer) {
	output, err := s.command(ctx, "/sbin/bectl", "list", "-H", "-c", "creation")
	if err != nil {
		_, _ = fmt.Fprintf(log, "Couldn't list boot environments to remove old ones: %s\n", errorText(err))
		return
	}
	var names []string
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) >= 2 && strings.HasPrefix(fields[0], "sylve-before-") && fields[1] == "-" {
			names = append(names, fields[0])
		}
	}
	for _, name := range names[:max(0, len(names)-3)] {
		if _, err = s.command(ctx, "/sbin/bectl", "destroy", "-o", name); err != nil {
			_, _ = fmt.Fprintf(log, "Couldn't remove old boot environment %s: %s\n", name, errorText(err))
			continue
		}
		_, _ = fmt.Fprintf(log, "Removed old boot environment %s.\n", name)
	}
}

func trustedExecutable(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 {
		return fmt.Errorf("untrusted_host_update_file")
	}
	return nil
}

func packageOwnership(ctx context.Context, client *pkgmanager.Client, executable string) (bool, string, error) {
	if _, err := os.Stat("/var/db/pkg/local.sqlite"); os.IsNotExist(err) {
		return false, "", nil
	} else if err != nil {
		return false, "", err
	}
	inventory, err := client.Inventory(ctx)
	if err != nil {
		return false, "", err
	}
	registered := false
	for _, pkg := range inventory {
		if pkg.Name == "sylve" || pkg.Origin == "sysutils/sylve" {
			registered = true
		}
	}
	owner, err := client.Run(ctx, "which", "-qo", executable)
	if err != nil {
		return false, "", err
	}
	if owner.ExitCode == 0 && strings.TrimSpace(owner.Stdout) != "" {
		return registered, strings.TrimSpace(owner.Stdout), nil
	}
	if owner.ExitCode == 1 {
		return registered, "", nil
	}
	return false, "", fmt.Errorf("sylve_package_ownership_unknown")
}

func verifyPackagedSylve(ctx context.Context, client *pkgmanager.Client, plan pkgmanager.Plan, inventory []pkgmanager.Package, executable string) error {
	for _, change := range plan.Changes {
		isSylve := change.Name == "sylve"
		for _, pkg := range inventory {
			if pkg.Name == change.Name && pkg.Origin == "sysutils/sylve" {
				isSylve = true
			}
		}
		if !isSylve {
			continue
		}
		result, err := client.Run(ctx, "query", "%Fp\t%Fs", change.Name)
		if err != nil {
			return err
		}
		checksum := ""
		for _, line := range strings.Split(result.Stdout, "\n") {
			file, digest, ok := strings.Cut(line, "\t")
			if ok && file == executable {
				if checksum != "" {
					return fmt.Errorf("sylve_package_ownership_unknown")
				}
				checksum = strings.TrimSpace(digest)
			}
		}
		if result.ExitCode != 0 || checksum == "" {
			return fmt.Errorf("sylve_package_ownership_unknown")
		}
		result, err = client.Run(ctx, "checksum", "-q", "-c", checksum, executable)
		if err != nil {
			return err
		}
		if result.ExitCode != 0 {
			return fmt.Errorf("packaged_sylve_modified: remove the package before using standalone releases")
		}
	}
	return nil
}

func trustedDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 || !info.IsDir() || info.Mode().Perm() != 0700 {
		return fmt.Errorf("untrusted_host_update_directory")
	}
	return nil
}

const nothingInstalled = "Nothing was installed."

func (s *Service) apply(ctx context.Context, op *models.HostUpdateOperation, log io.Writer) (string, error) {
	var plan models.HostUpdatePlan
	if err := s.DB.First(&plan, "id = ? AND applied_operation_id = ?", op.PlanID, op.ID).Error; err != nil {
		return nothingInstalled, notInstalled{err}
	}
	if time.Now().After(plan.ExpiresAt) {
		return nothingInstalled, notInstalled{fmt.Errorf("host_update_plan_stale")}
	}
	state, err := s.state()
	if err != nil {
		return nothingInstalled, notInstalled{err}
	}
	preflight, cancel := context.WithTimeout(ctx, 2*time.Minute)
	installed := s.installed(preflight)
	cancel()
	if installed.SHA256 != plan.ExecutableHash || installed.Reason == "sylve_executable_changed_restart_required" {
		return nothingInstalled, notInstalled{fmt.Errorf("host_update_plan_stale")}
	}
	if err = s.phase(op, "verifying"); err != nil {
		return nothingInstalled, notInstalled{err}
	}
	var result applyResult
	defer func() {
		if result.release != nil {
			result.release()
		}
	}()
	switch plan.Kind {
	case "sylve":
		err = s.applyRelease(ctx, op, plan, installed, &result, log)
	case "packages":
		err = s.applyPackages(ctx, op, plan, installed, &result, log)
	default:
		err = fmt.Errorf("invalid_host_update_request")
	}
	if err != nil && !result.installing {
		return nothingInstalled, notInstalled{err}
	}
	stopped := err != nil && result.managerDone && result.commits == 1
	if result.reboot && !stopped {
		s.requireReboot()
	}
	err = errors.Join(err, s.DB.Model(&state).Updates(map[string]any{"check_inventory_hash": "", "audit_inventory_hash": ""}).Error)
	if stopped {
		return plan.Host.PackageManager + " was upgraded. The remaining packages were not installed; preview them again.", onlyManager{err}
	}
	if err != nil {
		return "Some packages or the executable may have changed. Inspect the log and installed state before retrying; no automatic rollback was performed.", err
	}
	message := "Update complete. Review package messages and restart services as needed."
	if result.bootEnvironment != "" {
		message += " Pre-update boot environment: " + result.bootEnvironment + "."
	}
	if result.reboot {
		message += rebootNotice
	}
	if result.executableHash != s.runningDigest {
		actual, err := sylveupdate.FileDigest(s.executable)
		if err != nil || actual != result.executableHash {
			return "", fmt.Errorf("sylve_executable_changed_restart_required")
		}
		if s.restart == nil {
			return "The executable was updated. Restart Sylve manually.", fmt.Errorf("sylve_restart_unavailable")
		}
		if op.Action == "sylve-apply" {
			message = "Sylve executable installed. Restarting to verify the new build."
		}
		op.Phase, op.RestartDigest, op.Result = "restarting", result.executableHash, message
		return "", s.DB.Model(op).Select("Phase", "RestartDigest", "Result").Updates(op).Error
	}
	if plan.Kind == "packages" {
		op.Phase, op.Result = "auditing", message
		if err = s.DB.Model(op).Select("Phase", "Result").Updates(op).Error; err != nil {
			logger.L.Warn().Err(err).Msg("host_update_outcome_persistence_failed")
		}
		result.release()
		result.release = nil
	}
	return s.completeApply(ctx, *op, plan, message)
}

func (s *Service) applyPackages(ctx context.Context, op *models.HostUpdateOperation, approved models.HostUpdatePlan, installed sylveupdate.Installed, result *applyResult, log io.Writer) error {
	watch := s.watch(ctx, op.ID, log)
	defer watch.stop()
	ctx = watch.ctx
	if err := s.probe(); err != nil {
		return err
	}
	client := s.client(log)
	client.HostSystem = &approved.Host
	client.SylveVersion = installed.Version
	client.Activity = watch.touch
	client.Progress = func(phase string) {
		watch.touch()
		_ = s.phase(op, phase)
	}
	client.Commit = func() error {
		if err := s.confirm(op.ID); err != nil {
			return err
		}
		result.installing = true
		result.commits++
		return nil
	}
	if installed.Mode != "package" {
		client.PreserveExecutable = installed.Path
	}
	inventory, err := client.Inventory(ctx)
	if err != nil {
		return err
	}
	if pkgmanager.InventoryDigest(inventory) != approved.InventoryHash {
		return fmt.Errorf("host_update_plan_stale")
	}
	info, err := client.InspectHost(ctx, inventory)
	if err != nil {
		return err
	}
	if info != approved.Host {
		return fmt.Errorf("host_update_plan_stale")
	}
	repos, repoHash, err := client.Repositories(ctx)
	if err != nil {
		return err
	}
	catalogHash, err := client.CatalogDigest(ctx, repos)
	if err != nil {
		return err
	}
	if repoHash != approved.RepositoryHash || catalogHash != approved.CatalogHash {
		return fmt.Errorf("host_update_plan_stale")
	}
	plan, err := client.HostPreview(ctx, repos, approved.Selection)
	if err != nil {
		return err
	}
	if plan.Digest != approved.Transaction.Digest {
		return fmt.Errorf("host_update_plan_stale")
	}
	if err = client.VerifyInstalled(ctx, plan, inventory); err != nil {
		return err
	}
	if op.BootEnvironment {
		if err = s.phase(op, "snapshotting"); err != nil {
			return err
		}
		if _, err = s.command(ctx, "/sbin/bectl", "check"); err != nil {
			return fmt.Errorf("boot_environment_unavailable")
		}
		name := fmt.Sprintf("sylve-before-%s", op.UUID[:8])
		if _, err = s.command(ctx, "/sbin/bectl", "create", "-r", name); err != nil {
			return fmt.Errorf("boot_environment_creation_failed: %w", err)
		}
		result.bootEnvironment = name
		_, _ = fmt.Fprintf(log, "Pre-update boot environment: %s. This does not back up separate data datasets or EFI partitions.\n", name)
		if err = s.phase(op, "verifying"); err != nil {
			return err
		}
	}
	if err = client.VerifyCandidates(ctx, plan, repos); err != nil {
		return err
	}
	if err = verifyPackagedSylve(ctx, client, plan, inventory, installed.Path); err != nil {
		return err
	}
	if len(approved.Selection) > 0 && client.HostRebootRequired {
		return fmt.Errorf("host_base_selection_requires_all")
	}
	needsReboot := client.HostRebootRequired
	for _, change := range plan.Changes {
		if strings.HasPrefix(change.Name, "FreeBSD-") || pkgmanager.Classify(change.Name, "") == pkgmanager.KindKernel {
			needsReboot = true
		}
	}
	release, ok := pkgmanager.Hold()
	if !ok {
		return fmt.Errorf("sylve_shutting_down")
	}
	result.release = release
	afterCtx, cancelAfter := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancelAfter()
	rest := plan
	if approved.Manager != nil {
		if err = s.phase(op, "upgrading_pkg"); err != nil {
			return err
		}
		if err = client.Apply(ctx, pkgmanager.UpgradeArgs(repos, []string{approved.Host.PackageManager}, false), *approved.Manager); err != nil {
			return err
		}
		upgraded, err := client.Inventory(afterCtx)
		if err != nil {
			return err
		}
		if err = pkgmanager.ValidateHostResult(*approved.Manager, upgraded); err != nil {
			return err
		}
		result.managerDone = true
		_, _ = fmt.Fprintf(log, "%s was upgraded. Checking the remaining packages with the new %s.\n", approved.Host.PackageManager, approved.Host.PackageManager)
		if rest, err = s.remaining(ctx, client, approved, plan, upgraded, repos); err != nil {
			return err
		}
	}
	if len(rest.Changes) > 0 {
		if err = s.phase(op, "applying"); err != nil {
			return err
		}
		result.reboot = needsReboot
		if err = client.Apply(ctx, pkgmanager.UpgradeArgs(repos, approved.Selection, false), rest); err != nil {
			return err
		}
	}
	after, err := client.Inventory(afterCtx)
	if err != nil {
		return err
	}
	if err = pkgmanager.ValidateHostResult(plan, after); err != nil {
		return err
	}
	if result.bootEnvironment != "" {
		s.pruneBootEnvironments(afterCtx, log)
	}
	result.executableHash, err = sylveupdate.FileDigest(installed.Path)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(log, "Review package messages and .pkgnew/.pkgsave files. Restart affected services as necessary. No host reboot or bootcode installation was performed.")
	return nil
}

func (s *Service) remaining(ctx context.Context, client *pkgmanager.Client, approved models.HostUpdatePlan, plan pkgmanager.Plan, inventory []pkgmanager.Package, repos []pkgmanager.Repository) (pkgmanager.Plan, error) {
	changed := fmt.Errorf("host_update_plan_changed_after_pkg")
	if err := s.probe(); err != nil {
		return pkgmanager.Plan{}, err
	}
	info, err := client.InspectHost(ctx, inventory)
	if err != nil {
		return pkgmanager.Plan{}, err
	}
	if info != approved.Host {
		return pkgmanager.Plan{}, changed
	}
	expected := pkgmanager.WithoutChanges(plan, *approved.Manager)
	again, err := client.HostPreview(ctx, repos, approved.Selection)
	if err != nil {
		return pkgmanager.Plan{}, err
	}
	if client.HostManager != nil || again.Digest != expected.Digest {
		return pkgmanager.Plan{}, changed
	}
	if len(again.Changes) == 0 {
		return again, nil
	}
	if err = client.VerifyInstalled(ctx, again, inventory); err != nil {
		return pkgmanager.Plan{}, err
	}
	if err = client.VerifyCandidates(ctx, again, repos); err != nil {
		return pkgmanager.Plan{}, err
	}
	return again, nil
}

func (s *Service) applyRelease(ctx context.Context, op *models.HostUpdateOperation, plan models.HostUpdatePlan, installed sylveupdate.Installed, result *applyResult, log io.Writer) error {
	if plan.Release == nil {
		return fmt.Errorf("release_metadata_invalid")
	}
	if err := sylveupdate.Allowed(installed, *plan.Release); err != nil {
		return err
	}
	if installed.Path != s.standalonePath {
		return fmt.Errorf("sylve_standalone_path_required")
	}
	if err := trustedExecutable(installed.Path); err != nil {
		return err
	}
	if err := pkgmanager.ValidateTarget(ctx, pkgmanager.NewHostClient(nil).Target); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	client := s.client(log)
	registered, owner, err := s.ownership(ctx, client, installed.Path)
	if err != nil {
		return fmt.Errorf("sylve_package_ownership_unknown")
	}
	if registered || owner != "" {
		return fmt.Errorf("sylve_package_managed")
	}
	userland, err := s.command(ctx, "/bin/freebsd-version", "-u")
	if err != nil || !sylveupdate.Compatible(userland, plan.Release.FreeBSD) {
		return fmt.Errorf("sylve_release_requires_newer_freebsd")
	}
	stage, err := os.MkdirTemp(filepath.Dir(installed.Path), ".sylve-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	staged := filepath.Join(stage, "sylve")
	if err = s.phase(op, "downloading"); err != nil {
		return err
	}
	if err = s.releases.Download(ctx, *plan.Release, staged); err != nil {
		return err
	}
	current, err := sylveupdate.FileDigest(installed.Path)
	if err != nil || current != plan.ExecutableHash {
		return fmt.Errorf("sylve_executable_changed_restart_required")
	}
	registered, owner, err = s.ownership(ctx, client, installed.Path)
	if err != nil || registered || owner != "" {
		return fmt.Errorf("sylve_package_managed")
	}
	if err = os.Chmod(staged, 0555); err != nil {
		return err
	}
	if err = s.testRun(ctx, staged, *plan.Release); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = s.phase(op, "applying"); err != nil {
		return err
	}
	if err = s.confirm(op.ID); err != nil {
		return err
	}
	previous := installed.Path + ".prev"
	if err = os.Remove(previous); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err = os.Link(installed.Path, previous); err != nil {
		return err
	}
	if err = os.Rename(staged, installed.Path); err != nil {
		return err
	}
	result.installing = true
	dir, err := os.Open(filepath.Dir(installed.Path))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err = dir.Sync(); err != nil {
		return err
	}
	result.executableHash = plan.Release.SHA256
	_, _ = fmt.Fprintf(log, "Installed %s %s (%s). Sylve will restart; replication-protected guests may stop or fail over. The previous binary is kept at %s for a manual rollback.\n", plan.Release.Channel, plan.Release.Version, plan.Release.Commit, previous)
	return nil
}

func (s *Service) completeApply(ctx context.Context, op models.HostUpdateOperation, plan models.HostUpdatePlan, message string) (string, error) {
	if plan.Kind == "sylve" {
		if plan.Release == nil {
			return "", fmt.Errorf("release_metadata_invalid")
		}
		builtAt, err := sylveupdate.ParseBuildTime(s.builtAt)
		targetTime, targetErr := sylveupdate.ParseBuildTime(plan.Release.BuiltAt)
		if s.runningDigest != plan.Release.SHA256 || s.version != plan.Release.Version || s.commit != plan.Release.Commit || err != nil || targetErr != nil || !builtAt.Equal(targetTime) {
			return "", fmt.Errorf("sylve_startup_identity_mismatch")
		}
		return "Sylve was updated and restarted successfully.", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	client := s.client(nil)
	inventory, err := client.Inventory(ctx)
	if err == nil {
		var report pkgmanager.Audit
		report, err = client.Audit(ctx, inventory, true)
		if err == nil {
			err = s.storeAudit(inventory, report, op.ID)
		}
	}
	if err != nil {
		message += " Follow-up audit unavailable: " + pkgmanager.Redact(err.Error())
		s.storeError("audit_error", err)
		_ = s.recordHealth("audit", err)
	}
	return message, nil
}

func (s *Service) completeRestart(op models.HostUpdateOperation) {
	var plan models.HostUpdatePlan
	message := op.Result
	err := s.DB.First(&plan, "id = ?", op.PlanID).Error
	if err == nil {
		actual, digestErr := sylveupdate.FileDigest(s.executable)
		if digestErr != nil || op.RestartDigest != s.runningDigest || actual != s.runningDigest || plan.Kind+"-apply" != op.Action {
			err = fmt.Errorf("sylve_startup_identity_mismatch")
		} else {
			message, err = s.completeApply(s.context, op, plan, message)
		}
	}
	s.finish(op, err, message)
}

func (s *Service) reconcileAudits() error {
	if s.Telemetry == nil {
		return nil
	}
	var records []infoModels.AuditRecord
	if err := s.Telemetry.Where("async_job_type = ? AND status = ?", "host_update", "pending").Find(&records).Error; err != nil {
		return err
	}
	for _, record := range records {
		if record.AsyncJobID == nil {
			continue
		}
		var op models.HostUpdateOperation
		err := s.DB.First(&op, *record.AsyncJobID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if op.FinishedAt != nil && record.AsyncOperationID == "host-update:"+op.UUID {
			if err := db.FinalizeAsyncAuditOperation(s.Telemetry, db.AsyncAuditRef{RecordID: record.ID, OperationID: record.AsyncOperationID}, op.Status, op.Error, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) Recover() error {
	if err := s.reconcileAudits(); err != nil {
		return err
	}
	stages, _ := filepath.Glob(filepath.Join(filepath.Dir(s.executable), ".sylve-update-*"))
	for _, stage := range stages {
		_ = os.RemoveAll(stage)
	}
	var operations []models.HostUpdateOperation
	if err := s.DB.Where("active IS NOT NULL").Find(&operations).Error; err != nil {
		return err
	}
	for _, op := range operations {
		switch {
		case op.Phase == "restarting" && op.RestartDigest != "":
			go s.completeRestart(op)
		case op.Phase == "auditing" && strings.HasSuffix(op.Action, "-apply"):
			s.finish(op, nil, strings.TrimSpace(op.Result+" The follow-up vulnerability audit didn't run because Sylve restarted."))
		case (op.Phase == "applying" || op.Phase == "upgrading_pkg") && strings.HasSuffix(op.Action, "-apply"):
			if err := s.DB.Model(&models.HostUpdateState{}).Where("id = 1").Updates(map[string]any{"check_inventory_hash": "", "audit_inventory_hash": ""}).Error; err != nil {
				return err
			}
			s.finish(op, errInterruptedInstall, "")
		default:
			if op.Action == "check" && op.Actor == "host-update-monitor" {
				retry := time.Now().UTC().Add(5 * time.Minute)
				if err := s.DB.Model(&models.HostUpdateState{}).Where("id = 1 AND monitoring = ?", true).Update("next_check_at", retry).Error; err != nil {
					return err
				}
			}
			message := ""
			if strings.HasSuffix(op.Action, "-apply") {
				message = nothingInstalled
			}
			s.finish(op, errInterrupted, message)
		}
	}
	return nil
}
