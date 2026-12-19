package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"loki/internal/totp"
)

func TestSaveLoadRoundtrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "config.json")

	// Missing file returns DefaultConfig
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load missing: %v", err)
	}
	if loaded.StartMinute != 22*60 || loaded.EndMinute != 6*60 {
		t.Fatalf("unexpected defaults: %+v", loaded)
	}

	cfg := DefaultConfig()
	cfg.StartMinute = 23 * 60
	cfg.EndMinute = 7 * 60
	cfg.WarnMinutes = 10
	cfg.Days[0] = false
	if err := SetPIN(&cfg, "9876"); err != nil {
		t.Fatalf("SetPIN: %v", err)
	}
	cfg.OverrideUntil = time.Date(2026, 12, 16, 6, 0, 0, 0, time.UTC)
	cfg.PausedUntil = time.Date(2026, 12, 16, 22, 30, 0, 0, time.UTC)

	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(raw), "9876") {
		t.Fatalf("plaintext PIN leaked in config.json")
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 mode, got %o", info.Mode().Perm())
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load saved: %v", err)
	}
	if got.StartMinute != cfg.StartMinute || got.EndMinute != cfg.EndMinute || got.WarnMinutes != cfg.WarnMinutes || got.Days != cfg.Days {
		t.Fatalf("loaded mismatch: got %+v want %+v", got, cfg)
	}
	if !got.OverrideUntil.Equal(cfg.OverrideUntil) {
		t.Fatalf("OverrideUntil mismatch: got %v want %v", got.OverrideUntil, cfg.OverrideUntil)
	}
	if !got.PausedUntil.Equal(cfg.PausedUntil) {
		t.Fatalf("PausedUntil mismatch: got %v want %v", got.PausedUntil, cfg.PausedUntil)
	}
}

func TestConfigWebsiteFieldsAndBackwardCompat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	// Legacy config without website fields loads cleanly.
	legacy := `{"enabled":true,"start_minute":1320,"end_minute":360,"warn_minutes":5,"days":[true,true,true,true,true,true,true]}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	gotLegacy, err := Load(path)
	if err != nil {
		t.Fatalf("Load legacy: %v", err)
	}
	if len(gotLegacy.BlockedPresets) != 0 || len(gotLegacy.BlockedDomains) != 0 || !gotLegacy.SitesPausedUntil.IsZero() {
		t.Fatalf("expected empty website fields for legacy config, got %+v", gotLegacy)
	}

	cfg := DefaultConfig()
	cfg.BlockedPresets = []string{"x", "reddit"}
	cfg.BlockedDomains = []string{"example.com"}
	cfg.SitesPausedUntil = time.Date(2026, 12, 18, 22, 15, 0, 0, time.UTC)
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load saved: %v", err)
	}
	if len(got.BlockedPresets) != 2 || got.BlockedPresets[0] != "x" || got.BlockedPresets[1] != "reddit" {
		t.Fatalf("BlockedPresets mismatch: %v", got.BlockedPresets)
	}
	if len(got.BlockedDomains) != 1 || got.BlockedDomains[0] != "example.com" {
		t.Fatalf("BlockedDomains mismatch: %v", got.BlockedDomains)
	}
	if !got.SitesPausedUntil.Equal(cfg.SitesPausedUntil) {
		t.Fatalf("SitesPausedUntil mismatch: got %v want %v", got.SitesPausedUntil, cfg.SitesPausedUntil)
	}
}

func TestPINValidationAndVerification(t *testing.T) {
	cfg := DefaultConfig()
	if HasPIN(cfg) {
		t.Fatalf("expected HasPIN=false on default config")
	}
	if VerifyPIN(cfg, "1234") {
		t.Fatalf("expected VerifyPIN=false when unset")
	}
	if err := SetPIN(&cfg, ""); err == nil {
		t.Fatalf("expected error for empty PIN")
	}
	if err := SetPIN(&cfg, "123"); err == nil {
		t.Fatalf("expected error for short PIN")
	}
	if err := SetPIN(&cfg, "4321"); err != nil {
		t.Fatalf("SetPIN valid: %v", err)
	}
	if !HasPIN(cfg) {
		t.Fatalf("expected HasPIN=true after SetPIN")
	}
	if !VerifyPIN(cfg, "4321") {
		t.Fatalf("expected VerifyPIN=true for matching PIN")
	}
	if VerifyPIN(cfg, "1234") {
		t.Fatalf("expected VerifyPIN=false for wrong PIN")
	}
	if VerifyPIN(cfg, "") {
		t.Fatalf("expected VerifyPIN=false for empty PIN")
	}
}

func TestEmergencyUnlockLifecycle(t *testing.T) {
	cfg := DefaultConfig()
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.Local)

	if EmergencyUnlockReady(cfg, now) {
		t.Fatalf("expected inactive emergency unlock not ready")
	}
	if rem := EmergencyUnlockRemaining(cfg, now); rem != 0 {
		t.Fatalf("expected 0 remaining when inactive, got %v", rem)
	}

	StartEmergencyUnlock(&cfg, now)
	if EmergencyUnlockReady(cfg, now.Add(23*time.Hour+59*time.Minute)) {
		t.Fatalf("expected not ready before 24h")
	}
	if rem := EmergencyUnlockRemaining(cfg, now.Add(6*time.Hour)); rem != 18*time.Hour {
		t.Fatalf("expected 18h remaining, got %v", rem)
	}

	// Starting again does not reset an active countdown.
	StartEmergencyUnlock(&cfg, now.Add(5*time.Hour))
	if !cfg.EmergencyUnlockAt.Equal(now.Add(24 * time.Hour)) {
		t.Fatalf("StartEmergencyUnlock overwrote existing timestamp")
	}

	if !EmergencyUnlockReady(cfg, now.Add(24*time.Hour)) {
		t.Fatalf("expected ready at exactly 24h")
	}

	CancelEmergencyUnlock(&cfg)
	if EmergencyUnlockReady(cfg, now.Add(25*time.Hour)) {
		t.Fatalf("expected not ready after cancel")
	}
}

func TestTOTPAuthAndReplayProtection(t *testing.T) {
	cfg := DefaultConfig()
	if err := SetPIN(&cfg, "4321"); err != nil {
		t.Fatal(err)
	}
	secret, err := totp.GenerateSecret()
	if err != nil {
		t.Fatal(err)
	}
	SetTOTP(&cfg, secret)
	if !HasTOTP(cfg) {
		t.Fatalf("expected HasTOTP=true")
	}

	now := time.Unix(1_700_000_010, 0).UTC()
	code, step, err := totp.CodeAt(secret, now)
	if err != nil {
		t.Fatal(err)
	}

	// Disallowed when allowOTP=false (permanent/admin action).
	if ok, _ := VerifyAuth(&cfg, code, false, now); ok {
		t.Fatalf("expected OTP rejected when allowOTP=false")
	}

	// PIN works regardless of allowOTP.
	if ok, usedOTP := VerifyAuth(&cfg, "4321", false, now); !ok || usedOTP {
		t.Fatalf("expected PIN accepted with usedOTP=false, got ok=%v usedOTP=%v", ok, usedOTP)
	}

	// Allowed when allowOTP=true; advances TOTPLastUsedStep and blocks replay.
	if ok, usedOTP := VerifyAuth(&cfg, code, true, now); !ok || !usedOTP {
		t.Fatalf("expected OTP accepted, got ok=%v usedOTP=%v", ok, usedOTP)
	}
	if cfg.TOTPLastUsedStep != step {
		t.Fatalf("expected TOTPLastUsedStep=%d, got %d", step, cfg.TOTPLastUsedStep)
	}
	if ok, _ := VerifyAuth(&cfg, code, true, now); ok {
		t.Fatalf("expected replay of same OTP step rejected")
	}

	// Clearing TOTP disables OTP auth.
	ClearTOTP(&cfg)
	if HasTOTP(cfg) {
		t.Fatalf("expected HasTOTP=false after ClearTOTP")
	}
	nextCode, _, _ := totp.CodeAt(secret, now.Add(totp.Period*time.Second))
	if ok, _ := VerifyAuth(&cfg, nextCode, true, now.Add(totp.Period*time.Second)); ok {
		t.Fatalf("expected OTP rejected after ClearTOTP")
	}
}
