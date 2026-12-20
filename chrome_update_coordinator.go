package main

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type chromeUpdateContact func(peer, command string, timeout time.Duration) (vpnPeerState, error)

// chromeUpdateLease coordinates the loaded worker, not the manifest on disk.
// A Chrome process without a reachable version-aware worker cannot be
// considered updated. The caller must handle the no-browser case separately.
type chromeUpdateLease struct {
	version  string
	contact  chromeUpdateContact
	released bool
}

func prepareChromeUpdate(version string, contact chromeUpdateContact) (*chromeUpdateLease, error) {
	if !validExtensionVersion(version) || contact == nil {
		return nil, errors.New("invalid Chrome update target")
	}
	state, err := contact("browser", "status", 2*time.Second)
	if err != nil {
		return nil, err
	}
	if !validExtensionVersion(state.ExtensionVersion) || !validExtensionVersion(state.HostVersion) {
		return nil, errors.New("running Chrome extension has not reported its version")
	}
	response, err := contact("browser", "prepare-update:"+version, 7*time.Second)
	if err != nil {
		return nil, err
	}
	if response.Running || response.ProxyClaimed || response.ExtensionVersion != state.ExtensionVersion || response.HostVersion != state.HostVersion {
		_, _ = contact("browser", "cancel-update:"+version, 2*time.Second)
		return nil, errors.New("Chrome worker changed during update preparation")
	}
	return &chromeUpdateLease{version: version, contact: contact}, nil
}

func (l *chromeUpdateLease) Release() error {
	if l == nil || l.released {
		return errors.New("Chrome update was not prepared or was already released")
	}
	if _, err := l.contact("browser", "release-update:"+l.version, 3*time.Second); err != nil {
		return err
	}
	l.released = true
	return nil
}

func (l *chromeUpdateLease) Cancel() error {
	if l == nil || l.released {
		return errors.New("Chrome update is no longer cancellable through the old host")
	}
	_, err := l.contact("browser", "cancel-update:"+l.version, 2*time.Second)
	return err
}

func (l *chromeUpdateLease) WaitVerified(ctx context.Context) error {
	if l == nil || !l.released {
		return errors.New("Chrome update was not released")
	}
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		state, err := l.contact("browser", "status", time.Second)
		if err == nil && state.HostVersion == l.version && state.ExtensionVersion == l.version && !state.Running && !state.ProxyClaimed {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("Chrome did not acknowledge running version %s (last native host=%q, worker=%q, running=%t, peer error=%v): %w", l.version, state.HostVersion, state.ExtensionVersion, state.Running, err, ctx.Err())
		case <-ticker.C:
		}
	}
}
