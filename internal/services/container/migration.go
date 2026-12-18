// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package container

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"slices"
	"strings"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	"github.com/alchemillahq/sylve/internal/db/replicationguard"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	"github.com/alchemillahq/sylve/internal/logger"
	storagezfs "github.com/alchemillahq/sylve/pkg/storage/zfs"
	"gorm.io/gorm"
)

func (s *Service) requireIdle(ctx context.Context, ocids ...uint) error {
	if len(ocids) == 0 || !replicationguard.GuestOperationSchemaReady(s.DB) {
		return nil
	}
	var operation clusterModels.ReplicationGuestOperation
	result := s.DB.WithContext(ctx).Where("guest_type = ? AND guest_id IN ?", clusterModels.GuestIdentityKindContainer, ocids).
		Order("guest_id").Limit(1).Find(&operation)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected > 0 {
		return fmt.Errorf("container_%s_in_progress: %d", operation.Operation, operation.GuestID)
	}
	return nil
}

func (s *Service) requireStackIdle(ctx context.Context, ocid uint) error {
	ocids := []uint{ocid}
	var record containerModels.Container
	if err := s.DB.WithContext(ctx).Select("oc_id", "stack").Where("oc_id = ?", ocid).Limit(1).Find(&record).Error; err != nil {
		return err
	}
	if record.Stack != "" {
		if err := s.DB.WithContext(ctx).Model(&containerModels.Container{}).Where("stack = ?", record.Stack).Pluck("oc_id", &ocids).Error; err != nil {
			return err
		}
	}
	return s.requireIdle(ctx, ocids...)
}

func (s *Service) MigrationSource(ctx context.Context, ocid uint) (containerServiceInterfaces.MigrationSource, error) {
	var source containerServiceInterfaces.MigrationSource
	record, err := s.record(ctx, ocid)
	if err != nil {
		return source, err
	}
	members, err := s.members(ctx, record)
	if err != nil {
		return source, err
	}
	sources, err := s.sources(ctx, ocid)
	if err != nil {
		return source, err
	}
	source.Stack = record.Stack
	var pools []string
	names := map[uint]string{}
	for _, member := range members {
		source.Members = append(source.Members, member.OCID)
		source.Roots = append(source.Roots, containerModels.VolumesDataset(member.Pool, member.OCID))
		pools = append(pools, member.Pool)
		names[member.OCID] = member.Name
		if member.CreationPending {
			source.Blockers = append(source.Blockers, "container_creation_pending: "+member.Name)
		}
	}
	slices.Sort(pools)
	pools = slices.Compact(pools)
	if record.Stack != "" {
		for _, pool := range pools {
			name := stackDataset(pool, record.Stack)
			dataset, err := s.GZFS.ZFS.Get(ctx, name, false)
			if err != nil && !storagezfs.DatasetDoesNotExist(err) {
				return source, err
			}
			if dataset != nil {
				source.Roots = append(source.Roots, name)
			}
		}
	}

	for _, skipped := range sources.Skipped {
		if skipped.Reason == SkippedPath {
			source.Blockers = append(source.Blockers, fmt.Sprintf("container_path_mount_not_migrated: %s: %s", names[skipped.OCID], skipped.Source))
		} else {
			source.Blockers = append(source.Blockers, fmt.Sprintf("container_dataset_mount_not_migrated: %s: %s (used by %s)", names[skipped.OCID], skipped.Source, skipped.By))
		}
	}
	for _, dataset := range sources.Datasets {
		if dataset.Recursive {
			continue
		}
		for _, member := range members {
			if slices.ContainsFunc(member.Mounts, func(mount containerModels.Mount) bool {
				return mount.Type == containerModels.MountDataset && mount.Source == dataset.Name
			}) {
				source.Blockers = append(source.Blockers, fmt.Sprintf("container_dataset_mount_not_migrated: %s: %s", member.Name, dataset.Name))
			}
		}
	}
	var others []containerModels.Container
	if err := s.DB.WithContext(ctx).Where("oc_id NOT IN ?", source.Members).Order("oc_id").Find(&others).Error; err != nil {
		return source, err
	}
	for _, other := range others {
		for _, mount := range other.Mounts {
			if mount.Type == containerModels.MountDataset && slices.ContainsFunc(source.Roots, func(root string) bool {
				return mount.Source == root || strings.HasPrefix(mount.Source, root+"/")
			}) {
				source.Blockers = append(source.Blockers, fmt.Sprintf("container_volume_used_outside_stack: %s: %s", other.Name, mount.Source))
			}
		}
	}

	target := &source.Target
	target.Members, target.Stack, target.Pools = source.Members, record.Stack, pools
	networks := map[string]int{}
	for _, member := range members {
		target.Names = append(target.Names, member.Name)
		target.Ports = append(target.Ports, member.Ports...)
		image := containerServiceInterfaces.MigrationImage{Pool: member.Pool, Image: member.Image, Digest: member.ImageDigest, OS: member.OS}
		if !slices.Contains(target.Images, image) {
			target.Images = append(target.Images, image)
		}
		if member.Network == nil {
			continue
		}
		index, seen := networks[member.Network.Name]
		if !seen {
			switchName, err := s.NetworkSwitchName(ctx, member.Network.Name)
			if err != nil {
				return source, err
			}
			index = len(target.Networks)
			networks[member.Network.Name] = index
			target.Networks = append(target.Networks, containerServiceInterfaces.MigrationNetwork{
				Name: member.Network.Name, Switch: switchName, Subnet: member.Network.Subnet, Gateway: member.Network.Gateway,
				RangeStart: member.Network.RangeStart, RangeEnd: member.Network.RangeEnd,
				Stack: record.Stack != "" && member.Network.Name == record.Stack,
			})
		}
		if member.IP != "" {
			target.Networks[index].Addresses = append(target.Networks[index].Addresses, member.IP)
		}
	}
	return source, nil
}

func (s *Service) WriteMigrationMetadata(ctx context.Context, members []uint) error {
	for _, ocid := range members {
		if err := s.writeMetadata(ctx, ocid); err != nil {
			return fmt.Errorf("container_metadata_not_written: %d: %w", ocid, err)
		}
	}
	return nil
}

func (s *Service) migrationRecords(ctx context.Context, members []uint) ([]containerModels.Container, error) {
	var records []containerModels.Container
	err := s.DB.WithContext(ctx).Preload("Network").Where("oc_id IN ?", members).Order("start_order, oc_id").Find(&records).Error
	return records, err
}

func (s *Service) RunningMembers(ctx context.Context, members []uint) ([]uint, error) {
	records, err := s.migrationRecords(ctx, members)
	if err != nil {
		return nil, err
	}
	output, err := exec.CommandContext(ctx, "/usr/sbin/jls", "name").Output()
	if err != nil {
		return nil, fmt.Errorf("failed_to_list_jails: %w", err)
	}
	jails := strings.Fields(string(output))
	running := []uint{}
	for _, record := range records {
		if record.RuntimeID != "" && slices.Contains(jails, record.RuntimeID) && mainPID(record) > 0 {
			running = append(running, record.OCID)
		}
	}
	slices.Sort(running)
	return running, nil
}

func (s *Service) StopForMigration(ctx context.Context, members []uint) error {
	release, err := s.lockOthers(0, members)
	if err != nil {
		return err
	}
	defer release()
	records, err := s.migrationRecords(ctx, members)
	if err != nil {
		return err
	}
	running, err := s.RunningMembers(ctx, members)
	if err != nil {
		return err
	}
	slices.Reverse(records)
	var errs []error
	for _, record := range records {
		if !slices.Contains(running, record.OCID) {
			continue
		}
		progress(ctx, "Stopping "+containerName(record))
		if err := s.stop(ctx, record, record.StopTimeout); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", record.Name, err))
		}
		s.changed(record.OCID)
	}
	return errors.Join(errs...)
}

func (s *Service) RetireMigrated(ctx context.Context, members []uint) error {
	release, err := s.lockOthers(0, members)
	if err != nil {
		return err
	}
	defer release()
	records, err := s.migrationRecords(ctx, members)
	if err != nil {
		return err
	}
	var stacks []string
	for _, record := range records {
		if err := s.remove(ctx, record); err != nil {
			return fmt.Errorf("%s: %w", record.Name, err)
		}
		removeLimits(ctx, record.RuntimeID)
		s.metadataMu.Lock()
		err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := withMember(tx, record.OCID).Delete(&containerModels.Snapshot{}).Error; err != nil {
				return err
			}
			return tx.Delete(&containerModels.Container{}, record.ID).Error
		})
		s.metadataMu.Unlock()
		if err != nil {
			return fmt.Errorf("%s: %w", record.Name, err)
		}
		s.changed(record.OCID)
		if record.Stack != "" && !slices.Contains(stacks, record.Stack) {
			stacks = append(stacks, record.Stack)
		}
	}
	for _, stack := range stacks {
		if err := s.RemoveEmptyStack(ctx, stack); err != nil {
			logger.L.Warn().Err(err).Str("stack", stack).Msg("container_stack_network_not_removed")
		}
	}
	return nil
}

func (s *Service) CheckMigrationTarget(ctx context.Context, target containerServiceInterfaces.MigrationTarget) ([]string, error) {
	if enabled, err := s.enabled(ctx); err != nil {
		return nil, err
	} else if !enabled {
		return []string{"target_containers_disabled"}, nil
	}
	var reasons []string
	var existing []containerModels.Container
	if err := s.DB.WithContext(ctx).Order("oc_id").Find(&existing).Error; err != nil {
		return nil, err
	}
	for _, name := range target.Names {
		if slices.ContainsFunc(existing, func(c containerModels.Container) bool { return c.Name == name }) {
			reasons = append(reasons, "target_container_name_in_use: "+name)
		}
	}
	if target.Stack != "" && slices.ContainsFunc(existing, func(c containerModels.Container) bool { return c.Stack == target.Stack }) {
		reasons = append(reasons, "target_container_stack_exists: "+target.Stack)
	}
	if len(target.Ports) > 0 {
		used, err := s.UsedPorts(ctx, 0)
		if err != nil {
			return nil, err
		}
		for _, port := range target.Ports {
			protocol := cmp.Or(port.Protocol, "tcp")
			if index := slices.IndexFunc(used, func(u containerServiceInterfaces.UsedPort) bool {
				return u.Protocol == protocol && u.Port == port.HostPort
			}); index >= 0 {
				reasons = append(reasons, fmt.Sprintf("target_container_port_in_use: %s/%d (%s)", protocol, port.HostPort, used[index].By))
			}
		}
	}
	for _, network := range target.Networks {
		reasons = append(reasons, s.migrationNetworkReasons(ctx, network, existing)...)
	}
	for _, image := range target.Images {
		if err := s.migrationImageAvailable(ctx, image); err != nil {
			reasons = append(reasons, fmt.Sprintf("target_container_image_unavailable: %s: %v", image.Image, err))
		}
	}
	return reasons, nil
}

func (s *Service) migrationNetworkReasons(ctx context.Context, want containerServiceInterfaces.MigrationNetwork, existing []containerModels.Container) []string {
	var network containerModels.Network
	if err := s.DB.WithContext(ctx).Where("name = ?", want.Name).Limit(1).Find(&network).Error; err != nil {
		return []string{fmt.Sprintf("target_container_network_check_failed: %s: %v", want.Name, err)}
	}
	if network.ID == 0 {
		if want.Switch != "" {
			if err := s.resolveSwitch(ctx, &containerModels.Network{}, want.Switch); err != nil {
				return []string{"target_missing_switch: " + want.Switch}
			}
			return nil
		}
		_, subnet, err := net.ParseCIDR(want.Subnet)
		if err != nil {
			return []string{fmt.Sprintf("target_container_network_invalid: %s", want.Name)}
		}
		if err := s.requireSubnetFree(ctx, subnet); err != nil {
			if _, free := s.freeSubnet(ctx); free == nil && want.SubnetMovable() {
				return []string{fmt.Sprintf("warning_target_container_subnet_changes: %s: %s", want.Name, want.Subnet)}
			}
			return []string{fmt.Sprintf("target_container_subnet_in_use: %s: %s", want.Name, want.Subnet)}
		}
		return nil
	}
	switchName, err := s.NetworkSwitchName(ctx, want.Name)
	if err != nil {
		return []string{fmt.Sprintf("target_container_network_check_failed: %s: %v", want.Name, err)}
	}
	if switchName != want.Switch {
		return []string{"target_container_network_mismatch: " + want.Name}
	}
	_, subnet, err := net.ParseCIDR(network.Subnet)
	if err != nil {
		return []string{fmt.Sprintf("target_container_network_invalid: %s", want.Name)}
	}
	var reasons []string
	for _, address := range want.Addresses {
		if ip := net.ParseIP(address); ip == nil || !subnet.Contains(ip) {
			reasons = append(reasons, fmt.Sprintf("target_container_address_outside_subnet: %s: %s", want.Name, address))
		} else if slices.ContainsFunc(existing, func(c containerModels.Container) bool {
			return c.IP == address && c.NetworkID != nil && *c.NetworkID == network.ID
		}) {
			reasons = append(reasons, fmt.Sprintf("target_container_address_in_use: %s: %s", want.Name, address))
		}
	}
	return reasons
}

func migrationImageRef(image containerServiceInterfaces.MigrationImage) string {
	if image.Digest == "" {
		return image.Image
	}
	return digestRef(image.Image, image.Digest)
}

func (s *Service) poolReady(pool string) bool {
	s.poolMu.Lock()
	defer s.poolMu.Unlock()
	return s.pools[pool] != ""
}

func (s *Service) migrationImageAvailable(ctx context.Context, image containerServiceInterfaces.MigrationImage) error {
	if s.poolReady(image.Pool) {
		if _, err := s.inspectImage(ctx, image.Pool, migrationImageRef(image)); err == nil {
			return nil
		}
	}
	name, digest := image.Image, image.Digest
	if repository, pinned, found := strings.Cut(name, "@"); found {
		name, digest = repository, cmp.Or(digest, pinned)
	}
	found, err := s.registryManifest(ctx, name, digest)
	if err == nil && found == "" {
		err = errors.New("registry_reference_invalid")
	}
	return err
}

func (s *Service) PrepareMigrationTarget(ctx context.Context, target containerServiceInterfaces.MigrationTarget) error {
	for _, pool := range target.Pools {
		if err := s.ensurePool(ctx, pool); err != nil {
			return fmt.Errorf("container_pool_not_ready: %s: %w", pool, err)
		}
		if target.Stack == "" {
			continue
		}
		name := pool + "/sylve/stacks"
		dataset, err := s.GZFS.ZFS.Get(ctx, name, false)
		if err != nil && !storagezfs.DatasetDoesNotExist(err) {
			return err
		}
		if dataset == nil {
			if _, err := s.GZFS.ZFS.CreateFilesystem(ctx, name, nil); err != nil {
				return fmt.Errorf("failed_to_create_stacks_dataset: %s: %w", pool, err)
			}
		}
	}
	for _, image := range target.Images {
		ref := migrationImageRef(image)
		if _, err := s.inspectImage(ctx, image.Pool, ref); err == nil {
			continue
		}
		progress(ctx, "Pulling "+ref)
		if err := s.pullImage(ctx, image.Pool, ref, image.OS); err != nil {
			return fmt.Errorf("container_image_pull_failed: %s: %w", ref, err)
		}
		s.imagesChanged(image.Pool)
	}
	return nil
}

func (s *Service) ImportMigrated(ctx context.Context, req containerServiceInterfaces.MigrationImport) ([]string, error) {
	ocids := make([]uint, len(req.Members))
	for i, member := range req.Members {
		if member.OCID == 0 || member.Source != member.OCID {
			return nil, fmt.Errorf("container_migration_import_invalid")
		}
		ocids[i] = member.OCID
	}
	present, err := s.migrationRecords(ctx, ocids)
	if err != nil {
		return nil, err
	}
	switch len(present) {
	case 0:
	case len(ocids):
		return nil, s.ensureRuntimes(ctx, present)
	default:
		return nil, fmt.Errorf("container_migration_import_partial: %d of %d", len(present), len(ocids))
	}
	created, notes, err := s.createMigrationNetworks(ctx, req.Networks)
	if err != nil {
		return nil, err
	}
	restore, err := s.PrepareRestore(ctx, containerServiceInterfaces.RestoreRequest{Members: req.Members, Migrate: true})
	if err != nil {
		return nil, errors.Join(err, s.dropNetworks(ctx, created))
	}
	applied, err := restore.Apply(ctx)
	if errors.Is(err, containerServiceInterfaces.ErrRestoredNotStarted) {
		err = fmt.Errorf("container_migration_runtime_not_created: %w", err)
	}
	return append(notes, applied...), err
}

func (s *Service) createMigrationNetworks(ctx context.Context, networks []containerServiceInterfaces.MigrationNetwork) ([]uint, []string, error) {
	var created []uint
	var notes []string
	for _, want := range networks {
		var network containerModels.Network
		if err := s.DB.WithContext(ctx).Where("name = ?", want.Name).Limit(1).Find(&network).Error; err != nil {
			return nil, nil, errors.Join(err, s.dropNetworks(ctx, created))
		}
		if network.ID != 0 {
			continue
		}
		request := containerServiceInterfaces.NetworkRequest{Name: want.Name, Switch: want.Switch,
			Subnet: want.Subnet, Gateway: want.Gateway, RangeStart: want.RangeStart, RangeEnd: want.RangeEnd}
		moved := want.SubnetMovable() && !s.subnetFree(ctx, want.Subnet)
		if moved {
			request = containerServiceInterfaces.NetworkRequest{Name: want.Name}
		}
		network, err := s.CreateNetwork(ctx, request)
		if err != nil {
			return nil, nil, errors.Join(fmt.Errorf("container_migration_network_not_created: %s: %w", want.Name, err), s.dropNetworks(ctx, created))
		}
		created = append(created, network.ID)
		if moved {
			notes = append(notes, fmt.Sprintf("warning_container_network_subnet_changed: %s: %s", network.Name, network.Subnet))
		}
	}
	return created, notes, nil
}

func (s *Service) dropNetworks(ctx context.Context, ids []uint) error {
	var errs []error
	for _, id := range ids {
		errs = append(errs, s.DeleteNetwork(context.WithoutCancel(ctx), id))
	}
	return errors.Join(errs...)
}

func (s *Service) subnetFree(ctx context.Context, cidr string) bool {
	_, subnet, err := net.ParseCIDR(cidr)
	return err == nil && s.requireSubnetFree(ctx, subnet) == nil
}

func (s *Service) ensureRuntimes(ctx context.Context, records []containerModels.Container) error {
	var errs []error
	for _, record := range records {
		if record.RuntimeID != "" {
			if _, err := s.inspect(ctx, record); err == nil {
				continue
			}
		}
		if err := s.recreate(ctx, record, false); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", record.Name, err))
		}
		s.changed(record.OCID)
	}
	return errors.Join(errs...)
}

func (s *Service) StartMigrated(ctx context.Context, members []uint) error {
	records, err := s.migrationRecords(ctx, members)
	if err != nil {
		return err
	}
	if len(records) != len(members) {
		return fmt.Errorf("container_migration_members_missing")
	}
	var errs []error
	for _, record := range records {
		progress(ctx, "Starting "+containerName(record))
		if err := s.start(ctx, record); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", record.Name, err))
		}
		s.changed(record.OCID)
	}
	return errors.Join(errs...)
}
