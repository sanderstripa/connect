package core

import (
	"debug/buildinfo"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/SUDOKU-ASCII/sudoku-desktop/internal/updates"
)

type componentStamp struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Build   string `json:"build"`
}

func (b *Backend) updateManagerLocked() (*updates.Manager, error) {
	return b.updateManagerForLocked("")
}

// Resolve only the requested component on the VPN hot path. Full catalog
// operations retain their original complete baselines.
func (b *Backend) updateManagerForLocked(only string) (*updates.Manager, error) {
	root, e := os.UserConfigDir()
	if e != nil {
		return nil, e
	}
	dir := filepath.Dir(defaultBinaryPath(b.store.RuntimeDir(), "xray"))
	base := map[string]updates.Baseline{"app": {Version: updates.AppVersion}, "geo": {Files: map[string]string{"geoip.dat": filepath.Join(dir, "geoip.dat"), "geosite.dat": filepath.Join(dir, "geosite.dat")}}}
	if exe, e := os.Executable(); e == nil {
		base["app"] = updates.Baseline{Version: updates.AppVersion, Executable: exe, Files: map[string]string{"Connect-Setup.exe": filepath.Join(filepath.Dir(exe), "Uninstall.exe")}}
	}
	var runtimeStamps map[string]componentStamp
	if data, err := os.ReadFile(filepath.Join(dir, "components.json")); err == nil {
		_ = json.Unmarshal(data, &runtimeStamps)
	}
	for id, name := range map[string]string{"xray": "xray.exe", "tsudoku": "tsudoku.exe"} {
		if only != "" && only != id {
			continue
		}
		file := filepath.Join(dir, name)
		stamps := map[string]componentStamp{}
		if data, e := os.ReadFile(filepath.Join(filepath.Dir(file), "components.json")); e == nil {
			_ = json.Unmarshal(data, &stamps)
		}
		version, build := "", ""
		if stamp, ok := stamps[name]; ok {
			if sum, e := fileSHA256(file); e == nil && strings.EqualFold(sum, stamp.SHA256) {
				version, build = stamp.Version, stamp.Build
			}
		}
		if version == "" {
			if info, e := buildinfo.ReadFile(file); e == nil && info.Main.Version != "" && info.Main.Version != "(devel)" {
				version = info.Main.Version
			} else if sum, e := fileSHA256(file); e == nil {
				version = "SHA256 " + sum[:12]
			}
		}
		base[id] = updates.Baseline{Version: version, Build: build, Files: map[string]string{name: file}}
	}
	if only == "" || only == "geo" {
		if ip, e := fileSHA256(base["geo"].Files["geoip.dat"]); e == nil {
			if site, e := fileSHA256(base["geo"].Files["geosite.dat"]); e == nil {
				geo := base["geo"]
				geo.Version = "SHA256 " + ip[:8] + " / " + site[:8]
				ipStamp, siteStamp := runtimeStamps["geoip.dat"], runtimeStamps["geosite.dat"]
				if ipStamp.Version != "" && ipStamp.Version == siteStamp.Version &&
					strings.EqualFold(ip, ipStamp.SHA256) && strings.EqualFold(site, siteStamp.SHA256) {
					geo.Version = ipStamp.Version
				}
				base["geo"] = geo
			}
		}
	}
	return updates.New(filepath.Join(root, "connect-components"), base), nil
}
func (b *Backend) GetUpdateStatus(id string, check, preview bool) (updates.Component, error) {
	b.mu.Lock()
	var runtimeErr error
	if id != "app" {
		runtimeErr = b.ensureCoreBinariesLocked()
	}
	// The version shown on window startup depends only on the app.
	// Avoid taking the VPN operation mutex for unrelated component hashes.
	m, err := b.updateManagerForLocked(id)
	b.mu.Unlock()
	if err != nil {
		return updates.Component{}, err
	}
	var status updates.Component
	if id != "xray" && usesBundledTelemetry(m.Baselines[id]) {
		baseline := m.Baselines[id]
		status = updates.Component{ID: id, Installed: baseline.Version, Build: baseline.Build, Releases: []updates.Release{{Version: baseline.Version}}}
	} else {
		status = m.Status(id, check, preview)
	}
	if status.Installed == "" && status.Error == "" && runtimeErr != nil && (id == "xray" || id == "tsudoku") {
		status.Error = runtimeErr.Error()
	}
	return status, nil
}
func usesBundledTelemetry(baseline updates.Baseline) bool { return baseline.Build == "Connect" }

func (b *Backend) UpdateComponent(id, version string) (updates.Result, error) {
	b.mu.Lock()
	m, e := b.updateManagerLocked()
	running := b.state.Running
	b.mu.Unlock()
	if e != nil {
		return updates.Result{}, e
	}
	if id != "xray" && usesBundledTelemetry(m.Baselines[id]) {
		return updates.Result{}, fmt.Errorf("Update this engine with Connect VPN to retain active connection telemetry")
	}
	if id == "app" && running {
		return updates.Result{}, fmt.Errorf("Disconnect VPN before updating the application")
	}
	result, err := m.Install(id, version)
	if err != nil || id != "xray" {
		return result, err
	}
	return b.applyXrayChange(m, result)
}
func (b *Backend) RollbackComponent(id string) (updates.Result, error) {
	b.mu.Lock()
	m, e := b.updateManagerLocked()
	running := b.state.Running
	b.mu.Unlock()
	if e != nil {
		return updates.Result{}, e
	}
	if id != "xray" && usesBundledTelemetry(m.Baselines[id]) {
		return updates.Result{}, fmt.Errorf("This engine is bundled with Connect VPN")
	}
	if id == "app" && running {
		return updates.Result{}, fmt.Errorf("Disconnect VPN before updating the application")
	}
	result, err := m.Rollback(id)
	if err != nil || id != "xray" {
		return result, err
	}
	return b.applyXrayChange(m, result)
}

// Component slots are immutable: a failed restart can restore the previous
// selection without overwriting an executable or losing user configuration.
func (b *Backend) applyXrayChange(m *updates.Manager, result updates.Result) (updates.Result, error) {
	b.mu.Lock()
	node := b.findNode(b.state.ActiveNodeID)
	restart := b.state.Running && node != nil && protocolOf(*node) == "xray"
	req := StartRequest{WithTun: b.state.TunRunning}
	b.mu.Unlock()
	if !restart {
		return result, nil
	}
	if err := b.RestartProxy(req); err != nil {
		if _, rollbackErr := m.Rollback("xray"); rollbackErr != nil {
			return updates.Result{}, fmt.Errorf("Xray restart failed: %v; rollback failed: %w", err, rollbackErr)
		}
		if restoreErr := b.StartProxy(req); restoreErr != nil {
			return updates.Result{}, fmt.Errorf("Xray restart failed: %v; previous core restored but connection failed: %w", err, restoreErr)
		}
		return updates.Result{}, fmt.Errorf("Xray restart failed; previous core restored: %w", err)
	}
	return result, nil
}
func (b *Backend) resolveComponentLocked(id, name, fallback string) (string, error) {
	m, e := b.updateManagerForLocked(id)
	if e != nil {
		return "", e
	}
	if id != "xray" && usesBundledTelemetry(m.Baselines[id]) {
		// Older app versions may have selected an unmodified upstream core.
		// Keep its slot on disk for users who roll back the application.
		return fallback, nil
	}
	return m.Resolve(id, name, fallback)
}
func (b *Backend) componentEnvironment(protocol string) ([]string, error) {
	if protocol != "xray" {
		return nil, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	dir := filepath.Dir(defaultBinaryPath(b.store.RuntimeDir(), "xray"))
	file, e := b.resolveComponentLocked("geo", "geoip.dat", filepath.Join(dir, "geoip.dat"))
	if e != nil {
		return nil, e
	}
	if fileMissing(file) {
		return nil, nil
	}
	return []string{"XRAY_LOCATION_ASSET=" + filepath.Dir(file)}, nil
}
