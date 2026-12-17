package updater

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"rollingthunder/pkg/application"
)

const (
	checksumsAssetName    = "SHA256SUMS"
	maxChecksumsSize      = 1 << 20
	maxAssetDownloadSize  = 250 << 20
	maxExtractedBinaryLen = 250 << 20
	updateDownloadTimeout = 10 * time.Minute
	progressEmitInterval  = 100 * time.Millisecond
)

var allowedDownloadHosts = map[string]struct{}{
	"github.com":                           {},
	"api.github.com":                       {},
	"objects.githubusercontent.com":        {},
	"release-assets.githubusercontent.com": {},
	"github-releases.githubusercontent.com": {},
}

type UpdateProgress struct {
	Stage           string `json:"stage"`
	Message         string `json:"message,omitempty"`
	DownloadedBytes int64  `json:"downloadedBytes"`
	TotalBytes      int64  `json:"totalBytes"`
	Percent         int    `json:"percent"`
}

type InstallResult struct {
	InstalledVersion string `json:"installedVersion"`
	RestartRequired  bool   `json:"restartRequired"`
	Relaunched       bool   `json:"relaunched"`
	Message          string `json:"message"`
}

type Installer struct {
	checker        *Checker
	downloadClient *http.Client
	goos           string
	goarch         string
	executablePath func() (string, error)
	launch         func(command string, args ...string) error
}

func NewInstaller(checker *Checker) *Installer {
	return &Installer{
		checker:        checker,
		downloadClient: newReleaseDownloadHTTPClient(),
		goos:           runtime.GOOS,
		goarch:         runtime.GOARCH,
		executablePath: os.Executable,
		launch:         defaultDetachedLaunch,
	}
}

func newReleaseDownloadHTTPClient() *http.Client {
	return &http.Client{
		Timeout: updateDownloadTimeout,
		CheckRedirect: func(request *http.Request, previous []*http.Request) error {
			if len(previous) >= 5 {
				return errors.New("too many release download redirects")
			}
			if err := validateDownloadURL(request.URL); err != nil {
				return err
			}
			return nil
		},
	}
}

func validateDownloadURL(parsed *url.URL) error {
	if parsed == nil || parsed.Scheme != "https" {
		return errors.New("refuse insecure non-HTTPS update download URL")
	}
	host := strings.ToLower(parsed.Hostname())
	if _, ok := allowedDownloadHosts[host]; !ok {
		return fmt.Errorf("refuse update download from untrusted host %q", host)
	}
	return nil
}

// AssetNameForPlatform returns the expected GitHub Release archive name for a
// given semantic version (without leading "v"), GOOS, and GOARCH.
func AssetNameForPlatform(version, goos, goarch string) (string, bool) {
	cleanVersion := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(version), "v"), "V")
	if cleanVersion == "" {
		return "", false
	}
	switch goos {
	case "linux":
		if goarch == "amd64" {
			return fmt.Sprintf("rollingthunder_%s_linux_amd64.tar.gz", cleanVersion), true
		}
	case "darwin":
		if goarch == "arm64" || goarch == "amd64" {
			return fmt.Sprintf("rollingthunder_%s_darwin_%s.zip", cleanVersion, goarch), true
		}
	case "windows":
		if goarch == "amd64" {
			return fmt.Sprintf("rollingthunder_%s_windows_amd64_installer.exe", cleanVersion), true
		}
	}
	return "", false
}

// ParseSHA256Sums extracts the expected 64-character hex digest for assetName
// from a sha256sum-formatted manifest.
func ParseSHA256Sums(content []byte, assetName string) (string, error) {
	scanner := bufio.NewScanner(bytes.NewReader(content))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(strings.TrimSpace(fields[0]))
		fileField := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		if path.Base(strings.ReplaceAll(fileField, "\\", "/")) != assetName {
			continue
		}
		if len(hash) != 64 {
			return "", fmt.Errorf("invalid SHA-256 digest length for %s", assetName)
		}
		if _, err := hex.DecodeString(hash); err != nil {
			return "", fmt.Errorf("invalid SHA-256 hex digest for %s", assetName)
		}
		return hash, nil
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("read SHA256SUMS manifest: %w", err)
	}
	return "", fmt.Errorf("SHA256SUMS does not contain an entry for %s", assetName)
}

func (i *Installer) Install(
	ctx context.Context,
	onProgress func(UpdateProgress),
) (InstallResult, error) {
	emit := func(progress UpdateProgress) {
		if onProgress != nil {
			onProgress(progress)
		}
	}

	if i.checker == nil {
		return InstallResult{}, errors.New("update checker is not initialized")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	emit(UpdateProgress{
		Stage:   "checking",
		Message: "Checking latest GitHub Release...",
	})

	details, err := i.checker.FetchLatest(ctx)
	if err != nil {
		return InstallResult{}, err
	}
	if !details.Check.Available {
		return InstallResult{}, errors.New("Rolling Thunder is already up to date")
	}
	if details.Asset == nil || details.ChecksumsURL == "" {
		return InstallResult{}, fmt.Errorf(
			"no automatic installer package is published for %s/%s in %s",
			i.goos,
			i.goarch,
			details.Check.TagName,
		)
	}

	targetExe, err := i.resolveExecutablePath()
	if err != nil {
		return InstallResult{}, err
	}
	if err := i.preflightInstallTarget(targetExe); err != nil {
		return InstallResult{}, err
	}

	stagingDir, err := os.MkdirTemp("", "rollingthunder-update-*")
	if err != nil {
		return InstallResult{}, fmt.Errorf("create update staging directory: %w", err)
	}
	defer os.RemoveAll(stagingDir)

	emit(UpdateProgress{
		Stage:      "downloading",
		Message:    fmt.Sprintf("Downloading %s...", details.Asset.Name),
		TotalBytes: details.Asset.Size,
	})

	checksumsBytes, err := i.downloadBytes(ctx, details.ChecksumsURL, maxChecksumsSize)
	if err != nil {
		return InstallResult{}, fmt.Errorf("download SHA256SUMS: %w", err)
	}
	expectedHash, err := ParseSHA256Sums(checksumsBytes, details.Asset.Name)
	if err != nil {
		return InstallResult{}, err
	}

	archivePath := filepath.Join(stagingDir, details.Asset.Name)
	actualHash, err := i.downloadFileWithHash(
		ctx,
		details.Asset.DownloadURL,
		archivePath,
		details.Asset.Size,
		func(downloaded, total int64) {
			percent := 0
			if total > 0 {
				percent = int(min(100, (downloaded*100)/total))
			}
			emit(UpdateProgress{
				Stage:           "downloading",
				Message:         fmt.Sprintf("Downloading %s...", details.Asset.Name),
				DownloadedBytes: downloaded,
				TotalBytes:      total,
				Percent:         percent,
			})
		},
	)
	if err != nil {
		return InstallResult{}, fmt.Errorf("download %s: %w", details.Asset.Name, err)
	}

	emit(UpdateProgress{
		Stage:           "verifying",
		Message:         "Verifying SHA-256 checksum...",
		DownloadedBytes: details.Asset.Size,
		TotalBytes:      details.Asset.Size,
		Percent:         100,
	})

	if subtle.ConstantTimeCompare([]byte(actualHash), []byte(expectedHash)) != 1 {
		return InstallResult{}, fmt.Errorf(
			"SHA-256 checksum mismatch for %s (expected %s, got %s)",
			details.Asset.Name,
			expectedHash,
			actualHash,
		)
	}

	emit(UpdateProgress{
		Stage:           "installing",
		Message:         "Installing update...",
		DownloadedBytes: details.Asset.Size,
		TotalBytes:      details.Asset.Size,
		Percent:         100,
	})

	var result InstallResult
	switch i.goos {
	case "linux":
		result, err = i.installLinux(archivePath, targetExe, details.Check.LatestVersion, emit)
	case "darwin":
		result, err = i.installDarwin(archivePath, targetExe, stagingDir, details.Check.LatestVersion, emit)
	case "windows":
		result, err = i.installWindows(archivePath, targetExe, details.Check.LatestVersion, emit)
	default:
		return InstallResult{}, fmt.Errorf("automatic updates are not supported on %s", i.goos)
	}
	if err != nil {
		return InstallResult{}, err
	}

	emit(UpdateProgress{
		Stage:           "completed",
		Message:         result.Message,
		DownloadedBytes: details.Asset.Size,
		TotalBytes:      details.Asset.Size,
		Percent:         100,
	})
	return result, nil
}

func (i *Installer) resolveExecutablePath() (string, error) {
	exe, err := i.executablePath()
	if err != nil {
		return "", fmt.Errorf("locate current executable: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err == nil && resolved != "" {
		return resolved, nil
	}
	return exe, nil
}

func (i *Installer) preflightInstallTarget(targetExe string) error {
	cleanExe := filepath.Clean(targetExe)
	cleanTemp := filepath.Clean(os.TempDir())
	if strings.Contains(cleanExe, string(filepath.Separator)+"go-build") ||
		(cleanTemp != "" && strings.HasPrefix(cleanExe, cleanTemp+string(filepath.Separator)) &&
			strings.Contains(cleanExe, "go-build")) {
		return errors.New(
			"cannot self-update a temporary go-build development binary; download the release or run the install script",
		)
	}

	switch i.goos {
	case "linux":
		return verifyDirectoryWritable(filepath.Dir(cleanExe))
	case "darwin":
		appBundle, ok := findMacAppBundle(cleanExe)
		if !ok {
			return errors.New(
				"automatic macOS update requires running from RollingThunder.app; install via the release archive or install script",
			)
		}
		return verifyDirectoryWritable(filepath.Dir(appBundle))
	case "windows":
		return nil
	default:
		return fmt.Errorf("automatic updates are not supported on %s", i.goos)
	}
}

func verifyDirectoryWritable(dir string) error {
	probe, err := os.CreateTemp(dir, ".rollingthunder-write-check-*")
	if err != nil {
		return fmt.Errorf(
			"install directory %s is not writable (%w); download the release manually or run the terminal installer",
			dir,
			err,
		)
	}
	probeName := probe.Name()
	_ = probe.Close()
	_ = os.Remove(probeName)
	return nil
}

func findMacAppBundle(exePath string) (string, bool) {
	cleaned := filepath.Clean(exePath)
	marker := string(filepath.Separator) + "Contents" + string(filepath.Separator) + "MacOS" + string(filepath.Separator)
	idx := strings.Index(cleaned, marker)
	if idx <= 0 {
		return "", false
	}
	bundle := cleaned[:idx]
	if !strings.HasSuffix(bundle, ".app") {
		return "", false
	}
	return bundle, true
}

func (i *Installer) installLinux(
	archivePath, targetExe, version string,
	emit func(UpdateProgress),
) (InstallResult, error) {
	targetDir := filepath.Dir(targetExe)
	tempFile, err := os.CreateTemp(targetDir, ".rollingthunder-update-*")
	if err != nil {
		return InstallResult{}, fmt.Errorf("prepare replacement binary in %s: %w", targetDir, err)
	}
	tempPath := tempFile.Name()
	cleanupTemp := true
	defer func() {
		if cleanupTemp {
			_ = os.Remove(tempPath)
		}
	}()

	if err := extractBinaryFromTarGz(archivePath, "rollingthunder", tempFile); err != nil {
		_ = tempFile.Close()
		return InstallResult{}, err
	}
	if err := tempFile.Chmod(0o755); err != nil {
		_ = tempFile.Close()
		return InstallResult{}, fmt.Errorf("mark replacement binary executable: %w", err)
	}
	if err := tempFile.Sync(); err != nil {
		_ = tempFile.Close()
		return InstallResult{}, fmt.Errorf("flush replacement binary: %w", err)
	}
	if err := tempFile.Close(); err != nil {
		return InstallResult{}, fmt.Errorf("close replacement binary: %w", err)
	}

	if err := os.Rename(tempPath, targetExe); err != nil {
		return InstallResult{}, fmt.Errorf("replace executable %s: %w", targetExe, err)
	}
	cleanupTemp = false

	emit(UpdateProgress{
		Stage:   "restarting",
		Message: fmt.Sprintf("Installed v%s. Restarting Rolling Thunder...", version),
		Percent: 100,
	})

	relaunched := true
	if err := i.launch(targetExe); err != nil {
		relaunched = false
	}

	message := fmt.Sprintf("Updated to v%s. Restarting Rolling Thunder...", version)
	if !relaunched {
		message = fmt.Sprintf("Updated to v%s. Please reopen Rolling Thunder to finish.", version)
	}
	return InstallResult{
		InstalledVersion: version,
		RestartRequired:  true,
		Relaunched:       relaunched,
		Message:          message,
	}, nil
}

func (i *Installer) installDarwin(
	archivePath, targetExe, stagingDir, version string,
	emit func(UpdateProgress),
) (InstallResult, error) {
	appBundle, ok := findMacAppBundle(targetExe)
	if !ok {
		return InstallResult{}, errors.New("could not locate enclosing .app bundle")
	}

	extractDir := filepath.Join(stagingDir, "extracted")
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		return InstallResult{}, fmt.Errorf("create macOS extraction directory: %w", err)
	}

	if err := extractMacAppZip(archivePath, extractDir); err != nil {
		return InstallResult{}, err
	}

	entries, err := os.ReadDir(extractDir)
	if err != nil {
		return InstallResult{}, fmt.Errorf("inspect extracted macOS archive: %w", err)
	}
	var newAppPath string
	for _, entry := range entries {
		if entry.IsDir() && strings.HasSuffix(entry.Name(), ".app") {
			newAppPath = filepath.Join(extractDir, entry.Name())
			break
		}
	}
	if newAppPath == "" {
		return InstallResult{}, errors.New("macOS release archive did not contain an .app bundle")
	}
	if _, err := os.Stat(filepath.Join(newAppPath, "Contents", "MacOS", "rollingthunder")); err != nil {
		return InstallResult{}, errors.New("extracted .app bundle is missing Contents/MacOS/rollingthunder")
	}

	parentDir := filepath.Dir(appBundle)
	stagedApp := filepath.Join(parentDir, fmt.Sprintf(".RollingThunder.new-%d.app", time.Now().UnixNano()))
	backupApp := filepath.Join(parentDir, fmt.Sprintf(".RollingThunder.old-%d.app", time.Now().UnixNano()))

	if err := moveDirectory(newAppPath, stagedApp); err != nil {
		return InstallResult{}, fmt.Errorf("stage updated .app bundle: %w", err)
	}
	defer os.RemoveAll(stagedApp)

	if err := os.Rename(appBundle, backupApp); err != nil {
		return InstallResult{}, fmt.Errorf("back up existing .app bundle: %w", err)
	}
	if err := os.Rename(stagedApp, appBundle); err != nil {
		_ = os.Rename(backupApp, appBundle)
		return InstallResult{}, fmt.Errorf("replace .app bundle: %w", err)
	}
	_ = os.RemoveAll(backupApp)

	emit(UpdateProgress{
		Stage:   "restarting",
		Message: fmt.Sprintf("Installed v%s. Restarting Rolling Thunder...", version),
		Percent: 100,
	})

	relaunched := true
	if err := i.launch("open", "-n", appBundle); err != nil {
		relaunched = false
	}

	message := fmt.Sprintf("Updated to v%s. Restarting Rolling Thunder...", version)
	if !relaunched {
		message = fmt.Sprintf("Updated to v%s. Please reopen Rolling Thunder to finish.", version)
	}
	return InstallResult{
		InstalledVersion: version,
		RestartRequired:  true,
		Relaunched:       relaunched,
		Message:          message,
	}, nil
}

func (i *Installer) installWindows(
	archivePath, targetExe, version string,
	emit func(UpdateProgress),
) (InstallResult, error) {
	persistentInstaller := filepath.Join(
		os.TempDir(),
		fmt.Sprintf("rollingthunder-%s-installer-%d.exe", version, time.Now().UnixNano()),
	)
	if err := copyFile(archivePath, persistentInstaller, 0o755); err != nil {
		return InstallResult{}, fmt.Errorf("stage Windows installer: %w", err)
	}

	emit(UpdateProgress{
		Stage:   "restarting",
		Message: fmt.Sprintf("Launching v%s installer and closing Rolling Thunder...", version),
		Percent: 100,
	})

	// Wait briefly so the current process exits and releases the file lock on
	// rollingthunder.exe before the silent NSIS installer overwrites it, then
	// reopen the updated binary.
	script := fmt.Sprintf(
		`timeout /t 2 /nobreak >NUL && "%s" /S && start "" "%s"`,
		persistentInstaller,
		targetExe,
	)
	if err := i.launch("cmd.exe", "/C", script); err != nil {
		return InstallResult{}, fmt.Errorf("launch Windows installer: %w", err)
	}

	return InstallResult{
		InstalledVersion: version,
		RestartRequired:  true,
		Relaunched:       true,
		Message:          fmt.Sprintf("Installing v%s. Rolling Thunder will close and reopen automatically.", version),
	}, nil
}

func (i *Installer) downloadBytes(ctx context.Context, rawURL string, maxSize int64) ([]byte, error) {
	request, err := i.newDownloadRequest(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	resp, err := i.downloadClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxSize {
		return nil, errors.New("download exceeded maximum allowed size")
	}
	return data, nil
}

func (i *Installer) downloadFileWithHash(
	ctx context.Context,
	rawURL, destPath string,
	expectedSize int64,
	onChunk func(downloaded, total int64),
) (string, error) {
	request, err := i.newDownloadRequest(ctx, rawURL)
	if err != nil {
		return "", err
	}
	resp, err := i.downloadClient.Do(request)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %s", resp.Status)
	}
	total := expectedSize
	if resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	if total > maxAssetDownloadSize {
		return "", errors.New("release archive exceeds maximum download size")
	}

	file, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	defer file.Close()

	hasher := sha256.New()
	limited := io.LimitReader(resp.Body, maxAssetDownloadSize+1)
	buffer := make([]byte, 32*1024)
	var downloaded int64
	lastEmit := time.Now()

	for {
		n, readErr := limited.Read(buffer)
		if n > 0 {
			downloaded += int64(n)
			if downloaded > maxAssetDownloadSize {
				return "", errors.New("release archive exceeded maximum download size")
			}
			if _, writeErr := file.Write(buffer[:n]); writeErr != nil {
				return "", writeErr
			}
			_, _ = hasher.Write(buffer[:n])
			if onChunk != nil && time.Since(lastEmit) >= progressEmitInterval {
				onChunk(downloaded, total)
				lastEmit = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", readErr
		}
	}

	if onChunk != nil {
		onChunk(downloaded, total)
	}
	if err := file.Sync(); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func (i *Installer) newDownloadRequest(ctx context.Context, rawURL string) (*http.Request, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid download URL: %w", err)
	}
	// Allow local test servers only when the checker itself points to a custom test endpoint.
	if i.checker == nil || i.checker.endpoint == latestReleaseEndpoint {
		if err := validateDownloadURL(parsed); err != nil {
			return nil, err
		}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	version := "0.0.0"
	if i.checker != nil && i.checker.currentVersion != "" {
		version = i.checker.currentVersion
	}
	request.Header.Set("User-Agent", application.UserAgent(version))
	return request, nil
}

func extractBinaryFromTarGz(archivePath, binaryName string, dst io.Writer) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open release archive: %w", err)
	}
	defer file.Close()

	gzReader, err := gzip.NewReader(file)
	if err != nil {
		return fmt.Errorf("decompress release archive: %w", err)
	}
	defer gzReader.Close()

	tarReader := tar.NewReader(gzReader)
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read release archive entry: %w", err)
		}
		cleaned := path.Clean(strings.TrimPrefix(header.Name, "./"))
		if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
			return fmt.Errorf("release archive contains unsafe path %q", header.Name)
		}
		if header.Typeflag != tar.TypeReg {
			continue
		}
		if cleaned != binaryName && path.Base(cleaned) != binaryName {
			continue
		}
		written, err := io.Copy(dst, io.LimitReader(tarReader, maxExtractedBinaryLen+1))
		if err != nil {
			return fmt.Errorf("extract %s: %w", binaryName, err)
		}
		if written > maxExtractedBinaryLen {
			return errors.New("extracted binary exceeded maximum allowed size")
		}
		if written == 0 {
			return fmt.Errorf("extracted %s is empty", binaryName)
		}
		return nil
	}
	return fmt.Errorf("release archive did not contain %s", binaryName)
}

func extractMacAppZip(archivePath, extractDir string) error {
	if _, err := exec.LookPath("ditto"); err == nil {
		cmd := exec.Command("ditto", "-x", "-k", archivePath, extractDir)
		if output, runErr := cmd.CombinedOutput(); runErr != nil {
			return fmt.Errorf("extract macOS archive with ditto: %w (%s)", runErr, strings.TrimSpace(string(output)))
		}
		return nil
	}

	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open macOS zip archive: %w", err)
	}
	defer reader.Close()

	cleanRoot := filepath.Clean(extractDir) + string(filepath.Separator)
	for _, entry := range reader.File {
		destPath := filepath.Join(extractDir, filepath.FromSlash(entry.Name))
		if !strings.HasPrefix(filepath.Clean(destPath), cleanRoot) {
			return fmt.Errorf("zip archive contains unsafe path %q", entry.Name)
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(destPath, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return err
		}
		rc, err := entry.Open()
		if err != nil {
			return err
		}
		mode := entry.Mode()
		if mode == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, io.LimitReader(rc, maxExtractedBinaryLen))
		_ = rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func moveDirectory(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	// Cross-device fallback (e.g. /tmp on tmpfs to /Applications).
	if err := filepath.Walk(src, func(current string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, current)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.Mode()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(current)
			if err != nil {
				return err
			}
			return os.Symlink(linkTarget, target)
		}
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		return copyFile(current, target, info.Mode().Perm())
	}); err != nil {
		return err
	}
	return os.RemoveAll(src)
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

func defaultDetachedLaunch(command string, args ...string) error {
	cmd := exec.Command(command, args...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Start()
}
