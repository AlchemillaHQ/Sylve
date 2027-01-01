// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package jail

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	"github.com/alchemillahq/sylve/internal/testutil"
)

func TestRebaseTemplateFstabOnlyChangesContainedDestinations(t *testing.T) {
	const sourceRoot = "/mnt/chunky/sylve/jails/100"
	const targetRoot = "/fast/ssd100/sylve/jails/245"

	input := "" +
		"# devfs " + sourceRoot + "/comment devfs rw 0 0\r\n" +
		"devfs\t" + sourceRoot + "/dev\tdevfs\trw\t0\t0\r\n" +
		"/mnt/ssd100/shared  " + sourceRoot + "/mnt/My\\040Files nullfs rw,uid=100 0 0\n" +
		"/mnt/source " + sourceRoot + " nullfs rw 0 0\n" +
		"/mnt/source " + sourceRoot + "0/mnt/data nullfs rw 0 0\n" +
		"/mnt/source " + sourceRoot + "/../outside nullfs rw 0 0\n" +
		"/mnt/source " + sourceRoot + "\\057..\\057outside nullfs rw 0 0\n" +
		"/mnt/source /somewhere/with/100/mnt/data nullfs rw 0 0\n" +
		"malformed\n"

	expected := "" +
		"# devfs " + sourceRoot + "/comment devfs rw 0 0\r\n" +
		"devfs\t" + targetRoot + "/dev\tdevfs\trw\t0\t0\r\n" +
		"/mnt/ssd100/shared  " + targetRoot + "/mnt/My\\040Files nullfs rw,uid=100 0 0\n" +
		"/mnt/source " + targetRoot + " nullfs rw 0 0\n" +
		"/mnt/source " + sourceRoot + "0/mnt/data nullfs rw 0 0\n" +
		"/mnt/source " + sourceRoot + "/../outside nullfs rw 0 0\n" +
		"/mnt/source " + sourceRoot + "\\057..\\057outside nullfs rw 0 0\n" +
		"/mnt/source /somewhere/with/100/mnt/data nullfs rw 0 0\n" +
		"malformed\n"

	got, err := RebaseFstab(input, sourceRoot, targetRoot)
	if err != nil {
		t.Fatalf("RebaseFstab failed: %v", err)
	}
	if got != expected {
		t.Fatalf("rebased fstab mismatch\ngot:\n%s\nwant:\n%s", got, expected)
	}
}

func TestFstabMountPointsStayInsideTheJail(t *testing.T) {
	root := "/zroot/sylve/jails/121"
	for _, tt := range []struct {
		name, fstab, mountPoint, suggested string
	}{
		{"nothing", "", "", ""},
		{"comments and blank lines", "# proc /proc procfs rw 0 0\n\n", "", ""},
		{"inside the root", "proc /zroot/sylve/jails/121/proc procfs rw 0 0\n/data /zroot/sylve/jails/121/mnt/data nullfs ro 0 0", "", ""},
		{"the root itself", "tank/root /zroot/sylve/jails/121 nullfs rw 0 0", "", ""},
		{"a path inside the jail", "proc /proc procfs rw 0 0", "/proc", root + "/proc"},
		{"a neighbouring jail", "proc /zroot/sylve/jails/1210/proc procfs rw 0 0", "/zroot/sylve/jails/1210/proc", root + "/zroot/sylve/jails/1210/proc"},
		{"climbing out", "tmpfs /zroot/sylve/jails/121/../122/tmp tmpfs rw 0 0", "/zroot/sylve/jails/122/tmp", root + "/zroot/sylve/jails/122/tmp"},
		{"an escaped space", `/data /zroot/sylve/jails/121/my\040data nullfs ro 0 0`, "", ""},
	} {
		err := checkFstabInsideRoot(tt.fstab, root)
		var outside *FstabOutsideJailError
		if tt.mountPoint == "" {
			if err != nil {
				t.Errorf("%s: %v", tt.name, err)
			}
			continue
		}
		if !errors.As(err, &outside) || outside.MountPoint != tt.mountPoint || outside.Suggested != tt.suggested || outside.Root != root {
			t.Errorf("%s: %v, want %s should be %s", tt.name, err, tt.mountPoint, tt.suggested)
		}
	}
}

func TestRebaseTemplateFstabPreservesEmptyDocument(t *testing.T) {
	const input = " \t\r\n"
	got, err := RebaseFstab(input, "", "")
	if err != nil {
		t.Fatalf("empty fstab should not require roots: %v", err)
	}
	if got != input {
		t.Fatalf("empty fstab = %q, want %q", got, input)
	}
}

func TestDisableUnresolvedTemplateFstabPreservesEntriesAsComments(t *testing.T) {
	input := "# existing comment\r\n" +
		"devfs\t/jails/100/dev\tdevfs\trw\t0\t0\r\n" +
		"\n" +
		"  /mnt/source /jails/100/mnt/source nullfs rw 0 0\n"

	expected := "# Sylve: these fstab entries were disabled because the legacy template does not\n" +
		"# record its source jail root. Review destination paths before uncommenting them.\n" +
		"# existing comment\r\n" +
		"# devfs\t/jails/100/dev\tdevfs\trw\t0\t0\r\n" +
		"\n" +
		"#   /mnt/source /jails/100/mnt/source nullfs rw 0 0\n"

	if got := disableUnresolvedTemplateFstab(input); got != expected {
		t.Fatalf("disabled fstab mismatch\ngot:\n%s\nwant:\n%s", got, expected)
	}
}

func TestRebaseTemplateFstabRejectsUnsafeRoots(t *testing.T) {
	tests := []struct {
		name       string
		sourceRoot string
		targetRoot string
	}{
		{name: "missing source", sourceRoot: "", targetRoot: "/jails/200"},
		{name: "relative source", sourceRoot: "jails/100", targetRoot: "/jails/200"},
		{name: "filesystem root source", sourceRoot: "/", targetRoot: "/jails/200"},
		{name: "relative target", sourceRoot: "/jails/100", targetRoot: "jails/200"},
		{name: "filesystem root target", sourceRoot: "/jails/100", targetRoot: "/"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := RebaseFstab(
				"devfs /jails/100/dev devfs rw 0 0\n",
				tt.sourceRoot,
				tt.targetRoot,
			)
			if err == nil {
				t.Fatal("expected invalid root to be rejected")
			}
		})
	}
}

func TestResolveTemplateFstabSourceRootUsesCapturedRoot(t *testing.T) {
	template := &jailModels.JailTemplate{
		Fstab:           "devfs /jails/100/dev devfs rw 0 0\n",
		FstabSourceRoot: " /jails/100/ ",
	}

	if err := (&Service{}).resolveTemplateFstabSourceRoot(context.Background(), template); err != nil {
		t.Fatalf("resolve captured source root: %v", err)
	}
	if template.FstabSourceRoot != "/jails/100" {
		t.Fatalf("source root = %q, want /jails/100", template.FstabSourceRoot)
	}
}

func TestResolveTemplateFstabSourceRootRecoversLegacyTemplate(t *testing.T) {
	dbConn := testutil.NewSQLiteTestDB(t, &jailModels.Jail{}, &jailModels.Storage{})
	sourceJail := jailModels.Jail{CTID: 100, Name: "source", Type: jailModels.JailTypeFreeBSD}
	if err := dbConn.Create(&sourceJail).Error; err != nil {
		t.Fatalf("create source jail: %v", err)
	}
	if err := dbConn.Create(&jailModels.Storage{
		JailID: sourceJail.ID,
		Pool:   "ssd100",
		GUID:   "source-guid",
		Name:   "Base Filesystem",
		IsBase: true,
	}).Error; err != nil {
		t.Fatalf("create source storage: %v", err)
	}

	runner := &fakeGZFSRunner{
		datasets: map[string]fakeDatasetInfo{
			"ssd100/sylve/jails/100": {
				GUID:       "source-guid",
				Mountpoint: "/mnt/chunky/sylve/jails/100",
			},
		},
	}
	service := newTemplateTestService(t, dbConn, runner, "ssd100")
	template := &jailModels.JailTemplate{
		SourceJailCTID: 100,
		Fstab:          "devfs /mnt/chunky/sylve/jails/100/dev devfs rw 0 0\n",
	}

	if err := service.resolveTemplateFstabSourceRoot(context.Background(), template); err != nil {
		t.Fatalf("recover legacy source root: %v", err)
	}
	if template.FstabSourceRoot != "/mnt/chunky/sylve/jails/100" {
		t.Fatalf("source root = %q, want /mnt/chunky/sylve/jails/100", template.FstabSourceRoot)
	}
}

func TestResolveTemplateFstabSourceRootAllowsUnrecoverableLegacyTemplate(t *testing.T) {
	dbConn := testutil.NewSQLiteTestDB(t, &jailModels.Jail{}, &jailModels.Storage{})
	service := &Service{DB: dbConn}
	template := &jailModels.JailTemplate{
		SourceJailCTID: 100,
		Fstab:          "devfs /jails/100/dev devfs rw 0 0\n",
	}

	if err := service.resolveTemplateFstabSourceRoot(context.Background(), template); err != nil {
		t.Fatalf("unrecoverable legacy source should use disabled-fstab fallback: %v", err)
	}
	if template.FstabSourceRoot != "" {
		t.Fatalf("source root = %q, want empty fallback marker", template.FstabSourceRoot)
	}
}

func TestResolveTemplateFstabSourceRootAllowsEmptyFstab(t *testing.T) {
	template := &jailModels.JailTemplate{Fstab: " \n\t"}
	if err := (&Service{}).resolveTemplateFstabSourceRoot(context.Background(), template); err != nil {
		t.Fatalf("empty fstab should not require source metadata: %v", err)
	}
}

func TestMarshalJailJSONRecordsRootMountpoint(t *testing.T) {
	raw, err := marshalJailJSON(&jailModels.Jail{CTID: 23, Fstab: "/a /b nullfs ro 0 0"}, "/tank/sylve/jails/23")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		CTID           uint   `json:"ctId"`
		Fstab          string `json:"fstab"`
		RootMountpoint string `json:"rootMountpoint"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.CTID != 23 || got.Fstab != "/a /b nullfs ro 0 0" || got.RootMountpoint != "/tank/sylve/jails/23" {
		t.Fatalf("jail.json = %s", raw)
	}
}

func TestMarshalJailJSONLeavesOutRuntimeState(t *testing.T) {
	started := time.Now()
	running := &jailModels.Jail{Name: "web", StartedAt: &started, StartLogs: "started", UpdatedAt: started}
	stopped := &jailModels.Jail{Name: "web", StoppedAt: &started, StopLogs: "stopped", IntentionallyStopped: true}

	a, err := marshalJailJSON(running, "/jails/web")
	if err != nil {
		t.Fatal(err)
	}
	b, err := marshalJailJSON(stopped, "/jails/web")
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Fatalf("start/stop changed jail.json:\n%s\n%s", a, b)
	}
	if running.StartedAt == nil || running.StartLogs == "" {
		t.Fatal("marshalJailJSON modified the caller's jail")
	}
}
