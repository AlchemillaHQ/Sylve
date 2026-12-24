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
	"strconv"

	consoleprotocol "github.com/alchemillahq/sylve/internal/console"
	"github.com/urfave/cli/v3"
)

func newGuardCommand() *cli.Command {
	jsonFlag := &cli.BoolFlag{
		Name:  "json",
		Usage: "output in JSON format",
	}

	return &cli.Command{
		Name:  "guard",
		Usage: "List and lift Guard's bans",
		Commands: []*cli.Command{
			{
				Name:  "bans",
				Usage: "List the addresses Guard has banned",
				Flags: []cli.Flag{jsonFlag},
				Action: func(ctx context.Context, command *cli.Command) error {
					return executeConsoleOperation(ctx, command, consoleprotocol.OperationGuardBanList, consoleprotocol.GuardBanListPayload{
						JSON: command.Bool("json"),
					}, command.Bool("json"))
				},
			},
			{
				Name:  "unban",
				Usage: "Lift a ban by ID, or every ban covering an address or network",
				Flags: []cli.Flag{
					jsonFlag,
					&cli.IntFlag{Name: "id", Usage: "Ban ID"},
					&cli.StringFlag{Name: "address", Usage: "Address or network whose bans are lifted"},
				},
				Action: func(ctx context.Context, command *cli.Command) error {
					target, err := guardUnbanTarget(command)
					if err != nil {
						return err
					}
					return executeConsoleOperation(ctx, command, consoleprotocol.OperationGuardUnban, consoleprotocol.GuardUnbanPayload{
						Target: target,
						JSON:   command.Bool("json"),
					}, command.Bool("json"))
				},
			},
		},
	}
}

func guardUnbanTarget(command *cli.Command) (string, error) {
	switch {
	case command.IsSet("id") == command.IsSet("address"):
		return "", fmt.Errorf("give exactly one of --id or --address")
	case command.IsSet("id"):
		id, err := commandPositiveUint(command, "id")
		if err != nil {
			return "", err
		}
		return strconv.FormatUint(uint64(id), 10), nil
	default:
		return command.String("address"), nil
	}
}
