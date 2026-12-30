package routepolicy

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

type Source struct {
	URL    string `json:"url"`
	Action string `json:"action"`
}

type ruleList struct {
	domains, suffixes map[string]bool
	ips               map[netip.Addr]bool
	prefixes          []netip.Prefix
}

func (l *ruleList) matches(host string, ip netip.Addr) bool {
	if l == nil {
		return false
	}
	if ip.IsValid() {
		if l.ips[ip] {
			return true
		}
		for _, prefix := range l.prefixes {
			if prefix.Contains(ip) {
				return true
			}
		}
		return false
	}
	if l.domains[host] {
		return true
	}
	for host != "" {
		if l.suffixes[host] {
			return true
		}
		_, next, ok := strings.Cut(host, ".")
		if !ok {
			break
		}
		host = next
	}
	return false
}

type sourceState struct {
	list *ruleList
	next time.Time
}

var lists = struct {
	sync.Mutex
	entries map[Source]sourceState
}{entries: make(map[Source]sourceState)}

func matchSources(sources []Source, host string, ip netip.Addr) string {
	now := time.Now()
	lists.Lock()
	defer lists.Unlock()
	action := ""
	for _, src := range sources {
		entry := lists.entries[src]
		if !now.Before(entry.next) {
			entry.next = now.Add(5 * time.Minute)
			lists.entries[src] = entry
			go refreshSource(src)
		}
		if action == "" && entry.list.matches(host, ip) {
			action = src.Action
		}
	}
	return action
}

func refreshSource(src Source) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return
	}
	transport := &http.Transport{}
	if d := PhysicalDialer(); d != nil {
		transport.DialContext = d.DialContext
	}
	defer transport.CloseIdleConnections()
	resp, err := (&http.Client{Transport: transport}).Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	const limit = 32 << 20
	body := &io.LimitedReader{R: resp.Body, N: limit + 1}
	input := bufio.NewScanner(body)
	list := &ruleList{domains: map[string]bool{}, suffixes: map[string]bool{}, ips: map[netip.Addr]bool{}}
	for input.Scan() {
		line := strings.TrimSpace(input.Text())
		if line == "payload:" || line == "---" {
			continue
		}
		line = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "- ")), "'\"")
		line = strings.TrimPrefix(line, "+.")
		rule, ok := Parse(line, src.Action)
		if !ok {
			continue
		}
		switch rule.Kind {
		case "DOMAIN":
			list.domains[rule.Value] = true
		case "DOMAIN-SUFFIX":
			list.suffixes[rule.Value] = true
		case "IP":
			ip, _ := netip.ParseAddr(rule.Value)
			list.ips[ip] = true
		case "IP-CIDR":
			prefix, _ := netip.ParsePrefix(rule.Value)
			list.prefixes = append(list.prefixes, prefix)
		}
	}
	if input.Err() != nil || body.N <= 0 {
		return
	}
	lists.Lock()
	lists.entries[src] = sourceState{list, time.Now().Add(24 * time.Hour)}
	lists.Unlock()
}
