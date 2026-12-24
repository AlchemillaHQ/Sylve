// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"strings"
	"testing"
)

func TestReplicationLineageSibling(t *testing.T) {
	cases := []struct {
		dataset string
		target  string
		root    string
		ok      bool
	}{
		{"zroot/sylve/virtual-machines/150_previous-run-1", "zroot/sylve/virtual-machines/150", "zroot/sylve/virtual-machines/150_previous-run-1", true},
		{"zroot/sylve/virtual-machines/150_gen-run-2/zvol-103", "zroot/sylve/virtual-machines/150/zvol-103", "zroot/sylve/virtual-machines/150_gen-run-2", true},
		{"tank/sylve/jails/7_gen-run", "tank/sylve/jails/7", "tank/sylve/jails/7_gen-run", true},
		{"zroot/sylve/virtual-machines/150", "", "", false},
		{"zroot/sylve/virtual-machines/150/zvol-103", "", "", false},
		{"zroot/data/150_previous-run", "", "", false},
		{"zroot/sylve/virtual-machines/web_previous-run", "", "", false},
		{"zroot/sylve/virtual-machines/0_gen-run", "", "", false},
	}
	for _, tc := range cases {
		target, root, ok := replicationLineageSibling(tc.dataset)
		if ok != tc.ok || target != tc.target || root != tc.root {
			t.Fatalf("replicationLineageSibling(%q) = %q, %q, %v; want %q, %q, %v",
				tc.dataset, target, root, ok, tc.target, tc.root, tc.ok)
		}
	}
}

func TestReplicationSnapshotClonesAreLineage(t *testing.T) {
	root := "zroot/sylve/virtual-machines/150"
	if !replicationSnapshotClonesAreLineage(root, root+"_previous-a,"+root+"_previous-a/zvol-1,"+root+"_gen-b") {
		t.Fatal("clones from the guest's own retired copies must count as lineage")
	}
	if replicationSnapshotClonesAreLineage(root, root+"_previous-a,zroot/user-clone") {
		t.Fatal("a foreign clone must not be treated as lineage")
	}
	if replicationSnapshotClonesAreLineage(root, "zroot/sylve/virtual-machines/151_previous-a") {
		t.Fatal("another guest's retired copy must not count as lineage")
	}
	if replicationSnapshotClonesAreLineage(root, "-") || replicationSnapshotClonesAreLineage(root, "") {
		t.Fatal("a snapshot without clones is not pinned")
	}
}

func TestReplicationSnapshotClonesFromListing(t *testing.T) {
	listing := strings.Join([]string{
		"zroot/vm/150@ha_a\tzroot/vm/150_previous-x",
		"zroot/vm/150@ha_b\t",
		"zroot/vm/150/zvol-1@ha_a\tzroot/vm/150_previous-x/zvol-1",
	}, "\n")
	got := replicationSnapshotClonesFromListing(listing, "ha_a")
	if got != "zroot/vm/150_previous-x,zroot/vm/150_previous-x/zvol-1" {
		t.Fatalf("clones = %q", got)
	}
}

func TestDestroyPlanTouchesProtectedRoot(t *testing.T) {
	plan := strings.Join([]string{
		"destroy\tzroot/sylve/virtual-machines/150_previous-a/zvol-1",
		"destroy\tzroot/sylve/virtual-machines/150@ha_a",
		"destroy\tzroot/sylve/virtual-machines/150_previous-a",
		"reclaim\t1024",
	}, "\n")
	if got := destroyPlanTouchesProtectedRoot(plan, []string{"zroot/sylve/virtual-machines/150"}); got != "zroot/sylve/virtual-machines/150" {
		t.Fatalf("protected root in plan = %q", got)
	}
	if got := destroyPlanTouchesProtectedRoot(plan, []string{"zroot/sylve/virtual-machines/15"}); got != "" {
		t.Fatalf("prefix-only match must not count: %q", got)
	}
	if got := destroyPlanTouchesProtectedRoot(plan, nil); got != "" {
		t.Fatalf("no protected roots = %q", got)
	}
}

func TestReplicationLineageShellFunctionsForRejectsInvalidIdentity(t *testing.T) {
	for _, tc := range []struct{ target, policy string }{
		{"tank/guest", ""},
		{"tank/guest", "0"},
		{"tank/guest", "x"},
		{"", "7"},
		{"tank/guest$(id)", "7"},
	} {
		if _, ok := replicationLineageShellFunctionsFor(tc.target, tc.policy); ok {
			t.Fatalf("invalid lineage identity accepted: %#v", tc)
		}
	}
	functions, ok := replicationLineageShellFunctionsFor("tank/guest", "7")
	if !ok || !strings.Contains(functions, `lineage_target="tank/guest"`) || !strings.Contains(functions, `lineage_policy="7"`) {
		t.Fatalf("valid lineage identity rejected or misrendered:\n%s", functions)
	}
}

func TestSiblingDestroyScriptsReleaseDependentsFirst(t *testing.T) {
	staging := map[string]string{
		replicationPropertyPolicyID: "7",
		replicationPropertyTarget:   "tank/vm/7",
		replicationPropertyRunID:    "run-1",
	}
	scripts := map[string]string{
		"destroy staging":       buildDestroyProvenStagingScript("tank/vm/7_gen-run-1", staging),
		"abort destroy staging": buildAbortAndDestroyProvenStagingScript("tank/vm/7_gen-run-1", staging),
		"stale staging":         buildCleanupStaleReplicationStagingScript("tank/vm/7", 7, 3, "run-2"),
		"previous retention":    buildDestroyProvenPreviousReplicationScript("tank/vm/7_previous-run-0", "tank/vm/7", 7),
		"retired lineage":       buildDestroyRetiredReplicationLineageScript("tank/vm/7_previous-run-0", "tank/vm/7", 7),
	}
	for name, script := range scripts {
		release := strings.LastIndex(script, "lineage_release \"$")
		destroy := strings.LastIndex(script, "zfs destroy -r")
		if release < 0 || destroy < 0 || release > destroy {
			t.Fatalf("%s: dependents must be released before the destroy:\n%s", name, script)
		}
		if strings.Contains(script, "destroy -R") {
			t.Fatalf("%s: sibling destroys must never take dependents with them:\n%s", name, script)
		}
		requireValidShellScript(t, script)
	}
}

func TestStagingDestroyWithoutLineageIdentityKeepsPlainDestroy(t *testing.T) {
	script := buildDestroyProvenStagingScript("tank/vm/7_gen-run-1", map[string]string{
		replicationPropertyRunID: "run-1",
	})
	if strings.Contains(script, "lineage_release") {
		t.Fatalf("release needs a proven policy and target:\n%s", script)
	}
	requireValidShellScript(t, script)
}

func TestRollbackScriptReclaimsTheRestoredCopy(t *testing.T) {
	script := buildRollbackPromotedReplicationScript(
		"tank/vm/7_gen-run",
		"tank/vm/7",
		"tank/vm/7_previous-run",
		map[string]string{replicationPropertyPolicyID: "7", replicationPropertyRunID: "run"},
		"7",
	)
	if strings.Count(script, "\n    reclaim_after_rollback\n")+strings.Count(script, "\n  reclaim_after_rollback\n") != 3 {
		t.Fatalf("every rollback that restores a previous copy must reclaim it:\n%s", script)
	}
	requireValidShellScript(t, script)

	withoutIdentity := buildRollbackPromotedReplicationScript(
		"tank/vm/7_gen-run",
		"tank/vm/7",
		"tank/vm/7_previous-run",
		map[string]string{replicationPropertyRunID: "run"},
		"",
	)
	if !strings.Contains(withoutIdentity, "lineage_reclaim() { :; }") {
		t.Fatalf("rollback without a policy identity must not reclaim:\n%s", withoutIdentity)
	}
	requireValidShellScript(t, withoutIdentity)
}

func TestReclaimScriptOnlyPromotesProvenSiblings(t *testing.T) {
	script := buildReclaimReplicationLineageScript("tank/vm/7", 7)
	for _, expected := range []string{
		`lineage_target="tank/vm/7"`,
		`lineage_policy="7"`,
		replicationPropertyPolicyID,
		replicationPropertyTarget,
		replicationPropertyRole,
		`lineage_proven "$lineage_root" || continue`,
		`zfs promote "$lineage_ds"`,
	} {
		if !strings.Contains(script, expected) {
			t.Fatalf("expected %q in reclaim script:\n%s", expected, script)
		}
	}
	if strings.Contains(script, "zfs destroy") {
		t.Fatalf("reclaim must never destroy:\n%s", script)
	}
	requireValidShellScript(t, script)
}
