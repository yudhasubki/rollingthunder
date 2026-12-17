package database

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseSSHConfigHostsExtractsConcreteEntriesAndSkipsWildcards(t *testing.T) {
	config := `
# Global defaults
Host *
    ServerAliveInterval 30
    User ignored-global

Host bkpsdm
    HostName 100.85.26.22
    User root
    Port 2222
    IdentityFile ~/.ssh/id_ed25519
    UserKnownHostsFile ~/.ssh/known_hosts_prod ~/.ssh/known_hosts_backup

Host staging-db *.internal
    HostName=10.10.0.5
    User="deploy"
    IdentityFile "~/.ssh/staging key"

Match host prod-*
    User match-ignored
`

	hosts := ParseSSHConfigHosts(config)
	if len(hosts) != 2 {
		t.Fatalf("len(hosts) = %d, want 2 (%+v)", len(hosts), hosts)
	}

	first := hosts[0]
	if first.Alias != "bkpsdm" || first.HostName != "100.85.26.22" ||
		first.Port != "2222" || first.User != "root" ||
		first.IdentityFile != "~/.ssh/id_ed25519" ||
		first.KnownHostsFile != "~/.ssh/known_hosts_prod" {
		t.Fatalf("first host = %+v", first)
	}

	second := hosts[1]
	if second.Alias != "staging-db" || second.HostName != "10.10.0.5" ||
		second.Port != DefaultSSHPort || second.User != "deploy" ||
		second.IdentityFile != "~/.ssh/staging key" {
		t.Fatalf("second host = %+v", second)
	}
}

func TestLoadSSHConfigHostsHandlesMissingAndValidFiles(t *testing.T) {
	dir := t.TempDir()
	missing, err := LoadSSHConfigHosts(filepath.Join(dir, "missing"))
	if err != nil {
		t.Fatalf("missing config returned error: %v", err)
	}
	if len(missing) != 0 {
		t.Fatalf("missing config hosts = %+v, want empty", missing)
	}

	cfgPath := filepath.Join(dir, "config")
	if err := os.WriteFile(cfgPath, []byte("Host db-jump\n  HostName 192.0.2.10\n  User ops\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadSSHConfigHosts(cfgPath)
	if err != nil {
		t.Fatalf("LoadSSHConfigHosts() error = %v", err)
	}
	if len(loaded) != 1 || loaded[0].Alias != "db-jump" || loaded[0].HostName != "192.0.2.10" {
		t.Fatalf("loaded = %+v", loaded)
	}
}
