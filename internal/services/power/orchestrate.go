// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package power

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	migrationIface "github.com/alchemillahq/sylve/internal/interfaces/services/migration"
	"github.com/alchemillahq/sylve/internal/logger"
)

const (
	ResultHandedOff = "handed_off"
	ResultMigrated  = "migrated"

	NoteNoHandoffTarget = "no_handoff_target"

	handoffStartTimeout = 2 * time.Minute
	handoffTimeout      = 3 * time.Hour
	migrationTimeout    = 6 * time.Hour
	proposalTimeout     = 30 * time.Second
	proposalAttempts    = 3
)

var (
	ErrInvalidPlacement    = errors.New("invalid_power_guest_plan")
	ErrMigrationNotAllowed = errors.New("power_migration_not_permitted")
)

type MaintenanceReplication interface {
	MaintenanceHandoffTargets(policyID uint) (string, []string, error)
	RequestMaintenanceHandoff(policyID uint, targetNodeID string) error
}

type MaintenanceMigration interface {
	ValidateMigration(ctx context.Context, req migrationIface.MigrateRequest) (*migrationIface.ValidateResult, error)
}

type GuestPlacement struct {
	GuestType    string            `json:"guestType"`
	GuestID      uint              `json:"guestId"`
	Plan         string            `json:"plan"`
	TargetNodeID string            `json:"targetNodeId,omitempty"`
	TargetPools  map[string]string `json:"targetPools,omitempty"`
}

type StartRequest struct {
	Action        string
	Source        string
	RequestedBy   string
	Maintenance   bool
	ExitAfterBoot bool
	Reason        string
	Placements    []GuestPlacement
	CanMigrate    func(guestType string, guestID uint) bool
}

func (s *Service) validateStart(req *StartRequest) (map[string]GuestPlacement, error) {
	switch req.Action {
	case models.PowerActionMaintenance:
		req.Maintenance = true
	case models.PowerActionReboot, models.PowerActionPoweroff:
	default:
		return nil, ErrInvalidAction
	}
	req.Reason = strings.TrimSpace(req.Reason)
	if len(req.Reason) > maintenanceReasonMaxBytes {
		return nil, ErrMaintenanceReasonTooLong
	}
	if req.Maintenance && !s.clustered() {
		return nil, clusterModels.ErrMaintenanceNeedsCluster
	}
	if !req.Maintenance && len(req.Placements) > 0 {
		return nil, fmt.Errorf("%w: guest plans need maintenance", ErrInvalidPlacement)
	}
	placements := make(map[string]GuestPlacement, len(req.Placements))
	for _, placement := range req.Placements {
		placement.TargetNodeID = strings.TrimSpace(placement.TargetNodeID)
		key := guestKey(placement.GuestType, placement.GuestID)
		if _, duplicate := placements[key]; duplicate || placement.GuestID == 0 {
			return nil, fmt.Errorf("%w: %s", ErrInvalidPlacement, key)
		}
		switch placement.Plan {
		case models.PowerGuestPlanStop, models.PowerGuestPlanHandoff:
			if len(placement.TargetPools) > 0 {
				return nil, fmt.Errorf("%w: %s only takes target pools when migrated", ErrInvalidPlacement, key)
			}
		case models.PowerGuestPlanMigrate:
			if placement.TargetNodeID == "" ||
				(placement.GuestType != taskModels.GuestTypeVM && placement.GuestType != taskModels.GuestTypeJail) {
				return nil, fmt.Errorf("%w: %s can't be migrated", ErrInvalidPlacement, key)
			}
			if req.CanMigrate != nil && !req.CanMigrate(placement.GuestType, placement.GuestID) {
				return nil, fmt.Errorf("%w: %s", ErrMigrationNotAllowed, key)
			}
		default:
			return nil, fmt.Errorf("%w: plan %q", ErrInvalidPlacement, placement.Plan)
		}
		placements[key] = placement
	}
	return placements, nil
}

func (s *Service) clustered() bool {
	return s.cluster != nil && s.cluster.Clustered()
}

func (s *Service) localNodeID() string {
	if s.nodeID == nil {
		return ""
	}
	nodeID, err := s.nodeID()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(nodeID)
}

func (s *Service) ownedPolicies(ctx context.Context) ([]clusterModels.ReplicationPolicy, error) {
	localNodeID := s.localNodeID()
	if localNodeID == "" || !s.DB.Migrator().HasTable(&clusterModels.ReplicationPolicy{}) {
		return nil, nil
	}
	var policies []clusterModels.ReplicationPolicy
	err := s.DB.WithContext(ctx).Where("active_node_id = ? AND enabled = ?", localNodeID, true).
		Order("guest_type ASC, guest_id ASC").Find(&policies).Error
	return policies, err
}

func (s *Service) buildMaintenancePlan(ctx context.Context, placements map[string]GuestPlacement, lenient bool) ([]PlannedGuest, error) {
	running, err := s.inventory(ctx, false)
	if err != nil {
		return nil, err
	}
	runningByKey := make(map[string]PlannedGuest, len(running))
	for _, guest := range running {
		runningByKey[guestKey(guest.GuestType, guest.GuestID)] = guest
	}
	policies, err := s.ownedPolicies(ctx)
	if err != nil {
		return nil, err
	}

	var handoffs, idle []PlannedGuest
	protected := map[string]PlannedGuest{}
	for _, policy := range policies {
		key := guestKey(policy.GuestType, policy.GuestID)
		guest, isRunning := runningByKey[key]
		if !isRunning {
			described, err := s.describe(ctx, policy.GuestType, []uint{policy.GuestID})
			if err != nil {
				return nil, err
			}
			guest = described[0]
			guest.Running = false
		}
		policyID := policy.ID
		guest.PolicyID = &policyID
		guest.HandoffTargets = []string{}
		best := ""
		if s.replication != nil {
			if best, guest.HandoffTargets, err = s.replication.MaintenanceHandoffTargets(policy.ID); err != nil {
				return nil, err
			}
		}
		placement, chosen := placements[key]
		if lenient && chosen && (placement.Plan == models.PowerGuestPlanMigrate ||
			(placement.TargetNodeID != "" && !slices.Contains(guest.HandoffTargets, placement.TargetNodeID))) {
			logger.L.Warn().Str("guest", key).Str("target", placement.TargetNodeID).Msg("host_power_maintenance_choice_stale")
			chosen = false
		}
		switch {
		case chosen && placement.Plan == models.PowerGuestPlanStop:
			guest.Plan = models.PowerGuestPlanStop
		case chosen && placement.Plan == models.PowerGuestPlanMigrate:
			return nil, fmt.Errorf("%w: protected %s is handed off, not migrated", ErrInvalidPlacement, key)
		case chosen && placement.TargetNodeID != "":
			if !slices.Contains(guest.HandoffTargets, placement.TargetNodeID) {
				return nil, fmt.Errorf("%w: %s can't be handed off to %s", ErrInvalidPlacement, key, placement.TargetNodeID)
			}
			guest.Plan, guest.TargetNodeID = models.PowerGuestPlanHandoff, placement.TargetNodeID
		case best != "":
			guest.Plan, guest.TargetNodeID = models.PowerGuestPlanHandoff, best
		default:
			guest.Plan, guest.Note = models.PowerGuestPlanStop, NoteNoHandoffTarget
		}
		protected[key] = guest
		switch {
		case guest.Plan == models.PowerGuestPlanHandoff:
			handoffs = append(handoffs, guest)
		case !guest.Running:
			guest.Step = 0
			idle = append(idle, guest)
		}
	}

	var migrations, stops []PlannedGuest
	for _, guest := range running {
		key := guestKey(guest.GuestType, guest.GuestID)
		if decided, ok := protected[key]; ok {
			if decided.Plan == models.PowerGuestPlanStop {
				stops = append(stops, decided)
			}
			continue
		}
		if placement, chosen := placements[key]; chosen && placement.Plan == models.PowerGuestPlanMigrate {
			guest.Plan, guest.TargetNodeID, guest.TargetPools = models.PowerGuestPlanMigrate, placement.TargetNodeID, placement.TargetPools
			migrations = append(migrations, guest)
			continue
		}
		stops = append(stops, guest)
	}
	for _, key := range sortedPlacementKeys(placements) {
		_, isProtected := protected[key]
		if _, isRunning := runningByKey[key]; !isProtected && !isRunning && !lenient {
			return nil, fmt.Errorf("%w: %s isn't on this node", ErrInvalidPlacement, key)
		}
	}

	step := 0
	for i := range handoffs {
		step++
		handoffs[i].Step = step
	}
	for i := range migrations {
		step++
		migrations[i].Step = step
	}
	assignSteps(stops, step+1)
	plan := append(append([]PlannedGuest{}, handoffs...), migrations...)
	return append(append(plan, idle...), stops...), nil
}

func sortedPlacementKeys(placements map[string]GuestPlacement) []string {
	keys := make([]string, 0, len(placements))
	for key := range placements {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (s *Service) prepareMaintenance(a *activeOperation, op *models.PowerOperation) error {
	s.setPhase(a, op, models.PowerPhaseEnteringMaintenance)
	if err := s.enterForOperation(op); err != nil {
		return err
	}
	if err := s.moveLeadership(a, op); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), inventoryTimeout)
	planned, err := s.buildMaintenancePlan(ctx, a.placements, true)
	cancel()
	if err != nil {
		return err
	}
	var moves []PlannedGuest
	for _, guest := range planned {
		if guest.Plan == models.PowerGuestPlanHandoff || guest.Plan == models.PowerGuestPlanMigrate {
			moves = append(moves, guest)
		}
	}
	guests, err := s.addGuests(op.ID, moves)
	if err != nil {
		return err
	}
	for i, guest := range guests {
		if a.isCancelled() {
			return errCancelled
		}
		if s.shuttingDown.Load() {
			for _, rest := range guests[i:] {
				rest.Status, rest.Error = models.PowerGuestStatusSkipped, "host_shutting_down"
				s.saveGuest(rest)
			}
			return nil
		}
		phase, move := models.PowerPhaseHandoff, s.handOff
		if guest.Plan == models.PowerGuestPlanMigrate {
			phase, move = models.PowerPhaseMigrate, s.migrateAway
		}
		s.setPhase(a, op, phase)
		if err := s.moveGuest(a, op, guest, move); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) enterForOperation(op *models.PowerOperation) error {
	current, err := s.Maintenance()
	if err != nil {
		return err
	}
	bootID := ""
	if s.bootID != nil {
		bootID, _ = s.bootID()
	}
	ours := func() bool {
		entry, err := s.Maintenance()
		return err == nil && entry != nil && entry.OperationUUID == op.UUID
	}
	if current != nil {
		exitAfterBoot := op.ExitAfterBoot
		update := clusterModels.NodeMaintenanceStateUpdate{
			NodeID:        s.localNodeID(),
			State:         clusterModels.NodeMaintenanceEntering,
			Reason:        op.Reason,
			RequestedBy:   op.RequestedBy,
			OperationUUID: op.UUID,
			ExitAfterBoot: &exitAfterBoot,
			BootID:        bootID,
		}
		if err := s.proposeWithRetry(func(ctx context.Context) error { return s.cluster.UpdateMaintenance(ctx, update) }, ours); err != nil {
			return fmt.Errorf("maintenance_update_failed: %w", err)
		}
		return nil
	}
	entry := clusterModels.NodeMaintenance{
		NodeID:        s.localNodeID(),
		State:         clusterModels.NodeMaintenanceEntering,
		Reason:        op.Reason,
		RequestedBy:   op.RequestedBy,
		OperationUUID: op.UUID,
		ExitAfterBoot: op.ExitAfterBoot,
		BootID:        bootID,
	}
	if err := s.proposeWithRetry(func(ctx context.Context) error { return s.cluster.EnterMaintenance(ctx, entry) }, ours); err != nil {
		return fmt.Errorf("maintenance_enter_failed: %w", err)
	}
	s.announceMaintenance(op)
	return nil
}

func (s *Service) announceMaintenance(op *models.PowerOperation) {
	entry, _ := s.Maintenance()
	if entry != nil {
		body := fmt.Sprintf("%s is entering maintenance: its guests are being moved off or stopped.", s.hostLabel())
		if op.Reason != "" {
			body += " Reason: " + op.Reason
		}
		s.notifyMaintenance(context.Background(), entry, "entered", "info", fmt.Sprintf("%s entered maintenance", s.hostLabel()), body, op.RequestedBy)
	}
}

func (s *Service) activateMaintenance(op *models.PowerOperation) error {
	active := func() bool {
		entry, err := s.Maintenance()
		return err == nil && entry != nil && entry.State == clusterModels.NodeMaintenanceActive
	}
	if err := s.proposeWithRetry(func(ctx context.Context) error {
		return s.cluster.UpdateMaintenance(ctx, clusterModels.NodeMaintenanceStateUpdate{NodeID: s.localNodeID(), State: clusterModels.NodeMaintenanceActive})
	}, active); err != nil {
		return fmt.Errorf("maintenance_activate_failed: %w", err)
	}
	return nil
}

func (s *Service) proposeWithRetry(propose func(context.Context) error, committed func() bool) error {
	var err error
	for attempt := 0; attempt < proposalAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * s.proposalRetry)
			if committed != nil && committed() {
				return nil
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), proposalTimeout)
		err = propose(ctx)
		cancel()
		if err == nil || (committed != nil && committed()) {
			return nil
		}
		logger.L.Warn().Err(err).Int("attempt", attempt+1).Msg("host_power_maintenance_proposal_failed")
	}
	return err
}

func (s *Service) moveLeadership(a *activeOperation, op *models.PowerOperation) error {
	if !s.clustered() || s.shuttingDown.Load() || !s.cluster.LocalNodeIsLeader() {
		return nil
	}
	phase := a.getPhase()
	s.setPhase(a, op, models.PowerPhaseLeadershipTransfer)
	defer s.setPhase(a, op, phase)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), proposalTimeout+time.Minute)
		err := s.cluster.TransferLeadershipAway(ctx)
		cancel()
		if err == nil || !s.cluster.LocalNodeIsLeader() {
			return nil
		}
		decision, waitErr := s.awaitChoice(a, op, fmt.Sprintf("Couldn't hand cluster leadership to another node: %v", err))
		if waitErr != nil {
			return waitErr
		}
		switch decision {
		case DecisionRetry:
			continue
		case DecisionSkip:
			return nil
		default:
			return errAborted
		}
	}
}

func (s *Service) moveGuest(a *activeOperation, op *models.PowerOperation, guest *models.PowerOperationGuest,
	move func(*activeOperation, *models.PowerOperationGuest) error) error {
	verb := "hand off"
	if guest.Plan == models.PowerGuestPlanMigrate {
		verb = "migrate"
	}
	for {
		now := s.now()
		guest.Status, guest.Result, guest.Error, guest.StartedAt, guest.FinishedAt = models.PowerGuestStatusRunning, "", "", &now, nil
		s.saveGuest(guest)
		err := move(a, guest)
		finished := s.now()
		guest.FinishedAt = &finished
		if err == nil {
			guest.Status = models.PowerGuestStatusDone
			s.saveGuest(guest)
			return nil
		}
		if errors.Is(err, errCancelled) {
			guest.Status, guest.Error = models.PowerGuestStatusSkipped, "cancelled_while_moving"
			s.saveGuest(guest)
			return errCancelled
		}
		guest.Status, guest.Error = models.PowerGuestStatusFailed, err.Error()
		s.saveGuest(guest)
		logger.L.Warn().Err(err).Str("guest_type", guest.GuestType).Uint("guest_id", guest.GuestID).Msg("host_power_" + strings.ReplaceAll(verb, " ", "") + "_failed")
		decision, waitErr := s.awaitChoice(a, op, fmt.Sprintf("Couldn't %s %s %s: %v", verb, guestLabel(guest.GuestType), guest.Name, err))
		if waitErr != nil {
			return waitErr
		}
		switch decision {
		case DecisionRetry:
			continue
		case DecisionSkip:
			guest.Status = models.PowerGuestStatusSkipped
			s.saveGuest(guest)
			return nil
		default:
			return errAborted
		}
	}
}

func (s *Service) handOff(a *activeOperation, guest *models.PowerOperationGuest) error {
	if guest.PolicyID == nil {
		return errors.New("replication_policy_missing")
	}
	if s.replication == nil {
		return errors.New("replication_service_unavailable")
	}
	policy, err := s.replicationPolicy(*guest.PolicyID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(policy.ActiveNodeID) != s.localNodeID() {
		guest.Result = ResultHandedOff
		return nil
	}
	best, eligible, err := s.replication.MaintenanceHandoffTargets(policy.ID)
	if err != nil {
		return err
	}
	target := guest.TargetNodeID
	if target == "" || !slices.Contains(eligible, target) {
		if best == "" {
			return errors.New("no_handoff_target")
		}
		if target != "" {
			logger.L.Warn().Uint("policy_id", policy.ID).Str("from", target).Str("to", best).Msg("host_power_handoff_target_replaced")
		}
		target = best
		guest.TargetNodeID = target
		s.saveGuest(guest)
	}
	before := policy.TransitionRunID
	if err := s.replication.RequestMaintenanceHandoff(policy.ID, target); err != nil {
		return err
	}
	started := s.now()
	ticker := time.NewTicker(s.pollInterval)
	defer ticker.Stop()
	watch := cancelWatch{a: a, s: s}
	for {
		select {
		case <-a.ctx.Done():
			return errors.New("handoff_interrupted")
		case <-watch.channel():
			watch.note()
			continue
		case <-ticker.C:
		}
		if watch.expired() {
			return errCancelled
		}
		policy, err := s.replicationPolicy(*guest.PolicyID)
		if err != nil {
			return err
		}
		elapsed := s.now().Sub(started)
		if policy.TransitionRunID == before {
			if elapsed > handoffStartTimeout {
				return errors.New("handoff_not_started")
			}
			continue
		}
		switch policy.TransitionState {
		case clusterModels.ReplicationTransitionStateCompleted:
			if strings.TrimSpace(policy.ActiveNodeID) == target {
				guest.Result = ResultHandedOff
				return nil
			}
			return fmt.Errorf("handoff_rolled_back: %s", policy.TransitionError)
		case clusterModels.ReplicationTransitionStateFailed:
			if policy.TransitionError != "" {
				return errors.New(policy.TransitionError)
			}
			return errors.New("handoff_failed")
		}
		if elapsed > handoffTimeout {
			return errors.New("handoff_timed_out")
		}
	}
}

type cancelWatch struct {
	a  *activeOperation
	s  *Service
	at time.Time
}

func (w *cancelWatch) channel() <-chan struct{} {
	if !w.at.IsZero() {
		return nil
	}
	return w.a.cancelled
}

func (w *cancelWatch) note() {
	w.at = w.s.now()
}

func (w *cancelWatch) expired() bool {
	return !w.at.IsZero() && w.s.now().Sub(w.at) > w.s.cancelGrace
}

func (s *Service) replicationPolicy(id uint) (*clusterModels.ReplicationPolicy, error) {
	var policy clusterModels.ReplicationPolicy
	result := s.DB.Where("id = ?", id).Limit(1).Find(&policy)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, errors.New("replication_policy_not_found")
	}
	return &policy, nil
}

func (s *Service) migrateAway(a *activeOperation, guest *models.PowerOperationGuest) error {
	if s.tasks == nil {
		return errors.New("lifecycle_service_unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if s.migration != nil {
		validation, err := s.migration.ValidateMigration(ctx, migrationIface.MigrateRequest{
			GuestType: guest.GuestType, GuestID: guest.GuestID, TargetNodeUUID: guest.TargetNodeID, TargetPools: guest.TargetPools,
		})
		if err != nil {
			return err
		}
		if validation != nil && !validation.Allowed {
			return fmt.Errorf("migration_not_allowed: %s", strings.Join(validation.Reasons, "; "))
		}
	}
	payload, err := json.Marshal(struct {
		TargetNodeUUID string            `json:"targetNodeUuid"`
		TargetPools    map[string]string `json:"targetPools,omitempty"`
	}{guest.TargetNodeID, guest.TargetPools})
	if err != nil {
		return err
	}
	task, _, err := s.tasks.RequestActionWithPayload(ctx, guest.GuestType, guest.GuestID, "migrate",
		taskModels.LifecycleTaskSourcePower, a.requester(), string(payload))
	if err != nil {
		return err
	}
	if task == nil || task.ID == 0 {
		return errors.New("migration_task_missing")
	}
	guest.TaskID = &task.ID
	s.saveGuest(guest)
	started := s.now()
	ticker := time.NewTicker(s.pollInterval)
	defer ticker.Stop()
	watch := cancelWatch{a: a, s: s}
	for {
		select {
		case <-a.ctx.Done():
			return errors.New("migration_interrupted")
		case <-watch.channel():
			watch.note()
			continue
		case <-ticker.C:
		}
		if watch.expired() {
			return errCancelled
		}
		var current taskModels.GuestLifecycleTask
		if err := s.DB.First(&current, task.ID).Error; err != nil {
			return err
		}
		switch current.Status {
		case taskModels.LifecycleTaskStatusSuccess:
			guest.Result = ResultMigrated
			return nil
		case taskModels.LifecycleTaskStatusFailed:
			if current.Error != "" {
				return errors.New(current.Error)
			}
			return fmt.Errorf("migration_failed: %s", current.Message)
		}
		if s.now().Sub(started) > migrationTimeout {
			return errors.New("migration_timed_out")
		}
	}
}

func (s *Service) awaitChoice(a *activeOperation, op *models.PowerOperation, message string) (string, error) {
	a.setAwaiting(true)
	s.updateOperation(op, map[string]any{"status": models.PowerStatusNeedsAttention, "message": message})
	s.notifyOperation(op, "needs_attention", "warning", fmt.Sprintf("%s needs attention on %s", actionTitle(op.Action), s.hostLabel()), message)
	defer func() {
		a.setAwaiting(false)
		s.updateOperation(op, map[string]any{"status": models.PowerStatusRunning})
	}()
	select {
	case decision := <-a.decisions:
		return decision, nil
	case <-a.cancelled:
		return "", errCancelled
	case <-a.ctx.Done():
		return DecisionSkip, nil
	}
}

const (
	MoveBackFailover = "failover"
	MoveBackMigrate  = "migrate"
)

type MoveBackGuest struct {
	GuestType     string            `json:"guestType"`
	GuestID       uint              `json:"guestId"`
	Name          string            `json:"name"`
	Kind          string            `json:"kind"`
	PolicyID      *uint             `json:"policyId,omitempty"`
	CurrentNodeID string            `json:"currentNodeId"`
	TargetPools   map[string]string `json:"targetPools,omitempty"`
	Automatic     bool              `json:"automatic"`
}

func reversePools(pools map[string]string) map[string]string {
	var back map[string]string
	for _, source := range slices.Sorted(maps.Keys(pools)) {
		target := strings.TrimSpace(pools[source])
		source = strings.TrimSpace(source)
		if source == "" || target == "" || source == target {
			continue
		}
		if _, taken := back[target]; taken {
			continue
		}
		if back == nil {
			back = map[string]string{}
		}
		back[target] = source
	}
	return back
}

func (s *Service) moveBack(ctx context.Context, guests []models.PowerOperationGuest) []MoveBackGuest {
	localNodeID := s.localNodeID()
	if localNodeID == "" {
		return nil
	}
	var moved []MoveBackGuest
	for _, guest := range guests {
		if guest.Status != models.PowerGuestStatusDone {
			continue
		}
		entry := MoveBackGuest{GuestType: guest.GuestType, GuestID: guest.GuestID, Name: guest.Name}
		switch guest.Result {
		case ResultHandedOff:
			if guest.PolicyID == nil {
				continue
			}
			policy, err := s.replicationPolicy(*guest.PolicyID)
			if err != nil {
				continue
			}
			entry.Kind, entry.PolicyID, entry.CurrentNodeID = MoveBackFailover, guest.PolicyID, strings.TrimSpace(policy.ActiveNodeID)
			entry.Automatic = policy.Enabled && policy.FailbackMode == clusterModels.ReplicationFailbackAuto &&
				strings.TrimSpace(policy.SourceNodeID) == localNodeID
		case ResultMigrated:
			if !s.DB.Migrator().HasTable(&clusterModels.GuestIdentityClaim{}) {
				continue
			}
			var claim clusterModels.GuestIdentityClaim
			if err := s.DB.WithContext(ctx).Where("guest_id = ?", guest.GuestID).Limit(1).Find(&claim).Error; err != nil {
				continue
			}
			entry.Kind, entry.CurrentNodeID = MoveBackMigrate, strings.TrimSpace(claim.OwnerNodeID)
			entry.TargetPools = reversePools(guest.TargetPools)
		default:
			continue
		}
		if entry.CurrentNodeID != "" && entry.CurrentNodeID != localNodeID {
			moved = append(moved, entry)
		}
	}
	return moved
}
