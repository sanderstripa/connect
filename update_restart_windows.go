//go:build windows

package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// captureUpdateUIToken must run while the old UI is still alive. The caller
// supplies the already-verified installed application path, never a path
// taken directly from a frontend request.
func captureUpdateUIToken(pid uint32, installedExe string) (windows.Token, error) {
	if pid == 0 || !filepath.IsAbs(installedExe) || !strings.EqualFold(filepath.Base(installedExe), "Connect.exe") {
		return 0, errors.New("invalid update UI process")
	}
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(proc)
	image := make([]uint16, 32768)
	size := uint32(len(image))
	if err = windows.QueryFullProcessImageName(proc, 0, &image[0], &size); err != nil {
		return 0, err
	}
	if !strings.EqualFold(filepath.Clean(windows.UTF16ToString(image[:size])), filepath.Clean(installedExe)) {
		return 0, errors.New("restart UI process is not the installed application")
	}
	var token windows.Token
	if err = windows.OpenProcessToken(proc, windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE|windows.TOKEN_ASSIGN_PRIMARY, &token); err != nil {
		return 0, err
	}
	defer token.Close()
	actual, err := token.GetTokenUser()
	if err != nil {
		return 0, err
	}
	self, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return 0, err
	}
	if !actual.User.Sid.Equals(self.User.Sid) {
		return 0, errors.New("restart UI belongs to a different account")
	}
	var primary windows.Token
	if err = windows.DuplicateTokenEx(token, windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE|windows.TOKEN_ASSIGN_PRIMARY, nil, windows.SecurityImpersonation, windows.TokenPrimary, &primary); err != nil {
		return 0, err
	}
	return primary, nil
}

// launchUpdatedApplication preserves the old UI's privilege level. When
// the old UI was not elevated, launch it suspended with the original user
// token, start the new elevated helper using the updater's existing
// privileges, then resume the UI. No visible installer or second UAC prompt.
// The calling updater must have already verified/replaced the executable
// and must rollback if this launch fails.
func launchUpdatedApplication(executable string, uiToken windows.Token, expectedVersion string) error {
	return launchUpdatedApplicationWithHelper(executable, executable, uiToken, expectedVersion)
}
func launchUpdatedApplicationWithHelper(executable, helperExecutable string, uiToken windows.Token, expectedVersion string) error {
	if err := protectedAppPath(helperExecutable); err != nil {
		// A verified, protected staged copy (not a user-controlled installed
		// executable) may be used for the elevated network helper.
		if err = verifyProtectedUpdateRoot(filepath.Dir(helperExecutable)); err != nil {
			if err = verifyProtectedUpdateRoot(filepath.Dir(filepath.Dir(helperExecutable))); err != nil {
				return err
			}
		}
	}

	if !validExtensionVersion(expectedVersion) || !windows.GetCurrentProcessToken().IsElevated() || uiToken == 0 || !filepath.IsAbs(executable) || !strings.EqualFold(filepath.Base(executable), "Connect.exe") {
		return errors.New("invalid privileged application restart")
	}
	if uiToken.IsElevated() {
		if err := protectedAppPath(executable); err != nil {
			return err
		}
		cmd := exec.Command(executable)
		cmd.Dir = filepath.Dir(executable)
		if err := cmd.Start(); err != nil {
			return err
		}
		defer cmd.Process.Release()
		process, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(cmd.Process.Pid))
		if err != nil {
			_ = cmd.Process.Kill()
			return err
		}
		defer windows.CloseHandle(process)
		if err = waitUpdatedDesktopWindow(process, uint32(cmd.Process.Pid), expectedVersion); err != nil {
			_ = cmd.Process.Kill()
			_, _ = windows.WaitForSingleObject(process, 10000)
			return err
		}
		return nil
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return err
	}
	token := hex.EncodeToString(secret)
	process, err := createSuspendedUserProcess(executable, uiToken, []string{executable, "--resume-helper", token})
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process.Process)
	defer windows.CloseHandle(process.Thread)
	success := false
	defer func() {
		if !success {
			_ = windows.TerminateProcess(process.Process, 1)
		}
	}()
	pipe := `\\.\pipe\connect-network-` + token
	helper := exec.Command(helperExecutable, "--network-helper", pipe, token, fmt.Sprint(process.ProcessId))
	helper.Dir = filepath.Dir(helperExecutable)
	// The helper inherits the updater's elevated token; the UI retains its
	// original medium-integrity token and attaches to this exact private pipe.
	helper.Env = os.Environ()
	if err = helper.Start(); err != nil {
		return err
	}
	// Kill the failed UI first and let its network helper exit before
	// returning to the rollback transaction. Otherwise the new helper keeps
	// Connect.exe locked while the updater is trying to restore it.
	defer func() {
		if success {
			_ = helper.Process.Release()
			return
		}
		_ = windows.TerminateProcess(process.Process, 1)
		_, _ = windows.WaitForSingleObject(process.Process, 10000)
		done := make(chan struct{})
		go func() { _ = helper.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
		}
	}()
	if _, err = windows.ResumeThread(process.Thread); err != nil {
		return err
	}
	if err = waitUpdatedDesktopWindow(process.Process, process.ProcessId, expectedVersion); err != nil {
		return err
	}
	success = true
	return nil
}

func waitUpdatedDesktop(process windows.Handle, expectedVersion string) error {
	return waitUpdatedDesktopWindow(process, 0, expectedVersion)
}

// The helper can advertise a version before WebView has rendered. Verify
// the replacement UI itself became visible before committing the update.
func waitUpdatedDesktopWindow(process windows.Handle, pid uint32, expectedVersion string) error {
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		state, err := windows.WaitForSingleObject(process, 0)
		if err != nil {
			return err
		}
		if state == windows.WAIT_OBJECT_0 {
			return errors.New("updated application exited before startup")
		}
		peer, err := contactVPNPeer("desktop", "status", time.Second)
		if err == nil && peer.HostVersion == expectedVersion && (pid == 0 || updatedWindowVisible(pid)) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("updated application did not show its window with the expected version")
}

var updateWindowUser32 = windows.NewLazySystemDLL("user32.dll")
var updateWindowThreadPID = updateWindowUser32.NewProc("GetWindowThreadProcessId")
var updateWindowIsVisible = updateWindowUser32.NewProc("IsWindowVisible")
var updateWindowTitle = updateWindowUser32.NewProc("GetWindowTextW")
var updateWindowEnum = updateWindowUser32.NewProc("EnumWindows")
var updateWindowSearchMu sync.Mutex
var updateWindowFound atomic.Bool
var updateWindowCallback = windows.NewCallback(func(hwnd uintptr, pid uintptr) uintptr {
	var owner uint32
	updateWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&owner)))
	if owner != uint32(pid) {
		return 1
	}
	if result, _, _ := updateWindowIsVisible.Call(hwnd); result == 0 {
		return 1
	}
	var name [128]uint16
	updateWindowTitle.Call(hwnd, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	if windows.UTF16ToString(name[:]) != "Connect" {
		return 1
	}
	updateWindowFound.Store(true)
	return 0
})

func updatedWindowVisible(pid uint32) bool {
	updateWindowSearchMu.Lock()
	defer updateWindowSearchMu.Unlock()
	updateWindowFound.Store(false)
	updateWindowEnum.Call(updateWindowCallback, uintptr(pid))
	return updateWindowFound.Load()
}

// Create the replacement under the exact original user's primary token.
// CreateProcessWithTokenW can fail for a filtered interactive token; use
// CreateProcessAsUserW with that same token as an independent alternative.
// Neither path substitutes the elevated updater token.
func createSuspendedUserProcess(executable string, uiToken windows.Token, args []string) (windows.ProcessInformation, error) {
	var process windows.ProcessInformation
	app, err := windows.UTF16PtrFromString(executable)
	if err != nil {
		return process, err
	}
	command, err := windows.UTF16FromString(windows.ComposeCommandLine(args))
	if err != nil {
		return process, err
	}
	dir, err := windows.UTF16PtrFromString(filepath.Dir(executable))
	if err != nil {
		return process, err
	}
	desktop, _ := windows.UTF16PtrFromString(`winsta0\default`)
	var env *uint16
	if err = windows.CreateEnvironmentBlock(&env, uiToken, false); err != nil {
		return process, err
	}
	defer windows.DestroyEnvironmentBlock(env)
	startup := windows.StartupInfo{Cb: uint32(unsafe.Sizeof(windows.StartupInfo{})), Desktop: desktop}
	create := windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateProcessWithTokenW")
	if err = create.Find(); err == nil {
		result, _, callErr := create.Call(uintptr(uiToken), 0, uintptr(unsafe.Pointer(app)), uintptr(unsafe.Pointer(&command[0])),
			uintptr(windows.CREATE_SUSPENDED|windows.CREATE_UNICODE_ENVIRONMENT), uintptr(unsafe.Pointer(env)), uintptr(unsafe.Pointer(dir)), uintptr(unsafe.Pointer(&startup)), uintptr(unsafe.Pointer(&process)))
		if result != 0 {
			return process, nil
		}
		err = callErr
	}
	original := err
	// Win32 may modify the command-line buffer even on failure.
	command, err = windows.UTF16FromString(windows.ComposeCommandLine(args))
	if err != nil {
		return process, err
	}
	process = windows.ProcessInformation{}
	err = windows.CreateProcessAsUser(uiToken, app, &command[0], nil, nil, false, windows.CREATE_SUSPENDED|windows.CREATE_UNICODE_ENVIRONMENT, env, dir, &startup, &process)
	if err != nil {
		return process, fmt.Errorf("restart user interface with original token: %w", errors.Join(original, err))
	}
	return process, nil
}

func preflightOriginalUI(executable string, token windows.Token) error {
	if token.IsElevated() {
		return nil
	}
	process, err := createSuspendedUserProcess(executable, token, []string{executable})
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process.Process)
	defer windows.CloseHandle(process.Thread)
	if err = windows.TerminateProcess(process.Process, 1); err != nil {
		return err
	}
	state, err := windows.WaitForSingleObject(process.Process, 10000)
	if err != nil {
		return err
	}
	if state != windows.WAIT_OBJECT_0 {
		return errors.New("preflight UI did not terminate")
	}
	return nil
}
