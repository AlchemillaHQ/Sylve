// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	infoModels "github.com/alchemillahq/sylve/internal/db/models/info"
	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	networkServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/network"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
	"github.com/google/gopacket/pcap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	firewallCounterSampleInterval = 30 * time.Second
	firewallCounterReadInterval   = 2 * time.Second
	firewallCounterFlushInterval  = 60 * time.Second
	firewallTelemetryRetention    = 7 * 24 * time.Hour
	firewallLiveHitRetention      = 6 * time.Hour
	firewallLiveHitMaxEntries     = 30000
	firewallLiveLogRestartDelay   = 5 * time.Second
	firewallLiveLogHealthInterval = 30 * time.Second
	firewallLiveDefaultLimit      = 200
	firewallLiveMaxLimit          = 2000
	pflogInterfaceName            = "pflog0"
	pflogKernelModuleName         = "pflog"
	pflogTapCountOID              = "net.pflog.if_count"
	pflogInterfaceVerifyAttempts  = 10
	pflogInterfaceVerifyDelay     = 100 * time.Millisecond
)

var (
	pfVerboseRuleNumberPattern = regexp.MustCompile(`^@([0-9]+)(?:\s+(?:no\s+)?(\S+))?`)
	firewallPFLogRetryWait     = func(ctx context.Context, delay time.Duration) error {
		timer := time.NewTimer(delay)
		defer timer.Stop()

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	}
)

type firewallCounterKey struct {
	RuleType string
	RuleID   uint
}

type pfRuleRef struct {
	list   string
	number int
}

type pfLogCaptureBackend uint8

const (
	pfLogCaptureBackendUnknown pfLogCaptureBackend = iota
	pfLogCaptureBackendIfnet
	pfLogCaptureBackendBPFTap
)

type firewallTelemetryRuntime struct {
	mu sync.RWMutex

	firewallServiceEnabled       bool
	firewallServiceEnabledCached bool

	// totals accumulates packet/byte counts across PF reloads.
	// lastPF is the most recent raw absolute value read from PF (for delta detection).
	// lastFlushed is the last totals value written to the telemetry DB.
	totals      map[firewallCounterKey]trafficRuleCounterTotals
	lastPF      map[firewallCounterKey]trafficRuleCounterTotals
	lastFlushed map[firewallCounterKey]trafficRuleCounterTotals

	ruleNames      map[firewallCounterKey]string
	natRuleNumbers map[pfRuleRef]uint

	countersUpdatedAt  time.Time
	countersAvailable  bool
	countersError      string
	countersLastWarn   string
	counterStateLoaded bool

	liveHits         []networkServiceInterfaces.FirewallLiveHitEvent
	liveCursor       int64
	liveSourceStatus string
	liveSourceError  string
	liveUpdatedAt    time.Time
	liveLastWarn     string
}

type parsedFirewallLogLine struct {
	RuleNumber      int
	SubruleNumber   int
	Ruleset         string
	Interface       string
	Action          string
	Direction       string
	RuleIdentifier  uint32
	Protocol        string
	Source          string
	SourcePort      uint16
	Destination     string
	DestinationPort uint16
	Bytes           uint64
}

func newFirewallTelemetryRuntime() *firewallTelemetryRuntime {
	return &firewallTelemetryRuntime{
		totals:           make(map[firewallCounterKey]trafficRuleCounterTotals),
		lastPF:           make(map[firewallCounterKey]trafficRuleCounterTotals),
		lastFlushed:      make(map[firewallCounterKey]trafficRuleCounterTotals),
		ruleNames:        make(map[firewallCounterKey]string),
		natRuleNumbers:   make(map[pfRuleRef]uint),
		liveHits:         make([]networkServiceInterfaces.FirewallLiveHitEvent, 0, 1024),
		liveSourceStatus: "unavailable",
	}
}

func (s *Service) getFirewallTelemetryRuntime() *firewallTelemetryRuntime {
	s.firewallTelOnce.Do(func() {
		if s.firewallTelemetry == nil {
			s.firewallTelemetry = newFirewallTelemetryRuntime()
		}
	})
	return s.firewallTelemetry
}

func (s *Service) loadFirewallCounterState() {
	rt := s.getFirewallTelemetryRuntime()
	rt.mu.RLock()
	loaded := rt.counterStateLoaded
	rt.mu.RUnlock()
	if loaded {
		return
	}

	s.firewallCounterStateMutex.Lock()
	defer s.firewallCounterStateMutex.Unlock()

	rt.mu.RLock()
	loaded = rt.counterStateLoaded
	rt.mu.RUnlock()
	if loaded {
		return
	}

	if s.TelemetryDB == nil {
		rt.mu.Lock()
		rt.counterStateLoaded = true
		rt.mu.Unlock()
		return
	}

	var persisted []infoModels.FirewallRuleCounterTotal
	if err := s.TelemetryDB.Find(&persisted).Error; err != nil {
		logger.L.Warn().Err(err).Msg("failed to load persisted firewall counters")
		return
	}

	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.counterStateLoaded {
		return
	}
	for _, counter := range persisted {
		key := firewallCounterKey{RuleType: counter.RuleType, RuleID: counter.RuleID}
		rt.totals[key] = trafficRuleCounterTotals{
			Packets: counter.Packets,
			Bytes:   counter.Bytes,
		}
		rt.lastPF[key] = trafficRuleCounterTotals{
			Packets: counter.LastPFPackets,
			Bytes:   counter.LastPFBytes,
		}
		rt.lastFlushed[key] = trafficRuleCounterTotals{
			Packets: counter.Packets,
			Bytes:   counter.Bytes,
		}
	}
	rt.counterStateLoaded = true
}

func accumulateFirewallCounterTotal(rt *firewallTelemetryRuntime, key firewallCounterKey, current trafficRuleCounterTotals) {
	last := rt.lastPF[key]
	delta := trafficRuleCounterTotals{}
	if current.Packets >= last.Packets {
		delta.Packets = current.Packets - last.Packets
	} else {
		// PF reloaded and replaced the rule counters.
		delta.Packets = current.Packets
	}
	if current.Bytes >= last.Bytes {
		delta.Bytes = current.Bytes - last.Bytes
	} else {
		delta.Bytes = current.Bytes
	}

	total := rt.totals[key]
	rt.totals[key] = trafficRuleCounterTotals{
		Packets: total.Packets + delta.Packets,
		Bytes:   total.Bytes + delta.Bytes,
	}
	rt.lastPF[key] = current
}

func (s *Service) resetFirewallCounterBaselines() {
	rt := s.getFirewallTelemetryRuntime()
	rt.mu.Lock()
	for key := range rt.lastPF {
		rt.lastPF[key] = trafficRuleCounterTotals{}
	}
	rt.mu.Unlock()

	if s.TelemetryDB == nil {
		return
	}
	if err := s.TelemetryDB.Model(&infoModels.FirewallRuleCounterTotal{}).Where("1 = 1").
		Updates(map[string]any{"last_pf_packets": 0, "last_pf_bytes": 0}).Error; err != nil {
		logger.L.Warn().Err(err).Msg("failed to reset persisted PF counter baselines")
	}
}

func (s *Service) SetFirewallServiceEnabledForTelemetry(enabled bool) {
	rt := s.getFirewallTelemetryRuntime()
	rt.mu.Lock()
	rt.firewallServiceEnabled = enabled
	rt.firewallServiceEnabledCached = true
	rt.mu.Unlock()
}

func (s *Service) isFirewallServiceEnabledForTelemetry() bool {
	rt := s.getFirewallTelemetryRuntime()

	rt.mu.RLock()
	if rt.firewallServiceEnabledCached {
		enabled := rt.firewallServiceEnabled
		rt.mu.RUnlock()
		return enabled
	}
	rt.mu.RUnlock()

	enabled := s.IsFirewallServiceEnabled()
	s.SetFirewallServiceEnabledForTelemetry(enabled)
	return enabled
}

func parseLabeledRuleCounters(output string, labelPattern *regexp.Regexp) (map[uint]trafficRuleCounterTotals, map[pfRuleRef]uint) {
	counters := make(map[uint]trafficRuleCounterTotals)
	ruleNumberToID := make(map[pfRuleRef]uint)
	currentRuleID := uint(0)
	currentRule := pfRuleRef{}
	currentRuleNumberSet := false

	lines := strings.Split(output, "\n")
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}

		if ruleMatch := pfVerboseRuleNumberPattern.FindStringSubmatch(line); len(ruleMatch) == 3 {
			ruleNumber, err := strconv.Atoi(ruleMatch[1])
			if err != nil {
				currentRule = pfRuleRef{}
				currentRuleNumberSet = false
			} else {
				currentRule = pfRuleRef{list: ruleMatch[2], number: ruleNumber}
				currentRuleNumberSet = true
			}
		}

		if strings.Contains(line, "label") || strings.Contains(line, "tag") {
			labelMatch := labelPattern.FindStringSubmatch(line)
			if len(labelMatch) >= 2 {
				idToken := ""
				for i := 1; i < len(labelMatch); i++ {
					if strings.TrimSpace(labelMatch[i]) != "" {
						idToken = labelMatch[i]
						break
					}
				}
				id64, err := strconv.ParseUint(idToken, 10, 64)
				if err == nil {
					currentRuleID = uint(id64)
					if currentRuleNumberSet {
						ruleNumberToID[currentRule] = currentRuleID
					}
				} else {
					currentRuleID = 0
				}
			} else {
				currentRuleID = 0
			}
		}

		if currentRuleID == 0 {
			continue
		}

		counterMatch := pfTrafficRuleCounterPattern.FindStringSubmatch(line)
		if len(counterMatch) != 3 {
			continue
		}

		packets, errPackets := strconv.ParseUint(counterMatch[1], 10, 64)
		bytes, errBytes := strconv.ParseUint(counterMatch[2], 10, 64)
		if errPackets != nil || errBytes != nil {
			continue
		}

		current := counters[currentRuleID]
		current.Packets += packets
		current.Bytes += bytes
		counters[currentRuleID] = current
	}

	return counters, ruleNumberToID
}

func (s *Service) updateFirewallRuleNames() {
	type row struct {
		ID   uint
		Name string
	}

	names := make(map[firewallCounterKey]string)

	var trafficRows []row
	if err := s.DB.Model(&networkModels.FirewallTrafficRule{}).
		Select("id", "name").
		Find(&trafficRows).Error; err != nil {
		logger.L.Warn().Err(err).Msg("failed to load traffic rule names")
	} else {
		for _, r := range trafficRows {
			names[firewallCounterKey{RuleType: "traffic", RuleID: r.ID}] = strings.TrimSpace(r.Name)
		}
	}

	var natRows []row
	if err := s.DB.Model(&networkModels.FirewallNATRule{}).
		Select("id", "name").
		Find(&natRows).Error; err != nil {
		logger.L.Warn().Err(err).Msg("failed to load nat rule names")
	} else {
		for _, r := range natRows {
			names[firewallCounterKey{RuleType: "nat", RuleID: r.ID}] = strings.TrimSpace(r.Name)
		}
	}

	rt := s.getFirewallTelemetryRuntime()
	rt.mu.Lock()
	rt.ruleNames = names
	rt.mu.Unlock()
}

func (s *Service) sampleFirewallCounters() {
	s.firewallCounterSampleMutex.Lock()
	defer s.firewallCounterSampleMutex.Unlock()
	s.sampleFirewallCountersLocked()
}

func (s *Service) sampleFirewallCountersLocked() {
	s.loadFirewallCounterState()
	rt := s.getFirewallTelemetryRuntime()

	now := time.Now().UTC()
	if !s.isFirewallServiceEnabledForTelemetry() {
		rt.mu.Lock()
		rt.countersUpdatedAt = now
		rt.countersAvailable = false
		rt.countersError = "firewall_service_disabled"
		rt.countersLastWarn = ""
		rt.mu.Unlock()
		return
	}

	type pfResult struct {
		totals      map[uint]trafficRuleCounterTotals
		ruleNumbers map[pfRuleRef]uint
		err         error
	}
	trafficCh := make(chan pfResult, 1)
	natCh := make(chan pfResult, 1)
	go func() {
		t, e := s.collectTrafficCountersFromPF()
		trafficCh <- pfResult{totals: t, err: e}
	}()
	go func() {
		t, n, e := s.collectNATCountersFromPF()
		natCh <- pfResult{t, n, e}
	}()
	trafficRes := <-trafficCh
	natRes := <-natCh

	trafficTotals, trafficErr := trafficRes.totals, trafficRes.err
	natTotals, natRuleNumbers, natErr := natRes.totals, natRes.ruleNumbers, natRes.err

	combined := make(map[firewallCounterKey]trafficRuleCounterTotals, len(trafficTotals)+len(natTotals))
	for id, t := range trafficTotals {
		combined[firewallCounterKey{RuleType: "traffic", RuleID: id}] = t
	}
	for id, t := range natTotals {
		combined[firewallCounterKey{RuleType: "nat", RuleID: id}] = t
	}

	availability := trafficErr == nil || natErr == nil
	errorsText := make([]string, 0, 2)
	if trafficErr != nil {
		errorsText = append(errorsText, fmt.Sprintf("traffic_counters: %v", trafficErr))
	}
	if natErr != nil {
		errorsText = append(errorsText, fmt.Sprintf("nat_counters: %v", natErr))
	}

	currentError := strings.Join(errorsText, "; ")
	warnUnavailable := false

	rt.mu.Lock()
	for key, newAbs := range combined {
		accumulateFirewallCounterTotal(rt, key, newAbs)
	}
	if natRuleNumbers != nil {
		rt.natRuleNumbers = natRuleNumbers
	} else {
		rt.natRuleNumbers = make(map[pfRuleRef]uint)
	}
	rt.countersUpdatedAt = now
	rt.countersAvailable = availability
	rt.countersError = currentError
	if availability {
		rt.countersLastWarn = ""
	} else if currentError != "" && rt.countersLastWarn != currentError {
		rt.countersLastWarn = currentError
		warnUnavailable = true
	}
	rt.mu.Unlock()

	if warnUnavailable {
		logger.L.Warn().Msgf("firewall counter sample unavailable: %s", currentError)
	}
}

func (s *Service) cumulativeCounterTotalsByType(ruleType string) (map[uint]trafficRuleCounterTotals, time.Time) {
	rt := s.getFirewallTelemetryRuntime()
	rt.mu.RLock()
	defer rt.mu.RUnlock()

	out := make(map[uint]trafficRuleCounterTotals)
	for key, t := range rt.totals {
		if key.RuleType != ruleType {
			continue
		}
		out[key.RuleID] = t
	}

	updatedAt := rt.countersUpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	return out, updatedAt
}

func (s *Service) ensureFirewallCountersFresh() {
	s.loadFirewallCounterState()
	rt := s.getFirewallTelemetryRuntime()
	rt.mu.RLock()
	updatedAt := rt.countersUpdatedAt
	rt.mu.RUnlock()
	if !updatedAt.IsZero() && time.Since(updatedAt) < firewallCounterReadInterval {
		return
	}

	s.firewallCounterSampleMutex.Lock()
	defer s.firewallCounterSampleMutex.Unlock()
	rt.mu.RLock()
	updatedAt = rt.countersUpdatedAt
	rt.mu.RUnlock()
	if !updatedAt.IsZero() && time.Since(updatedAt) < firewallCounterReadInterval {
		return
	}
	s.sampleFirewallCountersLocked()
}

func (s *Service) flushFirewallCounterDeltas() {
	s.firewallCounterSampleMutex.Lock()
	defer s.firewallCounterSampleMutex.Unlock()
	s.flushFirewallCounterDeltasLocked()
}

func (s *Service) flushFirewallCounterDeltasLocked() {
	if s.TelemetryDB == nil {
		return
	}
	s.loadFirewallCounterState()

	rt := s.getFirewallTelemetryRuntime()

	rt.mu.RLock()
	currentTotals := make(map[firewallCounterKey]trafficRuleCounterTotals, len(rt.totals))
	for k, v := range rt.totals {
		currentTotals[k] = v
	}
	lastFlushed := make(map[firewallCounterKey]trafficRuleCounterTotals, len(rt.lastFlushed))
	for k, v := range rt.lastFlushed {
		lastFlushed[k] = v
	}
	lastPF := make(map[firewallCounterKey]trafficRuleCounterTotals, len(rt.lastPF))
	for k, v := range rt.lastPF {
		lastPF[k] = v
	}
	rt.mu.RUnlock()

	rows := make([]infoModels.FirewallRuleDelta, 0, len(currentTotals))
	for key, current := range currentTotals {
		last := lastFlushed[key]
		packetsDelta := uint64(0)
		bytesDelta := uint64(0)
		if current.Packets > last.Packets {
			packetsDelta = current.Packets - last.Packets
		}
		if current.Bytes > last.Bytes {
			bytesDelta = current.Bytes - last.Bytes
		}
		if packetsDelta > 0 || bytesDelta > 0 {
			rows = append(rows, infoModels.FirewallRuleDelta{
				RuleType:     key.RuleType,
				RuleID:       key.RuleID,
				PacketsDelta: packetsDelta,
				BytesDelta:   bytesDelta,
			})
		}
	}

	totals := make([]infoModels.FirewallRuleCounterTotal, 0, len(currentTotals))
	for key, total := range currentTotals {
		raw := lastPF[key]
		totals = append(totals, infoModels.FirewallRuleCounterTotal{
			RuleType:      key.RuleType,
			RuleID:        key.RuleID,
			Packets:       total.Packets,
			Bytes:         total.Bytes,
			LastPFPackets: raw.Packets,
			LastPFBytes:   raw.Bytes,
		})
	}

	cutoff := time.Now().UTC().Add(-firewallTelemetryRetention)
	if err := s.TelemetryDB.Transaction(func(tx *gorm.DB) error {
		if len(rows) > 0 {
			if err := tx.CreateInBatches(&rows, 200).Error; err != nil {
				return err
			}
		}
		if len(totals) > 0 {
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "rule_type"}, {Name: "rule_id"}},
				DoUpdates: clause.AssignmentColumns([]string{
					"packets",
					"bytes",
					"last_pf_packets",
					"last_pf_bytes",
					"updated_at",
				}),
			}).CreateInBatches(&totals, 200).Error; err != nil {
				return err
			}
		}
		return tx.Where("created_at < ?", cutoff).Delete(&infoModels.FirewallRuleDelta{}).Error
	}); err != nil {
		logger.L.Warn().Err(err).Msg("failed to persist firewall counters")
		return
	}

	rt.mu.Lock()
	rt.lastFlushed = currentTotals
	rt.mu.Unlock()
}

func isNATAction(action string) bool {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "nat", "rdr", "binat":
		return true
	default:
		return false
	}
}

func (s *Service) resolveFirewallRuleReference(parsed parsedFirewallLogLine) (string, uint, string, bool) {
	runtime := s.getFirewallTelemetryRuntime()
	runtime.mu.RLock()
	defer runtime.mu.RUnlock()

	var key firewallCounterKey
	switch {
	case parsed.SubruleNumber < 0:
		return "advanced", 0, "", true
	case parsed.Ruleset == "traffic-rules":
		if parsed.RuleIdentifier == 0 {
			return "", 0, "", false
		}
		key = firewallCounterKey{RuleType: "traffic", RuleID: uint(parsed.RuleIdentifier)}
	case parsed.Ruleset == "nat-rules", parsed.Ruleset == "" && isNATAction(parsed.Action):
		ruleID, ok := runtime.natRuleNumbers[pfRuleRef{list: parsed.Action, number: parsed.SubruleNumber}]
		if !ok {
			return "", 0, "", false
		}
		key = firewallCounterKey{RuleType: "nat", RuleID: ruleID}
	case parsed.Ruleset != "":
		return "advanced", 0, "", true
	default:
		return "", 0, "", false
	}
	return key.RuleType, key.RuleID, runtime.ruleNames[key], true
}

func normalizeNullTerminatedBytes(in []byte) string {
	return strings.TrimSpace(string(bytes.TrimRight(in, "\x00")))
}

func pfLogActionName(action uint8) string {
	switch action {
	case 0:
		return "pass"
	case 1:
		return "block"
	case 2:
		return "scrub"
	case 4:
		return "nat"
	case 6:
		return "binat"
	case 8:
		return "rdr"
	case 12:
		return "match"
	default:
		return fmt.Sprintf("action_%d", action)
	}
}

func pfLogDirectionName(direction layers.PFDirection) string {
	switch direction {
	case layers.PFDirectionIn:
		return "in"
	case layers.PFDirectionOut:
		return "out"
	default:
		return ""
	}
}

func parsePFLogPacket(packet gopacket.Packet) (parsedFirewallLogLine, string, bool) {
	layer := packet.Layer(layers.LayerTypePFLog)
	if layer == nil {
		return parsedFirewallLogLine{}, "", false
	}

	pfLog, ok := layer.(*layers.PFLog)
	if !ok {
		return parsedFirewallLogLine{}, "", false
	}

	size := packet.Metadata().CaptureInfo.Length
	if size == 0 {
		size = len(packet.Data())
	}

	parsed := parsedFirewallLogLine{
		RuleNumber:    int(pfLog.RuleNum),
		SubruleNumber: int(int32(pfLog.SubruleNum)),
		Ruleset:       strings.ToLower(strings.TrimSpace(normalizeNullTerminatedBytes(pfLog.Ruleset))),
		Interface:     normalizeNullTerminatedBytes(pfLog.IFName),
		Action:        strings.ToLower(strings.TrimSpace(pfLogActionName(pfLog.Action))),
		Direction:     strings.ToLower(strings.TrimSpace(pfLogDirectionName(pfLog.Direction))),
		Bytes:         uint64(max(size-len(pfLog.Contents), 0)),
	}
	if len(pfLog.Contents) >= 68 {
		parsed.RuleIdentifier = binary.BigEndian.Uint32(pfLog.Contents[64:68])
	}

	var protocol layers.IPProtocol
	switch network := packet.NetworkLayer().(type) {
	case *layers.IPv4:
		parsed.Source, parsed.Destination, protocol = network.SrcIP.String(), network.DstIP.String(), network.Protocol
	case *layers.IPv6:
		parsed.Source, parsed.Destination, protocol = network.SrcIP.String(), network.DstIP.String(), network.NextHeader
	}
	switch transport := packet.TransportLayer().(type) {
	case *layers.TCP:
		protocol, parsed.SourcePort, parsed.DestinationPort = layers.IPProtocolTCP, uint16(transport.SrcPort), uint16(transport.DstPort)
	case *layers.UDP:
		protocol, parsed.SourcePort, parsed.DestinationPort = layers.IPProtocolUDP, uint16(transport.SrcPort), uint16(transport.DstPort)
	default:
		if packet.Layer(layers.LayerTypeICMPv6) != nil {
			protocol = layers.IPProtocolICMPv6
		}
	}
	if parsed.Source != "" {
		parsed.Protocol = pfLogProtocolName(protocol)
	}

	return parsed, pfLogRawLine(parsed), true
}

func pfLogProtocolName(protocol layers.IPProtocol) string {
	switch protocol {
	case layers.IPProtocolICMPv4:
		return "icmp"
	case layers.IPProtocolICMPv6:
		return "icmp6"
	default:
		return strings.ToLower(protocol.String())
	}
}

func pfLogEndpoint(address string, port uint16) string {
	if port == 0 {
		return address
	}
	return net.JoinHostPort(address, strconv.Itoa(int(port)))
}

func pfLogRawLine(parsed parsedFirewallLogLine) string {
	var line strings.Builder
	if parsed.SubruleNumber < 0 {
		fmt.Fprintf(&line, "rule %d", parsed.RuleNumber)
	} else {
		fmt.Fprintf(&line, "rule %d/%d(%s)", parsed.RuleNumber, parsed.SubruleNumber, parsed.Ruleset)
	}
	fmt.Fprintf(&line, ": %s %s on %s", parsed.Action, parsed.Direction, parsed.Interface)
	if parsed.Source != "" {
		fmt.Fprintf(&line, ": %s %s > %s", parsed.Protocol,
			pfLogEndpoint(parsed.Source, parsed.SourcePort), pfLogEndpoint(parsed.Destination, parsed.DestinationPort))
	}
	fmt.Fprintf(&line, " length %d", parsed.Bytes)
	return line.String()
}

func (s *Service) ingestFirewallLiveHitParsed(parsed parsedFirewallLogLine, rawLine string) {
	ruleType, ruleID, ruleName, ok := s.resolveFirewallRuleReference(parsed)
	if !ok {
		return
	}

	now := time.Now().UTC()
	runtime := s.getFirewallTelemetryRuntime()
	runtime.mu.Lock()
	runtime.liveCursor++
	event := networkServiceInterfaces.FirewallLiveHitEvent{
		Cursor:          runtime.liveCursor,
		Timestamp:       now,
		RuleType:        ruleType,
		RuleID:          ruleID,
		RuleName:        ruleName,
		Action:          parsed.Action,
		Direction:       parsed.Direction,
		Interface:       parsed.Interface,
		Protocol:        parsed.Protocol,
		Source:          parsed.Source,
		SourcePort:      parsed.SourcePort,
		Destination:     parsed.Destination,
		DestinationPort: parsed.DestinationPort,
		Bytes:           parsed.Bytes,
		RawLine:         strings.TrimSpace(rawLine),
	}
	runtime.liveHits = append(runtime.liveHits, event)

	cutoff := now.Add(-firewallLiveHitRetention)
	pruneIndex := 0
	for pruneIndex < len(runtime.liveHits) {
		if runtime.liveHits[pruneIndex].Timestamp.After(cutoff) {
			break
		}
		pruneIndex++
	}

	dropCount := pruneIndex
	if overflow := len(runtime.liveHits) - firewallLiveHitMaxEntries; overflow > dropCount {
		dropCount = overflow
	}
	if dropCount > 0 {
		copy(runtime.liveHits, runtime.liveHits[dropCount:])
		runtime.liveHits = runtime.liveHits[:len(runtime.liveHits)-dropCount]
	}
	runtime.liveUpdatedAt = now
	runtime.mu.Unlock()
}

func (s *Service) ingestFirewallLivePacket(packet gopacket.Packet) {
	parsed, rawLine, ok := parsePFLogPacket(packet)
	if !ok {
		return
	}
	s.ingestFirewallLiveHitParsed(parsed, rawLine)
}

func (s *Service) setFirewallLiveSourceStatus(status string, sourceError string) {
	runtime := s.getFirewallTelemetryRuntime()
	runtime.mu.Lock()
	runtime.liveSourceStatus = status
	runtime.liveSourceError = strings.TrimSpace(sourceError)
	if status == "ok" {
		runtime.liveLastWarn = ""
		runtime.liveUpdatedAt = time.Now().UTC()
	}
	runtime.mu.Unlock()
}

func (s *Service) setFirewallLiveSourceUnavailable(sourceError string) bool {
	runtime := s.getFirewallTelemetryRuntime()
	runtime.mu.Lock()
	defer runtime.mu.Unlock()

	trimmedErr := strings.TrimSpace(sourceError)
	runtime.liveSourceStatus = "unavailable"
	runtime.liveSourceError = trimmedErr

	if trimmedErr == "" {
		return false
	}
	if runtime.liveLastWarn == trimmedErr {
		return false
	}

	runtime.liveLastWarn = trimmedErr
	return true
}

func isPflogAlreadyExistsError(err error) bool {
	if err == nil {
		return false
	}
	lowered := strings.ToLower(err.Error())
	return strings.Contains(lowered, "file exists") ||
		strings.Contains(lowered, "already exists")
}

func ensurePFLogKernelModuleLoaded() error {
	if _, err := firewallRunCommand("/sbin/kldstat", "-m", pflogKernelModuleName); err == nil {
		return nil
	}

	if _, err := firewallRunCommand("/sbin/kldload", "-n", pflogKernelModuleName); err != nil {
		return fmt.Errorf("failed_to_load_pflog_kernel_module: %w", err)
	}

	if _, err := firewallRunCommand("/sbin/kldstat", "-m", pflogKernelModuleName); err != nil {
		return fmt.Errorf("failed_to_verify_pflog_kernel_module: %w", err)
	}

	return nil
}

func waitForPFLogInterface(ctx context.Context) (string, error) {
	var lastErr error
	for attempt := 0; attempt < pflogInterfaceVerifyAttempts; attempt++ {
		output, err := firewallRunCommand("/sbin/ifconfig", pflogInterfaceName)
		if err == nil {
			return output, nil
		}
		lastErr = err

		if attempt == pflogInterfaceVerifyAttempts-1 {
			break
		}
		if err := firewallPFLogRetryWait(ctx, pflogInterfaceVerifyDelay); err != nil {
			return "", err
		}
	}
	return "", lastErr
}

func isPFLogInterfaceUp(output string) bool {
	firstLine := output
	if newline := strings.IndexByte(firstLine, '\n'); newline >= 0 {
		firstLine = firstLine[:newline]
	}
	start := strings.IndexByte(firstLine, '<')
	end := strings.IndexByte(firstLine, '>')
	if start < 0 || end <= start {
		return false
	}

	for _, flag := range strings.Split(firstLine[start+1:end], ",") {
		if strings.TrimSpace(flag) == "UP" {
			return true
		}
	}
	return false
}

func readPFLogTapCount() (int, error) {
	output, err := firewallRunCommand("/sbin/sysctl", "-n", pflogTapCountOID)
	if err != nil {
		return 0, err
	}

	trimmed := strings.TrimSpace(output)
	count, err := strconv.Atoi(trimmed)
	if err != nil || count < 0 {
		return 0, fmt.Errorf("invalid_pflog_bpf_tap_count: %q", trimmed)
	}

	return count, nil
}

func isUnknownPFLogTapCountOIDError(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "unknown oid")
}

func ensurePFLogBPFTapReady(currentCount int) error {
	if currentCount > 0 {
		return nil
	}

	if _, err := firewallRunCommand("/sbin/sysctl", pflogTapCountOID+"=1"); err != nil {
		return fmt.Errorf("failed_to_enable_pflog_bpf_tap: %w", err)
	}

	verifiedCount, err := readPFLogTapCount()
	if err != nil {
		return fmt.Errorf("failed_to_verify_pflog_bpf_tap: %w", err)
	}
	if verifiedCount < 1 {
		return fmt.Errorf("failed_to_verify_pflog_bpf_tap: tap count is %d", verifiedCount)
	}

	return nil
}

func verifyPFLogCapturePrerequisites(backend pfLogCaptureBackend) error {
	if _, err := firewallRunCommand("/sbin/kldstat", "-m", pflogKernelModuleName); err != nil {
		return fmt.Errorf("pflog_kernel_module_missing: %w", err)
	}

	switch backend {
	case pfLogCaptureBackendBPFTap:
		count, err := readPFLogTapCount()
		if err != nil {
			return fmt.Errorf("pflog_bpf_tap_unavailable: %w", err)
		}
		if count < 1 {
			return fmt.Errorf("pflog_bpf_tap_missing")
		}
	case pfLogCaptureBackendIfnet:
		output, err := firewallRunCommand("/sbin/ifconfig", pflogInterfaceName)
		if err != nil {
			return fmt.Errorf("pflog_interface_missing: %w", err)
		}
		if !isPFLogInterfaceUp(output) {
			return fmt.Errorf("pflog_interface_down")
		}
	default:
		return fmt.Errorf("pflog_capture_backend_unknown")
	}

	return nil
}

func ensurePFLogIfnetReady(ctx context.Context) error {
	_, interfaceErr := waitForPFLogInterface(ctx)
	if interfaceErr != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("failed_to_wait_for_pflog_interface: %w", ctx.Err())
		}

		_, createErr := firewallRunCommand("/sbin/ifconfig", pflogInterfaceName, "create")
		if createErr != nil && !isPflogAlreadyExistsError(createErr) {
			if _, verifyErr := waitForPFLogInterface(ctx); verifyErr != nil {
				return fmt.Errorf("failed_to_prepare_pflog_interface: create: %v; verify: %w", createErr, verifyErr)
			}
		} else if _, verifyErr := waitForPFLogInterface(ctx); verifyErr != nil {
			return fmt.Errorf("failed_to_verify_pflog_interface: %w", verifyErr)
		}
	}

	if _, err := firewallRunCommand("/sbin/ifconfig", pflogInterfaceName, "up"); err != nil {
		return fmt.Errorf("failed_to_bring_up_pflog_interface: %w", err)
	}

	output, err := firewallRunCommand("/sbin/ifconfig", pflogInterfaceName)
	if err != nil {
		return fmt.Errorf("failed_to_verify_pflog_interface: %w", err)
	}
	if !isPFLogInterfaceUp(output) {
		return fmt.Errorf("failed_to_verify_pflog_interface_up")
	}

	return nil
}

func (s *Service) ensurePFLogCaptureReady(ctx context.Context) (pfLogCaptureBackend, error) {
	if err := ensurePFLogKernelModuleLoaded(); err != nil {
		return pfLogCaptureBackendUnknown, err
	}

	tapCount, err := readPFLogTapCount()
	if err == nil {
		if err := ensurePFLogBPFTapReady(tapCount); err != nil {
			return pfLogCaptureBackendUnknown, err
		}
		return pfLogCaptureBackendBPFTap, nil
	}
	if !isUnknownPFLogTapCountOIDError(err) {
		return pfLogCaptureBackendUnknown, fmt.Errorf("failed_to_detect_pflog_capture_backend: %w", err)
	}

	if err := ensurePFLogIfnetReady(ctx); err != nil {
		return pfLogCaptureBackendUnknown, err
	}
	return pfLogCaptureBackendIfnet, nil
}

func (s *Service) runFirewallLogWatcher(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		if !s.isFirewallServiceEnabledForTelemetry() {
			s.setFirewallLiveSourceStatus("unavailable", "firewall_service_disabled")
			select {
			case <-ctx.Done():
				return
			case <-time.After(firewallLiveLogRestartDelay):
			}
			continue
		}

		backend, err := s.ensurePFLogCaptureReady(ctx)
		if err != nil {
			if s.setFirewallLiveSourceUnavailable(err.Error()) {
				logger.L.Warn().Err(err).Msg("failed to prepare pflog capture source")
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(firewallLiveLogRestartDelay):
			}
			continue
		}

		ih, err := pcap.NewInactiveHandle(pflogInterfaceName)
		if err != nil {
			if s.setFirewallLiveSourceUnavailable(err.Error()) {
				logger.L.Warn().Err(err).Msg("failed to create pflog capture handle")
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(firewallLiveLogRestartDelay):
			}
			continue
		}
		_ = ih.SetSnapLen(262144)
		_ = ih.SetPromisc(false)
		_ = ih.SetTimeout(500 * time.Millisecond)
		_ = ih.SetBufferSize(4 << 20)
		_ = ih.SetImmediateMode(true)

		handle, err := ih.Activate()
		ih.CleanUp()
		if err != nil {
			if s.setFirewallLiveSourceUnavailable(err.Error()) {
				logger.L.Warn().Err(err).Msg("failed to activate pflog capture handle")
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(firewallLiveLogRestartDelay):
			}
			continue
		}

		s.setFirewallLiveSourceStatus("ok", "")

		packetSource := gopacket.NewPacketSource(handle, handle.LinkType())
		packetSource.Lazy = true
		packetSource.NoCopy = true
		packetCh := packetSource.Packets()
		healthTicker := time.NewTicker(firewallLiveLogHealthInterval)

		errText := "pflog_capture_closed"
	captureLoop:
		for {
			select {
			case <-ctx.Done():
				healthTicker.Stop()
				handle.Close()
				return
			case <-healthTicker.C:
				if err := verifyPFLogCapturePrerequisites(backend); err != nil {
					errText = err.Error()
					break captureLoop
				}
			case packet, ok := <-packetCh:
				if !ok {
					break captureLoop
				}
				s.ingestFirewallLivePacket(packet)
			}
		}
		healthTicker.Stop()
		handle.Close()
		if ctx.Err() != nil {
			return
		}

		if s.setFirewallLiveSourceUnavailable(errText) {
			logger.L.Warn().Msgf("firewall live log watcher unavailable: %s", errText)
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(firewallLiveLogRestartDelay):
		}
	}
}

func (s *Service) runFirewallCounterSampler(ctx context.Context) {
	s.sampleFirewallCounters()

	ticker := time.NewTicker(firewallCounterSampleInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.sampleFirewallCounters()
		}
	}
}

func (s *Service) runFirewallCounterFlusher(ctx context.Context) {
	ticker := time.NewTicker(firewallCounterFlushInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.flushFirewallCounterDeltas()
		}
	}
}

func (s *Service) StartFirewallMonitor(ctx context.Context) {
	_ = s.getFirewallTelemetryRuntime()
	s.loadFirewallCounterState()
	s.SetFirewallServiceEnabledForTelemetry(s.IsFirewallServiceEnabled())

	s.firewallMonOnce.Do(func() {
		s.updateFirewallRuleNames()
		go s.runFirewallCounterSampler(ctx)
		go s.runFirewallCounterFlusher(ctx)
		go s.runFirewallLogWatcher(ctx)
	})
}

func (s *Service) GetFirewallNATRuleCounters() ([]networkServiceInterfaces.FirewallNATRuleCounter, error) {
	rules, err := s.GetFirewallNATRules()
	if err != nil {
		return nil, err
	}

	if len(rules) == 0 {
		return []networkServiceInterfaces.FirewallNATRuleCounter{}, nil
	}

	s.ensureFirewallCountersFresh()
	totalsByRuleID, updatedAt := s.cumulativeCounterTotalsByType("nat")

	counters := make([]networkServiceInterfaces.FirewallNATRuleCounter, 0, len(rules))
	for _, rule := range rules {
		if !rule.Visible {
			continue
		}
		totals := totalsByRuleID[rule.ID]
		counters = append(counters, networkServiceInterfaces.FirewallNATRuleCounter{
			ID:        rule.ID,
			Packets:   totals.Packets,
			Bytes:     totals.Bytes,
			UpdatedAt: updatedAt,
		})
	}

	return counters, nil
}

func firewallLiveHitMatchesFilter(
	item networkServiceInterfaces.FirewallLiveHitEvent,
	filter *networkServiceInterfaces.FirewallLiveHitsFilter,
) bool {
	if filter == nil {
		return true
	}

	if filter.RuleType != "" && !strings.EqualFold(item.RuleType, filter.RuleType) {
		return false
	}
	if filter.RuleID != nil && item.RuleID != *filter.RuleID {
		return false
	}
	if filter.Action != "" && !strings.EqualFold(strings.TrimSpace(item.Action), filter.Action) {
		return false
	}
	if filter.Direction != "" && !strings.EqualFold(strings.TrimSpace(item.Direction), filter.Direction) {
		return false
	}
	if filter.Interface != "" && !strings.EqualFold(strings.TrimSpace(item.Interface), filter.Interface) {
		return false
	}

	if filter.Query != "" {
		q := strings.ToLower(strings.TrimSpace(filter.Query))
		if q != "" {
			rawLine := strings.ToLower(item.RawLine)
			ruleName := strings.ToLower(item.RuleName)
			ruleID := strconv.FormatUint(uint64(item.RuleID), 10)
			if !strings.Contains(rawLine, q) && !strings.Contains(ruleName, q) && !strings.Contains(ruleID, q) {
				return false
			}
		}
	}

	return true
}

func (s *Service) GetFirewallLiveHits(cursor int64, limit int, recent bool, filter *networkServiceInterfaces.FirewallLiveHitsFilter) (*networkServiceInterfaces.FirewallLiveHitsResponse, error) {
	if limit <= 0 {
		limit = firewallLiveDefaultLimit
	}
	if limit > firewallLiveMaxLimit {
		limit = firewallLiveMaxLimit
	}

	runtime := s.getFirewallTelemetryRuntime()
	runtime.mu.RLock()
	items := make([]networkServiceInterfaces.FirewallLiveHitEvent, 0, limit)
	replay := cursor == 0 && recent
	if replay {
		for i := len(runtime.liveHits) - 1; i >= 0 && len(items) < limit; i-- {
			if firewallLiveHitMatchesFilter(runtime.liveHits[i], filter) {
				items = append(items, runtime.liveHits[i])
			}
		}
		slices.Reverse(items)
	}
	// For initial "live view opened" requests, bootstrap the caller to current cursor
	// without replaying historical entries.
	if cursor > 0 && len(runtime.liveHits) > 0 {
		// Cursors are monotonic, so binary search avoids scanning the full ring.
		start := sort.Search(len(runtime.liveHits), func(i int) bool {
			return runtime.liveHits[i].Cursor > cursor
		})

		for i := start; i < len(runtime.liveHits); i++ {
			item := runtime.liveHits[i]
			if !firewallLiveHitMatchesFilter(item, filter) {
				continue
			}
			items = append(items, item)
			if len(items) >= limit {
				break
			}
		}
	}

	nextCursor := cursor
	if replay {
		nextCursor = runtime.liveCursor
	} else if len(items) > 0 {
		nextCursor = items[len(items)-1].Cursor
	} else if runtime.liveCursor > nextCursor {
		nextCursor = runtime.liveCursor
	}

	updatedAt := runtime.liveUpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}

	resp := &networkServiceInterfaces.FirewallLiveHitsResponse{
		Items:        items,
		NextCursor:   nextCursor,
		SourceStatus: runtime.liveSourceStatus,
		SourceError:  runtime.liveSourceError,
		UpdatedAt:    updatedAt,
	}
	runtime.mu.RUnlock()

	if strings.TrimSpace(resp.SourceStatus) == "" {
		resp.SourceStatus = "unavailable"
	}

	return resp, nil
}
