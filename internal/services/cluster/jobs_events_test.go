// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package cluster

import (
	"sync"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	hub "github.com/alchemillahq/sylve/internal/events"
	clusterServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/cluster"
)

func TestStatusFromHealth(t *testing.T) {
	if got := statusFromHealth(true); got != "online" {
		t.Fatalf("expected online, got %q", got)
	}
	if got := statusFromHealth(false); got != "offline" {
		t.Fatalf("expected offline, got %q", got)
	}
}

func TestPreferredHostname(t *testing.T) {
	tests := []struct {
		name string
		cur  curInfo
		want string
	}{
		{"canon wins", curInfo{canonHost: "canon.example.com", rawHost: "10.0.0.1"}, "canon.example.com"},
		{"raw fallback", curInfo{canonHost: "", rawHost: "10.0.0.1"}, "10.0.0.1"},
		{"both empty", curInfo{canonHost: "", rawHost: ""}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := preferredHostname(tt.cur); got != tt.want {
				t.Fatalf("expected %q, got %q", tt.want, got)
			}
		})
	}
}

func TestRaftAddressHost(t *testing.T) {
	tests := []struct {
		addr string
		want string
	}{
		{"192.168.1.1:8180", "192.168.1.1"},
		{"[2001:db8::10]:8180", "2001:db8::10"},
		{"node-1", "node-1"},
		{"", ""},
	}
	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			got := raftAddressHost(tt.addr)
			if got != tt.want {
				t.Fatalf("expected %q, got %q", tt.want, got)
			}
		})
	}
}

func TestPeerURLsBracketIPv6(t *testing.T) {
	for _, test := range []struct{ got, want string }{
		{nodeInfoURL("192.0.2.10", ClusterEmbeddedHTTPSPort), "https://192.0.2.10:8184/api/info/node"},
		{nodeInfoURL("2001:db8::10", ClusterEmbeddedHTTPSPort), "https://[2001:db8::10]:8184/api/info/node"},
		{peerHealthURL("192.0.2.10:8180"), "https://192.0.2.10:8184/api/health/http"},
		{peerHealthURL("[2001:db8::10]:8180"), "https://[2001:db8::10]:8184/api/health/http"},
	} {
		if test.got != test.want {
			t.Errorf("got %q, want %q", test.got, test.want)
		}
	}
}

func TestApplyProbeHysteresis(t *testing.T) {
	db := newClusterServiceTestDB(t)
	s := withFSM(&Service{DB: db})
	s.peerProbeFailureStreak = make(map[string]int)

	if got := s.applyProbeHysteresis("peer-1", "online"); got != "online" {
		t.Fatalf("expected online, got %q", got)
	}
	if got := s.applyProbeHysteresis("peer-2", "offline"); got != "online" {
		t.Fatalf("expected online via hysteresis on first offline, got %q", got)
	}
	if got := s.applyProbeHysteresis("peer-2", "offline"); got != "offline" {
		t.Fatalf("expected offline after threshold (streak=2), got %q", got)
	}
	if got := s.applyProbeHysteresis("peer-2", "online"); got != "online" {
		t.Fatalf("expected online after returning, got %q", got)
	}
}

func TestHasSignificantChange(t *testing.T) {
	cur := curInfo{
		api: "10.0.0.1:8184", canonHost: "host.example.com", healthOK: true,
		sylveVersion: "0.3.1", sylveCommit: "abc1234",
		cpu: 8, cpuUsage: 10.0, memory: 8192, memUsage: 20.0,
		disk: 102400, diskUsage: 30.0, guestIDs: []uint{1, 2},
	}

	ex := clusterModels.ClusterNode{
		Status: "online", API: "10.0.0.1:8184", Hostname: "host.example.com",
		SylveVersion: "0.3.1", SylveCommit: "abc1234",
		CPU: 8, CPUUsage: 10.0, Memory: 8192, MemoryUsage: 20.0,
		Disk: 102400, DiskUsage: 30.0, GuestIDs: []uint{1, 2},
	}

	if hasSignificantChange(cur, ex) {
		t.Fatal("identical should not be significant")
	}

	exOffline := ex
	exOffline.Status = "offline"
	if !hasSignificantChange(cur, exOffline) {
		t.Fatal("status change should be significant")
	}

	exAPI := ex
	exAPI.API = "10.0.0.2:8184"
	if !hasSignificantChange(cur, exAPI) {
		t.Fatal("API change should be significant")
	}

	exHost := ex
	exHost.Hostname = "other.example.com"
	if !hasSignificantChange(cur, exHost) {
		t.Fatal("hostname change should be significant")
	}

	exVersion := ex
	exVersion.SylveVersion = "0.3.0"
	if !hasSignificantChange(cur, exVersion) {
		t.Fatal("version change should be significant")
	}

	exCommit := ex
	exCommit.SylveCommit = "def5678"
	if !hasSignificantChange(cur, exCommit) {
		t.Fatal("commit change should be significant")
	}

	exGuests := ex
	exGuests.GuestIDs = []uint{1, 2, 3}
	if !hasSignificantChange(cur, exGuests) {
		t.Fatal("guest IDs change should be significant")
	}

	exCPU := ex
	exCPU.CPUUsage = 11.1
	if !hasSignificantChange(cur, exCPU) {
		t.Fatal("large CPU usage change should be significant")
	}

	exCPUSmall := ex
	exCPUSmall.CPUUsage = 10.5
	if hasSignificantChange(cur, exCPUSmall) {
		t.Fatal("small CPU usage change should not be significant")
	}
}

func TestEmitLeftPanelRefreshLocal(t *testing.T) {
	db := newClusterServiceTestDB(t)
	service := withFSM(&Service{DB: db})

	ch, unsub := hub.SSE.Subscribe()
	defer unsub()

	done := make(chan hub.Event, 1)
	go func() {
		defer func() { recover() }()
		for evt := range ch {
			done <- evt
			return
		}
	}()

	service.EmitLeftPanelRefreshLocal("test-reason")

	select {
	case evt := <-done:
		if evt.Type != "left-panel-refresh" {
			t.Fatalf("expected left-panel-refresh event, got %q", evt.Type)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for left-panel-refresh event")
	}
}

func TestApplyProbeHysteresisConcurrent(t *testing.T) {
	db := newClusterServiceTestDB(t)
	s := withFSM(&Service{DB: db})
	s.peerProbeFailureStreak = make(map[string]int)

	numPeers := 20
	numGoroutines := 50
	var wg sync.WaitGroup

	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				peerKey := string(rune('A' + (id+j)%numPeers))
				_ = s.applyProbeHysteresis(peerKey, "offline")
				_ = s.applyProbeHysteresis(peerKey, "online")
			}
		}(i)
	}
	wg.Wait()
}

func TestPersistCurrentClusterNodes(t *testing.T) {
	db := newClusterServiceTestDB(t, &clusterModels.ClusterNode{})
	s := withFSM(&Service{DB: db})

	current := map[string]curInfo{
		"node-1": {
			nodeUUID: "node-1", api: "https://node-1:8184",
			canonHost: "node-1.local", healthOK: true, sylveVersion: "0.3.1", sylveCommit: "abc1234",
			cpu: 4, cpuUsage: 25.5, memory: 8192, memUsage: 50.0,
			disk: 100000, diskUsage: 30.0, guestIDs: []uint{1, 2},
		},
		"node-2": {
			nodeUUID: "node-2", api: "https://node-2:8184",
			canonHost: "node-2.local", healthOK: true, sylveVersion: "0.3.1", sylveCommit: "abc1234",
			cpu: 8, cpuUsage: 10.0, memory: 16384, memUsage: 25.0,
			disk: 200000, diskUsage: 15.0, guestIDs: []uint{3},
		},
	}

	changed, err := s.persistCurrentClusterNodes(current)
	if err != nil {
		t.Fatalf("persist returned error: %v", err)
	}
	if !changed {
		t.Fatal("expected changed=true for new nodes")
	}

	changed, err = s.persistCurrentClusterNodes(current)
	if err != nil {
		t.Fatalf("second persist returned error: %v", err)
	}
	if changed {
		t.Fatal("expected changed=false for unchanged nodes")
	}

	updated := current["node-1"]
	updated.sylveVersion = "0.3.2"
	updated.sylveCommit = "def5678"
	updated.protocol = 2
	current["node-1"] = updated
	changed, err = s.persistCurrentClusterNodes(current)
	if err != nil || !changed {
		t.Fatalf("version update: changed=%t error=%v", changed, err)
	}
	var node clusterModels.ClusterNode
	if err := db.Where("node_uuid = ?", "node-1").First(&node).Error; err != nil {
		t.Fatalf("read updated node: %v", err)
	}
	if node.SylveVersion != "0.3.2" {
		t.Fatalf("version = %q, want 0.3.2", node.SylveVersion)
	}
	if node.SylveCommit != "def5678" {
		t.Fatalf("commit = %q, want def5678", node.SylveCommit)
	}
	if node.Protocol != 2 {
		t.Fatalf("protocol = %d, want 2", node.Protocol)
	}
	// A failed node-info call leaves the row alone; liveness belongs to the
	// health check, which retries before marking a node offline.
	offline := current["node-1"]
	offline.healthOK = false
	offline.sylveVersion = ""
	offline.sylveCommit = ""
	offline.protocol = 0
	offline.guestIDs = nil
	current["node-1"] = offline
	changed, err = s.persistCurrentClusterNodes(current)
	if err != nil || changed {
		t.Fatalf("failed info probe: changed=%t error=%v", changed, err)
	}
	if err := db.Where("node_uuid = ?", "node-1").First(&node).Error; err != nil {
		t.Fatalf("read offline node: %v", err)
	}
	if node.Status != nodeStatusOnline {
		t.Fatalf("status after failed info probe = %q, want online", node.Status)
	}
	if node.SylveVersion != "0.3.2" {
		t.Fatalf("offline version = %q, want retained 0.3.2", node.SylveVersion)
	}
	if node.SylveCommit != "def5678" {
		t.Fatalf("offline commit = %q, want retained def5678", node.SylveCommit)
	}
	if node.Protocol != 2 {
		t.Fatalf("offline protocol = %d, want retained 2", node.Protocol)
	}
	if len(node.GuestIDs) != 2 || node.GuestIDs[0] != 1 || node.GuestIDs[1] != 2 {
		t.Fatalf("offline guest IDs = %v, want retained [1 2]", node.GuestIDs)
	}
	empty := updated
	empty.guestIDs = []uint{}
	current["node-1"] = empty
	if changed, err = s.persistCurrentClusterNodes(current); err != nil || !changed {
		t.Fatalf("empty guest update: changed=%t error=%v", changed, err)
	}
	if err := db.Where("node_uuid = ?", "node-1").First(&node).Error; err != nil {
		t.Fatalf("read empty guest update: %v", err)
	}
	if len(node.GuestIDs) != 0 {
		t.Fatalf("online guest IDs = %v, want empty", node.GuestIDs)
	}

	var count int64
	db.Model(&clusterModels.ClusterNode{}).Count(&count)
	if count != 2 {
		t.Fatalf("expected 2 nodes in DB, got %d", count)
	}

	delete(current, "node-2")
	changed, err = s.persistCurrentClusterNodes(current)
	if err != nil {
		t.Fatalf("removal persist returned error: %v", err)
	}
	if !changed {
		t.Fatal("expected changed=true on removal")
	}
	db.Model(&clusterModels.ClusterNode{}).Count(&count)
	if count != 1 {
		t.Fatalf("expected 1 node after removal, got %d", count)
	}
}

func TestMarkClusterNodesSeenStampsOnlyHealthyNodes(t *testing.T) {
	db := newClusterServiceTestDB(t, &clusterModels.ClusterNode{})
	s := withFSM(&Service{DB: db})

	current := map[string]curInfo{
		"node-1": {nodeUUID: "node-1", api: "https://node-1:8184", canonHost: "node-1", healthOK: true},
		"node-2": {nodeUUID: "node-2", api: "https://node-2:8184", canonHost: "node-2", healthOK: true},
	}
	if _, err := s.persistCurrentClusterNodes(current); err != nil {
		t.Fatalf("persist: %v", err)
	}

	first := time.Date(2026, time.March, 1, 10, 0, 0, 0, time.UTC)
	if err := s.markClusterNodesSeen(current, first); err != nil {
		t.Fatalf("first mark: %v", err)
	}

	var before clusterModels.ClusterNode
	if err := db.Where("node_uuid = ?", "node-1").First(&before).Error; err != nil {
		t.Fatalf("read node-1: %v", err)
	}

	down := current["node-1"]
	down.healthOK = false
	current["node-1"] = down
	second := first.Add(time.Minute)
	if err := s.markClusterNodesSeen(current, second); err != nil {
		t.Fatalf("second mark: %v", err)
	}

	var nodes []clusterModels.ClusterNode
	if err := db.Order("node_uuid").Find(&nodes).Error; err != nil {
		t.Fatalf("read nodes: %v", err)
	}
	if nodes[0].LastSeenAt == nil || !nodes[0].LastSeenAt.Equal(first) {
		t.Fatalf("node-1 last seen = %v, want %v", nodes[0].LastSeenAt, first)
	}
	if nodes[1].LastSeenAt == nil || !nodes[1].LastSeenAt.Equal(second) {
		t.Fatalf("node-2 last seen = %v, want %v", nodes[1].LastSeenAt, second)
	}
	if !nodes[0].UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("marking a node seen changed updated_at from %v to %v", before.UpdatedAt, nodes[0].UpdatedAt)
	}
}

func TestSyncClusterHealthKeepsLeaderLastSeen(t *testing.T) {
	db := newClusterServiceTestDB(t, &clusterModels.ClusterNode{})
	s := withFSM(&Service{DB: db, NodeID: "node-1"})

	seen := time.Date(2026, time.March, 1, 10, 0, 0, 0, time.UTC)
	if err := s.SyncClusterHealth([]clusterServiceInterfaces.NodeHealthSync{{
		NodeUUID: "node-2", Status: nodeStatusOffline, LastSeenAt: &seen,
	}}); err != nil {
		t.Fatalf("sync cluster health: %v", err)
	}

	var node clusterModels.ClusterNode
	if err := db.Where("node_uuid = ?", "node-2").First(&node).Error; err != nil {
		t.Fatalf("read synced node: %v", err)
	}
	if node.LastSeenAt == nil || !node.LastSeenAt.Equal(seen) {
		t.Fatalf("last seen = %v, want the leader's %v", node.LastSeenAt, seen)
	}
}

func TestSyncClusterHealthPersistsSylveBuild(t *testing.T) {
	db := newClusterServiceTestDB(t, &clusterModels.ClusterNode{})
	s := withFSM(&Service{DB: db, NodeID: "node-1"})

	err := s.SyncClusterHealth([]clusterServiceInterfaces.NodeHealthSync{{
		NodeUUID: "node-2", SylveVersion: "0.3.1", SylveCommit: "abc1234", Status: nodeStatusOnline, Protocol: 1,
	}})
	if err != nil {
		t.Fatalf("sync cluster health: %v", err)
	}

	var node clusterModels.ClusterNode
	if err := db.Where("node_uuid = ?", "node-2").First(&node).Error; err != nil {
		t.Fatalf("read synced node: %v", err)
	}
	if node.SylveVersion != "0.3.1" {
		t.Fatalf("version = %q, want 0.3.1", node.SylveVersion)
	}
	if node.SylveCommit != "abc1234" {
		t.Fatalf("commit = %q, want abc1234", node.SylveCommit)
	}
	if node.Protocol != 1 {
		t.Fatalf("protocol = %d, want 1", node.Protocol)
	}

	err = s.SyncClusterHealth([]clusterServiceInterfaces.NodeHealthSync{{
		NodeUUID: "node-2", SylveVersion: "0.3.2", SylveCommit: "def5678", Status: nodeStatusOnline, Protocol: 2,
	}})
	if err != nil {
		t.Fatalf("update cluster health: %v", err)
	}
	if err := db.Where("node_uuid = ?", "node-2").First(&node).Error; err != nil {
		t.Fatalf("read updated sync node: %v", err)
	}
	if node.SylveVersion != "0.3.2" {
		t.Fatalf("updated version = %q, want 0.3.2", node.SylveVersion)
	}
	if node.SylveCommit != "def5678" {
		t.Fatalf("updated commit = %q, want def5678", node.SylveCommit)
	}
	if node.Protocol != 2 {
		t.Fatalf("updated protocol = %d, want 2", node.Protocol)
	}
}

func TestFastStatusCheckFollowerKeepsLeaderSyncedSelfStatus(t *testing.T) {
	nodes := setupClusterRaftTestNodes(t, 2, &clusterModels.ClusterNode{})
	leader := waitForClusterRaftLeader(t, nodes, 8*time.Second)

	var follower *clusterRaftTestNode
	for _, node := range nodes {
		if node != leader {
			follower = node
			break
		}
	}
	if follower == nil {
		t.Fatal("follower not found")
	}

	if err := follower.service.SyncClusterHealth([]clusterServiceInterfaces.NodeHealthSync{
		{NodeUUID: leader.id, Status: nodeStatusOnline},
		{NodeUUID: follower.id, Status: nodeStatusOffline},
	}); err != nil {
		t.Fatalf("sync cluster health: %v", err)
	}

	follower.service.FastStatusCheck()

	var self clusterModels.ClusterNode
	if err := follower.service.DB.Where("node_uuid = ?", follower.id).First(&self).Error; err != nil {
		t.Fatalf("read follower health: %v", err)
	}
	if self.Status != nodeStatusOffline {
		t.Fatalf("follower status = %q, want leader-synced %q", self.Status, nodeStatusOffline)
	}
}
