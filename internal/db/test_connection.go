package db

import (
	"time"

	"rollingthunder/pkg/database"
	"rollingthunder/pkg/response"
)

type TestConnectionRequest struct {
	ProfileID string          `json:"profileId,omitempty"`
	Driver    string          `json:"driver"`
	Config    database.Config `json:"config"`
	AttemptID string          `json:"attemptId,omitempty"`
}

type TestConnectionResponse struct {
	Reachable bool   `json:"reachable"`
	LatencyMs int64  `json:"latencyMs"`
	Engine    string `json:"engine,omitempty"`
	Version   string `json:"version,omitempty"`
}

// TestConnection verifies reachability, credentials, TLS, and optional SSH tunnel
// without mutating saved profiles or adding an active workspace session.
func (s *Service) TestConnection(req TestConnectionRequest) response.BaseResponse[TestConnectionResponse] {
	config := req.Config
	if req.ProfileID != "" {
		connections, err := s.loadSavedConnections()
		if err != nil {
			return connectionStorageError[TestConnectionResponse](
				"Could not load saved connection",
				err,
			)
		}
		var profile *SavedConnection
		for index := range connections {
			if connections[index].ID == req.ProfileID {
				profile = &connections[index]
				break
			}
		}
		if profile == nil {
			return serviceErrorWithCode[TestConnectionResponse](
				404,
				errorCodeInvalidRequest,
				"Connection profile not found",
				"The saved profile no longer exists.",
				"Refresh saved connections and try again.",
			)
		}
		if config.Driver == "" {
			config.Driver = profile.Config.Driver
		}
		config, err = s.hydrateProfileCredentials(*profile, config)
		if err != nil {
			return connectionStorageError[TestConnectionResponse](
				"Could not unlock connection credentials",
				err,
			)
		}
	}

	config = database.NormalizeConfigMetadata(config)
	driverName := req.Driver
	if driverName == "" {
		driverName = config.Driver
	}
	if driverName == "" {
		driverName = database.DriverPostgres
	}
	config.Driver = driverName

	if err := config.ValidateSafety(); err != nil {
		return serviceErrorWithCode[TestConnectionResponse](
			400,
			errorCodeInvalidRequest,
			"Invalid connection settings",
			err.Error(),
			"Review the connection settings and try again.",
		)
	}

	attempt, err := s.startConnectionAttempt(req.AttemptID)
	if err != nil {
		return serviceErrorWithCode[TestConnectionResponse](
			400,
			errorCodeInvalidRequest,
			"Invalid connection request",
			err.Error(),
			"Check the connection settings and try again.",
		)
	}
	defer s.finishConnectionAttempt(attempt)

	effectiveConfig := config
	var tunnel connectionTunnel
	if config.SSHEnabled {
		tunnel, err = s.newTunnel(attempt.ctx, config)
		if err != nil {
			return connectionFailure[TestConnectionResponse](attempt, err)
		}
		defer func() { _ = tunnel.Close() }()
		effectiveConfig.TLSServerName = config.Host
		effectiveConfig.Host = tunnel.LocalHost()
		effectiveConfig.Port = tunnel.LocalPort()
	}

	driver, err := s.newDriver(attempt.ctx, driverName, effectiveConfig)
	if err != nil {
		return serviceErrorWithCode[TestConnectionResponse](
			400,
			errorCodeInvalidRequest,
			"Unsupported database provider",
			err.Error(),
			"Choose one of the database providers currently marked as available.",
		)
	}
	defer func() { _ = driver.Close() }()

	started := time.Now()
	if err := driver.Connect(attempt.ctx); err != nil {
		return connectionFailure[TestConnectionResponse](attempt, err)
	}
	latencyMs := time.Since(started).Milliseconds()

	if !s.claimConnectionAttempt(attempt) {
		return connectionFailure[TestConnectionResponse](
			attempt,
			connectionAttemptError(attempt, nil),
		)
	}

	result := TestConnectionResponse{
		Reachable: true,
		LatencyMs: latencyMs,
		Engine:    driverName,
	}
	if info, err := driver.GetDatabaseInfo(); err == nil {
		if info.Engine != "" {
			result.Engine = info.Engine
		}
		result.Version = info.Version
	}

	return response.BaseResponse[TestConnectionResponse]{
		Data: result,
	}
}
