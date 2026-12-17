package db

import (
	"os"
	"path/filepath"
	"strings"

	"rollingthunder/pkg/database"
	"rollingthunder/pkg/response"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

var sshFileFilters = []wailsruntime.FileFilter{
	{
		DisplayName: "All files",
		Pattern:     "*",
	},
}

func defaultSSHDirectory() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	dir := filepath.Join(home, ".ssh")
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return ""
	}
	return dir
}

// ListSSHConfigHosts returns concrete host aliases from the user's ~/.ssh/config.
func (s *Service) ListSSHConfigHosts() response.BaseResponse[[]database.SSHConfigHost] {
	hosts, err := s.loadSSHConfigHosts()
	if err != nil {
		return serviceErrorWithCode[[]database.SSHConfigHost](
			500,
			errorCodeDatabaseOperationFailed,
			"Could not read SSH config",
			err.Error(),
			"Check permissions on ~/.ssh/config or enter the SSH host details manually.",
		)
	}
	if hosts == nil {
		hosts = []database.SSHConfigHost{}
	}
	return response.BaseResponse[[]database.SSHConfigHost]{
		Data: hosts,
	}
}

// ChooseSSHPrivateKeyFile opens the native file picker to select an SSH private key file.
func (s *Service) ChooseSSHPrivateKeyFile() response.BaseResponse[string] {
	return s.chooseSSHFile("Choose SSH private key", "private key")
}

// ChooseSSHKnownHostsFile opens the native file picker to select an SSH known_hosts file.
func (s *Service) ChooseSSHKnownHostsFile() response.BaseResponse[string] {
	return s.chooseSSHFile("Choose SSH known_hosts file", "known_hosts file")
}

func (s *Service) chooseSSHFile(
	title string,
	label string,
) response.BaseResponse[string] {
	if s.ctx == nil {
		return serviceErrorWithCode[string](
			500,
			errorCodeDatabaseOperationFailed,
			"Application is not ready",
			"The native file picker is unavailable before application startup.",
			"Wait for Rolling Thunder to finish starting and try again.",
		)
	}
	path, err := s.sshOpenDialog(s.ctx, wailsruntime.OpenDialogOptions{
		Title:                title,
		DefaultDirectory:     defaultSSHDirectory(),
		Filters:              sshFileFilters,
		ShowHiddenFiles:      true,
		CanCreateDirectories: false,
		ResolvesAliases:      true,
	})
	if err != nil {
		return serviceErrorWithCode[string](
			500,
			errorCodeDatabaseOperationFailed,
			"Could not choose SSH "+label,
			err.Error(),
			"Check file permissions and try the native file picker again.",
		)
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return response.BaseResponse[string]{Data: ""}
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return serviceErrorWithCode[string](
			400,
			errorCodeInvalidRequest,
			"Invalid SSH "+label+" path",
			err.Error(),
			"Choose another file.",
		)
	}
	absolute = filepath.Clean(absolute)
	info, err := os.Stat(absolute)
	if err != nil {
		return serviceErrorWithCode[string](
			400,
			errorCodeInvalidRequest,
			"Could not read SSH "+label,
			err.Error(),
			"Choose an existing readable file.",
		)
	}
	if !info.Mode().IsRegular() {
		return serviceErrorWithCode[string](
			400,
			errorCodeInvalidRequest,
			"Invalid SSH "+label,
			"The selected path is not a regular file.",
			"Choose a regular file rather than a directory.",
		)
	}
	return response.BaseResponse[string]{Data: absolute}
}
