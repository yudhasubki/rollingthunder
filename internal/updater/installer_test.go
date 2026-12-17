package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildTestTarGz(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range entries {
		header := &tar.Header{
			Name: name,
			Mode: 0o755,
			Size: int64(len(body)),
		}
		if err := tw.WriteHeader(header); err != nil {
			t.Fatalf("WriteHeader(%q): %v", name, err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatalf("Write(%q): %v", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar Close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip Close: %v", err)
	}
	return buf.Bytes()
}

func TestAssetNameForPlatform(t *testing.T) {
	tests := []struct {
		version string
		goos    string
		goarch  string
		want    string
		ok      bool
	}{
		{"v0.2.0", "linux", "amd64", "rollingthunder_0.2.0_linux_amd64.tar.gz", true},
		{"0.2.0", "darwin", "arm64", "rollingthunder_0.2.0_darwin_arm64.zip", true},
		{"0.2.0", "darwin", "amd64", "rollingthunder_0.2.0_darwin_amd64.zip", true},
		{"0.2.0", "windows", "amd64", "rollingthunder_0.2.0_windows_amd64_installer.exe", true},
		{"0.2.0", "linux", "arm64", "", false},
	}
	for _, tc := range tests {
		got, ok := AssetNameForPlatform(tc.version, tc.goos, tc.goarch)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("AssetNameForPlatform(%q, %q, %q) = (%q, %v), want (%q, %v)",
				tc.version, tc.goos, tc.goarch, got, ok, tc.want, tc.ok)
		}
	}
}

func TestParseSHA256Sums(t *testing.T) {
	validDigest := strings.Repeat("a", 64)
	manifest := []byte(fmt.Sprintf("%s  rollingthunder_0.2.0_linux_amd64.tar.gz\n", validDigest))

	got, err := ParseSHA256Sums(manifest, "rollingthunder_0.2.0_linux_amd64.tar.gz")
	if err != nil {
		t.Fatalf("ParseSHA256Sums error = %v", err)
	}
	if got != validDigest {
		t.Fatalf("digest = %q, want %q", got, validDigest)
	}

	if _, err := ParseSHA256Sums(manifest, "missing.tar.gz"); err == nil {
		t.Fatal("expected error for missing asset entry")
	}
}

func TestValidateDownloadURLRejectsUntrustedHost(t *testing.T) {
	allowed, _ := url.Parse("https://objects.githubusercontent.com/release/file.tar.gz")
	if err := validateDownloadURL(allowed); err != nil {
		t.Fatalf("expected allowed GitHub CDN host, got %v", err)
	}

	httpURL, _ := url.Parse("http://github.com/file.tar.gz")
	if err := validateDownloadURL(httpURL); err == nil {
		t.Fatal("expected rejection for plain HTTP URL")
	}

	evilURL, _ := url.Parse("https://evil.example/file.tar.gz")
	if err := validateDownloadURL(evilURL); err == nil {
		t.Fatal("expected rejection for untrusted host")
	}
}

func TestInstallerReplacesLinuxBinaryWithVerifiedArchive(t *testing.T) {
	newBinaryPayload := []byte("#!/bin/sh\necho rollingthunder-0.2.0\n")
	archiveBytes := buildTestTarGz(t, map[string][]byte{
		"./rollingthunder": newBinaryPayload,
		"./README.md":      []byte("readme"),
	})
	sum := sha256.Sum256(archiveBytes)
	digest := hex.EncodeToString(sum[:])

	var serverURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{
				"tag_name": "v0.2.0",
				"name": "Rolling Thunder v0.2.0",
				"body": "Auto update release",
				"draft": false,
				"prerelease": false,
				"published_at": "2026-12-17T02:00:00Z",
				"assets": [
					{
						"name": "rollingthunder_0.2.0_linux_amd64.tar.gz",
						"browser_download_url": "%s/download/rollingthunder_0.2.0_linux_amd64.tar.gz",
						"size": %d
					},
					{
						"name": "SHA256SUMS",
						"browser_download_url": "%s/download/SHA256SUMS",
						"size": 120
					}
				]
			}`, serverURL, len(archiveBytes), serverURL)
		case "/download/rollingthunder_0.2.0_linux_amd64.tar.gz":
			_, _ = w.Write(archiveBytes)
		case "/download/SHA256SUMS":
			_, _ = fmt.Fprintf(w, "%s  rollingthunder_0.2.0_linux_amd64.tar.gz\n", digest)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	serverURL = server.URL

	installDir := t.TempDir()
	targetExe := filepath.Join(installDir, "rollingthunder")
	if err := os.WriteFile(targetExe, []byte("old-binary"), 0o755); err != nil {
		t.Fatalf("seed old binary: %v", err)
	}

	checker := newChecker("0.1.1", server.URL+"/latest", server.Client())
	checker.goos = "linux"
	checker.goarch = "amd64"

	var relaunchedCmd string
	installer := &Installer{
		checker:        checker,
		downloadClient: server.Client(),
		goos:           "linux",
		goarch:         "amd64",
		executablePath: func() (string, error) { return targetExe, nil },
		launch: func(cmd string, _ ...string) error {
			relaunchedCmd = cmd
			return nil
		},
	}

	var stages []string
	result, err := installer.Install(context.Background(), func(p UpdateProgress) {
		stages = append(stages, p.Stage)
	})
	if err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if result.InstalledVersion != "0.2.0" || !result.RestartRequired || !result.Relaunched {
		t.Fatalf("unexpected InstallResult = %+v", result)
	}
	if relaunchedCmd != targetExe {
		t.Fatalf("relaunched command = %q, want %q", relaunchedCmd, targetExe)
	}

	updatedBytes, err := os.ReadFile(targetExe)
	if err != nil {
		t.Fatalf("read updated binary: %v", err)
	}
	if !bytes.Equal(updatedBytes, newBinaryPayload) {
		t.Fatalf("updated binary = %q, want %q", updatedBytes, newBinaryPayload)
	}

	joinedStages := strings.Join(stages, ",")
	for _, want := range []string{"checking", "downloading", "verifying", "installing", "restarting", "completed"} {
		if !strings.Contains(joinedStages, want) {
			t.Fatalf("missing stage %q in %v", want, stages)
		}
	}
}

func TestInstallerRejectsChecksumMismatch(t *testing.T) {
	archiveBytes := buildTestTarGz(t, map[string][]byte{
		"rollingthunder": []byte("payload"),
	})

	var serverURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			_, _ = fmt.Fprintf(w, `{
				"tag_name": "v0.2.0",
				"draft": false,
				"prerelease": false,
				"assets": [
					{
						"name": "rollingthunder_0.2.0_linux_amd64.tar.gz",
						"browser_download_url": "%s/download/archive",
						"size": %d
					},
					{
						"name": "SHA256SUMS",
						"browser_download_url": "%s/download/SHA256SUMS",
						"size": 100
					}
				]
			}`, serverURL, len(archiveBytes), serverURL)
		case "/download/archive":
			_, _ = w.Write(archiveBytes)
		case "/download/SHA256SUMS":
			_, _ = fmt.Fprintf(w, "%s  rollingthunder_0.2.0_linux_amd64.tar.gz\n", strings.Repeat("0", 64))
		}
	}))
	defer server.Close()
	serverURL = server.URL

	installDir := t.TempDir()
	targetExe := filepath.Join(installDir, "rollingthunder")
	if err := os.WriteFile(targetExe, []byte("original"), 0o755); err != nil {
		t.Fatalf("seed binary: %v", err)
	}

	checker := newChecker("0.1.1", server.URL+"/latest", server.Client())
	checker.goos = "linux"
	checker.goarch = "amd64"

	installer := &Installer{
		checker:        checker,
		downloadClient: server.Client(),
		goos:           "linux",
		goarch:         "amd64",
		executablePath: func() (string, error) { return targetExe, nil },
		launch:         func(string, ...string) error { return nil },
	}

	_, err := installer.Install(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected checksum mismatch error, got %v", err)
	}

	afterBytes, _ := os.ReadFile(targetExe)
	if string(afterBytes) != "original" {
		t.Fatalf("target binary was modified despite checksum failure: %q", afterBytes)
	}
}

func TestExtractBinaryFromTarGzRejectsPathTraversal(t *testing.T) {
	archiveBytes := buildTestTarGz(t, map[string][]byte{
		"../rollingthunder": []byte("evil"),
	})
	archivePath := filepath.Join(t.TempDir(), "evil.tar.gz")
	if err := os.WriteFile(archivePath, archiveBytes, 0o600); err != nil {
		t.Fatalf("write archive: %v", err)
	}

	var out bytes.Buffer
	err := extractBinaryFromTarGz(archivePath, "rollingthunder", &out)
	if err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Fatalf("expected unsafe path error, got %v", err)
	}
}
