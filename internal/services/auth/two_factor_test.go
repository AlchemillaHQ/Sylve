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
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/pkg/totp"
	"github.com/go-webauthn/webauthn/webauthn"
)

const twoFactorPassword = "correct horse battery"

func newTwoFactorTestService(t *testing.T) *Service {
	t.Helper()
	svc := newLocalTestService(t)
	if err := svc.DB.Create(&models.SystemSecrets{Name: "JWTSecret", Data: "two-factor-test-secret"}).Error; err != nil {
		t.Fatal(err)
	}
	return svc
}

func newSharedTwoFactorUser(t *testing.T, svc *Service, username string) models.User {
	t.Helper()
	user := models.User{Username: username, Password: twoFactorPassword}
	if err := svc.CreateUser(&user, CreateUserOpts{}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.Model(&models.User{}).Where("id = ?", user.ID).Update("admin", true).Error; err != nil {
		t.Fatal(err)
	}
	return user
}

func currentCode(t *testing.T, secret string) string {
	t.Helper()
	code, err := totp.Code(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func wrongCode(t *testing.T, secret string) string {
	t.Helper()
	now := time.Now()
	valid := map[string]bool{}
	for _, offset := range []time.Duration{-2, -1, 0, 1, 2} {
		code, err := totp.Code(secret, now.Add(offset*totp.Period*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		valid[code] = true
	}
	for _, candidate := range []string{"000000", "111111", "222222", "333333", "444444", "555555"} {
		if !valid[candidate] {
			return candidate
		}
	}
	t.Fatal("no wrong code available")
	return ""
}

func forgetUsedStep(t *testing.T, svc *Service, userID uint) {
	t.Helper()
	if err := svc.DB.Model(&models.User{}).Where("id = ?", userID).Update("totp_last_step", 0).Error; err != nil {
		t.Fatal(err)
	}
}

func enableTwoFactor(t *testing.T, svc *Service, userID uint, sessionToken string) (string, []string) {
	t.Helper()
	enrollment, err := svc.BeginTOTPEnrollment(userID, twoFactorPassword, "")
	if err != nil {
		t.Fatal(err)
	}
	codes, err := svc.FinishTOTPEnrollment(userID, enrollment.RequestID, currentCode(t, enrollment.Secret), sessionToken)
	if err != nil {
		t.Fatal(err)
	}
	forgetUsedStep(t, svc, userID)
	return enrollment.Secret, codes
}

func beginSecondFactor(t *testing.T, svc *Service, username string) *SecondFactorChallenge {
	t.Helper()
	result, err := svc.BeginLogin(username, twoFactorPassword, "sylve", false, "")
	if err != nil {
		t.Fatal(err)
	}
	if result.SecondFactor == nil || result.Token != "" {
		t.Fatalf("login = %+v, want a second factor challenge and no session", result)
	}
	return result.SecondFactor
}

func TestTwoFactorEnrollmentAndLogin(t *testing.T) {
	svc := newTwoFactorTestService(t)
	user := createLoginTestUser(t, svc, "bob", twoFactorPassword, true)

	if result, err := svc.BeginLogin("bob", twoFactorPassword, "sylve", false, ""); err != nil || result.Token == "" || result.SecondFactor != nil {
		t.Fatalf("login without 2FA = %+v, %v", result, err)
	}

	if _, err := svc.BeginTOTPEnrollment(user.ID, "wrong password", ""); !errors.Is(err, errPasswordIncorrect) {
		t.Fatalf("enrollment with a wrong password = %v", err)
	}
	if svc.loginAttempts["bob"] == nil || svc.loginAttempts["bob"].count != 1 {
		t.Fatal("a wrong password at enrollment wasn't counted")
	}

	enrollment, err := svc.BeginTOTPEnrollment(user.ID, twoFactorPassword, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enrollment.URI, "otpauth://totp/Sylve:bob") || !strings.Contains(enrollment.URI, "secret="+enrollment.Secret) {
		t.Fatalf("uri = %s", enrollment.URI)
	}
	if _, err := svc.FinishTOTPEnrollment(user.ID+1, enrollment.RequestID, currentCode(t, enrollment.Secret), ""); !errors.Is(err, errTwoFactorEnrollExpired) {
		t.Fatalf("someone else's enrollment = %v", err)
	}
	if _, err := svc.FinishTOTPEnrollment(user.ID, enrollment.RequestID, wrongCode(t, enrollment.Secret), ""); !errors.Is(err, errInvalidSecondFactor) {
		t.Fatalf("wrong enrollment code = %v", err)
	}
	if status, _ := svc.TwoFactorStatus(user.ID); status.Enabled {
		t.Fatal("2FA turned on by a wrong code")
	}

	seedUserToken(t, svc, user.ID, "current-session")
	seedUserToken(t, svc, user.ID, "other-session")
	enrollmentCode := currentCode(t, enrollment.Secret)
	codes, err := svc.FinishTOTPEnrollment(user.ID, enrollment.RequestID, enrollmentCode, "current-session")
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != recoveryCodeCount || !regexp.MustCompile(`^[a-z2-7]{5}-[a-z2-7]{5}$`).MatchString(codes[0]) {
		t.Fatalf("recovery codes = %v", codes)
	}
	var sessions []string
	svc.DB.Model(&models.Token{}).Where("user_id = ?", user.ID).Order("token").Pluck("token", &sessions)
	if !slices.Contains(sessions, "current-session") || slices.Contains(sessions, "other-session") {
		t.Fatalf("sessions after enabling = %v, want only the current one plus earlier logins ended", sessions)
	}
	if status, _ := svc.TwoFactorStatus(user.ID); !status.Enabled || status.RecoveryCodesLeft != recoveryCodeCount || status.SharedAcrossCluster {
		t.Fatalf("status = %+v", status)
	}
	if _, err := svc.BeginTOTPEnrollment(user.ID, twoFactorPassword, ""); !errors.Is(err, errTwoFactorAlreadyEnabled) {
		t.Fatalf("enrolling twice = %v", err)
	}

	var tokensBefore int64
	svc.DB.Model(&models.Token{}).Count(&tokensBefore)
	challenge := beginSecondFactor(t, svc, "bob")
	var tokensAfter int64
	svc.DB.Model(&models.Token{}).Count(&tokensAfter)
	if tokensAfter != tokensBefore {
		t.Fatal("the password step created a session")
	}
	if _, _, err := svc.CreateJWT("bob", twoFactorPassword, "sylve", false, ""); !errors.Is(err, errSecondFactorRequired) {
		t.Fatalf("CreateJWT for a 2FA user = %v", err)
	}

	if _, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, enrollmentCode, ""); !errors.Is(err, errInvalidSecondFactor) {
		t.Fatalf("the enrollment code reused at login = %v", err)
	}
	forgetUsedStep(t, svc, user.ID)
	loginCode := currentCode(t, enrollment.Secret)
	result, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, loginCode, "")
	if err != nil || result.Token == "" || result.UserID != user.ID {
		t.Fatalf("second factor = %+v, %v", result, err)
	}
	if _, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, loginCode, ""); !errors.Is(err, errSecondFactorExpired) {
		t.Fatalf("reusing a finished challenge = %v", err)
	}
	if svc.loginAttempts["bob"] != nil {
		t.Fatal("a full login didn't reset the failure counter")
	}

	challenge = beginSecondFactor(t, svc, "bob")
	if _, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, loginCode, ""); !errors.Is(err, errInvalidSecondFactor) {
		t.Fatalf("a code used for the last login = %v", err)
	}
	messy := strings.ToUpper(strings.ReplaceAll(codes[0], "-", " "))
	result, err = svc.FinishSecondFactor(challenge.RequestID, SecondFactorRecovery, messy, "")
	if err != nil || result.Token == "" || result.RecoveryCodesLeft == nil || *result.RecoveryCodesLeft != recoveryCodeCount-1 {
		t.Fatalf("recovery code login = %+v, %v", result, err)
	}
	challenge = beginSecondFactor(t, svc, "bob")
	if _, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorRecovery, codes[0], ""); !errors.Is(err, errInvalidSecondFactor) {
		t.Fatalf("a used recovery code = %v", err)
	}
}

func TestSecondFactorChallengeAndFailureLimits(t *testing.T) {
	svc := newTwoFactorTestService(t)
	user := createLoginTestUser(t, svc, "bob", twoFactorPassword, true)
	secret, _ := enableTwoFactor(t, svc, user.ID, "")

	wrong := wrongCode(t, secret)
	challenge := beginSecondFactor(t, svc, "bob")
	for range maxLoginAttempts - 1 {
		if _, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, wrong, ""); !errors.Is(err, errInvalidSecondFactor) {
			t.Fatal(err)
		}
	}
	challenge = beginSecondFactor(t, svc, "bob")
	if svc.loginAttempts["bob"] == nil || svc.loginAttempts["bob"].count != maxLoginAttempts-1 {
		t.Fatal("a correct password reset the failure counter while a code was outstanding")
	}
	if _, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, wrong, ""); !errors.Is(err, errInvalidSecondFactor) {
		t.Fatal(err)
	}
	var limited *LoginRateLimitError
	if _, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, currentCode(t, secret), ""); !errors.As(err, &limited) {
		t.Fatalf("after %d wrong codes = %v, want a rate limit", maxLoginAttempts, err)
	}

	svc.resetLoginAttempts("bob")
	challenge = beginSecondFactor(t, svc, "bob")
	for range maxChallengeAttempts {
		_, _ = svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, wrong, "")
		svc.resetLoginAttempts("bob")
	}
	if _, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, currentCode(t, secret), ""); !errors.Is(err, errSecondFactorExpired) {
		t.Fatalf("a challenge out of attempts = %v", err)
	}

	challenge = beginSecondFactor(t, svc, "bob")
	if err := svc.DB.Model(&models.WebAuthnChallenge{}).Where("request_id = ?", challenge.RequestID).
		Update("expires_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, currentCode(t, secret), ""); !errors.Is(err, errSecondFactorExpired) {
		t.Fatalf("an expired challenge = %v", err)
	}
	if _, err := svc.FinishSecondFactor("not-a-request", SecondFactorTOTP, currentCode(t, secret), ""); !errors.Is(err, errSecondFactorExpired) {
		t.Fatalf("an unknown challenge = %v", err)
	}
}

func TestParallelGuessesStayWithinTheLimits(t *testing.T) {
	svc := newTwoFactorTestService(t)
	user := createLoginTestUser(t, svc, "bob", twoFactorPassword, true)
	secret, _ := enableTwoFactor(t, svc, user.ID, "")
	wrong := wrongCode(t, secret)

	checked := func(guess func() error) int {
		var wg sync.WaitGroup
		var mu sync.Mutex
		count := 0
		start := make(chan struct{})
		for range 50 {
			wg.Go(func() {
				<-start
				if errors.Is(guess(), errInvalidSecondFactor) {
					mu.Lock()
					count++
					mu.Unlock()
				}
			})
		}
		close(start)
		wg.Wait()
		return count
	}

	challenge := beginSecondFactor(t, svc, "bob")
	if n := checked(func() error {
		_, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, wrong, "")
		return err
	}); n == 0 || n > maxChallengeAttempts {
		t.Fatalf("%d codes were checked against one challenge, want 1 to %d", n, maxChallengeAttempts)
	}

	svc.resetLoginAttempts("bob")
	if n := checked(func() error {
		_, err := svc.RegenerateRecoveryCodes(user.ID, wrong, "")
		return err
	}); n != maxLoginAttempts {
		t.Fatalf("%d codes were checked before the lockout, want %d", n, maxLoginAttempts)
	}
}

func TestNewRecoveryCodesDontUndoAReset(t *testing.T) {
	svc := newTwoFactorTestService(t)
	user := createLoginTestUser(t, svc, "bob", twoFactorPassword, true)
	enableTwoFactor(t, svc, user.ID, "")
	stale, err := svc.loadUserRow(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ResetTwoFactor(user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.replaceRecoveryCodes(stale); !errors.Is(err, errTwoFactorNotEnabled) {
		t.Fatalf("new codes after a reset = %v", err)
	}
	if row, _ := svc.GetUserByID(user.ID); row.TOTP != "" {
		t.Fatal("new recovery codes turned 2FA back on after a reset")
	}
}

func TestSecondFactorDailyCap(t *testing.T) {
	svc := newTwoFactorTestService(t)
	user := createLoginTestUser(t, svc, "bob", twoFactorPassword, true)
	secret, _ := enableTwoFactor(t, svc, user.ID, "")

	now := time.Now()
	svc.loginAttempts["bob"] = &loginAttempt{
		count:             maxLoginAttempts,
		blockedUntil:      now.Add(-time.Minute),
		lastAttempt:       now.Add(-loginBlockDuration - time.Minute),
		factorFailures:    maxSecondFactorFailures,
		factorWindowStart: now.Add(-time.Hour),
	}
	challenge := beginSecondFactor(t, svc, "bob")
	var limited *LoginRateLimitError
	_, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, currentCode(t, secret), "")
	if !errors.As(err, &limited) || limited.RetryAfter < 22*time.Hour || limited.RetryAfter > secondFactorFailureWindow {
		t.Fatalf("over the daily cap = %v", err)
	}
	svc.pruneLoginAttempts(time.Now())
	if svc.loginAttempts["bob"] == nil {
		t.Fatal("pruning dropped an open daily window")
	}

	svc.loginAttempts["bob"].factorWindowStart = now.Add(-secondFactorFailureWindow - time.Minute)
	if _, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, currentCode(t, secret), ""); err != nil {
		t.Fatalf("after the daily window = %v", err)
	}

	for range maxSecondFactorFailures {
		svc.recordLoginFailure("carol", true)
		svc.loginAttempts["carol"].count = 0
		svc.loginAttempts["carol"].blockedUntil = time.Time{}
	}
	if _, blocked := svc.checkLoginBlocked("carol", false); blocked != nil {
		t.Fatal("the daily cap blocked a password check")
	}
	if _, blocked := svc.checkLoginBlocked("carol", true); blocked == nil {
		t.Fatal("the daily cap didn't block code checks")
	}
}

func TestSecondFactorRechecksTheAccount(t *testing.T) {
	svc := newTwoFactorTestService(t)
	user := createLoginTestUser(t, svc, "bob", twoFactorPassword, true)
	secret, _ := enableTwoFactor(t, svc, user.ID, "")

	challenge := beginSecondFactor(t, svc, "bob")
	if err := svc.DB.Model(&models.User{}).Where("id = ?", user.ID).Update("locked", true).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, currentCode(t, secret), ""); err == nil || err.Error() != "account_locked" {
		t.Fatalf("locked between steps = %v", err)
	}
	if err := svc.DB.Model(&models.User{}).Where("id = ?", user.ID).Update("locked", false).Error; err != nil {
		t.Fatal(err)
	}

	challenge = beginSecondFactor(t, svc, "bob")
	if err := svc.DB.Model(&models.User{}).Where("id = ?", user.ID).Update("admin", false).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, currentCode(t, secret), ""); err == nil || err.Error() != "only_admin_allowed" {
		t.Fatalf("access removed between steps = %v", err)
	}
	if err := svc.DB.Model(&models.User{}).Where("id = ?", user.ID).Update("admin", true).Error; err != nil {
		t.Fatal(err)
	}

	challenge = beginSecondFactor(t, svc, "bob")
	if err := svc.ResetTwoFactor(user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, currentCode(t, secret), ""); !errors.Is(err, errSecondFactorExpired) {
		t.Fatalf("2FA reset between steps = %v", err)
	}
}

func TestDisableRegenerateAndReset(t *testing.T) {
	svc := newTwoFactorTestService(t)
	user := createLoginTestUser(t, svc, "bob", twoFactorPassword, true)
	secret, codes := enableTwoFactor(t, svc, user.ID, "")

	seedUserToken(t, svc, user.ID, "kept")
	if _, err := svc.RegenerateRecoveryCodes(user.ID, wrongCode(t, secret), ""); !errors.Is(err, errInvalidSecondFactor) {
		t.Fatalf("regenerate with a wrong code = %v", err)
	}
	fresh, err := svc.RegenerateRecoveryCodes(user.ID, currentCode(t, secret), "")
	if err != nil || len(fresh) != recoveryCodeCount || slices.Contains(fresh, codes[0]) {
		t.Fatalf("regenerated codes = %v, %v", fresh, err)
	}
	if userTokenCount(t, svc, user.ID) != 1 {
		t.Fatal("new recovery codes ended a session")
	}
	if err := svc.DisableTwoFactor(user.ID, SecondFactorRecovery, codes[0], "kept", ""); !errors.Is(err, errInvalidSecondFactor) {
		t.Fatalf("disable with a replaced recovery code = %v", err)
	}

	seedUserToken(t, svc, user.ID, "other")
	if err := svc.DisableTwoFactor(user.ID, SecondFactorRecovery, fresh[3], "kept", ""); err != nil {
		t.Fatal(err)
	}
	row, _ := svc.GetUserByID(user.ID)
	var sessions []string
	svc.DB.Model(&models.Token{}).Where("user_id = ?", user.ID).Pluck("token", &sessions)
	if row.TOTP != "" || len(row.RecoveryCodes) != 0 || !slices.Equal(sessions, []string{"kept"}) {
		t.Fatalf("after disabling: totp=%q codes=%v sessions=%v", row.TOTP, row.RecoveryCodes, sessions)
	}
	if err := svc.DisableTwoFactor(user.ID, SecondFactorTOTP, currentCode(t, secret), "", ""); !errors.Is(err, errTwoFactorNotEnabled) {
		t.Fatalf("disable twice = %v", err)
	}
	if err := svc.ResetTwoFactor(user.ID); !errors.Is(err, errTwoFactorNotEnabled) {
		t.Fatalf("reset without 2FA = %v", err)
	}

	enableTwoFactor(t, svc, user.ID, "kept")
	if err := svc.ResetTwoFactor(user.ID); err != nil {
		t.Fatal(err)
	}
	if row, _ := svc.GetUserByID(user.ID); row.TOTP != "" || userTokenCount(t, svc, user.ID) != 0 {
		t.Fatalf("after an admin reset: totp=%q sessions=%d", row.TOTP, userTokenCount(t, svc, user.ID))
	}
}

func TestTwoFactorEligibility(t *testing.T) {
	svc := newTwoFactorTestService(t)
	oidc := seedUser(t, svc, models.User{Username: "dave@company", Source: clusterModels.UserSourceOIDC})
	passkeyOnly := seedUser(t, svc, models.User{Username: "erin", Password: "test-hash:" + twoFactorPassword, Source: "local", DisablePassword: true})
	for _, user := range []models.User{oidc, passkeyOnly} {
		if status, _ := svc.TwoFactorStatus(user.ID); status.Eligible {
			t.Errorf("%s is eligible", user.Username)
		}
		if _, err := svc.BeginTOTPEnrollment(user.ID, twoFactorPassword, ""); !errors.Is(err, errTwoFactorNotEligible) {
			t.Errorf("%s enrollment = %v", user.Username, err)
		}
	}
}

func TestSharedUserTwoFactorGoesThroughTheCluster(t *testing.T) {
	svc := newTwoFactorTestService(t)
	alice := newSharedTwoFactorUser(t, svc, "alice")
	proposed := useFSMProposer(t, svc)

	secret, codes := enableTwoFactor(t, svc, alice.ID, "")
	var mfa clusterModels.SylveUserMFA
	if err := svc.DB.First(&mfa).Error; err != nil || mfa.TOTPSecret != secret || len(mfa.RecoveryCodes) != recoveryCodeCount {
		t.Fatalf("cluster 2FA = %+v, %v", mfa, err)
	}
	if status, _ := svc.TwoFactorStatus(alice.ID); !status.SharedAcrossCluster || !status.Enabled {
		t.Fatalf("status = %+v", status)
	}

	challenge := beginSecondFactor(t, svc, "alice")
	result, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorRecovery, codes[1], "")
	if err != nil || *result.RecoveryCodesLeft != recoveryCodeCount-1 {
		t.Fatalf("recovery login = %+v, %v", result, err)
	}
	svc.DB.First(&mfa)
	if len(mfa.RecoveryCodes) != recoveryCodeCount-1 {
		t.Fatal("the cluster still has the used recovery code")
	}

	if err := svc.DisableTwoFactor(alice.ID, SecondFactorTOTP, currentCode(t, secret), "", ""); err != nil {
		t.Fatal(err)
	}
	var left int64
	svc.DB.Model(&clusterModels.SylveUserMFA{}).Count(&left)
	want := []string{"sylve_user_mfa/set", "sylve_user_mfa/use_recovery_code", "sylve_user_mfa/clear"}
	if left != 0 || !slices.Equal(*proposed, want) {
		t.Fatalf("mfa rows %d, proposed %v; want %v", left, *proposed, want)
	}
}

func TestShareLocalUsersCarriesTwoFactor(t *testing.T) {
	svc := newTwoFactorTestService(t)
	plain := createLoginTestUser(t, svc, "plain", twoFactorPassword, true)
	guarded := createLoginTestUser(t, svc, "guarded", twoFactorPassword, true)
	secret, _ := enableTwoFactor(t, svc, guarded.ID, "")
	if err := svc.DB.Model(&models.User{}).Where("id = ?", plain.ID).Update("id", guarded.ID+1).Error; err != nil {
		t.Fatal(err)
	}

	var proposed []string
	inner := svc.proposer
	svc.SetProposer(func(ctx context.Context, commandType, action string, payload any) error {
		proposed = append(proposed, commandType+"/"+action)
		if action == "create_with_mfa" {
			return errors.New("cluster_protocol_outdated")
		}
		return inner(ctx, commandType, action, payload)
	})
	if err := svc.shareLocalUsers(context.Background()); err == nil {
		t.Fatal("sharing a 2FA user through an outdated cluster succeeded")
	}
	if !slices.Equal(proposed, []string{"sylve_user/create", "sylve_user/create_with_mfa"}) {
		t.Fatalf("proposed %v, want plain users first", proposed)
	}
	if row, _ := svc.GetUserByUsername("guarded"); row.Shared || row.TOTP != secret {
		t.Fatalf("guarded after a refused share = %+v", row)
	}

	svc.SetProposer(inner)
	if err := svc.shareLocalUsers(context.Background()); err != nil {
		t.Fatal(err)
	}
	row, _ := svc.GetUserByUsername("guarded")
	var mfa clusterModels.SylveUserMFA
	if err := svc.DB.First(&mfa).Error; err != nil || !row.Shared || row.TOTP != secret || mfa.TOTPSecret != secret {
		t.Fatalf("guarded after sharing = %+v, cluster 2FA %+v, %v", row, mfa, err)
	}
}

func TestPasskeyNeedsSecondFactor(t *testing.T) {
	withTOTP := &models.User{TOTP: "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"}
	verified := &webauthn.Credential{Flags: webauthn.CredentialFlags{UserPresent: true, UserVerified: true}}
	presentOnly := &webauthn.Credential{Flags: webauthn.CredentialFlags{UserPresent: true}}
	if passkeyNeedsSecondFactor(withTOTP, verified) {
		t.Error("a user-verified passkey still asked for a code")
	}
	if !passkeyNeedsSecondFactor(withTOTP, presentOnly) {
		t.Error("a passkey without user verification skipped 2FA")
	}
	if passkeyNeedsSecondFactor(&models.User{}, presentOnly) {
		t.Error("asked for a code from a user without 2FA")
	}
}

func TestSecondFactorFailuresReachTheGuard(t *testing.T) {
	svc := newTwoFactorTestService(t)
	user := createLoginTestUser(t, svc, "bob", twoFactorPassword, true)
	secret, _ := enableTwoFactor(t, svc, user.ID, "")
	var reported []string
	svc.SetLoginFailureReporter(func(remoteIP, reason string) {
		reported = append(reported, remoteIP+" "+reason)
	})

	challenge := beginSecondFactor(t, svc, "bob")
	_, _ = svc.FinishSecondFactor(challenge.RequestID, SecondFactorTOTP, wrongCode(t, secret), "203.0.113.9")
	_, _ = svc.FinishSecondFactor(challenge.RequestID, SecondFactorRecovery, "aaaaa-aaaaa", "203.0.113.9")
	want := []string{"203.0.113.9 totp_mismatch", "203.0.113.9 recovery_code_mismatch"}
	if !slices.Equal(reported, want) {
		t.Fatalf("reported %v, want %v", reported, want)
	}
}

func TestAdminSetsUpTwoFactorForAnotherUser(t *testing.T) {
	svc := newTwoFactorTestService(t)
	user := createLoginTestUser(t, svc, "bob", twoFactorPassword, true)
	seedUserToken(t, svc, user.ID, "bob-first")
	seedUserToken(t, svc, user.ID, "bob-second")

	enrollment, err := svc.BeginTOTPEnrollmentFor(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.FinishTOTPEnrollment(user.ID, enrollment.RequestID, wrongCode(t, enrollment.Secret), ""); !errors.Is(err, errInvalidSecondFactor) {
		t.Fatalf("wrong code = %v", err)
	}
	codes, err := svc.FinishTOTPEnrollment(user.ID, enrollment.RequestID, currentCode(t, enrollment.Secret), "")
	if err != nil || len(codes) != recoveryCodeCount {
		t.Fatalf("finish = %v, %v", codes, err)
	}
	if userTokenCount(t, svc, user.ID) != 0 {
		t.Fatal("setting up someone else's 2FA kept their sessions")
	}
	if _, err := svc.BeginTOTPEnrollmentFor(user.ID); !errors.Is(err, errTwoFactorAlreadyEnabled) {
		t.Fatalf("setting up twice = %v", err)
	}

	fresh, err := svc.RegenerateRecoveryCodesFor(user.ID)
	if err != nil || len(fresh) != recoveryCodeCount || slices.Contains(fresh, codes[0]) {
		t.Fatalf("new recovery codes = %v, %v", fresh, err)
	}
	challenge := beginSecondFactor(t, svc, "bob")
	if _, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorRecovery, codes[0], ""); !errors.Is(err, errInvalidSecondFactor) {
		t.Fatalf("a replaced recovery code = %v", err)
	}
	if result, err := svc.FinishSecondFactor(challenge.RequestID, SecondFactorRecovery, fresh[0], ""); err != nil || result.Token == "" {
		t.Fatalf("a new recovery code = %+v, %v", result, err)
	}

	plain := createLoginTestUser(t, svc, "carol", twoFactorPassword, true)
	if _, err := svc.RegenerateRecoveryCodesFor(plain.ID); !errors.Is(err, errTwoFactorNotEnabled) {
		t.Fatalf("recovery codes without 2FA = %v", err)
	}
	oidc := seedUser(t, svc, models.User{Username: "dave@company", Source: clusterModels.UserSourceOIDC})
	if _, err := svc.BeginTOTPEnrollmentFor(oidc.ID); !errors.Is(err, errTwoFactorNotEligible) {
		t.Fatalf("2FA for a realm user = %v", err)
	}
}

func TestUnlockSignInClearsTheBlock(t *testing.T) {
	svc := newTwoFactorTestService(t)
	user := createLoginTestUser(t, svc, "bob", twoFactorPassword, true)
	if status, _ := svc.TwoFactorStatus(user.ID); status.SignInBlockedUntil != nil {
		t.Fatalf("blocked before any failure: %v", status.SignInBlockedUntil)
	}
	for range maxLoginAttempts {
		_, _, _ = svc.CreateJWT("bob", "wrong password", "sylve", false, "")
	}
	status, _ := svc.TwoFactorStatus(user.ID)
	if status.SignInBlockedUntil == nil || time.Until(*status.SignInBlockedUntil) <= 0 {
		t.Fatalf("blocked until = %v, want a time in the future", status.SignInBlockedUntil)
	}
	var limited *LoginRateLimitError
	if _, _, err := svc.CreateJWT("bob", twoFactorPassword, "sylve", false, ""); !errors.As(err, &limited) {
		t.Fatalf("blocked sign-in = %v", err)
	}

	if err := svc.UnlockSignIn(user.ID); err != nil {
		t.Fatal(err)
	}
	if status, _ := svc.TwoFactorStatus(user.ID); status.SignInBlockedUntil != nil {
		t.Fatalf("still blocked after unlocking: %v", status.SignInBlockedUntil)
	}
	if _, token, err := svc.CreateJWT("bob", twoFactorPassword, "sylve", false, ""); err != nil || token == "" {
		t.Fatalf("sign-in after unlocking = %v", err)
	}

	svc.loginAttempts["bob"] = &loginAttempt{factorFailures: maxSecondFactorFailures, factorWindowStart: time.Now().Add(-time.Hour)}
	status, _ = svc.TwoFactorStatus(user.ID)
	if status.SignInBlockedUntil == nil || time.Until(*status.SignInBlockedUntil) < 22*time.Hour {
		t.Fatalf("daily cap blocked until = %v", status.SignInBlockedUntil)
	}
	if err := svc.UnlockSignIn(9999); !errors.Is(err, errTwoFactorUserNotFound) {
		t.Fatalf("unlocking a missing user = %v", err)
	}
}
