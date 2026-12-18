package blocker

import (
	"context"
	"time"
)

// SyncOnce loads statePath, reconciles hostsPath, and invokes flushFn if hostsPath changed.
func SyncOnce(statePath, hostsPath string, now time.Time, flushFn func()) error {
	st, err := LoadState(statePath)
	if err != nil {
		return err
	}
	changed, err := SyncHostsFile(hostsPath, EffectiveHosts(st, now))
	if err != nil {
		return err
	}
	if changed && flushFn != nil {
		flushFn()
	}
	return nil
}

// CleanHosts removes Loki's managed section from hostsPath and flushes DNS if anything changed.
func CleanHosts(hostsPath string, flushFn func()) error {
	changed, err := SyncHostsFile(hostsPath, nil)
	if err != nil {
		return err
	}
	if changed && flushFn != nil {
		flushFn()
	}
	return nil
}

// RunDaemon reconciles hostsPath against statePath immediately and every 2 seconds until ctx is cancelled.
func RunDaemon(ctx context.Context, statePath, hostsPath string, flushFn func()) error {
	_ = SyncOnce(statePath, hostsPath, time.Now(), flushFn)

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-ticker.C:
			_ = SyncOnce(statePath, hostsPath, now, flushFn)
		}
	}
}
