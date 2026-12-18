// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package guard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

const (
	authLogOK         = ""
	authLogMissing    = "auth_log_missing"
	authLogUnreadable = "auth_log_unreadable"

	maxLogLineBytes  = 4096
	logReadChunk     = 32 * 1024
	rotatedFileGrace = time.Minute

	followerStopIdent = 1
	fileEvents        = unix.NOTE_WRITE | unix.NOTE_EXTEND | unix.NOTE_DELETE | unix.NOTE_RENAME | unix.NOTE_ATTRIB
)

type tailedFile struct {
	file     *os.File
	fd       int
	info     os.FileInfo
	offset   int64
	partial  []byte
	skipping bool
}

func openTailed(path string, atEnd bool) (*tailedFile, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	tailed := &tailedFile{file: file, fd: int(file.Fd()), info: info}
	if atEnd {
		tailed.offset = info.Size()
	}
	return tailed, nil
}

func (t *tailedFile) read(onLine func(string)) {
	if info, err := t.file.Stat(); err == nil && info.Size() < t.offset {
		t.offset = 0
		t.partial = t.partial[:0]
		t.skipping = false
	}
	buf := make([]byte, logReadChunk)
	for {
		n, err := t.file.ReadAt(buf, t.offset)
		if n > 0 {
			t.offset += int64(n)
			t.consume(buf[:n], onLine)
		}
		if n == 0 || err != nil {
			return
		}
	}
}

func (t *tailedFile) consume(data []byte, onLine func(string)) {
	for len(data) > 0 {
		newline := bytes.IndexByte(data, '\n')
		if newline < 0 {
			if !t.skipping {
				t.partial = append(t.partial, data...)
				if len(t.partial) > maxLogLineBytes {
					t.partial = t.partial[:0]
					t.skipping = true
				}
			}
			return
		}
		if t.skipping {
			t.skipping = false
		} else if line := data[:newline]; len(t.partial)+len(line) <= maxLogLineBytes {
			onLine(string(append(t.partial, line...)))
		}
		t.partial = t.partial[:0]
		data = data[newline+1:]
	}
}

func (t *tailedFile) close() {
	t.file.Close()
}

func logFileState(err error) string {
	if errors.Is(err, os.ErrNotExist) {
		return authLogMissing
	}
	return authLogUnreadable
}

type logFollower struct {
	path    string
	onLine  func(string)
	onState func(string)

	kq       int
	dirFD    int
	current  *tailedFile
	previous *tailedFile
}

func followLog(ctx context.Context, path string, onLine func(string), onState func(string)) error {
	kq, err := unix.Kqueue()
	if err != nil {
		onState(authLogUnreadable)
		return fmt.Errorf("failed to create a kqueue: %w", err)
	}
	unix.CloseOnExec(kq)
	f := &logFollower{path: path, onLine: onLine, onState: onState, kq: kq, dirFD: -1}
	defer f.close()

	if err := f.register(followerStopIdent, unix.EVFILT_USER, unix.EV_ADD|unix.EV_CLEAR, 0); err != nil {
		onState(authLogUnreadable)
		return err
	}
	stopped := make(chan struct{})
	var waker sync.WaitGroup
	waker.Add(1)
	go func() {
		defer waker.Done()
		select {
		case <-ctx.Done():
			_ = f.register(followerStopIdent, unix.EVFILT_USER, 0, unix.NOTE_TRIGGER)
		case <-stopped:
		}
	}()
	defer func() {
		close(stopped)
		waker.Wait()
	}()

	dirFD, err := unix.Open(filepath.Dir(path), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		onState(authLogUnreadable)
		return fmt.Errorf("failed to open %s: %w", filepath.Dir(path), err)
	}
	f.dirFD = dirFD
	if err := f.register(dirFD, unix.EVFILT_VNODE, unix.EV_ADD|unix.EV_CLEAR, unix.NOTE_WRITE); err != nil {
		onState(authLogUnreadable)
		return err
	}
	f.open(true)

	events := make([]unix.Kevent_t, 8)
	for {
		var timeout *unix.Timespec
		if f.previous != nil {
			grace := unix.NsecToTimespec(int64(rotatedFileGrace))
			timeout = &grace
		}
		n, err := unix.Kevent(kq, nil, events, timeout)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return fmt.Errorf("failed to wait for log changes: %w", err)
		}
		if ctx.Err() != nil {
			return nil
		}
		if n == 0 {
			f.dropPrevious()
			continue
		}
		f.update(events[:n])
	}
}

func (f *logFollower) register(ident int, filter int16, flags uint16, fflags uint32) error {
	event := unix.Kevent_t{Ident: uint64(ident), Filter: filter, Flags: flags, Fflags: fflags}
	if _, err := unix.Kevent(f.kq, []unix.Kevent_t{event}, nil, nil); err != nil {
		return fmt.Errorf("failed to register a kqueue event: %w", err)
	}
	return nil
}

func (f *logFollower) open(atEnd bool) {
	tailed, err := openTailed(f.path, atEnd)
	if err != nil {
		f.onState(logFileState(err))
		return
	}
	if err := f.register(tailed.fd, unix.EVFILT_VNODE, unix.EV_ADD|unix.EV_CLEAR, fileEvents); err != nil {
		tailed.close()
		f.onState(authLogUnreadable)
		return
	}
	f.current = tailed
	f.onState(authLogOK)
	if !atEnd {
		tailed.read(f.onLine)
	}
}

func (f *logFollower) update(events []unix.Kevent_t) {
	if f.previous != nil {
		f.previous.read(f.onLine)
		for _, event := range events {
			if event.Filter == unix.EVFILT_VNODE && int(event.Ident) == f.previous.fd && event.Fflags&unix.NOTE_DELETE != 0 {
				f.dropPrevious()
				break
			}
		}
	}
	if f.current != nil {
		before := f.current.offset
		f.current.read(f.onLine)
		if f.previous != nil && f.current.offset > before {
			f.previous.read(f.onLine)
			f.dropPrevious()
		}
	}
	f.checkPath()
}

func (f *logFollower) checkPath() {
	info, err := os.Stat(f.path)
	if err != nil {
		if f.current == nil {
			f.onState(logFileState(err))
		}
		return
	}
	if f.current != nil && os.SameFile(f.current.info, info) {
		return
	}
	if f.current != nil {
		f.current.read(f.onLine)
		f.dropPrevious()
		f.previous = f.current
		f.current = nil
	}
	f.open(false)
}

func (f *logFollower) dropPrevious() {
	if f.previous != nil {
		f.previous.close()
		f.previous = nil
	}
}

func (f *logFollower) close() {
	f.dropPrevious()
	if f.current != nil {
		f.current.close()
		f.current = nil
	}
	if f.dirFD >= 0 {
		unix.Close(f.dirFD)
	}
	unix.Close(f.kq)
}
