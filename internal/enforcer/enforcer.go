package enforcer

import (
	"fmt"
	"sync"
	"time"

	"loki/internal/config"
	"loki/internal/schedule"
)

const DefaultGraceSeconds = 20

// Clock provides the current time.
type Clock interface {
	Now() time.Time
}

// Locker locks the screen and reports whether the session is currently locked.
type Locker interface {
	LockScreen() error
	IsScreenLocked() bool
}

// Notifier displays native user notifications.
type Notifier interface {
	Notify(title, body string)
}

// PromptCallbacks controls the always-on-top PIN prompt shown when unlocked during curfew.
type PromptCallbacks interface {
	ShowCurfewPrompt(windowEnd time.Time, secondsLeft int)
	UpdateCurfewCountdown(secondsLeft int)
	HideCurfewPrompt()
}

// Enforcer evaluates the curfew schedule on a 1-second tick and enforces locking.
type Enforcer struct {
	mu             sync.Mutex
	clock          Clock
	locker         Locker
	notifier       Notifier
	prompts        PromptCallbacks
	graceSeconds   int
	cfg               config.Config
	lastWarnedKey     string
	wasInCurfew       bool
	graceActive       bool
	graceRemaining    int
	lockCooldownUntil time.Time
}

// New creates an Enforcer with the given dependencies and initial config.
func New(clock Clock, locker Locker, notifier Notifier, prompts PromptCallbacks, cfg config.Config) *Enforcer {
	return &Enforcer{
		clock:        clock,
		locker:       locker,
		notifier:     notifier,
		prompts:      prompts,
		graceSeconds: DefaultGraceSeconds,
		cfg:          cfg,
	}
}

// SetConfig updates the active configuration.
func (e *Enforcer) SetConfig(cfg config.Config) {
	e.mu.Lock()
	e.cfg = cfg
	e.mu.Unlock()
}

// Config returns a copy of the active configuration.
func (e *Enforcer) Config() config.Config {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg
}

// Status returns the current evaluated schedule status.
func (e *Enforcer) Status() schedule.Status {
	e.mu.Lock()
	cfg := e.cfg
	e.mu.Unlock()
	return schedule.Evaluate(cfg, e.clock.Now())
}

// Tick advances the enforcement state machine by one tick.
func (e *Enforcer) Tick() schedule.Status {
	now := e.clock.Now()

	var (
		doNotifyTitle string
		doNotifyBody  string
		doLock        bool
		doShowPrompt  bool
		promptEnd     time.Time
		promptSec     int
		doUpdateCount bool
		doHidePrompt  bool
	)

	e.mu.Lock()
	cfg := e.cfg
	st := schedule.Evaluate(cfg, now)

	if warn, key := schedule.ShouldWarn(cfg, now, e.lastWarnedKey); warn {
		e.lastWarnedKey = key
		doNotifyTitle = "Loki Curfew Soon"
		doNotifyBody = fmt.Sprintf("Screen locks in %d minutes at %s. Save your work.",
			cfg.WarnMinutes, schedule.FormatHHMM(cfg.StartMinute))
	}

	if !st.InCurfew {
		if e.graceActive {
			e.graceActive = false
			e.graceRemaining = 0
			doHidePrompt = true
		}
		e.wasInCurfew = false
		e.lockCooldownUntil = time.Time{}
		e.mu.Unlock()

		if doNotifyTitle != "" && e.notifier != nil {
			e.notifier.Notify(doNotifyTitle, doNotifyBody)
		}
		if doHidePrompt && e.prompts != nil {
			e.prompts.HideCurfewPrompt()
		}
		return st
	}

	locked := e.locker != nil && e.locker.IsScreenLocked()
	if locked {
		if e.graceActive {
			e.graceActive = false
			e.graceRemaining = 0
			doHidePrompt = true
		}
		e.wasInCurfew = true
		e.mu.Unlock()

		if doHidePrompt && e.prompts != nil {
			e.prompts.HideCurfewPrompt()
		}
		return st
	}

	// Screen is unlocked while inside active curfew.
	if !e.wasInCurfew {
		e.wasInCurfew = true
		e.lockCooldownUntil = now.Add(2 * time.Second)
		doLock = true
	} else if !now.Before(e.lockCooldownUntil) {
		if !e.graceActive {
			e.graceActive = true
			e.graceRemaining = e.graceSeconds
			doShowPrompt = true
			promptEnd = st.WindowEnd
			promptSec = e.graceRemaining
		} else {
			e.graceRemaining--
			if e.graceRemaining <= 0 {
				e.graceActive = false
				e.graceRemaining = 0
				e.lockCooldownUntil = now.Add(2 * time.Second)
				doHidePrompt = true
				doLock = true
			} else {
				doUpdateCount = true
				promptSec = e.graceRemaining
			}
		}
	}
	e.mu.Unlock()

	if doNotifyTitle != "" && e.notifier != nil {
		e.notifier.Notify(doNotifyTitle, doNotifyBody)
	}
	if doHidePrompt && e.prompts != nil {
		e.prompts.HideCurfewPrompt()
	}
	if doShowPrompt && e.prompts != nil {
		e.prompts.ShowCurfewPrompt(promptEnd, promptSec)
	}
	if doUpdateCount && e.prompts != nil {
		e.prompts.UpdateCurfewCountdown(promptSec)
	}
	if doLock && e.locker != nil {
		_ = e.locker.LockScreen()
	}
	return st
}

// PromptDismissed should be called when the user closes the curfew prompt without unlocking.
func (e *Enforcer) PromptDismissed() {
	e.mu.Lock()
	if !e.graceActive {
		e.mu.Unlock()
		return
	}
	st := schedule.Evaluate(e.cfg, e.clock.Now())
	e.graceActive = false
	e.graceRemaining = 0
	if !st.InCurfew {
		e.mu.Unlock()
		return
	}
	e.lockCooldownUntil = e.clock.Now().Add(2 * time.Second)
	e.mu.Unlock()

	if e.prompts != nil {
		e.prompts.HideCurfewPrompt()
	}
	if e.locker != nil {
		_ = e.locker.LockScreen()
	}
}

// GrantOverride sets OverrideUntil to windowEnd, clears the grace prompt, and returns the updated Config.
func (e *Enforcer) GrantOverride(windowEnd time.Time) config.Config {
	e.mu.Lock()
	e.cfg.OverrideUntil = windowEnd
	e.graceActive = false
	e.graceRemaining = 0
	e.wasInCurfew = false
	e.lockCooldownUntil = time.Time{}
	cfg := e.cfg
	e.mu.Unlock()

	if e.prompts != nil {
		e.prompts.HideCurfewPrompt()
	}
	return cfg
}

// ClearOverride cancels any active override so curfew enforcement resumes immediately.
func (e *Enforcer) ClearOverride() config.Config {
	e.mu.Lock()
	e.cfg.OverrideUntil = time.Time{}
	e.graceActive = false
	e.graceRemaining = 0
	e.wasInCurfew = false
	e.lockCooldownUntil = time.Time{}
	cfg := e.cfg
	e.mu.Unlock()
	return cfg
}

// PauseFor pauses curfew enforcement for duration d starting from now.
func (e *Enforcer) PauseFor(d time.Duration) config.Config {
	e.mu.Lock()
	e.cfg.Enabled = true
	e.cfg.PausedUntil = e.clock.Now().Add(d)
	e.graceActive = false
	e.graceRemaining = 0
	e.wasInCurfew = false
	e.lockCooldownUntil = time.Time{}
	cfg := e.cfg
	e.mu.Unlock()

	if e.prompts != nil {
		e.prompts.HideCurfewPrompt()
	}
	return cfg
}

// ResumeNow clears any active timed pause and re-enables curfew enforcement.
func (e *Enforcer) ResumeNow() config.Config {
	e.mu.Lock()
	e.cfg.Enabled = true
	e.cfg.PausedUntil = time.Time{}
	e.graceActive = false
	e.graceRemaining = 0
	e.wasInCurfew = false
	e.lockCooldownUntil = time.Time{}
	cfg := e.cfg
	e.mu.Unlock()
	return cfg
}
