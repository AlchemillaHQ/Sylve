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
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
	"github.com/digitalocean/go-libvirt"
)

const (
	testDomainRunning = int32(libvirt.DomainRunning)
	testDomainShutoff = int32(libvirt.DomainShutoff)
)

type fakeHostVMOps struct {
	mu          sync.Mutex
	states      map[uint]int32
	missing     map[uint]bool
	stopAfter   map[uint]int
	polls       map[uint]int
	requested   map[uint]bool
	destroyErr  map[uint]error
	shutdowns   []uint
	destroys    []uint
	shutdownErr map[uint]error
}

func newFakeHostVMOps() *fakeHostVMOps {
	return &fakeHostVMOps{
		states:      map[uint]int32{},
		missing:     map[uint]bool{},
		stopAfter:   map[uint]int{},
		polls:       map[uint]int{},
		requested:   map[uint]bool{},
		destroyErr:  map[uint]error{},
		shutdownErr: map[uint]error{},
	}
}

func ridOf(domain libvirt.Domain) uint {
	rid, _ := strconv.Atoi(domain.Name)
	return uint(rid)
}

func (f *fakeHostVMOps) lookup(rid uint) (libvirt.Domain, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.missing[rid] {
		return libvirt.Domain{}, errors.New("Domain not found: no domain with matching name")
	}
	return libvirt.Domain{Name: strconv.Itoa(int(rid))}, nil
}

func (f *fakeHostVMOps) state(domain libvirt.Domain) (int32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rid := ridOf(domain)
	if f.requested[rid] {
		f.polls[rid]++
		if after, ok := f.stopAfter[rid]; ok && f.polls[rid] >= after {
			f.states[rid] = testDomainShutoff
		}
	}
	return f.states[rid], nil
}

func (f *fakeHostVMOps) shutdown(domain libvirt.Domain) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	rid := ridOf(domain)
	f.shutdowns = append(f.shutdowns, rid)
	if err := f.shutdownErr[rid]; err != nil {
		return err
	}
	f.requested[rid] = true
	return nil
}

func (f *fakeHostVMOps) destroy(domain libvirt.Domain) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	rid := ridOf(domain)
	f.destroys = append(f.destroys, rid)
	if err := f.destroyErr[rid]; err != nil {
		return err
	}
	f.states[rid] = testDomainShutoff
	return nil
}

func resultsByID(results []powerServiceInterfaces.StopResult) map[uint]powerServiceInterfaces.StopResult {
	byID := map[uint]powerServiceInterfaces.StopResult{}
	for _, result := range results {
		byID[result.ID] = result
	}
	return byID
}

func TestStopVMsForHostOutcomes(t *testing.T) {
	ops := newFakeHostVMOps()
	ops.states[1], ops.stopAfter[1] = testDomainRunning, 2
	ops.states[2] = testDomainRunning
	ops.states[3] = testDomainShutoff
	ops.missing[4] = true
	ops.states[5] = testDomainRunning
	ops.destroyErr[5] = errors.New("destroy refused")
	ops.states[6] = testDomainRunning
	ops.shutdownErr[6] = errors.New("acpi unavailable")

	results := resultsByID(stopVMsForHost(context.Background(), ops, []powerServiceInterfaces.StopRequest{
		{ID: 1, Timeout: time.Second},
		{ID: 2, Timeout: 30 * time.Millisecond},
		{ID: 3, Timeout: time.Second},
		{ID: 4, Timeout: time.Second},
		{ID: 5, Timeout: 30 * time.Millisecond},
		{ID: 6, Timeout: time.Second},
	}, nil, 5*time.Millisecond))

	want := map[uint]string{
		1: powerServiceInterfaces.StopOutcomeStopped,
		2: powerServiceInterfaces.StopOutcomeForced,
		3: powerServiceInterfaces.StopOutcomeAlreadyStopped,
		4: powerServiceInterfaces.StopOutcomeAlreadyStopped,
		6: powerServiceInterfaces.StopOutcomeForced,
	}
	for rid, outcome := range want {
		if results[rid].Err != nil || results[rid].Outcome != outcome {
			t.Fatalf("vm %d = %+v, want %s", rid, results[rid], outcome)
		}
	}
	if results[5].Err == nil {
		t.Fatalf("vm 5 = %+v, want a force-stop error", results[5])
	}
	for _, rid := range ops.shutdowns {
		if rid == 3 || rid == 4 {
			t.Fatalf("vm %d was already off but got an ACPI shutdown", rid)
		}
	}
}

func TestStopVMsForHostForceAndDeadline(t *testing.T) {
	ops := newFakeHostVMOps()
	ops.states[1] = testDomainRunning
	force := make(chan struct{})
	time.AfterFunc(30*time.Millisecond, func() { close(force) })
	started := time.Now()
	results := stopVMsForHost(context.Background(), ops, []powerServiceInterfaces.StopRequest{{ID: 1, Timeout: time.Minute}}, force, 5*time.Millisecond)
	if results[0].Outcome != powerServiceInterfaces.StopOutcomeForced || time.Since(started) > 5*time.Second {
		t.Fatalf("forced stop = %+v after %s", results[0], time.Since(started))
	}

	ops = newFakeHostVMOps()
	ops.states[2] = testDomainRunning
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	results = stopVMsForHost(expired, ops, []powerServiceInterfaces.StopRequest{{ID: 2, Timeout: time.Minute}}, nil, 5*time.Millisecond)
	if results[0].Outcome != powerServiceInterfaces.StopOutcomeForced || len(ops.shutdowns) != 0 {
		t.Fatalf("past-deadline stop = %+v, shutdowns %v; want an immediate destroy", results[0], ops.shutdowns)
	}
}

func TestVMStartRefusedWhilePowerOperationDrains(t *testing.T) {
	s := &Service{}
	s.SetStartAdmission(func() error { return powerServiceInterfaces.ErrHostPowerOperationActive })
	for _, action := range []string{"start", "reboot"} {
		if err := s.lvVMActionLocked(vmModels.VM{RID: 101}, action, ""); !errors.Is(err, powerServiceInterfaces.ErrHostPowerOperationActive) {
			t.Fatalf("%s error = %v, want node_power_operation_active", action, err)
		}
	}
	if err := s.lvVMActionLocked(vmModels.VM{RID: 101}, "stop", ""); errors.Is(err, powerServiceInterfaces.ErrHostPowerOperationActive) {
		t.Fatal("stop was refused by the start admission")
	}
}
