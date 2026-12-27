// SPDX-License-Identifier: BSD-2-Clause

package container

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/alchemillahq/sylve/internal/config"
	"github.com/alchemillahq/sylve/pkg/utils"
)

const containerDevFSRulesetBase = 10000

var (
	containerDevFSRulesPath = "/etc/devfs.rules"
	reloadContainerDevFS    = func() error {
		if _, err := utils.RunCommand("service", "devfs", "restart"); err != nil {
			return fmt.Errorf("devfs_service_unavailable: %w", err)
		}
		return nil
	}
	containerDevFSMu sync.Mutex
)

func containerDevFSRulesetNumber(ocid uint) uint {
	return containerDevFSRulesetBase + ocid
}

func validateContainerDevFSRules(rules string) (string, error) {
	rules = strings.TrimSpace(strings.ReplaceAll(rules, "\r\n", "\n"))
	if rules == "" {
		return "", nil
	}
	if !utf8.ValidString(rules) || strings.ContainsRune(rules, '\x00') {
		return "", fmt.Errorf("invalid_devfs_ruleset")
	}
	for _, line := range strings.Split(rules, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			return "", fmt.Errorf("invalid_devfs_ruleset")
		}
	}
	if config.IsDevFSDisabled() {
		return "", fmt.Errorf("devfs_management_disabled")
	}
	return rules, nil
}

func removeContainerDevFSRulesBlock(content string, ocid uint) (string, bool) {
	lines := utils.SplitLines(content)
	headerPrefix := fmt.Sprintf("[devfsrules_containers_sylve_%d=", ocid)
	inBlock := false
	removed := false
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inBlock && strings.HasPrefix(trimmed, headerPrefix) && strings.HasSuffix(trimmed, "]") {
			inBlock = true
			removed = true
			continue
		}
		if inBlock && strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			inBlock = false
			result = append(result, line)
			continue
		}
		if !inBlock {
			result = append(result, line)
		}
	}
	return strings.Join(result, "\n"), removed
}

func reconcileContainerDevFSRulesFile(content string, ocid uint, rules string) string {
	cleaned, removed := removeContainerDevFSRulesBlock(content, ocid)
	rules = strings.TrimSpace(strings.ReplaceAll(rules, "\r\n", "\n"))
	if rules == "" {
		if !removed {
			return content
		}
		cleaned = strings.TrimRight(cleaned, "\r\n")
		if cleaned == "" {
			return ""
		}
		return cleaned + "\n"
	}
	cleaned = strings.TrimRight(cleaned, "\r\n")
	block := fmt.Sprintf(
		"[devfsrules_containers_sylve_%d=%d]\nadd include $devfsrules_jail\n%s",
		ocid,
		containerDevFSRulesetNumber(ocid),
		rules,
	)
	if cleaned == "" {
		return block + "\n"
	}
	return cleaned + "\n\n" + block + "\n"
}

func (s *Service) syncContainerDevFSRules(ocid uint, rules string) error {
	rules = strings.TrimSpace(strings.ReplaceAll(rules, "\r\n", "\n"))
	if rules != "" && config.IsDevFSDisabled() {
		return fmt.Errorf("devfs_management_disabled")
	}
	containerDevFSMu.Lock()
	defer containerDevFSMu.Unlock()

	current, err := os.ReadFile(containerDevFSRulesPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("failed_to_read_devfs_rules: %w", err)
	}
	next := reconcileContainerDevFSRulesFile(string(current), ocid, rules)
	if next == string(current) {
		return nil
	}
	if err := utils.AtomicWriteFile(containerDevFSRulesPath, []byte(next), 0o644); err != nil {
		return fmt.Errorf("failed_to_write_devfs_rules: %w", err)
	}
	if err := reloadContainerDevFS(); err != nil {
		if restoreErr := utils.AtomicWriteFile(containerDevFSRulesPath, current, 0o644); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("failed_to_restore_devfs_rules: %w", restoreErr))
		}
		_ = reloadContainerDevFS()
		return err
	}
	return nil
}
