package core

import "strings"

type hevTunnelConfig struct {
	Tunnel hevTunnelSection  `yaml:"tunnel"`
	Socks5 hevSocks5Section  `yaml:"socks5"`
	MapDNS *hevMapDNSSection `yaml:"mapdns,omitempty"`
	Misc   *hevMiscSection   `yaml:"misc,omitempty"`
}

type hevTunnelSection struct {
	Name       string `yaml:"name"`
	MTU        int    `yaml:"mtu"`
	MultiQueue bool   `yaml:"multi-queue"`
	IPv4       string `yaml:"ipv4"`
	IPv6       string `yaml:"ipv6"`
}

type hevSocks5Section struct {
	Port        int    `yaml:"port"`
	Address     string `yaml:"address"`
	UDP         string `yaml:"udp"`
	Mark        int    `yaml:"mark"`
	TCPFastOpen bool   `yaml:"tcp-fastopen"`
}

type hevMapDNSSection struct {
	Address   string `yaml:"address"`
	Port      int    `yaml:"port"`
	Network   string `yaml:"network"`
	Netmask   string `yaml:"netmask"`
	CacheSize int    `yaml:"cache-size"`
}

type hevMiscSection struct {
	TaskStackSize   int    `yaml:"task-stack-size,omitempty"`
	TCPBufferSize   int    `yaml:"tcp-buffer-size,omitempty"`
	MaxSessionCount int    `yaml:"max-session-count,omitempty"`
	ConnectTimeout  int    `yaml:"connect-timeout,omitempty"`
	LogFile         string `yaml:"log-file,omitempty"`
	LogLevel        string `yaml:"log-level,omitempty"`
}

func buildHevConfig(cfg *AppConfig, localPort int) *hevTunnelConfig {
	c := &hevTunnelConfig{
		Tunnel: hevTunnelSection{
			Name:       cfg.Tun.InterfaceName,
			MTU:        cfg.Tun.MTU,
			MultiQueue: false,
			IPv4:       cfg.Tun.IPv4,
			IPv6:       cfg.Tun.IPv6,
		},
		Socks5: hevSocks5Section{
			Port:        localPort,
			Address:     "127.0.0.1",
			UDP:         strings.TrimSpace(cfg.Tun.SocksUDP),
			Mark:        cfg.Tun.SocksMark,
			TCPFastOpen: true,
		},
		Misc: &hevMiscSection{
			TaskStackSize:   cfg.Tun.TaskStackSize,
			TCPBufferSize:   cfg.Tun.TCPBufferSize,
			MaxSessionCount: cfg.Tun.MaxSession,
			ConnectTimeout:  cfg.Tun.ConnectTimeout,
			LogFile:         "stderr",
			LogLevel:        strings.TrimSpace(cfg.Tun.LogLevel),
		},
	}
	if c.Socks5.UDP == "" {
		c.Socks5.UDP = "udp"
	}
	if cfg.Tun.MapDNSEnabled {
		c.MapDNS = &hevMapDNSSection{
			Address:   cfg.Tun.MapDNSAddress,
			Port:      cfg.Tun.MapDNSPort,
			Network:   cfg.Tun.MapDNSNetwork,
			Netmask:   cfg.Tun.MapDNSNetmask,
			CacheSize: 10000,
		}
	}
	if c.Misc.LogLevel == "" {
		c.Misc.LogLevel = "warn"
	}
	return c
}

func writeRuntimeConfigs(store *Store, cfg *AppConfig, node NodeConfig, _ string) (string, string, int, error) {
 return writeEngineRuntimeConfigs(store,cfg,node)
}
