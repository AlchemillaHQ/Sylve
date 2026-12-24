// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package lifecycle

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/db"
	taskModels "github.com/alchemillahq/sylve/internal/db/models/task"
	vmModels "github.com/alchemillahq/sylve/internal/db/models/vm"
	powerServiceInterfaces "github.com/alchemillahq/sylve/internal/interfaces/services/power"
	"github.com/rs/zerolog"
)

func drainingAdmission(action, source string) error {
	if source == taskModels.LifecycleTaskSourcePower {
		return nil
	}
	switch action {
	case "stop", "shutdown", "kill":
		return nil
	}
	return powerServiceInterfaces.ErrHostPowerOperationActive
}

func TestCreateTaskRefusedWhilePowerOperationDrains(t *testing.T) {
	s, _ := newLifecycleTestService(t)
	s.SetPowerAdmission(drainingAdmission)

	if _, _, err := s.createTask(context.Background(), taskModels.GuestTypeVM, 101, "start", taskModels.LifecycleTaskSourceUser, "tester", "", false); !errors.Is(err, powerServiceInterfaces.ErrHostPowerOperationActive) {
		t.Fatalf("start error = %v, want node_power_operation_active", err)
	}
	if _, _, err := s.createTask(context.Background(), taskModels.GuestTypeJail, 7, "migrate", taskModels.LifecycleTaskSourceUser, "tester", "", false); !errors.Is(err, powerServiceInterfaces.ErrHostPowerOperationActive) {
		t.Fatalf("migrate error = %v, want node_power_operation_active", err)
	}
	if _, _, err := s.createTask(context.Background(), taskModels.GuestTypeVM, 101, "shutdown", taskModels.LifecycleTaskSourceUser, "tester", "", false); err != nil {
		t.Fatalf("shutdown should stay allowed: %v", err)
	}
}

func TestExecuteTaskRefusesQueuedStartWhilePowerOperationDrains(t *testing.T) {
	s, dbConn := newLifecycleTestService(t)
	called := false
	s.vmActionFn = func(uint, string) error {
		called = true
		return nil
	}
	task, _, err := s.createTask(context.Background(), taskModels.GuestTypeVM, 101, "start", taskModels.LifecycleTaskSourceUser, "tester", "", false)
	if err != nil {
		t.Fatalf("create start task: %v", err)
	}

	s.SetPowerAdmission(drainingAdmission)
	if err := s.ExecuteTask(context.Background(), task.ID); err != nil {
		t.Fatalf("execute refused task: %v", err)
	}
	if called {
		t.Fatal("refused start task still reached the hypervisor")
	}
	var refused taskModels.GuestLifecycleTask
	if err := dbConn.First(&refused, task.ID).Error; err != nil {
		t.Fatal(err)
	}
	if refused.Status != taskModels.LifecycleTaskStatusFailed || refused.Message != powerServiceInterfaces.ErrHostPowerOperationActive.Error() {
		t.Fatalf("refused task = %s/%s, want failed/node_power_operation_active", refused.Status, refused.Message)
	}
}

func TestExternalTaskLifecycle(t *testing.T) {
	s, dbConn := newLifecycleTestService(t)
	s.SetPowerAdmission(drainingAdmission)

	id, err := s.BeginExternalTask(context.Background(), taskModels.GuestTypeVM, 101, "shutdown", taskModels.LifecycleTaskSourcePower, "alice")
	if err != nil || id == 0 {
		t.Fatalf("begin external task = %d, %v", id, err)
	}
	var task taskModels.GuestLifecycleTask
	if err := dbConn.First(&task, id).Error; err != nil {
		t.Fatal(err)
	}
	if task.Status != taskModels.LifecycleTaskStatusRunning || task.Source != taskModels.LifecycleTaskSourcePower || task.StartedAt == nil {
		t.Fatalf("external task = %+v, want running power task", task)
	}

	second, err := s.BeginExternalTask(context.Background(), taskModels.GuestTypeVM, 101, "shutdown", taskModels.LifecycleTaskSourcePower, "alice")
	if err != nil || second != 0 {
		t.Fatalf("second begin for the same guest = %d, %v; want 0, nil", second, err)
	}

	if err := s.FinishExternalTask(id, "forced_after_timeout", nil); err != nil {
		t.Fatal(err)
	}
	if err := dbConn.First(&task, id).Error; err != nil {
		t.Fatal(err)
	}
	if task.Status != taskModels.LifecycleTaskStatusSuccess || task.Message != "forced_after_timeout" || task.FinishedAt == nil {
		t.Fatalf("finished task = %+v", task)
	}

	failedID, err := s.BeginExternalTask(context.Background(), taskModels.GuestTypeJail, 7, "stop", taskModels.LifecycleTaskSourcePower, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FinishExternalTask(failedID, "", errors.New("jail_remove_failed")); err != nil {
		t.Fatal(err)
	}
	var failed taskModels.GuestLifecycleTask
	if err := dbConn.First(&failed, failedID).Error; err != nil {
		t.Fatal(err)
	}
	if failed.Status != taskModels.LifecycleTaskStatusFailed || failed.Error != "jail_remove_failed" || failed.Message != "failed" {
		t.Fatalf("failed task = %+v", failed)
	}
}

func TestWithTaskCreationLockedHoldsTaskCreation(t *testing.T) {
	s, _ := newLifecycleTestService(t)
	created := make(chan error, 1)
	err := s.WithTaskCreationLocked(func() error {
		go func() {
			_, _, err := s.createTask(context.Background(), taskModels.GuestTypeVM, 101, "start", taskModels.LifecycleTaskSourceUser, "tester", "", false)
			created <- err
		}()
		select {
		case err := <-created:
			t.Fatalf("task creation finished while the lock was held: %v", err)
		case <-time.After(100 * time.Millisecond):
		}
		s.SetPowerAdmission(drainingAdmission)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-created:
		if !errors.Is(err, powerServiceInterfaces.ErrHostPowerOperationActive) {
			t.Fatalf("creation after the lock = %v, want node_power_operation_active", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("task creation never resumed")
	}
}

func TestAutostartWaitsForMaintenanceExit(t *testing.T) {
	s, dbConn := newLifecycleTestService(t)
	if err := dbConn.Create(&vmModels.VM{RID: 100, Name: "vm1", StartAtBoot: true}).Error; err != nil {
		t.Fatal(err)
	}
	started := 0
	s.vmActionFn = func(uint, string) error {
		started++
		return nil
	}
	if err := s.ResumeDeferredAutostart(context.Background()); err != nil {
		t.Fatalf("resume with nothing deferred: %v", err)
	}

	s.SetPowerAdmission(func(action, source string) error {
		if action == "start" {
			return powerServiceInterfaces.ErrNodeInMaintenance
		}
		return nil
	})
	if err := s.runStartupAutostart(context.Background()); err != nil {
		t.Fatal(err)
	}
	var tasks int64
	if err := dbConn.Model(&taskModels.GuestLifecycleTask{}).Count(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	if started != 0 || tasks != 0 || !s.autostartDeferred.Load() {
		t.Fatalf("in maintenance: started=%d tasks=%d deferred=%v", started, tasks, s.autostartDeferred.Load())
	}

	s.SetPowerAdmission(drainingAdmission)
	s.autostartDeferred.Store(false)
	if err := s.runStartupAutostart(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.autostartDeferred.Load() {
		t.Fatal("a drain at startup marked autostart as waiting for a maintenance exit")
	}

	config := &internal.SylveConfig{Environment: internal.Development, DataPath: t.TempDir()}
	if err := db.SetupQueue(config, true, zerolog.New(io.Discard)); err != nil {
		t.Fatal(err)
	}
	s.autostartDeferred.Store(true)
	if err := s.ResumeDeferredAutostart(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.autostartDeferred.Load() {
		t.Fatal("autostart still marked as waiting after it was queued")
	}
}
