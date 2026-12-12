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
	"encoding/xml"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	"github.com/alchemillahq/sylve/internal/metrics"
	"github.com/alchemillahq/sylve/pkg/utils/sysctl"
	"github.com/digitalocean/go-libvirt"
)

type vmIOCounter struct {
	in  uint64
	out uint64
}

type vmIOReading struct {
	at   time.Time
	disk map[string]vmIOCounter
	net  map[string]vmIOCounter
}

type vmIORates struct {
	diskRead  *float64
	diskWrite *float64
	netIn     *float64
	netOut    *float64
}

type objsetEntry struct {
	id       uint64
	failedAt time.Time
}

const objsetRetryDelay = 5 * time.Minute

var (
	errObjsetMismatch = errors.New("objset_kstat_mismatch")

	vmKstatString = sysctl.GetString
	vmKstatUint64 = sysctl.GetUint64
	vmIONow       = time.Now
)

type liveDomainInterfaces struct {
	Interfaces []struct {
		Type   string `xml:"type,attr"`
		Target struct {
			Dev string `xml:"dev,attr"`
		} `xml:"target"`
	} `xml:"devices>interface"`
}

func (src libvirtVMUsageSource) DatasetIO(dataset string) (vmIOCounter, error) {
	return src.service.datasetIO(dataset)
}

func (src libvirtVMUsageSource) InterfaceIO(domain libvirt.Domain) (map[string]vmIOCounter, error) {
	conn := src.service.conn()
	desc, err := conn.DomainGetXMLDesc(domain, 0)
	if err != nil {
		return nil, err
	}
	return tapCounters(desc, func(dev string) (int64, int64, error) {
		rx, _, _, _, tx, _, _, _, err := conn.DomainInterfaceStats(domain, dev)
		return rx, tx, err
	})
}

func tapCounters(desc string, stats func(dev string) (int64, int64, error)) (map[string]vmIOCounter, error) {
	var live liveDomainInterfaces
	if err := xml.Unmarshal([]byte(desc), &live); err != nil {
		return nil, fmt.Errorf("failed_to_parse_domain_xml: %w", err)
	}
	counters := make(map[string]vmIOCounter)
	for _, iface := range live.Interfaces {
		dev := strings.TrimSpace(iface.Target.Dev)
		if dev == "" || iface.Type == "user" {
			continue
		}
		rx, tx, err := stats(dev)
		if err != nil || rx < 0 || tx < 0 {
			continue
		}
		counters[dev] = vmIOCounter{in: uint64(rx), out: uint64(tx)}
	}
	return counters, nil
}

func (s *Service) datasetIO(dataset string) (vmIOCounter, error) {
	pool, _, _ := strings.Cut(dataset, "/")
	if pool == "" || strings.Contains(pool, ".") {
		return vmIOCounter{}, fmt.Errorf("unsupported_pool_name: %q", pool)
	}

	id, err := s.objsetID(dataset, false)
	if err != nil {
		return vmIOCounter{}, err
	}
	counter, err := readDatasetKstat(pool, id, dataset)
	if errors.Is(err, errObjsetMismatch) {
		if id, err = s.objsetID(dataset, true); err != nil {
			return vmIOCounter{}, err
		}
		counter, err = readDatasetKstat(pool, id, dataset)
	}
	return counter, err
}

func readDatasetKstat(pool string, id uint64, dataset string) (vmIOCounter, error) {
	prefix := fmt.Sprintf("kstat.zfs.%s.dataset.objset-0x%x.", pool, id)
	name, err := vmKstatString(prefix + "dataset_name")
	if err != nil || strings.TrimRight(name, "\x00") != dataset {
		return vmIOCounter{}, errObjsetMismatch
	}
	read, err := vmKstatUint64(prefix + "nread")
	if err != nil {
		return vmIOCounter{}, err
	}
	written, err := vmKstatUint64(prefix + "nwritten")
	if err != nil {
		return vmIOCounter{}, err
	}
	return vmIOCounter{in: read, out: written}, nil
}

func (s *Service) objsetID(dataset string, refresh bool) (uint64, error) {
	s.objsetMu.Lock()
	defer s.objsetMu.Unlock()

	entry, cached := s.objsets[dataset]
	if cached && entry.id != 0 && !refresh {
		return entry.id, nil
	}
	if cached && entry.id == 0 && vmIONow().Sub(entry.failedAt) < objsetRetryDelay {
		return 0, fmt.Errorf("objsetid_unavailable: %s", dataset)
	}

	id, err := s.resolveObjsetID(dataset)
	if s.objsets == nil {
		s.objsets = make(map[string]objsetEntry)
	}
	if err != nil || id == 0 {
		s.objsets[dataset] = objsetEntry{failedAt: vmIONow()}
		if err == nil {
			err = fmt.Errorf("objsetid_unavailable: %s", dataset)
		}
		return 0, err
	}
	s.objsets[dataset] = objsetEntry{id: id}
	return id, nil
}

func (s *Service) resolveObjsetID(dataset string) (uint64, error) {
	if s.objsetResolver != nil {
		return s.objsetResolver(dataset)
	}
	if s.GZFS == nil || s.GZFS.ZFS == nil {
		return 0, errors.New("zfs_client_unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	property, err := s.GZFS.ZFS.GetProperty(ctx, dataset, "objsetid")
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSpace(property.Value), 10, 64)
}

func (s *Service) vmDiskDatasets(vmIDs []uint) (map[uint][]string, error) {
	datasets := make(map[uint][]string, len(vmIDs))
	if len(vmIDs) == 0 {
		return datasets, nil
	}
	var storages []vmModels.Storage
	if err := s.DB.
		Preload("Dataset").
		Where("vm_id IN ? AND enable = ? AND type IN ?", vmIDs, true,
			[]vmModels.VMStorageType{vmModels.VMStorageTypeZVol, vmModels.VMStorageTypeRaw}).
		Find(&storages).Error; err != nil {
		return nil, fmt.Errorf("failed_to_get_vm_disk_datasets: %w", err)
	}
	for _, storage := range storages {
		if name := strings.TrimSpace(storage.Dataset.Name); name != "" {
			datasets[storage.VMID] = append(datasets[storage.VMID], name)
		}
	}
	return datasets, nil
}

func readVMIO(source vmUsageDomainSource, domain libvirt.Domain, datasets []string) vmIOReading {
	reading := vmIOReading{at: vmIONow(), disk: make(map[string]vmIOCounter)}
	for _, dataset := range datasets {
		if counter, err := source.DatasetIO(dataset); err == nil {
			reading.disk[dataset] = counter
		}
	}
	if counters, err := source.InterfaceIO(domain); err == nil {
		reading.net = counters
	}
	return reading
}

func (r vmIOReading) totals(guest *metrics.VM) {
	if len(r.disk) > 0 {
		in, out := sumIO(r.disk)
		guest.DiskReadBytes = metrics.OptionalValue{Value: float64(in), Available: true}
		guest.DiskWrittenBytes = metrics.OptionalValue{Value: float64(out), Available: true}
	}
	if len(r.net) > 0 {
		in, out := sumIO(r.net)
		guest.NetworkReceivedBytes = metrics.OptionalValue{Value: float64(in), Available: true}
		guest.NetworkSentBytes = metrics.OptionalValue{Value: float64(out), Available: true}
	}
}

func sumIO(counters map[string]vmIOCounter) (uint64, uint64) {
	var in, out uint64
	for _, counter := range counters {
		in += counter.in
		out += counter.out
	}
	return in, out
}

func ioRates(previous, current vmIOReading) vmIORates {
	elapsed := current.at.Sub(previous.at).Seconds()
	if previous.at.IsZero() || elapsed <= 0 {
		return vmIORates{}
	}
	var rates vmIORates
	rates.diskRead, rates.diskWrite = deviceRates(previous.disk, current.disk, elapsed)
	rates.netIn, rates.netOut = deviceRates(previous.net, current.net, elapsed)
	return rates
}

func deviceRates(previous, current map[string]vmIOCounter, elapsed float64) (*float64, *float64) {
	var in, out uint64
	matched := false
	for key, now := range current {
		before, ok := previous[key]
		if !ok || now.in < before.in || now.out < before.out {
			continue
		}
		in += now.in - before.in
		out += now.out - before.out
		matched = true
	}
	if !matched {
		return nil, nil
	}
	inRate := float64(in) / elapsed
	outRate := float64(out) / elapsed
	return &inRate, &outRate
}

func (s *Service) swapVMIO(vmID uint, reading vmIOReading) vmIOReading {
	s.vmIOMu.Lock()
	defer s.vmIOMu.Unlock()
	if s.vmIO == nil {
		s.vmIO = make(map[uint]vmIOReading)
	}
	previous := s.vmIO[vmID]
	s.vmIO[vmID] = reading
	return previous
}

func (s *Service) forgetVMIO(vmID uint) {
	s.vmIOMu.Lock()
	defer s.vmIOMu.Unlock()
	delete(s.vmIO, vmID)
}

func (s *Service) keepVMIO(active map[uint]struct{}) {
	s.vmIOMu.Lock()
	defer s.vmIOMu.Unlock()
	for vmID := range s.vmIO {
		if _, ok := active[vmID]; !ok {
			delete(s.vmIO, vmID)
		}
	}
}
