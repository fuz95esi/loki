package config

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"loki/internal/totp"
)

const (
	minPINLength       = 4
	pbkdf2Iterations   = 210000
	pbkdf2KeyBytes     = 32
	saltBytes          = 16
	EmergencyWaitDelay = 24 * time.Hour
)

// Config holds Loki's persistent schedule, PIN hash, and override state.
type Config struct {
	Enabled           bool      `json:"enabled"`
	StartMinute       int       `json:"start_minute"`
	EndMinute         int       `json:"end_minute"`
	WarnMinutes       int       `json:"warn_minutes"`
	Days              [7]bool   `json:"days"`
	PINHash           string    `json:"pin_hash,omitempty"`
	PINSalt           string    `json:"pin_salt,omitempty"`
	OverrideUntil     time.Time `json:"override_until,omitempty"`
	PausedUntil       time.Time `json:"paused_until,omitempty"`
	EmergencyUnlockAt time.Time `json:"emergency_unlock_at,omitempty"`
	BlockedPresets    []string  `json:"blocked_presets,omitempty"`
	BlockedDomains    []string  `json:"blocked_domains,omitempty"`
	SitesPausedUntil  time.Time `json:"sites_paused_until,omitempty"`
	TOTPSecret        string    `json:"totp_secret,omitempty"`
	TOTPLastUsedStep  int64     `json:"totp_last_used_step,omitempty"`
}

// DefaultConfig returns a default 22:00-06:00 everyday curfew config without a PIN.
func DefaultConfig() Config {
	return Config{
		Enabled:     true,
		StartMinute: 22 * 60,
		EndMinute:   6 * 60,
		WarnMinutes: 5,
		Days:        [7]bool{true, true, true, true, true, true, true},
	}
}

// DefaultConfigDir returns ~/Library/Application Support/Loki.
func DefaultConfigDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, "Library", "Application Support", "Loki"), nil
}

// DefaultConfigPath returns ~/Library/Application Support/Loki/config.json.
func DefaultConfigPath() (string, error) {
	dir, err := DefaultConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// Load reads Config from path, returning DefaultConfig() if the file does not exist.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DefaultConfig(), nil
		}
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	cfg := DefaultConfig()
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	return cfg, nil
}

// Save atomically writes cfg to path with restrictive permissions (0700 dir, 0600 file).
func Save(path string, cfg Config) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("chmod config directory: %w", err)
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp config: %w", err)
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
		return fmt.Errorf("chmod temp config: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp config: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename config: %w", err)
	}
	cleanup = false
	return nil
}

// HasPIN reports whether a PIN hash and salt are configured.
func HasPIN(cfg Config) bool {
	return cfg.PINHash != "" && cfg.PINSalt != ""
}

// SetPIN hashes pin with a fresh random salt using PBKDF2-SHA256 and stores it on cfg.
func SetPIN(cfg *Config, pin string) error {
	if len(pin) < minPINLength {
		return fmt.Errorf("PIN must be at least %d characters", minPINLength)
	}
	salt := make([]byte, saltBytes)
	if _, err := rand.Read(salt); err != nil {
		return fmt.Errorf("generate PIN salt: %w", err)
	}
	dk, err := pbkdf2.Key(sha256.New, pin, salt, pbkdf2Iterations, pbkdf2KeyBytes)
	if err != nil {
		return fmt.Errorf("derive PIN key: %w", err)
	}
	cfg.PINSalt = hex.EncodeToString(salt)
	cfg.PINHash = hex.EncodeToString(dk)
	return nil
}

// VerifyPIN checks pin against the stored salted PBKDF2 hash in constant time.
func VerifyPIN(cfg Config, pin string) bool {
	if !HasPIN(cfg) || pin == "" {
		return false
	}
	salt, err := hex.DecodeString(cfg.PINSalt)
	if err != nil || len(salt) == 0 {
		return false
	}
	expected, err := hex.DecodeString(cfg.PINHash)
	if err != nil || len(expected) == 0 {
		return false
	}
	actual, err := pbkdf2.Key(sha256.New, pin, salt, pbkdf2Iterations, len(expected))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

// HasTOTP reports whether a TOTP secret is configured.
func HasTOTP(cfg Config) bool {
	return totp.NormalizeSecret(cfg.TOTPSecret) != ""
}

// SetTOTP stores a normalized TOTP secret on cfg and resets replay tracking.
func SetTOTP(cfg *Config, secret string) {
	cfg.TOTPSecret = totp.NormalizeSecret(secret)
	cfg.TOTPLastUsedStep = 0
}

// ClearTOTP removes the configured TOTP secret and replay tracking.
func ClearTOTP(cfg *Config) {
	cfg.TOTPSecret = ""
	cfg.TOTPLastUsedStep = 0
}

// VerifyAuth checks input against the PIN, and if allowOTP is true and TOTP is enabled,
// against a single-use OTP code (updating TOTPLastUsedStep on match).
func VerifyAuth(cfg *Config, input string, allowOTP bool, now time.Time) (ok bool, usedOTP bool) {
	if VerifyPIN(*cfg, input) {
		return true, false
	}
	if allowOTP && HasTOTP(*cfg) {
		if step, matched := totp.Verify(cfg.TOTPSecret, input, now, totp.DefaultSkew, cfg.TOTPLastUsedStep); matched {
			cfg.TOTPLastUsedStep = step
			return true, true
		}
	}
	return false, false
}

// StartEmergencyUnlock schedules a 24-hour emergency unlock if one is not already active.
func StartEmergencyUnlock(cfg *Config, now time.Time) {
	if !cfg.EmergencyUnlockAt.IsZero() {
		return
	}
	cfg.EmergencyUnlockAt = now.Add(EmergencyWaitDelay)
}

// CancelEmergencyUnlock clears any pending or matured emergency unlock.
func CancelEmergencyUnlock(cfg *Config) {
	cfg.EmergencyUnlockAt = time.Time{}
}

// EmergencyUnlockReady reports whether the 24-hour emergency countdown has completed.
func EmergencyUnlockReady(cfg Config, now time.Time) bool {
	return !cfg.EmergencyUnlockAt.IsZero() && !now.Before(cfg.EmergencyUnlockAt)
}

// EmergencyUnlockRemaining returns how much time remains in the 24-hour countdown.
func EmergencyUnlockRemaining(cfg Config, now time.Time) time.Duration {
	if cfg.EmergencyUnlockAt.IsZero() {
		return 0
	}
	rem := cfg.EmergencyUnlockAt.Sub(now)
	if rem < 0 {
		return 0
	}
	return rem
}
