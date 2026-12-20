// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package systemServiceInterfaces

import (
	"io"
	"time"
)

type FileNode struct {
	ID        string    `json:"id"`
	Date      time.Time `json:"date"`
	Type      string    `json:"type" enums:"file,folder"`
	Lazy      bool      `json:"lazy,omitempty"`
	Size      int64     `json:"size,omitempty"`
	Mode      string    `json:"mode,omitempty"`
	Owner     string    `json:"owner,omitempty"`
	Group     string    `json:"group,omitempty"`
	Link      string    `json:"link,omitempty"`
	Broken    bool      `json:"broken,omitempty"`
	Special   string    `json:"special,omitempty" enums:"fifo,socket,device"`
	Mount     string    `json:"mount,omitempty"`
	Protected string    `json:"protected,omitempty" enums:"root,system_folder,base_system,mount_point,contains_mount_point,jail_root,sylve_data,contains_sylve_data"`
}

type FileProperties struct {
	FileNode
	UID                  uint32     `json:"uid"`
	GID                  uint32     `json:"gid"`
	Allocated            int64      `json:"allocated,omitempty"`
	Created              *time.Time `json:"created,omitempty"`
	Accessed             time.Time  `json:"accessed"`
	PermissionsProtected string     `json:"permissionsProtected,omitempty" enums:"root,system_folder,base_system,jail_root,sylve_data"`
	RecursiveProtected   string     `json:"recursiveProtected,omitempty" enums:"root,system_folder,base_system,jail_root,sylve_data,contains_sylve_data"`
}

type FileUsage struct {
	Files      int64 `json:"files"`
	Folders    int64 `json:"folders"`
	Bytes      int64 `json:"bytes"`
	Allocated  int64 `json:"allocated"`
	Mounts     int64 `json:"mounts"`
	Unreadable int64 `json:"unreadable"`
}

type FileAccount struct {
	Name string `json:"name"`
	ID   uint32 `json:"id"`
}

type FileAccounts struct {
	Users  []FileAccount `json:"users"`
	Groups []FileAccount `json:"groups"`
}

type FilePermissionsChange struct {
	Owner     string `json:"owner"`
	Group     string `json:"group"`
	Mode      string `json:"mode"`
	Recursive bool   `json:"recursive"`
}

type FilePermissionsResult struct {
	Updated int64 `json:"updated"`
	Failed  int64 `json:"failed"`
	Mounts  int64 `json:"mounts"`
}

type FileListing struct {
	Entries   []FileNode `json:"entries"`
	Total     int        `json:"total"`
	Matched   int        `json:"matched"`
	Truncated bool       `json:"truncated"`
}

type FileTransferItem struct {
	Source      string `json:"source" binding:"required"`
	Destination string `json:"destination" binding:"required"`
}

type FileDownload struct {
	Reader  io.ReadSeekCloser
	Name    string
	ModTime time.Time
}
