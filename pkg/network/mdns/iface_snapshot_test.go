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
	"testing"
)

func stubInterfaceSnapshot(t *testing.T) (enumerations, addrReads *int) {
	t.Helper()

	originalList, originalAddr := ifaceList, ifaceAddr
	enumerations, addrReads = new(int), new(int)

	ifaceList = func() ([]net.Interface, error) {
		*enumerations++
		return []net.Interface{
			{Name: "em0", Flags: net.FlagUp | net.FlagMulticast},
			{Name: "lo0", Flags: net.FlagUp | net.FlagLoopback},
		}, nil
	}
	ifaceAddr = func(iface *net.Interface) ([]net.Addr, error) {
		*addrReads++
		return []net.Addr{&net.IPNet{IP: net.ParseIP("192.0.2.10"), Mask: net.CIDRMask(24, 32)}}, nil
	}

	invalidateIfaceSnapshot()
	t.Cleanup(func() {
		ifaceList, ifaceAddr = originalList, originalAddr
		invalidateIfaceSnapshot()
	})

	return enumerations, addrReads
}

func TestInterfaceSnapshotIsReusedUntilInvalidated(t *testing.T) {
	enumerations, addrReads := stubInterfaceSnapshot(t)

	for i := 0; i < 3; i++ {
		if got := MulticastInterfaces(); len(got) != 1 || got[0].Name != "em0" {
			t.Fatalf("MulticastInterfaces() = %v, want only em0", got)
		}
	}

	if *enumerations != 1 {
		t.Fatalf("interface list read %d times, want 1", *enumerations)
	}
	if *addrReads != 1 {
		t.Fatalf("interface addresses read %d times, want 1", *addrReads)
	}

	invalidateIfaceSnapshot()

	if got := MulticastInterfaces(); len(got) != 1 {
		t.Fatalf("MulticastInterfaces() after invalidation = %v, want one interface", got)
	}
	if *enumerations != 2 {
		t.Fatalf("interface list read %d times after invalidation, want 2", *enumerations)
	}
}

func TestServiceIPsAtInterfaceUsesSnapshot(t *testing.T) {
	_, addrReads := stubInterfaceSnapshot(t)

	service := &Service{ifaceIPs: map[string][]net.IP{}}
	iface := &net.Interface{Name: "em0", Flags: net.FlagUp | net.FlagMulticast}

	for i := 0; i < 4; i++ {
		ips := service.IPsAtInterface(iface)
		if len(ips) != 1 || !ips[0].Equal(net.ParseIP("192.0.2.10")) {
			t.Fatalf("IPsAtInterface() = %v, want 192.0.2.10", ips)
		}
	}

	if *addrReads != 1 {
		t.Fatalf("interface addresses read %d times, want 1", *addrReads)
	}
}

func TestSnapshotInterfaceByName(t *testing.T) {
	stubInterfaceSnapshot(t)

	iface := snapshotInterfaceByName("lo0")
	if iface == nil || iface.Name != "lo0" {
		t.Fatalf("snapshotInterfaceByName(lo0) = %v, want lo0", iface)
	}
	if iface := snapshotInterfaceByName("missing0"); iface != nil {
		t.Fatalf("snapshotInterfaceByName(missing0) = %v, want nil", iface)
	}
}
