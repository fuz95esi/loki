package blocker

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// DesiredState is the minimal state file shared between the Loki UI and the root blocker daemon.
type DesiredState struct {
	Hosts       []string  `json:"hosts,omitempty"`
	PausedUntil time.Time `json:"paused_until,omitempty"`
}

// StatePath returns the blocklist.json path inside cfgDir.
func StatePath(cfgDir string) string {
	return filepath.Join(cfgDir, "blocklist.json")
}

// SaveState atomically writes st to path with 0600 permissions.
func SaveState(path string, st DesiredState) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}

	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal blocklist state: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".blocklist-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp state file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp state file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp state file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp state file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename state file: %w", err)
	}
	cleanup = false
	return nil
}

// LoadState reads DesiredState from path, returning an empty state if the file does not exist.
func LoadState(path string) (DesiredState, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DesiredState{}, nil
		}
		return DesiredState{}, fmt.Errorf("read blocklist state: %w", err)
	}
	var st DesiredState
	if err := json.Unmarshal(data, &st); err != nil {
		return DesiredState{}, fmt.Errorf("parse blocklist state: %w", err)
	}
	return st, nil
}

// EffectiveHosts returns the active hostnames to block at now, or nil while paused.
func EffectiveHosts(st DesiredState, now time.Time) []string {
	if !st.PausedUntil.IsZero() && now.Before(st.PausedUntil) {
		return nil
	}
	return st.Hosts
}
