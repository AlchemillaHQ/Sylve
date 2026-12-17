// SPDX-License-Identifier: BSD-2-Clause

package clusterModels

import (
	"errors"
	"testing"
)

func TestContainerIdentitySharesTheGuestIDNamespace(t *testing.T) {
	fsm := newGuestIdentityFSM(t)
	if err := applyGuestIdentityFSMCommand(t, fsm, "claim", claimSet("node-a", GuestIdentityEntry{GuestKind: ReplicationGuestTypeVM, GuestID: 1})); err != nil {
		t.Fatal(err)
	}
	container := claimSet("node-a", GuestIdentityEntry{GuestKind: GuestIdentityKindContainer, GuestID: 1})
	if err := applyGuestIdentityFSMCommand(t, fsm, "claim", container); !errors.Is(err, ErrGuestIdentityAlreadyInUse) {
		t.Fatalf("VM/container collision: %v", err)
	}
	container.Entries[0].GuestID = GuestIdentityMaxID
	if err := applyGuestIdentityFSMCommand(t, fsm, "claim", container); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{ReplicationGuestTypeVM, ReplicationGuestTypeJail} {
		conflict := claimSet("node-b", GuestIdentityEntry{GuestKind: kind, GuestID: GuestIdentityMaxID})
		if err := applyGuestIdentityFSMCommand(t, fsm, "claim", conflict); !errors.Is(err, ErrGuestIdentityAlreadyInUse) {
			t.Fatalf("container/%s collision: %v", kind, err)
		}
	}
	for _, invalid := range []uint{0, GuestIdentityMaxID + 1} {
		container.Entries[0].GuestID = invalid
		if err := applyGuestIdentityFSMCommand(t, fsm, "claim", container); err == nil {
			t.Fatal("container changed the shared numeric range")
		}
	}
}

func TestContainerIdentityMovesWithMigrationButIsNotReplicated(t *testing.T) {
	if !ValidGuestIdentityKind(" CONTAINER ") || !ValidMigrationGuestType(GuestIdentityKindContainer) {
		t.Fatal("containers must be a guest identity kind and migrate")
	}
	fsm := newGuestIdentityFSM(t)
	if err := applyGuestIdentityFSMCommand(t, fsm, "claim", claimSet("node-a", GuestIdentityEntry{GuestKind: GuestIdentityKindContainer, GuestID: 701})); err != nil {
		t.Fatal(err)
	}
	move := &GuestIdentityMoveOwner{GuestKind: GuestIdentityKindContainer, GuestID: 701, OldOwnerNodeID: "node-a", NewOwnerNodeID: "node-b"}
	for range 2 {
		if err := MoveGuestIdentityClaimTxn(fsm.DB, move); err != nil {
			t.Fatal(err)
		}
	}
	var claim GuestIdentityClaim
	if err := fsm.DB.Where("guest_id = ?", 701).First(&claim).Error; err != nil || claim.OwnerNodeID != "node-b" || claim.GuestKind != GuestIdentityKindContainer {
		t.Fatalf("claim after move = %+v, %v", claim, err)
	}
	move.GuestKind = ReplicationGuestTypeJail
	if err := MoveGuestIdentityClaimTxn(fsm.DB, move); !errors.Is(err, ErrGuestIdentityClaimConflict) {
		t.Fatalf("moving a container claim as a jail: %v", err)
	}
	if ValidReplicationGuestType(GuestIdentityKindContainer) {
		t.Fatal("containers must not be a replication guest type yet")
	}
}
