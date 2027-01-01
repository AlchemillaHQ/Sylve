// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/alchemillahq/sylve/internal/config"
	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	serviceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/pkg/system"
	"github.com/alchemillahq/sylve/pkg/utils"

	"github.com/golang-jwt/jwt/v4"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var _ serviceInterfaces.AuthServiceInterface = (*Service)(nil)

const (
	// MaxRequestBodyBytes bounds JSON request bodies handled by the authentication API.
	MaxRequestBodyBytes int64 = 1 * 1024 * 1024

	maxLoginAttempts   = 5
	loginBlockDuration = 15 * time.Minute

	maxSecondFactorFailures   = 20
	secondFactorFailureWindow = 24 * time.Hour
)

type loginAttempt struct {
	count             int
	blockedUntil      time.Time
	lastAttempt       time.Time
	factorFailures    int
	factorWindowStart time.Time
}

func (a *loginAttempt) stale(now time.Time) bool {
	return !a.lastAttempt.IsZero() && now.Sub(a.lastAttempt) >= loginBlockDuration &&
		(a.blockedUntil.IsZero() || !now.Before(a.blockedUntil))
}

func (a *loginAttempt) factorWindowOpen(now time.Time) bool {
	return a.factorFailures > 0 && now.Before(a.factorWindowStart.Add(secondFactorFailureWindow))
}

// LoginRateLimitError reports how long a blocked login should wait before retrying.
type LoginRateLimitError struct {
	RetryAfter time.Duration
}

func (e *LoginRateLimitError) Error() string {
	return "too_many_attempts"
}

type Service struct {
	DB                    *gorm.DB
	passwordHasher        passwordHasher
	loginMu               sync.Mutex
	loginAttempts         map[string]*loginAttempt
	loginInFlight         sync.Map
	clusterIdentityMu     sync.RWMutex
	clusterIssuerVerifier func(string) (ClusterIssuerMembership, error)
	rbacActive            atomic.Bool
	proposeMu             sync.RWMutex
	proposer              Proposer
	oidcMu                sync.Mutex
	oidcProviders         map[string]*oidcProvider
	downloadTicketsMu     sync.Mutex
	downloadTickets       map[string]downloadTicket
	loginFailureReporter  func(remoteIP, reason string)
	mfaMu                 sync.Mutex
}

func (s *Service) SetLoginFailureReporter(report func(remoteIP, reason string)) {
	s.loginFailureReporter = report
}

type ClusterIssuerMembership struct {
	Suffrage string
}

type passwordHasher interface {
	Hash(password string) (string, error)
	Verify(password, encodedHash string) bool
}

type JWT struct {
	jwt.RegisteredClaims
	CustomClaims serviceInterfaces.CustomClaims `json:"custom_claims"`
}

type ScopedJWT struct {
	jwt.RegisteredClaims
	Scope        string                         `json:"scope"`
	CustomClaims serviceInterfaces.CustomClaims `json:"custom_claims"`
}

const (
	ClusterInternalAuthType = "internal-cluster"
	AuthTypeSylvePasskey    = "sylve-passkey"
	AuthTypeOIDC            = "oidc"
	ClusterKeyHeader        = "X-Cluster-Key"
	ClusterCallerNode       = "node"
	ClusterCallerUser       = "user"
	ProxyUserHeader         = "X-Sylve-Proxy-User"
)

type ProxiedUser = serviceInterfaces.ProxiedUser

func ParseProxiedUser(value string) (ProxiedUser, error) {
	var user ProxiedUser
	if err := json.Unmarshal([]byte(value), &user); err != nil || strings.TrimSpace(user.Username) == "" {
		return ProxiedUser{}, fmt.Errorf("invalid_proxy_user")
	}
	switch user.AuthType {
	case "sylve", "pam", AuthTypeSylvePasskey:
		if user.Realm == "" || user.Realm == RealmPAM || user.Realm == RealmSylve {
			return user, nil
		}
	case AuthTypeOIDC:
		if validRealmName(user.Realm) {
			return user, nil
		}
	}
	return ProxiedUser{}, fmt.Errorf("invalid_proxy_user")
}

func (s *Service) ProxiedUser(userID uint, authType string) (ProxiedUser, error) {
	var user models.User
	if err := s.DB.First(&user, userID).Error; err != nil {
		return ProxiedUser{}, fmt.Errorf("failed_to_load_proxy_user: %w", err)
	}
	if _, err := s.loginRefusal(&user); user.Locked || err != nil {
		return ProxiedUser{}, fmt.Errorf("proxy_user_not_authorized")
	}
	switch authType {
	case "sylve":
		if user.DisablePassword {
			return ProxiedUser{}, fmt.Errorf("proxy_user_not_authorized")
		}
	case "pam":
		if !config.IsPAMEnabled() {
			return ProxiedUser{}, fmt.Errorf("proxy_user_not_authorized")
		}
	case AuthTypeSylvePasskey:
	case AuthTypeOIDC:
		if !s.realmEnabled(PrincipalOf(&user).Realm) {
			return ProxiedUser{}, fmt.Errorf("proxy_user_not_authorized")
		}
	default:
		return ProxiedUser{}, fmt.Errorf("proxy_auth_type_not_supported")
	}
	principal := PrincipalOf(&user)
	return ProxiedUser{Username: principal.Username, AuthType: authType, Realm: principal.Realm}, nil
}

func LocalOwner(userID uint) string {
	return fmt.Sprintf("user:%d", userID)
}

func ProxiedOwner(originNode string, user ProxiedUser) string {
	name := user.Username
	if user.AuthType == AuthTypeOIDC {
		name += "@" + user.Realm
	}
	return "node:" + originNode + ":" + user.AuthType + ":" + name
}

func NewAuthService(db *gorm.DB) serviceInterfaces.AuthServiceInterface {
	return newAuthService(db, utils.BcryptPasswordHasher{})
}

func newAuthService(db *gorm.DB, hasher passwordHasher) *Service {
	return &Service{
		DB:             db,
		passwordHasher: hasher,
		loginAttempts:  make(map[string]*loginAttempt),
		oidcProviders:  make(map[string]*oidcProvider),
	}
}

func (s *Service) SetClusterIssuerVerifier(verifier func(string) (ClusterIssuerMembership, error)) {
	s.clusterIdentityMu.Lock()
	s.clusterIssuerVerifier = verifier
	s.clusterIdentityMu.Unlock()
}

// A member must be a voter to act for an admin or make an intra-cluster call,
// except a nonvoter asking for its own removal.
func (s *Service) AuthorizeClusterPeer(nodeID, caller, method, path string) error {
	s.clusterIdentityMu.RLock()
	verifier := s.clusterIssuerVerifier
	s.clusterIdentityMu.RUnlock()
	if verifier == nil {
		return fmt.Errorf("cluster_peer_verifier_unavailable")
	}
	membership, err := verifier(nodeID)
	if err != nil {
		return fmt.Errorf("cluster_peer_not_current: %w", err)
	}
	suffrage := strings.ToLower(strings.TrimSpace(membership.Suffrage))
	switch {
	case suffrage == "voter":
		return nil
	case caller == ClusterCallerNode && !strings.HasPrefix(path, "/api/intra-cluster/"):
		return nil
	case caller == ClusterCallerNode && (suffrage == "nonvoter" || suffrage == "staging") &&
		method == http.MethodPost && path == "/api/intra-cluster/leader/remove-peer":
		return nil
	default:
		return fmt.Errorf("cluster_peer_not_voter")
	}
}

func (s *Service) GetJWTSecret() (string, error) {
	var secret models.SystemSecrets

	if err := s.DB.Where("name = ?", "JWTSecret").First(&secret).Error; err != nil {
		return "", fmt.Errorf("jwt_secret_not_found")
	}

	return secret.Data, nil
}

func (s *Service) getTokenExpiry(remember bool) time.Time {
	if remember {
		return time.Now().Add(7 * 24 * time.Hour)
	}

	return time.Now().Add(24 * time.Hour)
}

func (s *Service) issueJWT(user models.User, authType string, remember bool) (string, error) {
	return s.issueJWTUntil(user, authType, s.getTokenExpiry(remember))
}

func (s *Service) issueJWTUntil(user models.User, authType string, expiry time.Time) (string, error) {
	data := JWT{
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expiry),
			ID:        uuid.NewString(),
		},
		CustomClaims: serviceInterfaces.CustomClaims{
			UserID:   user.ID,
			Username: user.Username,
			AuthType: authType,
		},
	}

	secret, err := s.GetJWTSecret()
	if err != nil {
		return "", fmt.Errorf("jwt_secret_not_found")
	}

	token, err := (jwt.NewWithClaims(jwt.SigningMethodHS256, data)).SignedString([]byte(secret))
	if err != nil {
		return "", fmt.Errorf("jwt_signing_failed")
	}

	tokenRecord := models.Token{
		Token:    token,
		AuthType: authType,
		UserID:   user.ID,
		Expiry:   expiry,
	}

	if err = s.DB.Create(&tokenRecord).Error; err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed: tokens.token") {
			if updateErr := s.DB.Model(&tokenRecord).
				Where("token = ?", tokenRecord.Token).
				Updates(models.Token{UserID: tokenRecord.UserID}).Error; updateErr != nil {
				return "", fmt.Errorf("token_update_failed: %v", updateErr)
			}
		} else {
			return "", fmt.Errorf("token_save_failed: %v", err)
		}
	}

	return token, nil
}

var authenticateHostPassword = (*Service).AuthenticatePAM

// A PAM user's password is the host's while PAM sign-in is on. While it's off, the Sylve-side hash
// stands in, but not once the host has locked, expired or removed the account.
func (s *Service) verifySylvePassword(user *models.User, password string) (bool, string, error) {
	if user.Source != "pam" {
		return s.passwordHasher.Verify(password, user.Password), "password_mismatch", nil
	}
	if config.IsPAMEnabled() {
		valid, err := authenticateHostPassword(s, user.Username, password)
		return valid, "credentials_rejected", err
	}
	if !s.passwordHasher.Verify(password, user.Password) {
		return false, "password_mismatch", nil
	}
	usable, err := system.UnixUserUsable(user.Username)
	return usable, "host_account_unusable", err
}

func (s *Service) CreateJWT(username, password, authType string, remember bool, remoteIP string) (uint, string, error) {
	result, err := s.BeginLogin(username, password, authType, remember, remoteIP)
	if err != nil {
		return 0, "", err
	}
	if result.SecondFactor != nil {
		return 0, "", errSecondFactorRequired
	}
	return result.UserID, result.Token, nil
}

func (s *Service) BeginLogin(username, password, authType string, remember bool, remoteIP string) (LoginResult, error) {
	username = strings.TrimSpace(username)

	if !utf8.ValidString(username) || strings.ContainsFunc(username, unicode.IsControl) {
		s.logLoginFailure(remoteIP, username, authType, "invalid_username", loginAttempt{}, nil)
		return LoginResult{}, fmt.Errorf("invalid_credentials")
	}

	release, err := s.claimLogin(username, remoteIP, authType)
	if err != nil {
		return LoginResult{}, err
	}
	defer release()

	if attempt, blocked := s.checkLoginBlocked(username, false); blocked != nil {
		s.logLoginFailure(remoteIP, username, authType, "rate_limited", attempt, nil)
		return LoginResult{}, blocked
	}

	var user models.User

	if authType == "sylve" {
		if err := s.DB.Where("username = ? AND source <> ?", username, clusterModels.UserSourceOIDC).First(&user).Error; err != nil {
			attempt := s.recordFailedLogin(username)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				s.logLoginFailure(remoteIP, username, authType, "user_not_found", attempt, nil)
			} else {
				s.logLoginFailure(remoteIP, username, authType, "database_lookup_failed", attempt, err)
			}
			return LoginResult{}, fmt.Errorf("invalid_credentials")
		}

		if valid, reason, err := s.verifySylvePassword(&user, password); err != nil || !valid {
			attempt := s.recordFailedLogin(username)
			s.logLoginFailure(remoteIP, username, authType, reason, attempt, err)
			return LoginResult{}, fmt.Errorf("invalid_credentials")
		}

		if user.Locked {
			s.logLoginFailure(remoteIP, username, authType, "account_locked", loginAttempt{}, nil)
			return LoginResult{}, fmt.Errorf("account_locked")
		}

		if user.DisablePassword {
			s.logLoginFailure(remoteIP, username, authType, "password_auth_disabled", loginAttempt{}, nil)
			return LoginResult{}, fmt.Errorf("password_auth_disabled")
		}

		if reason, err := s.loginRefusal(&user); err != nil {
			attempt := s.recordFailedLogin(username)
			s.logLoginFailure(remoteIP, username, authType, reason, attempt, nil)
			return LoginResult{}, err
		}
	} else if authType == "pam" {
		if !config.IsPAMEnabled() {
			s.logLoginFailure(remoteIP, username, authType, "pam_disabled", loginAttempt{}, nil)
			return LoginResult{}, fmt.Errorf("pam_auth_disabled")
		}

		valid, err := s.AuthenticatePAM(username, password)

		if err != nil {
			attempt := s.recordFailedLogin(username)
			s.logLoginFailure(remoteIP, username, authType, "pam_error", attempt, err)
			return LoginResult{}, fmt.Errorf("pam_auth_error")
		}

		if !valid {
			attempt := s.recordFailedLogin(username)
			s.logLoginFailure(remoteIP, username, authType, "credentials_rejected", attempt, nil)
			return LoginResult{}, fmt.Errorf("invalid_credentials")
		}

		if err := s.DB.Where("username = ? AND source <> ?", username, clusterModels.UserSourceOIDC).First(&user).Error; err != nil {
			attempt := s.recordFailedLogin(username)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				s.logLoginFailure(remoteIP, username, authType, "user_not_registered", attempt, nil)
			} else {
				s.logLoginFailure(remoteIP, username, authType, "database_lookup_failed", attempt, err)
			}
			return LoginResult{}, fmt.Errorf("invalid_credentials")
		}

		if user.Locked {
			s.logLoginFailure(remoteIP, username, authType, "account_locked", loginAttempt{}, nil)
			return LoginResult{}, fmt.Errorf("account_locked")
		}

		if reason, err := s.loginRefusal(&user); err != nil {
			attempt := s.recordFailedLogin(username)
			s.logLoginFailure(remoteIP, username, authType, reason, attempt, nil)
			return LoginResult{}, err
		}
	} else {
		s.logLoginFailure(remoteIP, username, authType, "invalid_auth_type", loginAttempt{}, nil)
		return LoginResult{}, fmt.Errorf("invalid_auth_type")
	}

	if user.TOTP != "" {
		challenge, err := s.saveSecondFactorChallenge(user.ID, authType, remember)
		if err != nil {
			s.logLoginFailure(remoteIP, username, authType, "second_factor_challenge_failed", loginAttempt{}, err)
			return LoginResult{}, err
		}
		logger.L.Info().
			Str("remote_ip", remoteIP).
			Str("username", username).
			Str("auth_type", authType).
			Uint("user_id", user.ID).
			Msg("second_factor_required")
		return LoginResult{UserID: user.ID, SecondFactor: challenge}, nil
	}

	token, err := s.issueJWT(user, authType, remember)
	if err != nil {
		s.logLoginFailure(remoteIP, username, authType, "jwt_issue_failed", loginAttempt{}, err)
		return LoginResult{}, err
	}

	s.resetLoginAttempts(username)

	logger.L.Info().
		Str("remote_ip", remoteIP).
		Str("username", username).
		Str("auth_type", authType).
		Uint("user_id", user.ID).
		Msg("authentication_succeeded")

	return LoginResult{UserID: user.ID, Token: token}, nil
}

func (s *Service) claimLogin(username, remoteIP, authType string) (func(), error) {
	if _, busy := s.loginInFlight.LoadOrStore(username, struct{}{}); busy {
		s.logLoginFailure(remoteIP, username, authType, "login_in_progress", loginAttempt{}, nil)
		return nil, &LoginRateLimitError{RetryAfter: time.Second}
	}
	return func() { s.loginInFlight.Delete(username) }, nil
}

func (s *Service) checkLoginBlocked(username string, secondFactor bool) (loginAttempt, *LoginRateLimitError) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	return s.loginBlockedLocked(username, secondFactor)
}

func (s *Service) loginBlockedLocked(username string, secondFactor bool) (loginAttempt, *LoginRateLimitError) {
	now := time.Now()

	attempt, exists := s.loginAttempts[username]
	if !exists || attempt == nil {
		return loginAttempt{}, nil
	}
	if attempt.stale(now) {
		if !attempt.factorWindowOpen(now) {
			delete(s.loginAttempts, username)
			return loginAttempt{}, nil
		}
		attempt.count = 0
		attempt.blockedUntil = time.Time{}
		attempt.lastAttempt = time.Time{}
	}
	if now.Before(attempt.blockedUntil) {
		return *attempt, &LoginRateLimitError{RetryAfter: attempt.blockedUntil.Sub(now)}
	}
	if secondFactor && attempt.factorWindowOpen(now) && attempt.factorFailures >= maxSecondFactorFailures {
		return *attempt, &LoginRateLimitError{RetryAfter: attempt.factorWindowStart.Add(secondFactorFailureWindow).Sub(now)}
	}
	return *attempt, nil
}

func (s *Service) resetLoginAttempts(username string) {
	s.loginMu.Lock()
	delete(s.loginAttempts, username)
	s.loginMu.Unlock()
}

func (s *Service) recordFailedLogin(username string) loginAttempt {
	return s.recordLoginFailure(username, false)
}

func (s *Service) recordLoginFailure(username string, secondFactor bool) loginAttempt {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	return s.recordLoginFailureLocked(username, secondFactor)
}

func (s *Service) recordLoginFailureLocked(username string, secondFactor bool) loginAttempt {
	now := time.Now()

	if s.loginAttempts == nil {
		s.loginAttempts = make(map[string]*loginAttempt)
	}

	attempt, exists := s.loginAttempts[username]
	if !exists || attempt == nil {
		attempt = &loginAttempt{}
		s.loginAttempts[username] = attempt
	}
	attempt.count++
	attempt.lastAttempt = now
	if attempt.count >= maxLoginAttempts {
		attempt.blockedUntil = now.Add(loginBlockDuration)
	}
	if secondFactor {
		if !attempt.factorWindowOpen(now) {
			attempt.factorFailures = 0
			attempt.factorWindowStart = now
		}
		attempt.factorFailures++
	}

	return *attempt
}

func (s *Service) pruneLoginAttempts(now time.Time) {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()

	for username, attempt := range s.loginAttempts {
		if attempt == nil || (attempt.stale(now) && !attempt.factorWindowOpen(now)) {
			delete(s.loginAttempts, username)
		}
	}
}

func (s *Service) logLoginFailure(remoteIP, username, authType, reason string, attempt loginAttempt, err error) {
	event := logger.L.Warn()
	if err != nil {
		event = logger.L.Error().Err(err)
	}

	event = event.
		Str("remote_ip", remoteIP).
		Str("username", username).
		Str("auth_type", authType).
		Str("reason", reason)

	if attempt.count > 0 {
		event = event.Int("failed_attempts", attempt.count)
	}
	if !attempt.blockedUntil.IsZero() {
		event = event.Time("blocked_until", attempt.blockedUntil)
	}

	event.Msg("authentication_failed")

	if s.loginFailureReporter != nil {
		s.loginFailureReporter(remoteIP, reason)
	}
}

func (s *Service) CreateScopedJWT(userID uint, username, authType, scope string, expiresInSeconds int64) (string, error) {
	if scope == "" {
		return "", fmt.Errorf("scope_required")
	}

	if expiresInSeconds <= 0 {
		expiresInSeconds = 120
	}

	secret, err := s.GetJWTSecret()
	if err != nil {
		return "", fmt.Errorf("jwt_secret_not_found")
	}

	data := ScopedJWT{
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Duration(expiresInSeconds) * time.Second)),
			ID:        uuid.NewString(),
		},
		Scope: scope,
		CustomClaims: serviceInterfaces.CustomClaims{
			UserID:   userID,
			Username: username,
			AuthType: authType,
		},
	}

	token, err := (jwt.NewWithClaims(jwt.SigningMethodHS256, data)).SignedString([]byte(secret))
	if err != nil {
		return "", fmt.Errorf("jwt_signing_failed")
	}

	return token, nil
}

func (s *Service) RevokeJWT(token string) error {
	if strings.TrimSpace(token) == "" {
		return nil
	}

	if err := s.DB.Where("token = ?", token).Delete(&models.Token{}).Error; err != nil {
		return fmt.Errorf("token_delete_failed")
	}

	return nil
}

func (s *Service) VerifyTokenInDb(token string) bool {
	var tokenRecord models.Token

	if err := s.DB.Where("token = ?", token).First(&tokenRecord).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			logger.L.Error().Err(err).Msg("token_lookup_failed")
		}
		return false
	}

	if tokenRecord.AuthType == "pam" && !config.IsPAMEnabled() {
		return false
	}

	var user models.User
	if err := s.DB.Where("id = ?", tokenRecord.UserID).First(&user).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			logger.L.Error().Err(err).Msg("token_user_lookup_failed")
		}
		return false
	}

	return s.sessionRefusal(&user, tokenRecord.AuthType) == nil
}

func (s *Service) sessionRefusal(user *models.User, authType string) error {
	if authType == "pam" && !config.IsPAMEnabled() {
		return fmt.Errorf("pam_auth_disabled")
	}
	if user.Locked {
		return fmt.Errorf("account_locked")
	}
	if authType == AuthTypeOIDC && !s.realmEnabled(PrincipalOf(user).Realm) {
		return fmt.Errorf("realm_disabled")
	}
	if _, err := s.loginRefusal(user); err != nil {
		return err
	}
	if user.DisablePassword && authType == "sylve" {
		return fmt.Errorf("password_auth_disabled")
	}
	return nil
}

func (s *Service) ValidateToken(tokenString string) (serviceInterfaces.CustomClaims, error) {
	secret, err := s.GetJWTSecret()

	if err != nil {
		return serviceInterfaces.CustomClaims{}, fmt.Errorf("jwt_secret_not_found")
	}

	token, err := jwt.ParseWithClaims(tokenString, &JWT{}, func(token *jwt.Token) (interface{}, error) {
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))

	if err != nil {
		return serviceInterfaces.CustomClaims{}, fmt.Errorf("jwt_invalid")
	}

	claims, ok := token.Claims.(*JWT)

	if !ok || !token.Valid {
		return serviceInterfaces.CustomClaims{}, fmt.Errorf("jwt_invalid")
	}

	if claims.ExpiresAt == nil {
		return serviceInterfaces.CustomClaims{}, fmt.Errorf("jwt_invalid")
	}

	if time.Now().After(claims.ExpiresAt.Time) {
		return serviceInterfaces.CustomClaims{}, fmt.Errorf("jwt_expired")
	}

	if !s.VerifyTokenInDb(tokenString) {
		return serviceInterfaces.CustomClaims{}, fmt.Errorf("jwt_not_found_in_db")
	}

	return claims.CustomClaims, nil
}

func (s *Service) ValidateScopedJWT(tokenString, expectedScope string) (serviceInterfaces.ScopedValidationResult, error) {
	if expectedScope == "" {
		return serviceInterfaces.ScopedValidationResult{}, fmt.Errorf("scope_required")
	}

	secret, err := s.GetJWTSecret()
	if err != nil {
		return serviceInterfaces.ScopedValidationResult{}, fmt.Errorf("jwt_secret_not_found")
	}

	token, err := jwt.ParseWithClaims(tokenString, &ScopedJWT{}, func(token *jwt.Token) (interface{}, error) {
		return []byte(secret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil {
		return serviceInterfaces.ScopedValidationResult{}, fmt.Errorf("jwt_invalid")
	}

	claims, ok := token.Claims.(*ScopedJWT)
	if !ok || !token.Valid {
		return serviceInterfaces.ScopedValidationResult{}, fmt.Errorf("jwt_invalid")
	}

	if claims.Scope != expectedScope {
		return serviceInterfaces.ScopedValidationResult{}, fmt.Errorf("invalid_scope")
	}

	if claims.ExpiresAt == nil {
		return serviceInterfaces.ScopedValidationResult{}, fmt.Errorf("jwt_invalid")
	}

	if time.Now().After(claims.ExpiresAt.Time) {
		return serviceInterfaces.ScopedValidationResult{}, fmt.Errorf("jwt_expired")
	}

	var user models.User
	if err := s.DB.Where("id = ?", claims.CustomClaims.UserID).First(&user).Error; err != nil {
		return serviceInterfaces.ScopedValidationResult{}, fmt.Errorf("jwt_invalid")
	}
	if err := s.sessionRefusal(&user, claims.CustomClaims.AuthType); err != nil {
		return serviceInterfaces.ScopedValidationResult{}, err
	}

	return serviceInterfaces.ScopedValidationResult{
		CustomClaims: claims.CustomClaims,
		ExpiresAt:    claims.ExpiresAt.Time,
	}, nil
}

func (s *Service) InitSecret(name string) error {
	var systemSecret models.SystemSecrets
	err := s.DB.Where("name = ?", name).First(&systemSecret).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if err := s.DB.Create(&models.SystemSecrets{Name: name, Data: utils.GenerateRandomString(64)}).Error; err != nil {
			return fmt.Errorf("failed to create %s: %w", name, err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("error fetching %s: %w", name, err)
	}
	if systemSecret.Data != "" && !isHostUUIDSecret(systemSecret.Data) {
		return nil
	}
	if err := s.DB.Model(&systemSecret).Update("data", utils.GenerateRandomString(64)).Error; err != nil {
		return fmt.Errorf("failed to update %s: %w", name, err)
	}
	logger.L.Info().Msgf("Replaced host-derived %s", name)
	return nil
}

// Older builds derived the secret from kern.hostuuid, which is also the cluster node ID and
// isn't secret.
func isHostUUIDSecret(data string) bool {
	uuid, err := utils.GetSystemUUID()
	return err == nil && data == utils.SHA256(uuid, 6)
}

func (s *Service) ClearExpiredJWTTokens(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	logger.L.Info().Msg("Token cleanup worker started")

	for {
		select {
		case <-ctx.Done():
			logger.L.Info().Msg("Stopping token cleanup worker")
			return
		case <-ticker.C:
			s.performTokenCleanup()
		}
	}
}

func (s *Service) performTokenCleanup() {
	s.pruneLoginAttempts(time.Now())

	result := s.DB.Where("expiry < ?", time.Now()).Delete(&models.Token{})

	if result.Error != nil {
		logger.L.Error().Err(result.Error).Msg("Failed to clear expired tokens")
		return
	}

	if result.RowsAffected > 0 {
		logger.L.Info().
			Int64("count", result.RowsAffected).
			Msg("Cleared expired JWT tokens")
	}

	challengeResult := s.DB.Where("expires_at < ?", time.Now()).Delete(&models.WebAuthnChallenge{})
	if challengeResult.Error != nil {
		logger.L.Error().Err(challengeResult.Error).Msg("Failed to clear expired WebAuthn challenges")
		return
	}

	if challengeResult.RowsAffected > 0 {
		logger.L.Info().
			Int64("count", challengeResult.RowsAffected).
			Msg("Cleared expired WebAuthn challenges")
	}
}

func (s *Service) GetTokenBySHA256(hash string) (string, error) {
	var tokens []models.Token
	if err := s.DB.Find(&tokens).Error; err != nil {
		return "", fmt.Errorf("failed_to_fetch_tokens: %v", err)
	}

	for _, token := range tokens {
		tokenHash := utils.SHA256(token.Token, 1)
		if tokenHash == hash {
			return token.Token, nil
		}
	}

	return "", fmt.Errorf("token_not_found")
}

func (s *Service) IsValidClusterKey(secret string) bool {
	return clusterModels.JoinKeyMatches(s.DB, secret)
}

// ClusterKeyMatches compares keys in constant time. Hashing first keeps the
// comparison from leaking the expected key's length.
func ClusterKeyMatches(provided, expected string) bool {
	if provided == "" || expected == "" {
		return false
	}
	a := sha256.Sum256([]byte(provided))
	b := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

func (s *Service) GetBasicSettings() (models.BasicSettings, error) {
	var settings models.BasicSettings
	if err := s.DB.First(&settings).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return settings, fmt.Errorf("basic_settings_not_found")
		}

		return settings, fmt.Errorf("failed_to_fetch_basic_settings: %v", err)
	}

	return settings, nil
}
