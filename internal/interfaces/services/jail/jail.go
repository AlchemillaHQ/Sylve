// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package jailServiceInterfaces

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/alchemillahq/sylve/internal/db"
	jailModels "github.com/alchemillahq/sylve/internal/db/models/jail"
	"github.com/alchemillahq/sylve/pkg/network/bridgevlan"
)

type HookPhase struct {
	Enabled bool   `json:"enabled"`
	Script  string `json:"script"`
}

type Hooks struct {
	Prestart  HookPhase `json:"prestart"`
	Start     HookPhase `json:"start"`
	Poststart HookPhase `json:"poststart"`
	Prestop   HookPhase `json:"prestop"`
	Stop      HookPhase `json:"stop"`
	Poststop  HookPhase `json:"poststop"`
}

type ZFSSource struct {
	Dataset string `json:"dataset"`
	GUID    string `json:"guid"`
	Mode    string `json:"mode,omitempty" enums:"copy,rename" default:"copy" example:"rename"`
}

func (s *ZFSSource) UnmarshalJSON(data []byte) error {
	type source ZFSSource
	var decoded source
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	*s = ZFSSource(decoded)
	return nil
}

type CreateJailRequest struct {
	Name        string `json:"name" binding:"required"`
	CTID        *uint  `json:"ctId" binding:"required"`
	Hostname    string `json:"hostname"`
	Description string `json:"description"`

	Pool          string     `json:"pool" binding:"required"`
	Base          string     `json:"base"`
	BootstrapName string     `json:"bootstrapName"`
	ZFSSource     *ZFSSource `json:"zfsSource,omitempty"`
	Fstab         string     `json:"fstab"`
	ResolvConf    string     `json:"resolvConf"`

	SwitchName string `json:"switchName"`

	InheritIPv4 *bool `json:"inheritIPv4"`
	InheritIPv6 *bool `json:"inheritIPv6"`

	DHCP          *bool `json:"dhcp"`
	SLAAC         *bool `json:"slaac"`
	IPv6LinkLocal *bool `json:"ipv6LinkLocal"`

	IPv4      *int   `json:"ipv4"`
	IPv4Gw    *int   `json:"ipv4Gw"`
	IPv4Raw   string `json:"ipv4Raw"`
	IPv4GwRaw string `json:"ipv4GwRaw"`

	IPv6      *int   `json:"ipv6"`
	IPv6Gw    *int   `json:"ipv6Gw"`
	IPv6Raw   string `json:"ipv6Raw"`
	IPv6GwRaw string `json:"ipv6GwRaw"`

	MAC    *int   `json:"mac"`
	MACRaw string `json:"macRaw"`

	VLANPolicy *bridgevlan.PortPolicy `json:"vlanPolicy"`

	ResourceLimits *bool  `json:"resourceLimits"`
	Cores          *int   `json:"cores"`
	Memory         *int   `json:"memory"`
	StartAtBoot    *bool  `json:"startAtBoot"`
	StartOrder     int    `json:"startOrder"`
	DevFSRuleset   string `json:"devfsRuleset"`

	Type              jailModels.JailType `json:"type" binding:"required"`
	AllowedOptions    []string            `json:"allowedOptions"`
	CleanEnvironment  *bool               `json:"cleanEnvironment"`
	AdditionalOptions string              `json:"additionalOptions"`
	Hooks             Hooks               `json:"hooks"`

	MetadataMeta string `json:"metadataMeta"`
	MetadataEnv  string `json:"metadataEnv"`
}

func (r CreateJailRequest) SourceCount() int {
	count := 0
	if r.Base != "" {
		count++
	}
	if r.BootstrapName != "" {
		count++
	}
	if r.ZFSSource != nil {
		count++
	}
	return count
}

type SimpleList struct {
	ID             uint                `json:"id"`
	Name           string              `json:"name"`
	CTID           uint                `json:"ctId"`
	Type           jailModels.JailType `json:"type"`
	State          string              `json:"state"`
	ResourceLimits *bool               `json:"resourceLimits"`
	Cores          int                 `json:"cores"`
	Memory         int                 `json:"memory"`
}

type SimpleTemplateList struct {
	ID             uint   `json:"id"`
	Name           string `json:"name"`
	SourceJailName string `json:"sourceJailName"`
}

type State struct {
	CTID              uint    `json:"ctId"`
	State             string  `json:"state"`
	PCPU              float64 `json:"pcpu"`
	Memory            int64   `json:"memory"`
	PendingAction     string  `json:"pendingAction,omitempty"`
	OverrideRequested bool    `json:"overrideRequested"`
}

type GuestInfo struct {
	Available   bool                    `json:"available"`
	OSInfo      *GuestOSInfo            `json:"osInfo"`
	NetworkMode string                  `json:"networkMode"`
	Interfaces  []GuestNetworkInterface `json:"interfaces"`
}

type GuestOSInfo struct {
	Name          string `json:"name"`
	Version       string `json:"version"`
	KernelRelease string `json:"kernelRelease"`
	Architecture  string `json:"architecture"`
}

type GuestNetworkInterface struct {
	Name            string                  `json:"name"`
	HardwareAddress string                  `json:"hardwareAddress"`
	IPAddresses     []GuestIPAddress        `json:"ipAddresses"`
	Statistics      *GuestNetworkStatistics `json:"statistics"`
}

type GuestIPAddress struct {
	Type    string `json:"type"`
	Address string `json:"address"`
	Prefix  int    `json:"prefix"`
}

type GuestNetworkStatistics struct {
	RXBytes uint64 `json:"rxBytes"`
	TXBytes uint64 `json:"txBytes"`
}

type AddJailNetworkRequest struct {
	Name           string                 `json:"name" binding:"required"`
	SwitchName     string                 `json:"switchName"`
	HostInterface  string                 `json:"hostInterface"`
	MacID          *uint                  `json:"macId"`
	MACRaw         string                 `json:"macRaw"`
	IP4            *uint                  `json:"ip4"`
	IP4Raw         string                 `json:"ip4Raw"`
	IP4GW          *uint                  `json:"ip4gw"`
	IP4GwRaw       string                 `json:"ip4gwRaw"`
	IP6            *uint                  `json:"ip6"`
	IP6Raw         string                 `json:"ip6Raw"`
	IP6GW          *uint                  `json:"ip6gw"`
	IP6GwRaw       string                 `json:"ip6gwRaw"`
	DHCP           *bool                  `json:"dhcp"`
	SLAAC          *bool                  `json:"slaac"`
	IPv6LinkLocal  *bool                  `json:"ipv6LinkLocal"`
	DefaultGateway *bool                  `json:"defaultGateway"`
	VLANPolicy     *bridgevlan.PortPolicy `json:"vlanPolicy"`
}

type EditJailNetworkRequest struct {
	Name           *string                `json:"name"`
	SwitchName     *string                `json:"switchName"`
	HostInterface  *string                `json:"hostInterface"`
	MacID          *uint                  `json:"macId"`
	MACRaw         *string                `json:"macRaw"`
	IP4            *uint                  `json:"ip4"`
	IP4Raw         *string                `json:"ip4Raw"`
	IP4GW          *uint                  `json:"ip4gw"`
	IP4GwRaw       *string                `json:"ip4gwRaw"`
	IP6            *uint                  `json:"ip6"`
	IP6Raw         *string                `json:"ip6Raw"`
	IP6GW          *uint                  `json:"ip6gw"`
	IP6GwRaw       *string                `json:"ip6gwRaw"`
	DHCP           *bool                  `json:"dhcp"`
	SLAAC          *bool                  `json:"slaac"`
	IPv6LinkLocal  *bool                  `json:"ipv6LinkLocal"`
	DefaultGateway *bool                  `json:"defaultGateway"`
	VLANPolicy     *bridgevlan.PortPolicy `json:"vlanPolicy"`
}

type HostInterfaceTarget struct {
	Interface string `json:"interface"`
	Eligible  bool   `json:"eligible"`
	Reason    string `json:"reason,omitempty"`
	JailCTID  uint   `json:"jailCtId,omitempty"`
	JailName  string `json:"jailName,omitempty"`
}

type JailNetworkInheritanceResult struct {
	CTID              uint   `json:"ctId"`
	InheritIPv4       bool   `json:"inheritIPv4"`
	InheritIPv6       bool   `json:"inheritIPv6"`
	RemovedNetworkIDs []uint `json:"removedNetworkIds"`
}

type JailHardwareResult struct {
	CTID           uint  `json:"ctId"`
	ResourceLimits bool  `json:"resourceLimits"`
	Memory         int64 `json:"memory"`
	Cores          int   `json:"cores"`
	CPUSet         []int `json:"cpuSet"`
}

type DeleteJailResult struct {
	Warnings         []string `json:"warnings"`
	RetainedDatasets []string `json:"retainedDatasets"`
}

type JailServiceInterface interface {
	JailAction(ctid int, action string) error
	ForceStopJail(ctID uint) error
	IsJailRunning(ctid uint) (bool, error)
	DyingJailIDs(ctid uint) ([]int, error)
	GetJailCTIDFromDataset(dataset string) (uint, error)
	DeleteJail(ctx context.Context, ctId uint, deleteMacs bool, deleteRootFS bool) error
	DeleteJailWithWarnings(ctx context.Context, ctId uint, deleteMacs bool, deleteRootFS bool) (DeleteJailResult, error)
	RetireJailLocalMetadata(ctx context.Context, ctId uint, deleteMacs bool) error
	WriteJailJSON(ctId uint) error
	StartStatsMonitoring(ctx context.Context)

	StoreJailUsage() error
	PruneOrphanedJailStats() error
	GetJailUsage(ctId uint, step db.GFSStep) ([]jailModels.JailStats, error)
	GetJailUsageBootstrap(ctId uint) (db.StatsBootstrap[jailModels.JailStats], error)

	ListBootstraps(ctx context.Context, pool string) ([]BootstrapEntry, error)
	CreateBootstrap(ctx context.Context, req BootstrapRequest) (BootstrapCreateResult, error)
	DeleteBootstrap(ctx context.Context, pool, name string) (BootstrapDeleteResult, error)
}
