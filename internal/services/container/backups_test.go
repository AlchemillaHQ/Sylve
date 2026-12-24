// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package container

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	clusterModels "github.com/alchemillahq/sylve/internal/db/models/cluster"
	containerModels "github.com/alchemillahq/sylve/internal/db/models/container"
	containerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/container"
)

func TestBackupJobsFollowTheStackAndGuardItsMembers(t *testing.T) {
	service := newTestService(t)
	if err := service.DB.AutoMigrate(&clusterModels.BackupJob{}); err != nil {
		t.Fatal(err)
	}
	for _, record := range []containerModels.Container{
		{OCID: 301, Name: "web", Pool: "tank", Image: "busybox", Stack: "shop"},
		{OCID: 302, Name: "db", Pool: "tank", Image: "busybox", Stack: "shop"},
		{OCID: 303, Name: "solo", Pool: "tank", Image: "busybox"},
		{OCID: 304, Name: "other", Pool: "tank", Image: "busybox", Stack: "blog"},
	} {
		if err := service.DB.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := service.DB.Create(&clusterModels.BackupJob{ID: 1, Name: "shop", TargetID: 1, Mode: clusterModels.BackupJobModeContainer,
		SourceDataset: "tank/sylve/containers/301", Recursive: true, CronExpr: "0 * * * *", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}

	labels := make(chan string, 8)
	service.BackupLabelChanged = func(ocid uint, label string) error {
		labels <- fmt.Sprintf("%d=%s", ocid, label)
		return nil
	}
	if err := service.RenameStack(context.Background(), "shop", "Shop"); err != nil {
		t.Fatal(err)
	}
	got := []string{<-labels, <-labels}
	slices.Sort(got)
	if !slices.Equal(got, []string{"301=Shop", "302=Shop"}) {
		t.Fatalf("labels after the stack rename = %v", got)
	}
	title := "Solo"
	if err := service.UpdateOptions(context.Background(), 303, containerServiceInterfaces.OptionsRequest{Title: &title}); err != nil {
		t.Fatal(err)
	}
	if label := <-labels; label != "303=Solo" {
		t.Fatalf("label after the title change = %s", label)
	}
	if err := service.UpdateOptions(context.Background(), 304, containerServiceInterfaces.OptionsRequest{Title: &title}); err != nil {
		t.Fatal(err)
	}
	if err := service.UpdateOptions(context.Background(), 303, containerServiceInterfaces.OptionsRequest{Title: &title}); err != nil {
		t.Fatal(err)
	}
	select {
	case label := <-labels:
		t.Fatalf("unchanged labels were sent again: %s", label)
	case <-time.After(200 * time.Millisecond):
	}

	for ocid, blocked := range map[uint]bool{301: true, 302: true, 303: false, 304: false, 999: false} {
		err := service.requireNoBackupJobs(context.Background(), ocid)
		if blocked && !errors.Is(err, clusterModels.ErrGuestDeleteRequiresBackupJobsRemoved) {
			t.Fatalf("container %d: error = %v, want the backup job guard", ocid, err)
		}
		if !blocked && err != nil {
			t.Fatalf("container %d: unexpected error %v", ocid, err)
		}
	}
}
