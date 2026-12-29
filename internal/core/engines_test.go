package core

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func TestXhttpImportPreservesSettings(t *testing.T) {
	n, e := ParseEngineLink("vless://00000000-0000-0000-0000-000000000001@example.com:443?type=xhttp&security=tls&sni=cover.example&host=cdn.example&path=%2Fassets&mode=packet-up&extra=%7B%22scMaxEachPostBytes%22%3A1000000%7D#My%20Xray")
	if e != nil {
		t.Fatal(e)
	}
	var cfg map[string]any
	json.Unmarshal([]byte(n.EngineConfig), &cfg)
	stream := cfg["streamSettings"].(map[string]any)
	x := stream["xhttpSettings"].(map[string]any)
	if n.Protocol != "xray" || x["path"] != "/assets" || x["mode"] != "packet-up" || x["host"] != "cdn.example" || stream["tlsSettings"].(map[string]any)["allowInsecure"] != false {
		t.Fatal(n.EngineConfig)
	}
	if !strings.Contains(n.EngineConfig, "scMaxEachPostBytes") {
		t.Fatal("lost extra")
	}
}
func TestEngineImportRejectsBadInputs(t *testing.T) {
	for _, s := range []string{"vless://key@example.com:0", "vless://key@example.com:443?security=reality", "vless://key@example.com:443?type=unknown", `{"token":"secret","endpoint":{"dial_address":"host"}}`} {
		if _, e := ParseEngineLink(s); e == nil {
			t.Errorf("accepted %s", s)
		}
	}
}
func TestRemovedProtocolImportRejected(t *testing.T) {
	for _, input := range []string{"mist://test", `{"token":"test","endpoint":{"dial_address":"127.0.0.1:443"}}`} {
		if _, err := ParseEngineLink(input); err == nil {
			t.Fatal("accepted removed protocol")
		}
	}
}

func TestNormalizeRemovesUnsupportedProfiles(t *testing.T) {
	cfg := &AppConfig{ActiveNodeID: "removed", Nodes: []NodeConfig{
		{ID: "removed", Protocol: "mist"}, {ID: "legacy", Protocol: "sudoku"}, {ID: "implicit"}, {ID: "kept", Protocol: "xray"},
	}}
	normalizeConfigForOS(cfg, t.TempDir(), "windows")
	if len(cfg.Nodes) != 1 || cfg.Nodes[0].ID != "kept" || cfg.ActiveNodeID != "kept" {
		t.Fatalf("unsupported profile retained or active profile not repaired: %+v", cfg)
	}
}

func TestXrayRuntimeFlatSettings(t *testing.T) {
	const uuid = "00000000-0000-0000-0000-000000000001"
	cases := []struct {
		name, link, legacyKey string
		want                 map[string]any
	}{
		{"vless-xhttp", "vless://"+uuid+"@example.com:443?type=xhttp&security=tls&sni=cover.example&host=cdn.example&path=%2Fassets&mode=packet-up", "vnext", map[string]any{"address":"example.com","port":float64(443),"id":uuid,"encryption":"none"}},
		{"vless-reality", "vless://"+uuid+"@example.com:443?type=tcp&security=reality&sni=cover.example&pbk=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&sid=0123456789abcdef&fp=chrome&flow=xtls-rprx-vision", "vnext", map[string]any{"address":"example.com","port":float64(443),"id":uuid,"encryption":"none","flow":"xtls-rprx-vision"}},
		{"vmess", "vmess://"+base64.RawStdEncoding.EncodeToString([]byte(`{"add":"example.com","port":"443","id":"`+uuid+`","net":"ws","tls":"tls","path":"/websocket","scy":"auto","aid":"0"}`)), "vnext", map[string]any{"address":"example.com","port":float64(443),"id":uuid,"security":"auto"}},
		{"trojan", "trojan://test-password@example.com:443?type=tcp&security=tls", "servers", map[string]any{"address":"example.com","port":float64(443),"password":"test-password"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n, err := ParseEngineLink(tc.link)
			if err != nil { t.Fatal(err) }
			saved := n.EngineConfig
			var original map[string]any
			if err = json.Unmarshal([]byte(saved), &original); err != nil { t.Fatal(err) }
			n.LocalPort = 10808
			cfg := &AppConfig{}
			path, _, _, err := writeEngineRuntimeConfigs(&Store{runtimeDir:t.TempDir()}, cfg, *n)
			if err != nil { t.Fatal(err) }
			raw, err := os.ReadFile(path)
			if err != nil { t.Fatal(err) }
			var runtime map[string]any
			if err = json.Unmarshal(raw, &runtime); err != nil { t.Fatal(err) }
			outbound := runtime["outbounds"].([]any)[0].(map[string]any)
			settings := outbound["settings"].(map[string]any)
			if _, exists := settings[tc.legacyKey]; exists { t.Fatal("legacy settings retained") }
			for k, want := range tc.want {
				if !reflect.DeepEqual(settings[k], want) { t.Fatalf("setting %s: got %v want %v", k, settings[k], want) }
			}
			if !reflect.DeepEqual(original["streamSettings"], outbound["streamSettings"]) || n.EngineConfig != saved {
				t.Fatal("transport settings or stored profile changed")
			}
			before, _ := json.Marshal(outbound)
			if err := normalizeXrayOutbound(outbound); err != nil { t.Fatal(err) }
			after, _ := json.Marshal(outbound)
			if string(before) != string(after) { t.Fatal("already-flat settings changed") }
			if binary := os.Getenv("CONNECT_TEST_XRAY_BIN"); binary != "" {
				cmd := exec.Command(binary, "run", "-test", "-config", path)
				if output, err := cmd.CombinedOutput(); err != nil { t.Fatalf("Xray rejected runtime configuration: %v\n%s", err, output) }
			}
		})
	}
}

func TestXrayRuntimeRejectsAmbiguousLegacySettings(t *testing.T) {
	for _, raw := range []string{
		`{"protocol":"vless","settings":{"vnext":[]}}`,
		`{"protocol":"vless","settings":{"vnext":[{"address":"example.com","port":443,"users":[{},{}]}]}}`,
		`{"protocol":"trojan","settings":{"address":"other.example","servers":[{"address":"example.com","port":443,"password":"test"}]}}`,
	} {
		var outbound map[string]any
		if err := json.Unmarshal([]byte(raw), &outbound); err != nil { t.Fatal(err) }
		if err := normalizeXrayOutbound(outbound); err == nil { t.Fatal("accepted ambiguous settings") }
	}
}
