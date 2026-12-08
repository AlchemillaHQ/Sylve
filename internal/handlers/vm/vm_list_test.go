// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package libvirtHandlers

import (
	"testing"
	"time"

	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	"github.com/digitalocean/go-libvirt"
)

func TestVMListShowsPendingActionsAndFreshUsage(t *testing.T) {
	now := time.Now()
	vms := []vmModels.VM{
		{ID: 1, RID: 100, State: libvirt.DomainRunning},
		{ID: 2, RID: 200, State: libvirt.DomainRunning},
		{ID: 3, RID: 300, State: libvirt.DomainShutoff},
	}
	tasks := []taskModels.GuestLifecycleTask{
		{GuestType: "vm", GuestID: 100, Action: "shutdown", OverrideRequested: true},
		{GuestType: "vm", GuestID: 100, Action: "start"},
	}
	usage := map[uint]vmModels.VMStats{
		1:   {VMID: 1, CPUUsage: 12, CreatedAt: now.Add(-20 * time.Second)},
		2:   {VMID: 2, CPUUsage: 34, CreatedAt: now.Add(-2 * time.Minute)},
		3:   {VMID: 3, CPUUsage: 56, CreatedAt: now.Add(-5 * time.Second)},
		100: {VMID: 100, CPUUsage: 78, CreatedAt: now},
	}

	applyVMListRuntime(vms, tasks, usage, now)

	if vms[0].PendingAction != "shutdown" || !vms[0].OverrideRequested || vms[1].PendingAction != "" {
		t.Fatalf("pending actions: %+v", vms)
	}
	if vms[0].Usage == nil || vms[0].Usage.CPUUsage != 12 {
		t.Fatalf("running VM with a fresh sample: usage = %+v", vms[0].Usage)
	}
	if vms[1].Usage != nil {
		t.Fatalf("a stale sample was shown: %+v", vms[1].Usage)
	}
	if vms[2].Usage != nil {
		t.Fatalf("a stopped VM shows usage: %+v", vms[2].Usage)
	}
}
