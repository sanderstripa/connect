package aruni

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	displayName     = "Aruni Preview"
	executableName  = "Aruni.exe"
	uninstallerName = "Uninstall Aruni.exe"
	internalID      = "AruniChromium"
	payloadProduct  = "aruni-native"
	profileFolder   = "Aruni"
)

func localAppData() string { return os.Getenv("LOCALAPPDATA") }

func defaultInstallDir(local string) string {
	return filepath.Join(local, "Programs", "Aruni")
}

func profileDir(local string) string {
	return filepath.Join(local, profileFolder)
}

func isProfilePath(dir, local string) bool {
	if local == "" || dir == "" {
		return false
	}
	clean := strings.ToLower(filepath.Clean(dir))
	for _, name := range []string{profileFolder, "AruniChromium", "Sonect", "Soulu"} {
		profile := strings.ToLower(filepath.Clean(filepath.Join(local, name)))
		if clean == profile || strings.HasPrefix(clean, profile+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

func usableInstallDir(dir, local string) bool {
	if dir == "" || isProfilePath(dir, local) {
		return false
	}
	clean := filepath.Clean(dir)
	return filepath.IsAbs(clean) && filepath.Dir(clean) != clean
}

// resolveInstallDir prefers a previously registered location and never returns
// the browser profile folder under LOCALAPPDATA.
func resolveInstallDir(local, previous string) string {
	if usableInstallDir(previous, local) {
		return filepath.Clean(previous)
	}
	return defaultInstallDir(local)
}

func migrateLegacyProfiles(local string) error {
	if local == "" {
		return nil
	}
	target := profileDir(local)
	if _, err := os.Stat(target); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	for _, legacy := range []string{"Sonect", "Soulu"} {
		source := filepath.Join(local, legacy)
		info, err := os.Stat(source)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		if !info.IsDir() {
			continue
		}
		return os.Rename(source, target)
	}
	return nil
}
