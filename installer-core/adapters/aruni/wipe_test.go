package aruni

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWipePathListMatchesLegacyUninstaller(t *testing.T) {
	local := filepath.Join(string(os.PathSeparator), "Users", "me", "AppData", "Local")
	roaming := filepath.Join(string(os.PathSeparator), "Users", "me", "AppData", "Roaming")
	got := append(wipeDataDirs(local, roaming), wipeViewCaches(roaming)...)
	want := []string{
		filepath.Join(local, "Aruni"),
		filepath.Join(roaming, "Aruni"),
		filepath.Join(local, "AruniUpdate"),
		filepath.Join(local, "AruniChromium"),
		filepath.Join(roaming, "AruniChromium"),
		filepath.Join(local, "Sonect"),
		filepath.Join(roaming, "Sonect"),
		filepath.Join(local, "SonectUpdate"),
		filepath.Join(local, "SonectChromium"),
		filepath.Join(roaming, "SonectChromium"),
		filepath.Join(local, "Soulu"),
		filepath.Join(roaming, "Soulu"),
		filepath.Join(roaming, "Aruni Setup"),
		filepath.Join(roaming, "Uninstall Aruni.exe"),
		filepath.Join(roaming, "Uninstall AruniChromium.exe"),
	}
	if len(got) != len(want) {
		t.Fatalf("wipe list length %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("wipe path %d = %s, want %s", i, got[i], want[i])
		}
	}
	for _, key := range []string{`Software\AruniChromium`, `Software\Classes\AruniChromium.Url`, `Software\Microsoft\Windows\CurrentVersion\Uninstall\AruniChromium`} {
		found := false
		for _, item := range wipeRegistryKeys() {
			if item == key {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing registry wipe key %s", key)
		}
	}
}

func TestSafeWipePathGuards(t *testing.T) {
	local := t.TempDir()
	if _, err := safeWipePath("", local); err == nil {
		t.Fatal("accepted empty wipe path")
	}
	if _, err := safeWipePath(local, local); err == nil {
		t.Fatal("accepted wiping the parent folder")
	}
	if _, err := safeWipePath(filepath.VolumeName(local)+string(os.PathSeparator), local); err == nil {
		t.Fatal("accepted wiping a drive root")
	}
	outside := filepath.Join(filepath.Dir(local), "other")
	if _, err := safeWipePath(outside, local); err == nil {
		t.Fatal("accepted a path outside the expected parent")
	}
	ok, err := safeWipePath(filepath.Join(local, "Aruni"), local)
	if err != nil || !strings.HasSuffix(ok, "Aruni") {
		t.Fatalf("rejected a known profile path: %v %s", err, ok)
	}
}

func TestWipeKnownTreesRemovesProfilesAndKeepsParent(t *testing.T) {
	root := t.TempDir()
	local := filepath.Join(root, "Local")
	roaming := filepath.Join(root, "Roaming")
	install := filepath.Join(local, "Programs", "Aruni")
	for _, dir := range []string{local, roaming, install, filepath.Join(local, "Aruni", "User Data"), filepath.Join(local, "Sonect"), filepath.Join(roaming, "Aruni Setup", "EBWebView")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(local, "Aruni", "User Data", "Bookmarks")
	if err := os.WriteFile(marker, []byte("profile"), 0600); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(local, "KeepMe")
	if err := os.MkdirAll(keep, 0755); err != nil {
		t.Fatal(err)
	}
	if err := wipeKnownTrees(install, local, roaming); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("profile survived uninstall wipe")
	}
	if _, err := os.Stat(filepath.Join(local, "Sonect")); !os.IsNotExist(err) {
		t.Fatal("legacy Sonect data survived uninstall wipe")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("wipe removed an unrelated Local AppData folder")
	}
	if _, err := os.Stat(local); err != nil {
		t.Fatal("wipe removed LOCALAPPDATA itself")
	}
}

func TestWipeRefusesInstallOverlap(t *testing.T) {
	root := t.TempDir()
	local := filepath.Join(root, "Local")
	roaming := filepath.Join(root, "Roaming")
	if err := os.MkdirAll(local, 0755); err != nil {
		t.Fatal(err)
	}
	if err := wipeKnownTrees(filepath.Join(local, "Aruni"), local, roaming); err == nil {
		t.Fatal("accepted an install dir inside the profile folder")
	}
}

func TestUpgradeKeepsProfile(t *testing.T) {
	local := t.TempDir()
	profile := filepath.Join(profileDir(local), "User Data", "Bookmarks")
	if err := os.MkdirAll(filepath.Dir(profile), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profile, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyProfiles(local); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(profile)
	if err != nil || string(got) != "keep" {
		t.Fatal("upgrade path removed the existing profile")
	}
}
