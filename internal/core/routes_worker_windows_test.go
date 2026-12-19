//go:build windows

package core

import (
	"context"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestWindowsRouteWorkerReusesNetworkingModules(t *testing.T) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("requires elevated desktop helper")
	}
	defer closeWindowsRouteWorker()
	warmWindowsRouteWorker()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var logs string
	used, err := runWindowsRouteWorker(ctx, "Get-NetRoute -AddressFamily IPv4 | Select-Object -First 1 | Out-Null; 'first-route-probe'", func(s string) { logs += s })
	if !used || err != nil || !strings.Contains(logs, "first-route-probe") {
		t.Fatal("route worker not ready", used, err, logs)
	}
	routeWorkerState.Lock()
	first := routeWorkerState.worker
	routeWorkerState.Unlock()
	logs = ""
	used, err = runWindowsRouteWorker(ctx, "Get-DnsClientServerAddress | Select-Object -First 1 | Out-Null; 'second-route-probe'", func(s string) { logs += s })
	if !used || err != nil || !strings.Contains(logs, "second-route-probe") {
		t.Fatal("route worker failed second request", used, err, logs)
	}
	routeWorkerState.Lock()
	next := routeWorkerState.worker
	routeWorkerState.Unlock()
	if first != next {
		t.Fatal("route worker was recreated")
	}
	used, err = runWindowsRouteWorker(ctx, "throw 'expected route worker error'", nil)
	if !used || err == nil || !strings.Contains(err.Error(), "expected route worker error") {
		t.Fatal("route worker suppressed an error", used, err)
	}
}
