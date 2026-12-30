package routepolicy

import (
	"net/netip"
	"testing"
)

func TestExplicitRoutesAgreeAcrossEngines(t *testing.T) {
	cfg := Config{BlockQUIC: true}
	for _, line := range []string{
		"DOMAIN,ONLY.Example.,DIRECT",
		"DOMAIN-SUFFIX, Example.org., DIRECT",
		"DOMAIN-SUFFIX,vpn.example,PROXY",
		"IP-CIDR,203.0.113.0/24,DIRECT",
		"IP-CIDR6,2001:db8:1::/48,DIRECT",
		"DOMAIN-SUFFIX,2001:db8:2::1,DIRECT",
	} {
		rule, ok := Parse(line, "direct")
		if !ok {
			t.Fatalf("invalid test rule %q", line)
		}
		cfg.Rules = append(cfg.Rules, rule)
	}
	for _, check := range []struct {
		host, addr, action string
		quic               bool
	}{
		{host: "only.example", action: "direct"},
		{host: "www.only.example"},
		{host: "WWW.Example.org.", action: "direct"},
		{host: "badexample.org"},
		{host: "example.org", action: "direct", quic: true},
		{host: "vpn.example", action: "proxy"},
		{host: "vpn.example", action: "reject", quic: true},
		{addr: "::ffff:203.0.113.7", action: "direct"},
		{addr: "203.0.114.7"},
		{addr: "2001:db8:1::2", action: "direct"},
		{addr: "2001:db8:2::1", action: "direct"},
		{addr: "2001:db8:2::2"},
	} {
		addr, _ := netip.ParseAddr(check.addr)
		if got := cfg.Match(check.host, addr, check.quic, 443); got != check.action {
			t.Errorf("%s %s with QUIC=%v: got %q, want %q", check.host, check.addr, check.quic, got, check.action)
		}
	}
}
