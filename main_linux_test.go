//go:build linux

package main

import "testing"

func TestConfigureLinuxWebKitEnvironmentOnWSL(t *testing.T) {
	env := map[string]string{}
	configureLinuxWebKitEnvironment(
		func() (string, error) {
			return "Linux version 6.6.87.2-microsoft-standard-WSL2", nil
		},
		func() bool { return true },
		func(k string) (string, bool) { v, ok := env[k]; return v, ok },
		func(k, v string) error { env[k] = v; return nil },
	)

	for key, want := range map[string]string{
		"WEBKIT_DISABLE_DMABUF_RENDERER":  "1",
		"WEBKIT_DISABLE_COMPOSITING_MODE": "1",
		"LIBGL_ALWAYS_SOFTWARE":           "1",
		"EGL_LOG_LEVEL":                   "fatal",
	} {
		if env[key] != want {
			t.Fatalf("%s = %q, want %q", key, env[key], want)
		}
	}
}

func TestConfigureLinuxWebKitEnvironmentWithoutDRIAccess(t *testing.T) {
	env := map[string]string{}
	configureLinuxWebKitEnvironment(
		func() (string, error) { return "Linux version 6.12.0-generic", nil },
		func() bool { return false },
		func(k string) (string, bool) { v, ok := env[k]; return v, ok },
		func(k, v string) error { env[k] = v; return nil },
	)

	for key, want := range map[string]string{
		"WEBKIT_DISABLE_DMABUF_RENDERER":  "1",
		"WEBKIT_DISABLE_COMPOSITING_MODE": "1",
		"LIBGL_ALWAYS_SOFTWARE":           "1",
		"EGL_LOG_LEVEL":                   "fatal",
	} {
		if env[key] != want {
			t.Fatalf("%s = %q, want %q", key, env[key], want)
		}
	}
}

func TestConfigureLinuxWebKitEnvironmentPreservesNativeGPUAndUserOverrides(t *testing.T) {
	nativeEnv := map[string]string{}
	configureLinuxWebKitEnvironment(
		func() (string, error) { return "Linux version 6.12.0-generic", nil },
		func() bool { return true },
		func(k string) (string, bool) { v, ok := nativeEnv[k]; return v, ok },
		func(k, v string) error { nativeEnv[k] = v; return nil },
	)
	if len(nativeEnv) != 0 {
		t.Fatalf("expected native GPU desktop env to stay untouched, got %v", nativeEnv)
	}

	overrideEnv := map[string]string{
		"WEBKIT_DISABLE_DMABUF_RENDERER": "0",
	}
	configureLinuxWebKitEnvironment(
		func() (string, error) { return "Linux version 6.6.87.2-microsoft-standard-WSL2", nil },
		func() bool { return false },
		func(k string) (string, bool) { v, ok := overrideEnv[k]; return v, ok },
		func(k, v string) error { overrideEnv[k] = v; return nil },
	)
	if overrideEnv["WEBKIT_DISABLE_DMABUF_RENDERER"] != "0" {
		t.Fatalf("user override was overwritten: %q", overrideEnv["WEBKIT_DISABLE_DMABUF_RENDERER"])
	}
	if overrideEnv["WEBKIT_DISABLE_COMPOSITING_MODE"] != "1" {
		t.Fatalf("unset flag was not populated: %q", overrideEnv["WEBKIT_DISABLE_COMPOSITING_MODE"])
	}
}
