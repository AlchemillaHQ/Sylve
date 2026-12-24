// SPDX-License-Identifier: BSD-2-Clause

package cluster

import (
	"testing"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
)

func TestGuestIdentityReconcileSkipsAFencedNode(t *testing.T) {
	database := newClusterServiceTestDB(t, &clusterModels.Cluster{}, &vmModels.VM{}, &jailModels.Jail{})
	if err := database.Create(&vmModels.VM{RID: 900, Name: "unclaimed"}).Error; err != nil {
		t.Fatal(err)
	}
	service := withFSM(&Service{DB: database, NodeID: "node-a", mutationGate: NewMutationGate()})

	service.reconcileGuestIdentities(t.Context())
	if claim, err := service.guestIdentityClaim(t.Context(), 900); err != nil || claim != nil {
		t.Fatalf("fenced node's claim = %+v, %v", claim, err)
	}
	if err := service.ReopenMutations(); err != nil {
		t.Fatal(err)
	}
	service.reconcileGuestIdentities(t.Context())
	if claim, err := service.guestIdentityClaim(t.Context(), 900); err != nil || claim == nil {
		t.Fatalf("open node's claim = %+v, %v", claim, err)
	}
}

func TestGuestIdentityReconcileKeepsClaimsOfReplicatedGuests(t *testing.T) {
	database := newClusterServiceTestDB(t, &clusterModels.Cluster{}, &vmModels.VM{}, &jailModels.Jail{})
	service := withFSM(&Service{DB: database, NodeID: "node-a", mutationGate: NewMutationGate()})
	if err := service.ReopenMutations(); err != nil {
		t.Fatal(err)
	}
	policy := func(guestID uint, active, transition string) *clusterModels.ReplicationPolicy {
		return &clusterModels.ReplicationPolicy{ID: guestID, Name: "policy", GuestType: clusterModels.ReplicationGuestTypeVM, GuestID: guestID,
			SourceNodeID: active, ActiveNodeID: active, CronExpr: "* * * * *", TransitionState: transition}
	}
	for _, row := range []any{
		policy(901, "node-a", clusterModels.ReplicationTransitionStatePromoting),
		policy(902, "node-a", clusterModels.ReplicationTransitionStateCompleted),
		policy(904, "node-b", clusterModels.ReplicationTransitionStateCompleted),
	} {
		if err := database.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, guestID := range []uint{901, 902, 903, 904} {
		if err := database.Create(&clusterModels.GuestIdentityClaim{GuestID: guestID, GuestKind: clusterModels.ReplicationGuestTypeVM, OwnerNodeID: "node-a"}).Error; err != nil {
			t.Fatal(err)
		}
	}

	service.reconcileGuestIdentities(t.Context())
	for guestID, kept := range map[uint]bool{901: true, 902: true, 903: false, 904: false} {
		claim, err := service.guestIdentityClaim(t.Context(), guestID)
		if err != nil {
			t.Fatal(err)
		}
		if (claim != nil) != kept {
			t.Errorf("guest %d: claim = %+v, want kept=%v", guestID, claim, kept)
		}
	}
}

func TestReclaimReplicatedGuestIdentity(t *testing.T) {
	database := newClusterServiceTestDB(t, &clusterModels.Cluster{}, &vmModels.VM{}, &jailModels.Jail{})
	service := withFSM(&Service{DB: database, NodeID: "node-a", mutationGate: NewMutationGate()})
	if err := service.ReopenMutations(); err != nil {
		t.Fatal(err)
	}
	for _, row := range []*clusterModels.ReplicationPolicy{
		{ID: 911, Name: "here", GuestType: clusterModels.ReplicationGuestTypeVM, GuestID: 911, SourceNodeID: "node-b", ActiveNodeID: "node-a", CronExpr: "* * * * *"},
		{ID: 912, Name: "elsewhere", GuestType: clusterModels.ReplicationGuestTypeVM, GuestID: 912, SourceNodeID: "node-b", ActiveNodeID: "node-b", CronExpr: "* * * * *"},
		{ID: 913, Name: "taken", GuestType: clusterModels.ReplicationGuestTypeVM, GuestID: 913, SourceNodeID: "node-b", ActiveNodeID: "node-a", CronExpr: "* * * * *"},
	} {
		if err := database.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Create(&clusterModels.GuestIdentityClaim{GuestID: 913, GuestKind: clusterModels.GuestIdentityKindContainer, OwnerNodeID: "node-c"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, guestID := range []uint{911, 912, 913, 914} {
		if err := service.ReclaimReplicatedGuestIdentity(t.Context(), clusterModels.ReplicationGuestTypeVM, guestID); err != nil {
			t.Fatalf("reclaim %d: %v", guestID, err)
		}
	}
	want := map[uint]string{911: "node-a", 912: "", 913: "node-c", 914: ""}
	for guestID, owner := range want {
		claim, err := service.guestIdentityClaim(t.Context(), guestID)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if claim != nil {
			got = claim.OwnerNodeID
		}
		if got != owner {
			t.Errorf("guest %d: owner = %q, want %q", guestID, got, owner)
		}
	}
	if err := service.RequireGuestPlacement(t.Context(), clusterModels.ReplicationGuestTypeVM, 911, "node-a"); err != nil {
		t.Fatalf("placement after the reclaim: %v", err)
	}
}
