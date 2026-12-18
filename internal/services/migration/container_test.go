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

	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	"github.com/alchemillahq/sylve/internal/testutil"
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

func TestMigrationsRememberTheGuestsName(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &vmModels.VM{}, &jailModels.Jail{})
	if err := containerModels.Migrate(db); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&vmModels.VM{RID: 101, Name: "router"},
		&jailModels.Jail{CTID: 102, Name: "dns"},
		&containerModels.Container{OCID: 103, Name: "app", Title: "My App", Pool: "tank", Image: "x"},
		&containerModels.Container{OCID: 104, Name: "shop-db", Pool: "tank", Image: "x", Stack: "shop"},
		&containerModels.Container{OCID: 105, Name: "blog-web", Pool: "tank", Image: "x", Stack: "blog", StackTitle: "Blog"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := &Service{DB: db}
	for _, test := range []struct {
		guestType string
		id        uint
		want      string
	}{
		{taskModels.GuestTypeVM, 101, "router"},
		{taskModels.GuestTypeJail, 102, "dns"},
		{taskModels.GuestTypeContainer, 103, "My App"},
		{taskModels.GuestTypeContainer, 104, "shop"},
		{taskModels.GuestTypeContainer, 105, "Blog"},
		{taskModels.GuestTypeContainer, 199, ""},
	} {
		if got := svc.guestName(t.Context(), taskModels.GuestLifecycleTask{GuestType: test.guestType, GuestID: test.id}); got != test.want {
			t.Errorf("%s %d = %q, want %q", test.guestType, test.id, got, test.want)
		}
	}
}
