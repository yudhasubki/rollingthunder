package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"rollingthunder/internal/db"
	"rollingthunder/pkg/database"
	dynamodbdriver "rollingthunder/pkg/database/dynamodb"
	mongodbdriver "rollingthunder/pkg/database/mongodb"
	redisdriver "rollingthunder/pkg/database/redis"
	"rollingthunder/pkg/mcpstore"
)

const (
	protocolVersion        = "2024-11-05"
	defaultApprovalTimeout = 120 * time.Second
)

type ServerOptions struct {
	ClientID        string
	Version         string
	ApprovalTimeout time.Duration
}

type Server struct {
	service         *db.Service
	store           *mcpstore.Store
	clientID        string
	version         string
	approvalTimeout time.Duration

	mu              sync.Mutex
	activeIDs       map[string]string // profileID -> connectionID
	activeProfileID string
}

func NewServer(service *db.Service, store *mcpstore.Store, opts ServerOptions) *Server {
	clientID := strings.TrimSpace(strings.ToLower(opts.ClientID))
	if clientID == "" {
		clientID = "default"
	}
	version := strings.TrimSpace(opts.Version)
	if version == "" {
		version = "0.5.2"
	}
	timeout := opts.ApprovalTimeout
	if timeout <= 0 {
		timeout = defaultApprovalTimeout
	}
	return &Server{
		service:         service,
		store:           store,
		clientID:        clientID,
		version:         version,
		approvalTimeout: timeout,
		activeIDs:       make(map[string]string),
	}
}

// RunCLI parses `rollingthunder mcp` flags and runs the stdio MCP server.
func RunCLI(args []string, version string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	clientID := fs.String("client-id", "default", "Logical AI client identifier (e.g. cursor, claude-code, antigravity)")
	approvalTimeoutSec := fs.Int("approval-timeout", 120, "Seconds to wait for human approval on write queries")
	if err := fs.Parse(args); err != nil {
		return err
	}

	store, err := mcpstore.OpenDefaultStore()
	if err != nil {
		return fmt.Errorf("open MCP governance store: %w", err)
	}
	defer store.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	svc := db.NewServiceWithDiagnosticsAndVersion(nil, version)
	svc.Start(ctx)
	defer svc.Shutdown(ctx)

	server := NewServer(svc, store, ServerOptions{
		ClientID:        *clientID,
		Version:         version,
		ApprovalTimeout: time.Duration(*approvalTimeoutSec) * time.Second,
	})
	return server.ServeStdio(ctx, os.Stdin, os.Stdout)
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  interface{}     `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolCallParams struct {
	Name      string                 `json:"name"`
	Arguments map[string]interface{} `json:"arguments"`
}

func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	// Allow large JSON-RPC requests (up to 4 MB).
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	encoder := json.NewEncoder(out)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = encoder.Encode(rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32700, Message: "parse error: " + err.Error()},
			})
			continue
		}

		// JSON-RPC notifications have no ID and expect no response.
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}

		resp := s.handleRequest(ctx, req)
		if err := encoder.Encode(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func (s *Server) handleRequest(ctx context.Context, req rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"protocolVersion": protocolVersion,
				"capabilities": map[string]interface{}{
					"tools": map[string]interface{}{},
				},
				"serverInfo": map[string]interface{}{
					"name":    "rollingthunder",
					"version": s.version,
				},
			},
		}
	case "ping":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]interface{}{},
		}
	case "tools/list":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"tools": toolDefinitions(),
			},
		}
	case "tools/call":
		var params toolCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "invalid tools/call params: " + err.Error()},
			}
		}
		result, isErr := s.callTool(ctx, params.Name, params.Arguments)
		payload, _ := json.MarshalIndent(result, "", "  ")
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]interface{}{
				"isError": isErr,
				"content": []map[string]interface{}{
					{
						"type": "text",
						"text": string(payload),
					},
				},
			},
		}
	default:
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("method %q not found", req.Method)},
		}
	}
}

func toolDefinitions() []map[string]interface{} {
	return []map[string]interface{}{
		{
			"name":        "list_connections",
			"description": "List saved Rolling Thunder database connection profiles allowed by MCP governance (passwords and SSH secrets are never returned).",
			"inputSchema": map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
		{
			"name":        "use_connection",
			"description": "Set the active default database connection profile for subsequent MCP tool calls in this session.",
			"inputSchema": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"profile": map[string]interface{}{"type": "string", "description": "Profile ID or exact profile name from list_connections"},
				},
				"required": []string{"profile"},
			},
		},
		{
			"name":        "get_active_context",
			"description": "Return the currently active default connection profile for this MCP session, if one has been selected via use_connection.",
			"inputSchema": map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
		{
			"name":        "list_namespaces",
			"description": "List schemas (PostgreSQL/Oracle/SQL Server), databases (MySQL/MongoDB/Redis), or AWS regions (DynamoDB) for a connection profile (or the active context).",
			"inputSchema": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"profile": map[string]interface{}{"type": "string", "description": "Optional profile ID or name; defaults to active context from use_connection"},
				},
			},
		},
		{
			"name":        "list_objects",
			"description": "List tables, views, Redis keyspaces, MongoDB collections, or DynamoDB tables in a namespace.",
			"inputSchema": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"profile":   map[string]interface{}{"type": "string", "description": "Optional profile ID or name; defaults to active context from use_connection"},
					"namespace": map[string]interface{}{"type": "string", "description": "Schema, database, or AWS region"},
					"search":    map[string]interface{}{"type": "string", "description": "Optional substring filter"},
				},
			},
		},
		{
			"name":        "describe_object",
			"description": "Inspect columns or fields, primary/foreign keys, indexes, and DDL/definition for a table, collection, or keyspace.",
			"inputSchema": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"profile":   map[string]interface{}{"type": "string", "description": "Optional profile ID or name; defaults to active context from use_connection"},
					"namespace": map[string]interface{}{"type": "string", "description": "Schema, database, or AWS region"},
					"name":      map[string]interface{}{"type": "string", "description": "Table, collection, or keyspace name"},
				},
				"required": []string{"name"},
			},
		},
		{
			"name":        "run_query",
			"description": "Execute a SQL query, Redis command, MongoDB command, or DynamoDB PartiQL query governed by Rolling Thunder policies and human-in-the-loop write approvals.",
			"inputSchema": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"profile": map[string]interface{}{"type": "string", "description": "Optional profile ID or name; defaults to active context from use_connection"},
					"query":   map[string]interface{}{"type": "string", "description": "SQL, Redis command, MongoDB command, or PartiQL statement"},
					"reason":  map[string]interface{}{"type": "string", "description": "Short explanation shown to the human reviewer if approval is required"},
				},
				"required": []string{"query"},
			},
		},
		{
			"name":        "explain_query",
			"description": "Build a non-destructive EXPLAIN execution plan for a SQL query.",
			"inputSchema": map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"profile": map[string]interface{}{"type": "string", "description": "Optional profile ID or name; defaults to active context from use_connection"},
					"query":   map[string]interface{}{"type": "string", "description": "SQL query to explain"},
				},
				"required": []string{"query"},
			},
		},
	}
}

func strArg(args map[string]interface{}, key string) string {
	if args == nil {
		return ""
	}
	v, ok := args[key]
	if !ok || v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func (s *Server) findProfile(ref string) (*db.SavedConnection, error) {
	resp := s.service.GetSavedConnections()
	if len(resp.Errors) > 0 {
		return nil, errors.New(resp.Errors[0].Detail)
	}
	ref = strings.TrimSpace(ref)
	for i := range resp.Data {
		p := resp.Data[i]
		if p.ID == ref || strings.EqualFold(p.Config.Name, ref) {
			copy := p
			return &copy, nil
		}
	}
	return nil, fmt.Errorf("connection profile %q not found", ref)
}

func (s *Server) ensureConnected(profile *db.SavedConnection) (string, error) {
	s.mu.Lock()
	if existing, ok := s.activeIDs[profile.ID]; ok {
		s.mu.Unlock()
		return existing, nil
	}
	s.mu.Unlock()

	res := s.service.ConnectSavedConnection(profile.ID, "")
	if len(res.Errors) > 0 || !res.Data.Connected {
		msg := "could not connect to database"
		if len(res.Errors) > 0 {
			msg = res.Errors[0].Detail
		}
		return "", errors.New(msg)
	}
	s.mu.Lock()
	s.activeIDs[profile.ID] = res.Data.ConnectionID
	s.mu.Unlock()
	return res.Data.ConnectionID, nil
}

func isWriteForDriver(driver, query string) bool {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case database.DriverRedis:
		for _, cmd := range redisdriver.SplitCommands(query) {
			if redisdriver.IsWriteCommand(cmd) {
				return true
			}
		}
		return false
	case database.DriverMongoDB:
		for _, cmd := range mongodbdriver.SplitCommands(query) {
			if mongodbdriver.IsWriteCommand(cmd) {
				return true
			}
		}
		return false
	case database.DriverDynamoDB:
		return dynamodbdriver.IsWriteStatement(query)
	default:
		return database.FindWriteStatement(query) != ""
	}
}

func (s *Server) callTool(ctx context.Context, name string, args map[string]interface{}) (interface{}, bool) {
	started := time.Now()
	client, err := s.store.ResolveOrRegisterClient(s.clientID)
	if err != nil {
		_ = s.store.RecordAudit(mcpstore.AuditEntry{
			ClientID:     s.clientID,
			ToolName:     name,
			Operation:    "meta",
			Outcome:      "denied",
			DurationMs:   time.Since(started).Milliseconds(),
			ErrorMessage: err.Error(),
		})
		return map[string]string{"error": err.Error()}, true
	}

	if name == "list_connections" {
		resp := s.service.GetSavedConnections()
		if len(resp.Errors) > 0 {
			return map[string]string{"error": resp.Errors[0].Detail}, true
		}
		s.mu.Lock()
		activeProfileID := s.activeProfileID
		s.mu.Unlock()

		items := make([]map[string]interface{}, 0, len(resp.Data))
		for _, p := range resp.Data {
			policy, maxRows := s.store.EffectivePolicy(p.ID, p.Config.Environment, client)
			if policy == mcpstore.PolicyDenied {
				continue
			}
			items = append(items, map[string]interface{}{
				"id":          p.ID,
				"name":        p.Config.Name,
				"driver":      p.Config.Driver,
				"environment": p.Config.Environment,
				"folder":      p.Config.Folder,
				"database":    p.Config.Db,
				"sshEnabled":  p.Config.SSHEnabled,
				"policy":      policy,
				"maxRows":     maxRows,
				"active":      p.ID == activeProfileID,
			})
		}
		_ = s.store.RecordAudit(mcpstore.AuditEntry{
			ClientID:   client.ID,
			ToolName:   name,
			Operation:  "meta",
			Outcome:    "allowed",
			DurationMs: time.Since(started).Milliseconds(),
			RowCount:   len(items),
		})
		return map[string]interface{}{"connections": items, "activeProfileId": activeProfileID}, false
	}

	if name == "get_active_context" {
		s.mu.Lock()
		activeID := s.activeProfileID
		s.mu.Unlock()
		if activeID == "" {
			return map[string]interface{}{"active": false}, false
		}
		profile, err := s.findProfile(activeID)
		if err != nil {
			s.mu.Lock()
			s.activeProfileID = ""
			s.mu.Unlock()
			return map[string]interface{}{"active": false}, false
		}
		policy, maxRows := s.store.EffectivePolicy(profile.ID, profile.Config.Environment, client)
		if policy == mcpstore.PolicyDenied {
			s.mu.Lock()
			s.activeProfileID = ""
			s.mu.Unlock()
			return map[string]interface{}{"active": false}, false
		}
		return map[string]interface{}{
			"active":      true,
			"id":          profile.ID,
			"name":        profile.Config.Name,
			"driver":      profile.Config.Driver,
			"environment": profile.Config.Environment,
			"folder":      profile.Config.Folder,
			"database":    profile.Config.Db,
			"policy":      policy,
			"maxRows":     maxRows,
		}, false
	}

	profileRef := strArg(args, "profile")
	if profileRef == "" && name != "use_connection" {
		s.mu.Lock()
		profileRef = s.activeProfileID
		s.mu.Unlock()
	}
	if profileRef == "" {
		return map[string]string{"error": "profile argument is required (or call use_connection first)"}, true
	}
	profile, err := s.findProfile(profileRef)
	if err != nil {
		return map[string]string{"error": err.Error()}, true
	}

	policy, maxRows := s.store.EffectivePolicy(profile.ID, profile.Config.Environment, client)
	if policy == mcpstore.PolicyDenied {
		msg := fmt.Sprintf("access to profile %q is denied by Rolling Thunder MCP Governance", profile.Config.Name)
		_ = s.store.RecordAudit(mcpstore.AuditEntry{
			ClientID:     client.ID,
			ProfileID:    profile.ID,
			ProfileName:  profile.Config.Name,
			Driver:       profile.Config.Driver,
			ToolName:     name,
			Operation:    "meta",
			Outcome:      "denied",
			DurationMs:   time.Since(started).Milliseconds(),
			ErrorMessage: msg,
		})
		return map[string]string{"error": msg}, true
	}

	if name == "use_connection" {
		s.mu.Lock()
		s.activeProfileID = profile.ID
		s.mu.Unlock()
		_ = s.store.RecordAudit(mcpstore.AuditEntry{
			ClientID:    client.ID,
			ProfileID:   profile.ID,
			ProfileName: profile.Config.Name,
			Driver:      profile.Config.Driver,
			ToolName:    name,
			Operation:   "meta",
			Outcome:     "allowed",
			DurationMs:  time.Since(started).Milliseconds(),
		})
		return map[string]interface{}{
			"active":      true,
			"id":          profile.ID,
			"name":        profile.Config.Name,
			"driver":      profile.Config.Driver,
			"environment": profile.Config.Environment,
			"folder":      profile.Config.Folder,
			"database":    profile.Config.Db,
			"policy":      policy,
			"maxRows":     maxRows,
		}, false
	}

	connID, err := s.ensureConnected(profile)
	if err != nil {
		_ = s.store.RecordAudit(mcpstore.AuditEntry{
			ClientID:     client.ID,
			ProfileID:    profile.ID,
			ProfileName:  profile.Config.Name,
			Driver:       profile.Config.Driver,
			ToolName:     name,
			Operation:    "meta",
			Outcome:      "error",
			DurationMs:   time.Since(started).Milliseconds(),
			ErrorMessage: err.Error(),
		})
		return map[string]string{"error": err.Error()}, true
	}

	switch name {
	case "list_namespaces":
		res := s.service.GetSchemas(connID)
		if len(res.Errors) > 0 {
			return map[string]string{"error": res.Errors[0].Detail}, true
		}
		_ = s.store.RecordAudit(mcpstore.AuditEntry{
			ClientID:    client.ID,
			ProfileID:   profile.ID,
			ProfileName: profile.Config.Name,
			Driver:      profile.Config.Driver,
			ToolName:    name,
			Operation:   "meta",
			Outcome:     "allowed",
			DurationMs:  time.Since(started).Milliseconds(),
			RowCount:    len(res.Data),
		})
		return map[string]interface{}{"namespaces": res.Data}, false

	case "list_objects":
		ns := strArg(args, "namespace")
		search := strArg(args, "search")
		res := s.service.GetDatabaseObjects(connID, database.ObjectFilter{Schema: ns, Search: search})
		if len(res.Errors) > 0 {
			// Fallback to GetCollections if ObjectDriver isn't supported.
			fallback := s.service.GetCollections(connID, []string{ns})
			if len(fallback.Errors) > 0 {
				return map[string]string{"error": fallback.Errors[0].Detail}, true
			}
			objs := make([]map[string]interface{}, 0, len(fallback.Data))
			for _, item := range fallback.Data {
				if search != "" && !strings.Contains(strings.ToLower(item), strings.ToLower(search)) {
					continue
				}
				objs = append(objs, map[string]interface{}{"name": item, "namespace": ns, "kind": "table"})
			}
			return map[string]interface{}{"objects": objs}, false
		}
		objs := make([]map[string]interface{}, 0, len(res.Data))
		for _, o := range res.Data {
			objs = append(objs, map[string]interface{}{
				"name":        o.Reference.Name,
				"displayName": o.DisplayName,
				"kind":        o.Reference.Kind,
				"namespace":   o.Reference.Schema,
				"description": o.Description,
			})
		}
		_ = s.store.RecordAudit(mcpstore.AuditEntry{
			ClientID:    client.ID,
			ProfileID:   profile.ID,
			ProfileName: profile.Config.Name,
			Driver:      profile.Config.Driver,
			ToolName:    name,
			Operation:   "meta",
			Outcome:     "allowed",
			DurationMs:  time.Since(started).Milliseconds(),
			RowCount:    len(objs),
		})
		return map[string]interface{}{"objects": objs}, false

	case "describe_object":
		ns := strArg(args, "namespace")
		objName := strArg(args, "name")
		if objName == "" {
			return map[string]string{"error": "name argument is required"}, true
		}
		table := database.Table{Schema: ns, Name: objName}
		cols := s.service.GetCollectionStructures(connID, table)
		indices := s.service.GetIndices(connID, table)
		ddl := s.service.GetTableDDL(connID, table)
		_ = s.store.RecordAudit(mcpstore.AuditEntry{
			ClientID:    client.ID,
			ProfileID:   profile.ID,
			ProfileName: profile.Config.Name,
			Driver:      profile.Config.Driver,
			ToolName:    name,
			Statement:   fmt.Sprintf("%s.%s", ns, objName),
			Operation:   "meta",
			Outcome:     "allowed",
			DurationMs:  time.Since(started).Milliseconds(),
			RowCount:    len(cols.Data),
		})
		return map[string]interface{}{
			"namespace": ns,
			"name":      objName,
			"columns":   cols.Data,
			"indexes":   indices.Data,
			"ddl":       ddl.Data,
		}, false

	case "explain_query":
		query := strArg(args, "query")
		if query == "" {
			return map[string]string{"error": "query argument is required"}, true
		}
		res := s.service.ExplainQuery(database.QueryRequest{
			ConnectionID: connID,
			Query:        query,
		})
		if len(res.Errors) > 0 {
			_ = s.store.RecordAudit(mcpstore.AuditEntry{
				ClientID:     client.ID,
				ProfileID:    profile.ID,
				ProfileName:  profile.Config.Name,
				Driver:       profile.Config.Driver,
				ToolName:     name,
				Statement:    query,
				Operation:    "read",
				Outcome:      "error",
				DurationMs:   time.Since(started).Milliseconds(),
				ErrorMessage: res.Errors[0].Detail,
			})
			return map[string]string{"error": res.Errors[0].Detail}, true
		}
		_ = s.store.RecordAudit(mcpstore.AuditEntry{
			ClientID:    client.ID,
			ProfileID:   profile.ID,
			ProfileName: profile.Config.Name,
			Driver:      profile.Config.Driver,
			ToolName:    name,
			Statement:   query,
			Operation:   "read",
			Outcome:     "allowed",
			DurationMs:  time.Since(started).Milliseconds(),
		})
		return res.Data, false

	case "run_query":
		query := strArg(args, "query")
		reason := strArg(args, "reason")
		if query == "" {
			return map[string]string{"error": "query argument is required"}, true
		}
		isWrite := isWriteForDriver(profile.Config.Driver, query)
		op := "read"
		outcome := "allowed"
		if isWrite {
			op = "write"
			switch policy {
			case mcpstore.PolicyReadOnly:
				msg := fmt.Sprintf("write operation blocked on %q (policy: read-only). Update the policy in Rolling Thunder -> AI MCP Governance to 'approval-for-writes' or 'read-write'.", profile.Config.Name)
				_ = s.store.RecordAudit(mcpstore.AuditEntry{
					ClientID:     client.ID,
					ProfileID:    profile.ID,
					ProfileName:  profile.Config.Name,
					Driver:       profile.Config.Driver,
					ToolName:     name,
					Statement:    query,
					Operation:    op,
					Outcome:      "denied",
					DurationMs:   time.Since(started).Milliseconds(),
					ErrorMessage: msg,
				})
				return map[string]string{"error": msg}, true
			case mcpstore.PolicyApprovalForWrites:
				approval, err := s.store.CreateApproval(mcpstore.ApprovalRequest{
					ClientID:    client.ID,
					ProfileID:   profile.ID,
					ProfileName: profile.Config.Name,
					Driver:      profile.Config.Driver,
					ToolName:    name,
					Statement:   query,
					Reason:      reason,
				})
				if err != nil {
					return map[string]string{"error": "failed to queue approval: " + err.Error()}, true
				}
				resolved, err := s.store.WaitForApproval(ctx, approval.ID, s.approvalTimeout)
				if err != nil {
					return map[string]string{"error": "approval wait failed: " + err.Error()}, true
				}
				if resolved.Status != mcpstore.ApprovalApproved {
					msg := fmt.Sprintf("write operation %s by human reviewer (%s)", resolved.Status, resolved.DecisionNote)
					_ = s.store.RecordAudit(mcpstore.AuditEntry{
						ClientID:     client.ID,
						ProfileID:    profile.ID,
						ProfileName:  profile.Config.Name,
						Driver:       profile.Config.Driver,
						ToolName:     name,
						Statement:    query,
						Operation:    op,
						Outcome:      "rejected",
						DurationMs:   time.Since(started).Milliseconds(),
						ErrorMessage: msg,
					})
					return map[string]string{"error": msg}, true
				}
				outcome = "approved"
			}
			// Temporarily unlock write access on this connection for the approved/allowed write.
			_ = s.service.SetConnectionWriteAccess(db.SetConnectionWriteAccessRequest{
				ConnectionID: connID,
				Enable:       true,
				Confirmation: profile.Config.Name,
			})
			defer func() {
				if strings.EqualFold(profile.Config.Environment, "production") || profile.Config.AccessMode == database.ConnectionAccessReadOnly {
					_ = s.service.SetConnectionWriteAccess(db.SetConnectionWriteAccessRequest{
						ConnectionID: connID,
						Enable:       false,
					})
				}
			}()
		}

		res := s.service.ExecuteQuery(database.QueryRequest{
			ConnectionID:            connID,
			Query:                   query,
			AllowUnfilteredMutation: outcome == "approved",
		})
		if len(res.Errors) > 0 {
			_ = s.store.RecordAudit(mcpstore.AuditEntry{
				ClientID:     client.ID,
				ProfileID:    profile.ID,
				ProfileName:  profile.Config.Name,
				Driver:       profile.Config.Driver,
				ToolName:     name,
				Statement:    query,
				Operation:    op,
				Outcome:      "error",
				DurationMs:   time.Since(started).Milliseconds(),
				ErrorMessage: res.Errors[0].Detail,
			})
			return map[string]string{"error": res.Errors[0].Detail}, true
		}

		rows := res.Data.Rows
		truncated := res.Data.Truncated
		if maxRows > 0 && len(rows) > maxRows {
			rows = rows[:maxRows]
			truncated = true
		}
		_ = s.store.RecordAudit(mcpstore.AuditEntry{
			ClientID:    client.ID,
			ProfileID:   profile.ID,
			ProfileName: profile.Config.Name,
			Driver:      profile.Config.Driver,
			ToolName:    name,
			Statement:   query,
			Operation:   op,
			Outcome:     outcome,
			DurationMs:  time.Since(started).Milliseconds(),
			RowCount:    len(rows),
		})
		return map[string]interface{}{
			"columns":   res.Data.Columns,
			"rows":      rows,
			"rowCount":  len(rows),
			"truncated": truncated,
		}, false

	default:
		return map[string]string{"error": fmt.Sprintf("unknown tool %q", name)}, true
	}
}
