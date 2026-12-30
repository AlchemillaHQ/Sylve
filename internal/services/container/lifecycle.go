// SPDX-License-Identifier: BSD-2-Clause

package container

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	clusterServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/cluster"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	"github.com/alchemillahq/sylve/internal/logger"
	storagezfs "github.com/alchemillahq/sylve/pkg/storage/zfs"
	"github.com/dustin/go-humanize"
)

var Actions = []string{"create", "create-stack", "start", "stop", "restart", "kill", "update", "upgrade", "upgrade-stack", "delete",
	"snapshot", "rollback", "delete-snapshot", "migrate"}

func (s *Service) ValidateTask(ctx context.Context, ocid uint, action, payload string) error {
	switch action {
	case "snapshot":
		var req containerServiceInterfaces.SnapshotRequest
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			return fmt.Errorf("invalid_container_snapshot_payload")
		}
		if err := validateSnapshotRequest(&req); err != nil {
			return err
		}
	case "rollback", "delete-snapshot":
		var req containerServiceInterfaces.SnapshotIDRequest
		if err := json.Unmarshal([]byte(payload), &req); err != nil || req.SnapshotID == 0 {
			return fmt.Errorf("invalid_container_snapshot_payload")
		}
		if _, err := s.snapshotOf(ctx, ocid, req.SnapshotID); err != nil {
			return err
		}
	case "create":
		var req containerServiceInterfaces.CreateRequest
		if err := json.Unmarshal([]byte(payload), &req); err != nil || req.OCID != ocid {
			return fmt.Errorf("invalid_container_create_payload")
		}
		return s.ValidateCreate(ctx, req)
	case "create-stack":
		var req containerServiceInterfaces.StackRequest
		if err := json.Unmarshal([]byte(payload), &req); err != nil || len(req.Containers) == 0 || req.Containers[0].OCID != ocid {
			return fmt.Errorf("invalid_container_stack_payload")
		}
		for _, create := range req.Containers {
			if err := s.ValidateCreate(ctx, create); err != nil {
				return fmt.Errorf("%s: %w", create.Name, err)
			}
		}
		return nil
	case "update":
		var spec containerServiceInterfaces.Spec
		if err := json.Unmarshal([]byte(payload), &spec); err != nil {
			return fmt.Errorf("invalid_container_update_payload")
		}
		if _, _, err := s.normalizeSpec(ctx, spec); err != nil {
			return err
		}
	case "delete":
		if err := s.requireNoBackupJobs(ctx, ocid); err != nil {
			return err
		}
	}
	if err := s.requireStackIdle(ctx, ocid); err != nil {
		return err
	}
	record, err := s.record(ctx, ocid)
	if err != nil {
		return err
	}
	if record.CreationPending {
		return fmt.Errorf("container_creation_pending")
	}
	return nil
}

type progressKey struct{}

func progress(ctx context.Context, message string) {
	if report, ok := ctx.Value(progressKey{}).(func(string)); ok {
		report(message)
	}
}

func (s *Service) ExecuteTask(ctx context.Context, ocid uint, action, payload string, report func(string)) error {
	ctx = context.WithValue(ctx, progressKey{}, report)
	lock := s.guestLock(ocid)
	lock.Lock()
	defer lock.Unlock()
	if action != "create" && action != "create-stack" {
		if err := s.requireStackIdle(ctx, ocid); err != nil {
			return err
		}
	}
	switch action {
	case "snapshot":
		var req containerServiceInterfaces.SnapshotRequest
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			return fmt.Errorf("invalid_container_snapshot_payload: %w", err)
		}
		if err := validateSnapshotRequest(&req); err != nil {
			return err
		}
		_, err := s.takeSnapshot(ctx, ocid, req.Name, req.Description, false)
		return err
	case "rollback", "delete-snapshot":
		var req containerServiceInterfaces.SnapshotIDRequest
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			return fmt.Errorf("invalid_container_snapshot_payload: %w", err)
		}
		if action == "rollback" {
			return s.rollbackSnapshot(ctx, ocid, req.SnapshotID)
		}
		snapshot, err := s.snapshotOf(ctx, ocid, req.SnapshotID)
		if err != nil {
			return err
		}
		return s.deleteSnapshot(ctx, snapshot)
	case "create":
		var req containerServiceInterfaces.CreateRequest
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			return fmt.Errorf("invalid_container_create_payload: %w", err)
		}
		return s.Create(ctx, req)
	case "create-stack":
		var req containerServiceInterfaces.StackRequest
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			return fmt.Errorf("invalid_container_stack_payload: %w", err)
		}
		return s.createStack(ctx, req)
	case "update":
		var spec containerServiceInterfaces.Spec
		if err := json.Unmarshal([]byte(payload), &spec); err != nil {
			return fmt.Errorf("invalid_container_update_payload: %w", err)
		}
		return s.Update(ctx, ocid, spec)
	case "upgrade":
		return s.updateImage(ctx, ocid)
	case "upgrade-stack":
		return s.upgradeStack(ctx, ocid)
	case "delete":
		var req containerServiceInterfaces.DeleteRequest
		if payload != "" {
			if err := json.Unmarshal([]byte(payload), &req); err != nil {
				return fmt.Errorf("invalid_container_delete_payload: %w", err)
			}
		}
		return s.Delete(ctx, ocid, req.DeleteVolumes)
	default:
		return s.Action(ctx, ocid, action)
	}
}

func (s *Service) Create(ctx context.Context, req containerServiceInterfaces.CreateRequest) (err error) {
	if err := s.ValidateCreate(ctx, req); err != nil {
		return err
	}
	data := containerModels.VolumesDataset(req.Pool, req.OCID)
	if req.Stack == "" && len(req.Secrets) > 0 {
		creates := []containerServiceInterfaces.CreateRequest{req}
		restoreSecrets(creates, readKeptSecrets(s.dataDirs(ctx, data)))
		req = creates[0]
	}
	spec, network, err := s.normalizeSpec(ctx, req.Spec)
	if err != nil {
		return err
	}
	reservation, err := s.reserveIdentity(ctx, req.OCID)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil && reservation != nil {
			if releaseErr := s.identity.ReleaseGuestIdentities(ctx, *reservation); releaseErr != nil {
				err = errors.Join(err, fmt.Errorf("guest_identity_release_failed: %w", releaseErr))
			}
		}
	}()

	record := containerModels.Container{OCID: req.OCID, Name: req.Name, Title: req.Title, Description: req.Description, Pool: req.Pool,
		Cores: req.Cores, Memory: req.Memory, StartAtBoot: req.StartAtBoot, StartOrder: req.StartOrder,
		WebPort: req.WebPort, WebHTTPS: req.WebHTTPS, CatalogApp: req.CatalogApp, Stack: req.Stack, StackTitle: req.StackTitle,
		Service: req.Service, CreationPending: true}
	applySpec(&record, spec, network)
	if err := s.DB.WithContext(ctx).Omit("Network").Create(&record).Error; err != nil {
		return err
	}
	s.changed(record.OCID)

	var createdVolumes []string
	defer func() {
		if err == nil || !record.CreationPending {
			return
		}
		cleanup := context.WithoutCancel(ctx)
		_ = s.remove(cleanup, record)
		if strings.TrimSpace(record.DevFSRuleset) != "" {
			if cleanupErr := s.syncContainerDevFSRules(record.OCID, ""); cleanupErr != nil {
				err = errors.Join(err, cleanupErr)
			}
		}
		s.destroyDatasets(cleanup, createdVolumes)
		if deleteErr := s.DB.WithContext(cleanup).Delete(&record).Error; deleteErr != nil {
			err = errors.Join(err, deleteErr)
		}
		s.changed(record.OCID)
	}()

	if err = s.ensurePool(ctx, record.Pool); err != nil {
		return err
	}
	if err = s.ensureImage(ctx, &record, spec.PullImage); err != nil {
		return err
	}
	madeRoot, err := s.ensureDataset(ctx, data)
	if madeRoot {
		createdVolumes = append(createdVolumes, data)
	}
	if err != nil {
		return err
	}
	sources, created, err := s.resolveMounts(ctx, &record)
	createdVolumes = append(createdVolumes, created...)
	if err != nil {
		return err
	}
	if strings.TrimSpace(record.DevFSRuleset) != "" {
		if err = s.syncContainerDevFSRules(record.OCID, record.DevFSRuleset); err != nil {
			return err
		}
	}
	if record.RuntimeID, err = s.createRuntime(ctx, record, sources); err != nil {
		return err
	}
	if err = applyLimits(ctx, record); err != nil {
		return err
	}
	record.CreationPending = false
	if err = s.DB.WithContext(ctx).Omit("Network").Save(&record).Error; err != nil {
		record.CreationPending = true
		return err
	}
	if reservation != nil {
		if err := s.identity.FinalizeGuestIdentities(ctx, *reservation); err != nil {
			return fmt.Errorf("guest_identity_finalize_failed: %w", err)
		}
		reservation = nil
	}
	s.changed(record.OCID)
	s.refreshMetadata(ctx, record.OCID)
	if req.Stack == "" {
		if keepErr := writeKeptSecrets(s.dataDirs(ctx, data), req.Secrets); keepErr != nil {
			logger.L.Warn().Err(keepErr).Uint("ocid", record.OCID).Msg("container_secrets_not_kept")
		}
	}

	if req.StartAfterCreate {
		err = s.start(ctx, record)
	}
	return err
}

type imageInspect struct {
	ID     string `json:"Id"`
	OS     string `json:"Os"`
	Digest string `json:"Digest"`
}

func (s *Service) inspectImage(ctx context.Context, pool, image string) (imageInspect, error) {
	var inspected imageInspect
	err := s.api(ctx, pool, "image", http.MethodGet, "/images/"+url.PathEscape(image)+"/json", nil, &inspected)
	return inspected, err
}

func (s *Service) ensureImage(ctx context.Context, record *containerModels.Container, always bool) error {
	image, err := s.inspectImage(ctx, record.Pool, record.Image)
	if always || err != nil || (record.OS != "" && image.OS != record.OS) {
		if err = s.pullImage(ctx, record.Pool, record.Image, record.OS); err != nil {
			return err
		}
		if image, err = s.inspectImage(ctx, record.Pool, record.Image); err != nil {
			return err
		}
	}
	record.OS, record.ImageDigest = image.OS, image.Digest
	return nil
}

func (s *Service) pullImage(ctx context.Context, pool, image, system string) error {
	downloads, err := s.downloads(ctx, pool)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(downloads, 0o700); err != nil {
		return err
	}
	defer reportPull(ctx, image, downloads)()

	candidates := []string{system}
	if system == "" {
		candidates = []string{"freebsd", "linux"}
	}
	for _, candidate := range candidates {
		query := url.Values{"reference": {image}, "os": {candidate}, "arch": {runtime.GOARCH}, "policy": {"always"}}
		if err = s.pull(ctx, pool, query); err == nil {
			return nil
		}
	}
	return err
}

// pull goes through the pool's service: podman processes pulling side by side
// force-unmount and clean up layers the others are still writing.
func (s *Service) pull(ctx context.Context, pool string, query url.Values) error {
	response, err := s.request(ctx, pool, "pull", http.MethodPost, "/images/pull?"+query.Encode(), nil)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	decoder := json.NewDecoder(response.Body)
	for {
		var report struct {
			Error string `json:"error"`
		}
		if err := decoder.Decode(&report); err == io.EOF {
			return nil
		} else if err != nil {
			return fmt.Errorf("podman_pull_failed: %w", err)
		}
		if report.Error != "" {
			return fmt.Errorf("podman_pull_failed: %s", report.Error)
		}
	}
}

// downloads is where the pool's service keeps the layers it's pulling: on the
// pool, as images outgrow /var/tmp.
func (s *Service) downloads(ctx context.Context, pool string) (string, error) {
	dataset, err := s.GZFS.ZFS.Get(ctx, pool+"/"+path.Dir(containerModels.ImagesDataset), false)
	if err != nil {
		return "", err
	}
	root, err := storagezfs.FilesystemMountpoint(dataset)
	return filepath.Join(root, ".pull-downloads"), err
}

func reportPull(ctx context.Context, image, downloads string) func() {
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		var downloaded uint64
		still := 0
		for {
			message := "Pulling " + image
			if size := directorySize(downloads); size > 0 {
				if size == downloaded {
					still++
				} else {
					downloaded, still = size, 0
				}
				message += ": " + humanize.IBytes(size) + " downloaded"
				if still >= 3 {
					message += ", unpacking"
				}
			}
			progress(ctx, message)
			select {
			case <-done:
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		close(done)
		<-stopped
	}
}

func directorySize(dir string) uint64 {
	var size uint64
	_ = filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				size += uint64(info.Size())
			}
		}
		return nil
	})
	return size
}

func imageRepo(image string) string {
	name, _, _ := strings.Cut(image, "@")
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		name = name[:i]
	}
	return name
}

func digestRef(image, digest string) string {
	return imageRepo(image) + "@" + digest
}

func (s *Service) imageRef(ctx context.Context, record containerModels.Container) (string, error) {
	if record.ImageDigest == "" {
		return record.Image, nil
	}
	if image, err := s.inspectImage(ctx, record.Pool, record.Image); err == nil && image.Digest == record.ImageDigest {
		return record.Image, nil
	}
	ref := digestRef(record.Image, record.ImageDigest)
	if _, err := s.inspectImage(ctx, record.Pool, ref); err == nil {
		return ref, nil
	}
	if err := s.pullImage(ctx, record.Pool, ref, record.OS); err != nil {
		return "", fmt.Errorf("container_image_unavailable: %s: %w", ref, err)
	}
	return ref, nil
}

func (s *Service) createRuntime(ctx context.Context, record containerModels.Container, sources []string) (string, error) {
	image, err := s.imageRef(ctx, record)
	if err != nil {
		return "", err
	}
	spec := newCreateSpec(record, sources)
	spec.Image = image
	var created struct {
		ID string `json:"Id"`
	}
	err = s.api(ctx, record.Pool, "create", http.MethodPost, "/containers/create", spec, &created)
	return created.ID, err
}

func (s *Service) destroyDatasets(ctx context.Context, names []string) {
	for i := len(names) - 1; i >= 0; i-- {
		dataset, err := s.GZFS.ZFS.Get(ctx, names[i], false)
		if err == nil && dataset != nil {
			err = dataset.Destroy(ctx, true, false)
		}
		if err != nil && !storagezfs.DatasetDoesNotExist(err) {
			logger.L.Warn().Err(err).Str("dataset", names[i]).Msg("container_dataset_cleanup_failed")
		}
	}
}

func (s *Service) Action(ctx context.Context, ocid uint, action string) error {
	record, err := s.record(ctx, ocid)
	if err != nil {
		return err
	}
	switch action {
	case "start":
		err = s.start(ctx, record)
	case "stop":
		err = s.stop(ctx, record, record.StopTimeout)
	case "kill":
		err = s.stop(ctx, record, 0)
	case "restart":
		if err = s.stop(ctx, record, record.StopTimeout); err == nil {
			err = s.start(ctx, record)
		}
	default:
		return fmt.Errorf("invalid_container_action: %s", action)
	}
	s.changed(ocid)
	return err
}

func (s *Service) start(ctx context.Context, record containerModels.Container) error {
	if err := s.admitStart(); err != nil {
		return err
	}
	return s.api(ctx, record.Pool, "start", http.MethodPost, "/containers/"+record.RuntimeName()+"/start", nil, nil)
}

func (s *Service) remove(ctx context.Context, record containerModels.Container) error {
	err := s.api(ctx, record.Pool, "rm", http.MethodDelete,
		fmt.Sprintf("/containers/%s?force=true&ignore=true&timeout=%d", record.RuntimeName(), record.StopTimeout), nil, nil)
	s.stateMu.Lock()
	delete(s.states, record.RuntimeID)
	s.stateMu.Unlock()
	return err
}

func (s *Service) stop(ctx context.Context, record containerModels.Container, timeout uint) error {
	err := s.api(ctx, record.Pool, "stop", http.MethodPost, fmt.Sprintf("/containers/%s/stop?timeout=%d", record.RuntimeName(), timeout), nil, nil)
	return s.reap(ctx, record, err)
}

func (s *Service) reap(ctx context.Context, record containerModels.Container, err error) error {
	if exec.CommandContext(ctx, "/bin/pkill", "-KILL", "-j", record.RuntimeID).Run() != nil {
		return err
	}
	for range 50 {
		if mainPID(record) == 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	_, err = s.podman(ctx, record.Pool, nil, "container", "cleanup", record.RuntimeName())
	return err
}

func (s *Service) Update(ctx context.Context, ocid uint, spec containerServiceInterfaces.Spec) (err error) {
	previous, err := s.record(ctx, ocid)
	if err != nil {
		return err
	}
	spec, network, err := s.normalizeSpec(ctx, spec)
	if err != nil {
		return err
	}
	if spec.Name != "" && spec.Name != previous.Name {
		if err := s.validateName(ctx, spec.Name, previous.ID); err != nil {
			return err
		}
	}
	updated := previous
	applySpec(&updated, spec, network)
	if spec.PullImage {
		updated.UpdateDigest = ""
	}
	if err := s.ensurePool(ctx, updated.Pool); err != nil {
		return err
	}
	if !spec.PullImage && previous.ImageDigest != "" && updated.Image == previous.Image && (updated.OS == "" || updated.OS == previous.OS) {
		updated.OS, updated.ImageDigest = previous.OS, previous.ImageDigest
	} else if err := s.ensureImage(ctx, &updated, spec.PullImage); err != nil {
		return err
	}
	sources, createdVolumes, err := s.resolveMounts(ctx, &updated)
	if err != nil {
		s.destroyDatasets(context.WithoutCancel(ctx), createdVolumes)
		return err
	}

	state, _ := s.runtimeState(ctx, previous)
	running := state != nil && state.State == "running"
	restorePrevious := func() {
		restore := context.WithoutCancel(ctx)
		if oldSources, _, resolveErr := s.resolveMounts(restore, &previous); resolveErr == nil {
			if id, restoreErr := s.createRuntime(restore, previous, oldSources); restoreErr == nil {
				removeLimits(restore, previous.RuntimeID)
				previous.RuntimeID = id
				_ = s.DB.WithContext(restore).Model(&previous).Update("runtime_id", id).Error
				_ = applyLimits(restore, previous)
				if running {
					_ = s.start(restore, previous)
				}
			}
		}
	}
	if err := s.remove(ctx, previous); err != nil {
		return err
	}
	if updated.DevFSRuleset != previous.DevFSRuleset || strings.TrimSpace(updated.DevFSRuleset) != "" {
		if err := s.syncContainerDevFSRules(updated.OCID, updated.DevFSRuleset); err != nil {
			restorePrevious()
			return err
		}
	}
	if updated.RuntimeID, err = s.createRuntime(ctx, updated, sources); err != nil {
		restore := context.WithoutCancel(ctx)
		s.destroyDatasets(restore, createdVolumes)
		if updated.DevFSRuleset != previous.DevFSRuleset {
			_ = s.syncContainerDevFSRules(previous.OCID, previous.DevFSRuleset)
		}
		restorePrevious()
		return err
	}
	removeLimits(ctx, previous.RuntimeID)
	if err := applyLimits(ctx, updated); err != nil {
		return err
	}
	if err := s.DB.WithContext(ctx).Omit("Network").Save(&updated).Error; err != nil {
		return err
	}
	s.changed(ocid)
	s.refreshMetadata(ctx, ocid)
	if label := backupLabel(previous); label != backupLabel(updated) {
		go s.syncBackupLabels(map[uint]string{ocid: label})
	}
	if running {
		err = s.start(ctx, updated)
	}
	return err
}

func (s *Service) deleteDataset(ctx context.Context, record containerModels.Container, volumes bool) error {
	name := containerModels.VolumesDataset(record.Pool, record.OCID)
	if !volumes {
		datasets, err := s.GZFS.ZFS.List(ctx, true, name)
		if err == nil && len(datasets) == 1 {
			err = datasets[0].Destroy(ctx, false, false)
		}
		if err != nil && !storagezfs.DatasetDoesNotExist(err) {
			logger.L.Warn().Err(err).Uint("oc_id", record.OCID).Msg("container_dataset_not_removed")
		}
		return nil
	}
	dataset, err := s.GZFS.ZFS.Get(ctx, name, false)
	if err != nil && !storagezfs.DatasetDoesNotExist(err) {
		return err
	}
	if dataset != nil {
		if err := dataset.Destroy(ctx, true, false); err != nil {
			return fmt.Errorf("failed_to_delete_container_volumes: %w", err)
		}
	}
	return nil
}

func (s *Service) Delete(ctx context.Context, ocid uint, deleteVolumes bool) error {
	if err := s.requireNoBackupJobs(ctx, ocid); err != nil {
		return err
	}
	return s.delete(ctx, ocid, deleteVolumes, deleteVolumes)
}

// delete removes the container, with its volumes if asked, and with folders its
// stack's folders once no other member uses them.
func (s *Service) delete(ctx context.Context, ocid uint, deleteVolumes, folders bool) error {
	record, err := s.record(ctx, ocid)
	if err != nil {
		return err
	}
	var claim *clusterServiceInterfaces.GuestIdentityReservation
	if s.identity != nil {
		reservation, err := s.identity.GuestIdentityClaim(ctx, clusterModels.GuestIdentityKindContainer, ocid, "")
		if err != nil {
			return err
		}
		claim = &reservation
		defer s.identity.CancelGuestIdentityClaim(reservation)
	}

	if err := s.remove(ctx, record); err != nil {
		return err
	}
	if strings.TrimSpace(record.DevFSRuleset) != "" {
		if err := s.syncContainerDevFSRules(ocid, ""); err != nil {
			return err
		}
	}
	removeLimits(ctx, record.RuntimeID)
	s.forgetSnapshots(ctx, ocid)
	s.metadataMu.Lock()
	err = s.deleteDataset(ctx, record, deleteVolumes)
	if err == nil {
		err = s.DB.WithContext(ctx).Delete(&record).Error
	}
	s.metadataMu.Unlock()
	if err != nil {
		return err
	}
	s.changed(ocid)
	if folders {
		if err := s.destroyStackFolders(ctx, record.Pool, record.Stack); err != nil {
			return fmt.Errorf("failed_to_delete_stack_folders: %w", err)
		}
	}
	if err := s.RemoveEmptyStack(ctx, record.Stack); err != nil {
		logger.L.Warn().Err(err).Str("stack", record.Stack).Msg("container_stack_network_not_removed")
	}
	if claim != nil {
		if err := s.identity.ReleaseGuestIdentities(ctx, *claim); err != nil {
			// The container is gone; the owner reconcile gives its ID back later.
			logger.L.Warn().Err(err).Uint("ocid", ocid).Msg("guest_identity_release_pending")
		}
	}
	return nil
}
