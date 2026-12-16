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

	tt := ui.NewTester(a.mainView, 520, 560)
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
	if err := tt.Click("Save & Activate Curfew"); err != nil {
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

	// Clicking Edit Schedule should open PIN Gate even outside curfew hours.
	if err := tt.Click("Edit Schedule (PIN)"); err != nil {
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

	tt := ui.NewTester(a.mainView, 520, 560)
	if err := tt.Click("Start 24h Emergency Unlock"); err != nil {
		t.Fatal(err)
	}
	if a.cfg.EmergencyUnlockAt.IsZero() {
		t.Fatalf("expected EmergencyUnlockAt set")
	}
	if !tt.HasText("Cancel Countdown (PIN)") {
		t.Fatalf("expected cancel countdown button, got %q", tt.Texts())
	}

	// Simulate 24h elapsed.
	a.cfg.EmergencyUnlockAt = time.Now().Add(-1 * time.Minute)
	tt.Frame()
	if !tt.HasText("Emergency Reset PIN") || !tt.HasText("Emergency Uninstall") {
		t.Fatalf("expected emergency reset/uninstall buttons when ready, got %q", tt.Texts())
	}
}
