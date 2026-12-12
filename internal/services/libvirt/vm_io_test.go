// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package libvirt

import (
	"errors"
	"math"
	"testing"
	"time"

	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	"github.com/digitalocean/go-libvirt"
)

func stubVMIOClock(t *testing.T) *time.Time {
	t.Helper()
	original := vmIONow
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	vmIONow = func() time.Time { return now }
	t.Cleanup(func() { vmIONow = original })
	return &now
}

func stubKstats(t *testing.T, names map[string]string, values map[string]uint64) {
	t.Helper()
	originalString, originalUint := vmKstatString, vmKstatUint64
	vmKstatString = func(name string) (string, error) {
		if value, ok := names[name]; ok {
			return value, nil
		}
		return "", errors.New("unknown oid")
	}
	vmKstatUint64 = func(name string) (uint64, error) {
		if value, ok := values[name]; ok {
			return value, nil
		}
		return 0, errors.New("unknown oid")
	}
	t.Cleanup(func() {
		vmKstatString, vmKstatUint64 = originalString, originalUint
	})
}

func seedDisk(t *testing.T, service *Service, vm vmModels.VM, dataset string, storageType vmModels.VMStorageType, enable bool) {
	t.Helper()
	record := vmModels.VMStorageDataset{Pool: "tank", Name: dataset}
	if err := service.DB.Create(&record).Error; err != nil {
		t.Fatalf("seed dataset: %v", err)
	}
	storage := vmModels.Storage{VMID: vm.ID, Type: storageType, Enable: enable, DatasetID: &record.ID}
	if err := service.DB.Create(&storage).Error; err != nil {
		t.Fatalf("seed storage: %v", err)
	}
}

func rate(t *testing.T, label string, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s = nil, want %v", label, want)
	}
	if math.Abs(*got-want) > 1e-9 {
		t.Fatalf("%s = %v, want %v", label, *got, want)
	}
}

func TestStoreVMUsageRecordsDiskAndNetworkRates(t *testing.T) {
	service, vms := newVMUsageTestService(t, 101)
	seedDisk(t, service, vms[0], "tank/vm/101/zvol-1", vmModels.VMStorageTypeZVol, true)
	seedDisk(t, service, vms[0], "tank/vm/101/raw-2", vmModels.VMStorageTypeRaw, true)
	seedDisk(t, service, vms[0], "tank/shared", vmModels.VMStorageTypeFilesystem, true)
	seedDisk(t, service, vms[0], "tank/vm/101/zvol-3", vmModels.VMStorageTypeZVol, false)

	waits := 0
	stubVMUsageSleep(t, &waits)
	now := stubVMIOClock(t)

	pass, calls := 0, 0
	asked := map[string]bool{}
	service.vmUsageSource = fakeVMUsageSource{
		info: func(libvirt.Domain) (vmUsageDomainInfo, error) {
			calls++
			return vmUsageDomainInfo{state: libvirt.DomainRunning, vcpus: 1, cpuTime: uint64(calls) * 1e9, maxMemKB: 1 << 20}, nil
		},
		memory: func(libvirt.Domain) (uint64, uint64, error) { return 1 << 19, 1 << 20, nil },
		disk: func(dataset string) (vmIOCounter, error) {
			asked[dataset] = true
			base := uint64(pass) * 1000
			if dataset == "tank/vm/101/raw-2" {
				return vmIOCounter{in: 5000 + base, out: 7000 + 2*base}, nil
			}
			return vmIOCounter{in: 1000 + base, out: 3000 + base}, nil
		},
		network: func(libvirt.Domain) (map[string]vmIOCounter, error) {
			return map[string]vmIOCounter{"vnet0": {in: 100 + uint64(pass)*400, out: 200 + uint64(pass)*800}}, nil
		},
	}

	if err := service.StoreVMUsage(); err != nil {
		t.Fatalf("first pass: %v", err)
	}
	pass++
	*now = now.Add(10 * time.Second)
	if err := service.StoreVMUsage(); err != nil {
		t.Fatalf("second pass: %v", err)
	}

	if asked["tank/shared"] || asked["tank/vm/101/zvol-3"] {
		t.Fatalf("read counters for shared folders or disabled disks: %v", asked)
	}

	var rows []vmModels.VMStats
	if err := service.DB.Order("id ASC").Find(&rows).Error; err != nil {
		t.Fatalf("load stats: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("stats rows = %d, want 2", len(rows))
	}
	first := rows[0]
	if first.DiskReadBytesPerSecond != nil || first.DiskWriteBytesPerSecond != nil ||
		first.NetworkReceiveBytesPerSecond != nil || first.NetworkSendBytesPerSecond != nil {
		t.Fatalf("first sample has rates without a previous reading: %+v", first)
	}
	second := rows[1]
	rate(t, "disk read", second.DiskReadBytesPerSecond, 200)
	rate(t, "disk write", second.DiskWriteBytesPerSecond, 300)
	rate(t, "network receive", second.NetworkReceiveBytesPerSecond, 40)
	rate(t, "network send", second.NetworkSendBytesPerSecond, 80)

	snapshot := service.MetricsSnapshot()
	if len(snapshot.Items) != 1 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	guest := snapshot.Items[0]
	if !guest.DiskReadBytes.Available || guest.DiskReadBytes.Value != 8000 ||
		guest.DiskWrittenBytes.Value != 13000 ||
		!guest.NetworkReceivedBytes.Available || guest.NetworkReceivedBytes.Value != 500 ||
		guest.NetworkSentBytes.Value != 1000 {
		t.Fatalf("exported counters = %+v", guest)
	}
}

func TestStoreVMUsageLeavesUnmeasuredRatesEmpty(t *testing.T) {
	service, _ := newVMUsageTestService(t, 102)
	waits := 0
	stubVMUsageSleep(t, &waits)
	now := stubVMIOClock(t)

	service.vmUsageSource = fakeVMUsageSource{
		info:   twoPassInfo(1, 1<<20),
		memory: func(libvirt.Domain) (uint64, uint64, error) { return 1 << 19, 1 << 20, nil },
		network: func(libvirt.Domain) (map[string]vmIOCounter, error) {
			return map[string]vmIOCounter{}, nil
		},
	}
	for range 2 {
		if err := service.StoreVMUsage(); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(15 * time.Second)
	}

	var rows []vmModels.VMStats
	if err := service.DB.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.DiskReadBytesPerSecond != nil || row.NetworkReceiveBytesPerSecond != nil {
			t.Fatalf("VM without disks or tap NICs got rates: %+v", row)
		}
	}
	guest := service.MetricsSnapshot().Items[0]
	if guest.DiskReadBytes.Available || guest.NetworkReceivedBytes.Available {
		t.Fatalf("exported counters that were never read: %+v", guest)
	}
}

func TestStoppedVMStartsRatesAfresh(t *testing.T) {
	service, vms := newVMUsageTestService(t, 103)
	seedDisk(t, service, vms[0], "tank/vm/103/zvol-1", vmModels.VMStorageTypeZVol, true)
	waits := 0
	stubVMUsageSleep(t, &waits)
	now := stubVMIOClock(t)

	states := []libvirt.DomainState{libvirt.DomainRunning, libvirt.DomainShutoff, libvirt.DomainRunning}
	pass, calls := 0, 0
	service.vmUsageSource = fakeVMUsageSource{
		info: func(libvirt.Domain) (vmUsageDomainInfo, error) {
			calls++
			return vmUsageDomainInfo{state: states[pass], vcpus: 1, cpuTime: uint64(calls) * 1e9, maxMemKB: 1 << 20}, nil
		},
		memory: func(libvirt.Domain) (uint64, uint64, error) { return 1 << 19, 1 << 20, nil },
		disk: func(string) (vmIOCounter, error) {
			return vmIOCounter{in: uint64(pass) * 1e6, out: uint64(pass) * 1e6}, nil
		},
	}
	for pass = range states {
		if err := service.StoreVMUsage(); err != nil {
			t.Fatal(err)
		}
		*now = now.Add(15 * time.Second)
	}

	var rows []vmModels.VMStats
	if err := service.DB.Order("id ASC").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("stats rows = %d, want one per running pass", len(rows))
	}
	if last := rows[len(rows)-1]; last.DiskReadBytesPerSecond != nil {
		t.Fatalf("first sample after a stop reused the old baseline: %v", *last.DiskReadBytesPerSecond)
	}
}

func TestIORatesSkipResetsAndNewDevices(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	previous := vmIOReading{
		at:   start,
		disk: map[string]vmIOCounter{"a": {in: 100, out: 100}, "b": {in: 900, out: 900}},
		net:  map[string]vmIOCounter{"vnet0": {in: 5000, out: 5000}},
	}
	current := vmIOReading{
		at:   start.Add(4 * time.Second),
		disk: map[string]vmIOCounter{"a": {in: 500, out: 300}, "b": {in: 10, out: 10}, "c": {in: 1e9, out: 1e9}},
		net:  map[string]vmIOCounter{"vnet0": {in: 10, out: 10}},
	}
	rates := ioRates(previous, current)
	rate(t, "disk read", rates.diskRead, 100)
	rate(t, "disk write", rates.diskWrite, 50)
	if rates.netIn != nil || rates.netOut != nil {
		t.Fatalf("reset NIC produced a rate: %v %v", *rates.netIn, *rates.netOut)
	}

	if same := ioRates(current, current); same.diskRead != nil {
		t.Fatal("zero elapsed time produced a rate")
	}
	if first := ioRates(vmIOReading{}, current); first.diskRead != nil {
		t.Fatal("missing previous reading produced a rate")
	}
}

func TestDatasetIOFollowsObjsetChanges(t *testing.T) {
	now := stubVMIOClock(t)
	names := map[string]string{"kstat.zfs.tank.dataset.objset-0x10.dataset_name": "tank/vm/1/zvol-1"}
	values := map[string]uint64{
		"kstat.zfs.tank.dataset.objset-0x10.nread":    10,
		"kstat.zfs.tank.dataset.objset-0x10.nwritten": 20,
		"kstat.zfs.tank.dataset.objset-0x2a.nread":    30,
		"kstat.zfs.tank.dataset.objset-0x2a.nwritten": 40,
	}
	stubKstats(t, names, values)

	resolved := 0
	ids := []uint64{0x10, 0x2a}
	service := &Service{objsetResolver: func(dataset string) (uint64, error) {
		if dataset != "tank/vm/1/zvol-1" {
			t.Fatalf("resolved %q", dataset)
		}
		id := ids[min(resolved, len(ids)-1)]
		resolved++
		return id, nil
	}}

	for range 2 {
		counter, err := service.datasetIO("tank/vm/1/zvol-1")
		if err != nil || counter != (vmIOCounter{in: 10, out: 20}) {
			t.Fatalf("counter = %+v, %v", counter, err)
		}
	}
	if resolved != 1 {
		t.Fatalf("objsetid resolved %d times, want once while it matches", resolved)
	}

	delete(names, "kstat.zfs.tank.dataset.objset-0x10.dataset_name")
	names["kstat.zfs.tank.dataset.objset-0x10.dataset_name"] = "tank/other"
	names["kstat.zfs.tank.dataset.objset-0x2a.dataset_name"] = "tank/vm/1/zvol-1"
	counter, err := service.datasetIO("tank/vm/1/zvol-1")
	if err != nil || counter != (vmIOCounter{in: 30, out: 40}) {
		t.Fatalf("after the objset changed: %+v, %v", counter, err)
	}

	failing := &Service{objsetResolver: func(string) (uint64, error) {
		resolved++
		return 0, errors.New("zfs get failed")
	}}
	resolved = 0
	for range 3 {
		if _, err := failing.datasetIO("tank/gone"); err == nil {
			t.Fatal("expected an error for an unresolvable dataset")
		}
	}
	if resolved != 1 {
		t.Fatalf("failed resolution retried %d times within the delay, want 1", resolved)
	}
	*now = now.Add(objsetRetryDelay + time.Second)
	_, _ = failing.datasetIO("tank/gone")
	if resolved != 2 {
		t.Fatalf("failed resolution not retried after the delay: %d", resolved)
	}
}

func TestTapCountersReadOnlyNamedHostTaps(t *testing.T) {
	desc := `<domain><devices>
		<interface type='user'><mac address='aa:aa:aa:aa:aa:01'/><target dev='slirp0'/></interface>
		<interface type='bridge'><source bridge='bridge0'/></interface>
		<interface type='bridge'><source bridge='bridge0'/><target dev='vnet0'/></interface>
		<interface type='bridge'><source bridge='bridge1'/><target dev='vnet1'/></interface>
		<interface type='bridge'><source bridge='bridge1'/><target dev='vnet2'/></interface>
	</devices></domain>`
	asked := []string{}
	counters, err := tapCounters(desc, func(dev string) (int64, int64, error) {
		asked = append(asked, dev)
		switch dev {
		case "vnet0":
			return 11, 22, nil
		case "vnet1":
			return 0, 0, errors.New("gone")
		default:
			return -1, -1, nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 3 || asked[0] != "vnet0" {
		t.Fatalf("asked for %v, want only the named bridge taps", asked)
	}
	if len(counters) != 1 || counters["vnet0"] != (vmIOCounter{in: 11, out: 22}) {
		t.Fatalf("counters = %+v", counters)
	}
	if _, err := tapCounters("<domain", nil); err == nil {
		t.Fatal("expected a parse error")
	}
}

func TestStoreVMUsageDropsBaselinesForMissingVMs(t *testing.T) {
	service, vms := newVMUsageTestService(t, 104)
	waits := 0
	stubVMUsageSleep(t, &waits)
	stubVMIOClock(t)
	service.swapVMIO(9999, vmIOReading{at: time.Now(), disk: map[string]vmIOCounter{"gone": {}}})
	service.vmUsageSource = fakeVMUsageSource{
		info:   twoPassInfo(1, 1<<20),
		memory: func(libvirt.Domain) (uint64, uint64, error) { return 1 << 19, 1 << 20, nil },
	}
	if err := service.StoreVMUsage(); err != nil {
		t.Fatal(err)
	}
	if _, ok := service.vmIO[9999]; ok {
		t.Fatal("kept the baseline of a VM that no longer exists")
	}
	if _, ok := service.vmIO[vms[0].ID]; !ok {
		t.Fatal("dropped the baseline of a running VM")
	}
}
