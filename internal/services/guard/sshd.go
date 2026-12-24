// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package guard

import (
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/alchemillahq/sylve/pkg/utils"
)

var sshdLogLine = regexp.MustCompile(
	`^(?:[A-Z][a-z]{2} [ \d]\d \d\d:\d\d:\d\d|\d{4}-\d\d-\d\dT\S+) \S+ sshd(?:-session|-auth)?\[\d+\]: (.*)$`,
)

var sshdFailures = []struct {
	pattern *regexp.Regexp
	reason  string
}{
	{regexp.MustCompile(`^Failed password for (?:invalid user )?.* from (\S+) port \d+ ssh2(?: \[preauth\])?$`), "failed_password"},
	{regexp.MustCompile(`^Failed keyboard-interactive(?:/\S+)? for (?:invalid user )?.* from (\S+) port \d+ ssh2(?: \[preauth\])?$`), "failed_keyboard_interactive"},
	{regexp.MustCompile(`^Invalid user .* from (\S+) port \d+(?: \[preauth\])?$`), "invalid_user"},
	{regexp.MustCompile(`^error: maximum authentication attempts exceeded for (?:invalid user )?.* from (\S+) port \d+ ssh2(?: \[preauth\])?$`), "max_auth_tries"},
}

func parseSSHDFailure(line string) (netip.Addr, string, bool) {
	match := sshdLogLine.FindStringSubmatch(line)
	if match == nil {
		return netip.Addr{}, "", false
	}
	message := match[1]
	for _, failure := range sshdFailures {
		if found := failure.pattern.FindStringSubmatch(message); found != nil {
			addr, ok := parseAddr(found[1])
			if !ok {
				return netip.Addr{}, "", false
			}
			return addr, failure.reason, true
		}
	}
	return netip.Addr{}, "", false
}

var sshdConfigDump = func() (string, error) {
	return utils.RunCommand("/usr/sbin/sshd", "-T")
}

func sshdPorts() []int {
	var ports []int
	if output, err := sshdConfigDump(); err == nil {
		for _, line := range strings.Split(output, "\n") {
			fields := strings.Fields(line)
			if len(fields) != 2 || fields[0] != "port" {
				continue
			}
			if port, err := strconv.Atoi(fields[1]); err == nil && port > 0 && port <= 65535 && !slices.Contains(ports, port) {
				ports = append(ports, port)
			}
		}
	}
	if len(ports) == 0 {
		return []int{22}
	}
	slices.Sort(ports)
	return ports
}
