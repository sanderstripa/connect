package core

import (
	"encoding/json"
	"github.com/SUDOKU-ASCII/sudoku-desktop/internal/routepolicy"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRoutingSyncMergesExistingExclusionsWithoutLoss(t *testing.T) {
	d, _ := syncDomainSet([]string{"desk.example"})
	b, _ := syncDomainSet([]string{"browser.example"})
	first := mergeRoutingSets(d, b, nil, false)
	if !reflect.DeepEqual(first, []string{"browser.example", "desk.example"}) {
		t.Fatalf("first merge: %v", first)
	}
	baseline, _ := syncDomainSet(first)
	d, _ = syncDomainSet([]string{"desk.example", "added.example"})
	b, _ = syncDomainSet([]string{"desk.example", "browser.example", "new.example"})
	if got := mergeRoutingSets(d, b, baseline, true); !reflect.DeepEqual(got, []string{"added.example", "desk.example", "new.example"}) {
		t.Fatalf("merge edits: %v", got)
	}
	if got := mergeRoutingSets(d, nil, baseline, false); !reflect.DeepEqual(got, []string{"added.example", "desk.example"}) {
		t.Fatalf("missing browser list lost exclusions: %v", got)
	}
	if _, err := syncDomainSet([]string{"http://example.com"}); err == nil {
		t.Fatal("invalid routing input accepted")
	}
}

func TestRoutingSyncPublishesPolicyWithoutChangingActiveSession(t *testing.T) {
	dir := t.TempDir()
	store := &Store{configPath: filepath.Join(dir, "config.json"), runtimeDir: dir, logDir: dir, rootDir: dir}
	cfg := DefaultConfig(t.TempDir())
	cfg.UI.SyncBrowserRouting = true
	cfg.UI.RoutingSyncGeneration = 2
	cfg.Routing.ProxyMode = "pac"
	cfg.Routing.CustomRulesEnabled = true
	cfg.Routing.CustomRules = "DOMAIN-SUFFIX,desktop.example,DIRECT"
	path := filepath.Join(t.TempDir(), "route-policy.json")
	b := &Backend{
		cfg: cfg, store: store, routePolicyPath: path, routePolicyTun: true,
		state: RuntimeState{Running: true, CoreRunning: true, TunRunning: true},
	}
	_, domains, _, err := b.SyncRouting(RoutingSyncRequest{Domains: []string{"Browser.Example.", "[2001:db8::1]"}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(domains, []string{"2001:db8::1", "browser.example", "desktop.example"}) {
		t.Fatalf("unexpected merged exclusions: %v", domains)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var policy routepolicy.Config
	if err := json.Unmarshal(data, &policy); err != nil {
		t.Fatal(err)
	}
	if action := policy.Match("sub.browser.example", netip.Addr{}, false, 443); action != "direct" {
		t.Fatalf("running core policy missed synchronized subdomain: %q", action)
	}
	if action := policy.Match("", netip.MustParseAddr("2001:db8::1"), false, 443); action != "direct" {
		t.Fatalf("running core policy missed synchronized IPv6: %q", action)
	}
	if !b.state.Running || !b.state.TunRunning {
		t.Fatal("synchronization changed VPN ownership or connection state")
	}
}
