// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package systemHandlers

import (
	"errors"
	"net/http"
	"testing"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/db/models"
	"github.com/alchemillahq/sylve/internal/handlers/middleware"
	"github.com/alchemillahq/sylve/internal/services/system"
	"github.com/alchemillahq/sylve/internal/testutil"
	"github.com/gin-gonic/gin"
)

func restorePassthroughHandlerOperations(t *testing.T) {
	t.Helper()
	oldAdd := addPPTDeviceOperation
	oldImport := importPPTDeviceOperation
	oldRemove := removePPTDeviceOperation
	t.Cleanup(func() {
		addPPTDeviceOperation = oldAdd
		importPPTDeviceOperation = oldImport
		removePPTDeviceOperation = oldRemove
	})
}

func TestPassthroughErrorStatusAndCode(t *testing.T) {
	tests := []struct {
		err        error
		wantStatus int
		wantCode   string
	}{
		{system.ErrInvalidPassthroughDevice, http.StatusBadRequest, "invalid_passthrough_device"},
		{system.ErrUnsupportedPassthroughDomain, http.StatusBadRequest, "unsupported_passthrough_domain"},
		{system.ErrPassthroughDeviceNotFound, http.StatusNotFound, "passthrough_device_not_found"},
		{system.ErrPassthroughDeviceAlreadyAdded, http.StatusConflict, "passthrough_device_already_managed"},
		{system.ErrPassthroughDeviceNeedsImport, http.StatusConflict, "passthrough_device_requires_import"},
		{system.ErrPassthroughDeviceNotAttached, http.StatusConflict, "passthrough_device_not_attached"},
		{system.ErrPassthroughDeviceInUse, http.StatusConflict, "passthrough_device_in_use"},
		{system.ErrPassthroughDeviceNotPrepared, http.StatusNotFound, "passthrough_device_not_prepared"},
		{errors.New("failure"), http.StatusInternalServerError, "passthrough_operation_failed"},
	}

	for _, test := range tests {
		if status := passthroughErrorStatus(test.err); status != test.wantStatus {
			t.Errorf("error %v status = %d; want %d", test.err, status, test.wantStatus)
		}
		if code := system.PassthroughErrorCode(test.err); code != test.wantCode {
			t.Errorf("error %v code = %q; want %q", test.err, code, test.wantCode)
		}
	}
}

func TestAddPPTDeviceReturnsCreatedMapping(t *testing.T) {
	restorePassthroughHandlerOperations(t)
	addPPTDeviceOperation = func(*system.Service, string, string) (*models.PassedThroughIDs, error) {
		return &models.PassedThroughIDs{ID: 7, Domain: 0, DeviceID: "1/2/3", OldDriver: "xhci"}, nil
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/system/ppt-devices", AddPPTDevice(&system.Service{}))
	response := testutil.PerformJSONRequest(
		t,
		router,
		http.MethodPost,
		"/system/ppt-devices",
		[]byte(`{"domain":"0","deviceId":"1/2/3"}`),
	)
	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d; want %d; body = %s", response.Code, http.StatusCreated, response.Body.String())
	}

	body := testutil.DecodeJSONResponse[internal.APIResponse[models.PassedThroughIDs]](t, response)
	if body.Message != "device_added" || body.Data.ID != 7 || body.Data.DeviceID != "1/2/3" {
		t.Fatalf("unexpected response: %+v", body)
	}
}

func TestPassthroughRequestBodyLimit(t *testing.T) {
	restorePassthroughHandlerOperations(t)
	called := false
	addPPTDeviceOperation = func(*system.Service, string, string) (*models.PassedThroughIDs, error) {
		called = true
		return nil, nil
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(middleware.LimitRequestBody(32))
	router.POST("/system/ppt-devices", AddPPTDevice(&system.Service{}))
	response := testutil.PerformJSONRequest(
		t,
		router,
		http.MethodPost,
		"/system/ppt-devices",
		[]byte(`{"domain":"0","deviceId":"1/2/3","padding":"xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"}`),
	)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d; want %d; body = %s", response.Code, http.StatusRequestEntityTooLarge, response.Body.String())
	}
	if called {
		t.Fatal("service operation ran for an oversized request")
	}
}

func TestRemovePPTDeviceReturnsRebootWarning(t *testing.T) {
	restorePassthroughHandlerOperations(t)
	removePPTDeviceOperation = func(*system.Service, uint) (bool, error) {
		return true, nil
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.DELETE("/system/ppt-devices/:id", RemovePPTDevice(&system.Service{}))
	response := testutil.PerformJSONRequest(t, router, http.MethodDelete, "/system/ppt-devices/7", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d; want %d; body = %s", response.Code, http.StatusOK, response.Body.String())
	}

	body := testutil.DecodeJSONResponse[internal.APIResponse[RemovePassthroughDeviceResponse]](t, response)
	if body.Message != "device_removed_reboot_required" || !body.Data.RebootRequired {
		t.Fatalf("unexpected response: %+v", body)
	}
}

func restorePreparedPassthroughOperations(t *testing.T) {
	t.Helper()
	oldList := listPreparedPPTDevicesOperation
	oldCancel := cancelPreparedPPTDeviceOperation
	oldRemove := removePPTDeviceOperation
	t.Cleanup(func() {
		listPreparedPPTDevicesOperation = oldList
		cancelPreparedPPTDeviceOperation = oldCancel
		removePPTDeviceOperation = oldRemove
	})
}

func preparedPassthroughRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/system/ppt-devices/prepared", ListPreparedPPTDevices(&system.Service{}))
	router.DELETE("/system/ppt-devices/prepared", CancelPreparedPPTDevice(&system.Service{}))
	router.DELETE("/system/ppt-devices/:id", RemovePPTDevice(&system.Service{}))
	return router
}

func TestPreparedPassthroughRoutesListCancelAndKeepRemoveByID(t *testing.T) {
	restorePreparedPassthroughOperations(t)
	cancelled := ""
	removed := uint(0)
	listPreparedPPTDevicesOperation = func(*system.Service) ([]string, error) {
		return []string{"1/0/0"}, nil
	}
	cancelPreparedPPTDeviceOperation = func(_ *system.Service, deviceID string) error {
		cancelled = deviceID
		return nil
	}
	removePPTDeviceOperation = func(_ *system.Service, id uint) (bool, error) {
		removed = id
		return false, nil
	}
	router := preparedPassthroughRouter()

	list := testutil.PerformJSONRequest(t, router, http.MethodGet, "/system/ppt-devices/prepared", nil)
	if list.Code != http.StatusOK {
		t.Fatalf("list status = %d; body = %s", list.Code, list.Body.String())
	}
	listed := testutil.DecodeJSONResponse[internal.APIResponse[[]string]](t, list)
	if len(listed.Data) != 1 || listed.Data[0] != "1/0/0" {
		t.Fatalf("listed = %v; want [1/0/0]", listed.Data)
	}

	cancel := testutil.PerformJSONRequest(t, router, http.MethodDelete, "/system/ppt-devices/prepared?deviceID=1%2F0%2F0", nil)
	if cancel.Code != http.StatusOK || cancelled != "1/0/0" || removed != 0 {
		t.Fatalf("cancel status = %d, cancelled = %q, removed = %d; body = %s", cancel.Code, cancelled, removed, cancel.Body.String())
	}
	if body := testutil.DecodeJSONResponse[internal.APIResponse[any]](t, cancel); body.Message != "device_prepare_cancelled" {
		t.Fatalf("cancel message = %q", body.Message)
	}

	remove := testutil.PerformJSONRequest(t, router, http.MethodDelete, "/system/ppt-devices/7", nil)
	if remove.Code != http.StatusOK || removed != 7 {
		t.Fatalf("remove status = %d, removed = %d; body = %s", remove.Code, removed, remove.Body.String())
	}
}

func TestCancelPreparedPPTDeviceMapsErrors(t *testing.T) {
	restorePreparedPassthroughOperations(t)
	tests := []struct {
		err        error
		wantStatus int
		wantCode   string
	}{
		{system.ErrPassthroughDeviceNotPrepared, http.StatusNotFound, "passthrough_device_not_prepared"},
		{system.ErrPassthroughDeviceAlreadyAdded, http.StatusConflict, "passthrough_device_already_managed"},
		{system.ErrInvalidPassthroughDevice, http.StatusBadRequest, "invalid_passthrough_device"},
		{errors.New("disk full"), http.StatusInternalServerError, "passthrough_operation_failed"},
	}
	for _, test := range tests {
		cancelPreparedPPTDeviceOperation = func(*system.Service, string) error {
			return test.err
		}
		response := testutil.PerformJSONRequest(t, preparedPassthroughRouter(), http.MethodDelete, "/system/ppt-devices/prepared?deviceID=1%2F0%2F0", nil)
		if response.Code != test.wantStatus {
			t.Fatalf("%v: status = %d; want %d", test.err, response.Code, test.wantStatus)
		}
		body := testutil.DecodeJSONResponse[internal.APIResponse[any]](t, response)
		if body.Error != test.wantCode || body.Message != "device_prepare_cancel_failed" {
			t.Fatalf("%v: error = %q, message = %q", test.err, body.Error, body.Message)
		}
	}
}

func TestListPreparedPPTDevicesHidesFailureDetails(t *testing.T) {
	restorePreparedPassthroughOperations(t)
	listPreparedPPTDevicesOperation = func(*system.Service) ([]string, error) {
		return nil, errors.New("open /boot/loader.conf: permission denied")
	}
	response := testutil.PerformJSONRequest(t, preparedPassthroughRouter(), http.MethodGet, "/system/ppt-devices/prepared", nil)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d; want 500", response.Code)
	}
	body := testutil.DecodeJSONResponse[internal.APIResponse[any]](t, response)
	if body.Error != "prepared_devices_list_failed" {
		t.Fatalf("error = %q; want prepared_devices_list_failed", body.Error)
	}
}
