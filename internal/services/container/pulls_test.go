// SPDX-License-Identifier: BSD-2-Clause

package container

import (
	"context"
	"errors"
	"testing"
	"time"

	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
)

func waitForPull(t *testing.T, service *Service, pool, id, status string) containerServiceInterfaces.ImagePull {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		for _, pull := range service.Pulls(pool) {
			if pull.ID == id && pull.Status == status {
				return pull
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("pull %s never became %s: %+v", id, status, service.Pulls(pool))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestBackgroundPullsOutliveTheirRequest(t *testing.T) {
	service := newTestService(t)
	release := map[string]chan error{"ghcr.io/daemonless/redis:latest": make(chan error), "busybox:bad": make(chan error)}
	started := make(chan string, 4)
	service.pullImageFn = func(ctx context.Context, pool, image, os string) error {
		if pool != "tank" || (image == "ghcr.io/daemonless/redis:latest" && os != "freebsd") {
			t.Errorf("pulled %s %s %s", pool, image, os)
		}
		started <- image
		select {
		case err := <-release[image]:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	request, finish := context.WithCancel(context.Background())
	redis, err := service.StartPull(request, "tank", " ghcr.io/daemonless/redis:latest ", "freebsd")
	finish()
	if err != nil || redis.Status != containerServiceInterfaces.ImagePullRunning || redis.Image != "ghcr.io/daemonless/redis:latest" {
		t.Fatalf("StartPull = %+v, %v", redis, err)
	}
	<-started
	again, err := service.StartPull(context.Background(), "tank", "ghcr.io/daemonless/redis:latest", "")
	if err != nil || again.ID != redis.ID {
		t.Fatalf("second StartPull = %+v, %v; want the running pull %s", again, err, redis.ID)
	}
	bad, err := service.StartPull(context.Background(), "tank", "busybox:bad", "")
	if err != nil || bad.ID == redis.ID {
		t.Fatalf("busybox StartPull = %+v, %v", bad, err)
	}
	<-started

	release["ghcr.io/daemonless/redis:latest"] <- nil
	done := waitForPull(t, service, "tank", redis.ID, containerServiceInterfaces.ImagePullSuccess)
	if done.FinishedAt == nil || done.Error != "" {
		t.Fatalf("finished pull = %+v", done)
	}
	release["busybox:bad"] <- errors.New("podman_pull_failed: manifest unknown")
	failed := waitForPull(t, service, "tank", bad.ID, containerServiceInterfaces.ImagePullFailed)
	if failed.Error != "podman_pull_failed: manifest unknown" {
		t.Fatalf("failed pull = %+v", failed)
	}
	if pulls := service.Pulls("tank"); len(pulls) != 2 || pulls[0].ID != redis.ID || pulls[1].ID != bad.ID {
		t.Fatalf("Pulls = %+v, want redis then busybox", pulls)
	}
	if pulls := service.Pulls("other"); len(pulls) != 0 {
		t.Fatalf("Pulls(other) = %+v", pulls)
	}

	next, err := service.StartPull(context.Background(), "tank", "ghcr.io/daemonless/redis:latest", "freebsd")
	if err != nil || next.ID == redis.ID {
		t.Fatalf("StartPull after it finished = %+v, %v; want a new pull", next, err)
	}
	<-started
	if err := service.DismissPull("other", next.ID); err == nil {
		t.Fatal("DismissPull on another pool succeeded")
	}
	if err := service.DismissPull("tank", next.ID); err != nil {
		t.Fatal(err)
	}
	if err := service.DismissPull("tank", bad.ID); err != nil {
		t.Fatal(err)
	}
	if pulls := service.Pulls("tank"); len(pulls) != 1 || pulls[0].ID != redis.ID {
		t.Fatalf("Pulls after dismissing = %+v, want only the finished redis pull", pulls)
	}
}

func TestDismissingARunningPullStopsIt(t *testing.T) {
	service := newTestService(t)
	stopped := make(chan error, 1)
	service.pullImageFn = func(ctx context.Context, _, _, _ string) error {
		<-ctx.Done()
		stopped <- ctx.Err()
		return ctx.Err()
	}
	pull, err := service.StartPull(context.Background(), "tank", "ghcr.io/daemonless/redis:latest", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := service.DismissPull("tank", pull.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-stopped:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("pull stopped with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the pull kept running")
	}
	time.Sleep(20 * time.Millisecond)
	if pulls := service.Pulls("tank"); len(pulls) != 0 {
		t.Fatalf("Pulls = %+v, want the stopped pull gone", pulls)
	}
}

func TestPullsAreRejectedBeforeTheyStart(t *testing.T) {
	service := newTestService(t)
	service.pullImageFn = func(context.Context, string, string, string) error {
		t.Error("a rejected pull ran")
		return nil
	}
	for _, tt := range []struct{ pool, image, os string }{
		{"elsewhere", "busybox:1.36", ""},
		{"tank", "  ", ""},
		{"tank", "busybox:1.36", "windows"},
	} {
		if pull, err := service.StartPull(context.Background(), tt.pool, tt.image, tt.os); err == nil {
			t.Errorf("StartPull(%q, %q, %q) = %+v, want an error", tt.pool, tt.image, tt.os, pull)
		}
	}
	if pulls := service.Pulls("tank"); len(pulls) != 0 {
		t.Fatalf("Pulls = %+v", pulls)
	}
}

func TestFinishedPullsAreForgottenInTime(t *testing.T) {
	service := newTestService(t)
	now := time.Now()
	at := func(ago time.Duration) *time.Time { finished := now.Add(-ago); return &finished }
	add := func(id, status string, finished *time.Time) {
		if service.pulls == nil {
			service.pulls = map[string]*imagePull{}
		}
		service.pulls[id] = &imagePull{ImagePull: containerServiceInterfaces.ImagePull{ID: id, Pool: "tank", Status: status,
			StartedAt: now.Add(-48 * time.Hour), FinishedAt: finished}, cancel: func() {}}
	}
	add("running", containerServiceInterfaces.ImagePullRunning, nil)
	add("fresh-success", containerServiceInterfaces.ImagePullSuccess, at(9*time.Minute))
	add("old-success", containerServiceInterfaces.ImagePullSuccess, at(11*time.Minute))
	add("fresh-failure", containerServiceInterfaces.ImagePullFailed, at(23*time.Hour))
	add("old-failure", containerServiceInterfaces.ImagePullFailed, at(25*time.Hour))
	kept := map[string]bool{}
	for _, pull := range service.Pulls("tank") {
		kept[pull.ID] = true
	}
	want := map[string]bool{"running": true, "fresh-success": true, "fresh-failure": true}
	if len(kept) != len(want) || !kept["running"] || !kept["fresh-success"] || !kept["fresh-failure"] {
		t.Fatalf("kept = %v, want %v", kept, want)
	}
}
