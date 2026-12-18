//go:build windows

package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/SUDOKU-ASCII/sudoku-desktop/internal/updates"
	"golang.org/x/sys/windows"
)

//go:embed all:extension
var localChromePackage embed.FS

type appRollbackRecord struct {
	Executable, Previous, Current, Package string
}

// Store the previous, installed application and its matching bundled
// Chrome files in the protected stage. Never elevate a user-writable copy.
func cachePreviousApplication(root, exe, targetVersion string) error {
	if protectedAppPath(exe) != nil {
		return nil
	}
	uninstaller := filepath.Join(filepath.Dir(exe), "Uninstall.exe")
	if _, err := os.Stat(uninstaller); os.IsNotExist(err) {
		// The original portable installation has no offline installer.
		return nil
	}
	if err := protectedAppPath(uninstaller); err != nil {
		return err
	}
	app, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	setup, err := os.ReadFile(uninstaller)
	if err != nil {
		return err
	}
	if !bytes.Contains(setup, app) {
		return errors.New("installed uninstaller does not match the application")
	}
	p := &updates.AppPackage{Version: updates.AppVersion, Files: map[string][]byte{"Connect.exe": app, "Uninstall.exe": setup}}
	err = fs.WalkDir(localChromePackage, "extension", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := localChromePackage.ReadFile(path)
		if err != nil {
			return err
		}
		p.Files["ChromeExtension/"+strings.TrimPrefix(path, "extension/")] = data
		return nil
	})
	if err != nil {
		return err
	}
	backups := filepath.Join(root, "rollback")
	dir, err := p.Stage(backups)
	if err != nil {
		return err
	}
	if _, err = updates.LoadAppStage(dir); err != nil {
		return err
	}
	rec := appRollbackRecord{Executable: exe, Previous: updates.AppVersion, Current: targetVersion, Package: filepath.Base(dir)}
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, "rollback.json"), raw, 0600)
}

func findPreviousAppPackage() (appRollbackRecord, string) {
	var best appRollbackRecord
	var dir string
	var newest int64
	ui, _, err := appUpdateProcessIDs()
	if err != nil {
		return best, dir
	}
	exe, err := updateUIExecutable(ui)
	if err != nil {
		return best, dir
	}
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return best, dir
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return best, dir
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), updateStagePrefix) {
			continue
		}
		root := filepath.Join(base, entry.Name())
		if verifyProtectedUpdateRoot(root) != nil {
			continue
		}
		committed, err := updates.AppJournalCommitted(filepath.Join(root, "journal"))
		if err != nil || !committed {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, "rollback.json"))
		if err != nil {
			continue
		}
		var r appRollbackRecord
		if json.Unmarshal(raw, &r) != nil || !strings.EqualFold(r.Executable, exe) || r.Current != updates.AppVersion || !validExtensionVersion(r.Previous) || filepath.Base(r.Package) != r.Package || !strings.HasPrefix(r.Package, "connect-update-") {
			continue
		}
		info, err := os.Stat(filepath.Join(root, "journal", "journal.json"))
		if err != nil || info.ModTime().UnixNano() <= newest {
			continue
		}
		newest = info.ModTime().UnixNano()
		best = r
		dir = filepath.Join(root, "rollback", r.Package)
	}
	return best, dir
}

func platformPreviousApp() string {
	r, _ := findPreviousAppPackage()
	return r.Previous
}

func prepareCachedAppPackage(ctx context.Context, version string, progress func(int64, int64)) (*updates.AppPackage, error) {
	r, dir := findPreviousAppPackage()
	if dir == "" || r.Previous != strings.TrimPrefix(version, "v") {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p, err := updates.LoadAppStage(dir)
	if err != nil {
		return nil, err
	}
	if strings.TrimPrefix(p.Version, "v") != r.Previous {
		return nil, errors.New("cached rollback version mismatch")
	}
	var total int64
	for _, data := range p.Files {
		total += int64(len(data))
	}
	if progress != nil {
		progress(total, total)
	}
	return p, nil
}
