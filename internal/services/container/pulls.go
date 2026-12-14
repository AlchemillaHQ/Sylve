// SPDX-License-Identifier: BSD-2-Clause

package container

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/google/uuid"
)

const (
	keepSucceededPulls = 10 * time.Minute
	keepFailedPulls    = 24 * time.Hour
)

type imagePull struct {
	containerServiceInterfaces.ImagePull
	cancel context.CancelFunc
}

func (s *Service) StartPull(ctx context.Context, pool, image, os string) (containerServiceInterfaces.ImagePull, error) {
	image = strings.TrimSpace(image)
	if err := s.requireUsablePool(ctx, pool); err != nil {
		return containerServiceInterfaces.ImagePull{}, err
	}
	if image == "" || (os != "" && os != "freebsd" && os != "linux") {
		return containerServiceInterfaces.ImagePull{}, fmt.Errorf("invalid_image")
	}
	s.pullMu.Lock()
	defer s.pullMu.Unlock()
	s.expirePulls(time.Now())
	for _, pull := range s.pulls {
		if pull.Pool == pool && pull.Image == image && pull.Status == containerServiceInterfaces.ImagePullRunning {
			return pull.ImagePull, nil
		}
	}
	pullCtx, cancel := context.WithCancel(context.Background())
	pull := &imagePull{ImagePull: containerServiceInterfaces.ImagePull{ID: uuid.NewString(), Pool: pool, Image: image, OS: os,
		Status: containerServiceInterfaces.ImagePullRunning, StartedAt: time.Now().UTC()}, cancel: cancel}
	if s.pulls == nil {
		s.pulls = map[string]*imagePull{}
	}
	s.pulls[pull.ID] = pull
	go s.runPull(pullCtx, pull)
	return pull.ImagePull, nil
}

func (s *Service) runPull(ctx context.Context, pull *imagePull) {
	defer pull.cancel()
	run := s.pullImageFn
	if run == nil {
		run = s.PullImage
	}
	err := run(ctx, pull.Pool, pull.Image, pull.OS)
	finished := time.Now().UTC()
	s.pullMu.Lock()
	defer s.pullMu.Unlock()
	if s.pulls[pull.ID] != pull {
		return
	}
	pull.FinishedAt = &finished
	if err != nil {
		pull.Status = containerServiceInterfaces.ImagePullFailed
		pull.Error = err.Error()
		logger.L.Warn().Err(err).Str("pool", pull.Pool).Str("image", pull.Image).Msg("container_image_pull_failed")
		return
	}
	pull.Status = containerServiceInterfaces.ImagePullSuccess
}

func (s *Service) Pulls(pool string) []containerServiceInterfaces.ImagePull {
	s.pullMu.Lock()
	defer s.pullMu.Unlock()
	s.expirePulls(time.Now())
	pulls := []containerServiceInterfaces.ImagePull{}
	for _, pull := range s.pulls {
		if pull.Pool == pool {
			pulls = append(pulls, pull.ImagePull)
		}
	}
	slices.SortFunc(pulls, func(a, b containerServiceInterfaces.ImagePull) int {
		return a.StartedAt.Compare(b.StartedAt)
	})
	return pulls
}

func (s *Service) DismissPull(pool, id string) error {
	s.pullMu.Lock()
	defer s.pullMu.Unlock()
	pull := s.pulls[id]
	if pull == nil || pull.Pool != pool {
		return fmt.Errorf("image_pull_not_found")
	}
	pull.cancel()
	delete(s.pulls, id)
	return nil
}

func (s *Service) expirePulls(now time.Time) {
	for id, pull := range s.pulls {
		if pull.FinishedAt == nil {
			continue
		}
		keep := keepSucceededPulls
		if pull.Status == containerServiceInterfaces.ImagePullFailed {
			keep = keepFailedPulls
		}
		if now.Sub(*pull.FinishedAt) > keep {
			delete(s.pulls, id)
		}
	}
}
