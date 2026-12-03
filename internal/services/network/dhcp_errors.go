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
	"strings"
)

const (
	MaxDHCPConfigSwitches    = 256
	MaxDHCPConfigDNSServers  = 16
	MaxDHCPConfigDomainBytes = 253
)

var (
	ErrInvalidDHCPConfig  = errors.New("invalid DHCP config")
	ErrDHCPConfigConflict = errors.New("DHCP config conflict")
	ErrDHCPServiceFailed  = errors.New("DHCP service failed")
)

const maxDHCPServiceReasonBytes = 512

type dhcpConfigError struct {
	kind  error
	code  string
	cause error
}

func (e *dhcpConfigError) Error() string {
	return e.code
}

func (e *dhcpConfigError) Unwrap() []error {
	wrapped := []error{e.kind}
	if e.cause == nil {
		return wrapped
	}
	return append(wrapped, e.cause)
}

func invalidDHCPConfig(code string, cause error) error {
	return &dhcpConfigError{kind: ErrInvalidDHCPConfig, code: code, cause: cause}

}

func conflictingDHCPConfig(code string, cause error) error {
	return &dhcpConfigError{kind: ErrDHCPConfigConflict, code: code, cause: cause}
}

type dhcpServiceError struct {
	cause error
}

func (e *dhcpServiceError) Error() string {
	return "dhcp_service_restart_failed: " + e.cause.Error()
}

func (e *dhcpServiceError) Unwrap() []error {
	return []error{ErrDHCPServiceFailed, e.cause}
}

func dhcpServiceFailed(cause error) error {
	if cause == nil {
		return nil
	}
	return &dhcpServiceError{cause: cause}
}

func DHCPServiceFailureReason(err error) string {
	var serviceErr *dhcpServiceError
	if !errors.As(err, &serviceErr) {
		return ""
	}
	text := serviceErr.cause.Error()
	if index := strings.LastIndex(text, "output: "); index >= 0 {
		text = text[index+len("output: "):]
	}
	reasons := []string{}
	last := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		last = line
		if strings.HasPrefix(line, "dnsmasq:") && !strings.HasSuffix(line, "syntax check OK.") {
			reasons = append(reasons, line)
		}
	}
	reason := strings.Join(reasons, "\n")
	if reason == "" {
		reason = last
	}
	if len(reason) > maxDHCPServiceReasonBytes {
		reason = strings.ToValidUTF8(reason[:maxDHCPServiceReasonBytes], "")
	}
	return reason
}

func dhcpErrorCode(err error, fallback string) string {
	var serviceErr *dhcpServiceError
	var leaseErr *dhcpLeaseError
	var rangeErr *dhcpRangeError
	var configErr *dhcpConfigError
	switch {
	case errors.As(err, &serviceErr):
		return "dhcp_service_restart_failed"
	case errors.As(err, &leaseErr) && leaseErr.code != "":
		return leaseErr.code
	case errors.As(err, &rangeErr) && rangeErr.code != "":
		return rangeErr.code
	case errors.As(err, &configErr) && configErr.code != "":
		return configErr.code
	}
	return fallback
}

// DHCPConfigErrorCode returns a stable code suitable for an API response.
func DHCPConfigErrorCode(err error) string {
	return dhcpErrorCode(err, "dhcp_config_operation_failed")
}
