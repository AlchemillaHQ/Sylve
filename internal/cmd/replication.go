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

	consoleprotocol "github.com/alchemillahq/sylve/internal/console"
	"github.com/urfave/cli/v3"
)

func replicationPolicyFlags() []cli.Flag {
	return []cli.Flag{
		hostJSONFlag(),
		&cli.IntFlag{Name: "id", Usage: "replication policy ID (see sylve replication status)", Required: true},
	}
}

func newReplicationCommand() *cli.Command {
	return &cli.Command{
		Name:  "replication",
		Usage: "Inspect replication HA and recover policies whose owner node is lost",
		Commands: []*cli.Command{
			{
				Name:  "status",
				Usage: "Show the HA state, frozen nodes and every replication policy",
				Flags: []cli.Flag{hostJSONFlag()},
				Action: func(ctx context.Context, command *cli.Command) error {
					return executeConsoleOperation(ctx, command, consoleprotocol.OperationReplicationStatus, consoleprotocol.ReplicationStatusPayload{
						JSON: command.Bool("json"),
					}, command.Bool("json"))
				},
			},
			{
				Name:  "claim",
				Usage: "Move a policy to one of its targets when its owner is offline and cleared (fenced, verified stopped, or confirmed off)",
				Flags: append(replicationPolicyFlags(),
					&cli.StringFlag{Name: "target", Usage: "hostname or ID of the target to claim on (default: the most recent ready target)"},
					&cli.BoolFlag{Name: "start", Usage: "start the guest after the claim (default: as it was running on the old owner)"},
					&cli.BoolFlag{Name: "confirm-owner-off", Usage: "confirm the old owner is powered off; needed when it wasn't fenced or verified stopped"},
				),
				Action: func(ctx context.Context, command *cli.Command) error {
					id, err := commandPositiveUint(command, "id")
					if err != nil {
						return err
					}
					payload := consoleprotocol.ReplicationClaimPayload{
						PolicyID:        id,
						Target:          command.String("target"),
						ConfirmOwnerOff: command.Bool("confirm-owner-off"),
						JSON:            command.Bool("json"),
					}
					if command.IsSet("start") {
						start := command.Bool("start")
						payload.StartGuest = &start
					}
					return executeConsoleOperation(ctx, command, consoleprotocol.OperationReplicationClaim, payload, command.Bool("json"))
				},
			},
			{
				Name:  "force-delete",
				Usage: "Remove a policy whose owner node is lost; target replicas are quarantined, nothing is destroyed",
				Flags: append(replicationPolicyFlags(),
					&cli.StringFlag{Name: "reason", Usage: "why, shown to other admins"},
					&cli.BoolFlag{Name: "yes", Usage: "confirm the owner is lost and the policy should be removed without its cleanup"},
				),
				Action: func(ctx context.Context, command *cli.Command) error {
					id, err := commandPositiveUint(command, "id")
					if err != nil {
						return err
					}
					if !command.Bool("yes") {
						return fmt.Errorf("force delete skips the owner's cleanup; pass --yes to confirm the owner is lost")
					}
					return executeConsoleOperation(ctx, command, consoleprotocol.OperationReplicationForceDelete, consoleprotocol.ReplicationForceDeletePayload{
						PolicyID:         id,
						Reason:           command.String("reason"),
						ConfirmOwnerLost: true,
						JSON:             command.Bool("json"),
					}, command.Bool("json"))
				},
			},
			{
				Name:  "disarm",
				Usage: "Suspend fencing and automatic failover cluster-wide",
				Flags: []cli.Flag{
					hostJSONFlag(),
					&cli.StringFlag{Name: "mode", Value: "freeze", Usage: "freeze keeps everything as it is (guests still need a valid lease to start or stop); ignore lets each active node start and stop its guests without a lease"},
					&cli.StringFlag{Name: "reason", Usage: "why, shown to other admins"},
				},
				Action: func(ctx context.Context, command *cli.Command) error {
					return executeConsoleOperation(ctx, command, consoleprotocol.OperationReplicationDisarm, consoleprotocol.ReplicationHAPayload{
						Mode:   command.String("mode"),
						Reason: command.String("reason"),
						JSON:   command.Bool("json"),
					}, command.Bool("json"))
				},
			},
			{
				Name:  "arm",
				Usage: "Re-arm HA after a disarm",
				Flags: []cli.Flag{hostJSONFlag()},
				Action: func(ctx context.Context, command *cli.Command) error {
					return executeConsoleOperation(ctx, command, consoleprotocol.OperationReplicationArm, consoleprotocol.ReplicationHAPayload{
						JSON: command.Bool("json"),
					}, command.Bool("json"))
				},
			},
		},
	}
}
