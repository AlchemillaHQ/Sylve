// SPDX-License-Identifier: BSD-2-Clause

package container

import (
	"encoding/json"
	"testing"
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
