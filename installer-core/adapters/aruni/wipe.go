package aruni

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
)

// wipeDataDirs is the exact profile and legacy data list from the previous
// Aruni uninstaller. Uninstall deletes these trees; install and upgrade do not.
func wipeDataDirs(local, roaming string) []string {
	return []string{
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
	}
}

func wipeViewCaches(roaming string) []string {
	return []string{
		filepath.Join(roaming, "Aruni Setup"),
		filepath.Join(roaming, "Uninstall Aruni.exe"),
		filepath.Join(roaming, "Uninstall AruniChromium.exe"),
	}
}

func wipeRegistryKeys() []string {
	return []string{
		`Software\AruniChromium`,
		`Software\Aruni`,
		`Software\Sonect`,
		`Software\Soulu`,
		`Software\Microsoft\Windows\CurrentVersion\Uninstall\AruniChromium`,
		`Software\Microsoft\Windows\CurrentVersion\Uninstall\Aruni`,
		`Software\Microsoft\Windows\CurrentVersion\Uninstall\Sonect`,
		`Software\Microsoft\Windows\CurrentVersion\Uninstall\Soulu`,
		`Software\Classes\AruniChromium.Url`,
		`Software\Classes\Aruni.Url`,
		`Software\Classes\Sonect.Url`,
		`Software\Classes\Soulu.Url`,
	}
}

func wipeRegisteredApps() []string {
	return []string{"AruniChromium", "Aruni", "Sonect", "Soulu"}
}

func safeWipePath(path, parent string) (string, error) {
	if strings.TrimSpace(path) == "" || strings.TrimSpace(parent) == "" {
		return "", fmt.Errorf("refusing to wipe an empty path")
	}
	clean := filepath.Clean(path)
	base := filepath.Clean(parent)
	if !filepath.IsAbs(clean) || !filepath.IsAbs(base) {
		return "", fmt.Errorf("wipe path must be absolute: %s", path)
	}
	if filepath.Dir(clean) == clean || filepath.Dir(base) == base {
		return "", fmt.Errorf("refusing to wipe a drive root")
	}
	if strings.EqualFold(clean, base) {
		return "", fmt.Errorf("refusing to wipe the parent folder %s", base)
	}
	rel, err := filepath.Rel(base, clean)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("wipe path %s is outside %s", clean, base)
	}
	if strings.Contains(rel, "..") {
		return "", fmt.Errorf("wipe path %s is outside %s", clean, base)
	}
	return clean, nil
}

func overlaps(a, b string) bool {
	left := strings.ToLower(filepath.Clean(a))
	right := strings.ToLower(filepath.Clean(b))
	sep := string(os.PathSeparator)
	return left == right || strings.HasPrefix(left, right+sep) || strings.HasPrefix(right, left+sep)
}

func wipeTree(path, parent string) error {
	clean, err := safeWipePath(path, parent)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(clean); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		log.Printf("aruni uninstall: cannot inspect %s: %v", clean, err)
		return nil
	}
	if err := os.RemoveAll(clean); err != nil {
		log.Printf("aruni uninstall: could not fully remove %s: %v", clean, err)
		scheduleDelete(clean)
	}
	return nil
}

func wipeKnownTrees(installDir, local, roaming string) error {
	if local == "" || roaming == "" {
		return fmt.Errorf("refusing to wipe data without Local and Roaming AppData paths")
	}
	for _, dir := range wipeDataDirs(local, roaming) {
		parent := local
		if strings.HasPrefix(strings.ToLower(filepath.Clean(dir)), strings.ToLower(filepath.Clean(roaming))+string(os.PathSeparator)) {
			parent = roaming
		}
		if overlaps(installDir, dir) {
			return fmt.Errorf("installation overlaps browser data: %s", dir)
		}
		if err := wipeTree(dir, parent); err != nil {
			return err
		}
	}
	return nil
}
