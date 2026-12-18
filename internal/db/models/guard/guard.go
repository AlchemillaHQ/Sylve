// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package guardModels

import "time"

const (
	ProtectionSylve = "sylve"
	ProtectionSSH   = "ssh"

	ScopePorts = "ports"
	ScopeAll   = "all"
)

type GuardSettings struct {
	ID         uint     `json:"id" gorm:"primaryKey;autoIncrement"`
	NeverBan   []string `json:"neverBan" gorm:"serializer:json;type:json"`
	IPv6Prefix int      `json:"ipv6Prefix" gorm:"default:64"`

	Running             bool     `json:"running" gorm:"-"`
	Error               string   `json:"error,omitempty" gorm:"-"`
	BroadTrustedProxies []string `json:"broadTrustedProxies,omitempty" gorm:"-"`
}

type GuardProtection struct {
	Name        string `json:"name" gorm:"primaryKey"`
	Enabled     bool   `json:"enabled"`
	MaxFailures int    `json:"maxFailures"`
	FindTime    int    `json:"findTime"`
	BanTime     int    `json:"banTime"`
	Escalate    bool   `json:"escalate"`
	MaxBanTime  int    `json:"maxBanTime"`
	Scope       string `json:"scope"`

	Ports         []int      `json:"ports" gorm:"-"`
	ActiveBans    int        `json:"activeBans" gorm:"-"`
	LastFailureAt *time.Time `json:"lastFailureAt,omitempty" gorm:"-"`
	Problem       string     `json:"problem,omitempty" gorm:"-"`
}

type GuardBan struct {
	ID         uint       `json:"id" gorm:"primaryKey;autoIncrement"`
	Protection string     `json:"protection" gorm:"uniqueIndex:idx_guard_ban_identity,priority:1"`
	Address    string     `json:"address" gorm:"uniqueIndex:idx_guard_ban_identity,priority:2"`
	Reason     string     `json:"reason"`
	Failures   int        `json:"failures"`
	Offences   int        `json:"offences"`
	Manual     bool       `json:"manual"`
	BannedAt   time.Time  `json:"bannedAt"`
	ExpiresAt  *time.Time `json:"expiresAt"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}
