package mpvplugin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagerStatusPrefersPluginExecutable(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "unbox", "plugins", "mpv", "mpv.exe")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := newManager("windows", dir, func(string) (string, error) { return `C:\\system\\mpv.exe`, nil })
	got := m.Status()
	if !got.Available || got.Path != exe {
		t.Fatalf("Status = %+v", got)
	}
}

func TestManagerUnixReturnsInstallCommandWithoutRunningIt(t *testing.T) {
	for _, tc := range []struct{ goos, want string }{{"linux", "sudo apt install mpv"}, {"darwin", "brew install mpv"}} {
		m := newManager(tc.goos, t.TempDir(), func(string) (string, error) { return "", errors.New("missing") })
		got := m.Status()
		if got.Available || got.InstallMode != "command" || got.InstallCommand == "" {
			t.Fatalf("%s status = %+v", tc.goos, got)
		}
		if got.InstallCommand != tc.want {
			t.Fatalf("%s command = %q", tc.goos, got.InstallCommand)
		}
	}
}

func TestManagerDarwinFindsHomebrewMPVOutsideGUIPath(t *testing.T) {
	dir := t.TempDir()
	mpv := filepath.Join(dir, "opt", "homebrew", "bin", "mpv")
	if err := os.MkdirAll(filepath.Dir(mpv), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mpv, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := newManager("darwin", t.TempDir(), func(string) (string, error) {
		return "", errors.New("GUI 应用 PATH 中没有 Homebrew")
	})
	m.fallbackPaths = []string{filepath.Join(dir, "missing", "mpv"), mpv}

	got := m.Status()
	if !got.Available || got.Path != mpv {
		t.Fatalf("Status = %+v, want Homebrew fallback %q", got, mpv)
	}
}

func TestDarwinFallbackMPVPathsCoverCommonInstallLocations(t *testing.T) {
	got := strings.Join(darwinFallbackMPVPaths(), "\n")
	for _, want := range []string{
		"/opt/homebrew/bin/mpv",
		"/usr/local/bin/mpv",
		"/opt/local/bin/mpv",
		"/Applications/mpv.app/Contents/MacOS/mpv",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("macOS 探测路径缺少 %q，实际 %v", want, got)
		}
	}
}

func TestManagerInstallUnsupportedOSIsManual(t *testing.T) {
	m := newManager("plan9", t.TempDir(), func(string) (string, error) { return "", errors.New("missing") })
	if got := m.Status(); got.InstallMode != "manual" {
		t.Fatalf("status = %+v", got)
	}
	if _, err := m.Install(context.Background()); err == nil {
		t.Fatal("unsupported install should fail")
	}
}

func TestManagerStatusPrefersBundledExecutable(t *testing.T) {
	exeDir := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(filepath.Join(exeDir, "mpv"), 0o755); err != nil {
		t.Fatal(err)
	}
	bundled := filepath.Join(exeDir, "mpv", "mpv.exe")
	if err := os.WriteFile(bundled, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := executablePath
	executablePath = func() (string, error) { return filepath.Join(exeDir, "unbox.exe"), nil }
	t.Cleanup(func() { executablePath = orig })
	// lookPath 返回一个「系统 mpv」，确保内嵌优先于系统。
	m := newManager("windows", t.TempDir(), func(string) (string, error) { return `C:\system\mpv.exe`, nil })
	got := m.Status()
	if !got.Available || got.Path != bundled {
		t.Fatalf("Status = %+v, want bundled %q", got, bundled)
	}
}
