// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	utils "github.com/alchemillahq/sylve/pkg/utils"
	"gorm.io/gorm"
)

func isValidPortToken(value string) bool {
	v := strings.TrimSpace(value)
	if v == "" {
		return false
	}

	// Reject grouped inputs like "80,443" or "80 443". One token per entry only.
	if strings.ContainsAny(v, ", \t\r\n") {
		return false
	}

	if strings.Contains(v, ":") {
		parts := strings.Split(v, ":")
		if len(parts) != 2 {
			return false
		}

		start, err := strconv.Atoi(strings.TrimSpace(parts[0]))
		if err != nil || !utils.IsValidPort(start) {
			return false
		}

		end, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil || !utils.IsValidPort(end) {
			return false
		}

		return start <= end
	}

	port, err := strconv.Atoi(v)
	if err != nil {
		return false
	}

	return utils.IsValidPort(port)
}

func objectRefreshSettings(oType string) (autoUpdate bool, refreshInterval uint) {
	switch oType {
	case "FQDN", "List":
		return true, uint(defaultObjectRefreshInterval / time.Second)
	default:
		return false, 0
	}
}

func (s *Service) GetObjects() ([]networkModels.Object, error) {
	var objects []networkModels.Object

	err := s.DB.
		Preload("Entries").
		Find(&objects).Error

	if err != nil {
		return objects, fmt.Errorf("failed to retrieve network objects: %w", err)
	}

	if err := s.populateObjectUsage(objects); err != nil {
		return nil, err
	}
	if err := s.populateResolvedCounts(objects); err != nil {
		return nil, err
	}

	return objects, nil
}

func (s *Service) populateResolvedCounts(objects []networkModels.Object) error {
	byID := make(map[uint]*networkModels.Object)
	for i := range objects {
		if isDynamicObjectType(objects[i].Type) {
			count := uint(0)
			objects[i].ResolvedCount = &count
			byID[objects[i].ID] = &objects[i]
		}
	}
	if len(byID) == 0 {
		return nil
	}

	if s.DB.Migrator().HasTable(&networkModels.ObjectResolution{}) {
		var counts []struct {
			ObjectID uint
			Count    uint
		}
		if err := s.DB.Model(&networkModels.ObjectResolution{}).
			Select("object_id, COUNT(*) AS count").
			Group("object_id").
			Scan(&counts).Error; err != nil {
			return fmt.Errorf("failed to count network object resolutions: %w", err)
		}
		for _, row := range counts {
			if object := byID[row.ObjectID]; object != nil && object.Type == "FQDN" {
				*object.ResolvedCount = row.Count
			}
		}
	}

	if s.DB.Migrator().HasTable(&networkModels.ObjectListSnapshot{}) {
		var snapshots []networkModels.ObjectListSnapshot
		if err := s.DB.Select("object_id", "value_count").Find(&snapshots).Error; err != nil {
			return fmt.Errorf("failed to count network object list values: %w", err)
		}
		for _, snapshot := range snapshots {
			if object := byID[snapshot.ObjectID]; object != nil && object.Type == "List" {
				*object.ResolvedCount = snapshot.ValueCount
			}
		}
	}

	return nil
}

const maxResolvedObjectValues = 1000

func (s *Service) ResolvedObjectValues(id uint) ([]string, int, error) {
	var object networkModels.Object
	if err := s.DB.Preload("Entries").Preload("Resolutions").First(&object, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, 0, networkObjectNotFound(err)
		}
		return nil, 0, err
	}

	values := []string{}
	switch object.Type {
	case "List":
		listed, err := s.loadListSnapshotValues(id)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to load list snapshot for object %d: %w", id, err)
		}
		values = append(values, listed...)
	case "FQDN":
		for _, resolution := range object.Resolutions {
			value := strings.TrimSpace(resolution.ResolvedValue)
			if value == "" {
				value = strings.TrimSpace(resolution.ResolvedIP)
			}
			if value != "" {
				values = append(values, value)
			}
		}
	default:
		for _, entry := range object.Entries {
			values = append(values, entry.Value)
		}
	}

	total := len(values)
	if total > maxResolvedObjectValues {
		values = values[:maxResolvedObjectValues]
	}
	return values, total, nil
}

func validateType(oType string) error {
	validTypes := map[string]bool{
		"Host":    true,
		"Network": true,
		"Port":    true,
		"Country": true,
		"List":    true,
		"Mac":     true,
		"FQDN":    true,
		"DUID":    true,
	}

	if !validTypes[oType] {
		return invalidNetworkObject("invalid_network_object_type", nil)
	}

	return nil
}

func validateValues(oType string, values []string) error {
	if len(values) == 0 {
		return invalidNetworkObject("network_object_values_required", nil)
	}

	if oType == "Host" {
		isIPv4 := false
		isIPv6 := false

		for _, value := range values {
			if utils.IsValidIPv4(value) {
				isIPv4 = true
			} else if utils.IsValidIPv6(value) {
				isIPv6 = true
			} else {
				return invalidNetworkObject("invalid_network_object_host_value", nil)
			}

			if isIPv4 && isIPv6 {
				return invalidNetworkObject("mixed_network_object_host_families", nil)
			}
		}
	}

	if oType == "Network" {
		isIPv4 := false
		isIPv6 := false

		for _, value := range values {
			if utils.IsValidIPv4CIDR(value) {
				isIPv4 = true
			} else if utils.IsValidIPv6CIDR(value) {
				isIPv6 = true
			} else {
				return invalidNetworkObject("invalid_network_object_network_value", nil)
			}

			if isIPv4 && isIPv6 {
				return invalidNetworkObject("mixed_network_object_network_families", nil)
			}
		}
	}

	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			return invalidNetworkObject("network_object_value_required", nil)
		}

		if oType == "Port" {
			if !isValidPortToken(value) {
				return invalidNetworkObject("invalid_network_object_port_value", nil)
			}
		}

		if oType == "Country" {
			if !utils.IsValidCountryCode(value) {
				return invalidNetworkObject("invalid_network_object_country_value", nil)
			}
		}

		if oType == "Mac" {
			if !utils.IsValidMAC(value) {
				return invalidNetworkObject("invalid_network_object_mac_value", nil)
			}
		}

		if oType == "FQDN" {
			if !utils.IsValidFQDN(value) {
				return invalidNetworkObject("invalid_network_object_fqdn_value", nil)
			}
		}

		if oType == "List" {
			if err := validateNetworkObjectListURL(value); err != nil {
				return err
			}
		}

		if oType == "DUID" {
			if !utils.IsValidDUID(value) {
				return invalidNetworkObject("invalid_network_object_duid_value", nil)
			}
		}
	}

	return nil
}

func normalizeNetworkObjectInput(name string, oType string, values []string) (string, string, []string, error) {
	name = strings.TrimSpace(name)
	oType = strings.TrimSpace(oType)

	if name == "" {
		return "", "", nil, invalidNetworkObject("network_object_name_required", nil)
	}
	if len(name) > MaxNetworkObjectNameBytes {
		return "", "", nil, invalidNetworkObject("network_object_name_too_long", nil)
	}
	if len(values) == 0 {
		return "", "", nil, invalidNetworkObject("network_object_values_required", nil)
	}
	if len(values) > MaxNetworkObjectValues {
		return "", "", nil, invalidNetworkObject("too_many_network_object_values", nil)
	}
	if oType == "List" && len(values) > MaxNetworkObjectListSources {
		return "", "", nil, invalidNetworkObject("too_many_network_object_list_sources", nil)
	}

	normalized := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			return "", "", nil, invalidNetworkObject("network_object_value_required", nil)
		}
		if len(value) > MaxNetworkObjectValueBytes {
			return "", "", nil, invalidNetworkObject("network_object_value_too_long", nil)
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		normalized = append(normalized, value)
	}

	if err := validateType(oType); err != nil {
		return "", "", nil, err
	}
	if err := validateValues(oType, normalized); err != nil {
		return "", "", nil, err
	}

	return name, oType, normalized, nil
}

func normalizeNetworkObjectIDs(ids []uint) ([]uint, error) {
	if len(ids) == 0 {
		return nil, invalidNetworkObject("network_object_ids_required", nil)
	}
	if len(ids) > MaxBulkNetworkObjectDeleteIDs {
		return nil, invalidNetworkObject("too_many_network_object_ids", nil)
	}

	normalized := make([]uint, 0, len(ids))
	seen := make(map[uint]struct{}, len(ids))
	for _, id := range ids {
		if id == 0 {
			return nil, invalidNetworkObject("invalid_network_object_id", nil)
		}
		if _, ok := seen[id]; ok {
			return nil, invalidNetworkObject("duplicate_network_object_id", nil)
		}
		seen[id] = struct{}{}
		normalized = append(normalized, id)
	}

	return normalized, nil
}

func networkObjectMatchesInput(object networkModels.Object, name string, oType string, values []string) bool {
	if object.Name != name || object.Type != oType {
		return false
	}

	stored := make([]string, 0, len(object.Entries))
	for _, entry := range object.Entries {
		stored = append(stored, entry.Value)
	}
	return slices.Equal(uniqueStrings(stored), uniqueStrings(values))
}

func (s *Service) IsObjectUsed(id uint) (bool, string, error) {
	var object networkModels.Object
	if err := s.DB.First(&object, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, "", networkObjectNotFound(err)
		}
		return false, "", err
	}

	objects := []networkModels.Object{object}
	if err := s.populateObjectUsage(objects); err != nil {
		return false, "", err
	}

	return objects[0].IsUsed, objects[0].IsUsedBy, nil
}

func (s *Service) isObjectReferencedByDHCP(id uint) (bool, error) {
	const table = "dhcp_static_leases"
	if !s.DB.Migrator().HasTable(table) {
		return false, nil
	}

	columns := []string{"ip_object_id", "mac_object_id", "d_uid_object_id"}
	conditions := make([]string, 0, len(columns))
	args := make([]interface{}, 0, len(columns))
	for _, column := range columns {
		if s.DB.Migrator().HasColumn(table, column) {
			conditions = append(conditions, column+" = ?")
			args = append(args, id)
		}
	}
	if len(conditions) == 0 {
		return false, nil
	}

	var count int64
	if err := s.DB.Table(table).
		Where(strings.Join(conditions, " OR "), args...).
		Count(&count).Error; err != nil {
		return false, err
	}

	return count > 0, nil
}

func (s *Service) isObjectReferencedByStandardSwitchMAC(id uint) (bool, error) {
	const table = "standard_switches"
	const column = "bridge_mac_object_id"
	if !s.DB.Migrator().HasTable(table) || !s.DB.Migrator().HasColumn(table, column) {
		return false, nil
	}

	var count int64
	if err := s.DB.Table(table).Where(column+" = ?", id).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (s *Service) CreateObject(name string, oType string, values []string) (uint, error) {
	var err error
	name, oType, values, err = normalizeNetworkObjectInput(name, oType, values)
	if err != nil {
		return 0, err
	}

	var count int64
	if err := s.DB.
		Model(&networkModels.Object{}).
		Where("name = ?", name).
		Count(&count).Error; err != nil {
		return 0, err
	}

	if count > 0 {
		return 0, networkObjectConflict("network_object_name_conflict", nil)
	}

	entries := make([]networkModels.ObjectEntry, len(values))
	for i, value := range values {
		entries[i] = networkModels.ObjectEntry{
			Value: value,
		}
	}

	autoUpdate, refreshInterval := objectRefreshSettings(oType)

	object := networkModels.Object{
		Name:                   name,
		Type:                   oType,
		AutoUpdate:             autoUpdate,
		RefreshIntervalSeconds: refreshInterval,
		Entries:                entries,
	}

	if err := s.DB.Create(&object).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return 0, networkObjectConflict("network_object_name_conflict", err)
		}
		return 0, err
	}

	if isDynamicObjectType(oType) {
		if err := s.RefreshObjectByID(object.ID); err != nil {
			_ = s.DB.Where("object_id = ?", object.ID).Delete(&networkModels.ObjectListSnapshot{}).Error
			_ = s.DB.Where("object_id = ?", object.ID).Delete(&networkModels.ObjectResolution{}).Error
			_ = s.DB.Where("object_id = ?", object.ID).Delete(&networkModels.ObjectEntry{}).Error
			_ = s.DB.Delete(&networkModels.Object{}, object.ID).Error
			return 0, err
		}
	}

	return object.ID, nil
}

func (s *Service) DeleteObject(id uint) error {
	return s.deleteObjects([]uint{id})
}

func (s *Service) BulkDeleteObjects(ids []uint) error {
	return s.deleteObjects(ids)
}

func (s *Service) deleteObjects(ids []uint) error {
	ids, err := normalizeNetworkObjectIDs(ids)
	if err != nil {
		return err
	}

	var objects []networkModels.Object
	if err := s.DB.Where("id IN ?", ids).Find(&objects).Error; err != nil {
		return err
	}

	byID := make(map[uint]*networkModels.Object, len(objects))
	for i := range objects {
		byID[objects[i].ID] = &objects[i]
	}
	for _, id := range ids {
		if byID[id] == nil {
			return networkObjectNotFound(gorm.ErrRecordNotFound)
		}
	}

	if err := s.populateObjectUsage(objects); err != nil {
		return err
	}

	for _, id := range ids {
		if byID[id].IsUsed {
			return networkObjectConflict("network_object_in_use", nil)
		}
	}

	return s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("object_id IN ?", ids).Delete(&networkModels.ObjectListSnapshot{}).Error; err != nil {
			return fmt.Errorf("failed to delete network object list snapshots: %w", err)
		}
		if err := tx.Where("object_id IN ?", ids).Delete(&networkModels.ObjectResolution{}).Error; err != nil {
			return fmt.Errorf("failed to delete network object resolutions: %w", err)
		}
		if err := tx.Where("object_id IN ?", ids).Delete(&networkModels.ObjectEntry{}).Error; err != nil {
			return fmt.Errorf("failed to delete network object entries: %w", err)
		}
		result := tx.Where("id IN ?", ids).Delete(&networkModels.Object{})
		if result.Error != nil {
			return fmt.Errorf("failed to delete network objects: %w", result.Error)
		}
		if result.RowsAffected != int64(len(ids)) {
			return fmt.Errorf("network object delete count mismatch: got %d want %d", result.RowsAffected, len(ids))
		}
		return nil
	})
}

func (s *Service) IsObjectUsedByJail(id uint) (bool, []uint, error) {
	var jailNetworks []jailModels.Network
	var jailIds []uint

	if err := s.DB.Where(
		"mac_id = ? OR ipv4_id = ? OR ipv4_gw_id = ? OR ipv6_id = ? OR ipv6_gw_id = ?",
		id,
		id,
		id,
		id,
		id,
	).Find(&jailNetworks).Error; err != nil {
		return false, []uint{}, fmt.Errorf("failed to find jail networks using object %d: %w", id, err)
	}

	if len(jailNetworks) > 0 {
		seen := make(map[uint]struct{}, len(jailNetworks))
		for _, jn := range jailNetworks {
			if _, exists := seen[jn.JailID]; exists {
				continue
			}
			seen[jn.JailID] = struct{}{}
			jailIds = append(jailIds, jn.JailID)
		}

		return true, jailIds, nil
	}

	return false, []uint{}, nil
}

func (s *Service) hydrateListSnapshotResolutions(object *networkModels.Object) error {
	if object == nil || object.Type != "List" {
		return nil
	}

	values, err := s.loadListSnapshotValues(object.ID)
	if err != nil {
		return fmt.Errorf("failed to load list snapshot for object %d: %w", object.ID, err)
	}

	if len(values) == 0 {
		return nil
	}

	object.Resolutions = make([]networkModels.ObjectResolution, 0, len(values))
	for _, value := range values {
		object.Resolutions = append(object.Resolutions, networkModels.ObjectResolution{
			ObjectID:      object.ID,
			ResolvedValue: value,
		})
	}

	return nil
}

func restoreObjectState(tx *gorm.DB, previous networkModels.Object) error {
	restored := networkModels.Object{
		ID:                     previous.ID,
		Name:                   previous.Name,
		Type:                   previous.Type,
		Comment:                previous.Comment,
		AutoUpdate:             previous.AutoUpdate,
		RefreshIntervalSeconds: previous.RefreshIntervalSeconds,
		SourceChecksum:         previous.SourceChecksum,
		ResolutionChecksum:     previous.ResolutionChecksum,
		LastRefreshAt:          previous.LastRefreshAt,
		LastRefreshError:       previous.LastRefreshError,
		CreatedAt:              previous.CreatedAt,
		UpdatedAt:              previous.UpdatedAt,
	}

	if err := tx.Save(&restored).Error; err != nil {
		return fmt.Errorf("failed to restore object %d: %w", previous.ID, err)
	}

	if err := tx.Where("object_id = ?", previous.ID).Delete(&networkModels.ObjectEntry{}).Error; err != nil {
		return fmt.Errorf("failed to clear object %d entries during rollback: %w", previous.ID, err)
	}
	if err := tx.Where("object_id = ?", previous.ID).Delete(&networkModels.ObjectListSnapshot{}).Error; err != nil {
		return fmt.Errorf("failed to clear object %d list snapshots during rollback: %w", previous.ID, err)
	}
	if err := tx.Where("object_id = ?", previous.ID).Delete(&networkModels.ObjectResolution{}).Error; err != nil {
		return fmt.Errorf("failed to clear object %d resolutions during rollback: %w", previous.ID, err)
	}

	for _, entry := range previous.Entries {
		row := networkModels.ObjectEntry{
			ObjectID:  previous.ID,
			Value:     entry.Value,
			CreatedAt: entry.CreatedAt,
			UpdatedAt: entry.UpdatedAt,
		}
		if err := tx.Create(&row).Error; err != nil {
			return fmt.Errorf("failed to restore object %d entry: %w", previous.ID, err)
		}
	}

	if previous.Type != "List" {
		for _, resolution := range previous.Resolutions {
			row := networkModels.ObjectResolution{
				ObjectID:      previous.ID,
				ResolvedIP:    resolution.ResolvedIP,
				ResolvedValue: resolution.ResolvedValue,
				CreatedAt:     resolution.CreatedAt,
				UpdatedAt:     resolution.UpdatedAt,
			}
			if err := tx.Create(&row).Error; err != nil {
				return fmt.Errorf("failed to restore object %d resolution: %w", previous.ID, err)
			}
		}
	}

	if previous.Type == "List" {
		values := make([]string, 0, len(previous.Resolutions))
		for _, resolution := range previous.Resolutions {
			v := strings.TrimSpace(resolution.ResolvedValue)
			if v != "" {
				values = append(values, v)
			}
		}
		if err := storeListSnapshot(tx, previous.ID, previous.ResolutionChecksum, values); err != nil {
			return fmt.Errorf("failed to restore object %d list snapshot: %w", previous.ID, err)
		}
	}

	return nil
}

func isDynamicObjectType(oType string) bool {
	return oType == "FQDN" || oType == "List"
}

func replaceObjectWithValues(tx *gorm.DB, id uint, name string, oType string, values []string, autoUpdate bool, refreshInterval uint, preserveResolutions bool) error {
	updates := map[string]interface{}{
		"name":                     name,
		"type":                     oType,
		"auto_update":              autoUpdate,
		"refresh_interval_seconds": refreshInterval,
	}

	if !preserveResolutions {
		updates["last_refresh_at"] = nil
		updates["last_refresh_error"] = ""
		updates["source_checksum"] = ""
		updates["resolution_checksum"] = ""
	}

	if err := tx.Model(&networkModels.Object{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return fmt.Errorf("failed to update object %d: %w", id, err)
	}

	if err := tx.Where("object_id = ?", id).Delete(&networkModels.ObjectEntry{}).Error; err != nil {
		return fmt.Errorf("failed to delete existing entries for object %d: %w", id, err)
	}

	if !preserveResolutions {
		if err := tx.Where("object_id = ?", id).Delete(&networkModels.ObjectResolution{}).Error; err != nil {
			return fmt.Errorf("failed to delete resolutions for object %d: %w", id, err)
		}
		if err := tx.Where("object_id = ?", id).Delete(&networkModels.ObjectListSnapshot{}).Error; err != nil {
			return fmt.Errorf("failed to delete list snapshots for object %d: %w", id, err)
		}
	}

	for _, value := range values {
		if err := tx.Create(&networkModels.ObjectEntry{ObjectID: id, Value: value}).Error; err != nil {
			return fmt.Errorf("failed to create entry for object %d: %w", id, err)
		}
	}

	return nil
}

type objectEditPlan struct {
	vmMAC    *objectEditMAC
	switches []networkModels.StandardSwitch
	jailIDs  []uint
}

type objectEditMAC struct {
	rid      uint
	from, to string
}

func (s *Service) planUsedObjectEdit(id uint, object networkModels.Object, values []string) (objectEditPlan, error) {
	var plan objectEditPlan

	switch object.Type {
	case "Mac":
		var vmNetworks []vmModels.Network
		if err := s.DB.Where("mac_id = ?", id).Find(&vmNetworks).Error; err != nil {
			return plan, fmt.Errorf("failed to find VM networks using object %d: %w", id, err)
		}
		if len(vmNetworks) > 0 {
			if len(values) != 1 {
				return plan, networkObjectConflict("network_object_vm_requires_one_mac", nil)
			}
			var vm vmModels.VM
			if err := s.DB.First(&vm, vmNetworks[0].VMID).Error; err != nil {
				return plan, fmt.Errorf("failed to find VM for network %d: %w", vmNetworks[0].ID, err)
			}
			if s.LibVirt != nil && s.LibVirt.IsVirtualizationEnabled() {
				inactive, err := s.LibVirt.IsDomainInactive(vm.RID)
				if err != nil {
					return plan, fmt.Errorf("failed to check if VM %d is inactive: %w", vm.RID, err)
				}
				if !inactive {
					return plan, networkObjectConflict("network_object_active_vm_conflict", nil)
				}
				if len(object.Entries) > 0 && object.Entries[0].Value != values[0] {
					plan.vmMAC = &objectEditMAC{rid: vm.RID, from: object.Entries[0].Value, to: values[0]}
				}
			}
		}
	case "Host":
		if err := preloadStandardSwitch(s.DB).
			Where("gateway_address_object_id = ? OR gateway6_address_object_id = ?", id, id).
			Find(&plan.switches).Error; err != nil {
			return plan, fmt.Errorf("failed to find standard switches using object %d: %w", id, err)
		}
		if len(plan.switches) > 0 && len(values) != 1 {
			return plan, networkObjectConflict("network_object_switch_requires_one_host", nil)
		}
	case "Network":
		if err := preloadStandardSwitch(s.DB).
			Where("network_object_id = ? OR network6_object_id = ? OR id IN (?)", id, id,
				s.DB.Model(&networkModels.StandardSwitchAddress{}).Select("switch_id").Where("object_id = ?", id)).
			Find(&plan.switches).Error; err != nil {
			return plan, fmt.Errorf("failed to find standard switches using object %d: %w", id, err)
		}
		candidate := networkModels.Object{ID: id, Type: "Network"}
		for _, value := range values {
			candidate.Entries = append(candidate.Entries, networkModels.ObjectEntry{Value: value})
		}
		for _, sw := range plan.switches {
			if sw.NetworkID != nil && *sw.NetworkID == id {
				sw.NetworkObj = &candidate
			}
			if sw.Network6ID != nil && *sw.Network6ID == id {
				sw.Network6Obj = &candidate
			}
			sw.Addresses = slices.Clone(sw.Addresses)
			for i := range sw.Addresses {
				if sw.Addresses[i].ObjectID != nil && *sw.Addresses[i].ObjectID == id {
					sw.Addresses[i].Object = &candidate
				}
			}
			for _, family := range []int{4, 6} {
				if _, err := normalizeStandardSwitchCIDRs(sw.Networks(family), family); err != nil {
					return plan, networkObjectConflict("network_object_switch_invalid_addresses", err)
				}
			}
		}
	default:
		return plan, nil
	}

	usedByJail, jailIDs, err := s.IsObjectUsedByJail(id)
	if err != nil {
		return plan, err
	}
	if usedByJail {
		if len(values) != 1 {
			return plan, networkObjectConflict("network_object_jail_requires_one_value", nil)
		}
		plan.jailIDs = jailIDs
	}

	return plan, nil
}

func (s *Service) EditObject(id uint, name string, oType string, values []string) error {
	if id == 0 {
		return invalidNetworkObject("invalid_network_object_id", nil)
	}

	var err error
	name, oType, values, err = normalizeNetworkObjectInput(name, oType, values)
	if err != nil {
		return err
	}

	var object networkModels.Object
	if err := s.DB.Preload("Entries").
		Preload("Resolutions").
		First(&object, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return networkObjectNotFound(err)
		}
		return err
	}
	if err := s.hydrateListSnapshotResolutions(&object); err != nil {
		return err
	}

	if networkObjectMatchesInput(object, name, oType, values) {
		return nil
	}

	var count int64
	if err := s.DB.
		Model(&networkModels.Object{}).
		Where("name = ? AND id != ?", name, id).
		Count(&count).Error; err != nil {
		return err
	}

	if count > 0 {
		return networkObjectConflict("network_object_name_conflict", nil)
	}

	used, _, err := s.IsObjectUsed(id)
	if err != nil {
		return err
	}

	if used && object.Type != oType {
		return networkObjectConflict("network_object_type_in_use", nil)
	}

	switchMACReferenced, err := s.isObjectReferencedByStandardSwitchMAC(id)
	if err != nil {
		return err
	}
	if switchMACReferenced {
		if oType != "Mac" {
			return networkObjectConflict("network_object_type_in_use", nil)
		}
		if len(values) != 1 || len(object.Entries) != 1 {
			return networkObjectConflict("network_object_switch_requires_one_mac", nil)
		}
		currentMAC, currentErr := normalizeStandardSwitchMAC(object.Entries[0].Value)
		requestedMAC, requestedErr := normalizeStandardSwitchMAC(values[0])
		if currentErr != nil || requestedErr != nil {
			return networkObjectConflict(
				"network_object_switch_requires_one_mac",
				errors.Join(currentErr, requestedErr),
			)
		}
		if currentMAC != requestedMAC {
			return networkObjectConflict("network_object_switch_mac_in_use", nil)
		}
	}

	dhcpReferenced, err := s.isObjectReferencedByDHCP(id)
	if err != nil {
		return err
	}
	if dhcpReferenced && len(values) != 1 {
		switch object.Type {
		case "Host":
			return networkObjectConflict("network_object_dhcp_requires_one_host", nil)
		case "Mac":
			return networkObjectConflict("network_object_dhcp_requires_one_mac", nil)
		case "DUID":
			return networkObjectConflict("network_object_dhcp_requires_one_duid", nil)
		default:
			return networkObjectConflict("network_object_dhcp_requires_one_value", nil)
		}
	}
	if dhcpReferenced && object.Type == "Mac" && normalizeDHCPMAC(values[0]) == "" {
		return networkObjectConflict("network_object_dhcp_requires_six_byte_mac", nil)
	}
	if dhcpReferenced && object.Type == "DUID" && normalizeDHCPDUID(values[0]) == "" {
		return networkObjectConflict("network_object_dhcp_invalid_duid", nil)
	}
	if dhcpReferenced && object.Type == "Host" &&
		(len(object.Entries) != 1 || canonicalIPValue(object.Entries[0].Value) != canonicalIPValue(values[0])) {
		var leaseIDs []uint
		if err := s.DB.Model(&networkModels.DHCPStaticLease{}).
			Where("ip_object_id = ?", id).
			Pluck("id", &leaseIDs).Error; err != nil {
			return err
		}
		taken, err := staticLeaseIPv4Taken(s.DB, canonicalIPValue(values[0]), leaseIDs)
		if err != nil {
			return err
		}
		if taken {
			return networkObjectConflict("network_object_dhcp_duplicate_ip", nil)
		}
	}

	if used && len(values) != 1 && s.DB.Migrator().HasTable(&networkModels.StaticRoute{}) {
		var staticRouteCount int64
		if err := s.DB.Model(&networkModels.StaticRoute{}).
			Where("destination_obj_id = ? OR gateway_obj_id = ?", id, id).
			Count(&staticRouteCount).Error; err != nil {
			return err
		}
		if staticRouteCount > 0 {
			return networkObjectConflict("network_object_route_requires_one_value", nil)
		}
	}

	plan := objectEditPlan{}
	if used {
		if plan, err = s.planUsedObjectEdit(id, object, values); err != nil {
			return err
		}
	}
	if used && !isDynamicObjectType(oType) {
		candidate := object
		candidate.Entries = make([]networkModels.ObjectEntry, 0, len(values))
		for _, value := range values {
			candidate.Entries = append(candidate.Entries, networkModels.ObjectEntry{ObjectID: id, Value: value})
		}
		if err := s.validateFirewallTrafficObjectChange(&candidate); err != nil {
			return networkObjectConflict("network_object_invalid_traffic_rule", err)
		}
		if err := s.validateFirewallNATObjectChange(&candidate); err != nil {
			return networkObjectConflict("network_object_invalid_nat_rule", err)
		}
	}

	autoUpdate, refreshInterval := objectRefreshSettings(oType)
	preserveResolutions := isDynamicObjectType(object.Type) && isDynamicObjectType(oType)
	if err := s.DB.Transaction(func(tx *gorm.DB) error {
		return replaceObjectWithValues(tx, id, name, oType, values, autoUpdate, refreshInterval, preserveResolutions)
	}); err != nil {
		return err
	}

	var undo []func() error
	restore := func() error {
		err := s.DB.Transaction(func(tx *gorm.DB) error { return restoreObjectState(tx, object) })
		for i := len(undo) - 1; i >= 0; i-- {
			err = errors.Join(err, undo[i]())
		}
		return err
	}
	fail := func(cause error) error {
		if err := restore(); err != nil {
			return fmt.Errorf("%w (rollback_failed: %v)", cause, err)
		}
		return cause
	}

	if change := plan.vmMAC; change != nil {
		if err := s.LibVirt.FindAndChangeMAC(change.rid, change.from, change.to); err != nil {
			return fail(fmt.Errorf("failed to change MAC address in VM %d: %w", change.rid, err))
		}
		undo = append(undo, func() error {
			if err := s.LibVirt.FindAndChangeMAC(change.rid, change.to, change.from); err != nil {
				return fmt.Errorf("failed to restore MAC address in VM %d: %w", change.rid, err)
			}
			return nil
		})
	}

	if previous := plan.switches; len(previous) > 0 {
		current := make([]networkModels.StandardSwitch, 0, len(previous))
		for _, before := range previous {
			after, err := loadStandardSwitch(s.DB, before.ID)
			if err != nil {
				return fail(fmt.Errorf("reload standard switch %d after editing object %d: %w", before.ID, id, err))
			}
			current = append(current, after)
		}
		undo = append(undo, func() error {
			if err := s.syncStandardSwitchTransitions(previous, current, true); err != nil {
				return fmt.Errorf("failed to restore standard switch runtime: %w", err)
			}
			return nil
		})
		if err := s.syncStandardSwitchTransitions(previous, current, false); err != nil {
			return fail(fmt.Errorf("failed to sync standard switches after editing object %d: %w", id, err))
		}
	}

	if dhcpReferenced {
		if err := s.WriteDHCPConfig(); err != nil {
			return fail(fmt.Errorf("failed to apply DHCP configuration after object %d edit: %w", id, err))
		}
		undo = append(undo, func() error {
			if err := s.WriteDHCPConfig(); err != nil {
				return fmt.Errorf("failed to restore DHCP configuration: %w", err)
			}
			return nil
		})
	}

	if isDynamicObjectType(oType) {
		if err := s.RefreshObjectByID(id); err != nil {
			return fail(err)
		}
	} else if used {
		if err := s.ApplyFirewallIfEnabled(); err != nil {
			return fail(err)
		}
	}

	if s.DB.Migrator().HasTable(&networkModels.StaticRoute{}) {
		if err := s.ReconcileObjectStaticRoutes(id); err != nil {
			cause := fmt.Errorf("failed to reconcile static routes after object %d edit: %w", id, err)
			if err := restore(); err != nil {
				return fmt.Errorf("%w (rollback_failed: %v)", cause, err)
			}
			if err := s.ApplyFirewallIfEnabled(); err != nil {
				return fmt.Errorf("%w (firewall_restore_failed: %v)", cause, err)
			}
			if err := s.ReconcileObjectStaticRoutes(id); err != nil {
				return fmt.Errorf("%w (route_restore_failed: %v)", cause, err)
			}
			return cause
		}
	}

	if len(plan.jailIDs) > 0 && s.OnJailObjectUpdate != nil {
		s.OnJailObjectUpdate(plan.jailIDs)
	}

	return nil
}

func (s *Service) GetObjectEntryByID(id uint) (string, error) {
	var object networkModels.Object

	if err := s.DB.Preload("Entries").First(&object, id).Error; err != nil {
		return "", fmt.Errorf("failed to find object with ID %d: %w", id, err)
	}

	if len(object.Entries) == 0 {
		return "", fmt.Errorf("no entries found for object with ID %d", id)
	}

	if len(object.Entries) > 1 {
		return "", fmt.Errorf("multiple entries found for object with ID %d, expected only one", id)
	}

	return object.Entries[0].Value, nil
}
