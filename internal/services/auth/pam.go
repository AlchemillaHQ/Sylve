//go:build freebsd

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
	"strings"

	"github.com/alchemillahq/sylve/internal/config"
	"github.com/msteinert/pam/v2"
)

var pamAuthenticate = func(service, username, password string) error {
	t, err := pam.StartFunc(service, username, func(s pam.Style, msg string) (string, error) {
		switch s {
		case pam.PromptEchoOff:
			return password, nil
		case pam.PromptEchoOn:
			return "", errors.New("unexpected prompt for input")
		case pam.ErrorMsg:
			return "", nil
		case pam.TextInfo:
			return "", nil
		default:
			return "", errors.New("unrecognized message style")
		}
	})

	if err != nil {
		return err
	}
	defer t.End()

	return t.Authenticate(0)
}

func (s *Service) AuthenticatePAM(username, password string) (bool, error) {
	if strings.ContainsRune(username, 0) || strings.ContainsRune(password, 0) {
		return false, nil
	}

	err := pamAuthenticate(config.GetPAMService(), username, password)
	if errors.Is(err, pam.ErrAuth) || errors.Is(err, pam.ErrUserUnknown) {
		return false, nil
	}

	return err == nil, err
}
