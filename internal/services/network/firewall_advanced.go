// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	networkServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/network"
	"github.com/alchemillahq/sylve/internal/logger"
	notifier "github.com/alchemillahq/sylve/internal/notifications"
)

const firewallAdvancedKeepWindow = 60 * time.Second

var firewallAdvancedAfterFunc = time.AfterFunc

const (
	pfStageOptions = iota
	pfStageTranslation
	pfStageFiltering
)

type firewallAdvancedSection struct {
	key    string
	marker string
	first  int
	last   int
}

var firewallAdvancedSections = []firewallAdvancedSection{
	{key: "pre_rules", marker: "pre rules", first: pfStageOptions, last: pfStageTranslation},
	{key: "pre_nat_decl", marker: "pre nat declarations", first: pfStageOptions, last: pfStageTranslation},
	{key: "post_nat_decl", marker: "post nat declarations", first: pfStageTranslation, last: pfStageFiltering},
	{key: "pre_traffic_anchor", marker: "pre traffic anchor", first: pfStageFiltering, last: pfStageFiltering},
	{key: "post_traffic_anchor", marker: "post traffic anchor", first: pfStageFiltering, last: pfStageFiltering},
	{key: "post_rules", marker: "post rules", first: pfStageFiltering, last: pfStageFiltering},
}

var pfMacroPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\s*=`)

func pfStatementStage(keyword string) (int, bool) {
	switch keyword {
	case "set", "ether", "scrub", "altq", "queue":
		return pfStageOptions, true
	case "nat", "rdr", "binat", "no", "nat-anchor", "rdr-anchor", "binat-anchor":
		return pfStageTranslation, true
	case "pass", "block", "match", "antispoof", "anchor":
		return pfStageFiltering, true
	}
	return 0, false
}

type pfWord struct {
	text   string
	quoted bool
}

func splitPFLine(line string) ([]pfWord, int, int, bool, bool) {
	var words []pfWord
	var current strings.Builder
	opened, closed := 0, 0
	quoted, escaped, continues := false, false, false
	flush := func(asQuoted bool) {
		if current.Len() > 0 || asQuoted {
			words = append(words, pfWord{text: current.String(), quoted: asQuoted})
			current.Reset()
		}
	}
	for index, r := range line {
		if quoted {
			switch {
			case escaped:
				escaped = false
				current.WriteRune(r)
			case r == '\\':
				escaped = true
			case r == '"':
				quoted = false
				flush(true)
			default:
				current.WriteRune(r)
			}
			continue
		}
		switch {
		case r == '"':
			flush(false)
			quoted = true
		case r == '#':
			flush(false)
			return words, opened, closed, true, false
		case r == '\\' && strings.TrimSpace(line[index+1:]) == "":
			flush(false)
			continues = true
		case r == '{' || r == '}' || r == ',' || r == ' ' || r == '\t':
			flush(false)
			if r == '{' {
				opened++
			} else if r == '}' {
				closed++
			}
		default:
			current.WriteRune(r)
		}
	}
	if quoted {
		return nil, 0, 0, false, false
	}
	flush(false)
	return words, opened, closed, true, continues
}

func checkFirewallAdvancedSection(section firewallAdvancedSection, text string) error {
	if strings.ContainsAny(text, "\x00\r") {
		return &firewallAdvancedSectionError{code: "advanced_section_has_invalid_characters", section: section.key}
	}
	depth, opening := 0, 0
	continuing := false
	lines := strings.Split(text, "\n")
	for index, line := range lines {
		number := index + 1
		fail := func(code string) error {
			return &firewallAdvancedSectionError{code: code, section: section.key, line: number}
		}
		words, opened, closed, ok, continues := splitPFLine(line)
		if !ok {
			return fail("advanced_section_unterminated_quote")
		}
		for _, word := range words {
			if !word.quoted && slices.Contains([]string{"include", "file", "load"}, word.text) {
				return fail("advanced_section_reads_files")
			}
		}
		if depth == 0 && !continuing && len(words) > 0 && !words[0].quoted &&
			!pfMacroPattern.MatchString(strings.TrimSpace(line)) {
			keyword := words[0].text
			if strings.HasSuffix(keyword, "anchor") && len(words) > 1 {
				name := strings.ToLower(strings.TrimLeft(words[1].text, "/"))
				if strings.HasPrefix(name, "sylve") || strings.HasPrefix(name, "cni-rdr") || strings.HasPrefix(name, "netavark") {
					return fail("advanced_section_uses_reserved_anchor")
				}
			}
			if stage, known := pfStatementStage(keyword); known {
				switch {
				case stage < section.first && stage == pfStageOptions:
					return fail("advanced_options_not_allowed_here")
				case stage < section.first:
					return fail("advanced_translation_not_allowed_here")
				case stage > section.last:
					return fail("advanced_filter_rules_not_allowed_here")
				}
			}
		}
		if depth == 0 && opened > 0 {
			opening = number
		}
		depth += opened - closed
		if depth < 0 {
			return fail("advanced_section_unbalanced_braces")
		}
		continuing = continues
	}
	if depth != 0 {
		return &firewallAdvancedSectionError{code: "advanced_section_unbalanced_braces", section: section.key, line: opening}
	}
	if continuing {
		return &firewallAdvancedSectionError{code: "advanced_section_incomplete_statement", section: section.key, line: len(lines)}
	}
	return nil
}

func firewallAdvancedSectionAt(content string, lineNumber int) (string, int) {
	key, start := "", 0
	for index, line := range strings.Split(content, "\n") {
		if index+1 >= lineNumber {
			break
		}
		if strings.HasPrefix(line, "# --- sylve: end ") {
			key = ""
			continue
		}
		if marker, found := strings.CutPrefix(line, "# --- sylve: "); found {
			marker = strings.TrimSuffix(marker, " ---")
			for _, section := range firewallAdvancedSections {
				if section.marker == marker {
					key, start = section.key, index+1
				}
			}
		}
	}
	if key == "" {
		return "", 0
	}
	return key, lineNumber - start
}

func keptFirewallAdvancedSettings(settings *networkModels.FirewallAdvancedSettings) (networkServiceInterfaces.FirewallAdvancedRequest, error) {
	kept := networkServiceInterfaces.FirewallAdvancedRequest{
		PreRules:          settings.PreRules,
		PreNatDecl:        settings.PreNatDecl,
		PostNatDecl:       settings.PostNatDecl,
		PreTrafficAnchor:  settings.PreTrafficAnchor,
		PostTrafficAnchor: settings.PostTrafficAnchor,
		PostRules:         settings.PostRules,
	}
	if settings.PendingToken == "" {
		return kept, nil
	}
	err := json.Unmarshal([]byte(settings.PendingPrevious), &kept)
	return kept, err
}

func (s *Service) lockFirewallMutations() func() {
	unlockInterfaceReferences := s.lockInterfaceReferencesRead()
	s.firewallTrafficMutationMutex.Lock()
	s.firewallNATMutationMutex.Lock()
	s.firewallAdvancedMutex.Lock()
	return func() {
		s.firewallAdvancedMutex.Unlock()
		s.firewallNATMutationMutex.Unlock()
		s.firewallTrafficMutationMutex.Unlock()
		unlockInterfaceReferences()
	}
}

func holdFirewallAdvancedChange(settings *networkModels.FirewallAdvancedSettings, kept networkServiceInterfaces.FirewallAdvancedRequest) (*networkServiceInterfaces.FirewallAdvancedPending, error) {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return nil, err
	}
	previous, err := json.Marshal(kept)
	if err != nil {
		return nil, err
	}
	until := time.Now().Add(firewallAdvancedKeepWindow)
	settings.PendingToken = hex.EncodeToString(random)
	settings.PendingUntil = &until
	settings.PendingPrevious = string(previous)
	return &networkServiceInterfaces.FirewallAdvancedPending{Token: settings.PendingToken, ExpiresAt: until}, nil
}

func (s *Service) GetFirewallAdvancedPendingChange() (*networkServiceInterfaces.FirewallAdvancedPending, error) {
	settings, err := s.GetFirewallAdvancedSettings()
	if err != nil || settings.PendingToken == "" || settings.PendingUntil == nil {
		return nil, err
	}
	return &networkServiceInterfaces.FirewallAdvancedPending{Token: settings.PendingToken, ExpiresAt: *settings.PendingUntil}, nil
}

func (s *Service) KeepFirewallAdvancedChange(token string) error {
	s.firewallAdvancedMutex.Lock()
	defer s.firewallAdvancedMutex.Unlock()

	settings, err := s.GetFirewallAdvancedSettings()
	if err != nil {
		return err
	}
	if settings.PendingToken == "" || settings.PendingToken != token {
		return ErrFirewallAdvancedChangeNotPending
	}
	settings.PendingToken, settings.PendingUntil, settings.PendingPrevious = "", nil, ""
	return s.DB.Save(settings).Error
}

func (s *Service) RevertFirewallAdvancedChange(token string) error {
	return s.revertFirewallAdvancedChange(token, "")
}

func (s *Service) expireFirewallAdvancedChangeLater(token string) {
	firewallAdvancedAfterFunc(firewallAdvancedKeepWindow, func() {
		err := s.revertFirewallAdvancedChange(token, "They weren’t kept within a minute of saving, so Sylve restored the previous Advanced settings.")
		if err != nil && !errors.Is(err, ErrFirewallAdvancedChangeNotPending) {
			logger.L.Error().Err(err).Msg("firewall_advanced_revert_failed")
		}
	})
}

func (s *Service) revertFirewallAdvancedChange(token string, reason string) error {
	unlock := s.lockFirewallMutations()
	defer unlock()

	settings, err := s.GetFirewallAdvancedSettings()
	if err != nil {
		return err
	}
	if settings.PendingToken == "" || settings.PendingToken != token {
		return ErrFirewallAdvancedChangeNotPending
	}
	if err := s.restoreKeptFirewallAdvancedSettings(settings); err != nil {
		return err
	}
	applyErr := s.ApplyFirewallIfEnabled()
	if reason != "" {
		notifyFirewallAdvancedRevert(reason, applyErr)
	}
	return applyErr
}

func (s *Service) revertUnkeptFirewallAdvancedChangeAtStartup() error {
	s.firewallAdvancedMutex.Lock()
	defer s.firewallAdvancedMutex.Unlock()

	settings, err := s.GetFirewallAdvancedSettings()
	if err != nil || settings.PendingToken == "" {
		return err
	}
	if err := s.restoreKeptFirewallAdvancedSettings(settings); err != nil {
		return err
	}
	notifyFirewallAdvancedRevert("Sylve restarted before they were kept, so it restored the previous Advanced settings.", nil)
	return nil
}

func (s *Service) restoreKeptFirewallAdvancedSettings(settings *networkModels.FirewallAdvancedSettings) error {
	kept, err := keptFirewallAdvancedSettings(settings)
	if err != nil {
		return fmt.Errorf("firewall_advanced_kept_settings_unreadable: %w", err)
	}
	settings.PreRules = kept.PreRules
	settings.PreNatDecl = kept.PreNatDecl
	settings.PostNatDecl = kept.PostNatDecl
	settings.PreTrafficAnchor = kept.PreTrafficAnchor
	settings.PostTrafficAnchor = kept.PostTrafficAnchor
	settings.PostRules = kept.PostRules
	settings.PendingToken, settings.PendingUntil, settings.PendingPrevious = "", nil, ""
	return s.DB.Save(settings).Error
}

func notifyFirewallAdvancedRevert(reason string, applyErr error) {
	body := reason
	if applyErr != nil {
		body += "\n\nThe restored settings couldn’t be applied: " + applyErr.Error()
	}
	if _, err := notifier.Emit(context.Background(), notifier.EventInput{
		Kind:        "network.firewall.advanced",
		Title:       "Advanced firewall changes were undone",
		Body:        body,
		Severity:    "warning",
		Source:      "network.firewall",
		Fingerprint: "firewall-advanced-revert",
	}); err != nil && !errors.Is(err, notifier.ErrEmitterNotConfigured) {
		logger.L.Warn().Err(err).Msg("firewall_advanced_revert_notification_failed")
	}
}
