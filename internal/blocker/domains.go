package blocker

import (
	"errors"
	"net/netip"
	"sort"
	"strings"
)

// IsValidHost reports whether host is a strictly valid lowercase ASCII DNS hostname
// suitable for /etc/hosts (no IPs, no localhost, no whitespace or control characters).
func IsValidHost(host string) bool {
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	if !strings.Contains(host, ".") {
		return false
	}

	labels := strings.Split(host, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			isAlpha := c >= 'a' && c <= 'z'
			isDigit := c >= '0' && c <= '9'
			if !isAlpha && !isDigit && c != '-' {
				return false
			}
		}
	}
	return true
}

// NormalizeDomain cleans a user-entered URL or hostname and validates it.
func NormalizeDomain(raw string) (string, error) {
	s := strings.TrimSpace(strings.ToLower(raw))
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	if idx := strings.IndexAny(s, "/?#"); idx >= 0 {
		s = s[:idx]
	}
	if idx := strings.IndexByte(s, '@'); idx >= 0 {
		s = s[idx+1:]
	}
	if idx := strings.IndexByte(s, ':'); idx >= 0 {
		s = s[:idx]
	}
	s = strings.TrimSuffix(s, ".")
	if !IsValidHost(s) {
		return "", errors.New("enter a valid domain like example.com")
	}
	return s, nil
}

// ExpandCustomDomain returns the hostnames to block for a normalized custom domain.
func ExpandCustomDomain(domain string) []string {
	if !IsValidHost(domain) {
		return nil
	}
	if strings.HasPrefix(domain, "www.") {
		return []string{domain, strings.TrimPrefix(domain, "www.")}
	}
	if strings.Count(domain, ".") == 1 {
		return []string{domain, "www." + domain}
	}
	return []string{domain}
}

// ResolveHosts expands preset IDs and custom domains into a deduplicated, sorted slice of valid hostnames.
func ResolveHosts(presetIDs, customDomains []string) []string {
	seen := make(map[string]struct{})
	add := func(h string) {
		if IsValidHost(h) {
			seen[h] = struct{}{}
		}
	}

	for _, id := range presetIDs {
		p, ok := FindPreset(id)
		if !ok {
			continue
		}
		for _, d := range p.Domains {
			add(strings.ToLower(d))
		}
	}
	for _, raw := range customDomains {
		norm, err := NormalizeDomain(raw)
		if err != nil {
			continue
		}
		for _, d := range ExpandCustomDomain(norm) {
			add(d)
		}
	}

	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for h := range seen {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}
