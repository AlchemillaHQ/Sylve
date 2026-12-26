// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package systemHandlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/alchemillahq/sylve/internal/services/power"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type powerStub struct {
	started     []string
	blockers    []power.Blocker
	startErr    error
	cancelErr   error
	decision    string
	allowed     func(string, uint) bool
	history     string
	exitErr     error
	exitNode    string
	exitAllowed func(string) bool
	request     power.StartRequest
}

func (*powerStub) Status(context.Context) (power.Status, error) {
	return power.Status{Supported: true, Console: power.ConsoleInfo{Script: power.RCScriptCurrent}}, nil
}

func (*powerStub) PreflightWith(_ context.Context, req power.PreflightRequest) (power.Preflight, error) {
	return power.Preflight{Action: req.Action, Maintenance: req.Maintenance, Supported: true}, nil
}

func (s *powerStub) StartWith(_ context.Context, req power.StartRequest) (power.Operation, error) {
	if len(s.blockers) > 0 {
		return power.Operation{}, &power.BlockedError{Blockers: s.blockers}
	}
	if s.startErr != nil {
		return power.Operation{}, s.startErr
	}
	switch req.Action {
	case models.PowerActionReboot, models.PowerActionPoweroff, models.PowerActionMaintenance:
	default:
		return power.Operation{}, power.ErrInvalidAction
	}
	for _, guest := range req.Placements {
		if guest.Plan == models.PowerGuestPlanMigrate && req.CanMigrate != nil && !req.CanMigrate(guest.GuestType, guest.GuestID) {
			return power.Operation{}, fmt.Errorf("%w: %s %d", power.ErrMigrationNotAllowed, guest.GuestType, guest.GuestID)
		}
	}
	s.started = append(s.started, req.Action+":"+req.Source+":"+req.RequestedBy)
	s.request = req
	return power.Operation{PowerOperation: models.PowerOperation{ID: 7, Action: req.Action, Maintenance: req.Maintenance, Reason: req.Reason}}, nil
}

func (*powerStub) Get(_ context.Context, id uint) (power.Operation, error) {
	if id == 404 {
		return power.Operation{}, gorm.ErrRecordNotFound
	}
	return power.Operation{PowerOperation: models.PowerOperation{ID: id}}, nil
}

func (s *powerStub) History(_ context.Context, page, size int, field, dir string) (power.HistoryPage, error) {
	s.history = fmt.Sprintf("%d/%d/%s/%s", page, size, field, dir)
	return power.HistoryPage{LastPage: 3, Data: []models.PowerOperation{{ID: 9, Action: models.PowerActionReboot}}}, nil
}

func (*powerStub) ForceStop(uint) error { return nil }

func (s *powerStub) Cancel(uint) error { return s.cancelErr }

func (s *powerStub) Resume(_ uint, decision string) error {
	if decision != power.DecisionRetry && decision != power.DecisionSkip && decision != power.DecisionAbort {
		return power.ErrInvalidDecision
	}
	s.decision = decision
	return nil
}

func (s *powerStub) StartGuests(_ context.Context, _ uint, _ string, allowed func(string, uint) bool) ([]power.StartedGuest, error) {
	s.allowed = allowed
	return []power.StartedGuest{}, nil
}

func (s *powerStub) ExitMaintenanceFor(_ context.Context, node, _ string, allowed func(string) bool) error {
	s.exitNode, s.exitAllowed = node, allowed
	return s.exitErr
}

func powerRouter(stub *powerStub) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("Username", "alice") })
	RegisterPowerRoutes(router.Group("/power"), stub, nil)
	return router
}

func powerRequest(router *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(response, request)
	return response
}

func TestPowerStartAndBlockers(t *testing.T) {
	stub := &powerStub{}
	router := powerRouter(stub)

	response := powerRequest(router, http.MethodPost, "/power/operations", `{"action":"reboot"}`)
	if response.Code != http.StatusAccepted || response.Header().Get("Location") != "operations/7" {
		t.Fatalf("start: %d %v %s", response.Code, response.Header(), response.Body)
	}
	if len(stub.started) != 1 || stub.started[0] != "reboot:user:alice" {
		t.Fatalf("started = %v", stub.started)
	}

	stub.blockers = []power.Blocker{{Kind: power.BlockerMigrationActive, Message: "Migration of VM 101 is in progress"}}
	response = powerRequest(router, http.MethodPost, "/power/operations", `{"action":"poweroff"}`)
	var body struct {
		Message string `json:"message"`
		Data    struct {
			Blockers []power.Blocker `json:"blockers"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusConflict || body.Message != "power_operation_blocked" || len(body.Data.Blockers) != 1 {
		t.Fatalf("blocked: %d %s", response.Code, response.Body)
	}
}

func TestPowerRequestValidation(t *testing.T) {
	stub := &powerStub{}
	router := powerRouter(stub)
	for _, test := range []struct {
		method, path, body string
		status             int
		code               string
	}{
		{http.MethodPost, "/power/operations", `{"action":"drain"}`, http.StatusBadRequest, "invalid_power_action"},
		{http.MethodPost, "/power/operations", `{`, http.StatusBadRequest, "invalid_power_action"},
		{http.MethodPost, "/power/preflight", `{"action":"drain"}`, http.StatusBadRequest, "invalid_power_action"},
		{http.MethodGet, "/power/operations/abc", ``, http.StatusBadRequest, "invalid_power_operation_id"},
		{http.MethodGet, "/power/operations/404", ``, http.StatusNotFound, "power_operation_not_found"},
		{http.MethodPost, "/power/operations/7/resume", `{"decision":"explode"}`, http.StatusBadRequest, "invalid_power_decision"},
	} {
		response := powerRequest(router, test.method, test.path, test.body)
		if response.Code != test.status || !strings.Contains(response.Body.String(), `"message":"`+test.code+`"`) {
			t.Fatalf("%s %s %s: %d %s", test.method, test.path, test.body, response.Code, response.Body)
		}
	}
	if len(stub.started) != 0 {
		t.Fatalf("invalid requests started %v", stub.started)
	}
}

func TestPowerOperationActions(t *testing.T) {
	stub := &powerStub{cancelErr: power.ErrNotCancellable}
	router := powerRouter(stub)
	if response := powerRequest(router, http.MethodPost, "/power/operations/7/cancel", ``); response.Code != http.StatusConflict {
		t.Fatalf("cancel after host command: %d %s", response.Code, response.Body)
	}
	if response := powerRequest(router, http.MethodPost, "/power/operations/7/resume", `{"decision":"skip"}`); response.Code != http.StatusAccepted || stub.decision != "skip" {
		t.Fatalf("resume: %d %s, decision %q", response.Code, response.Body, stub.decision)
	}
	if response := powerRequest(router, http.MethodPost, "/power/operations/7/force-stop", ``); response.Code != http.StatusAccepted {
		t.Fatalf("force-stop: %d %s", response.Code, response.Body)
	}
	if response := powerRequest(router, http.MethodPost, "/power/operations/7/start-guests", ``); response.Code != http.StatusAccepted || stub.allowed == nil {
		t.Fatalf("start-guests: %d %s", response.Code, response.Body)
	}
	if stub.allowed("vm-template", 1) {
		t.Fatal("start-guests allowed a template")
	}
	if response := powerRequest(router, http.MethodGet, "/power", ``); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"script":"current"`) {
		t.Fatalf("status: %d %s", response.Code, response.Body)
	}
}

func TestPowerHistoryPaging(t *testing.T) {
	stub := &powerStub{}
	router := powerRouter(stub)

	response := powerRequest(router, http.MethodGet, "/power/operations?page=2&size=25&sort%5B0%5D%5Bfield%5D=finishedAt&sort%5B0%5D%5Bdir%5D=asc", ``)
	if response.Code != http.StatusOK || stub.history != "2/25/finishedAt/asc" {
		t.Fatalf("paged: %d %s, history %q", response.Code, response.Body, stub.history)
	}
	if !strings.Contains(response.Body.String(), `"last_page":3`) || !strings.Contains(response.Body.String(), `"id":9`) {
		t.Fatalf("body: %s", response.Body)
	}
	if powerRequest(router, http.MethodGet, "/power/operations", ``); stub.history != "1/100//" {
		t.Fatalf("defaults: %q", stub.history)
	}
}

func TestMaintenanceRoutes(t *testing.T) {
	stub := &powerStub{}
	router := powerRouter(stub)

	response := powerRequest(router, http.MethodPost, "/power/maintenance/enter", `{"reason":"disk swap"}`)
	if response.Code != http.StatusAccepted || response.Header().Get("Location") != "operations/7" {
		t.Fatalf("enter: %d %s", response.Code, response.Body)
	}
	if stub.request.Action != models.PowerActionMaintenance || stub.request.Reason != "disk swap" || stub.request.RequestedBy != "alice" {
		t.Fatalf("enter request = %+v", stub.request)
	}
	if response := powerRequest(router, http.MethodPost, "/power/maintenance/enter", ""); response.Code != http.StatusAccepted || stub.request.Reason != "" {
		t.Fatalf("enter without a body: %d %s", response.Code, response.Body)
	}
	if response := powerRequest(router, http.MethodPost, "/power/maintenance/enter", `{"reason":`); response.Code != http.StatusBadRequest {
		t.Fatalf("broken body: %d %s", response.Code, response.Body)
	}

	var body struct {
		Message string `json:"message"`
	}
	for _, test := range []struct {
		err     error
		status  int
		message string
	}{
		{clusterModels.ErrNodeAlreadyInMaintenance, http.StatusConflict, "node_already_in_maintenance"},
		{fmt.Errorf("fsm_apply_failed: handler: %w", clusterModels.ErrNodeAlreadyInMaintenance), http.StatusConflict, "node_already_in_maintenance"},
		{clusterModels.ErrMaintenanceNeedsCluster, http.StatusConflict, "maintenance_requires_cluster"},
		{power.ErrMaintenanceReasonTooLong, http.StatusBadRequest, "maintenance_reason_too_long"},
		{fmt.Errorf("%w: node node-b speaks 3, the command needs 4", cluster.ErrClusterProtocolOutdated), http.StatusConflict, "cluster_protocol_outdated"},
		{fmt.Errorf("%w: vm-101 can't be migrated", power.ErrInvalidPlacement), http.StatusBadRequest, "invalid_power_guest_plan"},
		{fmt.Errorf("%w: vm-101", power.ErrMigrationNotAllowed), http.StatusForbidden, "power_migration_not_permitted"},
	} {
		stub.startErr = test.err
		response := powerRequest(router, http.MethodPost, "/power/maintenance/enter", `{}`)
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if response.Code != test.status || body.Message != test.message {
			t.Fatalf("%v: %d %s", test.err, response.Code, response.Body)
		}
	}
	stub.startErr = nil

	if response := powerRequest(router, http.MethodPost, "/power/maintenance/exit", ""); response.Code != http.StatusOK {
		t.Fatalf("exit: %d %s", response.Code, response.Body)
	}
	stub.exitErr = clusterModels.ErrNodeNotInMaintenance
	if response := powerRequest(router, http.MethodPost, "/power/maintenance/exit", ""); response.Code != http.StatusConflict {
		t.Fatalf("exit when not in maintenance: %d %s", response.Code, response.Body)
	}
}

func TestPowerStartWithMaintenancePlan(t *testing.T) {
	stub := &powerStub{}
	router := powerRouter(stub)

	response := powerRequest(router, http.MethodPost, "/power/operations", `{"action":"reboot","maintenance":true,"exitAfterBoot":true,"reason":"kernel",`+
		`"guests":[{"guestType":"vm","guestId":101,"plan":"migrate","targetNodeId":"node-b","targetPools":{"tank":"fast"}},{"guestType":"jail","guestId":5,"plan":"stop"}]}`)
	if response.Code != http.StatusAccepted {
		t.Fatalf("start: %d %s", response.Code, response.Body)
	}
	req := stub.request
	if req.Action != models.PowerActionReboot || !req.Maintenance || !req.ExitAfterBoot || req.Reason != "kernel" || len(req.Placements) != 2 {
		t.Fatalf("request = %+v", req)
	}
	if !reflect.DeepEqual(req.Placements[0], power.GuestPlacement{
		GuestType: "vm", GuestID: 101, Plan: models.PowerGuestPlanMigrate, TargetNodeID: "node-b", TargetPools: map[string]string{"tank": "fast"},
	}) {
		t.Fatalf("placement = %+v", req.Placements[0])
	}
	if req.CanMigrate == nil || !req.CanMigrate("vm", 101) {
		t.Fatal("migrations need a permission check, and RBAC is off here")
	}

	stub.request = power.StartRequest{}
	if response := powerRequest(router, http.MethodPost, "/power/operations", `{"action":"maintenance","guests":[{"guestType":"jail","guestId":5,"plan":"stop"}]}`); response.Code != http.StatusAccepted {
		t.Fatalf("maintenance: %d %s", response.Code, response.Body)
	}
	if stub.request.CanMigrate != nil {
		t.Fatal("no migrations, so no permission check")
	}
	if response := powerRequest(router, http.MethodPost, "/power/preflight", `{"action":"maintenance"}`); response.Code != http.StatusOK ||
		!strings.Contains(response.Body.String(), `"action":"maintenance"`) {
		t.Fatalf("preflight: %d %s", response.Code, response.Body)
	}
}

func TestMaintenanceExitForAnotherNode(t *testing.T) {
	stub := &powerStub{}
	router := powerRouter(stub)
	if response := powerRequest(router, http.MethodPost, "/power/maintenance/exit", `{"nodeId":"node-b"}`); response.Code != http.StatusOK {
		t.Fatalf("exit for node-b: %d %s", response.Code, response.Body)
	}
	if stub.exitNode != "node-b" || stub.exitAllowed == nil || !stub.exitAllowed("node-b") {
		t.Fatalf("exit node %q, permission check set %v", stub.exitNode, stub.exitAllowed != nil)
	}
	if powerRequest(router, http.MethodPost, "/power/maintenance/exit", ""); stub.exitNode != "" || stub.exitAllowed != nil {
		t.Fatalf("local exit: node %q, permission check set %v", stub.exitNode, stub.exitAllowed != nil)
	}
	if response := powerRequest(router, http.MethodPost, "/power/maintenance/exit", `{"nodeId":`); response.Code != http.StatusBadRequest {
		t.Fatalf("broken body: %d %s", response.Code, response.Body)
	}
	var body struct {
		Message string `json:"message"`
	}
	for _, test := range []struct {
		err     error
		status  int
		message string
	}{
		{fmt.Errorf("%w: apollo", power.ErrMaintenanceNodeUnknown), http.StatusNotFound, "cluster_node_not_found"},
		{fmt.Errorf("%w: hera is online", power.ErrMaintenanceNodeOnline), http.StatusConflict, "maintenance_exit_node_online"},
		{power.ErrMaintenanceExitNotPermitted, http.StatusForbidden, "maintenance_exit_not_permitted"},
		{power.ErrInProgress, http.StatusConflict, power.ErrInProgress.Error()},
	} {
		stub.exitErr = test.err
		response := powerRequest(router, http.MethodPost, "/power/maintenance/exit", `{"nodeId":"node-b"}`)
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if response.Code != test.status || body.Message != test.message {
			t.Fatalf("%v: %d %s", test.err, response.Code, response.Body)
		}
	}
}
