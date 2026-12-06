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
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type mockLinkWatcher struct {
	ch chan LinkUpdate
}

func (w *mockLinkWatcher) Subscribe(ctx context.Context) (<-chan LinkUpdate, error) {
	go func() {
		<-ctx.Done()
		close(w.ch)
	}()
	return w.ch, nil
}

func newMockLinkWatcher() *mockLinkWatcher {
	return &mockLinkWatcher{
		ch: make(chan LinkUpdate, 1),
	}
}

func TestLinkUpdateReannounce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		iface, err := loopbackInterface()
		if err != nil {
			t.Fatal(err)
		}

		cfg := Config{
			Name:   "TestLink",
			Type:   "_test._tcp",
			Port:   12345,
			Ifaces: []string{iface.Name},
		}
		sv, err := NewService(cfg)
		if err != nil {
			t.Fatal(err)
		}
		sv.ifaceIPs = map[string][]net.IP{
			iface.Name: {net.IPv4(192, 0, 2, 200)},
		}

		conn := newTestConn()
		conn.iface = iface
		watcher := newMockLinkWatcher()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		responder := newResponder(conn)
		responder.watcher = watcher
		responder.addManaged(sv)
		ready := make(chan error, 1)
		done := make(chan error, 1)
		go func() {
			done <- responder.RespondReady(ctx, ready)
		}()
		if err := <-ready; err != nil {
			t.Fatalf("start responder: %v", err)
		}

		watcher.ch <- LinkUpdate{Up: true}
		first := <-conn.sent
		if !first.Response || len(first.Answer) < 3 {
			t.Fatalf("first link reannouncement = %v", first)
		}
		started := time.Now()
		second := <-conn.sent
		if !second.Response || len(second.Answer) != len(first.Answer) {
			t.Fatalf("second link reannouncement = %v", second)
		}
		if elapsed := time.Since(started); elapsed != time.Second {
			t.Fatalf("logical reannouncement interval = %s, want 1s", elapsed)
		}

		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("stop responder: %v", err)
		}
	})
}

type endedLinkWatcher struct {
	err error
}

func (w endedLinkWatcher) Subscribe(context.Context) (<-chan LinkUpdate, error) {
	if w.err != nil {
		return nil, w.err
	}
	ch := make(chan LinkUpdate)
	close(ch)
	return ch, nil
}

func TestLinkPollingReplacesAMissingWatcher(t *testing.T) {
	for name, watcher := range map[string]LinkWatcher{
		"unavailable": endedLinkWatcher{err: errors.New("nlsysevent is unavailable")},
		"stopped":     endedLinkWatcher{},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var mu sync.Mutex
				state := "1 em0 up"
				previousSnapshot := linkSnapshot
				linkSnapshot = func() string {
					mu.Lock()
					defer mu.Unlock()
					return state
				}

				iface, err := loopbackInterface()
				if err != nil {
					t.Fatal(err)
				}
				sv, err := NewService(Config{Name: "TestPoll", Type: "_test._tcp", Port: 12345, Ifaces: []string{iface.Name}})
				if err != nil {
					t.Fatal(err)
				}
				sv.ifaceIPs = map[string][]net.IP{iface.Name: {net.IPv4(192, 0, 2, 201)}}

				conn := newTestConn()
				conn.iface = iface
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				responder := newResponder(conn)
				responder.watcher = watcher
				responder.addManaged(sv)
				ready := make(chan error, 1)
				done := make(chan error, 1)
				go func() {
					done <- responder.RespondReady(ctx, ready)
				}()
				if err := <-ready; err != nil {
					t.Fatalf("start responder: %v", err)
				}

				time.Sleep(linkPollInterval * 5 / 2)
				synctest.Wait()
				select {
				case msg := <-conn.sent:
					t.Fatalf("announced without a link change: %v", msg)
				default:
				}

				mu.Lock()
				state = "1 em0 up\n7 wgc1 up"
				mu.Unlock()
				changed := time.Now()
				msg := <-conn.sent
				if !msg.Response || len(msg.Answer) < 3 {
					t.Fatalf("reannouncement after a link change = %v", msg)
				}
				if elapsed := time.Since(changed); elapsed > linkPollInterval {
					t.Fatalf("link change noticed after %s, want at most %s", elapsed, linkPollInterval)
				}
				<-conn.sent

				cancel()
				if err := <-done; !errors.Is(err, context.Canceled) {
					t.Fatalf("stop responder: %v", err)
				}
				linkSnapshot = previousSnapshot
			})
		})
	}
}
