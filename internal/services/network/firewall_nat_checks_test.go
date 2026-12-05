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
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	networkServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/network"
)

func snatRequest(name string) *networkServiceInterfaces.UpsertFirewallNATRuleRequest {
	return &networkServiceInterfaces.UpsertFirewallNATRuleRequest{
		Name: name, NATType: "snat", Family: "inet", Protocol: "any",
		EgressInterfaces: []string{"em0"}, SourceRaw: "10.0.0.0/24", TranslateMode: "interface",
	}
}

func dnatRequest(name string) *networkServiceInterfaces.UpsertFirewallNATRuleRequest {
	return &networkServiceInterfaces.UpsertFirewallNATRuleRequest{
		Name: name, NATType: "dnat", Family: "inet", Protocol: "tcp",
		IngressInterfaces: []string{"em0"}, DNATTargetRaw: "10.0.0.10", DstPortsRaw: "443",
	}
}

func binatRequest(name string) *networkServiceInterfaces.UpsertFirewallNATRuleRequest {
	return &networkServiceInterfaces.UpsertFirewallNATRuleRequest{
		Name: name, NATType: "binat", Family: "inet", Protocol: "any",
		EgressInterfaces: []string{"em0"}, SourceRaw: "10.0.0.5", TranslateMode: "address", TranslateToRaw: "192.0.2.5",
	}
}

func TestFirewallNATRuleErrorsCarryTheirReason(t *testing.T) {
	svc, _ := newFirewallCheckService(t, false)
	stubFirewallCommands(t, func(string, ...string) (string, error) { return "", nil })
	for _, test := range []struct {
		request *networkServiceInterfaces.UpsertFirewallNATRuleRequest
		mutate  func(*networkServiceInterfaces.UpsertFirewallNATRuleRequest)
		code    string
	}{
		{dnatRequest("target"), func(r *networkServiceInterfaces.UpsertFirewallNATRuleRequest) { r.DNATTargetRaw = "" }, "dnat_requires_target_host"},
		{snatRequest("egress"), func(r *networkServiceInterfaces.UpsertFirewallNATRuleRequest) { r.EgressInterfaces = nil }, "snat_requires_egress_interface"},
		{dnatRequest("redirect"), func(r *networkServiceInterfaces.UpsertFirewallNATRuleRequest) {
			r.DstPortsRaw, r.RedirectPortsRaw = "", "8443"
		}, "redirect_port_requires_destination_port_match"},
	} {
		test.mutate(test.request)
		_, err := svc.CreateFirewallNATRule(test.request)
		if !errors.Is(err, ErrInvalidFirewallNATRule) || FirewallNATRuleErrorCode(err) != test.code {
			t.Fatalf("error = %v (%q), want %q", err, FirewallNATRuleErrorCode(err), test.code)
		}
	}
}

func TestFirewallNATRuleThatCannotRenderIsRejectedAtSave(t *testing.T) {
	svc, db := newFirewallCheckService(t, false)
	calls := stubFirewallCommands(t, func(string, ...string) (string, error) { return "", nil })
	disabled := false
	for _, test := range []struct {
		name    string
		request *networkServiceInterfaces.UpsertFirewallNATRuleRequest
		mutate  func(*networkServiceInterfaces.UpsertFirewallNATRuleRequest)
		code    string
	}{
		{"binat network source", binatRequest("network"), func(r *networkServiceInterfaces.UpsertFirewallNATRuleRequest) {
			r.SourceRaw = "10.0.0.0/24"
		}, "binat_source_requires_single_address"},
		{"binat without source", binatRequest("anything"), func(r *networkServiceInterfaces.UpsertFirewallNATRuleRequest) {
			r.SourceRaw = ""
		}, "binat_requires_source_host"},
		{"redirect port list", dnatRequest("ports"), func(r *networkServiceInterfaces.UpsertFirewallNATRuleRequest) {
			r.DstPortsRaw, r.RedirectPortsRaw = "80, 443", "8080, 8443"
		}, "redirect_port_requires_single_port_or_range"},
		{"families that never meet", snatRequest("families"), func(r *networkServiceInterfaces.UpsertFirewallNATRuleRequest) {
			r.Family, r.TranslateMode, r.TranslateToRaw = "any", "address", "2001:db8::1"
		}, "no_usable_address_combination"},
		{"disabled rule", binatRequest("disabled"), func(r *networkServiceInterfaces.UpsertFirewallNATRuleRequest) {
			r.SourceRaw, r.Enabled = "", &disabled
		}, "binat_requires_source_host"},
	} {
		test.mutate(test.request)
		_, err := svc.CreateFirewallNATRule(test.request)
		if !errors.Is(err, ErrInvalidFirewallNATRule) || FirewallNATRuleErrorCode(err) != test.code {
			t.Fatalf("%s: error = %v (%q), want %q", test.name, err, FirewallNATRuleErrorCode(err), test.code)
		}
	}
	var count int64
	if err := db.Model(&networkModels.FirewallNATRule{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("rejected rules persisted: count=%d err=%v", count, err)
	}
	if len(*calls) != 0 {
		t.Fatalf("pfctl ran for rules that cannot render: %v", *calls)
	}

	id, err := svc.CreateFirewallNATRule(binatRequest("renders"))
	if err != nil {
		t.Fatal(err)
	}
	broken := binatRequest("renders")
	broken.SourceRaw = "10.0.0.0/24"
	if err := svc.EditFirewallNATRule(id, broken); FirewallNATRuleErrorCode(err) != "binat_source_requires_single_address" {
		t.Fatalf("edit into a rule that cannot render: %v", err)
	}
	var kept networkModels.FirewallNATRule
	if err := db.First(&kept, id).Error; err != nil || kept.SourceRaw != "10.0.0.5" {
		t.Fatalf("rejected edit changed the rule: %+v err=%v", kept, err)
	}
}

func TestFirewallNATRulesAreCheckedWhileTheFirewallIsOff(t *testing.T) {
	svc, db := newFirewallCheckService(t, false)
	stubFirewallCommands(t, func(command string, args ...string) (string, error) {
		if command == "/sbin/pfctl" && len(args) == 2 && args[0] == "-nf" {
			return "", fmt.Errorf("command execution failed: exit status 1, output: %s:3: syntax error", args[1])
		}
		return "", nil
	})
	_, err := svc.CreateFirewallNATRule(snatRequest("checked"))
	if FirewallNATRuleErrorCode(err) != "pf_validation_failed" || FirewallValidationDetail(err) == "" {
		t.Fatalf("pf rejection while off: %v (%q)", err, FirewallNATRuleErrorCode(err))
	}
	var count int64
	if err := db.Model(&networkModels.FirewallNATRule{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("rule kept after pf rejected it: count=%d err=%v", count, err)
	}
}

func TestDNATRuleSavesBackAsListed(t *testing.T) {
	svc, _ := newFirewallCheckService(t, false)
	stubFirewallCommands(t, func(string, ...string) (string, error) { return "", nil })
	id, err := svc.CreateFirewallNATRule(dnatRequest("forward"))
	if err != nil {
		t.Fatal(err)
	}
	rules, err := svc.GetFirewallNATRules()
	if err != nil || len(rules) != 1 {
		t.Fatalf("list: %+v err=%v", rules, err)
	}
	listed := dnatRequest("forward renamed")
	listed.TranslateMode = rules[0].TranslateMode
	if err := svc.EditFirewallNATRule(id, listed); err != nil {
		t.Fatalf("saving the listed DNAT rule back (translateMode %q): %v", rules[0].TranslateMode, err)
	}
	listed.TranslateMode = "address"
	if err := svc.EditFirewallNATRule(id, listed); FirewallNATRuleErrorCode(err) != "dnat_rejects_translate_mode" {
		t.Fatalf("DNAT with an address translate mode: %v", err)
	}
}

func TestFirewallNATRulesRenderAddressesOfMissingInterfaces(t *testing.T) {
	rule := networkModels.FirewallNATRule{ID: 4, Name: "vm", Enabled: true, NATType: "snat", Family: "inet", Protocol: "any",
		EgressInterfaces: []string{"em0"}, SourceRaw: "(sylve-missing0)", TranslateMode: "interface"}
	text, err := (&Service{}).renderNATRules([]networkModels.FirewallNATRule{rule}, nil)
	if err != nil || !strings.Contains(text, "from (sylve-missing0)") {
		t.Fatalf("rule for a missing interface: text=%q err=%v", text, err)
	}
}

func TestEditingAnObjectANATRuleNeedsIsRefused(t *testing.T) {
	svc, db := newDHCPObjectEditServiceForTest(t)
	target := networkModels.Object{Name: "web", Type: "Host", Entries: []networkModels.ObjectEntry{{Value: "10.0.0.10"}}}
	ports := networkModels.Object{Name: "alt-https", Type: "Port", Entries: []networkModels.ObjectEntry{{Value: "8443"}}}
	for _, object := range []*networkModels.Object{&target, &ports} {
		if err := db.Create(object).Error; err != nil {
			t.Fatal(err)
		}
	}
	rule := networkModels.FirewallNATRule{Name: "forward", Visible: true, Enabled: true, NATType: "dnat", Family: "inet",
		Protocol: "tcp", IngressInterfaces: []string{"em0"}, DNATTargetObjID: &target.ID, DstPortsRaw: "443", RedirectPortObjID: &ports.ID}
	if err := db.Create(&rule).Error; err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		object networkModels.Object
		values []string
	}{
		{target, []string{"10.0.0.10", "10.0.0.11"}},
		{ports, []string{"8443", "9443"}},
	} {
		err := svc.EditObject(test.object.ID, test.object.Name, test.object.Type, test.values)
		if NetworkObjectErrorCode(err) != "network_object_invalid_nat_rule" {
			t.Fatalf("%s edit to %v returned %v, want network_object_invalid_nat_rule", test.object.Name, test.values, err)
		}
		if values := objectValues(t, db, test.object.ID); len(values) != 1 {
			t.Fatalf("%s values = %v, want them unchanged", test.object.Name, values)
		}
	}
	if err := svc.EditObject(target.ID, target.Name, "Host", []string{"10.0.0.12"}); err != nil {
		t.Fatalf("edit that keeps one address failed: %v", err)
	}
}

func TestObjectRefreshKeepsTheAddressesANATSourceNeeds(t *testing.T) {
	svc, db := newNetworkServiceForTest(t, &networkModels.FirewallNATRule{}, &networkModels.Object{},
		&networkModels.ObjectEntry{}, &networkModels.ObjectResolution{}, &networkModels.ObjectListSnapshot{})
	answers := []string{"10.0.0.10"}
	previousResolver := refreshNetworkObjectFQDN
	t.Cleanup(func() { refreshNetworkObjectFQDN = previousResolver })
	refreshNetworkObjectFQDN = func(context.Context, string) ([]string, error) { return answers, nil }
	object := networkModels.Object{Type: "FQDN", Name: "office", Entries: []networkModels.ObjectEntry{{Value: "office.example"}}}
	if err := db.Create(&object).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.RefreshObjectByID(object.ID); err != nil {
		t.Fatal(err)
	}
	rule := networkModels.FirewallNATRule{Name: "masquerade", Visible: true, Enabled: true, NATType: "snat", Family: "inet",
		Protocol: "any", EgressInterfaces: []string{"em0"}, SourceObjID: &object.ID, TranslateMode: "interface"}
	if err := db.Create(&rule).Error; err != nil {
		t.Fatal(err)
	}
	answers = []string{"2001:db8::10"}
	if err := svc.RefreshObjectByID(object.ID); err == nil {
		t.Fatal("refresh accepted although the NAT rule would match nothing")
	}
	var refreshed networkModels.Object
	if err := db.First(&refreshed, object.ID).Error; err != nil ||
		!strings.HasPrefix(refreshed.LastRefreshError, "network_object_refresh_invalid_nat_rule:") {
		t.Fatalf("refusal not reported on the object: %q err=%v", refreshed.LastRefreshError, err)
	}
	values, err := svc.loadDynamicValuesForObjects(map[uint]*networkModels.Object{object.ID: &object})
	if err != nil || !slices.Equal(values[object.ID], []string{"10.0.0.10"}) {
		t.Fatalf("last good addresses lost: %v err=%v", values[object.ID], err)
	}
}

func TestFirewallNATCountersSkipManagedRules(t *testing.T) {
	svc, db := newFirewallCheckService(t, true)
	stubFirewallCommands(t, func(command string, args ...string) (string, error) {
		if command == "/sbin/pfctl" && len(args) == 3 && args[0] == "-a" {
			return "", fmt.Errorf("pf unavailable")
		}
		return "", nil
	})
	managed := networkModels.FirewallNATRule{Name: "WireGuard masquerade", Priority: 1, NATType: "snat", Family: "any",
		Protocol: "any", EgressInterfaces: []string{"em0"}, TranslateMode: "interface"}
	visible := networkModels.FirewallNATRule{Name: "masquerade", Visible: true, Priority: 2, NATType: "snat", Family: "any",
		Protocol: "any", EgressInterfaces: []string{"em0"}, TranslateMode: "interface"}
	if err := db.Create(&[]*networkModels.FirewallNATRule{&managed, &visible}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&managed).UpdateColumn("visible", false).Error; err != nil {
		t.Fatal(err)
	}
	counters, err := svc.GetFirewallNATRuleCounters()
	if err != nil || len(counters) != 1 || counters[0].ID != visible.ID {
		t.Fatalf("counters = %+v err=%v, want only the visible rule", counters, err)
	}
}
