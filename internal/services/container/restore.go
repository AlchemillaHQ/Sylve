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
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/alchemillahq/gzfs"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	clusterServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/cluster"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	"github.com/alchemillahq/sylve/internal/logger"
	storagezfs "github.com/alchemillahq/sylve/pkg/storage/zfs"
	"gorm.io/gorm"
)

type restoreMember struct {
	record    containerModels.Container
	snapshots []containerModels.Snapshot
	existing  *containerModels.Container
	root      string
	pool      string
}

type restore struct {
	s           *Service
	fresh       bool
	migrate     bool
	copy        *containerServiceInterfaces.RestoreCopy
	source      string
	stack       string
	ocids       map[uint]uint
	datasets    map[string]string
	members     []restoreMember
	current     []containerModels.Container
	network     *containerModels.Network
	reservation *clusterServiceInterfaces.GuestIdentityReservation
	running     map[uint]bool
	removed     map[uint]bool
	release     func()
	notes       []string
}

func (s *Service) FreeOCIDs(ctx context.Context, from uint, count int) ([]uint, error) {
	var ids []uint
	for next := max(from, 1); len(ids) < count; next++ {
		if next > clusterModels.GuestIdentityMaxID {
			return nil, fmt.Errorf("no_free_container_ids")
		}
		if s.ocidFree(ctx, next) {
			ids = append(ids, next)
		}
	}
	return ids, nil
}

func (s *Service) PrepareRestore(ctx context.Context, req containerServiceInterfaces.RestoreRequest) (containerServiceInterfaces.Restore, error) {
	r := &restore{s: s, running: map[uint]bool{}, removed: map[uint]bool{}}
	if err := r.prepare(ctx, req); err != nil {
		return nil, errors.Join(err, r.cleanup(context.WithoutCancel(ctx)))
	}
	return r, nil
}

func (r *restore) Members() []uint {
	ocids := make([]uint, len(r.members))
	for i, member := range r.members {
		ocids[i] = member.record.OCID
	}
	return ocids
}

func (r *restore) prepare(ctx context.Context, req containerServiceInterfaces.RestoreRequest) error {
	if len(req.Members) == 0 {
		return fmt.Errorf("container_restore_members_required")
	}
	if req.Migrate && req.Copy != nil {
		return fmt.Errorf("container_restore_request_invalid")
	}
	r.copy, r.fresh, r.migrate = req.Copy, req.New || req.Copy != nil || req.Migrate, req.Migrate
	r.ocids, r.datasets = map[uint]uint{}, map[string]string{}
	for _, member := range req.Members {
		metadata, err := readMetadata(member.Root)
		if err != nil {
			return fmt.Errorf("%d: %w", member.Source, err)
		}
		record := metadata.Container
		if record.OCID != member.Source || r.copy == nil && member.Source != member.OCID {
			return fmt.Errorf("container_restore_identity_mismatch: %d", member.Source)
		}
		r.ocids[record.OCID] = member.OCID
		r.datasets[containerModels.VolumesDataset(record.Pool, record.OCID)] = containerModels.VolumesDataset(member.Pool, member.OCID)
		r.members = append(r.members, restoreMember{record: record, snapshots: metadata.Snapshots, root: member.Root, pool: member.Pool})
	}
	slices.SortFunc(r.members, func(a, b restoreMember) int { return cmp.Compare(a.record.OCID, b.record.OCID) })
	r.source, r.stack = r.members[0].record.Stack, r.members[0].record.Stack
	for _, member := range r.members {
		if member.record.Stack != r.source || r.source == "" && len(r.members) > 1 {
			return fmt.Errorf("container_restore_stack_mismatch")
		}
	}
	if r.copy != nil && r.source != "" {
		if err := r.claimStack(ctx); err != nil {
			return err
		}
	}
	if r.source != "" {
		r.datasets[stackDataset(r.members[0].record.Pool, r.source)] = stackDataset(r.members[0].pool, r.stack)
	}
	names := make([]string, len(r.members))
	for i := range r.members {
		names[i] = r.members[i].record.Name
		if err := r.rewrite(ctx, &r.members[i]); err != nil {
			return err
		}
	}
	if r.copy != nil {
		r.noteReferences(names)
	}
	if err := r.loadCurrent(ctx); err != nil {
		return err
	}
	if r.fresh && len(r.current) > 0 {
		return fmt.Errorf("container_restore_id_in_use: %d is %s", r.current[0].OCID, r.current[0].Name)
	}
	if err := r.ensureStackNetwork(ctx); err != nil {
		return err
	}
	for i := range r.members {
		if err := r.validate(ctx, &r.members[i]); err != nil {
			return fmt.Errorf("%s: %w", r.members[i].record.Name, err)
		}
	}
	if err := r.checkConflicts(ctx); err != nil {
		return err
	}
	for i := range r.members {
		if err := r.ensureImage(ctx, &r.members[i].record); err != nil {
			return fmt.Errorf("%s: %w", r.members[i].record.Name, err)
		}
	}
	return r.reserveIdentities(ctx)
}

func (r *restore) claimStack(ctx context.Context) error {
	r.stack = strings.TrimSpace(r.copy.Stack)
	if !nameRegex.MatchString(r.stack) {
		return fmt.Errorf("invalid_stack: %s", r.stack)
	}
	var count int64
	if err := r.s.DB.WithContext(ctx).Model(&containerModels.Container{}).Where("stack = ?", r.stack).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("container_restore_stack_exists: %s", r.stack)
	}
	return nil
}

func (r *restore) mapDataset(name string) string {
	for from, to := range r.datasets {
		if rest, ok := strings.CutPrefix(name, from); ok && (rest == "" || rest[0] == '/') {
			return to + rest
		}
	}
	return name
}

func (r *restore) rewrite(ctx context.Context, member *restoreMember) error {
	record := &member.record
	name := record.Name
	record.OCID, record.Pool, record.Stack = r.ocids[record.OCID], member.pool, r.stack
	for i, mount := range record.Mounts {
		if mount.Type == containerModels.MountDataset {
			record.Mounts[i].Source = r.mapDataset(mount.Source)
		}
	}
	if r.copy == nil {
		for i := range member.snapshots {
			snapshot := &member.snapshots[i]
			snapshot.OCID, snapshot.Stack = r.ocids[snapshot.OCID], r.stack
			snapshot.Datasets = slices.Clone(snapshot.Datasets)
			for j, dataset := range snapshot.Datasets {
				snapshot.Datasets[j] = r.mapDataset(dataset)
			}
			snapshot.Members = slices.Clone(snapshot.Members)
			for j, ocid := range snapshot.Members {
				snapshot.Members[j] = r.ocids[ocid]
			}
		}
		return nil
	}

	member.snapshots = nil
	record.StartAtBoot, record.StackTitle = false, ""
	if record.Stack != "" && record.Service != "" {
		record.Name = record.Stack + "-" + record.Service
	} else {
		var err error
		if record.Name, err = r.copyName(ctx, name); err != nil {
			return err
		}
		if record.Title != "" {
			record.Title += " (restore)"
		}
	}
	if record.Hostname == name {
		record.Hostname = record.Name
	}
	if record.Network != nil && r.source != "" && record.Network.Name == r.source {
		record.Network.Name = r.stack
	}
	if record.IP != "" {
		r.notes = append(r.notes, fmt.Sprintf("%s: fixed address %s not copied", record.Name, record.IP))
		record.IP = ""
	}
	if len(record.Ports) > 0 {
		ports := make([]string, len(record.Ports))
		for i, port := range record.Ports {
			ports[i] = fmt.Sprintf("%d/%s", port.HostPort, cmp.Or(port.Protocol, "tcp"))
		}
		r.notes = append(r.notes, fmt.Sprintf("%s: published ports not copied: %s", record.Name, strings.Join(ports, ", ")))
		record.Ports = nil
	}
	for _, mount := range record.Mounts {
		switch {
		case mount.Type == containerModels.MountPath:
			r.notes = append(r.notes, fmt.Sprintf("%s: shares the folder %s with the original", record.Name, mount.Source))
		case mount.Type == containerModels.MountDataset && !r.restoredDataset(mount.Source):
			r.notes = append(r.notes, fmt.Sprintf("%s: shares the dataset %s with the original", record.Name, mount.Source))
		}
	}
	return nil
}

func (r *restore) copyName(ctx context.Context, name string) (string, error) {
	for i := 1; i <= 100; i++ {
		candidate := name + "-restore"
		if i > 1 {
			candidate += "-" + strconv.Itoa(i)
		}
		if r.s.validateName(ctx, candidate, 0) == nil &&
			!slices.ContainsFunc(r.members, func(member restoreMember) bool { return member.record.Name == candidate }) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("container_restore_name_unavailable: %s", name)
}

func (r *restore) noteReferences(names []string) {
	for _, member := range r.members {
		for _, env := range member.record.Env {
			for _, name := range names {
				if regexp.MustCompile(`(^|[^A-Za-z0-9_-])` + regexp.QuoteMeta(name) + `($|[^A-Za-z0-9_-])`).MatchString(env.Value) {
					r.notes = append(r.notes, fmt.Sprintf("%s: %s mentions %s, a container of the original", member.record.Name, env.Name, name))
				}
			}
		}
	}
}

func (r *restore) restoring(ocid uint) bool {
	return slices.ContainsFunc(r.members, func(member restoreMember) bool { return member.record.OCID == ocid })
}

func (r *restore) loadCurrent(ctx context.Context) error {
	query := r.s.DB.WithContext(ctx).Preload("Network").Where("oc_id IN ?", r.Members())
	if r.stack != "" {
		query = query.Or("stack = ?", r.stack)
	}
	if err := query.Order("oc_id").Find(&r.current).Error; err != nil {
		return err
	}
	for i := range r.current {
		current := &r.current[i]
		switch {
		case !r.restoring(current.OCID):
			return fmt.Errorf("container_restore_members_changed: %s is in %s but not in the backup", current.Name, r.stack)
		case current.Stack != r.stack:
			return fmt.Errorf("container_restore_id_in_use: %d is %s", current.OCID, current.Name)
		case current.CreationPending:
			return fmt.Errorf("container_creation_pending: %d", current.OCID)
		}
		for j := range r.members {
			if r.members[j].record.OCID == current.OCID {
				r.members[j].existing = current
			}
		}
	}
	return nil
}

func (r *restore) ensureStackNetwork(ctx context.Context) error {
	var saved *containerModels.Network
	for _, member := range r.members {
		if member.record.Network != nil && member.record.Network.Name == r.stack && r.stack != "" {
			saved = member.record.Network
		}
	}
	if saved == nil {
		return nil
	}
	if _, err := r.s.networkByName(ctx, saved.Name); err == nil {
		return nil
	} else if r.migrate {
		return err
	}
	if r.copy != nil {
		network, err := r.s.CreateNetwork(ctx, containerServiceInterfaces.NetworkRequest{Name: saved.Name, Subnet: strings.TrimSpace(r.copy.Subnet)})
		if err != nil {
			return fmt.Errorf("container_restore_network_not_created: %s: %w", saved.Name, err)
		}
		r.network = &network
		r.notes = append(r.notes, fmt.Sprintf("network %s created on %s", network.Name, network.Subnet))
		return nil
	}
	network, err := r.s.CreateNetwork(ctx, containerServiceInterfaces.NetworkRequest{Name: saved.Name, Subnet: saved.Subnet,
		Gateway: saved.Gateway, RangeStart: saved.RangeStart, RangeEnd: saved.RangeEnd})
	if err != nil {
		if network, err = r.s.CreateNetwork(ctx, containerServiceInterfaces.NetworkRequest{Name: saved.Name}); err != nil {
			return fmt.Errorf("container_restore_network_not_created: %s: %w", saved.Name, err)
		}
		for i := range r.members {
			if r.members[i].record.Network != nil && r.members[i].record.Network.Name == saved.Name && r.members[i].record.IP != "" {
				r.members[i].record.IP = ""
				r.notes = append(r.notes, fmt.Sprintf("%s: fixed address cleared", r.members[i].record.Name))
			}
		}
		r.notes = append(r.notes, fmt.Sprintf("network %s recreated on %s, as %s is in use", saved.Name, network.Subnet, saved.Subnet))
	}
	r.network = &network
	return nil
}

func (r *restore) validate(ctx context.Context, member *restoreMember) error {
	s := r.s
	record := &member.record
	var exceptID uint
	if member.existing != nil {
		exceptID = member.existing.ID
	}
	if err := s.validateName(ctx, record.Name, exceptID); err != nil {
		return err
	}
	if err := s.requireUsablePool(ctx, record.Pool); err != nil {
		return err
	}
	if err := validateLimits(record.Cores, record.Memory); err != nil {
		return err
	}
	if record.Network != nil {
		if _, err := s.networkByName(ctx, record.Network.Name); err != nil {
			return fmt.Errorf("container_restore_network_missing: %s", record.Network.Name)
		}
	}
	spec, network, err := s.normalizeSpec(ctx, containerServiceInterfaces.SpecOf(*record))
	if err != nil {
		return err
	}
	applySpec(record, spec, network)
	record.ID, record.RuntimeID, record.CreationPending, record.UpdateDigest = exceptID, "", false, ""

	for _, mount := range record.Mounts {
		if mount.Type != containerModels.MountDataset || r.restoredDataset(mount.Source) {
			continue
		}
		dataset, err := s.GZFS.ZFS.Get(ctx, mount.Source, false)
		if err != nil && !storagezfs.DatasetDoesNotExist(err) {
			return err
		}
		if dataset == nil {
			return fmt.Errorf("container_restore_dataset_missing: %s", mount.Source)
		}
	}
	return nil
}

func (r *restore) restoredDataset(name string) bool {
	for _, root := range r.datasets {
		if name == root || strings.HasPrefix(name, root+"/") {
			return true
		}
	}
	return false
}

func (r *restore) checkConflicts(ctx context.Context) error {
	var others []containerModels.Container
	if err := r.s.DB.WithContext(ctx).Where("oc_id NOT IN ?", r.Members()).Find(&others).Error; err != nil {
		return err
	}
	for _, member := range r.members {
		record := member.record
		for _, other := range others {
			if record.IP != "" && other.IP == record.IP && record.NetworkID != nil && other.NetworkID != nil && *other.NetworkID == *record.NetworkID {
				return fmt.Errorf("%s: container_restore_ip_in_use: %s by %s", record.Name, record.IP, other.Name)
			}
			for _, port := range record.Ports {
				if slices.ContainsFunc(other.Ports, func(used containerModels.Port) bool {
					return used.Protocol == port.Protocol && used.HostPort == port.HostPort
				}) {
					return fmt.Errorf("%s: container_restore_port_in_use: %s/%d by %s", record.Name, port.Protocol, port.HostPort, other.Name)
				}
			}
		}
	}
	return nil
}

func (r *restore) ensureImage(ctx context.Context, record *containerModels.Container) error {
	s := r.s
	if record.ImageDigest == "" {
		if _, err := s.inspectImage(ctx, record.Pool, record.Image); err == nil {
			return nil
		}
		return s.pullImage(ctx, record.Pool, record.Image, record.OS)
	}
	ref := digestRef(record.Image, record.ImageDigest)
	if _, err := s.inspectImage(ctx, record.Pool, ref); err == nil {
		return nil
	}
	pullErr := s.pullImage(ctx, record.Pool, ref, record.OS)
	if pullErr == nil {
		return nil
	}
	digest, err := r.loadArchive(ctx, *record)
	if err != nil {
		return fmt.Errorf("container_image_unavailable: %s: %w", ref, errors.Join(pullErr, err))
	}
	if digest == "" {
		return fmt.Errorf("container_image_unavailable: %s: %w", ref, pullErr)
	}
	note := fmt.Sprintf("%s: image loaded from the backup", record.Name)
	if digest != record.ImageDigest {
		note += fmt.Sprintf(" as %s (it ran %s)", digest, record.ImageDigest)
		record.ImageDigest = digest
	}
	r.notes = append(r.notes, note)
	return nil
}

func (r *restore) loadArchive(ctx context.Context, record containerModels.Container) (string, error) {
	if !archiveDigest.MatchString(record.ImageDigest) {
		return "", nil
	}
	name := filepath.Join(imageArchives, archiveName(record.ImageDigest))
	for _, member := range r.members {
		root, err := os.OpenRoot(member.root)
		if err != nil {
			return "", err
		}
		file, err := root.Open(name)
		root.Close()
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		var loaded struct {
			Names []string `json:"Names"`
		}
		err = r.s.api(ctx, record.Pool, "load", http.MethodPost, "/images/load", file, &loaded)
		file.Close()
		if err != nil {
			return "", err
		}
		if len(loaded.Names) != 1 {
			return "", fmt.Errorf("container_image_archive_invalid: %v", loaded.Names)
		}
		tag := "sylve-" + strings.TrimPrefix(record.ImageDigest, "sha256:")[:12]
		query := url.Values{"repo": {imageRepo(record.Image)}, "tag": {tag}}
		if err := r.s.api(ctx, record.Pool, "tag", http.MethodPost, "/images/"+url.PathEscape(loaded.Names[0])+"/tag?"+query.Encode(), nil, nil); err != nil {
			return "", err
		}
		image, err := r.s.inspectImage(ctx, record.Pool, imageRepo(record.Image)+":"+tag)
		if err != nil {
			return "", err
		}
		return image.Digest, nil
	}
	return "", nil
}

func (r *restore) reserveIdentities(ctx context.Context) error {
	var missing []uint
	for _, member := range r.members {
		if member.existing == nil {
			missing = append(missing, member.record.OCID)
		}
	}
	if len(missing) == 0 || r.s.identity == nil || r.migrate {
		return nil
	}
	reservation, err := r.s.identity.ReserveGuestIdentities(ctx, clusterModels.GuestIdentityKindContainer, missing)
	if err != nil {
		return err
	}
	r.reservation = &reservation
	return nil
}

func (r *restore) Stop(ctx context.Context) error {
	ocids := r.Members()
	for _, current := range r.current {
		ocids = append(ocids, current.OCID)
	}
	slices.Sort(ocids)
	release, err := r.s.lockOthers(0, slices.Compact(ocids))
	if err != nil {
		return err
	}
	r.release = release
	for _, current := range r.current {
		state, _ := r.s.runtimeState(ctx, current)
		r.running[current.OCID] = state != nil && state.State == "running"
		progress(ctx, "Stopping "+containerName(current))
		if err := r.s.remove(ctx, current); err != nil {
			return err
		}
		r.removed[current.OCID] = true
		removeLimits(ctx, current.RuntimeID)
		if err := r.s.DB.WithContext(ctx).Model(&current).Update("runtime_id", "").Error; err != nil {
			return err
		}
		r.s.changed(current.OCID)
	}
	return nil
}

func (r *restore) Apply(ctx context.Context) ([]string, error) {
	s := r.s
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for i := range r.members {
			if err := tx.Omit("Network").Save(&r.members[i].record).Error; err != nil {
				return err
			}
		}
		return r.restoreSnapshots(ctx, tx)
	})
	if err != nil {
		return r.notes, err
	}
	labels := map[uint]string{}
	for _, member := range r.members {
		if member.existing != nil {
			labels[member.record.OCID] = backupLabel(*member.existing)
		}
	}
	if len(labels) > 0 {
		go s.syncBackupLabels(labels)
	}
	if r.reservation != nil {
		if err := s.identity.FinalizeGuestIdentities(ctx, *r.reservation); err != nil {
			logger.L.Warn().Err(err).Uints("oc_ids", r.Members()).Msg("guest_identity_finalize_pending")
			r.notes = append(r.notes, "container IDs not confirmed with the cluster yet: "+err.Error())
		}
		r.reservation = nil
	}
	r.network = nil
	r.removed = map[uint]bool{}

	var startErrs []error
	for _, member := range r.members {
		record := member.record
		if err := s.recreate(ctx, record, r.running[record.OCID]); err != nil {
			startErrs = append(startErrs, fmt.Errorf("%s: %w", record.Name, err))
		} else if !r.running[record.OCID] && !r.migrate {
			r.notes = append(r.notes, fmt.Sprintf("%s: restored stopped", record.Name))
		}
		s.refreshMetadata(ctx, record.OCID)
		s.changed(record.OCID)
	}
	r.unlock()
	if err := errors.Join(startErrs...); err != nil {
		return r.notes, fmt.Errorf("%w: %w", containerServiceInterfaces.ErrRestoredNotStarted, err)
	}
	return r.notes, nil
}

func (r *restore) restoreSnapshots(ctx context.Context, tx *gorm.DB) error {
	for _, ocid := range r.Members() {
		if err := withMember(tx, ocid).Delete(&containerModels.Snapshot{}).Error; err != nil {
			return err
		}
	}
	kept := map[string]containerModels.Snapshot{}
	for _, member := range r.members {
		for _, snapshot := range member.snapshots {
			if _, seen := kept[snapshot.SnapshotName]; seen || !slices.ContainsFunc(snapshot.Members, r.restoring) {
				continue
			}
			if exists, err := r.snapshotExists(ctx, snapshot); err != nil {
				return err
			} else if exists {
				snapshot.ID = 0
				kept[snapshot.SnapshotName] = snapshot
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(kept)) {
		snapshot := kept[name]
		if err := tx.Create(&snapshot).Error; err != nil {
			return err
		}
	}
	return nil
}

func (r *restore) snapshotExists(ctx context.Context, snapshot containerModels.Snapshot) (bool, error) {
	if len(snapshot.Datasets) == 0 {
		return false, nil
	}
	for _, dataset := range snapshot.Datasets {
		found, err := r.s.GZFS.ZFS.Get(ctx, dataset+"@"+snapshot.SnapshotName, false)
		if err != nil && !storagezfs.DatasetDoesNotExist(err) {
			return false, err
		}
		if found == nil || found.Type != gzfs.DatasetTypeSnapshot {
			return false, nil
		}
	}
	return true, nil
}

func (r *restore) Abort(ctx context.Context) error {
	var errs []error
	for _, current := range r.current {
		if !r.removed[current.OCID] {
			continue
		}
		latest, err := r.s.record(ctx, current.OCID)
		if err == nil {
			err = r.s.recreate(ctx, latest, r.running[current.OCID])
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", current.Name, err))
		}
		r.s.changed(current.OCID)
	}
	r.removed = map[uint]bool{}
	return errors.Join(append(errs, r.cleanup(ctx))...)
}

func (r *restore) cleanup(ctx context.Context) error {
	var errs []error
	if r.reservation != nil && r.s.identity != nil {
		errs = append(errs, r.s.identity.ReleaseGuestIdentities(ctx, *r.reservation))
		r.reservation = nil
	}
	if r.network != nil {
		errs = append(errs, r.s.DeleteNetwork(ctx, r.network.ID))
		r.network = nil
	}
	r.unlock()
	return errors.Join(errs...)
}

func (r *restore) unlock() {
	if r.release != nil {
		r.release()
		r.release = nil
	}
}
