// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	"github.com/alchemillahq/sylve/internal/logger"
	networkAttachment "github.com/alchemillahq/sylve/internal/network/attachment"
	"github.com/alchemillahq/sylve/internal/network/reconcile"
	"github.com/alchemillahq/sylve/pkg/network/bridgevlan"
	"github.com/alchemillahq/sylve/pkg/network/iface"
	"gorm.io/gorm"
)

var (
	manualSwitchIfaceGet    = iface.Get
	manualSwitchNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

func (s *Service) GetManualSwitches() ([]networkModels.ManualSwitch, error) {
	switches := make([]networkModels.ManualSwitch, 0)
	if err := s.DB.Find(&switches).Error; err != nil {
		return nil, err
	}
	ids := make([]uint, 0, len(switches))
	for index := range switches {
		observeManualSwitchVLANState(&switches[index])
		ids = append(ids, switches[index].ID)
	}
	usage, err := s.manualSwitchUsage(ids...)
	if err != nil {
		return nil, err
	}
	for index := range switches {
		switches[index].UsedBy = usage[switches[index].ID]
	}
	return switches, nil
}

func (s *Service) CreateManualSwitch(name, bridge string) (*networkModels.ManualSwitch, error) {
	s.syncMutex.Lock()
	defer s.syncMutex.Unlock()

	name, bridge, err := normalizeManualSwitch(name, bridge)
	if err != nil {
		return nil, err
	}
	return s.createManualSwitchLocked(context.Background(), name, bridge)
}

func (s *Service) EnsureManualSwitchWithContext(ctx context.Context, name, bridge string) (*networkModels.ManualSwitch, error) {
	if err := reconcile.Lock(ctx, &s.syncMutex); err != nil {
		return nil, err
	}
	defer s.syncMutex.Unlock()

	name, bridge, err := normalizeManualSwitch(name, bridge)
	if err != nil {
		return nil, err
	}

	var existing networkModels.ManualSwitch
	err = s.DB.WithContext(ctx).Where("name = ?", name).First(&existing).Error
	switch {
	case err == nil:
		if existing.Bridge == bridge {
			if err := s.checkManualSwitchConflicts(existing.ID, name, bridge); err != nil {
				return nil, err
			}
			if err := validateManualSwitchBridge(bridge); err != nil {
				return nil, err
			}
			observeManualSwitchVLANState(&existing)
			return &existing, nil
		}
		return s.updateManualSwitchLocked(existing, name, bridge)
	case !errors.Is(err, gorm.ErrRecordNotFound):
		return nil, fmt.Errorf("load manual switch by name: %w", err)
	}

	return s.createManualSwitchLocked(ctx, name, bridge)
}

func (s *Service) createManualSwitchLocked(ctx context.Context, name, bridge string) (*networkModels.ManualSwitch, error) {
	if err := s.checkManualSwitchConflicts(0, name, bridge); err != nil {
		return nil, err
	}
	if err := validateManualSwitchBridge(bridge); err != nil {
		return nil, err
	}

	sw := &networkModels.ManualSwitch{
		Name:   name,
		Bridge: bridge,
	}
	observeManualSwitchVLANState(sw)

	if err := s.DB.WithContext(ctx).Create(sw).Error; err != nil {
		if isManualSwitchDuplicateError(err) {
			if conflictErr := s.checkManualSwitchConflicts(0, name, bridge); conflictErr != nil {
				return nil, conflictErr
			}
			return nil, manualSwitchConflict("manual_switch_conflict", err)
		}
		return nil, fmt.Errorf("create manual switch: %w", err)
	}

	return sw, nil
}

func (s *Service) DeleteManualSwitch(id uint) error {
	s.syncMutex.Lock()
	defer s.syncMutex.Unlock()

	sw, err := s.loadManualSwitch(id)
	if err != nil {
		return err
	}
	if err := s.checkManualSwitchUsage(id); err != nil {
		return err
	}

	if err := s.DB.Delete(&sw).Error; err != nil {
		return fmt.Errorf("delete manual switch: %w", err)
	}

	return nil
}

func (s *Service) UpdateManualSwitch(id uint, name, bridge string) (*networkModels.ManualSwitch, error) {
	s.syncMutex.Lock()
	defer s.syncMutex.Unlock()

	sw, err := s.loadManualSwitch(id)
	if err != nil {
		return nil, err
	}
	return s.updateManualSwitchLocked(sw, name, bridge)
}

func (s *Service) UpdateManualSwitchBridge(id uint, bridge string) (*networkModels.ManualSwitch, error) {
	s.syncMutex.Lock()
	defer s.syncMutex.Unlock()

	sw, err := s.loadManualSwitch(id)
	if err != nil {
		return nil, err
	}
	return s.updateManualSwitchLocked(sw, sw.Name, bridge)
}

func (s *Service) loadManualSwitch(id uint) (networkModels.ManualSwitch, error) {
	var sw networkModels.ManualSwitch
	if err := s.DB.First(&sw, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return sw, manualSwitchNotFound(err)
		}
		return sw, fmt.Errorf("load manual switch: %w", err)
	}
	return sw, nil
}

func (s *Service) updateManualSwitchLocked(oldSw networkModels.ManualSwitch, name, bridge string) (*networkModels.ManualSwitch, error) {
	id := oldSw.ID
	name, bridge, err := normalizeManualSwitch(name, bridge)
	if err != nil {
		return nil, err
	}
	if err := s.checkManualSwitchUsage(id); err != nil {
		return nil, err
	}
	if err := s.checkManualSwitchConflicts(id, name, bridge); err != nil {
		return nil, err
	}
	if err := validateManualSwitchBridge(bridge); err != nil {
		return nil, err
	}

	oldSw.Name = name
	oldSw.Bridge = bridge
	observeManualSwitchVLANState(&oldSw)

	if err := s.DB.Save(&oldSw).Error; err != nil {
		if isManualSwitchDuplicateError(err) {
			if conflictErr := s.checkManualSwitchConflicts(id, name, bridge); conflictErr != nil {
				return nil, conflictErr
			}
			return nil, manualSwitchConflict("manual_switch_conflict", err)
		}
		return nil, fmt.Errorf("update manual switch: %w", err)
	}

	return &oldSw, nil
}

func observeManualSwitchVLANState(sw *networkModels.ManualSwitch) {
	if err := populateManualSwitchVLANState(sw); err != nil {
		sw.VLANStateAvailable = false
		sw.VLANStateError = ManualSwitchErrorCode(err)
		if sw.VLANStateError == "manual_switch_operation_failed" {
			sw.VLANStateError = "manual_switch_vlan_state_unavailable"
		}
		logger.L.Debug().Err(err).
			Str("switch", sw.Name).
			Str("bridge", sw.Bridge).
			Str("code", sw.VLANStateError).
			Msg("manual_switch_vlan_state_unavailable")
	}
}

func populateManualSwitchVLANState(sw *networkModels.ManualSwitch) error {
	sw.VLANFiltering = false
	sw.DefaultAccessVLAN = nil
	sw.VLANStateAvailable = false
	sw.VLANStateError = ""
	state, err := syncInspectBridgeVLAN(sw.Bridge)
	if err != nil {
		return fmt.Errorf("inspect manual switch bridge %q VLAN state: %w", sw.Bridge, err)
	}
	if state.VLANFiltering && state.DefaultQinQ {
		return manualSwitchConflict("filtered_switch_qinq_unsupported", nil)
	}
	if state.VLANFiltering && state.DefaultPVID != 0 && !bridgevlan.ValidVLAN(state.DefaultPVID) {
		return manualSwitchConflict("invalid_manual_switch_default_pvid", nil)
	}

	sw.VLANFiltering = state.VLANFiltering
	if state.VLANFiltering && state.DefaultPVID != 0 {
		defaultAccessVLAN := state.DefaultPVID
		sw.DefaultAccessVLAN = &defaultAccessVLAN
	}
	sw.VLANStateAvailable = true
	return nil
}

func normalizeManualSwitch(name, bridge string) (string, string, error) {
	name = strings.TrimSpace(name)
	bridge = strings.TrimSpace(bridge)

	if name == "" || len(name) > MaxManualSwitchNameBytes || !manualSwitchNamePattern.MatchString(name) {
		return "", "", invalidManualSwitch("invalid_manual_switch_name", nil)
	}
	if networkAttachment.IsSlirpSwitchName(name) {
		return "", "", invalidManualSwitch("reserved_manual_switch_name", nil)
	}
	if bridge == "" || len(bridge) > MaxManualSwitchBridgeBytes {
		return "", "", invalidManualSwitch("invalid_manual_switch_bridge", nil)
	}

	return name, bridge, nil
}

func validateManualSwitchBridge(bridge string) error {
	br, err := manualSwitchIfaceGet(bridge)
	if err != nil {
		if isInterfaceMissingError(err) {
			return invalidManualSwitch("manual_switch_bridge_not_found", err)
		}
		return fmt.Errorf("inspect manual switch bridge %q: %w", bridge, err)
	}
	if br == nil {
		return invalidManualSwitch("manual_switch_bridge_not_found", nil)
	}

	for _, group := range br.Groups {
		if group == "bridge" {
			return nil
		}
	}
	return invalidManualSwitch("manual_switch_interface_not_bridge", nil)
}

func (s *Service) checkManualSwitchConflicts(id uint, name, bridge string) error {
	manualByName := s.DB.Model(&networkModels.ManualSwitch{}).Where("name = ?", name)
	manualByBridge := s.DB.Model(&networkModels.ManualSwitch{}).Where("bridge = ?", bridge)
	if id != 0 {
		manualByName = manualByName.Where("id <> ?", id)
		manualByBridge = manualByBridge.Where("id <> ?", id)
	}

	var count int64
	if err := manualByName.Count(&count).Error; err != nil {
		return fmt.Errorf("check manual switch name conflict: %w", err)
	}
	if count > 0 {
		return manualSwitchConflict("manual_switch_name_conflict", nil)
	}
	if err := s.DB.Model(&networkModels.StandardSwitch{}).Where("name = ?", name).Count(&count).Error; err != nil {
		return fmt.Errorf("check standard switch name conflict: %w", err)
	}
	if count > 0 {
		return manualSwitchConflict("manual_switch_name_conflict", nil)
	}
	if err := manualByBridge.Count(&count).Error; err != nil {
		return fmt.Errorf("check manual switch bridge conflict: %w", err)
	}
	if count > 0 {
		return manualSwitchConflict("manual_switch_bridge_conflict", nil)
	}
	if err := s.DB.Model(&networkModels.StandardSwitch{}).Where("bridge_name = ?", bridge).Count(&count).Error; err != nil {
		return fmt.Errorf("check standard switch bridge conflict: %w", err)
	}
	if count > 0 {
		return manualSwitchConflict("manual_switch_bridge_conflict", nil)
	}

	return nil
}

func (s *Service) checkManualSwitchUsage(id uint) error {
	usage, err := s.manualSwitchUsage(id)
	if err != nil {
		return err
	}
	if uses := usage[id]; len(uses) > 0 {
		return manualSwitchInUse("manual_switch_in_use_by_" + uses[0].Type)
	}
	return nil
}

func (s *Service) manualSwitchUsage(ids ...uint) (map[uint][]networkModels.SwitchUsage, error) {
	usage := make(map[uint][]networkModels.SwitchUsage, len(ids))
	if len(ids) == 0 {
		return usage, nil
	}

	sources := []struct {
		kind  string
		query *gorm.DB
	}{
		{"vm", s.DB.Model(&vmModels.Network{}).
			Select("DISTINCT vm_networks.switch_id, COALESCE(vms.rid, 0) AS id, COALESCE(vms.name, '') AS name").
			Joins("LEFT JOIN vms ON vms.id = vm_networks.vm_id").
			Where("vm_networks.switch_type = ? AND vm_networks.switch_id IN ?", "manual", ids)},
		{"jail", s.DB.Model(&jailModels.Network{}).
			Select("DISTINCT jail_networks.switch_id, COALESCE(jails.ct_id, 0) AS id, COALESCE(jails.name, '') AS name").
			Joins("LEFT JOIN jails ON jails.id = jail_networks.jid").
			Where("jail_networks.switch_type = ? AND jail_networks.switch_id IN ?", "manual", ids)},
		{"container_network", s.DB.Model(&containerModels.Network{}).
			Select("switch_id, id, name").
			Where("switch_type = ? AND switch_id IN ?", "manual", ids)},
		{"dhcp_config", s.DB.Table("dhcp_manual_switches").
			Select("manual_switch_id AS switch_id, dhcp_config_id AS id, '' AS name").
			Where("manual_switch_id IN ?", ids)},
		{"dhcp_range", s.DB.Model(&networkModels.DHCPRange{}).
			Select("manual_switch_id AS switch_id, id, start_ip || '-' || end_ip AS name").
			Where("manual_switch_id IN ?", ids)},
	}

	for _, source := range sources {
		var references []struct {
			SwitchID uint
			ID       uint
			Name     string
		}
		if err := source.query.Scan(&references).Error; err != nil {
			return nil, fmt.Errorf("check manual switch %s usage: %w", source.kind, err)
		}
		for _, reference := range references {
			usage[reference.SwitchID] = append(usage[reference.SwitchID], networkModels.SwitchUsage{
				Type: source.kind,
				ID:   reference.ID,
				Name: reference.Name,
			})
		}
	}
	return usage, nil
}

func isManualSwitchDuplicateError(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unique constraint") || strings.Contains(message, "duplicate key")
}
