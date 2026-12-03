// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package networkHandlers

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	"github.com/alchemillahq/sylve/internal/handlers/middleware"
	networkService "github.com/alchemillahq/sylve/internal/services/network"
	"github.com/alchemillahq/sylve/internal/testutil"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func setupDHCPRangeHandlerRouter(t *testing.T, bodyLimit int64) (*gin.Engine, *gorm.DB) {
	t.Helper()
	db := newNetworkHandlerTestDB(t,
		&networkModels.Object{},
		&networkModels.ObjectEntry{},
		&networkModels.StandardSwitch{},
		&networkModels.NetworkPort{},
		&networkModels.ManualSwitch{},
		&networkModels.DHCPConfig{},
		&networkModels.DHCPRange{},
		&networkModels.DHCPStaticLease{},
	)
	config := networkModels.DHCPConfig{DNSServers: []string{}, Domain: "lan", ExpandHosts: true}
	if err := db.Create(&config).Error; err != nil {
		t.Fatalf("seed DHCP config: %v", err)
	}

	svc := &networkService.Service{DB: db, TelemetryDB: db}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	ranges := router.Group("/network/dhcp/range")
	if bodyLimit > 0 {
		ranges.Use(middleware.LimitRequestBody(bodyLimit))
	}
	ranges.GET("", GetDHCPRanges(svc))
	ranges.POST("", CreateDHCPRange(svc))
	ranges.PUT("/:id", ModifyDHCPRange(svc))
	ranges.DELETE("/:id", DeleteDHCPRange(svc))
	return router, db
}

func TestGetDHCPRangesReturnsConcreteCollection(t *testing.T) {
	router, _ := setupDHCPRangeHandlerRouter(t, networkService.MaxRequestBodyBytes)
	recorder := performNetworkJSONRequest(t, router, http.MethodGet, "/network/dhcp/range", nil)
	response := testutil.DecodeJSONResponse[dhcpConfigHandlerResponse](t, recorder)
	if recorder.Code != http.StatusOK || response.Status != "success" || response.Message != "dhcp_ranges_retrieved" {
		t.Fatalf("unexpected GET response: status=%d response=%+v", recorder.Code, response)
	}

	var ranges []networkModels.DHCPRange
	if err := json.Unmarshal(response.Data, &ranges); err != nil || ranges == nil {
		t.Fatalf("expected concrete range collection, ranges=%#v error=%v", ranges, err)
	}
}

func TestDHCPRangeHandlersReturnStableValidationAndResourceErrors(t *testing.T) {
	router, db := setupDHCPRangeHandlerRouter(t, networkService.MaxRequestBodyBytes)
	unconfigured := networkModels.StandardSwitch{Name: "unconfigured", BridgeName: "bridge1"}
	if err := db.Create(&unconfigured).Error; err != nil {
		t.Fatalf("seed standard switch: %v", err)
	}

	tests := []struct {
		name       string
		method     string
		path       string
		body       []byte
		wantStatus int
		wantCode   string
	}{
		{name: "invalid path ID", method: http.MethodDelete, path: "/network/dhcp/range/not-a-number", wantStatus: http.StatusBadRequest, wantCode: "invalid_dhcp_range_id"},
		{name: "missing expiry", method: http.MethodPost, path: "/network/dhcp/range", body: []byte(`{"type":"ipv4","startIp":"192.0.2.10","endIp":"192.0.2.20","standardSwitch":1}`), wantStatus: http.StatusBadRequest, wantCode: "invalid_dhcp_range_request"},
		{name: "missing switch", method: http.MethodPost, path: "/network/dhcp/range", body: []byte(`{"type":"ipv4","startIp":"192.0.2.10","endIp":"192.0.2.20","standardSwitch":999,"expiry":0}`), wantStatus: http.StatusNotFound, wantCode: "dhcp_standard_switch_not_found"},
		{name: "unconfigured switch", method: http.MethodPost, path: "/network/dhcp/range", body: []byte(`{"type":"ipv4","startIp":"192.0.2.10","endIp":"192.0.2.20","standardSwitch":` + strconvUint(unconfigured.ID) + `,"expiry":0}`), wantStatus: http.StatusConflict, wantCode: "dhcp_switch_not_enabled"},
		{name: "missing range", method: http.MethodDelete, path: "/network/dhcp/range/999", wantStatus: http.StatusNotFound, wantCode: "dhcp_range_not_found"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := performNetworkJSONRequest(t, router, test.method, test.path, test.body)
			response := testutil.DecodeJSONResponse[dhcpConfigHandlerResponse](t, recorder)
			if recorder.Code != test.wantStatus || response.Error != test.wantCode {
				t.Fatalf("status=%d response=%+v", recorder.Code, response)
			}
			if strings.Contains(recorder.Body.String(), "record not found") {
				t.Fatalf("response leaked database detail: %s", recorder.Body.String())
			}
		})
	}
}

func TestModifyDHCPRangeUsesPathIDAndAllowsNoChange(t *testing.T) {
	router, db := setupDHCPRangeHandlerRouter(t, networkService.MaxRequestBodyBytes)
	standard := networkModels.StandardSwitch{Name: "configured", BridgeName: "bridge0"}
	if err := db.Create(&standard).Error; err != nil {
		t.Fatalf("seed standard switch: %v", err)
	}
	var config networkModels.DHCPConfig
	if err := db.First(&config).Error; err != nil {
		t.Fatalf("load DHCP config: %v", err)
	}
	if err := db.Model(&config).Association("StandardSwitches").Append(&standard); err != nil {
		t.Fatalf("associate standard switch: %v", err)
	}
	rangeModel := networkModels.DHCPRange{
		Type:             "ipv4",
		StartIP:          "192.0.2.10",
		EndIP:            "192.0.2.20",
		StandardSwitchID: &standard.ID,
		Expiry:           0,
	}
	if err := db.Create(&rangeModel).Error; err != nil {
		t.Fatalf("seed DHCP range: %v", err)
	}

	body := []byte(`{"id":999,"type":"ipv4","startIp":"192.0.2.10","endIp":"192.0.2.20","standardSwitch":` + strconvUint(standard.ID) + `,"expiry":0}`)
	recorder := performNetworkJSONRequest(t, router, http.MethodPut, "/network/dhcp/range/"+strconvUint(rangeModel.ID), body)
	response := testutil.DecodeJSONResponse[dhcpConfigHandlerResponse](t, recorder)
	if recorder.Code != http.StatusOK || response.Status != "success" || response.Message != "dhcp_range_modified" {
		t.Fatalf("unexpected no-change update response: status=%d response=%+v", recorder.Code, response)
	}
	if err := db.First(&rangeModel, rangeModel.ID).Error; err != nil || rangeModel.ID == 999 {
		t.Fatalf("path ID was not authoritative: range=%#v error=%v", rangeModel, err)
	}
}

func TestCreateDHCPRangeRejectsOversizedJSON(t *testing.T) {
	const limit = 128
	router, _ := setupDHCPRangeHandlerRouter(t, limit)
	body := []byte(`{"type":"ipv4","startIp":"` + strings.Repeat("1", limit) + `"}`)
	recorder := performNetworkJSONRequest(t, router, http.MethodPost, "/network/dhcp/range", body)
	response := testutil.DecodeJSONResponse[dhcpConfigHandlerResponse](t, recorder)
	if recorder.Code != http.StatusRequestEntityTooLarge || response.Error != "dhcp_range_request_too_large" {
		t.Fatalf("expected stable 413 response: status=%d response=%+v", recorder.Code, response)
	}
}

func strconvUint(value uint) string {
	return strconv.FormatUint(uint64(value), 10)
}

func TestDHCPRangeHandlerReportsConfigConflictsWithTheirCode(t *testing.T) {
	router, db := setupDHCPRangeHandlerRouter(t, networkService.MaxRequestBodyBytes)
	sw := networkModels.ManualSwitch{Name: "owned", Bridge: "sylc01234567890"}
	if err := db.Create(&sw).Error; err != nil {
		t.Fatal(err)
	}
	var config networkModels.DHCPConfig
	if err := db.First(&config).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&config).Association("ManualSwitches").Append(&sw); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"type": "ipv4", "startIp": "10.77.0.10", "endIp": "10.77.0.20", "manualSwitch": sw.ID, "expiry": 3600})
	recorder := performNetworkJSONRequest(t, router, http.MethodPost, "/network/dhcp/range", body)
	response := testutil.DecodeJSONResponse[dhcpConfigHandlerResponse](t, recorder)
	if recorder.Code != http.StatusConflict || response.Error != "dhcp_container_bridge_reserved" {
		t.Fatalf("status=%d response=%+v, want 409 dhcp_container_bridge_reserved", recorder.Code, response)
	}
}
