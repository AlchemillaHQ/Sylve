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
	"fmt"
	"net"
	"strings"
	"time"
)

type LinkUpdate struct {
	IfIndex int
	Up      bool
}

type LinkWatcher interface {
	Subscribe(ctx context.Context) (<-chan LinkUpdate, error)
}

var (
	linkPollInterval = 5 * time.Second
	linkSnapshot     = currentLinkSnapshot
)

func currentLinkSnapshot() string {
	ifaces, _ := net.Interfaces()
	var state strings.Builder
	for _, iface := range ifaces {
		fmt.Fprintf(&state, "%d %s %s\n", iface.Index, iface.Name, iface.Flags)
	}
	return state.String()
}

func pollLinks(ctx context.Context) <-chan LinkUpdate {
	ch := make(chan LinkUpdate)
	go func() {
		defer close(ch)
		last := linkSnapshot()
		ticker := time.NewTicker(linkPollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			current := linkSnapshot()
			if current == last {
				continue
			}
			last = current
			select {
			case ch <- LinkUpdate{}:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch
}

func isInterfaceUpAndRunning(iface *net.Interface) bool {
	return iface.Flags&net.FlagUp == net.FlagUp && iface.Flags&net.FlagRunning == net.FlagRunning
}
