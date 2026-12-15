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
	"strings"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	networkServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/network"
	"gorm.io/gorm"
)

func advancedRequest(section, text string) *networkServiceInterfaces.FirewallAdvancedRequest {
	req := &networkServiceInterfaces.FirewallAdvancedRequest{}
	*map[string]*string{
		"pre_rules":           &req.PreRules,
		"pre_nat_decl":        &req.PreNatDecl,
		"post_nat_decl":       &req.PostNatDecl,
		"pre_traffic_anchor":  &req.PreTrafficAnchor,
		"post_traffic_anchor": &req.PostTrafficAnchor,
		"post_rules":          &req.PostRules,
	}[section] = text
	return req
}

func TestFirewallAdvancedSectionsRejectWhatPFWontLoadThere(t *testing.T) {
	for _, test := range []struct {
		section, text, code string
		line                int
	}{
		{"pre_rules", "set block-policy drop\npass in all", "advanced_filter_rules_not_allowed_here", 2},
		{"post_nat_decl", "scrub in all", "advanced_options_not_allowed_here", 1},
		{"post_rules", "nat on lo0 from 192.0.2.0/24 to any -> 192.0.2.1", "advanced_translation_not_allowed_here", 1},
		{"pre_rules", `include "/etc/pf.conf"`, "advanced_section_reads_files", 1},
		{"pre_rules", `table <leak> persist file "/etc/master.passwd"`, "advanced_section_reads_files", 1},
		{"post_rules", `load anchor "x" from "/tmp/x"`, "advanced_section_reads_files", 1},
		{"pre_traffic_anchor", `anchor "sylve/extra"`, "advanced_section_uses_reserved_anchor", 1},
		{"pre_nat_decl", `rdr-anchor "cni-rdr/x"`, "advanced_section_uses_reserved_anchor", 1},
		{"pre_nat_decl", `nat-anchor "netavark/x"`, "advanced_section_uses_reserved_anchor", 1},
		{"pre_traffic_anchor", "pass in all\nanchor \"wrap\" {", "advanced_section_unbalanced_braces", 2},
		{"post_traffic_anchor", "pass in all\n}", "advanced_section_unbalanced_braces", 2},
		{"post_rules", `pass in all label "open`, "advanced_section_unterminated_quote", 1},
		{"post_rules", "pass in all\npass out \\", "advanced_section_incomplete_statement", 2},
		{"post_rules", "pass in\rall", "advanced_section_has_invalid_characters", 0},
	} {
		err := validateFirewallAdvancedRequest(advancedRequest(test.section, test.text))
		section, line := FirewallAdvancedErrorLocation(err)
		if !errors.Is(err, ErrInvalidFirewallAdvancedSettings) || FirewallAdvancedSettingsErrorCode(err) != test.code ||
			section != test.section || line != test.line {
			t.Fatalf("%s %q: %v (%q at %s:%d), want %q at line %d",
				test.section, test.text, err, FirewallAdvancedSettingsErrorCode(err), section, line, test.code, test.line)
		}
	}
}

func TestFirewallAdvancedSectionsAcceptWhatPFLoadsThere(t *testing.T) {
	for section, text := range map[string]string{
		"pre_rules":           "ext = \"192.0.2.1\"\nset block-policy drop\nscrub in all\ntable <t> { 192.0.2.1, \\\n  192.0.2.2 }",
		"pre_nat_decl":        "no nat on lo0 from any to any",
		"post_nat_decl":       "nat on lo0 from 192.0.2.0/24 to any -> 192.0.2.1\nmatch in on lo0 inet proto tcp to 192.0.2.60 port 443 tag WEB",
		"pre_traffic_anchor":  "anchor \"local\" {\n  pass in quick on lo0 all\n}\nblock in quick on lo0 from 198.51.100.0/24 to any label \"drop # kept\"",
		"post_traffic_anchor": "match out on lo0 inet from 192.168.12.0/24 to any set prio 2",
		"post_rules":          "# a note with { and \" in it\nblock in quick on lo0 inet from 203.0.113.0/24 to any label \"late\"",
	} {
		if err := validateFirewallAdvancedRequest(advancedRequest(section, text)); err != nil {
			t.Fatalf("%s %q was refused: %v", section, text, err)
		}
	}
}

func lineNumberOf(t *testing.T, content, text string) int {
	t.Helper()
	for index, line := range strings.Split(content, "\n") {
		if line == text {
			return index + 1
		}
	}
	t.Fatalf("%q not in %q", text, content)
	return 0
}

func TestPFValidationErrorsPointAtTheAdvancedSectionLine(t *testing.T) {
	conf := buildPFMainConfig("set block-policy drop", "", "", "pass in all", "", "pass in all\nbogus here", "", "/x/nat-rules.conf", "/x/traffic-rules.conf")
	pfctlFailure := func(line int) error {
		return fmt.Errorf("command execution failed: exit status 1, output: /tmp/sylve-pf-1/pf.conf:%d: syntax error", line)
	}

	err := formatPFValidationError(pfctlFailure(lineNumberOf(t, conf, "bogus here")), map[string]string{"pf.conf": conf})
	if section, line := FirewallAdvancedErrorLocation(err); section != "post_rules" || line != 2 ||
		!strings.Contains(err.Error(), "[post_rules line=2]") {
		t.Fatalf("error = %v, location %s:%d, want post_rules:2", err, section, line)
	}

	err = formatPFValidationError(pfctlFailure(lineNumberOf(t, conf, "table <cni-nat> persist")), map[string]string{"pf.conf": conf})
	if section, _ := FirewallAdvancedErrorLocation(err); section != "" {
		t.Fatalf("a generated line was blamed on %s: %v", section, err)
	}
}

func TestPFValidationErrorsOnlyEchoSylveFiles(t *testing.T) {
	err := formatPFValidationError(errors.New("command execution failed: exit status 1, output: "+
		"no IP address found for root:$6$SECRET:0:0\n"+
		"/etc/master.passwd:1: could not parse host specification root:$6$SECRET\n"+
		"pfctl: Syntax error in config file: pf rules not loaded"), map[string]string{"pf.conf": "set block-policy drop"})
	if strings.Contains(err.Error(), "SECRET") || !strings.Contains(err.Error(), "pfctl rejected the configuration") {
		t.Fatalf("pfctl output from a foreign file was echoed: %v", err)
	}

	err = formatPFValidationError(errors.New("command execution failed: exit status 1, output: "+
		"/tmp/sylve-pf-1/pf.sylve/entries/sylve_obj_4_inet:2: could not parse host specification"), nil)
	if !strings.Contains(err.Error(), "sylve_obj_4_inet:2: could not parse host specification") {
		t.Fatalf("object table entry error dropped: %v", err)
	}
}

func newAdvancedKeepService(t *testing.T, enabled bool) (*Service, *fakeFirewallApplyRuntime, *[]func()) {
	t.Helper()
	svc, runtime, _ := setupFirewallApplyTest(t, true)
	if enabled {
		if err := svc.DB.Model(&models.BasicSettings{}).Where("id = 1").Update("services", `["firewall"]`).Error; err != nil {
			t.Fatal(err)
		}
	}
	expiries := []func(){}
	previous := firewallAdvancedAfterFunc
	firewallAdvancedAfterFunc = func(_ time.Duration, expire func()) *time.Timer {
		expiries = append(expiries, expire)
		return nil
	}
	t.Cleanup(func() { firewallAdvancedAfterFunc = previous })
	return svc, runtime, &expiries
}

func storedAdvancedSettings(t *testing.T, db *gorm.DB) networkModels.FirewallAdvancedSettings {
	t.Helper()
	var settings networkModels.FirewallAdvancedSettings
	if err := db.First(&settings).Error; err != nil {
		t.Fatal(err)
	}
	return settings
}

func TestAdvancedChangesRevertUnlessKept(t *testing.T) {
	svc, _, expiries := newAdvancedKeepService(t, true)
	if _, err := svc.UpdateFirewallAdvancedSettings(advancedRequest("pre_rules", "set block-policy drop")); err != nil {
		t.Fatal(err)
	}
	first := advancedRequest("pre_rules", "set block-policy return")
	first.AutoRevert = true
	firstPending, err := svc.UpdateFirewallAdvancedSettings(first)
	if err != nil || firstPending == nil || len(*expiries) != 1 {
		t.Fatalf("first change: pending=%+v err=%v expiries=%d", firstPending, err, len(*expiries))
	}
	if pending, err := svc.GetFirewallAdvancedPendingChange(); err != nil || pending == nil || pending.Token != firstPending.Token {
		t.Fatalf("pending change = %+v err=%v, want token %s", pending, err, firstPending.Token)
	}

	second := advancedRequest("post_rules", "block in quick on lo0 from 203.0.113.0/24 to any")
	second.AutoRevert = true
	secondPending, err := svc.UpdateFirewallAdvancedSettings(second)
	if err != nil || secondPending == nil || secondPending.Token == firstPending.Token {
		t.Fatalf("second change: pending=%+v err=%v", secondPending, err)
	}

	(*expiries)[0]()
	if settings := storedAdvancedSettings(t, svc.DB); settings.PostRules != second.PostRules {
		t.Fatalf("the first change's expiry undid the second change: %+v", settings)
	}
	(*expiries)[1]()
	settings := storedAdvancedSettings(t, svc.DB)
	if settings.PreRules != "set block-policy drop" || settings.PostRules != "" || settings.PendingToken != "" {
		t.Fatalf("expiry restored %+v, want the last kept settings", settings)
	}
	if err := svc.KeepFirewallAdvancedChange(secondPending.Token); !errors.Is(err, ErrFirewallAdvancedChangeNotPending) {
		t.Fatalf("keeping a reverted change: %v", err)
	}
}

func TestKeptAdvancedChangesStay(t *testing.T) {
	svc, _, expiries := newAdvancedKeepService(t, true)
	req := advancedRequest("post_rules", "block in quick on lo0 from 203.0.113.0/24 to any")
	req.AutoRevert = true
	pending, err := svc.UpdateFirewallAdvancedSettings(req)
	if err != nil || pending == nil {
		t.Fatalf("pending=%+v err=%v", pending, err)
	}
	if err := svc.KeepFirewallAdvancedChange("not-the-token"); !errors.Is(err, ErrFirewallAdvancedChangeNotPending) ||
		FirewallAdvancedSettingsErrorCode(err) != "firewall_advanced_change_not_pending" {
		t.Fatalf("keeping with a wrong token: %v", err)
	}
	if err := svc.KeepFirewallAdvancedChange(pending.Token); err != nil {
		t.Fatal(err)
	}
	(*expiries)[0]()
	if settings := storedAdvancedSettings(t, svc.DB); settings.PostRules != req.PostRules || settings.PendingToken != "" {
		t.Fatalf("kept change was undone: %+v", settings)
	}
	if pending, err := svc.GetFirewallAdvancedPendingChange(); err != nil || pending != nil {
		t.Fatalf("still pending after keep: %+v err=%v", pending, err)
	}
}

func TestRevertNowRestoresTheKeptSettingsAndApplies(t *testing.T) {
	svc, runtime, _ := newAdvancedKeepService(t, true)
	req := advancedRequest("post_rules", "block in quick on lo0 from 203.0.113.0/24 to any")
	req.AutoRevert = true
	pending, err := svc.UpdateFirewallAdvancedSettings(req)
	if err != nil || pending == nil {
		t.Fatalf("pending=%+v err=%v", pending, err)
	}
	loads := len(runtime.loads)
	if err := svc.RevertFirewallAdvancedChange(pending.Token); err != nil {
		t.Fatal(err)
	}
	if settings := storedAdvancedSettings(t, svc.DB); settings.PostRules != "" || settings.PendingToken != "" || len(runtime.loads) == loads {
		t.Fatalf("revert left %+v, loads %d -> %d", settings, loads, len(runtime.loads))
	}
}

func TestAdvancedChangesApplyAtOnceWithoutAutoRevertOrWhileOff(t *testing.T) {
	for _, test := range []struct {
		name       string
		enabled    bool
		autoRevert bool
	}{{"without autoRevert", true, false}, {"while off", false, true}} {
		svc, _, expiries := newAdvancedKeepService(t, test.enabled)
		req := advancedRequest("post_rules", "block in quick on lo0 from 203.0.113.0/24 to any")
		req.AutoRevert = test.autoRevert
		pending, err := svc.UpdateFirewallAdvancedSettings(req)
		if err != nil || pending != nil || len(*expiries) != 0 || storedAdvancedSettings(t, svc.DB).PendingToken != "" {
			t.Fatalf("%s: pending=%+v err=%v expiries=%d", test.name, pending, err, len(*expiries))
		}
	}
}

func TestUnkeptAdvancedChangeRevertsAtStartup(t *testing.T) {
	svc, _, _ := newAdvancedKeepService(t, true)
	if _, err := svc.UpdateFirewallAdvancedSettings(advancedRequest("pre_rules", "set block-policy drop")); err != nil {
		t.Fatal(err)
	}
	req := advancedRequest("pre_rules", "set block-policy return")
	req.AutoRevert = true
	if _, err := svc.UpdateFirewallAdvancedSettings(req); err != nil {
		t.Fatal(err)
	}
	if err := svc.revertUnkeptFirewallAdvancedChangeAtStartup(); err != nil {
		t.Fatal(err)
	}
	if settings := storedAdvancedSettings(t, svc.DB); settings.PreRules != "set block-policy drop" || settings.PendingToken != "" {
		t.Fatalf("startup left %+v", settings)
	}
}
