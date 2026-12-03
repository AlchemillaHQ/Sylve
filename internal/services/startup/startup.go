// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package startup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/alchemillahq/sylve/internal/bootstrap"
	"github.com/alchemillahq/sylve/internal/db/models"
	serviceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services"
	infoServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/info"
	iscsiServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/iscsi"
	jailServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/jail"
	libvirtServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/libvirt"
	mdnsServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/mdns"
	networkServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/network"
	sambaServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/samba"
	systemServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/system"
	utilitiesServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/utilities"
	zfsServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/zfs"
	"github.com/alchemillahq/sylve/internal/logger"
	"github.com/alchemillahq/sylve/internal/services/directoryservices"
	"github.com/alchemillahq/sylve/internal/services/nfs"
	"github.com/alchemillahq/sylve/pkg/system"
	"github.com/alchemillahq/sylve/pkg/utils"

	"gorm.io/gorm"
)

var _ serviceInterfaces.StartupServiceInterface = (*Service)(nil)

const vmUsageSampleDelay = 15 * time.Second

type Service struct {
	DB         *gorm.DB
	Info       infoServiceInterfaces.InfoServiceInterface
	ZFS        zfsServiceInterfaces.ZfsServiceInterface
	Network    networkServiceInterfaces.StartupNetworkServiceInterface
	Libvirt    libvirtServiceInterfaces.LibvirtServiceInterface
	Utilities  utilitiesServiceInterfaces.UtilitiesServiceInterface
	System     systemServiceInterfaces.SystemServiceInterface
	Samba      sambaServiceInterfaces.SambaServiceInterface
	Jail       jailServiceInterfaces.JailServiceInterface
	ISCSI      iscsiServiceInterfaces.ISCSIServiceInterface
	Mdns       mdnsServiceInterfaces.MdnsServiceInterface
	Bootstrap  BootstrapStartupApplier
	Directory  *directoryservices.Service
	NFS        *nfs.Service
	Containers interface {
		Startup(context.Context) error
	}
	daemonCtx context.Context
}

type BootstrapStartupApplier interface {
	ApplyStartup(ctx context.Context) bootstrap.Report
}

var ErrBootstrapRestartRequired = errors.New("bootstrap_restart_required")

func NewStartupService(db *gorm.DB,
	info infoServiceInterfaces.InfoServiceInterface,
	zfs zfsServiceInterfaces.ZfsServiceInterface,
	network networkServiceInterfaces.StartupNetworkServiceInterface,
	libvirt libvirtServiceInterfaces.LibvirtServiceInterface,
	utiliies utilitiesServiceInterfaces.UtilitiesServiceInterface,
	system systemServiceInterfaces.SystemServiceInterface,
	samba sambaServiceInterfaces.SambaServiceInterface,
	jail jailServiceInterfaces.JailServiceInterface,
	iscsiSvc iscsiServiceInterfaces.ISCSIServiceInterface,
	mdnsSvc mdnsServiceInterfaces.MdnsServiceInterface,
) serviceInterfaces.StartupServiceInterface {
	return &Service{
		DB:        db,
		Info:      info,
		ZFS:       zfs,
		Network:   network,
		Libvirt:   libvirt,
		Utilities: utiliies,
		System:    system,
		Samba:     samba,
		Jail:      jail,
		ISCSI:     iscsiSvc,
		Mdns:      mdnsSvc,
	}
}

func (s *Service) InitKeys(authService serviceInterfaces.AuthServiceInterface) error {
	if err := authService.InitSecret("JWTSecret"); err != nil {
		return err
	}

	if err := startupMkdirAll("/etc/zfs/keys", os.ModePerm); err != nil {
		return err
	}

	return nil
}

func (s *Service) PreFlightChecklist(basicSettings models.BasicSettings) error {
	if err := s.FreeBSDCheck(); err != nil {
		return err
	}

	if err := s.CheckPackageDependencies(basicSettings); err != nil {
		return err
	}

	if err := s.CheckKernelModules(basicSettings); err != nil {
		return err
	}

	if err := s.CheckSambaSyslogConfig(basicSettings); err != nil {
		return err
	}

	if slices.Contains(basicSettings.Services, models.Jails) {
		if err := s.SyncJailLogRotation(); err != nil {
			return err
		}
	}

	if err := s.DevfsSync(); err != nil {
		return err
	}

	return nil
}

func (s *Service) startWireGuard(ctx context.Context, enabled bool) {
	if enabled {
		if err := s.Network.EnableWireGuardService(ctx); err != nil {
			logger.L.Error().Err(err).Msg("failed_to_enable_wireguard_service_on_startup")
		}
	}
	s.Network.StartWireGuardMonitor(ctx)
}

func (s *Service) startSamba(ctx, dCtx context.Context, enabled bool) {
	if !enabled || (s.Directory != nil && s.Directory.RecoveryPending()) {
		return
	}
	if err := s.bringUpSamba(ctx); err != nil {
		logger.L.Error().Err(err).Msg("failed to start Samba; continuing startup")
	}
	s.Samba.StartAuditWatcher(dCtx)
}

func (s *Service) bringUpSamba(ctx context.Context) error {
	if err := s.InitSamba(ctx); err != nil {
		return fmt.Errorf("samba_initialization_failed: %w", err)
	}
	// FreeBSD's Samba rc script applies one* actions to every member
	// daemon, including winbindd, regardless of its rc.conf enable flag.
	if err := ensureServiceStarted("samba_server"); err != nil {
		return fmt.Errorf("samba_service_start_failed: %w", err)
	}
	if output, err := utils.RunCommand("/usr/sbin/service", "samba_server", "onereload"); err != nil {
		logger.L.Warn().Err(err).Str("output", strings.TrimSpace(output)).Msg("unable to reload samba server configuration")
	}
	return nil
}

func (s *Service) ApplySambaServiceState(ctx context.Context, enabled bool) error {
	if !enabled {
		if err := s.Samba.EnsureCanStop(); err != nil {
			return err
		}
		if !system.IsServiceRunning("samba_server") {
			return nil
		}
		if output, err := utils.RunCommand("/usr/sbin/service", "samba_server", "onestop"); err != nil {
			return fmt.Errorf("samba_service_stop_failed: %w: %s", err, strings.TrimSpace(output))
		}
		return nil
	}
	if s.Directory != nil && s.Directory.RecoveryPending() {
		return fmt.Errorf("%w: roll back the interrupted directory services restore before starting Samba", directoryservices.ErrConflict)
	}
	if err := s.CheckSambaSyslogConfig(models.BasicSettings{Services: []models.AvailableService{models.SambaServer}}); err != nil {
		return fmt.Errorf("samba_syslog_setup_failed: %w", err)
	}
	if err := s.bringUpSamba(ctx); err != nil {
		return err
	}
	watcherCtx := s.daemonCtx
	if watcherCtx == nil {
		watcherCtx = context.Background()
	}
	s.Samba.StartAuditWatcher(watcherCtx)
	return nil
}

func (s *Service) Initialize(authService serviceInterfaces.AuthServiceInterface, ctx context.Context, dCtx context.Context) error {
	s.daemonCtx = dCtx
	if err := s.InitKeys(authService); err != nil {
		return err
	}

	if err := loadKernelModule("if_bridge"); err != nil {
		logger.L.Warn().Err(err).Msg("failed to load if_bridge before sysctl sync")
	}

	s.SysctlSync()

	if err := s.applyStartupBootstrap(ctx); err != nil {
		return err
	}

	var basicSettings models.BasicSettings
	result := s.DB.First(&basicSettings)
	if result.Error != nil {
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			logger.L.Info().Msg("System not initialized yet; skipping operational startup")
			return nil
		}
		return fmt.Errorf("load basic settings: %w", result.Error)
	}
	if !basicSettings.Initialized {
		logger.L.Info().Msg("System initialization is incomplete; skipping operational startup")
		return nil
	}

	if err := s.PreFlightChecklist(basicSettings); err != nil {
		return fmt.Errorf("Pre-flight check failed: %w", err)
	}

	if err := s.ZFSTune(); err != nil {
		logger.L.Error().Err(err).Msg("ZFS ARC auto-tune failed")
	}

	if err := s.System.ReapplyStoredTunables(); err != nil {
		logger.L.Error().Err(err).Msg("Re-applying stored tunables failed")
	}

	if slices.Contains(basicSettings.Services, models.Virtualization) {
		err := ensureServiceStarted("libvirtd")
		if err != nil {
			return fmt.Errorf("unable to start libvirtd")
		}

		if err := s.Libvirt.CheckVersion(); err != nil {
			return err
		}

		if err := s.Libvirt.StartTPM(); err != nil {
			return err
		}

		if err := s.Libvirt.MigrateVNCToNativeFormat(); err != nil {
			logger.L.Warn().Err(err).Msg("VNC migration had issues")
		}

		if err := s.Libvirt.MigrateCPUPinningToNativeFormat(); err != nil {
			logger.L.Warn().Err(err).Msg("CPU pinning migration had issues")
		}

		if err := s.Libvirt.MigrateIgnoreUMSRToNativeFormat(); err != nil {
			logger.L.Warn().Err(err).Msg("IgnoreUMSR migration had issues")
		}

		if err := s.Libvirt.MigrateVirtio9PToNativeFormat(); err != nil {
			logger.L.Warn().Err(err).Msg("Virtio-9P migration had issues")
		}
	}

	go s.Info.Cron(dCtx)
	go s.ZFS.Cron(dCtx)
	go s.ZFS.StartSnapshotScheduler(dCtx)

	if slices.Contains(basicSettings.Services, models.Jails) {
		s.Jail.StartStatsMonitoring(dCtx)
	}

	if err := s.Network.RecoverHostInterfaceL3(); err != nil {
		logger.L.Error().Err(err).Msg("failed_to_recover_host_interface_l3_on_startup")
	}

	s.Network.StartSwitchNetworkReconciliation(dCtx)
	go s.Network.StartHostInterfaceL3Sweeper(dCtx)

	s.Network.StartFirewallMonitor(dCtx)

	s.startWireGuard(dCtx, slices.Contains(basicSettings.Services, models.WireGuard))

	if err := s.Network.ReconcileManagedRoutes(); err != nil {
		logger.L.Error().Err(err).Msg("failed_to_reconcile_managed_routes_on_startup")
	}

	if err := s.Network.ReconcileGlobalConfig(ctx); err != nil {
		logger.L.Error().Err(err).Msg("failed_to_reconcile_network_global_config_on_startup")
	}

	// Only with VMs: a node in a jail has no loader.conf to keep.
	if slices.Contains(basicSettings.Services, models.Virtualization) {
		if err := s.System.ReconcilePreparedPPTDevices(); err != nil {
			return fmt.Errorf("failed to reconcile prepared passthrough devices: %w", err)
		}
		if err := s.System.SyncPPTDevices(); err != nil {
			return fmt.Errorf("failed to sync passthrough devices: %w", err)
		}
	}

	if s.Directory != nil {
		if err := s.Directory.Reconcile(ctx); err != nil {
			logger.L.Error().Err(err).Msg("failed_to_reconcile_directory_services")
		}
	}
	s.startSamba(ctx, dCtx, slices.Contains(basicSettings.Services, models.SambaServer))
	if s.NFS != nil {
		if err := s.NFS.Apply(ctx); err != nil {
			logger.L.Error().Err(err).Msg("nfs_startup_apply_pending")
		}
		go s.NFS.Monitor(dCtx)
	}
	if s.Directory != nil {
		go s.Directory.Monitor(dCtx)
		go s.Directory.MonitorPrincipalCache(dCtx)
	}

	if slices.Contains(basicSettings.Services, models.Mdns) {
		if err := s.Mdns.Rebuild(); err != nil {
			logger.L.Warn().Err(err).Msg("failed to rebuild mdns on startup")
		}
	}

	if slices.Contains(basicSettings.Services, models.ISCSI) {
		if err := s.InitISCSI(ctx); err != nil {
			return fmt.Errorf("failed to initialize iSCSI: %w", err)
		}

		if err := ensureISCSIInitiatorDaemon(ctx); err != nil {
			logger.L.Error().Err(err).Msg("unable to start iscsid")
		} else if err := s.ISCSI.WriteConfig(true); err != nil {
			logger.L.Error().Err(err).Msg("unable to load configured iSCSI initiator sessions")
		}

		if targetErr := s.ISCSI.StartTargets(); targetErr != nil {
			logger.L.Warn().Str("reasonCode", targetErr.Error()).Msg("iSCSI target startup pending")
		}
	} else if s.ISCSI != nil {
		if err := s.ISCSI.SetEnabled(false); err != nil {
			logger.L.Warn().Str("reasonCode", err.Error()).Msg("iSCSI target stop pending")
		}
	}

	if slices.Contains(basicSettings.Services, models.Virtualization) {
		go func() {
			timer := time.NewTimer(0)
			defer timer.Stop()

			for {
				select {
				case <-dCtx.Done():
					return
				case <-timer.C:
					if err := s.Libvirt.StoreVMUsage(); err != nil {
						logger.L.Error().Msgf("Failed to sync VM states: %v", err)
					}
					timer.Reset(vmUsageSampleDelay)
				}
			}
		}()
	}

	if slices.Contains(basicSettings.Services, models.WoLServer) {
		go s.Utilities.StartWOLServer()
	}

	if slices.Contains(basicSettings.Services, models.DHCPServer) {
		go func() {
			select {
			case <-dCtx.Done():
				return
			case <-time.After(30 * time.Second):
			}

			if err := s.Network.ApplyDHCPServiceState(true); err != nil {
				logger.L.Error().Err(err).Msg("unable to start dnsmasq")
			}
		}()
	}

	if s.Containers != nil {
		if err := s.Containers.Startup(dCtx); err != nil {
			logger.L.Error().Err(err).Msg("container_startup_failed")
		}
	}

	return nil
}
