package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestDeviceClassDefaultAndSet(t *testing.T) {
	s := openTemp(t)
	dev := enrollTestDevice(t, s, "code-class", "srv")
	got, err := s.GetDevice(dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.DeviceClass != DefaultDeviceClass {
		t.Fatalf("default class = %q, want %q", got.DeviceClass, DefaultDeviceClass)
	}
	if err := s.SetDeviceClass(dev.ID, DeviceClassServer); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetDevice(dev.ID)
	if got.DeviceClass != DeviceClassServer {
		t.Fatalf("class after set = %q", got.DeviceClass)
	}
	if err := s.SetDeviceClass(dev.ID, "router"); err != ErrInvalidDeviceClass {
		t.Fatalf("bogus class err = %v, want ErrInvalidDeviceClass", err)
	}
	if err := s.SetDeviceClass("missing", DeviceClassServer); err != ErrNotFound {
		t.Fatalf("missing device err = %v, want ErrNotFound", err)
	}
}

func TestStoredEventsRoundTripIdempotent(t *testing.T) {
	s := openTemp(t)
	dev := enrollTestDevice(t, s, "code-events", "srv")
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	ev := Event{ID: "ev-1", DeviceID: dev.ID, Type: "report_duplicate", At: at,
		Data: map[string]any{"seq": float64(3), "reason": "duplicate"}}
	created, err := s.RecordEvent(ev)
	if err != nil || !created {
		t.Fatalf("first record created=%v err=%v", created, err)
	}
	created, err = s.RecordEvent(ev)
	if err != nil || created {
		t.Fatalf("second record created=%v err=%v, want idempotent no-op", created, err)
	}
	list, err := s.ListStoredEvents(dev.ID, at.Add(-time.Hour), at.Add(time.Hour))
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if list[0].Data["reason"] != "duplicate" {
		t.Fatalf("data = %+v", list[0].Data)
	}
}

func TestMaintenanceWindowCRUD(t *testing.T) {
	s := openTemp(t)
	dev := enrollTestDevice(t, s, "code-maint", "srv")
	start := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	w := MaintenanceWindow{DeviceID: dev.ID, StartsAt: start,
		EndsAt: start.Add(2 * time.Hour), Timezone: "America/Sao_Paulo",
		Reason: "kernel upgrade"}
	id, err := s.CreateMaintenanceWindow(w)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.ListMaintenanceWindows(dev.ID)
	if err != nil || len(list) != 1 || list[0].ID != id || list[0].Reason != "kernel upgrade" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	bad := w
	bad.EndsAt = bad.StartsAt
	if _, err := s.CreateMaintenanceWindow(bad); err != ErrInvalidMaintenanceWindow {
		t.Fatalf("zero-length window err = %v", err)
	}
	bad = w
	bad.Timezone = "Mars/Olympus"
	if _, err := s.CreateMaintenanceWindow(bad); !errors.Is(err, ErrInvalidMaintenanceWindow) {
		t.Fatalf("bad timezone err = %v", err)
	}
	if err := s.DeleteMaintenanceWindow(id); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteMaintenanceWindow(id); err != ErrNotFound {
		t.Fatalf("second delete err = %v, want ErrNotFound", err)
	}
}

func TestStateSchemaReopenAddsColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	s := openPath(t, path)
	dev := enrollTestDevice(t, s, "code-reopen", "srv")
	if err := s.SetDeviceClass(dev.ID, DeviceClassAndroidEconomical); err != nil {
		t.Fatal(err)
	}
	// Simulate a pre-#8 database for the new artifacts.
	for _, q := range []string{
		`ALTER TABLE devices DROP COLUMN device_class`,
		`DROP TABLE device_events`,
		`DROP TABLE maintenance_windows`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2 := openPath(t, path)
	got, err := s2.GetDevice(dev.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Re-added with the migration default; the #8 assignment is gone
	// with the dropped column, which reopen proves idempotent DDL.
	if got.DeviceClass != DefaultDeviceClass {
		t.Fatalf("class after reopen = %q", got.DeviceClass)
	}
	if _, err := s2.ListStoredEvents(dev.ID, time.Now().Add(-time.Hour), time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("device_events missing after reopen: %v", err)
	}
}
