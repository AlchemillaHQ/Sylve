// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package cluster

import (
	"strings"
	"testing"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
)

func TestAutoForceRequiresFencingOnEveryNode(t *testing.T) {
	db := newClusterServiceTestDB(t)
	service := &Service{DB: db}
	for _, node := range []clusterModels.ClusterNode{
		{NodeUUID: "node-a", Hostname: "alpha"},
		{NodeUUID: "node-b", Hostname: "beta"},
	} {
		if err := db.Create(&node).Error; err != nil {
			t.Fatal(err)
		}
	}
	targets := []clusterModels.ReplicationPolicyTarget{{NodeID: "node-b"}}
	err := service.requireReplicationNodesFenced("node-a", targets)
	if err == nil || !strings.Contains(err.Error(), "auto_force_requires_fencing_on_node: alpha, beta") {
		t.Fatalf("both nodes lack fencing, got %v", err)
	}

	for _, fence := range []clusterModels.NodeFence{
		{NodeID: "node-a", Mode: clusterModels.NodeFenceModeSoftware, State: clusterModels.NodeFenceStateStandby, EffectiveMs: 17000, Generation: 1},
		{NodeID: "node-b", Mode: clusterModels.NodeFenceModeNone, State: clusterModels.NodeFenceStateUnavailable, Reason: "watchdogd_running", Generation: 1},
	} {
		if err := db.Create(&fence).Error; err != nil {
			t.Fatal(err)
		}
	}
	err = service.requireReplicationNodesFenced("node-a", targets)
	if err == nil || !strings.Contains(err.Error(), ": beta") || strings.Contains(err.Error(), "alpha") {
		t.Fatalf("only the unavailable node is named, got %v", err)
	}

	policy := clusterModels.ReplicationPolicy{
		Enabled: true, FailoverMode: clusterModels.ReplicationFailoverAutoForce, ActiveNodeID: "node-a", Targets: targets,
		HAEligible: true, HAReasons: []string{},
	}
	service.applyReplicationFencingHAState(&policy)
	if !policy.HADegraded || len(policy.HAReasons) != 1 || policy.HAReasons[0] != ReplicationHAReasonAutoForceNoFencing {
		t.Fatalf("an auto_force policy on an unfenced node is flagged: %+v", policy)
	}
	if !policy.HAEligible {
		t.Fatal("the badge is informational; it must not block the policy")
	}

	if err := db.Model(&clusterModels.NodeFence{}).Where("node_id = ?", "node-b").
		Updates(map[string]any{"mode": clusterModels.NodeFenceModeSoftware, "state": clusterModels.NodeFenceStateArmed, "effective_ms": 17000}).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.requireReplicationNodesFenced("node-a", targets); err != nil {
		t.Fatalf("every node has fencing now: %v", err)
	}
}
