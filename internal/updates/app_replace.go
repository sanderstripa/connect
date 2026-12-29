package updates

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// appReplacement describes only application-owned files. The caller must
// hold exclusive update access and provide trusted, non-writable privileged
// paths (or run without elevation). This does not manipulate browser profiles.
type AppFileAccess func(path string, action func() error) error

func directAppAccess(_ string, action func() error) error { return action() }

type appReplacement struct {
	target  string
	newData []byte
	oldData []byte
	existed bool
}

// planAppReplacement preserves both supported extension locations, without
// creating an extension in a location where the user did not install it.
// For portable app copies, the uninstaller is not added.
// CheckAppReplacement validates actual target paths and read permissions while
// the old UI is still alive, without changing application files.
func CheckAppReplacement(p *AppPackage, installDir, userExtension string, access AppFileAccess) error {
	_, err := planAppReplacementWithAccess(p, installDir, userExtension, access)
	return err
}

func planAppReplacement(p *AppPackage, installDir, userExtension string) ([]appReplacement, error) {
	return planAppReplacementWithAccess(p, installDir, userExtension, directAppAccess)
}
func planAppReplacementWithAccess(p *AppPackage, installDir, userExtension string, access AppFileAccess) ([]appReplacement, error) {
	if p == nil || !filepath.IsAbs(installDir) || (userExtension != "" && !filepath.IsAbs(userExtension)) {
		return nil, errors.New("invalid application update location")
	}
	if appVersionPattern.FindStringSubmatch(p.Version) == nil {
		return nil, errors.New("invalid application update version")
	}
	if len(p.Files["Connect.exe"]) == 0 || len(p.Files["Uninstall.exe"]) == 0 {
		return nil, errors.New("incomplete application update")
	}
	var plan []appReplacement
	seen := map[string]bool{}
	add := func(target string, data []byte, required bool) error {
		target = filepath.Clean(target)
		key := strings.ToLower(target)
		if seen[key] {
			return nil
		}
		seen[key] = true
		return access(target, func() error {
			if err := checkReplacementPath(target); err != nil {
				return err
			}
			entry := appReplacement{target: target, newData: data}
			old, err := os.ReadFile(target)
			if err == nil {
				entry.existed = true
				entry.oldData = old
			} else if !os.IsNotExist(err) || required {
				return err
			}
			plan = append(plan, entry)
			return nil
		})
	}
	roots := []string{filepath.Join(installDir, "ChromeExtension")}
	if userExtension != "" {
		roots = append(roots, userExtension)
	}
	names := make([]string, 0, len(p.Files))
	for name := range p.Files {
		if name == "Connect.exe" || name == "Uninstall.exe" {
			continue
		}
		if !strings.HasPrefix(name, "ChromeExtension/") {
			return nil, fmt.Errorf("unexpected application file: %s", name)
		}
		relative := strings.TrimPrefix(name, "ChromeExtension/")
		switch relative {
		case "manifest.json", "background.js", "popup.html", "popup.js", "style.css", "README.txt":
		default:
			if !extensionAssetPattern.MatchString(relative) {
				return nil, fmt.Errorf("unexpected extension file: %s", relative)
			}
		}
		names = append(names, relative)
	}
	for _, name := range []string{"manifest.json", "background.js", "popup.html", "popup.js", "style.css"} {
		if len(p.Files["ChromeExtension/"+name]) == 0 {
			return nil, fmt.Errorf("missing extension file: %s", name)
		}
	}
	// The manifest changes last within each extension directory.
	sort.Slice(names, func(i, j int) bool {
		if names[i] == "manifest.json" {
			return false
		}
		if names[j] == "manifest.json" {
			return true
		}
		return names[i] < names[j]
	})
	for _, root := range roots {
		manifest := filepath.Join(root, "manifest.json")
		err := access(manifest, func() error {
			if err := checkReplacementPath(manifest); err != nil {
				return err
			}
			_, err := os.Stat(manifest)
			return err
		})
		if os.IsNotExist(err) {
			continue
		} else if err != nil {
			return nil, err
		}
		for _, name := range names {
			if err := add(filepath.Join(root, filepath.FromSlash(name)), p.Files["ChromeExtension/"+name], false); err != nil {
				return nil, err
			}
		}
	}
	uninstaller := filepath.Join(installDir, "Uninstall.exe")
	err := access(uninstaller, func() error {
		if err := checkReplacementPath(uninstaller); err != nil {
			return err
		}
		_, err := os.Stat(uninstaller)
		return err
	})
	if err == nil {
		if err := add(uninstaller, p.Files["Uninstall.exe"], true); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if err := add(filepath.Join(installDir, "Connect.exe"), p.Files["Connect.exe"], true); err != nil {
		return nil, err
	}
	return plan, nil
}

// Reject symlinks, junctions and non-regular files before taking snapshots.
// The privileged caller must additionally protect the directories from
// concurrent mutation; these checks are not a substitute for an ACL.
func checkReplacementPath(target string) error {
	for p := filepath.Clean(target); ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 || (p == target && !info.Mode().IsRegular()) || (p != target && !info.IsDir()) {
				return fmt.Errorf("unsafe update path: %s", p)
			}
			if err := rejectReplacementReparsePoint(p); err != nil {
				return err
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return nil
}

// applyAppReplacement uses atomic per-file swaps, verifies the previous
// snapshot has not changed, then verifies every resulting file. It rolls back
// only its own successful writes if a swap or verification fails. The caller
// still needs a durable journal for recovery after a process/power failure.
func applyAppReplacement(plan []appReplacement, write func(string, []byte) error) error {
	return applyAppReplacementWithAccess(plan, write, directAppAccess)
}
func applyAppReplacementWithAccess(plan []appReplacement, write func(string, []byte) error, access AppFileAccess) error {
	for _, entry := range plan {
		if err := access(entry.target, func() error {
			if err := checkReplacementPath(entry.target); err != nil {
				return err
			}
			current, err := os.ReadFile(entry.target)
			if entry.existed {
				if err != nil || hash(current) != hash(entry.oldData) {
					return fmt.Errorf("installed file changed during update: %s", entry.target)
				}
			} else if !os.IsNotExist(err) {
				return fmt.Errorf("new update path already exists: %s", entry.target)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	var completed []appReplacement
	rollback := func(cause error) error {
		for i := len(completed) - 1; i >= 0; i-- {
			entry := completed[i]
			err := access(entry.target, func() error {
				if entry.existed {
					return writeAtomic(entry.target, entry.oldData)
				}
				return os.Remove(entry.target)
			})
			if err != nil {
				cause = errors.Join(cause, fmt.Errorf("rollback %s: %w", entry.target, err))
			}
		}
		return cause
	}
	for _, entry := range plan {
		if err := access(entry.target, func() error { return write(entry.target, entry.newData) }); err != nil {
			return rollback(fmt.Errorf("replace %s: %w", entry.target, err))
		}
		completed = append(completed, entry)
	}
	for _, entry := range completed {
		if err := access(entry.target, func() error {
			data, err := os.ReadFile(entry.target)
			if err != nil || hash(data) != hash(entry.newData) {
				return fmt.Errorf("replacement verification failed: %s", entry.target)
			}
			return nil
		}); err != nil {
			return rollback(err)
		}
	}
	return nil
}
