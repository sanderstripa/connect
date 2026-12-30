package core

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/SUDOKU-ASCII/sudoku-desktop/internal/routepolicy"
	"golang.org/x/net/proxy"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTSudokuV2ImportAndRuntime(t *testing.T) {
	key := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	private := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))
	u := url.URL{Scheme: "sudoku", User: url.UserPassword(key, private), Host: "example.test:443", RawQuery: "udp=off&httpht=%7B%22enable%22%3Atrue%2C%22host%22%3A%22https%3A%2F%2Fcdn.example%2Fpath%22%7D&listen=0.0.0.0%3A1080", Fragment: "My TSudoku"}
	n, err := ParseEngineLink(u.String())
	if err != nil {
		t.Fatal(err)
	}
	if n.Protocol != "tsudoku" || n.Name != "My TSudoku" || n.ServerAddress != "example.test:443" || engineName(*n) != "tsudoku" {
		t.Fatal("incorrect node")
	}
	cfg := DefaultConfig(t.TempDir())
	file, _, port, err := writeEngineRuntimeConfigs(&Store{runtimeDir: t.TempDir()}, cfg, *n)
	if err != nil {
		t.Fatal(err)
	}
	if port != cfg.Core.LocalPort {
		t.Fatal("incorrect port")
	}
	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err = json.Unmarshal(content, &got); err != nil {
		t.Fatal(err)
	}
	if got["listen"] != "127.0.0.1:10808" || got["mode"] != "global" || got["udp"] != "off" || got["private-key"] != private || got["server-key"] != key || got["httpht"].(map[string]any)["host"] != "https://cdn.example/path" {
		t.Fatal("wrong runtime config")
	}
	cfg.Nodes = []NodeConfig{*n}
	normalizeConfig(cfg, t.TempDir())
	if len(cfg.Nodes) != 1 {
		t.Fatal("TSudoku profile removed")
	}
	u.Scheme = "tsudoku"
	if _, err = ParseEngineLink(u.String()); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"api=%7B%7D", "udp=%7B%7D", "expose=%7B%7D", "conns=foo"} {
		u.RawQuery = query
		if _, err = ParseEngineLink(u.String()); err == nil {
			t.Fatalf("invalid option accepted: %s", query)
		}
	}
}

func TestXrayTUNQUICFallbackScopedToEngine(t *testing.T) {
	n, err := ParseEngineLink("vless://00000000-0000-0000-0000-000000000001@example.com:443")
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig(t.TempDir())
	cfg.Tun.Enabled = true
	cfg.Tun.BlockQUIC = true
	for _, tun := range []bool{true, false} {
		cfg.Tun.Enabled = tun
		file, _, _, err := writeEngineRuntimeConfigs(&Store{runtimeDir: t.TempDir()}, cfg, *n)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(filepath.Dir(file), "route-policy.json"))
		if err != nil {
			t.Fatal(err)
		}
		var policy routepolicy.Config
		if err := json.Unmarshal(data, &policy); err != nil || policy.BlockQUIC != tun {
			t.Fatalf("incorrect runtime QUIC policy: %+v, %v", policy, err)
		}
	}
}

// Test the bundled upstream-derived client and server with a loopback
// outbound SOCKS fixture. This requires neither a public VPN nor internet
// traffic and proves a complete large response crosses the v2 handshake.
func TestTSudokuV2LiveTransfer(t *testing.T) {
	binary := os.Getenv("CONNECT_TEST_TSUDOKU_BIN")
	if binary == "" {
		t.Skip("requires the bundled TSudoku v2.0.0 executable")
	}
	binary, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	sk, ck := tsudokuFixtureKeys(t, binary), tsudokuFixtureKeys(t, binary)
	fixture, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer fixture.Close()
	payload := bytes.Repeat([]byte("Connect TSudoku integration test\n"), 16384)
	upstreamDone := make(chan error, 1)
	fixtureRelease := make(chan struct{})
	defer close(fixtureRelease)
	go func() {
		for {
			c, e := fixture.Accept()
			if e != nil {
				return
			}
			go func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(10 * time.Second))
				b := make([]byte, 3)
				if _, e := io.ReadFull(c, b); e != nil {
					return
				}
				if _, e := c.Write([]byte{5, 0}); e != nil {
					return
				}
				header := make([]byte, 4)
				if _, e := io.ReadFull(c, header); e != nil {
					return
				}
				if header[3] != 3 {
					return
				}
				size := make([]byte, 1)
				if _, e := io.ReadFull(c, size); e != nil {
					return
				}
				rest := make([]byte, int(size[0])+2)
				if _, e := io.ReadFull(c, rest); e != nil {
					return
				}
				if string(rest[:len(rest)-2]) != "transfer.example.test" {
					return
				}
				if _, e := c.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0}); e != nil {
					upstreamDone <- e
					return
				}
				_, e := c.Write(payload)
				upstreamDone <- e
				<-fixtureRelease
			}()
		}
	}()
	addr := func() string {
		l, e := net.Listen("tcp4", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		a := l.Addr().String()
		l.Close()
		return a
	}
	server, local := addr(), addr()
	dir := t.TempDir()
	serverConfig := map[string]any{"listen": server, "private-key": sk["private-key"], "users": []any{map[string]any{"key": ck["credential"], "alias": "ci"}}, "fallback": "127.0.0.1:1", "udp": "off", "outbound": "socks5://" + fixture.Addr().String(), "log": "warn"}
	serverPath := filepath.Join(dir, "server.json")
	if err := writeJSONFile(serverPath, serverConfig); err != nil {
		t.Fatal(err)
	}
	launch := func(path string) *exec.Cmd {
		c := exec.Command(binary, "-c", path)
		c.Dir = dir
		var logs bytes.Buffer
		c.Stdout = &logs
		c.Stderr = &logs
		if e := c.Start(); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() {
			_ = c.Process.Kill()
			_ = c.Wait()
			if t.Failed() {
				t.Log(logs.String())
			}
		})
		return c
	}
	launch(serverPath)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := waitForTCPReady(ctx, server, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	u := url.URL{Scheme: "tsudoku", User: url.UserPassword(sk["public-key"], ck["private-key"]), Host: server, RawQuery: "udp=off"}
	node, err := ParseEngineLink(u.String())
	if err != nil {
		t.Fatal(err)
	}
	_, localPort, _ := net.SplitHostPort(local)
	node.LocalPort, _ = strconv.Atoi(localPort)
	config := DefaultConfig(dir)
	file, _, _, err := writeEngineRuntimeConfigs(&Store{runtimeDir: dir}, config, *node)
	if err != nil {
		t.Fatal(err)
	}
	api, err := configureSessionAPI(file, "tsudoku", server)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONNECT_ROUTE_POLICY", filepath.Join(filepath.Dir(file), "route-policy.json"))
	launch(file)
	if err := waitForTCPReady(ctx, local, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	dialer, err := proxy.SOCKS5("tcp", local, nil, &net.Dialer{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := dialer.Dial("tcp", "transfer.example.test:80")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	got := make([]byte, len(payload))
	if _, err = io.ReadFull(conn, got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("payload corrupted")
	}
	_, rows, err := api.snapshot(time.Now())
	if err != nil || len(rows) != 1 {
		t.Fatalf("TSudoku TCP snapshot: %v %v", rows, err)
	}
	for _, row := range rows {
		if row.Destination != "transfer.example.test:80" || row.Direction != "proxy" || row.Network != "TCP" || row.Rx != uint64(len(payload)) || row.StartedAt.IsZero() {
			t.Fatalf("TSudoku TCP session: %+v", row)
		}
		if err = api.close(row.ID); err != nil {
			t.Fatal(err)
		}
	}
	checkLiveUDP(t, local, api, "direct")
	checkLiveIPv6PolicyReload(t, dialer, api, file, config)

	select {
	case e := <-upstreamDone:
		if e != nil {
			t.Fatal(e)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func tsudokuFixtureKeys(t *testing.T, binary string) map[string]string {
	t.Helper()
	out, e := exec.Command(binary, "keygen").Output()
	if e != nil {
		t.Fatal(e)
	}
	fields := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if ok {
			fields[k] = strings.TrimSpace(v)
		}
	}
	return fields
}
