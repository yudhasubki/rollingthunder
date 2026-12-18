package db

import (
	"context"
	"path/filepath"
	"testing"

	"rollingthunder/pkg/database"
)

func TestServiceTestConnectionSQLiteSuccessWithoutActiveSession(t *testing.T) {
	svc := NewService()
	svc.Start(context.Background())
	defer svc.Shutdown(context.Background())
	dbPath := filepath.Join(t.TempDir(), "probe.sqlite3")

	resp := svc.TestConnection(TestConnectionRequest{
		Driver: database.DriverSQLite,
		Config: database.Config{
			Driver: database.DriverSQLite,
			Db:     dbPath,
		},
	})
	if len(resp.Errors) > 0 {
		t.Fatalf("expected no errors, got %+v", resp.Errors)
	}
	if !resp.Data.Reachable {
		t.Fatalf("expected reachable=true, got %+v", resp.Data)
	}
	if resp.Data.LatencyMs < 0 {
		t.Fatalf("expected non-negative latency, got %d", resp.Data.LatencyMs)
	}
	if len(svc.GetActiveConnections().Data) != 0 {
		t.Fatalf("expected TestConnection not to register an active workspace session")
	}
}

func TestServiceTestConnectionRejectsUnsupportedDriver(t *testing.T) {
	svc := NewService()
	svc.Start(context.Background())
	defer svc.Shutdown(context.Background())

	resp := svc.TestConnection(TestConnectionRequest{
		Driver: "unknown-engine",
		Config: database.Config{
			Driver: "unknown-engine",
			Host:   "127.0.0.1",
		},
	})
	if len(resp.Errors) == 0 {
		t.Fatalf("expected error for unsupported driver, got %+v", resp.Data)
	}
}
