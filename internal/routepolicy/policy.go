package routepolicy

import (
	"encoding/json"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"
)

type Rule struct {
	Kind   string `json:"kind"`
	Value  string `json:"value"`
	Action string `json:"action"`
}

type Config struct {
	Mode      string   `json:"mode"`
	Sources   []Source `json:"sources,omitempty"`
	Rules     []Rule   `json:"rules"`
	BlockQUIC bool     `json:"blockQuic"`
}

// Parse accepts the persisted Connect rules and Clash classical list entries.
func Parse(line, defaultAction string) (Rule, bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
		return Rule{}, false
	}
	parts := strings.Split(line, ",")
	kind, value, action := "DOMAIN-SUFFIX", line, defaultAction
	if len(parts) >= 2 {
		kind, value = strings.ToUpper(strings.TrimSpace(parts[0])), strings.TrimSpace(parts[1])
		if len(parts) >= 3 && !strings.EqualFold(strings.TrimSpace(parts[2]), "no-resolve") {
			action = strings.ToLower(strings.TrimSpace(parts[2]))
		}
	} else if addr, err := netip.ParseAddr(strings.Trim(line, "[]")); err == nil {
		return Rule{"IP", addr.Unmap().String(), defaultAction}, true
	} else if p, err := netip.ParsePrefix(line); err == nil {
		return Rule{"IP-CIDR", p.Masked().String(), defaultAction}, true
	}
	if action != "direct" && action != "proxy" && action != "reject" {
		return Rule{}, false
	}
	switch kind {
	case "DOMAIN", "DOMAIN-SUFFIX":
		value = strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(value, "*."), "."), "."))
		if addr, err := netip.ParseAddr(strings.Trim(value, "[]")); err == nil {
			return Rule{"IP", addr.Unmap().String(), action}, true
		}
		if value == "" || strings.ContainsAny(value, " /:@*[]") {
			return Rule{}, false
		}
	case "IP-CIDR", "IP-CIDR6":
		p, err := netip.ParsePrefix(value)
		if err != nil {
			return Rule{}, false
		}
		kind, value = "IP-CIDR", p.Masked().String()
	default:
		return Rule{}, false
	}
	return Rule{kind, value, action}, true
}

var active = struct {
	sync.Mutex
	next time.Time
	cfg  Config
}{}

var path = os.Getenv("CONNECT_ROUTE_POLICY")

func Match(host string, ip netip.Addr, udp bool, port uint16) string {
	if path == "" {
		return ""
	}
	active.Lock()
	if now := time.Now(); !now.Before(active.next) {
		active.next = now.Add(500 * time.Millisecond)
		var next Config
		if raw, err := os.ReadFile(path); err == nil && json.Unmarshal(raw, &next) == nil {
			active.cfg = next
		}
	}
	cfg := active.cfg
	active.Unlock()
	if action := cfg.Match(host, ip, udp, port); action != "" {
		return action
	}
	action := matchSources(cfg.Sources, strings.ToLower(strings.TrimSuffix(host, ".")), ip.Unmap())
	if action == "" {
		switch {
		case cfg.Mode == "direct", ip.IsLoopback(), ip.IsLinkLocalUnicast(), strings.EqualFold(strings.TrimSuffix(host, "."), "localhost"):
			action = "direct"
		case cfg.Mode == "global", cfg.Mode == "pac":
			action = "proxy"
		}
	}
	if action == "proxy" && cfg.BlockQUIC && udp && port == 443 {
		return "reject"
	}
	return action
}

// QUIC fallback is applied at the client flow, leaving the server transport
// and direct exceptions free to use UDP.
func (cfg Config) Match(host string, ip netip.Addr, udp bool, port uint16) string {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	ip = ip.Unmap()
	for _, rule := range cfg.Rules {
		if rule.matches(host, ip) {
			if rule.Action == "proxy" && cfg.BlockQUIC && udp && port == 443 {
				return "reject"
			}
			return rule.Action
		}
	}
	return ""
}

func BlockQUIC() bool {
	active.Lock()
	defer active.Unlock()
	return active.cfg.BlockQUIC
}

func (r Rule) matches(host string, ip netip.Addr) bool {
	switch r.Kind {
	case "DOMAIN":
		return !ip.IsValid() && host == r.Value
	case "DOMAIN-SUFFIX":
		return !ip.IsValid() && (host == r.Value || strings.HasSuffix(host, "."+r.Value))
	case "IP":
		return ip.IsValid() && ip.String() == r.Value
	case "IP-CIDR":
		p, err := netip.ParsePrefix(r.Value)
		return err == nil && p.Contains(ip)
	}
	return false
}
