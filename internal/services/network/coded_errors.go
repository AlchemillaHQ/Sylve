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
	"regexp"
	"strings"
)

var errorCodePattern = regexp.MustCompile(`^[a-z0-9_]+$`)

func errorCodePrefix(err error) string {
	code, _, _ := strings.Cut(err.Error(), ":")
	if !errorCodePattern.MatchString(code) {
		return ""
	}
	return code
}

type codedError struct {
	kind  error
	code  string
	cause error
}

func (e *codedError) Error() string {
	return e.kind.Error() + ": " + e.cause.Error()
}

func (e *codedError) Unwrap() []error {
	return []error{e.kind, e.cause}
}

func withErrorCode(kind error, cause error) error {
	if cause == nil {
		return kind
	}
	if errors.Is(cause, kind) {
		return cause
	}
	return &codedError{kind: kind, code: errorCodePrefix(cause), cause: cause}
}

func errorCodeFor(err error, kind error, fallback string) string {
	var coded *codedError
	if errors.As(err, &coded) && coded.kind == kind && coded.code != "" {
		return coded.code
	}
	return fallback
}
