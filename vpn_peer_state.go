package main

type vpnPeerState struct {
	RoutingSyncGeneration uint64   `json:"routingSyncGeneration"`
	RoutingSyncEnabled    bool     `json:"routingSyncEnabled,omitempty"`
	RoutingDomains        []string `json:"routingDomains,omitempty"`
	Running               bool     `json:"running"`
	ProxyClaimed          bool     `json:"proxyClaimed,omitempty"`
	Error                 string   `json:"error,omitempty"`
	HostVersion           string   `json:"hostVersion,omitempty"`
	ExtensionVersion      string   `json:"extensionVersion,omitempty"`
}
