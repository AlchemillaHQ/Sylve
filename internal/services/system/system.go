// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package system

import (
	"context"
	"sync"
	"time"

	"github.com/alchemillahq/sylve/internal/config"
	"github.com/alchemillahq/sylve/internal/db/models"
	"github.com/alchemillahq/sylve/internal/downloadstorage"
	diskServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/disk"
	systemServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/system"
	"github.com/alchemillahq/sylve/internal/services/hostupdates"
	"github.com/alchemillahq/sylve/internal/services/nfs"
	"github.com/alchemillahq/sylve/pkg/utils"
	sysctl "github.com/alchemillahq/sylve/pkg/utils/sysctl"

	"github.com/alchemillahq/gzfs"
	"gorm.io/gorm"
)

var _ systemServiceInterfaces.SystemServiceInterface = (*Service)(nil)

type NFSRuntime interface {
	Reconcile(context.Context) error
	GetStatus(context.Context) (nfs.Status, error)
	GuardStorageMutation(context.Context, ...string) (func(), error)
}

type Service struct {
	HostUpdates             *hostupdates.Service
	DownloadStorage         *downloadstorage.Resolver
	DB                      *gorm.DB
	NFS                     NFSRuntime
	Containers              ContainerRuntime
	initMutex               sync.Mutex
	syncMutex               sync.Mutex
	achMutex                sync.Mutex
	serviceSettingsMutex    sync.Mutex
	dhcpServiceStateApply   func(bool) error
	DHCPServiceApply        func(bool) error
	SambaServiceStateApply  func(context.Context, bool) error
	SambaServiceStopCheck   func() error
	GZFS                    *gzfs.Client
	DiskService             diskServiceInterfaces.DiskServiceInterface
	diskSmartConfigMu       sync.RWMutex
	diskSmartConfigs        map[string]diskSmartConfig
	diskSmartConfigSnapshot bool

	tunMutex         sync.Mutex
	tunCache         []sysctl.Tunable
	tunCachedAt      time.Time
	tunList          func() ([]sysctl.Tunable, error)
	tunDescribe      func(string) (sysctl.Tunable, bool, error)
	tunMutationMutex sync.Mutex
	tunRead          func(string) (string, error)
	tunApply         func(string, string) error

	fileExplorerTransferOnce     sync.Once
	fileExplorerTransferSlot     chan struct{}
	fileExplorerRename           func(string, string) error
	fileExplorerProtectionLoader func() (*fileExplorerProtection, error)
	jailed                       bool
	restartRequester             func()
	runCommand                   func(string, ...string) (string, error)

	bootstrapServicePrecheckFn func(models.AvailableService) error
	ensureBootstrapPoolFn      func(context.Context, string) (bool, error)

	MdnsRebuild           func() error
	GuardRebuild          func() error
	OnUsablePoolsChanged  func(context.Context) error
	WithUsablePoolsChange func(context.Context, []string, func(*gorm.DB) error) error
}

func NewSystemService(db *gorm.DB, gzfs *gzfs.Client) systemServiceInterfaces.SystemServiceInterface {
	return &Service{
		DownloadStorage: downloadstorage.New(db, gzfs),
		DB:              db,
		GZFS:            gzfs,
		jailed:          config.IsRunningInJail(),
		runCommand:      utils.RunCommand,
	}
}

func (s *Service) SetDiskService(ds diskServiceInterfaces.DiskServiceInterface) {
	s.DiskService = ds
}
