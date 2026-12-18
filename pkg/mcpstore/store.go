package mcpstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rollingthunder/pkg/application"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

const (
	PolicyDenied            = "denied"
	PolicyReadOnly          = "read-only"
	PolicyApprovalForWrites = "approval-for-writes"
	PolicyReadWrite         = "read-write"

	ApprovalPending  = "pending"
	ApprovalApproved = "approved"
	ApprovalRejected = "rejected"
	ApprovalExpired  = "expired"

	DefaultMaxRows = 200
)

type Client struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Enabled       bool   `json:"enabled"`
	DefaultPolicy string `json:"defaultPolicy"`
	CreatedAt     string `json:"createdAt"`
	LastSeenAt    string `json:"lastSeenAt"`
}

type ConnectionPolicy struct {
	ProfileID string `json:"profileId"`
	Policy    string `json:"policy"`
	MaxRows   int    `json:"maxRows"`
	UpdatedAt string `json:"updatedAt"`
}

type ApprovalRequest struct {
	ID           string `json:"id"`
	ClientID     string `json:"clientId"`
	ProfileID    string `json:"profileId"`
	ProfileName  string `json:"profileName"`
	Driver       string `json:"driver"`
	ToolName     string `json:"toolName"`
	Statement    string `json:"statement"`
	Reason       string `json:"reason"`
	Status       string `json:"status"`
	CreatedAt    string `json:"createdAt"`
	DecidedAt    string `json:"decidedAt"`
	DecisionNote string `json:"decisionNote"`
}

type AuditEntry struct {
	ID           int64  `json:"id"`
	Timestamp    string `json:"timestamp"`
	ClientID     string `json:"clientId"`
	ProfileID    string `json:"profileId"`
	ProfileName  string `json:"profileName"`
	Driver       string `json:"driver"`
	ToolName     string `json:"toolName"`
	Statement    string `json:"statement"`
	Operation    string `json:"operation"`
	Outcome      string `json:"outcome"`
	DurationMs   int64  `json:"durationMs"`
	RowCount     int    `json:"rowCount"`
	ErrorMessage string `json:"errorMessage"`
}

type Store struct {
	path string
	db   *sql.DB
}

func NormalizePolicy(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case PolicyDenied:
		return PolicyDenied
	case PolicyApprovalForWrites:
		return PolicyApprovalForWrites
	case PolicyReadWrite:
		return PolicyReadWrite
	default:
		return PolicyReadOnly
	}
}

func DefaultStorePath() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	appDir := filepath.Join(configDir, application.SettingsDirectoryName)
	if err := os.MkdirAll(appDir, 0o700); err != nil {
		return "", fmt.Errorf("create settings dir: %w", err)
	}
	return filepath.Join(appDir, "mcp.db"), nil
}

func OpenDefaultStore() (*Store, error) {
	path, err := DefaultStorePath()
	if err != nil {
		return nil, err
	}
	return OpenStore(path)
}

func OpenStore(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create mcp store directory: %w", err)
	}
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open mcp sqlite store: %w", err)
	}
	db.SetMaxOpenConns(1)

	store := &Store{path: path, db: db}
	if err := store.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	return store, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

func (s *Store) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS mcp_clients (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	default_policy TEXT NOT NULL DEFAULT 'read-only',
	created_at TEXT NOT NULL,
	last_seen_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS mcp_policies (
	profile_id TEXT PRIMARY KEY,
	policy TEXT NOT NULL DEFAULT 'read-only',
	max_rows INTEGER NOT NULL DEFAULT 200,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS mcp_approvals (
	id TEXT PRIMARY KEY,
	client_id TEXT NOT NULL,
	profile_id TEXT NOT NULL,
	profile_name TEXT NOT NULL,
	driver TEXT NOT NULL,
	tool_name TEXT NOT NULL,
	statement TEXT NOT NULL,
	reason TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending',
	created_at TEXT NOT NULL,
	decided_at TEXT NOT NULL DEFAULT '',
	decision_note TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_mcp_approvals_status ON mcp_approvals(status, created_at DESC);

CREATE TABLE IF NOT EXISTS mcp_audit_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	timestamp TEXT NOT NULL,
	client_id TEXT NOT NULL,
	profile_id TEXT NOT NULL DEFAULT '',
	profile_name TEXT NOT NULL DEFAULT '',
	driver TEXT NOT NULL DEFAULT '',
	tool_name TEXT NOT NULL,
	statement TEXT NOT NULL DEFAULT '',
	operation TEXT NOT NULL DEFAULT 'read',
	outcome TEXT NOT NULL,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	row_count INTEGER NOT NULL DEFAULT 0,
	error_message TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_mcp_audit_timestamp ON mcp_audit_logs(id DESC);
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate mcp store: %w", err)
	}
	return nil
}

func nowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func (s *Store) ListClients() ([]Client, error) {
	rows, err := s.db.Query(`
		SELECT id, name, enabled, default_policy, created_at, last_seen_at
		FROM mcp_clients
		ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	clients := make([]Client, 0)
	for rows.Next() {
		var c Client
		var enabled int
		if err := rows.Scan(&c.ID, &c.Name, &enabled, &c.DefaultPolicy, &c.CreatedAt, &c.LastSeenAt); err != nil {
			return nil, err
		}
		c.Enabled = enabled != 0
		clients = append(clients, c)
	}
	return clients, rows.Err()
}

func (s *Store) UpsertClient(client Client) (Client, error) {
	id := strings.TrimSpace(strings.ToLower(client.ID))
	if id == "" {
		return Client{}, errors.New("client ID is required")
	}
	name := strings.TrimSpace(client.Name)
	if name == "" {
		name = id
	}
	policy := NormalizePolicy(client.DefaultPolicy)
	now := nowRFC3339()
	enabledInt := 0
	if client.Enabled {
		enabledInt = 1
	}

	_, err := s.db.Exec(`
		INSERT INTO mcp_clients (id, name, enabled, default_policy, created_at, last_seen_at)
		VALUES (?, ?, ?, ?, ?, '')
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			enabled = excluded.enabled,
			default_policy = excluded.default_policy
	`, id, name, enabledInt, policy, now)
	if err != nil {
		return Client{}, err
	}
	return s.GetClient(id)
}

func (s *Store) GetClient(id string) (Client, error) {
	id = strings.TrimSpace(strings.ToLower(id))
	var c Client
	var enabled int
	err := s.db.QueryRow(`
		SELECT id, name, enabled, default_policy, created_at, last_seen_at
		FROM mcp_clients WHERE id = ?
	`, id).Scan(&c.ID, &c.Name, &enabled, &c.DefaultPolicy, &c.CreatedAt, &c.LastSeenAt)
	if err != nil {
		return Client{}, err
	}
	c.Enabled = enabled != 0
	return c, nil
}

func (s *Store) DeleteClient(id string) error {
	_, err := s.db.Exec(`DELETE FROM mcp_clients WHERE id = ?`, strings.TrimSpace(strings.ToLower(id)))
	return err
}

// ResolveOrRegisterClient verifies an MCP client identity and records last_seen_at.
// Unseen client IDs are registered safely as read-only so users can immediately see and govern them in the UI.
func (s *Store) ResolveOrRegisterClient(clientID string) (Client, error) {
	id := strings.TrimSpace(strings.ToLower(clientID))
	if id == "" {
		id = "default"
	}
	existing, err := s.GetClient(id)
	if errors.Is(err, sql.ErrNoRows) {
		created, createErr := s.UpsertClient(Client{
			ID:            id,
			Name:          id,
			Enabled:       true,
			DefaultPolicy: PolicyReadOnly,
		})
		if createErr != nil {
			return Client{}, createErr
		}
		existing = created
	} else if err != nil {
		return Client{}, err
	}

	if !existing.Enabled {
		return existing, fmt.Errorf("MCP client %q is disabled in Rolling Thunder MCP Governance", id)
	}
	_, _ = s.db.Exec(`UPDATE mcp_clients SET last_seen_at = ? WHERE id = ?`, nowRFC3339(), id)
	existing.LastSeenAt = nowRFC3339()
	return existing, nil
}

func (s *Store) ListPolicies() ([]ConnectionPolicy, error) {
	rows, err := s.db.Query(`
		SELECT profile_id, policy, max_rows, updated_at
		FROM mcp_policies
		ORDER BY profile_id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	policies := make([]ConnectionPolicy, 0)
	for rows.Next() {
		var p ConnectionPolicy
		if err := rows.Scan(&p.ProfileID, &p.Policy, &p.MaxRows, &p.UpdatedAt); err != nil {
			return nil, err
		}
		policies = append(policies, p)
	}
	return policies, rows.Err()
}

func (s *Store) SetPolicy(profileID, policy string, maxRows int) (ConnectionPolicy, error) {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return ConnectionPolicy{}, errors.New("profile ID is required")
	}
	normalized := NormalizePolicy(policy)
	if maxRows <= 0 {
		maxRows = DefaultMaxRows
	}
	if maxRows > 1000 {
		maxRows = 1000
	}
	now := nowRFC3339()
	_, err := s.db.Exec(`
		INSERT INTO mcp_policies (profile_id, policy, max_rows, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(profile_id) DO UPDATE SET
			policy = excluded.policy,
			max_rows = excluded.max_rows,
			updated_at = excluded.updated_at
	`, profileID, normalized, maxRows, now)
	if err != nil {
		return ConnectionPolicy{}, err
	}
	return ConnectionPolicy{
		ProfileID: profileID,
		Policy:    normalized,
		MaxRows:   maxRows,
		UpdatedAt: now,
	}, nil
}

func (s *Store) EffectivePolicy(profileID string, environment string, client Client) (string, int) {
	var policy string
	var maxRows int
	err := s.db.QueryRow(`SELECT policy, max_rows FROM mcp_policies WHERE profile_id = ?`, profileID).Scan(&policy, &maxRows)
	if err == nil {
		if maxRows <= 0 {
			maxRows = DefaultMaxRows
		}
		return NormalizePolicy(policy), maxRows
	}
	// Default policy: production is strictly read-only unless explicitly configured.
	if strings.EqualFold(strings.TrimSpace(environment), "production") {
		if client.DefaultPolicy == PolicyDenied {
			return PolicyDenied, DefaultMaxRows
		}
		return PolicyReadOnly, DefaultMaxRows
	}
	return NormalizePolicy(client.DefaultPolicy), DefaultMaxRows
}

func (s *Store) CreateApproval(req ApprovalRequest) (ApprovalRequest, error) {
	req.ID = uuid.NewString()
	req.Status = ApprovalPending
	req.CreatedAt = nowRFC3339()
	req.DecidedAt = ""
	_, err := s.db.Exec(`
		INSERT INTO mcp_approvals (
			id, client_id, profile_id, profile_name, driver, tool_name, statement, reason, status, created_at, decided_at, decision_note
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', '')
	`, req.ID, req.ClientID, req.ProfileID, req.ProfileName, req.Driver, req.ToolName, req.Statement, req.Reason, req.Status, req.CreatedAt)
	if err != nil {
		return ApprovalRequest{}, err
	}
	return req, nil
}

func (s *Store) GetApproval(id string) (ApprovalRequest, error) {
	var a ApprovalRequest
	err := s.db.QueryRow(`
		SELECT id, client_id, profile_id, profile_name, driver, tool_name, statement, reason, status, created_at, decided_at, decision_note
		FROM mcp_approvals WHERE id = ?
	`, id).Scan(
		&a.ID, &a.ClientID, &a.ProfileID, &a.ProfileName, &a.Driver,
		&a.ToolName, &a.Statement, &a.Reason, &a.Status, &a.CreatedAt, &a.DecidedAt, &a.DecisionNote,
	)
	return a, err
}

func (s *Store) ListApprovals(statusFilter string, limit int) ([]ApprovalRequest, error) {
	if limit <= 0 {
		limit = 50
	}
	var (
		rows *sql.Rows
		err  error
	)
	if strings.TrimSpace(statusFilter) != "" {
		rows, err = s.db.Query(`
			SELECT id, client_id, profile_id, profile_name, driver, tool_name, statement, reason, status, created_at, decided_at, decision_note
			FROM mcp_approvals
			WHERE status = ?
			ORDER BY created_at DESC
			LIMIT ?
		`, strings.TrimSpace(statusFilter), limit)
	} else {
		rows, err = s.db.Query(`
			SELECT id, client_id, profile_id, profile_name, driver, tool_name, statement, reason, status, created_at, decided_at, decision_note
			FROM mcp_approvals
			ORDER BY CASE WHEN status = 'pending' THEN 0 ELSE 1 END, created_at DESC
			LIMIT ?
		`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]ApprovalRequest, 0)
	for rows.Next() {
		var a ApprovalRequest
		if err := rows.Scan(
			&a.ID, &a.ClientID, &a.ProfileID, &a.ProfileName, &a.Driver,
			&a.ToolName, &a.Statement, &a.Reason, &a.Status, &a.CreatedAt, &a.DecidedAt, &a.DecisionNote,
		); err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

func (s *Store) ResolveApproval(id string, approve bool, note string) (ApprovalRequest, error) {
	status := ApprovalRejected
	if approve {
		status = ApprovalApproved
	}
	now := nowRFC3339()
	res, err := s.db.Exec(`
		UPDATE mcp_approvals
		SET status = ?, decided_at = ?, decision_note = ?
		WHERE id = ? AND status = 'pending'
	`, status, now, strings.TrimSpace(note), id)
	if err != nil {
		return ApprovalRequest{}, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return ApprovalRequest{}, errors.New("approval request is no longer pending")
	}
	return s.GetApproval(id)
}

// WaitForApproval polls SQLite until the human approves/rejects the request or the timeout expires.
func (s *Store) WaitForApproval(ctx context.Context, id string, timeout time.Duration) (ApprovalRequest, error) {
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()

	for {
		req, err := s.GetApproval(id)
		if err != nil {
			return ApprovalRequest{}, err
		}
		if req.Status != ApprovalPending {
			return req, nil
		}
		select {
		case <-waitCtx.Done():
			_, _ = s.db.Exec(
				`UPDATE mcp_approvals SET status = ?, decided_at = ?, decision_note = ? WHERE id = ? AND status = 'pending'`,
				ApprovalExpired, nowRFC3339(), "Approval timed out before a human responded", id,
			)
			req.Status = ApprovalExpired
			return req, nil
		case <-ticker.C:
		}
	}
}

func (s *Store) RecordAudit(entry AuditEntry) error {
	if entry.Timestamp == "" {
		entry.Timestamp = nowRFC3339()
	}
	if entry.Operation == "" {
		entry.Operation = "read"
	}
	_, err := s.db.Exec(`
		INSERT INTO mcp_audit_logs (
			timestamp, client_id, profile_id, profile_name, driver, tool_name, statement, operation, outcome, duration_ms, row_count, error_message
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, entry.Timestamp, entry.ClientID, entry.ProfileID, entry.ProfileName, entry.Driver, entry.ToolName, entry.Statement, entry.Operation, entry.Outcome, entry.DurationMs, entry.RowCount, entry.ErrorMessage)
	return err
}

func (s *Store) ListAuditLogs(limit int, clientFilter string) ([]AuditEntry, error) {
	if limit <= 0 {
		limit = 100
	}
	var (
		rows *sql.Rows
		err  error
	)
	if strings.TrimSpace(clientFilter) != "" {
		rows, err = s.db.Query(`
			SELECT id, timestamp, client_id, profile_id, profile_name, driver, tool_name, statement, operation, outcome, duration_ms, row_count, error_message
			FROM mcp_audit_logs
			WHERE client_id = ?
			ORDER BY id DESC
			LIMIT ?
		`, strings.TrimSpace(strings.ToLower(clientFilter)), limit)
	} else {
		rows, err = s.db.Query(`
			SELECT id, timestamp, client_id, profile_id, profile_name, driver, tool_name, statement, operation, outcome, duration_ms, row_count, error_message
			FROM mcp_audit_logs
			ORDER BY id DESC
			LIMIT ?
		`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := make([]AuditEntry, 0)
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(
			&e.ID, &e.Timestamp, &e.ClientID, &e.ProfileID, &e.ProfileName, &e.Driver,
			&e.ToolName, &e.Statement, &e.Operation, &e.Outcome, &e.DurationMs, &e.RowCount, &e.ErrorMessage,
		); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func (s *Store) ClearAuditLogs() error {
	_, err := s.db.Exec(`DELETE FROM mcp_audit_logs`)
	return err
}
