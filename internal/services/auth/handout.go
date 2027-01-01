// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package auth

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
)

type aclState struct {
	grants []clusterModels.ACLGrant
	groups map[string][]string
	roles  map[string][]string
	realms map[string]clusterModels.AuthRealm
	users  []clusterModels.OIDCUser
}

func (s *Service) loadACLState() (*aclState, error) {
	state := &aclState{groups: map[string][]string{}, roles: map[string][]string{}, realms: map[string]clusterModels.AuthRealm{}}
	if err := s.DB.Order("id").Find(&state.grants).Error; err != nil {
		return nil, fmt.Errorf("failed_to_load_grants: %w", err)
	}
	var groups []clusterModels.ACLGroup
	if err := s.DB.Find(&groups).Error; err != nil {
		return nil, fmt.Errorf("failed_to_load_groups: %w", err)
	}
	for _, group := range groups {
		state.groups[group.Name] = group.Members
	}
	var roles []clusterModels.ACLRole
	if err := s.DB.Find(&roles).Error; err != nil {
		return nil, fmt.Errorf("failed_to_load_roles: %w", err)
	}
	for _, role := range roles {
		state.roles[role.Name] = role.Privileges
	}
	var realms []clusterModels.AuthRealm
	if err := s.DB.Find(&realms).Error; err != nil {
		return nil, fmt.Errorf("failed_to_load_realms: %w", err)
	}
	for _, realm := range realms {
		state.realms[realm.Name] = realm
	}
	if err := s.DB.Find(&state.users).Error; err != nil {
		return nil, fmt.Errorf("failed_to_load_realm_users: %w", err)
	}
	return state, nil
}

func (a *aclState) clone() *aclState {
	return &aclState{
		grants: slices.Clone(a.grants), groups: maps.Clone(a.groups), roles: maps.Clone(a.roles),
		realms: maps.Clone(a.realms), users: a.users,
	}
}

func (a *aclState) privileges(roles []string) map[string]bool {
	held := map[string]bool{}
	for _, role := range roles {
		privileges, builtin := BuiltinRoles[role]
		if !builtin {
			privileges = a.roles[role]
		}
		for _, privilege := range privileges {
			held[privilege] = true
		}
	}
	return held
}

func (a *aclState) mapped(realm string, claims []string) []string {
	var names []string
	for _, mapping := range a.realms[realm].GroupMappings {
		if _, exists := a.groups[mapping.Group]; exists && providerGroupIn(claims, mapping.Claim) {
			names = append(names, mapping.Group)
		}
	}
	return names
}

func (s *Service) MappedGroups() (map[string][]string, error) {
	state, err := s.loadACLState()
	if err != nil {
		return nil, err
	}
	mapped := map[string][]string{}
	for _, user := range state.users {
		if groups := state.mapped(user.Realm, user.Groups); len(groups) > 0 {
			mapped[user.Principal()] = slices.Compact(slices.Sorted(slices.Values(groups)))
		}
	}
	return mapped, nil
}

func (a *aclState) memberships(subject string) []string {
	var names []string
	for name, members := range a.groups {
		if slices.Contains(members, subject) {
			names = append(names, name)
		}
	}
	name, realm := splitSubject(subject)
	if realm == RealmPAM || realm == RealmSylve {
		return names
	}
	for _, user := range a.users {
		if user.Realm == realm && user.Username == name {
			names = append(names, a.mapped(realm, user.Groups)...)
		}
	}
	return names
}

func (a *aclState) grantsTo(groups ...string) []clusterModels.ACLGrant {
	var grants []clusterModels.ACLGrant
	for _, grant := range a.grants {
		if grant.SubjectType == clusterModels.ACLSubjectGroup && slices.Contains(groups, grant.Subject) {
			grants = append(grants, grant)
		}
	}
	return grants
}

func (a *aclState) grantsOf(subject string) []clusterModels.ACLGrant {
	groups := a.memberships(subject)
	var grants []clusterModels.ACLGrant
	for _, grant := range a.grants {
		if grant.SubjectType == clusterModels.ACLSubjectUser && grant.Subject == subject ||
			grant.SubjectType == clusterModels.ACLSubjectGroup && slices.Contains(groups, grant.Subject) {
			grants = append(grants, grant)
		}
	}
	return grants
}

type holding func(*aclState) []clusterModels.ACLGrant

func holdings(states ...*aclState) []holding {
	subjects, groups, links := map[string]bool{}, map[string]bool{}, map[[2]string]bool{}
	for _, state := range states {
		for _, grant := range state.grants {
			if grant.SubjectType == clusterModels.ACLSubjectUser {
				subjects[grant.Subject] = true
			}
		}
		for name, members := range state.groups {
			groups[name] = true
			for _, member := range members {
				subjects[member] = true
			}
		}
		for _, user := range state.users {
			subjects[user.Principal()] = true
		}
		for name, realm := range state.realms {
			for _, mapping := range realm.GroupMappings {
				links[[2]string{name, mapping.Claim}] = true
			}
		}
	}
	var list []holding
	for _, subject := range slices.Sorted(maps.Keys(subjects)) {
		list = append(list, func(a *aclState) []clusterModels.ACLGrant { return a.grantsOf(subject) })
	}
	for _, group := range slices.Sorted(maps.Keys(groups)) {
		list = append(list, func(a *aclState) []clusterModels.ACLGrant { return a.grantsTo(group) })
	}
	for _, link := range slices.SortedFunc(maps.Keys(links), func(x, y [2]string) int {
		return strings.Compare(x[0]+"\x00"+x[1], y[0]+"\x00"+y[1])
	}) {
		list = append(list, func(a *aclState) []clusterModels.ACLGrant {
			return a.grantsTo(a.mapped(link[0], []string{link[1]})...)
		})
	}
	return list
}

func samplePaths(sets ...[]clusterModels.ACLGrant) []string {
	bases := map[string]bool{"/": true}
	for _, set := range sets {
		for _, grant := range set {
			bases[grant.Path] = true
		}
	}
	var paths []string
	for _, base := range slices.Sorted(maps.Keys(bases)) {
		paths = append(paths, base)
		if base == "/" || strings.Count(base, "/") == 1 && base != "/access" {
			paths = append(paths, strings.TrimSuffix(base, "/")+"/*")
		}
	}
	return paths
}

func (s *Service) handsOut(editor Principal, change func(before, after *aclState) []string) (path, privilege string, err error) {
	if editor.Superuser || !s.RBACActive() {
		return "", "", nil
	}
	before, err := s.loadACLState()
	if err != nil {
		return "", "", err
	}
	after := before.clone()
	fresh := change(before, after)
	own := before.grantsOf(editor.Subject())
	unchanged := func(was, now []clusterModels.ACLGrant) bool {
		return slices.EqualFunc(was, now, func(x, y clusterModels.ACLGrant) bool {
			return x == y && slices.Equal(before.roles[x.Role], after.roles[x.Role])
		})
	}
	gained := func(was, now []clusterModels.ACLGrant) (string, string) {
		for _, at := range samplePaths(was, now, own) {
			had := before.privileges(rolesOn(was, at))
			gets := after.privileges(rolesOn(now, at))
			holds := before.privileges(rolesOn(own, at))
			for _, privilege := range Privileges {
				if gets[privilege] && !had[privilege] && !holds[privilege] {
					return at, privilege
				}
			}
		}
		return "", ""
	}
	for _, subject := range fresh {
		if path, privilege := gained(nil, after.grantsOf(subject)); path != "" {
			return path, privilege, nil
		}
	}
	for _, holds := range holdings(before, after) {
		was, now := holds(before), holds(after)
		if unchanged(was, now) {
			continue
		}
		if path, privilege := gained(was, now); path != "" {
			return path, privilege, nil
		}
	}
	return "", "", nil
}

func sameGrant(x, y clusterModels.ACLGrant) bool {
	return x.Path == y.Path && x.SubjectType == y.SubjectType && x.Subject == y.Subject && x.Role == y.Role
}

func (s *Service) HandsOutGrant(editor Principal, grant clusterModels.ACLGrant, setting bool) (string, string, error) {
	if onlyPropagates(grant.Path) {
		grant.Propagate = true
	}
	return s.handsOut(editor, func(_, after *aclState) []string {
		index := slices.IndexFunc(after.grants, func(g clusterModels.ACLGrant) bool { return sameGrant(g, grant) })
		switch {
		case !setting && index >= 0:
			after.grants = slices.Delete(after.grants, index, index+1)
		case setting && index >= 0:
			after.grants[index].Propagate = grant.Propagate
		case setting:
			grant.ID = 0
			after.grants = append(after.grants, grant)
		}
		return nil
	})
}

func (s *Service) HandsOutRole(editor Principal, name string, privileges []string) (string, string, error) {
	return s.handsOut(editor, func(_, after *aclState) []string {
		if privileges != nil {
			after.roles[name] = privileges
			return nil
		}
		delete(after.roles, name)
		after.grants = slices.DeleteFunc(after.grants, func(g clusterModels.ACLGrant) bool { return g.Role == name })
		return nil
	})
}

func (s *Service) HandsOutGroup(editor Principal, name string, members []string) (string, string, error) {
	return s.handsOut(editor, func(_, after *aclState) []string {
		if members != nil {
			after.groups[name] = members
			return nil
		}
		delete(after.groups, name)
		after.grants = slices.DeleteFunc(after.grants, func(g clusterModels.ACLGrant) bool {
			return g.SubjectType == clusterModels.ACLSubjectGroup && g.Subject == name
		})
		for realmName, realm := range after.realms {
			realm.GroupMappings = slices.DeleteFunc(slices.Clone(realm.GroupMappings), func(m clusterModels.OIDCGroupMapping) bool {
				return m.Group == name
			})
			after.realms[realmName] = realm
		}
		return nil
	})
}

func (s *Service) HandsOutRealm(editor Principal, realm clusterModels.AuthRealm) (string, string, error) {
	return s.handsOut(editor, func(before, after *aclState) []string {
		current, exists := before.realms[realm.Name]
		after.realms[realm.Name] = realm
		if !exists || current.UsernameClaim == realm.UsernameClaim && !domainsWidened(current.HostedDomains, realm.HostedDomains) {
			return nil
		}
		var unbound []string
		for _, user := range before.users {
			if user.Realm == realm.Name && user.Subject == "" {
				unbound = append(unbound, user.Principal())
			}
		}
		return unbound
	})
}

func domainsWidened(from, to string) bool {
	was, now := strings.Fields(strings.ToLower(from)), strings.Fields(strings.ToLower(to))
	if len(now) == 0 || len(was) == 0 {
		return len(now) == 0 && len(was) > 0
	}
	return slices.ContainsFunc(now, func(domain string) bool { return !slices.Contains(was, domain) })
}
