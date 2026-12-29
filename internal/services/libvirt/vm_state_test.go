// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package libvirt

import (
	"testing"

	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	libvirtServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/libvirt"
	"github.com/alchemillahq/sylve/internal/testutil"
	"github.com/digitalocean/go-libvirt"
)

func TestDomainStateHoldsDevices(t *testing.T) {
	holding := map[libvirt.DomainState]bool{
		libvirt.DomainNostate:     false,
		libvirt.DomainRunning:     true,
		libvirt.DomainBlocked:     true,
		libvirt.DomainPaused:      true,
		libvirt.DomainShutdown:    true,
		libvirt.DomainShutoff:     false,
		libvirt.DomainCrashed:     false,
		libvirt.DomainPmsuspended: true,
	}
	for state, want := range holding {
		if got := domainStateHoldsDevices(state); got != want {
			t.Errorf("domainStateHoldsDevices(%d) = %t, want %t", state, got, want)
		}
	}
}

func TestApplyDomainStatesUpdatesSliceElements(t *testing.T) {
	vms := []vmModels.VM{
		{RID: 101, State: libvirt.DomainRunning},
		{RID: 102, State: libvirt.DomainRunning},
	}
	states := []libvirtServiceInterfaces.DomainState{{
		Domain: "101",
		State:  libvirt.DomainShutoff,
	}}

	applyDomainStates(vms, states, true)

	if vms[0].State != libvirt.DomainShutoff {
		t.Fatalf("VM 101 state = %d, want %d", vms[0].State, libvirt.DomainShutoff)
	}
	if vms[1].State != 0 {
		t.Fatalf("VM 102 state = %d, want unknown state 0", vms[1].State)
	}
}

func TestApplyDomainStatesTellsMissingDomainsFromAnUnreachableLibvirt(t *testing.T) {
	vms := []vmModels.VM{{RID: 101}, {RID: 102}}
	states := []libvirtServiceInterfaces.DomainState{{Domain: "101", State: libvirt.DomainRunning}}

	applyDomainStates(vms, states, true)
	if vms[0].Orphaned || vms[0].StateUnknown || !vms[1].Orphaned || vms[1].StateUnknown {
		t.Fatalf("with libvirt reachable: %+v", vms)
	}

	applyDomainStates(vms, nil, false)
	for _, vm := range vms {
		if vm.Orphaned || !vm.StateUnknown || vm.State != 0 {
			t.Fatalf("with libvirt unreachable: %+v", vm)
		}
	}
}

func TestLatestVMUsageReturnsTheNewestSamplePerVM(t *testing.T) {
	svc := &Service{DB: testutil.NewSQLiteTestDB(t, &vmModels.VMStats{})}
	for _, stat := range []vmModels.VMStats{
		{VMID: 7, CPUUsage: 10},
		{VMID: 9, CPUUsage: 20},
		{VMID: 7, CPUUsage: 30},
		{VMID: 9, CPUUsage: 40},
		{VMID: 7, CPUUsage: 50},
	} {
		if err := svc.DB.Create(&stat).Error; err != nil {
			t.Fatal(err)
		}
	}

	usage, err := svc.LatestVMUsage()
	if err != nil {
		t.Fatal(err)
	}
	if len(usage) != 2 || usage[7].CPUUsage != 50 || usage[9].CPUUsage != 40 {
		t.Fatalf("latest usage = %+v", usage)
	}
}
