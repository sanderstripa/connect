//go:build windows

// Package adaptertest exercises real Windows operations only on disposable GitHub runners.
package adaptertest

import (
	"bytes"
	"connect-installer.local/core/core"
	"connect-installer.local/core/installprefs"
	"connect-installer.local/core/products"
	"encoding/json"
	"golang.org/x/sys/windows/registry"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func Lifecycle(t *testing.T, id, executable string, newAdapter func() core.Adapter) {
	t.Helper()
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("CONNECT_INSTALLER_CI_TEST") != "1" {
		t.Skip("real installation test requires an explicitly enabled disposable GitHub runner")
	}
	root := t.TempDir()
	o := core.Options{Path: root, Desktop: true, StartMenu: true, Language: "ru", Theme: "light"}
	a := newAdapter()
	if err := a.Install(o); err != nil {
		t.Fatalf("clean install: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, executable)); err != nil {
		t.Fatal("application missing", err)
	}
	if id == "connect" {
		preferencePath := filepath.Join(root, installprefs.File)
		raw, err := os.ReadFile(preferencePath)
		var prefs installprefs.Preferences
		if err != nil || json.Unmarshal(raw, &prefs) != nil || !prefs.Valid() || prefs.Language != "ru" || prefs.Theme != "light" {
			t.Fatalf("initial language/theme handoff: %s (%v)", raw, err)
		}
		for _, shortcut := range []string{
			filepath.Join(os.Getenv("PUBLIC"), "Desktop", "Connect.lnk"),
			filepath.Join(os.Getenv("ProgramData"), `Microsoft\Windows\Start Menu\Programs\Connect\Connect.lnk`),
		} {
			if _, err := os.Stat(shortcut); err != nil {
				t.Fatal("shortcut missing", shortcut, err)
			}
			script := "$w=New-Object -ComObject WScript.Shell; $w.CreateShortcut(" + psQuote(shortcut) + ").TargetPath"
			got, e := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
			// WScript resolves DOS 8.3 paths to long paths; compare file identity.
			actual, actualErr := os.Stat(strings.TrimSpace(string(got)))
			expected, expectedErr := os.Stat(filepath.Join(root, executable))
			if e != nil || actualErr != nil || expectedErr != nil || !os.SameFile(actual, expected) {
				t.Fatalf("invalid shortcut target: %s (%v, %v, %v)", got, e, actualErr, expectedErr)
			}
		}
		if a.Progress().Percent != 100 {
			t.Fatal("successful install did not report 100 percent")
		}
		// Reinstall before the first launch must keep the original preference ID.
		repeat := o
		repeat.Language, repeat.Theme = "en", "dark"
		if err := newAdapter().Install(repeat); err != nil {
			t.Fatal("reinstall before initial launch", err)
		}
		got, err := os.ReadFile(preferencePath)
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatal("reinstall reset initial selection", err)
		}
		if _, err := os.Stat(filepath.Join(root, "ChromeExtension")); !os.IsNotExist(err) {
			t.Fatalf("clean install without Chrome opt-in: %v", err)
		}
		runKey, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.QUERY_VALUE|registry.SET_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		defer runKey.Close()
		want := `"` + filepath.Join(root, "Connect.exe") + `" --autostart`
		if got, _, err := runKey.GetStringValue("connect-app"); err != nil || got != want {
			t.Fatalf("clean install autostart: got %q, want %q, error %v", got, want, err)
		}
		if err := runKey.DeleteValue("connect-app"); err != nil {
			t.Fatal(err)
		}

	}
	regRoot, key := registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Uninstall\`+map[string]string{"connect": "ConnectApp", "screenshot": "Screenshot", "screencast": "Screencast", "torrent": "Torrent", "soulu": "Soulu", "aruni": "AruniChromium"}[id]
	if id == "connect" {
		regRoot = registry.LOCAL_MACHINE
	}
	k, err := registry.OpenKey(regRoot, key, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal("Windows registration missing", err)
	}
	location, _, err := k.GetStringValue("InstallLocation")
	k.Close()
	if err != nil || location != root {
		t.Fatal("registered installation path differs", location, err)
	}
	foreign := filepath.Join(root, "user-owned-sentinel.txt")
	sentinel := []byte("preserve user-owned bytes\n")
	if err = os.WriteFile(foreign, sentinel, 0600); err != nil {
		t.Fatal(err)
	}
	var profile string
	switch id {
	case "connect":
		profile = filepath.Join(os.Getenv("APPDATA"), "connect-app", "config.json")
	case "torrent":
		profile = filepath.Join(os.Getenv("LOCALAPPDATA"), "Torrent", "settings.txt")
	case "soulu":
		profile = filepath.Join(os.Getenv("LOCALAPPDATA"), "Soulu", "User Data", "installer-ci-sentinel.txt")
	case "aruni":
		profile = filepath.Join(os.Getenv("LOCALAPPDATA"), "Aruni", "User Data", "installer-ci-sentinel.txt")
	case "screencast":
		profile = filepath.Join(root, "models", "user-owned-model-sentinel.bin")
	}
	if profile != "" {
		original, e := os.ReadFile(profile)
		if e != nil && !os.IsNotExist(e) {
			t.Fatal(e)
		}
		if err = os.MkdirAll(filepath.Dir(profile), 0755); err != nil {
			t.Fatal(err)
		}
		payload := []byte("preserve existing profile\n")
		if id == "connect" {
			payload = []byte(`{"ui":{"language":"en","theme":"light","launchAtLogin":false}}`)
		}
		if id == "torrent" {
			payload = []byte(filepath.Join(os.Getenv("USERPROFILE"), "Downloads") + "\n0 1 1\n")
		}
		if err = os.WriteFile(profile, payload, 0600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if e == nil {
				os.WriteFile(profile, original, 0600)
			} else {
				os.Remove(profile)
			}
		})
		sentinelProfile := append([]byte(nil), payload...)
		defer func() {
			got, err := os.ReadFile(profile)
			if id == "aruni" {
				if !os.IsNotExist(err) {
					t.Error("uninstall kept the Aruni profile", err)
				}
				return
			}
			if err != nil || !bytes.Equal(got, sentinelProfile) {
				t.Error("profile/model changed during lifecycle", err)
			}
		}()
	}
	if id == "screenshot" || id == "screencast" {
		settings, value := `Software\SanderStripa\Screenshot`, "ThemeMode"
		if id == "screencast" {
			settings, value = `Software\Screencast`, "Theme"
		}
		preferences, e := registry.OpenKey(registry.CURRENT_USER, settings, registry.QUERY_VALUE|registry.SET_VALUE)
		if e != nil {
			t.Fatal(e)
		}
		previous, _, e := preferences.GetIntegerValue(value)
		if e != nil {
			preferences.Close()
			t.Fatal(e)
		}
		if e = preferences.SetDWordValue(value, 2); e != nil {
			preferences.Close()
			t.Fatal(e)
		}
		preferences.Close()
		t.Cleanup(func() {
			if k, e := registry.OpenKey(registry.CURRENT_USER, settings, registry.SET_VALUE); e == nil {
				k.SetDWordValue(value, uint32(previous))
				k.Close()
			}
		})
		defer func() {
			k, e := registry.OpenKey(registry.CURRENT_USER, settings, registry.QUERY_VALUE)
			if e != nil {
				t.Error(e)
				return
			}
			defer k.Close()
			v, _, e := k.GetIntegerValue(value)
			if e != nil || v != 2 {
				t.Error("saved appearance was reset", v, e)
			}
		}()
	}
	updater := newAdapter()
	var pinned, otherPinned string
	if id == "connect" {
		pins := filepath.Join(os.Getenv("APPDATA"), `Microsoft\Internet Explorer\Quick Launch\User Pinned\TaskBar`)
		if err = os.MkdirAll(pins, 0755); err != nil {
			t.Fatal(err)
		}
		pinned = filepath.Join(pins, "Connect-CI-Pinned-Test.lnk")
		otherPinned = filepath.Join(pins, "Connect-CI-Unrelated-Test.lnk")
		t.Cleanup(func() { _ = os.Remove(pinned); _ = os.Remove(otherPinned) })
		createShortcut(t, pinned, filepath.Join(root, executable), filepath.Join(root, executable)+",0")
		createShortcut(t, otherPinned, filepath.Join(os.Getenv("WINDIR"), "System32", "notepad.exe"), "shell32.dll,0")
	}
	o.Language = "en"
	o.Theme = "light"
	o.Chrome = id == "connect"
	if err = updater.Install(o); err != nil {
		t.Fatalf("update: %v", err)
	}
	if id == "connect" {
		if _, err := os.Stat(filepath.Join(root, "ChromeExtension", "manifest.json")); err != nil {
			t.Fatalf("Chrome opt-in did not install the extension: %v", err)
		}
		runKey, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.QUERY_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = runKey.GetStringValue("connect-app")
		runKey.Close()
		if err != registry.ErrNotExist {
			t.Fatalf("upgrade changed the user's autostart selection: %v", err)
		}
		iconPath := filepath.Join(root, "Connect-"+products.Version("connect")+".ico")
		if got, e := os.ReadFile(iconPath); e != nil || !bytes.Equal(got, products.VPNIconICO()) {
			t.Fatal("installed icon differs", e)
		}
		if got := shortcutIcon(t, pinned); !strings.EqualFold(got, iconPath+",0") {
			t.Fatalf("pinned icon not updated: %q", got)
		}
		if got := shortcutIcon(t, otherPinned); !strings.EqualFold(got, "shell32.dll,0") {
			t.Fatalf("unrelated pin changed: %q", got)
		}
	}
	if data, e := os.ReadFile(foreign); e != nil || !bytes.Equal(data, sentinel) {
		t.Fatal("update lost a user file", e)
	}
	if id == "aruni" && profile != "" {
		if _, err := os.Stat(profile); err != nil {
			t.Fatal("upgrade removed the Aruni profile", err)
		}
	}
	if err = updater.Remove(); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, err = os.Stat(filepath.Join(root, executable)); !os.IsNotExist(err) {
		t.Fatal("application still present after uninstall", err)
	}
	if data, e := os.ReadFile(foreign); e != nil || !bytes.Equal(data, sentinel) {
		t.Fatal("uninstall lost a user file", e)
	}
	if k, e := registry.OpenKey(regRoot, key, registry.QUERY_VALUE); e == nil {
		k.Close()
		t.Error("Installed Apps entry remains after uninstall")
	} else if e != registry.ErrNotExist {
		t.Error(e)
	}
	t.Log("real clean install, registered-path update, preserved user data and uninstall passed")
}

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
func createShortcut(t *testing.T, path, target, icon string) {
	t.Helper()
	script := "$w=New-Object -ComObject WScript.Shell; $l=$w.CreateShortcut(" + psQuote(path) + "); $l.TargetPath=" + psQuote(target) + "; $l.IconLocation=" + psQuote(icon) + "; $l.Save()"
	if out, err := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput(); err != nil {
		t.Fatalf("create pinned shortcut: %s: %v", out, err)
	}
}
func shortcutIcon(t *testing.T, path string) string {
	t.Helper()
	script := "$w=New-Object -ComObject WScript.Shell; $w.CreateShortcut(" + psQuote(path) + ").IconLocation"
	out, err := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
	if err != nil {
		t.Fatalf("read pinned shortcut: %s: %v", out, err)
	}
	return strings.TrimSpace(string(out))
}
