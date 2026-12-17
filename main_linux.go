//go:build linux

package main

import (
	"os"
	"strings"
)

func init() {
	configureLinuxWebKitEnvironment(
		func() (string, error) {
			data, err := os.ReadFile("/proc/version")
			if err != nil {
				return "", err
			}
			return string(data), nil
		},
		hasAccessibleDRIDevice,
		os.LookupEnv,
		os.Setenv,
	)
}

func isWSLKernelVersion(procVersion string) bool {
	lower := strings.ToLower(procVersion)
	return strings.Contains(lower, "microsoft") || strings.Contains(lower, "wsl")
}

func hasAccessibleDRIDevice() bool {
	entries, err := os.ReadDir("/dev/dri")
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "renderD") {
			continue
		}
		file, openErr := os.OpenFile("/dev/dri/"+entry.Name(), os.O_RDWR, 0)
		if openErr == nil {
			_ = file.Close()
			return true
		}
	}
	return false
}

// configureLinuxWebKitEnvironment disables WebKitGTK DMABUF/compositing when
// running on WSL or when no accessible DRI render node exists, preventing
// MESA-EGL permission warnings and sluggish software fallback rendering.
// Explicit user environment variables are never overwritten.
func configureLinuxWebKitEnvironment(
	readProcVersion func() (string, error),
	driAccessible func() bool,
	lookupEnv func(string) (string, bool),
	setEnv func(string, string) error,
) {
	procVersion, _ := readProcVersion()
	if !isWSLKernelVersion(procVersion) && driAccessible() {
		return
	}

	defaults := []struct {
		key   string
		value string
	}{
		{"WEBKIT_DISABLE_DMABUF_RENDERER", "1"},
		{"WEBKIT_DISABLE_COMPOSITING_MODE", "1"},
		{"LIBGL_ALWAYS_SOFTWARE", "1"},
		{"EGL_LOG_LEVEL", "fatal"},
	}
	for _, entry := range defaults {
		if _, exists := lookupEnv(entry.key); !exists {
			_ = setEnv(entry.key, entry.value)
		}
	}
}
