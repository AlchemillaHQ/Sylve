// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package jail

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	jailServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/jail"
	networkAttachment "github.com/alchemillahq/sylve/internal/network/attachment"
	"github.com/alchemillahq/sylve/internal/testutil"
	"github.com/alchemillahq/sylve/pkg/network/bridgevlan"
	"github.com/alchemillahq/sylve/pkg/network/iface"
)

type fakeJailSwitchRuntime struct {
	interfaces map[string]*iface.Interface
	calls      []string
	failures   map[string]error
}

func newFakeJailSwitchRuntime() *fakeJailSwitchRuntime {
	return &fakeJailSwitchRuntime{
		interfaces: map[string]*iface.Interface{},
		failures:   map[string]error{},
	}
}

func (r *fakeJailSwitchRuntime) addInterface(name string, mtu int, members ...string) {
	info := &iface.Interface{Name: name, MTU: mtu, Flags: iface.Flags{Raw: 0x1, Desc: []string{"UP"}}}
	for _, member := range members {
		info.BridgeMembers = append(info.BridgeMembers, iface.BridgeMember{Name: member})
	}
	r.interfaces[name] = info
}

func (r *fakeJailSwitchRuntime) record(call string) error {
	r.calls = append(r.calls, call)
	return r.failures[call]
}

func (r *fakeJailSwitchRuntime) setMember(bridge, member string, present bool) {
	info := r.interfaces[bridge]
	if info == nil {
		return
	}
	info.BridgeMembers = slices.DeleteFunc(info.BridgeMembers, func(candidate iface.BridgeMember) bool {
		return candidate.Name == member
	})
	if present {
		info.BridgeMembers = append(info.BridgeMembers, iface.BridgeMember{Name: member})
	}
}

func (r *fakeJailSwitchRuntime) hasMember(bridge, member string) bool {
	info := r.interfaces[bridge]
	if info == nil {
		return false
	}
	return slices.ContainsFunc(info.BridgeMembers, func(candidate iface.BridgeMember) bool {
		return candidate.Name == member
	})
}

func testVLANPolicyLabel(defaultVLAN *int, policy bridgevlan.PortPolicy) string {
	label := func(value *int) string {
		if value == nil {
			return "-"
		}
		return strconv.Itoa(*value)
	}
	return fmt.Sprintf("default=%s %s/%s/%v", label(defaultVLAN), policy.Mode, label(policy.UntaggedVLAN), policy.TaggedVLANs)
}

func installFakeJailSwitchRuntime(t *testing.T, runtime *fakeJailSwitchRuntime) {
	t.Helper()
	originalGet := jailGetInterface
	originalDown := jailSetMemberDown
	originalUp := jailSetMemberUp
	originalAdd := jailAddBridgeMember
	originalRemove := jailRemoveBridgeMember
	originalConfigure := jailConfigureFilteredMember
	originalRemoveFiltered := jailRemoveFilteredMember
	originalPrivate := jailSetMemberPrivate
	t.Cleanup(func() {
		jailGetInterface = originalGet
		jailSetMemberDown = originalDown
		jailSetMemberUp = originalUp
		jailAddBridgeMember = originalAdd
		jailRemoveBridgeMember = originalRemove
		jailConfigureFilteredMember = originalConfigure
		jailRemoveFilteredMember = originalRemoveFiltered
		jailSetMemberPrivate = originalPrivate
	})

	jailGetInterface = func(name string) (*iface.Interface, error) {
		info, ok := runtime.interfaces[name]
		if !ok {
			return nil, fmt.Errorf("interface %s not found", name)
		}
		copied := *info
		copied.BridgeMembers = slices.Clone(info.BridgeMembers)
		return &copied, nil
	}
	jailSetMemberDown = func(member string) error {
		return runtime.record("down " + member)
	}
	jailSetMemberUp = func(member string) error {
		return runtime.record("up " + member)
	}
	jailAddBridgeMember = func(bridge, member string) error {
		if err := runtime.record("addm " + bridge + " " + member); err != nil {
			return err
		}
		runtime.setMember(bridge, member, true)
		return nil
	}
	jailRemoveBridgeMember = func(bridge, member string) error {
		if err := runtime.record("deletem " + bridge + " " + member); err != nil {
			return err
		}
		runtime.setMember(bridge, member, false)
		return nil
	}
	jailConfigureFilteredMember = func(bridge, member string, defaultVLAN *int, policy bridgevlan.PortPolicy) error {
		if err := runtime.record(fmt.Sprintf("configure %s %s %s", bridge, member, testVLANPolicyLabel(defaultVLAN, policy))); err != nil {
			return err
		}
		runtime.setMember(bridge, member, true)
		return nil
	}
	jailRemoveFilteredMember = func(bridge, member string) error {
		if err := runtime.record("remove " + bridge + " " + member); err != nil {
			return err
		}
		runtime.setMember(bridge, member, false)
		return nil
	}
	jailSetMemberPrivate = func(bridge, member string, private bool) error {
		return runtime.record(fmt.Sprintf("private %s %s %t", bridge, member, private))
	}
}

func requireCalls(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("runtime calls:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func accessPolicy(vlan int) bridgevlan.PortPolicy {
	return bridgevlan.PortPolicy{Mode: bridgevlan.ModeAccess, UntaggedVLAN: &vlan, TaggedVLANs: []int{}}
}

func TestJailNetworkEditIsSwitchOnly(t *testing.T) {
	macID, otherMACID, ipv4ID := uint(1), uint(2), uint(3)
	previous := jailModels.Network{
		ID: 7, Name: "lan", SwitchID: 1, SwitchType: "manual", MacID: &macID, IPv4ID: &ipv4ID,
	}
	zero := uint(0)
	for _, test := range []struct {
		name    string
		change  func(*jailModels.Network)
		created []uint
		want    bool
	}{
		{name: "switch", change: func(n *jailModels.Network) { n.SwitchID, n.SwitchType = 4, "standard" }, want: true},
		{name: "vlan policy", change: func(n *jailModels.Network) { n.VLANPolicy = accessPolicy(20) }, want: true},
		{name: "unset object written as zero", change: func(n *jailModels.Network) { n.IPv6ID = &zero }, want: true},
		{name: "name", change: func(n *jailModels.Network) { n.Name = "wan" }},
		{name: "mac", change: func(n *jailModels.Network) { n.MacID = &otherMACID }},
		{name: "address removed", change: func(n *jailModels.Network) { n.IPv4ID = nil }},
		{name: "dhcp", change: func(n *jailModels.Network) { n.DHCP = true }},
		{name: "slaac", change: func(n *jailModels.Network) { n.SLAAC = true }},
		{name: "ipv6 link-local", change: func(n *jailModels.Network) { n.IPv6LinkLocal = true }},
		{name: "default gateway", change: func(n *jailModels.Network) { n.DefaultGateway = true }},
		{name: "created object", change: func(*jailModels.Network) {}, created: []uint{9}},
	} {
		t.Run(test.name, func(t *testing.T) {
			updated := previous
			test.change(&updated)
			if got := jailNetworkEditIsSwitchOnly(previous, updated, test.created); got != test.want {
				t.Fatalf("jailNetworkEditIsSwitchOnly = %t, want %t", got, test.want)
			}
		})
	}
}

func TestJailNetworkEditIgnoresInertDefaultRoute(t *testing.T) {
	automatic := jailModels.Network{Name: "lan", SwitchID: 1, SwitchType: "manual", DHCP: true, SLAAC: true, DefaultGateway: true}
	cleared := automatic
	cleared.DefaultGateway = false
	if !jailNetworkEditIsSwitchOnly(automatic, cleared, nil) {
		t.Fatal("clearing the default route on a DHCP and SLAAC network counted as a change")
	}
	dhcpOnly := automatic
	dhcpOnly.SLAAC = false
	dhcpOnlyCleared := dhcpOnly
	dhcpOnlyCleared.DefaultGateway = false
	if jailNetworkEditIsSwitchOnly(dhcpOnly, dhcpOnlyCleared, nil) {
		t.Fatal("clearing the default route on a DHCP-only network did not count as a change")
	}
}

func TestJailNetworkAttachmentChanged(t *testing.T) {
	previous := jailModels.Network{SwitchID: 1, SwitchType: "manual", VLANPolicy: accessPolicy(20)}
	same := previous
	same.VLANPolicy = bridgevlan.PortPolicy{Mode: " ACCESS ", UntaggedVLAN: previous.VLANPolicy.UntaggedVLAN}
	if jailNetworkAttachmentChanged(previous, same) {
		t.Fatal("an equivalent VLAN policy on the same switch counted as a change")
	}
	moved := previous
	moved.SwitchID = 2
	if !jailNetworkAttachmentChanged(previous, moved) {
		t.Fatal("a different switch did not count as a change")
	}
	retagged := previous
	retagged.VLANPolicy = accessPolicy(30)
	if !jailNetworkAttachmentChanged(previous, retagged) {
		t.Fatal("a different access VLAN did not count as a change")
	}
}

func TestJailSwitchMoveMovesMemberBetweenBridges(t *testing.T) {
	defaultVLAN := 1
	for _, test := range []struct {
		name string
		move jailSwitchMove
		want []string
	}{
		{
			name: "unfiltered to private",
			move: jailSwitchMove{
				member: "aaaab_net7a", up: true, attached: true,
				from: networkAttachment.ResolvedSwitch{Name: "LAN", Bridge: "bridge0"},
				to:   networkAttachment.ResolvedSwitch{Name: "DMZ", Bridge: "bridge1", Private: true},
			},
			want: []string{
				"down aaaab_net7a",
				"deletem bridge0 aaaab_net7a",
				"addm bridge1 aaaab_net7a",
				"private bridge1 aaaab_net7a true",
				"up aaaab_net7a",
			},
		},
		{
			name: "filtered to filtered",
			move: jailSwitchMove{
				member: "aaaab_net7a", up: true, attached: true,
				from:       networkAttachment.ResolvedSwitch{Name: "LAN", Bridge: "bridge0", VLANFiltering: true},
				fromPolicy: accessPolicy(20),
				to: networkAttachment.ResolvedSwitch{
					Name: "DMZ", Bridge: "bridge1", VLANFiltering: true, DefaultAccessVLAN: &defaultVLAN,
				},
				toPolicy: accessPolicy(30),
			},
			want: []string{
				"down aaaab_net7a",
				"remove bridge0 aaaab_net7a",
				"configure bridge1 aaaab_net7a default=1 access/30/[]",
				"private bridge1 aaaab_net7a false",
				"up aaaab_net7a",
			},
		},
		{
			name: "new VLAN on the same switch",
			move: jailSwitchMove{
				member: "aaaab_net7a", up: true, attached: true,
				from:       networkAttachment.ResolvedSwitch{Name: "LAN", Bridge: "bridge1", VLANFiltering: true},
				fromPolicy: accessPolicy(20),
				to:         networkAttachment.ResolvedSwitch{Name: "LAN", Bridge: "bridge1", VLANFiltering: true},
				toPolicy:   accessPolicy(30),
			},
			want: []string{
				"down aaaab_net7a",
				"configure bridge1 aaaab_net7a default=- access/30/[]",
				"private bridge1 aaaab_net7a false",
				"up aaaab_net7a",
			},
		},
		{
			name: "member that was down stays down",
			move: jailSwitchMove{
				member: "aaaab_net7a", attached: true,
				from: networkAttachment.ResolvedSwitch{Name: "LAN", Bridge: "bridge0"},
				to:   networkAttachment.ResolvedSwitch{Name: "DMZ", Bridge: "bridge1"},
			},
			want: []string{
				"down aaaab_net7a",
				"deletem bridge0 aaaab_net7a",
				"addm bridge1 aaaab_net7a",
				"private bridge1 aaaab_net7a false",
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			runtime := newFakeJailSwitchRuntime()
			runtime.addInterface(test.move.from.Bridge, 1500, test.move.member)
			runtime.addInterface(test.move.to.Bridge, 1500)
			if test.move.from.Bridge == test.move.to.Bridge {
				runtime.addInterface(test.move.to.Bridge, 1500, test.move.member)
			}
			installFakeJailSwitchRuntime(t, runtime)

			if err := test.move.apply(); err != nil {
				t.Fatalf("apply switch move: %v", err)
			}
			requireCalls(t, runtime.calls, test.want)
			if !runtime.hasMember(test.move.to.Bridge, test.move.member) {
				t.Fatalf("%s is not a member of %s after the move", test.move.member, test.move.to.Bridge)
			}
			if test.move.from.Bridge != test.move.to.Bridge && runtime.hasMember(test.move.from.Bridge, test.move.member) {
				t.Fatalf("%s is still a member of %s after the move", test.move.member, test.move.from.Bridge)
			}
		})
	}
}

func TestJailSwitchMoveAttachesDetachedMember(t *testing.T) {
	runtime := newFakeJailSwitchRuntime()
	runtime.addInterface("bridge1", 1500)
	installFakeJailSwitchRuntime(t, runtime)

	move := jailSwitchMove{
		member: "aaaab_net7a", up: true,
		from: networkAttachment.ResolvedSwitch{Name: "LAN", Bridge: "bridge0"},
		to:   networkAttachment.ResolvedSwitch{Name: "DMZ", Bridge: "bridge1"},
	}
	if err := move.apply(); err != nil {
		t.Fatalf("apply switch move: %v", err)
	}
	requireCalls(t, runtime.calls, []string{
		"down aaaab_net7a",
		"addm bridge1 aaaab_net7a",
		"private bridge1 aaaab_net7a false",
		"up aaaab_net7a",
	})
}

func TestJailSwitchMoveRestoresPreviousSwitchOnFailure(t *testing.T) {
	for _, test := range []struct {
		name     string
		failures map[string]error
		want     []string
	}{
		{
			name:     "attach fails",
			failures: map[string]error{"addm bridge1 aaaab_net7a": errors.New("device busy")},
			want: []string{
				"down aaaab_net7a",
				"deletem bridge0 aaaab_net7a",
				"addm bridge1 aaaab_net7a",
				"addm bridge0 aaaab_net7a",
				"private bridge0 aaaab_net7a false",
				"up aaaab_net7a",
			},
		},
		{
			name:     "isolation fails",
			failures: map[string]error{"private bridge1 aaaab_net7a true": errors.New("ioctl failed")},
			want: []string{
				"down aaaab_net7a",
				"deletem bridge0 aaaab_net7a",
				"addm bridge1 aaaab_net7a",
				"private bridge1 aaaab_net7a true",
				"deletem bridge1 aaaab_net7a",
				"addm bridge0 aaaab_net7a",
				"private bridge0 aaaab_net7a false",
				"up aaaab_net7a",
			},
		},
		{
			name:     "detach fails",
			failures: map[string]error{"deletem bridge0 aaaab_net7a": errors.New("ioctl failed")},
			want: []string{
				"down aaaab_net7a",
				"deletem bridge0 aaaab_net7a",
				"private bridge0 aaaab_net7a false",
				"up aaaab_net7a",
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			runtime := newFakeJailSwitchRuntime()
			runtime.addInterface("bridge0", 1500, "aaaab_net7a")
			runtime.addInterface("bridge1", 1500)
			runtime.failures = test.failures
			installFakeJailSwitchRuntime(t, runtime)

			move := jailSwitchMove{
				member: "aaaab_net7a", up: true, attached: true,
				from: networkAttachment.ResolvedSwitch{Name: "LAN", Bridge: "bridge0"},
				to:   networkAttachment.ResolvedSwitch{Name: "DMZ", Bridge: "bridge1", Private: true},
			}
			err := move.apply()
			if err == nil || !strings.HasPrefix(err.Error(), "jail_network_switch_move_failed:") {
				t.Fatalf("apply error = %v, want jail_network_switch_move_failed", err)
			}
			requireCalls(t, runtime.calls, test.want)
			if !runtime.hasMember("bridge0", "aaaab_net7a") || runtime.hasMember("bridge1", "aaaab_net7a") {
				t.Fatalf("rollback left bridge0=%v bridge1=%v", runtime.interfaces["bridge0"].BridgeMembers, runtime.interfaces["bridge1"].BridgeMembers)
			}
		})
	}
}

func TestJailSwitchMoveReportsFailedRollback(t *testing.T) {
	runtime := newFakeJailSwitchRuntime()
	runtime.addInterface("bridge0", 1500, "aaaab_net7a")
	runtime.addInterface("bridge1", 1500)
	runtime.failures = map[string]error{
		"addm bridge1 aaaab_net7a": errors.New("device busy"),
		"addm bridge0 aaaab_net7a": errors.New("no such interface"),
	}
	installFakeJailSwitchRuntime(t, runtime)

	move := jailSwitchMove{
		member: "aaaab_net7a", up: true, attached: true,
		from: networkAttachment.ResolvedSwitch{Name: "LAN", Bridge: "bridge0"},
		to:   networkAttachment.ResolvedSwitch{Name: "DMZ", Bridge: "bridge1"},
	}
	err := move.apply()
	if err == nil || !strings.HasPrefix(err.Error(), "jail_network_switch_rollback_failed:") {
		t.Fatalf("apply error = %v, want jail_network_switch_rollback_failed", err)
	}
	if !strings.Contains(err.Error(), "device busy") || !strings.Contains(err.Error(), "no such interface") {
		t.Fatalf("rollback error lost a cause: %v", err)
	}
}

func TestPlanJailSwitchMoveChecksRuntime(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &networkModels.ManualSwitch{}, &networkModels.StandardSwitch{}, &networkModels.NetworkPort{})
	lan := networkModels.ManualSwitch{Name: "LAN", Bridge: "bridge0"}
	dmz := networkModels.ManualSwitch{Name: "DMZ", Bridge: "bridge1"}
	if err := db.Create(&lan).Error; err != nil {
		t.Fatalf("seed LAN switch: %v", err)
	}
	if err := db.Create(&dmz).Error; err != nil {
		t.Fatalf("seed DMZ switch: %v", err)
	}
	originalInspect := jailInspectBridgeVLAN
	jailInspectBridgeVLAN = func(string) (bridgevlan.BridgeState, error) {
		return bridgevlan.BridgeState{}, nil
	}
	t.Cleanup(func() { jailInspectBridgeVLAN = originalInspect })

	service := &Service{DB: db, ctidHashByCTID: make(map[uint]string)}
	member := fmt.Sprintf("%s_net7a", service.GetCTIDHash(7501))
	previous := jailModels.Network{ID: 7, Name: "lan", SwitchID: lan.ID, SwitchType: "manual"}
	updated := previous
	updated.SwitchID = dmz.ID

	for _, test := range []struct {
		name  string
		setup func(*fakeJailSwitchRuntime)
		want  string
	}{
		{
			name: "member missing",
			setup: func(runtime *fakeJailSwitchRuntime) {
				runtime.addInterface("bridge0", 1500)
				runtime.addInterface("bridge1", 1500)
			},
			want: "jail_network_runtime_interface_missing",
		},
		{
			name: "target bridge missing",
			setup: func(runtime *fakeJailSwitchRuntime) {
				runtime.addInterface(member, 1500)
				runtime.addInterface("bridge0", 1500, member)
			},
			want: "jail_network_switch_runtime_unavailable",
		},
		{
			name: "different MTU",
			setup: func(runtime *fakeJailSwitchRuntime) {
				runtime.addInterface(member, 1500)
				runtime.addInterface("bridge0", 1500, member)
				runtime.addInterface("bridge1", 9000)
			},
			want: "jail_network_switch_mtu_mismatch",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			runtime := newFakeJailSwitchRuntime()
			test.setup(runtime)
			installFakeJailSwitchRuntime(t, runtime)
			_, err := service.planJailSwitchMove(db, 7501, previous, updated)
			if err == nil || !strings.HasPrefix(err.Error(), test.want+":") {
				t.Fatalf("plan error = %v, want %s", err, test.want)
			}
			if len(runtime.calls) != 0 {
				t.Fatalf("planning changed the runtime: %v", runtime.calls)
			}
		})
	}

	t.Run("staying on the same bridge skips the MTU check", func(t *testing.T) {
		runtime := newFakeJailSwitchRuntime()
		runtime.addInterface(member, 1500)
		runtime.addInterface("bridge0", 9000, member)
		installFakeJailSwitchRuntime(t, runtime)
		move, err := service.planJailSwitchMove(db, 7501, previous, previous)
		if err != nil {
			t.Fatalf("plan same-bridge change: %v", err)
		}
		if !move.attached || move.from.Bridge != move.to.Bridge {
			t.Fatalf("planned move = %+v", move)
		}
	})

	t.Run("plans the move", func(t *testing.T) {
		runtime := newFakeJailSwitchRuntime()
		runtime.addInterface(member, 1500)
		runtime.addInterface("bridge0", 1500, member)
		runtime.addInterface("bridge1", 1500)
		installFakeJailSwitchRuntime(t, runtime)
		move, err := service.planJailSwitchMove(db, 7501, previous, updated)
		if err != nil {
			t.Fatalf("plan switch move: %v", err)
		}
		if move.member != member || !move.up || !move.attached || move.from.Bridge != "bridge0" || move.to.Bridge != "bridge1" {
			t.Fatalf("planned move = %+v", move)
		}
	})
}

type runningJailNetworkFixture struct {
	*jailNetworkSyncFixture
	lan     jailModels.Network
	target  networkModels.ManualSwitch
	member  string
	runtime *fakeJailSwitchRuntime
}

func newRunningJailNetworkFixture(t *testing.T, ctID uint, template jailModels.Network) *runningJailNetworkFixture {
	t.Helper()
	requireSystemUUIDOrSkip(t)
	base := newJailNetworkSyncFixture(t, jailModels.JailTypeFreeBSD, ctID)
	if err := base.db.AutoMigrate(&clusterModels.ReplicationPolicy{}, &clusterModels.ReplicationLease{}); err != nil {
		t.Fatalf("migrate replication tables: %v", err)
	}
	macID := base.addObject(t, "Mac", fmt.Sprintf("02:00:00:00:%02x:%02x", (ctID>>8)&0xff, ctID&0xff))
	template.Name = "lan"
	template.MacID = &macID
	network := base.addNetwork(t, template)
	target := networkModels.ManualSwitch{Name: fmt.Sprintf("dmz-%d", ctID), Bridge: fmt.Sprintf("vm-dmz-%d", ctID)}
	if err := base.db.Create(&target).Error; err != nil {
		t.Fatalf("create target switch: %v", err)
	}
	if err := base.service.SyncNetwork(ctID, base.jail); err != nil {
		t.Fatalf("sync jail network: %v", err)
	}
	member := fmt.Sprintf("%s_net%da", base.service.GetCTIDHash(ctID), network.ID)
	runtime := newFakeJailSwitchRuntime()
	runtime.addInterface(member, 1500)
	runtime.addInterface(fmt.Sprintf("vm-sync-%d", ctID), 1500, member)
	runtime.addInterface(target.Bridge, 1500)
	installFakeJailSwitchRuntime(t, runtime)
	setJailEpairRuntimeState(t, func(*Service, uint) (bool, error) { return true, nil })
	return &runningJailNetworkFixture{
		jailNetworkSyncFixture: base,
		lan:                    network,
		target:                 target,
		member:                 member,
		runtime:                runtime,
	}
}

func (f *runningJailNetworkFixture) switchOnlyRequest(switchName string) jailServiceInterfaces.EditJailNetworkRequest {
	name := f.lan.Name
	zero := uint(0)
	empty := ""
	dhcp := f.lan.DHCP
	slaac := f.lan.SLAAC
	gateway := f.lan.DefaultGateway && !(dhcp && slaac)
	return jailServiceInterfaces.EditJailNetworkRequest{
		Name: &name, SwitchName: &switchName, MacID: f.lan.MacID, MACRaw: &empty,
		IP4: &zero, IP4Raw: &empty, IP4GW: &zero, IP4GwRaw: &empty,
		IP6: &zero, IP6Raw: &empty, IP6GW: &zero, IP6GwRaw: &empty,
		DHCP: &dhcp, SLAAC: &slaac, DefaultGateway: &gateway,
	}
}

func (f *runningJailNetworkFixture) preStartHook(t *testing.T) string {
	t.Helper()
	path, err := f.service.GetHookScriptPath(f.jail.CTID, "pre-start")
	if err != nil {
		t.Fatalf("get pre-start hook: %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read pre-start hook: %v", err)
	}
	return string(content)
}

func (f *runningJailNetworkFixture) storedNetwork(t *testing.T) jailModels.Network {
	t.Helper()
	var network jailModels.Network
	if err := f.db.First(&network, f.lan.ID).Error; err != nil {
		t.Fatalf("reload jail network: %v", err)
	}
	return network
}

func TestEditNetworkMovesRunningJailToAnotherSwitch(t *testing.T) {
	fixture := newRunningJailNetworkFixture(t, 7401, jailModels.Network{})

	updated, err := fixture.service.EditNetwork(fixture.jail.CTID, fixture.lan.ID, fixture.switchOnlyRequest(fixture.target.Name))
	if err != nil {
		t.Fatalf("move running jail network: %v", err)
	}
	if updated.SwitchID != fixture.target.ID || updated.SwitchType != "manual" {
		t.Fatalf("updated network switch = %s:%d, want manual:%d", updated.SwitchType, updated.SwitchID, fixture.target.ID)
	}
	requireCalls(t, fixture.runtime.calls, []string{
		"down " + fixture.member,
		"deletem vm-sync-7401 " + fixture.member,
		"addm vm-dmz-7401 " + fixture.member,
		"private vm-dmz-7401 " + fixture.member + " false",
		"up " + fixture.member,
	})
	if calls := fixture.jailNetworkSyncFixture.network.deleteEpairCalls; len(calls) != 0 {
		t.Fatalf("moving a running jail destroyed epairs: %v", calls)
	}
	if stored := fixture.storedNetwork(t); stored.SwitchID != fixture.target.ID {
		t.Fatalf("stored switch = %d, want %d", stored.SwitchID, fixture.target.ID)
	}
	hook := fixture.preStartHook(t)
	if !strings.Contains(hook, "ifconfig vm-dmz-7401 addm "+fixture.member) || strings.Contains(hook, "ifconfig vm-sync-7401 addm") {
		t.Fatalf("pre-start hook does not attach to the new switch:\n%s", hook)
	}
}

func TestEditNetworkMovesRunningJailWithAutomaticAddressing(t *testing.T) {
	fixture := newRunningJailNetworkFixture(t, 7407, jailModels.Network{DHCP: true, SLAAC: true, DefaultGateway: true})

	updated, err := fixture.service.EditNetwork(fixture.jail.CTID, fixture.lan.ID, fixture.switchOnlyRequest(fixture.target.Name))
	if err != nil {
		t.Fatalf("move running jail network that uses DHCP and SLAAC: %v", err)
	}
	if updated.SwitchID != fixture.target.ID || !updated.DHCP || !updated.SLAAC || updated.DefaultGateway {
		t.Fatalf(
			"updated network = switch %d dhcp=%t slaac=%t defaultGateway=%t",
			updated.SwitchID, updated.DHCP, updated.SLAAC, updated.DefaultGateway,
		)
	}
	if !fixture.runtime.hasMember("vm-dmz-7407", fixture.member) || fixture.runtime.hasMember("vm-sync-7407", fixture.member) {
		t.Fatalf("member was not moved: %v", fixture.runtime.calls)
	}
}

func TestEditNetworkRunningJailRejectsOtherChanges(t *testing.T) {
	fixture := newRunningJailNetworkFixture(t, 7402, jailModels.Network{})
	hookBefore := fixture.preStartHook(t)

	for _, test := range []struct {
		name   string
		change func(*jailServiceInterfaces.EditJailNetworkRequest)
	}{
		{name: "name", change: func(req *jailServiceInterfaces.EditJailNetworkRequest) {
			name := "renamed"
			req.Name = &name
		}},
		{name: "mac", change: func(req *jailServiceInterfaces.EditJailNetworkRequest) {
			mac := "02:00:00:00:74:99"
			req.MacID = nil
			req.MACRaw = &mac
		}},
		{name: "address", change: func(req *jailServiceInterfaces.EditJailNetworkRequest) {
			address := "192.0.2.10/24"
			req.IP4Raw = &address
		}},
		{name: "dhcp", change: func(req *jailServiceInterfaces.EditJailNetworkRequest) {
			on := true
			req.DHCP = &on
		}},
		{name: "ipv6 link-local", change: func(req *jailServiceInterfaces.EditJailNetworkRequest) {
			on := true
			req.IPv6LinkLocal = &on
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := fixture.switchOnlyRequest(fixture.target.Name)
			test.change(&req)
			_, err := fixture.service.EditNetwork(fixture.jail.CTID, fixture.lan.ID, req)
			if err == nil || !strings.Contains(err.Error(), "jail_network_change_requires_inactive") {
				t.Fatalf("EditNetwork error = %v, want jail_network_change_requires_inactive", err)
			}
		})
	}

	if len(fixture.runtime.calls) != 0 {
		t.Fatalf("rejected edits changed the runtime: %v", fixture.runtime.calls)
	}
	if stored := fixture.storedNetwork(t); stored.SwitchID != fixture.switchID || stored.Name != "lan" {
		t.Fatalf("rejected edits changed the network: %+v", stored)
	}
	var objects int64
	if err := fixture.db.Model(&networkModels.Object{}).Count(&objects).Error; err != nil {
		t.Fatalf("count network objects: %v", err)
	}
	if objects != 1 {
		t.Fatalf("rejected edits left %d network objects, want 1", objects)
	}
	if hook := fixture.preStartHook(t); hook != hookBefore {
		t.Fatalf("rejected edits rewrote the pre-start hook:\n%s", hook)
	}
}

func TestEditNetworkTogglesIPv6LinkLocalOnStoppedJail(t *testing.T) {
	fixture := newRunningJailNetworkFixture(t, 7408, jailModels.Network{})
	setJailEpairRuntimeState(t, func(*Service, uint) (bool, error) { return false, nil })
	hash := fixture.service.GetCTIDHash(fixture.jail.CTID)
	epairB := fmt.Sprintf("%s_net%db", hash, fixture.lan.ID)
	linkLocalLine := fmt.Sprintf(`ifconfig_%s_ipv6="inet6 auto_linklocal"`, epairB)
	upCommand := fmt.Sprintf("ifconfig -j %s %s up", hash, epairB)

	for _, enabled := range []bool{true, false} {
		value := enabled
		updated, err := fixture.service.EditNetwork(
			fixture.jail.CTID, fixture.lan.ID, jailServiceInterfaces.EditJailNetworkRequest{IPv6LinkLocal: &value},
		)
		if err != nil {
			t.Fatalf("set IPv6 link-local to %t: %v", enabled, err)
		}
		if updated.IPv6LinkLocal != enabled || fixture.storedNetwork(t).IPv6LinkLocal != enabled {
			t.Fatalf("IPv6 link-local = %t (stored %t), want %t", updated.IPv6LinkLocal, fixture.storedNetwork(t).IPv6LinkLocal, enabled)
		}
		if rcConf := fixture.readRCConf(t); strings.Contains(rcConf, linkLocalLine) != enabled {
			t.Fatalf("rc.conf link-local line present = %t, want %t:\n%s", !enabled, enabled, rcConf)
		}
		if _, postStart := fixture.readHook(t, "post-start"); strings.Contains(postStart, upCommand) == enabled {
			t.Fatalf("post-start up command present = %t, want %t:\n%s", enabled, !enabled, postStart)
		}
	}
}

func TestEditNetworkRunningJailWithoutChangesIsNoop(t *testing.T) {
	fixture := newRunningJailNetworkFixture(t, 7403, jailModels.Network{})

	updated, err := fixture.service.EditNetwork(
		fixture.jail.CTID, fixture.lan.ID, fixture.switchOnlyRequest(fmt.Sprintf("sync-switch-%d", fixture.jail.CTID)),
	)
	if err != nil {
		t.Fatalf("unchanged edit: %v", err)
	}
	if updated.SwitchID != fixture.switchID {
		t.Fatalf("unchanged edit moved the network to switch %d", updated.SwitchID)
	}
	if len(fixture.runtime.calls) != 0 {
		t.Fatalf("unchanged edit touched the runtime: %v", fixture.runtime.calls)
	}
}

func TestEditNetworkRunningJailRefusesDifferentMTU(t *testing.T) {
	fixture := newRunningJailNetworkFixture(t, 7404, jailModels.Network{})
	fixture.runtime.interfaces[fixture.target.Bridge].MTU = 9000

	_, err := fixture.service.EditNetwork(fixture.jail.CTID, fixture.lan.ID, fixture.switchOnlyRequest(fixture.target.Name))
	if err == nil || !strings.HasPrefix(err.Error(), "jail_network_switch_mtu_mismatch:") {
		t.Fatalf("EditNetwork error = %v, want jail_network_switch_mtu_mismatch", err)
	}
	if len(fixture.runtime.calls) != 0 {
		t.Fatalf("refused move changed the runtime: %v", fixture.runtime.calls)
	}
	if stored := fixture.storedNetwork(t); stored.SwitchID != fixture.switchID {
		t.Fatalf("refused move stored switch %d", stored.SwitchID)
	}
}

func TestEditNetworkRunningJailRestoresSwitchWhenMoveFails(t *testing.T) {
	fixture := newRunningJailNetworkFixture(t, 7405, jailModels.Network{})
	fixture.runtime.failures["addm vm-dmz-7405 "+fixture.member] = errors.New("device busy")

	_, err := fixture.service.EditNetwork(fixture.jail.CTID, fixture.lan.ID, fixture.switchOnlyRequest(fixture.target.Name))
	if err == nil || !strings.HasPrefix(err.Error(), "jail_network_switch_move_failed:") {
		t.Fatalf("EditNetwork error = %v, want jail_network_switch_move_failed", err)
	}
	if !fixture.runtime.hasMember("vm-sync-7405", fixture.member) || fixture.runtime.hasMember("vm-dmz-7405", fixture.member) {
		t.Fatalf("failed move left the member on the wrong bridge: %v", fixture.runtime.calls)
	}
	if stored := fixture.storedNetwork(t); stored.SwitchID != fixture.switchID {
		t.Fatalf("failed move stored switch %d, want %d", stored.SwitchID, fixture.switchID)
	}
	hook := fixture.preStartHook(t)
	if !strings.Contains(hook, "ifconfig vm-sync-7405 addm "+fixture.member) || strings.Contains(hook, "vm-dmz-7405") {
		t.Fatalf("failed move did not restore the pre-start hook:\n%s", hook)
	}
}

func TestEditNetworkRunningJailRejectsHostInterfaceChanges(t *testing.T) {
	fixture := newRunningJailNetworkFixture(t, 7406, jailModels.Network{})
	hostNetwork := fixture.addHostInterfaceNetwork(t, jailModels.Network{Name: "wan", HostInterface: "ixl0"})

	name := "uplink"
	_, err := fixture.service.EditNetwork(fixture.jail.CTID, hostNetwork.ID, jailServiceInterfaces.EditJailNetworkRequest{Name: &name})
	if err == nil || !strings.Contains(err.Error(), "jail_network_change_requires_inactive") {
		t.Fatalf("EditNetwork error = %v, want jail_network_change_requires_inactive", err)
	}
}

func TestNetworkMutationsOtherThanEditRejectRunningJail(t *testing.T) {
	requireSystemUUIDOrSkip(t)
	svc, db, _ := newJailNetworkValidationService(t)
	jail := jailModels.Jail{CTID: 9401, Name: "running-network", Type: jailModels.JailTypeFreeBSD}
	if err := db.Create(&jail).Error; err != nil {
		t.Fatalf("seed jail: %v", err)
	}
	sw := networkModels.StandardSwitch{Name: "sw-running", BridgeName: "vm-sw-running"}
	if err := db.Create(&sw).Error; err != nil {
		t.Fatalf("seed switch: %v", err)
	}
	network := jailModels.Network{JailID: jail.ID, Name: "lan", SwitchID: sw.ID, SwitchType: "standard"}
	if err := db.Create(&network).Error; err != nil {
		t.Fatalf("seed network: %v", err)
	}
	setJailEpairRuntimeState(t, func(*Service, uint) (bool, error) { return true, nil })

	_, addErr := svc.AddNetwork(jail.CTID, jailServiceInterfaces.AddJailNetworkRequest{Name: "wan", SwitchName: sw.Name})
	deleteErr := svc.DeleteNetwork(jail.CTID, network.ID)
	_, inheritErr := svc.SetInheritance(jail.CTID, true, false)
	for name, err := range map[string]error{"add": addErr, "delete": deleteErr, "inherit": inheritErr} {
		if err == nil || !strings.Contains(err.Error(), "jail_network_change_requires_inactive") {
			t.Fatalf("%s error = %v, want jail_network_change_requires_inactive", name, err)
		}
	}
}
