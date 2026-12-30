// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package network

import (
	"context"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/wgctrl"

	networkModels "github.com/alchemillahq/sylve/internal/db/models/network"
	libvirtServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/libvirt"
	networkServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/network"
	"github.com/alchemillahq/sylve/internal/network/interfaceref"
	"github.com/alchemillahq/sylve/internal/network/reconcile"
	iface "github.com/alchemillahq/sylve/pkg/network/iface"

	"gorm.io/gorm"
)

var _ networkServiceInterfaces.NetworkServiceInterface = (*Service)(nil)
var _ networkServiceInterfaces.StartupNetworkServiceInterface = (*Service)(nil)

type StandardSwitchConfig = networkServiceInterfaces.StandardSwitchConfig
type CreateStandardSwitchRequest = networkServiceInterfaces.CreateStandardSwitchRequest
type UpdateStandardSwitchRequest = networkServiceInterfaces.UpdateStandardSwitchRequest

// wgPeerMetrics holds in-memory RX/TX state for a single WireGuard server peer.
type wgPeerMetrics struct {
	id            uint
	rx            uint64
	tx            uint64
	lastKernelRX  uint64
	lastKernelTX  uint64
	lastHandshake time.Time
	dirty         bool
}

// wgServerMetricsCache holds in-memory RX/TX state for the WireGuard server and
// all its peers. It is updated every 5 s and flushed to DB every 1 minute.
type wgServerMetricsCache struct {
	id            uint
	rx            uint64
	tx            uint64
	lastKernelRX  uint64
	lastKernelTX  uint64
	lastHandshake time.Time
	restartedAt   time.Time
	dirty         bool
	peers         map[string]*wgPeerMetrics // key: trimmed public key
}

// wgClientMetricsCache holds in-memory RX/TX state for a single outbound
// WireGuard client interface.
type wgClientMetricsCache struct {
	id                uint
	rx                uint64
	tx                uint64
	kernelLastRX      uint64
	kernelLastTX      uint64
	lastHandshake     time.Time
	restartedAt       time.Time
	runtimeState      networkModels.WireGuardClientRuntimeState
	runtimeObservedAt time.Time
	endpoint          string
	dirty             bool
}

type Service struct {
	DB                           *gorm.DB
	TelemetryDB                  *gorm.DB
	interfaceReferenceMutex      sync.RWMutex
	syncMutex                    sync.Mutex
	switchReconcileMutex         sync.Mutex
	switchStatusMutex            sync.RWMutex
	switchStatus                 reconcile.Status
	switchRetryDelays            []time.Duration
	epairMutex                   sync.Mutex
	firewallMutex                sync.Mutex
	pfLoaded                     *pfLoadedRuleset
	firewallTrafficMutationMutex sync.Mutex
	firewallNATMutationMutex     sync.Mutex
	firewallAdvancedMutex        sync.Mutex
	staticRouteMutationMutex     sync.Mutex
	dhcpRuntimeMutex             sync.Mutex
	globalConfigMutex            sync.Mutex
	wireGuardServerMutationMutex sync.Mutex
	wireGuardClientMutationMutex sync.Mutex
	firewallCounterSampleMutex   sync.Mutex
	firewallCounterStateMutex    sync.Mutex
	firewallMonOnce              sync.Once
	firewallTelOnce              sync.Once
	wgMonitorMutex               sync.Mutex
	wgMonitorCancel              context.CancelFunc
	wgMonitorDone                chan struct{}
	wgRuntimeSyncPending         bool // guarded by wireGuardServerMutationMutex
	wgClient                     *wgctrl.Client
	wgClientMutex                sync.Mutex
	wgMetricsMutex               sync.RWMutex
	wgServerCache                *wgServerMetricsCache
	wgServerRoutes               map[string]struct{}
	wgServerRoutesMutex          sync.Mutex
	wgClientRoutes               map[uint]map[string]struct{}
	wgClientRoutesMutex          sync.Mutex
	wgClientMetricsCache         map[uint]*wgClientMetricsCache
	listSnapshotMigrationOnce    sync.Once

	interfaceReferenceCoordinator *interfaceref.Coordinator
	wireGuardUDPPortInUse         func(port int) bool
	dhcpRuntime                   dhcpRuntimeOperations
	dhcpNamesChanged              chan struct{}
	globalConfigRuntime           globalConfigRuntimeOperations
	hostInterfaceL3Eligibility    func(*iface.Interface) string

	LibVirt            libvirtServiceInterfaces.LibvirtServiceInterface
	OnJailObjectUpdate func(jailIDs []uint)
	firewallTelemetry  *firewallTelemetryRuntime
	OnFirewallChanged  func()
}

func (s *Service) RegisterOnJailObjectUpdateCallback(cb func(jailIDs []uint)) {
	s.OnJailObjectUpdate = cb
}

func (s *Service) SetInterfaceReferenceCoordinator(coordinator *interfaceref.Coordinator) {
	s.interfaceReferenceCoordinator = coordinator
}

func (s *Service) lockInterfaceReferencesRead() func() {
	if s.interfaceReferenceCoordinator != nil {
		return s.interfaceReferenceCoordinator.ReadLock()
	}
	s.interfaceReferenceMutex.RLock()
	return s.interfaceReferenceMutex.RUnlock
}

func (s *Service) lockInterfaceReferencesWrite() func() {
	if s.interfaceReferenceCoordinator != nil {
		return s.interfaceReferenceCoordinator.WriteLock()
	}
	s.interfaceReferenceMutex.Lock()
	return s.interfaceReferenceMutex.Unlock
}

func NewNetworkService(db *gorm.DB, telemetryDB *gorm.DB, libvirt libvirtServiceInterfaces.LibvirtServiceInterface) networkServiceInterfaces.StartupNetworkServiceInterface {
	svc := &Service{
		DB:                   db,
		TelemetryDB:          telemetryDB,
		LibVirt:              libvirt,
		firewallTelemetry:    newFirewallTelemetryRuntime(),
		wgClientMetricsCache: make(map[uint]*wgClientMetricsCache),
		dhcpNamesChanged:     make(chan struct{}, 1),
	}

	svc.ensureListSnapshotMigration()
	return svc
}

func wireGuardNow() time.Time {
	return time.Now()
}
