// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package migration

import (
	"reflect"
	"testing"

	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
)

func TestStackMigrationGuardsEveryMemberUnderItsOwnToken(t *testing.T) {
	stack := taskModels.GuestLifecycleTask{GuestType: taskModels.GuestTypeContainer, GuestID: 131}
	mp := &migrationPayload{Members: []uint{131, 132, 135}, Stack: "weave"}
	want := []migrationGuard{
		{id: 131, token: "migration:node-a:9"},
		{id: 132, token: "migration:node-a:9:132"},
		{id: 135, token: "migration:node-a:9:135"},
	}
	if got := migrationGuards(stack, mp, "migration:node-a:9"); !reflect.DeepEqual(got, want) {
		t.Fatalf("guards = %+v, want %+v", got, want)
	}
	jail := taskModels.GuestLifecycleTask{GuestType: taskModels.GuestTypeJail, GuestID: 131}
	if got := migrationGuards(jail, mp, "migration:node-a:9"); !reflect.DeepEqual(got, want[:1]) {
		t.Fatalf("jail guards = %+v", got)
	}

	for root, allowed := range map[string]bool{
		"zroot/sylve/containers/131":    true,
		"tank/sylve/containers/135":     true,
		"zroot/sylve/stacks/weave":      true,
		"zroot/sylve/containers/133":    false,
		"zroot/sylve/stacks/other":      false,
		"zroot/sylve/containers/131/db": false,
		"zroot/sylve/jails/131":         false,
		"zroot/media":                   false,
	} {
		if got := migrationRootAllowed(stack, mp, root); got != allowed {
			t.Errorf("root %s allowed = %v, want %v", root, got, allowed)
		}
	}

	for dataset, want := range map[string]TargetDatasetRequest{
		"fast/sylve/containers/132": {GuestType: "container", GuestID: 132, OperationToken: "migration:node-a:9:132", Dataset: "fast/sylve/containers/132"},
		"fast/sylve/containers/131": {GuestType: "container", GuestID: 131, OperationToken: "migration:node-a:9", Dataset: "fast/sylve/containers/131"},
		"fast/sylve/stacks/weave":   {GuestType: "container", GuestID: 131, OperationToken: "migration:node-a:9", Dataset: "fast/sylve/stacks/weave"},
	} {
		got := migrationTargetRequest(stack, "migration:node-a:9", dataset)
		if got != want || !got.Valid() {
			t.Errorf("request for %s = %+v (valid %v), want %+v", dataset, got, got.Valid(), want)
		}
	}
	for _, invalid := range []TargetDatasetRequest{
		{GuestType: "container", GuestID: 131, Dataset: "fast/sylve/containers/132"},
		{GuestType: "container", GuestID: 131, Dataset: "fast/sylve/stacks/bad name"},
		{GuestType: "container", GuestID: 131, Dataset: "fast/sylve/stacks/weave/data"},
		{GuestType: "container", GuestID: 131, Dataset: "fast/sylve/jails/131"},
	} {
		if invalid.Valid() {
			t.Errorf("%+v is valid", invalid)
		}
	}
}
