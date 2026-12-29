package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/SUDOKU-ASCII/sudoku-desktop/internal/core"
	"github.com/SUDOKU-ASCII/sudoku-desktop/internal/updates"
)

var errBrowserVPNActive = errors.New("CONNECT_BROWSER_VPN_ACTIVE")
var errDesktopVPNActive = errors.New("CONNECT_DESKTOP_VPN_ACTIVE")

func (a *App) BrowserVPNActive() (bool, error) {
	state, err := contactVPNPeer("browser", "status", 2*time.Second)
	return state.Running || state.ProxyClaimed, err
}

func (a *App) StartProxyWithBrowserHandoff(req core.StartRequest) error {
	if a.remote != nil {
		return a.remote.call("StartProxyWithBrowserHandoff", []any{req}, nil)
	}
	return a.startDesktopVPN(req, true)
}

func (a *App) startDesktopVPN(req core.StartRequest, confirmed bool) error {
	if a.backend == nil {
		return nil
	}
	release, err := lockVPNTransition()
	if err != nil {
		return err
	}
	defer release()
	if a.appUpdate.Status().Phase == "restarting" {
		return errors.New("Application update is restarting")
	}
	browser, err := a.BrowserVPNActive()
	if err != nil {
		return err
	}
	if browser && !confirmed {
		return errBrowserVPNActive
	}
	wasRunning := a.backend.GetState().Running
	if err := a.backend.StartProxy(req); err != nil {
		return err
	}
	if !browser {
		return nil
	}
	state := a.backend.GetState()
	if !state.Running || !state.CoreRunning || (req.WithTun && !state.TunRunning) {
		err := errors.New("Защищённое системное подключение не готово")
		if !wasRunning {
			err = errors.Join(err, a.backend.StopProxy())
		}
		return err
	}
	if _, err := contactVPNPeer("browser", "release", 18*time.Second); err != nil {
		if state, statusErr := contactVPNPeer("browser", "status", 2*time.Second); statusErr == nil && !state.Running && !state.ProxyClaimed {
			return nil
		}
		// Chrome may already have released its proxy even if the reply was lost.
		// Keep the verified desktop route in place to protect its traffic.
		return fmt.Errorf("Системный VPN включён, Chrome не подтвердил переключение: %w", err)
	}
	return nil
}

func (a *App) serveDesktopVPN() (io.Closer, error) {
	var mu sync.Mutex
	var rollbackUntil time.Time
	var previous core.StartRequest
	return serveVPNPeer("desktop", func(command string) (vpnPeerState, error) {
		state := a.backend.GetState()
		if strings.HasPrefix(command, "routing-sync:") {
			var req core.RoutingSyncRequest
			if err := json.Unmarshal([]byte(strings.TrimPrefix(command, "routing-sync:")), &req); err != nil {
				return vpnPeerState{}, err
			}
			enabled, domains, generation, err := a.backend.SyncRouting(req)
			return vpnPeerState{Running: state.Running, HostVersion: updates.AppVersion, RoutingSyncEnabled: enabled, RoutingSyncGeneration: generation, RoutingDomains: domains}, err
		}
		if command == "status" {
			ui := a.backend.GetConfig().UI
			return vpnPeerState{Running: state.Running || state.TunRunning, HostVersion: updates.AppVersion, RoutingSyncEnabled: ui.SyncBrowserRouting, RoutingSyncGeneration: ui.RoutingSyncGeneration}, nil
		}
		mu.Lock()
		defer mu.Unlock()
		switch command {
		case "release":
			browser, err := contactVPNPeer("browser", "status", 2*time.Second)
			if err != nil || !browser.Running {
				return vpnPeerState{}, errors.New("VPN Chrome ещё не подключён")
			}
			state = a.backend.GetState()
			if !state.Running && !state.TunRunning {
				return vpnPeerState{}, nil
			}
			rollbackUntil = time.Time{}
			previous = core.StartRequest{WithTun: state.TunRunning}
			if err := a.backend.StopProxy(); err != nil {
				return vpnPeerState{}, err
			}
			rollbackUntil = time.Now().Add(25 * time.Second)
		case "restore":
			if time.Now().After(rollbackUntil) {
				if state := a.backend.GetState(); state.Running || state.TunRunning {
					return vpnPeerState{Running: true}, nil
				}
				return vpnPeerState{}, errors.New("Восстановление системного VPN больше недоступно")
			}
			rollbackUntil = time.Time{}
			if err := a.backend.StartProxy(previous); err != nil {
				return vpnPeerState{}, err
			}
		case "commit":
			rollbackUntil = time.Time{}
		default:
			return vpnPeerState{}, errors.New("unknown desktop handoff command")
		}
		state = a.backend.GetState()
		running := state.Running || state.TunRunning
		if command == "release" && running {
			return vpnPeerState{}, errors.New("Системный VPN по-прежнему активен")
		}
		return vpnPeerState{Running: running}, nil
	})
}
