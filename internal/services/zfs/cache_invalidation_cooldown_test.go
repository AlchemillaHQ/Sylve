// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zfs

import (
	"context"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal/db"
	"github.com/alchemillahq/sylve/internal/db/models"
	"github.com/alchemillahq/sylve/internal/testutil"
)

func TestDeferredCacheRefreshKeepsInvalidationPending(t *testing.T) {
	conn := testutil.NewSQLiteTestDB(t, &models.ZFSCacheInvalidation{})
	now := time.Now().UTC().Truncate(time.Millisecond)
	invalidation := models.ZFSCacheInvalidation{
		Kind:         db.ZFSCacheKindSnapshot,
		Generation:   1,
		FirstDirtyAt: now.Add(-time.Minute),
		LastDirtyAt:  now.Add(-time.Minute),
	}
	if err := conn.Create(&invalidation).Error; err != nil {
		t.Fatalf("failed creating invalidation: %v", err)
	}

	err := processCacheInvalidations(context.Background(), conn, now, func(context.Context, string) error {
		return errCacheRefreshDeferred
	})
	if err != nil {
		t.Fatalf("deferred refresh must not report an error: %v", err)
	}

	var remaining int64
	if err := conn.Model(&models.ZFSCacheInvalidation{}).Count(&remaining).Error; err != nil {
		t.Fatalf("failed counting invalidations: %v", err)
	}
	if remaining != 1 {
		t.Fatalf("pending invalidations = %d, want 1", remaining)
	}
}

func TestZFSCacheRefreshDueHonoursCooldownPerKind(t *testing.T) {
	now := time.Now()
	service := &Service{
		zfsRefreshAt: map[string]time.Time{
			db.ZFSCacheKindSnapshot:       now.Add(-30 * time.Second),
			db.ZFSCacheKindGenericDataset: now.Add(-30 * time.Second),
		},
	}

	if service.zfsCacheRefreshDue(db.ZFSCacheKindSnapshot, now) {
		t.Fatal("snapshot refresh must wait for its cooldown")
	}
	if !service.zfsCacheRefreshDue(db.ZFSCacheKindGenericDataset, now) {
		t.Fatal("dataset refresh must be due after its cooldown")
	}
	if !service.zfsCacheRefreshDue(db.ZFSCacheKindSnapshot, now.Add(snapshotCacheRefreshCooldown)) {
		t.Fatal("snapshot refresh must be due once the cooldown has passed")
	}
	if !(&Service{}).zfsCacheRefreshDue(db.ZFSCacheKindSnapshot, now) {
		t.Fatal("a kind that was never refreshed must be due")
	}
}

func TestRecordZFSRefreshAttemptBacksOffFailures(t *testing.T) {
	service := &Service{}

	service.recordZFSRefreshAttempt(db.ZFSCacheKindGenericDataset)

	recorded := time.Now()
	if service.zfsCacheRefreshDue(db.ZFSCacheKindGenericDataset, recorded.Add(time.Second)) {
		t.Fatal("a failed attempt must still back off")
	}
	if !service.zfsCacheRefreshDue(db.ZFSCacheKindGenericDataset, recorded.Add(datasetCacheRefreshCooldown)) {
		t.Fatal("a failed attempt must be retried after the cooldown")
	}
}
