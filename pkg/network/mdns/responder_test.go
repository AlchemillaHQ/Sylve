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
	"net"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/miekg/dns"
)

func TestRespondClosesConnectionAfterRegistrationFailure(t *testing.T) {
	conn := newTestConn()
	responder := newResponder(conn)
	responder.probe = func(context.Context, Service) (Service, error) {
		return Service{}, errors.New("probe failed")
	}

	service, err := NewService(Config{Name: "Test", Type: "_test._tcp", Port: 1234})
	if err != nil {
		t.Fatalf("failed to create service: %v", err)
	}
	if _, err := responder.Add(service); err != nil {
		t.Fatalf("failed to add service: %v", err)
	}

	if err := responder.Respond(context.Background()); err == nil {
		t.Fatal("expected registration failure")
	}

	select {
	case <-conn.closed:
	default:
		t.Fatal("responder connection was not closed")
	}
	if responder.isRunning {
		t.Fatal("responder remained marked as running")
	}
}

func TestRespondReadyReportsRegistrationResult(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			iface, err := loopbackInterface()
			if err != nil {
				t.Fatal(err)
			}

			conn := newTestConn()
			conn.iface = iface
			responder := newResponder(conn)
			service, err := NewService(Config{
				Name:   "Test",
				Type:   "_test._tcp",
				Port:   1234,
				Ifaces: []string{iface.Name},
			})
			if err != nil {
				t.Fatalf("failed to create service: %v", err)
			}
			service.ifaceIPs = map[string][]net.IP{
				iface.Name: {net.IPv4(192, 0, 2, 1)},
			}
			responder.addManaged(service)

			ctx, cancel := context.WithCancel(t.Context())
			ready := make(chan error, 1)
			done := make(chan error, 1)
			go func() {
				done <- responder.RespondReady(ctx, ready)
			}()

			if err := <-ready; err != nil {
				t.Fatalf("unexpected readiness error: %v", err)
			}
			started := time.Now()
			cancel()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatalf("expected canceled responder, got %v", err)
			}
			if elapsed := time.Since(started); elapsed != 250*time.Millisecond {
				t.Fatalf("logical goodbye duration = %s, want 250ms", elapsed)
			}
			if got := len(conn.sent); got != 2 {
				t.Fatalf("goodbye packets = %d, want 2", got)
			}
			for range 2 {
				msg := <-conn.sent
				types := map[uint16]bool{}
				for _, rr := range msg.Answer {
					if rr.Header().Ttl != 0 {
						t.Fatalf("goodbye record kept a TTL: %v", rr)
					}
					types[rr.Header().Rrtype] = true
				}
				if !types[dns.TypePTR] || !types[dns.TypeSRV] || !types[dns.TypeTXT] || !types[dns.TypeA] {
					t.Fatalf("goodbye is missing records: %v", msg)
				}
			}
		})
	})

	t.Run("failure", func(t *testing.T) {
		conn := newTestConn()
		responder := newResponder(conn)
		responder.probe = func(context.Context, Service) (Service, error) {
			return Service{}, errors.New("probe failed")
		}
		service, err := NewService(Config{Name: "Test", Type: "_test._tcp", Port: 1234})
		if err != nil {
			t.Fatalf("failed to create service: %v", err)
		}
		if _, err := responder.Add(service); err != nil {
			t.Fatalf("failed to add service: %v", err)
		}

		ready := make(chan error, 1)
		done := make(chan error, 1)
		go func() {
			done <- responder.RespondReady(context.Background(), ready)
		}()

		if err := <-ready; err == nil || err.Error() != "probe failed" {
			t.Fatalf("expected readiness failure, got %v", err)
		}
		if err := <-done; err == nil || err.Error() != "probe failed" {
			t.Fatalf("expected responder failure, got %v", err)
		}
	})
}

func TestRemove(t *testing.T) {
	cfg := Config{
		Name: "Test",
		Type: "_asdf._tcp",
		Port: 1234,
	}
	si, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}

	msg := new(dns.Msg)
	msg.Answer = []dns.RR{SRV(si), TXT(si)}

	answers := []dns.RR{SRV(si), TXT(si), PTR(si)}
	unknown := remove(msg.Answer, answers)

	if x := len(unknown); x != 1 {
		t.Fatal(x)
	}

	rr := unknown[0]
	if _, ok := rr.(*dns.PTR); !ok {
		t.Fatal("Invalid type", rr)
	}
}

func TestRegisterServiceWithExplicitIP(t *testing.T) {
	cfg := Config{
		Host:   "Computer",
		Name:   "Test",
		Type:   "_asdf._tcp",
		Domain: "local",
		Port:   12345,
		Ifaces: []string{"lo0"},
	}
	sv, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	sv.ifaceIPs = map[string][]net.IP{
		"lo0": {net.IP{192, 168, 0, 123}},
	}

	synctest.Test(t, func(t *testing.T) {
		srv := resolveTestService(t, sv)

		if is, want := srv.Name, "Test"; is != want {
			t.Fatalf("%v != %v", is, want)
		}

		if is, want := srv.Type, "_asdf._tcp"; is != want {
			t.Fatalf("%v != %v", is, want)
		}

		if is, want := srv.Host, "Computer"; is != want {
			t.Fatalf("%v != %v", is, want)
		}

		ips := srv.IPsAtInterface(&net.Interface{Name: "lo0"})
		if is, want := len(ips), 1; is != want {
			t.Fatalf("%v != %v", is, want)
		}

		if is, want := ips[0].String(), "192.168.0.123"; is != want {
			t.Fatalf("%v != %v", is, want)
		}
	})
}

type expectedIP struct {
	advType  IPType
	expected []net.IP
}

func TestRegisterServiceWithSpecifiedAdvertisedIP(t *testing.T) {
	v4 := net.IP{192, 168, 0, 123}
	v6 := net.ParseIP("fe80::1")

	var expectedIPs = map[string]expectedIP{
		"v4 only":            {IPv4, []net.IP{v4}},
		"v6 only":            {IPv6, []net.IP{v6}},
		"both / unspecified": {IPType(0), []net.IP{v4, v6}},
	}

	for name, expected := range expectedIPs {
		t.Run(name, func(t *testing.T) {
			cfg := Config{
				Host:            "Computer",
				Name:            "Test",
				Type:            "_asdf._tcp",
				Domain:          "local",
				Port:            12345,
				Ifaces:          []string{"lo0"},
				AdvertiseIPType: expected.advType,
			}
			sv, err := NewService(cfg)
			if err != nil {
				t.Fatal(err)
			}
			sv.ifaceIPs = map[string][]net.IP{
				"lo0": {v4, v6},
			}

			synctest.Test(t, func(t *testing.T) {
				srv := resolveTestService(t, sv)

				if is, want := srv.Name, "Test"; is != want {
					t.Fatalf("%v != %v", is, want)
				}

				if is, want := srv.Type, "_asdf._tcp"; is != want {
					t.Fatalf("%v != %v", is, want)
				}

				if is, want := srv.Host, "Computer"; is != want {
					t.Fatalf("%v != %v", is, want)
				}

				ips := srv.IPsAtInterface(&net.Interface{Name: "lo0"})
				if is, want := len(ips), len(expected.expected); is != want {
					t.Fatalf("%v != %v", is, want)
				}

				for i, ip := range ips { // this should always be the same order as a records are processed before aaaa records
					if is, want := ip, expected.expected[i]; !is.Equal(want) {
						t.Fatalf("%v != %v", is, want)
					}
				}
			})
		})
	}
}

func resolveTestService(t *testing.T, service Service) Service {
	t.Helper()

	iface, err := loopbackInterface()
	if err != nil {
		t.Fatal(err)
	}

	conn := newTestConn()
	otherConn := newTestConn()
	conn.iface = iface
	otherConn.iface = iface
	connectTestConns(conn, otherConn)
	defer otherConn.Close()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	responder := newResponder(conn)
	responder.addManaged(service)
	ready := make(chan error, 1)
	done := make(chan error, 1)
	go func() {
		done <- responder.RespondReady(ctx, ready)
	}()
	if err := <-ready; err != nil {
		t.Fatalf("start responder: %v", err)
	}

	resolved, err := lookupInstance(ctx, service.EscapedServiceInstanceName(), otherConn)
	if err != nil {
		t.Fatalf("resolve service: %v", err)
	}

	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("stop responder: %v", err)
	}
	return resolved
}

func newQueryTestResponder(t *testing.T, ifaces ...string) (*responder, *testConn, Service) {
	t.Helper()
	conn := newTestConn()
	r := newResponder(conn)
	srv, err := NewService(Config{Name: "Café", Type: "_http._tcp", Host: "zeus", Port: 80, Ifaces: ifaces})
	if err != nil {
		t.Fatal(err)
	}
	srv.ifaceIPs = map[string][]net.IP{
		"lo0": {net.IPv4(192, 0, 2, 1), net.ParseIP("2001:db8::1")},
		"em0": {net.IPv4(198, 51, 100, 1)},
	}
	r.addManaged(srv)
	return r, conn, srv
}

func testQuery(t *testing.T, name string, qtype uint16, port int, iface string) *Request {
	t.Helper()
	msg := new(dns.Msg)
	msg.Question = []dns.Question{{Name: name, Qtype: qtype, Qclass: dns.ClassINET}}
	packed, err := msg.Pack()
	if err != nil {
		t.Fatal(err)
	}
	parsed := new(dns.Msg)
	if err := parsed.Unpack(packed); err != nil {
		t.Fatal(err)
	}
	return &Request{msg: parsed, from: &net.UDPAddr{IP: net.IPv4(192, 0, 2, 50), Port: port}, iface: &net.Interface{Name: iface}}
}

func sentMessages(conn *testConn) []*dns.Msg {
	var msgs []*dns.Msg
	for {
		select {
		case msg := <-conn.sent:
			msgs = append(msgs, msg)
		default:
			return msgs
		}
	}
}

func recordTypes(rrs []dns.RR) []uint16 {
	var types []uint16
	for _, rr := range rrs {
		types = append(types, rr.Header().Rrtype)
	}
	return types
}

func TestRespondsToNonASCIIInstanceNames(t *testing.T) {
	r, conn, srv := newQueryTestResponder(t)
	r.handleQuery(testQuery(t, srv.EscapedServiceInstanceName(), dns.TypeSRV, 5353, "lo0"))
	if msgs := sentMessages(conn); len(msgs) != 1 || len(msgs[0].Answer) != 1 {
		t.Fatalf("an SRV question for Café got %v", msgs)
	}
	if name, _, _ := parseServiceInstanceName(srv.EscapedServiceInstanceName()); name != "Café" {
		t.Fatalf("parsed name = %q", name)
	}
}

func TestQueriesFromOtherInterfacesGetNoAnswer(t *testing.T) {
	r, conn, srv := newQueryTestResponder(t, "lo0")
	r.handleQuery(testQuery(t, srv.EscapedServiceInstanceName(), dns.TypeSRV, 5353, "em0"))
	if msgs := sentMessages(conn); len(msgs) != 0 {
		t.Fatalf("a service limited to lo0 answered on em0: %v", msgs)
	}
	r.handleQuery(testQuery(t, srv.EscapedServiceInstanceName(), dns.TypeSRV, 5353, "lo0"))
	if msgs := sentMessages(conn); len(msgs) != 1 {
		t.Fatalf("answers on lo0 = %d, want 1", len(msgs))
	}
}

func TestAnswersOnlyTheAskedType(t *testing.T) {
	r, conn, srv := newQueryTestResponder(t)
	r.handleQuery(testQuery(t, srv.Hostname(), dns.TypeA, 5353, "lo0"))
	msgs := sentMessages(conn)
	if len(msgs) != 1 || !reflect.DeepEqual(recordTypes(msgs[0].Answer), []uint16{dns.TypeA}) || !slices.Contains(recordTypes(msgs[0].Extra), dns.TypeAAAA) {
		t.Fatalf("an A question got %v", msgs)
	}

	r.handleQuery(testQuery(t, srv.EscapedServiceInstanceName(), dns.TypeTXT, 5353, "lo0"))
	msgs = sentMessages(conn)
	if len(msgs) != 1 || !reflect.DeepEqual(recordTypes(msgs[0].Answer), []uint16{dns.TypeTXT}) {
		t.Fatalf("a TXT question got %v", msgs)
	}

	r.handleQuery(testQuery(t, srv.ServiceName(), dns.TypeSRV, 5353, "lo0"))
	if msgs := sentMessages(conn); len(msgs) != 0 {
		t.Fatalf("an SRV question for the service type got %v", msgs)
	}
}

func TestLegacyUnicastAnswersUseShortTTLs(t *testing.T) {
	r, conn, srv := newQueryTestResponder(t)
	r.handleQuery(testQuery(t, srv.EscapedServiceInstanceName(), dns.TypeANY, 40000, "lo0"))
	msgs := sentMessages(conn)
	if len(msgs) != 1 || len(msgs[0].Question) != 1 {
		t.Fatalf("legacy answer = %v", msgs)
	}
	for _, rr := range append(msgs[0].Answer, msgs[0].Extra...) {
		if rr.Header().Ttl > 10 || rr.Header().Class != dns.ClassINET {
			t.Fatalf("legacy answer record %v", rr)
		}
	}
}

func TestSharedAnswersAreDelayedWithoutHoldingTheResponder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, conn, srv := newQueryTestResponder(t)
		started := time.Now()
		r.mutex.Lock()
		r.handleQuery(testQuery(t, srv.ServiceName(), dns.TypePTR, 5353, "lo0"))
		r.mutex.Unlock()
		if time.Since(started) != 0 || len(sentMessages(conn)) != 0 {
			t.Fatal("a PTR answer was sent while holding the responder")
		}
		time.Sleep(150 * time.Millisecond)
		synctest.Wait()
		if msgs := sentMessages(conn); len(msgs) != 1 {
			t.Fatalf("delayed PTR answers = %d, want 1", len(msgs))
		}
	})
}

func conflictingResponse(srv Service, target string) *Request {
	msg := new(dns.Msg)
	msg.Response = true
	msg.Question = []dns.Question{{Name: srv.ServiceName(), Qtype: dns.TypePTR, Qclass: dns.ClassINET}}
	msg.Answer = []dns.RR{&dns.SRV{
		Hdr:    dns.RR_Header{Name: srv.EscapedServiceInstanceName(), Rrtype: dns.TypeSRV, Class: dns.ClassINET, Ttl: 120},
		Port:   80,
		Target: target,
	}}
	return &Request{msg: msg, from: &net.UDPAddr{IP: net.IPv4(192, 0, 2, 60), Port: 5353}, iface: &net.Interface{Name: "test0"}}
}

func TestConflictingResponsesReprobeTheService(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, conn, srv := newQueryTestResponder(t, "test0")
		r.isRunning = true
		r.ctx = t.Context()
		r.reprobe = func(_ context.Context, conflicted Service) (Service, error) {
			conflicted.Name = "Café (2)"
			return conflicted, nil
		}
		handle := r.managed[0]

		r.mutex.Lock()
		r.handleRequest(conflictingResponse(srv, "zeus.local."))
		r.mutex.Unlock()
		if len(r.managed) != 1 || len(sentMessages(conn)) != 0 {
			t.Fatal("our own SRV was treated as a conflict")
		}

		r.mutex.Lock()
		r.handleRequest(conflictingResponse(srv, "other.local."))
		r.mutex.Unlock()
		synctest.Wait()

		r.mutex.Lock()
		defer r.mutex.Unlock()
		if len(r.managed) != 1 || r.managed[0] != handle || handle.Service().Name != "Café (2)" {
			t.Fatalf("after the conflict: managed=%d name=%q", len(r.managed), handle.Service().Name)
		}
		if len(sentMessages(conn)) != 0 {
			t.Fatal("a response with a question was answered like a query")
		}
	})
}

func TestRemovedServicesStayRemovedAfterReprobe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _, srv := newQueryTestResponder(t, "test0")
		r.isRunning = true
		r.ctx = t.Context()
		release := make(chan struct{})
		r.reprobe = func(_ context.Context, conflicted Service) (Service, error) {
			<-release
			return conflicted, nil
		}
		handle := r.managed[0]

		r.mutex.Lock()
		r.handleRequest(conflictingResponse(srv, "other.local."))
		r.mutex.Unlock()
		r.Remove(handle)
		close(release)
		synctest.Wait()

		if len(r.managed) != 0 {
			t.Fatal("a removed service came back after its re-probe")
		}
	})
}

func TestAddProbesWithoutHoldingTheResponder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		conn := newTestConn()
		r := newResponder(conn)
		r.isRunning = true
		r.ctx = t.Context()
		probing := make(chan struct{})
		release := make(chan struct{})
		r.probe = func(_ context.Context, srv Service) (Service, error) {
			close(probing)
			<-release
			return srv, nil
		}
		srv, err := NewService(Config{Name: "Office", Type: "_smb._tcp", Host: "zeus", Port: 445, Ifaces: []string{"test0"}})
		if err != nil {
			t.Fatal(err)
		}

		added := make(chan ServiceHandle, 1)
		go func() {
			handle, err := r.Add(srv)
			if err != nil {
				t.Error(err)
			}
			added <- handle
		}()
		<-probing
		if !r.mutex.TryLock() {
			t.Fatal("Add held the responder while probing")
		}
		r.mutex.Unlock()
		close(release)
		if handle := <-added; handle == nil || len(r.managed) != 1 {
			t.Fatalf("handle=%v managed=%d", handle, len(r.managed))
		}
	})
}
