// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package auth

import (
	"testing"

	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/testutil"
)

func TestChangesOnlyHandOutWhatTheEditorHolds(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.Migrations{}, &clusterModels.ACLGrant{}, &clusterModels.ACLRole{},
		&clusterModels.ACLGroup{}, &clusterModels.AuthRealm{}, &clusterModels.OIDCUser{})
	service := &Service{DB: db}
	grant := func(path, subjectType, subject, role string, propagate bool) *clusterModels.ACLGrant {
		return &clusterModels.ACLGrant{Path: path, SubjectType: subjectType, Subject: subject, Role: role, Propagate: propagate}
	}
	user, group := clusterModels.ACLSubjectUser, clusterModels.ACLSubjectGroup
	corp := clusterModels.AuthRealm{Name: "corp", Issuer: "https://idp.example", ClientID: "sylve", UsernameClaim: "preferred_username",
		GroupsClaim: "groups", HostedDomains: "example.com", GroupMappings: []clusterModels.OIDCGroupMapping{}}
	for _, record := range []any{
		&models.Migrations{Name: adminGrantsMigration},
		&clusterModels.ACLRole{Name: "Delegator", Privileges: []string{PermissionsModify, GuestAudit}},
		&clusterModels.ACLRole{Name: "Viewer", Privileges: []string{GuestAudit}},
		grant("/vm", user, "dave@sylve", "Delegator", true),
		grant("/vm/5", user, "dave@sylve", RoleNoAccess, true),
		grant("/vm", user, "erin@sylve", "GuestUser", true),
		grant("/vm/127", user, "erin@sylve", RoleNoAccess, true),
		&clusterModels.ACLGroup{Name: "admins", Members: []string{}},
		grant("/", group, "admins", RoleAdministrator, true),
		&clusterModels.ACLGroup{Name: "viewers", Members: []string{}},
		grant("/vm", group, "viewers", "Viewer", true),
		&clusterModels.ACLGroup{Name: "helpers", Members: []string{}},
		grant("/vm/127", group, "helpers", "Viewer", false),
		&corp,
		&clusterModels.OIDCUser{Realm: "corp", Username: "alice", Subject: "sub-alice", Groups: []string{"staff"}},
		&clusterModels.OIDCUser{Realm: "corp", Username: "bob", Groups: []string{}},
		grant("/", user, "bob@corp", RoleAdministrator, true),
		&clusterModels.ACLRole{Name: "NodeDelegator", Privileges: []string{PermissionsModify, GuestAudit}},
		grant("/nodes", user, "gina@sylve", "NodeDelegator", true),
		grant("/nodes/node-b", user, "gina@sylve", RoleNoAccess, true),
	} {
		if err := db.Create(record).Error; err != nil {
			t.Fatal(err)
		}
	}
	dave := Principal{Username: "dave", Realm: RealmSylve}
	realm := func(change func(*clusterModels.AuthRealm)) clusterModels.AuthRealm {
		copied := corp
		change(&copied)
		return copied
	}
	link := func(claim, group string) func(*clusterModels.AuthRealm) {
		return func(r *clusterModels.AuthRealm) {
			r.GroupMappings = []clusterModels.OIDCGroupMapping{{Claim: claim, Group: group}}
		}
	}

	for _, tt := range []struct {
		name            string
		check           func() (string, string, error)
		path, privilege string
	}{
		{"a grant within what he holds", func() (string, string, error) {
			return service.HandsOutGrant(dave, *grant("/vm/127", user, "frank@sylve", "Viewer", false), true)
		}, "", ""},
		{"a propagated grant reaching a VM he can't see", func() (string, string, error) {
			return service.HandsOutGrant(dave, *grant("/vm", user, "frank@sylve", "Viewer", true), true)
		}, "/vm/5", GuestAudit},
		{"a role with privileges he lacks", func() (string, string, error) {
			return service.HandsOutGrant(dave, *grant("/vm/127", user, "frank@sylve", "GuestUser", false), true)
		}, "/vm/127", GuestPowerMgmt},
		{"removing a grant that held someone back", func() (string, string, error) {
			return service.HandsOutGrant(dave, *grant("/vm/127", user, "erin@sylve", RoleNoAccess, true), false)
		}, "/vm/127", GuestPowerMgmt},
		{"a grant on all nodes sent as not applying below", func() (string, string, error) {
			gina := Principal{Username: "gina", Realm: RealmSylve}
			return service.HandsOutGrant(gina, *grant("/nodes", user, "frank@sylve", "Viewer", false), true)
		}, "/nodes/node-b", GuestAudit},
		{"taking access away", func() (string, string, error) {
			return service.HandsOutGrant(dave, *grant("/vm", user, "frank@sylve", RoleNoAccess, true), true)
		}, "", ""},
		{"a privilege added to a role a group holds", func() (string, string, error) {
			return service.HandsOutRole(dave, "Viewer", []string{GuestAudit, GuestConsole})
		}, "/vm/127", GuestConsole},
		{"a privilege added to his own role", func() (string, string, error) {
			return service.HandsOutRole(dave, "Delegator", []string{PermissionsModify, GuestAudit, SysModify})
		}, "/vm", SysModify},
		{"a role nobody holds", func() (string, string, error) {
			return service.HandsOutRole(dave, "Fresh", []string{SysModify})
		}, "", ""},
		{"deleting a role", func() (string, string, error) {
			return service.HandsOutRole(dave, "Viewer", nil)
		}, "", ""},
		{"joining an admin group", func() (string, string, error) {
			return service.HandsOutGroup(dave, "admins", []string{"dave@sylve"})
		}, "/", GuestAudit},
		{"adding someone to a group within what he holds", func() (string, string, error) {
			return service.HandsOutGroup(dave, "helpers", []string{"frank@sylve"})
		}, "", ""},
		{"a realm link to an admin group", func() (string, string, error) {
			return service.HandsOutRealm(dave, realm(link("staff", "admins")))
		}, "/", GuestAudit},
		{"a realm link within what he holds", func() (string, string, error) {
			return service.HandsOutRealm(dave, realm(link("staff", "helpers")))
		}, "", ""},
		{"a new username claim with an unbound admin waiting", func() (string, string, error) {
			return service.HandsOutRealm(dave, realm(func(r *clusterModels.AuthRealm) { r.UsernameClaim = "email" }))
		}, "/", GuestAudit},
		{"more hosted domains with an unbound admin waiting", func() (string, string, error) {
			return service.HandsOutRealm(dave, realm(func(r *clusterModels.AuthRealm) { r.HostedDomains = "example.com example.org" }))
		}, "/", GuestAudit},
		{"dropping the hosted domains", func() (string, string, error) {
			return service.HandsOutRealm(dave, realm(func(r *clusterModels.AuthRealm) { r.HostedDomains = "" }))
		}, "/", GuestAudit},
		{"a new label with an unbound admin waiting", func() (string, string, error) {
			return service.HandsOutRealm(dave, realm(func(r *clusterModels.AuthRealm) { r.Label = "Corp" }))
		}, "", ""},
		{"a superuser", func() (string, string, error) {
			return service.HandsOutGroup(Principal{Username: "admin", Realm: RealmSylve, Superuser: true}, "admins", []string{"dave@sylve"})
		}, "", ""},
	} {
		path, privilege, err := tt.check()
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if path != tt.path || privilege != tt.privilege {
			t.Errorf("%s: %q %q, want %q %q", tt.name, path, privilege, tt.path, tt.privilege)
		}
	}
}

func TestDomainsWidened(t *testing.T) {
	for _, tt := range []struct {
		from, to string
		want     bool
	}{
		{"example.com", "example.com", false},
		{"example.com example.org", "EXAMPLE.com", false},
		{"example.com", "example.com example.org", true},
		{"example.com", "", true},
		{"", "example.com", false},
		{"", "", false},
	} {
		if got := domainsWidened(tt.from, tt.to); got != tt.want {
			t.Errorf("%q -> %q: %v, want %v", tt.from, tt.to, got, tt.want)
		}
	}
}
