//go:build windows

package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func unusedSwitchPort(t *testing.T) int {
	t.Helper()
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	p := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return p
}

// Newer Xray defaults to rejecting private destinations. These fixtures
// listen on loopback and forward only to the local test HTTP servers.
var loopbackFreedomRules = []map[string]any{{"action": "allow", "ip": []string{"127.0.0.1"}}}

func TestSwitchKeepsTunAndRollsBackFailedCore(t *testing.T) {
	root, e := filepath.Abs("../../runtime/bin")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(root, "windows-amd64", "xray.exe")); e != nil {
		t.Skip("built engines required")
	}
	t.Setenv("APPDATA", t.TempDir())
	b, e := NewBackendWithRuntimeFS(os.DirFS(root), ".")
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	t.Cleanup(func() { b.coreProc.Stop(time.Second); b.tunProc.Stop(time.Second) })
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "switch traffic OK") }))
	defer target.Close()
	b.preflightTarget = target.Listener.Addr().String()
	// This local probe verifies the remote outbound, so override loopback bypass.
	b.cfg.Routing.CustomRulesEnabled = true
	b.cfg.Routing.CustomRules = "IP-CIDR,127.0.0.1/32,PROXY"
	uuid := "00000000-0000-4000-8000-000000000001"
	xp, sp, local := unusedSwitchPort(t), unusedSwitchPort(t), unusedSwitchPort(t)
	scratch := t.TempDir()
	startServer := func(name string, cfg any) *ManagedProcess {
		t.Helper()
		p := NewManagedProcess(name)
		file := filepath.Join(scratch, name+"-"+fmtPort(unusedSwitchPort(t))+".json")
		raw, _ := json.Marshal(cfg)
		os.WriteFile(file, raw, 0600)
		args := []string{"-c", file}
		if name == "xray" {
			args = []string{"run", "-config", file}
		}
		if e := p.Start(filepath.Join(root, "windows-amd64", name+".exe"), args, nil, scratch, nil); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { p.Stop(time.Second) })
		return p
	}
	startServer("xray", map[string]any{"inbounds": []any{map[string]any{"listen": "127.0.0.1", "port": xp, "protocol": "vless", "settings": map[string]any{"clients": []any{map[string]any{"id": uuid}}, "decryption": "none"}, "streamSettings": map[string]any{"network": "xhttp", "security": "none", "xhttpSettings": map[string]any{"path": "/switch"}}}}, "outbounds": []any{map[string]any{"protocol": "freedom", "settings": map[string]any{"finalRules": loopbackFreedomRules}}}})
	startServer("xray", map[string]any{"inbounds": []any{map[string]any{"listen": "127.0.0.1", "port": sp, "protocol": "vless", "settings": map[string]any{"clients": []any{map[string]any{"id": uuid}}, "decryption": "none"}, "streamSettings": map[string]any{"network": "xhttp", "security": "none", "xhttpSettings": map[string]any{"path": "/switch"}}}}, "outbounds": []any{map[string]any{"protocol": "freedom", "settings": map[string]any{"finalRules": loopbackFreedomRules}}}})
	xn, e := ParseEngineLink("vless://" + uuid + "@127.0.0.1:" + fmtPort(xp) + "?type=xhttp&security=none&path=%2Fswitch")
	if e != nil {
		t.Fatal(e)
	}
	xn.ID = "x"
	xn.LocalPort = local
	sn, e := ParseEngineLink("vless://"+uuid+"@127.0.0.1:"+fmtPort(sp)+"?type=xhttp&security=none&path=%2Fswitch")
    if e != nil { t.Fatal(e) }
    sn.ID = "s"
    sn.LocalPort = local
	// Let production normalization fill all protocol defaults.
	normalizeNode(sn, local)
	b.cfg.Nodes = []NodeConfig{*xn, *sn}
	b.cfg.ActiveNodeID = "x"
	b.cfg.Core.LocalPort = local
	plan, e := b.prepareProxyStartLocked(StartRequest{WithTun: true})
	if e != nil {
		t.Fatal(e)
	}
	if e = b.startSwitchedCore(ctx, plan, 1); e != nil {
		t.Fatal(e)
	}
	exe, _ := os.Executable()
	if e = b.tunProc.Start(exe, []string{"-test.run=^TestManagedProcessHelper$"}, []string{"SUDOKU_PROCESS_TEST=wait"}, "", nil); e != nil {
		t.Fatal(e)
	}
	pid := b.tunProc.PID()
	route := &routeContext{ServerIP: "127.0.0.1", DefaultGateway: "127.0.0.1", WindowsDefaultIfIndex: 1, TunIndex: 7, TunAlias: "Connect"}
	b.routeState = route
	b.runningLocalPort = local
	b.state.TunRunning = true
	for _, id := range []string{"s", "x", "s", "x"} {
		now := time.Now()
		if e = b.SwitchNode(id); e != nil {
			t.Fatal(e)
		}
		if time.Since(now) > 3*time.Second {
			t.Fatalf("switch too slow: %s", time.Since(now))
		}
		if b.tunProc.PID() != pid || b.routeState != route {
			t.Fatal("recreated TUN/routes")
		}
		client, e := newHTTPClientViaSOCKS5(net.JoinHostPort("127.0.0.1", fmtPort(local)), 3*time.Second)
		if e != nil {
			t.Fatal(e)
		}
		res, e := client.Get(target.URL)
		if e != nil {
			t.Fatal(e)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		client.CloseIdleConnections()
		if string(body) != "switch traffic OK" {
			t.Fatalf("wrong response: %s", body)
		}
		t.Logf("%s switch and HTTP traffic: %s", id, time.Since(now).Round(time.Millisecond))
	}
	broken := *xn
	broken.ID = "broken"
	broken.EngineConfig = `{"protocol":"invalid-connect-test-protocol"}`
	b.cfg.Nodes = append(b.cfg.Nodes, broken)
	if e = b.SwitchNode("broken"); e == nil {
		t.Fatal("invalid core accepted")
	}
	if b.cfg.ActiveNodeID != "x" || !b.coreProc.IsRunning() || b.tunProc.PID() != pid {
		t.Fatal("previous connection not restored")
	}
	// The engine starts and acknowledges SOCKS, but its upstream cannot carry
	// healthy HTTP traffic. It must roll back just like a failed process start.
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer failing.Close()
	badPort := unusedSwitchPort(t)
	startServer("xray", map[string]any{"inbounds": []any{map[string]any{"listen": "127.0.0.1", "port": badPort, "protocol": "vless", "settings": map[string]any{"clients": []any{map[string]any{"id": uuid}}, "decryption": "none"}, "streamSettings": map[string]any{"network": "xhttp", "security": "none", "xhttpSettings": map[string]any{"path": "/switch"}}}}, "outbounds": []any{map[string]any{"protocol": "freedom", "settings": map[string]any{"redirect": failing.Listener.Addr().String(), "finalRules": loopbackFreedomRules}}}})
	badNode, e := ParseEngineLink("vless://" + uuid + "@127.0.0.1:" + fmtPort(badPort) + "?type=xhttp&security=none&path=%2Fswitch")
	if e != nil {
		t.Fatal(e)
	}
	badNode.ID = "bad-http"
	badNode.LocalPort = local
	b.cfg.Nodes = append(b.cfg.Nodes, *badNode)
	if e = b.SwitchNode(badNode.ID); e == nil {
		t.Fatal("upstream HTTP failure accepted")
	}
	if b.cfg.ActiveNodeID != "x" || !b.coreProc.IsRunning() || b.tunProc.PID() != pid || b.routeState != route {
		t.Fatal("HTTP failure did not preserve previous connection and TUN")
	}
}

func fmtPort(p int) string { return fmt.Sprint(p) }

func TestMonitorKeepsStartupPendingUntilValidation(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	root, e := filepath.Abs("../../runtime/bin")
	if e != nil {
		t.Fatal(e)
	}
	b, e := NewBackendWithRuntimeFS(os.DirFS(root), ".")
	if e != nil {
		t.Fatal(e)
	}
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	if e = b.coreProc.Start(exe, []string{"-test.run=^TestManagedProcessHelper$"}, []string{"SUDOKU_PROCESS_TEST=wait"}, "", nil); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { b.coreProc.Stop(time.Second) })
	b.kernelProbing = true // Keep this test completely offline.
	b.startChecking = true
	b.tick()
	if b.state.Running || !b.state.CoreRunning {
		t.Fatal("monitor announced a connection before traffic validation")
	}
	b.startChecking = false
	b.tick()
	if b.state.Running {
		t.Fatal("monitor promoted an unvalidated core after failed startup")
	}
	b.browserOnly = true
	b.state.Running = true // Actual traffic validation has completed.
	b.tick()
	if !b.state.Running {
		t.Fatal("monitor did not preserve validated running core")
	}
}
