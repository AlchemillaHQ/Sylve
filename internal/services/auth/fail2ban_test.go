//go:build freebsd

// SPDX-License-Identifier: BSD-2-Clause

package auth

import (
	"bytes"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/config"
	"github.com/alchemillahq/sylve/internal/db/models"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/msteinert/pam/v2"
	"github.com/rs/zerolog"
)

func TestFail2banFilterMatchesSignInFailures(t *testing.T) {
	data, err := os.ReadFile("../../../contrib/fail2ban/filter.d/sylve.conf")
	if err != nil {
		t.Fatal(err)
	}
	filter := string(data)
	failRegex := regexp.MustCompile(strings.ReplaceAll(fail2banOption(t, filter, "failregex"), "<ADDR>", `(?P<addr>[0-9A-Fa-f:.]+)`))
	datePattern := regexp.MustCompile(strings.NewReplacer(
		"%Y", `\d{4}`, "%m", `\d{2}`, "%d", `\d{2}`, "%H", `\d{2}`, "%M", `\d{2}`, "%S", `\d{2}`,
	).Replace(regexp.QuoteMeta(strings.ReplaceAll(fail2banOption(t, filter, "datepattern"), "%%", "%"))))

	var logs bytes.Buffer
	previousLogger, previousFormat := logger.L, zerolog.TimeFieldFormat
	previousConfig, previousAuthenticate := config.ParsedConfig, pamAuthenticate
	t.Cleanup(func() {
		logger.L, zerolog.TimeFieldFormat = previousLogger, previousFormat
		config.ParsedConfig, pamAuthenticate = previousConfig, previousAuthenticate
	})
	zerolog.TimeFieldFormat = logger.TimeFormat
	logger.L = zerolog.New(&logs).With().Timestamp().Logger()
	config.ParsedConfig = &internal.SylveConfig{Auth: internal.AuthConfig{EnablePAM: true}}
	pamAuthenticate = func(_, username, _ string) error {
		if username == "unavailable" {
			return pam.ErrAuthinfoUnavail
		}
		return pam.ErrAuth
	}

	service := newAuthTestService(t)
	createLoginTestUser(t, service, "admin", "admin-secret", true)
	createLoginTestUser(t, service, "operator", "operator-secret", false)
	if err := service.DB.Create(&models.User{Username: "alice", Source: "pam", Admin: true}).Error; err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name, remoteIP, username, password, authType string
		counted                                      bool
	}{
		{"unknown user", "203.0.113.7", "nobody", "secret", "sylve", true},
		{"wrong password", "2001:db8::7", "admin", "wrong-secret", "sylve", true},
		{"PAM rejects the password", "198.51.100.20", "root", "wrong-secret", "pam", true},
		{"PAM rejects a PAM user's password", "198.51.100.21", "alice", "wrong-secret", "sylve", true},
		{"PAM unavailable", "198.51.100.22", "unavailable", "secret", "pam", false},
		{"address forged in the username", "203.0.113.6", `x","remote_ip":"192.0.2.66`, "secret", "sylve", true},
		{"correct password without admin rights", "203.0.113.96", "operator", "operator-secret", "sylve", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			logs.Reset()
			if _, _, err := service.CreateJWT(test.username, test.password, test.authType, false, test.remoteIP); err == nil {
				t.Fatal("sign-in unexpectedly succeeded")
			}
			line := logs.String()
			if !datePattern.MatchString(line) {
				t.Fatalf("datepattern does not match: %s", line)
			}
			match := failRegex.FindStringSubmatch(line)
			if (match != nil) != test.counted {
				t.Fatalf("counted=%t, want %t: %s", match != nil, test.counted, line)
			}
			if match != nil && match[failRegex.SubexpIndex("addr")] != test.remoteIP {
				t.Fatalf("would ban %q, want %q", match[failRegex.SubexpIndex("addr")], test.remoteIP)
			}
		})
	}

	t.Run("wrong two-factor codes", func(t *testing.T) {
		grace := createLoginTestUser(t, service, "grace", twoFactorPassword, true)
		secret, _ := enableTwoFactor(t, service, grace.ID, "")
		for method, code := range map[string]string{SecondFactorTOTP: wrongCode(t, secret), SecondFactorRecovery: "aaaaa-aaaaa"} {
			challenge := beginSecondFactor(t, service, "grace")
			logs.Reset()
			if _, err := service.FinishSecondFactor(challenge.RequestID, method, code, "203.0.113.70"); err == nil {
				t.Fatalf("%s: a wrong code signed in", method)
			}
			match := failRegex.FindStringSubmatch(logs.String())
			if match == nil || match[failRegex.SubexpIndex("addr")] != "203.0.113.70" {
				t.Fatalf("%s: not counted: %s", method, logs.String())
			}
		}
	})

	t.Run("locked out username", func(t *testing.T) {
		for range maxLoginAttempts {
			_, _, _ = service.CreateJWT("victim", "wrong-secret", "sylve", false, "203.0.113.50")
		}
		logs.Reset()
		_, _, _ = service.CreateJWT("victim", "wrong-secret", "sylve", false, "203.0.113.51")
		if line := logs.String(); !strings.Contains(line, `"reason":"rate_limited"`) || failRegex.MatchString(line) {
			t.Fatalf("rate-limited attempt was counted: %s", line)
		}
	})
}

func fail2banOption(t *testing.T, conf, key string) string {
	t.Helper()
	for _, line := range strings.Split(conf, "\n") {
		if name, value, ok := strings.Cut(line, "="); ok && strings.TrimSpace(name) == key {
			return strings.TrimSpace(value)
		}
	}
	t.Fatalf("%s not found in fail2ban filter", key)
	return ""
}
