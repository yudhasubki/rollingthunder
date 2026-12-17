package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"rollingthunder/pkg/database"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

func TestListSSHConfigHostsReturnsParsedAliases(t *testing.T) {
	service := NewService()
	service.loadSSHConfigHosts = func() ([]database.SSHConfigHost, error) {
		return []database.SSHConfigHost{
			{
				Alias:        "bkpsdm",
				HostName:     "100.85.26.22",
				Port:         "22",
				User:         "root",
				IdentityFile: "~/.ssh/id_ed25519",
			},
		}, nil
	}

	result := service.ListSSHConfigHosts()
	if len(result.Errors) > 0 {
		t.Fatalf("ListSSHConfigHosts() errors = %+v", result.Errors)
	}
	if len(result.Data) != 1 || result.Data[0].Alias != "bkpsdm" {
		t.Fatalf("ListSSHConfigHosts() = %+v", result.Data)
	}
}

func TestChooseSSHPrivateKeyAndKnownHostsFiles(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(keyPath, []byte("placeholder-key"), 0o600); err != nil {
		t.Fatal(err)
	}

	service := NewService()
	service.ctx = context.Background()
	service.sshOpenDialog = func(_ context.Context, opts wailsruntime.OpenDialogOptions) (string, error) {
		if !opts.ShowHiddenFiles {
			t.Fatal("expected SSH file picker to show hidden files")
		}
		return keyPath, nil
	}

	selectedKey := service.ChooseSSHPrivateKeyFile()
	if len(selectedKey.Errors) > 0 || selectedKey.Data != keyPath {
		t.Fatalf("ChooseSSHPrivateKeyFile() = %+v", selectedKey)
	}

	selectedKnown := service.ChooseSSHKnownHostsFile()
	if len(selectedKnown.Errors) > 0 || selectedKnown.Data != keyPath {
		t.Fatalf("ChooseSSHKnownHostsFile() = %+v", selectedKnown)
	}

	// Reject directories rather than regular files.
	service.sshOpenDialog = func(context.Context, wailsruntime.OpenDialogOptions) (string, error) {
		return dir, nil
	}
	rejected := service.ChooseSSHPrivateKeyFile()
	if len(rejected.Errors) == 0 {
		t.Fatalf("expected directory selection to fail, got %+v", rejected)
	}

	// Cancelled dialog returns empty string without error.
	service.sshOpenDialog = func(context.Context, wailsruntime.OpenDialogOptions) (string, error) {
		return "", nil
	}
	cancelled := service.ChooseSSHPrivateKeyFile()
	if len(cancelled.Errors) > 0 || cancelled.Data != "" {
		t.Fatalf("cancelled ChooseSSHPrivateKeyFile() = %+v", cancelled)
	}
}
