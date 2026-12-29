package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

type proxyStartPlan struct {
	node              NodeConfig
	runtimeConfig     *AppConfig
	runtimeWarnings   []string
	withTun           bool
	engineConfigPath  string
	hevConfigPath     string
	localPort         int
	workDir           string
	engineBinary      string
	hevBinary         string
	coreLogLevel      string
	trafficStatsFile  string
	routing           RoutingSettings
	tun               TunSettings
	portForwards      []PortForwardRule
	staleRouteState   *routeContext
	staleTunRunning   bool
	staleTunInterface string
}

// prepareProxyStartLocked builds an immutable snapshot for one start operation.
// The caller must hold b.mu.
func (b *Backend) prepareProxyStartLocked(req StartRequest) (proxyStartPlan, error) {
	plan := proxyStartPlan{
		staleRouteState:   b.routeState,
		staleTunRunning:   b.tunRunningLocked(),
		staleTunInterface: strings.TrimSpace(b.runningTunInterface),
	}
	if err := b.ensureCoreBinariesLocked(); err != nil {
		b.setStartErrorLocked(err)
		return proxyStartPlan{}, err
	}

	node := b.findNode(b.cfg.ActiveNodeID)
	if node == nil {
		return proxyStartPlan{}, errors.New("no active node")
	}
	plan.node = *node
	switch protocolOf(plan.node) {
	case "xray", "amneziawg", "tsudoku":
	default:
		return proxyStartPlan{}, fmt.Errorf("unsupported protocol: %s", protocolOf(plan.node))
	}
	plan.withTun = req.WithTun && b.cfg.Tun.Enabled
	if b.browserOnly {
		plan.withTun = false
	}
	if runtime.GOOS == "windows" && !b.browserOnly {
		plan.withTun = true
	}

	runtimeConfig, warnings, err := effectiveRuntimeConfig(b.cfg, plan.withTun)
	if err != nil {
		b.setStartErrorLocked(err)
		return proxyStartPlan{}, err
	}
	// HEV owns MapDNS for every SOCKS core. Keep its virtual resolver stable
	// across protocols; a global UDP/443 firewall rule also blocks transports.
	runtimeConfig.Tun.Enabled = plan.withTun
	if plan.withTun && runtimeConfig.Tun.MTU > 1500 {
		runtimeConfig.Tun.MTU = 1500
	}
	if protocolOf(plan.node) == "amneziawg" && (runtimeConfig.Routing.ProxyMode != "global" || runtimeConfig.Routing.CustomRulesEnabled) {
		return proxyStartPlan{}, fmt.Errorf("AmneziaWG: выберите режим Весь трафик / select All traffic")
	}
	if plan.withTun && protocolOf(plan.node) == "tsudoku" {
		// Resolve by the system before capturing traffic. TSudoku otherwise resolves
		// its own server via DoH after TUN comes up, which can create a routing loop.
		ip := resolveServerIPFromAddress(plan.node.ServerAddress)
		if ip == "" {
			return proxyStartPlan{}, fmt.Errorf("TSudoku: server has no reachable IPv4 endpoint for TUN")
		}
		var options map[string]any
		if err := json.Unmarshal([]byte(plan.node.EngineConfig), &options); err != nil {
			return proxyStartPlan{}, fmt.Errorf("TSudoku: invalid saved configuration")
		}
		if err := validateTSudokuConfig(options); err != nil {
			return proxyStartPlan{}, err
		}
		if options["server"] != plan.node.ServerAddress {
			return proxyStartPlan{}, fmt.Errorf("TSudoku: server address mismatch")
		}
		if ht, ok := options["httpht"].(map[string]any); ok && ht["enable"] == true && (ht["host"] == nil || ht["host"] == "") {
			ht["host"] = "http://" + plan.node.ServerAddress
		}
		_, port, _ := net.SplitHostPort(plan.node.ServerAddress)
		plan.node.ServerAddress = net.JoinHostPort(ip, port)
		options["server"] = plan.node.ServerAddress
		raw, err := json.Marshal(options)
		if err != nil {
			return proxyStartPlan{}, err
		}
		plan.node.EngineConfig = string(raw)
	}
	engineConfigPath, hevConfigPath, localPort, err := writeRuntimeConfigs(b.store, runtimeConfig, plan.node, b.pacURL)
	if err != nil {
		b.setStartErrorLocked(err)
		return proxyStartPlan{}, err
	}

	plan.runtimeConfig = runtimeConfig
	plan.runtimeWarnings = warnings
	plan.engineConfigPath = engineConfigPath
	plan.hevConfigPath = hevConfigPath
	plan.localPort = localPort
	plan.workDir = runtimeConfig.Core.WorkingDir
	plan.engineBinary = defaultBinaryPath(b.store.RuntimeDir(), engineName(plan.node))
	if fileMissing(plan.engineBinary) {
		return proxyStartPlan{}, fmt.Errorf("ядро %s не найдено", protocolOf(plan.node))
	}
	componentName := protocolOf(plan.node)
	componentFile := componentName + ".exe"
	if componentName == "amneziawg" {
		componentFile = "awg-client.exe"
	}
	plan.engineBinary, err = b.resolveComponentLocked(componentName, componentFile, plan.engineBinary)
	if err != nil {
		return proxyStartPlan{}, err
	}
	plan.hevBinary = runtimeConfig.Core.HevBinary
	plan.coreLogLevel = runtimeConfig.Core.LogLevel
	plan.trafficStatsFile = ""
	plan.routing = runtimeConfig.Routing
	plan.tun = runtimeConfig.Tun
	// QUIC fallback is enforced inside Xray; never block physical UDP/443.
	plan.tun.BlockQUIC = false
	plan.portForwards = append([]PortForwardRule(nil), runtimeConfig.PortForwards...)
	return plan, nil
}

func (b *Backend) setStartErrorLocked(err error) {
	if err == nil {
		return
	}
	b.state.LastError = err.Error()
	b.emitStateLocked()
}

func (b *Backend) cleanupStaleTunBeforeStart(plan *proxyStartPlan) error {
	if plan == nil {
		return nil
	}
	switch runtime.GOOS {
	case "darwin":
		return b.cleanupStaleDarwinTunBeforeStart(plan)
	case "linux":
		return b.cleanupStaleLinuxTunBeforeStart(plan)
	default:
		return nil
	}
}

func (b *Backend) cleanupStaleDarwinTunBeforeStart(plan *proxyStartPlan) error {
	detectedTunIf := strings.TrimSpace(darwinFindTunInterfaceByIPv4(plan.tun.IPv4))
	if plan.staleRouteState == nil && !plan.staleTunRunning && detectedTunIf == "" {
		return nil
	}

	tunIf := strings.TrimSpace(plan.staleTunInterface)
	if tunIf == "" {
		tunIf = detectedTunIf
	}
	if tunIf == "" {
		if routes, err := darwinNetstatRoutesIPv4(); err == nil {
			for _, route := range routes {
				if route.Destination == "default" &&
					darwinIsTunLikeInterface(route.Netif) &&
					strings.TrimSpace(route.Netif) != "" {
					tunIf = strings.TrimSpace(route.Netif)
					break
				}
			}
		}
	}
	if tunIf != "" {
		plan.tun.InterfaceName = tunIf
	}

	routeState := plan.staleRouteState
	if routeState == nil {
		physicalInterface, _ := darwinResolveOutboundBypassInterface(2 * time.Second)
		physicalInterface = strings.TrimSpace(physicalInterface)
		routeState = &routeContext{
			DefaultInterface: physicalInterface,
			PFAnchor:         fmt.Sprintf("com.apple/sudoku4x4.tun.%d", os.Getuid()),
		}
		if physicalInterface != "" {
			if service, err := darwinNetworkServiceForDevice(physicalInterface); err == nil && strings.TrimSpace(service) != "" {
				routeState.DarwinDNSSnapshots = []darwinDNSSnapshot{{
					Service:      strings.TrimSpace(service),
					WasAutomatic: true,
				}}
			}
		}
	}
	return b.teardownStaleTunState("darwin", routeState, plan.tun)
}

func (b *Backend) cleanupStaleLinuxTunBeforeStart(plan *proxyStartPlan) error {
	detectedRoutes := false
	if plan.tun.RouteTable > 0 {
		if out, err := exec.Command("ip", "rule", "show").CombinedOutput(); err == nil {
			needle := fmt.Sprintf("lookup %d", plan.tun.RouteTable)
			for _, raw := range strings.Split(string(out), "\n") {
				line := strings.TrimSpace(raw)
				if strings.HasPrefix(line, "20:") && strings.Contains(line, needle) {
					detectedRoutes = true
					break
				}
			}
		}
	}
	if detectedRoutes && strings.TrimSpace(plan.tun.InterfaceName) != "" {
		if out, err := exec.Command("ip", "route", "show", "table", fmt.Sprintf("%d", plan.tun.RouteTable)).CombinedOutput(); err == nil {
			routeOutput := string(out)
			if !strings.Contains(routeOutput, "default") ||
				!strings.Contains(routeOutput, "dev "+strings.TrimSpace(plan.tun.InterfaceName)) {
				detectedRoutes = false
			}
		}
	}
	if plan.staleRouteState == nil && !plan.staleTunRunning && !detectedRoutes {
		return nil
	}

	routeState := plan.staleRouteState
	if routeState == nil {
		routeState = &routeContext{
			ServerIP:              resolveServerIPFromAddress(plan.node.ServerAddress),
			LinuxResolvConfBackup: fmt.Sprintf("/tmp/sudoku4x4-resolv.conf.%d.bak", os.Getuid()),
		}
		if sourceIP, err := linuxDefaultOutboundIPv4(); err == nil && strings.TrimSpace(sourceIP) != "" {
			routeState.LinuxOutboundSrcIP = strings.TrimSpace(sourceIP)
		}
	}
	return b.teardownStaleTunState("linux", routeState, plan.tun)
}

func (b *Backend) teardownStaleTunState(platform string, routeState *routeContext, tun TunSettings) error {
	b.addLog("warn", "tun", platform+": detected stale TUN state; tearing down before start")
	if err := teardownRoutes(routeState, tun, func(line string) {
		b.addLog("info", "route", line)
	}); err != nil {
		b.mu.Lock()
		b.state.NeedsAdmin = isLikelyPermissionError(err)
		b.state.RouteSetupError = err.Error()
		b.setStartErrorLocked(err)
		b.mu.Unlock()
		return err
	}
	if err := b.stopTunLocked(6 * time.Second); err != nil && b.tunRunningLocked() {
		b.mu.Lock()
		b.setStartErrorLocked(err)
		b.mu.Unlock()
		return err
	}

	b.mu.Lock()
	b.routeState = nil
	b.runningTunInterface = ""
	b.tunRecovering = false
	b.state.TunRunning = false
	b.state.NeedsAdmin = false
	b.state.RouteSetupError = ""
	b.emitStateLocked()
	b.mu.Unlock()
	return nil
}
