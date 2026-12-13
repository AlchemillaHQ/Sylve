// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterHandlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/alchemillahq/sylve/internal/services/zelta"
	"github.com/gin-gonic/gin"
)

func uintPtr(v uint) *uint { return &v }

func newBackupEventsRouter(cS *cluster.Service, zS *zelta.Service) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/cluster/backups/events", BackupEvents(cS, zS))
	r.GET("/cluster/backups/events/remote", BackupEventsRemote(cS, zS))
	r.GET("/cluster/backups/events/:id", BackupEventByID(cS, zS))
	r.GET("/cluster/backups/events/:id/progress", BackupEventProgressByID(cS, zS))
	return r
}

func TestBackupEventsHandlerGet(t *testing.T) {
	db := newClusterHandlerTestDB(t, &clusterModels.BackupEvent{})
	cS := cluster.NewClusterService(db, nil, nil).(*cluster.Service)
	zS := &zelta.Service{DB: db}
	r := newBackupEventsRouter(cS, zS)

	rr := performJSONRequest(t, r, http.MethodGet, "/cluster/backups/events", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}

	var resp handlerAPIResponse[[]clusterModels.BackupEvent]
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if resp.Status != "success" {
		t.Fatalf("expected success, got %s", resp.Status)
	}
	if len(resp.Data) != 0 {
		t.Fatalf("expected empty list, got %d events", len(resp.Data))
	}

	db.Create(&clusterModels.BackupEvent{ID: 1, JobID: uintPtr(10), Status: "success"})
	db.Create(&clusterModels.BackupEvent{ID: 2, JobID: uintPtr(10), Status: "failed"})
	db.Create(&clusterModels.BackupEvent{ID: 3, JobID: uintPtr(20), Status: "running"})

	rr = performJSONRequest(t, r, http.MethodGet, "/cluster/backups/events", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(resp.Data) != 3 {
		t.Fatalf("expected 3 events, got %d", len(resp.Data))
	}

	rr = performJSONRequest(t, r, http.MethodGet, "/cluster/backups/events?jobId=10", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(resp.Data) != 2 {
		t.Fatalf("expected 2 events for jobId=10, got %d", len(resp.Data))
	}

	rr = performJSONRequest(t, r, http.MethodGet, "/cluster/backups/events?jobId=999", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(resp.Data) != 0 {
		t.Fatalf("expected 0 events for non-existent jobId, got %d", len(resp.Data))
	}

	rr = performJSONRequest(t, r, http.MethodGet, "/cluster/backups/events?limit=2", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(resp.Data) != 2 {
		t.Fatalf("expected 2 events with limit=2, got %d", len(resp.Data))
	}
}

func TestBackupEventsRejectInvalidQueries(t *testing.T) {
	db := newClusterHandlerTestDB(t, &clusterModels.BackupEvent{})
	cS := cluster.NewClusterService(db, nil, nil).(*cluster.Service)
	zS := &zelta.Service{DB: db}
	r := newBackupEventsRouter(cS, zS)

	paths := []string{
		"/cluster/backups/events?limit=0",
		"/cluster/backups/events?limit=501",
		"/cluster/backups/events?limit=nope",
		"/cluster/backups/events?jobId=0",
		"/cluster/backups/events?jobId=9007199254740992",
		"/cluster/backups/events?nodeId=missing&limit=0",
		"/cluster/backups/events/remote?page=0",
		"/cluster/backups/events/remote?size=101",
		"/cluster/backups/events/remote?sort%5B0%5D%5Bfield%5D=createdAt",
		"/cluster/backups/events/remote?sort%5B0%5D%5Bfield%5D=id&sort%5B0%5D%5Bdir%5D=sideways",
		"/cluster/backups/events/remote?sort%5B0%5D%5Bdir%5D=asc",
		"/cluster/backups/events/remote?page=9223372036854775807&size=100",
		"/cluster/backups/events/remote?status=done",
		"/cluster/backups/events/remote?status=",
		"/cluster/backups/events/remote?status=failed,,running",
	}

	for _, path := range paths {
		rr := performJSONRequest(t, r, http.MethodGet, path, nil)
		if rr.Code != http.StatusBadRequest {
			t.Errorf("path %q: expected 400, got %d body=%s", path, rr.Code, rr.Body.String())
		}
	}
}

func TestBackupEventsUnknownNodeReturnsNotFound(t *testing.T) {
	db := newClusterHandlerTestDB(t, &clusterModels.BackupEvent{}, &clusterModels.ClusterNode{})
	r := newBackupEventsRouter(cluster.NewClusterService(db, nil, nil).(*cluster.Service), &zelta.Service{DB: db})

	rr := performJSONRequest(
		t, r, http.MethodGet, "/cluster/backups/events?nodeId=missing-node", nil,
	)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "node_not_found") {
		t.Fatalf("unexpected response: %s", rr.Body.String())
	}
}

func TestBackupEventByIDHandler(t *testing.T) {
	db := newClusterHandlerTestDB(t, &clusterModels.BackupEvent{})
	cS := cluster.NewClusterService(db, nil, nil).(*cluster.Service)
	zS := &zelta.Service{DB: db}
	r := newBackupEventsRouter(cS, zS)

	rr := performJSONRequest(t, r, http.MethodGet, "/cluster/backups/events/1", nil)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for non-existent, got %d: %s", rr.Code, rr.Body.String())
	}

	db.Create(&clusterModels.BackupEvent{ID: 1, JobID: uintPtr(10), Status: "success", Mode: "backup"})

	rr = performJSONRequest(t, r, http.MethodGet, "/cluster/backups/events/1", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp handlerAPIResponse[*clusterModels.BackupEvent]
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if resp.Data == nil || resp.Data.ID != 1 || resp.Data.Status != "success" {
		t.Fatalf("unexpected event data: %+v", resp.Data)
	}
}

func TestBackupEventProgressByIDHandler(t *testing.T) {
	db := newClusterHandlerTestDB(t, &clusterModels.BackupEvent{}, &clusterModels.BackupJob{}, &clusterModels.BackupTarget{})
	cS := cluster.NewClusterService(db, nil, nil).(*cluster.Service)
	zS := &zelta.Service{DB: db}
	r := newBackupEventsRouter(cS, zS)

	rr := performJSONRequest(t, r, http.MethodGet, "/cluster/backups/events/1/progress", nil)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for non-existent, got %d: %s", rr.Code, rr.Body.String())
	}

	outputStr := "syncing: 10.00M\n5.00M sent\n"
	db.Create(&clusterModels.BackupEvent{
		ID: 1, JobID: uintPtr(10), Status: "running", Mode: "backup",
		Output: outputStr,
	})

	rr = performJSONRequest(t, r, http.MethodGet, "/cluster/backups/events/1/progress", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for running event, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp handlerAPIResponse[*zelta.BackupEventProgress]
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if resp.Status != "success" {
		t.Fatalf("expected success, got %s: %+v", resp.Status, resp)
	}
	if resp.Data == nil || resp.Data.Event == nil {
		t.Fatal("expected progress data with event")
	}
	if resp.Data.Event.ID != 1 || resp.Data.Event.Status != "running" {
		t.Fatalf("unexpected event in progress: %+v", resp.Data.Event)
	}
	if resp.Data.TotalBytes == nil || *resp.Data.TotalBytes != 10000000 {
		t.Fatalf("expected total bytes 10000000, got %v", resp.Data.TotalBytes)
	}
	if resp.Data.MovedBytes == nil || *resp.Data.MovedBytes != 5000000 {
		t.Fatalf("expected moved bytes 5000000, got %v", resp.Data.MovedBytes)
	}

	db.Create(&clusterModels.BackupEvent{
		ID: 2, JobID: uintPtr(10), Status: "success", Mode: "backup",
		Output: "syncing: 100.00M\n100.00M sent\n",
	})

	rr = performJSONRequest(t, r, http.MethodGet, "/cluster/backups/events/2/progress", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for completed event, got %d: %s", rr.Code, rr.Body.String())
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if resp.Data.TotalBytes == nil || *resp.Data.TotalBytes != 100000000 {
		t.Fatalf("expected total bytes 100000000, got %v", resp.Data.TotalBytes)
	}

	db.Create(&clusterModels.BackupEvent{
		ID: 3, Status: "running", Mode: "backup",
		Output: "{\"replicationSize\": \"100000000\"}\nbackup_phase: finalizing\n",
	})

	rr = performJSONRequest(t, r, http.MethodGet, "/cluster/backups/events/3/progress", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for finalizing event, got %d: %s", rr.Code, rr.Body.String())
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if resp.Data.Phase != "finalizing" {
		t.Fatalf("expected finalizing phase, got %q", resp.Data.Phase)
	}
	if resp.Data.MovedBytes == nil || *resp.Data.MovedBytes != 100000000 {
		t.Fatalf("expected completed transfer bytes, got %v", resp.Data.MovedBytes)
	}
}

func TestBackupEventsRemoteHandler(t *testing.T) {
	db := newClusterHandlerTestDB(t, &clusterModels.BackupEvent{})
	cS := cluster.NewClusterService(db, nil, nil).(*cluster.Service)
	zS := &zelta.Service{DB: db}
	r := newBackupEventsRouter(cS, zS)

	for i := uint(1); i <= 30; i++ {
		db.Create(&clusterModels.BackupEvent{
			ID: i, JobID: uintPtr(10), Status: "success", Mode: "backup",
		})
	}
	db.Model(&clusterModels.BackupEvent{}).Where("id = ?", 1).Update("source_dataset", "z-last")
	db.Model(&clusterModels.BackupEvent{}).Where("id = ?", 2).Update("source_dataset", "a-first")

	rr := performJSONRequest(t, r, http.MethodGet, "/cluster/backups/events/remote", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var resp handlerAPIResponse[*zelta.BackupEventsResponse]
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if resp.Status != "success" {
		t.Fatalf("expected success, got %s", resp.Status)
	}
	if resp.Data == nil {
		t.Fatal("expected data")
	}
	if resp.Data.LastPage < 1 {
		t.Fatalf("expected lastPage >= 1, got %d", resp.Data.LastPage)
	}
	if len(resp.Data.Data) != 25 {
		t.Fatalf("expected default page size 25, got %d", len(resp.Data.Data))
	}

	rr = performJSONRequest(t, r, http.MethodGet, "/cluster/backups/events/remote?size=5", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(resp.Data.Data) != 5 {
		t.Fatalf("expected page size 5, got %d", len(resp.Data.Data))
	}

	rr = performJSONRequest(t, r, http.MethodGet, "/cluster/backups/events/remote?jobId=10&size=100", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(resp.Data.Data) != 30 {
		t.Fatalf("expected all 30 events for jobId=10, got %d", len(resp.Data.Data))
	}

	rr = performJSONRequest(t, r, http.MethodGet, "/cluster/backups/events/remote?search=success&size=10", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(resp.Data.Data) != 10 {
		t.Fatalf("expected 10 events matching search, got %d", len(resp.Data.Data))
	}

	rr = performJSONRequest(
		t,
		r,
		http.MethodGet,
		"/cluster/backups/events/remote?size=5&sort%5B0%5D%5Bfield%5D=sourceDataset&sort%5B0%5D%5Bdir%5D=desc",
		nil,
	)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for camelCase sort, got %d: %s", rr.Code, rr.Body.String())
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(resp.Data.Data) == 0 || resp.Data.Data[0].SourceDataset != "z-last" {
		t.Fatalf("camelCase sort was not applied: %+v", resp.Data.Data)
	}
}

func TestBackupEventsRemoteStatusFilterAndTotal(t *testing.T) {
	db := newClusterHandlerTestDB(t, &clusterModels.BackupEvent{})
	cS := cluster.NewClusterService(db, nil, nil).(*cluster.Service)
	zS := &zelta.Service{DB: db}
	r := newBackupEventsRouter(cS, zS)

	events := []clusterModels.BackupEvent{
		{ID: 1, Status: "success", Mode: "backup", SourceDataset: "tank/a"},
		{ID: 2, Status: "success", Mode: "backup", SourceDataset: "tank/a"},
		{ID: 3, Status: "success", Mode: "backup", SourceDataset: "tank/b"},
		{ID: 4, Status: "failed", Mode: "backup", SourceDataset: "tank/a", Error: "tank/a unreachable"},
		{ID: 5, Status: "failed", Mode: "backup", SourceDataset: "tank/b"},
		{ID: 6, Status: "running", Mode: "backup", SourceDataset: "tank/c"},
		{ID: 7, Status: "queued", Mode: "restore", SourceDataset: "tank/c"},
	}
	for i := range events {
		if err := db.Create(&events[i]).Error; err != nil {
			t.Fatalf("seed event %d: %v", events[i].ID, err)
		}
	}

	page := func(path string) *zelta.BackupEventsResponse {
		t.Helper()
		rr := performJSONRequest(t, r, http.MethodGet, path, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d: %s", path, rr.Code, rr.Body.String())
		}
		var resp handlerAPIResponse[*zelta.BackupEventsResponse]
		if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
			t.Fatalf("%s: invalid json: %v", path, err)
		}
		if resp.Data == nil {
			t.Fatalf("%s: expected data", path)
		}
		return resp.Data
	}
	statuses := func(data *zelta.BackupEventsResponse) map[string]int {
		counts := map[string]int{}
		for _, event := range data.Data {
			counts[event.Status]++
		}
		return counts
	}

	all := page("/cluster/backups/events/remote")
	if all.Total != 7 || len(all.Data) != 7 || all.LastPage != 1 {
		t.Fatalf("unfiltered: total=%d len=%d lastPage=%d, want 7/7/1", all.Total, len(all.Data), all.LastPage)
	}

	failed := page("/cluster/backups/events/remote?status=failed")
	if failed.Total != 2 || statuses(failed)["failed"] != 2 || len(failed.Data) != 2 {
		t.Fatalf("status=failed: total=%d statuses=%v", failed.Total, statuses(failed))
	}

	active := page("/cluster/backups/events/remote?status=running,%20QUEUED")
	if active.Total != 2 || statuses(active)["running"] != 1 || statuses(active)["queued"] != 1 {
		t.Fatalf("status=running,queued: total=%d statuses=%v", active.Total, statuses(active))
	}

	paged := page("/cluster/backups/events/remote?status=success&size=2")
	if paged.Total != 3 || paged.LastPage != 2 || len(paged.Data) != 2 {
		t.Fatalf("status=success size=2: total=%d lastPage=%d len=%d, want 3/2/2", paged.Total, paged.LastPage, len(paged.Data))
	}

	searched := page("/cluster/backups/events/remote?status=success&search=tank/a")
	if searched.Total != 2 || statuses(searched)["success"] != 2 || len(searched.Data) != 2 {
		t.Fatalf("status=success search=tank/a: total=%d statuses=%v, want only the 2 successes", searched.Total, statuses(searched))
	}
}
