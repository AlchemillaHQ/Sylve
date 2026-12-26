// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package services

import (
	"context"
	"errors"

	bootstrap "github.com/alchemillahq/sylve/internal/bootstrap"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/downloadstorage"
	serviceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services"
	clusterServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/cluster"
	diskServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/disk"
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
	"github.com/alchemillahq/sylve/internal/network/interfaceref"
	"github.com/alchemillahq/sylve/internal/services/auth"
	"github.com/alchemillahq/sylve/internal/services/certificates"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/alchemillahq/sylve/internal/services/container"
	"github.com/alchemillahq/sylve/internal/services/directoryservices"
	"github.com/alchemillahq/sylve/internal/services/disk"
	"github.com/alchemillahq/sylve/internal/services/dynamicdns"
	"github.com/alchemillahq/sylve/internal/services/guard"
	"github.com/alchemillahq/sylve/internal/services/info"
	"github.com/alchemillahq/sylve/internal/services/iscsi"
	"github.com/alchemillahq/sylve/internal/services/jail"
	"github.com/alchemillahq/sylve/internal/services/libvirt"
	"github.com/alchemillahq/sylve/internal/services/mdns"
	"github.com/alchemillahq/sylve/internal/services/migration"
	"github.com/alchemillahq/sylve/internal/services/network"
	"github.com/alchemillahq/sylve/internal/services/nfs"
	"github.com/alchemillahq/sylve/internal/services/samba"
	"github.com/alchemillahq/sylve/internal/services/startup"
	"github.com/alchemillahq/sylve/internal/services/system"
	"github.com/alchemillahq/sylve/internal/services/utilities"
	"github.com/alchemillahq/sylve/internal/services/zelta"
	"github.com/alchemillahq/sylve/internal/services/zfs"

	"github.com/alchemillahq/gzfs"
	"gorm.io/gorm"
)

type ServiceRegistry struct {
	AuthService        serviceInterfaces.AuthServiceInterface
	StartupService     serviceInterfaces.StartupServiceInterface
	InfoService        infoServiceInterfaces.InfoServiceInterface
	ZfsService         zfsServiceInterfaces.ZfsServiceInterface
	DiskService        diskServiceInterfaces.DiskServiceInterface
	NetworkService     networkServiceInterfaces.NetworkServiceInterface
	LibvirtService     libvirtServiceInterfaces.LibvirtServiceInterface
	UtilitiesService   utilitiesServiceInterfaces.UtilitiesServiceInterface
	SystemService      systemServiceInterfaces.SystemServiceInterface
	SambaService       sambaServiceInterfaces.SambaServiceInterface
	ISCSIService       iscsiServiceInterfaces.ISCSIServiceInterface
	NFSService         *nfs.Service
	JailService        jailServiceInterfaces.JailServiceInterface
	ClusterService     clusterServiceInterfaces.ClusterServiceInterface
	MdnsService        mdnsServiceInterfaces.MdnsServiceInterface
	GuardService       *guard.Service
	DynamicDNSService  *dynamicdns.Service
	DirectoryService   *directoryservices.Service
	CertificateService *certificates.Service
	ZeltaService       *zelta.Service
	MigrationService   *migration.Service
	BootstrapService   *bootstrap.Service
	ContainerService   *container.Service
	GzfsClient         *gzfs.Client
}

func NewService[T any](db *gorm.DB, dependencies ...interface{}) interface{} {
	switch any(new(T)).(type) {
	case *auth.Service:
		return auth.NewAuthService(db)
	case *system.Service:
		return system.NewSystemService(db, dependencies[0].(*gzfs.Client))
	case *info.Service:
		telemetryDB := dependencies[0].(*gorm.DB)
		return info.NewInfoService(db, telemetryDB, dependencies[1].(*gzfs.Client))
	case *libvirt.Service:
		return libvirt.NewLibvirtService(db,
			dependencies[0].(systemServiceInterfaces.SystemServiceInterface),
			dependencies[1].(*gzfs.Client),
		)
	case *zfs.Service:
		return zfs.NewZfsService(db,
			dependencies[0].(*gorm.DB),
			dependencies[1].(libvirtServiceInterfaces.LibvirtServiceInterface),
			dependencies[2].(*gzfs.Client),
		)
	case *startup.Service:
		infoService := dependencies[0].(infoServiceInterfaces.InfoServiceInterface)
		zfsService := dependencies[1].(zfsServiceInterfaces.ZfsServiceInterface)
		networkService := dependencies[2].(networkServiceInterfaces.StartupNetworkServiceInterface)
		libvirtService := dependencies[3].(libvirtServiceInterfaces.LibvirtServiceInterface)
		utilitiesService := dependencies[4].(utilitiesServiceInterfaces.UtilitiesServiceInterface)
		systemService := dependencies[5].(systemServiceInterfaces.SystemServiceInterface)
		sambaService := dependencies[6].(sambaServiceInterfaces.SambaServiceInterface)
		jailService := dependencies[7].(jailServiceInterfaces.JailServiceInterface)
		iscsiService := dependencies[8].(iscsiServiceInterfaces.ISCSIServiceInterface)
		mdnsService := dependencies[9].(mdnsServiceInterfaces.MdnsServiceInterface)

		return startup.NewStartupService(db,
			infoService,
			zfsService,
			networkService,
			libvirtService,
			utilitiesService,
			systemService,
			sambaService,
			jailService,
			iscsiService,
			mdnsService)
	case *disk.Service:
		zfsService := dependencies[0].(zfsServiceInterfaces.ZfsServiceInterface)
		gzfs := dependencies[1].(*gzfs.Client)

		return disk.NewDiskService(db, zfsService, gzfs)
	case *network.Service:
		return network.NewNetworkService(
			db,
			dependencies[0].(*gorm.DB),
			dependencies[1].(libvirtServiceInterfaces.LibvirtServiceInterface),
		)
	case *utilities.Service:
		telemetryDB := dependencies[0].(*gorm.DB)
		vmService := dependencies[1].(libvirtServiceInterfaces.LibvirtServiceInterface)
		jailService := dependencies[2].(jailServiceInterfaces.JailServiceInterface)
		return utilities.NewUtilitiesService(db, telemetryDB, vmService, jailService)
	case *samba.Service:
		telemetryDB := dependencies[0].(*gorm.DB)
		zfsService := dependencies[1].(zfsServiceInterfaces.ZfsServiceInterface)
		gzfs := dependencies[2].(*gzfs.Client)
		return samba.NewSambaService(db, telemetryDB, zfsService, gzfs)
	case *iscsi.Service:
		return iscsi.NewISCSIService(db)
	case *mdns.Service:
		return mdns.NewService(db)
	case *jail.Service:
		networkService := dependencies[0].(networkServiceInterfaces.NetworkServiceInterface)
		systemService := dependencies[1].(systemServiceInterfaces.SystemServiceInterface)
		gzfs := dependencies[2].(*gzfs.Client)
		return jail.NewJailService(db, networkService, systemService, gzfs)
	case *cluster.Service:
		authService := dependencies[0].(serviceInterfaces.AuthServiceInterface)
		jailService := dependencies[1].(jailServiceInterfaces.JailServiceInterface)
		return cluster.NewClusterService(db, authService, jailService)
	case *zelta.Service:
		telemetryDB := dependencies[0].(*gorm.DB)
		clusterService := dependencies[1].(*cluster.Service)
		jailService := dependencies[2].(jailServiceInterfaces.JailServiceInterface)
		networkService := dependencies[3].(networkServiceInterfaces.NetworkServiceInterface)
		vmService := dependencies[4].(libvirtServiceInterfaces.LibvirtServiceInterface)
		gzfs := dependencies[5].(*gzfs.Client)
		return zelta.NewService(db, telemetryDB, clusterService, jailService, networkService, vmService, gzfs)
	default:
		return nil
	}
}

func NewServiceRegistry(db *gorm.DB, telemetryDB *gorm.DB) *ServiceRegistry {
	if telemetryDB == nil {
		panic("service registry requires a non-nil telemetry database")
	}

	gzfs := gzfs.NewClient(gzfs.Options{
		Sudo:               false,
		ZDBCacheTTLSeconds: 0,
	})

	downloadStorage := downloadstorage.New(db, gzfs)
	authService := NewService[auth.Service](db)
	systemService := NewService[system.Service](db, gzfs)
	libvirtService := NewService[libvirt.Service](db, systemService, gzfs)
	networkService := NewService[network.Service](db, telemetryDB, libvirtService)
	infoService := NewService[info.Service](db, telemetryDB, gzfs)
	zfsService := NewService[zfs.Service](db, telemetryDB, libvirtService, gzfs)
	jailService := NewService[jail.Service](db, networkService, systemService, gzfs)
	utilitiesService := NewService[utilities.Service](db, telemetryDB, libvirtService, jailService)
	sambaService := NewService[samba.Service](db, telemetryDB, zfsService, gzfs)
	mdnsService := NewService[mdns.Service](db)
	dynamicDNSService := dynamicdns.NewService(db)
	directoryService := directoryservices.NewService(db)
	certificateService := certificates.NewService(db)
	iscsiService := NewService[iscsi.Service](db)
	nfsService := nfs.NewService(db)
	nfsService.KerberosState = directoryService.NFSKeytabState
	directoryService.NFSPrincipal = func(ctx context.Context) (string, error) {
		config, err := nfsService.GetConfig(ctx)
		return config.KerberosPrincipal, err
	}
	clusterService := NewService[cluster.Service](db, authService, jailService)
	libvirtService.(*libvirt.Service).SetGuestIdentityCoordinator(
		clusterService.(*cluster.Service),
	)
	jailService.(*jail.Service).SetGuestIdentityCoordinator(
		clusterService.(*cluster.Service),
	)
	diskService := NewService[disk.Service](db, zfsService, gzfs)
	iscsiService.(*iscsi.Service).SetInitiatorZPoolChecker(diskService.(*disk.Service))
	zeltaService := NewService[zelta.Service](db, telemetryDB, clusterService, jailService, networkService, libvirtService, gzfs)
	systemService.(*system.Service).DownloadStorage = downloadStorage
	libvirtService.(*libvirt.Service).DownloadStorage = downloadStorage
	jailService.(*jail.Service).DownloadStorage = downloadStorage
	zfsService.(*zfs.Service).DownloadStorage = downloadStorage
	utilitiesService.(*utilities.Service).DownloadStorage = downloadStorage
	zeltaService.(*zelta.Service).DownloadStorage = downloadStorage

	sambaSvc := sambaService.(*samba.Service)
	sambaSvc.Directory = directoryService
	directoryService.WriteSamba = sambaSvc.WriteConfig
	directoryService.ValidateSamba = sambaSvc.ValidateDirectoryConfig
	directoryService.SharePrincipalsInUse = sambaSvc.DirectoryPrincipalsInUse
	zfsSvc := zfsService.(*zfs.Service)
	zfsSvc.PoolDeviceDisks = diskService.(*disk.Service)
	jailService.(*jail.Service).LookupDatasetByGUID = zfsSvc.DatasetByGUID
	mdnsSvc := mdnsService.(*mdns.Service)
	sysSvc := systemService.(*system.Service)
	sysSvc.NFS = nfsService
	zfsSvc.StorageTopologyGuard = nfsService.GuardStorageMutation
	nfsService.DatasetCache = zfsSvc

	interfaceReferenceCoordinator := interfaceref.NewCoordinator()
	networkService.(*network.Service).SetInterfaceReferenceCoordinator(interfaceReferenceCoordinator)
	dynamicDNSService.SetInterfaceReferenceCoordinator(interfaceReferenceCoordinator)
	mdnsSvc.SetInterfaceReferenceCoordinator(interfaceReferenceCoordinator)
	sambaSvc.SetInterfaceReferenceCoordinator(interfaceReferenceCoordinator)

	zfsSvc.OnDatasetsDeleted = func(ctx context.Context, guids []string) error {
		return errors.Join(sambaSvc.DisableSharesForDatasets(ctx, guids), nfsService.DisableSharesForDatasets(ctx, guids))
	}
	sysSvc.OnUsablePoolsChanged = zfsSvc.ReconcileManagedPoolTelemetry
	sysSvc.WithUsablePoolsChange = zfsSvc.WithUsablePoolsChange
	sambaSvc.OnConfigChange = mdnsSvc.Rebuild
	sambaSvc.EnsureMdnsEnabled = sysSvc.EnsureMdnsEnabled
	sambaSvc.WithServiceSettingsLock = sysSvc.WithServiceSettingsLock
	directoryService.WithServiceSettingsLock = sysSvc.WithServiceSettingsLock
	sysSvc.MdnsRebuild = mdnsSvc.Rebuild
	sysSvc.DHCPServiceApply = networkService.(*network.Service).ApplyDHCPServiceState

	guardService := guard.NewService(db)
	authService.(*auth.Service).SetLoginFailureReporter(guardService.ReportLoginFailure)
	networkService.(*network.Service).OnFirewallChanged = guardService.FirewallChanged
	sysSvc.GuardRebuild = guardService.Rebuild

	migrationService := migration.NewService(
		db,
		telemetryDB,
		clusterService.(*cluster.Service),
		libvirtService.(*libvirt.Service),
		jailService.(*jail.Service),
		gzfs,
		zeltaService.(*zelta.Service),
	)

	bootstrapService := bootstrap.NewService(sysSvc, networkService.(*network.Service))
	startupService := NewService[startup.Service](
		db,
		infoService,
		zfsService,
		networkService,
		libvirtService,
		utilitiesService,
		systemService,
		sambaService,
		jailService,
		iscsiService,
		mdnsService,
	).(*startup.Service)
	startupService.Bootstrap = bootstrapService
	startupService.Directory = directoryService
	startupService.NFS = nfsService
	sysSvc.SambaServiceStateApply = startupService.ApplySambaServiceState
	sysSvc.SambaServiceStopCheck = sambaSvc.EnsureCanStop
	containerService, err := container.NewContainerService(db, gzfs)
	if err != nil {
		logger.L.Fatal().Err(err).Msg("failed to initialize container service")
	}
	containerService.SetGuestIdentityCoordinator(clusterService.(*cluster.Service))
	zeltaService.(*zelta.Service).Container = containerService
	zeltaService.(*zelta.Service).ContainerMigration = containerService
	migrationService.Container = containerService
	containerService.PrepareHost = startupService.PrepareContainerHost
	containerService.ApplyFirewall = networkService.(*network.Service).ApplyFirewallIfEnabled
	containerService.BackupLabelChanged = func(ocid uint, label string) error {
		return clusterService.(*cluster.Service).SyncBackupJobFriendlySourceByGuestClusterWide(cluster.BackupJobFriendlySourceUpdate{
			GuestType: clusterModels.GuestIdentityKindContainer, GuestID: ocid, FriendlySrc: label,
		})
	}
	sysSvc.Containers = containerService
	startupService.Containers = containerService
	zfsSvc.ReleasePool = containerService.ReleasePool

	return &ServiceRegistry{
		AuthService:        authService.(serviceInterfaces.AuthServiceInterface),
		StartupService:     startupService,
		InfoService:        infoService.(infoServiceInterfaces.InfoServiceInterface),
		ZfsService:         zfsService.(*zfs.Service),
		DiskService:        diskService.(*disk.Service),
		NetworkService:     networkService.(networkServiceInterfaces.NetworkServiceInterface),
		LibvirtService:     libvirtService.(libvirtServiceInterfaces.LibvirtServiceInterface),
		UtilitiesService:   utilitiesService.(utilitiesServiceInterfaces.UtilitiesServiceInterface),
		SystemService:      systemService.(systemServiceInterfaces.SystemServiceInterface),
		SambaService:       sambaService.(sambaServiceInterfaces.SambaServiceInterface),
		ISCSIService:       iscsiService.(iscsiServiceInterfaces.ISCSIServiceInterface),
		NFSService:         nfsService,
		JailService:        jailService.(jailServiceInterfaces.JailServiceInterface),
		ClusterService:     clusterService.(clusterServiceInterfaces.ClusterServiceInterface),
		MdnsService:        mdnsSvc,
		GuardService:       guardService,
		DynamicDNSService:  dynamicDNSService,
		DirectoryService:   directoryService,
		CertificateService: certificateService,
		ZeltaService:       zeltaService.(*zelta.Service),
		MigrationService:   migrationService,
		BootstrapService:   bootstrapService,
		ContainerService:   containerService,
		GzfsClient:         gzfs,
	}
}
