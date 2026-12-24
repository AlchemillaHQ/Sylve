// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package guard

import (
	"fmt"
	"strconv"
	"strings"

	guardModels "github.com/alchemillahq/sylve/internal/db/models/guard"
	"github.com/alchemillahq/sylve/pkg/utils"
)

const PFAnchor = "sylve-guard"

var runPFCommand = func(input string, args ...string) (string, error) {
	return utils.RunCommandWithInput("/sbin/pfctl", input, args...)
}

func pfTable(protection string) string {
	return "guard_" + protection
}

func pfPortsTable(protection string) string {
	return "guard_" + protection + "_ports"
}

type pfProtection struct {
	name  string
	scope string
	ports []int
}

func (p pfProtection) tables() []string {
	if p.scope == guardModels.ScopeAll {
		return []string{pfTable(p.name), pfPortsTable(p.name)}
	}
	return []string{pfTable(p.name)}
}

func renderPFRules(protections []pfProtection) string {
	var b strings.Builder
	b.WriteString("# Managed by Sylve Guard\n")
	for _, protection := range protections {
		for _, table := range protection.tables() {
			fmt.Fprintf(&b, "table <%s> persist\n", table)
		}
	}
	portsRule := func(table string, ports []int) {
		if len(ports) > 0 {
			fmt.Fprintf(&b, "block drop in quick proto tcp from <%s> to any port %s\n", table, pfPortList(ports))
		}
	}
	for _, protection := range protections {
		if protection.scope == guardModels.ScopeAll {
			fmt.Fprintf(&b, "block drop in quick from <%s> to any\n", pfTable(protection.name))
			portsRule(pfPortsTable(protection.name), protection.ports)
		} else {
			portsRule(pfTable(protection.name), protection.ports)
		}
	}
	return b.String()
}

func pfPortList(ports []int) string {
	values := make([]string, len(ports))
	for i, port := range ports {
		values[i] = strconv.Itoa(port)
	}
	if len(values) == 1 {
		return values[0]
	}
	return "{ " + strings.Join(values, " ") + " }"
}

func pfLoadRules(rules string) error {
	_, err := runPFCommand(rules, "-a", PFAnchor, "-f", "-")
	return err
}

func pfReplaceTable(table string, addresses []string) error {
	if len(addresses) == 0 {
		_, err := runPFCommand("", "-a", PFAnchor, "-t", table, "-T", "flush")
		return err
	}
	_, err := runPFCommand(strings.Join(addresses, "\n")+"\n", "-a", PFAnchor, "-t", table, "-T", "replace", "-f", "-")
	return err
}

func pfKillStates(address string) error {
	_, err := runPFCommand("", "-k", address)
	return err
}

func pfFlushAnchor() error {
	_, err := runPFCommand("", "-a", PFAnchor, "-F", "all")
	if err != nil && strings.Contains(err.Error(), "No such anchor") {
		return nil
	}
	return err
}
