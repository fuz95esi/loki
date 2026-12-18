package enforcer

import (
	"testing"
	"time"

	"loki/internal/config"
)

type fakeClock struct {
	now time.Time
}

func (c *fakeClock) Now() time.Time        { return c.now }
func (c *fakeClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

type fakeLocker struct {
	locked    bool
	lockCalls int
}

func (l *fakeLocker) LockScreen() error {
	l.lockCalls++
	l.locked = true
	return nil
}

func (l *fakeLocker) IsScreenLocked() bool { return l.locked }

type fakeNotifier struct {
	calls int
	title string
	body  string
}

func (n *fakeNotifier) Notify(title, body string) {
	n.calls++
	n.title = title
	n.body = body
}

type fakePrompts struct {
	shown      int
	hidden     int
	lastSecond int
	visible    bool
}

func (p *fakePrompts) ShowCurfewPrompt(_ time.Time, secondsLeft int) {
	p.shown++
	p.visible = true
	p.lastSecond = secondsLeft
}

func (p *fakePrompts) UpdateCurfewCountdown(secondsLeft int) {
	p.lastSecond = secondsLeft
}

func (p *fakePrompts) HideCurfewPrompt() {
	p.hidden++
	p.visible = false
}

func TestEnforcerWarningAndInitialLock(t *testing.T) {
	loc := time.Local
	clock := &fakeClock{now: time.Date(2026, 12, 16, 21, 55, 0, 0, loc)}
	locker := &fakeLocker{}
	notifier := &fakeNotifier{}
	prompts := &fakePrompts{}
	cfg := config.DefaultConfig()

	e := New(clock, locker, notifier, prompts, cfg)

	// 21:55 -> warns once
	e.Tick()
	if notifier.calls != 1 {
		t.Fatalf("expected 1 warning notification, got %d", notifier.calls)
	}
	clock.Advance(30 * time.Second)
	e.Tick()
	if notifier.calls != 1 {
		t.Fatalf("expected warning deduplicated, got %d", notifier.calls)
	}

	// 22:00 -> locks immediately
	clock.now = time.Date(2026, 12, 16, 22, 0, 0, 0, loc)
	e.Tick()
	if locker.lockCalls != 1 || !locker.locked {
		t.Fatalf("expected LockScreen at 22:00, lockCalls=%d locked=%v", locker.lockCalls, locker.locked)
	}
}

func TestEnforcerGraceCountdownAndRelock(t *testing.T) {
	loc := time.Local
	clock := &fakeClock{now: time.Date(2026, 12, 16, 22, 0, 0, 0, loc)}
	locker := &fakeLocker{}
	notifier := &fakeNotifier{}
	prompts := &fakePrompts{}
	cfg := config.DefaultConfig()

	e := New(clock, locker, notifier, prompts, cfg)

	// Initial lock at 22:00
	e.Tick()
	if locker.lockCalls != 1 {
		t.Fatalf("expected initial lock")
	}

	// User unlocks screen 5 seconds later
	clock.Advance(5 * time.Second)
	locker.locked = false
	e.Tick()
	if !prompts.visible || prompts.lastSecond != DefaultGraceSeconds {
		t.Fatalf("expected prompt visible with %ds, got visible=%v sec=%d", DefaultGraceSeconds, prompts.visible, prompts.lastSecond)
	}

	// Tick 19 more times -> counts down to 1 without locking
	for i := 0; i < DefaultGraceSeconds-1; i++ {
		clock.Advance(1 * time.Second)
		e.Tick()
	}
	if locker.lockCalls != 1 || prompts.lastSecond != 1 {
		t.Fatalf("expected no relock yet at 1s remaining; lockCalls=%d lastSecond=%d", locker.lockCalls, prompts.lastSecond)
	}

	// 20th tick -> expires and relocks
	clock.Advance(1 * time.Second)
	e.Tick()
	if locker.lockCalls != 2 || !locker.locked || prompts.visible {
		t.Fatalf("expected relock on countdown expiry; lockCalls=%d locked=%v visible=%v", locker.lockCalls, locker.locked, prompts.visible)
	}
}

func TestEnforcerPromptDismissedRelocksImmediately(t *testing.T) {
	loc := time.Local
	clock := &fakeClock{now: time.Date(2026, 12, 16, 22, 10, 0, 0, loc)}
	locker := &fakeLocker{}
	prompts := &fakePrompts{}
	e := New(clock, locker, nil, prompts, config.DefaultConfig())

	e.Tick() // initial lock
	clock.Advance(5 * time.Second)
	locker.locked = false
	e.Tick() // shows prompt

	e.PromptDismissed()
	if locker.lockCalls != 2 || !locker.locked || prompts.visible {
		t.Fatalf("expected immediate relock on PromptDismissed")
	}
}

func TestEnforcerGrantOverrideAndCurfewEnd(t *testing.T) {
	loc := time.Local
	clock := &fakeClock{now: time.Date(2026, 12, 16, 22, 10, 0, 0, loc)}
	locker := &fakeLocker{}
	prompts := &fakePrompts{}
	e := New(clock, locker, nil, prompts, config.DefaultConfig())

	e.Tick() // initial lock
	clock.Advance(5 * time.Second)
	locker.locked = false
	st := e.Tick() // shows prompt

	updated := e.GrantOverride(st.WindowEnd)
	if !updated.OverrideUntil.Equal(st.WindowEnd) || prompts.visible {
		t.Fatalf("expected override granted and prompt hidden")
	}

	// Subsequent ticks during tonight do not lock
	clock.Advance(1 * time.Hour)
	e.Tick()
	if locker.lockCalls != 1 {
		t.Fatalf("expected no lock while overridden, got %d", locker.lockCalls)
	}

	// After 06:00 next day, curfew is over
	clock.now = time.Date(2026, 12, 17, 6, 0, 0, 0, loc)
	st = e.Tick()
	if st.InCurfew || st.Overridden {
		t.Fatalf("expected curfew ended at 06:00: %+v", st)
	}
}

func TestEnforcerClearOverrideRelocks(t *testing.T) {
	loc := time.Local
	clock := &fakeClock{now: time.Date(2026, 12, 16, 22, 10, 0, 0, loc)}
	locker := &fakeLocker{}
	prompts := &fakePrompts{}
	e := New(clock, locker, nil, prompts, config.DefaultConfig())

	st := e.Tick() // locks at 22:10
	clock.Advance(5 * time.Second)
	locker.locked = false
	e.GrantOverride(st.WindowEnd)

	// Re-lock tonight inside curfew -> next Tick locks immediately.
	cleared := e.ClearOverride()
	if !cleared.OverrideUntil.IsZero() {
		t.Fatalf("expected OverrideUntil cleared")
	}
	e.Tick()
	if locker.lockCalls != 2 || !locker.locked {
		t.Fatalf("expected immediate relock after ClearOverride, lockCalls=%d locked=%v", locker.lockCalls, locker.locked)
	}

	// ClearOverride outside curfew simply re-arms without locking early.
	clock.now = time.Date(2026, 12, 17, 21, 0, 0, 0, loc)
	locker.locked = false
	e.GrantOverride(time.Date(2026, 12, 18, 6, 0, 0, 0, loc))
	e.ClearOverride()
	e.Tick()
	if locker.locked || locker.lockCalls != 2 {
		t.Fatalf("expected no lock before curfew start, lockCalls=%d locked=%v", locker.lockCalls, locker.locked)
	}
}

func TestEnforcerTimedPauseAndExpiry(t *testing.T) {
	loc := time.Local
	clock := &fakeClock{now: time.Date(2026, 12, 16, 22, 10, 0, 0, loc)}
	locker := &fakeLocker{}
	prompts := &fakePrompts{}
	e := New(clock, locker, nil, prompts, config.DefaultConfig())

	updated := e.PauseFor(15 * time.Minute)
	if updated.PausedUntil.IsZero() {
		t.Fatalf("expected PausedUntil set")
	}

	// During 15m pause, Tick does not lock.
	clock.Advance(10 * time.Minute)
	e.Tick()
	if locker.locked || locker.lockCalls != 0 {
		t.Fatalf("expected no lock during pause, lockCalls=%d", locker.lockCalls)
	}

	// Once 15m expires, Tick locks immediately.
	clock.Advance(5 * time.Minute)
	e.Tick()
	if !locker.locked || locker.lockCalls != 1 {
		t.Fatalf("expected lock after pause expired, locked=%v lockCalls=%d", locker.locked, locker.lockCalls)
	}

	// ResumeNow clears pause early and locks immediately when inside curfew.
	locker.locked = false
	e.PauseFor(30 * time.Minute)
	resumed := e.ResumeNow()
	if !resumed.PausedUntil.IsZero() {
		t.Fatalf("expected PausedUntil cleared on ResumeNow")
	}
	e.Tick()
	if !locker.locked || locker.lockCalls != 2 {
		t.Fatalf("expected immediate lock after ResumeNow, locked=%v lockCalls=%d", locker.locked, locker.lockCalls)
	}
}
