package blocker

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestIsValidHostAndNormalizeDomain(t *testing.T) {
	valid := []string{
		"x.com",
		"news.ycombinator.com",
		"my-site.co.uk",
	}
	for _, h := range valid {
		if !IsValidHost(h) {
			t.Fatalf("expected %q to be valid", h)
		}
	}

	invalid := []string{
		"",
		"localhost",
		"foo.localhost",
		"127.0.0.1",
		"::1",
		"nodot",
		"-bad.com",
		"bad-.com",
		"bad host.com",
		"bad\n0.0.0.0 evil.com",
		"evil.com;rm -rf /",
		"UPPER.COM",
	}
	for _, h := range invalid {
		if IsValidHost(h) {
			t.Fatalf("expected %q to be invalid", h)
		}
	}

	cases := []struct {
		in   string
		want string
	}{
		{"  https://X.COM/home?foo=bar#baz ", "x.com"},
		{"http://News.YCombinator.com:8080/newest", "news.ycombinator.com"},
		{"example.com.", "example.com"},
	}
	for _, tc := range cases {
		got, err := NormalizeDomain(tc.in)
		if err != nil {
			t.Fatalf("NormalizeDomain(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("NormalizeDomain(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	if _, err := NormalizeDomain("127.0.0.1"); err == nil {
		t.Fatalf("expected error for IP address")
	}
}

func TestExpandAndResolveHosts(t *testing.T) {
	if got := ExpandCustomDomain("example.com"); !slices.Equal(got, []string{"example.com", "www.example.com"}) {
		t.Fatalf("ExpandCustomDomain apex = %v", got)
	}
	if got := ExpandCustomDomain("www.example.com"); !slices.Equal(got, []string{"www.example.com", "example.com"}) {
		t.Fatalf("ExpandCustomDomain www = %v", got)
	}
	if got := ExpandCustomDomain("news.ycombinator.com"); !slices.Equal(got, []string{"news.ycombinator.com"}) {
		t.Fatalf("ExpandCustomDomain subdomain = %v", got)
	}

	hosts := ResolveHosts([]string{"x", "unknown"}, []string{"https://example.com/feed", "x.com"})
	if !slices.Contains(hosts, "x.com") || !slices.Contains(hosts, "twitter.com") || !slices.Contains(hosts, "example.com") || !slices.Contains(hosts, "www.example.com") {
		t.Fatalf("unexpected resolved hosts: %v", hosts)
	}
}

func TestRenderHostsPreservesExistingAndIdempotent(t *testing.T) {
	base := "127.0.0.1\tlocalhost\n::1\tlocalhost\n"
	rendered := RenderHosts(base, []string{"x.com", "reddit.com"})
	if !strings.Contains(rendered, "127.0.0.1\tlocalhost") {
		t.Fatalf("expected localhost preserved: %q", rendered)
	}
	if !strings.Contains(rendered, BeginMarker) || !strings.Contains(rendered, EndMarker) {
		t.Fatalf("expected markers in rendered hosts: %q", rendered)
	}
	if !strings.Contains(rendered, "0.0.0.0 x.com\n:: x.com\n") {
		t.Fatalf("expected IPv4 and IPv6 block lines: %q", rendered)
	}

	// Re-rendering with same hosts is idempotent.
	if again := RenderHosts(rendered, []string{"reddit.com", "x.com"}); again != rendered {
		t.Fatalf("expected idempotent render:\ngot:\n%s\nwant:\n%s", again, rendered)
	}

	// Empty hosts removes Loki section cleanly.
	cleaned := RenderHosts(rendered, nil)
	if cleaned != base {
		t.Fatalf("expected exact base restored, got:\n%q\nwant:\n%q", cleaned, base)
	}
}

func TestSyncHostsFileAndSymlinkProtection(t *testing.T) {
	dir := t.TempDir()
	hostsPath := filepath.Join(dir, "hosts")
	if err := os.WriteFile(hostsPath, []byte("127.0.0.1 localhost\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	changed, err := SyncHostsFile(hostsPath, []string{"x.com"})
	if err != nil || !changed {
		t.Fatalf("expected initial sync change, changed=%v err=%v", changed, err)
	}
	changed, err = SyncHostsFile(hostsPath, []string{"x.com"})
	if err != nil || changed {
		t.Fatalf("expected no-op second sync, changed=%v err=%v", changed, err)
	}

	linkPath := filepath.Join(dir, "hosts-link")
	if err := os.Symlink(hostsPath, linkPath); err != nil {
		t.Fatal(err)
	}
	if _, err := SyncHostsFile(linkPath, []string{"x.com"}); err == nil {
		t.Fatalf("expected symlink rejection")
	}
}

func TestSyncOncePauseAndAutoReblock(t *testing.T) {
	dir := t.TempDir()
	statePath := StatePath(dir)
	hostsPath := filepath.Join(dir, "hosts")
	if err := os.WriteFile(hostsPath, []byte("127.0.0.1 localhost\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 18, 22, 0, 0, 0, time.UTC)
	if err := SaveState(statePath, DesiredState{Hosts: []string{"x.com"}}); err != nil {
		t.Fatal(err)
	}

	flushes := 0
	flush := func() { flushes++ }

	if err := SyncOnce(statePath, hostsPath, now, flush); err != nil {
		t.Fatal(err)
	}
	if flushes != 1 {
		t.Fatalf("expected 1 flush after initial block, got %d", flushes)
	}

	// Pause for 15 minutes.
	if err := SaveState(statePath, DesiredState{
		Hosts:       []string{"x.com"},
		PausedUntil: now.Add(15 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if err := SyncOnce(statePath, hostsPath, now.Add(5*time.Minute), flush); err != nil {
		t.Fatal(err)
	}
	if flushes != 2 {
		t.Fatalf("expected 2nd flush when paused, got %d", flushes)
	}
	data, _ := os.ReadFile(hostsPath)
	if strings.Contains(string(data), "x.com") {
		t.Fatalf("expected x.com unblocked while paused, got:\n%s", string(data))
	}

	// Once pause expires, SyncOnce auto-reblocks and flushes.
	if err := SyncOnce(statePath, hostsPath, now.Add(16*time.Minute), flush); err != nil {
		t.Fatal(err)
	}
	if flushes != 3 {
		t.Fatalf("expected 3rd flush after pause expired, got %d", flushes)
	}
	data, _ = os.ReadFile(hostsPath)
	if !strings.Contains(string(data), "0.0.0.0 x.com") {
		t.Fatalf("expected x.com re-blocked after pause expired, got:\n%s", string(data))
	}
}
