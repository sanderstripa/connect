//go:build windows

package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/SUDOKU-ASCII/sudoku-desktop/internal/core"
	"github.com/SUDOKU-ASCII/sudoku-desktop/internal/updates"
	"golang.org/x/sys/windows"
)

// Both updater invocations run the distributed application as the actual
// privileged helper. On this disposable runner a suspended UI process stands
// in for the existing window during handoff. The updater launches and verifies
// a real replacement window before committing the transaction.
func TestWindowsLiveApplicationUpdate(t *testing.T) {
	fixtures := os.Getenv("CONNECT_TEST_UPDATE_ASSETS")
	if fixtures == "" {
		t.Skip("requires isolated Windows release packages")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("live updater test requires an elevated Windows runner")
	}
	programFiles, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		from, to string
		active   bool
	}{
		{os.Getenv("CONNECT_TEST_UPDATE_FROM"), updates.AppVersion, false},
		{updates.AppVersion, os.Getenv("CONNECT_TEST_UPDATE_NEXT"), true},
	} {
		t.Run(step.from+"_to_"+step.to, func(t *testing.T) {
			data := t.TempDir()
			t.Setenv("APPDATA", filepath.Join(data, "roaming"))
			t.Setenv("LOCALAPPDATA", filepath.Join(data, "local"))
			if err := os.MkdirAll(os.Getenv("LOCALAPPDATA"), 0700); err != nil {
				t.Fatal(err)
			}
			store, err := core.NewStore("connect-app")
			if err != nil {
				t.Fatal(err)
			}
			link := "vless://00000000-0000-4000-8000-000000000001@127.0.0.1:23456"
			if step.active {
				link = liveUpdateVPNTunnel(t)
			}
			node, err := core.ParseEngineLink(link + "#Preserved%20profile")
			if err != nil {
				t.Fatal(err)
			}
			node.ID = "update-ci-profile"
			cfg := core.DefaultConfig(store.RuntimeDir())
			cfg.Nodes = []core.NodeConfig{*node}
			cfg.ActiveNodeID = node.ID
			cfg.Routing.ProxyMode = "global"
			cfg.Core.AutoStart = false
			cfg.Tun.Enabled = true
			cfg.UI.SyncBrowserRouting = true
			if err := store.Save(cfg); err != nil {
				t.Fatal(err)
			}
			const savedHistory = `{"version":2,"days":[{"date":"2026-12-28","tx":85733,"rx":367531}]}`
			if err := os.WriteFile(store.UsageHistoryPath(), []byte(savedHistory), 0600); err != nil {
				t.Fatal(err)
			}
			dir, err := os.MkdirTemp(programFiles, "Connect-Live-Update-CI-")
			if err != nil {
				t.Fatal(err)
			}
			// Windows may briefly retain handles after the replacement exits.
			defer removeRestartFixture(t, dir)
			exe := filepath.Join(dir, "Connect.exe")
			defer stopFixtureApplication(exe)
			source := filepath.Join(fixtures, step.from)
			for _, name := range []string{"Connect.exe", "Uninstall.exe"} {
				raw, err := os.ReadFile(filepath.Join(source, name))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, name), raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			target := filepath.Join(fixtures, step.to)
			serveUpdateFixture(t, target, step.to)
			var startup windows.StartupInfo
			startup.Cb = uint32(unsafe.Sizeof(startup))
			var ui windows.ProcessInformation
			path, err := windows.UTF16PtrFromString(exe)
			if err != nil {
				t.Fatal(err)
			}
			if err := windows.CreateProcess(path, nil, nil, nil, false, windows.CREATE_SUSPENDED, nil, nil, &startup, &ui); err != nil {
				t.Fatal(err)
			}
			defer windows.CloseHandle(ui.Process)
			windows.CloseHandle(ui.Thread)
			defer windows.TerminateProcess(ui.Process, 1)
			token := rand.Text()
			sum := sha256.Sum256([]byte(token))
			token = hex.EncodeToString(sum[:])
			pipe := `\\.\pipe\connect-network-` + token
			helper := exec.Command(exe, "--network-helper", pipe, token, fmt.Sprint(ui.ProcessId))
			helper.Dir = dir
			if err := helper.Start(); err != nil {
				t.Fatal(err)
			}
			helperDone := make(chan error, 1)
			go func() { helperDone <- helper.Wait() }()
			client, err := connectNetworkHelper(token)
			if err != nil {
				t.Fatal(err)
			}
			defer client.client.Close()
			defer func() {
				_ = client.call("StopProxy", nil, nil)
				_ = client.call("Shutdown", nil, nil)
			}()
			peer, err := contactVPNPeer("desktop", "status", 2*time.Second)
			if err != nil || peer.HostVersion != step.from {
				t.Fatalf("unexpected source executable version: %v %v", peer, err)
			}
			if step.active {
				if err := client.call("StartProxy", []any{core.StartRequest{WithTun: true}}, nil); err != nil {
					t.Fatal(err)
				}
				requireFixtureVPNActive(t, client)
			}
			if err := client.call("PrepareApplicationUpdate", []any{"v" + step.to}, nil); err != nil {
				t.Fatal(err)
			}
			var progress updates.AppUpdateProgress
			if err := client.call("GetApplicationUpdateProgress", nil, &progress); err != nil {
				t.Fatal(err)
			}
			if progress.Phase != "ready" || progress.Total == 0 || progress.Downloaded != progress.Total {
				t.Fatalf("download or preparation incomplete: %+v", progress)
			}
			if step.active {
				requireFixtureVPNActive(t, client)
			}
			if err := client.call("RestartApplicationUpdate", nil, nil); err != nil {
				t.Fatal(err)
			}
			var state core.RuntimeState
			if err := client.call("GetState", nil, &state); err != nil || state.Running || state.CoreRunning || state.TunRunning {
				t.Fatalf("VPN remained active after handoff: %v", err)
			}
			if err := windows.TerminateProcess(ui.Process, 0); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-helperDone:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(35 * time.Second):
				t.Fatal("source application helper did not exit")
			}

			awaitFixtureRestart(t, exe, step.to)
			expected, err := os.ReadFile(filepath.Join(target, "Connect.exe"))
			if err != nil {
				t.Fatal(err)
			}
			actual, err := os.ReadFile(exe)
			if err != nil || !bytes.Equal(actual, expected) {
				t.Fatalf("updated binary differs from the downloaded package: %v", err)
			}
			next, err := core.NewBackendWithRuntimeFS(nil, "")
			if err != nil {
				t.Fatal(err)
			}
			defer next.Shutdown()
			after := next.GetConfig()
			if len(after.Nodes) != 1 || after.Nodes[0].ID != node.ID || after.Nodes[0].Name != node.Name ||
				after.ActiveNodeID != node.ID || after.Routing.ProxyMode != cfg.Routing.ProxyMode || after.Core.AutoStart || !after.UI.SyncBrowserRouting {
				t.Fatal("profile or settings changed during update")
			}
			for _, day := range next.GetUsageHistory(0) {
				if day.Date == "2026-12-28" && day.Tx == 85733 && day.Rx == 367531 {
					t.Logf("%s -> %s: download, installation, visible automatic restart and retained data verified (active TUN: %v)", step.from, step.to, step.active)
					return
				}
			}
			t.Fatal("saved usage history missing after update")
		})
	}
}

func liveUpdateVPNTunnel(t *testing.T) string {
	t.Helper()
	binary := os.Getenv("CONNECT_TEST_TUN_FIXTURE_BIN")
	if binary == "" {
		t.Fatal("packaged updater requires the live Windows VPN fixture")
	}
	ready := filepath.Join(t.TempDir(), "vpn-link.txt")
	cmd := exec.Command(binary, "-test.run=^TestServeWindowsVPNFixture$", "-test.v", "-test.timeout=5m")
	cmd.Env = append(os.Environ(), "CONNECT_TEST_TUN_FIXTURE_READY="+ready)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		_ = stdin.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Windows VPN fixture: %v\n%s", err, output.String())
			}
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-done
			t.Errorf("Windows VPN fixture did not stop\n%s", output.String())
		}
	})
	for until := time.Now().Add(10 * time.Second); time.Now().Before(until); time.Sleep(50 * time.Millisecond) {
		raw, err := os.ReadFile(ready)
		if err == nil && bytes.HasSuffix(raw, []byte("\n")) {
			return strings.TrimSpace(string(raw))
		}
	}
	t.Fatal("Windows VPN fixture did not start")
	return ""
}

func requireFixtureVPNActive(t *testing.T, client *networkClient) {
	t.Helper()
	var state core.RuntimeState
	err := client.call("GetState", nil, &state)
	if err != nil || !state.Running || !state.CoreRunning || !state.TunRunning || state.RouteSetupError != "" {
		t.Fatalf("expected live Windows TUN: running=%v core=%v tun=%v route=%q err=%v", state.Running, state.CoreRunning, state.TunRunning, state.RouteSetupError, err)
	}
}

func awaitFixtureRestart(t *testing.T, exe, version string) {
	t.Helper()
	programData, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(100 * time.Second); time.Now().Before(until); time.Sleep(250 * time.Millisecond) {
		stages, _ := filepath.Glob(filepath.Join(programData, updateStagePrefix+"*"))
		for _, stage := range stages {
			var spec stagedRestart
			raw, _ := os.ReadFile(filepath.Join(stage, "restart.json"))
			if json.Unmarshal(raw, &spec) != nil || !strings.EqualFold(spec.Executable, exe) || spec.Version != version {
				continue
			}
			if failure, err := os.ReadFile(filepath.Join(stage, "failure.txt")); err == nil {
				t.Fatalf("restart failed: %s", failure)
			}
			committed, _ := updates.AppJournalCommitted(filepath.Join(stage, "journal"))
			if committed {
				peer, err := contactVPNPeer("desktop", "status", time.Second)
				if err == nil && peer.HostVersion == version {
					return
				}
			}
		}
	}
	t.Fatalf("no committed restart into %s", version)
}

func serveUpdateFixture(t *testing.T, dir, version string) {
	t.Helper()
	const host = "api.github.com"
	names := []string{"Connect-" + version + "-Release-x64.zip", "Connect-Chrome.zip", "Connect-" + version + "-Release-x64.exe"}
	assets := make([]map[string]any, 0, len(names))
	for _, name := range names {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.New()
		size, err := io.Copy(h, f)
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
		assets = append(assets, map[string]any{"name": name, "size": size, "digest": "sha256:" + hex.EncodeToString(h.Sum(nil)), "browser_download_url": "https://" + host + "/asset/" + name})
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/sanderstripa/connect/releases", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]any{map[string]any{"tag_name": "v" + version, "assets": assets}})
	})
	for _, name := range names {
		mux.HandleFunc("GET /asset/"+name, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, filepath.Join(dir, name))
		})
	}
	server := httptest.NewUnstartedServer(mux)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{fixtureUpdateCertificate(t, host)}}
	server.StartTLS()
	t.Cleanup(server.Close)

	// A loopback-only forwarder directs the test process's GitHub HTTPS
	// requests to the fixture. The app still uses its real hostname and TLS,
	// digest verification, download progress and package validation.
	forward := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != host+":443" {
			http.Error(w, "Unexpected test destination", http.StatusBadGateway)
			return
		}
		up, err := net.Dial("tcp", server.Listener.Addr().String())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer up.Close()
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		if _, err := buf.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil || buf.Flush() != nil {
			return
		}
		go func() { _, _ = io.Copy(up, buf); _ = up.Close() }()
		_, _ = io.Copy(conn, up)
	}))
	t.Cleanup(forward.Close)
	t.Setenv("HTTPS_PROXY", forward.URL)
	t.Setenv("NO_PROXY", "localhost,127.0.0.1")
}

func fixtureUpdateCertificate(t *testing.T, host string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Connect updater CI " + rand.Text()},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageCertSign, IsCA: true, BasicConstraintsValid: true,
	}
	root, err := x509.CreateCertificate(rand.Reader, ca, ca, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2), DNSNames: []string{host},
		NotBefore: ca.NotBefore, NotAfter: ca.NotAfter,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	raw, err := x509.CreateCertificate(rand.Reader, leaf, ca, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	// The disposable runner is elevated. Its machine store is visible to the
	// production updater and does not prompt like the current-user Root store.
	rootName, err := windows.UTF16PtrFromString("Root")
	if err != nil {
		t.Fatal(err)
	}
	store, err := windows.CertOpenStore(windows.CERT_STORE_PROV_SYSTEM, 0, 0,
		windows.CERT_SYSTEM_STORE_LOCAL_MACHINE|windows.CERT_STORE_OPEN_EXISTING_FLAG,
		uintptr(unsafe.Pointer(rootName)))
	runtime.KeepAlive(rootName)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := windows.CertCloseStore(store, 0); err != nil {
			t.Errorf("close temporary certificate store handle: %v", err)
		}
	})
	cert, err := windows.CertCreateCertificateContext(windows.X509_ASN_ENCODING, &root[0], uint32(len(root)))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CertFreeCertificateContext(cert)
	var installed *windows.CertContext
	if err := windows.CertAddCertificateContextToStore(store, cert, windows.CERT_STORE_ADD_NEW, &installed); err != nil {
		t.Fatalf("install disposable test CA: %v", err)
	}
	t.Cleanup(func() {
		if err := windows.CertDeleteCertificateFromStore(installed); err != nil {
			t.Errorf("remove disposable test CA: %v", err)
		}
	})
	return tls.Certificate{Certificate: [][]byte{raw, root}, PrivateKey: key}
}
