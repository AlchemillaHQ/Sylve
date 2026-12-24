// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package guard

import (
	"errors"
	"slices"
	"testing"
)

func TestParseSSHDFailure(t *testing.T) {
	const prefix = "Dec 17 18:38:25 zeus sshd-session[86735]: "
	tests := []struct {
		name   string
		line   string
		addr   string
		reason string
	}{
		{"wrong password", prefix + "Failed password for root from 203.0.113.7 port 50323 ssh2", "203.0.113.7", "failed_password"},
		{"wrong password, unknown user", prefix + "Failed password for invalid user admin from 203.0.113.7 port 50323 ssh2", "203.0.113.7", "failed_password"},
		{"PAM", prefix + "Failed keyboard-interactive/pam for root from 2001:db8::7 port 50323 ssh2", "2001:db8::7", "failed_keyboard_interactive"},
		{"unknown user", prefix + "Invalid user oracle from 198.51.100.4 port 4022", "198.51.100.4", "invalid_user"},
		{"too many attempts", prefix + "error: maximum authentication attempts exceeded for root from 198.51.100.4 port 4022 ssh2 [preauth]", "198.51.100.4", "max_auth_tries"},
		{"padded day", "Dec  7 08:00:01 zeus sshd[12]: Invalid user x from 198.51.100.4 port 1", "198.51.100.4", "invalid_user"},
		{"ISO timestamp", "2026-12-17T18:38:25.123456+00:00 zeus sshd-auth[1]: Invalid user x from 198.51.100.4 port 1", "198.51.100.4", "invalid_user"},
		{"IPv4-mapped", prefix + "Invalid user x from ::ffff:198.51.100.4 port 1", "198.51.100.4", "invalid_user"},
		{"address planted in the username", prefix + "Invalid user x from 192.0.2.66 port 22 from 203.0.113.9 port 4022", "203.0.113.9", "invalid_user"},
		{"address and suffix planted in the username", prefix + "Failed password for invalid user x from 192.0.2.66 port 22 ssh2 from 203.0.113.9 port 4022 ssh2", "203.0.113.9", "failed_password"},
		{"preauth planted in the username", prefix + "Invalid user x from 192.0.2.66 port 22 [preauth] from 203.0.113.9 port 4022", "203.0.113.9", "invalid_user"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			addr, reason, ok := parseSSHDFailure(test.line)
			if !ok || addr.String() != test.addr || reason != test.reason {
				t.Fatalf("got %v %q %v, want %s %q", addr, reason, ok, test.addr, test.reason)
			}
		})
	}
}

func TestParseSSHDFailureIgnoresOtherLines(t *testing.T) {
	const prefix = "Dec 17 18:38:25 zeus sshd-session[86735]: "
	for _, line := range []string{
		prefix + "Accepted publickey for root from 203.0.113.7 port 50323 ssh2: RSA SHA256:abc",
		prefix + "Connection closed by authenticating user root 203.0.113.7 port 50323 [preauth]",
		prefix + "Failed publickey for root from 203.0.113.7 port 50323 ssh2: ED25519 SHA256:abc",
		prefix + "Disconnected from user root 203.0.113.7 port 50322",
		prefix + "Invalid user x from not-an-address port 1",
		"Dec 17 18:38:25 zeus login[1]: Invalid user x from 203.0.113.7 port 1",
		"Dec 17 18:38:25 zeus sshd-sessionX[1]: Invalid user x from 203.0.113.7 port 1",
		"Invalid user x from 203.0.113.7 port 1",
	} {
		if addr, reason, ok := parseSSHDFailure(line); ok {
			t.Errorf("%q counted as %s %s", line, addr, reason)
		}
	}
}

func TestSSHDPorts(t *testing.T) {
	previous := sshdConfigDump
	t.Cleanup(func() { sshdConfigDump = previous })

	sshdConfigDump = func() (string, error) {
		return "port 2222\nport 22\nport 2222\naddressfamily any\nlistenaddress 0.0.0.0:22\n", nil
	}
	if got := sshdPorts(); !slices.Equal(got, []int{22, 2222}) {
		t.Fatalf("got %v", got)
	}

	sshdConfigDump = func() (string, error) { return "", errors.New("sshd: no hostkeys available") }
	if got := sshdPorts(); !slices.Equal(got, []int{22}) {
		t.Fatalf("expected the default port when sshd can't report its own, got %v", got)
	}
}
