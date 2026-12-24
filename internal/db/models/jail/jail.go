// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package jailModels

import (
	"fmt"
	"math"
	"time"

	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	networkAttachment "github.com/alchemillahq/sylve/internal/network/attachment"
	"github.com/alchemillahq/sylve/pkg/network/bridgevlan"
	"github.com/alchemillahq/sylve/pkg/utils"
	"gorm.io/gorm"
)

func (Network) TableName() string {
	return "jail_networks"
}

type Network struct {
	ID     uint `gorm:"primaryKey" json:"id"`
	JailID uint `json:"jid" gorm:"column:jid;index;uniqueIndex:idx_jail_network_name_per_jail,priority:1"`

	Name string `json:"name" gorm:"not null;uniqueIndex:idx_jail_network_name_per_jail,priority:2"`

	SwitchID   uint   `json:"switchId" gorm:"not null;index"`
	SwitchType string `json:"switchType" gorm:"index;not null;default:standard"`

	StandardSwitch *networkModels.StandardSwitch `gorm:"-" json:"standardSwitch,omitempty"`
	ManualSwitch   *networkModels.ManualSwitch   `gorm:"-" json:"manualSwitch,omitempty"`
	Attachment     *networkAttachment.Contract   `gorm:"-" json:"attachment,omitempty"`

	MacID         *uint                 `json:"macId" gorm:"column:mac_id"`
	MacAddressObj *networkModels.Object `json:"macObj" gorm:"foreignKey:MacID"`

	IPv4ID    *uint                 `json:"ipv4Id" gorm:"column:ipv4_id"`
	IPv4Obj   *networkModels.Object `json:"ipv4Obj" gorm:"foreignKey:IPv4ID"`
	IPv4GwID  *uint                 `json:"ipv4GwId" gorm:"column:ipv4_gw_id"`
	IPv4GwObj *networkModels.Object `json:"ipv4GwObj" gorm:"foreignKey:IPv4GwID"`

	IPv6ID    *uint                 `json:"ipv6Id" gorm:"column:ipv6_id"`
	IPv6Obj   *networkModels.Object `json:"ipv6Obj" gorm:"foreignKey:IPv6ID"`
	IPv6GwID  *uint                 `json:"ipv6GwId" gorm:"column:ipv6_gw_id"`
	IPv6GwObj *networkModels.Object `json:"ipv6GwObj" gorm:"foreignKey:IPv6GwID"`

	DefaultGateway bool `json:"defaultGateway" gorm:"default:false"`

	DHCP  bool `json:"dhcp" gorm:"default:false"`
	SLAAC bool `json:"slaac" gorm:"default:false"`

	VLANPolicy bridgevlan.PortPolicy `json:"vlanPolicy" gorm:"embedded;embeddedPrefix:vlan_"`

	// Declared last: GORM's SQLite migrator rebuilds the table from its old
	// schema when it alters an earlier column, dropping columns added before.
	HostInterface string `json:"hostInterface,omitempty" gorm:"column:host_interface"`
	IPv6LinkLocal bool   `json:"ipv6LinkLocal" gorm:"column:ipv6_link_local;default:false"`
}

func (n *Network) AfterFind(tx *gorm.DB) error {
	switch n.SwitchType {
	case "standard":
		var s networkModels.StandardSwitch
		if err := tx.
			Preload("Ports").
			Preload("AddressObj").
			Preload("AddressObj.Entries").
			Preload("AddressObj.Resolutions").
			Preload("Address6Obj").
			Preload("Address6Obj.Entries").
			Preload("Address6Obj.Resolutions").
			Preload("NetworkObj").
			Preload("NetworkObj.Entries").
			Preload("NetworkObj.Resolutions").
			Preload("Network6Obj").
			Preload("Network6Obj.Entries").
			Preload("Network6Obj.Resolutions").
			Preload("GatewayAddressObj").
			Preload("GatewayAddressObj.Entries").
			Preload("GatewayAddressObj.Resolutions").
			Preload("Gateway6AddressObj").
			Preload("Gateway6AddressObj.Entries").
			Preload("Gateway6AddressObj.Resolutions").
			First(&s, n.SwitchID).Error; err != nil {
			return fmt.Errorf("load standard switch %d: %w", n.SwitchID, err)
		}
		n.StandardSwitch = &s

	case "manual":
		var m networkModels.ManualSwitch
		if err := tx.First(&m, n.SwitchID).Error; err != nil {
			return fmt.Errorf("load manual switch %d: %w", n.SwitchID, err)
		}
		n.ManualSwitch = &m

	case networkAttachment.SwitchTypeHostInterface:

	default:
		return fmt.Errorf("unknown switch type: %s", n.SwitchType)
	}

	return tx.Preload("Entries").
		Where("id IN ?", []uint{
			utils.GetVal(n.MacID),
			utils.GetVal(n.IPv4ID),
			utils.GetVal(n.IPv4GwID),
			utils.GetVal(n.IPv6ID),
			utils.GetVal(n.IPv6GwID),
		}).
		Find(&[]networkModels.Object{}).
		Error
}

type JailStats struct {
	ID          uint    `json:"id" gorm:"primaryKey"`
	JailID      uint    `json:"jid" gorm:"column:jid;index"`
	CPUUsage    float64 `json:"cpuUsage"`
	MemoryUsage float64 `json:"memoryUsage"`

	CreatedAt time.Time `json:"createdAt" gorm:"autoCreateTime"`
}

func (j JailStats) GetID() uint {
	return j.ID
}

func (j JailStats) GetCreatedAt() time.Time {
	return j.CreatedAt
}

type Storage struct {
	ID     uint   `gorm:"primaryKey" json:"id"`
	JailID uint   `json:"jid" gorm:"column:jid;index"`
	Pool   string `json:"pool" gorm:"not null"`
	GUID   string `json:"guid" gorm:"uniqueIndex;not null"`
	Name   string `json:"name"`
	IsBase bool   `json:"isBase" gorm:"default:false"`
}

func (Storage) TableName() string {
	return "jail_storages"
}

type JailHookPhase string

const (
	JailHookPhasePreStart  JailHookPhase = "prestart"
	JailHookPhaseStart     JailHookPhase = "start"
	JailHookPhasePostStart JailHookPhase = "poststart"
	JailHookPhasePreStop   JailHookPhase = "prestop"
	JailHookPhaseStop      JailHookPhase = "stop"
	JailHookPhasePostStop  JailHookPhase = "poststop"
)

type JailHooks struct {
	ID      uint          `json:"id" gorm:"primaryKey"`
	JailID  uint          `json:"jid" gorm:"column:jid;index"`
	Phase   JailHookPhase `json:"phase" gorm:"column:phase;index"`
	Enabled bool          `json:"enabled"`
	Script  string        `json:"script"`
}

type JailTemplateNetwork struct {
	Name           string                `json:"name"`
	SwitchID       uint                  `json:"switchId"`
	SwitchType     string                `json:"switchType"`
	DHCP           bool                  `json:"dhcp"`
	SLAAC          bool                  `json:"slaac"`
	IPv6LinkLocal  bool                  `json:"ipv6LinkLocal"`
	DefaultGateway bool                  `json:"defaultGateway"`
	VLANPolicy     bridgevlan.PortPolicy `json:"vlanPolicy"`
}

type JailTemplateHook struct {
	Phase   JailHookPhase `json:"phase"`
	Enabled bool          `json:"enabled"`
	Script  string        `json:"script"`
}

type JailTemplate struct {
	ID uint `json:"id" gorm:"primaryKey"`

	Name           string `json:"name" gorm:"not null;uniqueIndex"`
	SourceJailName string `json:"sourceJailName" gorm:"column:source_jail_name"`
	SourceJailCTID uint   `json:"sourceJailCtid" gorm:"column:source_jail_ctid;index"`

	Pool        string `json:"pool" gorm:"not null"`
	RootDataset string `json:"rootDataset" gorm:"column:root_dataset;not null;uniqueIndex"`

	Type JailType `json:"type"`
	WoL  bool     `json:"wol" gorm:"default:false"`

	ResourceLimits *bool `json:"resourceLimits" gorm:"default:true"`
	Cores          int   `json:"cores"`
	Memory         int   `json:"memory"`

	InheritIPv4 bool `json:"inheritIPv4"`
	InheritIPv6 bool `json:"inheritIPv6"`

	Fstab             string                `json:"fstab"`
	FstabSourceRoot   string                `json:"-" gorm:"column:fstab_source_root"`
	ResolvConf        string                `json:"resolvConf"`
	DevFSRuleset      string                `json:"devfsRuleset"`
	CleanEnvironment  bool                  `json:"cleanEnvironment"`
	ExecTimeout       int                   `json:"execTimeout" gorm:"not null;default:120"`
	AdditionalOptions string                `json:"additionalOptions"`
	AllowedOptions    []string              `json:"allowedOptions" gorm:"serializer:json;type:json"`
	MetadataMeta      string                `json:"metadataMeta"`
	MetadataEnv       string                `json:"metadataEnv"`
	Networks          []JailTemplateNetwork `json:"networks" gorm:"serializer:json;type:json"`
	Hooks             []JailTemplateHook    `json:"hooks" gorm:"serializer:json;type:json"`

	CreatedAt time.Time `json:"createdAt" gorm:"autoCreateTime"`
	UpdatedAt time.Time `json:"updatedAt" gorm:"autoUpdateTime"`
}

type JailSnapshot struct {
	ID uint `json:"id" gorm:"primaryKey"`

	JailID uint `json:"jid" gorm:"column:jid;index;uniqueIndex:idx_jail_snapshot_unique,priority:1"`
	CTID   uint `json:"ctId" gorm:"column:ct_id;index"`

	ParentSnapshotID *uint `json:"parentSnapshotId" gorm:"column:parent_snapshot_id;index"`

	Name        string `json:"name" gorm:"not null"`
	Description string `json:"description" gorm:"default:''"`

	SnapshotName string `json:"snapshotName" gorm:"column:snapshot_name;not null;uniqueIndex:idx_jail_snapshot_unique,priority:2"`
	RootDataset  string `json:"rootDataset" gorm:"column:root_dataset;not null"`

	CreatedAt time.Time `json:"createdAt" gorm:"autoCreateTime"`
	UpdatedAt time.Time `json:"updatedAt" gorm:"autoUpdateTime"`
}

func (JailSnapshot) TableName() string {
	return "jail_snapshots"
}

type JailType string

const (
	JailTypeFreeBSD JailType = "freebsd"
	JailTypeLinux   JailType = "linux"

	DefaultExecTimeoutSeconds = 120
	MinimumExecTimeoutSeconds = 1
	MaximumExecTimeoutSeconds = math.MaxInt32
)

type Jail struct {
	ID              uint     `json:"id" gorm:"primaryKey"`
	CTID            uint     `json:"ctId" gorm:"unique;not null;uniqueIndex"`
	Name            string   `json:"name" gorm:"not null;unique"`
	Hostname        string   `json:"hostname"`
	Description     string   `json:"description"`
	Type            JailType `json:"type"`
	CreationPending bool     `json:"-" gorm:"not null;default:false"`

	StartAtBoot *bool `json:"startAtBoot" gorm:"default:false"`
	StartOrder  int   `json:"startOrder"`
	WoL         bool  `json:"wol" gorm:"default:false"`

	InheritIPv4 bool `json:"inheritIPv4"`
	InheritIPv6 bool `json:"inheritIPv6"`

	ResourceLimits *bool  `json:"resourceLimits" gorm:"default:true"`
	Cores          int    `json:"cores"`
	CPUSet         []int  `json:"cpuSet" gorm:"serializer:json;type:json"`
	Memory         int    `json:"memory"`
	DevFSRuleset   string `json:"devfsRuleset"`

	Fstab             string      `json:"fstab"`
	ResolvConf        string      `json:"resolvConf"`
	CleanEnvironment  bool        `json:"cleanEnvironment"`
	ExecTimeout       int         `json:"execTimeout" gorm:"not null;default:120"`
	AdditionalOptions string      `json:"additionalOptions"`
	AllowedOptions    []string    `json:"allowedOptions" gorm:"serializer:json;type:json"`
	JailHooks         []JailHooks `json:"jailHooks" gorm:"foreignKey:JailID;references:ID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE"`

	Storages  []Storage      `json:"storages" gorm:"foreignKey:JailID;references:ID;constraint:OnUpdate:CASCADE,OnDelete:RESTRICT"`
	Networks  []Network      `json:"networks" gorm:"foreignKey:JailID;references:ID;constraint:OnUpdate:CASCADE,OnDelete:RESTRICT"`
	Snapshots []JailSnapshot `json:"snapshots,omitempty" gorm:"foreignKey:JailID;references:ID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE"`
	Stats     []JailStats    `json:"-" gorm:"foreignKey:JailID;references:ID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE"`

	MetadataMeta string `json:"metadataMeta"`
	MetadataEnv  string `json:"metadataEnv"`

	PackageMonitoringEnabled  bool   `json:"packageMonitoringEnabled"`
	PackageAuditIntervalHours int    `json:"packageAuditIntervalHours"`
	PackageAuditCronExpr      string `json:"packageAuditCronExpr"`

	CreatedAt time.Time `json:"createdAt" gorm:"autoCreateTime"`
	UpdatedAt time.Time `json:"updatedAt" gorm:"autoUpdateTime"`

	StartLogs            string     `json:"startLogs" gorm:"default:''"`
	StopLogs             string     `json:"stopLogs" gorm:"default:''"`
	StartedAt            *time.Time `json:"startedAt" gorm:"default:null"`
	StoppedAt            *time.Time `json:"stoppedAt" gorm:"default:null"`
	IntentionallyStopped bool       `json:"intentionallyStopped" gorm:"default:false"`
}

// JailCreation tracks each attempt's CTID reservation and created resources
// for cleanup and restart recovery, separately from API-visible task state.
// ActiveCTID remains set when cleanup is blocked, even if the task has failed.
type JailCreation struct {
	ID         string `gorm:"primaryKey"`
	TaskID     *uint  `gorm:"uniqueIndex"`
	CTID       uint
	ActiveCTID *uint  `gorm:"uniqueIndex"`
	Request    string `gorm:"type:text;not null"`
	State      string `gorm:"type:text;not null"`
	Phase      string
	Error      string `gorm:"type:text"`
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type JailBootstrap struct {
	ID   uint   `gorm:"primaryKey" json:"id"`
	Pool string `json:"pool" gorm:"not null;uniqueIndex:idx_jail_bootstrap_unique,priority:1"`

	Dataset    string `json:"dataset" gorm:"not null"`
	MountPoint string `json:"mountPoint" gorm:"not null"`
	Name       string `json:"name" gorm:"not null;uniqueIndex:idx_jail_bootstrap_unique,priority:2"`

	Major         int    `json:"major" gorm:"not null;uniqueIndex:idx_jail_bootstrap_unique,priority:3"`
	Minor         int    `json:"minor" gorm:"not null;uniqueIndex:idx_jail_bootstrap_unique,priority:4"`
	BootstrapType string `json:"bootstrapType" gorm:"not null;uniqueIndex:idx_jail_bootstrap_unique,priority:5"`

	Phase  string `json:"phase" gorm:"default:''"`
	Status string `json:"status" gorm:"not null;default:'pending'"`
	Error  string `json:"error" gorm:"default:''"`

	CreatedAt time.Time `json:"createdAt" gorm:"autoCreateTime"`
	UpdatedAt time.Time `json:"updatedAt" gorm:"autoUpdateTime"`
}

func (JailBootstrap) TableName() string {
	return "jail_bootstraps"
}
