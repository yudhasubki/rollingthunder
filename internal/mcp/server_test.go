package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rollingthunder/internal/db"
	"rollingthunder/pkg/database"
	"rollingthunder/pkg/mcpstore"
)

func TestMCPServerStdioProtocolAndPolicyEnforcement(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)

	store, err := mcpstore.OpenStore(filepath.Join(tmp, "mcp.db"))
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	defer store.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	svc := db.NewServiceWithDiagnosticsAndVersion(nil, "0.5.0")
	svc.Start(ctx)
	defer svc.Shutdown(ctx)

	// Create a real local SQLite saved connection so MCP exercises real query execution.
	sqlitePath := filepath.Join(tmp, "sample.db")
	saved := svc.SaveConnection(database.Config{
		Name:        "Local SQLite",
		Driver:      database.DriverSQLite,
		Db:          sqlitePath,
		Environment: database.ConnectionEnvironmentDevelopment,
		AccessMode:  database.ConnectionAccessReadWrite,
	})
	if len(saved.Errors) > 0 {
		t.Fatalf("SaveConnection() error = %+v", saved.Errors)
	}
	profileID := saved.Data.ID

	server := NewServer(svc, store, ServerOptions{
		ClientID:        "cursor",
		Version:         "0.5.0",
		ApprovalTimeout: 3 * time.Second,
	})

	runRPC := func(method string, params interface{}) rpcResponse {
		t.Helper()
		pBytes, _ := json.Marshal(params)
		reqLine, _ := json.Marshal(rpcRequest{
			JSONRPC: "2.0",
			ID:      json.RawMessage(`1`),
			Method:  method,
			Params:  pBytes,
		})
		var out bytes.Buffer
		if err := server.ServeStdio(ctx, bytes.NewReader(append(reqLine, '\n')), &out); err != nil {
			t.Fatalf("ServeStdio(%s) error = %v", method, err)
		}
		var resp rpcResponse
		if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &resp); err != nil {
			t.Fatalf("decode rpcResponse: %v (raw=%s)", err, out.String())
		}
		return resp
	}

	// 1. Initialize & tools/list
	initResp := runRPC("initialize", map[string]interface{}{})
	if initResp.Error != nil {
		t.Fatalf("initialize error = %+v", initResp.Error)
	}
	toolsResp := runRPC("tools/list", map[string]interface{}{})
	if toolsResp.Error != nil {
		t.Fatalf("tools/list error = %+v", toolsResp.Error)
	}

	// 2. list_connections returns our saved SQLite profile in default read-only mode
	listResp := runRPC("tools/call", toolCallParams{Name: "list_connections"})
	rawList, _ := json.Marshal(listResp.Result)
	if !strings.Contains(string(rawList), "Local SQLite") {
		t.Fatalf("expected Local SQLite in list_connections, got %s", string(rawList))
	}

	// 3. Write query is blocked by default read-only policy
	blockedResp := runRPC("tools/call", toolCallParams{
		Name: "run_query",
		Arguments: map[string]interface{}{
			"profile": "Local SQLite",
			"query":   "CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT)",
		},
	})
	rawBlocked, _ := json.Marshal(blockedResp.Result)
	if !strings.Contains(string(rawBlocked), "read-only") {
		t.Fatalf("expected read-only policy block, got %s", string(rawBlocked))
	}

	// 4. Switch to approval-for-writes -> approve asynchronously -> write succeeds!
	if _, err := store.SetPolicy(profileID, mcpstore.PolicyApprovalForWrites, 100); err != nil {
		t.Fatalf("SetPolicy() error = %v", err)
	}
	go func() {
		for i := 0; i < 30; i++ {
			pending, _ := store.ListApprovals(mcpstore.ApprovalPending, 10)
			if len(pending) > 0 {
				_, _ = store.ResolveApproval(pending[0].ID, true, "LGTM")
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()

	approvedResp := runRPC("tools/call", toolCallParams{
		Name: "run_query",
		Arguments: map[string]interface{}{
			"profile": "Local SQLite",
			"query":   "CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT)",
			"reason":  "Initialize test table",
		},
	})
	rawApproved, _ := json.Marshal(approvedResp.Result)
	if strings.Contains(string(rawApproved), `"isError":true`) {
		t.Fatalf("expected approved write to succeed, got %s", string(rawApproved))
	}

	// 5. Switch active context via use_connection, inspect via get_active_context, and run_query without profile arg
	useResp := runRPC("tools/call", toolCallParams{
		Name:      "use_connection",
		Arguments: map[string]interface{}{"profile": "Local SQLite"},
	})
	rawUse, _ := json.Marshal(useResp.Result)
	if strings.Contains(string(rawUse), `"isError":true`) || !strings.Contains(string(rawUse), "Local SQLite") {
		t.Fatalf("expected use_connection to activate Local SQLite, got %s", string(rawUse))
	}

	ctxResp := runRPC("tools/call", toolCallParams{Name: "get_active_context"})
	rawCtx, _ := json.Marshal(ctxResp.Result)
	if !strings.Contains(string(rawCtx), "Local SQLite") {
		t.Fatalf("expected get_active_context to return Local SQLite, got %s", string(rawCtx))
	}

	// Read query succeeds using active context (no explicit profile arg) & is logged in audit trail
	selectResp := runRPC("tools/call", toolCallParams{
		Name: "run_query",
		Arguments: map[string]interface{}{
			"query": "SELECT 42 AS answer",
		},
	})
	rawSelect, _ := json.Marshal(selectResp.Result)
	if !strings.Contains(string(rawSelect), "42") {
		t.Fatalf("expected SELECT 42 result via active context, got %s", string(rawSelect))
	}

	logs, err := store.ListAuditLogs(20, "cursor")
	if err != nil || len(logs) < 5 {
		t.Fatalf("expected >=5 audit entries, got %d (%v)", len(logs), err)
	}
}
