package aruni

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveInstallDirNeverUsesProfile(t *testing.T) {
	local := t.TempDir()
	profile := profileDir(local)
	if err := os.MkdirAll(profile, 0755); err != nil {
		t.Fatal(err)
	}
	got := resolveInstallDir(local, profile)
	if got != defaultInstallDir(local) {
		t.Fatalf("profile path accepted as install dir: %s", got)
	}
	nested := filepath.Join(profile, "User Data")
	if resolveInstallDir(local, nested) != defaultInstallDir(local) {
		t.Fatal("nested profile path accepted as install dir")
	}
	if !isProfilePath(profile, local) || !isProfilePath(nested, local) {
		t.Fatal("profile folder was not recognised")
	}
	if isProfilePath(defaultInstallDir(local), local) {
		t.Fatal("Programs\\Aruni treated as a profile folder")
	}
}

func TestResolveInstallDirKeepsPreviousLocation(t *testing.T) {
	local := t.TempDir()
	previous := filepath.Join(local, "Programs", "AruniChromium")
	if got := resolveInstallDir(local, previous); got != previous {
		t.Fatalf("previous install location lost: %s", got)
	}
	if got := resolveInstallDir(local, ""); got != defaultInstallDir(local) {
		t.Fatalf("default install dir: %s", got)
	}
}

func TestMigrateLegacyProfiles(t *testing.T) {
	local := t.TempDir()
	soulu := filepath.Join(local, "Soulu")
	if err := os.MkdirAll(filepath.Join(soulu, "User Data"), 0755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(soulu, "User Data", "Bookmarks")
	if err := os.WriteFile(marker, []byte("legacy"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyProfiles(local); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(profileDir(local), "User Data", "Bookmarks"))
	if err != nil || string(got) != "legacy" {
		t.Fatalf("Soulu profile was not migrated: %v %s", err, got)
	}
	if _, err := os.Stat(soulu); !os.IsNotExist(err) {
		t.Fatal("legacy Soulu profile remains after migration")
	}

	// Existing Aruni data wins; a leftover Sonect folder is left untouched.
	sonect := filepath.Join(local, "Sonect")
	if err := os.MkdirAll(sonect, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sonect, "keep.txt"), []byte("sonect"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := migrateLegacyProfiles(local); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(sonect, "keep.txt")); err != nil {
		t.Fatal("existing Aruni profile was overwritten")
	}
}

func TestMigratePrefersSonectOverSoulu(t *testing.T) {
	local := t.TempDir()
	for _, name := range []string{"Sonect", "Soulu"} {
		if err := os.MkdirAll(filepath.Join(local, name), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(local, name, "id.txt"), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrateLegacyProfiles(local); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(profileDir(local), "id.txt"))
	if err != nil || string(got) != "Sonect" {
		t.Fatalf("expected Sonect migration first, got %s (%v)", got, err)
	}
	if _, err := os.Stat(filepath.Join(local, "Soulu", "id.txt")); err != nil {
		t.Fatal("Soulu profile should remain when Sonect was migrated")
	}
}
