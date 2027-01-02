// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package clusterModels

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/raft"
)

var updateFSMCorpus = flag.Bool("update-fsm-corpus", false, "record the FSM corpus segments that aren't frozen yet")

const fsmCorpusDir = "testdata/fsm-corpus"

type fsmCorpusEntry struct {
	Command        json.RawMessage `json:"command"`
	ExpectRejected bool            `json:"expectRejected,omitempty"`
}

type fsmCorpusResult struct {
	Rejected bool   `json:"rejected"`
	Digest   string `json:"digest"`
}

type fsmCorpusSegment struct {
	Protocol int
	Legacy   bool
	Entries  []fsmCorpusEntry
	Results  []fsmCorpusResult
	Columns  map[string][]string
}

type fsmCorpusOutcome struct {
	Rejected bool
	Error    string
	Snapshot *ClusterSnapshot
}

func fsmCorpusFiles(protocol int) [3]string {
	return fsmCorpusSegmentFiles(fmt.Sprintf("protocol-%02d", protocol))
}

func fsmLegacyCorpusFiles(protocol int) [3]string {
	return fsmCorpusSegmentFiles(fmt.Sprintf("legacy-protocol-%02d", protocol))
}

func fsmCorpusSegmentFiles(name string) [3]string {
	base := filepath.Join(fsmCorpusDir, name)
	return [3]string{base + ".commands.jsonl", base + ".results.jsonl", base + ".columns.json"}
}

func fsmCorpusProtocols() []int {
	return fsmCorpusSegmentProtocols(fsmCorpusManifest, fsmCorpusBuilders)
}

func fsmLegacyCorpusProtocols() []int {
	return fsmCorpusSegmentProtocols(fsmLegacyCorpusManifest, fsmLegacyCorpusBuilders)
}

func fsmCorpusSegmentProtocols(manifest map[int][3]string, builders map[int]func(*fsmCorpusBuilder)) []int {
	protocols := make([]int, 0, len(manifest)+len(builders))
	for protocol := range manifest {
		protocols = append(protocols, protocol)
	}
	for protocol := range builders {
		if !slices.Contains(protocols, protocol) {
			protocols = append(protocols, protocol)
		}
	}
	slices.Sort(protocols)
	return protocols
}

func readJSONLines[T any](path string) ([]T, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var out []T
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for line := 1; scanner.Scan(); line++ {
		if len(bytes.TrimSpace(scanner.Bytes())) == 0 {
			continue
		}
		var value T
		if err := json.Unmarshal(scanner.Bytes(), &value); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		out = append(out, value)
	}
	return out, scanner.Err()
}

func writeJSONLines[T any](path string, values []T) error {
	var buf bytes.Buffer
	for _, value := range values {
		line, err := json.Marshal(value)
		if err != nil {
			return err
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

func loadFSMCorpusSegment(protocol int) (fsmCorpusSegment, error) {
	return loadFSMCorpusSegmentFiles(fsmCorpusSegment{Protocol: protocol}, fsmCorpusFiles(protocol))
}

func loadFSMCorpusSegmentFiles(segment fsmCorpusSegment, files [3]string) (fsmCorpusSegment, error) {
	protocol := segment.Protocol
	var err error
	if segment.Entries, err = readJSONLines[fsmCorpusEntry](files[0]); err != nil {
		return segment, err
	}
	if segment.Results, err = readJSONLines[fsmCorpusResult](files[1]); err != nil {
		return segment, err
	}
	raw, err := os.ReadFile(files[2])
	if err != nil {
		return segment, err
	}
	if err := json.Unmarshal(raw, &segment.Columns); err != nil {
		return segment, fmt.Errorf("%s: %w", files[2], err)
	}
	if len(segment.Entries) != len(segment.Results) {
		return segment, fmt.Errorf("protocol %d: %d commands but %d results", protocol, len(segment.Entries), len(segment.Results))
	}
	return segment, nil
}

func loadFSMCorpus(t *testing.T) []fsmCorpusSegment {
	t.Helper()
	segments := make([]fsmCorpusSegment, 0)
	for _, protocol := range fsmCorpusProtocols() {
		segment, err := loadFSMCorpusSegment(protocol)
		if err != nil {
			t.Fatalf("load FSM corpus segment %d: %v (record it with -update-fsm-corpus)", protocol, err)
		}
		segments = append(segments, segment)
	}
	return segments
}

func loadFSMLegacyCorpus(t *testing.T) []fsmCorpusSegment {
	t.Helper()
	segments := make([]fsmCorpusSegment, 0)
	for _, protocol := range fsmLegacyCorpusProtocols() {
		segment, err := loadFSMCorpusSegmentFiles(fsmCorpusSegment{Protocol: protocol, Legacy: true}, fsmLegacyCorpusFiles(protocol))
		if err != nil {
			t.Fatalf("load legacy FSM corpus segment %d: %v (record it on a build from protocol %d)", protocol, err, protocol)
		}
		segments = append(segments, segment)
	}
	return segments
}

func fsmCorpusFileHash(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

type fsmCorpusReplay struct {
	t     *testing.T
	fsm   *FSMDispatcher
	index uint64
}

func newFSMCorpusReplay(t *testing.T) *fsmCorpusReplay {
	t.Helper()
	fsm := NewFSMDispatcher(newClusterModelTestDB(t, &EncryptionKeyTombstone{}))
	RegisterDefaultHandlers(fsm)
	return &fsmCorpusReplay{t: t, fsm: fsm}
}

func (r *fsmCorpusReplay) apply(entry fsmCorpusEntry) (outcome fsmCorpusOutcome) {
	r.t.Helper()
	r.index++
	defer func() {
		if recovered := recover(); recovered != nil {
			r.t.Fatalf("FSM entry %d panicked: %v", r.index, recovered)
		}
	}()
	response := r.fsm.Apply(&raft.Log{Type: raft.LogCommand, Index: r.index, Data: entry.Command})
	if err, ok := response.(error); ok && err != nil {
		outcome.Rejected = true
		outcome.Error = err.Error()
	} else if response != nil {
		r.t.Fatalf("FSM entry %d returned %T", r.index, response)
	}
	snapshot, err := captureClusterSnapshot(r.fsm.DB)
	if err != nil {
		r.t.Fatalf("capture after FSM entry %d: %v", r.index, err)
	}
	outcome.Snapshot = snapshot
	return outcome
}

func (r *fsmCorpusReplay) snapshotInto(t *testing.T) *fsmCorpusReplay {
	t.Helper()
	snapshot, err := r.fsm.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	sink := &fsmCorpusSnapshotSink{}
	if err := snapshot.Persist(sink); err != nil {
		t.Fatalf("persist snapshot: %v", err)
	}
	restored := newFSMCorpusReplay(t)
	if err := restored.fsm.Restore(io.NopCloser(bytes.NewReader(sink.Bytes()))); err != nil {
		t.Fatalf("restore snapshot: %v", err)
	}
	restored.index = r.index
	return restored
}

type fsmCorpusSnapshotSink struct {
	bytes.Buffer
}

func (*fsmCorpusSnapshotSink) ID() string    { return "fsm-corpus" }
func (*fsmCorpusSnapshotSink) Cancel() error { return nil }
func (*fsmCorpusSnapshotSink) Close() error  { return nil }

func fsmCorpusColumns(snapshot *ClusterSnapshot) map[string][]string {
	columns := make(map[string][]string, len(snapshot.Tables))
	for _, table := range snapshot.Tables {
		columns[table.Name] = slices.Clone(table.Columns)
	}
	return columns
}

func projectedFSMCorpusDigest(snapshot *ClusterSnapshot, columns map[string][]string) (string, error) {
	projected := &ClusterSnapshot{}
	seen := make(map[string]bool, len(columns))
	for _, table := range snapshot.Tables {
		recorded, ok := columns[table.Name]
		if !ok {
			continue
		}
		seen[table.Name] = true
		positions := make([]int, len(recorded))
		for i, column := range recorded {
			at := slices.Index(table.Columns, column)
			if at < 0 {
				return "", fmt.Errorf("table %s lost recorded column %s", table.Name, column)
			}
			positions[i] = at
		}
		rows := make([][]any, len(table.Rows))
		for i, row := range table.Rows {
			rows[i] = make([]any, len(positions))
			for j, at := range positions {
				rows[i][j] = row[at]
			}
		}
		projected.Tables = append(projected.Tables, SnapshotTable{
			Name: table.Name, Columns: recorded, Rows: rows, Sequence: table.Sequence,
		})
	}
	for name := range columns {
		if !seen[name] {
			return "", fmt.Errorf("recorded table %s is no longer replicated", name)
		}
	}
	return ClusterSnapshotDigest(projected)
}

func fsmCorpusEntryLabel(segment fsmCorpusSegment, at int) string {
	var command Command
	_ = json.Unmarshal(segment.Entries[at].Command, &command)
	kind := "protocol"
	if segment.Legacy {
		kind = "legacy protocol"
	}
	return fmt.Sprintf("%s %d entry %d (%s/%s)", kind, segment.Protocol, at+1, command.Type, command.Action)
}

func TestFSMCorpusSegmentsAreFrozen(t *testing.T) {
	for _, protocol := range fsmCorpusProtocols() {
		if _, frozen := fsmCorpusManifest[protocol]; !frozen {
			t.Errorf("FSM corpus segment %d isn't frozen: record it with -update-fsm-corpus and add the printed hashes to fsmCorpusManifest", protocol)
			continue
		}
		checkFSMCorpusSegmentHashes(t, fsmCorpusManifest[protocol], fsmCorpusFiles(protocol))
	}
	for _, protocol := range fsmLegacyCorpusProtocols() {
		if _, frozen := fsmLegacyCorpusManifest[protocol]; !frozen {
			t.Errorf("legacy FSM corpus segment %d isn't frozen: record it on a build from protocol %d and add its hashes to fsmLegacyCorpusManifest", protocol, protocol)
			continue
		}
		checkFSMCorpusSegmentHashes(t, fsmLegacyCorpusManifest[protocol], fsmLegacyCorpusFiles(protocol))
	}
}

func checkFSMCorpusSegmentHashes(t *testing.T, hashes [3]string, files [3]string) {
	t.Helper()
	for i, path := range files {
		got, err := fsmCorpusFileHash(path)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		if got != hashes[i] {
			t.Errorf("%s changed (sha256 %s, manifest %s): a shipped FSM corpus segment must never change; add a new segment instead", path, got, hashes[i])
		}
	}
}

func checkFSMCorpusOutcome(t *testing.T, segment fsmCorpusSegment, at int, outcome fsmCorpusOutcome) {
	t.Helper()
	entry, want := segment.Entries[at], segment.Results[at]
	label := fsmCorpusEntryLabel(segment, at)
	if outcome.Rejected != want.Rejected {
		t.Fatalf("%s: rejected=%v, recorded %v (%s); a shipped handler changed what it accepts", label, outcome.Rejected, want.Rejected, outcome.Error)
	}
	if outcome.Rejected != entry.ExpectRejected {
		t.Fatalf("%s: rejected=%v but the corpus expects %v (%s)", label, outcome.Rejected, entry.ExpectRejected, outcome.Error)
	}
	digest, err := projectedFSMCorpusDigest(outcome.Snapshot, segment.Columns)
	if err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	if digest != want.Digest {
		t.Fatalf("%s: replicated state differs from the recorded result; a shipped handler changed what it writes", label)
	}
}

func TestFSMCorpusReproducesRecordedResults(t *testing.T) {
	segments := loadFSMCorpus(t)
	replay := newFSMCorpusReplay(t)
	for _, segment := range segments {
		for at, entry := range segment.Entries {
			checkFSMCorpusOutcome(t, segment, at, replay.apply(entry))
		}
	}
}

func TestFSMLegacyCorpusReproducesRecordedResults(t *testing.T) {
	for _, segment := range loadFSMLegacyCorpus(t) {
		first, second := newFSMCorpusReplay(t), newFSMCorpusReplay(t)
		for at, entry := range segment.Entries {
			checkFSMCorpusOutcome(t, segment, at, first.apply(entry))
			checkFSMCorpusOutcome(t, segment, at, second.apply(entry))
		}
	}
}

func TestFSMCorpusCoversEveryHandler(t *testing.T) {
	segments := append(loadFSMCorpus(t), loadFSMLegacyCorpus(t)...)
	fsm := NewFSMDispatcher(newClusterModelTestDB(t))
	RegisterDefaultHandlers(fsm)
	used := make(map[string]bool)
	for _, segment := range segments {
		for at, entry := range segment.Entries {
			var command Command
			if err := json.Unmarshal(entry.Command, &command); err != nil {
				t.Fatalf("%s: %v", fsmCorpusEntryLabel(segment, at), err)
			}
			key := command.Type + "/" + command.Action
			if protocol := fsm.Protocol(command.Type, command.Action); protocol > segment.Protocol {
				t.Errorf("%s needs protocol %d", fsmCorpusEntryLabel(segment, at), protocol)
			}
			used[key] = true
		}
	}
	fsm.mu.RLock()
	defer fsm.mu.RUnlock()
	missing := make([]string, 0)
	for key := range fsm.handlers {
		if !used[key] {
			missing = append(missing, key)
		}
	}
	slices.Sort(missing)
	if len(missing) > 0 {
		t.Fatalf("the FSM corpus has no entry for %d handlers; add them in a new segment:\n%s", len(missing), strings.Join(missing, "\n"))
	}
}

func TestFSMCorpusIsDeterministic(t *testing.T) {
	segments := loadFSMCorpus(t)
	first, second := newFSMCorpusReplay(t), newFSMCorpusReplay(t)
	for _, segment := range segments {
		for at, entry := range segment.Entries {
			a, b := first.apply(entry), second.apply(entry)
			da, err := ClusterSnapshotDigest(a.Snapshot)
			if err != nil {
				t.Fatal(err)
			}
			db, err := ClusterSnapshotDigest(b.Snapshot)
			if err != nil {
				t.Fatal(err)
			}
			if a.Rejected != b.Rejected || da != db {
				t.Fatalf("%s: two fresh databases disagree", fsmCorpusEntryLabel(segment, at))
			}
		}
	}
}

func TestFSMCorpusSurvivesSnapshotRestore(t *testing.T) {
	segments := loadFSMCorpus(t)
	total := 0
	for _, segment := range segments {
		total += len(segment.Entries)
	}
	middle := total / 2
	replay := newFSMCorpusReplay(t)
	seen := 0
	for _, segment := range segments {
		for at, entry := range segment.Entries {
			if seen == middle {
				replay = replay.snapshotInto(t)
			}
			seen++
			outcome := replay.apply(entry)
			if seen <= middle {
				continue
			}
			digest, err := projectedFSMCorpusDigest(outcome.Snapshot, segment.Columns)
			if err != nil {
				t.Fatalf("%s: %v", fsmCorpusEntryLabel(segment, at), err)
			}
			if outcome.Rejected != segment.Results[at].Rejected || digest != segment.Results[at].Digest {
				t.Fatalf("%s: after a snapshot and restore at entry %d, the state differs from a straight replay", fsmCorpusEntryLabel(segment, at), middle)
			}
		}
	}
}

func TestFSMCorpusBuildersApplyAsIntended(t *testing.T) {
	replay := newFSMCorpusReplay(t)
	for _, protocol := range fsmCorpusProtocols() {
		if _, frozen := fsmCorpusManifest[protocol]; frozen {
			segment, err := loadFSMCorpusSegment(protocol)
			if err != nil {
				t.Fatalf("frozen segment %d: %v", protocol, err)
			}
			for _, entry := range segment.Entries {
				replay.apply(entry)
			}
			continue
		}
		builder := newFSMCorpusBuilder(t)
		fsmCorpusBuilders[protocol](builder)
		segment := fsmCorpusSegment{Protocol: protocol, Entries: builder.entries}
		for at, entry := range builder.entries {
			outcome := replay.apply(entry)
			if outcome.Rejected != entry.ExpectRejected {
				t.Fatalf("%s: rejected=%v but the builder expects %v: %s", fsmCorpusEntryLabel(segment, at), outcome.Rejected, entry.ExpectRejected, outcome.Error)
			}
		}
	}
}

func TestFSMCorpusRecord(t *testing.T) {
	if !*updateFSMCorpus {
		t.Skip("run with -update-fsm-corpus to record unfrozen segments")
	}
	segments := make([]fsmCorpusSegment, 0)
	for _, protocol := range fsmCorpusProtocols() {
		if _, frozen := fsmCorpusManifest[protocol]; frozen {
			segment, err := loadFSMCorpusSegment(protocol)
			if err != nil {
				t.Fatalf("frozen segment %d: %v", protocol, err)
			}
			segments = append(segments, segment)
			continue
		}
		build, ok := fsmCorpusBuilders[protocol]
		if !ok {
			t.Fatalf("segment %d has neither a manifest entry nor a builder", protocol)
		}
		builder := newFSMCorpusBuilder(t)
		build(builder)
		segments = append(segments, fsmCorpusSegment{Protocol: protocol, Entries: builder.entries})
	}

	first, second := newFSMCorpusReplay(t), newFSMCorpusReplay(t)
	var columns map[string][]string
	for i := range segments {
		segment := &segments[i]
		_, frozen := fsmCorpusManifest[segment.Protocol]
		recorded := make([]fsmCorpusResult, 0, len(segment.Entries))
		for at, entry := range segment.Entries {
			a, b := first.apply(entry), second.apply(entry)
			label := fsmCorpusEntryLabel(*segment, at)
			if a.Rejected != entry.ExpectRejected {
				t.Fatalf("%s: rejected=%v but the builder expects %v (%s)", label, a.Rejected, entry.ExpectRejected, a.Error)
			}
			da, _ := ClusterSnapshotDigest(a.Snapshot)
			db, _ := ClusterSnapshotDigest(b.Snapshot)
			if a.Rejected != b.Rejected || da != db {
				t.Fatalf("%s: two fresh databases disagree, so the handler isn't deterministic", label)
			}
			if frozen {
				continue
			}
			if columns == nil {
				columns = fsmCorpusColumns(a.Snapshot)
			}
			digest, err := projectedFSMCorpusDigest(a.Snapshot, columns)
			if err != nil {
				t.Fatalf("%s: %v", label, err)
			}
			recorded = append(recorded, fsmCorpusResult{Rejected: a.Rejected, Digest: digest})
		}
		if frozen {
			continue
		}
		segment.Results, segment.Columns = recorded, columns
		files := fsmCorpusFiles(segment.Protocol)
		if err := os.MkdirAll(fsmCorpusDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := writeJSONLines(files[0], segment.Entries); err != nil {
			t.Fatal(err)
		}
		if err := writeJSONLines(files[1], segment.Results); err != nil {
			t.Fatal(err)
		}
		rawColumns, err := json.MarshalIndent(segment.Columns, "", "\t")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(files[2], append(rawColumns, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		hashes := [3]string{}
		for i, path := range files {
			hashes[i], _ = fsmCorpusFileHash(path)
		}
		t.Logf("recorded segment %d with %d entries; freeze it with:\n\t%d: {%q, %q, %q},", segment.Protocol, len(segment.Entries), segment.Protocol, hashes[0], hashes[1], hashes[2])
	}
}
