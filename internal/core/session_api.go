package core

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Both engines expose routed flows through this authenticated loopback API.
type sessionAPI struct{ address, secret, server string }
type sessionSnapshot struct {
	UploadTotal   uint64 `json:"uploadTotal"`
	DownloadTotal uint64 `json:"downloadTotal"`
	Connections   []struct {
		ID       string    `json:"id"`
		Start    time.Time `json:"start"`
		Upload   uint64    `json:"upload"`
		Download uint64    `json:"download"`
		Chains   []string  `json:"chains"`
		Metadata struct {
			Network    string `json:"network"`
			SourceIP   string `json:"sourceIP"`
			SourcePort string `json:"sourcePort"`
			DestIP     string `json:"destinationIP"`
			DestPort   string `json:"destinationPort"`
			Host       string `json:"host"`
		} `json:"metadata"`
	} `json:"connections"`
}

func configureSessionAPI(path, protocol, server string) (*sessionAPI, error) {
	// Reserve an ephemeral loopback address, rather than a fixed public port.
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	defer ln.Close()
	var secret [32]byte
	if _, err = rand.Read(secret[:]); err != nil {
		return nil, err
	}
	api := &sessionAPI{ln.Addr().String(), hex.EncodeToString(secret[:]), server}
	if protocol == "xray" {
		return api, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var config map[string]any
	if err = json.Unmarshal(raw, &config); err != nil {
		return nil, err
	}
	config["api"] = map[string]string{"listen": api.address, "secret": api.secret}
	if err = writeJSONFile(path, config); err != nil {
		return nil, err
	}
	return api, nil
}

var sessionHTTP = &http.Client{Timeout: 450 * time.Millisecond, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (a *sessionAPI) request(method, path string) (*http.Response, error) {
	req, err := http.NewRequest(method, "http://"+a.address+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+a.secret)
	resp, err := sessionHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, fmt.Errorf("session API: HTTP %d", resp.StatusCode)
	}
	return resp, nil
}
func (a *sessionAPI) snapshot(now time.Time) (sessionSnapshot, map[string]*ActiveConnection, error) {
	var s sessionSnapshot
	res, err := a.request(http.MethodGet, "/connections")
	if err != nil {
		return s, nil, err
	}
	defer res.Body.Close()
	if err = json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&s); err != nil {
		return s, nil, err
	}
	if s.Connections == nil {
		return s, nil, fmt.Errorf("missing session snapshot")
	}
	rows := make(map[string]*ActiveConnection, len(s.Connections))
	for _, c := range s.Connections {
		m := c.Metadata
		host := m.Host
		if host == "" {
			host = m.DestIP
		}
		network := strings.ToUpper(m.Network)
		if c.ID == "" || host == "" || m.DestPort == "" || c.Start.IsZero() || (network != "TCP" && network != "UDP") {
			continue
		}
		route := ""
		if len(c.Chains) > 0 {
			switch c.Chains[0] {
			case "DIRECT", "direct":
				route = "direct"
			case a.server, "proxy":
				route = "proxy"
			}
		}
		rows[c.ID] = &ActiveConnection{ID: c.ID, Network: network, Source: net.JoinHostPort(m.SourceIP, m.SourcePort), Destination: net.JoinHostPort(host, m.DestPort), Direction: route, StartedAt: c.Start, Tx: c.Upload, Rx: c.Download, LastSeen: now, DestinationIP: m.DestIP}
	}
	return s, rows, nil
}
func (a *sessionAPI) close(id string) error {
	path := "/connections"
	if id != "" {
		path += "/" + url.PathEscape(id)
	}
	res, err := a.request(http.MethodDelete, path)
	if err != nil {
		return err
	}
	res.Body.Close()
	return nil
}

func (a *sessionAPI) engineEnv(protocol string) []string {
	if a == nil || protocol != "xray" {
		return nil
	}
	return []string{"CONNECT_XRAY_SESSION_ADDRESS=" + a.address, "CONNECT_XRAY_SESSION_SECRET=" + a.secret}
}
