package core

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"golang.org/x/net/proxy"
)

func liveSessionPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func startSessionTestEngine(t *testing.T, binary string, node NodeConfig, file string, env []string, address string) {
	t.Helper()
	cmd := exec.Command(binary, engineArgs(node, file, 0)...)
	cmd.Dir = filepath.Dir(file)
	cmd.Env = append(os.Environ(), env...)
	var log bytes.Buffer
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if t.Failed() {
			t.Log(log.String())
		}
	})
	if err := waitForTCPReady(context.Background(), address, 5*time.Second); err != nil {
		t.Fatal(err)
	}
}

func TestLiveXraySessions(t *testing.T) {
	binary := os.Getenv("CONNECT_TEST_XRAY_BIN")
	if binary == "" {
		t.Skip("requires built Connect Xray engine")
	}
	dir := t.TempDir()
	serverPort := liveSessionPort(t)
	const uuid = "00000000-0000-4000-8000-000000000001"
	server := filepath.Join(dir, "server.json")
	raw := fmt.Sprintf(`{"inbounds":[{"listen":"127.0.0.1","port":%d,"protocol":"vless","settings":{"clients":[{"id":"%s"}],"decryption":"none"}}],"outbounds":[{"protocol":"freedom","settings":{"finalRules":[{"action":"allow","ip":["127.0.0.1/32"]}]}}]}`, serverPort, uuid)
	if err := os.WriteFile(server, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(serverPort))
	node, err := ParseEngineLink("vless://" + uuid + "@" + address)
	if err != nil {
		t.Fatal(err)
	}
	startSessionTestEngine(t, binary, *node, server, nil, address)
	node.LocalPort = liveSessionPort(t)
	cfg := DefaultConfig(dir)
	cfg.Routing.CustomRulesEnabled, cfg.Routing.CustomRules = true, "DOMAIN-SUFFIX,localhost,DIRECT\nIP-CIDR,127.0.0.0/8,PROXY"
	file, _, _, err := writeEngineRuntimeConfigs(&Store{runtimeDir: dir}, cfg, *node)
	if err != nil {
		t.Fatal(err)
	}
	api, err := configureSessionAPI(file, "xray", address)
	if err != nil {
		t.Fatal(err)
	}
	local := net.JoinHostPort("127.0.0.1", strconv.Itoa(node.LocalPort))
	startSessionTestEngine(t, binary, *node, file, append(api.engineEnv("xray"), routePolicyEnv(file)...), local)

	tcp := net.ListenConfig{}
	listener, err := tcp.Listen(context.Background(), "tcp", "localhost:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			c, e := listener.Accept()
			if e != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	dialer, _ := proxy.SOCKS5("tcp", local, nil, &net.Dialer{Timeout: 4 * time.Second})
	target := net.JoinHostPort("localhost", port)
	client, err := dialer.Dial("tcp", target)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	echoSessionTCP(t, client, "ping")
	row := findLiveSession(t, api, target, "TCP", "direct", 4)
	echoSessionTCP(t, client, "second")
	newRow := findLiveSession(t, api, target, "TCP", "direct", 10)
	if row.ID != newRow.ID || !row.StartedAt.Equal(newRow.StartedAt) {
		t.Fatal("counters did not update on the same connection")
	}
	if err = api.close(row.ID); err != nil {
		t.Fatal(err)
	}
	_ = client.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err = client.Read(make([]byte, 1)); err == nil {
		t.Fatal("TCP connection remained open")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatalf("TCP connection was not closed: %v", err)
	}

	checkLiveUDP(t, local, api, "proxy")
	checkLiveIPv6PolicyReload(t, dialer, api, file, cfg)
}

func echoSessionTCP(t *testing.T, c net.Conn, payload string) {
	t.Helper()
	_ = c.SetDeadline(time.Now().Add(4 * time.Second))
	if _, err := io.WriteString(c, payload); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(c, got); err != nil || string(got) != payload {
		t.Fatalf("TCP echo: %q, %v", got, err)
	}
}

func findLiveSession(t *testing.T, api *sessionAPI, destination, network, route string, bytes uint64) *ActiveConnection {
	t.Helper()
	var rows map[string]*ActiveConnection
	var err error
	for until := time.Now().Add(4 * time.Second); time.Now().Before(until); time.Sleep(40 * time.Millisecond) {
		_, rows, err = api.snapshot(time.Now())
		for _, row := range rows {
			if row.Destination == destination && row.Network == network && row.Direction == route &&
				row.Tx == bytes && row.Rx == bytes && !row.StartedAt.IsZero() && !row.StartedAt.After(time.Now()) {
				return row
			}
		}
	}
	for _, row := range rows {
		t.Logf("%+v", row)
	}
	t.Fatalf("missing %s %s route=%s tx=rx=%d: %v", network, destination, route, bytes, err)
	return nil
}

func checkLiveUDP(t *testing.T, local string, api *sessionAPI, route string) {
	t.Helper()
	control, err := net.DialTimeout("tcp4", local, 4*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close()
	_ = control.SetDeadline(time.Now().Add(4 * time.Second))
	if _, err = control.Write([]byte{5, 1, 0}); err != nil {
		t.Fatal(err)
	}
	method := make([]byte, 2)
	if _, err = io.ReadFull(control, method); err != nil || !bytes.Equal(method, []byte{5, 0}) {
		t.Fatalf("SOCKS negotiation: %v %v", method, err)
	}
	if _, err = control.Write([]byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, 10)
	if _, err = io.ReadFull(control, reply); err != nil || reply[1] != 0 || reply[3] != 1 {
		t.Fatalf("SOCKS UDP association: %v %v", reply, err)
	}
	relay := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: int(reply[8])<<8 | int(reply[9])}
	client, err := net.DialUDP("udp4", nil, relay)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	targets := make([]*net.UDPConn, 2)
	for i := range targets {
		pc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		defer pc.Close()
		targets[i] = pc
		go func() {
			buffer := make([]byte, 1024)
			for {
				n, address, e := pc.ReadFromUDP(buffer)
				if e != nil {
					return
				}
				_, _ = pc.WriteToUDP(buffer[:n], address)
			}
		}()
	}
	echo := func(target *net.UDPConn, payload string) {
		t.Helper()
		port := target.LocalAddr().(*net.UDPAddr).Port
		packet := append([]byte{0, 0, 0, 1, 127, 0, 0, 1, byte(port >> 8), byte(port)}, payload...)
		_ = client.SetDeadline(time.Now().Add(4 * time.Second))
		if _, e := client.Write(packet); e != nil {
			t.Fatal(e)
		}
		got := make([]byte, 1024)
		if n, e := client.Read(got); e != nil || !bytes.Equal(got[:n], packet) {
			t.Fatalf("UDP echo: %v %x", e, got[:n])
		}
	}
	echo(targets[0], "one")
	echo(targets[1], "second")
	a := findLiveSession(t, api, targets[0].LocalAddr().String(), "UDP", route, 3)
	b := findLiveSession(t, api, targets[1].LocalAddr().String(), "UDP", route, 6)
	if a.ID == b.ID {
		t.Fatal("UDP destinations share an ID")
	}
	if err := api.close(a.ID); err != nil {
		t.Fatal(err)
	}
	echo(targets[1], "again")
	if row := findLiveSession(t, api, b.Destination, "UDP", route, 11); row.ID != b.ID {
		t.Fatal("closing one UDP destination interrupted the other destination")
	}
	if _, rows, err := api.snapshot(time.Now()); err != nil || rows[a.ID] != nil {
		t.Fatalf("closed UDP destination still tracked: %v", err)
	}
	echo(targets[0], "new")
	if row := findLiveSession(t, api, a.Destination, "UDP", route, 3); row.ID == a.ID {
		t.Fatal("closed UDP destination did not create a new flow")
	}
	if err := api.close(""); err != nil {
		t.Fatal(err)
	}
	if _, rows, err := api.snapshot(time.Now()); err != nil || len(rows) != 0 {
		t.Fatalf("close all left active sessions: %+v %v", rows, err)
	}
}

func checkLiveIPv6PolicyReload(t *testing.T, dialer proxy.Dialer, api *sessionAPI, file string, original *AppConfig) {
	t.Helper()
	listener, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() { defer conn.Close(); _, _ = io.Copy(conn, conn) }()
		}
	}()
	cfg := *original
	cfg.Routing.CustomRulesEnabled = true
	path := filepath.Join(filepath.Dir(file), "route-policy.json")
	cfg.Routing.CustomRules = "IP-CIDR6,::1/128,DIRECT"
	if err := writeRoutePolicy(path, &cfg); err != nil {
		t.Fatal(err)
	}
	time.Sleep(550 * time.Millisecond)
	address := listener.Addr().String()
	conn, err := dialer.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	echoSessionTCP(t, conn, "before")
	before := findLiveSession(t, api, address, "TCP", "direct", 6)
	cfg.Routing.CustomRules = "IP-CIDR6,::1/128,REJECT"
	if err := writeRoutePolicy(path, &cfg); err != nil {
		t.Fatal(err)
	}
	time.Sleep(550 * time.Millisecond)
	rejected, err := dialer.Dial("tcp", address)
	if err == nil {
		defer rejected.Close()
		_ = rejected.SetDeadline(time.Now().Add(2 * time.Second))
		_, _ = io.WriteString(rejected, "blocked")
		if _, err := rejected.Read(make([]byte, 1)); err == nil {
			t.Fatal("new flow ignored the synchronized rejection rule")
		}
	}
	echoSessionTCP(t, conn, "after")
	if after := findLiveSession(t, api, address, "TCP", "direct", 11); after.ID != before.ID {
		t.Fatal("routing reload replaced the active connection")
	}
}
