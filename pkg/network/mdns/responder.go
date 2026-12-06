// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package dnssd

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

type ReadFunc func(*Request)

type Responder interface {
	Add(srv Service) (ServiceHandle, error)
	Remove(srv ServiceHandle)
	Respond(ctx context.Context) error
	Debug(ctx context.Context, fn ReadFunc)
	Close()
}

const legacyUnicastTTL uint32 = 10

type responder struct {
	isRunning bool
	ctx       context.Context

	conn      MDNSConn
	unmanaged []*serviceHandle
	managed   []*serviceHandle

	mutex     *sync.Mutex
	truncated *Request
	random    *rand.Rand
	upIfaces  []string
	watcher   LinkWatcher
	probe     func(context.Context, Service) (Service, error)
	reprobe   func(context.Context, Service) (Service, error)
}

func NewResponder() (Responder, error) {
	conn, err := newMDNSConn()
	if err != nil {
		return nil, err
	}

	r := newResponder(conn)
	r.watcher = newPlatformLinkWatcher()
	return r, nil
}

func newResponder(conn MDNSConn) *responder {
	return &responder{
		isRunning: false,
		conn:      conn,
		unmanaged: []*serviceHandle{},
		managed:   []*serviceHandle{},
		mutex:     &sync.Mutex{},
		random:    rand.New(rand.NewSource(time.Now().UnixNano())),
		upIfaces:  []string{},
		probe:     ProbeService,
		reprobe:   ReprobeService,
	}
}

func (r *responder) Remove(h ServiceHandle) {
	handle, ok := h.(*serviceHandle)
	if !ok {
		return
	}

	r.mutex.Lock()
	defer r.mutex.Unlock()
	handle.removed = true
	r.unmanaged = withoutHandle(r.unmanaged, handle)
	if managed := withoutHandle(r.managed, handle); len(managed) != len(r.managed) {
		r.managed = managed
		r.unannounce([]*Service{handle.service()}, false)
	}
}

func withoutHandle(handles []*serviceHandle, handle *serviceHandle) []*serviceHandle {
	for i, h := range handles {
		if h == handle {
			return append(handles[:i:i], handles[i+1:]...)
		}
	}
	return handles
}

func (r *responder) Add(srv Service) (ServiceHandle, error) {
	r.mutex.Lock()
	if !r.isRunning {
		defer r.mutex.Unlock()
		return r.addUnmanaged(srv), nil
	}
	ctx := r.ctx
	r.mutex.Unlock()

	probed, err := r.probe(ctx, srv)
	if err != nil {
		return nil, err
	}

	r.mutex.Lock()
	defer r.mutex.Unlock()
	if !r.isRunning {
		return nil, errors.New("mdns responder stopped")
	}
	h := r.addManaged(probed)
	r.announce([]*serviceHandle{h})
	return h, nil
}

func (r *responder) Respond(ctx context.Context) error {
	return r.respondReady(ctx, nil)
}

// RespondReady behaves like Respond and reports whether initial service
// registration succeeded before entering the response loop.
func (r *responder) RespondReady(ctx context.Context, ready chan<- error) error {
	return r.respondReady(ctx, ready)
}

func (r *responder) respondReady(ctx context.Context, ready chan<- error) error {
	defer r.Close()

	r.mutex.Lock()
	r.isRunning = true
	r.ctx = ctx
	err := r.registerUnmanaged(ctx)
	r.mutex.Unlock()

	if err != nil {
		if ready != nil {
			ready <- err
		}
		return err
	}
	if ready != nil {
		ready <- nil
	}

	watchCtx, stopWatcher := context.WithCancel(ctx)
	defer stopWatcher()

	var watcherWG sync.WaitGroup
	if r.watcher != nil {
		watcherWG.Add(1)
		go func() {
			defer watcherWG.Done()
			r.handleLinkUpdates(watchCtx)
		}()
	}

	err = r.respond(ctx)
	stopWatcher()
	watcherWG.Wait()
	return err
}

func (r *responder) registerUnmanaged(ctx context.Context) error {
	pending := r.unmanaged
	probed := make([]Service, len(pending))
	errs := make([]error, len(pending))
	var wg sync.WaitGroup
	for i, h := range pending {
		wg.Add(1)
		go func() {
			defer wg.Done()
			probed[i], errs[i] = r.probe(ctx, h.Service())
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}

	for i, h := range pending {
		h.set(probed[i])
		r.managed = append(r.managed, h)
	}
	r.unmanaged = []*serviceHandle{}
	r.announce(pending)
	return nil
}

func (r *responder) Close() {
	r.mutex.Lock()
	if r.isRunning {
		r.isRunning = false
		r.unannounce(services(r.managed), true)
	}
	r.mutex.Unlock()
	r.conn.Close()
}

func (r *responder) handleLinkUpdates(ctx context.Context) {
	if ch, err := r.watcher.Subscribe(ctx); err == nil && ch != nil {
		r.reannounceOn(ch)
	}
	if ctx.Err() == nil {
		r.reannounceOn(pollLinks(ctx))
	}
}

func (r *responder) reannounceOn(ch <-chan LinkUpdate) {
	for range ch {
		r.mutex.Lock()
		if joiner, ok := r.conn.(interface{ joinGroups() }); ok {
			joiner.joinGroups()
		}
		r.announce(r.managed)
		r.mutex.Unlock()
	}
}

func (r *responder) announce(handles []*serviceHandle) {
	for _, h := range handles {
		service := h.service()
		for _, iface := range service.Interfaces() {
			go r.announceAtInterface(h, service, iface)
		}
	}
}

func (r *responder) announceAtInterface(h *serviceHandle, service *Service, iface *net.Interface) {
	ips := service.IPsAtInterface(iface)
	if len(ips) == 0 {
		return
	}

	var answer []dns.RR
	answer = append(answer, SRV(*service))
	answer = append(answer, PTR(*service))
	answer = append(answer, TXT(*service))
	answer = append(answer, aOrAaaaFilter(service, iface)...)

	msg := new(dns.Msg)
	msg.Answer = answer
	msg.Response = true
	msg.Authoritative = true

	setAnswerCacheFlushBit(msg)

	resp := &Response{msg: msg, iface: iface}

	r.conn.SendResponse(resp)
	time.Sleep(1 * time.Second)

	r.mutex.Lock()
	current := r.isRunning && !h.removed && h.service() == service
	r.mutex.Unlock()
	if current {
		r.conn.SendResponse(resp)
	}
}

func (r *responder) addManaged(srv Service) *serviceHandle {
	h := newServiceHandle(srv)
	r.managed = append(r.managed, h)
	return h
}

func (r *responder) addUnmanaged(srv Service) *serviceHandle {
	h := newServiceHandle(srv)
	r.unmanaged = append(r.unmanaged, h)
	return h
}

func (r *responder) respond(ctx context.Context) error {
	if !r.isRunning {
		return fmt.Errorf("isRunning should be true before calling respond()")
	}

	readCtx, readCancel := context.WithCancel(ctx)
	defer readCancel()
	ch := r.conn.Read(readCtx)

	for {
		select {
		case req := <-ch:
			r.mutex.Lock()
			r.handleRequest(req)
			r.mutex.Unlock()

		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (r *responder) handleRequest(req *Request) {
	if len(r.managed) == 0 {
		return
	}

	if req.msg.Truncated {
		r.truncated = req
		return
	}

	if r.truncated != nil && r.truncated.from.IP.Equal(req.from.IP) {
		msgs := []*dns.Msg{r.truncated.msg, req.msg}
		r.truncated = nil
		req.msg = mergeMsgs(msgs)
	}

	if !req.msg.Response {
		r.handleQuery(req)
		return
	}

	for _, h := range append([]*serviceHandle(nil), r.managed...) {
		if isConflictingResponse(req, h.service()) {
			r.managed = withoutHandle(r.managed, h)
			r.startReprobe(h)
		}
	}
}

func (r *responder) startReprobe(h *serviceHandle) {
	ctx := r.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	conflicted := h.Service()
	go func() {
		probed, err := r.reprobe(ctx, conflicted)
		r.mutex.Lock()
		defer r.mutex.Unlock()
		if err != nil || !r.isRunning || h.removed {
			return
		}
		h.set(probed)
		r.managed = append(r.managed, h)
		r.announce([]*serviceHandle{h})
	}()
}

func (r *responder) unannounce(services []*Service, withHost bool) {
	if len(services) == 0 {
		return
	}

	msgs := map[string]*Response{}
	seen := map[string]bool{}
	for _, srv := range services {
		for _, iface := range srv.Interfaces() {
			if len(srv.IPsAtInterface(iface)) == 0 {
				continue
			}
			records := []dns.RR{PTR(*srv), SRV(*srv), TXT(*srv)}
			if withHost {
				records = append(records, aOrAaaaFilter(srv, iface)...)
			}

			resp, ok := msgs[iface.Name]
			if !ok {
				msg := new(dns.Msg)
				msg.Response = true
				msg.Authoritative = true
				resp = &Response{msg: msg, iface: iface}
				msgs[iface.Name] = resp
			}
			for _, rr := range records {
				rr.Header().Ttl = 0
				key := iface.Name + "\x00" + rr.String()
				if seen[key] {
					continue
				}
				seen[key] = true
				resp.msg.Answer = append(resp.msg.Answer, rr)
			}
		}
	}

	if len(msgs) == 0 {
		return
	}
	for _, resp := range msgs {
		r.conn.SendResponse(resp)
	}
	time.Sleep(250 * time.Millisecond)
	for _, resp := range msgs {
		r.conn.SendResponse(resp)
	}
}

func (r *responder) handleQuery(req *Request) {
	var visible []*Service
	for _, h := range r.managed {
		srv := h.service()
		if req.iface != nil && !srv.IsVisibleAtInterface(req.iface.Name) {
			continue
		}
		visible = append(visible, srv)
	}

	legacy := isLegacyUnicastSource(req.from)
	for _, q := range req.msg.Question {
		msgs := []*dns.Msg{}
		shared := false
		for _, srv := range visible {
			if msg, isShared := r.handleQuestion(q, req, *srv); msg != nil {
				msgs = append(msgs, msg)
				shared = shared || isShared
			}
		}

		msg := mergeMsgs(msgs)
		msg.SetReply(req.msg)
		msg.Response = true
		msg.Authoritative = true

		if len(msg.Answer) == 0 {
			continue
		}

		if legacy {
			msg.Question = []dns.Question{q}
			for _, rr := range append(append([]dns.RR(nil), msg.Answer...), msg.Extra...) {
				if rr.Header().Ttl > legacyUnicastTTL {
					rr.Header().Ttl = legacyUnicastTTL
				}
			}
		} else {
			msg.Question = nil
		}

		resp := &Response{msg: msg, iface: req.iface}
		if isUnicastQuestion(q) || legacy {
			resp.addr = req.from
		}
		if shared && resp.addr == nil {
			delay := time.Duration(r.random.Intn(101)+20) * time.Millisecond
			go func() {
				time.Sleep(delay)
				r.conn.SendResponse(resp)
			}()
			continue
		}
		r.conn.SendResponse(resp)
	}
}

func (r *responder) handleQuestion(q dns.Question, req *Request, srv Service) (*dns.Msg, bool) {
	wants := func(rrtype uint16) bool {
		return q.Qtype == dns.TypeANY || q.Qtype == rrtype
	}
	legacy := isLegacyUnicastSource(req.from)

	resp := new(dns.Msg)
	shared := false
	switch strings.ToLower(q.Name) {
	case strings.ToLower(srv.ServiceName()):
		if !wants(dns.TypePTR) {
			return nil, false
		}
		ptr := PTR(srv)
		resp.Answer = []dns.RR{ptr}

		extra := []dns.RR{SRV(srv), TXT(srv)}

		extra = append(extra, aOrAaaaFilter(&srv, req.iface)...)

		if nsec := NSEC(ptr, srv, req.iface); nsec != nil {
			extra = append(extra, nsec)
		}

		resp.Extra = extra
		shared = true

	case strings.ToLower(srv.EscapedServiceInstanceName()):
		if wants(dns.TypeSRV) {
			resp.Answer = append(resp.Answer, SRV(srv))
			resp.Extra = append(resp.Extra, aOrAaaaFilter(&srv, req.iface)...)
			if nsec := NSEC(SRV(srv), srv, req.iface); nsec != nil {
				resp.Extra = append(resp.Extra, nsec)
			}
		}
		if wants(dns.TypeTXT) {
			resp.Answer = append(resp.Answer, TXT(srv))
		}
		if len(resp.Answer) == 0 {
			return nil, false
		}

		if !legacy {
			setAnswerCacheFlushBit(resp)
		}

	case strings.ToLower(srv.Hostname()):
		for _, rr := range aOrAaaaFilter(&srv, req.iface) {
			if wants(rr.Header().Rrtype) {
				resp.Answer = append(resp.Answer, rr)
			} else {
				resp.Extra = append(resp.Extra, rr)
			}
		}
		if len(resp.Answer) == 0 {
			return nil, false
		}

		if nsec := NSEC(SRV(srv), srv, req.iface); nsec != nil {
			resp.Extra = append(resp.Extra, nsec)
		}

		if !legacy {
			setAnswerCacheFlushBit(resp)
		}

	case strings.ToLower(srv.ServicesMetaQueryName()):
		if !wants(dns.TypePTR) {
			return nil, false
		}
		resp.Answer = []dns.RR{DNSSDServicesPTR(srv)}
		shared = true

	default:
		return nil, false
	}

	resp.Answer = remove(req.msg.Answer, resp.Answer)

	resp.SetReply(req.msg)
	if !legacy {
		resp.Question = nil
	}
	resp.Response = true
	resp.Authoritative = true

	return resp, shared
}

func services(hs []*serviceHandle) []*Service {
	var result []*Service
	for _, h := range hs {
		result = append(result, h.service())
	}

	return result
}

func isConflictingResponse(req *Request, service *Service) bool {
	as, aaaas, srvs := splitRecords(filterRecords(req, service))
	return len(as) > 0 || len(aaaas) > 0 || len(srvs) > 0
}

func aOrAaaaFilter(service *Service, iface *net.Interface) []dns.RR {
	var result []dns.RR
	switch service.AdvertiseIPType {
	case IPv4:
		for _, a := range A(*service, iface) {
			result = append(result, a)
		}
	case IPv6:
		for _, aaaa := range AAAA(*service, iface) {
			result = append(result, aaaa)
		}
	default:
		for _, a := range A(*service, iface) {
			result = append(result, a)
		}
		for _, aaaa := range AAAA(*service, iface) {
			result = append(result, aaaa)
		}
	}
	return result
}
