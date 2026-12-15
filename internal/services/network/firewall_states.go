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
	"regexp"
	"strconv"

	"github.com/alchemillahq/sylve/internal/logger"
)

var ErrFirewallNotEnabled = errors.New("firewall_not_enabled")

var pfStatesClearedPattern = regexp.MustCompile(`(\d+) states cleared`)

func (s *Service) ResetFirewallStates() (int, error) {
	if !s.IsFirewallServiceEnabled() {
		return 0, ErrFirewallNotEnabled
	}

	s.firewallMutex.Lock()
	defer s.firewallMutex.Unlock()

	output, err := firewallRunCommand("/sbin/pfctl", "-F", "states")
	if err != nil {
		return 0, fmt.Errorf("pfctl_flush_states_failed: %w", err)
	}
	match := pfStatesClearedPattern.FindStringSubmatch(output)
	if match == nil {
		logger.L.Warn().Str("output", output).Msg("firewall_states_cleared_count_unreadable")
		return 0, nil
	}
	cleared, _ := strconv.Atoi(match[1])
	return cleared, nil
}
