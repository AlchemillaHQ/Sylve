// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package cmd

import (
	"context"
	"fmt"
	"time"

	consoleprotocol "github.com/alchemillahq/sylve/internal/console"
	"github.com/alchemillahq/sylve/pkg/utils/sysctl"
	"github.com/urfave/cli/v3"
)

const (
	hostShutdownGrace          = 15 * time.Second
	defaultInitShutdownTimeout = 120
	initShutdownHeadroom       = 30
)

var initShutdownTimeout = func() int {
	if value, err := sysctl.GetInt64("kern.init_shutdown_timeout"); err == nil && value > 0 {
		return int(value)
	}
	return defaultInitShutdownTimeout
}

func hostShutdownWait(budget int) time.Duration {
	if budget <= 0 {
		budget = max(initShutdownTimeout()-initShutdownHeadroom, 10)
	}
	return time.Duration(budget)*time.Second + hostShutdownGrace
}

func hostJSONFlag() cli.Flag {
	return &cli.BoolFlag{Name: "json", Usage: "output in JSON format"}
}

func hostIDFlags() []cli.Flag {
	return []cli.Flag{hostJSONFlag(), &cli.IntFlag{Name: "id", Usage: "power operation ID", Required: true}}
}

func hostStartCommand(name, action, usage string) *cli.Command {
	flags := []cli.Flag{
		hostJSONFlag(),
		&cli.BoolFlag{Name: "no-wait", Usage: "return as soon as the operation has started"},
	}
	switch action {
	case "reboot", "poweroff":
		flags = append(flags,
			&cli.BoolFlag{Name: "maintenance", Usage: "enter cluster maintenance first: move leadership away and hand protected guests to other nodes"},
			&cli.BoolFlag{Name: "exit-after-boot", Value: action == "reboot", Usage: "with --maintenance, leave maintenance once the host is back up (default on for reboot)"},
			&cli.StringFlag{Name: "reason", Usage: "with --maintenance, why; shown to other admins"},
		)
	case "maintenance":
		flags = append(flags, &cli.StringFlag{Name: "reason", Usage: "why, shown to other admins"})
	}
	return &cli.Command{
		Name:  name,
		Usage: usage,
		Flags: flags,
		Action: func(ctx context.Context, command *cli.Command) error {
			maintenance := command.Bool("maintenance")
			if !maintenance && action != "maintenance" && (command.IsSet("exit-after-boot") || command.String("reason") != "") {
				return fmt.Errorf("--exit-after-boot and --reason need --maintenance")
			}
			return executeConsoleOperation(ctx, command, consoleprotocol.OperationHostStart, consoleprotocol.HostStartPayload{
				Action:        action,
				Maintenance:   maintenance,
				ExitAfterBoot: maintenance && command.Bool("exit-after-boot"),
				Reason:        command.String("reason"),
				Wait:          !command.Bool("no-wait"),
				JSON:          command.Bool("json"),
			}, command.Bool("json"))
		},
	}
}

func hostOperationCommand(name, operation, usage string) *cli.Command {
	return &cli.Command{
		Name:  name,
		Usage: usage,
		Flags: hostIDFlags(),
		Action: func(ctx context.Context, command *cli.Command) error {
			id, err := commandPositiveUint(command, "id")
			if err != nil {
				return err
			}
			return executeConsoleOperation(ctx, command, operation, consoleprotocol.HostOperationPayload{
				ID:   id,
				JSON: command.Bool("json"),
			}, command.Bool("json"))
		},
	}
}

func newHostCommand() *cli.Command {
	return &cli.Command{
		Name:  "host",
		Usage: "Reboot or shut down this host after stopping its guests",
		Commands: []*cli.Command{
			{
				Name:  "status",
				Usage: "Show the running power operation and the console shutdown settings",
				Flags: []cli.Flag{hostJSONFlag()},
				Action: func(ctx context.Context, command *cli.Command) error {
					return executeConsoleOperation(ctx, command, consoleprotocol.OperationHostStatus, consoleprotocol.HostStatusPayload{
						JSON: command.Bool("json"),
					}, command.Bool("json"))
				},
			},
			{
				Name:  "preflight",
				Usage: "List the guests an action would stop, hand off or migrate, in order, and anything blocking it",
				Flags: []cli.Flag{
					hostJSONFlag(),
					&cli.StringFlag{Name: "action", Value: "reboot", Usage: "reboot, poweroff, drain or maintenance"},
					&cli.BoolFlag{Name: "maintenance", Usage: "plan a reboot or poweroff that enters cluster maintenance first"},
				},
				Action: func(ctx context.Context, command *cli.Command) error {
					return executeConsoleOperation(ctx, command, consoleprotocol.OperationHostPreflight, consoleprotocol.HostPreflightPayload{
						Action:      command.String("action"),
						Maintenance: command.Bool("maintenance"),
						JSON:        command.Bool("json"),
					}, command.Bool("json"))
				},
			},
			hostStartCommand("reboot", "reboot", "Stop every guest, then reboot the host"),
			hostStartCommand("poweroff", "poweroff", "Stop every guest, then power off the host"),
			hostStartCommand("drain", "drain", "Stop every guest without rebooting"),
			hostOperationCommand("get", consoleprotocol.OperationHostGet, "Show a power operation and its guests"),
			hostOperationCommand("force-stop", consoleprotocol.OperationHostForceStop, "Force-stop the guests a power operation is still waiting for"),
			hostOperationCommand("cancel", consoleprotocol.OperationHostCancel, "Cancel a power operation before its next group of guests"),
			hostOperationCommand("start-guests", consoleprotocol.OperationHostStartGuests, "Start the guests a finished power operation stopped"),
			{
				Name:  "resume",
				Usage: "Continue a power operation that couldn't stop a guest",
				Flags: append(hostIDFlags(), &cli.StringFlag{Name: "decision", Usage: "retry, skip or abort", Required: true}),
				Action: func(ctx context.Context, command *cli.Command) error {
					id, err := commandPositiveUint(command, "id")
					if err != nil {
						return err
					}
					return executeConsoleOperation(ctx, command, consoleprotocol.OperationHostResume, consoleprotocol.HostResumePayload{
						ID:       id,
						Decision: command.String("decision"),
						JSON:     command.Bool("json"),
					}, command.Bool("json"))
				},
			},
			{
				Name:  "shutdown-guests",
				Usage: "Stop every guest within a time budget; the rc.d script runs this when the host shuts down",
				Flags: []cli.Flag{
					hostJSONFlag(),
					&cli.IntFlag{Name: "budget", Value: 0, Usage: "seconds to spend before forcing the remaining guests off; 0 lets Sylve allow as long as the guests' own timeouts need"},
				},
				Action: func(ctx context.Context, command *cli.Command) error {
					budget := command.Int("budget")
					if budget < 0 {
						return fmt.Errorf("--budget can't be negative")
					}
					ctx, cancel := context.WithTimeout(ctx, hostShutdownWait(budget))
					defer cancel()
					return executeConsoleOperation(ctx, command, consoleprotocol.OperationHostShutdownGuests, consoleprotocol.HostShutdownGuestsPayload{
						BudgetSeconds: budget,
						JSON:          command.Bool("json"),
					}, command.Bool("json"))
				},
			},
			{
				Name:  "maintenance",
				Usage: "Put this node into cluster maintenance or take it out again",
				Commands: []*cli.Command{
					hostStartCommand("enter", "maintenance", "Mark this node as in maintenance, move cluster leadership away, hand protected guests to other nodes and stop the rest"),
					{
						Name:  "exit",
						Usage: "Take this node out of maintenance (guests set to start at boot that waited start now), or an offline node with --node",
						Flags: []cli.Flag{hostJSONFlag(), &cli.StringFlag{Name: "node", Usage: "hostname or ID of an offline node to take out of maintenance"}},
						Action: func(ctx context.Context, command *cli.Command) error {
							return executeConsoleOperation(ctx, command, consoleprotocol.OperationHostMaintenance, consoleprotocol.HostMaintenancePayload{
								Action: "exit",
								Node:   command.String("node"),
								JSON:   command.Bool("json"),
							}, command.Bool("json"))
						},
					},
				},
			},
			{
				Name:  "install-hook",
				Usage: "Replace the rc.d script with Sylve's, so shutting down from the shell stops guests first; the old script is saved in /var/backups",
				Flags: []cli.Flag{
					hostJSONFlag(),
					&cli.BoolFlag{Name: "dry-run", Usage: "show what would change without writing anything"},
				},
				Action: func(ctx context.Context, command *cli.Command) error {
					return executeConsoleOperation(ctx, command, consoleprotocol.OperationHostInstallHook, consoleprotocol.HostInstallHookPayload{
						DryRun: command.Bool("dry-run"),
						JSON:   command.Bool("json"),
					}, command.Bool("json"))
				},
			},
		},
	}
}
