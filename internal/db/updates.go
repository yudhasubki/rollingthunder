package db

import (
	"context"
	"errors"
	"net/http"
	"time"

	"rollingthunder/internal/updater"
	"rollingthunder/pkg/response"
)

const (
	errorCodeUpdateCheckFailed   = "UPDATE_CHECK_FAILED"
	errorCodeUpdateInstallFailed = "UPDATE_INSTALL_FAILED"
)

// ConfigureQuitHandler wires the desktop shell quit callback so the self-updater
// can shut down cleanly after launching a replacement binary or installer.
func ConfigureQuitHandler(s *Service, quit func()) {
	if s == nil {
		return
	}
	s.updateMu.Lock()
	s.quitApp = quit
	s.updateMu.Unlock()
}

func (s *Service) GetAppVersion() response.BaseResponse[string] {
	if s.updateChecker == nil {
		return response.BaseResponse[string]{Data: defaultServiceVersion}
	}
	version := s.updateChecker.CurrentVersion()
	if version == "" {
		version = defaultServiceVersion
	}
	return response.BaseResponse[string]{Data: version}
}

func (s *Service) CheckForUpdates() response.BaseResponse[updater.CheckResult] {
	if s.updateChecker == nil {
		return serviceErrorWithCode[updater.CheckResult](
			http.StatusServiceUnavailable,
			errorCodeUpdateCheckFailed,
			"Update check is unavailable",
			"The update service was not initialized.",
			"Restart Rolling Thunder and try again.",
		)
	}

	parent := s.ctx
	if parent == nil {
		parent = context.Background()
	}
	result, err := s.updateChecker.Check(parent)
	if err != nil {
		return serviceErrorWithCode[updater.CheckResult](
			http.StatusBadGateway,
			errorCodeUpdateCheckFailed,
			"Could not check for updates",
			err.Error(),
			"Rolling Thunder will keep working normally. Check GitHub Releases manually if needed.",
		)
	}
	return response.BaseResponse[updater.CheckResult]{Data: result}
}

func (s *Service) InstallUpdate() response.BaseResponse[updater.InstallResult] {
	if s.updateInstaller == nil {
		return serviceErrorWithCode[updater.InstallResult](
			http.StatusServiceUnavailable,
			errorCodeUpdateInstallFailed,
			"Automatic update is unavailable",
			"The update installer was not initialized.",
			"Download the latest release from GitHub Releases instead.",
		)
	}

	parent := s.ctx
	if parent == nil {
		parent = context.Background()
	}

	s.updateMu.Lock()
	if s.updateCancel != nil {
		s.updateMu.Unlock()
		return serviceErrorWithCode[updater.InstallResult](
			http.StatusConflict,
			errorCodeUpdateInstallFailed,
			"An update is already in progress",
			"Wait for the active download to finish or cancel it first.",
			"Monitor the progress indicator in the update dialog.",
		)
	}
	installCtx, cancel := context.WithCancel(parent)
	s.updateCancel = cancel
	s.updateProgress = updater.UpdateProgress{
		Stage:   "checking",
		Message: "Preparing update...",
	}
	s.updateMu.Unlock()

	defer func() {
		cancel()
		s.updateMu.Lock()
		s.updateCancel = nil
		s.updateMu.Unlock()
	}()

	result, err := s.updateInstaller.Install(installCtx, func(progress updater.UpdateProgress) {
		s.updateMu.Lock()
		s.updateProgress = progress
		s.updateMu.Unlock()
	})
	if err != nil {
		stage := "failed"
		title := "Could not install update"
		hint := "You can retry or download the installer from GitHub Releases."
		status := http.StatusBadGateway
		if errors.Is(err, context.Canceled) {
			stage = "cancelled"
			title = "Update cancelled"
			hint = "Your current version was not modified."
			status = http.StatusRequestTimeout
		}
		s.updateMu.Lock()
		s.updateProgress = updater.UpdateProgress{
			Stage:   stage,
			Message: err.Error(),
		}
		s.updateMu.Unlock()
		return serviceErrorWithCode[updater.InstallResult](
			status,
			errorCodeUpdateInstallFailed,
			title,
			err.Error(),
			hint,
		)
	}

	if result.RestartRequired && result.Relaunched {
		s.updateMu.Lock()
		quitFn := s.quitApp
		s.updateMu.Unlock()
		if quitFn != nil {
			go func() {
				time.Sleep(350 * time.Millisecond)
				quitFn()
			}()
		}
	}

	return response.BaseResponse[updater.InstallResult]{Data: result}
}

func (s *Service) GetUpdateProgress() response.BaseResponse[updater.UpdateProgress] {
	s.updateMu.Lock()
	progress := s.updateProgress
	s.updateMu.Unlock()
	if progress.Stage == "" {
		progress.Stage = "idle"
	}
	return response.BaseResponse[updater.UpdateProgress]{Data: progress}
}

func (s *Service) CancelUpdate() response.BaseResponse[bool] {
	s.updateMu.Lock()
	cancel := s.updateCancel
	if cancel != nil {
		s.updateProgress = updater.UpdateProgress{
			Stage:   "cancelled",
			Message: "Cancelling update...",
		}
	}
	s.updateMu.Unlock()
	if cancel != nil {
		cancel()
		return response.BaseResponse[bool]{Data: true}
	}
	return response.BaseResponse[bool]{Data: false}
}
