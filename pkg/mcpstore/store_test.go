package mcpstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestMCPStoreGovernanceAndApprovals(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "mcp.db"))
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer store.Close()

	client, err := store.ResolveOrRegisterClient("cursor")
	if err != nil || !client.Enabled || client.DefaultPolicy != PolicyReadOnly {
		t.Fatalf("ResolveOrRegisterClient() = %+v, %v", client, err)
	}

	// Production defaults to read-only even if client default policy is read-write.
	client.DefaultPolicy = PolicyReadWrite
	if pol, _ := store.EffectivePolicy("prod-1", "production", client); pol != PolicyReadOnly {
		t.Fatalf("expected production default policy read-only, got %q", pol)
	}

	// Explicit per-connection policy overrides default.
	if _, err := store.SetPolicy("prod-1", PolicyApprovalForWrites, 150); err != nil {
		t.Fatalf("SetPolicy() error = %v", err)
	}
	if pol, maxRows := store.EffectivePolicy("prod-1", "production", client); pol != PolicyApprovalForWrites || maxRows != 150 {
		t.Fatalf("EffectivePolicy() = %q, %d", pol, maxRows)
	}

	// Human-in-the-loop approval round-trip.
	req, err := store.CreateApproval(ApprovalRequest{
		ClientID:    "cursor",
		ProfileID:   "prod-1",
		ProfileName: "Production DB",
		Driver:      "postgres",
		ToolName:    "run_query",
		Statement:   "UPDATE users SET active = true WHERE id = 1",
		Reason:      "Write query requires human approval",
	})
	if err != nil {
		t.Fatalf("CreateApproval() error = %v", err)
	}

	go func() {
		time.Sleep(150 * time.Millisecond)
		_, _ = store.ResolveApproval(req.ID, true, "Reviewed by DBA")
	}()

	resolved, err := store.WaitForApproval(context.Background(), req.ID, 5*time.Second)
	if err != nil || resolved.Status != ApprovalApproved || resolved.DecisionNote != "Reviewed by DBA" {
		t.Fatalf("WaitForApproval() = %+v, %v", resolved, err)
	}

	// Disabling client blocks future access.
	client.Enabled = false
	if _, err := store.UpsertClient(client); err != nil {
		t.Fatalf("UpsertClient() error = %v", err)
	}
	if _, err := store.ResolveOrRegisterClient("cursor"); err == nil {
		t.Fatalf("expected disabled client to be rejected")
	}

	// Audit log persistence.
	if err := store.RecordAudit(AuditEntry{
		ClientID:    "cursor",
		ProfileID:   "prod-1",
		ProfileName: "Production DB",
		Driver:      "postgres",
		ToolName:    "run_query",
		Statement:   "SELECT 1",
		Operation:   "read",
		Outcome:     "allowed",
		DurationMs:  12,
		RowCount:    1,
	}); err != nil {
		t.Fatalf("RecordAudit() error = %v", err)
	}
	logs, err := store.ListAuditLogs(10, "cursor")
	if err != nil || len(logs) != 1 || logs[0].Outcome != "allowed" {
		t.Fatalf("ListAuditLogs() = %+v, %v", logs, err)
	}
}
