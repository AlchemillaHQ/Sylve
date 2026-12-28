// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package repl

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/alchemillahq/sylve/internal/bootstrap"
	consoleprotocol "github.com/alchemillahq/sylve/internal/console"
	"github.com/alchemillahq/sylve/internal/logger"
	libvirt "github.com/alchemillahq/sylve/internal/services/libvirt"
)

type socketRequest = consoleprotocol.Request
type socketResponse = consoleprotocol.Response

type SocketServer struct {
	path string
	ln   net.Listener

	closeOnce sync.Once
}

func StartSocketServer(ctx *Context, socketPath string) (*SocketServer, error) {
	return startSocketServer(ctx, socketPath)
}

func startSocketServer(ctx *Context, socketPath string) (*SocketServer, error) {
	if err := prepareSocketPath(socketPath); err != nil {
		return nil, err
	}

	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("repl_socket_listen_failed: %w", err)
	}

	if err := os.Chmod(socketPath, 0600); err != nil {
		_ = ln.Close()
		_ = os.Remove(socketPath)
		return nil, fmt.Errorf("repl_socket_chmod_failed: %w", err)
	}

	server := &SocketServer{
		path: socketPath,
		ln:   ln,
	}

	go server.acceptLoop(ctx)
	return server, nil
}

func (s *SocketServer) Close() error {
	if s == nil {
		return nil
	}

	var closeErr error
	s.closeOnce.Do(func() {
		if s.ln != nil {
			closeErr = s.ln.Close()
		}
		if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			if closeErr == nil {
				closeErr = err
			}
		}
	})

	return closeErr
}

func (s *SocketServer) acceptLoop(ctx *Context) {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			logger.L.Warn().Err(err).Msg("repl_socket_accept_failed")
			continue
		}

		go handleSocketConn(ctx, conn)
	}
}

func handleSocketConn(ctx *Context, conn net.Conn) {
	defer conn.Close()

	dec := json.NewDecoder(conn)
	enc := json.NewEncoder(conn)

	for {
		var req socketRequest
		if err := dec.Decode(&req); err != nil {
			if errors.Is(err, io.EOF) {
				return
			}

			_ = enc.Encode(socketResponse{Error: "invalid_request"})
			return
		}

		reply := processSocketRequestReply(ctx, req)
		encodeErr := enc.Encode(reply.response)
		if reply.afterResponse != nil {
			reply.afterResponse()
		}
		if encodeErr != nil {
			return
		}

		if reply.response.Close {
			return
		}
	}
}

type socketReply struct {
	response      socketResponse
	afterResponse func()
}

func processSocketRequest(ctx *Context, req socketRequest) socketResponse {
	return processSocketRequestReply(ctx, req).response
}

func processSocketRequestReply(ctx *Context, req socketRequest) socketReply {
	if req.Operation != "" && typedSocketOperationRequiresMutation(req.Operation) && ctx != nil && ctx.Cluster != nil {
		admittedCtx, release, err := ctx.Cluster.EnterMutation(operationContext(ctx))
		if err != nil {
			return socketReply{response: socketResponse{Error: err.Error()}}
		}
		defer release()
		localCtx := *ctx
		localCtx.mutationContext = admittedCtx
		ctx = &localCtx
	}
	if req.Operation == consoleprotocol.OperationBootstrapApply {
		return processBootstrapApplySocketRequest(ctx, req.Payload)
	}
	return socketReply{response: processSocketRequestAdmitted(ctx, req)}
}

func processBootstrapApplySocketRequest(ctx *Context, payload json.RawMessage) socketReply {
	var request consoleprotocol.BootstrapApplyPayload
	if err := decodeOperationPayload(payload, &request); err != nil {
		return socketReply{response: socketResponse{Error: "invalid_bootstrap_apply_request: " + err.Error()}}
	}
	if ctx == nil || ctx.Bootstrap == nil {
		return socketReply{response: socketResponse{Error: "bootstrap_service_unavailable"}}
	}
	path := strings.TrimSpace(request.File)
	if path == "" || path == "default" {
		path = bootstrap.DefaultPath
	}
	report := ctx.Bootstrap.Apply(operationContext(ctx), path)
	reply := socketReply{response: socketResponse{Output: formatBootstrapReport(report, request.JSON)}}
	if report.Failed() {
		reply.response.Error = "bootstrap_apply_failed"
	}
	if report.RestartRequired {
		reply.afterResponse = ctx.RequestRestart
	}
	return reply
}

func formatBootstrapReport(report bootstrap.Report, jsonMode bool) string {
	if jsonMode {
		return mustJSON(report) + "\n"
	}
	var builder strings.Builder
	fmt.Fprintf(&builder, "Bootstrap: archived=%t restartRequired=%t failed=%t\n", report.Archived, report.RestartRequired, report.Failed())
	if report.DocumentError != "" {
		fmt.Fprintf(&builder, "  document error: %s\n", report.DocumentError)
	}
	if report.ArchiveError != "" {
		fmt.Fprintf(&builder, "  archive error: %s\n", report.ArchiveError)
	}
	if report.GeneralError != "" {
		fmt.Fprintf(&builder, "  general error: %s\n", report.GeneralError)
	}
	for _, item := range report.Items {
		label := strings.TrimSpace(item.Name)
		if label == "" {
			label = fmt.Sprintf("%s[%d]", item.Kind, item.Index)
		}
		if item.Message == "" {
			fmt.Fprintf(&builder, "  - %s: %s\n", label, item.Status)
		} else {
			fmt.Fprintf(&builder, "  - %s: %s (%s)\n", label, item.Status, item.Message)
		}
	}
	return builder.String()
}

func typedSocketOperationRequiresMutation(operation string) bool {
	switch operation {
	case consoleprotocol.OperationStatus,
		consoleprotocol.OperationContainerRead,
		consoleprotocol.OperationJailList,
		consoleprotocol.OperationJailGet,
		consoleprotocol.OperationJailNetworks,
		consoleprotocol.OperationBootstrapList,
		consoleprotocol.OperationVMList,
		consoleprotocol.OperationVMGet,
		consoleprotocol.OperationVMNetworks,
		consoleprotocol.OperationVMStorageList,
		consoleprotocol.OperationVMSnapshotList,
		consoleprotocol.OperationVMTemplateList,
		consoleprotocol.OperationVMTemplateGet,
		consoleprotocol.OperationVMQGAInfo,
		consoleprotocol.OperationSwitchList,
		consoleprotocol.OperationSwitchStatus,
		consoleprotocol.OperationObjectList,
		consoleprotocol.OperationDownloadList,
		consoleprotocol.OperationGuardBanList,
		consoleprotocol.OperationGuardUnban,
		consoleprotocol.OperationNoteList,
		consoleprotocol.OperationNoteGet,
		consoleprotocol.OperationTaskListActive,
		consoleprotocol.OperationTaskListRecent,
		consoleprotocol.OperationTaskGet,
		consoleprotocol.OperationDatacenterNoteList,
		consoleprotocol.OperationDatacenterNoteGet,
		consoleprotocol.OperationDatacenterClusterStatus,
		consoleprotocol.OperationDatacenterClusterMembers,
		consoleprotocol.OperationDatacenterClusterGuestIDsList,
		consoleprotocol.OperationDatacenterClusterReaddress,
		consoleprotocol.OperationHostStatus,
		consoleprotocol.OperationHostPreflight,
		consoleprotocol.OperationHostStart,
		consoleprotocol.OperationHostGet,
		consoleprotocol.OperationHostForceStop,
		consoleprotocol.OperationHostCancel,
		consoleprotocol.OperationHostResume,
		consoleprotocol.OperationHostStartGuests,
		consoleprotocol.OperationHostShutdownGuests,
		consoleprotocol.OperationHostInstallHook,
		consoleprotocol.OperationHostMaintenance,
		consoleprotocol.OperationReplicationStatus:
		return false
	default:
		return true
	}
}

func processSocketRequestAdmitted(ctx *Context, req socketRequest) socketResponse {
	if req.Operation != "" {
		switch req.Operation {
		case consoleprotocol.OperationContainerRead:
			return processContainerSocketRequest(ctx, req.Payload, false)
		case consoleprotocol.OperationContainerWrite:
			return processContainerSocketRequest(ctx, req.Payload, true)
		case consoleprotocol.OperationStatus:
			return processStatusSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationJailList:
			return processJailListSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationJailGet:
			return processJailGetSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationJailCreate:
			return processJailCreateSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationJailAction:
			return processJailActionSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationJailDelete:
			return processJailDeleteSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationJailNetworks:
			return processJailNetworksSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationJailRemoveNetwork:
			return processJailRemoveNetworkSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationBootstrapList:
			return processBootstrapListSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationBootstrapCreate:
			return processBootstrapCreateSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationBootstrapDelete:
			return processBootstrapDeleteSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMList:
			return processVMListSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMGet:
			return processVMGetSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMCreate:
			return processVMCreateSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMAction:
			return processVMActionSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMDelete:
			return processVMDeleteSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMPurge:
			return processVMPurgeSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMNetworks:
			return processVMNetworksSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMNetworkAttach:
			return processVMNetworkAttachSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMNetworkUpdate:
			return processVMNetworkUpdateSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMNetworkDetach:
			return processVMNetworkDetachSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMStorageList:
			return processVMStorageListSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMStorageAttach:
			return processVMStorageAttachSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMStorageUpdate:
			return processVMStorageUpdateSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMStorageDetach:
			return processVMStorageDetachSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMConfigCPU:
			return processVMConfigCPUSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMConfigName:
			return processVMConfigTextSocketRequest(ctx, req.Payload, "name", func(service *libvirt.Service, rid uint, value string) error {
				return updateVMNameAndBackupMetadata(ctx, service, rid, value)
			})
		case consoleprotocol.OperationVMConfigDescription:
			return processVMConfigTextSocketRequest(ctx, req.Payload, "description", func(service *libvirt.Service, rid uint, value string) error {
				return service.UpdateDescription(rid, value)
			})
		case consoleprotocol.OperationVMConfigMemory:
			return processVMConfigMemorySocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMConfigVNC:
			return processVMConfigVNCSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMConfigSerial:
			return processVMConfigBoolSocketRequest(ctx, req.Payload, "serial", func(service *libvirt.Service, rid uint, enabled bool) error {
				return service.ModifySerial(rid, enabled)
			})
		case consoleprotocol.OperationVMConfigPCI:
			return processVMConfigPCISocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMConfigAutostart:
			return processVMConfigAutostartSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMConfigClock:
			return processVMConfigClockSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMConfigShutdown:
			return processVMConfigShutdownSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMConfigBootROM:
			return processVMConfigBootROMSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMConfigCloudInit:
			return processVMConfigCloudInitSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMConfigBhyveOptions:
			return processVMConfigBhyveOptionsSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMConfigUnknownMSR:
			return processVMConfigBoolSocketRequest(ctx, req.Payload, "unknown-msr", func(service *libvirt.Service, rid uint, enabled bool) error {
				return service.ModifyIgnoreUMSRs(rid, enabled)
			})
		case consoleprotocol.OperationVMConfigQGA:
			return processVMConfigBoolSocketRequest(ctx, req.Payload, "qga", func(service *libvirt.Service, rid uint, enabled bool) error {
				return service.ModifyQemuGuestAgent(rid, enabled)
			})
		case consoleprotocol.OperationVMConfigWOL:
			return processVMConfigBoolSocketRequest(ctx, req.Payload, "wol", func(service *libvirt.Service, rid uint, enabled bool) error {
				return service.ModifyWakeOnLan(rid, enabled)
			})
		case consoleprotocol.OperationVMConfigTPM:
			return processVMConfigBoolSocketRequest(ctx, req.Payload, "tpm", func(service *libvirt.Service, rid uint, enabled bool) error {
				return service.ModifyTPMEmulation(rid, enabled)
			})
		case consoleprotocol.OperationVMAccessVNC:
			return processVMAccessVNCSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMAccessSerial:
			return processVMAccessSerialSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMSnapshotList:
			return processVMSnapshotListSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMSnapshotCreate:
			return processVMSnapshotCreateSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMSnapshotRollback:
			return processVMSnapshotRollbackSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMSnapshotDelete:
			return processVMSnapshotDeleteSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMTemplateList:
			return processVMTemplateListSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMTemplateGet:
			return processVMTemplateGetSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMTemplateConvert:
			return processVMTemplateConvertSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMTemplateCreate:
			return processVMTemplateCreateSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMTemplateDelete:
			return processVMTemplateDeleteSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMQGASend:
			return processVMQGASendSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationVMQGAInfo:
			return processVMQGAInfoSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationSwitchList:
			return processSwitchListSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationSwitchSync:
			return processSwitchSyncSocketRequest(ctx, req.Payload, true)
		case consoleprotocol.OperationSwitchStatus:
			return processSwitchSyncSocketRequest(ctx, req.Payload, false)
		case consoleprotocol.OperationSwitchCreate:
			return processSwitchCreateSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationSwitchDelete:
			return processSwitchDeleteSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationSwitchEdit:
			return processSwitchEditSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationObjectList:
			return processObjectListSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationObjectCreate:
			return processObjectCreateSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationObjectEdit:
			return processObjectEditSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationObjectDelete:
			return processObjectDeleteSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationDownloadList:
			return processDownloadListSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationDownloadStart:
			return processDownloadStartSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationDownloadDelete:
			return processDownloadDeleteSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationGuardBanList:
			return processGuardBanListSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationGuardUnban:
			return processGuardUnbanSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationNoteAdd:
			return processNoteAddSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationNoteList:
			return processNoteListSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationNoteGet:
			return processNoteGetSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationNoteDelete:
			return processNoteDeleteSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationTaskListActive:
			return processTaskActiveSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationTaskListRecent:
			return processTaskRecentSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationTaskGet:
			return processTaskGetSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationDatacenterNoteList:
			return processDatacenterNoteListSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationDatacenterNoteGet:
			return processDatacenterNoteGetSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationDatacenterNoteAdd:
			return processDatacenterNoteMutationSocketRequest(ctx, req.Payload, "create")
		case consoleprotocol.OperationDatacenterNoteUpdate:
			return processDatacenterNoteMutationSocketRequest(ctx, req.Payload, "update")
		case consoleprotocol.OperationDatacenterNoteDelete:
			return processDatacenterNoteMutationSocketRequest(ctx, req.Payload, "delete")
		case consoleprotocol.OperationDatacenterClusterStatus:
			return processDatacenterClusterStatusSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationDatacenterClusterMembers:
			return processDatacenterClusterMembersSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationDatacenterClusterGuestIDsList:
			return processDatacenterClusterGuestIDsListSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationDatacenterClusterGuestIDReclaim:
			return processDatacenterClusterGuestIDReclaimSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationDatacenterClusterReaddress:
			return processDatacenterClusterReaddressSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationDatacenterClusterRepairAddress:
			return processDatacenterClusterRepairAddressSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationHostStatus:
			return processHostStatusSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationHostPreflight:
			return processHostPreflightSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationHostStart:
			return processHostStartSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationHostGet, consoleprotocol.OperationHostForceStop, consoleprotocol.OperationHostCancel, consoleprotocol.OperationHostStartGuests:
			return processHostOperationSocketRequest(ctx, req.Payload, req.Operation)
		case consoleprotocol.OperationHostResume:
			return processHostResumeSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationReplicationStatus:
			return processReplicationStatusSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationReplicationClaim:
			return processReplicationClaimSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationReplicationForceDelete:
			return processReplicationForceDeleteSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationReplicationArm:
			return processReplicationHASocketRequest(ctx, req.Payload, true)
		case consoleprotocol.OperationReplicationDisarm:
			return processReplicationHASocketRequest(ctx, req.Payload, false)
		case consoleprotocol.OperationHostShutdownGuests:
			return processHostShutdownGuestsSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationHostInstallHook:
			return processHostInstallHookSocketRequest(ctx, req.Payload)
		case consoleprotocol.OperationHostMaintenance:
			return processHostMaintenanceSocketRequest(ctx, req.Payload)
		default:
			return socketResponse{Error: "unknown_operation"}
		}
	}

	if strings.TrimSpace(req.Command) == "" {
		return socketResponse{Error: "command_required"}
	}

	var localCtx Context
	if ctx != nil {
		localCtx = *ctx
	}

	var out bytes.Buffer
	localCtx.Out = &out
	localCtx.pendingSerialConsole = nil

	shouldContinue := ExecuteLine(&localCtx, req.Command)
	return socketResponse{
		Output:        out.String(),
		Close:         !shouldContinue,
		SerialConsole: localCtx.takeSerialConsole(),
	}
}

func decodeOperationPayload(payload json.RawMessage, target any) error {
	if len(payload) == 0 {
		return fmt.Errorf("payload_required")
	}

	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid_payload: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			return fmt.Errorf("invalid_payload: contains more than one JSON value")
		}
		return fmt.Errorf("invalid_payload: %w", err)
	}

	return nil
}

func operationSuccess(jsonMode bool, result any, text string) socketResponse {
	if jsonMode {
		return socketResponse{Output: mustJSON(result) + "\n"}
	}
	return socketResponse{Output: text + "\n"}
}

func TryAttachSocketConsole(socketPath, historyPath string) (bool, error) {
	return tryAttachSocketConsole(socketPath, historyPath)
}

func tryAttachSocketConsole(socketPath, historyPath string) (bool, error) {
	conn, err := net.Dial("unix", socketPath)
	if err != nil {
		if isSocketUnavailable(err) {
			return false, nil
		}
		return false, fmt.Errorf("repl_socket_connect_failed: %w", err)
	}
	defer conn.Close()

	if err := runRemoteConsoleTUI(conn, socketPath, historyPath); err != nil {
		return true, err
	}

	return true, nil
}

func prepareSocketPath(socketPath string) error {
	if strings.TrimSpace(socketPath) == "" {
		return fmt.Errorf("repl_socket_path_required")
	}

	directory := filepath.Dir(socketPath)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("repl_socket_dir_create_failed: %w", err)
	}
	if err := os.Chmod(directory, 0o700); err != nil {
		return fmt.Errorf("repl_socket_dir_chmod_failed: %w", err)
	}

	info, err := os.Lstat(socketPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("repl_socket_stat_failed: %w", err)
	}

	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("repl_socket_path_not_socket: %s", socketPath)
	}

	if err := os.Remove(socketPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("repl_socket_cleanup_failed: %w", err)
	}

	return nil
}

func isSocketUnavailable(err error) bool {
	if err == nil {
		return false
	}

	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}

	var opErr *net.OpError
	if errors.As(err, &opErr) {
		if errors.Is(opErr.Err, syscall.ENOENT) || errors.Is(opErr.Err, syscall.ECONNREFUSED) {
			return true
		}
	}

	return false
}
