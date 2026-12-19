package main

type vpnPeerState struct {
	Running          bool   `json:"running"`
	Error            string `json:"error,omitempty"`
	HostVersion      string `json:"hostVersion,omitempty"`
	ExtensionVersion string `json:"extensionVersion,omitempty"`
}
