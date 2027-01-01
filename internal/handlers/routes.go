// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package handlers

import (
	"log"
	"net/http"
	"strings"

	static "github.com/gin-contrib/static"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/assets"
	"github.com/alchemillahq/sylve/internal/bootstrap"
	"github.com/alchemillahq/sylve/internal/config"
	authHandlers "github.com/alchemillahq/sylve/internal/handlers/auth"
	basicHandlers "github.com/alchemillahq/sylve/internal/handlers/basic"
	certificateHandlers "github.com/alchemillahq/sylve/internal/handlers/certificates"
	clusterHandlers "github.com/alchemillahq/sylve/internal/handlers/cluster"
	containerHandlers "github.com/alchemillahq/sylve/internal/handlers/container"
	directoryHandlers "github.com/alchemillahq/sylve/internal/handlers/directoryservices"
	diskHandlers "github.com/alchemillahq/sylve/internal/handlers/disk"
	dynamicDNSHandlers "github.com/alchemillahq/sylve/internal/handlers/dynamicdns"
	eventsHandlers "github.com/alchemillahq/sylve/internal/handlers/events"
	guardHandlers "github.com/alchemillahq/sylve/internal/handlers/guard"
	infoHandlers "github.com/alchemillahq/sylve/internal/handlers/info"
	iscsiHandlers "github.com/alchemillahq/sylve/internal/handlers/iscsi"
	jailHandlers "github.com/alchemillahq/sylve/internal/handlers/jail"
	mdnsHandlers "github.com/alchemillahq/sylve/internal/handlers/mdns"
	"github.com/alchemillahq/sylve/internal/handlers/middleware"
	migrationHandlers "github.com/alchemillahq/sylve/internal/handlers/migration"
	networkHandlers "github.com/alchemillahq/sylve/internal/handlers/network"
	nfsHandlers "github.com/alchemillahq/sylve/internal/handlers/nfs"
	notificationsHandlers "github.com/alchemillahq/sylve/internal/handlers/notifications"
	sambaHandlers "github.com/alchemillahq/sylve/internal/handlers/samba"
	systemHandlers "github.com/alchemillahq/sylve/internal/handlers/system"
	taskHandlers "github.com/alchemillahq/sylve/internal/handlers/task"
	utilitiesHandlers "github.com/alchemillahq/sylve/internal/handlers/utilities"
	vmHandlers "github.com/alchemillahq/sylve/internal/handlers/vm"
	vncHandler "github.com/alchemillahq/sylve/internal/handlers/vnc"
	zfsHandlers "github.com/alchemillahq/sylve/internal/handlers/zfs"
	"github.com/alchemillahq/sylve/internal/metrics"
	authServicePkg "github.com/alchemillahq/sylve/internal/services/auth"
	"github.com/alchemillahq/sylve/internal/services/certificates"
	"github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/alchemillahq/sylve/internal/services/directoryservices"
	diskServicePkg "github.com/alchemillahq/sylve/internal/services/disk"
	"github.com/alchemillahq/sylve/internal/services/dynamicdns"
	"github.com/alchemillahq/sylve/internal/services/guard"
	infoService "github.com/alchemillahq/sylve/internal/services/info"
	"github.com/alchemillahq/sylve/internal/services/iscsi"
	jailServicePkg "github.com/alchemillahq/sylve/internal/services/jail"
	"github.com/alchemillahq/sylve/internal/services/libvirt"
	"github.com/alchemillahq/sylve/internal/services/lifecycle"
	"github.com/alchemillahq/sylve/internal/services/mdns"
	"github.com/alchemillahq/sylve/internal/services/migration"
	networkServicePkg "github.com/alchemillahq/sylve/internal/services/network"
	"github.com/alchemillahq/sylve/internal/services/nfs"
	notificationsService "github.com/alchemillahq/sylve/internal/services/notifications"
	"github.com/alchemillahq/sylve/internal/services/power"
	sambaServicePkg "github.com/alchemillahq/sylve/internal/services/samba"
	systemServicePkg "github.com/alchemillahq/sylve/internal/services/system"
	utilitiesServicePkg "github.com/alchemillahq/sylve/internal/services/utilities"
	"github.com/alchemillahq/sylve/internal/services/zelta"
	zfsService "github.com/alchemillahq/sylve/internal/services/zfs"

	"golang.org/x/sync/semaphore"
)

// @title           Sylve API
// @version         0.3.1
// @description     Sylve is a lightweight GUI for managing Bhyve, Jails, ZFS, networking, and more on FreeBSD.
// @termsOfService  https://github.com/AlchemillaHQ/Sylve/blob/master/LICENSE

// @contact.name   Alchemilla Ventures Pvt. Ltd.
// @contact.url    https://alchemilla.io
// @contact.email  hello@alchemilla.io

// @license.name  BSD-2-Clause
// @license.url   https://github.com/AlchemillaHQ/Sylve/blob/master/LICENSE

// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Type "Bearer" followed by a space and JWT token.

// @securityDefinitions.apikey ClusterKeyAuth
// @in header
// @name X-Cluster-Key
// @description Exact enabled cluster join key.

// @host      sylve.lan:8181
// @BasePath  /api
func registerSignedDownloadRoutes(api *gin.RouterGroup, memberAPIHost func(string) (string, error), utilitiesService *utilitiesServicePkg.Service) {
	methods := []string{http.MethodGet, http.MethodHead}
	api.Match(methods, "/utilities/downloads/:uuid", EnsurePublicDownloadHost(memberAPIHost), utilitiesHandlers.DownloadFileFromSignedURL(utilitiesService))
	api.Match(methods, "/utilities/downloads/:uuid/:filename", EnsurePublicDownloadHost(memberAPIHost), utilitiesHandlers.DownloadFileFromSignedURL(utilitiesService))
}

func RegisterRoutes(r *gin.Engine,
	environment internal.Environment,
	proxyToVite bool,
	authService *authServicePkg.Service,
	infoService *infoService.Service,
	zfsService *zfsService.Service,
	diskService *diskServicePkg.Service,
	networkService *networkServicePkg.Service,
	bootstrapService *bootstrap.Service,
	notificationService *notificationsService.Service,
	utilitiesService *utilitiesServicePkg.Service,
	systemService *systemServicePkg.Service,
	libvirtService *libvirt.Service,
	sambaService *sambaServicePkg.Service,
	mdnsService *mdns.Service,
	guardService *guard.Service,
	dynamicDNSService *dynamicdns.Service,
	certificateService *certificates.Service,
	iscsiService *iscsi.Service,
	nfsService *nfs.Service,
	jailService *jailServicePkg.Service,
	lifecycleService *lifecycle.Service,
	clusterService *cluster.Service,
	zeltaService *zelta.Service,
	migrationService *migration.Service,
	powerService *power.Service,
	telemetryDB *gorm.DB,
) {
	sources := metrics.Sources{Jails: jailService.MetricsSnapshot, VMs: libvirtService.MetricsSnapshot, ZFS: zfsService.MetricsSnapshot}
	if lifecycleService.Container != nil {
		sources.Containers = lifecycleService.Container.MetricsSnapshot
	}
	// Reserve the path even when disabled so the UI fallback cannot return HTML.
	r.Any("/metrics", gin.WrapH(metrics.NewHandler(config.GetMetricsConfig(), sources)))

	api := r.Group("/api")
	api.Use(middleware.ClusterMutationAdmission(clusterService))
	api.Use(clusterHandlers.StampAppliedIndex(clusterService))
	registerNodeRoute(api, clusterService, clusterService.MemberAPIHost, middleware.EnsureAuthenticated(authService))
	uploadAdmission := semaphore.NewWeighted(config.GetUploadsConfig().MaxConcurrentTransfers)
	api.GET("/auth/login/config", authHandlers.LoginConfigHandler(authService))
	publicAuth := api.Group("/auth")
	publicAuth.Use(middleware.LimitRequestBody(authServicePkg.MaxRequestBodyBytes))
	publicAuth.Use(guardHandlers.RejectBanned(guardService))
	publicAuth.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		publicAuth.POST("/login", authHandlers.LoginHandler(authService))
		publicAuth.POST("/login/2fa", authHandlers.SecondFactorLoginHandler(authService))
		publicAuth.POST("/passkeys/login/begin", authHandlers.BeginPasskeyLoginHandler(authService))
		publicAuth.POST("/passkeys/login/finish", authHandlers.FinishPasskeyLoginHandler(authService))
		publicAuth.POST("/oidc/:realm/start", authHandlers.StartOIDCLoginHandler(authService))
		publicAuth.POST("/oidc/callback", authHandlers.OIDCCallbackHandler(authService))
	}

	health := api.Group("/health")
	{
		health.GET("/basic", middleware.AuthenticateBasicHealth(authService), BasicHealthCheckHandler(systemService))
		health.GET("/http", middleware.EnsureAuthenticated(authService), HTTPHealthCheckHandler)
	}

	basic := api.Group("/basic")
	basic.Use(middleware.EnsureAuthenticated(authService))
	{
		basic.GET("/settings", basicHandlers.GetBasicSettings(systemService))
		basic.POST("/initialize", basicHandlers.Initialize(systemService))
		basic.GET("/initialize/host-state", basicHandlers.GetInitializeHostState(systemService, networkService))
		basic.POST("/system/reboot", middleware.RequestLoggerMiddleware(telemetryDB, authService), basicHandlers.RebootSystem(systemService, powerService))
	}

	info := api.Group("/info")
	info.Use(middleware.EnsureAuthenticated(authService))
	info.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		info.GET("/basic", infoHandlers.BasicInfo(infoService))

		info.GET("/cpu", infoHandlers.RealTimeCPUInfoHandler(infoService))
		info.GET("/cpu/historical", infoHandlers.HistoricalCPUInfoHandler(infoService))

		info.GET("/ram", infoHandlers.RAMInfo(infoService))
		info.GET("/ram/historical", infoHandlers.HistoricalRAMInfoHandler(infoService))

		info.GET("/swap", infoHandlers.SwapInfo(infoService))
		info.GET("/swap/historical", infoHandlers.HistoricalSwapInfoHandler(infoService))

		info.GET("/network-interfaces/historical", infoHandlers.HistoricalNetworkInterfacesInfoHandler(infoService))
		info.GET("/summary/history", infoHandlers.SummaryHistoryHandler(infoService))
		info.GET("/summary/history/delta", infoHandlers.SummaryHistoryDeltaHandler(infoService))

		notes := info.Group("/notes")
		{
			notes.GET("", infoHandlers.NotesHandler(infoService))
			notes.POST("", infoHandlers.NotesHandler(infoService))
			notes.DELETE("", infoHandlers.NotesHandler(infoService))
			notes.DELETE("/:id", infoHandlers.NotesHandler(infoService))
			notes.PUT("/:id", infoHandlers.NotesHandler(infoService))
		}

		info.GET("/audit-records", infoHandlers.AuditRecords(infoService, authService))
		info.GET("/node", infoHandlers.NodeInfo(infoService))
	}
	hostTerminal := api.Group("/info")
	hostTerminal.Use(middleware.EnsureAuthenticated(authService))
	hostTerminal.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	hostTerminal.GET("/terminal", infoHandlers.HandleHostTerminal)

	if containerService := lifecycleService.Container; containerService != nil {
		containers := api.Group("/container")
		containers.Use(middleware.EnsureAuthenticated(authService))
		containers.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
		{
			containers.GET("", containerHandlers.ListContainers(containerService, authService))
			containers.GET("/simple", containerHandlers.ListContainersSimple(containerService, authService))
			containers.POST("", containerHandlers.CreateContainer(lifecycleService, containerService, authService))
			containers.POST("/stack", containerHandlers.CreateStack(lifecycleService, authService))
			containers.PATCH("/stack/:stack", containerHandlers.RenameContainerStack(containerService, authService))
			containers.POST("/updates/check", containerHandlers.CheckContainerUpdates(containerService))
			containers.GET("/ports", containerHandlers.ListUsedPorts(containerService))
			containers.GET("/networks", containerHandlers.ListNetworks(containerService))
			containers.POST("/networks", containerHandlers.CreateNetwork(containerService))
			containers.DELETE("/networks/:id", containerHandlers.DeleteNetwork(containerService))
			containers.GET("/images/:pool", containerHandlers.ListImages(containerService))
			containers.POST("/images/:pool/pull", containerHandlers.PullImage(containerService))
			containers.GET("/images/:pool/pulls", containerHandlers.ListImagePulls(containerService))
			containers.DELETE("/images/:pool/pulls/:id", containerHandlers.DismissImagePull(containerService))
			containers.POST("/images/:pool/prune", containerHandlers.PruneImages(containerService))
			containers.DELETE("/images/:pool/:id", containerHandlers.RemoveImage(containerService))
			containers.GET("/catalog", containerHandlers.ListCatalog(containerService))
			containers.GET("/catalog/:source/icon", containerHandlers.GetCatalogIcon(containerService))
			containers.GET("/catalog/:source/:id", containerHandlers.GetCatalogApp(containerService))
			containers.GET("/catalog/:source/:id/icon", containerHandlers.GetCatalogIcon(containerService))
			containers.POST("/catalog/:source/:id/render", containerHandlers.RenderCatalogApp(containerService))
			containers.GET("/registry-credentials", containerHandlers.ListRegistryCredentials(containerService))
			containers.PUT("/registry-credentials", containerHandlers.SaveRegistryCredential(containerService))
			containers.DELETE("/registry-credentials/:id", containerHandlers.DeleteRegistryCredential(containerService))
			containers.GET("/:ocid", containerHandlers.GetContainer(containerService))
			containers.PUT("/:ocid", containerHandlers.UpdateContainer(lifecycleService, containerService, authService))
			containers.DELETE("/:ocid", containerHandlers.DeleteContainer(lifecycleService))
			containers.PATCH("/:ocid/options", containerHandlers.UpdateContainerOptions(containerService, authService))
			containers.POST("/:ocid/actions/:action", containerHandlers.ContainerAction(lifecycleService))
			containers.GET("/:ocid/snapshots", containerHandlers.ListContainerSnapshots(containerService))
			containers.GET("/:ocid/backup-sources", containerHandlers.ContainerBackupSources(containerService))
			containers.POST("/:ocid/snapshots", containerHandlers.CreateContainerSnapshot(lifecycleService))
			containers.POST("/:ocid/snapshots/:snapshotId/rollback", containerHandlers.RollbackContainerSnapshot(lifecycleService))
			containers.DELETE("/:ocid/snapshots/:snapshotId", containerHandlers.DeleteContainerSnapshot(lifecycleService))
			containers.GET("/:ocid/logs", containerHandlers.GetContainerLogs(containerService))
			containers.GET("/:ocid/image", containerHandlers.GetContainerImage(containerService))
			containers.GET("/:ocid/stats", containerHandlers.GetContainerStatsBootstrap(containerService))
			containers.GET("/:ocid/stats/:step", containerHandlers.GetContainerStats(containerService))
			containers.GET("/:ocid/console", containerHandlers.HandleContainerConsole(containerService))
			containers.POST("/:ocid/migrations", migrationHandlers.MigrateContainer(migrationService, lifecycleService))
		}
	}

	zfs := api.Group("/zfs")
	zfs.Use(middleware.EnsureAuthenticated(authService))
	zfs.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		zfs.GET("/dashboard/snapshot", zfsHandlers.DashboardSnapshot(zfsService))
		zfs.GET("/dashboard/history", zfsHandlers.DashboardHistory(zfsService))
		zfs.GET("/dashboard/history/delta", zfsHandlers.DashboardHistoryDelta(zfsService))
		pools := zfs.Group("/pools")
		{
			pools.GET("", zfsHandlers.GetPools(zfsService, systemService, authService))
			pools.GET("/disks-usage", zfsHandlers.GetDisksUsage(zfsService))
			pools.POST("", zfsHandlers.CreatePool(infoService, zfsService))
			pools.PATCH("/:guid", zfsHandlers.EditPool(infoService, zfsService))
			pools.GET("/:guid/status", zfsHandlers.RequirePoolAudit(zfsService, authService), zfsHandlers.GetPoolStatus(zfsService))
			pools.POST("/:guid/scrub", zfsHandlers.ScrubPool(infoService, zfsService))
			pools.GET("/:guid/scrub/runs", zfsHandlers.RequirePoolAudit(zfsService, authService), zfsHandlers.ListPoolScrubRuns(zfsService))
			scrubSchedules := pools.Group("/scrub/schedules")
			scrubSchedules.GET("", zfsHandlers.ListPoolScrubSchedules(zfsService))
			scrubSchedules.POST("", zfsHandlers.CreatePoolScrubSchedule(zfsService))
			scrubSchedules.PUT("/:id", zfsHandlers.UpdatePoolScrubSchedule(zfsService))
			scrubSchedules.DELETE("/:id", zfsHandlers.DeletePoolScrubSchedule(zfsService))
			pools.DELETE("/:guid",
				zfsHandlers.ReplicationDatasetMutationGuard(zfsService, zfsHandlers.ReplicationGuardPoolGUID),
				zfsHandlers.DeletePool(infoService, zfsService),
			)
			pools.POST("/:guid/replace-device", zfsHandlers.ReplaceDevice(infoService, zfsService))
			pools.POST("/:guid/attach", zfsHandlers.AttachDevice(zfsService))
			pools.POST("/:guid/detach", zfsHandlers.DetachDevice(infoService, zfsService))
		}

		zfs.GET("/snapshots", zfsHandlers.GetSnapshots(zfsService, authService))

		datasets := zfs.Group("/datasets")
		{
			datasets.GET("", zfsHandlers.GetDatasets(zfsService, authService))
			datasets.GET("/paginated", zfsHandlers.GetPaginatedDatasets(zfsService, authService))

			datasets.POST("/snapshot", zfsHandlers.CreateSnapshot(zfsService))
			datasets.POST("/snapshot/:guid/rollback",
				zfsHandlers.RollbackSnapshot(zfsService),
			)
			datasets.DELETE("/snapshot/:guid",
				zfsHandlers.DeleteSnapshot(zfsService),
			)

			datasets.GET("/snapshot/periodic", zfsHandlers.GetPeriodicSnapshots(zfsService))
			datasets.POST("/snapshot/periodic", zfsHandlers.CreatePeriodicSnapshot(zfsService))
			datasets.DELETE("/snapshot/periodic", zfsHandlers.BulkDeletePeriodicSnapshots(zfsService))
			datasets.PATCH("/snapshot/periodic/:id", zfsHandlers.ModifyPeriodicSnapshotRetention(zfsService))
			datasets.DELETE("/snapshot/periodic/:id", zfsHandlers.DeletePeriodicSnapshot(zfsService))

			datasets.POST("/filesystem",
				zfsHandlers.ReplicationDatasetMutationGuard(zfsService, zfsHandlers.ReplicationGuardCreateFilesystem),
				zfsHandlers.CreateFilesystem(zfsService),
			)
			datasets.PATCH("/filesystem/:guid",
				zfsHandlers.ReplicationDatasetMutationGuard(zfsService, zfsHandlers.ReplicationGuardEditFilesystem),
				zfsHandlers.EditFilesystem(zfsService),
			)
			datasets.DELETE("/filesystem/:guid",
				zfsHandlers.ReplicationDatasetMutationGuard(zfsService, zfsHandlers.ReplicationGuardDatasetGUID),
				zfsHandlers.DeleteFilesystem(zfsService),
			)

			datasets.POST("/volume",
				zfsHandlers.ReplicationDatasetMutationGuard(zfsService, zfsHandlers.ReplicationGuardCreateVolume),
				zfsHandlers.CreateVolume(zfsService),
			)
			datasets.PATCH("/volume/:guid",
				zfsHandlers.ReplicationDatasetMutationGuard(zfsService, zfsHandlers.ReplicationGuardEditVolume),
				zfsHandlers.EditVolume(zfsService),
			)
			datasets.POST("/volume/:guid/flash",
				zfsHandlers.ReplicationDatasetMutationGuard(zfsService, zfsHandlers.ReplicationGuardFlashVolume),
				zfsHandlers.FlashVolume(zfsService),
			)
			datasets.DELETE("/volume/:guid",
				zfsHandlers.ReplicationDatasetMutationGuard(zfsService, zfsHandlers.ReplicationGuardDatasetGUID),
				zfsHandlers.DeleteVolume(zfsService),
			)

			datasets.DELETE("",
				zfsHandlers.ReplicationDatasetMutationGuard(zfsService, zfsHandlers.ReplicationGuardBulkTargets),
				zfsHandlers.BulkDeleteDataset(zfsService),
			)
		}
	}

	samba := api.Group("/samba")
	samba.Use(middleware.EnsureAuthenticated(authService))
	samba.Use(middleware.LimitRequestBody(sambaServicePkg.MaxRequestBodyBytes))
	samba.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		samba.GET("/config", sambaHandlers.GetGlobalConfig(sambaService))
		samba.PUT("/config",
			sambaHandlers.SetGlobalConfig(sambaService),
		)

		samba.GET("/shares", sambaHandlers.GetShares(sambaService))
		samba.POST("/shares", sambaHandlers.CreateShare(sambaService))
		samba.PUT("/shares/:id", sambaHandlers.UpdateShare(sambaService))
		samba.PUT("/shares/:id/enabled", sambaHandlers.SetShareEnabled(sambaService))
		samba.DELETE("/shares/:id", sambaHandlers.DeleteShare(sambaService))
		samba.DELETE("/shares/:id/permissions-job", sambaHandlers.CancelSharePermissionJob(sambaService))

		samba.GET("/audit-logs", sambaHandlers.GetAuditLogs(sambaService))
		samba.GET("/status", sambaHandlers.GetStatus(sambaService))
		samba.GET("/principals", sambaHandlers.GetPrincipals(sambaService))
		samba.GET("/datasets", sambaHandlers.GetShareDatasets(sambaService))
	}

	if directoryService := sambaService.Directory; directoryService != nil {
		recoveryGroup := api.Group("/directory-services/recovery")
		recoveryGroup.Use(middleware.EnsureAuthenticated(authService))
		recoveryGroup.Use(middleware.LimitRequestBody(directoryservices.MaxRecoveryRequestBytes))
		recoveryGroup.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
		recoveryGroup.GET("", directoryHandlers.GetRecoveryInfo(directoryService))
		recoveryGroup.POST("/export", directoryHandlers.ExportRecovery(directoryService))
		recoveryGroup.POST("/restore", directoryHandlers.RestoreRecovery(directoryService))
		recoveryGroup.POST("/rollback", directoryHandlers.RollbackRecovery(directoryService))
		directoryGroup := api.Group("/directory-services")
		directoryGroup.Use(middleware.EnsureAuthenticated(authService))
		directoryGroup.Use(middleware.LimitRequestBody(directoryservices.MaxRequestBodyBytes))
		directoryGroup.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
		directoryGroup.GET("/active-directory", directoryHandlers.GetAD(directoryService))
		directoryGroup.PUT("/active-directory", directoryHandlers.UpdateAD(directoryService))
		directoryGroup.GET("/active-directory/status", directoryHandlers.GetStatus(directoryService))
		directoryGroup.POST("/active-directory/check", directoryHandlers.CheckStatus(directoryService))
		directoryGroup.POST("/active-directory/discover", directoryHandlers.DiscoverAD(directoryService))
		directoryGroup.POST("/active-directory/join", directoryHandlers.Join(directoryService))
		directoryGroup.POST("/active-directory/leave", directoryHandlers.Leave(directoryService))
		directoryGroup.PUT("/active-directory/enabled", directoryHandlers.SetEnabled(directoryService))
		directoryGroup.GET("/principals", directoryHandlers.Principals(directoryService))
		directoryGroup.GET("/kerberos/realms", directoryHandlers.ListRealms(directoryService))
		directoryGroup.POST("/kerberos/realms/discover", directoryHandlers.DiscoverRealm(directoryService))
		directoryGroup.POST("/kerberos/realms", directoryHandlers.CreateRealm(directoryService))
		directoryGroup.PUT("/kerberos/realms/:id", directoryHandlers.UpdateRealm(directoryService))
		directoryGroup.DELETE("/kerberos/realms/:id", directoryHandlers.DeleteRealm(directoryService))
		directoryGroup.GET("/kerberos/keytabs", directoryHandlers.ListKeytabs(directoryService))
		directoryGroup.POST("/kerberos/keytabs", directoryHandlers.CreateKeytab(directoryService))
		directoryGroup.PUT("/kerberos/keytabs/:id", directoryHandlers.UpdateKeytab(directoryService))
		directoryGroup.DELETE("/kerberos/keytabs/:id", directoryHandlers.DeleteKeytab(directoryService))
		directoryGroup.GET("/kerberos/settings", directoryHandlers.GetSettings(directoryService))
		directoryGroup.PUT("/kerberos/settings", directoryHandlers.UpdateSettings(directoryService))
	}

	mdnsGroup := api.Group("/mdns")
	mdnsGroup.Use(middleware.EnsureAuthenticated(authService))
	mdnsGroup.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		mdnsGroup.GET("/config", mdnsHandlers.GetSettings(mdnsService))
		mdnsGroup.PUT("/config", mdnsHandlers.SetSettings(mdnsService))

		mdnsGroup.GET("/records", mdnsHandlers.GetRecords(mdnsService))
		mdnsGroup.POST("/records", mdnsHandlers.CreateRecord(mdnsService))
		mdnsGroup.PUT("/records/:id", mdnsHandlers.UpdateRecord(mdnsService))
		mdnsGroup.DELETE("/records/:id", mdnsHandlers.DeleteRecord(mdnsService))
	}

	guardGroup := api.Group("/guard")
	guardGroup.Use(middleware.EnsureAuthenticated(authService))
	guardGroup.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		guardGroup.GET("/config", guardHandlers.GetSettings(guardService))
		guardGroup.PUT("/config", guardHandlers.SetSettings(guardService))

		guardGroup.GET("/protections", guardHandlers.ListProtections(guardService))
		guardGroup.PUT("/protections/:name", guardHandlers.UpdateProtection(guardService))

		guardGroup.GET("/bans", guardHandlers.ListBans(guardService))
		guardGroup.POST("/bans", guardHandlers.CreateBan(guardService))
		guardGroup.DELETE("/bans/:id", guardHandlers.DeleteBan(guardService))
	}

	dynamicDNSGroup := api.Group("/dynamic-dns")
	dynamicDNSGroup.Use(middleware.EnsureAuthenticated(authService))
	dynamicDNSGroup.Use(middleware.LimitRequestBody(dynamicdns.MaxRequestBodyBytes))
	dynamicDNSGroup.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		dynamicDNSGroup.GET("/entries", dynamicDNSHandlers.ListEntries(dynamicDNSService))
		dynamicDNSGroup.POST("/entries", dynamicDNSHandlers.CreateEntry(dynamicDNSService))
		dynamicDNSGroup.PUT("/entries/:id", dynamicDNSHandlers.UpdateEntry(dynamicDNSService))
		dynamicDNSGroup.DELETE("/entries/:id", dynamicDNSHandlers.DeleteEntry(dynamicDNSService))
		dynamicDNSGroup.POST("/entries/:id/sync", dynamicDNSHandlers.SyncEntry(dynamicDNSService))
	}

	certificateGroup := api.Group("/certificates")
	certificateGroup.Use(middleware.EnsureAuthenticated(authService))
	certificateGroup.Use(middleware.LimitRequestBody(certificates.MaxRequestBodyBytes))
	certificateGroup.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		certificateGroup.GET("", certificateHandlers.List(certificateService))
		certificateGroup.POST("", certificateHandlers.Create(certificateService))
		certificateGroup.GET("/domain-check", certificateHandlers.CheckDomain(certificateService))
		certificateGroup.PATCH("/:id", certificateHandlers.Update(certificateService))
		certificateGroup.DELETE("/:id", certificateHandlers.Delete(certificateService))
		certificateGroup.POST("/:id/activate", certificateHandlers.Activate(certificateService))
		certificateGroup.DELETE("/:id/activate", certificateHandlers.CancelActivation(certificateService))
		certificateGroup.POST("/:id/renew", certificateHandlers.Renew(certificateService))
		certificateGroup.POST("/:id/retry", certificateHandlers.Retry(certificateService))
		certificateGroup.GET("/:id/archive", certificateHandlers.Download(certificateService))
	}

	nfsGroup := api.Group("/nfs")
	nfsGroup.Use(middleware.EnsureAuthenticated(authService))
	nfsGroup.Use(middleware.LimitRequestBody(nfs.MaxRequestBodyBytes))
	nfsGroup.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	nfsGroup.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Next()
	})
	{
		nfsGroup.GET("/config", nfsHandlers.GetConfig(nfsService))
		nfsGroup.PUT("/config", nfsHandlers.SetConfig(nfsService))
		nfsGroup.GET("/shares", nfsHandlers.GetShares(nfsService))
		nfsGroup.POST("/shares", nfsHandlers.CreateShare(nfsService))
		nfsGroup.PUT("/shares/:id", nfsHandlers.UpdateShare(nfsService))
		nfsGroup.PUT("/shares/:id/enabled", nfsHandlers.SetShareEnabled(nfsService))
		nfsGroup.DELETE("/shares/:id", nfsHandlers.DeleteShare(nfsService))
		nfsGroup.GET("/datasets", nfsHandlers.GetDatasets(nfsService))
		nfsGroup.GET("/status", nfsHandlers.GetStatus(nfsService))
		nfsGroup.GET("/preview", nfsHandlers.PreviewExports(nfsService))
		nfsGroup.POST("/apply", nfsHandlers.Apply(nfsService))
	}

	iscsiGroup := api.Group("/iscsi")
	iscsiGroup.Use(middleware.EnsureAuthenticated(authService))
	iscsiGroup.Use(middleware.LimitRequestBody(iscsi.MaxRequestBodyBytes))
	iscsiGroup.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		iscsiGroup.GET("/config", iscsiHandlers.GetConfig(iscsiService))
		iscsiGroup.GET("/config/saved", iscsiHandlers.GetSavedConfig(iscsiService))
		iscsiGroup.PUT("/config", iscsiHandlers.SetConfig(iscsiService))

		iscsiGroup.GET("/initiators", iscsiHandlers.GetInitiators(iscsiService))
		iscsiGroup.POST("/initiators", iscsiHandlers.CreateInitiator(iscsiService))
		iscsiGroup.PUT("/initiators/:id", iscsiHandlers.UpdateInitiator(iscsiService))
		iscsiGroup.DELETE("/initiators/:id", iscsiHandlers.DeleteInitiator(iscsiService))
		iscsiGroup.POST("/initiators/:id/connect", iscsiHandlers.ConnectInitiator(iscsiService))
		iscsiGroup.GET("/status", iscsiHandlers.GetStatus(iscsiService))

		iscsiGroup.GET("/targets", iscsiHandlers.GetTargets(iscsiService))
		iscsiGroup.POST("/targets", iscsiHandlers.CreateTarget(iscsiService))
		iscsiGroup.PUT("/targets/:targetId", iscsiHandlers.UpdateTarget(iscsiService))
		iscsiGroup.DELETE("/targets/:targetId", iscsiHandlers.DeleteTarget(iscsiService))
		iscsiGroup.POST("/targets/:targetId/portals", iscsiHandlers.AddPortal(iscsiService))
		iscsiGroup.DELETE("/targets/:targetId/portals/:portalId", iscsiHandlers.RemovePortal(iscsiService))
		iscsiGroup.POST("/targets/:targetId/luns", iscsiHandlers.AddLUN(iscsiService))
		iscsiGroup.DELETE("/targets/:targetId/luns/:lunId", iscsiHandlers.RemoveLUN(iscsiService))
		iscsiGroup.GET("/target-sessions", iscsiHandlers.GetTargetSessions(iscsiService))
	}

	disk := api.Group("/disk")
	disk.Use(middleware.EnsureAuthenticated(authService))
	disk.Use(middleware.LimitRequestBody(diskServicePkg.MaxRequestBodyBytes))
	disk.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		disk.GET("", diskHandlers.List(diskService))
		disk.GET("/smart/self-test", diskHandlers.GetSelfTestInfo(diskService))
		disk.POST("/smart/self-test", diskHandlers.StartSelfTest(diskService))
		disk.POST("/smart/self-test/abort", diskHandlers.StopSelfTest(diskService))
		disk.GET("/smart/self-test/schedules", diskHandlers.ListSelfTestSchedules(diskService))
		disk.POST("/smart/self-test/schedules", diskHandlers.CreateSelfTestSchedule(diskService))
		disk.PUT("/smart/self-test/schedules/:id", diskHandlers.UpdateSelfTestSchedule(diskService))
		disk.DELETE("/smart/self-test/schedules/:id", diskHandlers.DeleteSelfTestSchedule(diskService))
		disk.DELETE("/partitions/:partition", diskHandlers.DeletePartition(diskService))
		disk.POST("/:device/partition-table", diskHandlers.InitializeGPT(diskService))
		disk.DELETE("/:device/partition-table", diskHandlers.ClearPartitionTable(diskService))
		disk.POST("/:device/partitions", diskHandlers.CreatePartitions(diskService))
	}

	hostInterfaceL3Writes := api.Group("/network/interface")
	hostInterfaceL3Writes.Use(middleware.EnsureAuthenticated(authService))
	hostInterfaceL3Writes.Use(middleware.LimitRequestBody(networkServicePkg.MaxRequestBodyBytes))
	hostInterfaceL3Writes.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	hostInterfaceL3Writes.Use(networkHandlers.RequireLocalHostOnly())
	{
		hostInterfaceL3Writes.PUT("/:name/l3", networkHandlers.SaveHostInterfaceL3(networkService))
		hostInterfaceL3Writes.DELETE("/:name/l3", networkHandlers.DeleteHostInterfaceL3(networkService))
		hostInterfaceL3Writes.POST("/:name/l3/reapply", networkHandlers.ReapplyHostInterfaceL3(networkService))
	}

	hostInterfaceL3Pending := api.Group("/network/host-ip")
	hostInterfaceL3Pending.Use(middleware.EnsureAuthenticated(authService))
	hostInterfaceL3Pending.Use(middleware.LimitRequestBody(networkServicePkg.MaxRequestBodyBytes))
	hostInterfaceL3Pending.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	hostInterfaceL3Pending.Use(networkHandlers.RequireLocalHostOnly())
	{
		hostInterfaceL3Pending.POST("/pending/:id/confirm", networkHandlers.ConfirmHostInterfaceL3(networkService))
		hostInterfaceL3Pending.POST("/pending/:id/revert", networkHandlers.RevertHostInterfaceL3(networkService))
	}

	network := api.Group("/network")
	network.Use(middleware.EnsureAuthenticated(authService))
	network.Use(middleware.LimitRequestBody(networkServicePkg.MaxRequestBodyBytes))
	network.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		objects := network.Group("/object")
		{
			objects.GET("", networkHandlers.ListNetworkObjects(networkService))
			objects.POST("", networkHandlers.CreateNetworkObject(networkService))
			objects.DELETE("", networkHandlers.BulkDeleteNetworkObjects(networkService))
			objects.DELETE("/:id", networkHandlers.DeleteNetworkObject(networkService))
			objects.PUT("/:id", networkHandlers.EditNetworkObject(networkService))
			objects.GET("/:id/resolved", networkHandlers.GetNetworkObjectResolved(networkService))
		}

		traffic := network.Group("/firewall/traffic")
		{
			traffic.GET("", networkHandlers.ListFirewallTrafficRules(networkService))
			traffic.GET("/counters", networkHandlers.ListFirewallTrafficRuleCounters(networkService))
			traffic.POST("", networkHandlers.CreateFirewallTrafficRule(networkService))
			traffic.DELETE("", networkHandlers.BulkDeleteFirewallTrafficRules(networkService))
			traffic.PUT("/reorder", networkHandlers.ReorderFirewallTrafficRules(networkService))
			traffic.PUT("/:id", networkHandlers.EditFirewallTrafficRule(networkService))
			traffic.DELETE("/:id", networkHandlers.DeleteFirewallTrafficRule(networkService))
		}

		nat := network.Group("/firewall/nat")
		{
			nat.GET("", networkHandlers.ListFirewallNATRules(networkService))
			nat.GET("/counters", networkHandlers.ListFirewallNATRuleCounters(networkService))
			nat.GET("/:id/route-suggestions", networkHandlers.SuggestStaticRoutesFromNATRule(networkService))
			nat.POST("", networkHandlers.CreateFirewallNATRule(networkService))
			nat.DELETE("", networkHandlers.BulkDeleteFirewallNATRules(networkService))
			nat.PUT("/reorder", networkHandlers.ReorderFirewallNATRules(networkService))
			nat.PUT("/:id", networkHandlers.EditFirewallNATRule(networkService))
			nat.DELETE("/:id", networkHandlers.DeleteFirewallNATRule(networkService))
		}
		network.GET("/firewall/logs/live", networkHandlers.ListFirewallLiveHits(networkService))
		network.POST("/firewall/states/reset", networkHandlers.ResetFirewallStates(networkService))

		advanced := network.Group("/firewall/advanced")
		{
			advanced.GET("", networkHandlers.GetFirewallAdvancedSettings(networkService))
			advanced.PUT("", networkHandlers.UpdateFirewallAdvancedSettings(networkService))
			advanced.POST("/preview", networkHandlers.PreviewRenderedConfig(networkService))
			advanced.GET("/rendered", networkHandlers.GetRenderedConfig(networkService))
			advanced.GET("/pending", networkHandlers.GetFirewallAdvancedPendingChange(networkService))
			advanced.POST("/keep", networkHandlers.KeepFirewallAdvancedChange(networkService))
			advanced.POST("/revert", networkHandlers.RevertFirewallAdvancedChange(networkService))
		}

		routes := network.Group("/route")
		{
			routes.GET("", networkHandlers.ListStaticRoutes(networkService))
			routes.GET("/fibs", networkHandlers.StaticRouteFIBs(networkService))
			routes.POST("", networkHandlers.CreateStaticRoute(networkService))
			routes.PUT("/:id", networkHandlers.EditStaticRoute(networkService))
			routes.DELETE("/:id", networkHandlers.DeleteStaticRoute(networkService))
		}

		globalConfig := network.Group("/global-config")
		{
			globalConfig.GET("", networkHandlers.GetNetworkGlobalConfig(networkService))
			globalConfig.PUT("", networkHandlers.UpdateNetworkGlobalConfig(networkService))
		}

		wireGuardServer := network.Group("/wireguard/server")
		{
			wireGuardServer.GET("", networkHandlers.GetWireGuardServer(networkService, authService))
			wireGuardServer.POST("", networkHandlers.InitWireGuardServer(networkService))
			wireGuardServer.PUT("", networkHandlers.EditWireGuardServer(networkService))
			wireGuardServer.PATCH("", networkHandlers.SetWireGuardServerEnabled(networkService))
			wireGuardServer.DELETE("", networkHandlers.DeinitWireGuardServer(networkService))

			wireGuardServer.POST("/peer", networkHandlers.AddWireGuardServerPeer(networkService))
			wireGuardServer.PUT("/peer/:peerId", networkHandlers.EditWireGuardServerPeer(networkService))
			wireGuardServer.PATCH("/peer/:peerId", networkHandlers.SetWireGuardServerPeerEnabled(networkService))
			wireGuardServer.DELETE("/peer/:peerId", networkHandlers.RemoveWireGuardServerPeer(networkService))
		}

		wireGuardClients := network.Group("/wireguard/clients")
		{
			wireGuardClients.GET("", networkHandlers.GetWireGuardClients(networkService, authService))
			wireGuardClients.POST("", networkHandlers.CreateWireGuardClient(networkService))
			wireGuardClients.PUT("/:clientId", networkHandlers.EditWireGuardClient(networkService))
			wireGuardClients.PATCH("/:clientId", networkHandlers.SetWireGuardClientEnabled(networkService))
			wireGuardClients.DELETE("/:clientId", networkHandlers.DeleteWireGuardClient(networkService))
		}

		network.GET("/interface", networkHandlers.ListInterfaces())
		network.GET("/interface/l3", networkHandlers.ListHostInterfaceL3(networkService))
		network.GET("/interface/l3/pending", networkHandlers.GetHostInterfaceL3Pending(networkService))

		manualSwitches := network.Group("/switch/manual")
		{
			manualSwitches.POST("", networkHandlers.CreateManualSwitch(networkService))
			manualSwitches.PUT("/:id", networkHandlers.UpdateManualSwitch(networkService))
			manualSwitches.DELETE("/:id", networkHandlers.DeleteManualSwitch(networkService))
		}

		network.GET("/switch", networkHandlers.ListSwitches(networkService, authService))
		network.GET("/switch/sync", networkHandlers.GetSwitchSyncStatus(networkService, bootstrapService))
		network.POST("/switch/sync", networkHandlers.SyncSwitches(networkService, bootstrapService))

		standardSwitches := network.Group("/switch/standard")
		{
			standardSwitches.POST("", networkHandlers.CreateStandardSwitch(networkService))
			standardSwitches.PUT("/:id", networkHandlers.UpdateStandardSwitch(networkService))
			standardSwitches.DELETE("/:id", networkHandlers.DeleteStandardSwitch(networkService))
		}

		dhcpConfig := network.Group("/dhcp/config")
		{
			dhcpConfig.GET("", networkHandlers.GetDHCPConfig(networkService))
			dhcpConfig.PUT("", networkHandlers.ModifyDHCPConfig(networkService))
		}

		dhcpRanges := network.Group("/dhcp/range")
		{
			dhcpRanges.GET("", networkHandlers.GetDHCPRanges(networkService))
			dhcpRanges.POST("", networkHandlers.CreateDHCPRange(networkService))
			dhcpRanges.PUT("/:id", networkHandlers.ModifyDHCPRange(networkService))
			dhcpRanges.DELETE("/:id", networkHandlers.DeleteDHCPRange(networkService))
		}

		dhcpLeases := network.Group("/dhcp/lease")
		{
			dhcpLeases.GET("", networkHandlers.GetDHCPLeases(networkService))
			dhcpLeases.POST("", networkHandlers.CreateDHCPLease(networkService))
			dhcpLeases.PUT("/:id", networkHandlers.UpdateDHCPLease(networkService))
			dhcpLeases.DELETE("/dynamic", networkHandlers.DeleteDynamicDHCPLease(networkService))
			dhcpLeases.DELETE("/:id", networkHandlers.DeleteDHCPLease(networkService))
		}
	}

	system := api.Group("/system")
	system.Use(middleware.EnsureAuthenticated(authService))

	systemJSON := system.Group("")
	systemJSON.Use(middleware.LimitRequestBody(systemServicePkg.MaxRequestBodyBytes))
	systemJSON.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		systemJSON.GET("/pci-devices", systemHandlers.ListDevices())
		systemJSON.GET("/ppt-devices", systemHandlers.ListPPTDevices(systemService))
		systemJSON.POST("/ppt-devices", systemHandlers.AddPPTDevice(systemService))
		systemJSON.POST("/ppt-devices/prepare", systemHandlers.PreparePPTDevice(systemService))
		systemJSON.GET("/ppt-devices/prepared", systemHandlers.ListPreparedPPTDevices(systemService))
		systemJSON.DELETE("/ppt-devices/prepared", systemHandlers.CancelPreparedPPTDevice(systemService))
		systemJSON.POST("/ppt-devices/import", systemHandlers.ImportPPTDevice(systemService))
		systemJSON.DELETE("/ppt-devices/:id", systemHandlers.RemovePPTDevice(systemService))
		systemJSON.GET("/basic-settings", systemHandlers.BasicSettings(systemService))
		systemJSON.PUT("/basic-settings/pools", systemHandlers.AddUsablePools(systemService))
		systemJSON.PATCH("/basic-settings/services/:service", systemHandlers.SetServiceState(systemService, networkService, iscsiService))
		systemJSON.GET("/tunables/remote", systemHandlers.TunablesRemote(systemService))
		systemJSON.PUT("/tunables", systemHandlers.SetTunable(systemService))
		systemJSON.DELETE("/tunables", systemHandlers.RemoveTunable(systemService))
		hostUpdates := systemJSON.Group("/updates")
		systemHandlers.RegisterHostUpdateRoutes(hostUpdates, systemService.HostUpdates)
		systemHandlers.RegisterPowerRoutes(systemJSON.Group("/power"), powerService, authService)
		systemHandlers.RegisterFencingRoutes(systemJSON.Group("/fencing"), zeltaService)
	}

	fileExplorer := system.Group("/file-explorer")
	{
		fileExplorerCore := fileExplorer.Group("")
		fileExplorerCore.Use(middleware.LimitRequestBody(systemServicePkg.MaxRequestBodyBytes))
		fileExplorerCore.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
		{
			fileExplorerCore.GET("", systemHandlers.Files(systemService))
			fileExplorerCore.GET("/list", systemHandlers.ListFolder(systemService))
			fileExplorerCore.GET("/properties", systemHandlers.FileProperties(systemService))
			fileExplorerCore.GET("/usage", systemHandlers.FileUsage(systemService))
			fileExplorerCore.GET("/accounts", systemHandlers.FileAccounts(systemService))
			fileExplorerCore.POST("/permissions", systemHandlers.SetFilePermissions(systemService))
			fileExplorerCore.POST("", systemHandlers.AddFileOrFolder(systemService))
			fileExplorerCore.POST("/delete", systemHandlers.DeleteFilesOrFolders(systemService))
			fileExplorerCore.POST("/rename", systemHandlers.RenameFileOrFolder(systemService))
			fileExplorerCore.POST("/copy-or-move-batch", systemHandlers.CopyOrMoveFilesOrFolders(systemService))
		}

		fileExplorerTransfer := fileExplorer.Group("")
		fileExplorerTransfer.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
		{
			fileExplorerTransfer.GET("/download", systemHandlers.DownloadFile(systemService))
			fileExplorerTransfer.GET("/archive", systemHandlers.DownloadFolder(systemService))
			fileExplorerTransfer.POST("/upload", systemHandlers.UploadFile(systemService, uploadAdmission))
		}

		fileExplorerRevert := fileExplorer.Group("")
		fileExplorerRevert.Use(middleware.LimitRequestBody(systemServicePkg.MaxRequestBodyBytes))
		fileExplorerRevert.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
		{
			fileExplorerRevert.DELETE("/upload", systemHandlers.DeleteUpload(systemService))
		}
	}

	vm := api.Group("/vm")
	vm.Use(middleware.EnsureAuthenticated(authService))
	vm.Use(middleware.LimitRequestBody(libvirt.MaxRequestBodyBytes))
	vm.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		vm.POST("/:rid/migrations", migrationHandlers.MigrateVM(migrationService, lifecycleService))
		vm.POST("/:rid/actions/:action", vmHandlers.VMActionHandler(libvirtService, lifecycleService))
		vm.GET("/simple", vmHandlers.ListVMsSimple(libvirtService, authService))
		vm.GET("/templates", vmHandlers.ListVMTemplatesSimple(libvirtService))
		vm.GET("/templates/:templateId", vmHandlers.GetVMTemplateByID(libvirtService))
		vm.POST("/:rid/templates", vmHandlers.ConvertVMToTemplate(libvirtService, lifecycleService))
		vm.POST("/templates/:templateId/vms", vmHandlers.CreateVMFromTemplate(libvirtService, lifecycleService, authService))
		vm.DELETE("/templates/:templateId", vmHandlers.DeleteVMTemplate(libvirtService, lifecycleService))
		vm.GET("/simple/:rid", vmHandlers.GetSimpleVMByRID(libvirtService))
		vm.GET("/:rid/snapshots", vmHandlers.ListVMSnapshots(libvirtService))
		vm.POST("/:rid/snapshots", vmHandlers.CreateVMSnapshot(libvirtService))
		vm.POST("/:rid/snapshots/:snapshotId/rollback",
			vmHandlers.RequireVMReplicationTopologyMutable(libvirtService, "rid"),
			vmHandlers.RollbackVMSnapshot(libvirtService),
		)
		vm.DELETE("/:rid/snapshots/:snapshotId",
			vmHandlers.RequireVMReplicationTopologyMutable(libvirtService, "rid"),
			vmHandlers.DeleteVMSnapshot(libvirtService),
		)
		vm.GET("/:rid", vmHandlers.GetVMByRID(libvirtService, authService))
		vm.GET("", vmHandlers.ListVMs(libvirtService, lifecycleService, authService))
		vm.POST("", vmHandlers.CreateVM(libvirtService, authService))
		vm.DELETE("/:rid/registration",
			vmHandlers.RequireVMDeletionDetached(libvirtService, "rid"),
			vmHandlers.RequireVMReplicationTopologyMutable(libvirtService, "rid"),
			vmHandlers.PurgeVMRegistration(libvirtService),
		)
		vm.DELETE("/:rid",
			vmHandlers.RequireVMDeletionDetached(libvirtService, "rid"),
			vmHandlers.RequireVMReplicationTopologyMutable(libvirtService, "rid"),
			vmHandlers.RemoveVM(libvirtService),
		)
		vm.GET("/:rid/domain", vmHandlers.GetLvDomain(libvirtService, lifecycleService))
		vm.POST("/:rid/domain/reinitialize", vmHandlers.ReinitializeVMConfig(libvirtService))
		vm.GET("/:rid/logs", vmHandlers.GetVMLogs(libvirtService))
		vm.GET("/:rid/stats", vmHandlers.GetVMStatsBootstrap(libvirtService))
		vm.GET("/:rid/stats/:step", vmHandlers.GetVMStats(libvirtService))
		vm.PATCH("/:rid/description", vmHandlers.UpdateVMDescription(libvirtService))
		vm.PATCH("/:rid/name", vmHandlers.UpdateVMName(libvirtService, clusterService))

		vm.POST("/:rid/storage", vmHandlers.StorageAttach(libvirtService, authService))
		vm.POST("/:rid/storage/from-image", vmHandlers.CreateStorageFromImage(libvirtService, authService))
		vm.PATCH("/:rid/storage/:storageId", vmHandlers.StorageUpdate(libvirtService, authService))
		vm.DELETE("/:rid/storage/:storageId", vmHandlers.StorageDetach(libvirtService))

		vm.POST("/:rid/networks", vmHandlers.NetworkAttach(libvirtService, authService))
		vm.PATCH("/:rid/networks/:networkId", vmHandlers.NetworkUpdate(libvirtService, authService))
		vm.DELETE("/:rid/networks/:networkId", vmHandlers.NetworkDetach(libvirtService))

		vm.PUT("/:rid/hardware/cpu", vmHandlers.ModifyCPU(libvirtService))
		vm.PUT("/:rid/hardware/ram", vmHandlers.ModifyRAM(libvirtService))
		vm.PUT("/:rid/hardware/vnc", vmHandlers.ModifyVNC(libvirtService))
		vm.PUT("/:rid/hardware/pci-devices", vmHandlers.ModifyPassthroughDevices(libvirtService))

		vm.PUT("/:rid/options/wol", vmHandlers.ModifyWakeOnLan(libvirtService))
		vm.PUT("/:rid/options/boot-order", vmHandlers.ModifyBootOrder(libvirtService))
		vm.PUT("/:rid/options/clock", vmHandlers.ModifyClock(libvirtService))
		vm.PUT("/:rid/options/serial-console", vmHandlers.ModifySerialConsole(libvirtService))
		vm.PUT("/:rid/options/shutdown-wait-time", vmHandlers.ModifyShutdownWaitTime(libvirtService))
		vm.PUT("/:rid/options/cloud-init", vmHandlers.ModifyCloudInitData(libvirtService))
		vm.PUT("/:rid/options/boot-rom", vmHandlers.ModifyBootROM(libvirtService))
		vm.PUT("/:rid/options/extra-bhyve-options", vmHandlers.ModifyExtraBhyveOptions(libvirtService))
		vm.PUT("/:rid/options/ignore-umsrs", vmHandlers.ModifyIgnoreUMSRs(libvirtService))
		vm.PUT("/:rid/options/qemu-guest-agent", vmHandlers.ModifyQemuGuestAgent(libvirtService))
		vm.PUT("/:rid/options/tpm", vmHandlers.ModifyTPM(libvirtService))
		vm.GET("/:rid/guest-agent", vmHandlers.GetQemuGuestAgentInfo(libvirtService))

		vm.GET("/:rid/console", vmHandlers.HandleLibvirtTerminalWebsocket(libvirtService))
	}

	jail := api.Group("/jail")
	jail.Use(middleware.EnsureAuthenticated(authService))
	jail.Use(middleware.LimitRequestBody(jailServicePkg.MaxRequestBodyBytes))
	jail.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		jail.GET("/simple", jailHandlers.ListJailsSimple(jailService, authService))
		packages := jail.Group("/:ctid/packages")
		{
			packages.GET("", jailHandlers.GetJailPackages(jailService))
			packages.GET("/audit", jailHandlers.GetJailPackages(jailService))
			packages.GET("/installed/:name", jailHandlers.GetJailPackageDetails(jailService))
			packages.POST("/check-updates", jailHandlers.StartJailPackageOperation(jailService, "pkg-check-updates"))
			packages.POST("/audit", jailHandlers.StartJailPackageOperation(jailService, "pkg-audit"))
			packages.POST("/upgrade/preview", jailHandlers.StartJailPackageOperation(jailService, "pkg-preview"))
			packages.POST("/upgrade", jailHandlers.StartJailPackageOperation(jailService, "pkg-upgrade"))
			packages.GET("/jobs/:taskId", jailHandlers.GetJailPackageJob(jailService, false))
			packages.POST("/jobs/:taskId/cancel", jailHandlers.CancelJailPackageJob(jailService))
			packages.GET("/jobs/:taskId/logs", jailHandlers.GetJailPackageJob(jailService, true))
			packages.GET("/monitoring", jailHandlers.JailPackageMonitoring(jailService, false))
			packages.PUT("/monitoring", jailHandlers.JailPackageMonitoring(jailService, true))
		}
		jail.GET("/zfs-sources", jailHandlers.ListJailZFSSources(jailService))
		jail.GET("/bootstraps", jailHandlers.ListBootstraps(jailService))
		jail.POST("/bootstraps", jailHandlers.CreateBootstrap(jailService, authService))
		jail.DELETE("/bootstraps/:name", jailHandlers.DeleteBootstrap(jailService, authService))
		jail.GET("/templates", jailHandlers.ListJailTemplatesSimple(jailService))
		jail.GET("/templates/:templateId", jailHandlers.GetJailTemplateByID(jailService))
		jail.POST("/:ctid/templates", jailHandlers.ConvertJailToTemplate(jailService, lifecycleService))
		jail.POST("/templates/:templateId/jails", jailHandlers.CreateJailFromTemplate(jailService, lifecycleService, authService))
		jail.DELETE("/templates/:templateId", jailHandlers.DeleteJailTemplate(jailService, lifecycleService))
		jail.GET("/simple/:ctid", jailHandlers.GetSimpleJailByCTID(jailService))
		jail.GET("", jailHandlers.ListJails(jailService, authService))
		jail.GET("/:ctid/snapshots", jailHandlers.ListJailSnapshots(jailService))
		jail.POST("/:ctid/snapshots", jailHandlers.CreateJailSnapshot(jailService))
		jail.POST("/:ctid/snapshots/:snapshotId/rollback",
			jailHandlers.RequireJailReplicationTopologyMutable(jailService, "ctid"),
			jailHandlers.RollbackJailSnapshot(jailService),
		)
		jail.DELETE("/:ctid/snapshots/:snapshotId",
			jailHandlers.RequireJailReplicationTopologyMutable(jailService, "ctid"),
			jailHandlers.DeleteJailSnapshot(jailService),
		)
		jail.GET("/:ctid/root-mountpoint", jailHandlers.GetJailRootMountPoint(jailService))
		jail.GET("/:ctid", jailHandlers.GetJailByCTID(jailService))
		jail.POST("/:ctid/migrations", migrationHandlers.MigrateJail(migrationService, lifecycleService))
		jail.POST("/:ctid/actions/:action", jailHandlers.JailAction(jailService, lifecycleService))
		jail.PATCH("/:ctid/description", jailHandlers.UpdateJailDescription(jailService))
		jail.PATCH("/:ctid/name", jailHandlers.UpdateJailName(jailService, clusterService))
		jail.GET("/:ctid/state", jailHandlers.GetJailState(jailService, lifecycleService))
		jail.GET("/:ctid/guest-info", jailHandlers.GetJailGuestInfo(jailService))
		jail.GET("/:ctid/logs", jailHandlers.GetJailLogs(jailService))
		jail.GET("/:ctid/stats", jailHandlers.GetJailStatsBootstrap(jailService))
		jail.GET("/:ctid/stats/:step", jailHandlers.GetJailStats(jailService))
		jail.GET("/:ctid/console",
			jailHandlers.HandleJailTerminalWebsocket(jailService, lifecycleService),
		)
		jail.PUT("/:ctid/hardware/ram", jailHandlers.UpdateJailMemory(jailService))
		jail.PUT("/:ctid/hardware/cpu", jailHandlers.UpdateJailCPU(jailService))
		jail.PUT("/:ctid/hardware/resource-limits", jailHandlers.UpdateResourceLimits(jailService))

		jail.POST("", jailHandlers.CreateJail(jailService, lifecycleService, authService))
		jail.POST("/validate", jailHandlers.ValidateCreateJail(jailService, authService))
		jail.DELETE("/:ctid",
			jailHandlers.RequireJailDeletionDetached(jailService, "ctid"),
			jailHandlers.RequireJailReplicationTopologyMutable(jailService, "ctid"),
			jailHandlers.DeleteJail(jailService),
		)

		jail.PUT("/:ctid/network/inheritance", jailHandlers.SetNetworkInheritance(jailService))
		jail.GET("/:ctid/network/host-interfaces", jailHandlers.ListHostInterfaces(jailService))
		jail.POST("/:ctid/networks", jailHandlers.AddNetwork(jailService, authService))
		jail.PATCH("/:ctid/networks/:networkId", jailHandlers.EditNetwork(jailService, authService))
		jail.DELETE("/:ctid/networks/:networkId", jailHandlers.DeleteNetwork(jailService))

		jail.PUT("/:ctid/options/wol", jailHandlers.ModifyWakeOnLan(jailService))
		jail.PUT("/:ctid/options/boot-order", jailHandlers.ModifyBootOrder(jailService))
		jail.PUT("/:ctid/options/execution-timeout", jailHandlers.ModifyExecutionTimeout(jailService))
		jail.PUT("/:ctid/options/fstab", jailHandlers.ModifyFstab(jailService))
		jail.PUT("/:ctid/options/resolv-conf", jailHandlers.ModifyResolvConf(jailService))
		jail.PUT("/:ctid/options/devfs-rules", jailHandlers.ModifyDevFSRules(jailService))
		jail.PUT("/:ctid/options/additional-options", jailHandlers.ModifyAdditionalOptions(jailService))
		jail.PUT("/:ctid/options/allowed-options", jailHandlers.ModifyAllowedOptions(jailService))
		jail.PUT("/:ctid/options/metadata", jailHandlers.ModifyMetadata(jailService))
		jail.PUT("/:ctid/options/lifecycle-hooks", jailHandlers.ModifyLifecycleHooks(jailService))
	}

	utilities := api.Group("/utilities")
	utilities.Use(middleware.EnsureAuthenticated(authService))
	utilities.POST(
		"/downloader-uploads",
		middleware.RequestLoggerMiddleware(telemetryDB, authService),
		utilitiesHandlers.UploadDownloaderFile(utilitiesService, uploadAdmission),
	)

	utilitiesJSON := utilities.Group("")
	utilitiesJSON.Use(middleware.LimitRequestBody(utilitiesServicePkg.MaxRequestBodyBytes))
	utilitiesJSON.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		utilitiesJSON.POST("/downloader-uploads/:id/complete", utilitiesHandlers.CompleteDownloaderUpload(utilitiesService))
		utilitiesJSON.DELETE("/downloader-uploads/:id", utilitiesHandlers.AbortDownloaderUpload(utilitiesService))

		utilitiesJSON.POST("/downloads", utilitiesHandlers.DownloadFile(utilitiesService))
		utilitiesJSON.GET("/downloads", utilitiesHandlers.ListDownloads(utilitiesService))
		utilitiesJSON.GET("/downloads/paths", utilitiesHandlers.GetDownloadPaths())
		utilitiesJSON.GET("/downloads/storage", utilitiesHandlers.GetDownloadStorage(utilitiesService))
		utilitiesJSON.GET("/downloads/utype", utilitiesHandlers.ListDownloadsByUType(utilitiesService))
		utilitiesJSON.PATCH("/downloads/:id", utilitiesHandlers.UpdateDownload(utilitiesService))
		utilitiesJSON.DELETE("/downloads/:id", utilitiesHandlers.DeleteDownload(utilitiesService))
		utilitiesJSON.POST("/downloads/bulk-delete", utilitiesHandlers.BulkDeleteDownload(utilitiesService))
		utilitiesJSON.POST("/downloads/signed-url", utilitiesHandlers.GetSignedDownloadURL(utilitiesService))
		utilitiesJSON.POST("/downloads/detect-filename", utilitiesHandlers.DetectDownloadFilename(utilitiesService))

		utilitiesJSON.GET("/cloud-init/templates", utilitiesHandlers.ListCloudInitTemplates(utilitiesService))
		utilitiesJSON.POST("/cloud-init/templates", utilitiesHandlers.AddCloudInitTemplate(utilitiesService))
		utilitiesJSON.PUT("/cloud-init/templates/:templateId", utilitiesHandlers.EditCloudInitTemplate(utilitiesService))
		utilitiesJSON.DELETE("/cloud-init/templates/:templateId", utilitiesHandlers.DeleteCloudInitTemplate(utilitiesService))
	}

	registerSignedDownloadRoutes(api, clusterService.MemberAPIHost, utilitiesService)

	authSession := api.Group("/auth")
	authSession.Use(middleware.EnsureAuthenticated(authService))
	authSession.Use(middleware.RequireLocalSession())
	authSession.Use(middleware.LimitRequestBody(authServicePkg.MaxRequestBodyBytes))
	authSession.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		authSession.POST("/logout", authHandlers.LogoutHandler(authService))
		authSession.POST("/sse-tokens", eventsHandlers.CreateSSEToken(authService))
		authSession.POST("/download-tickets", systemHandlers.CreateDownloadTicket(authService))
		authSession.GET("/preferences", authHandlers.GetUserPreferencesHandler(authService))
		authSession.GET("/permissions", authHandlers.PermissionsHandler(authService))
		authSession.POST("/password", authHandlers.ChangePasswordHandler(authService))
		authSession.GET("/2fa", authHandlers.TwoFactorStatusHandler(authService))
		authSession.POST("/2fa/enroll/begin", authHandlers.BeginTOTPEnrollmentHandler(authService))
		authSession.POST("/2fa/enroll/finish", authHandlers.FinishTOTPEnrollmentHandler(authService))
		authSession.POST("/2fa/recovery-codes", authHandlers.RegenerateRecoveryCodesHandler(authService))
		authSession.POST("/2fa/disable", authHandlers.DisableTwoFactorHandler(authService))
	}

	authManagement := api.Group("/auth")
	authManagement.Use(middleware.EnsureAuthenticated(authService))
	authManagement.Use(middleware.LimitRequestBody(authServicePkg.MaxRequestBodyBytes))
	authManagement.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))

	events := api.Group("/events")
	events.Use(middleware.AuthenticateSSE(authService))
	{
		events.GET("/stream", eventsHandlers.StreamSSE())
	}

	notifications := api.Group("/notifications")
	notifications.Use(middleware.EnsureAuthenticated(authService))
	notifications.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		notifications.GET("", notificationsHandlers.List(notificationService))
		notifications.GET("/count", notificationsHandlers.Count(notificationService))
		notifications.POST("/dismiss-all", notificationsHandlers.DismissAll(notificationService))
		notifications.POST("/:id/dismiss", notificationsHandlers.Dismiss(notificationService))
	}

	notificationSettings := api.Group("/notifications")
	notificationSettings.Use(middleware.EnsureAuthenticated(authService))
	notificationSettings.Use(middleware.LimitRequestBody(authServicePkg.MaxRequestBodyBytes))
	notificationSettings.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		notificationSettings.GET("/transports", notificationsHandlers.GetTransports(notificationService, authService))
		notificationSettings.POST("/transports", notificationsHandlers.CreateTransport(notificationService))
		notificationSettings.PUT("/transports/:id", notificationsHandlers.UpdateTransport(notificationService))
		notificationSettings.DELETE("/transports/:id", notificationsHandlers.DeleteTransport(notificationService))
		notificationSettings.POST("/transports/:id/test", notificationsHandlers.TestTransport(notificationService))
		notificationSettings.GET("/rules", notificationsHandlers.GetRules(notificationService))
		notificationSettings.POST("/rules/test", notificationsHandlers.TestRule(notificationService))
		notificationSettings.POST("/rules", notificationsHandlers.CreateRule(notificationService))
		notificationSettings.PUT("/rules", notificationsHandlers.UpdateRules(notificationService))
		notificationSettings.PUT("/rules/:id", notificationsHandlers.UpdateRule(notificationService))
		notificationSettings.DELETE("/rules/:id", notificationsHandlers.DeleteRule(notificationService))
		notificationSettings.POST("/rules/bulk-delete", notificationsHandlers.BulkDeleteRules(notificationService))
		notificationSettings.POST("/rules/bulk-update", notificationsHandlers.BulkUpdateRules(notificationService))
	}

	users := authManagement.Group("/users")
	{
		users.GET("", authHandlers.ListUsersHandler(authService))
		users.GET("/uid/next", authHandlers.GetNextUIDHandler(authService))
		users.GET("/capabilities", authHandlers.UserCapabilitiesHandler())
		users.GET("/importable", authHandlers.ListImportableUsersHandler(authService))
		users.POST("", authHandlers.CreateUserHandler(authService))
		users.POST("/import", authHandlers.ImportUserHandler(authService))
		users.POST("/pam", authHandlers.CreatePamUserHandler(authService))
		users.GET("/:userId/passkeys", authHandlers.ListUserPasskeysHandler(authService))
		users.DELETE("/:userId/passkeys/:credentialId", authHandlers.DeleteUserPasskeyHandler(authService))
		users.GET("/:userId/2fa", authHandlers.UserTwoFactorStatusHandler(authService))
		users.POST("/:userId/2fa/enroll/begin", authHandlers.BeginUserTOTPEnrollmentHandler(authService))
		users.POST("/:userId/2fa/enroll/finish", authHandlers.FinishUserTOTPEnrollmentHandler(authService))
		users.POST("/:userId/2fa/recovery-codes", authHandlers.RegenerateUserRecoveryCodesHandler(authService))
		users.POST("/:userId/2fa/unlock", authHandlers.UnlockUserSignInHandler(authService))
		users.DELETE("/:userId/2fa", authHandlers.ResetUserTwoFactorHandler(authService))
		users.DELETE("/:userId", authHandlers.DeleteUserHandler(authService))
		users.PUT("/:userId", authHandlers.EditUserHandler(authService))
	}

	groups := authManagement.Group("/groups")
	{
		groups.GET("", authHandlers.ListGroupsHandler(authService))
		groups.POST("", authHandlers.CreateGroupHandler(authService))
		groups.DELETE("/:groupId", authHandlers.DeleteGroupHandler(authService))
		groups.PUT("/:groupId/members", authHandlers.UpdateGroupMembersHandler(authService))
	}

	passkeys := authManagement.Group("/passkeys")
	{
		passkeys.POST("/register/begin", authHandlers.BeginPasskeyRegistrationHandler(authService))
		passkeys.POST("/register/finish", authHandlers.FinishPasskeyRegistrationHandler(authService))
	}

	authManagement.GET("/grants", authHandlers.ListGrantsHandler(authService))
	authManagement.POST("/grants", authHandlers.SetGrantHandler(authService))
	authManagement.DELETE("/grants", authHandlers.DeleteGrantHandler(authService))
	authManagement.GET("/roles", authHandlers.ListRolesHandler(authService))
	authManagement.PUT("/roles/:name", authHandlers.SetRoleHandler(authService))
	authManagement.DELETE("/roles/:name", authHandlers.DeleteRoleHandler(authService))
	authManagement.GET("/acl-groups", authHandlers.ListACLGroupsHandler(authService))
	authManagement.PUT("/acl-groups/:name", authHandlers.SetACLGroupHandler(authService))
	authManagement.DELETE("/acl-groups/:name", authHandlers.DeleteACLGroupHandler(authService))
	authManagement.GET("/realms", authHandlers.ListRealmsHandler(authService))
	authManagement.PUT("/realms/:name", authHandlers.SetRealmHandler(authService))
	authManagement.PATCH("/realms/:name", authHandlers.SetRealmStateHandler(authService))
	authManagement.DELETE("/realms/:name", authHandlers.DeleteRealmHandler(authService))
	authManagement.POST("/realms/discover", authHandlers.DiscoverRealmHandler(authService))
	authManagement.POST("/realms/:name/users", authHandlers.CreateRealmUserHandler(authService))

	leaderOnly := clusterHandlers.LeaderOnly(clusterService)

	migrationHandlers.RegisterCalls(clusterService, zeltaService, libvirtService, jailService, migrationService.Container, systemService)

	intraCluster := api.Group("/intra-cluster")
	intraCluster.Use(middleware.EnsureAuthenticated(authService))
	intraCluster.Use(middleware.RequireClusterScope())
	{
		intraCluster.POST("/raft/apply", clusterHandlers.ApplyProposalInternal(clusterService))
		intraCluster.POST("/leader/:name", middleware.LimitRequestBody(authServicePkg.MaxRequestBodyBytes), clusterHandlers.LeaderCallInternal(clusterService))
		intraCluster.POST("/node/:name", middleware.LimitRequestBody(authServicePkg.MaxRequestBodyBytes), clusterHandlers.NodeCallInternal(clusterService))
		intraCluster.POST("/stream/:name", clusterHandlers.NodeStreamInternal(clusterService))
	}

	// Members upgrading from an older Raft format ask each other every few
	// seconds while they wait, so it isn't audited.
	api.POST("/cluster/rebuild", middleware.LimitRequestBody(authServicePkg.MaxRequestBodyBytes), clusterHandlers.Rebuild(clusterService))
	clusterAdmission := api.Group("/cluster")
	clusterAdmission.Use(middleware.LimitRequestBody(authServicePkg.MaxRequestBodyBytes))
	clusterAdmission.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	clusterAdmission.POST("/accept-join", middleware.AuthenticateJoin(authService), clusterHandlers.AcceptJoin(clusterService))
	clusterAdmission.POST("/membership-status", clusterHandlers.MembershipStatus(clusterService))

	clusterLocal := api.Group("/cluster")
	clusterLocal.Use(middleware.EnsureAuthenticated(authService))
	clusterLocal.Use(middleware.RequireLocalSession())
	clusterLocal.Use(middleware.LimitRequestBody(authServicePkg.MaxRequestBodyBytes))
	clusterLocal.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		clusterLocal.POST("/join-key", clusterHandlers.GenerateJoinKey(clusterService))
		clusterLocal.GET("/join-status", clusterHandlers.GetJoinStatus(clusterService))
		clusterLocal.GET("/leave-status", clusterHandlers.GetLeaveStatus(clusterService))
		clusterLocal.POST("/leave/cancel", clusterHandlers.CancelLeave(clusterService))
		clusterLocal.POST("", clusterHandlers.CreateCluster(clusterService))
		clusterLocal.POST("/join", clusterHandlers.JoinCluster(clusterService))
		clusterLocal.DELETE("/reset-node", clusterHandlers.ResetRaftNode(clusterService))
		clusterLocal.DELETE("/reset-node/force", clusterHandlers.ForceResetRaftNode(clusterService))
		clusterLocal.POST("/remove-node", clusterHandlers.RemoveNode(clusterService))
		clusterLocal.POST("/remove-node/force", clusterHandlers.ForceRemoveNode(clusterService))
	}

	cluster := api.Group("/cluster")
	cluster.Use(middleware.EnsureAuthenticated(authService))
	cluster.Use(middleware.LimitRequestBody(authServicePkg.MaxRequestBodyBytes))
	cluster.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		cluster.GET("/nodes", clusterHandlers.Nodes(clusterService, authService))
		cluster.GET("/guest-ids/next", clusterHandlers.NextGuestID(clusterService))
		cluster.GET("/resources", clusterHandlers.Resources(clusterService, authService))

		cluster.GET("", clusterHandlers.GetCluster(clusterService))
	}

	clusterNotes := cluster.Group("/notes")
	{
		clusterNotes.GET("", clusterHandlers.Notes(clusterService))
		clusterNotes.POST("", clusterHandlers.CreateNote(clusterService))
		clusterNotes.PUT("/:id", clusterHandlers.UpdateNote(clusterService))
		clusterNotes.DELETE("/:id", clusterHandlers.DeleteNote(clusterService))
		clusterNotes.POST("/bulk-delete", clusterHandlers.BulkDeleteNotes(clusterService))
	}

	clusterBackups := cluster.Group("/backups")
	{
		targets := clusterBackups.Group("/targets")
		{
			targets.GET("", leaderOnly, clusterHandlers.BackupTargets(clusterService))
			targets.POST("", leaderOnly, clusterHandlers.CreateBackupTarget(clusterService, zeltaService))
			targets.PUT("/:id", leaderOnly, clusterHandlers.UpdateBackupTarget(clusterService, zeltaService))
			targets.DELETE("/:id", leaderOnly, clusterHandlers.DeleteBackupTarget(clusterService, zeltaService))
			targets.POST("/:id/validate", leaderOnly, clusterHandlers.ValidateBackupTarget(clusterService, zeltaService))
			targets.POST("/:id/host-key/reset", leaderOnly, clusterHandlers.ResetBackupTargetHostKey(clusterService))
			targets.GET("/:id/readiness", leaderOnly, clusterHandlers.BackupTargetReadiness(clusterService))
			targets.GET("/:id/datasets", clusterHandlers.BackupTargetDatasets(zeltaService))
			targets.GET("/:id/datasets/snapshots", clusterHandlers.BackupTargetDatasetSnapshots(zeltaService))
			targets.GET("/:id/running-jobs", leaderOnly, clusterHandlers.BackupTargetRunningJobIDs(clusterService))
			targets.POST("/:id/restore", clusterHandlers.RestoreBackupTargetDataset(clusterService, zeltaService))
		}

		jobs := clusterBackups.Group("/jobs")
		{
			jobs.GET("", leaderOnly, clusterHandlers.BackupJobs(clusterService))
			jobs.POST("", leaderOnly, clusterHandlers.CreateBackupJob(clusterService))
			jobs.PUT("/:id", leaderOnly, clusterHandlers.UpdateBackupJob(clusterService))
			jobs.DELETE("/:id", leaderOnly, clusterHandlers.DeleteBackupJob(clusterService))
			jobs.POST("/:id/run", clusterHandlers.RunBackupJobNow(clusterService, zeltaService))
			jobs.GET("/:id/snapshots", clusterHandlers.BackupJobSnapshots(clusterService, zeltaService))
			jobs.POST("/:id/restore", clusterHandlers.RestoreBackupJob(clusterService, zeltaService))
		}

		clusterBackups.GET("/events", clusterHandlers.BackupEvents(clusterService, zeltaService))
		clusterBackups.GET("/events/remote", clusterHandlers.BackupEventsRemote(clusterService, zeltaService))
		clusterBackups.GET("/events/:id", clusterHandlers.BackupEventByID(clusterService, zeltaService))
		clusterBackups.GET("/events/:id/progress", clusterHandlers.BackupEventProgressByID(clusterService, zeltaService))
	}

	clusterReplication := cluster.Group("/replication")
	{
		clusterReplication.GET("/policies", clusterHandlers.ReplicationPolicies(clusterService))
		clusterReplication.POST("/policies", leaderOnly, clusterHandlers.CreateReplicationPolicy(clusterService))
		clusterReplication.PUT("/policies/:id", leaderOnly, clusterHandlers.UpdateReplicationPolicy(clusterService, zeltaService))
		clusterReplication.DELETE("/policies/:id", leaderOnly, clusterHandlers.DeleteReplicationPolicy(clusterService, zeltaService))
		clusterReplication.POST("/policies/:id/run", clusterHandlers.RunReplicationPolicyNow(clusterService, zeltaService))
		clusterReplication.POST("/policies/:id/failover", leaderOnly, clusterHandlers.FailoverReplicationPolicy(clusterService, zeltaService))
		clusterReplication.POST("/policies/:id/claim", leaderOnly, clusterHandlers.ClaimReplicationPolicy(zeltaService))
		clusterReplication.POST("/policies/:id/force-delete", leaderOnly, clusterHandlers.ForceDeleteReplicationPolicy(zeltaService))
		clusterReplication.POST("/policies/:id/cancel-delete", leaderOnly, clusterHandlers.CancelReplicationPolicyDelete(zeltaService))
		clusterReplication.GET("/quarantine", clusterHandlers.ReplicationQuarantine(zeltaService))
		clusterReplication.POST("/quarantine/purge", clusterHandlers.PurgeReplicationQuarantine(zeltaService))
		clusterReplication.GET("/ha", clusterHandlers.ReplicationHA(clusterService))
		clusterReplication.POST("/ha/disarm", leaderOnly, clusterHandlers.DisarmReplicationHA(clusterService))
		clusterReplication.POST("/ha/arm", leaderOnly, clusterHandlers.ArmReplicationHA(clusterService))
		clusterReplication.PUT("/ha/shutdown-policy", leaderOnly, clusterHandlers.SetReplicationHAShutdownPolicy(clusterService))

		clusterReplication.GET("/events", clusterHandlers.ReplicationEvents(clusterService))
		clusterReplication.GET("/events/:id", clusterHandlers.ReplicationEventByID(clusterService))
		clusterReplication.GET("/events/:id/progress", clusterHandlers.ReplicationEventProgressByID(clusterService, zeltaService))
	}

	vnc := api.Group("/vnc")
	vnc.Use(middleware.EnsureAuthenticated(authService))
	vnc.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	vnc.GET("/:port", vncHandler.VNCProxyHandler(libvirtService, authService))

	tasks := api.Group("/tasks")
	tasks.Use(middleware.EnsureAuthenticated(authService))
	tasks.Use(middleware.RequestLoggerMiddleware(telemetryDB, authService))
	{
		lifecycleTasks := tasks.Group("/lifecycle")
		{
			lifecycleTasks.GET("/active", taskHandlers.ActiveLifecycleTasks(lifecycleService, authService))
			lifecycleTasks.GET("/active/:guestType/:guestId", taskHandlers.ActiveLifecycleTaskForGuest(lifecycleService, authService))
			lifecycleTasks.GET("/recent", taskHandlers.RecentLifecycleTasks(lifecycleService, authService))
			lifecycleTasks.GET("/:taskId", taskHandlers.LifecycleTask(lifecycleService, authService))
		}

		migrationTasks := tasks.Group("/migration")
		{
			migrationTasks.POST("/:taskId/cancel", migrationHandlers.CancelMigration(migrationService))
			migrationTasks.GET("/validate", migrationHandlers.ValidateMigration(migrationService))
		}
	}

	if proxyToVite {
		r.NoRoute(func(c *gin.Context) {
			ReverseProxy(c, "http://[::1]:5173")
		})
	} else {
		files, err := static.EmbedFolder(assets.SvelteKitFiles, "web-files")
		if err != nil {
			log.Fatalln("Initialization of embed folder failed:", err)
		}

		r.Use(func(c *gin.Context) {
			path := c.Request.URL.Path

			if strings.HasPrefix(path, "/_app/immutable/") {
				c.Header("Cache-Control", "public, max-age=31536000, immutable")
			}

			c.Next()
		})

		r.Use(static.Serve("/", files))

		r.NoRoute(func(c *gin.Context) {
			indexFile, err := assets.SvelteKitFiles.ReadFile("web-files/index.html")
			if err != nil {
				c.String(http.StatusInternalServerError, "Internal Server Error")
				return
			}

			c.Header("Cache-Control", "no-store")
			c.Data(http.StatusOK, "text/html; charset=utf-8", indexFile)
		})
	}
}
