package db

import (
	"context"
	"fmt"
)

// FileFilter describes a native file dialog filter without coupling internal/db to Wails.
type FileFilter struct {
	DisplayName string
	Pattern     string
}

// OpenDialogOptions describes a native file or directory selection prompt.
type OpenDialogOptions struct {
	Title                string
	DefaultDirectory     string
	Filters              []FileFilter
	ShowHiddenFiles      bool
	CanCreateDirectories bool
	ResolvesAliases      bool
}

// SaveDialogOptions describes a native save-file selection prompt.
type SaveDialogOptions struct {
	Title                string
	DefaultDirectory     string
	DefaultFilename      string
	Filters              []FileFilter
	CanCreateDirectories bool
}

type openFileDialogFunc func(context.Context, OpenDialogOptions) (string, error)
type saveFileDialogFunc func(context.Context, SaveDialogOptions) (string, error)

func unconfiguredOpenDialog(_ context.Context, _ OpenDialogOptions) (string, error) {
	return "", fmt.Errorf("native open dialog is not configured")
}

func unconfiguredSaveDialog(_ context.Context, _ SaveDialogOptions) (string, error) {
	return "", fmt.Errorf("native save dialog is not configured")
}

var (
	defaultOpenFileDialog      openFileDialogFunc = unconfiguredOpenDialog
	defaultOpenDirectoryDialog openFileDialogFunc = unconfiguredOpenDialog
	defaultSaveFileDialog      saveFileDialogFunc = unconfiguredSaveDialog
)

// ConfigureDialogHandlers injects the native desktop dialog callbacks from the Wails v3 shell.
func ConfigureDialogHandlers(
	s *Service,
	openFile openFileDialogFunc,
	openDirectory openFileDialogFunc,
	saveFile saveFileDialogFunc,
) {
	if openFile != nil {
		s.sqliteOpenDialog = openFile
		s.oracleTNSOpenDialog = openFile
		s.importOpenDialog = openFile
		s.restoreOpenDialog = openFile
		s.sqlOpenDialog = openFile
		s.sshOpenDialog = openFile
	}
	if openDirectory != nil {
		s.oracleWalletDialog = openDirectory
	}
	if saveFile != nil {
		s.saveDialog = saveFile
		s.sqliteSaveDialog = saveFile
	}
}
