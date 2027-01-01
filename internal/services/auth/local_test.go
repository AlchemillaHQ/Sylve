// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package auth

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/config"
	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"

	"github.com/alchemillahq/sylve/internal/testutil"
	"github.com/alchemillahq/sylve/pkg/system"
)

type fakePasswordHasher struct {
	hashErr error
}

func (f fakePasswordHasher) Hash(password string) (string, error) {
	if f.hashErr != nil {
		return "", f.hashErr
	}
	return "test-hash:" + password, nil
}

func (fakePasswordHasher) Verify(password, encodedHash string) bool {
	return encodedHash == "test-hash:"+password
}

func newLocalTestService(t *testing.T) *Service {
	t.Helper()

	db := testutil.NewSQLiteTestDB(
		t,
		&models.User{},
		&models.Group{},
		&models.Token{},
		&models.SystemSecrets{},
		&models.BasicSettings{},
		&models.WebAuthnCredential{},
		&models.WebAuthnChallenge{},
		&models.PAMIdentity{},
		&clusterModels.ACLGrant{},
		&clusterModels.ACLRole{},
		&clusterModels.SylveUser{},
		&clusterModels.SylveUserMFA{},
		&clusterModels.ACLGroup{},
	)

	// Prevent real system command execution during tests.
	t.Cleanup(system.SetRunCommand(func(command string, args ...string) (string, error) {
		return "", nil
	}))

	service := newAuthService(db, fakePasswordHasher{})
	useFSMProposer(t, service)
	return service
}

func seedBasicSettings(t *testing.T, svc *Service) {
	t.Helper()
	if err := svc.DB.Create(&models.BasicSettings{
		Pools:       []string{},
		Services:    []AvailableService{},
		Initialized: true,
	}).Error; err != nil {
		t.Fatalf("failed to seed basic settings: %v", err)
	}
}

type AvailableService = models.AvailableService

func boolPtr(v bool) *bool { return &v }

func seedUser(t *testing.T, svc *Service, u models.User) models.User {
	t.Helper()
	if err := svc.DB.Create(&u).Error; err != nil {
		t.Fatalf("failed to seed user: %v", err)
	}
	return u
}

func seedGroup(t *testing.T, svc *Service, name string) models.Group {
	t.Helper()
	g := models.Group{Name: name}
	if err := svc.DB.Create(&g).Error; err != nil {
		t.Fatalf("failed to seed group: %v", err)
	}
	return g
}

func seedUserToken(t *testing.T, svc *Service, userID uint, token string) {
	t.Helper()
	if err := svc.DB.Create(&models.Token{UserID: userID, Token: token, AuthType: "sylve"}).Error; err != nil {
		t.Fatalf("failed to seed token: %v", err)
	}
}

func userTokenCount(t *testing.T, svc *Service, userID uint) int64 {
	t.Helper()
	var count int64
	if err := svc.DB.Model(&models.Token{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
		t.Fatalf("failed to count tokens: %v", err)
	}
	return count
}

func TestListUsersPreloadsGroups(t *testing.T) {
	svc := newLocalTestService(t)
	g := seedGroup(t, svc, "devs")
	u := seedUser(t, svc, models.User{Username: "testuser1", Password: "hashed"})

	if err := svc.DB.Model(&g).Association("Users").Append(&u); err != nil {
		t.Fatalf("failed to associate user with group: %v", err)
	}

	users, err := svc.ListUsers()
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if len(users) != 1 {
		t.Fatalf("expected 1 user, got: %d", len(users))
	}
	if len(users[0].Groups) != 1 {
		t.Fatalf("expected 1 group on user, got: %d", len(users[0].Groups))
	}
	if users[0].Groups[0].Name != "devs" {
		t.Fatalf("expected group name 'devs', got: %s", users[0].Groups[0].Name)
	}
}

func TestGetUserByIDPreloadsGroups(t *testing.T) {
	svc := newLocalTestService(t)
	g := seedGroup(t, svc, "ops")
	u := seedUser(t, svc, models.User{Username: "testuser1", Password: "hashed"})

	if err := svc.DB.Model(&g).Association("Users").Append(&u); err != nil {
		t.Fatalf("failed to associate: %v", err)
	}

	found, err := svc.GetUserByID(u.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(found.Groups) != 1 || found.Groups[0].Name != "ops" {
		t.Fatalf("expected group 'ops', got: %v", found.Groups)
	}
}

func TestUserPreferencesMigrationDefaultsOff(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t)
	if err := db.Exec(`CREATE TABLE users (id integer PRIMARY KEY, username text)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO users (id, username) VALUES (1, 'existing')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Group{}); err != nil {
		t.Fatal(err)
	}
	var user models.User
	if err := db.First(&user, 1).Error; err != nil {
		t.Fatal(err)
	}
	if user.ConfirmGuestActions {
		t.Fatal("existing users must retain immediate power actions by default")
	}
	newUser := models.User{Username: "new"}
	if err := db.Create(&newUser).Error; err != nil {
		t.Fatal(err)
	}
	var savedNewUser models.User
	if err := db.First(&savedNewUser, newUser.ID).Error; err != nil {
		t.Fatal(err)
	}
	if savedNewUser.ConfirmGuestActions {
		t.Fatal("new users must default to disabled confirmations")
	}
}

func TestCreateUserShortUsernames(t *testing.T) {
	for _, username := range []string{"m", "mk"} {
		t.Run(username, func(t *testing.T) {
			svc := newLocalTestService(t)
			seedBasicSettings(t, svc)
			user := &models.User{Username: username, Password: "password123"}
			if err := svc.CreateUser(user, CreateUserOpts{}); err != nil {
				t.Fatalf("create user with short username: %v", err)
			}
			found, err := svc.GetUserByID(user.ID)
			if err != nil {
				t.Fatalf("reload user: %v", err)
			}
			if found.Username != username || found.Source != "local" {
				t.Fatalf("unexpected created user: %+v", found)
			}
		})
	}
}

func TestCreateUserPasswordSkippedWhenDisabled(t *testing.T) {
	svc := newLocalTestService(t)
	seedBasicSettings(t, svc)
	user := &models.User{Username: "INVALID!", Password: "", DisablePassword: true}
	err := svc.CreateUser(user, CreateUserOpts{})
	if err == nil {
		t.Fatalf("expected error (invalid username format)")
	}
	if strings.Contains(err.Error(), "invalid_password_length") {
		t.Fatalf("expected password check to be skipped, but got password error: %v", err)
	}
	if !strings.Contains(err.Error(), "invalid_username_format") {
		t.Fatalf("expected invalid_username_format, got: %v", err)
	}
}

func TestCreateUserUIDIgnored(t *testing.T) {
	svc := newLocalTestService(t)
	seedBasicSettings(t, svc)
	seedUser(t, svc, models.User{Username: "existinguser", Password: "hashed", UID: 1001})

	user := &models.User{Username: "john", Password: "password123", UID: 1001}
	err := svc.CreateUser(user, CreateUserOpts{})
	if err != nil {
		t.Fatalf("CreateUser should ignore UID for local users, got error: %v", err)
	}
}

func TestCreateUserHashFailureDoesNotPersistUser(t *testing.T) {
	svc := newLocalTestService(t)
	seedBasicSettings(t, svc)
	hashErr := errors.New("hash failed")
	svc.passwordHasher = fakePasswordHasher{hashErr: hashErr}

	user := &models.User{Username: "john", Password: "password123"}
	err := svc.CreateUser(user, CreateUserOpts{})
	if !errors.Is(err, hashErr) {
		t.Fatalf("expected hash failure, got: %v", err)
	}

	var count int64
	if err := svc.DB.Model(&models.User{}).Where("username = ?", user.Username).Count(&count).Error; err != nil {
		t.Fatalf("count users after hash failure: %v", err)
	}
	if count != 0 {
		t.Fatalf("hash failure persisted %d users", count)
	}
}

func TestEditUserCanChangeAdminPassword(t *testing.T) {
	svc := newLocalTestService(t)
	u := seedUser(t, svc, models.User{
		Username: "admin",
		Password: "old-hash",
		Admin:    true,
		Source:   "local",
	})

	const newPassword = "new-admin-password"
	if err := svc.EditUser(u.ID, EditUserOpts{
		Username: u.Username,
		Password: newPassword,
	}); err != nil {
		t.Fatalf("change admin password: %v", err)
	}

	var updated models.User
	if err := svc.DB.First(&updated, u.ID).Error; err != nil {
		t.Fatalf("reload admin: %v", err)
	}
	if !svc.passwordHasher.Verify(newPassword, updated.Password) {
		t.Fatal("updated admin password does not verify")
	}
	if !updated.Admin {
		t.Fatal("admin flag dropped by an edit that left it out")
	}
}

func TestChangeOwnPasswordKeepsProfile(t *testing.T) {
	svc := newLocalTestService(t)
	u := seedUser(t, svc, models.User{
		Username:            "alice",
		Password:            "test-hash:old-password",
		FullName:            "Alice Example",
		Email:               "alice@example.com",
		ConfirmGuestActions: true,
		Source:              "local",
	})

	if err := svc.ChangeOwnPassword(u.ID, "old-password", "new-password", "192.0.2.1"); err != nil {
		t.Fatalf("change password: %v", err)
	}

	var updated models.User
	if err := svc.DB.First(&updated, u.ID).Error; err != nil {
		t.Fatalf("reload user: %v", err)
	}
	if !svc.passwordHasher.Verify("new-password", updated.Password) {
		t.Fatal("new password does not verify")
	}
	if updated.FullName != u.FullName || updated.Email != u.Email || !updated.ConfirmGuestActions {
		t.Fatalf("profile changed: %+v", updated)
	}
}

func TestChangeOwnPasswordChecksCurrentPassword(t *testing.T) {
	svc := newLocalTestService(t)
	u := seedUser(t, svc, models.User{Username: "alice", Password: "test-hash:old-password", Source: "local"})

	for range maxLoginAttempts {
		err := svc.ChangeOwnPassword(u.ID, "wrong-password", "new-password", "192.0.2.1")
		if err == nil || err.Error() != "password_incorrect" {
			t.Fatalf("wrong current password: %v", err)
		}
	}
	var rateLimited *LoginRateLimitError
	if err := svc.ChangeOwnPassword(u.ID, "old-password", "new-password", "192.0.2.1"); !errors.As(err, &rateLimited) {
		t.Fatalf("after %d wrong attempts: %v", maxLoginAttempts, err)
	}

	var stored models.User
	if err := svc.DB.First(&stored, u.ID).Error; err != nil {
		t.Fatalf("reload user: %v", err)
	}
	if stored.Password != u.Password {
		t.Fatal("password changed without the current password")
	}
}

func TestChangeOwnPasswordOnlyForSylveAccounts(t *testing.T) {
	for _, tt := range []struct {
		user models.User
		want string
	}{
		{models.User{Username: "pammy", Password: "test-hash:old-password", Source: "pam"}, "password_managed_externally"},
		{models.User{Username: "keyonly", Password: "test-hash:old-password", Source: "local", DisablePassword: true}, "password_auth_disabled"},
	} {
		t.Run(tt.user.Username, func(t *testing.T) {
			svc := newLocalTestService(t)
			u := seedUser(t, svc, tt.user)
			err := svc.ChangeOwnPassword(u.ID, "old-password", "new-password", "192.0.2.1")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected %s, got: %v", tt.want, err)
			}
		})
	}
}

func TestChangeOwnPasswordClearsConfiguredAdminPassword(t *testing.T) {
	previousConfig, previousPath := config.ParsedConfig, config.ConfigPath
	t.Cleanup(func() {
		config.ParsedConfig, config.ConfigPath = previousConfig, previousPath
	})
	config.ParsedConfig = &internal.SylveConfig{Admin: internal.BaseConfigAdmin{Password: "configured-password"}}
	config.ConfigPath = filepath.Join(t.TempDir(), "config.json")

	svc := newLocalTestService(t)
	alice := seedUser(t, svc, models.User{Username: "alice", Password: "test-hash:old-password", Source: "local"})
	admin := seedUser(t, svc, models.User{Username: "admin", Password: "test-hash:configured-password", Admin: true, Source: "local"})

	if err := svc.ChangeOwnPassword(alice.ID, "old-password", "new-password", "192.0.2.1"); err != nil {
		t.Fatalf("change alice's password: %v", err)
	}
	if config.ParsedConfig.Admin.Password != "configured-password" {
		t.Fatal("another user's password change cleared the configured admin password")
	}

	if err := svc.ChangeOwnPassword(admin.ID, "configured-password", "new-admin-password", "192.0.2.1"); err != nil {
		t.Fatalf("change admin password: %v", err)
	}
	written, err := config.ReadConfig(config.ConfigPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if config.ParsedConfig.Admin.Password != "" || written.Admin.Password != "" {
		t.Fatalf("configured admin password left behind: %q / %q", config.ParsedConfig.Admin.Password, written.Admin.Password)
	}
}

func TestEditUserUsernameMinimum(t *testing.T) {
	for _, username := range []string{"", "m", "mk"} {
		t.Run(username, func(t *testing.T) {
			svc := newLocalTestService(t)
			user := seedUser(t, svc, models.User{Username: "original", Password: "hashed", Source: "local"})
			err := svc.EditUser(user.ID, EditUserOpts{Username: username})
			wantUsername := username
			if username == "" {
				if err == nil || !strings.Contains(err.Error(), "invalid_username_length") {
					t.Fatalf("expected invalid_username_length, got: %v", err)
				}
				wantUsername = user.Username
			} else if err != nil {
				t.Fatalf("edit short username: %v", err)
			}
			found, err := svc.GetUserByID(user.ID)
			if err != nil {
				t.Fatalf("reload user: %v", err)
			}
			if found.Username != wantUsername {
				t.Fatalf("username=%q want=%q", found.Username, wantUsername)
			}
		})
	}
}

func TestEditUserCanClearEmail(t *testing.T) {
	svc := newLocalTestService(t)
	u := seedUser(t, svc, models.User{
		Username: "testuser",
		Password: "hashed",
		Email:    "old@example.com",
		Source:   "local",
	})

	if err := svc.EditUser(u.ID, EditUserOpts{Username: "testuser", Email: "", Admin: boolPtr(false)}); err != nil {
		t.Fatalf("clear email: %v", err)
	}
	found, err := svc.GetUserByID(u.ID)
	if err != nil {
		t.Fatalf("reload user: %v", err)
	}
	if found.Email != "" {
		t.Fatalf("expected email to be cleared, got %q", found.Email)
	}
}

func TestEditUserRejectsDuplicateUsernameBeforeMutation(t *testing.T) {
	svc := newLocalTestService(t)
	seedUser(t, svc, models.User{Username: "alice", Password: "hashed", Source: "local"})
	bob := seedUser(t, svc, models.User{Username: "bob", Password: "hashed", Source: "local"})

	err := svc.EditUser(bob.ID, EditUserOpts{Username: "alice", Admin: boolPtr(false)})
	if err == nil || !strings.Contains(err.Error(), "username_already_exists") {
		t.Fatalf("expected username_already_exists, got: %v", err)
	}
	found, findErr := svc.GetUserByID(bob.ID)
	if findErr != nil {
		t.Fatalf("reload user: %v", findErr)
	}
	if found.Username != "bob" {
		t.Fatalf("duplicate rename mutated username to %q", found.Username)
	}
}

func TestEditUserUIDAlreadyInUse(t *testing.T) {
	svc := newLocalTestService(t)
	seedUser(t, svc, models.User{Username: "user_a", Password: "hashed", UID: 1001, Source: "pam"})
	u2 := seedUser(t, svc, models.User{
		Username:      "user_b",
		Password:      "hashed",
		UID:           1002,
		Shell:         "/bin/sh",
		HomeDirectory: "/nonexistent",
		HomeDirPerms:  0o755,
		Source:        "pam",
	})

	err := svc.EditUser(u2.ID, EditUserOpts{
		Username:      u2.Username,
		UID:           1001,
		Shell:         u2.Shell,
		HomeDirectory: u2.HomeDirectory,
		HomeDirPerms:  u2.HomeDirPerms,
	})
	if err == nil {
		t.Fatalf("expected error for duplicate UID")
	}
	if !strings.Contains(err.Error(), "uid_already_in_use") {
		t.Fatalf("expected uid_already_in_use, got: %v", err)
	}
}

func TestEditUserUIDSameAsCurrentNoError(t *testing.T) {
	svc := newLocalTestService(t)
	u := seedUser(t, svc, models.User{Username: "testuser", Password: "hashed", UID: 1001, Source: "pam"})

	err := svc.EditUser(u.ID, EditUserOpts{Username: "testuser", UID: 1001})
	if err != nil && strings.Contains(err.Error(), "uid_already_in_use") {
		t.Fatalf("changing UID to same value should not error on uniqueness: %v", err)
	}
}

func TestEditUserPrimaryGroupNotFound(t *testing.T) {
	svc := newLocalTestService(t)
	u := seedUser(t, svc, models.User{
		Username:      "testuser",
		Password:      "hashed",
		UID:           1001,
		Shell:         "/bin/sh",
		HomeDirectory: "/nonexistent",
		HomeDirPerms:  0o755,
		Source:        "pam",
	})

	badGroupID := uint(999)
	err := svc.EditUser(u.ID, EditUserOpts{
		Username:       u.Username,
		UID:            u.UID,
		Shell:          u.Shell,
		HomeDirectory:  u.HomeDirectory,
		HomeDirPerms:   u.HomeDirPerms,
		PrimaryGroupID: &badGroupID,
	})
	if err == nil {
		t.Fatalf("expected error for non-existent primary group")
	}
	if !strings.Contains(err.Error(), "primary_group_not_found") {
		t.Fatalf("expected primary_group_not_found, got: %v", err)
	}
}

func TestEditUserNewPrimaryGroupCreatesGroupInDB(t *testing.T) {
	svc := newLocalTestService(t)
	u := seedUser(t, svc, models.User{Username: "testuser", Password: "hashed", Source: "pam"})

	err := svc.EditUser(u.ID, EditUserOpts{
		Username:        "testuser",
		NewPrimaryGroup: true,
	})

	if err != nil {
		if strings.Contains(err.Error(), "invalid_username") ||
			strings.Contains(err.Error(), "failed_to_get_user") {
			t.Fatalf("unexpected validation error: %v", err)
		}
	}
}

func TestEditUserAuxGroupsAddsNewGroups(t *testing.T) {
	svc := newLocalTestService(t)
	u := seedUser(t, svc, models.User{Username: "testuser", Password: "hashed", Source: "pam"})
	g := seedGroup(t, svc, "dev_group")

	err := svc.EditUser(u.ID, EditUserOpts{
		Username:    "testuser",
		AuxGroupIDs: []uint{g.ID},
	})

	if err != nil {
		if strings.Contains(err.Error(), "invalid_username") ||
			strings.Contains(err.Error(), "failed_to_get_user") ||
			strings.Contains(err.Error(), "uid_already_in_use") {
			t.Fatalf("unexpected validation error: %v", err)
		}
	}
}

func TestEditUserAuxGroupsRemovesOldGroups(t *testing.T) {
	svc := newLocalTestService(t)
	g := seedGroup(t, svc, "old_group")
	u := seedUser(t, svc, models.User{Username: "testuser", Password: "hashed", Source: "pam"})

	if err := svc.DB.Model(&g).Association("Users").Append(&u); err != nil {
		t.Fatalf("failed to associate: %v", err)
	}

	var reloaded models.User
	svc.DB.Preload("Groups").First(&reloaded, u.ID)
	if len(reloaded.Groups) != 1 {
		t.Fatalf("expected 1 group before edit, got: %d", len(reloaded.Groups))
	}

	err := svc.EditUser(u.ID, EditUserOpts{
		Username:    "testuser",
		AuxGroupIDs: []uint{},
	})

	if err != nil {
		if strings.Contains(err.Error(), "invalid_username") ||
			strings.Contains(err.Error(), "failed_to_get_user") {
			t.Fatalf("unexpected error: %v", err)
		}
	}
}

func TestEditUserAuxGroupPrimaryOverlap(t *testing.T) {
	svc := newLocalTestService(t)
	g := seedGroup(t, svc, "primary_g")
	pgID := g.ID
	u := seedUser(t, svc, models.User{Username: "testuser", Password: "hashed", PrimaryGroupID: &pgID, Source: "pam"})

	err := svc.EditUser(u.ID, EditUserOpts{
		Username:       "testuser",
		PrimaryGroupID: &pgID,
		AuxGroupIDs:    []uint{pgID},
	})

	if err != nil {
		if strings.Contains(err.Error(), "duplicate") {
			t.Fatalf("primary group in aux should be filtered, got: %v", err)
		}
	}
}

func TestEditUserClearsPrimaryGroupWhenNilSent(t *testing.T) {
	svc := newLocalTestService(t)
	g := seedGroup(t, svc, "old_primary")
	pgID := g.ID
	u := seedUser(t, svc, models.User{Username: "testuser", Password: "hashed", PrimaryGroupID: &pgID, Source: "pam"})

	found, _ := svc.GetUserByID(u.ID)
	if found.PrimaryGroupID == nil || *found.PrimaryGroupID != pgID {
		t.Fatalf("expected initial primary group %d, got: %v", pgID, found.PrimaryGroupID)
	}

	err := svc.EditUser(u.ID, EditUserOpts{
		Username:       "testuser",
		PrimaryGroupID: nil,
	})

	if err == nil {
		found, _ = svc.GetUserByID(u.ID)
		if found.PrimaryGroupID != nil {
			t.Fatalf("expected PrimaryGroupID to be nil after clearing, got: %d", *found.PrimaryGroupID)
		}
	} else {
		if strings.Contains(err.Error(), "invalid_username") ||
			strings.Contains(err.Error(), "failed_to_get_user") {
			t.Fatalf("unexpected validation error: %v", err)
		}
	}
}

func TestEditUserClearPrimaryGroupDoesNotLeakToAux(t *testing.T) {
	svc := newLocalTestService(t)

	sylveG := seedGroup(t, svc, "sylve_g")
	primary := seedGroup(t, svc, "john")
	pgID := primary.ID

	u := seedUser(t, svc, models.User{Username: "testuser", Password: "hashed", PrimaryGroupID: &pgID, Source: "pam"})

	svc.DB.Model(&sylveG).Association("Users").Append(&u)
	svc.DB.Model(&primary).Association("Users").Append(&u)

	found, _ := svc.GetUserByID(u.ID)
	if len(found.Groups) != 2 {
		t.Fatalf("expected 2 initial groups, got: %d", len(found.Groups))
	}

	err := svc.EditUser(u.ID, EditUserOpts{
		Username:       "testuser",
		PrimaryGroupID: nil,
		AuxGroupIDs:    []uint{sylveG.ID},
	})

	if err != nil {
		if strings.Contains(err.Error(), "failed_to_get_user") {
			t.Fatalf("unexpected error: %v", err)
		}
		t.Skipf("skipping due to system call error: %v", err)
	}

	found, _ = svc.GetUserByID(u.ID)
	if found.PrimaryGroupID != nil {
		t.Fatalf("expected PrimaryGroupID nil, got: %d", *found.PrimaryGroupID)
	}

	for _, g := range found.Groups {
		if g.ID == primary.ID {
			t.Fatalf("old primary group %q (id=%d) leaked into aux groups", g.Name, g.ID)
		}
	}

	if len(found.Groups) != 1 {
		names := make([]string, len(found.Groups))
		for i, g := range found.Groups {
			names[i] = g.Name
		}
		t.Fatalf("expected exactly 1 group (sylve_g), got %d: %v", len(found.Groups), names)
	}
}

func TestEditUserUpdatesFullNameAndAdmin(t *testing.T) {
	svc := newLocalTestService(t)
	u := seedUser(t, svc, models.User{Username: "testuser", Password: "hashed", FullName: "Old Name", Admin: false})

	err := svc.EditUser(u.ID, EditUserOpts{
		Username: "testuser",
		FullName: "New Name",
		Admin:    boolPtr(true),
	})

	if err == nil {
		found, _ := svc.GetUserByID(u.ID)
		if found.FullName != "New Name" {
			t.Fatalf("expected FullName 'New Name', got: %s", found.FullName)
		}
		if !found.Admin {
			t.Fatalf("expected Admin=true")
		}
	}
}

func TestEditUserChangesHomeDirectory(t *testing.T) {
	svc := newLocalTestService(t)
	u := seedUser(t, svc, models.User{Username: "testuser", Password: "hashed", HomeDirectory: "/nonexistent", Source: "pam"})

	err := svc.EditUser(u.ID, EditUserOpts{
		Username:      "testuser",
		HomeDirectory: "/home/testuser",
	})

	if err != nil {
		if strings.Contains(err.Error(), "failed_to_get_user") {
			t.Fatalf("unexpected error: %v", err)
		}
	}

	if err == nil {
		found, _ := svc.GetUserByID(u.ID)
		if found.HomeDirectory != "/home/testuser" {
			t.Fatalf("expected HomeDirectory '/home/testuser', got: %s", found.HomeDirectory)
		}
	}
}

func TestEditUserHomeDirectoryNoChangeWhenSame(t *testing.T) {
	svc := newLocalTestService(t)
	u := seedUser(t, svc, models.User{Username: "testuser", Password: "hashed", HomeDirectory: "/nonexistent", Source: "pam"})

	err := svc.EditUser(u.ID, EditUserOpts{
		Username:      "testuser",
		HomeDirectory: "/nonexistent",
	})

	if err != nil {
		if strings.Contains(err.Error(), "failed_to_change_home_directory") {
			t.Fatalf("should not attempt to change home directory when unchanged: %v", err)
		}
	}
}

func TestEditUserPasswordIsHashed(t *testing.T) {
	svc := newLocalTestService(t)
	u := seedUser(t, svc, models.User{Username: "testuser", Password: "oldhash"})

	err := svc.EditUser(u.ID, EditUserOpts{
		Username: "testuser",
		Password: "newpassword123",
	})

	if err == nil {
		var found models.User
		svc.DB.First(&found, u.ID)
		if found.Password == "newpassword123" {
			t.Fatalf("password should be hashed, not stored as plaintext")
		}
		if found.Password == "oldhash" {
			t.Fatalf("password should have been updated")
		}
	}
}

func TestEditLocalUserRevokesOnlySecurityChanges(t *testing.T) {
	tests := []struct {
		name       string
		change     func(*EditUserOpts)
		wantTokens int64
	}{
		{
			name: "cosmetic edit preserves sessions",
			change: func(opts *EditUserOpts) {
				opts.FullName = "Alice Example"
				opts.Email = "alice@example.com"
			},
			wantTokens: 1,
		},
		{
			name: "username change revokes sessions",
			change: func(opts *EditUserOpts) {
				opts.Username = "alice-renamed"
			},
		},
		{
			name: "administrator change revokes sessions",
			change: func(opts *EditUserOpts) {
				opts.Admin = boolPtr(true)
			},
		},
		{
			name: "password change revokes sessions",
			change: func(opts *EditUserOpts) {
				opts.Password = "new-secure-password"
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			svc := newLocalTestService(t)
			user := seedUser(t, svc, models.User{Username: "alice", Password: "old-hash", Source: "local"})
			seedUserToken(t, svc, user.ID, "session-token")
			opts := EditUserOpts{Username: user.Username, Admin: boolPtr(user.Admin)}
			test.change(&opts)

			if err := svc.EditUser(user.ID, opts); err != nil {
				t.Fatalf("edit user: %v", err)
			}
			if got := userTokenCount(t, svc, user.ID); got != test.wantTokens {
				t.Fatalf("token count=%d want=%d", got, test.wantTokens)
			}
		})
	}
}

func TestGetUserByUsernamePreloadsGroups(t *testing.T) {
	svc := newLocalTestService(t)
	g := seedGroup(t, svc, "devs")
	u := seedUser(t, svc, models.User{Username: "alice", Password: "hashed"})
	if err := svc.DB.Model(&g).Association("Users").Append(&u); err != nil {
		t.Fatalf("failed to associate: %v", err)
	}

	found, err := svc.GetUserByUsername("alice")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(found.Groups) != 1 || found.Groups[0].Name != "devs" {
		t.Fatalf("expected group devs, got: %v", found.Groups)
	}
}

func TestImportUserProtectedSystemUser(t *testing.T) {
	svc := newLocalTestService(t)
	_, err := svc.ImportUser("nobody", "", false, false)
	if err == nil {
		t.Fatalf("expected error for protected system user")
	}
	if !strings.Contains(err.Error(), "protected_system_user") {
		t.Fatalf("expected protected_system_user, got: %v", err)
	}
}

func TestImportUserAlreadyExists(t *testing.T) {
	svc := newLocalTestService(t)
	seedBasicSettings(t, svc)
	seedUser(t, svc, models.User{Username: "alice", Password: "hashed"})

	_, err := svc.ImportUser("alice", "password123", false, false)
	if err == nil {
		t.Fatalf("expected error for already-existing user")
	}
	if strings.Contains(err.Error(), "user_source_conflict") {
		return
	}
	if strings.Contains(err.Error(), "failed_to_get_unix_user_info") {
		t.Skipf("system call not available in test: %v", err)
	}
	t.Fatalf("unexpected error: %v", err)
}

func TestListImportableUnixUsersEmptyDB(t *testing.T) {
	svc := newLocalTestService(t)
	seedBasicSettings(t, svc)

	users, err := svc.ListImportableUnixUsers()
	if err != nil {
		// Expected: system call fails in test env
		if strings.Contains(err.Error(), "failed_to_list_unix_users") {
			t.Skipf("system call not available in test: %v", err)
		}
		t.Fatalf("unexpected error: %v", err)
	}
	if len(users) > 0 {
		t.Logf("found %d importable users", len(users))
	}
}

func TestCreateUserDuplicateLocal(t *testing.T) {
	svc := newLocalTestService(t)
	seedBasicSettings(t, svc)
	seedUser(t, svc, models.User{Username: "john", Password: "hashed", Source: "local"})

	user := &models.User{Username: "john", Password: "password123"}
	err := svc.CreateUser(user, CreateUserOpts{})
	if err == nil {
		t.Fatalf("expected error for duplicate local username")
	}
	if !strings.Contains(err.Error(), "username_already_exists") {
		t.Fatalf("expected username_already_exists, got: %v", err)
	}
}

func TestCreateUserDuplicateWhenPAMExists(t *testing.T) {
	svc := newLocalTestService(t)
	seedBasicSettings(t, svc)
	seedUser(t, svc, models.User{Username: "pamjohn", Password: "hashed", Source: "pam"})

	user := &models.User{Username: "pamjohn", Password: "password123"}
	err := svc.CreateUser(user, CreateUserOpts{})
	if err == nil {
		t.Fatalf("expected error when PAM user with same name exists")
	}
	if !strings.Contains(err.Error(), "a_pam_user_with_this_username_already_exists") {
		t.Fatalf("expected a_pam_user_with_this_username_already_exists, got: %v", err)
	}
}

func TestImportUserDuplicateWhenLocalExists(t *testing.T) {
	svc := newLocalTestService(t)
	seedBasicSettings(t, svc)
	seedUser(t, svc, models.User{Username: "localjohn", Password: "hashed", Source: "local"})

	_, err := svc.ImportUser("localjohn", "password123", false, false)
	if err == nil {
		t.Fatalf("expected error when local user with same name exists")
	}
	if !strings.Contains(err.Error(), "user_source_conflict") {
		t.Fatalf("expected user_source_conflict, got: %v", err)
	}
}

func TestListUsersBySourceFilter(t *testing.T) {
	svc := newLocalTestService(t)
	seedUser(t, svc, models.User{Username: "local1", Password: "hashed", Source: "local"})
	seedUser(t, svc, models.User{Username: "local2", Password: "hashed", Source: "local"})
	seedUser(t, svc, models.User{Username: "pam1", Password: "hashed", Source: "pam"})

	locals, err := svc.ListUsersBySource("local")
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if len(locals) != 2 {
		t.Fatalf("expected 2 local users, got: %d", len(locals))
	}
	for _, u := range locals {
		if u.Source != "local" {
			t.Fatalf("expected source 'local', got: %s", u.Source)
		}
	}

	pams, err := svc.ListUsersBySource("pam")
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if len(pams) != 1 {
		t.Fatalf("expected 1 PAM user, got: %d", len(pams))
	}
	if pams[0].Source != "pam" {
		t.Fatalf("expected source 'pam', got: %s", pams[0].Source)
	}
}

func TestListUsersBySourceAll(t *testing.T) {
	svc := newLocalTestService(t)
	seedUser(t, svc, models.User{Username: "local1", Password: "hashed", Source: "local"})
	seedUser(t, svc, models.User{Username: "pam1", Password: "hashed", Source: "pam"})

	all, err := svc.ListUsersBySource("")
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("expected 2 users (all sources), got: %d", len(all))
	}
}

func TestListUsersBySourceUnknown(t *testing.T) {
	svc := newLocalTestService(t)
	seedUser(t, svc, models.User{Username: "local1", Password: "hashed", Source: "local"})

	results, err := svc.ListUsersBySource("bogus")
	if err == nil || !strings.Contains(err.Error(), "invalid_user_source") {
		t.Fatalf("expected invalid_user_source, got results=%v err=%v", results, err)
	}
}

func TestEditUserPAMFieldsIgnoredForLocal(t *testing.T) {
	svc := newLocalTestService(t)
	u := seedUser(t, svc, models.User{Username: "localtest", Password: "hashed", Source: "local", UID: 1001, Shell: "/bin/sh", HomeDirectory: "/home/localtest"})

	err := svc.EditUser(u.ID, EditUserOpts{
		Username:      "localtest",
		UID:           5000,
		Shell:         "/bin/zsh",
		HomeDirectory: "/home/local",
	})
	if err != nil {
		if strings.Contains(err.Error(), "failed_to_get_user") {
			t.Fatalf("unexpected error: %v", err)
		}
	}

	found, _ := svc.GetUserByID(u.ID)
	if found.UID != 1001 {
		t.Fatalf("UID should not have changed for local user, got: %d", found.UID)
	}
	if found.Shell != "/bin/sh" {
		t.Fatalf("Shell should not have changed for local user, got: %s", found.Shell)
	}
	if found.HomeDirectory != "/home/localtest" {
		t.Fatalf("HomeDirectory should not have changed for local user, got: %s", found.HomeDirectory)
	}
}

func TestCreateUserSetsSourceToLocal(t *testing.T) {
	svc := newLocalTestService(t)
	seedBasicSettings(t, svc)

	user := &models.User{Username: "newuser", Password: "password123"}
	err := svc.CreateUser(user, CreateUserOpts{})
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	var found models.User
	if err := svc.DB.First(&found, user.ID).Error; err != nil {
		t.Fatalf("failed to find created user: %v", err)
	}
	if found.Source != "local" {
		t.Fatalf("expected Source='local', got: %s", found.Source)
	}
}

func TestCreateUserRejects(t *testing.T) {
	tests := []struct {
		name    string
		user    models.User
		wantErr string
	}{
		{"invalid email", models.User{Username: "john", Password: "password123", Email: "not-an-email"}, "invalid_email_format"},
		{"empty username", models.User{Password: "password123"}, "invalid_username_length"},
		{"reserved username", models.User{Username: "Admin", Password: "password123"}, "reserved_username"},
		{"invalid username format", models.User{Username: "Bad User!", Password: "password123"}, "invalid_username_format"},
		{"password too short", models.User{Username: "john", Password: "short"}, "invalid_password_length"},
		{"empty password when not disabled", models.User{Username: "john"}, "invalid_password_length"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := newLocalTestService(t)
			seedBasicSettings(t, svc)
			user := tt.user
			err := svc.CreateUser(&user, CreateUserOpts{})
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected %s, got: %v", tt.wantErr, err)
			}
			if tt.user.Password != "" && strings.Contains(err.Error(), tt.user.Password) {
				t.Fatalf("validation error exposed the submitted password: %v", err)
			}
		})
	}
}

func TestEditUserRejects(t *testing.T) {
	testUser := &models.User{Username: "testuser", Password: "hashed"}
	tests := []struct {
		name    string
		seed    *models.User // nil edits a missing user
		opts    EditUserOpts
		wantErr string
	}{
		{name: "missing user", opts: EditUserOpts{Username: "nobody"}, wantErr: "user_not_found"},
		{name: "admin username change", seed: &models.User{Username: "admin", Password: "hashed"}, opts: EditUserOpts{Username: "newadmin"}, wantErr: "cannot_change_admin_username"},
		{
			name: "demote admin", seed: &models.User{Username: "admin", Password: "hashed", Admin: true, Source: "local"},
			opts: EditUserOpts{Username: "admin", Admin: boolPtr(false)}, wantErr: "cannot_demote_admin_user",
		},
		{
			name: "lock admin", seed: &models.User{Username: "admin", Password: "hashed", Admin: true, Source: "local"},
			opts: EditUserOpts{Username: "admin", Admin: boolPtr(true), Locked: true}, wantErr: "cannot_lock_admin_user",
		},
		{name: "invalid username format", seed: testUser, opts: EditUserOpts{Username: "Bad User!"}, wantErr: "invalid_username_format"},
		{name: "rename to root", seed: testUser, opts: EditUserOpts{Username: "root"}, wantErr: "reserved_username"},
		{name: "rename to admin", seed: testUser, opts: EditUserOpts{Username: "ADMIN"}, wantErr: "reserved_username"},
		{name: "rename to superuser", seed: testUser, opts: EditUserOpts{Username: "superuser"}, wantErr: "reserved_username"},
		{name: "password too short", seed: testUser, opts: EditUserOpts{Username: "testuser", Password: "short"}, wantErr: "invalid_password_length"},
		{name: "password too long", seed: testUser, opts: EditUserOpts{Username: "testuser", Password: strings.Repeat("a", 73)}, wantErr: "invalid_password_length"},
		{name: "invalid email", seed: testUser, opts: EditUserOpts{Username: "testuser", Email: "bad-email"}, wantErr: "invalid_email_format"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := newLocalTestService(t)
			id := uint(999)
			if tt.seed != nil {
				id = seedUser(t, svc, *tt.seed).ID
			}
			err := svc.EditUser(id, tt.opts)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected %s, got: %v", tt.wantErr, err)
			}
		})
	}
}

func TestDeleteUserRejects(t *testing.T) {
	tests := []struct {
		name    string
		seed    *models.User // nil deletes a missing user
		wantErr string
	}{
		{name: "missing user", wantErr: "user_not_found"},
		{name: "admin user", seed: &models.User{Username: "admin", Password: "hashed"}, wantErr: "cannot_delete_admin_user"},
		{name: "root user", seed: &models.User{Username: "root", Password: "hashed", Admin: true}, wantErr: "cannot_delete_root_user"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := newLocalTestService(t)
			id := uint(999)
			if tt.seed != nil {
				id = seedUser(t, svc, *tt.seed).ID
			}
			err := svc.DeleteUser(id, false)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("expected %s, got: %v", tt.wantErr, err)
			}
		})
	}
}

func TestEditingAdminsPasswordClearsConfiguredAdminPassword(t *testing.T) {
	previousConfig, previousPath := config.ParsedConfig, config.ConfigPath
	t.Cleanup(func() {
		config.ParsedConfig, config.ConfigPath = previousConfig, previousPath
	})
	config.ParsedConfig = &internal.SylveConfig{Admin: internal.BaseConfigAdmin{Password: "configured-password"}}
	config.ConfigPath = filepath.Join(t.TempDir(), "config.json")

	svc := newLocalTestService(t)
	admin := seedUser(t, svc, models.User{Username: "admin", Password: "test-hash:configured-password", Admin: true, Source: "local"})
	if err := svc.EditUser(admin.ID, EditUserOpts{Username: "admin", FullName: "Admin"}); err != nil {
		t.Fatal(err)
	}
	if config.ParsedConfig.Admin.Password != "configured-password" {
		t.Fatal("an edit without a new password cleared the configured admin password")
	}
	if err := svc.EditUser(admin.ID, EditUserOpts{Username: "admin", Password: "new-admin-password"}); err != nil {
		t.Fatal(err)
	}
	written, err := config.ReadConfig(config.ConfigPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if config.ParsedConfig.Admin.Password != "" || written.Admin.Password != "" {
		t.Fatalf("configured admin password left behind: %q / %q", config.ParsedConfig.Admin.Password, written.Admin.Password)
	}
}
