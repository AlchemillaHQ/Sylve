// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"errors"
	"fmt"
)

const MaxFirewallAdvancedSectionBytes = 256 * 1024

var (
	ErrInvalidFirewallAdvancedSettings  = errors.New("invalid firewall advanced settings")
	ErrFirewallAdvancedChangeNotPending = errors.New("firewall advanced change not pending")
)

func invalidFirewallAdvancedSettings(cause error) error {
	return withErrorCode(ErrInvalidFirewallAdvancedSettings, cause)
}

type firewallAdvancedSectionError struct {
	code    string
	section string
	line    int
}

func (e *firewallAdvancedSectionError) Error() string {
	return fmt.Sprintf("%s: section=%s line=%d", e.code, e.section, e.line)
}

func FirewallValidationDetail(err error) string {
	var validationErr *pfValidationError
	if errors.As(err, &validationErr) {
		return validationErr.Error()
	}
	return ""
}

func FirewallAdvancedErrorLocation(err error) (string, int) {
	var sectionErr *firewallAdvancedSectionError
	if errors.As(err, &sectionErr) {
		return sectionErr.section, sectionErr.line
	}
	var validationErr *pfValidationError
	if errors.As(err, &validationErr) {
		return validationErr.section, validationErr.line
	}
	return "", 0
}

// FirewallAdvancedSettingsErrorCode returns a stable code suitable for an API response.
func FirewallAdvancedSettingsErrorCode(err error) string {
	switch {
	case errors.Is(err, ErrInvalidFirewallAdvancedSettings):
		return errorCodeFor(err, ErrInvalidFirewallAdvancedSettings, "invalid_firewall_advanced_settings")
	case errors.Is(err, ErrFirewallAdvancedChangeNotPending):
		return "firewall_advanced_change_not_pending"
	default:
		return "firewall_advanced_operation_failed"
	}
}
