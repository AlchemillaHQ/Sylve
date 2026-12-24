// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package repl

import (
	"encoding/json"
	"fmt"
	"strconv"

	consoleprotocol "github.com/alchemillahq/sylve/internal/console"
	guardModels "github.com/alchemillahq/sylve/internal/db/models/guard"
)

func handleGuard(ctx *Context, args []string) {
	jsonMode := hasJSONFlag(args)
	cleanArgs := dropJSONFlag(args)

	if len(cleanArgs) == 0 {
		printSubHelp(ctx, "guard", []cmdHelp{
			{"bans", "List the addresses Guard has banned"},
			{"unban <id|address>", "Lift a ban by ID, or every ban covering an address or network"},
		})
		return
	}

	subArgs := cleanArgs[1:]
	switch cleanArgs[0] {
	case "bans":
		if len(subArgs) != 0 {
			println(ctx, styledErrorf("Usage: guard bans"))
			return
		}
		bans, err := listGuardBans(ctx)
		if err != nil {
			printOperationError(ctx, jsonMode, "Error fetching bans", err)
			return
		}
		if jsonMode {
			println(ctx, mustJSON(bans))
			return
		}
		println(ctx, formatGuardBans(bans))

	case "unban":
		if len(subArgs) != 1 {
			println(ctx, styledErrorf("Usage: guard unban <id|address>"))
			return
		}
		lifted, err := liftGuardBans(ctx, subArgs[0])
		if err != nil {
			printOperationError(ctx, jsonMode, "Error lifting the ban", err)
			return
		}
		if jsonMode {
			println(ctx, mustJSON(guardUnbanResult{Lifted: lifted}))
			return
		}
		println(ctx, formatGuardUnban(lifted))

	default:
		println(ctx, styledErrorf("Unknown guard command: '%s'. Type 'guard' for help.", cleanArgs[0]))
	}
}

type guardUnbanResult struct {
	Lifted int `json:"lifted"`
}

func listGuardBans(ctx *Context) ([]guardModels.GuardBan, error) {
	if ctx == nil || ctx.Guard == nil {
		return nil, fmt.Errorf("guard_service_unavailable")
	}
	return ctx.Guard.ListBans()
}

func liftGuardBans(ctx *Context, target string) (int, error) {
	if ctx == nil || ctx.Guard == nil {
		return 0, fmt.Errorf("guard_service_unavailable")
	}
	if id, err := parsePositiveUint(target); err == nil {
		if err := ctx.Guard.DeleteBan(id); err != nil {
			return 0, err
		}
		return 1, nil
	}
	return ctx.Guard.UnbanAddress(target)
}

func formatGuardBans(bans []guardModels.GuardBan) string {
	if len(bans) == 0 {
		return "No bans."
	}
	headers := []string{"ID", "Protection", "Address", "Reason", "Until"}
	rows := make([][]string, 0, len(bans))
	for _, ban := range bans {
		until := "removed"
		if ban.ExpiresAt != nil {
			until = ban.ExpiresAt.Local().Format("2006-01-02 15:04")
		}
		rows = append(rows, []string{
			strconv.FormatUint(uint64(ban.ID), 10),
			ban.Protection,
			ban.Address,
			ban.Reason,
			until,
		})
	}
	return styledTable(headers, rows)
}

func formatGuardUnban(lifted int) string {
	if lifted == 0 {
		return "No ban covers that address."
	}
	return styledSuccessf("Lifted %d ban(s)", lifted)
}

func processGuardBanListSocketRequest(ctx *Context, payload json.RawMessage) socketResponse {
	var request consoleprotocol.GuardBanListPayload
	if err := decodeOperationPayload(payload, &request); err != nil {
		return socketResponse{Error: "invalid_guard_ban_list_request: " + err.Error()}
	}
	bans, err := listGuardBans(ctx)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	return operationSuccess(request.JSON, bans, formatGuardBans(bans))
}

func processGuardUnbanSocketRequest(ctx *Context, payload json.RawMessage) socketResponse {
	var request consoleprotocol.GuardUnbanPayload
	if err := decodeOperationPayload(payload, &request); err != nil {
		return socketResponse{Error: "invalid_guard_unban_request: " + err.Error()}
	}
	lifted, err := liftGuardBans(ctx, request.Target)
	if err != nil {
		return socketResponse{Error: err.Error()}
	}
	return operationSuccess(request.JSON, guardUnbanResult{Lifted: lifted}, formatGuardUnban(lifted))
}
