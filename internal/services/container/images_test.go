// SPDX-License-Identifier: BSD-2-Clause

package container

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
)

func TestImagesListTheContainersUsingThem(t *testing.T) {
	images := imagesOf([]podmanImage{
		{ID: "redis-new", Names: []string{"ghcr.io/daemonless/redis:latest"}, OS: "freebsd", Size: 10, Created: 1},
		{ID: "redis-old", History: []string{"ghcr.io/daemonless/redis:latest"}, Size: 9},
		{ID: "busybox", Names: []string{"docker.io/library/busybox:1.36"}},
	}, []podmanContainer{
		{ImageID: "redis-new", Labels: map[string]string{ocidLabel: "132"}},
		{ImageID: "redis-old", Labels: map[string]string{ocidLabel: "140"}},
		{ImageID: "redis-new", Labels: map[string]string{ocidLabel: "130"}},
		{ImageID: "busybox", Labels: map[string]string{"other": "1"}},
		{ImageID: "busybox", Labels: map[string]string{ocidLabel: "not-a-number"}},
	})
	if len(images) != 3 {
		t.Fatalf("images = %d, want 3", len(images))
	}
	if got := images[0].Containers; len(got) != 2 || got[0] != 130 || got[1] != 132 {
		t.Fatalf("redis-new containers = %v, want [130 132]", got)
	}
	if got := images[1].Containers; len(got) != 1 || got[0] != 140 {
		t.Fatalf("redis-old containers = %v, want [140]", got)
	}
	if images[1].Previous != "ghcr.io/daemonless/redis:latest" || images[0].Previous != "" {
		t.Fatalf("previous = %q, %q", images[0].Previous, images[1].Previous)
	}
	if images[0].Created.Unix() != 1 || images[0].Size != 10 || images[0].OS != "freebsd" {
		t.Fatalf("redis-new = %+v", images[0])
	}
	data, err := json.Marshal(images[2])
	if err != nil {
		t.Fatal(err)
	}
	var unused struct {
		Containers []uint `json:"containers"`
	}
	if err := json.Unmarshal(data, &unused); err != nil || unused.Containers == nil || len(unused.Containers) != 0 {
		t.Fatalf("unused image = %s, want containers: []", data)
	}
}

func TestImagesShowTheSnapshotsKeepingThem(t *testing.T) {
	images := imagesOf([]podmanImage{
		{ID: "pinned", Digest: "sha256:aa", RepoDigests: []string{"docker.io/library/app@sha256:aa", "docker.io/library/app@sha256:bb"}},
		{ID: "loose", Digest: "sha256:cc"},
	}, nil)
	if !slices.Equal(images[0].Digests, []string{"sha256:aa", "sha256:bb"}) || !slices.Equal(images[1].Digests, []string{"sha256:cc"}) {
		t.Fatalf("digests = %v, %v", images[0].Digests, images[1].Digests)
	}

	service := newTestService(t)
	service.readImagesFn = func(context.Context, string) ([]containerServiceInterfaces.Image, error) { return images, nil }
	for _, snapshot := range []containerModels.Snapshot{
		{OCID: 7, Stack: "web", Members: []uint{7, 8}, Name: "Before update", SnapshotName: "scs_a", Images: []containerModels.SnapshotImage{{OCID: 8, Digest: "sha256:bb"}}},
		{OCID: 9, Name: "Manual", SnapshotName: "scs_b", Images: []containerModels.SnapshotImage{{OCID: 9, Digest: "sha256:dd"}}},
	} {
		if err := service.DB.Create(&snapshot).Error; err != nil {
			t.Fatal(err)
		}
	}
	listed, err := service.ListImages(t.Context(), "tank")
	if err != nil {
		t.Fatal(err)
	}
	want := []containerServiceInterfaces.ImageSnapshot{{ID: 1, OCID: 7, Stack: "web", Name: "Before update"}}
	if !reflect.DeepEqual(listed[0].Snapshots, want) || listed[1].Snapshots == nil || len(listed[1].Snapshots) != 0 {
		t.Fatalf("snapshots = %+v, %+v", listed[0].Snapshots, listed[1].Snapshots)
	}
	data, err := json.Marshal(listed[0])
	if err != nil || strings.Contains(string(data), "sha256:") {
		t.Fatalf("listed image = %s, %v", data, err)
	}
}
