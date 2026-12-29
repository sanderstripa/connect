//go:build windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/SUDOKU-ASCII/sudoku-desktop/internal/updates"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const appUninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\ConnectApp`

type stagedRestart struct {
	Executable, Package, Version string
	UI, Helper                   uint32
	Browser                      bool
}

func appUpdateProcessIDs() (uint32, uint32, error) {
	pid := uint32(os.Getpid())
	if len(os.Args) == 5 && os.Args[1] == "--network-helper" {
		ui, err := strconv.ParseUint(os.Args[4], 10, 32)
		return uint32(ui), pid, err
	}
	return pid, pid, nil
}
func browserProcessExists() (bool, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(snap)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		if strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "chrome.exe") {
			return true, nil
		}
	}
	if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return false, nil
	}
	return false, err
}
func withOriginalUser(token windows.Token, action func() error) error {
	var impersonation windows.Token
	if err := windows.DuplicateTokenEx(token, windows.TOKEN_QUERY|windows.TOKEN_IMPERSONATE, nil, windows.SecurityImpersonation, windows.TokenImpersonation, &impersonation); err != nil {
		return err
	}
	defer impersonation.Close()
	runtime.LockOSThread()
	if err := windows.SetThreadToken(nil, impersonation); err != nil {
		runtime.UnlockOSThread()
		return err
	}
	defer func() {
		if err := windows.RevertToSelf(); err != nil {
			os.Exit(1)
		}
		runtime.UnlockOSThread()
	}()
	return action()
}

// Only directories and files with trusted owners and no untrusted mutation
// rights may be accessed with the updater's elevated token.
func protectedAppPath(path string) error {
	trusted := func(s *windows.SID) bool {
		if s == nil {
			return false
		}
		return s.IsWellKnown(windows.WinBuiltinAdministratorsSid) || s.IsWellKnown(windows.WinLocalSystemSid) || s.String() == "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"
	}
	nearest := true
	for p := filepath.Clean(path); ; p = filepath.Dir(p) {
		ptr, err := windows.UTF16PtrFromString(p)
		if err != nil {
			return err
		}
		attrs, err := windows.GetFileAttributes(ptr)
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			if filepath.Dir(p) == p {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return fmt.Errorf("unsafe update path: %s", p)
		}
		sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			return err
		}
		owner, _, err := sd.Owner()
		if err != nil || !trusted(owner) {
			return fmt.Errorf("unprotected update owner: %s", p)
		}
		acl, _, err := sd.DACL()
		if err != nil || acl == nil {
			return fmt.Errorf("unprotected update ACL: %s", p)
		}
		// Ancestors must not permit removal or modification of an existing
		// protected child. Files and their immediate parent must also prevent
		// untrusted creation and modification of application files.
		mask := uint32(0x00010000 | 0x00040000 | 0x00080000 | 0x10000000 | 0x40000000 | 0x40)
		if nearest || strings.EqualFold(p, path) || strings.EqualFold(p, filepath.Dir(path)) {
			mask |= 0x116
		}
		for i := uint32(0); i < uint32(acl.AceCount); i++ {
			var ace *windows.ACCESS_ALLOWED_ACE
			if err = windows.GetAce(acl, i, &ace); err != nil {
				return err
			}
			if ace.Header.AceFlags&0x08 != 0 {
				continue
			}
			if ace.Header.AceType == 1 {
				continue
			}
			if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
				return fmt.Errorf("unsupported update ACL: %s", p)
			}
			sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
			if !trusted(sid) && uint32(ace.Mask)&mask != 0 {
				return fmt.Errorf("unprotected update path: %s", p)
			}
		}
		nearest = false
		if filepath.Dir(p) == p {
			break
		}
	}
	return nil
}
func updateUserExtension(token windows.Token) (string, error) {
	var local string
	err := withOriginalUser(token, func() error {
		var e error
		local, e = windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
		return e
	})
	if err != nil {
		return "", err
	}
	return filepath.Join(local, "Connect", "ChromeExtension"), nil
}
func hasExtension(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "manifest.json"))
	return err == nil
}
func updateUIExecutable(pid uint32) (string, error) {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(handle)
	path := make([]uint16, 32768)
	n := uint32(len(path))
	if err = windows.QueryFullProcessImageName(handle, 0, &path[0], &n); err != nil {
		return "", err
	}
	return filepath.Clean(windows.UTF16ToString(path[:n])), nil
}
func (a *App) preparePlatformUpdate(ctx context.Context, p *updates.AppPackage) (func() error, error) {
	ui, helper, err := appUpdateProcessIDs()
	if err != nil {
		return nil, err
	}
	exe, err := updateUIExecutable(ui)
	if err != nil {
		return nil, err
	}
	token, err := captureUpdateUIToken(ui, exe)
	if err != nil {
		return nil, err
	}
	defer token.Close()
	// A portable/custom installation writable by the original user can
	// be replaced under that user's token. Do not start elevated code
	// from such a directory; the staged helper is used instead.
	if err = protectedAppPath(exe); err != nil && token.IsElevated() {
		return nil, err
	}
	userExt, err := updateUserExtension(token)
	if err != nil {
		return nil, err
	}
	version := strings.TrimPrefix(p.Version, "v")
	root, packageDir, launcher, err := stageWindowsApplication(p)
	if err != nil {
		return nil, err
	}
	if err = cachePreviousApplication(root, exe, version); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	return func() error {
		unlock, err := lockVPNTransition()
		if err != nil {
			return err
		}
		defer unlock()
		if state := a.backend.GetState(); state.Running || state.CoreRunning || state.TunRunning {
			if err := a.backend.StopProxy(); err != nil {
				return fmt.Errorf("restore network before restarting: %w", err)
			}
		}
		state, err := contactVPNPeer("browser", "status", 2*time.Second)
		if err != nil {
			return err
		}
		var lease *chromeUpdateLease
		if state.ExtensionVersion != "" {
			lease, err = prepareChromeUpdate(version, contactVPNPeer)
			if err != nil {
				return err
			}
		} else if hasExtension(filepath.Join(filepath.Dir(exe), "ChromeExtension")) || hasExtension(userExt) {
			open, err := browserProcessExists()
			if err != nil {
				return err
			}
			if open {
				return errors.New("Chrome has not acknowledged the update")
			}
		}
		tx := stagedRestart{Executable: exe, Package: filepath.Base(packageDir), Version: version, UI: ui, Helper: helper, Browser: lease != nil}
		raw, err := json.Marshal(tx)
		if err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(root, "restart.json"), raw, 0600); err != nil {
			return err
		}
		for _, name := range []string{"ready", "go", "failure.txt"} {
			if err = os.Remove(filepath.Join(root, name)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		cmd := exec.Command(launcher, "--apply-staged-update")
		cmd.Dir = root
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if err = cmd.Start(); err != nil {
			if lease != nil {
				_ = lease.Cancel()
			}
			return err
		}
		ok := false
		defer func() {
			if !ok {
				_ = cmd.Process.Kill()
				if lease != nil && !lease.released {
					_ = lease.Cancel()
				}
			}
			_ = cmd.Process.Release()
		}()
		until := time.Now().Add(30 * time.Second)
		for time.Now().Before(until) {
			if message, e := os.ReadFile(filepath.Join(root, "failure.txt")); e == nil {
				return fmt.Errorf("update preflight: %s", message)
			}
			if _, err = os.Stat(filepath.Join(root, "ready")); err == nil {
				if lease != nil {
					if err = lease.Release(); err != nil {
						return err
					}
				}
				if err = os.WriteFile(filepath.Join(root, "go"), []byte("go"), 0600); err != nil {
					return err
				}
				ok = true
				return nil
			}
			time.Sleep(40 * time.Millisecond)
		}
		return errors.New("Update restart helper did not become ready")
	}, nil
}
func runStagedApplicationUpdate() bool {
	if len(os.Args) != 2 || os.Args[1] != "--apply-staged-update" {
		return false
	}
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(filepath.Base(exe), "ConnectUpdater.exe") {
		return true
	}
	root := filepath.Dir(exe)
	if err = verifyProtectedUpdateRoot(root); err != nil {
		return true
	}
	if err = applyStagedApplication(root); err != nil {
		_ = os.WriteFile(filepath.Join(root, "failure.txt"), []byte(err.Error()), 0600)
		os.Exit(1)
	}
	return true
}
func applyStagedApplication(root string) error {
	raw, err := os.ReadFile(filepath.Join(root, "restart.json"))
	if err != nil {
		return err
	}
	var spec stagedRestart
	if err = json.Unmarshal(raw, &spec); err != nil {
		return err
	}
	if !validExtensionVersion(spec.Version) || filepath.Base(spec.Package) != spec.Package || !strings.HasPrefix(spec.Package, "connect-update-") {
		return errors.New("invalid restart configuration")
	}
	protectedInstall := protectedAppPath(spec.Executable) == nil
	token, err := captureUpdateUIToken(spec.UI, spec.Executable)
	if err != nil {
		return err
	}
	defer token.Close()
	if !protectedInstall && token.IsElevated() {
		return errors.New("elevated UI cannot be safely restarted from an unprotected directory")
	}
	ui, err := windows.OpenProcess(windows.SYNCHRONIZE, false, spec.UI)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(ui)
	helper, err := windows.OpenProcess(windows.SYNCHRONIZE, false, spec.Helper)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(helper)
	userExt, err := updateUserExtension(token)
	if err != nil {
		return err
	}
	p, err := updates.LoadAppStage(filepath.Join(root, spec.Package))
	if err != nil {
		return err
	}
	if strings.TrimPrefix(p.Version, "v") != spec.Version {
		return errors.New("staged version mismatch")
	}
	access := func(path string, fn func() error) error {
		rel, err := filepath.Rel(userExt, path)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return withOriginalUser(token, fn)
		}
		if !protectedInstall {
			rel, e := filepath.Rel(filepath.Dir(spec.Executable), path)
			if e != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return errors.New("update target is outside the installation")
			}
			return withOriginalUser(token, fn)
		}
		if err = protectedAppPath(path); err != nil {
			return err
		}
		return fn()
	}
	// Validate the installation registry before asking the existing UI to exit.
	oldVersion := updates.AppVersion
	key, regErr := registry.OpenKey(registry.LOCAL_MACHINE, appUninstallKey, registry.QUERY_VALUE|registry.SET_VALUE)
	registered := false
	if regErr == nil {
		defer key.Close()
		dir, _, e := key.GetStringValue("InstallLocation")
		registered = e == nil && strings.EqualFold(filepath.Clean(dir), filepath.Dir(spec.Executable))
		if registered {
			oldVersion, _, err = key.GetStringValue("DisplayVersion")
			if err != nil {
				return err
			}
		}
	} else if !errors.Is(regErr, registry.ErrNotExist) {
		return regErr
	}
	if err = updates.CheckAppReplacement(p, filepath.Dir(spec.Executable), userExt, access); err != nil {
		return fmt.Errorf("verify update files before restart: %w", err)
	}
	// Do not close the existing UI until the original token has successfully
	// created a suspended application process on the interactive desktop.
	if err = preflightOriginalUI(spec.Executable, token); err != nil {
		return fmt.Errorf("verify restart before closing application: %w", err)
	}
	if err = os.WriteFile(filepath.Join(root, "ready"), []byte("ready"), 0600); err != nil {
		return err
	}
	until := time.Now().Add(15 * time.Second)
	for {
		if _, err = os.Stat(filepath.Join(root, "go")); err == nil {
			break
		}
		if time.Now().After(until) {
			return errors.New("restart cancelled")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if state, e := windows.WaitForSingleObject(ui, 60000); e != nil || state != windows.WAIT_OBJECT_0 {
		return errors.New("old application window did not exit")
	}
	if state, e := windows.WaitForSingleObject(helper, 60000); e != nil || state != windows.WAIT_OBJECT_0 {
		// Do not touch binaries while a network helper still holds them. It
		// has already restored networking before the restart was authorized.
		return errors.New("old network helper did not exit; application files were not changed")
	}
	// The browser release message is sent asynchronously. Let the old
	// native port close before trying to replace the executable.
	if spec.Browser {
		until := time.Now().Add(8 * time.Second)
		for {
			state, e := contactVPNPeer("browser", "status", time.Second)
			if e == nil && state.HostVersion == "" {
				break
			}
			if time.Now().After(until) {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	var transaction *updates.AppFileTransaction
	oldHelper, newHelper := spec.Executable, spec.Executable
	if !protectedInstall {
		oldHelper = filepath.Join(root, "ConnectUpdater.exe")
		newHelper = filepath.Join(root, spec.Package, "Connect.exe")
	}
	fail := func(cause error) error {
		// If Chrome has already loaded the replacement, release its native
		// host before rolling the application and extension back together.
		var reverse *chromeUpdateLease
		if spec.Browser {
			if peer, e := contactVPNPeer("browser", "status", time.Second); e == nil && peer.ExtensionVersion == spec.Version && spec.Version != oldVersion {
				reverse, e = prepareChromeUpdate(oldVersion, contactVPNPeer)
				if e == nil {
					e = reverse.Release()
				}
				if e != nil {
					cause = errors.Join(cause, fmt.Errorf("prepare Chrome rollback: %w", e))
					reverse = nil
				}
			}
		}
		if transaction != nil {
			if e := transaction.Rollback(); e != nil {
				return errors.Join(cause, e)
			}
		}
		if registered {
			if e := key.SetStringValue("DisplayVersion", oldVersion); e != nil {
				cause = errors.Join(cause, e)
			}
		}
		if reverse != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			e := reverse.WaitVerified(ctx)
			cancel()
			cause = errors.Join(cause, e)
		}
		// Record a transient failure for the relaunched old interface. The
		// write uses the original user token, not privileged arbitrary paths.
		_ = withOriginalUser(token, func() error {
			dir, e := os.UserConfigDir()
			if e != nil {
				return e
			}
			dir = filepath.Join(dir, "connect-app")
			if e = os.MkdirAll(dir, 0700); e != nil {
				return e
			}
			message := []byte(cause.Error())
			if len(message) > 8192 {
				message = message[:8192]
			}
			return os.WriteFile(filepath.Join(dir, "application-update-error.txt"), message, 0600)
		})
		if e := launchUpdatedApplicationWithHelper(spec.Executable, oldHelper, token, updates.AppVersion); e != nil {
			return errors.Join(cause, e)
		}
		return cause
	}
	transaction, err = updates.BeginAppFileTransactionWithAccess(p, filepath.Dir(spec.Executable), userExt, filepath.Join(root, "journal"), access)
	if err != nil {
		return fail(err)
	}
	if err = transaction.Apply(); err != nil {
		return fail(err)
	}
	if registered {
		if err = key.SetStringValue("DisplayVersion", spec.Version); err != nil {
			return fail(err)
		}
	}
	if spec.Browser {
		lease := &chromeUpdateLease{version: spec.Version, contact: contactVPNPeer, released: true}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		err = lease.WaitVerified(ctx)
		cancel()
		if err != nil {
			return fail(err)
		}
	}
	if err = launchUpdatedApplicationWithHelper(spec.Executable, newHelper, token, spec.Version); err != nil {
		return fail(err)
	}
	if err = transaction.Commit(); err != nil {
		// The verified startup already succeeded; the running executable must not
		// be replaced beneath it. Keep the durable journal for diagnosis.
		return fmt.Errorf("application launched, but journal commit failed: %w", err)
	}
	return nil
}

// Read the restart error using the UI user's token. A medium-integrity
// process cannot use a link in its profile to read elevated-only files.
func readPlatformUpdateFailure() string {
	ui, _, err := appUpdateProcessIDs()
	if err != nil {
		return ""
	}
	exe, err := updateUIExecutable(ui)
	if err != nil {
		return ""
	}
	token, err := captureUpdateUIToken(ui, exe)
	if err != nil {
		return ""
	}
	defer token.Close()
	var message string
	_ = withOriginalUser(token, func() error {
		root, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		path := filepath.Join(root, "connect-app", "application-update-error.txt")
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 8192 {
			return errors.New("invalid restart error record")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if len(data) > 8192 {
			return errors.New("invalid restart error record")
		}
		_ = f.Close()
		if err = os.Remove(path); err != nil {
			return err
		}
		message = string(data)
		return nil
	})
	return message
}
