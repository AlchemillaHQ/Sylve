// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package guard

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alchemillahq/sylve/internal/config"
	"github.com/alchemillahq/sylve/internal/db/models"
	guardModels "github.com/alchemillahq/sylve/internal/db/models/guard"
	"github.com/alchemillahq/sylve/internal/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	sweepInterval  = 30 * time.Second
	offenceMemory  = 30 * 24 * time.Hour
	eventQueueSize = 4096
	maxNeverBan    = 256
	maxBanSeconds  = 365 * 24 * 60 * 60
	manualReason   = "manual"
)

var protectionOrder = []string{guardModels.ProtectionSylve, guardModels.ProtectionSSH}

var countedSignInFailures = map[string]bool{
	"user_not_found":         true,
	"password_mismatch":      true,
	"credentials_rejected":   true,
	"totp_mismatch":          true,
	"recovery_code_mismatch": true,
}

var authLogPath = "/var/log/auth.log"

var sylvePorts = func() []int {
	var ports []int
	if config.ParsedConfig != nil {
		for _, port := range []int{config.ParsedConfig.Port, config.ParsedConfig.HTTPPort} {
			if port > 0 && port <= 65535 && !slices.Contains(ports, port) {
				ports = append(ports, port)
			}
		}
	}
	return ports
}

func defaultProtections() []guardModels.GuardProtection {
	base := guardModels.GuardProtection{
		MaxFailures: 5,
		FindTime:    600,
		BanTime:     3600,
		Escalate:    true,
		MaxBanTime:  7 * 24 * 60 * 60,
		Scope:       guardModels.ScopePorts,
	}
	base.Enabled = true
	sylve, ssh := base, base
	sylve.Name = guardModels.ProtectionSylve
	ssh.Name = guardModels.ProtectionSSH
	return []guardModels.GuardProtection{sylve, ssh}
}

type ProtectionInput struct {
	Enabled     bool   `json:"enabled"`
	MaxFailures int    `json:"maxFailures"`
	FindTime    int    `json:"findTime"`
	BanTime     int    `json:"banTime"`
	Escalate    bool   `json:"escalate"`
	MaxBanTime  int    `json:"maxBanTime"`
	Scope       string `json:"scope"`
}

type failure struct {
	protection string
	addr       netip.Addr
	reason     string
	at         time.Time
}

type runtimeState struct {
	settings    guardModels.GuardSettings
	protections map[string]guardModels.GuardProtection
	ports       map[string][]int
	firewall    bool
}

type Service struct {
	DB *gorm.DB

	mu             sync.Mutex
	daemonCtx      context.Context
	stopWorker     context.CancelFunc
	stopFollower   context.CancelFunc
	follower       sync.WaitGroup
	followerExited atomic.Bool
	state          runtimeState
	counter        failureCounter
	exempt         exemptSet
	lastFailure    map[string]time.Time
	loadedRules    string
	syncPending    bool

	running      atomic.Bool
	authLogState atomic.Pointer[string]
	lastError    atomic.Pointer[string]
	events       chan failure

	bansMu sync.RWMutex
	bans   *banIndex

	now func() time.Time
}

func NewService(db *gorm.DB) *Service {
	return &Service{DB: db, events: make(chan failure, eventQueueSize), now: time.Now}
}

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *Service) recordError(err error) error {
	text := ""
	if err != nil {
		text = err.Error()
	}
	s.lastError.Store(&text)
	return err
}

func (s *Service) lastErrorText() string {
	if text := s.lastError.Load(); text != nil {
		return *text
	}
	return ""
}

func (s *Service) setAuthLogState(state string) {
	s.authLogState.Store(&state)
}

func (s *Service) authLogStateText() string {
	if state := s.authLogState.Load(); state != nil {
		return *state
	}
	return authLogOK
}

func (s *Service) parentContext() context.Context {
	if s.daemonCtx != nil {
		return s.daemonCtx
	}
	return context.Background()
}

func (s *Service) Start(ctx context.Context) {
	s.mu.Lock()
	s.daemonCtx = ctx
	s.mu.Unlock()
	if err := s.Rebuild(); err != nil {
		logger.L.Warn().Err(err).Msg("guard_start_failed")
	}
}

var errFirewallSync = errors.New("guard bans couldn't be applied to the firewall")

func (s *Service) applyAndRecordLocked(forceRules bool) error {
	err := s.recordError(s.applyLocked(forceRules))
	if errors.Is(err, errFirewallSync) {
		logger.L.Warn().Err(err).Msg("guard_sync_failed")
		return nil
	}
	return err
}

func (s *Service) Rebuild() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.applyAndRecordLocked(false)
}

func (s *Service) FirewallChanged() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running.Load() {
		return
	}
	if err := s.applyAndRecordLocked(true); err != nil {
		logger.L.Warn().Err(err).Msg("guard_firewall_reload_failed")
	}
}

func (s *Service) applyLocked(forceRules bool) error {
	var basic models.BasicSettings
	if err := s.DB.First(&basic).Error; err != nil {
		return fmt.Errorf("failed to load basic settings: %w", err)
	}
	firewall := slices.Contains(basic.Services, models.Firewall)
	if !slices.Contains(basic.Services, models.Guard) {
		s.stopLocked(firewall)
		return nil
	}

	settings, protections, err := loadConfig(s.DB)
	if err != nil {
		return err
	}
	if s.state.settings.IPv6Prefix != settings.IPv6Prefix {
		s.counter.reset()
	}
	s.state = runtimeState{
		settings:    settings,
		protections: protections,
		ports:       map[string][]int{guardModels.ProtectionSylve: sylvePorts()},
		firewall:    firewall,
	}
	sshOn := protections[guardModels.ProtectionSSH].Enabled
	if sshOn {
		s.state.ports[guardModels.ProtectionSSH] = sshdPorts()
	}
	s.exempt = buildExempt(s.DB, settings.NeverBan)
	if s.lastFailure == nil {
		s.lastFailure = map[string]time.Time{}
	}

	s.running.Store(true)
	if s.stopWorker == nil {
		ctx, cancel := context.WithCancel(s.parentContext())
		s.stopWorker = cancel
		go s.work(ctx)
	}
	s.setFollowerLocked(sshOn)
	return s.syncLocked(forceRules)
}

func (s *Service) stopLocked(firewall bool) {
	s.running.Store(false)
	if s.stopWorker != nil {
		s.stopWorker()
		s.stopWorker = nil
	}
	s.setFollowerLocked(false)
	s.counter.reset()
	s.setBans(nil)
	s.loadedRules = ""
	s.syncPending = false
	s.recordError(nil)
	if firewall {
		if err := pfFlushAnchor(); err != nil {
			logger.L.Warn().Err(err).Msg("guard_firewall_flush_failed")
		}
	}
}

func (s *Service) setFollowerLocked(on bool) {
	if on == (s.stopFollower != nil) {
		return
	}
	if !on {
		s.stopFollower()
		s.stopFollower = nil
		s.follower.Wait()
		s.setAuthLogState(authLogOK)
		return
	}
	ctx, cancel := context.WithCancel(s.parentContext())
	s.stopFollower = cancel
	s.followerExited.Store(false)
	s.follower.Add(1)
	path := authLogPath
	go func() {
		defer s.follower.Done()
		defer s.followerExited.Store(true)
		if err := followLog(ctx, path, s.handleAuthLogLine, s.setAuthLogState); err != nil {
			logger.L.Warn().Err(err).Msg("guard_auth_log_follower_stopped")
		}
	}()
}

func (s *Service) work(ctx context.Context) {
	ticker := time.NewTicker(sweepInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case f := <-s.events:
			s.mu.Lock()
			if ctx.Err() == nil {
				if err := s.handleFailureLocked(f); err != nil {
					s.recordError(err)
					logger.L.Warn().Err(err).Str("protection", f.protection).Msg("guard_ban_failed")
				}
			}
			s.mu.Unlock()
		case <-ticker.C:
			s.mu.Lock()
			if ctx.Err() == nil {
				s.sweepLocked()
			}
			s.mu.Unlock()
		}
	}
}

func (s *Service) ReportLoginFailure(remoteIP, reason string) {
	if !countedSignInFailures[reason] {
		return
	}
	if addr, ok := parseAddr(remoteIP); ok {
		s.enqueue(guardModels.ProtectionSylve, addr, reason)
	}
}

func (s *Service) handleAuthLogLine(line string) {
	if addr, reason, ok := parseSSHDFailure(line); ok {
		s.enqueue(guardModels.ProtectionSSH, addr, reason)
	}
}

func (s *Service) enqueue(protection string, addr netip.Addr, reason string) {
	if s.events == nil || !s.running.Load() {
		return
	}
	select {
	case s.events <- failure{protection: protection, addr: addr, reason: reason, at: s.clock()}:
	default:
		logger.L.Debug().Str("protection", protection).Msg("guard_failure_dropped")
	}
}

func (s *Service) handleFailureLocked(f failure) error {
	protection, ok := s.state.protections[f.protection]
	if !ok || !protection.Enabled {
		return nil
	}
	prefix := banPrefix(f.addr, s.state.settings.IPv6Prefix)
	if _, exempt := s.exempt.covering(f.protection, prefix); exempt {
		return nil
	}
	s.lastFailure[f.protection] = f.at
	if _, banned := s.currentBans().lookup(f.protection, f.addr, f.at); banned {
		return nil
	}

	key := counterKey{protection: f.protection, prefix: prefix}
	count := s.counter.add(key, f.at, time.Duration(protection.FindTime)*time.Second, protection.MaxFailures)
	if count < protection.MaxFailures {
		return nil
	}
	s.counter.forget(key)
	return s.banLocked(protection, prefix, f.reason, count, f.at)
}

func banDuration(protection guardModels.GuardProtection, offences int) time.Duration {
	duration := time.Duration(protection.BanTime) * time.Second
	if !protection.Escalate {
		return duration
	}
	limit := time.Duration(protection.MaxBanTime) * time.Second
	for i := 1; i < offences && duration < limit; i++ {
		duration *= 2
	}
	return min(duration, max(limit, time.Duration(protection.BanTime)*time.Second))
}

func (s *Service) banLocked(protection guardModels.GuardProtection, prefix netip.Prefix, reason string, failures int, now time.Time) error {
	address := formatPrefix(prefix)
	var ban guardModels.GuardBan
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		err := tx.Where("protection = ? AND address = ?", protection.Name, address).First(&ban).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			ban = guardModels.GuardBan{Protection: protection.Name, Address: address}
		} else if err != nil {
			return err
		}
		if ban.ID != 0 && ban.ExpiresAt != nil && now.Sub(*ban.ExpiresAt) < offenceMemory {
			ban.Offences++
		} else {
			ban.Offences = 1
		}
		expires := now.Add(banDuration(protection, ban.Offences))
		ban.Reason = reason
		ban.Failures = failures
		ban.Manual = false
		ban.BannedAt = now
		ban.ExpiresAt = &expires
		return tx.Save(&ban).Error
	})
	if err != nil {
		return fmt.Errorf("failed to save the ban of %s: %w", address, err)
	}

	logger.L.Warn().
		Str("protection", protection.Name).
		Str("address", address).
		Str("reason", reason).
		Int("failures", failures).
		Int("offences", ban.Offences).
		Time("banned_until", *ban.ExpiresAt).
		Msg("guard_address_banned")

	if err := s.recordError(s.syncLocked(false)); err != nil {
		logger.L.Warn().Err(err).Msg("guard_sync_failed")
	}
	s.killStatesLocked(prefix)
	return nil
}

func (s *Service) killStatesLocked(prefix netip.Prefix) {
	if !s.state.firewall || s.exempt.trustedProxy(prefix) {
		return
	}
	if err := pfKillStates(formatPrefix(prefix)); err != nil {
		logger.L.Warn().Err(err).Str("address", formatPrefix(prefix)).Msg("guard_kill_states_failed")
	}
}

func (s *Service) setBans(index *banIndex) {
	s.bansMu.Lock()
	s.bans = index
	s.bansMu.Unlock()
}

func (s *Service) currentBans() *banIndex {
	s.bansMu.RLock()
	defer s.bansMu.RUnlock()
	return s.bans
}

func (s *Service) syncLocked(forceRules bool) error {
	now := s.clock()
	var rows []guardModels.GuardBan
	if err := s.DB.Where("expires_at IS NULL OR expires_at > ?", now).Order("id").Find(&rows).Error; err != nil {
		s.syncPending = true
		return fmt.Errorf("failed to load guard bans: %w", err)
	}

	index := newBanIndex(s.state.settings.IPv6Prefix)
	addresses := map[string][]string{}
	for _, row := range rows {
		protection := s.state.protections[row.Protection]
		if !protection.Enabled {
			continue
		}
		prefix, ok := parsePrefix(row.Address)
		if !ok {
			continue
		}
		ban := activeBan{prefix: prefix}
		if row.ExpiresAt != nil {
			ban.expires = *row.ExpiresAt
		}
		index.add(row.Protection, ban)
		table := pfTable(row.Protection)
		if protection.Scope == guardModels.ScopeAll && s.exempt.trustedProxy(prefix) {
			table = pfPortsTable(row.Protection)
		}
		addresses[table] = append(addresses[table], formatPrefix(prefix))
	}
	s.setBans(index)

	if !s.state.firewall {
		s.loadedRules = ""
		s.syncPending = false
		return nil
	}

	var protections []pfProtection
	for _, name := range protectionOrder {
		if protection := s.state.protections[name]; protection.Enabled {
			protections = append(protections, pfProtection{name: name, scope: protection.Scope, ports: s.state.ports[name]})
		}
	}
	s.syncPending = true
	if rules := renderPFRules(protections); forceRules || rules != s.loadedRules {
		if err := pfLoadRules(rules); err != nil {
			s.loadedRules = ""
			return fmt.Errorf("%w: loading the rules failed: %w", errFirewallSync, err)
		}
		s.loadedRules = rules
	}
	for _, protection := range protections {
		for _, table := range protection.tables() {
			if err := pfReplaceTable(table, addresses[table]); err != nil {
				return fmt.Errorf("%w: updating the %s table failed: %w", errFirewallSync, table, err)
			}
		}
	}
	s.syncPending = false
	return nil
}

func (s *Service) sweepLocked() {
	now := s.clock()
	s.exempt = buildExempt(s.DB, s.state.settings.NeverBan)
	s.counter.prune(now, func(protection string) time.Duration {
		return time.Duration(s.state.protections[protection].FindTime) * time.Second
	})

	if s.stopFollower != nil && s.followerExited.Load() {
		s.setFollowerLocked(false)
		s.setFollowerLocked(true)
	}

	if index := s.currentBans(); s.syncPending || (index != nil && !index.next.IsZero() && !now.Before(index.next)) {
		if err := s.recordError(s.syncLocked(s.syncPending)); err != nil {
			logger.L.Warn().Err(err).Msg("guard_sync_failed")
		}
	}

	forgotten := now.Add(-offenceMemory)
	if err := s.DB.Where("expires_at IS NOT NULL AND expires_at < ?", forgotten).Delete(&guardModels.GuardBan{}).Error; err != nil {
		logger.L.Warn().Err(err).Msg("guard_ban_prune_failed")
	}
}

func (s *Service) SignInBlocked(clientIP string) (time.Duration, bool) {
	if !s.running.Load() {
		return 0, false
	}
	addr, ok := parseAddr(clientIP)
	if !ok {
		return 0, false
	}
	now := s.clock()
	ban, banned := s.currentBans().lookup(guardModels.ProtectionSylve, addr, now)
	if !banned || ban.expires.IsZero() {
		return 0, banned
	}
	return ban.expires.Sub(now), true
}

func loadConfig(db *gorm.DB) (guardModels.GuardSettings, map[string]guardModels.GuardProtection, error) {
	var settings guardModels.GuardSettings
	err := db.Order("id").First(&settings).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		settings = guardModels.GuardSettings{ID: 1, IPv6Prefix: 64, NeverBan: []string{}}
		if err = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&settings).Error; err == nil {
			err = db.Order("id").First(&settings).Error
		}
	}
	if err != nil {
		return settings, nil, fmt.Errorf("failed to load guard settings: %w", err)
	}
	if settings.NeverBan == nil {
		settings.NeverBan = []string{}
	}

	protections := make(map[string]guardModels.GuardProtection, len(protectionOrder))
	for _, def := range defaultProtections() {
		var protection guardModels.GuardProtection
		err := db.Where("name = ?", def.Name).First(&protection).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			protection = def
			if err = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&protection).Error; err == nil {
				err = db.Where("name = ?", def.Name).First(&protection).Error
			}
		}
		if err != nil {
			return settings, nil, fmt.Errorf("failed to load the guard %s protection: %w", def.Name, err)
		}
		protections[protection.Name] = protection
	}
	return settings, protections, nil
}

func (s *Service) GetSettings() (guardModels.GuardSettings, error) {
	settings, _, err := loadConfig(s.DB)
	if err != nil {
		return settings, err
	}
	settings.Running = s.running.Load()
	settings.Error = s.lastErrorText()
	settings.BroadTrustedProxies = broadTrustedProxies()
	return settings, nil
}

func normalizeNeverBan(values []string) ([]string, error) {
	normalized := []string{}
	for _, value := range values {
		if value = strings.TrimSpace(value); value == "" {
			continue
		}
		prefix, ok := parsePrefix(value)
		if !ok {
			return nil, guardError(ErrInvalid, "guard_never_ban_invalid", "%q is not an address or network", value)
		}
		if formatted := formatPrefix(prefix); !slices.Contains(normalized, formatted) {
			normalized = append(normalized, formatted)
		}
	}
	if len(normalized) > maxNeverBan {
		return nil, guardError(ErrInvalid, "guard_never_ban_invalid", "the list can have at most %d entries", maxNeverBan)
	}
	return normalized, nil
}

func (s *Service) SetSettings(neverBan []string, ipv6Prefix int) error {
	normalized, err := normalizeNeverBan(neverBan)
	if err != nil {
		return err
	}
	if ipv6Prefix < 32 || ipv6Prefix > 128 {
		return guardError(ErrInvalid, "guard_ipv6_prefix_invalid", "the IPv6 prefix must be between 32 and 128")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	settings, _, err := loadConfig(s.DB)
	if err != nil {
		return err
	}
	settings.NeverBan = normalized
	settings.IPv6Prefix = ipv6Prefix
	if err := s.DB.Save(&settings).Error; err != nil {
		return fmt.Errorf("failed to save guard settings: %w", err)
	}
	if !s.running.Load() {
		return nil
	}
	return s.applyAndRecordLocked(false)
}

func portsFor(name string) []int {
	if name == guardModels.ProtectionSSH {
		return sshdPorts()
	}
	return sylvePorts()
}

func (s *Service) ListProtections() ([]guardModels.GuardProtection, error) {
	_, protections, err := loadConfig(s.DB)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	running := s.running.Load()
	ports := maps.Clone(s.state.ports)
	lastFailure := maps.Clone(s.lastFailure)
	s.mu.Unlock()
	index := s.currentBans()

	list := make([]guardModels.GuardProtection, 0, len(protectionOrder))
	for _, name := range protectionOrder {
		protection := protections[name]
		protection.Ports = ports[name]
		if !running || protection.Ports == nil {
			protection.Ports = portsFor(name)
		}
		if index != nil {
			protection.ActiveBans = index.count[name]
		}
		if at, ok := lastFailure[name]; ok {
			protection.LastFailureAt = &at
		}
		if name == guardModels.ProtectionSSH && protection.Enabled && running {
			protection.Problem = s.authLogStateText()
		}
		list = append(list, protection)
	}
	return list, nil
}

func validateProtection(input ProtectionInput) error {
	switch {
	case input.MaxFailures < 1 || input.MaxFailures > 100:
		return guardError(ErrInvalid, "guard_max_failures_invalid", "max failures must be between 1 and 100")
	case input.FindTime < 60 || input.FindTime > 24*60*60:
		return guardError(ErrInvalid, "guard_find_time_invalid", "the window must be between a minute and a day")
	case input.BanTime < 60 || input.BanTime > maxBanSeconds:
		return guardError(ErrInvalid, "guard_ban_time_invalid", "the ban time must be between a minute and a year")
	case input.MaxBanTime < input.BanTime || input.MaxBanTime > maxBanSeconds:
		return guardError(ErrInvalid, "guard_max_ban_time_invalid", "the longest ban must be at least the ban time and at most a year")
	case input.Scope != guardModels.ScopePorts && input.Scope != guardModels.ScopeAll:
		return guardError(ErrInvalid, "guard_scope_invalid", "scope must be %q or %q", guardModels.ScopePorts, guardModels.ScopeAll)
	}
	return nil
}

func (s *Service) UpdateProtection(name string, input ProtectionInput) error {
	if err := validateProtection(input); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	_, protections, err := loadConfig(s.DB)
	if err != nil {
		return err
	}
	protection, ok := protections[name]
	if !ok {
		return guardError(ErrNotFound, "guard_protection_not_found", "protection %q", name)
	}
	protection.Enabled = input.Enabled
	protection.MaxFailures = input.MaxFailures
	protection.FindTime = input.FindTime
	protection.BanTime = input.BanTime
	protection.Escalate = input.Escalate
	protection.MaxBanTime = input.MaxBanTime
	protection.Scope = input.Scope
	if err := s.DB.Save(&protection).Error; err != nil {
		return fmt.Errorf("failed to save the %s protection: %w", name, err)
	}
	if !s.running.Load() {
		return nil
	}
	return s.applyAndRecordLocked(false)
}

func (s *Service) ListBans() ([]guardModels.GuardBan, error) {
	_, protections, err := loadConfig(s.DB)
	if err != nil {
		return nil, err
	}
	var enabled []string
	for _, name := range protectionOrder {
		if protections[name].Enabled {
			enabled = append(enabled, name)
		}
	}
	bans := []guardModels.GuardBan{}
	if len(enabled) == 0 {
		return bans, nil
	}
	err = s.DB.Where("(expires_at IS NULL OR expires_at > ?) AND protection IN ?", s.clock(), enabled).
		Order("banned_at DESC").
		Find(&bans).Error
	if err != nil {
		return nil, fmt.Errorf("failed to list guard bans: %w", err)
	}
	return bans, nil
}

func (s *Service) CreateBan(protectionName, address string, duration int) (guardModels.GuardBan, error) {
	if duration < 0 || duration > maxBanSeconds {
		return guardModels.GuardBan{}, guardError(ErrInvalid, "guard_duration_invalid", "the duration must be at most a year")
	}
	prefix, ok := parsePrefix(address)
	if !ok {
		return guardModels.GuardBan{}, guardError(ErrInvalid, "guard_address_invalid", "%q is not an address or network", address)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	settings, protections, err := loadConfig(s.DB)
	if err != nil {
		return guardModels.GuardBan{}, err
	}
	protection, ok := protections[protectionName]
	if !ok {
		return guardModels.GuardBan{}, guardError(ErrNotFound, "guard_protection_not_found", "protection %q", protectionName)
	}
	if !protection.Enabled {
		return guardModels.GuardBan{}, guardError(ErrConflict, "guard_protection_disabled", "the %s protection is off", protectionName)
	}
	if exempt, ok := buildExempt(s.DB, settings.NeverBan).covering(protectionName, prefix); ok {
		return guardModels.GuardBan{}, exemptError(prefix, exempt)
	}

	now := s.clock()
	var ban guardModels.GuardBan
	err = s.DB.Transaction(func(tx *gorm.DB) error {
		err := tx.Where("protection = ? AND address = ?", protectionName, formatPrefix(prefix)).First(&ban).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			ban = guardModels.GuardBan{Protection: protectionName, Address: formatPrefix(prefix), Offences: 1}
		} else if err != nil {
			return err
		}
		ban.Reason = manualReason
		ban.Manual = true
		ban.Failures = 0
		ban.BannedAt = now
		ban.ExpiresAt = nil
		if duration > 0 {
			expires := now.Add(time.Duration(duration) * time.Second)
			ban.ExpiresAt = &expires
		}
		return tx.Save(&ban).Error
	})
	if err != nil {
		return guardModels.GuardBan{}, fmt.Errorf("failed to save the ban: %w", err)
	}

	if s.running.Load() {
		if err := s.recordError(s.syncLocked(false)); err != nil {
			logger.L.Warn().Err(err).Msg("guard_sync_failed")
		}
		s.killStatesLocked(prefix)
	}
	return ban, nil
}

func (s *Service) UnbanAddress(address string) (int, error) {
	target, ok := parsePrefix(address)
	if !ok {
		return 0, guardError(ErrInvalid, "guard_address_invalid", "%q is not an address or network", address)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	var rows []guardModels.GuardBan
	if err := s.DB.Where("expires_at IS NULL OR expires_at > ?", s.clock()).Find(&rows).Error; err != nil {
		return 0, fmt.Errorf("failed to list guard bans: %w", err)
	}
	var ids []uint
	for _, row := range rows {
		if prefix, ok := parsePrefix(row.Address); ok && prefix.Overlaps(target) {
			ids = append(ids, row.ID)
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	if err := s.DB.Delete(&guardModels.GuardBan{}, ids).Error; err != nil {
		return 0, fmt.Errorf("failed to remove the bans: %w", err)
	}
	if s.running.Load() {
		if err := s.recordError(s.syncLocked(false)); err != nil {
			logger.L.Warn().Err(err).Msg("guard_sync_failed")
		}
	}
	return len(ids), nil
}

func (s *Service) DeleteBan(id uint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := s.DB.Delete(&guardModels.GuardBan{}, id)
	if result.Error != nil {
		return fmt.Errorf("failed to remove the ban: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return guardError(ErrNotFound, "guard_ban_not_found", "ban %d", id)
	}
	if s.running.Load() {
		if err := s.recordError(s.syncLocked(false)); err != nil {
			logger.L.Warn().Err(err).Msg("guard_sync_failed")
		}
	}
	return nil
}
