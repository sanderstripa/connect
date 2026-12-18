//go:build windows

package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/SUDOKU-ASCII/sudoku-desktop/internal/updates"
	"golang.org/x/sys/windows"
)

const updateStagePrefix = "Connect-update-"

// ProgramData is resolved from the OS, not a mutable environment variable.
// A new directory receives its admin-only protected DACL at creation time;
// there is no interval when a medium-integrity process can alter staged
// binaries before they are executed by the already-elevated helper.
func secureUpdateStageRoot() (string, error) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return "", errors.New("update staging requires the authorized network helper")
	}
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return "", err
	}
	if err = checkUpdateDirectoryPath(base); err != nil {
		return "", err
	}
	descriptor, err := windows.SecurityDescriptorFromString("O:BAG:BAD:P(A;OICI;FA;;;BA)(A;OICI;FA;;;SY)")
	if err != nil {
		return "", err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: descriptor}
	for i := 0; i < 5; i++ {
		random := make([]byte, 16)
		if _, err = rand.Read(random); err != nil {
			return "", err
		}
		root := filepath.Join(base, updateStagePrefix+hex.EncodeToString(random))
		path, err := windows.UTF16PtrFromString(root)
		if err != nil {
			return "", err
		}
		if err = windows.CreateDirectory(path, &sa); err == nil {
			return root, nil
		}
		if !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return "", err
		}
	}
	return "", errors.New("could not create protected update stage")
}

func checkUpdateDirectoryPath(dir string) error {
	if !filepath.IsAbs(dir) || strings.HasPrefix(dir, `\\`) {
		return errors.New("invalid update directory")
	}
	for p := filepath.Clean(dir); ; p = filepath.Dir(p) {
		ptr, err := windows.UTF16PtrFromString(p)
		if err != nil {
			return err
		}
		attrs, err := windows.GetFileAttributes(ptr)
		if err != nil {
			return err
		}
		if attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return fmt.Errorf("unsafe update directory: %s", p)
		}
		if filepath.Dir(p) == p {
			break
		}
	}
	return nil
}

// Prepare the protected files and a copy of the running updater. Starting
// that process is separate, so the existing UI remains open until the user
// explicitly presses the approved restart button.
func stageWindowsApplication(p *updates.AppPackage) (root, packageDir, launcher string, err error) {
	root, err = secureUpdateStageRoot()
	if err != nil {
		return
	}
	successful := false
	defer func() {
		if !successful {
			_ = os.RemoveAll(root)
		}
	}()
	packageDir, err = p.Stage(root)
	if err != nil {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	bytes, err := os.ReadFile(exe)
	if err != nil {
		return
	}
	launcher = filepath.Join(root, "ConnectUpdater.exe")
	err = os.WriteFile(launcher, bytes, 0600)
	if err != nil {
		return
	}
	successful = true
	return
}
