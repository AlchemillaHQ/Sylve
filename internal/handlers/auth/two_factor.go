// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package authHandlers

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/handlers/middleware"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/internal/services/auth"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/gin-gonic/gin"
)

type BeginTOTPEnrollmentRequest struct {
	Password string `json:"password" binding:"required,max=128"`
}

type FinishTOTPEnrollmentRequest struct {
	RequestID string `json:"requestId" binding:"required,uuid"`
	Code      string `json:"code" binding:"required,max=32"`
}

type RegenerateRecoveryCodesRequest struct {
	Code string `json:"code" binding:"required,max=32"`
}

type DisableTwoFactorRequest struct {
	Method string `json:"method" binding:"required,oneof=totp recovery"`
	Code   string `json:"code" binding:"required,max=32"`
}

type RecoveryCodesResponse struct {
	RecoveryCodes []string `json:"recoveryCodes"`
}

func writeTwoFactorError(c *gin.Context, operation string, err error) {
	var rateLimitErr *auth.LoginRateLimitError
	if errors.As(err, &rateLimitErr) {
		c.Header("Retry-After", strconv.Itoa(max(1, int(math.Ceil(rateLimitErr.RetryAfter.Seconds())))))
		writeAuthCodeError(c, http.StatusTooManyRequests, "too_many_attempts")
		return
	}
	if err.Error() == "acl_writes_unavailable" || errors.Is(err, cluster.ErrClusterProtocolOutdated) {
		code := err.Error()
		if code != "acl_writes_unavailable" {
			code = cluster.ProposalErrorCode(err)
		}
		writeAuthCodeError(c, http.StatusServiceUnavailable, code)
		return
	}
	switch err.Error() {
	case "password_incorrect", "invalid_second_factor", "two_factor_not_eligible":
		writeAuthCodeError(c, http.StatusForbidden, err.Error())
	case "two_factor_enrollment_expired":
		writeAuthCodeError(c, http.StatusBadRequest, err.Error())
	case "two_factor_already_enabled", "two_factor_not_enabled":
		writeAuthCodeError(c, http.StatusConflict, err.Error())
	case "user_not_found":
		writeAuthCodeError(c, http.StatusNotFound, err.Error())
	default:
		logger.L.Error().Err(err).Str("operation", operation).Msg("two_factor_operation_failed")
		writeAuthCodeError(c, http.StatusInternalServerError, "internal_server_error")
	}
}

func bindTwoFactorRequest(c *gin.Context, request any) bool {
	if err := c.ShouldBindJSON(request); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			writeAuthCodeError(c, http.StatusRequestEntityTooLarge, "request_body_too_large")
		} else {
			writeAuthCodeError(c, http.StatusBadRequest, "invalid_request_payload")
		}
		return false
	}
	return true
}

// @Summary Get two-factor status
// @Description Two-factor authentication status of the signed-in user
// @Tags Authentication
// @Produce json
// @Security BearerAuth
// @Success 200 {object} internal.APIResponse[auth.TwoFactorStatus] "Success"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 404 {object} internal.APIResponse[any] "Not Found"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /auth/2fa [get]
func TwoFactorStatusHandler(authService *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		setSensitiveAuthResponseHeaders(c)
		status, err := authService.TwoFactorStatus(c.GetUint("UserID"))
		if err != nil {
			writeTwoFactorError(c, "two_factor_status", err)
			return
		}
		c.JSON(http.StatusOK, internal.APIResponse[auth.TwoFactorStatus]{
			Status:  "success",
			Message: "two_factor_status_retrieved",
			Data:    status,
		})
	}
}

// @Summary Begin TOTP enrollment
// @Description Check the signed-in user's password and create a TOTP secret to confirm with a code
// @Tags Authentication
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body BeginTOTPEnrollmentRequest true "Current password"
// @Success 200 {object} internal.APIResponse[auth.TOTPEnrollment] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 409 {object} internal.APIResponse[any] "Conflict"
// @Failure 413 {object} internal.APIResponse[any] "Request Entity Too Large"
// @Failure 429 {object} internal.APIResponse[any] "Too Many Requests"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /auth/2fa/enroll/begin [post]
func BeginTOTPEnrollmentHandler(authService *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		setSensitiveAuthResponseHeaders(c)
		var req BeginTOTPEnrollmentRequest
		if !bindTwoFactorRequest(c, &req) {
			return
		}
		enrollment, err := authService.BeginTOTPEnrollment(c.GetUint("UserID"), req.Password, c.ClientIP())
		if err != nil {
			writeTwoFactorError(c, "begin_totp_enrollment", err)
			return
		}
		c.JSON(http.StatusOK, internal.APIResponse[auth.TOTPEnrollment]{
			Status:  "success",
			Message: "totp_enrollment_started",
			Data:    enrollment,
		})
	}
}

// @Summary Finish TOTP enrollment
// @Description Confirm the pending TOTP secret with a code and turn two-factor authentication on. Returns one-time recovery codes; the user's other sessions are ended.
// @Tags Authentication
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body FinishTOTPEnrollmentRequest true "Enrollment confirmation"
// @Success 200 {object} internal.APIResponse[RecoveryCodesResponse] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 409 {object} internal.APIResponse[any] "Conflict"
// @Failure 413 {object} internal.APIResponse[any] "Request Entity Too Large"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Failure 503 {object} internal.APIResponse[any] "Service Unavailable"
// @Router /auth/2fa/enroll/finish [post]
func FinishTOTPEnrollmentHandler(authService *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		setSensitiveAuthResponseHeaders(c)
		var req FinishTOTPEnrollmentRequest
		if !bindTwoFactorRequest(c, &req) {
			return
		}
		codes, err := authService.FinishTOTPEnrollment(c.GetUint("UserID"), req.RequestID, req.Code, c.GetString("Token"))
		if err != nil {
			writeTwoFactorError(c, "finish_totp_enrollment", err)
			return
		}
		c.JSON(http.StatusOK, internal.APIResponse[RecoveryCodesResponse]{
			Status:  "success",
			Message: "two_factor_enabled",
			Data:    RecoveryCodesResponse{RecoveryCodes: codes},
		})
	}
}

// @Summary Regenerate recovery codes
// @Description Replace the signed-in user's recovery codes after checking a current TOTP code
// @Tags Authentication
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body RegenerateRecoveryCodesRequest true "Current TOTP code"
// @Success 200 {object} internal.APIResponse[RecoveryCodesResponse] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 409 {object} internal.APIResponse[any] "Conflict"
// @Failure 413 {object} internal.APIResponse[any] "Request Entity Too Large"
// @Failure 429 {object} internal.APIResponse[any] "Too Many Requests"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Failure 503 {object} internal.APIResponse[any] "Service Unavailable"
// @Router /auth/2fa/recovery-codes [post]
func RegenerateRecoveryCodesHandler(authService *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		setSensitiveAuthResponseHeaders(c)
		var req RegenerateRecoveryCodesRequest
		if !bindTwoFactorRequest(c, &req) {
			return
		}
		codes, err := authService.RegenerateRecoveryCodes(c.GetUint("UserID"), req.Code, c.ClientIP())
		if err != nil {
			writeTwoFactorError(c, "regenerate_recovery_codes", err)
			return
		}
		c.JSON(http.StatusOK, internal.APIResponse[RecoveryCodesResponse]{
			Status:  "success",
			Message: "recovery_codes_regenerated",
			Data:    RecoveryCodesResponse{RecoveryCodes: codes},
		})
	}
}

// @Summary Disable two-factor authentication
// @Description Turn off two-factor authentication for the signed-in user after checking a TOTP or recovery code; the user's other sessions are ended
// @Tags Authentication
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body DisableTwoFactorRequest true "Current TOTP or recovery code"
// @Success 200 {object} internal.APIResponse[any] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 409 {object} internal.APIResponse[any] "Conflict"
// @Failure 413 {object} internal.APIResponse[any] "Request Entity Too Large"
// @Failure 429 {object} internal.APIResponse[any] "Too Many Requests"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Failure 503 {object} internal.APIResponse[any] "Service Unavailable"
// @Router /auth/2fa/disable [post]
func DisableTwoFactorHandler(authService *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		setSensitiveAuthResponseHeaders(c)
		var req DisableTwoFactorRequest
		if !bindTwoFactorRequest(c, &req) {
			return
		}
		if err := authService.DisableTwoFactor(c.GetUint("UserID"), req.Method, req.Code, c.GetString("Token"), c.ClientIP()); err != nil {
			writeTwoFactorError(c, "disable_two_factor", err)
			return
		}
		c.JSON(http.StatusOK, internal.APIResponse[any]{
			Status:  "success",
			Message: "two_factor_disabled",
		})
	}
}

func callerOwns(c *gin.Context, authService *auth.Service, userID uint) (bool, error) {
	if userID == c.GetUint("UserID") {
		return true, nil
	}
	target, err := authService.GetUserByID(userID)
	if err != nil {
		return false, nil
	}
	caller, err := middleware.RequestPrincipal(c, authService)
	if err != nil {
		return false, err
	}
	return caller.Subject() == auth.PrincipalOf(target).Subject(), nil
}

func twoFactorTarget(c *gin.Context, authService *auth.Service, credential bool) (uint, bool) {
	userID, ok := positiveUserIDParam(c)
	if !ok {
		return 0, false
	}
	self, err := callerOwns(c, authService, userID)
	if err != nil {
		writeAuthCodeError(c, http.StatusUnauthorized, "invalid_credentials")
		return 0, false
	}
	if self {
		writeAuthCodeError(c, http.StatusForbidden, "use_account_settings")
		return 0, false
	}
	if !allowUserChange(c, authService, userID) {
		return 0, false
	}
	if credential && !allowCredentialChange(c, authService, userID) {
		return 0, false
	}
	return userID, true
}

// @Summary Get a user's two-factor status
// @Description Two-factor authentication status of another user, including whether their sign-in is temporarily blocked on this node
// @Tags Authentication
// @Produce json
// @Security BearerAuth
// @Param userId path int true "Positive User ID" minimum(1)
// @Success 200 {object} internal.APIResponse[auth.TwoFactorStatus] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 404 {object} internal.APIResponse[any] "Not Found"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /auth/users/{userId}/2fa [get]
func UserTwoFactorStatusHandler(authService *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		setSensitiveAuthResponseHeaders(c)
		userID, ok := twoFactorTarget(c, authService, false)
		if !ok {
			return
		}
		status, err := authService.TwoFactorStatus(userID)
		if err != nil {
			writeTwoFactorError(c, "user_two_factor_status", err)
			return
		}
		c.JSON(http.StatusOK, internal.APIResponse[auth.TwoFactorStatus]{
			Status:  "success",
			Message: "two_factor_status_retrieved",
			Data:    status,
		})
	}
}

// @Summary Begin TOTP enrollment for a user
// @Description Create a TOTP secret for another user. The caller sees the secret and hands it to the user, then confirms it with a code.
// @Tags Authentication
// @Produce json
// @Security BearerAuth
// @Param userId path int true "Positive User ID" minimum(1)
// @Success 200 {object} internal.APIResponse[auth.TOTPEnrollment] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 404 {object} internal.APIResponse[any] "Not Found"
// @Failure 409 {object} internal.APIResponse[any] "Conflict"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /auth/users/{userId}/2fa/enroll/begin [post]
func BeginUserTOTPEnrollmentHandler(authService *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		setSensitiveAuthResponseHeaders(c)
		userID, ok := twoFactorTarget(c, authService, true)
		if !ok {
			return
		}
		enrollment, err := authService.BeginTOTPEnrollmentFor(userID)
		if err != nil {
			writeTwoFactorError(c, "begin_user_totp_enrollment", err)
			return
		}
		c.JSON(http.StatusOK, internal.APIResponse[auth.TOTPEnrollment]{
			Status:  "success",
			Message: "totp_enrollment_started",
			Data:    enrollment,
		})
	}
}

// @Summary Finish TOTP enrollment for a user
// @Description Confirm another user's pending TOTP secret with a code and turn two-factor authentication on for them. Returns their one-time recovery codes; all of their sessions are ended.
// @Tags Authentication
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param userId path int true "Positive User ID" minimum(1)
// @Param request body FinishTOTPEnrollmentRequest true "Enrollment confirmation"
// @Success 200 {object} internal.APIResponse[RecoveryCodesResponse] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 404 {object} internal.APIResponse[any] "Not Found"
// @Failure 409 {object} internal.APIResponse[any] "Conflict"
// @Failure 413 {object} internal.APIResponse[any] "Request Entity Too Large"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Failure 503 {object} internal.APIResponse[any] "Service Unavailable"
// @Router /auth/users/{userId}/2fa/enroll/finish [post]
func FinishUserTOTPEnrollmentHandler(authService *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		setSensitiveAuthResponseHeaders(c)
		userID, ok := twoFactorTarget(c, authService, true)
		if !ok {
			return
		}
		var req FinishTOTPEnrollmentRequest
		if !bindTwoFactorRequest(c, &req) {
			return
		}
		codes, err := authService.FinishTOTPEnrollment(userID, req.RequestID, req.Code, "")
		if err != nil {
			writeTwoFactorError(c, "finish_user_totp_enrollment", err)
			return
		}
		c.JSON(http.StatusOK, internal.APIResponse[RecoveryCodesResponse]{
			Status:  "success",
			Message: "two_factor_enabled",
			Data:    RecoveryCodesResponse{RecoveryCodes: codes},
		})
	}
}

// @Summary Regenerate a user's recovery codes
// @Description Replace another user's recovery codes. The caller sees the new codes and hands them to the user; the old codes stop working.
// @Tags Authentication
// @Produce json
// @Security BearerAuth
// @Param userId path int true "Positive User ID" minimum(1)
// @Success 200 {object} internal.APIResponse[RecoveryCodesResponse] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 404 {object} internal.APIResponse[any] "Not Found"
// @Failure 409 {object} internal.APIResponse[any] "Conflict"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Failure 503 {object} internal.APIResponse[any] "Service Unavailable"
// @Router /auth/users/{userId}/2fa/recovery-codes [post]
func RegenerateUserRecoveryCodesHandler(authService *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		setSensitiveAuthResponseHeaders(c)
		userID, ok := twoFactorTarget(c, authService, true)
		if !ok {
			return
		}
		codes, err := authService.RegenerateRecoveryCodesFor(userID)
		if err != nil {
			writeTwoFactorError(c, "regenerate_user_recovery_codes", err)
			return
		}
		c.JSON(http.StatusOK, internal.APIResponse[RecoveryCodesResponse]{
			Status:  "success",
			Message: "recovery_codes_regenerated",
			Data:    RecoveryCodesResponse{RecoveryCodes: codes},
		})
	}
}

// @Summary Unlock a user's sign-in
// @Description Clear another user's failed sign-in and two-factor attempts on this node, so they can try again right away
// @Tags Authentication
// @Produce json
// @Security BearerAuth
// @Param userId path int true "Positive User ID" minimum(1)
// @Success 200 {object} internal.APIResponse[any] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 404 {object} internal.APIResponse[any] "Not Found"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Router /auth/users/{userId}/2fa/unlock [post]
func UnlockUserSignInHandler(authService *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		setSensitiveAuthResponseHeaders(c)
		userID, ok := twoFactorTarget(c, authService, false)
		if !ok {
			return
		}
		if err := authService.UnlockSignIn(userID); err != nil {
			writeTwoFactorError(c, "unlock_user_sign_in", err)
			return
		}
		c.JSON(http.StatusOK, internal.APIResponse[any]{
			Status:  "success",
			Message: "sign_in_unlocked",
		})
	}
}

// @Summary Reset a user's two-factor authentication
// @Description Turn off two-factor authentication for another user, for example after a lost device, and end all of their sessions
// @Tags Authentication
// @Produce json
// @Security BearerAuth
// @Param userId path int true "Positive User ID" minimum(1)
// @Success 200 {object} internal.APIResponse[any] "Success"
// @Failure 400 {object} internal.APIResponse[any] "Bad Request"
// @Failure 403 {object} internal.APIResponse[any] "Forbidden"
// @Failure 404 {object} internal.APIResponse[any] "Not Found"
// @Failure 409 {object} internal.APIResponse[any] "Conflict"
// @Failure 500 {object} internal.APIResponse[any] "Internal Server Error"
// @Failure 503 {object} internal.APIResponse[any] "Service Unavailable"
// @Router /auth/users/{userId}/2fa [delete]
func ResetUserTwoFactorHandler(authService *auth.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		setSensitiveAuthResponseHeaders(c)
		userID, ok := twoFactorTarget(c, authService, true)
		if !ok {
			return
		}
		if err := authService.ResetTwoFactor(userID); err != nil {
			writeTwoFactorError(c, "reset_two_factor", err)
			return
		}
		c.JSON(http.StatusOK, internal.APIResponse[any]{
			Status:  "success",
			Message: "two_factor_reset",
		})
	}
}
