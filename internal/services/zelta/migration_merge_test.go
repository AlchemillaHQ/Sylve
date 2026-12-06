// SPDX-License-Identifier: BSD-2-Clause

package zelta

import (
	"maps"
	"path"
	"slices"
	"strings"
	"testing"
)

const mergeTestRoot = "data/sylve/virtual-machines/40"

func mergeTestSource(pool string, index string, children ...migrationMergeChild) migrationMergeSource {
	return migrationMergeSource{
		MigrationStaging: MigrationStaging{
			Source:  pool + "/sylve/virtual-machines/40",
			Root:    mergeTestRoot,
			Staging: mergeTestRoot + ".merge-" + index,
		},
		children: children,
	}
}

func zvol(name string) migrationMergeChild { return migrationMergeChild{name: name, volume: true} }

func TestPlanMigrationMergeRenamesClashingZvols(t *testing.T) {
	taken := map[string]map[string]bool{
		mergeTestRoot:                    {"zvol-14": true, "raw-20": true},
		"fast/sylve/virtual-machines/40": {"zvol-21": true},
	}
	sources := []migrationMergeSource{
		mergeTestSource("tank", "1", zvol("zvol-14"), zvol("zvol-3")),
		mergeTestSource("nvme", "2", zvol("zvol-14"), zvol("zvol-3")),
	}
	before := map[string]map[string]bool{mergeTestRoot: maps.Clone(taken[mergeTestRoot])}

	moves, err := planMigrationMerge(taken, sources)
	if err != nil {
		t.Fatal(err)
	}
	// New numbers start above raw-20 and the other pool's zvol-21.
	want := []migrationMergeMove{
		{from: mergeTestRoot + ".merge-1/zvol-14", to: mergeTestRoot + "/zvol-22",
			sourceName: "tank/sylve/virtual-machines/40/zvol-14", renamedSource: "tank/sylve/virtual-machines/40/zvol-22"},
		{from: mergeTestRoot + ".merge-1/zvol-3", to: mergeTestRoot + "/zvol-3",
			sourceName: "tank/sylve/virtual-machines/40/zvol-3"},
		{from: mergeTestRoot + ".merge-2/zvol-14", to: mergeTestRoot + "/zvol-23",
			sourceName: "nvme/sylve/virtual-machines/40/zvol-14", renamedSource: "nvme/sylve/virtual-machines/40/zvol-23"},
		{from: mergeTestRoot + ".merge-2/zvol-3", to: mergeTestRoot + "/zvol-24",
			sourceName: "nvme/sylve/virtual-machines/40/zvol-3", renamedSource: "nvme/sylve/virtual-machines/40/zvol-24"},
	}
	if !slices.Equal(moves, want) {
		t.Fatalf("moves = %+v\nwant %+v", moves, want)
	}
	if !maps.Equal(taken[mergeTestRoot], before[mergeTestRoot]) {
		t.Fatalf("planning changed taken: %v", taken[mergeTestRoot])
	}

	// A retry after any number of moves plans the remaining ones the same way.
	for done := range len(want) + 1 {
		after := map[string]map[string]bool{}
		for root, names := range taken {
			after[root] = maps.Clone(names)
		}
		moved := map[string]bool{}
		for _, move := range want[:done] {
			after[mergeTestRoot][path.Base(move.to)] = true
			moved[move.from] = true
		}
		var rest []migrationMergeSource
		for _, source := range sources {
			remaining := source
			remaining.children = slices.DeleteFunc(slices.Clone(source.children), func(child migrationMergeChild) bool {
				return moved[source.Staging+"/"+child.name]
			})
			rest = append(rest, remaining)
		}
		got, err := planMigrationMerge(after, rest)
		if err != nil {
			t.Fatalf("after %d moves: %v", done, err)
		}
		if !slices.Equal(got, want[done:]) {
			t.Fatalf("after %d moves, plan = %+v\nwant %+v", done, got, want[done:])
		}
	}
}

func TestPlanMigrationMergeRejectsClashesItCannotRename(t *testing.T) {
	for _, child := range []migrationMergeChild{
		{name: "raw-14"},
		{name: "zvol-14"}, // a filesystem
		{name: "notes"},
		{name: "zvol-014", volume: true},
	} {
		taken := map[string]map[string]bool{mergeTestRoot: {child.name: true}}
		_, err := planMigrationMerge(taken, []migrationMergeSource{mergeTestSource("tank", "1", child)})
		want := "migration_merge_dataset_name_conflict: " + mergeTestRoot + ".merge-1/" + child.name
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: err = %v, want %s", child, err, want)
		}
	}
}

func TestDiskDatasetNumber(t *testing.T) {
	for name, want := range map[string]uint64{"zvol-14": 14, "raw-7": 7} {
		if got, ok := diskDatasetNumber(name); !ok || got != want {
			t.Errorf("diskDatasetNumber(%q) = %d, %t", name, got, ok)
		}
	}
	for _, name := range []string{"zvol-0", "zvol-014", "zvol-", "zvol-1a", "disk-3", "14", ".sylve"} {
		if got, ok := diskDatasetNumber(name); ok {
			t.Errorf("diskDatasetNumber(%q) = %d, want no number", name, got)
		}
	}
}
