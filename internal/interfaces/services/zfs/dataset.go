// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package zfsServiceInterfaces

import (
	"time"

	"github.com/alchemillahq/gzfs"
)

// type zDataset struct {
// 	Dataset zfs.Dataset
// }

type Dataset struct {
	Name          string `json:"name"`
	Origin        string `json:"origin"`
	GUID          string `json:"guid"`
	Used          uint64 `json:"used"`
	Avail         uint64 `json:"avail"`
	Recordsize    uint64 `json:"recordsize"`
	Mountpoint    string `json:"mountpoint"`
	Compression   string `json:"compression"`
	Type          string `json:"type"`
	Written       uint64 `json:"written"`
	Volsize       uint64 `json:"volsize"`
	VolBlockSize  uint64 `json:"volblocksize"`
	Logicalused   uint64 `json:"logicalused"`
	Usedbydataset uint64 `json:"usedbydataset"`
	Quota         uint64 `json:"quota"`
	Referenced    uint64 `json:"referenced"`
	Mounted       bool   `json:"mounted"`
	Checksum      string `json:"checksum"`
	Dedup         string `json:"dedup"`
	ACLInherit    string `json:"aclinherit"`
	ACLMode       string `json:"aclmode"`
	PrimaryCache  string `json:"primarycache"`
	VolMode       string `json:"volmode"`
}

type DatasetDeletionTarget struct {
	Name string `json:"name"`
	GUID string `json:"guid"`
}

type CreatePeriodicSnapshotJobRequest struct {
	GUID          string  `json:"guid" binding:"required"`
	Prefix        string  `json:"prefix" binding:"required"`
	Recursive     *bool   `json:"recursive"`
	Interval      *int    `json:"interval"`
	CronExpr      string  `json:"cronExpr"`
	RetentionType *string `json:"retentionType"`

	KeepLast   *int `json:"keepLast"`
	MaxAgeDays *int `json:"maxAgeDays"`

	KeepHourly  *int `json:"keepHourly"`
	KeepDaily   *int `json:"keepDaily"`
	KeepWeekly  *int `json:"keepWeekly"`
	KeepMonthly *int `json:"keepMonthly"`
	KeepYearly  *int `json:"keepYearly"`
}

type SnapshotSummary struct {
	Name       string    `json:"name"`
	Dataset    string    `json:"dataset"`
	Snapshot   string    `json:"snapshot"`
	Pool       string    `json:"pool"`
	GUID       string    `json:"guid"`
	CreatedAt  time.Time `json:"createdAt"`
	CreateTXG  uint64    `json:"createTxg"`
	Used       uint64    `json:"used"`
	Referenced uint64    `json:"referenced"`
	Clones     []string  `json:"clones"`
	Holds      int       `json:"holds"`
}

type BulkDeletePeriodicSnapshotsRequest struct {
	IDs []uint `json:"ids" binding:"required,min=1,max=1024,unique,dive,gt=0"`
}

type ModifyPeriodicSnapshotRetentionRequest struct {
	Interval      *int    `json:"interval"`
	CronExpr      *string `json:"cronExpr"`
	RetentionType *string `json:"retentionType"`

	KeepLast   *int `json:"keepLast"`
	MaxAgeDays *int `json:"maxAgeDays"`

	KeepHourly  *int `json:"keepHourly"`
	KeepDaily   *int `json:"keepDaily"`
	KeepWeekly  *int `json:"keepWeekly"`
	KeepMonthly *int `json:"keepMonthly"`
	KeepYearly  *int `json:"keepYearly"`
}

type PaginatedSnapshotsResponse struct {
	LastPage int             `json:"last_page"`
	Data     []*gzfs.Dataset `json:"data"`
}

type SortParam struct {
	Field string `form:"field"`
	Dir   string `form:"dir"`
}

type PaginatedDatasetsRequest struct {
	DatasetType gzfs.DatasetType `form:"datasetType" binding:"required"`
	Page        int              `form:"page"`
	Size        int              `form:"size"`
	Search      string           `form:"search"`
	NameFilter  string           `form:"nameFilter"`

	Sort    []SortParam       `form:"-"`
	Visible func(string) bool `form:"-"`
}

type PaginatedDatasetsResponse struct {
	LastPage int             `json:"last_page"`
	Data     []*gzfs.Dataset `json:"data"`
}
