package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestChromeUpdateCoordinatorRequiresBothRunningVersions(t *testing.T) {
	stage := 0
	contact := func(peer, command string, _ time.Duration) (vpnPeerState, error) {
		if peer != "browser" {
			t.Fatal(peer)
		}
		old := vpnPeerState{HostVersion: "1.5.2", ExtensionVersion: "1.5.2"}
		switch command {
		case "prepare-update:1.5.3":
			return old, nil
		case "release-update:1.5.3":
			stage = 1
			return vpnPeerState{}, nil
		case "status":
			switch stage {
			case 0:
				return old, nil
			case 1:
				stage = 2
				return vpnPeerState{HostVersion: "1.5.3", ExtensionVersion: "1.5.2"}, nil
			default:
				return vpnPeerState{HostVersion: "1.5.3", ExtensionVersion: "1.5.3"}, nil
			}
		}
		t.Fatalf("unexpected command %s", command)
		return vpnPeerState{}, nil
	}
	lease, err := prepareChromeUpdate("1.5.3", contact)
	if err != nil {
		t.Fatal(err)
	}
	if err = lease.WaitVerified(t.Context()); err == nil {
		t.Fatal("verified before release")
	}
	if err = lease.Release(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err = lease.WaitVerified(ctx); err != nil {
		t.Fatal(err)
	}
	if stage != 2 {
		t.Fatal("old extension was incorrectly accepted")
	}
}
func TestChromeUpdateCoordinatorRejectsMissingWorker(t *testing.T) {
	_, err := prepareChromeUpdate("1.5.3", func(_, command string, _ time.Duration) (vpnPeerState, error) {
		if command != "status" {
			t.Fatal(command)
		}
		return vpnPeerState{}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "not reported") {
		t.Fatal(err)
	}
}
func TestChromeUpdateCoordinatorRejectsOldRunningWorkerAfterRestart(t *testing.T) {
	lease := &chromeUpdateLease{version: "1.5.3", released: true, contact: func(_, command string, _ time.Duration) (vpnPeerState, error) {
		return vpnPeerState{HostVersion: "1.5.3", ExtensionVersion: "1.5.2"}, nil
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if err := lease.WaitVerified(ctx); err == nil {
		t.Fatal("old worker accepted")
	}
}
