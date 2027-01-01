// SPDX-License-Identifier: BSD-2-Clause

package zfs

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/alchemillahq/gzfs"
	zfsModels "github.com/alchemillahq/sylve/internal/db/models/zfs"
	zfsServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/zfs"
	"github.com/alchemillahq/sylve/internal/testutil"
)

type twoPoolRunner struct{}

func (twoPoolRunner) Run(_ context.Context, _ io.Reader, stdout io.Writer, _ io.Writer, _ string, _ ...string) error {
	datasets := map[string]any{}
	for _, name := range []string{"tank", "tank/data", "vault", "vault/secrets"} {
		pool, _, _ := strings.Cut(name, "/")
		datasets[name] = map[string]any{"name": name, "pool": pool, "type": string(gzfs.DatasetTypeFilesystem)}
	}
	return json.NewEncoder(stdout).Encode(map[string]any{
		"output_version": map[string]any{"command": "zfs list"},
		"datasets":       datasets,
	})
}

func TestPaginatedDatasetsOnlyListVisiblePools(t *testing.T) {
	service := newCacheReadService(t, twoPoolRunner{})
	response, err := service.GetPaginatedDatasets(t.Context(), &zfsServiceInterfaces.PaginatedDatasetsRequest{
		DatasetType: gzfs.DatasetTypeFilesystem, Page: 1, Size: 25,
		Sort:    []zfsServiceInterfaces.SortParam{{Field: "name", Dir: "asc"}},
		Visible: func(pool string) bool { return pool == "tank" },
	})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, dataset := range response.Data {
		names = append(names, dataset.Name)
	}
	if !slices.Equal(names, []string{"tank", "tank/data"}) || response.LastPage != 1 {
		t.Fatalf("listed %v over %d pages; want tank's datasets only", names, response.LastPage)
	}
}

type onePoolRunner struct{}

func (onePoolRunner) Run(_ context.Context, _ io.Reader, stdout io.Writer, _ io.Writer, _ string, _ ...string) error {
	return json.NewEncoder(stdout).Encode(map[string]any{
		"output_version": map[string]any{"command": "zpool list"},
		"pools":          map[string]any{"tank": map[string]any{"name": "tank", "pool_guid": "101"}},
	})
}

func TestPoolNameFollowsTheGUID(t *testing.T) {
	service := &Service{
		DB:   testutil.NewSQLiteTestDB(t, &zfsModels.PoolScrubRun{}),
		GZFS: gzfs.NewClient(gzfs.Options{Runner: onePoolRunner{}}),
	}
	if err := service.DB.Create(&zfsModels.PoolScrubRun{PoolGUID: "202", PoolName: "retired", RunKey: "manual|202"}).Error; err != nil {
		t.Fatal(err)
	}
	for guid, want := range map[string]string{"101": "tank", "202": "retired"} {
		if name, err := service.PoolName(t.Context(), guid); err != nil || name != want {
			t.Errorf("%s: %q, %v; want %q", guid, name, err, want)
		}
	}
	if _, err := service.PoolName(t.Context(), "303"); !errors.Is(err, ErrPoolNotFound) {
		t.Errorf("unknown GUID: %v", err)
	}
}
