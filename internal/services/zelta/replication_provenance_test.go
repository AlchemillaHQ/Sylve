// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.

package zelta

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseLocalReplicationProperties(t *testing.T) {
	output := "zroot/vm/7\tsylve:replication-policy-id\t7\n" +
		"zroot/vm/7\tsylve:replication-role\tstandby\n" +
		"\n" +
		"malformed line\n" +
		"zroot/jail/8\tsylve:replication-note\ttwo words\n"

	got := parseLocalReplicationProperties(output)
	want := map[string]map[string]string{
		"zroot/vm/7": {
			replicationPropertyPolicyID: "7",
			replicationPropertyRole:     replicationRoleStandby,
		},
		"zroot/jail/8": {"sylve:replication-note": "two words"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parsed properties = %#v, want %#v", got, want)
	}
}

func TestSelectProvenanceDatasets(t *testing.T) {
	standby := func(policy string) map[string]string {
		return map[string]string{replicationPropertyPolicyID: policy, replicationPropertyRole: replicationRoleStandby}
	}
	properties := map[string]map[string]string{
		"zroot/sylve/virtual-machines/125":         standby("7"),
		"zroot/sylve/virtual-machines/125/zvol-17": standby("7"),
		"zroot/sylve/jails/138":                    standby("8"),
		"zroot/sylve/jails/139":                    {replicationPropertyPolicyID: "7", replicationPropertyRole: "primary"},
		"zroot/keep/vm":                            standby("7"),
		"zroot/other/zvol":                         standby("7"),
	}
	datasets := []string{
		"zroot/sylve/virtual-machines/125/zvol-17",
		"zroot/sylve/virtual-machines/125",
		"zroot/sylve/jails/138",
		"zroot/sylve/jails/139",
		"zroot/keep/vm",
		"zroot/sylve/virtual-machines/125",
		"zroot/other/zvol",
		"zroot/unlabelled",
	}

	got := selectProvenanceDatasets(datasets, properties, 7, []string{"zroot/keep"})
	want := []string{"zroot/other/zvol", "zroot/sylve/virtual-machines/125"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("selected = %v, want %v", got, want)
	}
}

func TestProvenanceCleanupReadsPropertiesOnce(t *testing.T) {
	calls := 0
	readErr := error(nil)
	s := &Service{
		localFilesystemDatasetLister: func(context.Context) ([]string, error) {
			return []string{"zroot/a", "zroot/b", "zroot/c"}, nil
		},
		localVolumeDatasetLister: func(context.Context) ([]string, error) {
			return []string{"zroot/a/vol"}, nil
		},
		localReplicationPropertyReader: func(_ context.Context, properties ...string) (map[string]map[string]string, error) {
			calls++
			if !reflect.DeepEqual(properties, []string{replicationPropertyPolicyID, replicationPropertyRole}) {
				t.Fatalf("properties requested = %v", properties)
			}
			return map[string]map[string]string{"zroot/b": {replicationPropertyPolicyID: "9"}}, readErr
		},
	}

	if err := s.cleanupLocalReplicationDatasetsByProvenance(context.Background(), 7, nil); err != nil {
		t.Fatalf("cleanup with no matching datasets failed: %v", err)
	}
	if calls != 1 {
		t.Fatalf("property reader called %d times for 4 datasets, want 1", calls)
	}

	readErr = errors.New("zfs get failed")
	err := s.cleanupLocalReplicationDatasetsByProvenance(context.Background(), 7, nil)
	if err == nil || !strings.Contains(err.Error(), "read_replication_provenance_failed") {
		t.Fatalf("cleanup error = %v, want read_replication_provenance_failed", err)
	}
}
