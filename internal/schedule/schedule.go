package schedule

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"loki/internal/config"
)

// Status describes the curfew state at a given point in time.
type Status struct {
	InCurfew    bool
	Overridden  bool
	Paused      bool
	PausedUntil time.Time
	WindowStart time.Time
	WindowEnd   time.Time
	WindowKey   string
	NextLock    time.Time
	Summary     string
}

// ParseHHMM parses a 24-hour "HH:MM" string into minutes since midnight.
func ParseHHMM(s string) (int, error) {
	s = strings.TrimSpace(s)
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return 0, fmt.Errorf("invalid time %q: expected HH:MM", s)
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil || h < 0 || h > 23 {
		return 0, fmt.Errorf("invalid hour in %q", s)
	}
	m, err := strconv.Atoi(parts[1])
	if err != nil || m < 0 || m > 59 {
		return 0, fmt.Errorf("invalid minute in %q", s)
	}
	return h*60 + m, nil
}

// FormatHHMM formats minutes since midnight as "HH:MM".
func FormatHHMM(minutes int) string {
	minutes = ((minutes % 1440) + 1440) % 1440
	return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60)
}

func dayStart(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func windowForDay(baseDay time.Time, startMin, endMin int) (time.Time, time.Time, bool) {
	if startMin == endMin {
		return time.Time{}, time.Time{}, false
	}
	start := baseDay.Add(time.Duration(startMin) * time.Minute)
	end := baseDay.Add(time.Duration(endMin) * time.Minute)
	if startMin > endMin {
		end = end.AddDate(0, 0, 1)
	}
	return start, end, true
}

func nextEnabledWindowStart(cfg config.Config, now time.Time) (time.Time, bool) {
	if !cfg.Enabled || cfg.StartMinute == cfg.EndMinute {
		return time.Time{}, false
	}
	today := dayStart(now)
	for offset := 0; offset <= 7; offset++ {
		d := today.AddDate(0, 0, offset)
		if !cfg.Days[d.Weekday()] {
			continue
		}
		start, _, ok := windowForDay(d, cfg.StartMinute, cfg.EndMinute)
		if !ok {
			continue
		}
		if start.After(now) {
			return start, true
		}
	}
	return time.Time{}, false
}

// Evaluate computes the curfew status for cfg at now.
func Evaluate(cfg config.Config, now time.Time) Status {
	if !cfg.Enabled {
		return Status{Paused: true, Summary: "Paused"}
	}
	if !cfg.PausedUntil.IsZero() && now.Before(cfg.PausedUntil) {
		next, _ := nextEnabledWindowStart(cfg, now)
		return Status{
			Paused:      true,
			PausedUntil: cfg.PausedUntil,
			NextLock:    next,
			Summary:     fmt.Sprintf("Paused until %s (%s)", cfg.PausedUntil.Format("15:04"), formatDurationShort(cfg.PausedUntil.Sub(now))),
		}
	}
	if cfg.StartMinute == cfg.EndMinute {
		return Status{Summary: "No schedule configured"}
	}

	today := dayStart(now)
	candidates := []time.Time{today.AddDate(0, 0, -1), today}
	for _, base := range candidates {
		if !cfg.Days[base.Weekday()] {
			continue
		}
		start, end, ok := windowForDay(base, cfg.StartMinute, cfg.EndMinute)
		if !ok {
			continue
		}
		if !now.Before(start) && now.Before(end) {
			key := start.Format("2006-01-02T15:04")
			if now.Before(cfg.OverrideUntil) {
				next, _ := nextEnabledWindowStart(cfg, now)
				return Status{
					Overridden:  true,
					WindowStart: start,
					WindowEnd:   end,
					WindowKey:   key,
					NextLock:    next,
					Summary:     fmt.Sprintf("Unlocked until %s", FormatHHMM(cfg.EndMinute)),
				}
			}
			return Status{
				InCurfew:    true,
				WindowStart: start,
				WindowEnd:   end,
				WindowKey:   key,
				Summary:     fmt.Sprintf("Curfew active until %s", FormatHHMM(cfg.EndMinute)),
			}
		}
	}

	next, ok := nextEnabledWindowStart(cfg, now)
	if !ok {
		return Status{Summary: "No upcoming curfew days enabled"}
	}
	return Status{
		NextLock: next,
		Summary:  fmt.Sprintf("Locks at %s (%s)", FormatHHMM(cfg.StartMinute), formatDurationShort(next.Sub(now))),
	}
}

// ShouldWarn returns true once when now is within WarnMinutes before the next curfew start.
func ShouldWarn(cfg config.Config, now time.Time, lastWarnedKey string) (bool, string) {
	if !cfg.Enabled || cfg.WarnMinutes <= 0 {
		return false, ""
	}
	nextStart, ok := nextEnabledWindowStart(cfg, now)
	if !ok {
		return false, ""
	}
	warnStart := nextStart.Add(-time.Duration(cfg.WarnMinutes) * time.Minute)
	if now.Before(warnStart) || !now.Before(nextStart) {
		return false, ""
	}
	if now.Before(cfg.OverrideUntil) || (!cfg.PausedUntil.IsZero() && now.Before(cfg.PausedUntil)) {
		return false, ""
	}
	key := nextStart.Format("2006-01-02T15:04")
	if key == lastWarnedKey {
		return false, ""
	}
	return true, key
}

func formatDurationShort(d time.Duration) string {
	if d <= 0 {
		return "now"
	}
	totalMin := int((d + time.Minute - 1) / time.Minute)
	if totalMin >= 24*60 {
		days := totalMin / (24 * 60)
		hours := (totalMin % (24 * 60)) / 60
		return fmt.Sprintf("in %dd %dh", days, hours)
	}
	hours := totalMin / 60
	mins := totalMin % 60
	if hours > 0 {
		return fmt.Sprintf("in %dh %dm", hours, mins)
	}
	return fmt.Sprintf("in %dm", mins)
}
