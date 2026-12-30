// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package fencing

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/alchemillahq/sylve/pkg/watchdog"
	"golang.org/x/sys/unix"
)

const (
	sysctlDebuggerOnPanic = "debug.debugger_on_panic"
	sysctlPanicRebootWait = "kern.panic_reboot_wait_time"
)

var ErrHelperRunning = errors.New("fence_helper_already_running")

type helper struct {
	ops       hostOps
	statePath string

	mu        sync.Mutex
	dev       watchdog.Device
	state     helperState
	timeout   time.Duration
	patUntil  int64
	lastPat   int64
	memlocked bool
	lastErr   string
	now       func() int64
	wallNow   func() time.Time

	kick chan struct{}
	quit chan struct{}
	once sync.Once
}

func newHelper(ops hostOps, statePath string) *helper {
	return &helper{
		ops:       ops,
		statePath: statePath,
		now:       MonotonicNow,
		wallNow:   time.Now,
		kick:      make(chan struct{}, 1),
		quit:      make(chan struct{}),
	}
}

func RunHelper(ctx context.Context, socketPath, statePath string) error {
	lock, err := os.OpenFile(statePath+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return ErrHelperRunning
	}

	runtime.GOMAXPROCS(2)
	debug.SetGCPercent(400)
	h := newHelper(defaultHostOps(), statePath)
	h.memlocked = unix.Mlockall(unix.MCL_CURRENT|unix.MCL_FUTURE) == nil
	if _, _, errno := unix.Syscall(unix.SYS_MADVISE, 0, 0, unix.MADV_PROTECT); errno != 0 {
		log.Printf("fence_helper_protect_failed: %v", errno)
	}
	if err := raisePriority(); err != nil {
		log.Printf("fence_helper_rtprio_failed: %v", err)
	}
	if err := h.init(); err != nil {
		log.Printf("fence_helper_init_failed: %v", err)
	}
	log.Printf("fence_helper_started mode=%s drivers=%v reason=%s armed=%t memlocked=%t",
		h.state.Mode, h.state.Drivers, h.state.Reason, h.state.Armed, h.memlocked)

	_ = os.Remove(socketPath)
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return err
	}
	defer listener.Close()
	if err := os.Chmod(socketPath, 0o600); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go h.patLoop(ctx)
	go h.signalLoop(ctx)
	go func() {
		select {
		case <-ctx.Done():
		case <-h.quit:
		}
		_ = listener.Close()
	}()

	for {
		conn, err := listener.Accept()
		if err != nil {
			select {
			case <-h.quit:
				return nil
			case <-ctx.Done():
				return nil
			default:
			}
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go h.serve(conn)
	}
}

type rtprio struct {
	Type uint16
	Prio uint16
}

func raisePriority() error {
	priority := rtprio{Type: 2, Prio: 8}
	_, _, errno := unix.Syscall(unix.SYS_RTPRIO, 1, uintptr(os.Getpid()), uintptr(unsafe.Pointer(&priority)))
	if errno != 0 {
		return errno
	}
	return nil
}

func (h *helper) init() error {
	bootID, _ := h.ops.bootID()
	previous, found, err := readHelperState(h.statePath)
	if err != nil {
		log.Printf("fence_helper_state_unreadable: %v", err)
		found = false
	}
	sameBoot := found && bootID != "" && previous.BootID == bootID

	h.mu.Lock()
	defer h.mu.Unlock()
	h.state = helperState{BootID: bootID, Mode: ModeNone}
	if sameBoot {
		h.state.SavedDebuggerOnPanic = previous.SavedDebuggerOnPanic
		h.state.SavedPanicRebootWait = previous.SavedPanicRebootWait
	}

	if h.ops.watchdogdRunning() {
		h.state.Reason = ReasonWatchdogdRunning
		return h.persistLocked()
	}
	dev, err := h.ops.openDevice()
	if err != nil {
		h.state.Reason = ReasonDeviceMissing
		_ = h.persistLocked()
		return err
	}
	h.dev = dev

	armedNow, _ := h.ops.watchdogArmed()
	if sameBoot && previous.Mode != ModeNone {
		if armedNow && !previous.Armed {
			h.state.Reason = ReasonWatchdogInUse
			return h.persistLocked()
		}
		h.state.Mode = previous.Mode
		h.state.Drivers = previous.Drivers
		h.state.Armed = previous.Armed
		h.state.Test = previous.Test
		h.state.ArmedSince = previous.ArmedSince
		h.state.TimeoutMs = previous.TimeoutMs
		h.timeout = time.Duration(previous.TimeoutMs) * time.Millisecond
		return h.persistLocked()
	}
	if armedNow {
		h.state.Reason = ReasonWatchdogInUse
		return h.persistLocked()
	}

	drivers := detectDrivers(h.ops)
	mode := ModeSoftware
	if len(drivers) > 0 {
		mode = ModeHardware
	} else if err := dev.SetSoft(true); err != nil {
		h.state.Reason = ReasonSetSoftFailed
		_ = h.persistLocked()
		return err
	}
	if err := dev.SetPretimeoutAction(watchdog.ActionPanic | watchdog.ActionLog); err != nil {
		h.state.Reason = ReasonActionFailed
		_ = h.persistLocked()
		return err
	}
	if err := dev.SetSoftTimeoutAction(watchdog.ActionPanic | watchdog.ActionLog); err != nil {
		log.Printf("fence_helper_soft_timeout_action_failed: %v", err)
	}
	h.state.Mode = mode
	h.state.Drivers = drivers
	return h.persistLocked()
}

func (h *helper) persistLocked() error {
	if h.statePath == "" {
		return nil
	}
	if err := writeJSONFile(h.statePath, h.state); err != nil {
		log.Printf("fence_helper_state_write_failed: %v", err)
		return err
	}
	return nil
}

func (h *helper) statusLocked() Status {
	debuggerOnPanic, _ := h.ops.readInt(sysctlDebuggerOnPanic)
	panicRebootWait, _ := h.ops.readInt(sysctlPanicRebootWait)
	timeout := h.timeout
	if timeout == 0 {
		timeout = DefaultTimeout
	}
	return Status{
		PID:             os.Getpid(),
		BootID:          h.state.BootID,
		Mode:            h.state.Mode,
		Drivers:         append([]string(nil), h.state.Drivers...),
		Reason:          h.state.Reason,
		Armed:           h.state.Armed,
		Test:            h.state.Test,
		TimeoutMs:       timeout.Milliseconds(),
		EffectiveMs:     EffectiveTimeout(h.state.Mode, h.state.Drivers, timeout).Milliseconds(),
		PatUntilNs:      h.patUntil,
		LastPatNs:       h.lastPat,
		NowNs:           h.now(),
		Memlocked:       h.memlocked,
		DebuggerOnPanic: debuggerOnPanic,
		PanicRebootWait: panicRebootWait,
		LastError:       h.lastErr,
	}
}

func (h *helper) handle(request Request) Response {
	h.mu.Lock()
	defer h.mu.Unlock()
	var err error
	switch request.Op {
	case OpStatus:
	case OpArm:
		err = h.armLocked(request)
	case OpPat:
		if !h.state.Armed {
			err = fmt.Errorf("fence_helper_not_armed")
			break
		}
		h.patUntil = request.PatUntilNs
		h.signalPat()
	case OpDisarm:
		err = h.disarmLocked()
	case OpExit:
		if h.state.Armed {
			err = fmt.Errorf("fence_helper_armed")
			break
		}
		h.once.Do(func() { close(h.quit) })
	default:
		err = fmt.Errorf("fence_helper_unknown_op")
	}
	response := Response{OK: err == nil, Status: h.statusLocked()}
	if err != nil {
		response.Error = err.Error()
	}
	return response
}

func (h *helper) signalPat() {
	select {
	case h.kick <- struct{}{}:
	default:
	}
}

func (h *helper) armLocked(request Request) error {
	if h.state.Mode == ModeNone || h.dev == nil {
		reason := h.state.Reason
		if reason == "" {
			reason = "fence_unavailable"
		}
		return fmt.Errorf("fence_helper_unavailable: %s", reason)
	}
	timeout := time.Duration(request.TimeoutMs) * time.Millisecond
	if timeout <= hardwarePreBefore {
		timeout = DefaultTimeout
	}
	if !h.state.Armed {
		if err := h.saveAndSetPanicSysctlsLocked(); err != nil {
			h.lastErr = err.Error()
			return err
		}
	}
	if err := h.dev.SetTimeout(timeout); err != nil {
		h.lastErr = err.Error()
		return err
	}
	now := h.now()
	h.lastPat = now
	h.lastErr = ""
	if h.state.Mode == ModeHardware {
		if err := h.dev.SetPretimeout(hardwarePreBefore); err != nil {
			h.lastErr = err.Error()
			log.Printf("fence_helper_pretimeout_failed: %v", err)
		}
	}
	if !h.state.Armed {
		h.state.ArmedSince = h.wallNow().UTC()
	}
	h.timeout = timeout
	h.patUntil = request.PatUntilNs
	h.state.Armed = true
	h.state.Test = request.Test
	h.state.TimeoutMs = timeout.Milliseconds()
	_ = h.persistLocked()
	log.Printf("fence_helper_armed mode=%s timeout=%s test=%t", h.state.Mode, timeout, request.Test)
	return nil
}

func (h *helper) disarmLocked() error {
	if h.dev != nil && h.state.Armed {
		if err := h.dev.SetTimeout(0); err != nil {
			h.lastErr = err.Error()
			return err
		}
	}
	h.patUntil = 0
	h.state.Armed = false
	h.state.Test = false
	h.state.ArmedSince = time.Time{}
	h.restorePanicSysctlsLocked()
	_ = h.persistLocked()
	log.Printf("fence_helper_disarmed")
	return nil
}

func (h *helper) saveAndSetPanicSysctlsLocked() error {
	if h.state.SavedDebuggerOnPanic == nil {
		if value, err := h.ops.readInt(sysctlDebuggerOnPanic); err == nil {
			h.state.SavedDebuggerOnPanic = &value
		}
	}
	if h.state.SavedPanicRebootWait == nil {
		if value, err := h.ops.readInt(sysctlPanicRebootWait); err == nil {
			h.state.SavedPanicRebootWait = &value
		}
	}
	if h.state.SavedDebuggerOnPanic != nil && *h.state.SavedDebuggerOnPanic != 0 {
		if err := h.ops.writeInt(sysctlDebuggerOnPanic, 0); err != nil {
			return fmt.Errorf("fence_helper_debugger_on_panic_set_failed: %w", err)
		}
	}
	if h.state.SavedPanicRebootWait != nil {
		if err := h.ops.writeInt(sysctlPanicRebootWait, 0); err != nil {
			log.Printf("fence_helper_panic_reboot_wait_set_failed: %v", err)
		}
	}
	return nil
}

func (h *helper) restorePanicSysctlsLocked() {
	if saved := h.state.SavedDebuggerOnPanic; saved != nil {
		if err := h.ops.writeInt(sysctlDebuggerOnPanic, *saved); err == nil {
			h.state.SavedDebuggerOnPanic = nil
		}
	}
	if saved := h.state.SavedPanicRebootWait; saved != nil {
		if err := h.ops.writeInt(sysctlPanicRebootWait, *saved); err == nil {
			h.state.SavedPanicRebootWait = nil
		}
	}
}

func (h *helper) patOnce() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.state.Armed || h.dev == nil {
		return
	}
	now := h.now()
	if now >= h.patUntil {
		return
	}
	if err := h.dev.SetTimeout(h.timeout); err != nil {
		h.lastErr = err.Error()
		return
	}
	h.lastPat = now
}

func (h *helper) patLoop(ctx context.Context) {
	runtime.LockOSThread()
	ticker := time.NewTicker(patInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.quit:
			return
		case <-ticker.C:
		case <-h.kick:
		}
		h.patOnce()
	}
}

func (h *helper) signalLoop(ctx context.Context) {
	signal.Ignore(syscall.SIGPIPE, syscall.SIGHUP)
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(signals)
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.quit:
			return
		case sig := <-signals:
			h.mu.Lock()
			armed := h.state.Armed
			h.mu.Unlock()
			if armed {
				log.Printf("fence_helper_signal_ignored_while_armed signal=%s", sig)
				continue
			}
			h.once.Do(func() { close(h.quit) })
			return
		}
	}
}

func (h *helper) serve(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewScanner(conn)
	reader.Buffer(make([]byte, 0, 4096), 64*1024)
	encoder := json.NewEncoder(conn)
	for {
		_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
		if !reader.Scan() {
			return
		}
		var request Request
		response := Response{}
		if err := json.Unmarshal(reader.Bytes(), &request); err != nil {
			response.Error = "fence_helper_bad_request"
		} else {
			response = h.handle(request)
		}
		if err := encoder.Encode(response); err != nil {
			return
		}
	}
}
