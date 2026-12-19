package core

import (
	"context"
	"net"
	"testing"
	"time"
)

func TestDNSProxyStopClosesIdleTCPClient(t *testing.T) {
	server := newDNSProxyServer(dnsProxyConfig{})
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server.tcpLn = ln
	server.wg.Add(1)
	go func() { defer server.wg.Done(); server.serveTCP() }()
	client, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		server.Stop()
		t.Fatal(err)
	}
	defer client.Close()
	deadline := time.Now().Add(time.Second)
	for {
		server.connectionsMu.Lock()
		n := len(server.connections)
		server.connectionsMu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			server.Stop()
			t.Fatal("client was not accepted")
		}
		time.Sleep(time.Millisecond)
	}
	start := time.Now()
	server.Stop()
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("idle DNS client delayed stop: %s", elapsed)
	}
	_ = client.SetReadDeadline(time.Now().Add(time.Second))
	if _, err = client.Read(make([]byte, 1)); err == nil {
		t.Fatal("DNS client survived stop")
	}
}
func TestDNSExchangeCancellationClosesPendingRead(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	read := make(chan struct{})
	go func() { _, _ = server.Read(make([]byte, 10)); close(read) }()
	done := make(chan error, 1)
	go func() {
		_, err := dnsExchangeUDPContext(ctx, func(context.Context, string, string) (net.Conn, error) { return client, nil }, "127.0.0.1:53", []byte("query"), 10*time.Second)
		done <- err
	}()
	select {
	case <-read:
	case <-time.After(time.Second):
		t.Fatal("request not written")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled exchange succeeded")
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("upstream DNS read survived cancellation")
	}
}
