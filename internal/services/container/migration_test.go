// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package container

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	"github.com/alchemillahq/sylve/internal/db/replicationguard"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
)

func TestMigrationSourceNamesWhatCantMove(t *testing.T) {
	service := newSourcesService(t)
	db := service.DB
	network := containerModels.Network{Name: "default", Bridge: "sylc1", Subnet: "10.89.0.0/24", Gateway: "10.89.0.1"}
	if err := db.Create(&network).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{
		&containerModels.Container{OCID: 7, Name: "app", Pool: "tank", Image: "docker.io/library/app:1", ImageDigest: "sha256:aa", OS: "linux",
			NetworkID: &network.ID, IP: "10.89.0.7", Ports: []containerModels.Port{{Protocol: "tcp", HostPort: 8080, ContainerPort: 80}},
			Mounts: []containerModels.Mount{
				{Type: containerModels.MountVolume, Source: "data", Target: "/data", GUID: "vol"},
				{Type: containerModels.MountPath, Source: "/srv/media", Target: "/media"},
				dataset("tank/pg", "own"),
				dataset("tank/borrowed", "other"),
			}},
		&containerModels.Container{OCID: 9, Name: "other", Pool: "tank", Image: "other", Mounts: []containerModels.Mount{dataset("tank/borrowed", "other")}},
		&containerModels.Container{OCID: 11, Name: "peek", Pool: "tank", Image: "peek", Mounts: []containerModels.Mount{dataset("tank/sylve/containers/7/data", "vol")}},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}

	source, err := service.MigrationSource(t.Context(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(source.Members, []uint{7}) || !slices.Equal(source.Roots, []string{"tank/sylve/containers/7"}) || source.Stack != "" {
		t.Fatalf("members/roots = %v %v %q", source.Members, source.Roots, source.Stack)
	}
	wantBlockers := []string{
		"container_path_mount_not_migrated: app: /srv/media",
		"container_dataset_mount_not_migrated: app: tank/borrowed (used by container:9)",
		"container_dataset_mount_not_migrated: app: tank/pg",
		"container_volume_used_outside_stack: peek: tank/sylve/containers/7/data",
	}
	if !slices.Equal(source.Blockers, wantBlockers) {
		t.Fatalf("blockers\n%q\nwant\n%q", source.Blockers, wantBlockers)
	}
	wantTarget := containerServiceInterfaces.MigrationTarget{
		Members: []uint{7}, Names: []string{"app"}, Pools: []string{"tank"},
		Networks: []containerServiceInterfaces.MigrationNetwork{{Name: "default", Subnet: "10.89.0.0/24", Gateway: "10.89.0.1", Addresses: []string{"10.89.0.7"}}},
		Ports:    []containerModels.Port{{Protocol: "tcp", HostPort: 8080, ContainerPort: 80}},
		Images:   []containerServiceInterfaces.MigrationImage{{Pool: "tank", Image: "docker.io/library/app:1", Digest: "sha256:aa", OS: "linux"}},
	}
	if !reflect.DeepEqual(source.Target, wantTarget) {
		t.Fatalf("target\n%+v\nwant\n%+v", source.Target, wantTarget)
	}
	mapped := source.Target.MapPools(map[string]string{"tank": "fast"})
	if !slices.Equal(mapped.Pools, []string{"fast"}) || mapped.Images[0].Pool != "fast" || source.Target.Images[0].Pool != "tank" {
		t.Fatalf("mapped pools = %v %v, source kept %v", mapped.Pools, mapped.Images, source.Target.Images)
	}
}

func TestMigrationTargetCheckNamesEveryConflict(t *testing.T) {
	service := newTestService(t)
	if err := service.DB.AutoMigrate(&networkModels.StandardSwitch{}, &networkModels.ManualSwitch{}); err != nil {
		t.Fatal(err)
	}
	network := containerModels.Network{Name: "default", Bridge: "sylc1", Subnet: "10.89.0.0/24", Gateway: "10.89.0.1"}
	if err := service.DB.Create(&network).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.DB.Create(&containerModels.Container{OCID: 40, Name: "app", Pool: "tank", Image: "x", Stack: "web",
		NetworkID: &network.ID, IP: "10.89.0.5", Ports: []containerModels.Port{{Protocol: "tcp", HostPort: 8080, ContainerPort: 80}}}).Error; err != nil {
		t.Fatal(err)
	}

	reasons, err := service.CheckMigrationTarget(t.Context(), containerServiceInterfaces.MigrationTarget{
		Members: []uint{7, 8}, Stack: "web", Names: []string{"app", "db"}, Pools: []string{"tank", "cold"},
		Ports: []containerModels.Port{{Protocol: "tcp", HostPort: 8080, ContainerPort: 80}},
		Networks: []containerServiceInterfaces.MigrationNetwork{
			{Name: "default", Subnet: "10.89.0.0/24", Gateway: "10.89.0.1", Addresses: []string{"10.89.0.5", "10.89.9.9", "10.89.0.6"}},
			{Name: "web", Subnet: "10.89.0.0/25", Gateway: "10.89.0.1"},
			{Name: "lan", Switch: "uplink", Subnet: "192.168.5.0/24", Gateway: "192.168.5.1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"target_container_name_in_use: app",
		"target_container_stack_exists: web",
		"target_container_port_in_use: tcp/8080 (container app)",
		"target_container_address_in_use: default: 10.89.0.5",
		"target_container_address_outside_subnet: default: 10.89.9.9",
		"target_container_subnet_in_use: web: 10.89.0.0/25",
		"target_missing_switch: uplink",
	}
	if !slices.Equal(reasons, want) {
		t.Fatalf("reasons\n%q\nwant\n%q", reasons, want)
	}

	reasons, err = service.CheckMigrationTarget(t.Context(), containerServiceInterfaces.MigrationTarget{
		Members: []uint{7}, Names: []string{"api"}, Pools: []string{"tank"},
		Networks: []containerServiceInterfaces.MigrationNetwork{{Name: "default", Switch: "uplink", Subnet: "10.89.0.0/24"}},
	})
	if err != nil || !slices.Equal(reasons, []string{"target_container_network_mismatch: default"}) {
		t.Fatalf("switch mismatch: %q %v", reasons, err)
	}
}

func TestStackNetworksTakeAFreeSubnetWhenTheirsIsTaken(t *testing.T) {
	service := newTestService(t)
	if err := service.DB.AutoMigrate(&networkModels.StandardSwitch{}, &networkModels.ManualSwitch{}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateNetwork(t.Context(), containerServiceInterfaces.NetworkRequest{Name: "default", Subnet: "198.51.100.0/24"}); err != nil {
		t.Fatal(err)
	}
	shop := containerServiceInterfaces.MigrationNetwork{Name: "shop", Subnet: "198.51.100.0/25", Gateway: "198.51.100.1", Stack: true}
	pinned := shop
	pinned.Addresses = []string{"198.51.100.5"}
	plain := shop
	plain.Stack = false

	check := func(network containerServiceInterfaces.MigrationNetwork) []string {
		reasons, err := service.CheckMigrationTarget(t.Context(), containerServiceInterfaces.MigrationTarget{
			Members: []uint{7}, Stack: "shop", Names: []string{"app"}, Pools: []string{"tank"},
			Networks: []containerServiceInterfaces.MigrationNetwork{network},
		})
		if err != nil {
			t.Fatal(err)
		}
		return reasons
	}
	if reasons := check(shop); !slices.Equal(reasons, []string{"warning_target_container_subnet_changes: shop: 198.51.100.0/25"}) {
		t.Fatalf("stack network: %q", reasons)
	}
	for _, network := range []containerServiceInterfaces.MigrationNetwork{pinned, plain} {
		if reasons := check(network); !slices.Equal(reasons, []string{"target_container_subnet_in_use: shop: 198.51.100.0/25"}) {
			t.Fatalf("%+v: %q", network, reasons)
		}
	}

	if _, _, err := service.createMigrationNetworks(t.Context(), []containerServiceInterfaces.MigrationNetwork{pinned}); err == nil {
		t.Fatal("created a network whose fixed addresses would be outside it")
	}
	created, notes, err := service.createMigrationNetworks(t.Context(), []containerServiceInterfaces.MigrationNetwork{
		shop, {Name: "spare", Subnet: "203.0.113.0/24", Gateway: "203.0.113.1", Stack: true},
	})
	if err != nil || len(created) != 2 {
		t.Fatalf("created %v, %v", created, err)
	}
	moved, err := service.networkByName(t.Context(), "shop")
	if err != nil || moved.Subnet == shop.Subnet || moved.Gateway == shop.Gateway {
		t.Fatalf("shop = %+v, %v", moved, err)
	}
	if !slices.Equal(notes, []string{"warning_container_network_subnet_changed: shop: " + moved.Subnet}) {
		t.Fatalf("notes = %q", notes)
	}
	if kept, err := service.networkByName(t.Context(), "spare"); err != nil || kept.Subnet != "203.0.113.0/24" || kept.Gateway != "203.0.113.1" {
		t.Fatalf("spare = %+v, %v", kept, err)
	}
}

func TestContainersHeldByAGuestOperationRefuseChanges(t *testing.T) {
	service := newTestService(t)
	if err := service.DB.AutoMigrate(&clusterModels.ReplicationGuestOperation{}); err != nil {
		t.Fatal(err)
	}
	replicationguard.MarkGuestOperationSchemaReady(service.DB)
	for _, record := range []containerModels.Container{
		{OCID: 7, Name: "api", Pool: "tank", Image: "x", Stack: "web", StartAtBoot: true},
		{OCID: 8, Name: "db", Pool: "tank", Image: "x", Stack: "web", StartAtBoot: true},
		{OCID: 9, Name: "solo", Pool: "tank", Image: "x", StartAtBoot: true},
	} {
		if err := service.DB.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := service.DB.Create(&clusterModels.ReplicationGuestOperation{GuestType: clusterModels.GuestIdentityKindContainer, GuestID: 7,
		Operation: clusterModels.ReplicationGuestOperationMigration, State: clusterModels.ReplicationGuestOperationPreCutover,
		Token: "migration:node-a:1", OwnerNodeID: "node-a", TargetNodeID: "node-b", TaskID: 1, AcquiredAt: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}

	for _, ocid := range []uint{7, 8} {
		if err := service.ValidateTask(t.Context(), ocid, "start", ""); err == nil || !strings.HasPrefix(err.Error(), "container_migration_in_progress: 7") {
			t.Fatalf("start %d during the stack's migration: %v", ocid, err)
		}
		if err := service.ExecuteTask(t.Context(), ocid, "stop", "", func(string) {}); err == nil || !strings.HasPrefix(err.Error(), "container_migration_in_progress") {
			t.Fatalf("stop %d during the stack's migration: %v", ocid, err)
		}
	}
	title := "Held"
	if err := service.UpdateOptions(t.Context(), 7, containerServiceInterfaces.OptionsRequest{Title: &title}); err == nil {
		t.Fatal("options changed during migration")
	}
	if err := service.RenameStack(t.Context(), "web", "Web"); err == nil {
		t.Fatal("stack renamed during migration")
	}
	if err := service.ValidateTask(t.Context(), 9, "start", ""); err != nil {
		t.Fatalf("a container outside the stack: %v", err)
	}
	if err := service.DB.Create(&clusterModels.ReplicationGuestOperation{GuestType: clusterModels.GuestIdentityKindContainer, GuestID: 8,
		Operation: clusterModels.ReplicationGuestOperationMigration, State: clusterModels.ReplicationGuestOperationPreCutover,
		Token: "migration:node-a:1:8", OwnerNodeID: "node-a", TargetNodeID: "node-b", TaskID: 1, AcquiredAt: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	if ids, err := service.StartAtBootOCIDs(t.Context()); err != nil || !slices.Equal(ids, []uint{9}) {
		t.Fatalf("boot start = %v %v", ids, err)
	}
}
