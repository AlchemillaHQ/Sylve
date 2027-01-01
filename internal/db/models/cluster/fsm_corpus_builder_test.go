// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"encoding/json"
	"testing"
	"time"
)

const (
	fsmCorpusNodeA = "0a0a0a0a-0000-4000-8000-00000000000a"
	fsmCorpusNodeB = "0b0b0b0b-0000-4000-8000-00000000000b"
	fsmCorpusNodeC = "0c0c0c0c-0000-4000-8000-00000000000c"
	fsmCorpusNodeD = "0d0d0d0d-0000-4000-8000-00000000000d"
)

var fsmCorpusEpoch = time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)

var fsmCorpusBuilders = map[int]func(*fsmCorpusBuilder){
	10: buildFSMCorpusProtocol10,
	11: fsmCorpusRealmSessions,
}

func buildFSMCorpusProtocol10(b *fsmCorpusBuilder) {
	fsmCorpusIdentity(b)
	fsmCorpusBackups(b)
	fsmCorpusReplication(b)
	fsmCorpusMembership(b)
}

type fsmCorpusBuilder struct {
	t       *testing.T
	now     time.Time
	entries []fsmCorpusEntry
}

func newFSMCorpusBuilder(t *testing.T) *fsmCorpusBuilder {
	return &fsmCorpusBuilder{t: t, now: fsmCorpusEpoch}
}

func (b *fsmCorpusBuilder) at() time.Time {
	return b.now.Add(time.Second)
}

func (b *fsmCorpusBuilder) wait(d time.Duration) {
	b.now = b.now.Add(d)
}

func (b *fsmCorpusBuilder) add(commandType, action string, payload any) {
	b.t.Helper()
	b.append(commandType, action, payload, false)
}

func (b *fsmCorpusBuilder) reject(commandType, action string, payload any) {
	b.t.Helper()
	b.append(commandType, action, payload, true)
}

func (b *fsmCorpusBuilder) append(commandType, action string, payload any, expectRejected bool) {
	b.t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		b.t.Fatalf("marshal %s/%s: %v", commandType, action, err)
	}
	b.now = b.now.Add(time.Second)
	command, err := json.Marshal(Command{
		Version:   CurrentCommandVersion,
		DecidedAt: NormalizeCommandTime(b.now),
		Type:      commandType,
		Action:    action,
		Data:      data,
	})
	if err != nil {
		b.t.Fatalf("marshal %s/%s command: %v", commandType, action, err)
	}
	b.entries = append(b.entries, fsmCorpusEntry{Command: command, ExpectRejected: expectRejected})
}
