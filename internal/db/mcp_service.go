package db

import (
	"os"

	"rollingthunder/pkg/mcpstore"
	"rollingthunder/pkg/response"
)

type MCPGovernanceState struct {
	BinaryPath   string                      `json:"binaryPath"`
	StorePath    string                      `json:"storePath"`
	Clients      []mcpstore.Client           `json:"clients"`
	Policies     []mcpstore.ConnectionPolicy `json:"policies"`
	Approvals    []mcpstore.ApprovalRequest  `json:"approvals"`
	PendingCount int                         `json:"pendingCount"`
	AuditLogs    []mcpstore.AuditEntry       `json:"auditLogs"`
}

func openMCPStore() (*mcpstore.Store, error) {
	return mcpstore.OpenDefaultStore()
}

func (s *Service) GetMCPGovernanceState() response.BaseResponse[MCPGovernanceState] {
	store, err := openMCPStore()
	if err != nil {
		return serviceError[MCPGovernanceState](err.Error())
	}
	defer store.Close()

	clients, err := store.ListClients()
	if err != nil {
		return serviceError[MCPGovernanceState](err.Error())
	}
	policies, err := store.ListPolicies()
	if err != nil {
		return serviceError[MCPGovernanceState](err.Error())
	}
	approvals, err := store.ListApprovals("", 50)
	if err != nil {
		return serviceError[MCPGovernanceState](err.Error())
	}
	auditLogs, err := store.ListAuditLogs(100, "")
	if err != nil {
		return serviceError[MCPGovernanceState](err.Error())
	}

	pendingCount := 0
	for _, a := range approvals {
		if a.Status == mcpstore.ApprovalPending {
			pendingCount++
		}
	}

	binaryPath, _ := os.Executable()
	if binaryPath == "" {
		binaryPath = "rollingthunder"
	}

	return response.BaseResponse[MCPGovernanceState]{
		Data: MCPGovernanceState{
			BinaryPath:   binaryPath,
			StorePath:    store.Path(),
			Clients:      clients,
			Policies:     policies,
			Approvals:    approvals,
			PendingCount: pendingCount,
			AuditLogs:    auditLogs,
		},
	}
}

func (s *Service) SaveMCPClient(client mcpstore.Client) response.BaseResponse[mcpstore.Client] {
	store, err := openMCPStore()
	if err != nil {
		return serviceError[mcpstore.Client](err.Error())
	}
	defer store.Close()

	saved, err := store.UpsertClient(client)
	if err != nil {
		return serviceError[mcpstore.Client](err.Error())
	}
	return response.BaseResponse[mcpstore.Client]{Data: saved}
}

func (s *Service) DeleteMCPClient(id string) response.BaseResponse[bool] {
	store, err := openMCPStore()
	if err != nil {
		return serviceError[bool](err.Error())
	}
	defer store.Close()

	if err := store.DeleteClient(id); err != nil {
		return serviceError[bool](err.Error())
	}
	return response.BaseResponse[bool]{Data: true}
}

func (s *Service) SetMCPConnectionPolicy(
	profileID string,
	policy string,
	maxRows int,
) response.BaseResponse[mcpstore.ConnectionPolicy] {
	store, err := openMCPStore()
	if err != nil {
		return serviceError[mcpstore.ConnectionPolicy](err.Error())
	}
	defer store.Close()

	saved, err := store.SetPolicy(profileID, policy, maxRows)
	if err != nil {
		return serviceError[mcpstore.ConnectionPolicy](err.Error())
	}
	return response.BaseResponse[mcpstore.ConnectionPolicy]{Data: saved}
}

func (s *Service) ResolveMCPApproval(
	id string,
	approve bool,
	note string,
) response.BaseResponse[mcpstore.ApprovalRequest] {
	store, err := openMCPStore()
	if err != nil {
		return serviceError[mcpstore.ApprovalRequest](err.Error())
	}
	defer store.Close()

	resolved, err := store.ResolveApproval(id, approve, note)
	if err != nil {
		return serviceError[mcpstore.ApprovalRequest](err.Error())
	}
	return response.BaseResponse[mcpstore.ApprovalRequest]{Data: resolved}
}

func (s *Service) ClearMCPAuditLogs() response.BaseResponse[bool] {
	store, err := openMCPStore()
	if err != nil {
		return serviceError[bool](err.Error())
	}
	defer store.Close()

	if err := store.ClearAuditLogs(); err != nil {
		return serviceError[bool](err.Error())
	}
	return response.BaseResponse[bool]{Data: true}
}
