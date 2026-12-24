// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package cluster

import (
	"errors"
	"strings"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
)

func TestMaintenanceProposalsSpeakForTheirNode(t *testing.T) {
	service := withFSM(&Service{DB: newClusterServiceTestDB(t, &clusterModels.Cluster{})})
	command := func(action string, payload any) clusterModels.Command {
		cmd, err := newCommand("node_maintenance", action, payload)
		if err != nil {
			t.Fatal(err)
		}
		return cmd
	}
	for _, test := range []struct {
		name string
		cmd  clusterModels.Command
		want string
	}{
		{"enter for another node", command("enter", clusterModels.NodeMaintenance{NodeID: "node-b", State: "active"}), "raft_command_issuer_mismatch"},
		{"state of another node", command("set_state", clusterModels.NodeMaintenanceStateUpdate{NodeID: "node-b", State: "active"}), "raft_command_issuer_mismatch"},
		{"enter for itself", command("enter", clusterModels.NodeMaintenance{NodeID: "node-a", State: "active"}), "cluster_consensus_unavailable"},
		{"exit for another node", command("exit", clusterModels.NodeMaintenanceExit{NodeID: "node-b"}), "cluster_consensus_unavailable"},
	} {
		if _, err := service.ApplyPeerProposal(t.Context(), "node-a", test.cmd); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("%s: %v, want %s", test.name, err, test.want)
		}
	}
}

func TestMaintenanceNeedsACluster(t *testing.T) {
	service := withFSM(&Service{DB: newClusterServiceTestDB(t), NodeID: "node-a"})
	if err := service.EnterMaintenance(t.Context(), clusterModels.NodeMaintenance{NodeID: "node-a", State: "active"}); !errors.Is(err, clusterModels.ErrMaintenanceNeedsCluster) {
		t.Fatalf("enter on a standalone node = %v", err)
	}
	if err := service.ExitMaintenance(t.Context(), "node-a"); !errors.Is(err, clusterModels.ErrMaintenanceNeedsCluster) {
		t.Fatalf("exit on a standalone node = %v", err)
	}
	if nodeInMaintenance(t, service, "node-a") {
		t.Fatal("standalone node in maintenance")
	}
}

func TestIntegrationMaintenanceAcrossNodes(t *testing.T) {
	nodes := setupClusterRaftTestNodes(t, 3, &clusterModels.ClusterNode{})
	leader := waitForClusterRaftLeader(t, nodes, 8*time.Second)
	var followers []*clusterRaftTestNode
	for _, node := range nodes {
		if node != leader {
			followers = append(followers, node)
		}
	}
	routeTestPeerRequests(nodes)
	node, other := followers[0], followers[1]
	entry := clusterModels.NodeMaintenance{NodeID: node.id, State: clusterModels.NodeMaintenanceActive, Reason: "disk swap", RequestedBy: "admin"}

	if err := node.service.EnterMaintenance(t.Context(), entry); !errors.Is(err, ErrClusterProtocolOutdated) {
		t.Fatalf("enter before every member speaks protocol 4 = %v", err)
	}
	for _, observer := range nodes {
		for _, member := range nodes {
			recordCurrentProtocol(t, observer, member)
		}
	}

	if err := node.service.EnterMaintenance(t.Context(), entry); err != nil {
		t.Fatalf("enter from a follower: %v", err)
	}
	if !nodeInMaintenance(t, node.service, node.id) {
		t.Fatal("the node doesn't see its own maintenance right after entering")
	}
	waitFor(t, "the leader sees the entry", func() bool {
		entries, err := leader.service.NodesInMaintenance()
		return err == nil && entries[node.id].Reason == "disk swap"
	})
	if nodeInMaintenance(t, other.service, other.id) {
		t.Fatal("another node thinks it's in maintenance")
	}

	if err := node.service.EnterMaintenance(t.Context(), entry); !errors.Is(err, clusterModels.ErrNodeAlreadyInMaintenance) {
		t.Fatalf("second enter from a follower = %v, want ErrNodeAlreadyInMaintenance", err)
	}
	if err := other.service.UpdateMaintenance(t.Context(), clusterModels.NodeMaintenanceStateUpdate{NodeID: node.id, State: clusterModels.NodeMaintenanceActive}); err == nil ||
		!strings.Contains(err.Error(), "raft_command_issuer_mismatch") {
		t.Fatalf("another node changing the state = %v, want an issuer mismatch", err)
	}

	if err := other.service.ExitMaintenance(t.Context(), node.id); err != nil {
		t.Fatalf("exit from another node: %v", err)
	}
	waitFor(t, "the node sees the exit", func() bool {
		return !nodeInMaintenance(t, node.service, node.id)
	})
	if err := other.service.ExitMaintenance(t.Context(), node.id); !errors.Is(err, clusterModels.ErrNodeNotInMaintenance) {
		t.Fatalf("exit twice = %v, want ErrNodeNotInMaintenance", err)
	}
}

func nodeInMaintenance(t *testing.T, service *Service, nodeID string) bool {
	t.Helper()
	entries, err := service.NodesInMaintenance()
	if err != nil {
		t.Fatal(err)
	}
	_, ok := entries[nodeID]
	return ok
}

func waitFor(t *testing.T, what string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
