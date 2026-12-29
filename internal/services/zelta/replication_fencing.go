// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/fencing"
	"github.com/alchemillahq/sylve/internal/logger"
	notifier "github.com/alchemillahq/sylve/internal/notifications"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/hashicorp/raft"
)

type replicationFencer interface {
	Availability() fencing.Availability
	Arm(context.Context, time.Time) error
	Pat(context.Context, time.Time) error
	Disarm(context.Context) error
	InheritedDeadline() (time.Time, bool)
	Shutdown(context.Context)
	Start(context.Context) error
	PreviousBoot() *fencing.PreviousBoot
	Status() (fencing.Status, error)
	LastTest() *fencing.TestRecord
	TestPending() bool
	TakeOverWatchdogd(context.Context) error
	StartTest(context.Context) error
}

const (
	replicationFencingTick           = time.Second
	replicationFencingRunningMaxAge  = 3 * time.Second
	replicationFencingStartPin       = time.Minute
	replicationFencingStandbyDelay   = 5 * time.Second
	replicationFencingPublishRetry   = 5 * time.Second
	replicationFencingProtocolMaxAge = 10 * time.Second
	replicationFencingKillVerify     = 6 * time.Second
	replicationFencingRenewRequest   = 3 * time.Second
	replicationAuthorityTokenLimit   = 512
	replicationAuthorityTokenFetch   = 4 * time.Second
	replicationAuthorityObservation  = 2 * time.Second
	replicationFenceRecordTimeout    = 5 * time.Second
	replicationFencingShutdownVerify = 10 * time.Second
)

type replicationTokenAuthority struct {
	ownerEpoch uint64
	version    uint64
	deadline   time.Time
}

type replicationFencingState struct {
	mu               sync.Mutex
	tokens           map[string]time.Time
	tokenOrder       []string
	authorities      map[uint]replicationTokenAuthority
	tokenRegime      bool
	armed            bool
	armedLoaded      bool
	emptySince       time.Time
	running          map[uint]bool
	runningAt        time.Time
	startPins        map[string]time.Time
	killing          map[uint]bool
	graceUntil       time.Time
	grace            map[uint]struct{}
	publishing       bool
	publishedAt      time.Time
	protocolAt       time.Time
	protocolOK       bool
	renewAskedAt     time.Time
	lastPatErr       string
	lastArmErr       string
	lastDeadline     time.Time
	frozeThisProcess bool
	reports          map[uint]replicationRunningReport
	ownedRunning     map[uint]bool
	ownedRunningAt   time.Time
	ownedRunningBusy bool
	ownerOff         map[string]time.Time
	kick             chan struct{}
	startupDefers    int
	started          bool
	inactiveSince    map[uint]time.Time
	inactiveNotified map[uint]bool
}

type replicationAuthorityTokenResponse struct {
	Token   string        `json:"token"`
	Running map[uint]bool `json:"running,omitempty"`
}

type replicationRunningReport struct {
	ownerEpoch uint64
	running    bool
	at         time.Time
}

func (s *Service) SetFencer(fencer replicationFencer) {
	s.Fencer = fencer
	cluster.SetProtectedGuestStartObserver(s.noteProtectedGuestStarting)
}

func (s *Service) fencingKick() chan struct{} {
	s.fencing.mu.Lock()
	defer s.fencing.mu.Unlock()
	if s.fencing.kick == nil {
		s.fencing.kick = make(chan struct{}, 1)
	}
	return s.fencing.kick
}

func (s *Service) kickReplicationFencing() {
	select {
	case s.fencingKick() <- struct{}{}:
	default:
	}
}

func (s *Service) noteProtectedGuestStarting(guestType string, guestID uint) {
	s.fencing.mu.Lock()
	if s.fencing.startPins == nil {
		s.fencing.startPins = make(map[string]time.Time)
	}
	s.fencing.startPins[replicationGuestKey(guestType, guestID)] = s.now()
	s.fencing.mu.Unlock()
	s.kickReplicationFencing()
}

func (s *Service) IssueReplicationAuthorityToken() string {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return ""
	}
	token := hex.EncodeToString(raw)
	now := s.now()
	s.fencing.mu.Lock()
	defer s.fencing.mu.Unlock()
	if s.fencing.tokens == nil {
		s.fencing.tokens = make(map[string]time.Time)
	}
	s.fencing.tokens[token] = now
	s.fencing.tokenOrder = append(s.fencing.tokenOrder, token)
	for len(s.fencing.tokenOrder) > replicationAuthorityTokenLimit {
		delete(s.fencing.tokens, s.fencing.tokenOrder[0])
		s.fencing.tokenOrder = s.fencing.tokenOrder[1:]
	}
	return token
}

func (s *Service) replicationAuthorityTokenCall(ctx context.Context, _ string, _ struct{}) (replicationAuthorityTokenResponse, error) {
	token := s.IssueReplicationAuthorityToken()
	if token == "" {
		return replicationAuthorityTokenResponse{}, fmt.Errorf("replication_authority_token_unavailable")
	}
	return replicationAuthorityTokenResponse{Token: token, Running: s.localOwnedRunningReportWithin(ctx)}, nil
}

func (s *Service) leaseRenewNowCall(ctx context.Context, _ string, _ struct{}) (struct{}, error) {
	return struct{}{}, s.withMutation(ctx, s.runReplicationLeaseRenewalTick)
}

func decodeReplicationLeaseCommand(action string, data json.RawMessage) []clusterModels.ReplicationLease {
	switch action {
	case "upsert":
		var lease clusterModels.ReplicationLease
		if json.Unmarshal(data, &lease) != nil {
			return nil
		}
		return []clusterModels.ReplicationLease{lease}
	case "upsert_batch", "upsert_batch_v2":
		var leases []clusterModels.ReplicationLease
		if json.Unmarshal(data, &leases) != nil {
			return nil
		}
		return leases
	}
	return nil
}

func (s *Service) observeReplicationLeaseCommand(action string, data json.RawMessage) {
	if s == nil || s.Cluster == nil || s.DB == nil {
		return
	}
	leases := decodeReplicationLeaseCommand(action, data)
	s.recordReplicationRunningReports(leases)
	localNodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	if localNodeID == "" {
		return
	}
	type candidate struct {
		lease    clusterModels.ReplicationLease
		issuedAt time.Time
	}
	candidates := make(map[uint]candidate)
	s.fencing.mu.Lock()
	for _, lease := range leases {
		token := strings.TrimSpace(lease.AuthorityToken)
		if token == "" || strings.TrimSpace(lease.OwnerNodeID) != localNodeID {
			continue
		}
		issuedAt, ok := s.fencing.tokens[token]
		if !ok {
			continue
		}
		candidates[lease.PolicyID] = candidate{lease: lease, issuedAt: issuedAt}
	}
	s.fencing.mu.Unlock()
	if len(candidates) == 0 {
		return
	}
	ids := make([]uint, 0, len(candidates))
	for id := range candidates {
		ids = append(ids, id)
	}
	var applied []clusterModels.ReplicationLease
	if err := s.DB.Where("policy_id IN ?", ids).Find(&applied).Error; err != nil {
		logger.L.Warn().Err(err).Msg("replication_authority_token_lease_lookup_failed")
		return
	}
	s.fencing.mu.Lock()
	defer s.fencing.mu.Unlock()
	if s.fencing.authorities == nil {
		s.fencing.authorities = make(map[uint]replicationTokenAuthority)
	}
	for _, row := range applied {
		entry, ok := candidates[row.PolicyID]
		if !ok || row.Version != entry.lease.Version || row.OwnerEpoch != entry.lease.OwnerEpoch ||
			strings.TrimSpace(row.OwnerNodeID) != localNodeID {
			continue
		}
		deadline := entry.issuedAt.Add(replicationLeaseTTL)
		current := s.fencing.authorities[row.PolicyID]
		if current.ownerEpoch == row.OwnerEpoch && !deadline.After(current.deadline) {
			continue
		}
		s.fencing.authorities[row.PolicyID] = replicationTokenAuthority{
			ownerEpoch: row.OwnerEpoch, version: row.Version, deadline: deadline,
		}
	}
}

func (s *Service) replicationTokenAuthorityDeadline(policyID uint, ownerEpoch uint64) time.Time {
	s.fencing.mu.Lock()
	defer s.fencing.mu.Unlock()
	authority, ok := s.fencing.authorities[policyID]
	if !ok || authority.ownerEpoch != ownerEpoch {
		return time.Time{}
	}
	return authority.deadline
}

func (s *Service) replicationTokenAuthorityValid(policyID uint, ownerEpoch uint64) bool {
	deadline := s.replicationTokenAuthorityDeadline(policyID, ownerEpoch)
	return !deadline.IsZero() && s.now().Before(deadline)
}

func (s *Service) replicationTokenRegime() bool {
	s.fencing.mu.Lock()
	defer s.fencing.mu.Unlock()
	return s.fencing.tokenRegime
}

func (s *Service) setReplicationTokenRegime(regime bool) {
	s.fencing.mu.Lock()
	s.fencing.tokenRegime = regime
	s.fencing.mu.Unlock()
}

func (s *Service) refreshReplicationTokenRegime() bool {
	if s.Cluster == nil {
		return false
	}
	record, err := s.Cluster.NodeFenceFor(s.Cluster.LocalNodeID())
	if err != nil {
		return s.replicationTokenRegime()
	}
	regime := record != nil
	s.setReplicationTokenRegime(regime)
	return regime
}

func (s *Service) fetchReplicationAuthorityTokens(
	ctx context.Context,
	owners []string,
) (map[string]string, map[string]map[uint]bool) {
	tokens := make(map[string]string, len(owners))
	reports := make(map[string]map[uint]bool, len(owners))
	localNodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, owner := range owners {
		owner = strings.TrimSpace(owner)
		if owner == "" {
			continue
		}
		if owner == localNodeID {
			if token := s.IssueReplicationAuthorityToken(); token != "" {
				tokens[owner] = token
				reports[owner] = s.localOwnedRunningReportWithin(ctx)
			}
			continue
		}
		wg.Add(1)
		go func(owner string) {
			defer wg.Done()
			callCtx, cancel := context.WithTimeout(ctx, replicationAuthorityTokenFetch)
			defer cancel()
			response, err := cluster.CallNodeNow[struct{}, replicationAuthorityTokenResponse](
				callCtx, s.Cluster, owner, "replication-authority-token", struct{}{},
			)
			if err != nil || strings.TrimSpace(response.Token) == "" {
				return
			}
			mu.Lock()
			tokens[owner] = strings.TrimSpace(response.Token)
			if response.Running != nil {
				reports[owner] = response.Running
			}
			mu.Unlock()
		}(owner)
	}
	wg.Wait()
	return tokens, reports
}

func (s *Service) localOwnedRunningReport(ctx context.Context) map[uint]bool {
	if s.Cluster == nil || s.DB == nil {
		return nil
	}
	s.fencing.mu.Lock()
	if s.fencing.ownedRunning != nil && s.now().Sub(s.fencing.ownedRunningAt) < replicationFencingRunningMaxAge {
		cached := make(map[uint]bool, len(s.fencing.ownedRunning))
		for id, running := range s.fencing.ownedRunning {
			cached[id] = running
		}
		s.fencing.mu.Unlock()
		return cached
	}
	s.fencing.mu.Unlock()
	localNodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	var policies []clusterModels.ReplicationPolicy
	if err := s.DB.WithContext(ctx).Where("enabled = ?", true).Find(&policies).Error; err != nil {
		return nil
	}
	report := make(map[uint]bool)
	for i := range policies {
		policy := &policies[i]
		if strings.TrimSpace(replicationPolicyOwnerNode(policy)) != localNodeID {
			continue
		}
		running, err := s.isReplicationGuestRunning(policy.GuestType, policy.GuestID)
		if err != nil {
			continue
		}
		report[policy.ID] = running
	}
	s.fencing.mu.Lock()
	s.fencing.ownedRunning = report
	s.fencing.ownedRunningAt = s.now()
	s.fencing.mu.Unlock()
	return report
}

func (s *Service) recordReplicationRunningReports(leases []clusterModels.ReplicationLease) {
	now := s.now()
	s.fencing.mu.Lock()
	defer s.fencing.mu.Unlock()
	if s.fencing.reports == nil {
		s.fencing.reports = make(map[uint]replicationRunningReport)
	}
	for _, lease := range leases {
		if lease.GuestRunning == nil || lease.PolicyID == 0 {
			continue
		}
		s.fencing.reports[lease.PolicyID] = replicationRunningReport{
			ownerEpoch: lease.OwnerEpoch, running: *lease.GuestRunning, at: now,
		}
	}
}

func (s *Service) replicationRunningReport(policyID uint, ownerEpoch uint64) (bool, bool) {
	s.fencing.mu.Lock()
	defer s.fencing.mu.Unlock()
	report, ok := s.fencing.reports[policyID]
	if !ok || report.ownerEpoch != ownerEpoch {
		return false, false
	}
	return report.running, true
}

func replicationForcedPromotionWaitFor(fence *clusterModels.NodeFence) time.Duration {
	wait := replicationForcedPromotionWait
	if fence == nil {
		return wait
	}
	return max(wait, replicationLeaseTTL+replicationAuthorityObservation+fence.Effective()+
		2*replicationFailoverControllerInterval)
}

func replicationOwnerFenced(fence *clusterModels.NodeFence) bool {
	return fence != nil && fence.State == clusterModels.NodeFenceStateArmed && fence.EffectiveMs > 0
}

func (s *Service) replicationNodeFence(nodeID string) *clusterModels.NodeFence {
	if s.Cluster == nil {
		return nil
	}
	fence, err := s.Cluster.NodeFenceFor(nodeID)
	if err != nil {
		return nil
	}
	return fence
}

func (s *Service) replicationFencingProtocolOK() bool {
	s.fencing.mu.Lock()
	fresh := !s.fencing.protocolAt.IsZero() && s.now().Sub(s.fencing.protocolAt) < replicationFencingProtocolMaxAge
	ok := s.fencing.protocolOK
	s.fencing.mu.Unlock()
	if fresh {
		return ok
	}
	ok = s.Cluster != nil && s.Cluster.ClusterProtocolAtLeast(clusterModels.NodeFenceProtocol)
	s.fencing.mu.Lock()
	s.fencing.protocolOK = ok
	s.fencing.protocolAt = s.now()
	s.fencing.mu.Unlock()
	return ok
}

func (s *Service) armedReplicationPolicies(ctx context.Context, localNodeID string) ([]clusterModels.ReplicationPolicy, error) {
	var policies []clusterModels.ReplicationPolicy
	if err := s.DB.WithContext(ctx).Preload("Targets").
		Where("enabled = ? AND failover_mode = ?", true, clusterModels.ReplicationFailoverAutoForce).
		Find(&policies).Error; err != nil {
		return nil, err
	}
	owned := policies[:0]
	for i := range policies {
		policy := &policies[i]
		if strings.TrimSpace(replicationPolicyOwnerNode(policy)) != localNodeID ||
			replicationPolicyOwnerEpoch(policy) == 0 || replicationPolicyRelinquished(policy) {
			continue
		}
		owned = append(owned, *policy)
	}
	return owned, nil
}

func (s *Service) refreshReplicationFencingRunning(policies []clusterModels.ReplicationPolicy) map[uint]bool {
	s.fencing.mu.Lock()
	fresh := !s.fencing.runningAt.IsZero() && s.now().Sub(s.fencing.runningAt) < replicationFencingRunningMaxAge
	if fresh && s.fencing.running != nil {
		cached := make(map[uint]bool, len(s.fencing.running))
		for id, running := range s.fencing.running {
			cached[id] = running
		}
		s.fencing.mu.Unlock()
		missing := false
		for _, policy := range policies {
			if _, ok := cached[policy.ID]; !ok {
				missing = true
				break
			}
		}
		if !missing {
			return cached
		}
	} else {
		s.fencing.mu.Unlock()
	}
	running := make(map[uint]bool, len(policies))
	for _, policy := range policies {
		isRunning, err := s.isReplicationGuestRunning(policy.GuestType, policy.GuestID)
		running[policy.ID] = err != nil || isRunning
	}
	s.fencing.mu.Lock()
	s.fencing.running = running
	s.fencing.runningAt = s.now()
	s.fencing.mu.Unlock()
	return running
}

func (s *Service) replicationFencingGraced(policyID uint) (time.Time, bool) {
	s.fencing.mu.Lock()
	defer s.fencing.mu.Unlock()
	if _, ok := s.fencing.grace[policyID]; !ok || !s.now().Before(s.fencing.graceUntil) {
		return time.Time{}, false
	}
	return s.fencing.graceUntil, true
}

type replicationFencingCoverage struct {
	policy   clusterModels.ReplicationPolicy
	deadline time.Time
}

func (s *Service) replicationFencingCoverage(
	policies []clusterModels.ReplicationPolicy,
	running map[uint]bool,
) []replicationFencingCoverage {
	now := s.now()
	s.fencing.mu.Lock()
	pins := make(map[string]time.Time, len(s.fencing.startPins))
	for key, at := range s.fencing.startPins {
		if now.Sub(at) > replicationFencingStartPin {
			delete(s.fencing.startPins, key)
			continue
		}
		pins[key] = at
	}
	s.fencing.mu.Unlock()

	covered := make([]replicationFencingCoverage, 0, len(policies))
	for i := range policies {
		policy := policies[i]
		_, pinned := pins[replicationGuestKey(policy.GuestType, policy.GuestID)]
		if !running[policy.ID] && !pinned {
			continue
		}
		graceUntil, graced := s.replicationFencingGraced(policy.ID)
		if !graced && s.replicationOwnerMayRunUnfenced(&policy) {
			continue
		}
		deadline := s.replicationTokenAuthorityDeadline(policy.ID, replicationPolicyOwnerEpoch(&policy))
		if graced && graceUntil.After(deadline) {
			deadline = graceUntil
		}
		covered = append(covered, replicationFencingCoverage{policy: policy, deadline: deadline})
	}
	return covered
}

func (s *Service) runReplicationFencingLoop(ctx context.Context) {
	if s.Fencer == nil {
		return
	}
	kick := s.fencingKick()
	ticker := time.NewTicker(replicationFencingTick)
	defer ticker.Stop()
	for {
		s.runReplicationFencingTick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-kick:
		}
	}
}

func (s *Service) runReplicationFencingTick(ctx context.Context) {
	if s.Fencer == nil || s.Cluster == nil {
		return
	}
	if !s.ensureReplicationFencerStarted(ctx) {
		return
	}
	localNodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	if localNodeID == "" {
		return
	}
	s.refreshReplicationTokenRegime()
	s.fencing.mu.Lock()
	if !s.fencing.armedLoaded {
		_, s.fencing.armed = s.Fencer.InheritedDeadline()
		s.fencing.armedLoaded = true
	}
	s.fencing.mu.Unlock()

	policies, err := s.armedReplicationPolicies(ctx, localNodeID)
	if err != nil {
		logger.L.Warn().Err(err).Msg("replication_fencing_policy_query_failed")
		return
	}
	running := s.refreshReplicationFencingRunning(policies)
	coverage := s.replicationFencingCoverage(policies, running)
	if s.localReplicationFreeze() != nil || s.replicationHAState().State == clusterModels.ReplicationHAStateDisarmed {
		coverage = nil
	}
	now := s.now()

	var deadline time.Time
	for i, covered := range coverage {
		if i == 0 || covered.deadline.Before(deadline) {
			deadline = covered.deadline
		}
		if !covered.deadline.After(now) {
			s.startLapsedReplicationGuestFence(covered.policy)
		}
	}
	if len(coverage) > 0 {
		s.requestReplicationLeaseRenewalIfNeeded(coverage, now)
	}

	availability := s.Fencer.Availability()
	s.fencing.mu.Lock()
	armed := s.fencing.armed
	s.fencing.mu.Unlock()
	switch {
	case len(coverage) > 0 && !armed:
		s.resetReplicationFencingEmpty()
		if !availability.Available || !s.replicationFencingProtocolOK() || !deadline.After(now) {
			break
		}
		if err := s.Fencer.Arm(ctx, deadline); err != nil {
			s.noteReplicationFencingError(&s.fencing.lastArmErr, err, "replication_fencing_arm_failed")
			break
		}
		s.fencing.mu.Lock()
		s.fencing.armed = true
		s.fencing.lastArmErr = ""
		s.fencing.lastDeadline = deadline
		s.fencing.mu.Unlock()
		logger.L.Info().Time("deadline", deadline).Int("guests", len(coverage)).Msg("replication_fencing_armed")
	case len(coverage) > 0:
		s.resetReplicationFencingEmpty()
		if err := s.Fencer.Pat(ctx, deadline); err != nil {
			s.noteReplicationFencingError(&s.fencing.lastPatErr, err, "replication_fencing_pat_failed")
		} else {
			s.fencing.mu.Lock()
			s.fencing.lastPatErr = ""
			s.fencing.lastDeadline = deadline
			s.fencing.mu.Unlock()
		}
	case armed:
		s.fencing.mu.Lock()
		if s.fencing.emptySince.IsZero() {
			s.fencing.emptySince = now
		}
		ready := now.Sub(s.fencing.emptySince) >= replicationFencingStandbyDelay || !s.fencing.lastDeadline.After(now)
		s.fencing.mu.Unlock()
		if !ready {
			break
		}
		if err := s.Fencer.Disarm(ctx); err != nil {
			logger.L.Warn().Err(err).Msg("replication_fencing_disarm_failed")
			break
		}
		s.fencing.mu.Lock()
		s.fencing.armed = false
		s.fencing.emptySince = time.Time{}
		s.fencing.mu.Unlock()
		logger.L.Info().Msg("replication_fencing_standby")
	}
	s.publishReplicationFenceRecord(localNodeID, availability)
}

func (s *Service) resetReplicationFencingEmpty() {
	s.fencing.mu.Lock()
	s.fencing.emptySince = time.Time{}
	s.fencing.mu.Unlock()
}

func (s *Service) noteReplicationFencingError(last *string, err error, message string) {
	s.fencing.mu.Lock()
	changed := *last != err.Error()
	*last = err.Error()
	s.fencing.mu.Unlock()
	if changed {
		logger.L.Warn().Err(err).Msg(message)
	}
}

func (s *Service) requestReplicationLeaseRenewalIfNeeded(coverage []replicationFencingCoverage, now time.Time) {
	needs := false
	for _, covered := range coverage {
		if covered.deadline.Sub(now) < replicationLeaseTTL/2 {
			needs = true
			break
		}
	}
	if !needs || s.Cluster.Raft() == nil || s.Cluster.Raft().State() == raft.Leader {
		return
	}
	s.fencing.mu.Lock()
	if !s.fencing.renewAskedAt.IsZero() && now.Sub(s.fencing.renewAskedAt) < replicationFencingRenewRequest {
		s.fencing.mu.Unlock()
		return
	}
	s.fencing.renewAskedAt = now
	s.fencing.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*replicationAuthorityTokenFetch)
		defer cancel()
		if _, err := cluster.CallLeader[struct{}, struct{}](ctx, s.Cluster, "replication-lease-renew-now", struct{}{}); err != nil {
			logger.L.Debug().Err(err).Msg("replication_lease_renew_request_failed")
		}
	}()
}

func (s *Service) startLapsedReplicationGuestFence(policy clusterModels.ReplicationPolicy) {
	s.fencing.mu.Lock()
	if s.fencing.killing == nil {
		s.fencing.killing = make(map[uint]bool)
	}
	if s.fencing.killing[policy.ID] {
		s.fencing.mu.Unlock()
		return
	}
	s.fencing.killing[policy.ID] = true
	s.fencing.mu.Unlock()
	go func() {
		defer func() {
			s.fencing.mu.Lock()
			delete(s.fencing.killing, policy.ID)
			s.fencing.mu.Unlock()
			s.kickReplicationFencing()
		}()
		s.fenceLapsedReplicationGuest(policy)
	}()
}

func (s *Service) fenceLapsedReplicationGuest(policy clusterModels.ReplicationPolicy) bool {
	if err := s.emergencyStopReplicationGuest(policy.GuestType, policy.GuestID); err != nil {
		logger.L.Error().Err(err).Uint("policy_id", policy.ID).Uint("guest_id", policy.GuestID).
			Msg("replication_fencing_guest_stop_failed")
	}
	if !s.waitReplicationGuestStopped(policy.GuestType, policy.GuestID, replicationFencingKillVerify) {
		logger.L.Error().Uint("policy_id", policy.ID).Uint("guest_id", policy.GuestID).
			Str("guest_type", policy.GuestType).
			Msg("replication_fencing_guest_stop_unverified_watchdog_will_fire")
		return false
	}
	s.fencing.mu.Lock()
	if s.fencing.running == nil {
		s.fencing.running = make(map[uint]bool)
	}
	s.fencing.running[policy.ID] = false
	delete(s.fencing.startPins, replicationGuestKey(policy.GuestType, policy.GuestID))
	s.fencing.mu.Unlock()
	logger.L.Warn().Uint("policy_id", policy.ID).Uint("guest_id", policy.GuestID).
		Str("guest_type", policy.GuestType).Msg("replication_fencing_guest_stopped_authority_lapsed")
	return true
}

func (s *Service) waitReplicationGuestStopped(guestType string, guestID uint, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		running, err := s.isReplicationGuestRunning(guestType, guestID)
		if err == nil && !running {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func (s *Service) desiredReplicationFenceRecord(localNodeID string, availability fencing.Availability) clusterModels.NodeFence {
	s.fencing.mu.Lock()
	armed := s.fencing.armed
	s.fencing.mu.Unlock()
	mode := availability.Mode
	if mode == "" {
		mode = clusterModels.NodeFenceModeNone
	}
	record := clusterModels.NodeFence{
		NodeID:      localNodeID,
		Mode:        mode,
		Drivers:     strings.Join(availability.Drivers, ","),
		EffectiveMs: availability.Effective.Milliseconds(),
		Kernel:      availability.Kernel,
		Reason:      availability.Reason,
	}
	switch {
	case armed:
		record.State = clusterModels.NodeFenceStateArmed
		record.Reason = ""
	case availability.Available:
		record.State = clusterModels.NodeFenceStateStandby
	default:
		record.State = clusterModels.NodeFenceStateUnavailable
	}
	if record.Mode == clusterModels.NodeFenceModeNone && record.State == clusterModels.NodeFenceStateArmed {
		record.State = clusterModels.NodeFenceStateUnavailable
	}
	return record
}

func replicationFenceRecordsEqual(a, b clusterModels.NodeFence) bool {
	return a.Mode == b.Mode && a.Drivers == b.Drivers && a.EffectiveMs == b.EffectiveMs &&
		a.State == b.State && a.Reason == b.Reason && a.Kernel == b.Kernel
}

func (s *Service) publishReplicationFenceRecord(localNodeID string, availability fencing.Availability) {
	desired := s.desiredReplicationFenceRecord(localNodeID, availability)
	current := s.replicationNodeFence(localNodeID)
	if current != nil && replicationFenceRecordsEqual(*current, desired) {
		return
	}
	if !s.replicationFencingProtocolOK() {
		return
	}
	s.fencing.mu.Lock()
	if s.fencing.publishing ||
		(!s.fencing.publishedAt.IsZero() && s.now().Sub(s.fencing.publishedAt) < replicationFencingPublishRetry &&
			desired.State != clusterModels.NodeFenceStateArmed) {
		s.fencing.mu.Unlock()
		return
	}
	s.fencing.publishing = true
	s.fencing.publishedAt = s.now()
	s.fencing.mu.Unlock()
	previousState := ""
	if current != nil {
		desired.Generation = current.Generation + 1
		previousState = current.State
	} else {
		desired.Generation = 1
	}
	go func() {
		defer func() {
			s.fencing.mu.Lock()
			s.fencing.publishing = false
			s.fencing.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), replicationFenceRecordTimeout)
		defer cancel()
		if err := s.Cluster.ProposeNodeFence(ctx, desired); err != nil {
			logger.L.Info().Err(err).Str("previous_state", previousState).Str("state", desired.State).
				Msg("replication_fence_record_publish_failed")
			return
		}
		logger.L.Info().Str("previous_state", previousState).Str("state", desired.State).Str("mode", desired.Mode).
			Int64("effective_ms", desired.EffectiveMs).Str("reason", desired.Reason).
			Msg("replication_fence_record_published")
	}()
}

func (s *Service) beginReplicationFencingGrace(ctx context.Context, localNodeID string) {
	if !s.ensureReplicationFencerStarted(ctx) {
		return
	}
	inherited, ok := s.Fencer.InheritedDeadline()
	if !ok {
		return
	}
	policies, err := s.armedReplicationPolicies(ctx, localNodeID)
	if err != nil {
		return
	}
	grace := make(map[uint]struct{}, len(policies))
	for _, policy := range policies {
		grace[policy.ID] = struct{}{}
	}
	s.fencing.mu.Lock()
	s.fencing.grace = grace
	s.fencing.graceUntil = inherited
	s.fencing.mu.Unlock()
	logger.L.Info().Time("until", inherited).Int("policies", len(grace)).Msg("replication_fencing_restart_grace")
}

func (s *Service) stopReplicationFencingForShutdown(ctx context.Context, localNodeID string) error {
	if s.Fencer == nil {
		return nil
	}
	policies, err := s.armedReplicationPolicies(ctx, localNodeID)
	if err != nil {
		return err
	}
	for _, policy := range policies {
		if running, runErr := s.isReplicationGuestRunning(policy.GuestType, policy.GuestID); runErr != nil || running {
			if stopErr := s.emergencyStopReplicationGuest(policy.GuestType, policy.GuestID); stopErr != nil {
				logger.L.Warn().Err(stopErr).Uint("policy_id", policy.ID).Msg("replication_shutdown_guest_stop_failed")
			}
		}
	}
	for _, policy := range policies {
		if !s.waitReplicationGuestStopped(policy.GuestType, policy.GuestID, replicationFencingShutdownVerify) {
			return fmt.Errorf("replication_shutdown_guest_stop_unverified: %s %d", policy.GuestType, policy.GuestID)
		}
	}
	if err := s.Fencer.Disarm(ctx); err != nil {
		return fmt.Errorf("replication_shutdown_disarm_failed: %w", err)
	}
	s.fencing.mu.Lock()
	s.fencing.armed = false
	s.fencing.mu.Unlock()
	if s.Cluster != nil && s.replicationNodeFence(localNodeID) != nil {
		availability := s.Fencer.Availability()
		desired := s.desiredReplicationFenceRecord(localNodeID, availability)
		if desired.State == clusterModels.NodeFenceStateStandby {
			desired.State = clusterModels.NodeFenceStateDisarmed
		}
		if current := s.replicationNodeFence(localNodeID); current != nil && !replicationFenceRecordsEqual(*current, desired) {
			desired.Generation = current.Generation + 1
			publishCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			if err := s.Cluster.ProposeNodeFence(publishCtx, desired); err != nil {
				logger.L.Debug().Err(err).Msg("replication_shutdown_fence_record_publish_failed")
			}
		}
	}
	s.Fencer.Shutdown(ctx)
	return nil
}

func (s *Service) rememberOwnerOffConfirmation(runID string) {
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return
	}
	s.fencing.mu.Lock()
	defer s.fencing.mu.Unlock()
	if s.fencing.ownerOff == nil {
		s.fencing.ownerOff = make(map[string]time.Time)
	}
	now := s.now()
	for id, at := range s.fencing.ownerOff {
		if now.Sub(at) > 24*time.Hour {
			delete(s.fencing.ownerOff, id)
		}
	}
	s.fencing.ownerOff[runID] = now
}

func (s *Service) ownerOffConfirmed(runID string) bool {
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return false
	}
	s.fencing.mu.Lock()
	_, ok := s.fencing.ownerOff[runID]
	s.fencing.mu.Unlock()
	if ok || s.DB == nil {
		return ok
	}
	var persisted int64
	if err := s.DB.Model(&clusterModels.ReplicationPolicy{}).
		Where("transition_run_id = ? AND transition_owner_off_run_id = ?", runID, runID).
		Count(&persisted).Error; err != nil {
		return false
	}
	return persisted > 0
}

func replicationOwnerOffConfirmationMissing(err error, transition *clusterModels.ReplicationPolicyTransition) bool {
	return err != nil && transition != nil &&
		strings.HasPrefix(strings.TrimSpace(transition.Reason), "manual_") &&
		strings.Contains(err.Error(), "replication_force_previous_owner_not_fenced")
}

func (s *Service) requireForcedPromotionFence(
	policy *clusterModels.ReplicationPolicy,
	previousOwner string,
	transition *clusterModels.ReplicationPolicyTransition,
) error {
	if replicationPolicyRelinquished(policy) {
		return nil
	}
	if replicationOwnerFenced(s.replicationNodeFence(previousOwner)) {
		return nil
	}
	if freeze, err := s.Cluster.NodeFreezeFor(previousOwner); err == nil && freeze != nil && freeze.GuestsVerifiedStopped &&
		replicationTransitionIsClaim(transition) {
		return nil
	}
	if transition != nil && transition.Reason != "node_down_auto_force" && s.ownerOffConfirmed(transition.RunID) {
		return nil
	}
	return fmt.Errorf("replication_force_previous_owner_not_fenced")
}

func (s *Service) ensureReplicationFencerStarted(ctx context.Context) bool {
	if s.Fencer == nil || s.Cluster == nil || s.Cluster.Standalone() || s.Cluster.Raft() == nil {
		return false
	}
	s.fencing.mu.Lock()
	started := s.fencing.started
	s.fencing.started = true
	s.fencing.mu.Unlock()
	if started {
		return true
	}
	if err := s.Fencer.Start(ctx); err != nil {
		logger.L.Warn().Err(err).Msg("replication_fencing_helper_start_failed")
	}
	if previous := s.Fencer.PreviousBoot(); previous != nil && !previous.Test {
		s.notifyReplicationFenceReset(previous)
	}
	return true
}

func (s *Service) notifyReplicationFenceReset(previous *fencing.PreviousBoot) {
	host, _ := os.Hostname()
	localNodeID := strings.TrimSpace(s.Cluster.LocalNodeID())
	body := fmt.Sprintf(
		"Node %s restarted while its watchdog was armed (armed since %s). Either fencing reset it because Sylve lost contact with the cluster and couldn't stop its guests, or the node lost power or crashed.",
		host, previous.ArmedSince.Local().Format(time.RFC1123),
	)
	logger.L.Warn().Str("boot_id", previous.BootID).Time("armed_since", previous.ArmedSince).
		Msg("replication_fencing_previous_boot_ended_armed")
	notifyCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := notifier.Emit(notifyCtx, notifier.EventInput{
		Kind:        "replication.fencing",
		Title:       fmt.Sprintf("Node restarted while fencing was armed (%s)", host),
		Body:        body,
		Severity:    "warning",
		Source:      "replication.fencing",
		Fingerprint: fmt.Sprintf("replication-fencing-reset-%s", previous.BootID),
		Metadata:    map[string]string{"node": localNodeID, "boot_id": previous.BootID, "mode": previous.Mode},
	}); err != nil {
		logger.L.Warn().Err(err).Msg("replication_fencing_reset_notification_failed")
	}
}

const replicationAutoForceInactiveNotice = 2 * time.Minute

func (s *Service) reportAutoForceFencingGaps() {
	if s.Cluster == nil {
		return
	}
	policies, err := s.Cluster.ListReplicationPolicies()
	if err != nil {
		return
	}
	now := s.now()
	inactive := make(map[uint]clusterModels.ReplicationPolicy)
	for _, policy := range policies {
		for _, reason := range policy.HAReasons {
			if reason == cluster.ReplicationHAReasonAutoForceNoFencing {
				inactive[policy.ID] = policy
			}
		}
	}
	s.fencing.mu.Lock()
	if s.fencing.inactiveSince == nil {
		s.fencing.inactiveSince = make(map[uint]time.Time)
	}
	if s.fencing.inactiveNotified == nil {
		s.fencing.inactiveNotified = make(map[uint]bool)
	}
	due := make([]clusterModels.ReplicationPolicy, 0)
	for id := range s.fencing.inactiveSince {
		if _, still := inactive[id]; !still {
			delete(s.fencing.inactiveSince, id)
			delete(s.fencing.inactiveNotified, id)
		}
	}
	for id, policy := range inactive {
		since, ok := s.fencing.inactiveSince[id]
		if !ok {
			s.fencing.inactiveSince[id] = now
			continue
		}
		if !s.fencing.inactiveNotified[id] && now.Sub(since) >= replicationAutoForceInactiveNotice {
			s.fencing.inactiveNotified[id] = true
			due = append(due, policy)
		}
	}
	s.fencing.mu.Unlock()
	for _, policy := range due {
		s.notifyAutoForceInactive(policy)
	}
}

func (s *Service) notifyAutoForceInactive(policy clusterModels.ReplicationPolicy) {
	logger.L.Warn().Uint("policy_id", policy.ID).Msg("replication_auto_force_inactive_no_fencing")
	notifyCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := notifier.Emit(notifyCtx, notifier.EventInput{
		Kind:  "replication.fencing",
		Title: fmt.Sprintf("Automatic failover inactive for %q", policy.Name),
		Body: fmt.Sprintf(
			"Replication policy %q uses Auto (force), but a node it runs on or replicates to has no working fencing. Sylve won't fail it over automatically until every node reports fencing.",
			policy.Name,
		),
		Severity:    "warning",
		Source:      "replication.fencing",
		Fingerprint: fmt.Sprintf("replication-auto-force-inactive-%d", policy.ID),
		Metadata:    map[string]string{"policy_id": fmt.Sprint(policy.ID)},
	}); err != nil {
		logger.L.Warn().Err(err).Uint("policy_id", policy.ID).Msg("replication_auto_force_inactive_notification_failed")
	}
}

func replicationReportedRunning(reports map[string]map[uint]bool, owner string, policyID uint) *bool {
	report, ok := reports[owner]
	if !ok {
		return nil
	}
	running, ok := report[policyID]
	if !ok {
		return nil
	}
	return &running
}
