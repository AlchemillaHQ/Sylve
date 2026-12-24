// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package totp_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/pkg/totp"
)

const rfcSecret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

func TestCodeMatchesRFC6238Vectors(t *testing.T) {
	vectors := []struct {
		unix int64
		code string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
		{20000000000, "353130"},
	}
	for _, v := range vectors {
		got, err := totp.Code(rfcSecret, time.Unix(v.unix, 0))
		if err != nil {
			t.Fatal(err)
		}
		if got != v.code {
			t.Errorf("Code at %d = %s, want %s", v.unix, got, v.code)
		}
	}
}

func TestVerifyAcceptsOneStepEitherSide(t *testing.T) {
	now := time.Unix(1234567890, 0)
	for offset, want := range map[int]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		at := now.Add(time.Duration(offset*totp.Period) * time.Second)
		code, err := totp.Code(rfcSecret, at)
		if err != nil {
			t.Fatal(err)
		}
		step, ok := totp.Verify(rfcSecret, code, now, 0)
		if ok != want {
			t.Errorf("offset %d: ok = %v, want %v", offset, ok, want)
		}
		if ok && step != totp.Step(at) {
			t.Errorf("offset %d: step = %d, want %d", offset, step, totp.Step(at))
		}
	}
}

func TestVerifyRefusesUsedSteps(t *testing.T) {
	now := time.Unix(1234567890, 0)
	code, _ := totp.Code(rfcSecret, now)
	step, ok := totp.Verify(rfcSecret, code, now, 0)
	if !ok {
		t.Fatal("fresh code refused")
	}
	if _, ok := totp.Verify(rfcSecret, code, now, step); ok {
		t.Fatal("code accepted twice")
	}
	earlier, _ := totp.Code(rfcSecret, now.Add(-totp.Period*time.Second))
	if _, ok := totp.Verify(rfcSecret, earlier, now, step); ok {
		t.Fatal("code from before the last used step accepted")
	}
	later, _ := totp.Code(rfcSecret, now.Add(totp.Period*time.Second))
	if _, ok := totp.Verify(rfcSecret, later, now, step); !ok {
		t.Fatal("code after the last used step refused")
	}
}

func TestVerifyRejectsMalformedInput(t *testing.T) {
	now := time.Unix(1234567890, 0)
	code, _ := totp.Code(rfcSecret, now)
	if _, ok := totp.Verify(rfcSecret, code[:3]+" "+code[3:], now, 0); !ok {
		t.Fatal("code with a space refused")
	}
	for _, bad := range []string{"", "12345", "1234567", "12a456", "-12345", code + "\n"} {
		if _, ok := totp.Verify(rfcSecret, bad, now, 0); ok {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, ok := totp.Verify("not base32!", code, now, 0); ok {
		t.Fatal("accepted a code for an invalid secret")
	}
}

func TestNewSecret(t *testing.T) {
	a, err := totp.NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := totp.NewSecret()
	if a == b || len(a) != 32 || strings.Contains(a, "=") || !totp.ValidSecret(a) {
		t.Fatalf("secrets %q %q", a, b)
	}
	if totp.ValidSecret("") || totp.ValidSecret("GEZDG") || totp.ValidSecret("!!!!") {
		t.Fatal("ValidSecret accepted a bad secret")
	}
}

func TestURI(t *testing.T) {
	uri := totp.URI("Sylve", "alice@node one", rfcSecret)
	parsed, err := url.Parse(uri)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Scheme != "otpauth" || parsed.Host != "totp" || parsed.Path != "/Sylve:alice@node one" {
		t.Fatalf("uri = %s", uri)
	}
	query := parsed.Query()
	if query.Get("secret") != rfcSecret || query.Get("issuer") != "Sylve" || query.Get("algorithm") != "SHA1" ||
		query.Get("digits") != "6" || query.Get("period") != "30" {
		t.Fatalf("query = %v", query)
	}
}
