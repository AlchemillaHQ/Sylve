// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package dnssd

import (
	"cmp"
	"context"
	"errors"
	"math/rand"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/miekg/dns"
)

func ProbeService(ctx context.Context, srv Service) (Service, error) {
	conn, err := newMDNSConn(srv.Ifaces...)

	if err != nil {
		return srv, err
	}

	defer conn.close()

	probeCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	delay := time.Duration(r.Intn(250)) * time.Millisecond
	time.Sleep(delay)

	return probeService(probeCtx, conn, srv, 250*time.Millisecond, false)
}

func ReprobeService(ctx context.Context, srv Service) (Service, error) {
	conn, err := newMDNSConn(srv.Ifaces...)

	if err != nil {
		return srv, err
	}

	defer conn.close()
	return probeService(ctx, conn, srv, 250*time.Millisecond, true)
}

func probeService(ctx context.Context, conn MDNSConn, srv Service, delay time.Duration, probeOnce bool) (s Service, e error) {
	candidate := srv.Copy()
	prevConflict := probeConflict{}
	readCtx, readCancel := context.WithCancel(ctx)
	defer readCancel()
	requests := conn.Read(readCtx)

	numHostConflicts := 0
	numNameConflicts := 0

	for i := 1; i <= 100; i++ {
		drainProbeRequests(requests)
		conflict, err := probe(ctx, conn, requests, *candidate)
		if err != nil {
			e = err
			return
		}

		if conflict.hasNone() {
			s = *candidate
			return
		}

		candidate = candidate.Copy()

		if conflict.hostname && (prevConflict.hostname || probeOnce) {
			numHostConflicts++
			candidate.Host = incrementHostname(candidate.Host, numHostConflicts+1)
			conflict.hostname = false
		}

		if conflict.serviceName && (prevConflict.serviceName || probeOnce) {
			numNameConflicts++
			candidate.Name = incrementServiceName(candidate.Name, numNameConflicts+1)
			conflict.serviceName = false
		}

		prevConflict = conflict

		if conflict.hasAny() {
			delay = 1 * time.Second
		}

		time.Sleep(delay)
	}

	return srv, errors.New("mdns probing kept finding conflicts")
}

func probe(ctx context.Context, conn MDNSConn, requests <-chan *Request, service Service) (conflict probeConflict, err error) {
	var queries []*Query
	for _, iface := range service.Interfaces() {
		queries = append(queries, probeQuery(service, iface))
	}

	queryTime := time.After(1 * time.Millisecond)
	queriesCount := 1

	for {
		select {
		case rsp, ok := <-requests:
			if !ok {
				return conflict, context.Canceled
			}

			if rsp.iface == nil {
				continue
			}

			found := probeConflictsIn(rsp, service)
			conflict.hostname = conflict.hostname || found.hostname
			conflict.serviceName = conflict.serviceName || found.serviceName

		case <-ctx.Done():
			err = ctx.Err()
			return

		case <-queryTime:
			if conflict.hasAny() {
				return conflict, err
			}

			if queriesCount > 3 {
				return
			}

			queriesCount++
			for _, q := range queries {
				conn.SendQuery(q)
			}

			queryTime = time.After(250 * time.Millisecond)
		}
	}
}

func probeConflictsIn(rsp *Request, service Service) probeConflict {
	if rsp.msg.Response {
		as, aaaas, srvs := splitRecords(filterRecords(rsp, &service))
		return probeConflict{
			hostname:    len(as) > 0 || len(aaaas) > 0,
			serviceName: len(srvs) > 0,
		}
	}

	authority := &Request{msg: &dns.Msg{Ns: rsp.msg.Ns}, from: rsp.from, iface: rsp.iface}
	theirAs, theirAAAAs, theirSRVs := splitRecords(filterRecords(authority, &service))
	ourAs := A(service, rsp.iface)
	ourAAAAs := AAAA(service, rsp.iface)

	var conflict probeConflict
	if len(theirAs) > 0 && len(ourAs) > 0 && areDenyingAs(theirAs, ourAs) {
		conflict.hostname = true
	}
	if len(theirAAAAs) > 0 && len(ourAAAAs) > 0 && areDenyingAAAAs(theirAAAAs, ourAAAAs) {
		conflict.hostname = true
	}
	ours := SRV(service)
	conflict.serviceName = slices.ContainsFunc(theirSRVs, func(theirs *dns.SRV) bool {
		return isDenyingSRV(theirs, ours)
	})
	return conflict
}

func drainProbeRequests(requests <-chan *Request) {
	for {
		select {
		case _, ok := <-requests:
			if !ok {
				return
			}
		default:
			return
		}
	}
}

func probeQuery(service Service, iface *net.Interface) *Query {
	msg := new(dns.Msg)

	instanceQ := dns.Question{
		Name:   service.EscapedServiceInstanceName(),
		Qtype:  dns.TypeANY,
		Qclass: dns.ClassINET,
	}

	hostQ := dns.Question{
		Name:   service.Hostname(),
		Qtype:  dns.TypeANY,
		Qclass: dns.ClassINET,
	}

	msg.Question = []dns.Question{instanceQ, hostQ}

	srv := SRV(service)
	as := A(service, iface)
	aaaas := AAAA(service, iface)

	var authority = []dns.RR{srv}
	for _, a := range as {
		authority = append(authority, a)
	}
	for _, aaaa := range aaaas {
		authority = append(authority, aaaa)
	}
	msg.Ns = authority

	return &Query{msg: msg, iface: iface}
}

type probeConflict struct {
	hostname    bool
	serviceName bool
}

func (pr probeConflict) hasNone() bool {
	return !pr.hostname && !pr.serviceName
}

func (pr probeConflict) hasAny() bool {
	return pr.hostname || pr.serviceName
}

func areDenyingAs(this []*dns.A, that []*dns.A) bool {
	theirs := make([]net.IP, 0, len(this))
	for _, a := range this {
		theirs = append(theirs, a.A.To4())
	}
	ours := make([]net.IP, 0, len(that))
	for _, a := range that {
		ours = append(ours, a.A.To4())
	}
	return compareIPSets(theirs, ours) > 0
}

func areDenyingAAAAs(this []*dns.AAAA, that []*dns.AAAA) bool {
	theirs := make([]net.IP, 0, len(this))
	for _, aaaa := range this {
		theirs = append(theirs, aaaa.AAAA.To16())
	}
	ours := make([]net.IP, 0, len(that))
	for _, aaaa := range that {
		ours = append(ours, aaaa.AAAA.To16())
	}
	return compareIPSets(theirs, ours) > 0
}

func compareIPSets(this []net.IP, that []net.IP) int {
	slices.SortFunc(this, compareIP)
	slices.SortFunc(that, compareIP)
	for i := range min(len(this), len(that)) {
		if c := compareIP(this[i], that[i]); c != 0 {
			return c
		}
	}
	return cmp.Compare(len(this), len(that))
}

func isDenyingSRV(this *dns.SRV, that *dns.SRV) bool {
	if strings.EqualFold(this.Hdr.Name, that.Hdr.Name) {
		if !isValidRR(this) {
			return true
		}

		switch compareSRV(this, that) {
		case -1:
		case 1:
			return true
		default:
		}
	}

	return false
}

func isValidRR(rr dns.RR) bool {
	switch r := rr.(type) {
	case *dns.A:
		return !net.IPv4zero.Equal(r.A)
	case *dns.AAAA:
		return !net.IPv6zero.Equal(r.AAAA)
	case *dns.SRV:
		return len(r.Target) > 0 && r.Port != 0
	default:
	}

	return true
}

func compareIP(this net.IP, that net.IP) int {
	count := len(this)
	if count > len(that) {
		count = len(that)
	}

	for i := 0; i < count; i++ {
		if this[i] < that[i] {
			return -1
		} else if this[i] > that[i] {
			return 1
		}
	}

	if len(this) < len(that) {
		return -1
	} else if len(this) > len(that) {
		return 1
	}
	return 0
}

func compareSRV(this *dns.SRV, that *dns.SRV) int {
	if this.Priority < that.Priority {
		return -1
	} else if this.Priority > that.Priority {
		return 1
	}

	if this.Weight < that.Weight {
		return -1
	} else if this.Weight > that.Weight {
		return 1
	}

	if this.Port < that.Port {
		return -1
	} else if this.Port > that.Port {
		return 1
	}

	return strings.Compare(this.Target, that.Target)
}
