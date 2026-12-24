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
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/alchemillahq/sylve/internal/db"
	"github.com/alchemillahq/sylve/internal/db/models"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/pkg/pkgmanager"
	"github.com/alchemillahq/sylve/pkg/sylveupdate"
	"github.com/alchemillahq/sylve/pkg/utils"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Request struct {
	PlanID          string   `json:"planId"`
	Packages        []string `json:"packages"`
	Acknowledge     bool     `json:"acknowledge"`
	BootEnvironment bool     `json:"bootEnvironment"`
}

type Job struct {
	models.HostUpdateOperation
	Plan     *models.HostUpdatePlan `json:"plan"`
	Replayed bool                   `json:"replayed,omitempty"`
}

type View struct {
	models.HostUpdateState
	Ready                    bool                  `json:"ready"`
	Pkgbase                  bool                  `json:"pkgbase"`
	Reason                   string                `json:"reason"`
	UpdatesChecked           bool                  `json:"updatesChecked"`
	ManagerPending           bool                  `json:"managerPending"`
	AuditStale               bool                  `json:"auditStale"`
	RebootRequired           bool                  `json:"rebootRequired"`
	RebootRequiredAt         *time.Time            `json:"rebootRequiredAt"`
	BaseRepository           string                `json:"baseRepository"`
	BaseRepositoryFrom       string                `json:"baseRepositoryFrom"`
	BootEnvironmentSupported bool                  `json:"bootEnvironmentSupported"`
	Sylve                    sylveupdate.Installed `json:"sylve"`
	ReleaseAvailable         bool                  `json:"releaseAvailable"`
	ActiveJob                *Job                  `json:"activeJob"`
}

type inspection struct {
	stamp     string
	at        time.Time
	reason    string
	inventory []pkgmanager.Package
	host      pkgmanager.HostInfo
	installed sylveupdate.Installed
}

var (
	errCancelled          = errors.New("host_update_cancelled")
	errInterrupted        = errors.New("host_update_interrupted: Sylve stopped before anything was installed")
	errInterruptedInstall = errors.New("host_update_interrupted_during_install: inspect installed packages and the log before retrying; no automatic retry")
	errStalled            = errors.New("host_update_stalled: no download or package progress for 15 minutes")
	errorCodePattern      = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

type notInstalled struct{ error }

func (e notInstalled) Unwrap() error { return e.error }

func ErrorCode(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "host_update_timeout"
	case errors.Is(err, errCancelled), errors.Is(err, context.Canceled):
		return "host_update_cancelled"
	case errors.Is(err, gorm.ErrRecordNotFound):
		return "host_update_not_found"
	}
	if value := code(err); errorCodePattern.MatchString(value) {
		return value
	}
	return "internal_error"
}

func errorText(err error) string {
	text := pkgmanager.Redact(err.Error())
	if value := ErrorCode(err); value != code(err) {
		return value + ": " + text
	}
	return text
}

type Monitoring struct {
	Enabled       bool   `json:"enabled"`
	IntervalHours int    `json:"intervalHours"`
	CronExpr      string `json:"cronExpr"`
}

type Service struct {
	DB               *gorm.DB
	Telemetry        *gorm.DB
	context          context.Context
	directory        string
	version          string
	commit           string
	builtAt          string
	executable       string
	executableInfo   os.FileInfo
	runningDigest    string
	standalonePath   string
	bootEnvironments bool
	restart          func()
	mu               sync.Mutex
	releaseMu        sync.Mutex
	jobMu            sync.Mutex
	jobID            uint
	cancelJob        context.CancelCauseFunc
	committed        bool
	stopping         bool
	viewMu           sync.Mutex
	viewTTL          time.Duration
	cached           *inspection
	stamp            func() string
	bootID           func() (string, error)
	cacheDirectory   string
	stallLimit       time.Duration
	stallCheck       time.Duration
	client           func(io.Writer) *pkgmanager.Client
	probe            func() error
	command          func(context.Context, string, ...string) (string, error)
	releases         *sylveupdate.Client
	ownership        func(context.Context, *pkgmanager.Client, string) (bool, string, error)
	installed        func(context.Context) sylveupdate.Installed
}

func NewService(ctx context.Context, database, telemetry *gorm.DB, dataPath, version, commit, builtAt string, restart func()) (*Service, error) {
	directory, err := filepath.Abs(filepath.Join(dataPath, "host-updates"))
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	if err = trustedDirectory(directory); err != nil {
		return nil, err
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(executable)
	if err != nil {
		return nil, err
	}
	digest, err := sylveupdate.FileDigest(executable)
	if err != nil {
		return nil, err
	}
	s := &Service{
		DB:             database,
		Telemetry:      telemetry,
		context:        ctx,
		directory:      directory,
		version:        version,
		commit:         commit,
		executable:     executable,
		executableInfo: info,
		runningDigest:  digest,
		standalonePath: "/usr/local/sbin/sylve",
		restart:        restart,
		viewTTL:        30 * time.Second,
		stamp:          packageStamp,
		bootID:         utils.HostBootID,
		cacheDirectory: "/var/cache/pkg",
		stallLimit:     15 * time.Minute,
		stallCheck:     30 * time.Second,
		client:         pkgmanager.NewHostClient,
		probe:          pkgmanager.ProbeHost,
		releases:       sylveupdate.NewClient(),
		command:        runCommand,
		ownership:      packageOwnership,
	}
	if timestamp, err := sylveupdate.ParseBuildTime(builtAt); err == nil {
		s.builtAt = timestamp.Format(time.RFC3339Nano)
	}
	_, err = s.command(ctx, "/sbin/bectl", "check")
	s.bootEnvironments = err == nil
	s.installed = s.inspectInstalled
	if _, err = s.state(); err != nil {
		return nil, err
	}
	return s, nil
}

func runCommand(ctx context.Context, binary string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = pkgmanager.Environment()
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func (s *Service) state() (models.HostUpdateState, error) {
	state := models.HostUpdateState{}
	err := s.DB.First(&state, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		state = models.HostUpdateState{
			ID:             1,
			Monitoring:     true,
			IntervalHours:  24,
			ReleaseChannel: "rolling",
			Inventory:      []pkgmanager.Package{},
			Audit:          pkgmanager.Audit{Packages: []pkgmanager.AuditPackage{}},
			Available:      pkgmanager.Plan{Changes: []pkgmanager.Change{}},
		}
		err = s.DB.Create(&state).Error
	}
	if state.Inventory == nil {
		state.Inventory = []pkgmanager.Package{}
	}
	if state.Audit.Packages == nil {
		state.Audit.Packages = []pkgmanager.AuditPackage{}
	}
	if state.Available.Changes == nil {
		state.Available.Changes = []pkgmanager.Change{}
	}
	return state, err
}

func (s *Service) inspectInstalled(ctx context.Context) sylveupdate.Installed {
	installed := sylveupdate.Installed{Mode: "unknown", Version: s.version, Commit: s.commit, BuiltAt: s.builtAt, SHA256: s.runningDigest, Path: s.executable}
	info, err := os.Stat(s.executable)
	if err != nil || !os.SameFile(info, s.executableInfo) || info.Size() != s.executableInfo.Size() || !info.ModTime().Equal(s.executableInfo.ModTime()) {
		installed.Reason = "sylve_executable_changed_restart_required"
		return installed
	}
	packaged, owner, err := s.ownership(ctx, s.client(nil), s.executable)
	if err != nil {
		installed.Reason = "sylve_package_ownership_unknown"
		return installed
	}
	if owner != "" {
		if owner != "sysutils/sylve" {
			installed.Reason = "sylve_package_ownership_conflict"
			return installed
		}
		installed.Mode = "package"
		installed.Reason = "sylve_package_managed"
		return installed
	}
	if packaged {
		installed.Mode = "mixed"
		installed.Reason = "sylve_package_ownership_conflict"
		return installed
	}
	if s.executable != s.standalonePath {
		installed.Reason = "sylve_standalone_path_required"
		return installed
	}
	if err := trustedExecutable(s.executable); err != nil {
		installed.Reason = "sylve_executable_not_trusted"
		return installed
	}
	installed.Mode = "standalone"
	return installed
}

func packageStamp() string {
	var stamp strings.Builder
	for _, path := range []string{"/var/db/pkg/local.sqlite", "/var/db/pkg/local.sqlite-wal", "/etc/pkg", "/usr/local/etc/pkg/repos", "/usr/local/etc/pkg.conf"} {
		if info, err := os.Stat(path); err == nil {
			fmt.Fprintf(&stamp, "%s:%d:%d;", path, info.ModTime().UnixNano(), info.Size())
		}
	}
	return stamp.String()
}

func (s *Service) snapshot(ctx context.Context) inspection {
	stamp := ""
	if s.stamp != nil {
		stamp = s.stamp()
	}
	s.viewMu.Lock()
	if s.cached != nil && s.viewTTL > 0 && s.cached.stamp == stamp && time.Since(s.cached.at) < s.viewTTL {
		cached := *s.cached
		s.viewMu.Unlock()
		return cached
	}
	s.viewMu.Unlock()
	result := inspection{stamp: stamp, at: time.Now(), installed: s.installed(ctx)}
	if err := s.probe(); err != nil {
		result.reason = ErrorCode(err)
	} else {
		client := s.client(nil)
		inventory, err := client.Inventory(ctx)
		if err != nil {
			result.reason = ErrorCode(err)
		} else {
			result.inventory = inventory
			if result.host, err = client.InspectHost(ctx, inventory); err != nil {
				result.reason = ErrorCode(err)
			}
		}
	}
	if ctx.Err() == nil {
		s.viewMu.Lock()
		s.cached = &result
		s.viewMu.Unlock()
	}
	return result
}

func (s *Service) lastInstalled() sylveupdate.Installed {
	s.viewMu.Lock()
	defer s.viewMu.Unlock()
	if s.cached != nil {
		return s.cached.installed
	}
	return sylveupdate.Installed{Mode: "unknown", Reason: "host_update_in_progress", Version: s.version, Commit: s.commit, BuiltAt: s.builtAt, SHA256: s.runningDigest, Path: s.executable}
}

func (s *Service) forget() {
	s.viewMu.Lock()
	s.cached = nil
	s.viewMu.Unlock()
}

func managerPending(plan pkgmanager.Plan) bool {
	return slices.ContainsFunc(plan.Changes, func(change pkgmanager.Change) bool {
		return change.Action == "upgrade" && pkgmanager.Classify(change.Name, "") == pkgmanager.KindPackageManager
	})
}

func (s *Service) Get(ctx context.Context) (View, error) {
	state, err := s.state()
	if err != nil {
		return View{}, err
	}
	view := View{HostUpdateState: state, AuditStale: true, BootEnvironmentSupported: s.bootEnvironments}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var active models.HostUpdateOperation
	if err = s.DB.Where("active IS NOT NULL").Limit(1).Find(&active).Error; err != nil {
		return view, err
	}
	if active.ID != 0 {
		job, err := s.Job(ctx, active.ID)
		if err != nil {
			return view, err
		}
		view.ActiveJob = &job
		view.Reason = "host_update_in_progress"
		view.Pkgbase = pkgmanager.HasPkgbase(state.Inventory)
		view.Sylve = s.lastInstalled()
	} else {
		found := s.snapshot(ctx)
		view.Sylve = found.installed
		view.Reason = found.reason
		view.Ready = found.reason == ""
		if found.inventory != nil {
			view.Inventory = slices.Clone(found.inventory)
			view.Pkgbase = pkgmanager.HasPkgbase(found.inventory)
		}
		view.BaseRepository, view.BaseRepositoryFrom = found.host.Repository, found.host.RecordedRepository
	}
	view.ReleaseAvailable = releaseAvailable(state, view.Sylve)
	view.ManagerPending = managerPending(state.Available)
	if state.RebootRequired && s.bootID != nil {
		if boot, err := s.bootID(); err == nil && boot == state.RebootBootID {
			view.RebootRequired, view.RebootRequiredAt = true, state.RebootRequiredAt
		}
	}
	current := view.Ready || view.ActiveJob != nil
	hash := pkgmanager.InventoryDigest(view.Inventory)
	now := time.Now().UTC()
	view.UpdatesChecked = current && state.CheckInventoryHash == hash && state.CheckError == "" && monitoringResultFresh(state, state.CheckedAt, now)
	view.AuditStale = !current || state.AuditInventoryHash != pkgmanager.AuditInventoryDigest(view.Inventory) || state.AuditError != "" || !monitoringResultFresh(state, state.AuditAt, now)
	findings := map[string]pkgmanager.AuditPackage{}
	for _, pkg := range state.Audit.Packages {
		findings[pkg.Name] = pkg
	}
	available := map[string]string{}
	if view.UpdatesChecked {
		for _, change := range state.Available.Changes {
			available[change.Name] = change.To
		}
	}
	for i := range view.Inventory {
		pkg := &view.Inventory[i]
		pkg.Available = available[pkg.Name]
		pkg.Advisories = []pkgmanager.Advisory{}
		if finding, ok := findings[pkg.Name]; ok && finding.Version == pkg.Version {
			pkg.Advisories = finding.Advisories
		}
	}
	return view, nil
}

type HistoryPage struct {
	LastPage int                          `json:"last_page"`
	Data     []models.HostUpdateOperation `json:"data"`
}

func (s *Service) History(ctx context.Context, page, size int, sortField, sortDir string) (HistoryPage, error) {
	page, size = max(page, 1), min(max(size, 1), 500)
	column, ok := map[string]string{"id": "id", "action": "action", "status": "status", "actor": "actor", "createdAt": "created_at", "finishedAt": "finished_at"}[sortField]
	if !ok {
		column = "id"
	}
	direction := "DESC"
	if sortDir == "asc" {
		direction = "ASC"
	}
	var total int64
	if err := s.DB.WithContext(ctx).Model(&models.HostUpdateOperation{}).Where("active IS NULL").Count(&total).Error; err != nil {
		return HistoryPage{}, err
	}
	history := HistoryPage{LastPage: max(1, int((total+int64(size)-1)/int64(size))), Data: []models.HostUpdateOperation{}}
	err := s.DB.WithContext(ctx).Where("active IS NULL").Order(column + " " + direction).Offset((page - 1) * size).Limit(size).Find(&history.Data).Error
	for i := range history.Data {
		if history.Data[i].Warnings == nil {
			history.Data[i].Warnings = []string{}
		}
	}
	return history, err
}

func code(err error) string {
	value, _, _ := strings.Cut(err.Error(), ":")
	return strings.TrimSpace(value)
}

func requireIdle(database *gorm.DB) error {
	var active int64
	if err := database.Model(&models.HostUpdateOperation{}).Where("active IS NOT NULL").Count(&active).Error; err != nil {
		return err
	}
	if active != 0 {
		return fmt.Errorf("host_update_in_progress")
	}
	return nil
}

func (s *Service) SetMonitoring(ctx context.Context, input Monitoring) (models.HostUpdateState, error) {
	input.CronExpr = strings.Join(strings.Fields(input.CronExpr), " ")
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.state()
	if err != nil {
		return state, err
	}
	if input.CronExpr != "" {
		input.IntervalHours = state.IntervalHours
	}
	scheduled, err := nextMonitoringRun(models.HostUpdateState{IntervalHours: input.IntervalHours, CronExpr: input.CronExpr}, now)
	if err != nil && (input.Enabled || input.CronExpr != "") {
		return models.HostUpdateState{}, err
	}
	if err != nil {
		input.IntervalHours = state.IntervalHours
	}
	updates := map[string]any{"monitoring": input.Enabled, "interval_hours": input.IntervalHours, "cron_expr": input.CronExpr}
	changed := !state.Monitoring || state.NextCheckAt == nil || state.IntervalHours != input.IntervalHours || state.CronExpr != input.CronExpr
	switch {
	case !input.Enabled:
		updates["next_check_at"] = nil
	case !changed:
	case input.CronExpr != "":
		updates["next_check_at"], updates["schedule_anchor"] = scheduled, nil
	default:
		updates["next_check_at"], updates["schedule_anchor"] = now, now
	}
	if err = s.DB.WithContext(ctx).Model(&state).Updates(updates).Error; err != nil {
		return state, err
	}
	return s.state()
}

func (s *Service) SetReleaseChannel(ctx context.Context, channel string) (models.HostUpdateState, error) {
	if channel != "rolling" && channel != "tagged" {
		return models.HostUpdateState{}, fmt.Errorf("invalid_release_channel")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.releaseMu.Lock()
	defer s.releaseMu.Unlock()
	if err := requireIdle(s.DB); err != nil {
		return models.HostUpdateState{}, err
	}
	state, err := s.state()
	if err != nil || state.ReleaseChannel == channel {
		return state, err
	}
	err = s.DB.WithContext(ctx).Model(&state).Updates(map[string]any{
		"release_channel": channel, "release": nil, "release_checked_at": nil, "release_error": "", "release_userland": "",
	}).Error
	if err != nil {
		return state, err
	}
	return s.state()
}

func (s *Service) Start(ctx context.Context, action string, input Request, actor string) (Job, error) {
	if !slices.Contains([]string{"check", "audit", "packages-preview", "packages-apply", "sylve-preview", "sylve-apply"}, action) {
		return Job{}, fmt.Errorf("invalid_update_action")
	}
	if len(input.Packages) > 512 {
		return Job{}, fmt.Errorf("too_many_packages")
	}
	for _, name := range input.Packages {
		if !pkgmanager.ValidName(name) {
			return Job{}, fmt.Errorf("invalid_package_name")
		}
	}
	applying := strings.HasSuffix(action, "-apply")
	if (!applying && input.PlanID != "") || (applying && len(input.Packages) > 0) || (input.BootEnvironment && action != "packages-apply") {
		return Job{}, fmt.Errorf("invalid_host_update_request")
	}
	if applying && !input.Acknowledge {
		return Job{}, fmt.Errorf("host_update_acknowledgement_required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var plan models.HostUpdatePlan
	if applying {
		if err := s.DB.First(&plan, "id = ?", input.PlanID).Error; err != nil {
			return Job{}, fmt.Errorf("host_update_plan_not_found")
		}
		if plan.Kind+"-apply" != action {
			return Job{}, fmt.Errorf("host_update_plan_kind_changed")
		}
		if plan.AppliedOperationID != nil {
			job, err := s.Job(ctx, *plan.AppliedOperationID)
			if err != nil {
				return job, err
			}
			ref, err := db.PrepareAsyncAuditRecord(s.Telemetry, ctx, "host_update", job.ID, "host-update:"+job.UUID)
			if err == nil && job.FinishedAt != nil {
				err = db.FinalizeAsyncAuditOperation(s.Telemetry, ref, job.Status, job.Error, nil)
			}
			job.Replayed = true
			return job, err
		}
		if time.Now().After(plan.ExpiresAt) {
			return Job{}, fmt.Errorf("host_update_plan_stale")
		}
		if plan.Kind == "sylve" {
			state, err := s.state()
			if err != nil {
				return Job{}, err
			}
			if plan.Release == nil || plan.Release.Channel != state.ReleaseChannel {
				return Job{}, fmt.Errorf("host_update_plan_stale")
			}
		}
	}
	one := uint(1)
	op := models.HostUpdateOperation{
		UUID:            uuid.NewString(),
		Active:          &one,
		Action:          action,
		Status:          "queued",
		Phase:           "queued",
		PlanID:          input.PlanID,
		Actor:           actor,
		BootEnvironment: input.BootEnvironment,
		Warnings:        []string{},
		CreatedAt:       time.Now().UTC(),
	}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireIdle(tx); err != nil {
			return err
		}
		if err := tx.Create(&op).Error; err != nil {
			return err
		}
		if applying {
			result := tx.Model(&models.HostUpdatePlan{}).Where("id = ? AND applied_operation_id IS NULL AND expires_at > ?", plan.ID, time.Now().UTC()).Update("applied_operation_id", op.ID)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return fmt.Errorf("host_update_plan_already_used")
			}
		}
		return nil
	})
	if err != nil {
		return Job{}, err
	}
	if _, err = db.PrepareAsyncAuditRecord(s.Telemetry, ctx, "host_update", op.ID, "host-update:"+op.UUID); err != nil {
		s.finish(op, err, "")
		return Job{}, err
	}
	go s.execute(op, input.Packages)
	job := Job{HostUpdateOperation: op}
	if applying {
		plan.ExpiresIn = max(0, int(time.Until(plan.ExpiresAt).Seconds()))
		job.Plan = &plan
	}
	return job, nil
}

func (s *Service) Job(ctx context.Context, id uint) (Job, error) {
	job := Job{}
	if err := s.DB.WithContext(ctx).First(&job.HostUpdateOperation, id).Error; err != nil {
		return job, err
	}
	if job.Warnings == nil {
		job.Warnings = []string{}
	}
	if job.PlanID != "" {
		var plan models.HostUpdatePlan
		if err := s.DB.First(&plan, "id = ?", job.PlanID).Error; err != nil {
			return job, err
		}
		plan.ExpiresIn = max(0, int(time.Until(plan.ExpiresAt).Seconds()))
		job.Plan = &plan
	}
	return job, nil
}

func (s *Service) logPath(op models.HostUpdateOperation) (string, error) {
	if _, err := uuid.Parse(op.UUID); err != nil {
		return "", fmt.Errorf("invalid_update_operation")
	}
	dir := filepath.Join(s.directory, op.UUID)
	if _, err := os.Lstat(dir); os.IsNotExist(err) {
		return "", nil
	}
	if err := trustedDirectory(dir); err != nil {
		return "", err
	}
	return filepath.Join(dir, "output.log"), nil
}

func (s *Service) operationDirectory(op models.HostUpdateOperation) (string, error) {
	if _, err := uuid.Parse(op.UUID); err != nil {
		return "", fmt.Errorf("invalid_update_operation")
	}
	dir := filepath.Join(s.directory, op.UUID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	if err := trustedDirectory(dir); err != nil {
		return "", err
	}
	return dir, nil
}

const logChunkBytes = 64 << 10

type LogChunk struct {
	Text  string `json:"text"`
	Start int64  `json:"start"`
	Next  int64  `json:"next"`
}

func (s *Service) Logs(ctx context.Context, id uint, offset, tail int64) (LogChunk, error) {
	chunk := LogChunk{Start: offset, Next: offset}
	if offset < 0 || tail < 0 {
		return chunk, fmt.Errorf("invalid_log_offset")
	}
	job, err := s.Job(ctx, id)
	if err != nil {
		return chunk, err
	}
	path, err := s.logPath(job.HostUpdateOperation)
	if err != nil || path == "" {
		return chunk, err
	}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return chunk, nil
	}
	if err != nil {
		return chunk, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return chunk, err
	}
	if offset > info.Size() {
		return chunk, fmt.Errorf("invalid_log_offset")
	}
	aligned := false
	if tail > 0 && offset == 0 && info.Size() > tail {
		offset, aligned = info.Size()-tail, true
	}
	if _, err = f.Seek(offset, io.SeekStart); err != nil {
		return chunk, err
	}
	data, err := io.ReadAll(io.LimitReader(f, logChunkBytes))
	if err != nil {
		return chunk, err
	}
	start := 0
	if aligned {
		if newline := strings.IndexByte(string(data), '\n'); newline >= 0 && newline+1 < len(data) {
			start = newline + 1
		}
	}
	end := len(data)
	if offset+int64(end) < info.Size() {
		for i := end - 1; i >= max(start, end-utf8.UTFMax); i-- {
			if utf8.RuneStart(data[i]) {
				if !utf8.FullRune(data[i:end]) {
					end = i
				}
				break
			}
		}
	}
	return LogChunk{Text: pkgmanager.Redact(string(data[start:end])), Start: offset + int64(start), Next: offset + int64(end)}, nil
}

func (s *Service) phase(op *models.HostUpdateOperation, phase string) error {
	op.Phase, op.Status = phase, "running"
	return s.DB.Model(op).Updates(map[string]any{"phase": phase, "status": "running"}).Error
}

const rebootNotice = " Host reboot recommended."

func outcome(cause error) (string, string) {
	switch {
	case cause == nil:
		return "success", "completed"
	case errors.Is(cause, errCancelled):
		return "cancelled", "cancelled"
	case errors.Is(cause, errInterrupted), errors.Is(cause, errInterruptedInstall):
		return "interrupted", "interrupted"
	}
	return "failed", "failed"
}

func (s *Service) finish(op models.HostUpdateOperation, cause error, message string) {
	now := time.Now().UTC()
	status, phase := outcome(cause)
	failure := ""
	if cause != nil {
		failure = errorText(cause)
	}
	finalize := func(tx *gorm.DB) error {
		updates := map[string]any{"active": nil, "status": status, "phase": phase, "error": failure, "finished_at": now}
		if message != "" {
			updates["result"] = message
		}
		result := tx.Model(&models.HostUpdateOperation{}).Where("id = ? AND active IS NOT NULL", op.ID).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 || !strings.HasSuffix(op.Action, "-apply") || status == "cancelled" {
			return nil
		}
		severity, title := "info", "Host update completed"
		switch {
		case errors.Is(cause, errInterruptedInstall):
			severity, title = "warning", "Host update interrupted"
		case status == "interrupted":
			title = "Host update interrupted"
		case cause != nil && errors.As(cause, new(notInstalled)):
			title = "Host update not installed"
		case cause != nil && errors.As(cause, new(onlyManager)):
			severity, title = "warning", "Host update stopped after upgrading pkg"
		case cause != nil:
			severity, title = "warning", "Host update failed"
		case strings.Contains(message, rebootNotice):
			severity, title = "warning", "Host update completed, reboot recommended"
		}
		return s.event(tx, "operation", title, strings.TrimSpace(message+" "+failure), severity, op.ID, "history")
	}
	// A failed write would leave the operation active and block every later one
	// until Sylve restarts.
	err := s.DB.Transaction(finalize)
	for attempt := 1; err != nil && attempt < 3; attempt++ {
		time.Sleep(time.Duration(attempt) * time.Second)
		err = s.DB.Transaction(finalize)
	}
	if err != nil {
		logger.L.Error().Err(err).Msg("host_update_completion_failed")
		return
	}
	if err = db.FinalizeAsyncAuditOperation(s.Telemetry, db.AsyncAuditRef{OperationID: "host-update:" + op.UUID}, status, failure, nil); err != nil {
		logger.L.Error().Err(err).Msg("host_update_audit_completion_failed")
	}
}

func (s *Service) execute(op models.HostUpdateOperation, selection []string) {
	dir, err := s.operationDirectory(op)
	if err != nil {
		s.finish(op, err, "")
		return
	}
	file, err := os.OpenFile(filepath.Join(dir, "output.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		s.finish(op, err, "")
		return
	}
	defer file.Close()
	log := pkgmanager.NewLogWriter(file)
	defer log.Flush()
	ctx, cancel := context.WithCancelCause(s.context)
	defer cancel(nil)
	s.jobMu.Lock()
	s.jobID, s.cancelJob, s.committed, s.stopping = op.ID, cancel, false, false
	s.jobMu.Unlock()
	defer func() {
		s.jobMu.Lock()
		if s.jobID == op.ID {
			s.jobID, s.cancelJob = 0, nil
		}
		s.jobMu.Unlock()
	}()
	if strings.HasSuffix(op.Action, "-apply") {
		message, err := s.apply(ctx, &op, log)
		err = s.stopped(ctx, op.ID, err)
		if err != nil {
			_, _ = fmt.Fprintln(log, errorText(err))
		} else if op.Phase == "restarting" {
			log.Flush()
			s.restart()
			return
		}
		s.forget()
		s.finish(op, err, message)
		return
	}
	ctx, stop := context.WithTimeout(ctx, 30*time.Minute)
	defer stop()
	err = s.stopped(ctx, op.ID, s.readOperation(ctx, &op, selection, log))
	if err != nil {
		_, _ = fmt.Fprintln(log, errorText(err))
	}
	s.finish(op, err, "")
}

func (s *Service) stopped(ctx context.Context, id uint, err error) error {
	if err == nil {
		return nil
	}
	s.jobMu.Lock()
	committed := s.jobID == id && s.committed
	s.jobMu.Unlock()
	switch cause := context.Cause(ctx); {
	case committed:
		return err
	case errors.Is(cause, errCancelled):
		return errCancelled
	case errors.Is(cause, errStalled):
		return notInstalled{errStalled}
	case s.context.Err() != nil:
		return errInterrupted
	}
	return err
}

func (s *Service) confirm(id uint) error {
	s.jobMu.Lock()
	defer s.jobMu.Unlock()
	if s.jobID != id || s.stopping {
		return errCancelled
	}
	s.committed = true
	return nil
}

func (s *Service) Cancel(ctx context.Context, id uint) (Job, error) {
	s.jobMu.Lock()
	cancel := s.cancelJob
	if s.jobID != id || s.committed || s.stopping || cancel == nil {
		s.jobMu.Unlock()
		return Job{}, fmt.Errorf("host_update_not_cancellable")
	}
	s.stopping = true
	cancel(errCancelled)
	s.jobMu.Unlock()
	return s.Job(ctx, id)
}

func (s *Service) readOperation(ctx context.Context, op *models.HostUpdateOperation, selection []string, log io.Writer) error {
	state, err := s.state()
	if err != nil {
		return err
	}
	switch op.Action {
	case "sylve-preview":
		return s.releasePreview(ctx, op, state)
	case "check":
		err := s.monitor(ctx, op, state, log)
		if ctx.Err() == nil {
			s.warn(op, s.checkRelease(ctx))
		}
		return err
	case "audit":
		return s.monitor(ctx, op, state, log)
	}
	client, inventory, err := s.inspect(ctx, op, state, log)
	if err != nil {
		return err
	}
	if len(selection) > 0 {
		seen := map[string]bool{}
		for _, name := range selection {
			index := slices.IndexFunc(inventory, func(pkg pkgmanager.Package) bool { return pkg.Name == name })
			if index < 0 || seen[name] || inventory[index].Locked {
				return fmt.Errorf("invalid_package_selection")
			}
			if strings.HasPrefix(inventory[index].Origin, "base/") || pkgmanager.Classify(inventory[index].Name, inventory[index].Origin) == pkgmanager.KindKernel {
				return fmt.Errorf("host_base_selection_requires_all")
			}
			seen[name] = true
		}
	}
	all := len(selection) == 0
	repos, repoHash, err := client.Repositories(ctx)
	if err != nil {
		return err
	}
	if err = s.refreshRepositories(ctx, op, client, inventory, repos, repoHash); err != nil {
		return err
	}
	if err = s.phase(op, "solving"); err != nil {
		return err
	}
	plan, err := client.HostPreview(ctx, repos, selection)
	if err != nil {
		return err
	}
	if err = client.ValidateInstalled(plan, inventory); err != nil {
		return err
	}
	selection = client.HostSelection
	if all && len(selection) == 0 {
		if err = s.storeAvailable(inventory, plan, "", op.ID); err != nil {
			return err
		}
	}
	if len(plan.Changes) == 0 {
		return s.DB.Model(op).Update("result", "No package changes available.").Error
	}
	catalogHash, err := client.CatalogDigest(ctx, repos)
	if err != nil {
		return err
	}
	stored := models.HostUpdatePlan{
		ID:             uuid.NewString(),
		Kind:           "packages",
		Selection:      selection,
		Transaction:    plan,
		Manager:        client.HostManager,
		Host:           *client.HostSystem,
		InventoryHash:  pkgmanager.InventoryDigest(inventory),
		RepositoryHash: repoHash,
		CatalogHash:    catalogHash,
		ExecutableHash: s.runningDigest,
		ExpiresAt:      time.Now().UTC().Add(10 * time.Minute),
	}
	if err = s.DB.Create(&stored).Error; err != nil {
		return err
	}
	op.PlanID = stored.ID
	return s.DB.Model(op).Update("plan_id", stored.ID).Error
}

func (s *Service) inspect(ctx context.Context, op *models.HostUpdateOperation, state models.HostUpdateState, log io.Writer) (*pkgmanager.Client, []pkgmanager.Package, error) {
	if err := s.phase(op, "reading_inventory"); err != nil {
		return nil, nil, err
	}
	client := s.client(log)
	if err := s.probe(); err != nil {
		return nil, nil, err
	}
	inventory, err := client.Inventory(ctx)
	if err != nil {
		return nil, nil, err
	}
	now := time.Now().UTC()
	if err = s.DB.Model(&state).Select("Inventory", "InventoryAt", "LastAttemptAt").Updates(&models.HostUpdateState{Inventory: inventory, InventoryAt: &now, LastAttemptAt: &now}).Error; err != nil {
		return nil, nil, err
	}
	info, err := client.InspectHost(ctx, inventory)
	if err != nil {
		return nil, nil, err
	}
	if info.RecordedRepository != "" && log != nil {
		_, _ = fmt.Fprintf(log, "Base packages were installed from %s, which is no longer configured. Using %s, the only enabled repository that provides base for this branch.\n", info.RecordedRepository, info.Repository)
	}
	client.HostSystem = &info
	client.SylveVersion = s.version
	if s.installed(ctx).Mode != "package" {
		client.PreserveExecutable = s.executable
	}
	return client, inventory, nil
}

func (s *Service) warn(op *models.HostUpdateOperation, err error) {
	if err == nil || cancelled(err) {
		return
	}
	op.Warnings = append(op.Warnings, errorText(err))
	if updateErr := s.DB.Model(op).Select("Warnings").Updates(&models.HostUpdateOperation{Warnings: op.Warnings}).Error; updateErr != nil {
		logger.L.Warn().Err(updateErr).Msg("host_update_warning_persistence_failed")
	}
}

func (s *Service) health(part string, err error) {
	if healthErr := s.recordHealth(part, err); healthErr != nil {
		logger.L.Warn().Err(healthErr).Msg("host_update_health_persistence_failed")
	}
}

func (s *Service) monitor(ctx context.Context, op *models.HostUpdateOperation, state models.HostUpdateState, log io.Writer) error {
	client, inventory, err := s.inspect(ctx, op, state, log)
	if err != nil {
		column, part := "check_error", "check"
		if op.Action == "audit" {
			column, part = "audit_error", "audit"
		}
		s.storeError(column, err)
		if op.Action == "check" && code(err) == "host_updates_require_pkgbase" {
			return nil
		}
		s.health(part, err)
		return err
	}
	auditErr := s.auditPackages(ctx, op, client, inventory, log)
	s.storeError("audit_error", auditErr)
	s.health("audit", auditErr)
	if op.Action == "audit" {
		return auditErr
	}
	s.warn(op, auditErr)
	packageErr := s.checkPackages(ctx, op, client, inventory)
	s.storeError("check_error", packageErr)
	s.health("check", packageErr)
	return packageErr
}

func (s *Service) auditPackages(ctx context.Context, op *models.HostUpdateOperation, client *pkgmanager.Client, inventory []pkgmanager.Package, log io.Writer) error {
	if err := s.phase(op, "auditing"); err != nil {
		return err
	}
	report, err := client.Audit(ctx, inventory, true)
	if err != nil {
		return err
	}
	if log != nil {
		_, _ = fmt.Fprintf(log, "Vulnerability audit: %d affected packages.\n", len(report.Packages))
	}
	return s.storeAudit(inventory, report, op.ID)
}

var blockingCodes = []string{
	"host_base_transaction_unsupported",
	"host_base_branch_changed",
	"host_protected_package_change",
	"host_base_package_locked",
	"protected_or_locked_package_change",
	"host_package_manager_upgrade_unsupported",
}

func (s *Service) checkPackages(ctx context.Context, op *models.HostUpdateOperation, client *pkgmanager.Client, inventory []pkgmanager.Package) error {
	repos, repoHash, err := client.Repositories(ctx)
	if err != nil {
		return err
	}
	if err = s.refreshRepositories(ctx, op, client, inventory, repos, repoHash); err != nil {
		return err
	}
	if err = s.phase(op, "solving"); err != nil {
		return err
	}
	plan, err := client.HostCheck(ctx, repos)
	if err != nil {
		return err
	}
	blocked := client.ValidateHostPlan(plan)
	if blocked == nil {
		blocked = client.ValidateInstalled(plan, inventory)
	}
	if blocked != nil && !slices.Contains(blockingCodes, code(blocked)) {
		return blocked
	}
	reason := ""
	if blocked != nil {
		reason = errorText(blocked)
		if client.Log != nil {
			_, _ = fmt.Fprintf(client.Log, "These updates need the command line: %s\n", reason)
		}
	}
	return s.storeAvailable(inventory, plan, reason, op.ID)
}

func (s *Service) refreshRepositories(ctx context.Context, op *models.HostUpdateOperation, client *pkgmanager.Client, inventory []pkgmanager.Package, repos []pkgmanager.Repository, repoHash string) error {
	state, err := s.state()
	if err != nil {
		return err
	}
	inventoryHash := pkgmanager.InventoryDigest(inventory)
	refreshed := state.RepositoriesRefreshedAt
	reuse := op.Action == "packages-preview" && refreshed != nil && !refreshed.After(time.Now()) && time.Since(*refreshed) < 5*time.Minute && state.RepositoryHash == repoHash && state.RepositoryInventoryHash == inventoryHash
	if reuse {
		reuse, err = client.CatalogsPresent(repos)
		if err != nil {
			return err
		}
	}
	if reuse {
		if client.Log != nil {
			_, _ = fmt.Fprintln(client.Log, "Reusing recent repository catalogs. Use Check for updates to refresh them.")
		}
		return nil
	}
	if err = s.phase(op, "refreshing_repositories"); err != nil {
		return err
	}
	if err = s.DB.Model(&state).Updates(map[string]any{"repositories_refreshed_at": nil, "repository_hash": "", "repository_inventory_hash": ""}).Error; err != nil {
		return err
	}
	if err = client.Refresh(ctx, repos); err != nil {
		return err
	}
	return s.DB.Model(&state).Updates(map[string]any{"repositories_refreshed_at": time.Now().UTC(), "repository_hash": repoHash, "repository_inventory_hash": inventoryHash}).Error
}
