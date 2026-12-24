// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package libvirt

import (
	"context"
	"fmt"
	"strconv"
	"time"

	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	libvirtServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/libvirt"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/digitalocean/go-libvirt"
)

const hostStopPollInterval = time.Second

type hostVMStopOps interface {
	lookup(rid uint) (libvirt.Domain, error)
	state(domain libvirt.Domain) (int32, error)
	shutdown(domain libvirt.Domain) error
	destroy(domain libvirt.Domain) error
}

type libvirtHostVMStopOps struct {
	conn *libvirt.Libvirt
}

func (o libvirtHostVMStopOps) lookup(rid uint) (libvirt.Domain, error) {
	return o.conn.DomainLookupByName(strconv.Itoa(int(rid)))
}

func (o libvirtHostVMStopOps) state(domain libvirt.Domain) (int32, error) {
	state, _, err := o.conn.DomainGetState(domain, 0)
	return state, err
}

func (o libvirtHostVMStopOps) shutdown(domain libvirt.Domain) error {
	return o.conn.DomainShutdownFlags(domain, libvirt.DomainShutdownDefault)
}

func (o libvirtHostVMStopOps) destroy(domain libvirt.Domain) error {
	return o.conn.DomainDestroy(domain)
}

func (s *Service) SetStartAdmission(fn func() error) {
	s.startAdmitFn = fn
}

func (s *Service) admitStart() error {
	if s.startAdmitFn == nil {
		return nil
	}
	return s.startAdmitFn()
}

func (s *Service) RunningForHost(ctx context.Context) ([]uint, error) {
	if !s.IsVirtualizationEnabled() {
		return nil, nil
	}
	if err := s.requireConnection(); err != nil {
		return nil, err
	}
	domains, _, err := s.conn().ConnectListAllDomains(1, libvirt.ConnectListDomainsActive)
	if err != nil {
		return nil, fmt.Errorf("list_active_domains_failed: %w", err)
	}
	managed := managedActiveVMDomains(domains)
	rids := make([]uint, 0, len(managed))
	for _, domain := range managed {
		if rid, ok := managedVMRuntimeRID(domain.Name); ok {
			rids = append(rids, rid)
		}
	}
	return rids, nil
}

func (s *Service) StopForHost(
	ctx context.Context,
	requests []powerServiceInterfaces.StopRequest,
	force <-chan struct{},
) []powerServiceInterfaces.StopResult {
	if len(requests) == 0 {
		return nil
	}
	if err := s.requireConnection(); err != nil {
		results := make([]powerServiceInterfaces.StopResult, len(requests))
		for i, request := range requests {
			results[i] = powerServiceInterfaces.StopResult{ID: request.ID, Err: err}
		}
		return results
	}

	unlock := powerServiceInterfaces.LockUnlessForced(ctx, &s.actionMutex, force)
	results := stopVMsForHost(ctx, libvirtHostVMStopOps{conn: s.conn()}, requests, force, hostStopPollInterval)
	unlock()

	now := time.Now().UTC()
	for _, result := range results {
		if result.Err != nil || result.Outcome == powerServiceInterfaces.StopOutcomeAlreadyStopped {
			continue
		}
		if err := s.DB.Model(&vmModels.VM{}).Where("rid = ?", result.ID).Update("stopped_at", now).Error; err != nil {
			logger.L.Warn().Err(err).Uint("rid", result.ID).Msg("host_power_vm_stop_record_failed")
		} else if err := s.WriteVMJson(result.ID); err != nil {
			logger.L.Warn().Err(err).Uint("rid", result.ID).Msg("host_power_vm_json_write_failed")
		}
		s.emitLeftPanelRefresh(fmt.Sprintf("vm_stop_%d", result.ID))
	}
	return results
}

func stopVMsForHost(
	ctx context.Context,
	ops hostVMStopOps,
	requests []powerServiceInterfaces.StopRequest,
	force <-chan struct{},
	interval time.Duration,
) []powerServiceInterfaces.StopResult {
	type waiting struct {
		index    int
		domain   libvirt.Domain
		deadline time.Time
	}

	results := make([]powerServiceInterfaces.StopResult, len(requests))
	pending := []waiting{}
	for i, request := range requests {
		results[i].ID = request.ID
		domain, err := ops.lookup(request.ID)
		if err != nil {
			if libvirtServiceInterfaces.IsDomainNotFoundError(err) {
				results[i].Outcome = powerServiceInterfaces.StopOutcomeAlreadyStopped
			} else {
				results[i].Err = fmt.Errorf("vm_lookup_failed: %w", err)
			}
			continue
		}
		if state, err := ops.state(domain); err == nil && state == int32(libvirt.DomainShutoff) {
			results[i].Outcome = powerServiceInterfaces.StopOutcomeAlreadyStopped
			continue
		}
		window := powerServiceInterfaces.GracefulWindow(ctx, request.Timeout)
		if powerServiceInterfaces.Forced(ctx, force) || window <= 0 {
			results[i] = destroyVMForHost(ops, domain, request.ID)
			continue
		}
		if err := ops.shutdown(domain); err != nil {
			if libvirtServiceInterfaces.IsDomainNotFoundError(err) {
				results[i].Outcome = powerServiceInterfaces.StopOutcomeStopped
				continue
			}
			results[i] = destroyVMForHost(ops, domain, request.ID)
			continue
		}
		pending = append(pending, waiting{index: i, domain: domain, deadline: time.Now().Add(window)})
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for len(pending) > 0 {
		select {
		case <-ctx.Done():
		case <-force:
		case <-ticker.C:
		}
		now, forceAll := time.Now(), powerServiceInterfaces.Forced(ctx, force)
		remaining := pending[:0]
		for _, item := range pending {
			state, err := ops.state(item.domain)
			if (err == nil && state == int32(libvirt.DomainShutoff)) || libvirtServiceInterfaces.IsDomainNotFoundError(err) {
				results[item.index].Outcome = powerServiceInterfaces.StopOutcomeStopped
				continue
			}
			if forceAll || !now.Before(item.deadline) {
				results[item.index] = destroyVMForHost(ops, item.domain, requests[item.index].ID)
				continue
			}
			remaining = append(remaining, item)
		}
		pending = remaining
	}
	return results
}

func destroyVMForHost(ops hostVMStopOps, domain libvirt.Domain, rid uint) powerServiceInterfaces.StopResult {
	result := powerServiceInterfaces.StopResult{ID: rid, Outcome: powerServiceInterfaces.StopOutcomeForced}
	if err := ops.destroy(domain); err != nil {
		state, stateErr := ops.state(domain)
		if (stateErr == nil && state == int32(libvirt.DomainShutoff)) || libvirtServiceInterfaces.IsDomainNotFoundError(stateErr) {
			return result
		}
		return powerServiceInterfaces.StopResult{ID: rid, Err: fmt.Errorf("vm_force_stop_failed: %w", err)}
	}
	return result
}
