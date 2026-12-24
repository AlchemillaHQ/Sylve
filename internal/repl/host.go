// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package repl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	consoleprotocol "github.com/alchemillahq/sylve/internal/console"
	"github.com/alchemillahq/sylve/internal/db/models"
	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	"github.com/alchemillahq/sylve/internal/services/power"
)

const (
	hostConsoleRequester  = "console"
	hostShutdownRequester = "rc.shutdown"
	hostWaitPollInterval  = 500 * time.Millisecond
)

type HostPower interface {
	Status(context.Context) (power.Status, error)
	PreflightWith(context.Context, power.PreflightRequest) (power.Preflight, error)
	StartWith(context.Context, power.StartRequest) (power.Operation, error)
	Drain(context.Context, string) (power.Operation, error)
	Get(context.Context, uint) (power.Operation, error)
	ForceStop(uint) error
	Cancel(uint) error
	Resume(uint, string) error
	StartGuests(context.Context, uint, string, func(string, uint) bool) ([]power.StartedGuest, error)
	HostShutdown(context.Context, time.Duration, string) (power.Operation, error)
	RCScript(context.Context) power.RCScript
	InstallRCScript(context.Context) (power.RCScriptUpdate, error)
	ExitMaintenanceFor(context.Context, string, string, func(string) bool) error
}

func hostPower(ctx *Context) (HostPower, error) {
	if ctx == nil || ctx.Power == nil {
		return nil, errors.New("power_service_unavailable")
	}
	return ctx.Power, nil
}

func processHostStatusSocketRequest(ctx *Context, payload json.RawMessage) socketResponse {
	var request consoleprotocol.HostStatusPayload
	if err := decodeOperationPayload(payload, &request); err != nil {
		return socketResponse{Error: "invalid_host_status_request: " + err.Error()}
	}
	service, err := hostPower(ctx)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	status, err := service.Status(context.Background())
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	return operationSuccess(request.JSON, status, formatHostStatus(status, hostNodeNames(ctx)))
}

func processHostPreflightSocketRequest(ctx *Context, payload json.RawMessage) socketResponse {
	var request consoleprotocol.HostPreflightPayload
	if err := decodeOperationPayload(payload, &request); err != nil {
		return socketResponse{Error: "invalid_host_preflight_request: " + err.Error()}
	}
	service, err := hostPower(ctx)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	preflight, err := service.PreflightWith(context.Background(), power.PreflightRequest{Action: request.Action, Maintenance: request.Maintenance})
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	return operationSuccess(request.JSON, preflight, formatHostPreflight(preflight, hostNodeNames(ctx)))
}

func processHostStartSocketRequest(ctx *Context, payload json.RawMessage) socketResponse {
	var request consoleprotocol.HostStartPayload
	if err := decodeOperationPayload(payload, &request); err != nil {
		return socketResponse{Error: "invalid_host_start_request: " + err.Error()}
	}
	service, err := hostPower(ctx)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	var op power.Operation
	if request.Action == models.PowerActionDrain {
		op, err = service.Drain(context.Background(), hostConsoleRequester)
	} else {
		op, err = service.StartWith(context.Background(), power.StartRequest{
			Action: request.Action, Source: models.PowerSourceConsole, RequestedBy: hostConsoleRequester,
			Maintenance: request.Maintenance, ExitAfterBoot: request.ExitAfterBoot, Reason: request.Reason,
		})
	}
	var blocked *power.BlockedError
	if errors.As(err, &blocked) {
		if request.JSON {
			return socketResponse{Output: mustJSON(map[string]any{"error": blocked.Error(), "blockers": blocked.Blockers}) + "\n", Error: blocked.Error()}
		}
		return socketResponse{Output: formatHostBlockers(blocked.Blockers) + "\n", Error: blocked.Error()}
	}
	if err != nil {
		return socketResponse{Error: maintenanceErrorText(err)}
	}
	if request.Wait {
		if op, err = waitForHostOperation(service, op.ID); err != nil {
			return socketResponse{Error: err.Error()}
		}
	}
	return operationSuccess(request.JSON, op, formatHostOperation(op, hostNodeNames(ctx)))
}

func waitForHostOperation(service HostPower, id uint) (power.Operation, error) {
	for {
		op, err := service.Get(context.Background(), id)
		if err != nil {
			return op, err
		}
		if op.Active == nil || op.Status == models.PowerStatusNeedsAttention ||
			op.Phase == models.PowerPhaseHostCommand || op.Phase == models.PowerPhaseWaitingForHost {
			return op, nil
		}
		time.Sleep(hostWaitPollInterval)
	}
}

func processHostOperationSocketRequest(ctx *Context, payload json.RawMessage, operation string) socketResponse {
	var request consoleprotocol.HostOperationPayload
	if err := decodeOperationPayload(payload, &request); err != nil {
		return socketResponse{Error: "invalid_host_operation_request: " + err.Error()}
	}
	if request.ID == 0 {
		return socketResponse{Error: "invalid_power_operation_id"}
	}
	service, err := hostPower(ctx)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	switch operation {
	case consoleprotocol.OperationHostForceStop:
		err = service.ForceStop(request.ID)
	case consoleprotocol.OperationHostCancel:
		err = service.Cancel(request.ID)
	case consoleprotocol.OperationHostStartGuests:
		started, startErr := service.StartGuests(context.Background(), request.ID, hostConsoleRequester, nil)
		if startErr != nil {
			return socketResponse{Error: startErr.Error()}
		}
		return operationSuccess(request.JSON, started, formatStartedGuests(started))
	}
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	op, err := service.Get(context.Background(), request.ID)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	return operationSuccess(request.JSON, op, formatHostOperation(op, hostNodeNames(ctx)))
}

func processHostResumeSocketRequest(ctx *Context, payload json.RawMessage) socketResponse {
	var request consoleprotocol.HostResumePayload
	if err := decodeOperationPayload(payload, &request); err != nil {
		return socketResponse{Error: "invalid_host_resume_request: " + err.Error()}
	}
	service, err := hostPower(ctx)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	if err := service.Resume(request.ID, request.Decision); err != nil {
		return socketResponse{Error: err.Error()}
	}
	op, err := service.Get(context.Background(), request.ID)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	return operationSuccess(request.JSON, op, formatHostOperation(op, hostNodeNames(ctx)))
}

func processHostShutdownGuestsSocketRequest(ctx *Context, payload json.RawMessage) socketResponse {
	var request consoleprotocol.HostShutdownGuestsPayload
	if err := decodeOperationPayload(payload, &request); err != nil {
		return socketResponse{Error: "invalid_host_shutdown_guests_request: " + err.Error()}
	}
	service, err := hostPower(ctx)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	op, err := service.HostShutdown(context.Background(), time.Duration(max(request.BudgetSeconds, 0))*time.Second, hostShutdownRequester)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	return operationSuccess(request.JSON, op, formatHostOperation(op, hostNodeNames(ctx)))
}

func processHostInstallHookSocketRequest(ctx *Context, payload json.RawMessage) socketResponse {
	var request consoleprotocol.HostInstallHookPayload
	if err := decodeOperationPayload(payload, &request); err != nil {
		return socketResponse{Error: "invalid_host_install_hook_request: " + err.Error()}
	}
	service, err := hostPower(ctx)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	if request.DryRun {
		script := service.RCScript(context.Background())
		return operationSuccess(request.JSON, script, formatRCScript(script))
	}
	update, err := service.InstallRCScript(context.Background())
	switch {
	case errors.Is(err, power.ErrRCScriptPackage):
		return socketResponse{Error: err.Error() + ": " + update.Path + " belongs to the sylve package; upgrade the package instead"}
	case errors.Is(err, power.ErrRCScriptMissing):
		return socketResponse{Error: err.Error() + ": " + update.Path + " doesn't exist, so rc.d doesn't start Sylve here"}
	case err != nil:
		return socketResponse{Error: err.Error()}
	}
	if update.BackupPath == "" {
		return operationSuccess(request.JSON, update, update.Path+" already stops guests at host shutdown.")
	}
	return operationSuccess(request.JSON, update, fmt.Sprintf("Updated %s. The old script is saved at %s.", update.Path, update.BackupPath))
}

func rcScriptStateText(state string) string {
	switch state {
	case power.RCScriptCurrent:
		return "stops guests at host shutdown"
	case power.RCScriptMissing:
		return "none (rc.d doesn't start Sylve here)"
	case power.RCScriptPackage:
		return "old package version: upgrade the sylve package so shutdowns from the shell stop guests first"
	case power.RCScriptOutdated:
		return "old installer version: Sylve replaces it at startup, or run `sylve host install-hook`"
	case power.RCScriptModified:
		return "edited locally: run `sylve host install-hook` to replace it (the old one is saved first)"
	default:
		return "couldn't tell whether a package owns it"
	}
}

func formatRCScript(script power.RCScript) string {
	lines := []string{
		styledKeyValue("Path:", script.Path),
		styledKeyValue("State:", rcScriptStateText(script.State)),
	}
	if len(script.Diff) == 0 {
		return strings.Join(lines, "\n")
	}
	lines = append(lines, "", "Changes `sylve host install-hook` would make:")
	for _, line := range script.Diff {
		switch line.Op {
		case power.DiffAdd:
			lines = append(lines, "+ "+line.Text)
		case power.DiffRemove:
			lines = append(lines, "- "+line.Text)
		case power.DiffGap:
			lines = append(lines, fmt.Sprintf("  … %d unchanged lines", line.Count))
		default:
			lines = append(lines, "  "+line.Text)
		}
	}
	return strings.Join(lines, "\n")
}

func formatHostStatus(status power.Status, names map[string]string) string {
	supported := "yes"
	if !status.Supported {
		supported = "no (" + status.Reason + ")"
	}
	lines := []string{
		styledKeyValue("Power actions:", supported),
		styledKeyValue("Maintenance:", formatMaintenance(status.Maintenance)),
		styledKeyValue("rc.d script:", rcScriptStateText(status.Console.Script)),
	}
	if status.Active == nil {
		lines = append(lines, styledKeyValue("Active operation:", "none"))
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines, "\n") + "\n\n" + formatHostOperation(*status.Active, names)
}

func formatHostPreflight(preflight power.Preflight, names map[string]string) string {
	lines := []string{
		styledKeyValue("Action:", preflight.Action),
		styledKeyValue("Longest wait:", fmt.Sprintf("%ds", preflight.EstimatedSeconds)),
	}
	if preflight.Maintenance && preflight.Action != models.PowerActionMaintenance {
		lines = append(lines, styledKeyValue("Maintenance:", "entered first"))
	}
	if len(preflight.Blockers) > 0 {
		lines = append(lines, "", formatHostBlockers(preflight.Blockers))
	}
	for _, warning := range preflight.Warnings {
		lines = append(lines, styledKeyValue("Warning:", warning.Message))
	}
	if len(preflight.Guests) == 0 {
		return strings.Join(append(lines, "", "No guests are running."), "\n")
	}
	if !preflight.Maintenance {
		rows := make([][]string, 0, len(preflight.Guests))
		for _, guest := range preflight.Guests {
			rows = append(rows, []string{strconv.Itoa(guest.Step), guest.GuestType, strconv.FormatUint(uint64(guest.GuestID), 10), guest.Name, fmt.Sprintf("%ds", guest.TimeoutSec)})
		}
		return strings.Join(lines, "\n") + "\n\n" + styledTable([]string{"STEP", "GUEST", "ID", "NAME", "TIMEOUT"}, rows)
	}
	rows := make([][]string, 0, len(preflight.Guests))
	for _, guest := range preflight.Guests {
		step := strconv.Itoa(guest.Step)
		if guest.Step == 0 {
			step = "-"
		}
		rows = append(rows, []string{step, guest.GuestType, strconv.FormatUint(uint64(guest.GuestID), 10), guest.Name,
			hostGuestPlanText(guest.Plan, guest.Running, guest.TargetNodeID, names)})
	}
	return strings.Join(lines, "\n") + "\n\n" + styledTable([]string{"STEP", "GUEST", "ID", "NAME", "PLAN"}, rows)
}

func hostGuestPlanText(plan string, running bool, targetNodeID string, names map[string]string) string {
	switch plan {
	case models.PowerGuestPlanHandoff:
		return "hand off to " + hostNodeName(targetNodeID, names)
	case models.PowerGuestPlanMigrate:
		return "migrate to " + hostNodeName(targetNodeID, names)
	}
	if !running {
		return "stays here (stopped)"
	}
	return "stop"
}

func hostNodeName(nodeID string, names map[string]string) string {
	if name := names[nodeID]; name != "" {
		return name
	}
	return nodeID
}

func hostNodeNames(ctx *Context) map[string]string {
	names := map[string]string{}
	if ctx.Cluster == nil {
		return names
	}
	nodes, err := ctx.Cluster.Nodes()
	if err != nil {
		return names
	}
	for _, node := range nodes {
		names[strings.TrimSpace(node.NodeUUID)] = node.Hostname
	}
	return names
}

func formatHostBlockers(blockers []power.Blocker) string {
	lines := []string{"Not possible right now:"}
	for _, blocker := range blockers {
		lines = append(lines, "  - "+blocker.Message)
	}
	return strings.Join(lines, "\n")
}

func formatHostOperation(op power.Operation, names map[string]string) string {
	action := op.Action
	if op.Maintenance && op.Action != models.PowerActionMaintenance {
		action += " (maintenance)"
	}
	lines := []string{
		styledKeyValue("Operation:", fmt.Sprintf("#%d %s", op.ID, action)),
		styledKeyValue("Status:", op.Status),
		styledKeyValue("Phase:", op.Phase),
		styledKeyValue("Requested by:", fmt.Sprintf("%s (%s)", op.RequestedBy, op.Source)),
	}
	if op.Reason != "" {
		lines = append(lines, styledKeyValue("Reason:", op.Reason))
	}
	if op.Message != "" {
		lines = append(lines, styledKeyValue("Message:", op.Message))
	}
	if op.Error != "" {
		lines = append(lines, styledKeyValue("Error:", op.Error))
	}
	if len(op.Guests) == 0 {
		return strings.Join(lines, "\n")
	}
	rows := make([][]string, 0, len(op.Guests))
	for _, guest := range op.Guests {
		result := guest.Result
		if guest.Error != "" {
			result = guest.Error
		}
		row := []string{strconv.Itoa(guest.Step), guest.GuestType, strconv.FormatUint(uint64(guest.GuestID), 10), guest.Name}
		if op.Maintenance {
			row = append(row, hostGuestPlanText(guest.Plan, guest.WasRunning, guest.TargetNodeID, names))
		}
		rows = append(rows, append(row, guest.Status, result))
	}
	header := []string{"STEP", "GUEST", "ID", "NAME", "STATUS", "RESULT"}
	if op.Maintenance {
		header = []string{"STEP", "GUEST", "ID", "NAME", "PLAN", "STATUS", "RESULT"}
	}
	output := strings.Join(lines, "\n") + "\n\n" + styledTable(header, rows)
	if len(op.MoveBack) == 0 {
		return output
	}
	moved := make([][]string, 0, len(op.MoveBack))
	for _, guest := range op.MoveBack {
		how := "migrate it back"
		switch {
		case guest.Automatic:
			how = "comes back by itself"
		case guest.Kind == power.MoveBackFailover:
			how = "fail it over back"
		}
		moved = append(moved, []string{guest.GuestType, strconv.FormatUint(uint64(guest.GuestID), 10), guest.Name, hostNodeName(guest.CurrentNodeID, names), how})
	}
	return output + "\n\nStill on other nodes:\n" + styledTable([]string{"GUEST", "ID", "NAME", "ON", "MOVE BACK"}, moved)
}

func formatStartedGuests(started []power.StartedGuest) string {
	if len(started) == 0 {
		return "No guests to start."
	}
	rows := make([][]string, 0, len(started))
	for _, guest := range started {
		outcome := "queued"
		if guest.TaskID != 0 {
			outcome = fmt.Sprintf("queued (task %d)", guest.TaskID)
		}
		if guest.Error != "" {
			outcome = guest.Error
		}
		rows = append(rows, []string{guest.GuestType, strconv.FormatUint(uint64(guest.GuestID), 10), guest.Name, outcome})
	}
	return styledTable([]string{"GUEST", "ID", "NAME", "START"}, rows)
}

func processHostMaintenanceSocketRequest(ctx *Context, payload json.RawMessage) socketResponse {
	var request consoleprotocol.HostMaintenancePayload
	if err := decodeOperationPayload(payload, &request); err != nil {
		return socketResponse{Error: "invalid_host_maintenance_request: " + err.Error()}
	}
	service, err := hostPower(ctx)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	switch request.Action {
	case "exit":
		if err := service.ExitMaintenanceFor(context.Background(), request.Node, hostConsoleRequester, nil); err != nil {
			return socketResponse{Error: maintenanceErrorText(err)}
		}
		if request.Node != "" {
			return operationSuccess(request.JSON, map[string]any{"node": request.Node, "maintenance": false}, request.Node+" is out of maintenance.")
		}
		return operationSuccess(request.JSON, map[string]bool{"maintenance": false}, "This node is out of maintenance.")
	}
	return socketResponse{Error: "invalid_host_maintenance_action"}
}

func maintenanceErrorText(err error) string {
	switch {
	case errors.Is(err, clusterModels.ErrMaintenanceNeedsCluster):
		return err.Error() + ": maintenance is for cluster members"
	case strings.Contains(err.Error(), "cluster_protocol_outdated"):
		return err.Error() + ": upgrade Sylve on every node first"
	}
	return err.Error()
}

func formatMaintenance(entry *clusterModels.NodeMaintenance) string {
	if entry == nil {
		return "no"
	}
	text := fmt.Sprintf("%s since %s", entry.State, entry.RequestedAt.Local().Format("2006-01-02 15:04"))
	if entry.RequestedBy != "" {
		text += " by " + entry.RequestedBy
	}
	if entry.Reason != "" {
		text += ": " + entry.Reason
	}
	return text
}
