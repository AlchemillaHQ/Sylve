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
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/alchemillahq/sylve/internal/logger"
	notifier "github.com/alchemillahq/sylve/internal/notifications"
	"github.com/alchemillahq/sylve/pkg/pkgmanager"
)

//go:embed rcd/sylve
var rcScript []byte

var shippedRCScripts = map[string]bool{
	"ca61077ff2bf37b408bd8f27cb55bc0f57ab4ee28eaf26ba3f105d4557349fd5": true,
	"919ab0f9bec6d0628b6cf4ce6ff9576542a99a98b25a5fb97e1e2b03a2cfc473": true,
}

const (
	RCScriptCurrent  = "current"
	RCScriptMissing  = "missing"
	RCScriptPackage  = "package"
	RCScriptOutdated = "outdated"
	RCScriptModified = "modified"
	RCScriptUnknown  = "unknown"

	RCBackupDir    = "/var/backups"
	pkgDatabase    = "/var/db/pkg/local.sqlite"
	pkgOwnerWait   = 30 * time.Second
	diffContext    = 3
	diffLineLimit  = 2000
	DiffSame       = "same"
	DiffAdd        = "add"
	DiffRemove     = "remove"
	DiffGap        = "gap"
	rcBackupPrefix = "rc.d.sylve."
)

var (
	ErrRCScriptMissing = errors.New("rc_script_missing")
	ErrRCScriptPackage = errors.New("rc_script_package_managed")
	ErrRCScriptUnknown = errors.New("rc_script_ownership_unknown")
)

type DiffLine struct {
	Op    string `json:"op"`
	Text  string `json:"text,omitempty"`
	Count int    `json:"count,omitempty"`
}

type RCScript struct {
	Path  string     `json:"path"`
	State string     `json:"state"`
	Diff  []DiffLine `json:"diff"`
}

type RCScriptUpdate struct {
	Path       string `json:"path"`
	State      string `json:"state"`
	BackupPath string `json:"backupPath,omitempty"`
}

func packageOwner(ctx context.Context, path string) (string, error) {
	if _, err := os.Stat(pkgDatabase); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, pkgOwnerWait)
	defer cancel()
	output, err := exec.CommandContext(ctx, pkgmanager.DefaultBinary, "which", "-qo", path).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}

func (s *Service) inspectRCScript(ctx context.Context) (string, []byte) {
	data, err := s.readFile(s.rcPath)
	if errors.Is(err, fs.ErrNotExist) {
		return RCScriptMissing, nil
	}
	if err != nil {
		return RCScriptUnknown, nil
	}
	if bytes.Equal(data, rcScript) {
		return RCScriptCurrent, data
	}
	owner, err := s.pkgOwner(ctx, s.rcPath)
	switch {
	case err != nil:
		return RCScriptUnknown, data
	case owner != "":
		return RCScriptPackage, data
	}
	digest := sha256.Sum256(data)
	if shippedRCScripts[hex.EncodeToString(digest[:])] {
		return RCScriptOutdated, data
	}
	return RCScriptModified, data
}

func (s *Service) RCScript(ctx context.Context) RCScript {
	state, data := s.inspectRCScript(ctx)
	view := RCScript{Path: s.rcPath, State: state, Diff: []DiffLine{}}
	if data != nil && state != RCScriptCurrent {
		view.Diff = diffLines(string(data), string(rcScript))
	}
	return view
}

func (s *Service) RefreshRCScript(ctx context.Context) {
	if s.isJailed() {
		return
	}
	s.rcMu.Lock()
	defer s.rcMu.Unlock()
	state, data := s.inspectRCScript(ctx)
	if state != RCScriptOutdated {
		return
	}
	backup, err := s.replaceRCScript(data)
	if err != nil {
		logger.L.Warn().Err(err).Str("path", s.rcPath).Msg("host_power_rc_script_update_failed")
		return
	}
	logger.L.Info().Str("path", s.rcPath).Str("backup", backup).Msg("host_power_rc_script_updated")
	if s.notify == nil {
		return
	}
	s.notify(ctx, notifier.EventInput{
		Kind:        notificationKind,
		Title:       fmt.Sprintf("Updated the rc.d script on %s", s.hostLabel()),
		Body:        fmt.Sprintf("Shutting down from the host's shell (shutdown -r now, poweroff) stops guests first, and Sylve restarts on its own if it crashes. %s was an unchanged copy Sylve's installer wrote; it's saved at %s.", s.rcPath, backup),
		Severity:    "info",
		Source:      notificationSource,
		Fingerprint: "power-rc-script-updated-" + backup,
		Metadata:    map[string]string{"event": "rc_script_updated", "path": s.rcPath, "backup": backup},
	})
}

func (s *Service) InstallRCScript(ctx context.Context) (RCScriptUpdate, error) {
	if s.isJailed() {
		return RCScriptUpdate{}, ErrUnsupported
	}
	s.rcMu.Lock()
	defer s.rcMu.Unlock()
	state, data := s.inspectRCScript(ctx)
	result := RCScriptUpdate{Path: s.rcPath, State: state}
	switch state {
	case RCScriptCurrent:
		return result, nil
	case RCScriptMissing:
		return result, ErrRCScriptMissing
	case RCScriptPackage:
		return result, ErrRCScriptPackage
	case RCScriptUnknown:
		return result, ErrRCScriptUnknown
	}
	backup, err := s.replaceRCScript(data)
	if err != nil {
		return result, err
	}
	result.State, result.BackupPath = RCScriptCurrent, backup
	return result, nil
}

func (s *Service) replaceRCScript(previous []byte) (string, error) {
	backup, err := s.backupRCScript(previous)
	if err != nil {
		return "", fmt.Errorf("rc_script_backup_failed: %w", err)
	}
	if err := writeExecutable(s.rcPath, rcScript); err != nil {
		return backup, fmt.Errorf("rc_script_write_failed: %w", err)
	}
	s.forgetConsoleInfo()
	return backup, nil
}

func (s *Service) backupRCScript(data []byte) (string, error) {
	if err := os.MkdirAll(s.backupDir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(s.backupDir, rcBackupPrefix+s.now().Format("20060102-150405"))
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o444)
	if err != nil {
		return "", err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		os.Remove(path)
		return "", err
	}
	return path, file.Close()
}

func writeExecutable(path string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	name := temp.Name()
	_, err = temp.Write(data)
	if err == nil {
		err = temp.Chmod(0o555)
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	if err != nil {
		os.Remove(name)
	}
	return err
}

func diffLines(before, after string) []DiffLine {
	a := strings.Split(strings.TrimSuffix(before, "\n"), "\n")
	b := strings.Split(strings.TrimSuffix(after, "\n"), "\n")
	if len(a) > diffLineLimit || len(b) > diffLineLimit {
		lines := make([]DiffLine, 0, len(a)+len(b))
		for _, line := range a {
			lines = append(lines, DiffLine{Op: DiffRemove, Text: line})
		}
		for _, line := range b {
			lines = append(lines, DiffLine{Op: DiffAdd, Text: line})
		}
		return lines
	}
	common := make([][]int, len(a)+1)
	for i := range common {
		common[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				common[i][j] = common[i+1][j+1] + 1
			} else {
				common[i][j] = max(common[i+1][j], common[i][j+1])
			}
		}
	}
	lines := make([]DiffLine, 0, len(a)+len(b))
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			lines = append(lines, DiffLine{Op: DiffSame, Text: a[i]})
			i, j = i+1, j+1
		case j == len(b) || (i < len(a) && common[i+1][j] >= common[i][j+1]):
			lines = append(lines, DiffLine{Op: DiffRemove, Text: a[i]})
			i++
		default:
			lines = append(lines, DiffLine{Op: DiffAdd, Text: b[j]})
			j++
		}
	}
	return collapseDiff(lines)
}

func collapseDiff(lines []DiffLine) []DiffLine {
	keep := make([]bool, len(lines))
	for i, line := range lines {
		if line.Op == DiffSame {
			continue
		}
		for k := max(0, i-diffContext); k <= min(len(lines)-1, i+diffContext); k++ {
			keep[k] = true
		}
	}
	collapsed := make([]DiffLine, 0, len(lines))
	for i := 0; i < len(lines); {
		if keep[i] {
			collapsed = append(collapsed, lines[i])
			i++
			continue
		}
		start := i
		for i < len(lines) && !keep[i] {
			i++
		}
		collapsed = append(collapsed, DiffLine{Op: DiffGap, Count: i - start})
	}
	return collapsed
}
