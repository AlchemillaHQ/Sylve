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
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alchemillahq/sylve/internal/db/models"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	networkServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/network"
	"gorm.io/gorm"
)

func newFirewallCheckService(t *testing.T, enabled bool) (*Service, *gorm.DB) {
	t.Helper()
	svc, db := newNetworkServiceForTest(t,
		&models.BasicSettings{},
		&networkModels.FirewallTrafficRule{},
		&networkModels.Object{},
		&networkModels.ObjectEntry{},
		&networkModels.ObjectResolution{},
		&networkModels.FirewallNATRule{},
		&networkModels.FirewallAdvancedSettings{},
	)
	if err := os.WriteFile(pfDevicePath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&networkModels.FirewallAdvancedSettings{}).Error; err != nil {
		t.Fatal(err)
	}
	services := []models.AvailableService{}
	if enabled {
		services = append(services, models.Firewall)
	}
	if err := db.Create(&models.BasicSettings{Services: services}).Error; err != nil {
		t.Fatal(err)
	}
	return svc, db
}

func stubFirewallCommands(t *testing.T, run func(command string, args ...string) (string, error)) *[]string {
	t.Helper()
	calls := []string{}
	previous := firewallRunCommand
	firewallRunCommand = func(command string, args ...string) (string, error) {
		calls = append(calls, command+" "+strings.Join(args, " "))
		return run(command, args...)
	}
	t.Cleanup(func() { firewallRunCommand = previous })
	return &calls
}

func trafficRequest(name string) *networkServiceInterfaces.UpsertFirewallTrafficRuleRequest {
	return &networkServiceInterfaces.UpsertFirewallTrafficRuleRequest{
		Name: name, Action: "pass", Direction: "in", Protocol: "any", Family: "any",
	}
}

func TestFirewallTrafficRuleErrorsCarryTheirReason(t *testing.T) {
	svc, _ := newFirewallCheckService(t, false)
	stubFirewallCommands(t, func(string, ...string) (string, error) { return "", nil })
	for _, test := range []struct {
		mutate func(*networkServiceInterfaces.UpsertFirewallTrafficRuleRequest)
		code   string
	}{
		{func(r *networkServiceInterfaces.UpsertFirewallTrafficRuleRequest) {
			r.Protocol, r.Family = "icmp", "inet6"
		}, "icmp_protocol_family_mismatch"},
		{func(r *networkServiceInterfaces.UpsertFirewallTrafficRuleRequest) {
			r.EgressInterfaces = []string{"em0"}
		}, "in_direction_rejects_egress_interfaces"},
		{func(r *networkServiceInterfaces.UpsertFirewallTrafficRuleRequest) { r.DstPortsRaw = "80" }, "ports_require_tcp_or_udp_protocol"},
	} {
		request := trafficRequest("reason")
		test.mutate(request)
		_, err := svc.CreateFirewallTrafficRule(request)
		if !errors.Is(err, ErrInvalidFirewallTrafficRule) || FirewallTrafficRuleErrorCode(err) != test.code {
			t.Fatalf("error = %v (%q), want %q", err, FirewallTrafficRuleErrorCode(err), test.code)
		}
	}
	if code := FirewallTrafficRuleErrorCode(invalidFirewallTrafficRule(errors.New("free text reason"))); code != "invalid_firewall_traffic_rule" {
		t.Fatalf("free text cause code = %q", code)
	}
}

func TestFirewallTrafficRuleThatCannotRenderIsRejectedAtSave(t *testing.T) {
	svc, db := newFirewallCheckService(t, false)
	calls := stubFirewallCommands(t, func(string, ...string) (string, error) { return "", nil })
	ipv6Host := networkModels.Object{Name: "v6-host", Type: "Host", Entries: []networkModels.ObjectEntry{{Value: "2001:db8::5"}}}
	emptyPorts := networkModels.Object{Name: "no-ports", Type: "Port"}
	if err := db.Create(&ipv6Host).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&emptyPorts).Error; err != nil {
		t.Fatal(err)
	}
	disabled := false
	for _, test := range []struct {
		name   string
		mutate func(*networkServiceInterfaces.UpsertFirewallTrafficRuleRequest)
		code   string
	}{
		{"family without addresses", func(r *networkServiceInterfaces.UpsertFirewallTrafficRuleRequest) {
			r.Family, r.DestObjID = "inet", &ipv6Host.ID
		}, "no_usable_address_combination"},
		{"disabled rule", func(r *networkServiceInterfaces.UpsertFirewallTrafficRuleRequest) {
			r.Family, r.DestObjID, r.Enabled = "inet", &ipv6Host.ID, &disabled
		}, "no_usable_address_combination"},
		{"empty port object", func(r *networkServiceInterfaces.UpsertFirewallTrafficRuleRequest) {
			r.Protocol, r.DstPortObjID = "tcp", &emptyPorts.ID
		}, "port_object_empty"},
	} {
		request := trafficRequest(test.name)
		test.mutate(request)
		_, err := svc.CreateFirewallTrafficRule(request)
		if !errors.Is(err, ErrInvalidFirewallTrafficRule) || FirewallTrafficRuleErrorCode(err) != test.code {
			t.Fatalf("%s: error = %v (%q), want %q", test.name, err, FirewallTrafficRuleErrorCode(err), test.code)
		}
	}
	var count int64
	if err := db.Model(&networkModels.FirewallTrafficRule{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("rejected rules persisted: count=%d err=%v", count, err)
	}
	if len(*calls) != 0 {
		t.Fatalf("pfctl ran for rules that cannot render: %v", *calls)
	}

	id, err := svc.CreateFirewallTrafficRule(trafficRequest("renders"))
	if err != nil {
		t.Fatal(err)
	}
	broken := trafficRequest("renders")
	broken.Family, broken.DestObjID = "inet", &ipv6Host.ID
	if err := svc.EditFirewallTrafficRule(id, broken); FirewallTrafficRuleErrorCode(err) != "no_usable_address_combination" {
		t.Fatalf("edit into a rule that cannot render: %v", err)
	}
	var kept networkModels.FirewallTrafficRule
	if err := db.First(&kept, id).Error; err != nil || kept.Family != "any" || kept.DestObjID != nil {
		t.Fatalf("rejected edit changed the rule: %+v err=%v", kept, err)
	}
}

func TestFirewallTrafficRulesAreCheckedWhileTheFirewallIsOff(t *testing.T) {
	svc, db := newFirewallCheckService(t, false)
	rendered := ""
	failing := true
	calls := stubFirewallCommands(t, func(command string, args ...string) (string, error) {
		if command == "/sbin/pfctl" && len(args) == 2 && args[0] == "-nf" {
			data, err := os.ReadFile(filepath.Join(filepath.Dir(args[1]), "traffic-rules.conf"))
			if err != nil {
				return "", err
			}
			rendered = string(data)
			if failing {
				return "", fmt.Errorf("command execution failed: exit status 1, output: %s:2: syntax error", filepath.Join(filepath.Dir(args[1]), "traffic-rules.conf"))
			}
		}
		return "", nil
	})

	_, err := svc.CreateFirewallTrafficRule(trafficRequest("checked"))
	if !errors.Is(err, ErrInvalidFirewallTrafficRule) || FirewallTrafficRuleErrorCode(err) != "pf_validation_failed" || FirewallValidationDetail(err) == "" {
		t.Fatalf("pf rejection while off: %v (%q)", err, FirewallTrafficRuleErrorCode(err))
	}
	var count int64
	if err := db.Model(&networkModels.FirewallTrafficRule{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("rule kept after pf rejected it: count=%d err=%v", count, err)
	}

	failing = false
	id, err := svc.CreateFirewallTrafficRule(trafficRequest("checked"))
	if err != nil {
		t.Fatalf("create while off: %v", err)
	}
	if !strings.Contains(rendered, fmt.Sprintf(`label "%s"`, trafficRuleLabel(id))) {
		t.Fatalf("checked config did not contain the rule:\n%s", rendered)
	}
	for _, call := range *calls {
		if strings.HasPrefix(call, "/sbin/pfctl ") && !strings.HasPrefix(call, "/sbin/pfctl -nf ") {
			t.Fatalf("firewall that is off was changed: %v", *calls)
		}
	}
}

func TestFirewallTrafficRuleCheckUsesTheStoredAdvancedSections(t *testing.T) {
	svc, db := newFirewallCheckService(t, false)
	if err := db.Model(&networkModels.FirewallAdvancedSettings{}).Where("id > 0").Update("pre_rules", `wan = "em0"`).Error; err != nil {
		t.Fatal(err)
	}
	checked := ""
	stubFirewallCommands(t, func(command string, args ...string) (string, error) {
		if command == "/sbin/pfctl" && len(args) == 2 && args[0] == "-nf" {
			data, err := os.ReadFile(args[1])
			checked = string(data)
			return "", err
		}
		return "", nil
	})
	request := trafficRequest("advanced")
	request.Kind, request.RawPF = "advanced", "pass in on $wan"
	request.Action, request.Direction, request.Protocol, request.Family = "", "", "", ""
	if _, err := svc.CreateFirewallTrafficRule(request); err != nil {
		t.Fatalf("create: %v", err)
	}
	if !strings.Contains(checked, `wan = "em0"`) {
		t.Fatalf("checked pf.conf left out the advanced sections:\n%s", checked)
	}
}

func TestFirewallTrafficRuleCheckIsSkippedWhenPFCannotBeAsked(t *testing.T) {
	svc, db := newFirewallCheckService(t, false)
	calls := stubFirewallCommands(t, func(command string, args ...string) (string, error) {
		return "", fmt.Errorf("command execution failed: exit status 1, output: pfctl: Failed to open netlink: Operation not permitted")
	})
	if _, err := svc.CreateFirewallTrafficRule(trafficRequest("no permission")); err != nil {
		t.Fatalf("a pfctl that can't run blocked the save: %v", err)
	}
	if len(*calls) != 1 {
		t.Fatalf("pfctl calls = %v, want one check", *calls)
	}

	if err := os.Remove(pfDevicePath); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateFirewallTrafficRule(trafficRequest("no pf")); err != nil {
		t.Fatalf("create without pf loaded: %v", err)
	}
	if len(*calls) != 1 {
		t.Fatalf("pfctl ran without /dev/pf: %v", *calls)
	}
	var count int64
	if err := db.Model(&networkModels.FirewallTrafficRule{}).Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("rules saved = %d err=%v, want 2", count, err)
	}
}

func TestFirewallTrafficRuleRollbackFailureIsNotAnInvalidRule(t *testing.T) {
	svc, db := newFirewallCheckService(t, false)
	if err := db.Migrator().DropTable(&networkModels.FirewallTrafficRule{}); err != nil {
		t.Fatal(err)
	}
	applyErr := invalidFirewallTrafficRule(errors.New("no_usable_address_combination: traffic rule id=1"))
	err := svc.restoreFirewallTrafficRulesAfterApplyFailure(nil, applyErr)
	if err == nil || errors.Is(err, ErrInvalidFirewallTrafficRule) || !strings.Contains(err.Error(), "rollback failed") {
		t.Fatalf("rollback failure = %v, want an internal error", err)
	}
}

func TestDefaultAllowRulesGoAfterManagedRules(t *testing.T) {
	svc, db := newFirewallCheckService(t, true)
	managed := networkModels.FirewallTrafficRule{Name: "Allow WireGuard", Priority: 1, Action: "pass", Direction: "in", Protocol: "udp", Family: "any"}
	if err := db.Create(&managed).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&managed).UpdateColumn("visible", false).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := svc.ensureDefaultAllowTrafficRules(); err != nil {
			t.Fatal(err)
		}
	}
	var rules []networkModels.FirewallTrafficRule
	if err := db.Where("visible = ?", true).Order("priority ASC").Find(&rules).Error; err != nil {
		t.Fatal(err)
	}
	if len(rules) != 2 || rules[0].Priority != 2 || rules[1].Priority != 3 {
		t.Fatalf("default rules = %+v, want two rules after the managed one", rules)
	}
}

func TestFirewallPortSelectorsWriteCommaListsInBraces(t *testing.T) {
	for raw, want := range map[string]string{
		"53, 80":     "{ 53, 80 }",
		"53,80,443":  "{ 53, 80, 443 }",
		"{ 22, 80 }": "{ 22, 80 }",
		"1000:2000":  "1000:2000",
		"8080":       "8080",
	} {
		if got := firewallPortSelector(raw, nil); got != want {
			t.Fatalf("firewallPortSelector(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestFirewallTrafficCountersSkipManagedRules(t *testing.T) {
	svc, db := newFirewallCheckService(t, true)
	stubFirewallCommands(t, func(command string, args ...string) (string, error) {
		if command == "/sbin/pfctl" && len(args) == 3 && args[0] == "-a" {
			return "", fmt.Errorf("pf unavailable")
		}
		return "", nil
	})
	managed := networkModels.FirewallTrafficRule{Name: "managed", Priority: 1, Action: "pass", Direction: "in", Protocol: "any", Family: "any"}
	visible := networkModels.FirewallTrafficRule{Name: "visible", Visible: true, Priority: 2, Action: "pass", Direction: "in", Protocol: "any", Family: "any"}
	if err := db.Create(&[]*networkModels.FirewallTrafficRule{&managed, &visible}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&managed).UpdateColumn("visible", false).Error; err != nil {
		t.Fatal(err)
	}
	counters, err := svc.GetFirewallTrafficRuleCounters()
	if err != nil || len(counters) != 1 || counters[0].ID != visible.ID {
		t.Fatalf("counters = %+v err=%v, want only the visible rule", counters, err)
	}
}

func TestObjectRefreshKeepsTheAddressesATrafficRuleNeeds(t *testing.T) {
	for _, kind := range []string{"FQDN", "List"} {
		t.Run(kind, func(t *testing.T) {
			svc, db := newNetworkServiceForTest(t, &models.BasicSettings{}, &networkModels.FirewallTrafficRule{}, &networkModels.Object{},
				&networkModels.ObjectEntry{}, &networkModels.ObjectResolution{}, &networkModels.ObjectListSnapshot{})
			answers := []string{"10.0.0.10"}
			entry := "web.example"
			if kind == "List" {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					_, _ = fmt.Fprint(w, strings.Join(answers, "\n"))
				}))
				defer server.Close()
				entry = server.URL
			}
			previousResolver := refreshNetworkObjectFQDN
			t.Cleanup(func() { refreshNetworkObjectFQDN = previousResolver })
			refreshNetworkObjectFQDN = func(context.Context, string) ([]string, error) { return answers, nil }
			object := networkModels.Object{Type: kind, Name: "web", Entries: []networkModels.ObjectEntry{{Value: entry}}}
			if err := db.Create(&object).Error; err != nil {
				t.Fatal(err)
			}
			if err := svc.RefreshObjectByID(object.ID); err != nil {
				t.Fatal(err)
			}
			rule := networkModels.FirewallTrafficRule{Name: "web", Visible: true, Enabled: true, Action: "block", Direction: "in",
				Protocol: "any", Family: "inet", DestObjID: &object.ID}
			if err := db.Create(&rule).Error; err != nil {
				t.Fatal(err)
			}
			stored := func() []string {
				values, err := svc.loadDynamicValuesForObjects(map[uint]*networkModels.Object{object.ID: &object})
				if err != nil {
					t.Fatal(err)
				}
				return values[object.ID]
			}

			for _, candidate := range [][]string{{"2001:db8::10"}, {}} {
				answers = candidate
				if err := svc.RefreshObjectByID(object.ID); err == nil {
					t.Fatalf("refresh to %v accepted although the rule would match nothing", candidate)
				}
				if values := stored(); !slices.Equal(values, []string{"10.0.0.10"}) {
					t.Fatalf("refresh to %v replaced the last good addresses: %v", candidate, values)
				}
			}
			answers = []string{"2001:db8::10"}
			_ = svc.RefreshObjectByID(object.ID)
			var refreshed networkModels.Object
			if err := db.First(&refreshed, object.ID).Error; err != nil ||
				!strings.HasPrefix(refreshed.LastRefreshError, "network_object_refresh_invalid_traffic_rule:") {
				t.Fatalf("refusal not reported on the object: %q err=%v", refreshed.LastRefreshError, err)
			}

			answers = []string{"10.0.0.11"}
			if err := svc.RefreshObjectByID(object.ID); err != nil || !slices.Equal(stored(), []string{"10.0.0.11"}) {
				t.Fatalf("usable refresh failed: %v values=%v", err, stored())
			}
			if err := db.Model(&rule).Update("enabled", false).Error; err != nil {
				t.Fatal(err)
			}
			answers = []string{"2001:db8::10"}
			if err := svc.RefreshObjectByID(object.ID); err != nil {
				t.Fatalf("refresh refused for a disabled rule: %v", err)
			}
		})
	}
}

func TestEditingAnObjectATrafficRuleNeedsIsRefused(t *testing.T) {
	svc, db := newDHCPObjectEditServiceForTest(t)
	host := networkModels.Object{Name: "web", Type: "Host", Entries: []networkModels.ObjectEntry{{Value: "10.0.0.5"}}}
	if err := db.Create(&host).Error; err != nil {
		t.Fatal(err)
	}
	rule := networkModels.FirewallTrafficRule{Name: "web", Visible: true, Enabled: true, Action: "pass", Direction: "in",
		Protocol: "tcp", Family: "inet", DestObjID: &host.ID, DstPortsRaw: "443"}
	if err := db.Create(&rule).Error; err != nil {
		t.Fatal(err)
	}

	err := svc.EditObject(host.ID, host.Name, "Host", []string{"2001:db8::5"})
	if NetworkObjectErrorCode(err) != "network_object_invalid_traffic_rule" {
		t.Fatalf("edit to IPv6 returned %v, want network_object_invalid_traffic_rule", err)
	}
	if values := objectValues(t, db, host.ID); !slices.Equal(values, []string{"10.0.0.5"}) {
		t.Fatalf("object values = %v, want them unchanged", values)
	}
	if err := svc.EditObject(host.ID, host.Name, "Host", []string{"10.0.0.6"}); err != nil {
		t.Fatalf("edit within the rule's family failed: %v", err)
	}
}

func TestTrafficRulesRenderAddressesOfMissingInterfaces(t *testing.T) {
	rule := networkModels.FirewallTrafficRule{ID: 9, Name: "vm", Enabled: true, Action: "pass", Direction: "in",
		Protocol: "tcp", Family: "inet", SourceRaw: "(sylve-missing0)", DestRaw: "any"}
	text, err := (&Service{}).renderTrafficRules([]networkModels.FirewallTrafficRule{rule}, nil)
	if err != nil || !strings.Contains(text, "from (sylve-missing0) to any") {
		t.Fatalf("rule for a missing interface: text=%q err=%v", text, err)
	}
}
