package schedule

import (
	"testing"
	"time"

	"loki/internal/config"
)

func TestParseAndFormatHHMM(t *testing.T) {
	min, err := ParseHHMM("22:05")
	if err != nil || min != 22*60+5 {
		t.Fatalf("ParseHHMM(22:05) = %d, %v", min, err)
	}
	if got := FormatHHMM(min); got != "22:05" {
		t.Fatalf("FormatHHMM = %q, want 22:05", got)
	}
	if _, err := ParseHHMM("24:00"); err == nil {
		t.Fatalf("expected error for 24:00")
	}
	if _, err := ParseHHMM("10:60"); err == nil {
		t.Fatalf("expected error for 10:60")
	}
	if _, err := ParseHHMM("bad"); err == nil {
		t.Fatalf("expected error for invalid format")
	}
}

func TestEvaluateOvernightBoundaries(t *testing.T) {
	cfg := config.DefaultConfig() // 22:00 - 06:00 everyday
	loc := time.Local

	// 21:59:59 -> not in curfew
	t1 := time.Date(2026, 12, 16, 21, 59, 59, 0, loc)
	if st := Evaluate(cfg, t1); st.InCurfew || st.Overridden {
		t.Fatalf("21:59:59 should not be in curfew: %+v", st)
	}

	// 22:00:00 -> in curfew
	t2 := time.Date(2026, 12, 16, 22, 0, 0, 0, loc)
	if st := Evaluate(cfg, t2); !st.InCurfew {
		t.Fatalf("22:00:00 should be in curfew: %+v", st)
	}

	// 02:30:00 next morning -> still in curfew
	t3 := time.Date(2026, 12, 17, 2, 30, 0, 0, loc)
	if st := Evaluate(cfg, t3); !st.InCurfew {
		t.Fatalf("02:30:00 should be in curfew: %+v", st)
	}

	// 05:59:59 -> still in curfew
	t4 := time.Date(2026, 12, 17, 5, 59, 59, 0, loc)
	if st := Evaluate(cfg, t4); !st.InCurfew {
		t.Fatalf("05:59:59 should be in curfew: %+v", st)
	}

	// 06:00:00 -> curfew ended
	t5 := time.Date(2026, 12, 17, 6, 0, 0, 0, loc)
	if st := Evaluate(cfg, t5); st.InCurfew || st.Overridden {
		t.Fatalf("06:00:00 should be out of curfew: %+v", st)
	}
}

func TestEvaluateDisabledDaysAndOverride(t *testing.T) {
	cfg := config.DefaultConfig()
	loc := time.Local

	// Disable Wednesday (2026-12-16 is a Wednesday).
	wed := time.Date(2026, 12, 16, 23, 0, 0, 0, loc)
	cfg.Days[wed.Weekday()] = false
	if st := Evaluate(cfg, wed); st.InCurfew {
		t.Fatalf("disabled Wednesday night should not be in curfew: %+v", st)
	}
	// Early Thursday 02:00 belongs to Wednesday night's window -> also disabled.
	thuEarly := time.Date(2026, 12, 17, 2, 0, 0, 0, loc)
	if st := Evaluate(cfg, thuEarly); st.InCurfew {
		t.Fatalf("Thursday 02:00 from disabled Wednesday night should not be in curfew: %+v", st)
	}

	// Re-enable Wednesday and set OverrideUntil until 06:00.
	cfg.Days[wed.Weekday()] = true
	cfg.OverrideUntil = time.Date(2026, 12, 17, 6, 0, 0, 0, loc)
	st := Evaluate(cfg, wed)
	if st.InCurfew || !st.Overridden {
		t.Fatalf("expected Overridden=true, InCurfew=false; got %+v", st)
	}

	// Expired override -> back in curfew.
	cfg.OverrideUntil = wed.Add(-1 * time.Second)
	st = Evaluate(cfg, wed)
	if !st.InCurfew || st.Overridden {
		t.Fatalf("expected InCurfew=true after override expired; got %+v", st)
	}
}

func TestEvaluateSameDayWindow(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.StartMinute = 13 * 60
	cfg.EndMinute = 14 * 60
	loc := time.Local

	in := time.Date(2026, 12, 16, 13, 30, 0, 0, loc)
	if st := Evaluate(cfg, in); !st.InCurfew {
		t.Fatalf("13:30 should be in same-day curfew: %+v", st)
	}
	out := time.Date(2026, 12, 16, 14, 0, 0, 0, loc)
	if st := Evaluate(cfg, out); st.InCurfew {
		t.Fatalf("14:00 should be out of same-day curfew: %+v", st)
	}
}

func TestShouldWarnDeduplication(t *testing.T) {
	cfg := config.DefaultConfig()
	loc := time.Local

	// 21:54 -> too early (WarnMinutes = 5)
	tooEarly := time.Date(2026, 12, 16, 21, 54, 59, 0, loc)
	if warn, _ := ShouldWarn(cfg, tooEarly, ""); warn {
		t.Fatalf("expected no warning at 21:54:59")
	}

	// 21:55 -> warn once
	atWarn := time.Date(2026, 12, 16, 21, 55, 0, 0, loc)
	warn, key := ShouldWarn(cfg, atWarn, "")
	if !warn || key == "" {
		t.Fatalf("expected warning at 21:55:00, got warn=%v key=%q", warn, key)
	}

	// Same window key -> deduplicated
	if warn2, _ := ShouldWarn(cfg, atWarn.Add(30*time.Second), key); warn2 {
		t.Fatalf("expected duplicate warning suppressed")
	}
}

func TestEvaluateTimedPause(t *testing.T) {
	cfg := config.DefaultConfig()
	loc := time.Local
	now := time.Date(2026, 12, 16, 22, 10, 0, 0, loc)
	cfg.PausedUntil = now.Add(30 * time.Minute)

	st := Evaluate(cfg, now)
	if !st.Paused || st.InCurfew || !st.PausedUntil.Equal(cfg.PausedUntil) {
		t.Fatalf("expected active timed pause, got %+v", st)
	}

	// Warning suppressed while paused before curfew start.
	warnTime := time.Date(2026, 12, 16, 21, 56, 0, 0, loc)
	cfg.PausedUntil = warnTime.Add(15 * time.Minute)
	if warn, _ := ShouldWarn(cfg, warnTime, ""); warn {
		t.Fatalf("expected warning suppressed during timed pause")
	}

	// Once PausedUntil expires inside curfew, curfew resumes automatically.
	after := now.Add(31 * time.Minute)
	cfg.PausedUntil = now.Add(30 * time.Minute)
	st = Evaluate(cfg, after)
	if st.Paused || !st.InCurfew {
		t.Fatalf("expected InCurfew=true after timed pause expires, got %+v", st)
	}
}
