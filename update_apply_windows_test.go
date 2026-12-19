//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/SUDOKU-ASCII/sudoku-desktop/internal/updates"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// This test runs after the actual installer and desktop executable are
// built. It exercises a real protected restart with an isolated installation
// and data directories. With CONNECT_TEST_LIVE_CHROME it launches a
// distinct compiled old version and a real Chromium service worker.
func TestPackagedApplicationProtectedRestart(t *testing.T) {
	if os.Getenv("CONNECT_TEST_PACKAGED_RESTART") != "1" {
		t.Skip("requires built Windows distribution")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("packaged restart test must run elevated")
	}
	local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Preserve the installed Playwright browser location before isolating
	// LOCALAPPDATA for the old/new CONNECT test processes.
	if os.Getenv("PLAYWRIGHT_BROWSERS_PATH") == "" {
		t.Setenv("PLAYWRIGHT_BROWSERS_PATH", filepath.Join(os.Getenv("LOCALAPPDATA"), "ms-playwright"))
	}
	if hasExtension(filepath.Join(local, "Connect", "ChromeExtension")) {
		t.Fatal("refusing to test with a real user extension installed")
	}
	programFiles, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(programFiles, "Connect-CI-")
	if err != nil {
		t.Fatal(err)
	}
	defer removeRestartFixture(t, dir)
	root, err := secureUpdateStageRoot()
	if err != nil {
		t.Fatal(err)
	}
	defer removeRestartFixture(t, root)
	dataDir, err := os.MkdirTemp("", "connect-restart-ci-")
	if err != nil {
		t.Fatal(err)
	}
	defer removeRestartFixture(t, dataDir)
	t.Setenv("APPDATA", filepath.Join(dataDir, "roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(dataDir, "local"))
	for _, p := range []string{os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA")} {
		if err = os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(os.Getenv("APPDATA"), "user-data-sentinel")
	if err = os.WriteFile(marker, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	app, err := os.ReadFile("build/bin/Connect.exe")
	if err != nil {
		t.Fatal(err)
	}
	setup, err := os.ReadFile("build/bin/Connect-Setup.exe")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"Connect.exe": app, "Uninstall.exe": setup}
	if err = fs.WalkDir(chromeExtension, "extension", func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			return nil
		}
		content, e := chromeExtension.ReadFile(path)
		if e != nil {
			return e
		}
		name := "ChromeExtension/" + strings.TrimPrefix(path, "extension/")
		files[name] = content
		target := filepath.Join(dir, filepath.FromSlash(name))
		if e = os.MkdirAll(filepath.Dir(target), 0700); e != nil {
			return e
		}
		return os.WriteFile(target, content, 0600)
	}); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "Connect.exe")
	liveChrome := os.Getenv("CONNECT_TEST_LIVE_CHROME") == "1"
	oldVersion := updates.AppVersion
	oldApp := append(append([]byte(nil), app...), []byte("old CI build sentinel")...)
	if liveChrome {
		oldVersion = "0.0.1"
		oldApp, err = os.ReadFile("build/bin/Connect-CI-Old.exe")
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "ChromeExtension", "manifest.json")
		var manifest map[string]any
		if err = json.Unmarshal(files["ChromeExtension/manifest.json"], &manifest); err != nil {
			t.Fatal(err)
		}
		manifest["version"] = oldVersion
		raw, _ := json.Marshal(manifest)
		if err = os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}

	// Keep the PE runnable while making the old file distinguishable from
	// the expected package, so the test cannot pass without replacement.
	if err = os.WriteFile(exe, oldApp, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "Uninstall.exe"), setup, 0600); err != nil {
		t.Fatal(err)
	}
	if err = protectedAppPath(exe); err != nil {
		t.Fatal(err)
	}
	p := &updates.AppPackage{Version: updates.AppVersion, Files: files}
	staged, err := p.Stage(root)
	if err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(root, "ConnectUpdater.exe")
	if err = os.WriteFile(launcher, oldApp, 0600); err != nil {
		t.Fatal(err)
	}
	old := exec.Command(exe)
	old.Dir = dir
	if err = old.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = old.Process.Kill(); _ = old.Wait() }()
	oldHandle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(old.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(oldHandle)
	// Wait until the actual desktop helper advertises its version.
	if err = waitUpdatedDesktop(oldHandle, oldVersion); err != nil {
		t.Fatal(err)
	}
	var lease *chromeUpdateLease
	if liveChrome {
		stop, err := startLiveChromeUpdateFixture(t, exe, dataDir, oldVersion)
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		until := time.Now().Add(60 * time.Second)
		for {
			state, e := contactVPNPeer("browser", "status", time.Second)
			if _, readyErr := os.Stat(filepath.Join(dataDir, "chrome-fixture-ready")); readyErr == nil && e == nil && state.ExtensionVersion == oldVersion && state.HostVersion == oldVersion {
				break
			}
			if time.Now().After(until) {
				t.Fatalf("old browser worker did not report versions: %v %v", state, e)
			}
			time.Sleep(250 * time.Millisecond)
		}
		lease, err = prepareChromeUpdate(updates.AppVersion, contactVPNPeer)
		if err != nil {
			t.Fatal(err)
		}
	}
	spec := stagedRestart{Executable: exe, Package: filepath.Base(staged), Version: updates.AppVersion, UI: uint32(old.Process.Pid), Helper: uint32(old.Process.Pid), Browser: liveChrome}
	raw, _ := json.Marshal(spec)
	if err = os.WriteFile(filepath.Join(root, "restart.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	updater := exec.Command(launcher, "--apply-staged-update")
	updater.Dir = root
	if err = updater.Start(); err != nil {
		t.Fatal(err)
	}
	done := false
	defer func() {
		if !done {
			_ = updater.Process.Kill()
			_ = updater.Wait()
		}
	}()
	deadline := time.Now().Add(45 * time.Second)
	for {
		if _, err = os.Stat(filepath.Join(root, "ready")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			failure, _ := os.ReadFile(filepath.Join(root, "failure.txt"))
			t.Fatalf("updater not ready: %s", failure)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if lease != nil {
		if err = lease.Release(); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile(filepath.Join(root, "go"), []byte("go"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = old.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	// The new process is owned by this test fixture and must be stopped before
	// cleanup, even when a verification assertion fails.
	defer stopFixtureApplication(exe)
	if err = updater.Wait(); err != nil {
		t.Fatal(err)
	}
	done = true
	if failure, e := os.ReadFile(filepath.Join(root, "failure.txt")); e == nil {
		t.Fatalf("application restart failed: %s", failure)
	}
	if liveChrome {
		state, e := contactVPNPeer("browser", "status", time.Second)
		if e != nil || state.ExtensionVersion != updates.AppVersion || state.HostVersion != updates.AppVersion {
			t.Fatalf("updated browser worker not confirmed: %v %v", state, e)
		}
		if e = os.WriteFile(filepath.Join(dataDir, "chrome-verify-request"), []byte("verify"), 0600); e != nil {
			t.Fatal(e)
		}
		until := time.Now().Add(45 * time.Second)
		for {
			if _, e = os.Stat(filepath.Join(dataDir, "chrome-confirmed")); e == nil {
				break
			}
			if time.Now().After(until) {
				t.Fatal("Chrome worker reload did not preserve storage")
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	if failure, e := os.ReadFile(filepath.Join(root, "failure.txt")); e == nil {
		t.Fatalf("application restart failed: %s", failure)
	}
	actual, err := os.ReadFile(exe)
	if err != nil || !bytes.Equal(actual, app) {
		t.Fatal("packaged executable was not replaced", err)
	}
	journal, err := os.ReadFile(filepath.Join(root, "journal", "journal.json"))
	if err != nil {
		t.Fatal(err)
	}
	var j struct{ Committed bool }
	if err = json.Unmarshal(journal, &j); err != nil || !j.Committed {
		t.Fatal("transaction was not committed", err)
	}
	got, err := os.ReadFile(marker)
	if err != nil || string(got) != "preserve" {
		t.Fatal("user data changed", err)
	}
}
func stopFixtureApplication(exe string) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if !strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), "Connect.exe") {
			continue
		}
		p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, e.ProcessID)
		if err != nil {
			continue
		}
		path := make([]uint16, 32768)
		n := uint32(len(path))
		if windows.QueryFullProcessImageName(p, 0, &path[0], &n) == nil && strings.EqualFold(windows.UTF16ToString(path[:n]), exe) {
			_ = windows.TerminateProcess(p, 0)
			_, _ = windows.WaitForSingleObject(p, 10000)
		}
		windows.CloseHandle(p)
	}
}

func startLiveChromeUpdateFixture(t *testing.T, exe, dataDir, oldVersion string) (func(), error) {
	hostPath := filepath.Join(dataDir, "native-host.json")
	raw, _ := json.Marshal(map[string]any{"name": "com.sanderstripa.connect", "description": "CI Connect host", "type": "stdio", "path": exe, "allowed_origins": []string{chromeOrigin}})
	if err := os.WriteFile(hostPath, raw, 0600); err != nil {
		return nil, err
	}
	keys := []string{chromeRegistration, `Software\Chromium\NativeMessagingHosts\com.sanderstripa.connect`}
	var created []string
	cleanup := func() {
		for _, key := range created {
			_ = registry.DeleteKey(registry.CURRENT_USER, key)
		}
	}
	for _, key := range keys {
		k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
		if err == nil {
			k.Close()
			cleanup()
			return nil, fmt.Errorf("refusing to alter an existing Chrome registration")
		}
		if err != registry.ErrNotExist {
			cleanup()
			return nil, err
		}
		k, _, err = registry.CreateKey(registry.CURRENT_USER, key, registry.SET_VALUE)
		if err != nil {
			cleanup()
			return nil, err
		}
		created = append(created, key)
		err = k.SetStringValue("", hostPath)
		k.Close()
		if err != nil {
			cleanup()
			return nil, err
		}
	}
	command := exec.Command("node", "scripts/test-chrome-live-update.mjs", filepath.Join(filepath.Dir(exe), "ChromeExtension"), dataDir, oldVersion, updates.AppVersion)
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	stdin, err := command.StdinPipe()
	if err != nil {
		cleanup()
		return nil, err
	}
	if err = command.Start(); err != nil {
		stdin.Close()
		cleanup()
		return nil, err
	}
	return func() {
		_, _ = io.WriteString(stdin, "stop\n")
		stdin.Close()
		done := make(chan struct{})
		go func() { _ = command.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			_ = command.Process.Kill()
			<-done
		}
		cleanup()
	}, nil
}

// WebView2 and Chromium release their profile handles asynchronously after
// the fixture application exits; wait for those handles, rather than
// treating a transient directory lock as an update failure.
func removeRestartFixture(t *testing.T, dir string) {
	t.Helper()
	var err error
	deadline := time.Now().Add(20 * time.Second)
	for {
		if err = os.RemoveAll(dir); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Errorf("fixture cleanup %s: %v", dir, err)
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
}
