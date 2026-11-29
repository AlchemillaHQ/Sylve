// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package iscsi

import (
	"errors"
	"fmt"
	"strings"

	iscsiModels "github.com/alchemillahq/sylve/internal/db/models/iscsi"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func validateTargetAuthMethod(authMethod, chapName, chapSecret, mutualChapName, mutualChapSecret string) error {
	switch authMethod {
	case "None":
		return nil
	case "CHAP":
		if chapName == "" || chapSecret == "" {
			return invalidRequest("chap_name_and_secret_required_for_chap")
		}
		if err := validateNativeQuotedValue(chapName, "chap_name"); err != nil {
			return err
		}
		if err := validateChapSecret(chapSecret, "chap_secret"); err != nil {
			return err
		}
		if err := validateNativeQuotedValue(chapSecret, "chap_secret"); err != nil {
			return err
		}
		return nil
	case "MutualCHAP":
		if chapName == "" || chapSecret == "" {
			return invalidRequest("chap_name_and_secret_required_for_mutual_chap")
		}
		if mutualChapName == "" || mutualChapSecret == "" {
			return invalidRequest("mutual_chap_name_and_secret_required_for_mutual_chap")
		}
		if err := validateNativeQuotedValue(chapName, "chap_name"); err != nil {
			return err
		}
		if err := validateNativeQuotedValue(mutualChapName, "mutual_chap_name"); err != nil {
			return err
		}
		if err := validateChapSecret(chapSecret, "chap_secret"); err != nil {
			return err
		}
		if err := validateChapSecret(mutualChapSecret, "mutual_chap_secret"); err != nil {
			return err
		}
		if err := validateNativeQuotedValue(chapSecret, "chap_secret"); err != nil {
			return err
		}
		if err := validateNativeQuotedValue(mutualChapSecret, "mutual_chap_secret"); err != nil {
			return err
		}
		return nil
	default:
		return invalidRequest(fmt.Sprintf("invalid_auth_method: %s", authMethod))
	}
}

type TargetInput struct {
	TargetName       string
	Alias            string
	AuthMethod       string
	CHAPName         string
	CHAPSecret       string
	MutualCHAPName   string
	MutualCHAPSecret string
	Portals          *[]iscsiModels.ISCSITargetPortal
	LUNs             *[]iscsiModels.ISCSITargetLUN
}

type TargetLUNView struct {
	iscsiModels.ISCSITargetLUN
	Available bool `json:"available"`
}

type TargetView struct {
	iscsiModels.ISCSITarget
	LUNs []TargetLUNView `json:"luns"`
}

func (s *Service) GetTargets() ([]iscsiModels.ISCSITarget, error) {
	var targets []iscsiModels.ISCSITarget
	if err := s.DB.Preload("Portals").Preload("LUNs").Order("id").Find(&targets).Error; err != nil {
		return nil, fmt.Errorf("failed_to_get_targets: %w", err)
	}
	return targets, nil
}

func (s *Service) TargetViews() ([]TargetView, error) {
	targets, err := s.GetTargets()
	if err != nil {
		return nil, err
	}
	views := make([]TargetView, len(targets))
	for i, target := range targets {
		views[i] = TargetView{ISCSITarget: target, LUNs: make([]TargetLUNView, len(target.LUNs))}
		for j, lun := range target.LUNs {
			_, err := s.statBacking("/dev/zvol/" + lun.ZVol)
			views[i].LUNs[j] = TargetLUNView{ISCSITargetLUN: lun, Available: err == nil}
		}
	}
	return views, nil
}

func (s *Service) CreateTarget(targetName, alias, authMethod, chapName, chapSecret, mutualChapName, mutualChapSecret string) error {
	return s.SaveTarget(0, TargetInput{TargetName: targetName, Alias: alias, AuthMethod: authMethod, CHAPName: chapName, CHAPSecret: chapSecret, MutualCHAPName: mutualChapName, MutualCHAPSecret: mutualChapSecret})
}

func (s *Service) UpdateTarget(id uint, targetName, alias, authMethod, chapName, chapSecret, mutualChapName, mutualChapSecret string) error {
	return s.SaveTarget(id, TargetInput{TargetName: targetName, Alias: alias, AuthMethod: authMethod, CHAPName: chapName, CHAPSecret: chapSecret, MutualCHAPName: mutualChapName, MutualCHAPSecret: mutualChapSecret})
}

func (s *Service) SaveTarget(id uint, input TargetInput) error {
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()

	targetName := strings.ToLower(strings.TrimSpace(input.TargetName))
	alias := strings.TrimSpace(input.Alias)
	chapName, chapSecret := strings.TrimSpace(input.CHAPName), input.CHAPSecret
	mutualChapName, mutualChapSecret := strings.TrimSpace(input.MutualCHAPName), input.MutualCHAPSecret

	if targetName == "" {
		return invalidRequest("target_name_required")
	}
	if err := validateBareConfigToken(targetName, "target_name", maxISCSINameLength); err != nil {
		return err
	}
	if err := validateNativeQuotedValue(alias, "alias"); err != nil {
		return err
	}

	authMethod := strings.TrimSpace(input.AuthMethod)
	if authMethod == "" {
		authMethod = "None"
	}

	var target iscsiModels.ISCSITarget
	if id != 0 {
		if err := s.DB.Preload("Portals").Preload("LUNs").Where("id = ?", id).First(&target).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return resourceNotFound("target_not_found", err)
			}
			return fmt.Errorf("failed_to_get_target: %w", err)
		}
	}

	if id == 0 || !strings.EqualFold(target.TargetName, targetName) {
		var duplicateCount int64
		if err := s.DB.Model(&iscsiModels.ISCSITarget{}).Where("LOWER(target_name) = ? AND id != ?", targetName, id).Count(&duplicateCount).Error; err != nil {
			return fmt.Errorf("failed_to_check_target_name: %w", err)
		}
		if duplicateCount > 0 {
			return resourceConflict("target_with_name_exists", nil)
		}
	}

	if chapSecret == "" && (target.AuthMethod == "CHAP" || target.AuthMethod == "MutualCHAP") {
		chapSecret = target.CHAPSecret
	}
	if mutualChapSecret == "" && target.AuthMethod == "MutualCHAP" {
		mutualChapSecret = target.MutualCHAPSecret
	}
	if authMethod == "None" {
		chapName, chapSecret, mutualChapName, mutualChapSecret = "", "", "", ""
	} else if authMethod == "CHAP" {
		mutualChapName, mutualChapSecret = "", ""
	}

	if err := validateTargetAuthMethod(authMethod, chapName, chapSecret, mutualChapName, mutualChapSecret); err != nil {
		return err
	}

	rename := id == 0 || target.TargetName != targetName
	target.TargetName = targetName
	target.Alias = alias
	target.AuthMethod = authMethod
	target.CHAPName = chapName
	target.CHAPSecret = chapSecret
	target.MutualCHAPName = mutualChapName
	target.MutualCHAPSecret = mutualChapSecret

	previousPortals, previousLUNs := target.Portals, target.LUNs
	if input.Portals != nil {
		portals, err := s.normalizePortals(*input.Portals)
		if err != nil {
			return err
		}
		target.Portals = portals
	}
	if input.LUNs != nil {
		luns, err := s.normalizeLUNs(id, *input.LUNs, previousLUNs)
		if err != nil {
			return err
		}
		target.LUNs = luns
	}

	var endpoints []portalEndpoint
	if input.Portals != nil {
		var targets []iscsiModels.ISCSITarget
		if err := s.DB.Preload("Portals").Find(&targets).Error; err != nil {
			return fmt.Errorf("failed_to_check_target_portals: %w", err)
		}
		var err error
		if endpoints, _, err = s.collectPortalEndpoints(withTarget(targets, target)); err != nil {
			return err
		}
	}
	if rename || input.Portals != nil || input.LUNs != nil {
		if err := s.preflightStoredTargets(func(targets []iscsiModels.ISCSITarget) []iscsiModels.ISCSITarget {
			return withTarget(targets, target)
		}); err != nil {
			return err
		}
	}
	if input.Portals != nil {
		if err := s.preflightListenerTransition(endpoints); err != nil {
			return resourceConflict(err.Error(), nil)
		}
	}

	if err := s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit(clause.Associations).Save(&target).Error; err != nil {
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return resourceConflict("target_with_name_exists", nil)
			}
			if id == 0 {
				return fmt.Errorf("failed_to_create_target: %w", err)
			}
			return fmt.Errorf("failed_to_update_target: %w", err)
		}
		if input.Portals != nil {
			if err := syncRows(tx, target.ID, previousPortals, target.Portals, portalKey, func(portal *iscsiModels.ISCSITargetPortal) { portal.ID, portal.TargetID = 0, target.ID }); err != nil {
				return fmt.Errorf("failed_to_save_portals: %w", err)
			}
		}
		if input.LUNs != nil {
			if err := syncRows(tx, target.ID, previousLUNs, target.LUNs, lunKey, func(lun *iscsiModels.ISCSITargetLUN) { lun.ID, lun.TargetID = 0, target.ID }); err != nil {
				return fmt.Errorf("failed_to_save_luns: %w", err)
			}
		}
		return nil
	}); err != nil {
		return err
	}

	return s.writeTargetConfig(true)
}

func withTarget(targets []iscsiModels.ISCSITarget, candidate iscsiModels.ISCSITarget) []iscsiModels.ISCSITarget {
	for i := range targets {
		if candidate.ID != 0 && targets[i].ID == candidate.ID {
			targets[i] = candidate
			return targets
		}
	}
	return append(targets, candidate)
}

func portalKey(portal iscsiModels.ISCSITargetPortal) string {
	return fmt.Sprintf("%s|%d", portal.Address, portal.Port)
}

func lunKey(lun iscsiModels.ISCSITargetLUN) string {
	return fmt.Sprintf("%d|%s", lun.LUNNumber, lun.ZVol)
}

func syncRows[T any](tx *gorm.DB, targetID uint, previous, next []T, key func(T) string, prepare func(*T)) error {
	kept := make(map[string]bool, len(next))
	for _, row := range next {
		kept[key(row)] = true
	}
	existing := make(map[string]bool, len(previous))
	for _, row := range previous {
		existing[key(row)] = true
		if !kept[key(row)] {
			if err := tx.Delete(&row).Error; err != nil {
				return err
			}
		}
	}
	for _, row := range next {
		if existing[key(row)] {
			continue
		}
		prepare(&row)
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) normalizePortals(input []iscsiModels.ISCSITargetPortal) ([]iscsiModels.ISCSITargetPortal, error) {
	portals := make([]iscsiModels.ISCSITargetPortal, 0, len(input))
	for _, portal := range input {
		endpoint, err := s.endpoint(portal.Address, portal.Port)
		if err != nil {
			return nil, err
		}
		portals = append(portals, iscsiModels.ISCSITargetPortal{Address: formatAddress(endpoint.address), Port: endpoint.port})
	}
	return portals, nil
}

func (s *Service) normalizeLUNs(targetID uint, input, previous []iscsiModels.ISCSITargetLUN) ([]iscsiModels.ISCSITargetLUN, error) {
	retained := make(map[string]bool, len(previous))
	for _, lun := range previous {
		retained[lun.ZVol] = true
	}
	numbers := make(map[int]bool, len(input))
	zvols := make(map[string]bool, len(input))
	luns := make([]iscsiModels.ISCSITargetLUN, 0, len(input))
	for _, lun := range input {
		zvol := strings.TrimSpace(lun.ZVol)
		if err := validateZVol(zvol); err != nil {
			return nil, err
		}
		if lun.LUNNumber < 0 {
			return nil, invalidRequest("lun_number_must_be_non_negative")
		}
		if lun.LUNNumber > maxTargetLUNNumber {
			return nil, invalidRequest("lun_number_must_be_between_0_and_1023")
		}
		if numbers[lun.LUNNumber] {
			return nil, resourceConflict("lun_number_already_in_use", nil)
		}
		if zvols[zvol] {
			return nil, resourceConflict("zvol_already_in_use", nil)
		}
		numbers[lun.LUNNumber], zvols[zvol] = true, true
		var used int64
		if err := s.DB.Model(&iscsiModels.ISCSITargetLUN{}).Where("z_vol = ? AND target_id != ?", zvol, targetID).Count(&used).Error; err != nil {
			return nil, fmt.Errorf("failed_to_check_lun_zvol: %w", err)
		}
		if used > 0 {
			return nil, resourceConflict("zvol_already_in_use", nil)
		}
		if !retained[zvol] {
			if _, err := s.statBacking("/dev/zvol/" + zvol); err != nil {
				return nil, invalidRequest("zvol_backing_not_available")
			}
		}
		luns = append(luns, iscsiModels.ISCSITargetLUN{LUNNumber: lun.LUNNumber, ZVol: zvol})
	}
	return luns, nil
}

func (s *Service) DeleteTarget(id uint) error {
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()

	var target iscsiModels.ISCSITarget
	if err := s.DB.Where("id = ?", id).First(&target).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return resourceNotFound("target_not_found", err)
		}
		return fmt.Errorf("failed_to_get_target: %w", err)
	}
	if err := s.ensureTargetHasNoSessions(target.TargetName); err != nil {
		return err
	}

	if err := s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("target_id = ?", id).Delete(&iscsiModels.ISCSITargetPortal{}).Error; err != nil {
			return fmt.Errorf("failed_to_delete_target_portals: %w", err)
		}
		if err := tx.Where("target_id = ?", id).Delete(&iscsiModels.ISCSITargetLUN{}).Error; err != nil {
			return fmt.Errorf("failed_to_delete_target_luns: %w", err)
		}
		if err := tx.Delete(&target).Error; err != nil {
			return fmt.Errorf("failed_to_delete_target: %w", err)
		}
		return nil
	}); err != nil {
		return err
	}

	return s.writeTargetConfig(true)
}

func (s *Service) AddPortal(targetID uint, address string, port int) error {
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()

	endpoint, err := s.endpoint(address, port)
	if err != nil {
		return err
	}
	address, port = formatAddress(endpoint.address), endpoint.port

	if err := s.DB.Where("id = ?", targetID).First(&iscsiModels.ISCSITarget{}).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return resourceNotFound("target_not_found", err)
		}
		return fmt.Errorf("failed_to_get_target: %w", err)
	}

	var targets []iscsiModels.ISCSITarget
	if err := s.DB.Preload("Portals").Find(&targets).Error; err != nil {
		return fmt.Errorf("failed_to_check_target_portals: %w", err)
	}
	for i := range targets {
		if targets[i].ID == targetID {
			targets[i].Portals = append(targets[i].Portals, iscsiModels.ISCSITargetPortal{Address: address, Port: port})
		}
	}
	endpoints, _, err := s.collectPortalEndpoints(targets)
	if err != nil {
		return err
	}
	portal := iscsiModels.ISCSITargetPortal{
		TargetID: targetID,
		Address:  address,
		Port:     port,
	}
	if err := s.preflightStoredExtra(nil, &portal); err != nil {
		return err
	}
	if err := s.preflightListenerTransition(endpoints); err != nil {
		return resourceConflict(err.Error(), nil)
	}

	if err := s.DB.Create(&portal).Error; err != nil {
		return fmt.Errorf("failed_to_add_portal: %w", err)
	}

	return s.writeTargetConfig(true)
}

func (s *Service) RemovePortal(targetID, id uint) error {
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()

	var portal iscsiModels.ISCSITargetPortal
	if err := s.DB.Where("id = ? AND target_id = ?", id, targetID).First(&portal).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return resourceNotFound("portal_not_found", err)
		}
		return fmt.Errorf("failed_to_get_portal: %w", err)
	}

	if err := s.DB.Delete(&portal).Error; err != nil {
		return fmt.Errorf("failed_to_remove_portal: %w", err)
	}

	return s.writeTargetConfig(true)
}

func (s *Service) AddLUN(targetID uint, lunNumber int, zvol string) error {
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()

	zvol = strings.TrimSpace(zvol)
	if err := validateZVol(zvol); err != nil {
		return err
	}

	if lunNumber < 0 {
		return invalidRequest("lun_number_must_be_non_negative")
	}
	if lunNumber > maxTargetLUNNumber {
		return invalidRequest("lun_number_must_be_between_0_and_1023")
	}

	if err := s.DB.Where("id = ?", targetID).First(&iscsiModels.ISCSITarget{}).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return resourceNotFound("target_not_found", err)
		}
		return fmt.Errorf("failed_to_get_target: %w", err)
	}

	var duplicateCount int64
	if err := s.DB.Model(&iscsiModels.ISCSITargetLUN{}).
		Where("target_id = ? AND lun_number = ?", targetID, lunNumber).
		Count(&duplicateCount).Error; err != nil {
		return fmt.Errorf("failed_to_check_lun_number: %w", err)
	}
	if duplicateCount > 0 {
		return resourceConflict("lun_number_already_in_use", nil)
	}

	if err := s.DB.Model(&iscsiModels.ISCSITargetLUN{}).
		Where("z_vol = ?", zvol).
		Count(&duplicateCount).Error; err != nil {
		return fmt.Errorf("failed_to_check_lun_zvol: %w", err)
	}
	if duplicateCount > 0 {
		return resourceConflict("zvol_already_in_use", nil)
	}
	if _, err := s.statBacking("/dev/zvol/" + zvol); err != nil {
		return invalidRequest("zvol_backing_not_available")
	}

	lun := iscsiModels.ISCSITargetLUN{
		TargetID:  targetID,
		LUNNumber: lunNumber,
		ZVol:      zvol,
	}

	if err := s.DB.Create(&lun).Error; err != nil {
		return fmt.Errorf("failed_to_add_lun: %w", err)
	}

	return s.writeTargetConfig(true)
}

func (s *Service) RemoveLUN(targetID, id uint) error {
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()

	var lun iscsiModels.ISCSITargetLUN
	if err := s.DB.Where("id = ? AND target_id = ?", id, targetID).First(&lun).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return resourceNotFound("lun_not_found", err)
		}
		return fmt.Errorf("failed_to_get_lun: %w", err)
	}

	if err := s.DB.Delete(&lun).Error; err != nil {
		return fmt.Errorf("failed_to_remove_lun: %w", err)
	}

	return s.writeTargetConfig(true)
}

func (s *Service) preflightListenerTransition(endpoints []portalEndpoint) error {
	enabled, err := s.desiredTargetEnabled()
	if err != nil {
		return err
	}
	if !enabled {
		return nil
	}
	ctx, cancel := s.targetContext()
	defer cancel()
	pid, err := s.targetPID(ctx)
	if errors.Is(err, errTargetStopped) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.checkListenerTransition(ctx, pid, endpoints)
}
