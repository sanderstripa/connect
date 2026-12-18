//go:build windows

package core

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/sys/windows"
)

// Keep the networking cmdlets resident in the authorized desktop helper.
// The scripts and route verification are unchanged. Only the repeated
// creation of PowerShell and autoloading of three modules are removed.
const routeWorkerScript = `
$ErrorActionPreference = 'Stop'
$env:PSModulePath = Join-Path $PSHOME 'Modules'
[Console]::InputEncoding = [System.Text.Encoding]::UTF8
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
try {
 Import-Module (Join-Path $PSHOME 'Modules\NetTCPIP\NetTCPIP.psd1') -ErrorAction Stop
 Import-Module (Join-Path $PSHOME 'Modules\DnsClient\DnsClient.psd1') -ErrorAction Stop
 Import-Module (Join-Path $PSHOME 'Modules\NetSecurity\NetSecurity.psd1') -ErrorAction Stop
} catch { [Console]::WriteLine($_.ToString()); exit 2 }
[Console]::WriteLine('CONNECT_ROUTE_READY')
while ($null -ne ($line = [Console]::ReadLine())) {
 $split = $line.Split(' ',2)
 if ($split.Length -ne 2) { exit 3 }
 $token = $split[0]
 try {
  $code = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($split[1]))
  & ([ScriptBlock]::Create($code)) | Out-String -Stream | ForEach-Object { [Console]::WriteLine($_) }
  [Console]::WriteLine("CONNECT_ROUTE_RESULT:${token}:OK")
 } catch {
  [Console]::WriteLine($_.ToString())
  [Console]::WriteLine("CONNECT_ROUTE_RESULT:${token}:ERROR")
 }
}
`

type windowsRouteWorker struct {
	cmd   *exec.Cmd
	input io.WriteCloser
	lines chan string
	stop  chan struct{}
	ready bool
}

var routeWorkerState struct {
	sync.Mutex
	worker *windowsRouteWorker
}

func startRouteWorker() (*windowsRouteWorker, error) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	// Windows PowerShell -EncodedCommand takes UTF-16LE.
	units, err := windows.UTF16FromString(routeWorkerScript)
	if err != nil {
		return nil, err
	}
	encoded := make([]byte, 0, (len(units)-1)*2)
	for _, u := range units[:len(units)-1] {
		encoded = append(encoded, byte(u), byte(u>>8))
	}
	cmd := exec.Command(filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(encoded))
	applyManagedProcessSysProcAttr(cmd)
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	cmd.Stderr = cmd.Stdout
	if err = cmd.Start(); err != nil {
		input.Close()
		output.Close()
		return nil, err
	}
	w := &windowsRouteWorker{cmd: cmd, input: input, lines: make(chan string, 64), stop: make(chan struct{})}
	go func() {
		scanner := bufio.NewScanner(output)
		scanner.Buffer(make([]byte, 4096), 256*1024)
		for scanner.Scan() {
			select {
			case w.lines <- scanner.Text():
			case <-w.stop:
				return
			}
		}
		close(w.lines)
	}()
	return w, nil
}
func (w *windowsRouteWorker) close() {
	close(w.stop)
	_ = w.input.Close()
	_ = w.cmd.Process.Kill()
	_ = w.cmd.Wait()
}
func warmWindowsRouteWorker() {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return
	}
	routeWorkerState.Lock()
	defer routeWorkerState.Unlock()
	if routeWorkerState.worker == nil {
		routeWorkerState.worker, _ = startRouteWorker()
	}
}
func closeWindowsRouteWorker() {
	routeWorkerState.Lock()
	defer routeWorkerState.Unlock()
	if w := routeWorkerState.worker; w != nil {
		w.close()
		routeWorkerState.worker = nil
	}
}

// used=false means no script has been sent, so the existing one-shot
// implementation may safely be used. Never retry a partially executed script.
func runWindowsRouteWorker(ctx context.Context, body string, logf func(string)) (used bool, err error) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return false, nil
	}
	routeWorkerState.Lock()
	defer routeWorkerState.Unlock()
	if err = ctx.Err(); err != nil {
		return true, err
	}
	w := routeWorkerState.worker
	if w == nil {
		w, err = startRouteWorker()
		if err != nil {
			return false, nil
		}
		routeWorkerState.worker = w
	}
	broken := func(e error) (bool, error) { w.close(); routeWorkerState.worker = nil; return true, e }
	// No route script has been written until the built-in networking
	// modules acknowledge startup. Older systems can use the existing path.
	for !w.ready {
		select {
		case <-ctx.Done():
			return broken(ctx.Err())
		case line, ok := <-w.lines:
			if !ok {
				w.close()
				routeWorkerState.worker = nil
				return false, nil
			}
			if line == "CONNECT_ROUTE_READY" {
				w.ready = true
			}
		}
	}
	nonce := make([]byte, 16)
	if _, err = rand.Read(nonce); err != nil {
		return false, nil
	}
	token := hex.EncodeToString(nonce)
	line := token + " " + base64.StdEncoding.EncodeToString([]byte(body)) + "\n"
	written := make(chan error, 1)
	go func() { _, e := io.WriteString(w.input, line); written <- e }()
	select {
	case <-ctx.Done():
		return broken(ctx.Err())
	case err = <-written:
		if err != nil {
			return broken(err)
		}
	}
	prefix := "CONNECT_ROUTE_RESULT:" + token + ":"
	var output []string
	for {
		select {
		case <-ctx.Done():
			return broken(ctx.Err())
		case line, ok := <-w.lines:
			if !ok {
				return broken(fmt.Errorf("Windows route worker exited: %s", strings.Join(output, "\n")))
			}
			if strings.HasPrefix(line, prefix) {
				if logf != nil {
					logf("[route] windows admin => " + strings.Join(output, "\n"))
				}
				if line == prefix+"OK" {
					return true, nil
				}
				return true, errors.New("Windows route worker: " + strings.Join(output, "\n"))
			}
			if len(output) < 256 {
				output = append(output, line)
			}
		}
	}
}
