// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package dnssd

import (
	"net"
	"sync"
	"time"
)

// Every packet the responder handles asks for the interface list and its
// addresses, and on FreeBSD both are route-table sysctls (net.Interfaces and
// Interface.Addrs). On a host with many interfaces a busy link turns those
// walks into the responder's dominant cost, so snapshot them briefly. Link
// changes drop the snapshot; a one second stale answer is harmless for mDNS.
const ifaceSnapshotTTL = time.Second

var (
	ifaceList = net.Interfaces
	ifaceAddr = func(iface *net.Interface) ([]net.Addr, error) {
		return iface.Addrs()
	}

	snapshotMu   sync.Mutex
	snapshotData ifaceSnapshot
)

type ifaceSnapshot struct {
	at    time.Time
	ifs   []net.Interface
	addrs map[string][]net.Addr
}

func (s *ifaceSnapshot) stale() bool {
	return s.ifs == nil || time.Since(s.at) >= ifaceSnapshotTTL
}

func (s *ifaceSnapshot) reset() {
	*s = ifaceSnapshot{}
}

func (s *ifaceSnapshot) store(ifs []net.Interface) {
	s.at = time.Now()
	s.ifs = ifs
	s.addrs = make(map[string][]net.Addr, len(ifs))
}

// snapshotInterfaces returns the interface list, re-reading it only when the
// snapshot is stale. The returned slice is shared and must not be modified.
func snapshotInterfaces() ([]net.Interface, error) {
	snapshotMu.Lock()
	defer snapshotMu.Unlock()

	if !snapshotData.stale() {
		return snapshotData.ifs, nil
	}

	ifs, err := ifaceList()
	if err != nil {
		snapshotData.reset()
		return nil, err
	}

	snapshotData.store(ifs)
	return ifs, nil
}

func snapshotInterfaceAddrs(iface *net.Interface) ([]net.Addr, error) {
	if iface == nil {
		return nil, nil
	}

	snapshotMu.Lock()
	defer snapshotMu.Unlock()

	if snapshotData.stale() {
		ifs, err := ifaceList()
		if err != nil {
			snapshotData.reset()
			return nil, err
		}

		snapshotData.store(ifs)
	}

	if addrs, ok := snapshotData.addrs[iface.Name]; ok {
		return addrs, nil
	}

	addrs, err := ifaceAddr(iface)
	if err != nil {
		return nil, err
	}

	snapshotData.addrs[iface.Name] = addrs
	return addrs, nil
}

func snapshotInterfaceByName(name string) *net.Interface {
	ifs, err := snapshotInterfaces()
	if err != nil {
		return nil
	}

	for i := range ifs {
		if ifs[i].Name == name {
			return &ifs[i]
		}
	}

	return nil
}

func invalidateIfaceSnapshot() {
	snapshotMu.Lock()
	snapshotData.reset()
	snapshotMu.Unlock()
}
