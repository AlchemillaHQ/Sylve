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
	"slices"
	"strings"

	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	networkAttachment "github.com/alchemillahq/sylve/internal/network/attachment"
	"github.com/alchemillahq/sylve/pkg/network/bridgevlan"
	"github.com/alchemillahq/sylve/pkg/network/iface"
	"github.com/alchemillahq/sylve/pkg/utils"
	"gorm.io/gorm"
)

var (
	jailGetInterface         = iface.Get
	jailRemoveFilteredMember = bridgevlan.RemoveMember
	jailAddBridgeMember      = func(bridge, member string) error {
		_, err := utils.RunCommand("/sbin/ifconfig", bridge, "addm", member)
		return err
	}
	jailRemoveBridgeMember = func(bridge, member string) error {
		_, err := utils.RunCommand("/sbin/ifconfig", bridge, "deletem", member)
		return err
	}
	jailSetMemberUp = func(member string) error {
		_, err := utils.RunCommand("/sbin/ifconfig", member, "up")
		return err
	}
)

type jailSwitchMove struct {
	member     string
	up         bool
	attached   bool
	from       networkAttachment.ResolvedSwitch
	fromPolicy bridgevlan.PortPolicy
	to         networkAttachment.ResolvedSwitch
	toPolicy   bridgevlan.PortPolicy
}

func sameJailNetworkObject(a, b *uint) bool {
	if a == nil || *a == 0 {
		return b == nil || *b == 0
	}
	return b != nil && *a == *b
}

func sameJailVLANPolicy(a, b bridgevlan.PortPolicy) bool {
	if !strings.EqualFold(strings.TrimSpace(a.Mode), strings.TrimSpace(b.Mode)) {
		return false
	}
	if (a.UntaggedVLAN == nil) != (b.UntaggedVLAN == nil) {
		return false
	}
	if a.UntaggedVLAN != nil && *a.UntaggedVLAN != *b.UntaggedVLAN {
		return false
	}
	return slices.Equal(a.TaggedVLANs, b.TaggedVLANs)
}

func sameJailDefaultRoute(previous, updated jailModels.Network) bool {
	if previous.DefaultGateway == updated.DefaultGateway {
		return true
	}
	return previous.DHCP && previous.SLAAC && updated.DHCP && updated.SLAAC
}

func jailNetworkEditIsSwitchOnly(previous, updated jailModels.Network, createdObjectIDs []uint) bool {
	return len(createdObjectIDs) == 0 &&
		previous.Name == updated.Name &&
		previous.HostInterface == updated.HostInterface &&
		previous.DHCP == updated.DHCP &&
		previous.SLAAC == updated.SLAAC &&
		previous.IPv6LinkLocal == updated.IPv6LinkLocal &&
		sameJailDefaultRoute(previous, updated) &&
		sameJailNetworkObject(previous.MacID, updated.MacID) &&
		sameJailNetworkObject(previous.IPv4ID, updated.IPv4ID) &&
		sameJailNetworkObject(previous.IPv4GwID, updated.IPv4GwID) &&
		sameJailNetworkObject(previous.IPv6ID, updated.IPv6ID) &&
		sameJailNetworkObject(previous.IPv6GwID, updated.IPv6GwID)
}

func jailNetworkAttachmentChanged(previous, updated jailModels.Network) bool {
	return previous.SwitchID != updated.SwitchID ||
		previous.SwitchType != updated.SwitchType ||
		!sameJailVLANPolicy(previous.VLANPolicy, updated.VLANPolicy)
}

func isJailInterfaceMissing(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "not found")
}

func jailBridgeHasMember(bridge, member string) (bool, error) {
	if strings.TrimSpace(bridge) == "" {
		return false, nil
	}
	info, err := jailGetInterface(bridge)
	if err != nil {
		if isJailInterfaceMissing(err) {
			return false, nil
		}
		return false, fmt.Errorf("inspect %s members: %w", bridge, err)
	}
	for _, candidate := range info.BridgeMembers {
		if candidate.Name == member {
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) planJailSwitchMove(
	db *gorm.DB,
	ctID uint,
	previous jailModels.Network,
	updated jailModels.Network,
) (jailSwitchMove, error) {
	from, err := jailNetworkAttachmentResolver(db).ResolveDesiredByID(previous.SwitchType, previous.SwitchID)
	if err != nil {
		return jailSwitchMove{}, fmt.Errorf("jail_network_current_switch_unavailable: %w", err)
	}
	target := updated
	_, to, err := ResolveEffectiveNetworkAttachment(db, &target)
	if err != nil {
		return jailSwitchMove{}, err
	}
	move := jailSwitchMove{
		member:     fmt.Sprintf("%s_net%da", s.GetCTIDHash(ctID), previous.ID),
		from:       from,
		fromPolicy: previous.VLANPolicy,
		to:         to,
		toPolicy:   target.VLANPolicy,
	}

	memberInfo, err := jailGetInterface(move.member)
	if err != nil {
		if isJailInterfaceMissing(err) {
			return jailSwitchMove{}, fmt.Errorf("jail_network_runtime_interface_missing: %s", move.member)
		}
		return jailSwitchMove{}, fmt.Errorf("failed_to_inspect_jail_network_interface: %s: %w", move.member, err)
	}
	move.up = slices.Contains(memberInfo.Flags.Desc, "UP")
	move.attached, err = jailBridgeHasMember(from.Bridge, move.member)
	if err != nil {
		return jailSwitchMove{}, fmt.Errorf("failed_to_inspect_jail_network_switch: %w", err)
	}
	if move.attached && from.Bridge == to.Bridge {
		return move, nil
	}

	bridgeInfo, err := jailGetInterface(to.Bridge)
	if err != nil {
		return jailSwitchMove{}, fmt.Errorf("jail_network_switch_runtime_unavailable: %s: %w", to.Name, err)
	}
	if bridgeInfo.MTU != memberInfo.MTU {
		return jailSwitchMove{}, fmt.Errorf(
			"jail_network_switch_mtu_mismatch: %s uses MTU %d, %s uses MTU %d",
			to.Name, bridgeInfo.MTU, move.member, memberInfo.MTU,
		)
	}
	return move, nil
}

func (move jailSwitchMove) apply() error {
	err := move.run()
	if err == nil {
		return nil
	}
	if restoreErr := move.restore(); restoreErr != nil {
		return fmt.Errorf("jail_network_switch_rollback_failed: %w", errors.Join(err, restoreErr))
	}
	return fmt.Errorf("jail_network_switch_move_failed: %w", err)
}

func (move jailSwitchMove) run() error {
	if err := jailSetMemberDown(move.member); err != nil {
		return fmt.Errorf("lower %s: %w", move.member, err)
	}
	if move.attached && move.from.Bridge != move.to.Bridge {
		if err := detachJailSwitchMember(move.from, move.member); err != nil {
			return fmt.Errorf("detach %s from %s: %w", move.member, move.from.Bridge, err)
		}
	}
	return connectJailSwitchMember(move.to, move.toPolicy, move.member, move.up)
}

func (move jailSwitchMove) restore() error {
	if move.from.Bridge != move.to.Bridge {
		present, err := jailBridgeHasMember(move.to.Bridge, move.member)
		if err != nil {
			return err
		}
		if present {
			if err := detachJailSwitchMember(move.to, move.member); err != nil {
				return fmt.Errorf("detach %s from %s: %w", move.member, move.to.Bridge, err)
			}
		}
	}
	if move.attached {
		return connectJailSwitchMember(move.from, move.fromPolicy, move.member, move.up)
	}
	if !move.up {
		return nil
	}
	if err := jailSetMemberUp(move.member); err != nil {
		return fmt.Errorf("raise %s: %w", move.member, err)
	}
	return nil
}

func connectJailSwitchMember(
	sw networkAttachment.ResolvedSwitch,
	policy bridgevlan.PortPolicy,
	member string,
	up bool,
) error {
	if err := attachJailSwitchMember(sw, policy, member); err != nil {
		return fmt.Errorf("attach %s to %s: %w", member, sw.Bridge, err)
	}
	if err := jailSetMemberPrivate(sw.Bridge, member, sw.Private); err != nil {
		return fmt.Errorf("isolate %s on %s: %w", member, sw.Bridge, err)
	}
	if !up {
		return nil
	}
	if err := jailSetMemberUp(member); err != nil {
		return fmt.Errorf("raise %s: %w", member, err)
	}
	return nil
}

func attachJailSwitchMember(sw networkAttachment.ResolvedSwitch, policy bridgevlan.PortPolicy, member string) error {
	if sw.VLANFiltering {
		return jailConfigureFilteredMember(sw.Bridge, member, sw.DefaultAccessVLAN, policy)
	}
	present, err := jailBridgeHasMember(sw.Bridge, member)
	if err != nil || present {
		return err
	}
	return jailAddBridgeMember(sw.Bridge, member)
}

func detachJailSwitchMember(sw networkAttachment.ResolvedSwitch, member string) error {
	if sw.VLANFiltering {
		return jailRemoveFilteredMember(sw.Bridge, member)
	}
	return jailRemoveBridgeMember(sw.Bridge, member)
}
