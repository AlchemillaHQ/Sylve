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
	"testing"

	"github.com/urfave/cli/v3"
)

func TestGuardUnbanNeedsExactlyOneTarget(t *testing.T) {
	for _, test := range []struct {
		args   []string
		target string
		ok     bool
	}{
		{[]string{"unban", "--id", "7"}, "7", true},
		{[]string{"unban", "--address", "203.0.113.7"}, "203.0.113.7", true},
		{[]string{"unban"}, "", false},
		{[]string{"unban", "--id", "7", "--address", "203.0.113.7"}, "", false},
		{[]string{"unban", "--id", "0"}, "", false},
	} {
		var target string
		var targetErr error
		command := newGuardCommand()
		for _, subcommand := range command.Commands {
			if subcommand.Name == "unban" {
				subcommand.Action = func(_ context.Context, command *cli.Command) error {
					target, targetErr = guardUnbanTarget(command)
					return nil
				}
			}
		}
		if err := command.Run(context.Background(), append([]string{"guard"}, test.args...)); err != nil {
			t.Fatalf("%v: %v", test.args, err)
		}
		if (targetErr == nil) != test.ok || target != test.target {
			t.Errorf("%v: got %q %v", test.args, target, targetErr)
		}
	}
}
