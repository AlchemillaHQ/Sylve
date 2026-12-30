// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zelta

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alchemillahq/sylve/internal/remoteexec"
	"github.com/alchemillahq/sylve/pkg/utils"
)

const (
	replicationTransferStallTimeout = 5 * time.Minute
	replicationTransferStallCheck   = 10 * time.Second
)

type replicationTransferProgress struct {
	mu        sync.Mutex
	moved     uint64
	total     uint64
	snapshot  string
	changedAt time.Time
	pending   []byte
	kept      bytes.Buffer
}

func newReplicationTransferProgress(now time.Time) *replicationTransferProgress {
	return &replicationTransferProgress{changedAt: now}
}

func (p *replicationTransferProgress) Write(data []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pending = append(p.pending, data...)
	for {
		index := bytes.IndexByte(p.pending, '\n')
		if index < 0 {
			break
		}
		p.observeLine(string(p.pending[:index]))
		p.pending = p.pending[index+1:]
	}
	return len(data), nil
}

func (p *replicationTransferProgress) observeLine(line string) {
	fields := strings.Split(strings.TrimRight(line, "\r"), "\t")
	if len(fields) == 3 && strings.Count(fields[0], ":") == 2 {
		if moved, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
			if moved != p.moved || fields[2] != p.snapshot {
				p.moved, p.snapshot, p.changedAt = moved, fields[2], time.Now()
			}
			return
		}
	}
	if len(fields) == 2 && fields[0] == "size" {
		if total, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
			p.total = total
		}
	}
	if p.kept.Len() > 0 {
		p.kept.WriteByte('\n')
	}
	p.kept.WriteString(line)
}

func (p *replicationTransferProgress) idleFor(now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return now.Sub(p.changedAt)
}

func (p *replicationTransferProgress) snapshotBytes() (uint64, uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.moved, p.total
}

func (p *replicationTransferProgress) output() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.pending) > 0 {
		p.observeLine(string(p.pending))
		p.pending = nil
	}
	return strings.TrimSpace(p.kept.String())
}

func (s *Service) trackReplicationTransfer(policyID uint, progress *replicationTransferProgress) func() {
	if policyID == 0 {
		return func() {}
	}
	s.liveTransfers.Store(policyID, progress)
	return func() { s.liveTransfers.CompareAndDelete(policyID, progress) }
}

func (s *Service) liveReplicationTransfer(policyID uint) (uint64, uint64, bool) {
	value, ok := s.liveTransfers.Load(policyID)
	if !ok {
		return 0, 0, false
	}
	moved, total := value.(*replicationTransferProgress).snapshotBytes()
	return moved, total, true
}

const replicationSnapshotDestroyBatch = 50

func (s *Service) destroyLocalSnapshotsBatch(ctx context.Context, dataset string, names []string) error {
	parsedDataset, err := remoteexec.ParseZFSDataset(dataset)
	if err != nil {
		return fmt.Errorf("replication_snapshot_dataset_invalid: %w", err)
	}
	for start := 0; start < len(names); start += replicationSnapshotDestroyBatch {
		chunk := names[start:min(start+replicationSnapshotDestroyBatch, len(names))]
		for _, name := range chunk {
			if err := validateReplicationSnapshotName(name); err != nil {
				return err
			}
			if _, err := remoteexec.ParseZFSSnapshotName(name); err != nil {
				return err
			}
		}
		if output, err := utils.RunCommandWithContext(ctx, "zfs", "destroy", "-r",
			parsedDataset.String()+"@"+strings.Join(chunk, ",")); err != nil {
			return fmt.Errorf("replication_snapshot_batch_destroy_failed: %s: %w", strings.TrimSpace(output), err)
		}
	}
	return nil
}
