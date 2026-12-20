// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.

package system

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	systemServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/system"
)

func fileMode(t *testing.T, path string) uint32 {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return uint32(info.Sys().(*syscall.Stat_t).Mode) & 0o7777
}

func TestFilePropertiesReportsOwnershipTimesAndSize(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o640); err != nil {
		t.Fatal(err)
	}

	properties, err := (&Service{}).FileProperties(path)
	if err != nil {
		t.Fatal(err)
	}
	if properties.ID != path || properties.Type != "file" || properties.Size != 5 || properties.Mode != "0640" {
		t.Fatalf("properties = %+v; want the file's listing entry", properties)
	}
	if properties.UID != uint32(os.Getuid()) || properties.GID != uint32(os.Getgid()) {
		t.Fatalf("uid:gid = %d:%d; want %d:%d", properties.UID, properties.GID, os.Getuid(), os.Getgid())
	}
	if properties.Accessed.IsZero() || properties.Date.IsZero() {
		t.Fatalf("times = %+v; want access and modification times", properties)
	}

	if _, err := (&Service{}).FileProperties(filepath.Join(root, "missing")); !errors.Is(err, ErrFileExplorerNotFound) {
		t.Fatalf("missing error = %v; want %v", err, ErrFileExplorerNotFound)
	}
}

func TestFilePropertiesReportsBrokenLinks(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(root, "broken")
	if err := os.Symlink("missing", link); err != nil {
		t.Fatal(err)
	}
	properties, err := (&Service{}).FileProperties(link)
	if err != nil {
		t.Fatal(err)
	}
	if !properties.Broken || properties.Link != "missing" {
		t.Fatalf("properties = %+v; want a broken link", properties)
	}
}

func TestFileUsageCountsContentsAndHardLinksOnce(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"a", "a/b"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for path, size := range map[string]int{"one": 10, "a/two": 20, "a/b/three": 30} {
		if err := os.WriteFile(filepath.Join(root, path), make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link(filepath.Join(root, "one"), filepath.Join(root, "a", "one-again")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "a"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}

	usage, err := (&Service{}).FileUsage(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	if usage.Folders != 2 || usage.Files != 5 || usage.Bytes != 60 || usage.Mounts != 0 || usage.Unreadable != 0 {
		t.Fatalf("usage = %+v; want 2 folders, 5 files and 60 bytes", usage)
	}

	linked, err := (&Service{}).FileUsage(t.Context(), filepath.Join(root, "link"))
	if err != nil {
		t.Fatal(err)
	}
	if linked.Folders != 1 || linked.Files != 3 || linked.Bytes != 60 {
		t.Fatalf("usage through a link = %+v; want what the link points to", linked)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (&Service{}).FileUsage(ctx, root); !errors.Is(err, ErrFileExplorerCancelled) {
		t.Fatalf("cancelled error = %v; want %v", err, ErrFileExplorerCancelled)
	}
}

func TestSetFilePermissionsChangesTheMode(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "script.sh")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := (&Service{}).SetFilePermissions(t.Context(), path, systemServiceInterfaces.FilePermissionsChange{Mode: "4750"})
	if err != nil {
		t.Fatal(err)
	}
	if got := fileMode(t, path); got != 0o4750 || result.Updated != 1 {
		t.Fatalf("mode = %04o, result = %+v; want 4750 and one update", got, result)
	}
}

func TestSetFilePermissionsRecursiveChangesOnlyTheChangedBits(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "share")
	modes := map[string]os.FileMode{
		"":            0o700,
		"sub":         0o710,
		"sub/private": 0o600,
		"plain":       0o640,
		"tool":        0o700,
	}
	for _, name := range []string{"", "sub"} {
		if err := os.Mkdir(filepath.Join(folder, name), modes[name]); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"sub/private", "plain", "tool"} {
		if err := os.WriteFile(filepath.Join(folder, name), nil, modes[name]); err != nil {
			t.Fatal(err)
		}
	}
	for name, mode := range modes {
		if err := os.Chmod(filepath.Join(folder, name), mode); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(folder, "outside")
	outside := filepath.Join(root, "outside.txt")
	if err := os.WriteFile(outside, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}

	result, err := (&Service{}).SetFilePermissions(t.Context(), folder, systemServiceInterfaces.FilePermissionsChange{
		Mode:      "0755",
		Recursive: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]uint32{
		"":            0o755,
		"sub":         0o755,
		"sub/private": 0o644,
		"plain":       0o644,
		"tool":        0o755,
	} {
		if got := fileMode(t, filepath.Join(folder, name)); got != want {
			t.Errorf("%q mode = %04o; want %04o", name, got, want)
		}
	}
	if got := fileMode(t, outside); got != 0o600 {
		t.Errorf("link target mode = %04o; want it untouched", got)
	}
	if result.Updated != 6 || result.Failed != 0 || result.Mounts != 0 {
		t.Errorf("result = %+v; want 6 updates", result)
	}

	if _, err := (&Service{}).SetFilePermissions(t.Context(), folder, systemServiceInterfaces.FilePermissionsChange{
		Mode:      "0750",
		Recursive: true,
	}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]uint32{"": 0o750, "sub": 0o750, "plain": 0o640, "tool": 0o750} {
		if got := fileMode(t, filepath.Join(folder, name)); got != want {
			t.Errorf("after removing bits, %q mode = %04o; want %04o", name, got, want)
		}
	}
}

func TestSetFilePermissionsChangesOwnership(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("changing ownership needs root")
	}
	root := t.TempDir()
	folder := filepath.Join(root, "share")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(folder, "inner")
	if err := os.WriteFile(inner, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(folder, "link")
	if err := os.Symlink(inner, link); err != nil {
		t.Fatal(err)
	}

	if _, err := (&Service{}).SetFilePermissions(t.Context(), folder, systemServiceInterfaces.FilePermissionsChange{
		Owner:     "4242",
		Group:     "operator",
		Recursive: true,
	}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{folder, inner, link} {
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		stat := info.Sys().(*syscall.Stat_t)
		if stat.Uid != 4242 || stat.Gid != 5 {
			t.Errorf("%s owner = %d:%d; want 4242:5", path, stat.Uid, stat.Gid)
		}
	}
}

func TestSetFilePermissionsValidatesTheChange(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "file")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name   string
		path   string
		change systemServiceInterfaces.FilePermissionsChange
		want   error
	}{
		{"root", "/", systemServiceInterfaces.FilePermissionsChange{Mode: "0755"}, ErrFileExplorerRootMutation},
		{"nothing", path, systemServiceInterfaces.FilePermissionsChange{}, ErrFileExplorerInvalidOperation},
		{"not octal", path, systemServiceInterfaces.FilePermissionsChange{Mode: "0789"}, ErrFileExplorerInvalidMode},
		{"too large", path, systemServiceInterfaces.FilePermissionsChange{Mode: "17777"}, ErrFileExplorerInvalidMode},
		{"unknown user", path, systemServiceInterfaces.FilePermissionsChange{Owner: "no-such-sylve-user"}, ErrFileExplorerUnknownUser},
		{"unknown group", path, systemServiceInterfaces.FilePermissionsChange{Group: "no-such-sylve-group"}, ErrFileExplorerUnknownGroup},
		{"symlink", link, systemServiceInterfaces.FilePermissionsChange{Mode: "0644"}, ErrFileExplorerUnsupportedType},
		{"missing", filepath.Join(root, "missing"), systemServiceInterfaces.FilePermissionsChange{Mode: "0644"}, ErrFileExplorerNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := (&Service{}).SetFilePermissions(t.Context(), test.path, test.change)
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v; want %v", err, test.want)
			}
		})
	}
	if got := fileMode(t, path); got != 0o600 {
		t.Fatalf("mode = %04o after refused changes; want 0600", got)
	}
}

func TestSetFilePermissionsRefusesProtectedPaths(t *testing.T) {
	service, root := protectedTestService(t)
	change := systemServiceInterfaces.FilePermissionsChange{Mode: "0750"}

	for path, want := range map[string][2]string{
		root:                                    {"", FileExplorerProtectedContainsSylve},
		filepath.Join(root, "data"):             {FileExplorerProtectedSylveData, FileExplorerProtectedSylveData},
		filepath.Join(root, "mounted", "inner"): {"", ""},
	} {
		properties, err := service.FileProperties(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := [2]string{properties.PermissionsProtected, properties.RecursiveProtected}; got != want {
			t.Errorf("%s protection = %q; want %q", path, got, want)
		}
	}

	_, err := service.SetFilePermissions(t.Context(), filepath.Join(root, "data"), change)
	requireProtected(t, err, FileExplorerProtectedSylveData)
	_, err = service.SetFilePermissions(t.Context(), root, systemServiceInterfaces.FilePermissionsChange{Mode: "0750", Recursive: true})
	requireProtected(t, err, FileExplorerProtectedContainsSylve)

	for _, path := range []string{root, filepath.Join(root, "mounted"), filepath.Join(root, "mounted", "inner")} {
		if _, err := service.SetFilePermissions(t.Context(), path, change); err != nil {
			t.Fatalf("changing %s failed: %v", path, err)
		}
		if got := fileMode(t, path); got != 0o750 {
			t.Fatalf("%s mode = %04o; want 0750", path, got)
		}
	}
}

func TestFileExplorerPermissionsReasons(t *testing.T) {
	protection := newFileExplorerProtection([]fileExplorerMount{
		{Path: "/", Source: "zroot/ROOT/default", Type: "zfs"},
		{Path: "/tmp", Source: "zroot/tmp", Type: "zfs"},
		{Path: "/var/log", Source: "zroot/var/log", Type: "zfs"},
		{Path: "/usr/src", Source: "zroot/usr/src", Type: "zfs"},
		{Path: "/zroot", Source: "zroot", Type: "zfs"},
		{Path: "/zroot/sylve", Source: "zroot/sylve", Type: "zfs"},
		{Path: "/zroot/sylve/jails/121", Source: "zroot/sylve/jails/121", Type: "zfs"},
		{Path: "/zroot/data/media", Source: "zroot/data/media", Type: "zfs"},
	}, "/var/db/sylve")

	for _, test := range []struct {
		path      string
		recursive bool
		want      string
	}{
		{"/", false, FileExplorerProtectedRoot},
		{"/etc", false, FileExplorerProtectedSystemFolder},
		{"/tmp", false, FileExplorerProtectedSystemFolder},
		{"/zroot", false, FileExplorerProtectedSystemFolder},
		{"/usr/bin", false, FileExplorerProtectedBaseSystem},
		{"/usr/src", false, FileExplorerProtectedBaseSystem},
		{"/zroot/sylve", false, FileExplorerProtectedSylveData},
		{"/zroot/sylve/jails/121", false, FileExplorerProtectedJailRoot},
		{"/zroot/sylve/jails/121/.sylve", false, FileExplorerProtectedSylveData},
		{"/var/db/sylve", false, FileExplorerProtectedSylveData},
		{"/var/db", false, ""},
		{"/var/db", true, FileExplorerProtectedContainsSylve},
		{"/var/log", true, ""},
		{"/zroot/data", true, ""},
		{"/zroot/data/media", true, ""},
		{"/zroot/sylve/jails/121/usr/local", true, ""},
		{"/etc/rc.conf", false, ""},
	} {
		if got := protection.permissionsReason(test.path, test.recursive); got != test.want {
			t.Errorf("permissionsReason(%q, %t) = %q; want %q", test.path, test.recursive, got, test.want)
		}
	}
}

func TestParseFileExplorerAccounts(t *testing.T) {
	got := parseFileExplorerAccounts("root:$6$secret:0:0:Charlie &:/root:/bin/sh\n" +
		"alice:*:1001:1001:Alice:/home/alice:/bin/sh\n" +
		"broken\n" +
		"nobody:*:65534:65534::/nonexistent:/usr/sbin/nologin\n" +
		"alice:*:1002:1002::/:/bin/sh\n" +
		"invalid:*:4294967295:0::/:/bin/sh\n" +
		"wheel:*:0\n")
	want := []systemServiceInterfaces.FileAccount{
		{Name: "root", ID: 0},
		{Name: "wheel", ID: 0},
		{Name: "alice", ID: 1001},
		{Name: "nobody", ID: 65534},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("accounts = %+v; want %+v", got, want)
	}
}

func TestLookupFileExplorerAccounts(t *testing.T) {
	if id, err := lookupFileExplorerUser("root"); err != nil || id != 0 {
		t.Fatalf("root = %d, %v; want 0", id, err)
	}
	if id, err := lookupFileExplorerGroup("wheel"); err != nil || id != 0 {
		t.Fatalf("wheel = %d, %v; want 0", id, err)
	}
	if id, err := lookupFileExplorerUser("4242"); err != nil || id != 4242 {
		t.Fatalf("numeric user = %d, %v; want 4242", id, err)
	}
	if _, err := lookupFileExplorerGroup("4294967295"); !errors.Is(err, ErrFileExplorerUnknownGroup) {
		t.Fatalf("the no-change id error = %v; want %v", err, ErrFileExplorerUnknownGroup)
	}
}
