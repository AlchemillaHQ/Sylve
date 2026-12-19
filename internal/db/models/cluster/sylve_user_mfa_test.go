// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/alchemillahq/sylve/internal/db/models"
	"gorm.io/gorm"
)

const (
	mfaSecret      = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	otherMFASecret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
)

func newMFATestFSM(t *testing.T) (*gorm.DB, func(commandType, action string, payload any) error) {
	t.Helper()
	db := newClusterModelTestDB(t)
	fsm := NewFSMDispatcher(db)
	RegisterDefaultHandlers(fsm)
	return db, func(commandType, action string, payload any) error {
		t.Helper()
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		return applyFSMCommand(t, fsm, Command{Type: commandType, Action: action, Data: raw})
	}
}

func codeHashes(codes ...string) models.StringList {
	hashes := make(models.StringList, len(codes))
	for i, code := range codes {
		hashes[i] = models.TokenHash(code)
	}
	return hashes
}

func tokenValues(t *testing.T, db *gorm.DB, userID uint) []string {
	t.Helper()
	var values []string
	if err := db.Model(&models.Token{}).Where("user_id = ?", userID).Order("token").Pluck("token", &values).Error; err != nil {
		t.Fatal(err)
	}
	return values
}

func TestSylveUserMFAMirrorsAndKeepsTheChangingSession(t *testing.T) {
	db, apply := newMFATestFSM(t)
	if err := apply("sylve_user", "create", SylveUser{Username: "alice", Password: "hash-a"}); err != nil {
		t.Fatal(err)
	}
	alice := userRow(t, db, "alice")
	seedRows(t, db, &models.Token{UserID: alice.ID, Token: "keep"}, &models.Token{UserID: alice.ID, Token: "other"})

	if err := apply("sylve_user_mfa", "set", SylveUserMFASet{
		Username: "alice", TOTPSecret: mfaSecret, RecoveryCodes: codeHashes("one", "two"), KeepTokenHash: models.TokenHash("keep"),
	}); err != nil {
		t.Fatal(err)
	}
	row := userRow(t, db, "alice")
	if row.TOTP != mfaSecret || !slices.Equal(row.RecoveryCodes, codeHashes("one", "two")) {
		t.Fatalf("after enabling: %+v", row)
	}
	if tokens := tokenValues(t, db, alice.ID); !slices.Equal(tokens, []string{"keep"}) {
		t.Fatalf("sessions after enabling = %v, want only the one that enabled it", tokens)
	}

	seedRows(t, db, &models.Token{UserID: alice.ID, Token: "later"})
	if err := db.Model(&models.User{}).Where("id = ?", alice.ID).Update("totp_last_step", 5).Error; err != nil {
		t.Fatal(err)
	}
	if err := apply("sylve_user_mfa", "set", SylveUserMFASet{Username: "alice", TOTPSecret: mfaSecret, RecoveryCodes: codeHashes("three")}); err != nil {
		t.Fatal(err)
	}
	row = userRow(t, db, "alice")
	if !slices.Equal(row.RecoveryCodes, codeHashes("three")) || row.TOTPLastStep != 5 || len(tokenValues(t, db, alice.ID)) != 2 {
		t.Fatalf("after new recovery codes: %+v, sessions %v; want codes replaced and nothing else touched", row, tokenValues(t, db, alice.ID))
	}

	if err := apply("sylve_user_mfa", "use_recovery_code", SylveUserRecoveryCodeUse{Username: "alice", CodeHash: models.TokenHash("three")}); err != nil {
		t.Fatal(err)
	}
	if row := userRow(t, db, "alice"); len(row.RecoveryCodes) != 0 || row.TOTP != mfaSecret {
		t.Fatalf("after using the last code: %+v", row)
	}
	err := apply("sylve_user_mfa", "use_recovery_code", SylveUserRecoveryCodeUse{Username: "alice", CodeHash: models.TokenHash("three")})
	if !errors.Is(err, ErrRecoveryCodeNotFound) {
		t.Fatalf("second use of a code = %v, want ErrRecoveryCodeNotFound", err)
	}

	if err := apply("sylve_user_mfa", "set", SylveUserMFASet{Username: "alice", TOTPSecret: otherMFASecret}); err != nil {
		t.Fatal(err)
	}
	row = userRow(t, db, "alice")
	if row.TOTP != otherMFASecret || row.TOTPLastStep != 0 || len(tokenValues(t, db, alice.ID)) != 0 {
		t.Fatalf("after a new secret: %+v, sessions %v; want all ended and the step reset", row, tokenValues(t, db, alice.ID))
	}

	seedRows(t, db, &models.Token{UserID: alice.ID, Token: "keep"}, &models.Token{UserID: alice.ID, Token: "other"})
	if err := apply("sylve_user_mfa", "clear", SylveUserMFAClear{Username: "alice", KeepTokenHash: models.TokenHash("keep")}); err != nil {
		t.Fatal(err)
	}
	row = userRow(t, db, "alice")
	var left int64
	db.Model(&SylveUserMFA{}).Count(&left)
	if row.TOTP != "" || len(row.RecoveryCodes) != 0 || left != 0 || !slices.Equal(tokenValues(t, db, alice.ID), []string{"keep"}) {
		t.Fatalf("after disabling: %+v, mfa rows %d, sessions %v", row, left, tokenValues(t, db, alice.ID))
	}
	if err := apply("sylve_user_mfa", "clear", SylveUserMFAClear{Username: "alice"}); err != nil {
		t.Fatalf("clearing again: %v", err)
	}
}

func TestSylveUserMFARejectsBadInput(t *testing.T) {
	_, apply := newMFATestFSM(t)
	if err := apply("sylve_user", "create", SylveUser{Username: "alice", Password: "hash-a"}); err != nil {
		t.Fatal(err)
	}
	tooMany := make(models.StringList, MaxRecoveryCodes+1)
	for i := range tooMany {
		tooMany[i] = models.TokenHash(string(rune('a' + i)))
	}
	for name, set := range map[string]SylveUserMFASet{
		"unknown user":       {Username: "nobody", TOTPSecret: mfaSecret},
		"empty secret":       {Username: "alice"},
		"bad secret":         {Username: "alice", TOTPSecret: "not base32!"},
		"bad code hash":      {Username: "alice", TOTPSecret: mfaSecret, RecoveryCodes: models.StringList{"plain-code"}},
		"too many codes":     {Username: "alice", TOTPSecret: mfaSecret, RecoveryCodes: tooMany},
		"uppercase hex hash": {Username: "alice", TOTPSecret: mfaSecret, RecoveryCodes: models.StringList{"AB" + models.TokenHash("x")[2:]}},
	} {
		if err := apply("sylve_user_mfa", "set", set); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := apply("sylve_user_mfa", "use_recovery_code", SylveUserRecoveryCodeUse{Username: "alice", CodeHash: models.TokenHash("x")}); !errors.Is(err, ErrRecoveryCodeNotFound) {
		t.Fatalf("recovery code without 2FA = %v", err)
	}
}

func TestSylveUserMFAFollowsRenameAndDelete(t *testing.T) {
	db, apply := newMFATestFSM(t)
	if err := apply("sylve_user", "create", SylveUser{Username: "alice", Password: "hash-a"}); err != nil {
		t.Fatal(err)
	}
	if err := apply("sylve_user_mfa", "set", SylveUserMFASet{Username: "alice", TOTPSecret: mfaSecret}); err != nil {
		t.Fatal(err)
	}
	if err := apply("sylve_user", "rename", SylveUserRename{From: "alice", To: "alicia"}); err != nil {
		t.Fatal(err)
	}
	if row := userRow(t, db, "alicia"); row == nil || row.TOTP != mfaSecret {
		t.Fatalf("renamed user = %+v, want 2FA kept", row)
	}
	if err := apply("sylve_user", "delete", SylveUser{Username: "alicia"}); err != nil {
		t.Fatal(err)
	}
	var left int64
	db.Model(&SylveUserMFA{}).Count(&left)
	if left != 0 {
		t.Fatalf("2FA rows after delete = %d", left)
	}
	if err := apply("sylve_user", "create", SylveUser{Username: "alicia", Password: "hash-new"}); err != nil {
		t.Fatal(err)
	}
	if row := userRow(t, db, "alicia"); row == nil || row.TOTP != "" {
		t.Fatalf("new user with the old name = %+v, want no 2FA", row)
	}
}

func TestCreateWithMFAOnlyAttachesToANewUser(t *testing.T) {
	db, apply := newMFATestFSM(t)
	own := models.User{Username: "carol", Password: "hash-c", Source: "local", TOTP: mfaSecret, RecoveryCodes: codeHashes("one")}
	pam := models.User{Username: "dave", Password: "pam", Source: "pam", TOTP: otherMFASecret}
	seedRows(t, db, &own, &pam)
	seedRows(t, db, &models.Token{UserID: own.ID, Token: "session"})
	if err := apply("sylve_user", "create", SylveUser{Username: "bob", Password: "hash-b"}); err != nil {
		t.Fatal(err)
	}

	if err := apply("sylve_user", "create_with_mfa", SylveUserCreateWithMFA{
		User: SylveUser{Username: "bob", Password: "hash-elsewhere"},
		MFA:  SylveUserMFASet{Username: "bob", TOTPSecret: mfaSecret},
	}); err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Model(&SylveUserMFA{}).Count(&count)
	if row := userRow(t, db, "bob"); count != 0 || row.TOTP != "" {
		t.Fatalf("taken name: mfa rows %d, bob %+v; want the 2FA dropped", count, row)
	}

	if err := apply("sylve_user", "create_with_mfa", SylveUserCreateWithMFA{
		User: SylveUser{Username: "carol", Password: "hash-c"},
		MFA:  SylveUserMFASet{Username: "carol", TOTPSecret: mfaSecret, RecoveryCodes: codeHashes("one")},
	}); err != nil {
		t.Fatal(err)
	}
	row := userRow(t, db, "carol")
	if row.ID != own.ID || !row.Shared || row.TOTP != mfaSecret || !slices.Equal(row.RecoveryCodes, codeHashes("one")) ||
		len(tokenValues(t, db, own.ID)) != 1 {
		t.Fatalf("shared own account = %+v; want it adopted with its 2FA and session", row)
	}

	if err := apply("sylve_user", "create_with_mfa", SylveUserCreateWithMFA{
		User: SylveUser{Username: "dave", Password: "hash-d"},
		MFA:  SylveUserMFASet{Username: "dave", TOTPSecret: mfaSecret},
	}); err != nil {
		t.Fatal(err)
	}
	if row := userRow(t, db, "dave"); row.Source != "pam" || row.TOTP != otherMFASecret {
		t.Fatalf("PAM user with the same name = %+v, want it untouched", row)
	}

	if err := apply("sylve_user", "create_with_mfa", SylveUserCreateWithMFA{
		User: SylveUser{Username: "erin", Password: "hash-e"},
		MFA:  SylveUserMFASet{Username: "someone-else", TOTPSecret: mfaSecret},
	}); err == nil {
		t.Fatal("accepted 2FA for a different user")
	}
}

func TestSnapshotRestoreCarriesSylveUserMFA(t *testing.T) {
	source, apply := newMFATestFSM(t)
	if err := apply("sylve_user", "create", SylveUser{Username: "alice", Password: "hash-a"}); err != nil {
		t.Fatal(err)
	}
	if err := apply("sylve_user_mfa", "set", SylveUserMFASet{Username: "alice", TOTPSecret: mfaSecret, RecoveryCodes: codeHashes("one")}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := captureClusterSnapshot(source)
	if err != nil {
		t.Fatal(err)
	}

	destination := newClusterModelTestDB(t)
	alice := models.User{Username: "alice", Password: "hash-a", Source: "local", Shared: true}
	seedRows(t, destination, &alice, &SylveUser{Username: "alice", Password: "hash-a"})
	seedRows(t, destination, &models.Token{UserID: alice.ID, Token: "before-2fa"})
	if err := NewFSMDispatcher(destination).Restore(snapshotReader(t, snapshot)); err != nil {
		t.Fatal(err)
	}
	row := userRow(t, destination, "alice")
	if row.TOTP != mfaSecret || !slices.Equal(row.RecoveryCodes, codeHashes("one")) || tokenCount(t, destination, alice.ID) != 0 {
		t.Fatalf("after restore: %+v, sessions %d; want 2FA on and the earlier session ended", row, tokenCount(t, destination, alice.ID))
	}
}
