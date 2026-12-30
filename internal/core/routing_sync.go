package core

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

type RoutingSyncRequest struct {
	Generation  uint64   `json:"generation"`
	Domains     []string `json:"domains"`
	Baseline    []string `json:"baseline"`
	HasBaseline bool     `json:"hasBaseline"`
}

func validSyncDomain(domain string) bool {
	if _, err := netip.ParseAddr(domain); err == nil {
		return true
	}
	if len(domain) == 0 || len(domain) > 253 {
		return false
	}
	for _, part := range strings.Split(domain, ".") {
		if len(part) == 0 || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return false
		}
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}
func normalizeSyncHost(host string) string {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if ip, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return ip.Unmap().String()
	}
	return host
}

func syncDomainSet(domains []string) (map[string]bool, error) {
	if len(domains) > 4096 {
		return nil, fmt.Errorf("too many routing domains")
	}
	result := map[string]bool{}
	for _, domain := range domains {
		domain = normalizeSyncHost(domain)
		if !validSyncDomain(domain) {
			return nil, fmt.Errorf("invalid routing domain: %s", domain)
		}
		result[domain] = true
	}
	return result, nil
}
func splitSyncRules(raw string) (map[string]bool, []string) {
	domains := map[string]bool{}
	var other []string
	for _, line := range strings.Split(raw, "\n") {
		parts := strings.Split(strings.TrimSpace(line), ",")
		if len(parts) == 3 && strings.EqualFold(parts[0], "DOMAIN-SUFFIX") && strings.EqualFold(parts[2], "DIRECT") {
			d := normalizeSyncHost(parts[1])
			if validSyncDomain(d) {
				domains[d] = true
				continue
			}
		}
		if strings.TrimSpace(line) != "" {
			other = append(other, line)
		}
	}
	return domains, other
}

// First contact is a non-destructive union. Later, only a deliberate removal
// of an entry known to both peers in the acknowledged baseline propagates.
// New entries on either peer are never discarded.
func mergeRoutingSets(desk, browser, baseline map[string]bool, hasBaseline bool) []string {
	result := map[string]bool{}
	for d := range desk {
		result[d] = true
	}
	for d := range browser {
		result[d] = true
	}
	if hasBaseline {
		for d := range baseline {
			if !desk[d] || !browser[d] {
				delete(result, d)
			}
		}
	}
	out := make([]string, 0, len(result))
	for d := range result {
		out = append(out, d)
	}
	slices.Sort(out)
	return out
}

func (b *Backend) SyncRouting(req RoutingSyncRequest) (bool, []string, uint64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	generation := b.cfg.UI.RoutingSyncGeneration
	if !b.cfg.UI.SyncBrowserRouting {
		return false, nil, generation, nil
	}
	browser, err := syncDomainSet(req.Domains)
	if err != nil {
		return true, nil, generation, err
	}
	baseline, err := syncDomainSet(req.Baseline)
	if err != nil {
		return true, nil, generation, err
	}
	desk, other := splitSyncRules(b.cfg.Routing.CustomRules)
	// An empty incoming list with a nonempty baseline can be an intentional
	// deletion. The browser only sets HasBaseline after an acknowledged sync.
	result := mergeRoutingSets(desk, browser, baseline, req.HasBaseline && req.Generation == generation)
	if len(result) > 4096 {
		return true, nil, generation, fmt.Errorf("merged routing list is too large")
	}
	if len(result) == len(desk) {
		same := true
		for _, d := range result {
			if !desk[d] {
				same = false
				break
			}
		}
		if same {
			return true, result, generation, nil
		}
	}
	next := cloneConfig(b.cfg)
	for _, d := range result {
		other = append(other, "DOMAIN-SUFFIX,"+d+",DIRECT")
	}
	next.Routing.CustomRules = strings.Join(other, "\n")
	next.Routing.SyncRevision++
	// Do not change routing mode or restart an active VPN in the background.
	if err = b.store.Save(next); err != nil {
		return true, nil, generation, err
	}
	if err = b.refreshRoutePolicyLocked(next); err != nil {
		_ = b.store.Save(b.cfg)
		return true, nil, generation, err
	}
	b.cfg = next
	b.emitStateLocked()
	return true, result, generation, nil
}
