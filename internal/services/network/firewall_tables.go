// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	"golang.org/x/sys/unix"
)

const (
	pfTableEntriesMin     = 1_000_000
	pfTableEntriesMax     = 10_000_000
	pfTableEntriesPerMiB  = 1500
	pfTableEntriesReserve = 100_000
)

var pfPhysicalMemory = func() (uint64, error) {
	return unix.SysctlUint64("hw.physmem")
}

var pfTableEntriesSetting = regexp.MustCompile(`(?m)^[^#\n]*\btable-entries\s+(\d+)`)

type pfLoadedRuleset struct {
	fingerprint string
	tables      map[string]string
}

func pfTableEntriesLimit() int {
	memory, err := pfPhysicalMemory()
	if err != nil {
		return pfTableEntriesMin
	}
	return min(pfTableEntriesMax, max(pfTableEntriesMin, int(memory>>20)*pfTableEntriesPerMiB))
}

func effectivePFTableEntriesLimit(conf string) int {
	matches := pfTableEntriesSetting.FindAllStringSubmatch(conf, -1)
	if len(matches) > 0 {
		if limit, err := strconv.Atoi(matches[len(matches)-1][1]); err == nil && limit > 0 {
			return limit
		}
	}
	return pfTableEntriesLimit()
}

func checkFirewallTableCapacity(tables map[uint]firewallObjectTable, limit int) error {
	entries := 0
	for _, table := range tables {
		entries += len(table.InetValues) + len(table.Inet6Values)
	}
	available := limit - min(pfTableEntriesReserve, limit/10)
	if 2*entries > available {
		return fmt.Errorf("firewall_table_entries_exceeded: the firewall's tables hold %d entries and reloading needs room for %d, but PF's limit of %d leaves room for %d",
			entries, 2*entries, limit, available)
	}
	return nil
}

func (s *Service) checkFirewallObjectCapacity(objectID uint, values []string) error {
	if !s.DB.Migrator().HasTable(&networkModels.FirewallTrafficRule{}) ||
		!s.DB.Migrator().HasTable(&networkModels.FirewallNATRule{}) {
		return nil
	}
	natRules, err := s.getFirewallNATRulesForApply()
	if err != nil {
		return err
	}
	trafficRules, err := s.getFirewallTrafficRulesForApply()
	if err != nil {
		return err
	}
	tables, err := s.buildFirewallObjectTables(trafficRules, natRules)
	if err != nil {
		return err
	}
	table, used := tables[objectID]
	if !used {
		return nil
	}
	v4, v6, _ := splitByFamily(values)
	table.InetValues, table.Inet6Values = uniqueStrings(v4), uniqueStrings(v6)
	tables[objectID] = table

	var advanced networkModels.FirewallAdvancedSettings
	if s.DB.Migrator().HasTable(&advanced) {
		if err := s.DB.Limit(1).Find(&advanced).Error; err != nil {
			return err
		}
	}
	if err := checkFirewallTableCapacity(tables, effectivePFTableEntriesLimit(advanced.PreRules)); err != nil {
		return networkObjectConflict("firewall_table_entries_exceeded", err)
	}
	return nil
}

func raisePFRequestLimit(limit int) error {
	current, err := firewallRunCommand("/sbin/sysctl", "-n", "net.pf.request_maxcount")
	if err != nil {
		return nil
	}
	if value, err := strconv.Atoi(strings.TrimSpace(current)); err == nil && value >= limit {
		return nil
	}
	if _, err := firewallRunCommand("/sbin/sysctl", fmt.Sprintf("net.pf.request_maxcount=%d", limit)); err != nil {
		return fmt.Errorf("failed_to_raise_pf_request_maxcount: %w", err)
	}
	return nil
}

func firewallTableFiles(tables map[uint]firewallObjectTable) map[string]string {
	files := make(map[string]string, len(tables)*2)
	for _, table := range tables {
		if table.InetName != "" && len(table.InetValues) > 0 {
			files[table.InetName] = strings.Join(table.InetValues, "\n") + "\n"
		}
		if table.Inet6Name != "" && len(table.Inet6Values) > 0 {
			files[table.Inet6Name] = strings.Join(table.Inet6Values, "\n") + "\n"
		}
	}
	return files
}

func checksumFirewallTableFiles(files map[string]string) map[string]string {
	sums := make(map[string]string, len(files))
	for name, content := range files {
		sum := sha256.Sum256([]byte(content))
		sums[name] = hex.EncodeToString(sum[:])
	}
	return sums
}

func pfRulesetFingerprint(parts ...string) string {
	hash := sha256.New()
	for _, part := range parts {
		fmt.Fprintf(hash, "%d:%s", len(part), part)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func (s *Service) replaceFirewallTables(fingerprint string, files map[string]string, limit int) (bool, error) {
	loaded := s.pfLoaded
	if loaded == nil || loaded.fingerprint != fingerprint || !s.isPFEnabled() {
		return false, nil
	}
	sums := checksumFirewallTableFiles(files)
	changed := []string{}
	for name, sum := range sums {
		if loaded.tables[name] != sum {
			changed = append(changed, name)
		}
	}
	if len(changed) == 0 {
		return false, nil
	}
	slices.Sort(changed)
	if err := raisePFRequestLimit(limit); err != nil {
		return false, err
	}
	for _, name := range changed {
		path := filepath.Join(pfObjectTableEntriesDir, name)
		previous, readErr := os.ReadFile(path)
		if err := firewallWriteFile(path, []byte(files[name]), 0644); err != nil {
			return false, err
		}
		if _, err := firewallRunCommand("/sbin/pfctl", "-t", name, "-T", "replace", "-f", path); err != nil {
			if readErr == nil {
				err = errors.Join(err, firewallWriteFile(path, previous, 0644))
			}
			return false, err
		}
		loaded.tables[name] = sums[name]
	}
	return true, nil
}
