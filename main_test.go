package main

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"loki/internal/blocker"
	"loki/internal/config"
	"loki/internal/totp"
)

func TestSetupAndPINGateViews(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	a := newLokiApp(cfgPath, dir, config.DefaultConfig())

	tt := ui.NewTester(a.mainView, 500, 820)
	if !tt.HasText("Welcome to Loki") {
		t.Fatalf("expected setup screen, got %q", tt.Texts())
	}
	if !a.canQuitWithoutPIN() || !tt.HasText("Quit") {
		t.Fatalf("expected Quit allowed before PIN is set, texts=%q", tt.Texts())
	}
	for _, want := range []string{"Lock at (HH:MM)", "Unlock at (HH:MM)", "Warn before (min)", "Active evenings"} {
		if !tt.HasText(want) {
			t.Fatalf("expected visible schedule label %q, texts=%q", want, tt.Texts())
		}
	}

	if err := tt.Click("PIN input"); err != nil {
		t.Fatal(err)
	}
	tt.Type("4321")
	if err := tt.Click("Confirm PIN input"); err != nil {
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
	if !tt.HasText("Enter PIN") {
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

	tt := ui.NewTester(a.mainView, 500, 820)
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

	tt := ui.NewTester(a.mainView, 500, 820)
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

	tt := ui.NewTester(a.mainView, 500, 820)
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

func TestWebsitesTabPresetsCustomAndPause(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := config.DefaultConfig()
	if err := config.SetPIN(&cfg, "9999"); err != nil {
		t.Fatal(err)
	}
	a := newLokiApp(cfgPath, dir, cfg)
	a.isBlockerInstalled = func() bool { return true }

	tt := ui.NewTester(a.mainView, 500, 820)
	if err := tt.Click("Websites"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Bloki") || !tt.HasText("Popular Sites") || !tt.HasText("Custom Domains") {
		t.Fatalf("expected Websites tab content, texts=%q", tt.Texts())
	}

	// Enabling a preset requires NO PIN and writes blocklist.json.
	if err := tt.Click("Toggle X / Twitter"); err != nil {
		t.Fatal(err)
	}
	if a.mode == modePINGate || !slices.Contains(a.cfg.BlockedPresets, "x") {
		t.Fatalf("expected preset x enabled without PIN, mode=%v presets=%v", a.mode, a.cfg.BlockedPresets)
	}
	st, err := blocker.LoadState(blocker.StatePath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(st.Hosts, "x.com") || !slices.Contains(st.Hosts, "twitter.com") {
		t.Fatalf("expected x.com and twitter.com in blocklist.json, got %v", st.Hosts)
	}

	// Adding a custom domain requires NO PIN and expands apex + www.
	if err := tt.Click("Domain"); err != nil {
		t.Fatal(err)
	}
	tt.Type("example.com")
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	if a.mode == modePINGate || !slices.Contains(a.cfg.BlockedDomains, "example.com") {
		t.Fatalf("expected custom domain added without PIN, mode=%v domains=%v", a.mode, a.cfg.BlockedDomains)
	}
	st, _ = blocker.LoadState(blocker.StatePath(dir))
	if !slices.Contains(st.Hosts, "example.com") || !slices.Contains(st.Hosts, "www.example.com") {
		t.Fatalf("expected example.com and www.example.com in blocklist.json, got %v", st.Hosts)
	}

	// Pausing site blocking requires PIN + duration, and Resume Now is PIN-free.
	if err := tt.Click("Pause..."); err != nil {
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
	if a.mode != modeSettings || a.cfg.SitesPausedUntil.IsZero() {
		t.Fatalf("expected SitesPausedUntil set, mode=%v paused=%v", a.mode, a.cfg.SitesPausedUntil)
	}
	if err := tt.Click("Resume Now"); err != nil {
		t.Fatal(err)
	}
	if a.mode == modePINGate || !a.cfg.SitesPausedUntil.IsZero() {
		t.Fatalf("expected PIN-free resume clearing SitesPausedUntil, mode=%v paused=%v", a.mode, a.cfg.SitesPausedUntil)
	}

	// Disabling a preset requires PIN.
	if err := tt.Click("Toggle X / Twitter"); err != nil {
		t.Fatal(err)
	}
	if a.mode != modePINGate {
		t.Fatalf("expected PIN gate when disabling preset, got %v", a.mode)
	}
	if err := tt.Click("PIN"); err != nil {
		t.Fatal(err)
	}
	tt.Type("9999")
	if err := tt.Click("Confirm"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(a.cfg.BlockedPresets, "x") {
		t.Fatalf("expected preset x removed after PIN, got %v", a.cfg.BlockedPresets)
	}

	// Removing a custom domain requires PIN.
	if err := tt.Click("Remove example.com"); err != nil {
		t.Fatal(err)
	}
	if a.mode != modePINGate {
		t.Fatalf("expected PIN gate when removing domain, got %v", a.mode)
	}
	if err := tt.Click("PIN"); err != nil {
		t.Fatal(err)
	}
	tt.Type("9999")
	if err := tt.Click("Confirm"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(a.cfg.BlockedDomains, "example.com") {
		t.Fatalf("expected example.com removed after PIN, got %v", a.cfg.BlockedDomains)
	}
}

func TestTrayMenuLayout(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := config.DefaultConfig()
	if err := config.SetPIN(&cfg, "9999"); err != nil {
		t.Fatal(err)
	}
	a := newLokiApp(cfgPath, dir, cfg)

	labels := func(m *mygo.Menu) []string {
		var out []string
		for _, it := range m.Items() {
			if it.Type == mygo.MenuItemSeparator {
				out = append(out, "---")
			} else {
				out = append(out, it.Label)
			}
		}
		return out
	}

	// Without blocked sites: no Schedule..., no Pause Site Blocking..., Skip Curfew... present
	gotNoSites := labels(a.buildTrayMenu())
	if slices.Contains(gotNoSites, "Schedule...") {
		t.Fatalf("Schedule... should be removed from tray menu: %v", gotNoSites)
	}
	if !slices.Contains(gotNoSites, "Skip Curfew...") || slices.Contains(gotNoSites, "Unlock Tonight...") {
		t.Fatalf("expected Skip Curfew... instead of Unlock Tonight...: %v", gotNoSites)
	}
	if slices.Contains(gotNoSites, "Pause Site Blocking...") {
		t.Fatalf("Pause Site Blocking... should not appear with no blocked sites: %v", gotNoSites)
	}
	settingsIdx := slices.Index(gotNoSites, "Settings...")
	pinIdx := slices.Index(gotNoSites, "Change PIN...")
	if settingsIdx < 0 || pinIdx != settingsIdx+1 {
		t.Fatalf("expected Settings... followed by Change PIN..., got %v", gotNoSites)
	}

	// With blocked sites active but daemon not installed: Pause Site Blocking... is disabled.
	a.cfg.BlockedPresets = []string{"x"}
	a.isBlockerInstalled = func() bool { return false }
	menuNotInstalled := a.buildTrayMenu()
	gotWithSites := labels(menuNotInstalled)
	if !slices.Contains(gotWithSites, "Pause Site Blocking...") {
		t.Fatalf("expected Pause Site Blocking... when sites are blocked: %v", gotWithSites)
	}
	for _, it := range menuNotInstalled.Items() {
		if it.Label == "Pause Site Blocking..." && !it.Disabled {
			t.Fatalf("expected Pause Site Blocking... disabled when blocker daemon is not installed")
		}
	}

	// With daemon installed: Pause Site Blocking... is enabled.
	a.isBlockerInstalled = func() bool { return true }
	menuInstalled := a.buildTrayMenu()
	for _, it := range menuInstalled.Items() {
		if it.Label == "Pause Site Blocking..." && it.Disabled {
			t.Fatalf("expected Pause Site Blocking... enabled when blocker daemon is installed")
		}
	}

	// With sites paused: Resume Site Blocking appears.
	a.cfg.SitesPausedUntil = time.Now().Add(15 * time.Minute)
	gotPaused := labels(a.buildTrayMenu())
	if !slices.Contains(gotPaused, "Resume Site Blocking") {
		t.Fatalf("expected Resume Site Blocking when sites are paused: %v", gotPaused)
	}
}

func TestDisableWebsiteBlocking(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := config.DefaultConfig()
	if err := config.SetPIN(&cfg, "9999"); err != nil {
		t.Fatal(err)
	}
	cfg.BlockedPresets = []string{"x"}
	cfg.SitesPausedUntil = time.Now().Add(15 * time.Minute)

	installed := true
	uninstalled := false
	a := newLokiApp(cfgPath, dir, cfg)
	a.isBlockerInstalled = func() bool { return installed }
	a.uninstallBlocker = func() error {
		installed = false
		uninstalled = true
		return nil
	}
	a.syncBlocklist()

	tt := ui.NewTester(a.mainView, 500, 820)
	if err := tt.Click("Websites"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Disable"); err != nil {
		t.Fatal(err)
	}
	if a.mode != modePINGate {
		t.Fatalf("expected PIN gate when disabling website blocking, got %v", a.mode)
	}
	if err := tt.Click("PIN"); err != nil {
		t.Fatal(err)
	}
	tt.Type("9999")
	if err := tt.Click("Disable"); err != nil {
		t.Fatal(err)
	}

	if !uninstalled || installed {
		t.Fatalf("expected uninstallBlocker called and installed=false")
	}
	if a.mode != modeSettings || !a.cfg.SitesPausedUntil.IsZero() {
		t.Fatalf("expected modeSettings and SitesPausedUntil cleared, mode=%v paused=%v", a.mode, a.cfg.SitesPausedUntil)
	}
	if !tt.HasText("Enable") || !tt.HasText("○ Not enabled") {
		t.Fatalf("expected pre-enabled state in UI, texts=%q", tt.Texts())
	}
}

func TestCurfewPromptPauseAndSkip(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := config.DefaultConfig()
	if err := config.SetPIN(&cfg, "9999"); err != nil {
		t.Fatal(err)
	}
	a := newLokiApp(cfgPath, dir, cfg)
	a.promptWindowEnd = time.Date(2026, 12, 19, 6, 0, 0, 0, time.Local)
	a.promptSeconds = 18

	tt := ui.NewTester(a.promptView, 420, 300)
	for _, want := range []string{"15 min", "30 min", "1 hour", "Skip Curfew", "Unlock for 15 min"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q on curfew prompt, texts=%q", want, tt.Texts())
		}
	}

	// Wrong PIN shows error and leaves PausedUntil and OverrideUntil zero.
	if err := tt.Click("PIN"); err != nil {
		t.Fatal(err)
	}
	tt.Type("0000")
	if err := tt.Click("Unlock for 15 min"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Incorrect PIN.") {
		t.Fatalf("expected Incorrect PIN. error, texts=%q", tt.Texts())
	}
	if !a.cfg.PausedUntil.IsZero() || !a.cfg.OverrideUntil.IsZero() {
		t.Fatalf("expected no pause or override after wrong PIN")
	}

	// Valid PIN with default 15 min sets PausedUntil ~15m ahead.
	if err := tt.Click("PIN"); err != nil {
		t.Fatal(err)
	}
	tt.Type("9999")
	if err := tt.Click("Unlock for 15 min"); err != nil {
		t.Fatal(err)
	}
	rem15 := time.Until(a.cfg.PausedUntil)
	if rem15 < 14*time.Minute || rem15 > 16*time.Minute || !a.cfg.OverrideUntil.IsZero() {
		t.Fatalf("expected ~15m pause and no override, rem=%v override=%v", rem15, a.cfg.OverrideUntil)
	}

	// Select 30 min -> button updates and sets PausedUntil ~30m ahead.
	a.cfg.PausedUntil = time.Time{}
	if err := tt.Click("30 min"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Unlock for 30 min") {
		t.Fatalf("expected Unlock for 30 min button, texts=%q", tt.Texts())
	}
	if err := tt.Click("PIN"); err != nil {
		t.Fatal(err)
	}
	tt.Type("9999")
	if err := tt.Click("Unlock for 30 min"); err != nil {
		t.Fatal(err)
	}
	rem30 := time.Until(a.cfg.PausedUntil)
	if rem30 < 29*time.Minute || rem30 > 31*time.Minute {
		t.Fatalf("expected ~30m pause, got %v", rem30)
	}

	// Select Skip Curfew -> button updates and sets OverrideUntil to promptWindowEnd.
	a.cfg.PausedUntil = time.Time{}
	if err := tt.Click("Skip Curfew"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Skip Until 06:00") {
		t.Fatalf("expected Skip Until 06:00 button, texts=%q", tt.Texts())
	}
	if err := tt.Click("PIN"); err != nil {
		t.Fatal(err)
	}
	tt.Type("9999")
	if err := tt.Click("Skip Until 06:00"); err != nil {
		t.Fatal(err)
	}
	if !a.cfg.OverrideUntil.Equal(a.promptWindowEnd) || !a.cfg.PausedUntil.IsZero() {
		t.Fatalf("expected OverrideUntil=%v and PausedUntil=zero, got override=%v paused=%v",
			a.promptWindowEnd, a.cfg.OverrideUntil, a.cfg.PausedUntil)
	}
}

func TestOTPSetupScopedAccessAndRemove(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := config.DefaultConfig()
	if err := config.SetPIN(&cfg, "9999"); err != nil {
		t.Fatal(err)
	}
	var copied string
	a := newLokiApp(cfgPath, dir, cfg)
	a.copyClipboard = func(s string) { copied = s }

	tt := ui.NewTester(a.mainView, 500, 820)
	if !tt.HasText("OTP Code") || !tt.HasText("Set Up") {
		t.Fatalf("expected OTP Code card with Set Up button, texts=%q", tt.Texts())
	}

	// Setup requires PIN.
	if err := tt.Click("Set Up"); err != nil {
		t.Fatal(err)
	}
	if a.mode != modePINGate || !tt.HasText("Enter PIN") {
		t.Fatalf("expected Enter PIN gate for OTP setup, mode=%v texts=%q", a.mode, tt.Texts())
	}
	if err := tt.Click("PIN"); err != nil {
		t.Fatal(err)
	}
	tt.Type("9999")
	if err := tt.Click("Confirm"); err != nil {
		t.Fatal(err)
	}

	if a.mode != modeSetupTOTP || a.totpSetupSecret == "" || a.totpSetupQR == nil {
		t.Fatalf("expected modeSetupTOTP with secret and QR, mode=%v secret=%q qr=%v",
			a.mode, a.totpSetupSecret, a.totpSetupQR)
	}
	if !tt.HasText("Trouble scanning?") || !tt.HasText("THEN") || !tt.HasText("Enter the 6-digit OTP code") {
		t.Fatalf("expected guided OTP setup text, texts=%q", tt.Texts())
	}
	if tt.HasText("Copy Key") {
		t.Fatalf("expected Copy Key hidden until Trouble scanning? is clicked, texts=%q", tt.Texts())
	}
	if err := tt.Click("Trouble scanning?"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Copy Key") {
		t.Fatalf("expected Copy Key visible after Trouble scanning?, texts=%q", tt.Texts())
	}

	if err := tt.Click("Copy Key"); err != nil {
		t.Fatal(err)
	}
	if copied != a.totpSetupSecret {
		t.Fatalf("expected Copy Key to copy secret %q, got %q", a.totpSetupSecret, copied)
	}

	// Wrong OTP code stays on setup screen.
	if err := tt.Click("OTP Code"); err != nil {
		t.Fatal(err)
	}
	tt.Type("000000")
	if err := tt.Click("Enable OTP Code"); err != nil {
		t.Fatal(err)
	}
	if a.mode != modeSetupTOTP || !tt.HasText("Enter the current 6-digit OTP code from your app.") {
		t.Fatalf("expected error on invalid OTP code, mode=%v texts=%q", a.mode, tt.Texts())
	}

	// Valid OTP code enables OTP and returns to Settings.
	secret := a.totpSetupSecret
	codeNow, _, err := totp.CodeAt(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a.totpVerifyCode = ""
	if err := tt.Click("OTP Code"); err != nil {
		t.Fatal(err)
	}
	tt.Type(codeNow)
	if err := tt.Click("Enable OTP Code"); err != nil {
		t.Fatal(err)
	}
	if a.mode != modeSettings || !config.HasTOTP(a.cfg) || !tt.HasText("● Enabled") || !tt.HasText("Remove") {
		t.Fatalf("expected OTP enabled in Settings, mode=%v hasTOTP=%v texts=%q",
			a.mode, config.HasTOTP(a.cfg), tt.Texts())
	}

	// Scoping: Edit Schedule must reject OTP (PIN only).
	nextCode, _, _ := totp.CodeAt(secret, time.Now().Add(totp.Period*time.Second))
	if err := tt.Click("Schedule"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Enter PIN") || tt.HasText("Enter PIN or OTP Code") {
		t.Fatalf("expected Schedule gate to allow PIN only, texts=%q", tt.Texts())
	}
	if err := tt.Click("PIN"); err != nil {
		t.Fatal(err)
	}
	tt.Type(nextCode)
	if err := tt.Click("Confirm"); err != nil {
		t.Fatal(err)
	}
	if a.mode != modePINGate || !tt.HasText("Incorrect PIN.") {
		t.Fatalf("expected OTP rejected on Schedule gate, mode=%v texts=%q", a.mode, tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}

	// Scoping: Pause Curfew accepts a fresh OTP once, then rejects replay.
	if err := tt.Click("Pause Curfew"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Enter PIN or OTP Code") {
		t.Fatalf("expected Pause Curfew gate to advertise OTP, texts=%q", tt.Texts())
	}
	if err := tt.Click("PIN or OTP Code"); err != nil {
		t.Fatal(err)
	}
	tt.Type(nextCode)
	if err := tt.Click("Pause"); err != nil {
		t.Fatal(err)
	}
	if a.mode != modeSettings || a.cfg.PausedUntil.IsZero() {
		t.Fatalf("expected Pause Curfew to succeed with OTP, mode=%v paused=%v", a.mode, a.cfg.PausedUntil)
	}
	// Replay of the exact same OTP must fail.
	a.cfg.PausedUntil = time.Time{}
	tt.Frame()
	if err := tt.Click("Pause Curfew"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("PIN or OTP Code"); err != nil {
		t.Fatal(err)
	}
	tt.Type(nextCode)
	if err := tt.Click("Pause"); err != nil {
		t.Fatal(err)
	}
	if a.mode != modePINGate || !tt.HasText("Incorrect PIN or OTP code.") {
		t.Fatalf("expected replay of OTP rejected, mode=%v texts=%q", a.mode, tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}

	// Curfew Active prompt accepts a fresh OTP.
	promptCode, promptStep, _ := totp.CodeAt(secret, time.Now())
	a.cfg.TOTPLastUsedStep = promptStep - 1
	pt := ui.NewTester(a.promptView, 420, 300)
	if !pt.HasText("PIN or OTP Code") {
		t.Fatalf("expected Curfew Active prompt to show PIN or OTP Code, texts=%q", pt.Texts())
	}
	if err := pt.Click("PIN or OTP Code"); err != nil {
		t.Fatal(err)
	}
	pt.Type(promptCode)
	if err := pt.Click("Unlock for 15 min"); err != nil {
		t.Fatal(err)
	}
	if a.cfg.PausedUntil.IsZero() {
		t.Fatalf("expected Curfew Active prompt to accept OTP and set PausedUntil")
	}
	a.cfg.PausedUntil = time.Time{}
	tt.Frame()

	// Removing OTP Code requires PIN.
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	if a.mode != modePINGate || !tt.HasText("Enter PIN") || tt.HasText("Enter PIN or OTP Code") {
		t.Fatalf("expected Remove OTP gate to require PIN only, mode=%v texts=%q", a.mode, tt.Texts())
	}
	if err := tt.Click("PIN"); err != nil {
		t.Fatal(err)
	}
	tt.Type("9999")
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	if a.mode != modeSettings || config.HasTOTP(a.cfg) || !tt.HasText("Set Up") {
		t.Fatalf("expected OTP removed and Set Up restored, mode=%v hasTOTP=%v texts=%q",
			a.mode, config.HasTOTP(a.cfg), tt.Texts())
	}
}
