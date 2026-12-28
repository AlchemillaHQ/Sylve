// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package fencing

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/alchemillahq/sylve/pkg/utils"
)

var testedBranches = map[int]bool{15: true, 16: true}

const (
	helperStartWait  = 5 * time.Second
	superviseEvery   = 2 * time.Second
	testFireDeadline = 90 * time.Second
)

type Availability struct {
	Available bool          `json:"available"`
	Mode      string        `json:"mode"`
	Drivers   []string      `json:"drivers"`
	Effective time.Duration `json:"effective"`
	Reason    string        `json:"reason,omitempty"`
	Kernel    string        `json:"kernel"`
	Tested    bool          `json:"tested"`
	Unproven  bool          `json:"unproven"`
}

type PreviousBoot struct {
	BootID     string    `json:"bootId"`
	ArmedSince time.Time `json:"armedSince"`
	Mode       string    `json:"mode"`
	Test       bool      `json:"test"`
}

type TestRecord struct {
	BootID    string    `json:"bootId"`
	Kernel    string    `json:"kernel"`
	Mode      string    `json:"mode"`
	Drivers   []string  `json:"drivers"`
	StartedAt time.Time `json:"startedAt"`
	Result    string    `json:"result,omitempty"`
	CheckedAt time.Time `json:"checkedAt,omitempty"`
}

const (
	TestResultPassed  = "passed"
	TestResultFailed  = "failed"
	TestResultPending = "pending"
)

type Manager struct {
	exe        string
	socketPath string
	statePath  string
	logPath    string
	testPath   string
	client     Client
	bootID     func() (string, error)
	spawn      func() error

	spawnMu      sync.Mutex
	mu           sync.Mutex
	started      bool
	status       Status
	statusErr    error
	statusAt     time.Time
	desiredArmed bool
	desiredUntil time.Time
	inherited    time.Time
	hasInherited bool
	previous     *PreviousBoot
	test         *TestRecord
}

func NewManager(dataPath, exe string) *Manager {
	runDir := filepath.Join(dataPath, "run")
	m := &Manager{
		exe:        exe,
		socketPath: filepath.Join(runDir, "fence.sock"),
		statePath:  filepath.Join(runDir, "fence-helper.json"),
		logPath:    filepath.Join(dataPath, "logs", "fence-helper.log"),
		testPath:   filepath.Join(dataPath, "fence-test.json"),
		bootID:     utils.HostBootID,
	}
	m.client = Client{SocketPath: m.socketPath}
	m.spawn = m.spawnHelper
	return m
}

func (m *Manager) Start(ctx context.Context) error {
	m.mu.Lock()
	m.started = true
	m.mu.Unlock()
	bootID, _ := m.bootID()
	if state, found, err := readHelperState(m.statePath); err == nil && found &&
		state.Armed && state.BootID != "" && state.BootID != bootID {
		m.previous = &PreviousBoot{
			BootID: state.BootID, ArmedSince: state.ArmedSince, Mode: state.Mode, Test: state.Test,
		}
	}
	var record TestRecord
	if found, err := readJSONFile(m.testPath, &record); err == nil && found {
		if record.Result == "" && record.BootID != bootID {
			record.Result = TestResultFailed
			if m.previous != nil && m.previous.Test {
				record.Result = TestResultPassed
			}
			record.CheckedAt = time.Now().UTC()
			_ = writeJSONFile(m.testPath, record)
		}
		m.test = &record
	}

	status, err := m.ensureHelper(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recordStatusLocked(status, err)
	if err != nil {
		return err
	}
	if status.Armed && !status.Test {
		m.hasInherited = true
		m.inherited = time.Now().Add(time.Duration(status.PatUntilNs - status.NowNs))
		m.desiredArmed = true
		m.desiredUntil = m.inherited
	}
	return nil
}

func (m *Manager) recordStatusLocked(status Status, err error) {
	m.statusErr = err
	m.statusAt = time.Now()
	if err == nil {
		m.status = status
	}
}

func (m *Manager) ensureHelper(ctx context.Context) (Status, error) {
	m.spawnMu.Lock()
	defer m.spawnMu.Unlock()
	if response, err := m.client.Do(ctx, Request{Op: OpStatus}); err == nil {
		return response.Status, nil
	}
	if err := m.spawn(); err != nil {
		return Status{}, err
	}
	deadline := time.Now().Add(helperStartWait)
	var lastErr error
	for time.Now().Before(deadline) {
		response, err := m.client.Do(ctx, Request{Op: OpStatus})
		if err == nil {
			return response.Status, nil
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return Status{}, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return Status{}, fmt.Errorf("fence_helper_start_failed: %w", lastErr)
}

func (m *Manager) spawnHelper() error {
	if err := os.MkdirAll(filepath.Dir(m.socketPath), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(m.logPath), 0o750); err != nil {
		return err
	}
	logFile, err := os.OpenFile(m.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	defer logFile.Close()
	cmd := exec.Command(m.exe, "fence-helper", "--socket", m.socketPath, "--state", m.statePath)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func (m *Manager) Status() (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status, m.statusErr
}

func (m *Manager) Availability() Availability {
	m.mu.Lock()
	status, statusErr := m.status, m.statusErr
	test := m.test
	m.mu.Unlock()

	kernel := OSRelease()
	tested := testedBranches[OSBranch(kernel)]
	if !tested && test != nil && test.Result == TestResultPassed && test.Kernel == kernel {
		tested = true
	}
	availability := Availability{
		Mode:      status.Mode,
		Drivers:   status.Drivers,
		Effective: time.Duration(status.EffectiveMs) * time.Millisecond,
		Reason:    status.Reason,
		Kernel:    kernel,
		Tested:    tested,
		Unproven:  status.Mode == ModeHardware && (test == nil || test.Result != TestResultPassed),
	}
	switch {
	case statusErr != nil:
		availability.Mode = ModeNone
		availability.Reason = "fence_helper_unreachable"
	case status.Mode == "" || status.Mode == ModeNone:
		availability.Mode = ModeNone
		if availability.Reason == "" {
			availability.Reason = "fence_unavailable"
		}
	case !tested:
		availability.Reason = "kernel_untested"
	default:
		availability.Available = true
	}
	return availability
}

func (m *Manager) InheritedDeadline() (time.Time, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.inherited, m.hasInherited
}

func (m *Manager) PreviousBoot() *PreviousBoot {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.previous == nil {
		return nil
	}
	previous := *m.previous
	return &previous
}

func (m *Manager) LastTest() *TestRecord {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.test == nil {
		return nil
	}
	record := *m.test
	return &record
}

func (m *Manager) do(ctx context.Context, request Request) (Status, error) {
	response, err := m.client.Do(ctx, request)
	if err != nil && response.Status.PID == 0 {
		if _, spawnErr := m.ensureHelper(ctx); spawnErr != nil {
			return Status{}, errors.Join(err, spawnErr)
		}
		response, err = m.client.Do(ctx, request)
	}
	m.mu.Lock()
	m.recordStatusLocked(response.Status, err)
	m.mu.Unlock()
	return response.Status, err
}

func (m *Manager) Arm(ctx context.Context, until time.Time) error {
	m.mu.Lock()
	m.desiredArmed = true
	m.desiredUntil = until
	m.hasInherited = false
	m.mu.Unlock()
	status, err := m.do(ctx, Request{Op: OpStatus})
	if err != nil {
		return err
	}
	if status.Armed && !status.Test {
		_, err = m.do(ctx, Request{Op: OpPat, PatUntilNs: MonotonicDeadline(until)})
		return err
	}
	if !until.After(time.Now()) {
		return fmt.Errorf("fence_arm_deadline_passed")
	}
	_, err = m.do(ctx, Request{
		Op: OpArm, TimeoutMs: DefaultTimeout.Milliseconds(), PatUntilNs: MonotonicDeadline(until),
	})
	return err
}

func (m *Manager) Pat(ctx context.Context, until time.Time) error {
	m.mu.Lock()
	m.desiredUntil = until
	m.mu.Unlock()
	_, err := m.do(ctx, Request{Op: OpPat, PatUntilNs: MonotonicDeadline(until)})
	return err
}

func (m *Manager) Disarm(ctx context.Context) error {
	m.mu.Lock()
	m.desiredArmed = false
	m.desiredUntil = time.Time{}
	m.hasInherited = false
	m.mu.Unlock()
	_, err := m.do(ctx, Request{Op: OpDisarm})
	return err
}

func (m *Manager) Supervise(ctx context.Context) {
	ticker := time.NewTicker(superviseEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		m.superviseOnce(ctx)
	}
}

func (m *Manager) superviseOnce(ctx context.Context) {
	m.mu.Lock()
	started := m.started
	m.mu.Unlock()
	if !started {
		return
	}
	status, err := m.ensureHelper(ctx)
	m.mu.Lock()
	m.recordStatusLocked(status, err)
	desiredArmed, until := m.desiredArmed, m.desiredUntil
	test := m.test
	m.mu.Unlock()
	if err != nil {
		return
	}
	if test != nil && test.Result == "" && status.Test && time.Since(test.StartedAt) > testFireDeadline {
		m.finishTest(ctx, TestResultFailed)
		return
	}
	if !desiredArmed || status.Test || !until.After(time.Now()) {
		return
	}
	if !status.Armed {
		_, _ = m.do(ctx, Request{
			Op: OpArm, TimeoutMs: DefaultTimeout.Milliseconds(), PatUntilNs: MonotonicDeadline(until),
		})
		return
	}
	if status.PatUntilNs < MonotonicDeadline(until)-int64(time.Second) {
		_, _ = m.do(ctx, Request{Op: OpPat, PatUntilNs: MonotonicDeadline(until)})
	}
}

func (m *Manager) Shutdown(ctx context.Context) {
	status, err := m.client.Do(ctx, Request{Op: OpStatus})
	if err != nil || status.Status.Armed {
		return
	}
	_, _ = m.client.Do(ctx, Request{Op: OpExit})
}

func (m *Manager) Restart(ctx context.Context) error {
	if _, err := m.client.Do(ctx, Request{Op: OpExit}); err != nil && !isConnectionError(err) {
		return err
	}
	deadline := time.Now().Add(helperStartWait)
	for time.Now().Before(deadline) {
		if _, err := m.client.Do(ctx, Request{Op: OpStatus}); err != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	status, err := m.ensureHelper(ctx)
	m.mu.Lock()
	m.recordStatusLocked(status, err)
	m.mu.Unlock()
	return err
}

func isConnectionError(err error) bool {
	var opErr interface{ Timeout() bool }
	return errors.As(err, &opErr) || errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.ENOENT)
}

func (m *Manager) TakeOverWatchdogd(ctx context.Context) error {
	if WatchdogdRunning() {
		if err := runQuiet("/usr/sbin/service", "watchdogd", "onestop"); err != nil {
			return fmt.Errorf("watchdogd_stop_failed: %w", err)
		}
	}
	if err := runQuiet("/usr/sbin/sysrc", "watchdogd_enable=NO"); err != nil {
		return fmt.Errorf("watchdogd_disable_failed: %w", err)
	}
	deadline := time.Now().Add(helperStartWait)
	for WatchdogdRunning() {
		if time.Now().After(deadline) {
			return fmt.Errorf("watchdogd_still_running")
		}
		time.Sleep(200 * time.Millisecond)
	}
	return m.Restart(ctx)
}

func (m *Manager) StartTest(ctx context.Context) error {
	availability := m.Availability()
	if availability.Mode == ModeNone {
		return fmt.Errorf("fence_test_unavailable: %s", availability.Reason)
	}
	status, err := m.do(ctx, Request{Op: OpStatus})
	if err != nil {
		return err
	}
	if status.Armed {
		return fmt.Errorf("fence_test_node_armed")
	}
	bootID, _ := m.bootID()
	record := TestRecord{
		BootID:    bootID,
		Kernel:    availability.Kernel,
		Mode:      availability.Mode,
		Drivers:   availability.Drivers,
		StartedAt: time.Now().UTC(),
	}
	if err := writeJSONFile(m.testPath, record); err != nil {
		return err
	}
	m.mu.Lock()
	m.test = &record
	m.mu.Unlock()
	if _, err := m.do(ctx, Request{Op: OpArm, TimeoutMs: (10 * time.Second).Milliseconds(), Test: true}); err != nil {
		m.finishTest(ctx, TestResultFailed)
		return err
	}
	return nil
}

func (m *Manager) finishTest(ctx context.Context, result string) {
	_, _ = m.do(ctx, Request{Op: OpDisarm})
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.test == nil {
		return
	}
	m.test.Result = result
	m.test.CheckedAt = time.Now().UTC()
	_ = writeJSONFile(m.testPath, *m.test)
}

func (m *Manager) TestPending() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.test != nil && m.test.Result == ""
}
