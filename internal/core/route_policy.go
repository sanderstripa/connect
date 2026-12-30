package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/SUDOKU-ASCII/sudoku-desktop/internal/routepolicy"
)

func writeRoutePolicy(path string, cfg *AppConfig) error {
	policy := routepolicy.Config{Mode: cfg.Routing.ProxyMode, BlockQUIC: cfg.Tun.Enabled && cfg.Tun.BlockQUIC}
	if cfg.Routing.CustomRulesEnabled {
		for _, line := range strings.Split(cfg.Routing.CustomRules, "\n") {
			if rule, ok := routepolicy.Parse(line, "direct"); ok {
				policy.Rules = append(policy.Rules, rule)
			}
		}
	}
	if cfg.Routing.ProxyMode == "pac" {
		for _, raw := range cfg.Routing.RuleURLs {
			action, source := parseRuleSource(raw)
			if action == ruleSourceReserved || !(strings.HasPrefix(source, "https://") || strings.HasPrefix(source, "http://")) {
				continue
			}
			policy.Sources = append(policy.Sources, routepolicy.Source{URL: source, Action: [...]string{"direct", "proxy", "reject"}[action]})
		}
	}
	raw, err := json.Marshal(policy)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".route-policy-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func (b *Backend) refreshRoutePolicyLocked(cfg *AppConfig) error {
	if b.routePolicyPath == "" {
		return nil
	}
	// The enabled TUN/QUIC flags belong to the running instance.
	current := *cfg
	current.Tun.Enabled = b.routePolicyTun
	return writeRoutePolicy(b.routePolicyPath, &current)
}

func routePolicyEnv(configPath string) []string {
	path := filepath.Join(filepath.Dir(configPath), "route-policy.json")
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	return []string{"CONNECT_ROUTE_POLICY=" + path}
}
