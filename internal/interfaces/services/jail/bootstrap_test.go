// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package jailServiceInterfaces

import (
	"testing"
	"time"
)

func TestSupportedBootstrapVersionEndOfLife(t *testing.T) {
	version := SupportedBootstrapVersion{Major: 15, Minor: 0, SupportEnds: supportEnds(2026, time.September, 30)}
	for _, test := range []struct {
		now  time.Time
		want bool
	}{
		{time.Date(2026, time.September, 30, 0, 0, 0, 0, time.UTC), false},
		{time.Date(2026, time.September, 30, 23, 59, 59, 0, time.UTC), false},
		{time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC), true},
		{time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC), true},
	} {
		if got := version.EndOfLife(test.now); got != test.want {
			t.Errorf("EndOfLife(%s) = %v, want %v", test.now, got, test.want)
		}
	}

	unknown := SupportedBootstrapVersion{Major: 99, Minor: 0}
	if unknown.EndOfLife(time.Date(2100, time.January, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatal("a release without a published EoL must not be end of life")
	}
}

func TestSupportedVersionsAreOrderedWithEOLDates(t *testing.T) {
	for i, version := range SupportedVersions {
		if version.SupportEnds.IsZero() {
			t.Errorf("%d.%d has no SupportEnds date", version.Major, version.Minor)
		}
		if i == 0 {
			continue
		}
		previous := SupportedVersions[i-1]
		if version.Major < previous.Major ||
			(version.Major == previous.Major && version.Minor <= previous.Minor) {
			t.Errorf("%d.%d is listed after %d.%d; keep oldest first",
				version.Major, version.Minor, previous.Major, previous.Minor)
		}
		if version.Major == previous.Major && !version.SupportEnds.After(previous.SupportEnds) {
			t.Errorf("%d.%d support ends %s, not after %d.%d (%s)",
				version.Major, version.Minor, version.SupportEnds.Format(time.DateOnly),
				previous.Major, previous.Minor, previous.SupportEnds.Format(time.DateOnly))
		}
	}
}
