package blocker

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	// DefaultHostsPath points to macOS's real hosts file (avoiding the /etc symlink).
	DefaultHostsPath = "/private/etc/hosts"
	BeginMarker      = "# BEGIN LOKI BLOCK"
	EndMarker        = "# END LOKI BLOCK"
)

// RenderHosts replaces or removes Loki's managed section in existing hosts content.
func RenderHosts(existing string, hosts []string) string {
	normalized := strings.ReplaceAll(existing, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	kept := make([]string, 0, len(lines))
	inLokiBlock := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == BeginMarker {
			inLokiBlock = true
			continue
		}
		if trimmed == EndMarker {
			inLokiBlock = false
			continue
		}
		if !inLokiBlock {
			kept = append(kept, line)
		}
	}

	for len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
		kept = kept[:len(kept)-1]
	}

	valid := filterAndSortHosts(hosts)
	if len(valid) == 0 {
		if len(kept) == 0 {
			return ""
		}
		return strings.Join(kept, "\n") + "\n"
	}

	var b strings.Builder
	if len(kept) > 0 {
		b.WriteString(strings.Join(kept, "\n"))
		b.WriteString("\n\n")
	}
	b.WriteString(BeginMarker)
	b.WriteString("\n# Managed by Loki — do not edit manually\n")
	for _, h := range valid {
		b.WriteString("0.0.0.0 ")
		b.WriteString(h)
		b.WriteByte('\n')
		b.WriteString(":: ")
		b.WriteString(h)
		b.WriteByte('\n')
	}
	b.WriteString(EndMarker)
	b.WriteByte('\n')
	return b.String()
}

func filterAndSortHosts(hosts []string) []string {
	seen := make(map[string]struct{}, len(hosts))
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if IsValidHost(h) {
			seen[h] = struct{}{}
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

// SyncHostsFile atomically updates hostsPath if the rendered content differs.
func SyncHostsFile(hostsPath string, hosts []string) (bool, error) {
	info, err := os.Lstat(hostsPath)
	if err != nil {
		return false, fmt.Errorf("stat hosts file: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("refusing to modify symlinked hosts file: %s", hostsPath)
	}

	cur, err := os.ReadFile(hostsPath)
	if err != nil {
		return false, fmt.Errorf("read hosts file: %w", err)
	}

	next := RenderHosts(string(cur), hosts)
	if string(cur) == next {
		return false, nil
	}

	dir := filepath.Dir(hostsPath)
	tmp, err := os.CreateTemp(dir, ".loki-hosts-*")
	if err != nil {
		return false, fmt.Errorf("create temp hosts file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return false, fmt.Errorf("chmod temp hosts file: %w", err)
	}
	if _, err := tmp.WriteString(next); err != nil {
		_ = tmp.Close()
		return false, fmt.Errorf("write temp hosts file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return false, fmt.Errorf("sync temp hosts file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return false, fmt.Errorf("close temp hosts file: %w", err)
	}
	if err := os.Rename(tmpPath, hostsPath); err != nil {
		return false, fmt.Errorf("replace hosts file: %w", err)
	}
	cleanup = false
	return true, nil
}
