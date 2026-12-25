// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/pkg/totp"
	"github.com/alchemillahq/sylve/pkg/utils"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	SecondFactorTOTP     = "totp"
	SecondFactorRecovery = "recovery"

	challengeTypeSecondFactor = "mfa_login"
	challengeTypeTOTPEnroll   = "totp_enroll"
	secondFactorChallengeTTL  = 5 * time.Minute
	totpEnrollmentTTL         = 10 * time.Minute
	maxChallengeAttempts      = 5

	recoveryCodeCount    = clusterModels.MaxRecoveryCodes
	recoveryCodeLength   = 10
	recoveryCodeAlphabet = "abcdefghijklmnopqrstuvwxyz234567"
	totpIssuer           = "Sylve"
)

var (
	errSecondFactorRequired    = errors.New("second_factor_required")
	errInvalidSecondFactor     = errors.New("invalid_second_factor")
	errSecondFactorExpired     = errors.New("second_factor_expired")
	errSecondFactorUnavailable = errors.New("second_factor_unavailable")
	errTwoFactorNotEligible    = errors.New("two_factor_not_eligible")
	errTwoFactorAlreadyEnabled = errors.New("two_factor_already_enabled")
	errTwoFactorNotEnabled     = errors.New("two_factor_not_enabled")
	errTwoFactorEnrollExpired  = errors.New("two_factor_enrollment_expired")
	errPasswordIncorrect       = errors.New("password_incorrect")
	errTwoFactorUserNotFound   = errors.New("user_not_found")
)

type SecondFactorChallenge struct {
	RequestID string    `json:"requestId"`
	Methods   []string  `json:"methods"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type LoginResult struct {
	UserID            uint
	Token             string
	SecondFactor      *SecondFactorChallenge
	RecoveryCodesLeft *int
}

type TwoFactorStatus struct {
	Eligible            bool       `json:"eligible"`
	Enabled             bool       `json:"enabled"`
	SharedAcrossCluster bool       `json:"sharedAcrossCluster"`
	RecoveryCodesLeft   int        `json:"recoveryCodesLeft"`
	SignInBlockedUntil  *time.Time `json:"signInBlockedUntil,omitempty"`
}

type TOTPEnrollment struct {
	RequestID string    `json:"requestId"`
	Secret    string    `json:"secret"`
	URI       string    `json:"uri"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type secondFactorState struct {
	AuthType string `json:"authType"`
	Remember bool   `json:"remember"`
}

type totpEnrollmentState struct {
	Secret string `json:"secret"`
}

func TwoFactorEligible(user models.User) bool {
	return user.Source != clusterModels.UserSourceOIDC && !user.DisablePassword
}

func newRecoveryCodes() ([]string, models.StringList, error) {
	codes := make([]string, recoveryCodeCount)
	hashes := make(models.StringList, recoveryCodeCount)
	random := make([]byte, recoveryCodeLength)
	for i := range codes {
		if _, err := rand.Read(random); err != nil {
			return nil, nil, fmt.Errorf("recovery_code_generation_failed: %w", err)
		}
		raw := make([]byte, recoveryCodeLength)
		for j, b := range random {
			raw[j] = recoveryCodeAlphabet[b&31]
		}
		codes[i] = string(raw[:5]) + "-" + string(raw[5:])
		hashes[i] = hashRecoveryCode(string(raw))
	}
	return codes, hashes, nil
}

func normalizeRecoveryCode(code string) string {
	return strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
}

func hashRecoveryCode(code string) string {
	return utils.SHA256(normalizeRecoveryCode(code), 1)
}

func keepTokenHash(token string) string {
	if strings.TrimSpace(token) == "" {
		return ""
	}
	return models.TokenHash(token)
}

func totpAccountName(username string) string {
	hostname, err := utils.GetSystemHostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		return username
	}
	return username + "@" + strings.TrimSpace(hostname)
}

func secondFactorFailureReason(method string) string {
	if method == SecondFactorRecovery {
		return "recovery_code_mismatch"
	}
	return "totp_mismatch"
}

func matchSecondFactor(user *models.User, method, code string, now time.Time) (int64, string, bool) {
	switch method {
	case SecondFactorTOTP:
		step, ok := totp.Verify(user.TOTP, code, now, user.TOTPLastStep)
		return step, "", ok
	case SecondFactorRecovery:
		normalized := normalizeRecoveryCode(code)
		if len(normalized) != recoveryCodeLength {
			return 0, "", false
		}
		hash := utils.SHA256(normalized, 1)
		matched := false
		for _, stored := range user.RecoveryCodes {
			if subtle.ConstantTimeCompare([]byte(stored), []byte(hash)) == 1 {
				matched = true
			}
		}
		return 0, hash, matched
	}
	return 0, "", false
}

func (s *Service) loadUserRow(userID uint) (models.User, error) {
	var user models.User
	if err := s.DB.First(&user, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return user, errTwoFactorUserNotFound
		}
		return user, fmt.Errorf("user_lookup_failed: %w", err)
	}
	return user, nil
}

func (s *Service) saveAuthChallenge(userID uint, challengeType string, state any, ttl time.Duration) (string, time.Time, error) {
	data, err := json.Marshal(state)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("failed_to_marshal_challenge: %w", err)
	}
	requestID := uuid.NewString()
	expiresAt := time.Now().Add(ttl)
	owner := userID
	if err := s.DB.Create(&models.WebAuthnChallenge{
		RequestID:   requestID,
		UserID:      &owner,
		Type:        challengeType,
		SessionData: data,
		ExpiresAt:   expiresAt,
	}).Error; err != nil {
		return "", time.Time{}, fmt.Errorf("failed_to_store_challenge: %w", err)
	}
	return requestID, expiresAt, nil
}

func (s *Service) loadAuthChallenge(requestID, challengeType string, state any) (*models.WebAuthnChallenge, error) {
	var challenge models.WebAuthnChallenge
	if err := s.DB.Where("request_id = ? AND type = ?", strings.TrimSpace(requestID), challengeType).First(&challenge).Error; err != nil {
		return nil, err
	}
	if challenge.Used || challenge.UserID == nil || challenge.Attempts >= maxChallengeAttempts || !time.Now().Before(challenge.ExpiresAt) {
		return nil, fmt.Errorf("challenge_unusable")
	}
	if err := json.Unmarshal(challenge.SessionData, state); err != nil {
		return nil, fmt.Errorf("invalid_challenge_state: %w", err)
	}
	return &challenge, nil
}

func (s *Service) reserveChallengeAttempt(challengeID uint) (bool, error) {
	result := s.DB.Model(&models.WebAuthnChallenge{}).
		Where("id = ? AND used = ? AND attempts < ?", challengeID, false, maxChallengeAttempts).
		Update("attempts", gorm.Expr("attempts + 1"))
	if result.Error != nil {
		return false, fmt.Errorf("failed_to_count_challenge_attempt: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}

func (s *Service) claimChallenge(challengeID uint) (bool, error) {
	result := s.DB.Model(&models.WebAuthnChallenge{}).
		Where("id = ? AND used = ?", challengeID, false).
		Update("used", true)
	if result.Error != nil {
		return false, fmt.Errorf("failed_to_update_challenge: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}

func (s *Service) saveSecondFactorChallenge(userID uint, authType string, remember bool) (*SecondFactorChallenge, error) {
	requestID, expiresAt, err := s.saveAuthChallenge(userID, challengeTypeSecondFactor,
		secondFactorState{AuthType: authType, Remember: remember}, secondFactorChallengeTTL)
	if err != nil {
		return nil, err
	}
	return &SecondFactorChallenge{
		RequestID: requestID,
		Methods:   []string{SecondFactorTOTP, SecondFactorRecovery},
		ExpiresAt: expiresAt,
	}, nil
}

func (s *Service) commitTOTPStep(userID uint, step int64) (bool, error) {
	result := s.DB.Model(&models.User{}).
		Where("id = ? AND totp_last_step < ?", userID, step).
		Update("totp_last_step", step)
	if result.Error != nil {
		return false, fmt.Errorf("failed_to_record_totp_step: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}

func (s *Service) setMFA(userID uint, current, secret string, codes models.StringList, keepHash string) error {
	s.mfaMu.Lock()
	defer s.mfaMu.Unlock()

	user, err := s.loadUserRow(userID)
	if err != nil {
		return err
	}
	if user.TOTP != current {
		if current == "" {
			return errTwoFactorAlreadyEnabled
		}
		return errTwoFactorNotEnabled
	}
	if user.Shared {
		return s.propose(context.Background(), "sylve_user_mfa", "set", clusterModels.SylveUserMFASet{
			Username:      user.Username,
			TOTPSecret:    secret,
			RecoveryCodes: codes,
			KeepTokenHash: keepHash,
		})
	}
	return s.DB.Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{"totp": secret, "recovery_codes": codes}
		if user.TOTP != secret {
			updates["totp_last_step"] = 0
			if err := clusterModels.RevokeUserTokensExceptTx(tx, user.ID, keepHash); err != nil {
				return err
			}
		}
		return tx.Model(&models.User{}).Where("id = ?", user.ID).Updates(updates).Error
	})
}

func (s *Service) clearMFA(userID uint, keepHash string) error {
	s.mfaMu.Lock()
	defer s.mfaMu.Unlock()

	user, err := s.loadUserRow(userID)
	if err != nil {
		return err
	}
	if user.Shared {
		return s.propose(context.Background(), "sylve_user_mfa", "clear", clusterModels.SylveUserMFAClear{
			Username:      user.Username,
			KeepTokenHash: keepHash,
		})
	}
	return s.DB.Transaction(func(tx *gorm.DB) error {
		if err := clusterModels.RevokeUserTokensExceptTx(tx, user.ID, keepHash); err != nil {
			return err
		}
		return tx.Model(&models.User{}).Where("id = ?", user.ID).Updates(map[string]any{
			"totp":           "",
			"recovery_codes": models.StringList{},
			"totp_last_step": 0,
		}).Error
	})
}

func (s *Service) useRecoveryCode(userID uint, codeHash string) (int, error) {
	s.mfaMu.Lock()
	defer s.mfaMu.Unlock()

	user, err := s.loadUserRow(userID)
	if err != nil {
		return 0, err
	}
	if user.Shared {
		if err := s.propose(context.Background(), "sylve_user_mfa", "use_recovery_code", clusterModels.SylveUserRecoveryCodeUse{
			Username: user.Username,
			CodeHash: codeHash,
		}); err != nil {
			return 0, err
		}
		updated, err := s.loadUserRow(userID)
		if err != nil {
			return 0, err
		}
		return len(updated.RecoveryCodes), nil
	}
	index := slices.Index(user.RecoveryCodes, codeHash)
	if index < 0 {
		return 0, clusterModels.ErrRecoveryCodeNotFound
	}
	remaining := models.StringList(slices.Delete(slices.Clone(user.RecoveryCodes), index, index+1))
	result := s.DB.Model(&models.User{}).
		Where("id = ? AND recovery_codes = ?", userID, user.RecoveryCodes).
		Update("recovery_codes", remaining)
	if result.Error != nil {
		return 0, fmt.Errorf("failed_to_use_recovery_code: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return 0, clusterModels.ErrRecoveryCodeNotFound
	}
	return len(remaining), nil
}

func (s *Service) secondFactorRefusal(user *models.User, authType string) error {
	if authType == AuthTypeSylvePasskey {
		return s.passkeySignInRefusal(user)
	}
	return s.sessionRefusal(user, authType)
}

func (s *Service) FinishSecondFactor(requestID, method, code, remoteIP string) (LoginResult, error) {
	var state secondFactorState
	challenge, err := s.loadAuthChallenge(requestID, challengeTypeSecondFactor, &state)
	if err != nil {
		return LoginResult{}, errSecondFactorExpired
	}
	user, err := s.loadUserRow(*challenge.UserID)
	if err != nil {
		return LoginResult{}, errSecondFactorExpired
	}
	username := user.Username

	if err := s.secondFactorRefusal(&user, state.AuthType); err != nil {
		s.logLoginFailure(remoteIP, username, state.AuthType, err.Error(), loginAttempt{}, nil)
		return LoginResult{}, err
	}
	if user.TOTP == "" {
		return LoginResult{}, errSecondFactorExpired
	}
	reserved, err := s.reserveChallengeAttempt(challenge.ID)
	if err != nil {
		return LoginResult{}, err
	}
	if !reserved {
		return LoginResult{}, errSecondFactorExpired
	}

	step, codeHash, err := s.checkSecondFactor(&user, method, code, remoteIP, state.AuthType)
	if err != nil {
		return LoginResult{}, err
	}

	result := LoginResult{UserID: user.ID}
	switch method {
	case SecondFactorTOTP:
		committed, err := s.commitTOTPStep(user.ID, step)
		if err != nil {
			return LoginResult{}, err
		}
		if !committed {
			attempt := s.recordLoginFailure(username, true)
			s.logLoginFailure(remoteIP, username, state.AuthType, "totp_reused", attempt, nil)
			return LoginResult{}, errInvalidSecondFactor
		}
	case SecondFactorRecovery:
		left, err := s.useRecoveryCode(user.ID, codeHash)
		if errors.Is(err, clusterModels.ErrRecoveryCodeNotFound) {
			attempt := s.recordLoginFailure(username, true)
			s.logLoginFailure(remoteIP, username, state.AuthType, "recovery_code_reused", attempt, nil)
			return LoginResult{}, errInvalidSecondFactor
		}
		if err != nil {
			logger.L.Error().Err(err).Uint("user_id", user.ID).Msg("recovery_code_use_failed")
			return LoginResult{}, errSecondFactorUnavailable
		}
		result.RecoveryCodesLeft = &left
		logger.L.Warn().
			Str("remote_ip", remoteIP).
			Str("username", username).
			Uint("user_id", user.ID).
			Int("recovery_codes_left", left).
			Msg("recovery_code_used")
	}
	claimed, err := s.claimChallenge(challenge.ID)
	if err != nil {
		return LoginResult{}, err
	}
	if !claimed {
		return LoginResult{}, errSecondFactorExpired
	}

	token, err := s.issueJWT(user, state.AuthType, state.Remember)
	if err != nil {
		s.logLoginFailure(remoteIP, username, state.AuthType, "jwt_issue_failed", loginAttempt{}, err)
		return LoginResult{}, err
	}
	s.resetLoginAttempts(username)

	logger.L.Info().
		Str("remote_ip", remoteIP).
		Str("username", username).
		Str("auth_type", state.AuthType).
		Str("second_factor", method).
		Uint("user_id", user.ID).
		Msg("authentication_succeeded")

	result.Token = token
	return result, nil
}

func (s *Service) checkSecondFactor(user *models.User, method, code, remoteIP, purpose string) (int64, string, error) {
	var step int64
	var codeHash string
	s.loginMu.Lock()
	attempt, blocked := s.loginBlockedLocked(user.Username, true)
	matched := false
	if blocked == nil {
		step, codeHash, matched = matchSecondFactor(user, method, code, time.Now())
		if !matched {
			attempt = s.recordLoginFailureLocked(user.Username, true)
		}
	}
	s.loginMu.Unlock()

	if blocked != nil {
		s.logLoginFailure(remoteIP, user.Username, purpose, "rate_limited", attempt, nil)
		return 0, "", blocked
	}
	if !matched {
		s.logLoginFailure(remoteIP, user.Username, purpose, secondFactorFailureReason(method), attempt, nil)
		return 0, "", errInvalidSecondFactor
	}
	return step, codeHash, nil
}

func (s *Service) confirmSecondFactor(user *models.User, method, code, remoteIP, purpose string) error {
	step, _, err := s.checkSecondFactor(user, method, code, remoteIP, purpose)
	if err != nil || method != SecondFactorTOTP {
		return err
	}
	committed, err := s.commitTOTPStep(user.ID, step)
	if err != nil {
		return err
	}
	if !committed {
		attempt := s.recordLoginFailure(user.Username, true)
		s.logLoginFailure(remoteIP, user.Username, purpose, "totp_reused", attempt, nil)
		return errInvalidSecondFactor
	}
	return nil
}

func (s *Service) reauthenticate(user *models.User, password, remoteIP, purpose string) error {
	release, err := s.claimLogin(user.Username, remoteIP, purpose)
	if err != nil {
		return err
	}
	defer release()

	if attempt, blocked := s.checkLoginBlocked(user.Username, false); blocked != nil {
		s.logLoginFailure(remoteIP, user.Username, purpose, "rate_limited", attempt, nil)
		return blocked
	}
	valid, reason, err := s.verifySylvePassword(user, password)
	if err != nil || !valid {
		attempt := s.recordFailedLogin(user.Username)
		s.logLoginFailure(remoteIP, user.Username, purpose, reason, attempt, err)
		return errPasswordIncorrect
	}
	return nil
}

func (s *Service) signInBlockedUntil(username string) *time.Time {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	now := time.Now()
	attempt := s.loginAttempts[username]
	if attempt == nil {
		return nil
	}
	var until time.Time
	if now.Before(attempt.blockedUntil) {
		until = attempt.blockedUntil
	}
	if attempt.factorWindowOpen(now) && attempt.factorFailures >= maxSecondFactorFailures {
		if end := attempt.factorWindowStart.Add(secondFactorFailureWindow); end.After(until) {
			until = end
		}
	}
	if until.IsZero() {
		return nil
	}
	return &until
}

func (s *Service) TwoFactorStatus(userID uint) (TwoFactorStatus, error) {
	user, err := s.loadUserRow(userID)
	if err != nil {
		return TwoFactorStatus{}, err
	}
	return TwoFactorStatus{
		Eligible:            TwoFactorEligible(user),
		Enabled:             user.TOTP != "",
		SharedAcrossCluster: user.Shared,
		RecoveryCodesLeft:   len(user.RecoveryCodes),
		SignInBlockedUntil:  s.signInBlockedUntil(user.Username),
	}, nil
}

func (s *Service) enrollableUser(userID uint) (models.User, error) {
	user, err := s.loadUserRow(userID)
	if err != nil {
		return user, err
	}
	if !TwoFactorEligible(user) {
		return user, errTwoFactorNotEligible
	}
	if user.TOTP != "" {
		return user, errTwoFactorAlreadyEnabled
	}
	return user, nil
}

func (s *Service) BeginTOTPEnrollment(userID uint, password, remoteIP string) (TOTPEnrollment, error) {
	user, err := s.enrollableUser(userID)
	if err != nil {
		return TOTPEnrollment{}, err
	}
	if err := s.reauthenticate(&user, password, remoteIP, "two_factor_enroll"); err != nil {
		return TOTPEnrollment{}, err
	}
	return s.startEnrollment(user)
}

func (s *Service) BeginTOTPEnrollmentFor(userID uint) (TOTPEnrollment, error) {
	user, err := s.enrollableUser(userID)
	if err != nil {
		return TOTPEnrollment{}, err
	}
	return s.startEnrollment(user)
}

func (s *Service) startEnrollment(user models.User) (TOTPEnrollment, error) {
	secret, err := totp.NewSecret()
	if err != nil {
		return TOTPEnrollment{}, err
	}
	if err := s.DB.Where("user_id = ? AND type = ?", user.ID, challengeTypeTOTPEnroll).
		Delete(&models.WebAuthnChallenge{}).Error; err != nil {
		return TOTPEnrollment{}, fmt.Errorf("failed_to_clear_pending_enrollment: %w", err)
	}
	requestID, expiresAt, err := s.saveAuthChallenge(user.ID, challengeTypeTOTPEnroll,
		totpEnrollmentState{Secret: secret}, totpEnrollmentTTL)
	if err != nil {
		return TOTPEnrollment{}, err
	}

	return TOTPEnrollment{
		RequestID: requestID,
		Secret:    secret,
		URI:       totp.URI(totpIssuer, totpAccountName(user.Username), secret),
		ExpiresAt: expiresAt,
	}, nil
}

func (s *Service) FinishTOTPEnrollment(userID uint, requestID, code, currentToken string) ([]string, error) {
	var state totpEnrollmentState
	challenge, err := s.loadAuthChallenge(requestID, challengeTypeTOTPEnroll, &state)
	if err != nil || *challenge.UserID != userID {
		return nil, errTwoFactorEnrollExpired
	}
	user, err := s.loadUserRow(userID)
	if err != nil {
		return nil, err
	}
	if !TwoFactorEligible(user) {
		return nil, errTwoFactorNotEligible
	}
	if user.TOTP != "" {
		return nil, errTwoFactorAlreadyEnabled
	}

	reserved, err := s.reserveChallengeAttempt(challenge.ID)
	if err != nil {
		return nil, err
	}
	if !reserved {
		return nil, errTwoFactorEnrollExpired
	}
	step, ok := totp.Verify(state.Secret, code, time.Now(), 0)
	if !ok {
		return nil, errInvalidSecondFactor
	}
	claimed, err := s.claimChallenge(challenge.ID)
	if err != nil {
		return nil, err
	}
	if !claimed {
		return nil, errTwoFactorEnrollExpired
	}

	codes, hashes, err := newRecoveryCodes()
	if err != nil {
		return nil, err
	}
	if err := s.setMFA(user.ID, "", state.Secret, hashes, keepTokenHash(currentToken)); err != nil {
		return nil, err
	}
	if _, err := s.commitTOTPStep(user.ID, step); err != nil {
		logger.L.Warn().Err(err).Uint("user_id", user.ID).Msg("failed_to_record_enrollment_totp_step")
	}

	logger.L.Info().Uint("user_id", user.ID).Str("username", user.Username).Msg("two_factor_enabled")
	return codes, nil
}

func (s *Service) RegenerateRecoveryCodes(userID uint, code, remoteIP string) ([]string, error) {
	user, err := s.loadUserRow(userID)
	if err != nil {
		return nil, err
	}
	if user.TOTP == "" {
		return nil, errTwoFactorNotEnabled
	}
	if err := s.confirmSecondFactor(&user, SecondFactorTOTP, code, remoteIP, "two_factor_recovery_codes"); err != nil {
		return nil, err
	}
	return s.replaceRecoveryCodes(user)
}

func (s *Service) RegenerateRecoveryCodesFor(userID uint) ([]string, error) {
	user, err := s.loadUserRow(userID)
	if err != nil {
		return nil, err
	}
	if user.TOTP == "" {
		return nil, errTwoFactorNotEnabled
	}
	return s.replaceRecoveryCodes(user)
}

func (s *Service) replaceRecoveryCodes(user models.User) ([]string, error) {
	codes, hashes, err := newRecoveryCodes()
	if err != nil {
		return nil, err
	}
	if err := s.setMFA(user.ID, user.TOTP, user.TOTP, hashes, ""); err != nil {
		return nil, err
	}

	logger.L.Info().Uint("user_id", user.ID).Str("username", user.Username).Msg("recovery_codes_regenerated")
	return codes, nil
}

func (s *Service) UnlockSignIn(userID uint) error {
	user, err := s.loadUserRow(userID)
	if err != nil {
		return err
	}
	s.resetLoginAttempts(user.Username)
	logger.L.Warn().Uint("user_id", user.ID).Str("username", user.Username).Msg("sign_in_unlocked")
	return nil
}

func (s *Service) DisableTwoFactor(userID uint, method, code, currentToken, remoteIP string) error {
	user, err := s.loadUserRow(userID)
	if err != nil {
		return err
	}
	if user.TOTP == "" {
		return errTwoFactorNotEnabled
	}
	if err := s.confirmSecondFactor(&user, method, code, remoteIP, "two_factor_disable"); err != nil {
		return err
	}
	if err := s.clearMFA(user.ID, keepTokenHash(currentToken)); err != nil {
		return err
	}

	logger.L.Info().Uint("user_id", user.ID).Str("username", user.Username).Msg("two_factor_disabled")
	return nil
}

func (s *Service) ResetTwoFactor(userID uint) error {
	user, err := s.loadUserRow(userID)
	if err != nil {
		return err
	}
	if user.TOTP == "" {
		return errTwoFactorNotEnabled
	}
	if err := s.clearMFA(user.ID, ""); err != nil {
		return err
	}

	logger.L.Warn().Uint("user_id", user.ID).Str("username", user.Username).Msg("two_factor_reset")
	return nil
}
