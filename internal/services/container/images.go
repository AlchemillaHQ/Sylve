// SPDX-License-Identifier: BSD-2-Clause

package container

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	"gorm.io/gorm/clause"
)

func (s *Service) requireUsablePool(ctx context.Context, pool string) error {
	var basic models.BasicSettings
	if err := s.DB.WithContext(ctx).First(&basic).Error; err != nil {
		return err
	}
	if !slices.Contains(basic.Pools, pool) {
		return fmt.Errorf("pool_not_usable: %s", pool)
	}
	return nil
}

func (s *Service) ListImages(ctx context.Context, pool string) ([]containerServiceInterfaces.Image, error) {
	if err := s.requireUsablePool(ctx, pool); err != nil {
		return nil, err
	}
	images, err := s.cachedImages(ctx, pool)
	if err != nil {
		return nil, err
	}
	var snapshots []containerModels.Snapshot
	if err := s.DB.WithContext(ctx).Select("id", "oc_id", "stack", "name", "images").Order("created_at, id").Find(&snapshots).Error; err != nil {
		return nil, err
	}
	marked := make([]containerServiceInterfaces.Image, len(images))
	for i, image := range images {
		image.Snapshots = []containerServiceInterfaces.ImageSnapshot{}
		for _, snapshot := range snapshots {
			if slices.ContainsFunc(snapshot.Images, func(used containerModels.SnapshotImage) bool {
				return used.Digest != "" && slices.Contains(image.Digests, used.Digest)
			}) {
				image.Snapshots = append(image.Snapshots, containerServiceInterfaces.ImageSnapshot{
					ID: snapshot.ID, OCID: snapshot.OCID, Stack: snapshot.Stack, Name: snapshot.Name,
				})
			}
		}
		marked[i] = image
	}
	return marked, nil
}

func (s *Service) readImages(ctx context.Context, pool string) ([]containerServiceInterfaces.Image, error) {
	if s.readImagesFn != nil {
		return s.readImagesFn(ctx, pool)
	}
	images := []containerServiceInterfaces.Image{}
	exists, err := s.GZFS.ZFS.Get(ctx, pool+"/"+containerModels.ImagesDataset, false)
	if err != nil || exists == nil {
		return images, nil
	}
	var entries []podmanImage
	if err := s.api(ctx, pool, "images", http.MethodGet, "/images/json", nil, &entries); err != nil {
		return nil, err
	}
	var containers []podmanContainer
	if err := s.api(ctx, pool, "ps", http.MethodGet, "/containers/json?all=true", nil, &containers); err != nil {
		return nil, err
	}
	return imagesOf(entries, containers), nil
}

type podmanImage struct {
	ID          string   `json:"Id"`
	Names       []string `json:"Names"`
	History     []string `json:"History"`
	OS          string   `json:"Os"`
	Size        int64    `json:"Size"`
	Created     int64    `json:"Created"`
	Digest      string   `json:"Digest"`
	RepoDigests []string `json:"RepoDigests"`
}

func (image podmanImage) hasDigest(digests map[string]bool) bool {
	if digests[image.Digest] {
		return true
	}
	return slices.ContainsFunc(image.RepoDigests, func(named string) bool {
		_, digest, _ := strings.Cut(named, "@")
		return digests[digest]
	})
}

type podmanContainer struct {
	ImageID string            `json:"ImageID"`
	Labels  map[string]string `json:"Labels"`
}

func imagesOf(entries []podmanImage, containers []podmanContainer) []containerServiceInterfaces.Image {
	users := map[string][]uint{}
	for _, container := range containers {
		if ocid, err := strconv.ParseUint(container.Labels[ocidLabel], 10, 64); err == nil {
			users[container.ImageID] = append(users[container.ImageID], uint(ocid))
		}
	}
	images := []containerServiceInterfaces.Image{}
	for _, entry := range entries {
		image := containerServiceInterfaces.Image{ID: entry.ID, Names: entry.Names, OS: entry.OS, Size: entry.Size,
			Created: time.Unix(entry.Created, 0), Containers: slices.Sorted(slices.Values(users[entry.ID]))}
		if image.Containers == nil {
			image.Containers = []uint{}
		}
		if entry.Digest != "" {
			image.Digests = append(image.Digests, entry.Digest)
		}
		for _, named := range entry.RepoDigests {
			if _, digest, found := strings.Cut(named, "@"); found && !slices.Contains(image.Digests, digest) {
				image.Digests = append(image.Digests, digest)
			}
		}
		// A newer pull took the tag; podman remembers the name it had.
		if len(entry.Names) == 0 && len(entry.History) > 0 {
			image.Previous = entry.History[0]
		}
		images = append(images, image)
	}
	return images
}

func (s *Service) PullImage(ctx context.Context, pool, image, os string) error {
	if err := s.requireUsablePool(ctx, pool); err != nil {
		return err
	}
	if strings.TrimSpace(image) == "" || (os != "" && os != "freebsd" && os != "linux") {
		return fmt.Errorf("invalid_image")
	}
	if err := s.ensurePool(ctx, pool); err != nil {
		return err
	}
	if err := s.pullImage(ctx, pool, image, os); err != nil {
		return err
	}
	s.imagesUpdated(ctx, pool)
	return nil
}

func (s *Service) RemoveImage(ctx context.Context, pool, id string) error {
	if err := s.requireUsablePool(ctx, pool); err != nil {
		return err
	}
	if err := s.api(ctx, pool, "rmi", http.MethodDelete, "/images/"+url.PathEscape(id), nil, nil); err != nil {
		return err
	}
	s.imagesUpdated(ctx, pool)
	return nil
}

func (s *Service) PruneImages(ctx context.Context, pool string) error {
	if err := s.requireUsablePool(ctx, pool); err != nil {
		return err
	}
	kept, err := s.snapshotDigests(ctx)
	if err != nil {
		return err
	}
	if len(kept) == 0 {
		err = s.api(ctx, pool, "prune", http.MethodPost, "/images/prune?all=true", nil, nil)
	} else {
		err = s.pruneExcept(ctx, pool, kept)
	}
	if err != nil {
		return err
	}
	s.imagesUpdated(ctx, pool)
	return nil
}

func (s *Service) pruneExcept(ctx context.Context, pool string, kept map[string]bool) error {
	var images []podmanImage
	if err := s.api(ctx, pool, "images", http.MethodGet, "/images/json", nil, &images); err != nil {
		return err
	}
	var containers []podmanContainer
	if err := s.api(ctx, pool, "ps", http.MethodGet, "/containers/json?all=true", nil, &containers); err != nil {
		return err
	}
	used := map[string]bool{}
	for _, container := range containers {
		used[container.ImageID] = true
	}
	images = slices.DeleteFunc(images, func(image podmanImage) bool { return used[image.ID] || image.hasDigest(kept) })
	for len(images) > 0 {
		left := slices.DeleteFunc(slices.Clone(images), func(image podmanImage) bool {
			if len(image.Names) > 1 {
				_ = s.api(ctx, pool, "untag", http.MethodPost, "/images/"+url.PathEscape(image.ID)+"/untag", nil, nil)
			}
			return s.api(ctx, pool, "rmi", http.MethodDelete, "/images/"+url.PathEscape(image.ID), nil, nil) == nil
		})
		if len(left) == len(images) {
			break
		}
		images = left
	}
	return nil
}

func (s *Service) ListRegistryCredentials(ctx context.Context) ([]containerModels.RegistryCredential, error) {
	var credentials []containerModels.RegistryCredential
	err := s.DB.WithContext(ctx).Order("registry").Find(&credentials).Error
	return credentials, err
}

func (s *Service) SaveRegistryCredential(ctx context.Context, req containerServiceInterfaces.RegistryCredentialRequest) (containerModels.RegistryCredential, error) {
	credential := containerModels.RegistryCredential{Registry: strings.TrimSpace(req.Registry), Username: req.Username, Password: req.Password}
	if credential.Registry == "" || strings.ContainsAny(credential.Registry, " /") || credential.Username == "" || credential.Password == "" {
		return credential, fmt.Errorf("invalid_registry_credential")
	}
	if req.Check {
		if err := s.checkLogin(ctx, credential); err != nil {
			return credential, err
		}
	}
	err := s.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "registry"}},
		DoUpdates: clause.AssignmentColumns([]string{"username", "password", "updated_at"}),
	}).Create(&credential).Error
	if err != nil {
		return credential, err
	}
	return credential, s.writeAuthFile(ctx)
}

func (s *Service) checkLogin(ctx context.Context, credential containerModels.RegistryCredential) error {
	if s.checkLoginFn != nil {
		return loginError(s.checkLoginFn(ctx, credential))
	}
	var basic models.BasicSettings
	if err := s.DB.WithContext(ctx).First(&basic).Error; err != nil {
		return err
	}
	if len(basic.Pools) == 0 {
		return fmt.Errorf("registry_check_unavailable: no pool is set up for containers")
	}
	ctx, cancel := context.WithTimeout(ctx, loginCheckTimeout)
	defer cancel()
	body := map[string]string{"username": credential.Username, "password": credential.Password, "serveraddress": credential.Registry}
	return loginError(s.api(ctx, basic.Pools[0], "login", http.MethodPost, podmanURL+"/auth", body, nil))
}

const loginCheckTimeout = 30 * time.Second

var loginRefused = regexp.MustCompile(`(?i)unauthorized|forbidden|denied|invalid username|incorrect username`)

func loginError(err error) error {
	if err == nil {
		return nil
	}
	message := strings.TrimSpace(strings.TrimPrefix(err.Error(), "podman_login_failed:"))
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("registry_unreachable: no answer within %s", loginCheckTimeout)
	}
	if !strings.HasPrefix(message, "login attempt to ") {
		return fmt.Errorf("registry_check_unavailable: %s", message)
	}
	if loginRefused.MatchString(message) {
		return fmt.Errorf("registry_login_refused: %s", message)
	}
	return fmt.Errorf("registry_unreachable: %s", message)
}

func (s *Service) DeleteRegistryCredential(ctx context.Context, id uint) error {
	if err := s.DB.WithContext(ctx).Delete(&containerModels.RegistryCredential{}, id).Error; err != nil {
		return err
	}
	return s.writeAuthFile(ctx)
}
