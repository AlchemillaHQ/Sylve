// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package repl

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	consoleprotocol "github.com/alchemillahq/sylve/internal/console"
	"github.com/alchemillahq/sylve/internal/db/models"
	guardModels "github.com/alchemillahq/sylve/internal/db/models/guard"
	clusterService "github.com/alchemillahq/sylve/internal/services/cluster"
	"github.com/alchemillahq/sylve/internal/services/guard"
	"github.com/alchemillahq/sylve/internal/testutil"
)

func TestGuardUnbanWorksWhileTheClusterIsFenced(t *testing.T) {
	db := testutil.NewSQLiteTestDB(t, &models.BasicSettings{}, &guardModels.GuardSettings{}, &guardModels.GuardProtection{}, &guardModels.GuardBan{})
	if err := db.Create(&models.BasicSettings{Services: []models.AvailableService{models.Guard}}).Error; err != nil {
		t.Fatal(err)
	}
	guardService := guard.NewService(db)
	if err := guardService.Rebuild(); err != nil {
		t.Fatal(err)
	}
	if _, err := guardService.CreateBan(guardModels.ProtectionSylve, "203.0.113.0/24", 0); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	fenced := clusterService.NewClusterService(testutil.NewSQLiteTestDB(t), nil, nil).(*clusterService.Service)
	ctx := &Context{Cluster: fenced, Guard: guardService, Out: &out}

	ExecuteLine(ctx, "guard bans")
	if !strings.Contains(out.String(), "203.0.113.0/24") {
		t.Fatalf("expected the ban to be listed: %q", out.String())
	}

	out.Reset()
	ExecuteLine(ctx, "guard unban 203.0.113.7")
	if !strings.Contains(out.String(), "Lifted 1 ban(s)") {
		t.Fatalf("expected the ban to be lifted: %q", out.String())
	}
	if _, banned := guardService.SignInBlocked("203.0.113.7"); banned {
		t.Fatal("the address is still refused")
	}

	out.Reset()
	ExecuteLine(ctx, "guard unban 203.0.113.7")
	if !strings.Contains(out.String(), "No ban covers that address.") {
		t.Fatalf("unexpected output: %q", out.String())
	}

	ban, err := guardService.CreateBan(guardModels.ProtectionSylve, "198.51.100.7", 0)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(consoleprotocol.GuardUnbanPayload{Target: strconv.FormatUint(uint64(ban.ID), 10), JSON: true})
	if err != nil {
		t.Fatal(err)
	}
	response := processSocketRequest(ctx, socketRequest{Operation: consoleprotocol.OperationGuardUnban, Payload: payload})
	var result guardUnbanResult
	if response.Error != "" || json.Unmarshal([]byte(response.Output), &result) != nil || result.Lifted != 1 {
		t.Fatalf("the direct CLI unban must work while the cluster is fenced: %+v", response)
	}
}
