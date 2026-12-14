// SPDX-License-Identifier: BSD-2-Clause

package container

import (
	"context"
	"slices"
	"sync"
	"time"

	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	"github.com/alchemillahq/sylve/internal/logger"
)

const imageRefreshTimeout = 10 * time.Minute

func (s *Service) cachedImages(ctx context.Context, pool string) ([]containerServiceInterfaces.Image, error) {
	if images, ok := s.cached(pool); ok {
		return images, nil
	}
	lock := s.imageLock(pool)
	lock.Lock()
	defer lock.Unlock()
	if images, ok := s.cached(pool); ok {
		return images, nil
	}
	return s.storeImages(ctx, pool)
}

func (s *Service) cached(pool string) ([]containerServiceInterfaces.Image, bool) {
	s.imageMu.Lock()
	defer s.imageMu.Unlock()
	images, ok := s.images[pool]
	return slices.Clone(images), ok
}

func (s *Service) imageLock(pool string) *sync.Mutex {
	s.imageMu.Lock()
	defer s.imageMu.Unlock()
	if s.imageLocks == nil {
		s.imageLocks = map[string]*sync.Mutex{}
	}
	if s.imageLocks[pool] == nil {
		s.imageLocks[pool] = &sync.Mutex{}
	}
	return s.imageLocks[pool]
}

func (s *Service) storeImages(ctx context.Context, pool string) ([]containerServiceInterfaces.Image, error) {
	images, err := s.readImages(ctx, pool)
	if err != nil {
		return nil, err
	}
	s.imageMu.Lock()
	defer s.imageMu.Unlock()
	if s.images == nil {
		s.images = map[string][]containerServiceInterfaces.Image{}
	}
	s.images[pool] = images
	return slices.Clone(images), nil
}

func (s *Service) refreshImages(ctx context.Context, pool string) {
	lock := s.imageLock(pool)
	lock.Lock()
	defer lock.Unlock()
	if _, err := s.storeImages(ctx, pool); err != nil {
		logger.L.Debug().Err(err).Str("pool", pool).Msg("container_image_list_refresh_failed")
		s.forgetImages(pool)
	}
}

func (s *Service) imagesUpdated(ctx context.Context, pool string) {
	s.refreshImages(context.WithoutCancel(ctx), pool)
}

func (s *Service) imagesChanged(pool string) {
	s.imageMu.Lock()
	defer s.imageMu.Unlock()
	if _, cached := s.images[pool]; !cached {
		return
	}
	if s.refreshing[pool] {
		s.refreshAgain[pool] = true
		return
	}
	if s.refreshing == nil {
		s.refreshing, s.refreshAgain = map[string]bool{}, map[string]bool{}
	}
	s.refreshing[pool] = true
	go s.refreshInBackground(pool)
}

func (s *Service) refreshInBackground(pool string) {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), imageRefreshTimeout)
		s.refreshImages(ctx, pool)
		cancel()
		s.imageMu.Lock()
		if !s.refreshAgain[pool] {
			delete(s.refreshing, pool)
			s.imageMu.Unlock()
			return
		}
		delete(s.refreshAgain, pool)
		s.imageMu.Unlock()
	}
}

func (s *Service) forgetImages(pool string) {
	s.imageMu.Lock()
	defer s.imageMu.Unlock()
	delete(s.images, pool)
}

func (s *Service) warmImages(pools []string) {
	for _, pool := range pools {
		ctx, cancel := context.WithTimeout(context.Background(), imageRefreshTimeout)
		if _, err := s.cachedImages(ctx, pool); err != nil {
			logger.L.Debug().Err(err).Str("pool", pool).Msg("container_image_list_warm_failed")
		}
		cancel()
	}
}
