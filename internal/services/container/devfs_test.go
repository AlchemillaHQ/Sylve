// SPDX-License-Identifier: BSD-2-Clause

package container

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
)

func TestReconcileContainerDevFSRulesFile(t *testing.T) {
	rules := "add path 'dri' unhide\nadd path 'dri/*' unhide"
	block := fmt.Sprintf("[devfsrules_containers_sylve_218=%d]\nadd include $devfsrules_jail\n%s\n", containerDevFSRulesetNumber(218), rules)
	if got := reconcileContainerDevFSRulesFile("", 218, rules); got != block {
		t.Fatalf("unexpected block:\n%s", got)
	}

	existing := "[devfsrules_jails_sylve_12=12]\nadd include $devfsrules_jails\nadd path 'bpf*' unhide\n"
	withContainer := reconcileContainerDevFSRulesFile(existing, 218, rules)
	if !slices.Contains([]string{existing + "\n" + block, existing + block}, withContainer) {
		t.Fatalf("existing content not preserved:\n%s", withContainer)
	}
	updated := reconcileContainerDevFSRulesFile(withContainer, 218, "add path 'drm' unhide")
	if updated == withContainer || len(updated) == 0 || !strings.Contains(updated, "add path 'drm' unhide") || strings.Contains(updated, "add path 'dri' unhide") {
		t.Fatalf("rules not replaced:\n%s", updated)
	}
	removed := reconcileContainerDevFSRulesFile(withContainer, 218, "")
	if removed != existing && removed != existing+"\n" {
		t.Fatalf("unexpected removal result:\n%s", removed)
	}
	if got := reconcileContainerDevFSRulesFile(existing, 218, ""); got != existing {
		t.Fatalf("content changed without a block:\n%s", got)
	}
	if got := reconcileContainerDevFSRulesFile(block, 218, ""); got != "" {
		t.Fatalf("block-only file not emptied: %q", got)
	}
}

func TestSyncContainerDevFSRules(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devfs.rules")
	oldPath, oldReload := containerDevFSRulesPath, reloadContainerDevFS
	containerDevFSRulesPath = path
	reloads := 0
	reloadContainerDevFS = func() error {
		reloads++
		return nil
	}
	t.Cleanup(func() {
		containerDevFSRulesPath, reloadContainerDevFS = oldPath, oldReload
	})

	if err := os.WriteFile(path, []byte("# existing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	service := &Service{}
	rules := "add path 'dri' unhide"
	if err := service.syncContainerDevFSRules(218, rules); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), fmt.Sprintf("[devfsrules_containers_sylve_218=%d]", containerDevFSRulesetNumber(218))) || reloads != 1 {
		t.Fatalf("rules not written or reloaded: %q reloads=%d", data, reloads)
	}
	if err := service.syncContainerDevFSRules(218, rules); err != nil || reloads != 1 {
		t.Fatalf("unchanged rules reloaded: %v reloads=%d", err, reloads)
	}
	if err := service.syncContainerDevFSRules(218, ""); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "# existing\n" || reloads != 2 {
		t.Fatalf("rules not removed: %q reloads=%d", data, reloads)
	}

	if err := os.WriteFile(path, []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	reloadContainerDevFS = func() error {
		reloads++
		return errors.New("reload failed")
	}
	if err := service.syncContainerDevFSRules(218, rules); err == nil {
		t.Fatal("expected reload failure")
	}
	data, _ = os.ReadFile(path)
	if string(data) != "base\n" {
		t.Fatalf("failed reload did not restore rules file: %q", data)
	}
}

func TestCreateSpecUsesCustomDevFSRuleset(t *testing.T) {
	record := containerModels.Container{OCID: 218, Name: "jellyfin", Image: "jellyfin", OS: "freebsd",
		DevFSRuleset: "add path 'dri' unhide", Restart: "no", StopTimeout: 10}
	spec := newCreateSpec(record, nil)
	devIndex := slices.IndexFunc(spec.Mounts, func(mount createMount) bool { return mount.Destination == "/dev" })
	if devIndex < 0 {
		t.Fatal("missing /dev mount")
	}
	dev := spec.Mounts[devIndex]
	if dev.Type != "devfs" || dev.Source != "devfs" || !slices.Equal(dev.Options, []string{fmt.Sprintf("ruleset=%d", containerDevFSRulesetNumber(218))}) {
		t.Fatal("unexpected /dev mount", dev)
	}
	if !slices.ContainsFunc(spec.Mounts, func(mount createMount) bool {
		return mount.Destination == "/dev/fd" && mount.Type == "fdescfs" && mount.Source == "fdesc"
	}) {
		t.Fatal("missing /dev/fd mount")
	}
	if slices.ContainsFunc(spec.Mounts, func(mount createMount) bool { return mount.Destination == "/dev/shm" }) {
		t.Fatal("FreeBSD container should not mount /dev/shm")
	}

	record.OCID, record.OS = 219, "linux"
	spec = newCreateSpec(record, nil)
	devIndex = slices.IndexFunc(spec.Mounts, func(mount createMount) bool { return mount.Destination == "/dev" })
	if devIndex < 0 || !slices.Equal(spec.Mounts[devIndex].Options, []string{
		fmt.Sprintf("ruleset=%d", containerDevFSRulesetNumber(219)),
		"rule=path shm unhide mode 1777",
	}) {
		t.Fatal("unexpected Linux /dev mount", spec.Mounts)
	}
	if !slices.ContainsFunc(spec.Mounts, func(mount createMount) bool {
		return mount.Destination == "/dev/shm" && mount.Type == "tmpfs" && mount.Source == "shm"
	}) {
		t.Fatal("missing Linux /dev/shm mount")
	}
}

func TestContainerDevFSRulesValidation(t *testing.T) {
	if _, err := validateContainerDevFSRules("add path 'dri' unhide\n"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"[devfsrules_other=9]", "add path 'dri' unhide\x00"} {
		if _, err := validateContainerDevFSRules(bad); err == nil {
			t.Fatalf("expected rejection for %q", bad)
		}
	}
}
