//go:build freebsd

// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package auth

import (
	"errors"
	"sync/atomic"
	"testing"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/config"
	"github.com/alchemillahq/sylve/internal/db/models"
	"github.com/alchemillahq/sylve/pkg/system"
	"github.com/msteinert/pam/v2"
)

func TestAuthenticatePAMUsesConfiguredService(t *testing.T) {
	originalAuthenticate, originalConfig := pamAuthenticate, config.ParsedConfig
	t.Cleanup(func() {
		pamAuthenticate, config.ParsedConfig = originalAuthenticate, originalConfig
	})

	tests := []struct {
		name    string
		config  *internal.SylveConfig
		service string
	}{
		{name: "no config", service: "login"},
		{name: "default service", config: &internal.SylveConfig{}, service: "login"},
		{
			name:    "custom service",
			config:  &internal.SylveConfig{Auth: internal.AuthConfig{PAMService: "sylve"}},
			service: "sylve",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			config.ParsedConfig = test.config
			startErr := errors.New("PAM start failed")
			calls := 0
			pamAuthenticate = func(service, _, _ string) error {
				calls++
				if service != test.service {
					t.Fatalf("PAM service = %q, want %q", service, test.service)
				}
				return startErr
			}

			valid, err := (&Service{}).AuthenticatePAM("alice", "test-password")
			if valid || !errors.Is(err, startErr) {
				t.Fatalf("AuthenticatePAM = (%t, %v), want (false, %v)", valid, err, startErr)
			}
			if calls != 1 {
				t.Fatalf("PAM start called %d times, want one attempt without fallback", calls)
			}
		})
	}
}

func TestAuthenticatePAMRejectsWrongCredentialsWithoutAnError(t *testing.T) {
	original := pamAuthenticate
	t.Cleanup(func() { pamAuthenticate = original })

	for _, test := range []struct {
		pamErr  error
		valid   bool
		wantErr bool
	}{
		{nil, true, false},
		{pam.ErrAuth, false, false},
		{pam.ErrUserUnknown, false, false},
		{pam.ErrAuthinfoUnavail, false, true},
	} {
		pamAuthenticate = func(string, string, string) error { return test.pamErr }
		valid, err := (&Service{}).AuthenticatePAM("alice", "secret")
		if valid != test.valid || (err != nil) != test.wantErr {
			t.Errorf("PAM result %v: AuthenticatePAM = (%t, %v)", test.pamErr, valid, err)
		}
	}
}

func TestAuthenticatePAMRefusesNULBytes(t *testing.T) {
	original := pamAuthenticate
	t.Cleanup(func() { pamAuthenticate = original })
	pamAuthenticate = func(string, string, string) error {
		t.Fatal("PAM was handed a string C would cut short at the NUL")
		return nil
	}

	for _, creds := range [][2]string{{"root\x00your_mom", "secret"}, {"root", "secret\x00junk"}} {
		if valid, err := (&Service{}).AuthenticatePAM(creds[0], creds[1]); valid || err != nil {
			t.Errorf("AuthenticatePAM(%q, %q) = (%t, %v), want (false, nil)", creds[0], creds[1], valid, err)
		}
	}
}

func TestLoginLockoutCannotBeDodgedWithControlCharacters(t *testing.T) {
	originalAuth, originalConfig := pamAuthenticate, config.ParsedConfig
	t.Cleanup(func() { pamAuthenticate, config.ParsedConfig = originalAuth, originalConfig })
	config.ParsedConfig = &internal.SylveConfig{Auth: internal.AuthConfig{EnablePAM: true}}
	calls := 0
	pamAuthenticate = func(string, string, string) error {
		calls++
		return pam.ErrAuth
	}

	svc := newAuthTestService(t)
	for range maxLoginAttempts {
		_, _, _ = svc.CreateJWT("root", "wrong-password", "pam", false, "")
	}

	for _, username := range []string{"root\x00your_mom", "\x00root", "ro\tot", "root\x1b[2J", "ro\u0085ot", "root\xff"} {
		for _, authType := range []string{"pam", "sylve"} {
			if _, _, err := svc.CreateJWT(username, "wrong-password", authType, false, ""); err == nil || err.Error() != "invalid_credentials" {
				t.Errorf("%s login as %q = %v, want invalid_credentials", authType, username, err)
			}
		}
	}
	if calls != maxLoginAttempts {
		t.Errorf("PAM checked %d passwords, want %d", calls, maxLoginAttempts)
	}
	if len(svc.loginAttempts) != 1 || svc.loginAttempts["root"] == nil {
		t.Errorf("lockout entries = %v, want only root", svc.loginAttempts)
	}

	var limited *LoginRateLimitError
	if _, _, err := svc.CreateJWT("root", "wrong-password", "pam", false, ""); !errors.As(err, &limited) {
		t.Fatalf("root after %d failures = %v, want a rate limit", maxLoginAttempts, err)
	}
}

func TestPasswordChecksForOneUserDoNotOverlap(t *testing.T) {
	originalAuth, originalConfig := pamAuthenticate, config.ParsedConfig
	t.Cleanup(func() { pamAuthenticate, config.ParsedConfig = originalAuth, originalConfig })
	config.ParsedConfig = &internal.SylveConfig{Auth: internal.AuthConfig{EnablePAM: true}}
	var calls atomic.Int32
	var hold atomic.Bool
	entered, release := make(chan struct{}), make(chan struct{})
	pamAuthenticate = func(string, string, string) error {
		calls.Add(1)
		if hold.CompareAndSwap(true, false) {
			entered <- struct{}{}
			<-release
		}
		return pam.ErrAuth
	}

	svc := newAuthTestService(t)
	root := models.User{Username: "root", Source: "pam", Admin: true}
	checks := []struct {
		name string
		run  func() error
	}{
		{"sign-in", func() error {
			_, _, err := svc.CreateJWT("root", "wrong-password", "pam", false, "")
			return err
		}},
		{"re-authentication", func() error {
			return svc.reauthenticate(&root, "wrong-password", "", "password_change")
		}},
	}

	for _, held := range checks {
		hold.Store(true)
		done := make(chan error, 1)
		go func() { done <- held.run() }()
		<-entered
		for _, overlap := range checks {
			var limited *LoginRateLimitError
			if err := overlap.run(); !errors.As(err, &limited) {
				t.Errorf("%s during a %s = %v, want a rate limit", overlap.name, held.name, err)
			}
		}
		release <- struct{}{}
		if err := <-done; err == nil {
			t.Errorf("held %s with a wrong password succeeded", held.name)
		}
	}

	if n := calls.Load(); n != int32(len(checks)) {
		t.Errorf("PAM checked %d passwords, want %d", n, len(checks))
	}
	if attempt := svc.loginAttempts["root"]; attempt == nil || attempt.count != len(checks) {
		t.Errorf("root lockout = %+v, want %d failures", attempt, len(checks))
	}
}

func TestPAMLoginHidesWhetherAnUnregisteredUsersPasswordWorked(t *testing.T) {
	originalAuth, originalConfig := pamAuthenticate, config.ParsedConfig
	t.Cleanup(func() { pamAuthenticate, config.ParsedConfig = originalAuth, originalConfig })
	config.ParsedConfig = &internal.SylveConfig{Auth: internal.AuthConfig{EnablePAM: true}}
	pamAuthenticate = func(_, _, password string) error {
		if password == "host-password" {
			return nil
		}
		return pam.ErrAuth
	}

	logs := captureAuthLogs(t)
	svc := newAuthTestService(t)
	_, _, wrong := svc.CreateJWT("bob", "wrong-password", "pam", false, "")
	_, _, right := svc.CreateJWT("bob", "host-password", "pam", false, "")
	if wrong == nil || right == nil || wrong.Error() != "invalid_credentials" || right.Error() != wrong.Error() {
		t.Fatalf("wrong password = %v, right password = %v, want both invalid_credentials", wrong, right)
	}
	requireLogField(t, logs.String(), "reason", "user_not_registered")
}

func TestSylveRealmPasswordForPAMUsers(t *testing.T) {
	svc := newLocalTestService(t)
	originalAuth, originalConfig := authenticateHostPassword, config.ParsedConfig
	t.Cleanup(func() { authenticateHostPassword, config.ParsedConfig = originalAuth, originalConfig })
	hash, err := svc.passwordHasher.Hash("stored-password")
	if err != nil {
		t.Fatal(err)
	}
	user := &models.User{Username: "alice", Source: "pam", Password: hash}
	hostPassword := "host-password"
	authenticateHostPassword = func(_ *Service, _ string, password string) (bool, error) {
		return password == hostPassword, nil
	}
	hostLine := "alice:$6$x:1001:1001::0:0:Alice:/home/alice:/bin/sh"
	t.Cleanup(system.SetRunCommand(func(string, ...string) (string, error) { return hostLine, nil }))

	config.ParsedConfig = &internal.SylveConfig{Auth: internal.AuthConfig{EnablePAM: true}}
	for password, want := range map[string]bool{"host-password": true, "stored-password": false} {
		if valid, _, _ := svc.verifySylvePassword(user, password); valid != want {
			t.Errorf("PAM on, %q: valid = %v, want %v", password, valid, want)
		}
	}

	config.ParsedConfig = &internal.SylveConfig{}
	for _, tt := range []struct {
		name, line, password string
		want                 bool
	}{
		{"the stored password", hostLine, "stored-password", true},
		{"the host password", hostLine, "host-password", false},
		{"a locked account", "alice:*LOCKED*$6$x:1001:1001::0:0:Alice:/home/alice:/bin/sh", "stored-password", false},
		{"an expired account", "alice:$6$x:1001:1001::0:1000:Alice:/home/alice:/bin/sh", "stored-password", false},
	} {
		hostLine = tt.line
		if valid, _, err := svc.verifySylvePassword(user, tt.password); valid != tt.want || err != nil {
			t.Errorf("PAM off, %s: valid = %v, %v; want %v", tt.name, valid, err, tt.want)
		}
	}
	t.Cleanup(system.SetRunCommand(func(string, ...string) (string, error) {
		return "pw: no such user `alice'", errors.New("exit status 67")
	}))
	if valid, _, err := svc.verifySylvePassword(user, "stored-password"); valid || err != nil {
		t.Errorf("PAM off, a removed account: valid = %v, %v", valid, err)
	}

	local := &models.User{Username: "bob", Source: "local", Password: hash}
	config.ParsedConfig = &internal.SylveConfig{Auth: internal.AuthConfig{EnablePAM: true}}
	if valid, _, _ := svc.verifySylvePassword(local, "stored-password"); !valid {
		t.Error("a Sylve user's own password stopped working")
	}
}

func TestPasskeySignInStopsAtAnUnusableHostAccount(t *testing.T) {
	svc := newLocalTestService(t)
	line := "alice:$6$x:1001:1001::0:0:Alice:/home/alice:/bin/sh"
	t.Cleanup(system.SetRunCommand(func(string, ...string) (string, error) { return line, nil }))
	alice := &models.User{Username: "alice", Source: "pam", Admin: true}
	bob := &models.User{Username: "bob", Source: "local", Admin: true}

	if err := svc.passkeySignInRefusal(alice); err != nil {
		t.Fatalf("usable host account refused: %v", err)
	}
	line = "alice:*LOCKED*$6$x:1001:1001::0:0:Alice:/home/alice:/bin/sh"
	if err := svc.passkeySignInRefusal(alice); err == nil || err.Error() != "account_locked" {
		t.Fatalf("locked host account: %v, want account_locked", err)
	}
	if err := svc.passkeySignInRefusal(bob); err != nil {
		t.Fatalf("a Sylve user was checked against the host: %v", err)
	}
}
