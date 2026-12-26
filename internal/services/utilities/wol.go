// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package utilities

import (
	"context"
	"net"
	"slices"
	"sync"
	"time"

	utilitiesModels "github.com/alchemillahq/sylve/internal/db/models/utilities"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/pkg/utils"

	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"github.com/google/gopacket/pcap"

	ciface "github.com/alchemillahq/sylve/pkg/network/iface"
)

// wolDedup drops repeated magic packets for the same MAC. A broadcast wake
// request reaches the listener on every interface at about the same time, so
// without this one request would start the guest once per interface.
type wolDedup struct {
	mu        sync.Mutex
	window    time.Duration
	lastSeen  map[[6]byte]time.Time
	lastSweep time.Time
}

func newWoLDedup(window time.Duration) *wolDedup {
	return &wolDedup{window: window, lastSeen: make(map[[6]byte]time.Time)}
}

// allow reports whether a magic packet for mac arriving at now should be handled.
func (d *wolDedup) allow(mac [6]byte, now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	// An entry older than the window can't suppress anything, so drop those
	// once per window instead of keeping every MAC ever seen.
	if now.Sub(d.lastSweep) >= d.window {
		for k, t := range d.lastSeen {
			if now.Sub(t) >= d.window {
				delete(d.lastSeen, k)
			}
		}
		d.lastSweep = now
	}

	if t, ok := d.lastSeen[mac]; ok && now.Sub(t) < d.window {
		return false
	}
	d.lastSeen[mac] = now
	return true
}

func (s *Service) StartWOLServer() error {
	ifaces, err := net.Interfaces()
	if err != nil {
		return err
	}

	const bpf = "(udp and (port 7 or port 9)) or (ether proto 0x0842) or (vlan and ether proto 0x0842)"

	var wg sync.WaitGroup
	dedup := newWoLDedup(time.Second)

	for _, iface := range ifaces {
		if (iface.Flags&net.FlagUp) == 0 ||
			(iface.Flags&net.FlagLoopback) != 0 ||
			(iface.Flags&net.FlagBroadcast) == 0 {
			continue
		}

		h, err := ciface.Get(iface.Name)
		if err != nil {
			logger.L.Warn().Err(err).Str("iface", iface.Name).Msg("failed to get iface")
			continue
		}

		if slices.Contains(h.Groups, "tap") ||
			slices.Contains(h.Groups, "epair") {
			continue
		}

		ih, err := pcap.NewInactiveHandle(iface.Name)
		if err != nil {
			logger.L.Warn().Err(err).Str("iface", iface.Name).Msg("inactive handle create failed")
			continue
		}

		_ = ih.SetSnapLen(256)
		_ = ih.SetPromisc(false)
		_ = ih.SetTimeout(500 * time.Millisecond)
		_ = ih.SetBufferSize(4 << 20)
		_ = ih.SetImmediateMode(false)

		handle, err := ih.Activate()
		ih.CleanUp()
		if err != nil {
			logger.L.Warn().Err(err).Str("iface", iface.Name).Msg("pcap activate failed")
			continue
		}

		if err := handle.SetBPFFilter(bpf); err != nil {
			logger.L.Warn().Err(err).Str("iface", iface.Name).Msg("set BPF failed")
			handle.Close()
			continue
		}

		logger.L.Debug().Str("iface", iface.Name).Msg("WOL capture started")

		wg.Add(1)
		go func(h *pcap.Handle, ifname string) {
			defer wg.Done()
			defer h.Close()

			src := gopacket.NewPacketSource(h, h.LinkType())
			src.Lazy = true
			src.NoCopy = true

			for pkt := range src.Packets() {
				var payload []byte

				if udpLayer := pkt.Layer(layers.LayerTypeUDP); udpLayer != nil {
					udp := udpLayer.(*layers.UDP)
					if udp.DstPort != 7 && udp.DstPort != 9 {
						goto next
					}
					payload = udp.Payload
				} else {
					if ethL := pkt.Layer(layers.LayerTypeEthernet); ethL != nil {
						eth := ethL.(*layers.Ethernet)
						switch eth.EthernetType {
						case layers.EthernetType(0x0842):
							payload = eth.Payload
						case layers.EthernetTypeDot1Q:
							if d1qL := pkt.Layer(layers.LayerTypeDot1Q); d1qL != nil {
								d1q := d1qL.(*layers.Dot1Q)
								if d1q.Type == layers.EthernetType(0x0842) {
									payload = d1q.Payload
								}
							}
						}
					}
				}

				if len(payload) == 0 {
					goto next
				}

				if utils.IsWOLPacket(payload) && dedup.allow([6]byte(payload[6:12]), time.Now()) {
					mac := utils.FormatMAC(payload[6:12])
					wol := utilitiesModels.WoL{
						Mac:    mac,
						Status: "pending",
					}

					if err := s.DB.Create(&wol).Error; err != nil {
						logger.L.Warn().Err(err).Str("mac", mac).Str("iface", ifname).Msg("db insert failed")
					} else {
						if err := s.enqueueWoLTask(context.Background(), wol.ID); err != nil {
							failureStatus := "failed_to_resolve_guest: failed_to_enqueue_wol_task"
							_ = s.DB.Model(&wol).Update("status", failureStatus).Error
							logger.L.Warn().Err(err).Uint("wol_id", wol.ID).Str("mac", mac).Str("iface", ifname).Msg("wol enqueue failed")
							goto next
						}
						logger.L.Debug().Msgf("⚡ WOL packet detected on %s for MAC: %s", ifname, mac)
					}
				}

			next:
				continue
			}
		}(handle, iface.Name)
	}

	logger.L.Info().Msg("WoL server started")
	select {}
}
