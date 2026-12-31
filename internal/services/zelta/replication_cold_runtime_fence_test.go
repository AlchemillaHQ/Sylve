// SPDX-License-Identifier: BSD-2-Clause

package zelta

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	jailServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/jail"
	libvirtServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/libvirt"
	clusterService "github.com/alchemillahq/sylve/internal/services/cluster"
	jailService "github.com/alchemillahq/sylve/internal/services/jail"
	libvirtService "github.com/alchemillahq/sylve/internal/services/libvirt"
)

type emergencyVMRuntimeFenceSpy struct {
	libvirtServiceInterfaces.LibvirtServiceInterface
	order *[]string
	err   error
}

func (s *emergencyVMRuntimeFenceSpy) EmergencyStopAllManagedVMs(context.Context) error {
	*s.order = append(*s.order, "vm")
	return s.err
}

func (*emergencyVMRuntimeFenceSpy) ForceStopVM(uint) error { return nil }

type emergencyJailRuntimeFenceSpy struct {
	jailServiceInterfaces.JailServiceInterface
	order *[]string
	err   error
}

func (s *emergencyJailRuntimeFenceSpy) EmergencyStopAllManagedJails(context.Context) error {
	*s.order = append(*s.order, "jail")
	return s.err
}

func (*emergencyJailRuntimeFenceSpy) ForceStopJail(uint) error { return nil }

type noEmergencyVMRuntimeCapability struct {
	libvirtServiceInterfaces.LibvirtServiceInterface
}

type noEmergencyJailRuntimeCapability struct {
	jailServiceInterfaces.JailServiceInterface
}

var (
	_ emergencyVMRuntimeFencer   = (*libvirtService.Service)(nil)
	_ emergencyJailRuntimeFencer = (*jailService.Service)(nil)
	_ vmShutoffReasonReader      = (*libvirtService.Service)(nil)
)

func TestEmergencyStopAllManagedGuestRuntimesCallsBothAndJoinsErrors(t *testing.T) {
	vmErr := errors.New("vm fence failed")
	jailErr := errors.New("jail fence failed")
	order := []string{}
	svc := &Service{
		VM:   &emergencyVMRuntimeFenceSpy{order: &order, err: vmErr},
		Jail: &emergencyJailRuntimeFenceSpy{order: &order, err: jailErr},
	}

	err := svc.emergencyStopAllManagedGuestRuntimes(t.Context())
	if !errors.Is(err, vmErr) || !errors.Is(err, jailErr) {
		t.Fatalf("expected joined runtime errors, got %v", err)
	}
	if got := strings.Join(order, ","); got != "vm,jail" {
		t.Fatalf("runtime fence order = %q, want vm,jail", got)
	}
}

func TestEmergencyStopAllManagedGuestRuntimesMissingCapabilitiesFailsClosed(t *testing.T) {
	svc := &Service{
		VM:   &noEmergencyVMRuntimeCapability{},
		Jail: &noEmergencyJailRuntimeCapability{},
	}
	err := svc.emergencyStopAllManagedGuestRuntimes(t.Context())
	if err == nil || !strings.Contains(err.Error(), "replication_emergency_vm_runtime_fencer_unavailable") ||
		!strings.Contains(err.Error(), "replication_emergency_jail_runtime_fencer_unavailable") {
		t.Fatalf("missing capabilities did not fail closed: %v", err)
	}
}

func newColdFenceTestService(t *testing.T, order *[]string) (*Service, *fakeReplicationRuntimeClock) {
	t.Helper()
	t.Setenv("SYLVE_DATA_PATH", t.TempDir())
	clock := &fakeReplicationRuntimeClock{now: time.Date(2035, time.March, 4, 5, 6, 7, 0, time.UTC)}
	svc := &Service{
		VM:   &emergencyVMRuntimeFenceSpy{order: order},
		Jail: &emergencyJailRuntimeFenceSpy{order: order},
		localFilesystemDatasetLister: func(context.Context) ([]string, error) {
			return nil, nil
		},
	}
	svc.setReplicationRuntimeClock(clock)
	return svc, clock
}

func TestSelfFenceExpiredLeasesEmptyLocalNodeFailsClosed(t *testing.T) {
	order := []string{}
	svc, clock := newColdFenceTestService(t, &order)

	err := svc.selfFenceExpiredLeasesForLocalNode(t.Context(), "")
	if err == nil || !strings.Contains(err.Error(), "replication_local_node_id_unavailable") {
		t.Fatalf("empty local node identity was not reported: %v", err)
	}
	if len(order) != 0 {
		t.Fatalf("fenced before the read-failure grace elapsed: %v", order)
	}

	clock.Sleep(replicationPolicyReadFailureGrace)
	err = svc.selfFenceExpiredLeasesForLocalNode(t.Context(), "")
	if err == nil || !strings.Contains(err.Error(), "replication_local_node_id_unavailable") {
		t.Fatalf("empty local node identity did not fail closed: %v", err)
	}
	if got := strings.Join(order, ","); got != "vm,jail" {
		t.Fatalf("runtime fence order = %q, want vm,jail", got)
	}
}

func TestReplicationPolicyReadFailureWaitsOutTransientErrors(t *testing.T) {
	order := []string{}
	svc, clock := newColdFenceTestService(t, &order)
	policyErr := errors.New("database is locked")
	empty := map[uint]replicationFenceObservation{}

	for _, step := range []time.Duration{0, replicationPolicyReadFailureGrace - time.Nanosecond} {
		clock.Sleep(step)
		if err := svc.handleReplicationPolicyReadFailure(t.Context(), policyErr, "node-a", empty, false); !errors.Is(err, policyErr) {
			t.Fatalf("policy read error not preserved: %v", err)
		}
		if len(order) != 0 {
			t.Fatalf("a read failure younger than the grace fenced guests: %v", order)
		}
	}

	clock.Sleep(time.Nanosecond)
	if err := svc.handleReplicationPolicyReadFailure(t.Context(), policyErr, "node-a", empty, false); !errors.Is(err, policyErr) {
		t.Fatalf("policy read error not preserved: %v", err)
	}
	if got := strings.Join(order, ","); got != "vm,jail" {
		t.Fatalf("runtime fence order = %q, want vm,jail", got)
	}
}

func TestReplicationPolicyReadFailureGraceRestartsAfterASuccessfulRead(t *testing.T) {
	order := []string{}
	svc, clock := newColdFenceTestService(t, &order)
	svc.DB = newZeltaServiceTestDB(t,
		&clusterModels.ReplicationPolicy{}, &clusterModels.ReplicationPolicyTarget{},
		&clusterModels.ReplicationLease{}, &clusterModels.ReplicationGuestOperation{},
	)
	svc.Cluster = newTestClusterService(svc.DB, "node-a")
	if err := svc.DB.Create(&clusterModels.Cluster{Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	policyErr := errors.New("database is locked")
	empty := map[uint]replicationFenceObservation{}

	_ = svc.handleReplicationPolicyReadFailure(t.Context(), policyErr, "node-a", empty, false)
	clock.Sleep(replicationPolicyReadFailureGrace - time.Second)
	if err := svc.selfFenceExpiredLeasesForLocalNode(t.Context(), "node-a"); err != nil {
		t.Fatalf("successful pass failed: %v", err)
	}
	clock.Sleep(time.Second)
	_ = svc.handleReplicationPolicyReadFailure(t.Context(), policyErr, "node-a", empty, false)
	if len(order) != 0 {
		t.Fatalf("a successful read did not restart the grace: %v", order)
	}
	clock.Sleep(replicationPolicyReadFailureGrace)
	_ = svc.handleReplicationPolicyReadFailure(t.Context(), policyErr, "node-a", empty, false)
	if got := strings.Join(order, ","); got != "vm,jail" {
		t.Fatalf("a clustered node did not fence after the grace: %q", got)
	}
}

func TestReplicationPolicyReadFailureIgnoredAtShutdown(t *testing.T) {
	order := []string{}
	svc, clock := newColdFenceTestService(t, &order)
	policyErr := errors.New("policy read failed")
	empty := map[uint]replicationFenceObservation{}
	_ = svc.handleReplicationPolicyReadFailure(t.Context(), policyErr, "node-a", empty, false)
	clock.Sleep(replicationPolicyReadFailureGrace)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := svc.handleReplicationPolicyReadFailure(ctx, policyErr, "node-a", empty, false)
	if !errors.Is(err, policyErr) || !errors.Is(err, context.Canceled) {
		t.Fatalf("shutdown read failure lost its causes: %v", err)
	}
	if len(order) != 0 {
		t.Fatalf("a cancelled pass fenced guests: %v", order)
	}
}

func TestReplicationPolicyReadFailureSkipsStandaloneNodes(t *testing.T) {
	order := []string{}
	svc, clock := newColdFenceTestService(t, &order)
	svc.DB = newZeltaServiceTestDB(t,
		&clusterModels.Cluster{}, &clusterModels.ReplicationPolicy{}, &clusterModels.ReplicationPolicyTarget{},
		&clusterModels.ReplicationLease{}, &clusterModels.ReplicationGuestOperation{},
	)
	svc.Cluster = clusterService.NewClusterService(svc.DB, nil, nil).(*clusterService.Service)
	policyErr := errors.New("policy read failed")
	empty := map[uint]replicationFenceObservation{}

	_ = svc.handleReplicationPolicyReadFailure(t.Context(), policyErr, "node-a", empty, false)
	clock.Sleep(replicationPolicyReadFailureGrace)
	_ = svc.handleReplicationPolicyReadFailure(t.Context(), policyErr, "node-a", empty, false)
	if got := strings.Join(order, ","); got != "vm,jail" {
		t.Fatalf("a node never seen standalone must fail closed: %q", got)
	}

	order = order[:0]
	if err := svc.selfFenceExpiredLeasesForLocalNode(t.Context(), "node-a"); err != nil {
		t.Fatalf("successful pass failed: %v", err)
	}
	_ = svc.handleReplicationPolicyReadFailure(t.Context(), policyErr, "node-a", empty, false)
	clock.Sleep(replicationPolicyReadFailureGrace)
	if err := svc.handleReplicationPolicyReadFailure(t.Context(), policyErr, "node-a", empty, false); !errors.Is(err, policyErr) {
		t.Fatalf("policy read error not preserved: %v", err)
	}
	if len(order) != 0 {
		t.Fatalf("a standalone node fenced its guests: %v", order)
	}
}

func TestReplicationPolicyReadFailureWithKnownObservationsFencesOnlyThem(t *testing.T) {
	order := []string{}
	svc, clock := newColdFenceTestService(t, &order)
	driver := &recordingFenceGuestDriver{}
	svc.replicationGuestDriverFactory = func(string) (replicationGuestDriver, error) { return driver, nil }
	observations := map[uint]replicationFenceObservation{
		1: {
			Policy: clusterModels.ReplicationPolicy{
				ID: 1, GuestType: clusterModels.ReplicationGuestTypeVM, GuestID: 101,
				ActiveNodeID: "node-a", OwnerEpoch: 1, Enabled: true,
			},
		},
	}
	policyErr := errors.New("policy database unavailable")
	_ = svc.handleReplicationPolicyReadFailure(t.Context(), policyErr, "node-a", observations, true)
	clock.Sleep(replicationPolicyReadFailureGrace)

	if err := svc.handleReplicationPolicyReadFailure(t.Context(), policyErr, "node-a", observations, true); !errors.Is(err, policyErr) {
		t.Fatalf("policy read error not preserved: %v", err)
	}
	if len(order) != 0 {
		t.Fatalf("known observations still stopped every guest: %v", order)
	}
	if len(driver.fenced) != 1 || driver.fenced[0] != 1 {
		t.Fatalf("the observed policy was not fenced: %v", driver.fenced)
	}
}

func TestDurableFenceObservationsKnownOnlyWhenReadable(t *testing.T) {
	for _, tc := range []struct {
		name      string
		contents  []byte
		writeFile bool
		wantKnown bool
		wantErr   bool
	}{
		{name: "missing"},
		{name: "empty", contents: []byte{}, writeFile: true},
		{name: "corrupt", contents: []byte("{"), writeFile: true, wantErr: true},
		{name: "no policies", contents: []byte("{}"), writeFile: true, wantKnown: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("SYLVE_DATA_PATH", t.TempDir())
			if tc.writeFile {
				path, err := replicationFenceObservationPath()
				if err != nil {
					t.Fatalf("observation path: %v", err)
				}
				if err := os.WriteFile(path, tc.contents, 0600); err != nil {
					t.Fatalf("write observation fixture: %v", err)
				}
			}
			observations, known, err := loadDurableReplicationFenceObservations()
			if (err != nil) != tc.wantErr || known != tc.wantKnown {
				t.Fatalf("load = known %t err %v, want known %t err %t", known, err, tc.wantKnown, tc.wantErr)
			}
			if len(observations) != 0 {
				t.Fatalf("fixture unexpectedly loaded entries: %#v", observations)
			}
		})
	}
}
