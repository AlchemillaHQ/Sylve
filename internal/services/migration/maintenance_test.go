// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package migration

import (
	"errors"
	"testing"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/alchemillahq/sylve/internal/testutil"
)

func TestSourceVMShutsDownGracefullyInMaintenance(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &clusterModels.NodeMaintenance{})
	service := &Service{DB: db, Cluster: &cluster.Service{DB: db, NodeID: "source-node"}}
	if action := service.vmSourceStopAction(); action != "stop" {
		t.Fatalf("outside maintenance = %q, want stop", action)
	}
	if err := db.Create(&clusterModels.NodeMaintenance{NodeID: "other-node", State: clusterModels.NodeMaintenanceActive}).Error; err != nil {
		t.Fatal(err)
	}
	if action := service.vmSourceStopAction(); action != "stop" {
		t.Fatalf("with another node in maintenance = %q, want stop", action)
	}
	if err := db.Create(&clusterModels.NodeMaintenance{NodeID: "source-node", State: clusterModels.NodeMaintenanceActive}).Error; err != nil {
		t.Fatal(err)
	}
	if action := service.vmSourceStopAction(); action != "shutdown" {
		t.Fatalf("source in maintenance = %q, want shutdown", action)
	}
	if action := (&Service{DB: db}).vmSourceStopAction(); action != "stop" {
		t.Fatalf("without a cluster = %q, want stop", action)
	}
}

func TestRunningMigrationRechecksTargetMaintenance(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &clusterModels.NodeMaintenance{})
	service := &Service{DB: db}
	if err := service.requireTargetNotInMaintenance("target-node"); err != nil {
		t.Fatalf("target not in maintenance = %v", err)
	}
	if err := db.Create(&clusterModels.NodeMaintenance{NodeID: "target-node", State: clusterModels.NodeMaintenanceEntering}).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.requireTargetNotInMaintenance("target-node"); !errors.Is(err, ErrTargetNodeInMaintenance) {
		t.Fatalf("target entering maintenance = %v, want ErrTargetNodeInMaintenance", err)
	}
}
