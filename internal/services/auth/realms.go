// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package auth

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/pkg/utils"
	"gorm.io/gorm"
)

type LoginRealm struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	Default bool   `json:"default"`
}

type RealmDiscovery struct {
	AuthorizationEndpoint string   `json:"authorizationEndpoint"`
	TokenEndpoint         string   `json:"tokenEndpoint"`
	UserInfoEndpoint      string   `json:"userInfoEndpoint"`
	ScopesSupported       []string `json:"scopesSupported"`
	ClaimsSupported       []string `json:"claimsSupported"`
	ACRValuesSupported    []string `json:"acrValuesSupported"`
}

var realmValidationErrors = []string{
	"invalid_realm_name", "invalid_issuer", "invalid_client_id", "scopes_need_openid", "invalid_username_claim",
	"invalid_session_hours", "invalid_ca_cert", "invalid_group_mapping", "unknown_group", "auth_realm_issuer_fixed",
	"unknown_realm", "invalid_username", "username_already_exists", "invalid_hosted_domain",
	"invalid_label", "invalid_scopes", "invalid_groups_claim", "invalid_prompt", "invalid_acr_values",
	"group_mappings_need_claim", "invalid_full_name", "invalid_email_format", "invalid_notes",
	"default_needs_enabled",
}

const (
	realmTextMax    = 256
	realmListMax    = 1024
	realmNotesMax   = 4096
	realmCACertMax  = 65536
	realmMappingMax = 256
)

func validPrompt(prompt string) bool {
	values := strings.Fields(prompt)
	return slices.Equal(values, []string{"none"}) || !slices.ContainsFunc(values, func(value string) bool {
		return value != "login" && value != "consent" && value != "select_account"
	})
}

func validRealmFields(realm *clusterModels.AuthRealm) error {
	switch {
	case utf8.RuneCountInString(realm.Label) > 64:
		return fmt.Errorf("invalid_label")
	case len(realm.Scopes) > realmListMax:
		return fmt.Errorf("invalid_scopes")
	case len(realm.UsernameClaim) > 128:
		return fmt.Errorf("invalid_username_claim")
	case len(realm.GroupsClaim) > 128:
		return fmt.Errorf("invalid_groups_claim")
	case !validPrompt(realm.Prompt):
		return fmt.Errorf("invalid_prompt")
	case len(realm.ACRValues) > realmListMax:
		return fmt.Errorf("invalid_acr_values")
	case len(realm.CACert) > realmCACertMax:
		return fmt.Errorf("invalid_ca_cert")
	case len(realm.GroupMappings) > realmMappingMax:
		return fmt.Errorf("invalid_group_mapping")
	case len(realm.GroupMappings) > 0 && strings.TrimSpace(realm.GroupsClaim) == "":
		return fmt.Errorf("group_mappings_need_claim")
	}
	realm.Prompt = strings.Join(strings.Fields(realm.Prompt), " ")
	seen := map[clusterModels.OIDCGroupMapping]bool{}
	for _, mapping := range realm.GroupMappings {
		if mapping.Claim == "" || mapping.Group == "" || len(mapping.Claim) > realmTextMax || seen[mapping] {
			return fmt.Errorf("invalid_group_mapping")
		}
		seen[mapping] = true
	}
	return nil
}

var domainPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func IsRealmValidationError(err error) bool {
	return slices.Contains(realmValidationErrors, err.Error())
}

func (s *Service) LoginRealms() ([]LoginRealm, error) {
	var realms []clusterModels.AuthRealm
	if err := s.DB.Where("enabled").Order("name").Find(&realms).Error; err != nil {
		return nil, fmt.Errorf("failed_to_list_realms: %w", err)
	}
	list := make([]LoginRealm, 0, len(realms))
	for _, realm := range realms {
		list = append(list, LoginRealm{Name: realm.Name, Label: realm.Label, Default: realm.IsDefault})
	}
	return list, nil
}

func (s *Service) ListRealms() ([]clusterModels.AuthRealm, error) {
	realms := []clusterModels.AuthRealm{}
	if err := s.DB.Order("name").Find(&realms).Error; err != nil {
		return nil, fmt.Errorf("failed_to_list_realms: %w", err)
	}
	for i := range realms {
		realms[i].HasSecret = realms[i].ClientSecret != ""
	}
	return realms, nil
}

func validIssuer(issuer string) bool {
	u, err := url.Parse(issuer)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

func (s *Service) SetRealm(ctx context.Context, set clusterModels.AuthRealmSet) error {
	realm := &set.AuthRealm
	switch {
	case !validRealmName(realm.Name):
		return fmt.Errorf("invalid_realm_name")
	case !validIssuer(realm.Issuer):
		return fmt.Errorf("invalid_issuer")
	case strings.TrimSpace(realm.ClientID) == "":
		return fmt.Errorf("invalid_client_id")
	case !slices.Contains(strings.Fields(realm.Scopes), "openid"):
		return fmt.Errorf("scopes_need_openid")
	case strings.TrimSpace(realm.UsernameClaim) == "":
		return fmt.Errorf("invalid_username_claim")
	case realm.SessionHours < 1 || realm.SessionHours > 168:
		return fmt.Errorf("invalid_session_hours")
	}
	if err := validRealmFields(realm); err != nil {
		return err
	}
	if !realm.Enabled {
		realm.IsDefault = false
	}
	domains := strings.Fields(strings.ToLower(realm.HostedDomains))
	if slices.ContainsFunc(domains, func(domain string) bool { return !domainPattern.MatchString(domain) }) {
		return fmt.Errorf("invalid_hosted_domain")
	}
	realm.HostedDomains = strings.Join(domains, " ")
	if realm.CACert != "" {
		if _, err := oidcHTTPClient(realm.CACert); err != nil {
			return err
		}
	}
	for _, mapping := range realm.GroupMappings {
		var count int64
		if err := s.DB.Model(&clusterModels.ACLGroup{}).Where("name = ?", mapping.Group).Count(&count).Error; err != nil {
			return fmt.Errorf("failed_to_load_groups: %w", err)
		}
		if count == 0 {
			return fmt.Errorf("unknown_group")
		}
	}
	if strings.TrimSpace(realm.Label) == "" {
		realm.Label = realm.Name
	}
	var current clusterModels.AuthRealm
	err := s.DB.Where("name = ?", realm.Name).First(&current).Error
	if err == nil && (current.Issuer != realm.Issuer || current.ClientID != realm.ClientID) {
		return fmt.Errorf("auth_realm_issuer_fixed")
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("failed_to_load_realm: %w", err)
	}
	if err := s.propose(ctx, "auth_realm", "set", set); err != nil {
		return err
	}
	if current.Enabled && !realm.Enabled {
		return s.endRealmSessions(ctx, realm.Name)
	}
	return nil
}

func (s *Service) SetRealmState(ctx context.Context, set clusterModels.AuthRealmSet) error {
	var current clusterModels.AuthRealm
	if err := s.DB.Where("name = ?", set.Name).First(&current).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("unknown_realm")
	} else if err != nil {
		return fmt.Errorf("failed_to_load_realm: %w", err)
	}
	next := current
	next.Enabled, next.IsDefault = set.Enabled, set.IsDefault && set.Enabled
	if err := s.propose(ctx, "auth_realm", "set", clusterModels.AuthRealmSet{AuthRealm: next}); err != nil {
		return err
	}
	if current.Enabled && !next.Enabled {
		return s.endRealmSessions(ctx, next.Name)
	}
	return nil
}

var ErrRealmSessionsNotEnded = errors.New("realm_sessions_not_ended")

func (s *Service) endRealmSessions(ctx context.Context, name string) error {
	if err := s.propose(ctx, "auth_realm", "end_sessions", clusterModels.AuthRealm{Name: name}); err != nil {
		logger.L.Warn().Err(err).Str("realm", name).Msg("realm_sessions_not_ended")
		return ErrRealmSessionsNotEnded
	}
	return nil
}

func (s *Service) CreateRealm(ctx context.Context, set clusterModels.AuthRealmSet) error {
	var count int64
	if err := s.DB.Model(&clusterModels.AuthRealm{}).Where("name = ?", set.Name).Count(&count).Error; err != nil {
		return fmt.Errorf("failed_to_load_realm: %w", err)
	}
	if count > 0 {
		return fmt.Errorf("realm_exists")
	}
	return s.SetRealm(ctx, set)
}

func (s *Service) RealmWithState(name string, enabled, isDefault *bool) (clusterModels.AuthRealm, error) {
	var realm clusterModels.AuthRealm
	if err := s.DB.Where("name = ?", name).First(&realm).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return realm, fmt.Errorf("unknown_realm")
	} else if err != nil {
		return realm, fmt.Errorf("failed_to_load_realm: %w", err)
	}
	if enabled != nil {
		realm.Enabled = *enabled
	}
	if isDefault != nil {
		realm.IsDefault = *isDefault
	}
	if isDefault != nil && *isDefault && !realm.Enabled {
		return realm, fmt.Errorf("default_needs_enabled")
	}
	if !realm.Enabled {
		realm.IsDefault = false
	}
	return realm, nil
}

func (s *Service) DeleteRealm(ctx context.Context, name string) error {
	return s.propose(ctx, "auth_realm", "delete", clusterModels.AuthRealm{Name: name})
}

// A client secret can't be checked here, only by a real sign-in.
func (s *Service) DiscoverRealm(ctx context.Context, issuer, caCert string) (RealmDiscovery, error) {
	if !validIssuer(issuer) {
		return RealmDiscovery{}, fmt.Errorf("invalid_issuer")
	}
	provider, err := discoverProvider(ctx, issuer, caCert)
	if err != nil {
		return RealmDiscovery{}, err
	}
	var document struct {
		Scopes []string `json:"scopes_supported"`
		Claims []string `json:"claims_supported"`
		ACRs   []string `json:"acr_values_supported"`
	}
	if err := provider.provider.Claims(&document); err != nil {
		return RealmDiscovery{}, fmt.Errorf("oidc_provider_unavailable: %w", err)
	}
	endpoint := provider.provider.Endpoint()
	return RealmDiscovery{
		AuthorizationEndpoint: endpoint.AuthURL, TokenEndpoint: endpoint.TokenURL,
		UserInfoEndpoint: provider.provider.UserInfoEndpoint(), ScopesSupported: document.Scopes,
		ClaimsSupported: document.Claims, ACRValuesSupported: document.ACRs,
	}, nil
}

// The first login whose username claim names them binds their subject.
func (s *Service) CreateRealmUser(ctx context.Context, user clusterModels.OIDCUser) error {
	user.Username = strings.ToLower(strings.TrimSpace(user.Username))
	switch {
	case !externalNamePattern.MatchString(user.Username):
		return fmt.Errorf("invalid_username")
	case len(user.FullName) > realmTextMax:
		return fmt.Errorf("invalid_full_name")
	case user.Email != "" && (len(user.Email) > realmTextMax || !utils.IsValidEmail(user.Email)):
		return fmt.Errorf("invalid_email_format")
	case len(user.Notes) > realmNotesMax:
		return fmt.Errorf("invalid_notes")
	}
	var count int64
	if err := s.DB.Model(&clusterModels.AuthRealm{}).Where("name = ?", user.Realm).Count(&count).Error; err != nil {
		return fmt.Errorf("failed_to_load_realm: %w", err)
	}
	if count == 0 {
		return fmt.Errorf("unknown_realm")
	}
	if err := s.DB.Model(&clusterModels.OIDCUser{}).Where("realm = ? AND username = ?", user.Realm, user.Username).Count(&count).Error; err != nil {
		return fmt.Errorf("failed_to_check_username: %w", err)
	}
	if count > 0 {
		return fmt.Errorf("username_already_exists")
	}
	return s.propose(ctx, "oidc_user", "create", clusterModels.OIDCUser{
		Realm: user.Realm, Username: user.Username, FullName: user.FullName, Email: user.Email, Notes: user.Notes,
	})
}
