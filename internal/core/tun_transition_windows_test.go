//go:build windows

package core

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/SUDOKU-ASCII/sudoku-desktop/internal/updates"
	"golang.org/x/sys/windows"
)

// This opt-in integration test actually changes the disposable Windows
// runner's routing table. The test VLESS server sends all forwarded traffic
// through a physical-interface-bound SOCKS bridge, so its egress cannot
// loop back into the TUN under test. Production readiness probes remain
// intact. Do not run this test on a user's machine.
func TestLiveWindowsTunTransitionBudget(t *testing.T) {
	if os.Getenv("CONNECT_TEST_TUN_TRANSITIONS") != "1" {
		t.Skip("requires disposable Windows runner")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("TUN fixture requires elevation")
	}
	root, err := filepath.Abs("../../runtime/bin")
	if err != nil {
		t.Fatal(err)
	}
	xray := filepath.Join(root, "windows-amd64", "xray.exe")
	if _, err = os.Stat(xray); err != nil {
		t.Fatal(err)
	}
	physical, link := startWindowsVPNFixture(t, xray)
	t.Setenv("APPDATA", fixtureDataDir(t))
	t.Setenv("LOCALAPPDATA", fixtureDataDir(t))
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "CONNECT traffic fixture") }))
	defer target.Close()
	local := unusedSwitchPort(t)
	b, err := NewBackendWithRuntimeFS(os.DirFS(root), ".")
	if err != nil {
		t.Fatal(err)
	}
	b.preflightTarget = target.Listener.Addr().String()
	defer b.Shutdown()
	// Emergency restoration is attempted even when a budget assertion or
	// readiness probe fails. The application checkpoint remains authoritative.
	defer func() {
		if e := b.StopProxy(); e != nil {
			t.Errorf("restore network after test: %v", e)
		}
	}()
	node, err := ParseEngineLink(link)
	if err != nil {
		t.Fatal(err)
	}
	node.LocalPort = local
	originalNode, err := b.UpsertNode(*node)
	if err != nil {
		t.Fatal(err)
	}
	b.cfg.Core.LocalPort = local
	b.cfg.Core.AutoStart = false
	b.cfg.Tun.Enabled = true
	b.cfg.Routing.ProxyMode = "global"
	b.Startup(context.Background())
	if updated := os.Getenv("CONNECT_TEST_XRAY_UPDATE_BIN"); updated != "" {
		verifyLiveXraySlotChange(t, b, xray, updated)
	}
	for _, mode := range []string{"global", "pac"} {
		if err = b.SetRoutingMode(mode); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		err = b.StartProxy(StartRequest{WithTun: true})
		connected := time.Since(start)
		if err != nil {
			t.Fatalf("%s connect failed (%s): %v; logs: %v", mode, connected, err, b.GetLogs("", 40))
		}
		t.Logf("%s real VPN connected in %s, logs: %v", mode, connected, b.GetLogs("", 40))
		current := b.GetState()
		if !current.Running || !current.CoreRunning || !current.TunRunning || current.RouteSetupError != "" {
			t.Fatalf("unverified connection state: %+v", current)
		}
		start = time.Now()
		err = b.StopProxy()
		disconnected := time.Since(start)
		if err != nil {
			t.Fatalf("%s disconnect failed (%s): %v; logs: %v", mode, disconnected, err, b.GetLogs("", 40))
		}
		current = b.GetState()
		if current.Running || current.CoreRunning || current.TunRunning {
			t.Fatal("VPN processes survived disconnect")
		}
		_, restored, err := nativeWindowsDefaultRoute(0)
		if err != nil || restored != physical {
			t.Fatalf("physical route not restored: %d != %d (%v)", restored, physical, err)
		}
		t.Logf("%s real VPN: connect=%s disconnect=%s", mode, connected, disconnected)
		if connected > 3*time.Second || disconnected > 3*time.Second {
			t.Errorf("%s exceeded 3 second budget: connect=%s disconnect=%s", mode, connected, disconnected)
		}
	}

	// Domain exceptions must open through the real physical DNS and egress,
	// with TUN still owning the system routes.
	exceptions := b.GetConfig()
	exceptions.Routing.CustomRulesEnabled = true
	exceptions.Routing.CustomRules = "DOMAIN-SUFFIX,gstatic.com,DIRECT\nDOMAIN-SUFFIX,cloudflare.com,DIRECT"
	if err = b.SaveConfigForNextConnection(exceptions); err != nil {
		t.Fatal(err)
	}
	if err = b.StartProxy(StartRequest{WithTun: true}); err != nil {
		t.Fatalf("direct HTTPS through Windows TUN: %v; logs: %v", err, b.GetLogs("", 20))
	}
	rows6, err := nativeRoutesForFamily(windows.AF_INET6)
	if err != nil {
		t.Fatal(err)
	}
	b.mu.RLock()
	index := b.routeState.TunIndex
	b.mu.RUnlock()
	var halves int
	for _, row := range rows6 {
		if int(row.InterfaceIndex) == index && row.DestinationPrefix.PrefixLength == 1 {
			halves++
		}
	}
	if halves != 2 {
		t.Fatalf("Windows TUN IPv6 capture routes: %d", halves)
	}
	if err = b.StopProxy(); err != nil {
		t.Fatal(err)
	}
	exceptions.Routing.CustomRulesEnabled = false
	exceptions.Routing.CustomRules = ""
	if err = b.SaveConfigForNextConnection(exceptions); err != nil {
		t.Fatal(err)
	}

	// Run the same HTTPS and TUN checks with a real TSudoku server, using
	// the physical SOCKS egress fixture for its proxy-routed traffic.
	if err := b.SetRoutingMode("global"); err != nil {
		t.Fatal(err)
	}
	b.preflightTarget = ""
	tsLink := startWindowsTSudokuFixture(t, filepath.Join(root, "windows-amd64", "tsudoku.exe"))
	tsNode, err := ParseEngineLink(tsLink)
	if err != nil {
		t.Fatal(err)
	}
	created, err := b.UpsertNode(*tsNode)
	if err != nil {
		t.Fatal(err)
	}
	if err = b.SetActiveNode(created.ID); err != nil {
		t.Fatal(err)
	}
	if err = b.StartProxy(StartRequest{WithTun: true}); err != nil {
		t.Fatalf("TSudoku Windows TUN through VPN: %v; logs: %v", err, b.GetLogs("", 20))
	}
	if err = b.StopProxy(); err != nil {
		t.Fatal(err)
	}
	cfgTS := b.GetConfig()
	cfgTS.Routing.ProxyMode = "pac"
	cfgTS.Routing.CustomRulesEnabled = true
	cfgTS.Routing.CustomRules = "DOMAIN-SUFFIX,gstatic.com,DIRECT\nDOMAIN-SUFFIX,cloudflare.com,DIRECT"
	if err = b.SaveConfigForNextConnection(cfgTS); err != nil {
		t.Fatal(err)
	}
	if err = b.StartProxy(StartRequest{WithTun: true}); err != nil {
		t.Fatalf("TSudoku direct HTTPS through Windows TUN: %v; logs: %v", err, b.GetLogs("", 20))
	}
	if err = b.StopProxy(); err != nil {
		t.Fatal(err)
	}
	t.Log("TSudoku Windows TUN verified with proxy and direct HTTPS routes")
	if err = b.SetActiveNode(originalNode.ID); err != nil {
		t.Fatal(err)
	}
	cfgXray := b.GetConfig()
	cfgXray.Routing.ProxyMode = "global"
	cfgXray.Routing.CustomRulesEnabled = false
	cfgXray.Routing.CustomRules = ""
	if err = b.SaveConfigForNextConnection(cfgXray); err != nil {
		t.Fatal(err)
	}

	// Measure the actual packaged UI button path as well, including Wails
	// events/RPC, state refresh and the visible connected/disconnected state.
	if os.Getenv("CONNECT_TEST_TUN_CLICKS") == "1" && !t.Failed() {
		if err = b.SetRoutingMode("global"); err != nil {
			t.Fatal(err)
		}
		b.Shutdown()
		debugPort := unusedSwitchPort(t)
		repo, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(repo, "build", "bin", "Connect-CI-Click.exe")
		app := exec.Command(exe)
		app.Dir = filepath.Dir(exe)
		app.Env = append(os.Environ(), fmt.Sprintf("CONNECT_CI_WEBVIEW_PORT=%d", debugPort))
		if err = app.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- app.Wait() }()
		defer func() {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				_ = app.Process.Kill()
				<-done
			}
			if err = b.recoverWindowsRouteCheckpoint(); err != nil {
				t.Errorf("restore network after GUI fixture: %v", err)
			}
		}()
		clickCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(clickCtx, "node", filepath.Join(repo, "scripts", "test-windows-vpn-click.mjs"), fmt.Sprint(debugPort))
		cmd.Dir = repo
		raw, err := cmd.CombinedOutput()
		t.Logf("%s", raw)
		if err != nil {
			t.Fatalf("real WebView connection check: %v", err)
		}
	}
}

// The packaged updater test starts the same live server in a separate
// test process and controls its lifetime through the inherited stdin pipe.
func TestServeWindowsVPNFixture(t *testing.T) {
	ready := os.Getenv("CONNECT_TEST_TUN_FIXTURE_READY")
	if ready == "" {
		t.Skip("requires a parent updater test")
	}
	_, link := startWindowsVPNFixture(t, os.Getenv("CONNECT_TEST_XRAY_BIN"))
	if err := os.WriteFile(ready, []byte(link+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func startWindowsVPNFixture(t *testing.T, xray string) (int, string) {
	t.Helper()
	physical, bridge := startWindowsFixtureSOCKS(t)
	port := unusedSwitchPort(t)
	uuid := "00000000-0000-4000-8000-000000000001"
	config := map[string]any{
		"inbounds":  []any{map[string]any{"listen": "127.0.0.1", "port": port, "protocol": "vless", "settings": map[string]any{"clients": []any{map[string]any{"id": uuid}}, "decryption": "none"}, "streamSettings": map[string]any{"network": "xhttp", "security": "none", "xhttpSettings": map[string]any{"path": "/transition"}}}},
		"outbounds": []any{map[string]any{"protocol": "socks", "settings": map[string]any{"servers": []any{map[string]any{"address": "127.0.0.1", "port": bridge.Addr().(*net.TCPAddr).Port}}}}},
	}
	file := filepath.Join(t.TempDir(), "server.json")
	raw, _ := json.Marshal(config)
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	server := NewManagedProcess("transition-server")
	if err := server.Start(xray, []string{"run", "-config", file}, nil, filepath.Dir(file), nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Stop(time.Second) })
	if err := waitForTCPReady(context.Background(), fmt.Sprintf("127.0.0.1:%d", port), 5*time.Second); err != nil {
		t.Fatal(err)
	}
	return physical, fmt.Sprintf("vless://%s@127.0.0.1:%d?type=xhttp&security=none&path=%%2Ftransition", uuid, port)
}

func startWindowsFixtureSOCKS(t *testing.T) (int, net.Listener) {
	t.Helper()
	_, physical, err := nativeWindowsDefaultRoute(0)
	if err != nil {
		t.Fatal(err)
	}
	dnsServer, err := fixturePhysicalDNS(physical)
	if err != nil {
		t.Fatal(err)
	}
	bridge, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bridge.Close() })
	go func() {
		for {
			c, e := bridge.Accept()
			if e != nil {
				return
			}
			go servePhysicalFixtureSOCKS(c, physical, dnsServer)
		}
	}()
	return physical, bridge
}

func startWindowsTSudokuFixture(t *testing.T, binary string) string {
	t.Helper()
	_, bridge := startWindowsFixtureSOCKS(t)
	serverKeys := tsudokuFixtureKeys(t, binary)
	clientKeys := tsudokuFixtureKeys(t, binary)
	address := fmt.Sprintf("127.0.0.1:%d", unusedSwitchPort(t))
	dir := t.TempDir()
	path := filepath.Join(dir, "server.json")
	config := map[string]any{
		"listen": address, "private-key": serverKeys["private-key"],
		"users":    []any{map[string]any{"key": clientKeys["credential"], "alias": "ci"}},
		"fallback": "127.0.0.1:1", "udp": "off", "outbound": "socks5://" + bridge.Addr().String(),
	}
	if err := writeJSONFile(path, config); err != nil {
		t.Fatal(err)
	}
	startSessionTestEngine(t, binary, NodeConfig{Protocol: "tsudoku"}, path, nil, address)
	link := url.URL{Scheme: "tsudoku", User: url.UserPassword(serverKeys["public-key"], clientKeys["private-key"]), Host: address, RawQuery: "udp=off"}
	return link.String()
}

// The test server stands in for a remote VPN server. Its DNS egress must
// not accidentally use Windows's new TUN DNS configuration.
func fixturePhysicalDNS(physical int) (string, error) {
	size := uint32(15000)
	for attempt := 0; attempt < 3; attempt++ {
		buf := make([]byte, size)
		head := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_INET, 0, 0, head, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW {
			continue
		}
		if err != nil {
			return "", err
		}
		for a := head; a != nil; a = a.Next {
			if int(a.IfIndex) != physical {
				continue
			}
			for d := a.FirstDnsServerAddress; d != nil; d = d.Next {
				ip := d.Address.IP()
				if ip.To4() != nil && !ip.IsLoopback() {
					return net.JoinHostPort(ip.String(), "53"), nil
				}
			}
		}
		break
	}
	return "", fmt.Errorf("physical IPv4 DNS server is unavailable")
}

func servePhysicalFixtureSOCKS(c net.Conn, physical int, dnsServer string) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	var greeting [2]byte
	if _, e := io.ReadFull(c, greeting[:]); e != nil || greeting[0] != 5 {
		return
	}
	methods := make([]byte, greeting[1])
	if _, e := io.ReadFull(c, methods); e != nil {
		return
	}
	if _, e := c.Write([]byte{5, 0}); e != nil {
		return
	}
	var head [4]byte
	if _, e := io.ReadFull(c, head[:]); e != nil || head[0] != 5 || head[1] != 1 {
		return
	}
	var host string
	switch head[3] {
	case 1:
		var addr [4]byte
		if _, e := io.ReadFull(c, addr[:]); e != nil {
			return
		}
		host = net.IP(addr[:]).String()
	case 3:
		var size [1]byte
		if _, e := io.ReadFull(c, size[:]); e != nil {
			return
		}
		addr := make([]byte, size[0])
		if _, e := io.ReadFull(c, addr); e != nil {
			return
		}
		host = string(addr)
	default:
		return
	}
	var port [2]byte
	if _, e := io.ReadFull(c, port[:]); e != nil {
		return
	}
	bind := func(_, _ string, raw syscall.RawConn) error {
		var e error
		if err := raw.Control(func(fd uintptr) { e = winBind4(syscall.Handle(fd), physical) }); err != nil {
			return err
		}
		return e
	}
	d := net.Dialer{Timeout: 4 * time.Second, Control: bind}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		d.Control = nil
	}
	d.Resolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
		resolver := net.Dialer{Timeout: 3 * time.Second, Control: bind}
		return resolver.DialContext(ctx, network, dnsServer)
	}}
	upstream, e := d.Dial("tcp4", net.JoinHostPort(host, fmt.Sprint(binary.BigEndian.Uint16(port[:]))))
	if e != nil {
		_, _ = c.Write([]byte{5, 1, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	defer upstream.Close()
	if _, e = c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0}); e != nil {
		return
	}
	done := make(chan struct{})
	go func() { _, _ = io.Copy(upstream, c); close(done) }()
	_, _ = io.Copy(c, upstream)
	_ = c.Close()
	_ = upstream.Close()
	<-done
}

func fixtureDataDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "connect-tun-ci-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		until := time.Now().Add(20 * time.Second)
		for {
			if err = os.RemoveAll(dir); err == nil {
				return
			}
			if time.Now().After(until) {
				t.Errorf("remove isolated VPN fixture: %v", err)
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
	})
	return dir
}

// Exercise the exact immutable slot layout with a live TUN connection, using
// both real binaries. The updates package independently verifies download,
// checksum, archive installation and persistence of these same slots.
func verifyLiveXraySlotChange(t *testing.T, b *Backend, baseline, updated string) {
	t.Helper()
	if err := b.StartProxy(StartRequest{WithTun: true}); err != nil { t.Fatal(err) }
	oldPID := b.coreProc.PID()
	b.mu.Lock()
	m, err := b.updateManagerLocked()
	b.mu.Unlock()
	if err != nil { t.Fatal(err) }
	version := os.Getenv("CONNECT_TEST_XRAY_UPDATE_VERSION")
	if version == "" { t.Fatal("missing Xray update version") }
	makeSlot := func(src, ver string) (map[string]any, string) {
		t.Helper()
		digest, err := fileSHA256(src)
		if err != nil { t.Fatal(err) }
		dir := filepath.Join(m.Root, "xray", digest)
		if err = os.MkdirAll(dir, 0700); err != nil { t.Fatal(err) }
		dest := filepath.Join(dir, "xray.exe")
		if err = copyFileAtomic(src, dest, 0755); err != nil { t.Fatal(err) }
		return map[string]any{"version": ver, "build": "Connect", "slot": digest, "hashes": map[string]string{"xray.exe": digest}}, dest
	}
	previous, previousPath := makeSlot(baseline, "v26.11.9")
	current, currentPath := makeSlot(updated, version)
	raw, err := json.Marshal(map[string]any{"current": current, "previous": previous})
	if err != nil { t.Fatal(err) }
	if err = os.WriteFile(filepath.Join(m.Root, "xray", "active.json"), raw, 0600); err != nil { t.Fatal(err) }
	verify := func(want string, pid int) {
		t.Helper()
		state := b.GetState()
		b.coreProc.mu.RLock()
		path := ""
		if b.coreProc.cmd != nil { path = b.coreProc.cmd.Path }
		b.coreProc.mu.RUnlock()
		if !state.Running || !state.TunRunning || !state.CoreRunning || path != want || b.coreProc.PID() == pid {
			t.Fatalf("managed Xray transition failed: path=%s want=%s state=%+v", path, want, state)
		}
	}
	if _, err = b.applyXrayChange(m, updates.Result{Version: version}); err != nil { t.Fatal(err) }
	verify(currentPath, oldPID)
	pid := b.coreProc.PID()
	if _, err = b.RollbackComponent("xray"); err != nil { t.Fatal(err) }
	verify(previousPath, pid)
	pid = b.coreProc.PID()
	if _, err = b.RollbackComponent("xray"); err != nil { t.Fatal(err) }
	verify(currentPath, pid)
	if err = b.StopProxy(); err != nil { t.Fatal(err) }
}
