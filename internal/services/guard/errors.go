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
	"fmt"
	"net/netip"
)

var (
	ErrInvalid  = errors.New("invalid guard request")
	ErrNotFound = errors.New("guard item not found")
	ErrConflict = errors.New("guard request conflicts with the current state")
)

type Error struct {
	kind   error
	code   string
	detail string
	match  string
}

func (e *Error) Error() string {
	return e.kind.Error() + ": " + e.detail
}

func (e *Error) Unwrap() error {
	return e.kind
}

func ErrorCode(err error) string {
	var guardErr *Error
	if errors.As(err, &guardErr) {
		return guardErr.code
	}
	return ""
}

func ErrorMatch(err error) string {
	var guardErr *Error
	if errors.As(err, &guardErr) {
		return guardErr.match
	}
	return ""
}

func guardError(kind error, code string, format string, args ...any) error {
	return &Error{kind: kind, code: code, detail: fmt.Sprintf(format, args...)}
}

var exemptionNames = map[string]string{
	exemptLoopback:     "loopback",
	exemptThisNode:     "this node's address",
	exemptClusterPeer:  "cluster peer",
	exemptNeverBan:     "never-ban list",
	exemptTrustedProxy: "trusted proxy",
}

func exemptError(prefix netip.Prefix, exempt exemption) error {
	match := formatPrefix(exempt.prefix)
	return &Error{
		kind:   ErrConflict,
		code:   "guard_address_" + exempt.source,
		detail: fmt.Sprintf("%s overlaps %s (%s)", formatPrefix(prefix), match, exemptionNames[exempt.source]),
		match:  match,
	}
}
