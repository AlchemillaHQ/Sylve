// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package system

import (
	"cmp"
	"context"
	"errors"
	"io"
	"math"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	systemServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/system"
	"github.com/alchemillahq/sylve/pkg/utils"
	"golang.org/x/sys/unix"
)

const fileExplorerReadBatch = 1024

func (s *Service) FileProperties(path string) (systemServiceInterfaces.FileProperties, error) {
	cleanPath, err := normalizeFileExplorerPath(path, false)
	if err != nil {
		return systemServiceInterfaces.FileProperties{}, err
	}
	info, err := os.Stat(cleanPath)
	if err != nil {
		if info, err = os.Lstat(cleanPath); err != nil {
			return systemServiceInterfaces.FileProperties{}, wrapFileExplorerIOError(cleanPath, err)
		}
	}
	nodes := s.fileExplorerNodes(filepath.Dir(cleanPath), []string{filepath.Base(cleanPath)})
	if len(nodes) == 0 {
		return systemServiceInterfaces.FileProperties{}, wrapFileExplorerError(ErrFileExplorerNotFound, cleanPath, nil)
	}

	properties := systemServiceInterfaces.FileProperties{FileNode: nodes[0], Accessed: info.ModTime()}
	if stat, ok := info.Sys().(*syscall.Stat_t); ok {
		properties.UID = stat.Uid
		properties.GID = stat.Gid
		properties.Accessed = time.Unix(stat.Atimespec.Unix())
		if stat.Birthtimespec.Sec > 0 {
			created := time.Unix(stat.Birthtimespec.Unix())
			properties.Created = &created
		}
		if info.Mode().IsRegular() {
			properties.Allocated = stat.Blocks * 512
		}
	}
	if protection, err := s.fileExplorerProtection(); err == nil {
		resolved := resolveFileExplorerEntryPath(cleanPath)
		properties.PermissionsProtected = protection.permissionsReason(resolved, false)
		if properties.Type == "folder" && properties.Link == "" {
			properties.RecursiveProtected = protection.permissionsReason(resolved, true)
		}
	}
	return properties, nil
}

type fileExplorerWalk struct {
	ctx    context.Context
	device uint64
	visit  func(parentFd int, name string, stat *unix.Stat_t)
	mounts int64
	failed int64
}

func (w *fileExplorerWalk) entry(parentFd int, name, display string) error {
	if err := w.ctx.Err(); err != nil {
		return wrapFileExplorerError(ErrFileExplorerCancelled, display, err)
	}
	var stat unix.Stat_t
	if err := unix.Fstatat(parentFd, name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if !errors.Is(err, unix.ENOENT) {
			w.failed++
		}
		return nil
	}
	if stat.Dev != w.device {
		w.mounts++
		return nil
	}
	w.visit(parentFd, name, &stat)
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR {
		return nil
	}
	return w.children(parentFd, name, display, &stat, false)
}

func (w *fileExplorerWalk) children(parentFd int, name, display string, stat *unix.Stat_t, mountRoot bool) error {
	fd, err := unix.Openat(parentFd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		w.failed++
		return nil
	}
	directory := os.NewFile(uintptr(fd), display)
	defer directory.Close()
	var opened unix.Stat_t
	if err := unix.Fstat(fd, &opened); err != nil || opened.Dev != stat.Dev || opened.Ino != stat.Ino {
		w.failed++
		return nil
	}
	for {
		names, err := directory.Readdirnames(fileExplorerReadBatch)
		for _, child := range names {
			if mountRoot && child == ".zfs" {
				continue
			}
			if err := w.entry(fd, child, filepath.Join(display, child)); err != nil {
				return err
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				w.failed++
			}
			return nil
		}
	}
}

type fileExplorerTarget struct {
	parentFd  int
	name      string
	stat      unix.Stat_t
	mountRoot bool
}

func openFileExplorerTarget(path string) (*fileExplorerTarget, error) {
	parent := filepath.Dir(path)
	parentFd, err := unix.Open(parent, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, wrapFileExplorerIOError(parent, err)
	}
	target := &fileExplorerTarget{parentFd: parentFd, name: filepath.Base(path)}
	var parentStat unix.Stat_t
	if err := unix.Fstat(parentFd, &parentStat); err != nil {
		target.close()
		return nil, wrapFileExplorerIOError(parent, err)
	}
	if err := unix.Fstatat(parentFd, target.name, &target.stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		target.close()
		return nil, wrapFileExplorerIOError(path, err)
	}
	target.mountRoot = path == string(filepath.Separator) || parentStat.Dev != target.stat.Dev
	return target, nil
}

func (t *fileExplorerTarget) close() {
	_ = unix.Close(t.parentFd)
}

func (t *fileExplorerTarget) kind() uint16 {
	return t.stat.Mode & unix.S_IFMT
}

func (s *Service) FileUsage(ctx context.Context, path string) (systemServiceInterfaces.FileUsage, error) {
	cleanPath, err := normalizeFileExplorerPath(path, false)
	if err != nil {
		return systemServiceInterfaces.FileUsage{}, err
	}
	resolved, err := filepath.EvalSymlinks(cleanPath)
	if err != nil {
		return systemServiceInterfaces.FileUsage{}, wrapFileExplorerIOError(cleanPath, err)
	}
	target, err := openFileExplorerTarget(resolved)
	if err != nil {
		return systemServiceInterfaces.FileUsage{}, err
	}
	defer target.close()

	var usage systemServiceInterfaces.FileUsage
	seen := map[fileExplorerInode]struct{}{}
	count := func(stat *unix.Stat_t) {
		kind := stat.Mode & unix.S_IFMT
		if kind == unix.S_IFDIR {
			usage.Folders++
		} else {
			usage.Files++
			if stat.Nlink > 1 {
				inode := fileExplorerInode{device: stat.Dev, inode: stat.Ino}
				if _, counted := seen[inode]; counted {
					return
				}
				seen[inode] = struct{}{}
			}
		}
		if kind == unix.S_IFREG {
			usage.Bytes += stat.Size
		}
		usage.Allocated += stat.Blocks * 512
	}

	if target.kind() != unix.S_IFDIR {
		count(&target.stat)
		return usage, nil
	}
	usage.Allocated += target.stat.Blocks * 512
	walk := &fileExplorerWalk{
		ctx:    ctx,
		device: target.stat.Dev,
		visit:  func(_ int, _ string, stat *unix.Stat_t) { count(stat) },
	}
	if err := walk.children(target.parentFd, target.name, resolved, &target.stat, target.mountRoot); err != nil {
		return systemServiceInterfaces.FileUsage{}, err
	}
	usage.Mounts = walk.mounts
	usage.Unreadable = walk.failed
	return usage, nil
}

func parseFileExplorerAccounts(output string) []systemServiceInterfaces.FileAccount {
	accounts := []systemServiceInterfaces.FileAccount{}
	seen := map[string]struct{}{}
	for line := range strings.Lines(output) {
		fields := strings.SplitN(strings.TrimRight(line, "\r\n"), ":", 4)
		if len(fields) < 3 || fields[0] == "" {
			continue
		}
		id, err := strconv.ParseUint(fields[2], 10, 32)
		if err != nil || id == math.MaxUint32 {
			continue
		}
		if _, duplicate := seen[fields[0]]; duplicate {
			continue
		}
		seen[fields[0]] = struct{}{}
		accounts = append(accounts, systemServiceInterfaces.FileAccount{Name: fields[0], ID: uint32(id)})
	}
	slices.SortFunc(accounts, func(a, b systemServiceInterfaces.FileAccount) int {
		return cmp.Or(cmp.Compare(a.ID, b.ID), strings.Compare(a.Name, b.Name))
	})
	return accounts
}

func (s *Service) FileAccounts(ctx context.Context) (systemServiceInterfaces.FileAccounts, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var accounts systemServiceInterfaces.FileAccounts
	for _, database := range []string{"passwd", "group"} {
		output, _, err := utils.RunCommandWithContextStreams(ctx, "/usr/bin/getent", database)
		if err != nil {
			return systemServiceInterfaces.FileAccounts{}, wrapFileExplorerError(ErrFileExplorerOperationFailed, "getent_"+database, err)
		}
		if database == "passwd" {
			accounts.Users = parseFileExplorerAccounts(output)
		} else {
			accounts.Groups = parseFileExplorerAccounts(output)
		}
	}
	return accounts, nil
}

func parseFileExplorerID(value string) (int, bool) {
	id, err := strconv.ParseUint(value, 10, 32)
	if err != nil || id == math.MaxUint32 {
		return 0, false
	}
	return int(id), true
}

func lookupFileExplorerUser(name string) (int, error) {
	if account, err := user.Lookup(name); err == nil {
		if id, ok := parseFileExplorerID(account.Uid); ok {
			return id, nil
		}
	}
	if id, ok := parseFileExplorerID(name); ok {
		return id, nil
	}
	return 0, wrapFileExplorerError(ErrFileExplorerUnknownUser, name, nil)
}

func lookupFileExplorerGroup(name string) (int, error) {
	if group, err := user.LookupGroup(name); err == nil {
		if id, ok := parseFileExplorerID(group.Gid); ok {
			return id, nil
		}
	}
	if id, ok := parseFileExplorerID(name); ok {
		return id, nil
	}
	return 0, wrapFileExplorerError(ErrFileExplorerUnknownGroup, name, nil)
}

func parseFileExplorerMode(value string) (uint32, error) {
	mode, err := strconv.ParseUint(value, 8, 32)
	if err != nil || mode > 0o7777 {
		return 0, wrapFileExplorerError(ErrFileExplorerInvalidMode, value, nil)
	}
	return uint32(mode), nil
}

type fileExplorerPermissions struct {
	uid     int
	gid     int
	mode    uint32
	setMode bool
	add     uint32
	remove  uint32
}

func (p fileExplorerPermissions) childMode(stat *unix.Stat_t) uint32 {
	current := uint32(stat.Mode) & 0o7777
	add := p.add
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR && current&0o111 == 0 {
		add &^= 0o111
	}
	return current&^p.remove | add
}

func (p fileExplorerPermissions) apply(parentFd int, name string, stat *unix.Stat_t, mode uint32) error {
	if (p.uid >= 0 && uint32(p.uid) != stat.Uid) || (p.gid >= 0 && uint32(p.gid) != stat.Gid) {
		if err := unix.Fchownat(parentFd, name, p.uid, p.gid, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return err
		}
	}
	if p.setMode && stat.Mode&unix.S_IFMT != unix.S_IFLNK && mode != uint32(stat.Mode)&0o7777 {
		if err := unix.Fchmodat(parentFd, name, mode, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) SetFilePermissions(
	ctx context.Context,
	path string,
	change systemServiceInterfaces.FilePermissionsChange,
) (systemServiceInterfaces.FilePermissionsResult, error) {
	var result systemServiceInterfaces.FilePermissionsResult
	cleanPath, err := normalizeFileExplorerPath(path, false)
	if err != nil {
		return result, err
	}
	if cleanPath == string(filepath.Separator) {
		return result, wrapFileExplorerError(ErrFileExplorerRootMutation, cleanPath, nil)
	}
	if change.Owner == "" && change.Group == "" && change.Mode == "" {
		return result, wrapFileExplorerError(ErrFileExplorerInvalidOperation, "nothing_to_change", nil)
	}

	permissions := fileExplorerPermissions{uid: -1, gid: -1}
	if change.Owner != "" {
		if permissions.uid, err = lookupFileExplorerUser(change.Owner); err != nil {
			return result, err
		}
	}
	if change.Group != "" {
		if permissions.gid, err = lookupFileExplorerGroup(change.Group); err != nil {
			return result, err
		}
	}
	if change.Mode != "" {
		if permissions.mode, err = parseFileExplorerMode(change.Mode); err != nil {
			return result, err
		}
		permissions.setMode = true
	}

	target, err := openFileExplorerTarget(cleanPath)
	if err != nil {
		return result, err
	}
	defer target.close()
	if target.kind() == unix.S_IFLNK {
		return result, wrapFileExplorerError(ErrFileExplorerUnsupportedType, cleanPath, nil)
	}
	recursive := change.Recursive && target.kind() == unix.S_IFDIR

	protection, err := s.fileExplorerProtection()
	if err != nil {
		return result, err
	}
	if reason := protection.permissionsReason(resolveFileExplorerEntryPath(cleanPath), recursive); reason != "" {
		return result, &FileExplorerProtectedError{Path: cleanPath, Reason: reason}
	}
	if err := s.EnsureFileExplorerMutationAllowed(cleanPath); err != nil {
		return result, err
	}

	current := uint32(target.stat.Mode) & 0o7777
	if permissions.setMode {
		permissions.add = permissions.mode &^ current & 0o777
		permissions.remove = current &^ permissions.mode & 0o777
	}
	if err := permissions.apply(target.parentFd, target.name, &target.stat, permissions.mode); err != nil {
		return result, wrapFileExplorerIOError(cleanPath, err)
	}
	result.Updated = 1
	if !recursive {
		return result, nil
	}

	walk := &fileExplorerWalk{ctx: ctx, device: target.stat.Dev}
	walk.visit = func(parentFd int, name string, stat *unix.Stat_t) {
		if err := permissions.apply(parentFd, name, stat, permissions.childMode(stat)); err != nil {
			walk.failed++
			return
		}
		result.Updated++
	}
	if err := walk.children(target.parentFd, target.name, cleanPath, &target.stat, target.mountRoot); err != nil {
		return result, err
	}
	result.Failed = walk.failed
	result.Mounts = walk.mounts
	return result, nil
}
