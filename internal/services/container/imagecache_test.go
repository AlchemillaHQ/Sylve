// SPDX-License-Identifier: BSD-2-Clause

package container

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
)

type imageReads struct {
	mu    sync.Mutex
	count int
}

func (r *imageReads) next() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count++
	return r.count
}

func (r *imageReads) total() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.count
}

func listedID(t *testing.T, service *Service, pool string) string {
	t.Helper()
	images, err := service.ListImages(context.Background(), pool)
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 1 {
		t.Fatalf("images = %+v", images)
	}
	return images[0].ID
}

func waitUntil(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func refreshed(service *Service, pool string) func() bool {
	return func() bool {
		service.imageMu.Lock()
		defer service.imageMu.Unlock()
		return !service.refreshing[pool]
	}
}

func TestImageListsAreServedFromMemoryUntilTheyChange(t *testing.T) {
	service := newTestService(t)
	reads := &imageReads{}
	service.readImagesFn = func(_ context.Context, pool string) ([]containerServiceInterfaces.Image, error) {
		if pool != "tank" {
			t.Errorf("read %s", pool)
		}
		return []containerServiceInterfaces.Image{{ID: strconv.Itoa(reads.next())}}, nil
	}

	if id := listedID(t, service, "tank"); id != "1" {
		t.Fatalf("first list = %s", id)
	}
	images, _ := service.ListImages(context.Background(), "tank")
	images[0].ID = "changed by a caller"
	if id := listedID(t, service, "tank"); id != "1" || reads.total() != 1 {
		t.Fatalf("second list = %s after %d reads, want the cached 1", id, reads.total())
	}
	if _, err := service.ListImages(context.Background(), "elsewhere"); err == nil {
		t.Fatal("listed a pool that isn't usable")
	}

	service.imagesChanged("other")
	if reads.total() != 1 {
		t.Fatal("refreshed a pool that was never listed")
	}
	service.imagesChanged("tank")
	waitUntil(t, "the change is read", func() bool { return listedID(t, service, "tank") == "2" })
	waitUntil(t, "the refresh ends", refreshed(service, "tank"))

	service.imagesUpdated(context.Background(), "tank")
	if id := listedID(t, service, "tank"); id != "3" {
		t.Fatalf("list after Sylve changed the images = %s, want 3", id)
	}

	service.ReleasePool("tank")
	if id := listedID(t, service, "tank"); id != "4" {
		t.Fatalf("list after releasing the pool = %s, want a fresh read", id)
	}
	if reads.total() != 4 {
		t.Fatalf("reads = %d, want 4", reads.total())
	}
}

func TestImageChangesDuringARefreshAreReadOnceMore(t *testing.T) {
	service := newTestService(t)
	reads := &imageReads{}
	started := make(chan int, 8)
	gate := make(chan struct{})
	service.readImagesFn = func(context.Context, string) ([]containerServiceInterfaces.Image, error) {
		read := reads.next()
		if read > 1 {
			started <- read
			<-gate
		}
		return []containerServiceInterfaces.Image{{ID: strconv.Itoa(read)}}, nil
	}

	listedID(t, service, "tank")
	service.imagesChanged("tank")
	if read := <-started; read != 2 {
		t.Fatalf("refresh started as read %d", read)
	}
	service.imagesChanged("tank")
	service.imagesChanged("tank")
	if id := listedID(t, service, "tank"); id != "1" {
		t.Fatalf("list during a refresh = %s, want the cached 1 at once", id)
	}
	gate <- struct{}{}
	if read := <-started; read != 3 {
		t.Fatalf("second refresh started as read %d", read)
	}
	gate <- struct{}{}
	waitUntil(t, "the refreshes end", refreshed(service, "tank"))
	if id := listedID(t, service, "tank"); id != "3" || reads.total() != 3 {
		t.Fatalf("list = %s after %d reads, want 3 after 3", id, reads.total())
	}
}

func TestFailedImageReadsAreRetriedOnTheNextList(t *testing.T) {
	service := newTestService(t)
	reads := &imageReads{}
	service.readImagesFn = func(context.Context, string) ([]containerServiceInterfaces.Image, error) {
		read := reads.next()
		if read == 1 || read == 3 {
			return nil, errors.New("podman_images_failed: connection refused")
		}
		return []containerServiceInterfaces.Image{{ID: strconv.Itoa(read)}}, nil
	}

	if _, err := service.ListImages(context.Background(), "tank"); err == nil {
		t.Fatal("first list hid the failure")
	}
	if id := listedID(t, service, "tank"); id != "2" {
		t.Fatalf("list after a failure = %s, want a fresh read", id)
	}
	service.imagesChanged("tank")
	waitUntil(t, "the failed refresh ends", refreshed(service, "tank"))
	if id := listedID(t, service, "tank"); id != "4" {
		t.Fatalf("list after a failed refresh = %s, want a fresh read instead of the old list", id)
	}
}

func TestConcurrentFirstListsReadOnce(t *testing.T) {
	service := newTestService(t)
	reads := &imageReads{}
	gate := make(chan struct{})
	service.readImagesFn = func(context.Context, string) ([]containerServiceInterfaces.Image, error) {
		read := reads.next()
		<-gate
		return []containerServiceInterfaces.Image{{ID: strconv.Itoa(read)}}, nil
	}
	ids := make(chan string, 4)
	for range 4 {
		go func() {
			images, err := service.ListImages(context.Background(), "tank")
			if err != nil || len(images) != 1 {
				t.Errorf("ListImages = %+v, %v", images, err)
				ids <- ""
				return
			}
			ids <- images[0].ID
		}()
	}
	waitUntil(t, "the first read starts", func() bool { return reads.total() == 1 })
	close(gate)
	for range 4 {
		if id := <-ids; id != "1" {
			t.Fatalf("a concurrent list got %q, want 1", id)
		}
	}
	if reads.total() != 1 {
		t.Fatalf("reads = %d, want 1", reads.total())
	}
}
