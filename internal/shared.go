// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package internal

import (
	"strings"
	"unicode/utf8"
)

type BaseConfigAdmin struct {
	Email              string `json:"email"`
	Password           string `json:"password"`
	ForcePasswordReset bool   `json:"forcePasswordReset"`
}

type TLSConfig struct {
	CertFile string `json:"certFile"`
	KeyFile  string `json:"keyFile"`
}

type Raft struct {
	Reset bool `json:"reset"`
}

type DHTConfig struct {
	Port    int  `json:"port"`
	Enabled bool `json:"enabled"`
}

type BTT struct {
	DHT DHTConfig `json:"dht"`
}

type AuthConfig struct {
	EnablePAM  bool   `json:"enablePAM"`
	PAMService string `json:"pamService"`
}

type Environment string

const (
	Development Environment = "development"
	Production  Environment = "production"
	Debug       Environment = "debug"
)

type JailsConfig struct {
	DisableDevFS bool `json:"disableDevFS"`
}

type ZFSConfig struct {
	Tune bool `json:"tune"`
}

type UploadsConfig struct {
	MaxFileBytes           int64 `json:"maxFileBytes"`
	MaxConcurrentTransfers int64 `json:"maxConcurrentTransfers"`
}

type MetricsConfig struct {
	Enabled bool   `json:"enabled"`
	Token   string `json:"token"`
}

type SylveConfig struct {
	Environment    Environment     `json:"environment"`
	ProxyToVite    bool            `json:"proxyToVite"`
	Profile        bool            `json:"profile"`
	IP             string          `json:"ip"`
	Port           int             `json:"port"`
	HTTPPort       int             `json:"httpPort"`
	LogLevel       int8            `json:"logLevel"`
	Admin          BaseConfigAdmin `json:"admin"`
	DataPath       string          `json:"dataPath"`
	TLS            *TLSConfig      `json:"tlsConfig,omitempty"`
	Raft           Raft            `json:"raft"`
	BTT            BTT             `json:"btt"`
	Auth           AuthConfig      `json:"auth"`
	Jails          JailsConfig     `json:"jails"`
	ZFS            ZFSConfig       `json:"zfs"`
	Uploads        UploadsConfig   `json:"uploads"`
	Metrics        MetricsConfig   `json:"metrics"`
	TrustedProxies []string        `json:"trustedProxies"`
}

type APIResponse[T any] struct {
	Status  string `json:"status"`
	Message string `json:"message"`
	Data    T      `json:"data"`
	Error   string `json:"error"`
}

const MinimumVMStorageSize = 1024 * 1024 * 128

type NoteRequest struct {
	// 3 to 128 characters after surrounding whitespace is trimmed.
	Title string `json:"title" binding:"required"`
	// At least 3 characters after surrounding whitespace is trimmed.
	Content string `json:"content" binding:"required"`
}

func (r *NoteRequest) Normalize() string {
	r.Title = strings.TrimSpace(r.Title)
	if length := utf8.RuneCountInString(r.Title); length < 3 || length > 128 {
		return "invalid_note_title"
	}
	if utf8.RuneCountInString(strings.TrimSpace(r.Content)) < 3 {
		return "invalid_note_content"
	}
	return ""
}

type BulkDeleteRequest struct {
	IDs []int `json:"ids" binding:"required"`
}

type BulkUpdateRulesRequest struct {
	IDs             []int `json:"ids" binding:"required"`
	UIEnabled       *bool `json:"uiEnabled"`
	NtfyEnabled     *bool `json:"ntfyEnabled"`
	PushoverEnabled *bool `json:"pushoverEnabled"`
	EmailEnabled    *bool `json:"emailEnabled"`
	DiscordEnabled  *bool `json:"discordEnabled"`
}
