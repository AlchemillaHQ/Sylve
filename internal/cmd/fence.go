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

	"github.com/alchemillahq/sylve/internal/fencing"
	"github.com/urfave/cli/v3"
)

func newFenceHelperCommand() *cli.Command {
	return &cli.Command{
		Name:   "fence-helper",
		Hidden: true,
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "socket", Required: true},
			&cli.StringFlag{Name: "state", Required: true},
		},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			if cmd.String("socket") == "" || cmd.String("state") == "" {
				return fmt.Errorf("fence_helper_paths_required")
			}
			return fencing.RunHelper(ctx, cmd.String("socket"), cmd.String("state"))
		},
	}
}
