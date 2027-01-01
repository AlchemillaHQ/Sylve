// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
)

const (
	fsmCorpusIdentityClusterID   = "c1c1c1c1-0000-4000-8000-0000000000c1"
	fsmCorpusIdentityTOTPSecret  = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	fsmCorpusIdentityOtherSecret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	fsmCorpusIdentitySession     = "fsm-corpus-session-token"
	fsmCorpusIdentityKeyOne      = "e1e1e1e1-0000-4000-8000-0000000000e1"
	fsmCorpusIdentityKeyTwo      = "e2e2e2e2-0000-4000-8000-0000000000e2"
	fsmCorpusIdentityKeyThree    = "e3e3e3e3-0000-4000-8000-0000000000e3"
	fsmCorpusIdentityKeyMissing  = "e4e4e4e4-0000-4000-8000-0000000000e4"
	fsmCorpusIdentityPassphrase  = "correct horse battery staple"
)

func fsmCorpusIdentityCodes(codes ...string) models.StringList {
	hashes := make(models.StringList, len(codes))
	for i, code := range codes {
		hashes[i] = models.TokenHash(code)
	}
	return hashes
}

func fsmCorpusIdentityPin(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])
}

func fsmCorpusIdentitySSH(node, host, key string) ClusterSSHIdentity {
	return ClusterSSHIdentity{
		NodeUUID:  node,
		SSHUser:   "root",
		SSHHost:   host,
		SSHPort:   8183,
		PublicKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI" + key,
		CertPin:   fsmCorpusIdentityPin(key),
	}
}

func fsmCorpusIdentityCompanyRealm() AuthRealm {
	return AuthRealm{
		Name:          "company",
		Label:         "Company",
		Issuer:        "https://idp.example.org/realms/company",
		ClientID:      "sylve",
		Scopes:        "openid profile email",
		UsernameClaim: "preferred_username",
		GroupsClaim:   "groups",
		GroupMappings: []OIDCGroupMapping{{Claim: "infra", Group: "ops"}, {Claim: "audit", Group: "auditors"}},
		SessionHours:  8,
		IsDefault:     true,
		Enabled:       true,
	}
}

func fsmCorpusIdentity(b *fsmCorpusBuilder) {
	fsmCorpusIdentityCluster(b)
	fsmCorpusIdentityUsers(b)
	fsmCorpusIdentityACL(b)
	fsmCorpusIdentityUserChanges(b)
	fsmCorpusIdentityMFA(b)
	fsmCorpusIdentityOIDC(b)
	fsmCorpusIdentityEncryptionKeys(b)
	fsmCorpusIdentityNotes(b)
	fsmCorpusIdentitySSHIdentities(b)
	fsmCorpusIdentityGuests(b)
	fsmCorpusIdentityMaintenance(b)
	fsmCorpusIdentityFence(b)

	b.add("cluster_join_key", "set", ClusterJoinKey{Hash: JoinKeyHash("fsm-corpus-join-secret-2")})
	b.add("cluster_option", "set_ha_shutdown_policy", ClusterHAShutdownPolicy{Policy: HAShutdownPolicyConditional})
	b.add("cluster_state", "checkpoint", struct{}{})
}

func fsmCorpusIdentityCluster(b *fsmCorpusBuilder) {
	b.add("cluster_identity", "initialize", ClusterIdentity{ID: fsmCorpusIdentityClusterID})
	b.reject("cluster_identity", "initialize", ClusterIdentity{})
	b.add("cluster_identity", "initialize", ClusterIdentity{ID: "c2c2c2c2-0000-4000-8000-0000000000c2"})
	b.add("cluster_join_key", "set", ClusterJoinKey{Hash: JoinKeyHash("fsm-corpus-join-secret-1")})
	b.add("cluster_option", "set_ha_shutdown_policy", ClusterHAShutdownPolicy{Policy: HAShutdownPolicyFreeze})
	b.reject("cluster_option", "set_ha_shutdown_policy", ClusterHAShutdownPolicy{Policy: "reboot"})
	b.add("cluster_option", "set_ha_shutdown_policy", ClusterHAShutdownPolicy{Policy: " " + HAShutdownPolicyHandoff + " "})
}

func fsmCorpusIdentityUsers(b *fsmCorpusBuilder) {
	b.add("sylve_user", "create", SylveUser{Username: "alice", Password: "$2a$10$fsmcorpus.alice.1", FullName: "Alice"})
	b.add("sylve_user", "create", SylveUser{Username: "bob", Password: "$2a$10$fsmcorpus.bob.1", FullName: "Bob"})
	b.add("sylve_user", "create", SylveUser{Username: "alice", Password: "$2a$10$fsmcorpus.intruder", FullName: "Not Alice"})
	b.reject("sylve_user", "create", SylveUser{Username: "carol"})
}

func fsmCorpusIdentityACL(b *fsmCorpusBuilder) {
	b.add("acl_role", "set", ACLRole{Name: "Operators", Privileges: []string{"Guest.Audit"}})
	b.add("acl_role", "set", ACLRole{Name: "Operators", Privileges: []string{"Guest.Audit", "Guest.PowerMgmt"}})
	b.add("acl_role", "set", ACLRole{Name: "Auditors", Privileges: []string{"Sys.Audit"}})
	b.add("acl_role", "set", ACLRole{Name: "Scratch", Privileges: []string{"Guest.Console"}})
	b.reject("acl_role", "set", ACLRole{Privileges: []string{"Sys.Audit"}})

	b.add("acl_group", "set", ACLGroup{Name: "ops", Members: []string{"bob@sylve", "alice@sylve", "dan@pam"}})
	b.add("acl_group", "set", ACLGroup{Name: "auditors"})
	b.reject("acl_group", "set", ACLGroup{Members: []string{"alice@sylve"}})

	b.add("acl_grant", "set", ACLGrant{Path: "/", SubjectType: ACLSubjectGroup, Subject: "ops", Role: "Operators"})
	b.add("acl_grant", "set", ACLGrant{Path: "/vm/9101", SubjectType: ACLSubjectUser, Subject: "alice@sylve", Role: "Operators"})
	b.add("acl_grant", "set", ACLGrant{Path: "/vm/9101", SubjectType: ACLSubjectUser, Subject: "alice@sylve", Role: "Operators", Propagate: true})
	b.add("acl_grant", "set", ACLGrant{Path: "/", SubjectType: ACLSubjectUser, Subject: "alice@sylve", Role: "Auditors"})
	b.add("acl_grant", "set", ACLGrant{Path: "/", SubjectType: ACLSubjectUser, Subject: "bob@sylve", Role: "Auditors"})
	b.add("acl_grant", "set", ACLGrant{Path: "/node/" + fsmCorpusNodeC, SubjectType: ACLSubjectUser, Subject: "bob@sylve", Role: "Operators"})
	b.add("acl_grant", "set", ACLGrant{Path: "/storage", SubjectType: ACLSubjectGroup, Subject: "auditors", Role: "Auditors", Propagate: true})
	b.add("acl_grant", "set", ACLGrant{Path: "/", SubjectType: ACLSubjectUser, Subject: "dan@pam", Role: "Scratch"})
	b.add("acl_grant", "set", ACLGrant{Path: "/vm", SubjectType: ACLSubjectUser, Subject: "dan@pam", Role: "Auditors"})
	b.reject("acl_grant", "set", ACLGrant{Path: "/", SubjectType: "robot", Subject: "r2d2", Role: "Operators"})

	b.add("acl_grant", "delete", ACLGrant{Path: "/node/" + fsmCorpusNodeC, SubjectType: ACLSubjectUser, Subject: "bob@sylve", Role: "Operators"})
	b.add("acl_role", "delete", ACLRole{Name: "Scratch"})
	b.add("acl_subject", "rename", ACLSubjectRename{Type: ACLSubjectUser, From: "dan@pam", To: "daniel@pam"})
	b.reject("acl_subject", "rename", ACLSubjectRename{Type: ACLSubjectUser, From: "daniel@pam"})
	b.add("acl_subject", "delete", ACLSubject{Type: ACLSubjectGroup, Name: "auditors"})
	b.add("acl_subject", "delete", ACLSubject{Type: ACLSubjectUser, Name: "daniel@pam"})
}

func fsmCorpusIdentityUserChanges(b *fsmCorpusBuilder) {
	b.add("sylve_user", "update", SylveUser{
		Username: "alice", Password: "$2a$10$fsmcorpus.alice.2", FullName: "Alice Example",
		Email: "alice@example.org", Notes: "primary admin", ConfirmGuestActions: true,
	})
	b.reject("sylve_user", "update", SylveUser{Username: "nobody", Password: "$2a$10$fsmcorpus.nobody"})
	b.add("sylve_user", "update", SylveUser{
		Username: "bob", Password: "$2a$10$fsmcorpus.bob.1", FullName: "Bob", Notes: "locked pending review", Locked: true,
	})
	b.add("sylve_user", "rename", SylveUserRename{From: "alice", To: "alicia"})
	b.reject("sylve_user", "rename", SylveUserRename{From: "alice", To: "alex"})
	b.reject("sylve_user", "rename", SylveUserRename{From: "bob"})
	b.reject("sylve_user", "rename", SylveUserRename{From: "bob", To: "alicia"})
}

func fsmCorpusIdentityMFA(b *fsmCorpusBuilder) {
	b.add("sylve_user", "create_with_mfa", SylveUserCreateWithMFA{
		User: SylveUser{Username: "dave", Password: "$2a$10$fsmcorpus.dave.1", FullName: "Dave"},
		MFA:  SylveUserMFASet{Username: "dave", TOTPSecret: fsmCorpusIdentityTOTPSecret, RecoveryCodes: fsmCorpusIdentityCodes("d1", "d2", "d3")},
	})
	b.reject("sylve_user", "create_with_mfa", SylveUserCreateWithMFA{
		User: SylveUser{Username: "erin", Password: "$2a$10$fsmcorpus.erin.1"},
		MFA:  SylveUserMFASet{Username: "someone-else", TOTPSecret: fsmCorpusIdentityTOTPSecret},
	})
	b.reject("sylve_user", "create_with_mfa", SylveUserCreateWithMFA{
		User: SylveUser{Username: "erin", Password: "$2a$10$fsmcorpus.erin.1"},
		MFA:  SylveUserMFASet{Username: "erin", TOTPSecret: "not base32!"},
	})
	b.add("sylve_user", "create_with_mfa", SylveUserCreateWithMFA{
		User: SylveUser{Username: "dave", Password: "$2a$10$fsmcorpus.intruder", FullName: "Not Dave"},
		MFA:  SylveUserMFASet{Username: "dave", TOTPSecret: fsmCorpusIdentityOtherSecret, RecoveryCodes: fsmCorpusIdentityCodes("x1")},
	})

	b.add("sylve_user_mfa", "set", SylveUserMFASet{
		Username: "alicia", TOTPSecret: fsmCorpusIdentityTOTPSecret, RecoveryCodes: fsmCorpusIdentityCodes("a1", "a2"),
		KeepTokenHash: models.TokenHash(fsmCorpusIdentitySession),
	})
	b.reject("sylve_user_mfa", "set", SylveUserMFASet{Username: "nobody", TOTPSecret: fsmCorpusIdentityTOTPSecret})
	b.reject("sylve_user_mfa", "set", SylveUserMFASet{Username: "alicia", TOTPSecret: "not base32!"})
	b.reject("sylve_user_mfa", "set", SylveUserMFASet{
		Username: "alicia", TOTPSecret: fsmCorpusIdentityTOTPSecret,
		RecoveryCodes: fsmCorpusIdentityCodes("c1", "c2", "c3", "c4", "c5", "c6", "c7", "c8", "c9", "c10", "c11"),
	})
	b.add("sylve_user_mfa", "use_recovery_code", SylveUserRecoveryCodeUse{Username: "alicia", CodeHash: models.TokenHash("a1")})
	b.reject("sylve_user_mfa", "use_recovery_code", SylveUserRecoveryCodeUse{Username: "alicia", CodeHash: models.TokenHash("a1")})
	b.reject("sylve_user_mfa", "use_recovery_code", SylveUserRecoveryCodeUse{Username: "bob", CodeHash: models.TokenHash("a2")})
	b.add("sylve_user_mfa", "set", SylveUserMFASet{
		Username: "alicia", TOTPSecret: fsmCorpusIdentityOtherSecret, RecoveryCodes: fsmCorpusIdentityCodes("a3"),
	})
	b.reject("sylve_user_mfa", "use_recovery_code", SylveUserRecoveryCodeUse{Username: "alicia", CodeHash: models.TokenHash("a2")})
	b.add("sylve_user_mfa", "use_recovery_code", SylveUserRecoveryCodeUse{Username: "dave", CodeHash: models.TokenHash("d2")})
	b.add("sylve_user_mfa", "clear", SylveUserMFAClear{Username: "alicia", KeepTokenHash: models.TokenHash(fsmCorpusIdentitySession)})

	b.add("sylve_user", "delete", SylveUser{Username: "dave"})
	b.add("sylve_user", "delete", SylveUser{Username: "bob"})
}

func fsmCorpusIdentityOIDC(b *fsmCorpusBuilder) {
	secret := "company-client-secret"
	company := fsmCorpusIdentityCompanyRealm()
	b.add("auth_realm", "set", AuthRealmSet{AuthRealm: company, ClientSecret: &secret})
	b.reject("auth_realm", "set", AuthRealmSet{AuthRealm: AuthRealm{Issuer: company.Issuer, ClientID: company.ClientID}})
	company.Label = "Company SSO"
	company.SessionHours = 12
	b.add("auth_realm", "set", AuthRealmSet{AuthRealm: company})
	moved := company
	moved.Issuer = "https://elsewhere.example.org/realms/company"
	b.reject("auth_realm", "set", AuthRealmSet{AuthRealm: moved})
	b.add("auth_realm", "set", AuthRealmSet{AuthRealm: AuthRealm{
		Name: "lab", Label: "Lab", Issuer: "https://idp.example.org/realms/lab", ClientID: "sylve-lab",
		Scopes: "openid", UsernameClaim: "email", GroupsClaim: "roles", HostedDomains: "lab.example.org",
		Prompt: "login", AutoCreate: true, IsDefault: true, Enabled: true, SessionHours: 4,
	}})

	b.add("oidc_user", "create", OIDCUser{Realm: "company", Username: "carol", FullName: "Carol", Email: "carol@example.org", Notes: "ops"})
	b.reject("oidc_user", "create", OIDCUser{Realm: "company", Username: "carol"})
	b.reject("oidc_user", "create", OIDCUser{Realm: "nowhere", Username: "frank"})
	b.reject("oidc_user", "login", OIDCUser{Realm: "company", Username: "eve", Subject: "sub-eve", IssuedAt: b.at().Unix()})
	firstLogin := b.at().Unix()
	b.add("oidc_user", "login", OIDCUser{
		Realm: "company", Username: "carol", Subject: "sub-carol", FullName: "Carol Example",
		Email: "carol@example.org", Groups: []string{"infra", "audit"}, IssuedAt: firstLogin,
	})
	b.reject("oidc_user", "login", OIDCUser{Realm: "company", Username: "carol", Subject: "sub-mallory", IssuedAt: b.at().Unix()})
	b.reject("oidc_user", "login", OIDCUser{
		Realm: "company", Username: "carol", Subject: "sub-carol", Groups: []string{"infra"},
		IssuedAt: time.Unix(firstLogin, 0).Add(-time.Hour).Unix(),
	})
	b.add("oidc_user", "login", OIDCUser{
		Realm: "company", Username: "carol-renamed", Subject: "sub-carol", FullName: "Carol Example",
		Email: "carol@example.org", IssuedAt: b.at().Unix(),
	})
	b.add("oidc_user", "login", OIDCUser{
		Realm: "lab", Username: "erin", Subject: "sub-erin", FullName: "Erin", Email: "erin@lab.example.org",
		Groups: []string{"research"}, IssuedAt: b.at().Unix(),
	})

	b.add("acl_grant", "set", ACLGrant{Path: "/", SubjectType: ACLSubjectUser, Subject: "carol@company", Role: "Auditors"})
	b.add("acl_grant", "set", ACLGrant{Path: "/vm", SubjectType: ACLSubjectUser, Subject: "erin@lab", Role: "Operators"})
	b.add("acl_group", "set", ACLGroup{Name: "ops", Members: []string{"alicia@sylve", "carol@company", "erin@lab"}})

	b.add("oidc_user", "update", OIDCUser{Realm: "company", Username: "carol", Notes: "on leave", Locked: true})
	b.reject("oidc_user", "update", OIDCUser{Realm: "company", Username: "nobody", Locked: true})
	b.add("oidc_user", "update", OIDCUser{Realm: "company", Username: "carol", Notes: "back", ConfirmGuestActions: true})
	b.add("oidc_user", "delete", OIDCUser{Realm: "company", Username: "carol"})
	b.reject("oidc_user", "delete", OIDCUser{Realm: "company", Username: "carol"})
	b.add("auth_realm", "delete", AuthRealm{Name: "lab"})

	b.add("acl_group", "delete", ACLGroup{Name: "ops"})
	b.add("acl_role", "delete", ACLRole{Name: "Auditors"})
}

func fsmCorpusIdentityEncryptionKeys(b *fsmCorpusBuilder) {
	b.add("encryption_key", "upsert", EncryptionKey{UUID: fsmCorpusIdentityKeyOne, KeyData: fsmCorpusIdentityPassphrase, KeyFormat: "passphrase"})
	b.add("encryption_key", "upsert", EncryptionKey{UUID: fsmCorpusIdentityKeyTwo, KeyData: fsmCorpusIdentityPin("raw-key-two"), KeyFormat: "hex"})
	b.add("encryption_key", "upsert", EncryptionKey{UUID: fsmCorpusIdentityKeyThree, KeyData: "default format passphrase"})
	b.add("encryption_key", "upsert", EncryptionKey{UUID: fsmCorpusIdentityKeyOne, KeyData: "rotated horse battery staple", KeyFormat: "passphrase"})
	b.reject("encryption_key", "upsert", EncryptionKey{UUID: " ", KeyData: fsmCorpusIdentityPassphrase})
	b.reject("encryption_key", "upsert", EncryptionKey{UUID: fsmCorpusIdentityKeyMissing, KeyData: "  "})
	b.reject("encryption_key", "delete", EncryptionKeyRemoval{UUID: fsmCorpusIdentityKeyOne})
	b.add("encryption_key", "delete", EncryptionKeyRemoval{UUID: fsmCorpusIdentityKeyOne, KeyHash: EncryptionKeyHash(fsmCorpusIdentityPassphrase)})
	b.add("encryption_key", "delete", EncryptionKeyRemoval{UUID: fsmCorpusIdentityKeyTwo, KeyHash: EncryptionKeyHash(fsmCorpusIdentityPin("raw-key-two"))})
}

func fsmCorpusIdentityNotes(b *fsmCorpusBuilder) {
	b.add("note", "create", ClusterNote{Title: "Runbook", Content: "Drain a node before a kernel upgrade."})
	b.add("note", "create", ClusterNote{Title: "Maintenance window", Content: "Saturday 02:00 UTC"})
	b.add("note", "create", ClusterNote{Title: "Scratch", Content: "temporary"})
	b.add("note", "create", ClusterNote{Title: "Old", Content: "obsolete"})
	b.add("note", "update", ClusterNote{ID: 1, Title: "Runbook", Content: "Drain a node, then enter maintenance."})
	b.reject("note", "update", ClusterNote{ID: 99, Title: "Ghost"})
	b.add("note", "create", ClusterNote{ID: 2, Title: "Maintenance window", Content: "Sunday 03:00 UTC"})
	b.add("note", "bulk_delete", noteIDs{IDs: []int{3, 4}})
	b.reject("note", "bulk_delete", noteIDs{IDs: []int{2, 99}})
	b.add("note", "delete", noteID{ID: 2})
	b.reject("note", "delete", noteID{ID: 2})
	b.add("note", "create", ClusterNote{Title: "Follow-up", Content: "Review fencing on node D."})
}

func fsmCorpusIdentitySSHIdentities(b *fsmCorpusBuilder) {
	b.add("cluster_ssh_identity", "upsert", fsmCorpusIdentitySSH(fsmCorpusNodeA, "10.0.0.10", "NodeAKeyOne"))
	b.add("cluster_ssh_identity", "upsert", ClusterSSHIdentity{
		NodeUUID: fsmCorpusNodeB, SSHHost: "10.0.0.11", PublicKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAINodeBKey",
	})
	c := fsmCorpusIdentitySSH(" "+fsmCorpusNodeC+" ", " 10.0.0.12 ", "NodeCKey")
	c.SSHUser, c.SSHPort, c.CertPin = " sylve ", 2222, strings.ToUpper(c.CertPin)
	b.add("cluster_ssh_identity", "upsert", c)
	b.add("cluster_ssh_identity", "upsert", fsmCorpusIdentitySSH(fsmCorpusNodeD, "10.0.0.13", "NodeDKey"))
	b.add("cluster_ssh_identity", "upsert", fsmCorpusIdentitySSH(fsmCorpusNodeA, "10.0.1.10", "NodeAKeyTwo"))
	b.reject("cluster_ssh_identity", "upsert", fsmCorpusIdentitySSH("  ", "10.0.0.14", "NoNode"))
	b.reject("cluster_ssh_identity", "upsert", fsmCorpusIdentitySSH(fsmCorpusNodeB, "", "NodeBKey"))
	bad := fsmCorpusIdentitySSH(fsmCorpusNodeB, "10.0.0.11", "NodeBKey")
	bad.CertPin = "deadbeef"
	b.reject("cluster_ssh_identity", "upsert", bad)
}

func fsmCorpusIdentityGuests(b *fsmCorpusBuilder) {
	claim := func(owner string, entries ...GuestIdentityEntry) GuestIdentityClaimSet {
		return GuestIdentityClaimSet{OwnerNodeID: owner, Entries: entries}
	}
	b.add("guest_identity", "claim", claim(fsmCorpusNodeA, GuestIdentityEntry{GuestKind: "vm", GuestID: 9101}, GuestIdentityEntry{GuestKind: "jail", GuestID: 9102}))
	b.add("guest_identity", "claim", claim(fsmCorpusNodeA, GuestIdentityEntry{GuestKind: "vm", GuestID: 9101}))
	b.reject("guest_identity", "claim", claim(fsmCorpusNodeB, GuestIdentityEntry{GuestKind: "vm", GuestID: 9101}))
	b.reject("guest_identity", "claim", claim(" ", GuestIdentityEntry{GuestKind: "vm", GuestID: 9103}))
	b.reject("guest_identity", "claim", claim(fsmCorpusNodeA))
	b.reject("guest_identity", "claim", claim(fsmCorpusNodeA, GuestIdentityEntry{GuestKind: "zone", GuestID: 9103}))
	b.reject("guest_identity", "claim", claim(fsmCorpusNodeA, GuestIdentityEntry{GuestKind: "vm", GuestID: GuestIdentityMaxID + 1}))
	b.reject("guest_identity", "claim", claim(fsmCorpusNodeA, GuestIdentityEntry{GuestKind: "vm", GuestID: 9103}, GuestIdentityEntry{GuestKind: "jail", GuestID: 9103}))
	b.add("guest_identity", "claim", claim(fsmCorpusNodeB, GuestIdentityEntry{GuestKind: " Container ", GuestID: 9110}, GuestIdentityEntry{GuestKind: "VM", GuestID: 9111}))
	b.add("guest_identity", "claim", claim(fsmCorpusNodeD,
		GuestIdentityEntry{GuestKind: "vm", GuestID: 9120},
		GuestIdentityEntry{GuestKind: "jail", GuestID: 9121},
		GuestIdentityEntry{GuestKind: "container", GuestID: 9122},
	))
	b.reject("guest_identity", "claim", claim(fsmCorpusNodeB, GuestIdentityEntry{GuestKind: "vm", GuestID: 9112}, GuestIdentityEntry{GuestKind: "vm", GuestID: 9120}))

	b.add("guest_identity", "move", GuestIdentityMoveOwner{GuestKind: "vm", GuestID: 9111, OldOwnerNodeID: fsmCorpusNodeB, NewOwnerNodeID: fsmCorpusNodeC})
	b.add("guest_identity", "move", GuestIdentityMoveOwner{GuestKind: "vm", GuestID: 9111, OldOwnerNodeID: fsmCorpusNodeB, NewOwnerNodeID: fsmCorpusNodeC})
	b.reject("guest_identity", "move", GuestIdentityMoveOwner{GuestKind: "vm", GuestID: 9111, OldOwnerNodeID: fsmCorpusNodeA, NewOwnerNodeID: fsmCorpusNodeB})
	b.reject("guest_identity", "move", GuestIdentityMoveOwner{GuestKind: "vm", GuestID: 9131, NewOwnerNodeID: fsmCorpusNodeD})
	b.add("guest_identity", "move", GuestIdentityMoveOwner{GuestKind: "container", GuestID: 9130, OldOwnerNodeID: fsmCorpusNodeB, NewOwnerNodeID: fsmCorpusNodeD})

	b.add("guest_identity", "release", claim(fsmCorpusNodeA, GuestIdentityEntry{GuestKind: "jail", GuestID: 9102}))
	b.add("guest_identity", "release", claim(fsmCorpusNodeB, GuestIdentityEntry{GuestKind: "vm", GuestID: 9101}))
	b.reject("guest_identity", "release", claim(fsmCorpusNodeA))
	b.add("guest_identity", "release", claim(fsmCorpusNodeB, GuestIdentityEntry{GuestKind: "container", GuestID: 9110}))
	b.add("guest_identity", "release", claim(fsmCorpusNodeC, GuestIdentityEntry{GuestKind: "vm", GuestID: 9111}))
}

func fsmCorpusIdentityMaintenance(b *fsmCorpusBuilder) {
	long := strings.Repeat("x", nodeMaintenanceTextMaxBytes+1)
	stay := false
	b.add("node_maintenance", "enter", NodeMaintenance{
		NodeID: " " + fsmCorpusNodeC + " ", State: NodeMaintenanceEntering, Reason: " kernel upgrade ",
		RequestedBy: "alicia@sylve", OperationUUID: "a0a0a0a0-0000-4000-8000-0000000000a1", ExitAfterBoot: true, BootID: "boot-c-1",
	})
	b.reject("node_maintenance", "enter", NodeMaintenance{NodeID: fsmCorpusNodeC, State: NodeMaintenanceActive})
	b.reject("node_maintenance", "enter", NodeMaintenance{NodeID: fsmCorpusNodeB, State: "paused"})
	b.reject("node_maintenance", "enter", NodeMaintenance{NodeID: fsmCorpusNodeB, State: NodeMaintenanceActive, Reason: long})
	b.add("node_maintenance", "set_state", NodeMaintenanceStateUpdate{NodeID: fsmCorpusNodeC, State: NodeMaintenanceActive, BootID: "boot-c-2"})
	b.reject("node_maintenance", "set_state", NodeMaintenanceStateUpdate{NodeID: fsmCorpusNodeC, State: "draining"})
	b.reject("node_maintenance", "set_state", NodeMaintenanceStateUpdate{NodeID: fsmCorpusNodeB, State: NodeMaintenanceActive})
	b.reject("node_maintenance", "set_state", NodeMaintenanceStateUpdate{NodeID: fsmCorpusNodeC, State: NodeMaintenanceActive, OperationUUID: long})
	b.add("node_maintenance", "set_state", NodeMaintenanceStateUpdate{
		NodeID: fsmCorpusNodeC, State: NodeMaintenanceEntering, Reason: " re-drain ", RequestedBy: "bob@sylve", ExitAfterBoot: &stay,
	})
	b.add("node_maintenance", "exit", NodeMaintenanceExit{NodeID: fsmCorpusNodeC})
	b.reject("node_maintenance", "exit", NodeMaintenanceExit{NodeID: fsmCorpusNodeC})
	b.add("node_maintenance", "enter", NodeMaintenance{
		NodeID: fsmCorpusNodeD, State: NodeMaintenanceActive, Reason: "decommission",
		RequestedBy: "alicia@sylve", OperationUUID: "a0a0a0a0-0000-4000-8000-0000000000a2",
	})
}

func fsmCorpusIdentityFence(b *fsmCorpusBuilder) {
	d := fsmCorpusNodeD
	b.reject("cluster_node_fence", "set", NodeFence{NodeID: d, Mode: NodeFenceModeSoftware, State: "sleeping", Generation: 1})
	b.reject("cluster_node_fence", "set", NodeFence{NodeID: d, Mode: NodeFenceModeNone, State: NodeFenceStateArmed, EffectiveMs: 17000, Generation: 1})
	b.reject("cluster_node_fence", "set", NodeFence{NodeID: d, Mode: NodeFenceModeSoftware, State: NodeFenceStateStandby, EffectiveMs: nodeFenceMaxEffective + 1, Generation: 1})
	b.add("cluster_node_fence", "set", NodeFence{NodeID: d, Mode: NodeFenceModeNone, State: NodeFenceStateUnavailable, Reason: " no watchdog loaded ", Generation: 1})
	b.add("cluster_node_fence", "set", NodeFence{
		NodeID: d, Mode: " " + NodeFenceModeSoftware + " ", State: " " + NodeFenceStateStandby + " ", Drivers: " ichwd ",
		EffectiveMs: 17000, Kernel: " 16.0-CURRENT ", Generation: 2,
	})
	b.add("cluster_node_fence", "set", NodeFence{NodeID: d, Mode: NodeFenceModeSoftware, State: NodeFenceStateArmed, Drivers: "ichwd", EffectiveMs: 17000, Kernel: "16.0-CURRENT", Generation: 3})
	b.reject("cluster_node_fence", "set", NodeFence{NodeID: d, Mode: NodeFenceModeSoftware, State: NodeFenceStateDisarming, Drivers: "ichwd", EffectiveMs: 17000, Generation: 3})
	b.reject("cluster_node_fence", "set", NodeFence{NodeID: d, Mode: NodeFenceModeSoftware, State: NodeFenceStateStandby, Drivers: "ichwd", EffectiveMs: 17000, Generation: 2})
	b.add("cluster_node_fence", "set", NodeFence{NodeID: d, Mode: NodeFenceModeHardware, State: NodeFenceStateArmed, Drivers: "ipmi", EffectiveMs: 30000, Kernel: "16.0-CURRENT", Generation: 5})
}

func fsmCorpusMembership(b *fsmCorpusBuilder) {
	b.reject("cluster_member", "forget", ClusterMemberRemoval{NodeID: " "})
	b.add("cluster_member", "forget", ClusterMemberRemoval{NodeID: fsmCorpusNodeD})
	b.add("guest_identity", "claim", GuestIdentityClaimSet{OwnerNodeID: fsmCorpusNodeD, Entries: []GuestIdentityEntry{{GuestKind: "vm", GuestID: 9140}}})
	b.add("cluster_ssh_identity", "upsert", fsmCorpusIdentitySSH(fsmCorpusNodeD, "10.0.0.13", "NodeDKey"))
	b.add("cluster_node_fence", "set", NodeFence{NodeID: fsmCorpusNodeD, Mode: NodeFenceModeSoftware, State: NodeFenceStateStandby, EffectiveMs: 17000, Generation: 1})
	b.reject("cluster_member", "remove", ClusterMemberRemoval{NodeID: strings.Repeat("d", guestIdentityMaxNodeIDBytes+1)})
	b.add("cluster_member", "remove", ClusterMemberRemoval{NodeID: fsmCorpusNodeD})
	b.add("cluster_member", "remove", ClusterMemberRemoval{NodeID: fsmCorpusNodeD})
}

func fsmCorpusRealmSessions(b *fsmCorpusBuilder) {
	staff := AuthRealm{
		Name: "staff", Label: "Staff", Issuer: "https://idp.example.org/realms/staff", ClientID: "sylve-staff",
		Scopes: "openid", UsernameClaim: "preferred_username", AutoCreate: true, Enabled: true, SessionHours: 8,
	}
	b.add("auth_realm", "set", AuthRealmSet{AuthRealm: staff})
	b.add("oidc_user", "login", OIDCUser{Realm: "staff", Username: "grace", Subject: "sub-grace", IssuedAt: b.at().Unix()})
	b.add("auth_realm", "end_sessions", AuthRealm{Name: "staff"})
	staff.Enabled = false
	b.add("auth_realm", "set", AuthRealmSet{AuthRealm: staff})
	b.add("auth_realm", "end_sessions", AuthRealm{Name: "staff"})
	b.add("auth_realm", "end_sessions", AuthRealm{Name: "nowhere"})
	b.reject("auth_realm", "end_sessions", AuthRealm{})
}
