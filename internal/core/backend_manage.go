package core

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

func (b *Backend) SwitchNode(nodeID string) error {
	b.switchMu.Lock()
	defer b.switchMu.Unlock()
	b.mu.RLock()
	previousID := b.cfg.ActiveNodeID
	previous := b.findNode(previousID)
	var previousNode NodeConfig
	if previous != nil {
		previousNode = *previous
	}
	running := b.state.Running
	withTun := b.state.TunRunning
	b.mu.RUnlock()
	if previousID == nodeID {
		return nil
	}
	if err := b.SetActiveNode(nodeID); err != nil {
		return err
	}
	if running {
		if handled, err := b.switchCoreKeepingTun(previousNode); handled {
			return err
		}
		if err := b.RestartProxy(StartRequest{WithTun: withTun}); err != nil {
			_ = b.SetActiveNode(previousID)
			if stopErr := b.StopProxy(); stopErr != nil {
				return fmt.Errorf("переключение: %w; восстановление маршрутов: %v", err, stopErr)
			}
			if restoreErr := b.StartProxy(StartRequest{WithTun: withTun}); restoreErr != nil {
				return fmt.Errorf("переключение: %w; восстановление соединения: %v", err, restoreErr)
			}
			return fmt.Errorf("переключение: %w; предыдущее соединение восстановлено", err)
		}
	}
	return nil
}

func (b *Backend) StartReverseForwarder() error {
 return errors.New("reverse forwarder is unavailable for supported protocols")
}

func (b *Backend) StopReverseForwarder() error {
	b.mu.Lock()
	running := b.revProc.IsRunning()
	b.mu.Unlock()

	var stopErr error
	if running {
		stopErr = b.revProc.Stop(2 * time.Second)
	}

	b.mu.Lock()
	if stopErr != nil {
		b.state.LastError = stopErr.Error()
	}
	b.state.ReverseRunning = false
	b.emitStateLocked()
	b.mu.Unlock()
	if stopErr != nil {
		return stopErr
	}
	return nil
}

func (b *Backend) SetRoutingMode(mode string) error {
	mode = strings.ToLower(strings.TrimSpace(mode))
	switch mode {
	case "global", "direct", "pac":
	default:
		return fmt.Errorf("invalid routing mode: %s", mode)
	}

	b.mu.Lock()
	if strings.EqualFold(strings.TrimSpace(b.cfg.Routing.ProxyMode), mode) {
		b.mu.Unlock()
		return nil
	}
	previous := b.cfg.Routing.ProxyMode
	b.cfg.Routing.ProxyMode = mode
	if err := b.store.Save(b.cfg); err != nil {
		b.cfg.Routing.ProxyMode = previous
		b.mu.Unlock()
		return err
	}
	running := b.state.Running
	withTun := b.state.TunRunning
	b.emitStateLocked()
	b.mu.Unlock()

	if !running {
		return nil
	}
	b.addLog("info", "route", fmt.Sprintf("routing mode changed to %s; applying now", mode))
	if err := b.RestartProxy(StartRequest{WithTun: withTun}); err != nil {
		b.mu.Lock()
		b.cfg.Routing.ProxyMode = previous
		saveErr := b.store.Save(b.cfg)
		stillRunning := b.state.Running
		b.emitStateLocked()
		b.mu.Unlock()

		var recoverErr error
		if !stillRunning {
			recoverErr = b.StartProxy(StartRequest{WithTun: withTun})
		}
		if saveErr != nil {
			return fmt.Errorf("apply routing mode %s failed: %w; rollback save failed: %v", mode, err, saveErr)
		}
		if recoverErr != nil {
			return fmt.Errorf("apply routing mode %s failed: %w; restoring previous mode failed: %v", mode, err, recoverErr)
		}
		return fmt.Errorf("apply routing mode %s failed; restored previous mode: %w", mode, err)
	}
	return nil
}

func (b *Backend) ProbeNode(nodeID string) (LatencyResult, error) {
	b.mu.Lock()
	if err := b.ensureCoreBinariesLocked(); err != nil {
		b.mu.Unlock()
		return LatencyResult{}, err
	}
	node := b.findNode(nodeID)
	var nodeCopy NodeConfig
	if node != nil {
		nodeCopy = *node
	}
	cfg := cloneConfig(b.cfg)
	b.mu.Unlock()
	if node == nil {
		return LatencyResult{}, fmt.Errorf("node not found")
	}
	result := probeNodeLatency(nodeCopy, *cfg, b.store.RuntimeDir())
	b.mu.Lock()
	defer b.mu.Unlock()
	b.latencyByID[nodeID] = result
	b.refreshLatencySliceLocked()
	b.emitStateLocked()
	if result.Error != "" {
		return result, errors.New(result.Error)
	}
	return result, nil
}

func (b *Backend) ProbeAllNodes() []LatencyResult {
	b.mu.Lock()
	if err := b.ensureCoreBinariesLocked(); err != nil {
		b.state.LastError = err.Error()
		b.emitStateLocked()
		b.mu.Unlock()
		return []LatencyResult{}
	}
	nodes := append([]NodeConfig(nil), b.cfg.Nodes...)
	cfg := cloneConfig(b.cfg)
	b.mu.Unlock()
	results := make([]LatencyResult, 0, len(nodes))
	for _, node := range nodes {
		results = append(results, probeNodeLatency(node, *cfg, b.store.RuntimeDir()))
	}
	sortLatencyResults(results)
	b.mu.Lock()
	for _, r := range results {
		b.latencyByID[r.NodeID] = r
	}
	b.refreshLatencySliceLocked()
	b.emitStateLocked()
	b.mu.Unlock()
	return results
}

func (b *Backend) AutoSelectLowestLatency() (LatencyResult, error) {
	results := b.ProbeAllNodes()
	if len(results) == 0 {
		return LatencyResult{}, errors.New("no nodes")
	}
	best := results[0]
	if !best.ConnectOK || best.LatencyMs < 0 {
		return best, errors.New("no reachable node")
	}
	if err := b.SwitchNode(best.NodeID); err != nil {
		return best, err
	}
	return best, nil
}

func (b *Backend) SortNodesByName() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	sort.SliceStable(b.cfg.Nodes, func(i, j int) bool {
		return strings.ToLower(b.cfg.Nodes[i].Name) < strings.ToLower(b.cfg.Nodes[j].Name)
	})
	if err := b.store.Save(b.cfg); err != nil {
		return err
	}
	b.emitStateLocked()
	return nil
}

func (b *Backend) SortNodesByLatency() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	sort.SliceStable(b.cfg.Nodes, func(i, j int) bool {
		li, lok := b.latencyByID[b.cfg.Nodes[i].ID]
		lj, jok := b.latencyByID[b.cfg.Nodes[j].ID]
		if lok != jok {
			return lok
		}
		if !lok {
			return strings.ToLower(b.cfg.Nodes[i].Name) < strings.ToLower(b.cfg.Nodes[j].Name)
		}
		if li.ConnectOK != lj.ConnectOK {
			return li.ConnectOK
		}
		if li.LatencyMs < 0 {
			return false
		}
		if lj.LatencyMs < 0 {
			return true
		}
		return li.LatencyMs < lj.LatencyMs
	})
	if err := b.store.Save(b.cfg); err != nil {
		return err
	}
	b.emitStateLocked()
	return nil
}

func (b *Backend) DetectIPDirect() IPDetectResult {
	return b.detectIPStateful(false)
}

func (b *Backend) DetectIPProxy() IPDetectResult {
	return b.detectIPStateful(true)
}

func (b *Backend) GetLANProxyInfo() LANProxyInfo {
	b.mu.RLock()
	port := b.effectiveLocalPortLocked()
	ready := b.state.CoreRunning || b.state.Running
	b.mu.RUnlock()
	if port <= 0 {
		port = 1080
	}
	return LANProxyInfo{
		Port:  port,
		IPs:   localLANIPv4s(),
		Ready: ready,
	}
}

func (b *Backend) detectIPStateful(useProxy bool) IPDetectResult {
	b.mu.RLock()
	port := b.effectiveLocalPortLocked()
	b.mu.RUnlock()
	result := detectIP(useProxy, port)
	b.mu.Lock()
	defer b.mu.Unlock()
	if result.Error != "" {
		b.state.LastError = result.Error
	}
	return result
}

func (b *Backend) effectiveLocalPortLocked() int {
	if b.runningLocalPort > 0 {
		return b.runningLocalPort
	}
	return b.cfg.Core.LocalPort
}

func (b *Backend) GetState() RuntimeState {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.snapshotStateLocked()
}

func (b *Backend) GetLogs(level string, limit int) []LogEntry {
	b.mu.RLock()
	defer b.mu.RUnlock()
	level = strings.ToLower(strings.TrimSpace(level))
	if limit <= 0 || limit > 20000 {
		limit = 5000
	}
	out := make([]LogEntry, 0, limit)
	for i := len(b.logs) - 1; i >= 0 && len(out) < limit; i-- {
		l := b.logs[i]
		if level != "" && level != "all" && l.Level != level {
			continue
		}
		out = append(out, l)
	}
	return out
}

func (b *Backend) GetConnections() []ActiveConnection {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := topConnections(b.connections, len(b.connections))
	if out == nil {
		return []ActiveConnection{}
	}
	return out
}

func (b *Backend) CloseConnection(connectionID string) error {
	connectionID = strings.TrimSpace(connectionID)
	if connectionID == "" {
		return errors.New("connection id is empty")
	}

	b.mu.RLock()
	conn, ok := b.connections[connectionID]
	api := b.sessionAPI
	var snapshot ActiveConnection
	if ok && conn != nil {
		snapshot = *conn
	}
	b.mu.RUnlock()
	if !ok {
		return fmt.Errorf("connection not found: %s", connectionID)
	}

	if api == nil { return errors.New("connection telemetry unavailable") }
	if err := api.close(snapshot.ID); err != nil {
		return err
	}

	b.mu.Lock()
	delete(b.connections, connectionID)
	b.state.Connections = topConnections(b.connections, len(b.connections))
	b.emitStateLocked()
	b.mu.Unlock()
	return nil
}

func (b *Backend) CloseAllConnections() error {
	b.mu.RLock()
	running := b.state.Running
	withTun := b.state.TunRunning
	api := b.sessionAPI
	b.mu.RUnlock()

	if running && api != nil {
		return api.close("")
	}
	if running {
		if err := b.RestartProxy(StartRequest{WithTun: withTun}); err != nil {
			return err
		}
	}

	b.mu.Lock()
	b.connections = map[string]*ActiveConnection{}
	b.state.Connections = []ActiveConnection{}
	b.emitStateLocked()
	b.mu.Unlock()
	return nil
}

func (b *Backend) GetUsageHistory(limit int) []UsageDay {
	b.mu.RLock()
	defer b.mu.RUnlock()
	days := append([]UsageDay(nil), b.usageDays...)
	for i := range days { days[i].Hours = append([]UsageHour(nil), days[i].Hours...) }
	sort.Slice(days, func(i, j int) bool { return days[i].Date < days[j].Date })
	if limit <= 0 || limit > len(days) {
		limit = len(days)
	}
	if limit == 0 {
		return []UsageDay{}
	}
	return append([]UsageDay(nil), days[len(days)-limit:]...)
}

func (b *Backend) ImportNodeShare(name string, link string) (NodeConfig, error) {
	return b.ImportShortLink(name, link)
}

func (b *Backend) ExportNodeShare(nodeID string) (string, error) {
	return b.ExportShortLink(nodeID)
}
