package core

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// TSudoku v2 uses URL userinfo (server public key and client private key).
// Legacy Sudoku used an opaque base64 JSON payload; never confuse the two.
func parseTSudokuLink(link string) (*NodeConfig, error) {
	u, err := url.Parse(link)
	if err != nil || u.User == nil {
		return nil, fmt.Errorf("TSudoku 2.0: expected server-key:private-key@host:port (legacy Sudoku is incompatible)")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 || u.Hostname() == "" {
		return nil, fmt.Errorf("TSudoku: invalid server address")
	}
	private, _ := u.User.Password()
	for _, key := range []string{u.User.Username(), private} {
		raw, e := base64.RawURLEncoding.DecodeString(key)
		if e != nil || len(raw) != 32 {
			return nil, fmt.Errorf("TSudoku: invalid X25519 key")
		}
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, fmt.Errorf("TSudoku: invalid options")
	}
	config := map[string]any{"server": u.Host, "server-key": u.User.Username(), "private-key": private}
	for k, values := range q {
		if len(values) != 1 {
			return nil, fmt.Errorf("TSudoku: duplicate option %s", k)
		}
		switch k {
		case "udp", "httpht", "conns", "mode", "rules", "dns", "padding-rate", "low-entropy", "log":
			var value any
			if json.Unmarshal([]byte(values[0]), &value) != nil {
				value = values[0]
			}
			config[k] = value
		case "listen": // Connect owns the local listener.
		default:
			return nil, fmt.Errorf("TSudoku: unsupported client option %s", k)
		}
	}
	if err := validateTSudokuConfig(config); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	name := u.Fragment
	if name == "" {
		name = "TSudoku · " + u.Hostname()
	}
	return &NodeConfig{Protocol: "tsudoku", Name: name, ServerAddress: u.Host, EngineConfig: string(raw), Enabled: true}, nil
}

func validateTSudokuConfig(config map[string]any) error {
	for _, k := range []string{"server-key", "private-key"} {
		key, ok := config[k].(string)
		raw, e := base64.RawURLEncoding.DecodeString(key)
		if !ok || e != nil || len(raw) != 32 {
			return fmt.Errorf("TSudoku: invalid %s", k)
		}
	}
	server, ok := config["server"].(string)
	host, p, e := net.SplitHostPort(server)
	port, pe := strconv.Atoi(p)
	if !ok || e != nil || pe != nil || host == "" || port < 1 || port > 65535 {
		return fmt.Errorf("TSudoku: invalid server address")
	}
	if udp, exists := config["udp"]; exists {
		mode, ok := udp.(string)
		if !ok || (mode != "on" && mode != "off" && mode != "force") {
			return fmt.Errorf("TSudoku: invalid UDP mode")
		}
	}
	var typed struct {
		UDP    string `json:"udp"`
		HTTPHT struct {
			Enable bool   `json:"enable"`
			Host   string `json:"host"`
		} `json:"httpht"`
		Conns       int      `json:"conns"`
		Mode        string   `json:"mode"`
		Rules       []string `json:"rules"`
		DNS         []string `json:"dns"`
		PaddingRate float64  `json:"padding-rate"`
		LowEntropy  bool     `json:"low-entropy"`
		Log         string   `json:"log"`
	}
	raw, _ := json.Marshal(config)
	if json.Unmarshal(raw, &typed) != nil || typed.PaddingRate < 0 || typed.PaddingRate > 1 || typed.Conns < 0 || typed.Conns > 64 {
		return fmt.Errorf("TSudoku: invalid client options")
	}
	for k := range config {
		switch k {
		case "server", "server-key", "private-key", "udp", "httpht", "conns", "mode", "rules", "dns", "padding-rate", "low-entropy", "log", "listen":
		default:
			return fmt.Errorf("TSudoku: unsupported client option %s", k)
		}
	}
	return nil
}

func tsudokuRuntimeConfig(engine any, node NodeConfig, cfg *AppConfig, port int) (map[string]any, error) {
	config, ok := engine.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("TSudoku: invalid config")
	}
	if err := validateTSudokuConfig(config); err != nil {
		return nil, err
	}
	if config["server"] != node.ServerAddress {
		return nil, fmt.Errorf("TSudoku: server address mismatch")
	}
	if cfg.Routing.CustomRulesEnabled && strings.TrimSpace(cfg.Routing.CustomRules) != "" {
		return nil, fmt.Errorf("TSudoku 2.0: custom exceptions are not supported; disable them before connecting")
	}
	if cfg.Routing.ProxyMode != "global" && cfg.Routing.ProxyMode != "pac" && cfg.Routing.ProxyMode != "direct" {
		return nil, fmt.Errorf("TSudoku: invalid routing mode")
	}
	config["listen"] = net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	config["mode"] = cfg.Routing.ProxyMode
	config["log"] = "warn"
	// Don't load upstream default PAC lists in Connect's global mode.
	// An explicit empty list disables default PAC lists (the core still applies its own ad policy).
	if cfg.Routing.ProxyMode == "global" || cfg.Routing.ProxyMode == "direct" {
		config["rules"] = []string{}
	} else if len(cfg.Routing.RuleURLs) > 0 {
		config["rules"] = cfg.Routing.RuleURLs
	}
	return config, nil
}
