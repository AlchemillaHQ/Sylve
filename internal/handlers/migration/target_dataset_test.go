// SPDX-License-Identifier: BSD-2-Clause

package migrationHandlers

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	migrationService "github.com/alchemillahq/sylve/internal/services/migration"
	"github.com/alchemillahq/sylve/internal/services/zelta"
	"github.com/alchemillahq/sylve/internal/testutil"
)

func TestWriteTargetDatasetRequiresMigrationToThisNode(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &clusterModels.ReplicationGuestOperation{})
	node := cluster.NewClusterService(db, nil, nil).(*cluster.Service)
	node.NodeID = "node-b"
	var written []string
	write := writeTargetDataset(&zelta.Service{DB: db, Cluster: node}, func(_ context.Context, dataset string) error {
		written = append(written, dataset)
		return nil
	})
	req := migrationService.TargetDatasetRequest{
		GuestType: "vm", GuestID: 901, OperationToken: "migration:node-a:901",
		Dataset: "tank/sylve/virtual-machines/901.merge-1",
	}

	if _, err := write(t.Context(), "", req); err == nil {
		t.Fatal("write without a migration to this node was allowed")
	}

	if err := db.Create(&clusterModels.ReplicationGuestOperation{
		GuestType: clusterModels.ReplicationGuestTypeVM, GuestID: 901,
		Operation: clusterModels.ReplicationGuestOperationMigration,
		State:     clusterModels.ReplicationGuestOperationPreCutover,
		Token:     req.OperationToken, OwnerNodeID: "node-a", TargetNodeID: "node-b",
		TaskID: 901, AcquiredAt: time.Now().UTC(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := write(t.Context(), "", req); err != nil {
		t.Fatalf("write during the migration was refused: %v", err)
	}

	for name, bad := range map[string]func(*migrationService.TargetDatasetRequest){
		"other guest's root": func(r *migrationService.TargetDatasetRequest) { r.Dataset = "tank/sylve/virtual-machines/902" },
		"not a guest root":   func(r *migrationService.TargetDatasetRequest) { r.Dataset = "tank/data" },
		"guest's child":      func(r *migrationService.TargetDatasetRequest) { r.Dataset = "tank/sylve/virtual-machines/901/raw-1" },
		"stale token":        func(r *migrationService.TargetDatasetRequest) { r.OperationToken = "migration:node-a:900" },
	} {
		request := req
		bad(&request)
		if _, err := write(t.Context(), "", request); err == nil {
			t.Errorf("%s: write was allowed", name)
		}
	}
	if !slices.Equal(written, []string{req.Dataset}) {
		t.Fatalf("written = %v, want only %s", written, req.Dataset)
	}
}

func TestDiscardRefusesWhatTheMigrationDoesntOwn(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &clusterModels.ReplicationGuestOperation{})
	if err := containerModels.Migrate(db); err != nil {
		t.Fatal(err)
	}
	node := cluster.NewClusterService(db, nil, nil).(*cluster.Service)
	node.NodeID = "node-b"
	discard := discardContainerTarget(&zelta.Service{DB: db, Cluster: node})
	req := migrationService.TargetDiscardRequest{
		TargetDatasetRequest: migrationService.TargetDatasetRequest{
			GuestType: "container", GuestID: 951, OperationToken: "migration:node-a:951", Dataset: "tank/sylve/stacks/shop",
		},
		SnapshotGUIDs: []string{"1"},
	}
	for _, row := range []any{
		&clusterModels.ReplicationGuestOperation{
			GuestType: clusterModels.GuestIdentityKindContainer, GuestID: 951,
			Operation: clusterModels.ReplicationGuestOperationMigration,
			State:     clusterModels.ReplicationGuestOperationPreCutover,
			Token:     req.OperationToken, OwnerNodeID: "node-a", TargetNodeID: "node-b",
			TaskID: 951, AcquiredAt: time.Now().UTC(),
		},
		&containerModels.Container{OCID: 960, Name: "shop-web", Pool: "tank", Image: "x", Stack: "shop"},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	for name, test := range map[string]struct {
		change func(*migrationService.TargetDiscardRequest)
		want   string
	}{
		"stack in use": {func(*migrationService.TargetDiscardRequest) {}, "migration_target_dataset_in_use"},
		"no snapshots": {func(r *migrationService.TargetDiscardRequest) {
			r.Dataset, r.SnapshotGUIDs = "tank/sylve/containers/951", nil
		}, "migration_target_discard_invalid"},
		"a vm": {func(r *migrationService.TargetDiscardRequest) {
			r.GuestType, r.Dataset = "vm", "tank/sylve/virtual-machines/951"
		}, "migration_target_discard_invalid"},
		"not a guest root": {func(r *migrationService.TargetDiscardRequest) { r.Dataset = "tank/sylve/containers" }, "migration_target_dataset_invalid"},
		"other container":  {func(r *migrationService.TargetDiscardRequest) { r.Dataset = "tank/sylve/containers/952" }, "migration_target_dataset_invalid"},
		"stale token":      {func(r *migrationService.TargetDiscardRequest) { r.OperationToken = "migration:node-a:950" }, "migration"},
	} {
		request := req
		test.change(&request)
		if _, err := discard(t.Context(), "", request); err == nil || !strings.HasPrefix(err.Error(), test.want) {
			t.Errorf("%s: %v, want %s", name, err, test.want)
		}
	}
}
