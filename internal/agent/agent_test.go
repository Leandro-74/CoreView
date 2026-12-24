package agent

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"coreview/internal/collector"
	"coreview/internal/protocol"
	"coreview/internal/server"
	"coreview/internal/store"
)

func TestEnrollAndReportLoop(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "srv.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv, err := server.New(server.Config{Store: st, AdminToken: "test-admin-token-0123456789"})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	code := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if _, _, err := st.CreateEnrollment(protocol.HashSecret(code), time.Minute); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(t.TempDir(), "agent")
	client := NewClient(ts.URL)
	info, err := client.Enroll(context.Background(), dir, code, "test-device")
	if err != nil {
		t.Fatal(err)
	}
	if info.DeviceID == "" {
		t.Fatal("empty device id after enroll")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, client, dir, collector.New(), 1, nil)
	}()

	// Poll the store until the agent has delivered at least 2 reports.
	deadline := time.Now().Add(6 * time.Second)
	for {
		latest, err := st.LatestReport(info.DeviceID)
		if err == nil && latest.Report.Seq >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("agent did not deliver >=2 reports (latest err=%v)", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := <-done; err != nil {
		t.Fatalf("run returned error: %v", err)
	}
}
