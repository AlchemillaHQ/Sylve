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
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
)

type ServiceHandle interface {
	UpdateText(text map[string]string, r Responder)
	Service() Service
}

type serviceHandle struct {
	current atomic.Pointer[Service]
	removed bool
}

func newServiceHandle(srv Service) *serviceHandle {
	h := &serviceHandle{}
	h.set(srv)
	return h
}

func (h *serviceHandle) service() *Service {
	return h.current.Load()
}

func (h *serviceHandle) set(srv Service) {
	h.current.Store(&srv)
}

func (h *serviceHandle) UpdateText(text map[string]string, r Responder) {
	updated := h.Service()
	updated.Text, updated.TextEntries = text, nil
	h.set(updated)

	msg := new(dns.Msg)
	msg.Answer = []dns.RR{TXT(updated)}
	msg.Response = true
	msg.Authoritative = true

	setAnswerCacheFlushBit(msg)

	rr := r.(*responder)
	for _, iface := range updated.Interfaces() {
		resp := &Response{msg: msg, iface: iface}
		go func() {
			rr.conn.SendResponse(resp)
			time.Sleep(1 * time.Second)
			rr.conn.SendResponse(resp)
		}()
	}
}

func (h *serviceHandle) Service() Service {
	return *h.service()
}

func (h *serviceHandle) IPv4s() []net.IP {
	var result []net.IP

	for _, ip := range h.service().IPs {
		if ip.To4() != nil {
			result = append(result, ip)
		}
	}

	return result
}

func (h *serviceHandle) IPv6s() []net.IP {
	var result []net.IP

	for _, ip := range h.service().IPs {
		if ip.To16() != nil {
			result = append(result, ip)
		}
	}

	return result
}
