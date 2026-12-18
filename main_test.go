package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"loki/internal/config"
)

func TestSetupAndPINGateViews(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	a := newLokiApp(cfgPath, dir, config.DefaultConfig())

	tt := ui.NewTester(a.mainView, 500, 580)
	if !tt.HasText("Welcome to Loki") {
		t.Fatalf("expected setup screen, got %q", tt.Texts())
	}
	if !a.canQuitWithoutPIN() || !tt.HasText("Quit") {
		t.Fatalf("expected Quit allowed before PIN is set, texts=%q", tt.Texts())
	}

	if err := tt.Click("PIN"); err != nil {
		t.Fatal(err)
	}
	tt.Type("4321")
	if err := tt.Click("Confirm PIN"); err != nil {
		t.Fatal(err)
	}
	tt.Type("4321")
	if err := tt.Click("Save & Activate"); err != nil {
		t.Fatal(err)
	}

	if !config.HasPIN(a.cfg) || !config.VerifyPIN(a.cfg, "4321") {
		t.Fatalf("expected PIN saved and verified")
	}
	if a.canQuitWithoutPIN() {
		t.Fatalf("expected Quit to require PIN once PIN is set")
	}
	if a.mode != modeSettings {
		t.Fatalf("expected modeSettings after setup, got %v", a.mode)
	}

	// Clicking Schedule card should open PIN Gate even outside curfew hours.
	if err := tt.Click("Schedule"); err != nil {
		t.Fatal(err)
	}
	if a.mode != modePINGate {
		t.Fatalf("expected modePINGate, got %v", a.mode)
	}
	if !tt.HasText("Enter Partner PIN") {
		t.Fatalf("expected PIN gate text, got %q", tt.Texts())
	}
}

func TestEmergencyUnlockView(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := config.DefaultConfig()
	if err := config.SetPIN(&cfg, "9999"); err != nil {
		t.Fatal(err)
	}
	a := newLokiApp(cfgPath, dir, cfg)

	tt := ui.NewTester(a.mainView, 500, 580)
	if err := tt.Click("Start 24h Timer"); err != nil {
		t.Fatal(err)
	}
	if a.cfg.EmergencyUnlockAt.IsZero() {
		t.Fatalf("expected EmergencyUnlockAt set")
	}
	if !tt.HasText("Cancel") {
		t.Fatalf("expected cancel countdown button, got %q", tt.Texts())
	}

	// Simulate 24h elapsed.
	a.cfg.EmergencyUnlockAt = time.Now().Add(-1 * time.Minute)
	tt.Frame()
	if !tt.HasText("Reset PIN") || !tt.HasText("Uninstall") {
		t.Fatalf("expected emergency reset/uninstall buttons when ready, got %q", tt.Texts())
	}

	// Clicking Uninstall after 24h must ask for confirmation first.
	if err := tt.Click("Uninstall"); err != nil {
		t.Fatal(err)
	}
	if a.mode != modeConfirmUninstall || !tt.HasText("Uninstall Loki?") {
		t.Fatalf("expected modeConfirmUninstall confirmation screen, mode=%v texts=%q", a.mode, tt.Texts())
	}
}

func TestRelockTonightWithoutPIN(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := config.DefaultConfig()
	if err := config.SetPIN(&cfg, "9999"); err != nil {
		t.Fatal(err)
	}
	cfg.OverrideUntil = time.Now().Add(4 * time.Hour)
	a := newLokiApp(cfgPath, dir, cfg)

	tt := ui.NewTester(a.mainView, 500, 580)
	if !tt.HasText("Re-lock Tonight") {
		t.Fatalf("expected Re-lock Tonight card when override active, texts=%q", tt.Texts())
	}
	if err := tt.Click("Re-lock Tonight"); err != nil {
		t.Fatal(err)
	}
	if a.mode == modePINGate {
		t.Fatalf("Re-lock Tonight should not require PIN")
	}
	if !a.cfg.OverrideUntil.IsZero() {
		t.Fatalf("expected OverrideUntil cleared, got %v", a.cfg.OverrideUntil)
	}
}

func TestTimedPauseAndResume(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := config.DefaultConfig()
	if err := config.SetPIN(&cfg, "9999"); err != nil {
		t.Fatal(err)
	}
	a := newLokiApp(cfgPath, dir, cfg)

	tt := ui.NewTester(a.mainView, 500, 580)
	if err := tt.Click("Pause Curfew"); err != nil {
		t.Fatal(err)
	}
	if a.mode != modePINGate || !tt.HasText("15 min") || !tt.HasText("30 min") || !tt.HasText("1 hour") {
		t.Fatalf("expected PIN gate with duration buttons, mode=%v texts=%q", a.mode, tt.Texts())
	}

	if err := tt.Click("30 min"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("PIN"); err != nil {
		t.Fatal(err)
	}
	tt.Type("9999")
	if err := tt.Click("Pause"); err != nil {
		t.Fatal(err)
	}

	if a.mode != modeSettings || a.cfg.PausedUntil.IsZero() {
		t.Fatalf("expected modeSettings with PausedUntil set, mode=%v pausedUntil=%v", a.mode, a.cfg.PausedUntil)
	}
	rem := time.Until(a.cfg.PausedUntil)
	if rem < 29*time.Minute || rem > 31*time.Minute {
		t.Fatalf("expected ~30m pause, got %v", rem)
	}
	if !tt.HasText("Resume Curfew") {
		t.Fatalf("expected Resume Curfew card while paused, texts=%q", tt.Texts())
	}

	// Resuming early does not require PIN.
	if err := tt.Click("Resume Curfew"); err != nil {
		t.Fatal(err)
	}
	if a.mode == modePINGate || !a.cfg.PausedUntil.IsZero() {
		t.Fatalf("expected PIN-free resume clearing PausedUntil, mode=%v pausedUntil=%v", a.mode, a.cfg.PausedUntil)
	}
}
