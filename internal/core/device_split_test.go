package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeviceVPNNormalizesExistingWindowsProfile(t *testing.T) {
	c := &AppConfig{Version: 6, Tun: TunSettings{Enabled: false}, Routing: RoutingSettings{ProxyMode: "global"}}
	normalizeConfigForOS(c, t.TempDir(), "windows")
	if !c.Tun.Enabled {
		t.Fatal("existing profile must use device VPN")
	}
}
func TestEmptySplitListKeepsModeWithoutDefaultRules(t *testing.T) {
	c := &AppConfig{Version: 7, Routing: RoutingSettings{ProxyMode: "pac", CustomRulesEnabled: true}}
	normalizeConfigForOS(c, t.TempDir(), "windows")
	if c.Routing.ProxyMode != "pac" || len(c.Routing.RuleURLs) != 0 {
		t.Fatal("empty exception list must remain selected without external rules")
	}
	n, e := ParseEngineLink("vless://00000000-0000-4000-8000-000000000001@example.com:443?type=tcp&security=none")
	if e != nil {
		t.Fatal(e)
	}
	path, _, _, e := writeEngineRuntimeConfigs(&Store{runtimeDir: t.TempDir()}, c, *n)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(path)
	if e != nil || strings.Contains(string(raw), "outboundTag") {
		t.Fatalf("unexpected routing: %s (%v)", raw, e)
	}
}
func TestSplitListUsesOnlyExplicitExceptions(t *testing.T) {
	c := &AppConfig{Version: 7, Routing: RoutingSettings{ProxyMode: "pac", CustomRulesEnabled: true, CustomRules: "DOMAIN-SUFFIX,hh.ru,DIRECT"}}
	normalizeConfigForOS(c, t.TempDir(), "windows")
	n, e := ParseEngineLink("vless://00000000-0000-4000-8000-000000000001@example.com:443?type=tcp&security=none")
	if e != nil {
		t.Fatal(e)
	}
	path, _, _, e := writeEngineRuntimeConfigs(&Store{runtimeDir: t.TempDir()}, c, *n)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(filepath.Join(filepath.Dir(path), "route-policy.json"))
	if e != nil || !strings.Contains(string(raw), `"value":"hh.ru"`) {
		t.Fatalf("missing exception: %s (%v)", raw, e)
	}
}
