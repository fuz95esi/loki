package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"loki/internal/config"
	"loki/internal/enforcer"
	"loki/internal/macos"
	"loki/internal/schedule"
)

type screenMode int

const (
	modeSetup screenMode = iota
	modeSettings
	modeEditSchedule
	modeChangePIN
	modePINGate
	modeConfirmUninstall
)

type pinAction int

const (
	pinActionNone pinAction = iota
	pinActionEditSchedule
	pinActionPause
	pinActionUnlockTonight
	pinActionChangePIN
	pinActionCancelEmergency
	pinActionQuit
	pinActionUninstall
)

type lokiApp struct {
	cfgPath   string
	cfgDir    string
	cfg       config.Config
	enforcer  *enforcer.Enforcer
	mainWin   *mygo.Window
	promptWin *mygo.Window
	tray      *mygo.Tray

	mode          screenMode
	pendingAction pinAction
	pauseDuration time.Duration
	pinInput      string
	pinError      string
	statusMsg     string

	// Setup / Edit form fields
	startInput string
	endInput   string
	warnInput  string
	days       [7]bool
	newPIN     string
	confirmPIN string
	formError  string

	// Curfew active prompt fields
	promptPIN        string
	promptError      string
	promptWindowEnd  time.Time
	promptSeconds    int
	quitAuthorized   bool
}

var dayLabels = [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

func newLokiApp(cfgPath, cfgDir string, cfg config.Config) *lokiApp {
	a := &lokiApp{
		cfgPath:       cfgPath,
		cfgDir:        cfgDir,
		cfg:           cfg,
		pauseDuration: 15 * time.Minute,
	}
	a.syncFormFromConfig()
	if !config.HasPIN(cfg) {
		a.mode = modeSetup
	} else {
		a.mode = modeSettings
	}
	return a
}

func (a *lokiApp) syncFormFromConfig() {
	a.startInput = schedule.FormatHHMM(a.cfg.StartMinute)
	a.endInput = schedule.FormatHHMM(a.cfg.EndMinute)
	a.warnInput = strconv.Itoa(a.cfg.WarnMinutes)
	a.days = a.cfg.Days
	a.newPIN = ""
	a.confirmPIN = ""
	a.formError = ""
}

func (a *lokiApp) openMainMode(m screenMode, action pinAction) {
	a.mode = m
	a.pendingAction = action
	a.pinInput = ""
	a.pinError = ""
	a.formError = ""
	a.statusMsg = ""
	if m == modeSetup || m == modeEditSchedule {
		a.syncFormFromConfig()
	}
	if a.mainWin != nil {
		a.mainWin.Update(func() {})
		a.mainWin.Show()
		a.mainWin.Focus()
	}
}

func (a *lokiApp) requirePIN(action pinAction) {
	if !config.HasPIN(a.cfg) {
		a.openMainMode(modeSetup, pinActionNone)
		return
	}
	if action == pinActionPause {
		a.pauseDuration = 15 * time.Minute
	}
	a.openMainMode(modePINGate, action)
}

func (a *lokiApp) ShowCurfewPrompt(windowEnd time.Time, secondsLeft int) {
	if a.promptWin == nil {
		return
	}
	a.promptWin.Update(func() {
		a.promptWindowEnd = windowEnd
		a.promptSeconds = secondsLeft
		a.promptPIN = ""
		a.promptError = ""
	})
	a.promptWin.Show()
	a.promptWin.Focus()
}

func (a *lokiApp) UpdateCurfewCountdown(secondsLeft int) {
	if a.promptWin == nil {
		return
	}
	a.promptWin.Update(func() {
		a.promptSeconds = secondsLeft
	})
}

func (a *lokiApp) HideCurfewPrompt() {
	if a.promptWin == nil {
		return
	}
	a.promptWin.Update(func() {
		a.promptPIN = ""
		a.promptError = ""
	})
	a.promptWin.Hide()
}

func (a *lokiApp) mainView(c *ui.Context) {
	applyLokiTheme(c)
	switch a.mode {
	case modeSetup:
		a.viewSetupOrEdit(c, true)
	case modeEditSchedule:
		a.viewSetupOrEdit(c, false)
	case modeChangePIN:
		a.viewChangePIN(c)
	case modePINGate:
		a.viewPINGate(c)
	case modeConfirmUninstall:
		a.viewConfirmUninstall(c)
	default:
		a.viewSettings(c)
	}
}

func (a *lokiApp) viewSetupOrEdit(c *ui.Context, isSetup bool) {
	t := c.Theme()
	title := "Edit Schedule"
	subtitle := "Changes take effect immediately."
	if isSetup {
		title = "Welcome to Loki"
		subtitle = "Set your curfew hours and a partner PIN."
	}

	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Gap(16).Padding(20).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				if src := appIconSource(); src != nil {
					ui.Image(c, src).Size(36, 36)
				}
				ui.Column(c).Gap(2).Children(func() {
					ui.Text(c, title).FontSize(20).Bold()
					ui.Text(c, subtitle).FontSize(12).TextColor(t.TextMuted)
				})
			})

			ui.Column(c).FillWidth().Gap(12).Background(t.Surface).Border(1, t.Border).Radius(12).Padding(16).Children(func() {
				ui.Row(c).Gap(12).Children(func() {
					ui.TextInput(c, &a.startInput).Label("Lock at (HH:MM)").Placeholder("22:00").Width(130)
					ui.TextInput(c, &a.endInput).Label("Unlock at (HH:MM)").Placeholder("06:00").Width(130)
					ui.TextInput(c, &a.warnInput).Label("Warn (min)").Placeholder("5").Width(96)
				})

				ui.Text(c, "Active evenings").FontSize(12).Bold().TextColor(t.TextMuted)
				ui.Row(c).Gap(8).Children(func() {
					for i := 0; i < 7; i++ {
						idx := i
						ui.Checkbox(c, &a.days[idx], dayLabels[idx])
					}
				})
			})

			if isSetup {
				ui.Column(c).FillWidth().Gap(10).Background(t.Surface).Border(1, t.Border).Radius(12).Padding(16).Children(func() {
					ui.Text(c, "Partner PIN").FontSize(13).Bold()
					ui.Text(c, "Minimum 4 characters. Required for all changes.").FontSize(12).TextColor(t.TextMuted)
					ui.Row(c).Gap(12).Children(func() {
						ui.TextInput(c, &a.newPIN).Password().Label("PIN").Placeholder("••••").Width(180)
						ui.TextInput(c, &a.confirmPIN).Password().Label("Confirm PIN").Placeholder("••••").Width(180)
					})
				})
			}

			if a.formError != "" {
				ui.Text(c, a.formError).FontSize(12).TextColor(t.Danger)
			}

			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if !isSetup {
					if ui.Button(c, "Cancel").Clicked() {
						a.mode = modeSettings
						a.formError = ""
					}
				} else if a.canQuitWithoutPIN() {
					if ui.Button(c, "Quit").Clicked() {
						a.quitNow()
					}
				}
				btnLabel := "Save Changes"
				if isSetup {
					btnLabel = "Save & Activate"
				}
				if ui.PrimaryButton(c, btnLabel).Clicked() {
					a.submitSetupOrEdit(isSetup)
				}
			})
		})
	})
}

func (a *lokiApp) quitNow() {
	a.quitAuthorized = true
	if a.tray != nil {
		a.tray.Destroy()
	}
	mygo.App.Quit()
}

func (a *lokiApp) canQuitWithoutPIN() bool {
	cfg := a.cfg
	if a.enforcer != nil {
		cfg = a.enforcer.Config()
	}
	return !config.HasPIN(cfg)
}

func (a *lokiApp) submitSetupOrEdit(isSetup bool) {
	startMin, err := schedule.ParseHHMM(a.startInput)
	if err != nil {
		a.formError = err.Error()
		return
	}
	endMin, err := schedule.ParseHHMM(a.endInput)
	if err != nil {
		a.formError = err.Error()
		return
	}
	if startMin == endMin {
		a.formError = "Lock and unlock times cannot be the same."
		return
	}
	warnMin, err := strconv.Atoi(strings.TrimSpace(a.warnInput))
	if err != nil || warnMin < 0 || warnMin > 60 {
		a.formError = "Warning minutes must be between 0 and 60."
		return
	}

	next := a.cfg
	next.StartMinute = startMin
	next.EndMinute = endMin
	next.WarnMinutes = warnMin
	next.Days = a.days
	next.Enabled = true

	if isSetup {
		if a.newPIN != a.confirmPIN {
			a.formError = "PINs do not match."
			return
		}
		if err := config.SetPIN(&next, a.newPIN); err != nil {
			a.formError = err.Error()
			return
		}
	}

	if err := config.Save(a.cfgPath, next); err != nil {
		a.formError = fmt.Sprintf("Failed to save config: %v", err)
		return
	}
	a.cfg = next
	if a.enforcer != nil {
		a.enforcer.SetConfig(next)
	}
	a.newPIN = ""
	a.confirmPIN = ""
	a.formError = ""

	if isSetup {
		if execPath, err := os.Executable(); err == nil && !macos.IsTempExecutable(execPath) {
			_ = macos.InstallLaunchAgent(execPath)
		}
		a.mode = modeSettings
		if a.mainWin != nil {
			a.mainWin.Hide()
		}
	} else {
		a.mode = modeSettings
		a.statusMsg = "Schedule updated."
	}
	a.refreshTrayMenu()
}

func formatActiveDays(days [7]bool) string {
	count := 0
	for _, on := range days {
		if on {
			count++
		}
	}
	switch count {
	case 7:
		return "Every day"
	case 0:
		return "No days"
	case 5:
		if !days[0] && days[1] && days[2] && days[3] && days[4] && days[5] && !days[6] {
			return "Weekdays"
		}
	case 2:
		if days[0] && !days[1] && !days[2] && !days[3] && !days[4] && !days[5] && days[6] {
			return "Weekends"
		}
	}
	var active []string
	for i, on := range days {
		if on {
			active = append(active, dayLabels[i])
		}
	}
	return strings.Join(active, ", ")
}

func actionCard(c *ui.Context, icon *ui.SVG, title, subtitle string) bool {
	t := c.Theme()
	p := currentPalette(c)
	card := ui.ButtonBase(c).
		FillWidth().
		Background(t.Surface).
		Border(1, t.Border).
		Radius(12).
		Padding(14).
		Cursor(ui.CursorPointer).
		Label(title).
		Children(func() {
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ui.Icon(c, icon).Size(18, 18).TextColor(p.iconAccent)
				ui.Text(c, title).FontSize(14).Bold()
				ui.Text(c, subtitle).FontSize(12).TextColor(t.TextMuted)
			})
		})
	return card.Clicked()
}

func (a *lokiApp) viewSettings(c *ui.Context) {
	t := c.Theme()
	p := currentPalette(c)
	now := time.Now()
	st := schedule.Evaluate(a.cfg, now)

	badgeText := "● Active"
	badgeColor := p.statusActive
	switch {
	case st.Paused || !a.cfg.Enabled:
		badgeText = "○ Paused"
		badgeColor = p.statusPaused
	case st.InCurfew:
		badgeText = "● Curfew"
		badgeColor = p.statusCurfew
	case st.Overridden:
		badgeText = "● Unlocked"
		badgeColor = p.statusUnlocked
	}

	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Gap(16).Padding(20).Children(func() {
			// Hero status card
			ui.Column(c).FillWidth().Gap(8).Background(t.Surface).Border(1, t.Border).Radius(12).Padding(16).Children(func() {
				ui.Row(c).FillWidth().Gap(14).AlignItems(ui.Center).Children(func() {
					if src := appIconSource(); src != nil {
						ui.Image(c, src).Size(44, 44)
					}
					ui.Column(c).FillWidth().Gap(3).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "Loki").FontSize(18).Bold()
							ui.Text(c, badgeText).FontSize(12).Bold().TextColor(badgeColor)
						})
						ui.Text(c, st.Summary).FontSize(13).TextColor(t.TextMuted)
						ui.Text(c, fmt.Sprintf("%s – %s · %dm warning · %s",
							schedule.FormatHHMM(a.cfg.StartMinute),
							schedule.FormatHHMM(a.cfg.EndMinute),
							a.cfg.WarnMinutes,
							formatActiveDays(a.cfg.Days))).FontSize(12).TextColor(t.TextMuted)
					})
				})
				if a.statusMsg != "" {
					ui.Text(c, a.statusMsg).FontSize(12).TextColor(p.iconAccent)
				}
			})

			// Controls grid
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Controls").FontSize(12).Bold().TextColor(t.TextMuted)
				ui.Icon(c, svgLock).Size(12, 12).TextColor(t.TextMuted)
			})
			ui.Grid(c).Columns(2).Gap(10).Children(func() {
				if actionCard(c, svgCalendar, "Schedule", fmt.Sprintf("%s – %s",
					schedule.FormatHHMM(a.cfg.StartMinute),
					schedule.FormatHHMM(a.cfg.EndMinute))) {
					a.requirePIN(pinActionEditSchedule)
				}

				if isPaused(a.cfg, now) {
					pauseSub := "Turn curfew back on"
					if !a.cfg.PausedUntil.IsZero() && now.Before(a.cfg.PausedUntil) {
						pauseSub = fmt.Sprintf("Paused until %s", a.cfg.PausedUntil.Format("15:04"))
					}
					if actionCard(c, svgPlay, "Resume Curfew", pauseSub) {
						a.resumeCurfew()
					}
				} else {
					if actionCard(c, svgPause, "Pause Curfew", "15m, 30m, or 1h") {
						a.requirePIN(pinActionPause)
					}
				}

				if hasActiveOverride(a.cfg, now) {
					if actionCard(c, svgLock, "Re-lock Tonight", "Resume curfew now") {
						a.relockTonight()
					}
				} else if actionCard(c, svgMoon, "Unlock Tonight", fmt.Sprintf("Skip until %s", schedule.FormatHHMM(a.cfg.EndMinute))) {
					a.requirePIN(pinActionUnlockTonight)
				}

				if actionCard(c, svgKey, "Change PIN", "Update partner code") {
					a.requirePIN(pinActionChangePIN)
				}
			})

			// Recovery section
			ui.Text(c, "Recovery").FontSize(12).Bold().TextColor(t.TextMuted)
			ui.Column(c).FillWidth().Gap(10).Background(t.Surface).Border(1, t.Border).Radius(12).Padding(14).Children(func() {
				if a.cfg.EmergencyUnlockAt.IsZero() {
					ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, svgShield).Size(18, 18).TextColor(t.TextMuted)
						ui.Column(c).Gap(2).Children(func() {
							ui.Text(c, "Forgot PIN?").FontSize(13).Bold()
							ui.Text(c, "Starts a 24-hour unlock timer").FontSize(12).TextColor(t.TextMuted)
						})
						ui.Spacer(c)
						if ui.Button(c, "Start 24h Timer").Clicked() {
							next := a.cfg
							config.StartEmergencyUnlock(&next, now)
							if err := config.Save(a.cfgPath, next); err == nil {
								a.cfg = next
								if a.enforcer != nil {
									a.enforcer.SetConfig(next)
								}
								a.statusMsg = "24-hour emergency timer started."
							}
						}
					})
				} else if config.EmergencyUnlockReady(a.cfg, now) {
					ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, svgShield).Size(18, 18).TextColor(t.Accent)
						ui.Column(c).Gap(2).Children(func() {
							ui.Text(c, "Emergency Unlock Ready").FontSize(13).Bold()
							ui.Text(c, "Reset your PIN or uninstall now").FontSize(12).TextColor(t.TextMuted)
						})
						ui.Spacer(c)
						ui.Row(c).Gap(8).Children(func() {
							if ui.PrimaryButton(c, "Reset PIN").Clicked() {
								a.openMainMode(modeChangePIN, pinActionNone)
							}
							if dangerButton(c, "Uninstall").Clicked() {
								a.mode = modeConfirmUninstall
							}
						})
					})
				} else {
					rem := config.EmergencyUnlockRemaining(a.cfg, now)
					hours := int(rem.Hours())
					mins := int(rem.Minutes()) % 60
					ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, svgShield).Size(18, 18).TextColor(t.Warning)
						ui.Column(c).Gap(2).Children(func() {
							ui.Text(c, "Emergency Unlock").FontSize(13).Bold()
							ui.Text(c, fmt.Sprintf("Ready in %dh %02dm", hours, mins)).FontSize(12).TextColor(t.TextMuted)
						})
						ui.Spacer(c)
						if ui.Button(c, "Cancel").Clicked() {
							a.requirePIN(pinActionCancelEmergency)
						}
					})
				}
			})

			// Footer actions
			ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
				if ui.Button(c, "Quit Loki").Clicked() {
					a.requirePIN(pinActionQuit)
				}
				if dangerButton(c, "Uninstall").Clicked() {
					a.requirePIN(pinActionUninstall)
				}
			})
		})
	})
}

func dangerButton(c *ui.Context, label string) ui.Element {
	t := c.Theme()
	return ui.PrimaryButton(c, label).Background(t.Danger).Border(1, t.Danger).TextColor(t.AccentText)
}

func (a *lokiApp) viewConfirmUninstall(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Center().Gap(14).Padding(24).Children(func() {
		ui.Icon(c, svgShield).Size(24, 24).TextColor(t.Danger)
		ui.Text(c, "Uninstall Loki?").FontSize(18).Bold()
		ui.Text(c, "This removes Loki, its login agent, and all saved settings.").FontSize(13).TextColor(t.TextMuted)
		ui.Row(c).Gap(10).Children(func() {
			if ui.Button(c, "Cancel").Clicked() {
				a.mode = modeSettings
			}
			if dangerButton(c, "Uninstall").Clicked() {
				a.performUninstall()
			}
		})
	})
}

func (a *lokiApp) viewPINGate(c *ui.Context) {
	t := c.Theme()
	p := currentPalette(c)
	iconColor := p.iconAccent
	if a.pendingAction == pinActionUninstall {
		iconColor = t.Danger
	}
	ui.Column(c).Fill().Center().Gap(14).Padding(24).Children(func() {
		ui.Icon(c, svgLock).Size(24, 24).TextColor(iconColor)
		ui.Text(c, "Enter Partner PIN").FontSize(18).Bold()
		ui.Text(c, a.pinActionDescription()).FontSize(13).TextColor(t.TextMuted)
		if a.pendingAction == pinActionPause {
			if a.pauseDuration == 0 {
				a.pauseDuration = 15 * time.Minute
			}
			ui.Row(c).Gap(8).Children(func() {
				durations := []struct {
					label string
					dur   time.Duration
				}{
					{"15 min", 15 * time.Minute},
					{"30 min", 30 * time.Minute},
					{"1 hour", time.Hour},
				}
				for _, opt := range durations {
					var clicked bool
					if a.pauseDuration == opt.dur {
						clicked = ui.PrimaryButton(c, opt.label).Clicked()
					} else {
						clicked = ui.Button(c, opt.label).Clicked()
					}
					if clicked {
						a.pauseDuration = opt.dur
					}
				}
			})
		}
		ui.TextInput(c, &a.pinInput).Password().Label("PIN").Placeholder("••••").Width(220).OnSubmit(func() {
			a.submitPINGate()
		})
		if a.pinError != "" {
			ui.Text(c, a.pinError).FontSize(12).TextColor(t.Danger)
		}
		ui.Row(c).Gap(10).Children(func() {
			if ui.Button(c, "Cancel").Clicked() {
				a.pinInput = ""
				a.pinError = ""
				a.pendingAction = pinActionNone
				a.mode = modeSettings
			}
			confirmClicked := false
			switch a.pendingAction {
			case pinActionUninstall:
				confirmClicked = dangerButton(c, "Uninstall").Clicked()
			case pinActionPause:
				confirmClicked = ui.PrimaryButton(c, "Pause").Clicked()
			default:
				confirmClicked = ui.PrimaryButton(c, "Confirm").Clicked()
			}
			if confirmClicked {
				a.submitPINGate()
			}
		})
	})
}

func (a *lokiApp) pinActionDescription() string {
	switch a.pendingAction {
	case pinActionEditSchedule:
		return "Edit curfew schedule"
	case pinActionPause:
		return "Choose a duration and enter the partner PIN"
	case pinActionUnlockTonight:
		return "Unlock for tonight"
	case pinActionChangePIN:
		return "Change partner PIN"
	case pinActionCancelEmergency:
		return "Cancel 24h emergency timer"
	case pinActionQuit:
		return "Quit Loki"
	case pinActionUninstall:
		return "Removes Loki, its login agent, and saved settings."
	default:
		return "Enter PIN to continue"
	}
}

func isPaused(cfg config.Config, now time.Time) bool {
	return !cfg.Enabled || (!cfg.PausedUntil.IsZero() && now.Before(cfg.PausedUntil))
}

func (a *lokiApp) resumeCurfew() {
	var next config.Config
	if a.enforcer != nil {
		next = a.enforcer.ResumeNow()
	} else {
		next = a.cfg
		next.Enabled = true
		next.PausedUntil = time.Time{}
	}
	_ = config.Save(a.cfgPath, next)
	a.cfg = next

	st := schedule.Evaluate(next, time.Now())
	if st.InCurfew {
		if a.mainWin != nil {
			a.mainWin.Hide()
		}
		if a.enforcer != nil {
			a.enforcer.Tick()
		}
	} else {
		a.statusMsg = "Curfew resumed."
	}
	a.refreshTrayMenu()
}

func hasActiveOverride(cfg config.Config, now time.Time) bool {
	return !cfg.OverrideUntil.IsZero() && now.Before(cfg.OverrideUntil)
}

func (a *lokiApp) relockTonight() {
	var next config.Config
	if a.enforcer != nil {
		next = a.enforcer.ClearOverride()
	} else {
		next = a.cfg
		next.OverrideUntil = time.Time{}
	}
	_ = config.Save(a.cfgPath, next)
	a.cfg = next

	st := schedule.Evaluate(next, time.Now())
	if st.InCurfew {
		if a.mainWin != nil {
			a.mainWin.Hide()
		}
		if a.enforcer != nil {
			a.enforcer.Tick()
		}
	} else {
		a.statusMsg = "Tonight's unlock cancelled."
	}
	a.refreshTrayMenu()
}

func (a *lokiApp) submitPINGate() {
	if !config.VerifyPIN(a.cfg, a.pinInput) {
		a.pinError = "Incorrect PIN."
		a.pinInput = ""
		return
	}
	a.pinInput = ""
	a.pinError = ""
	action := a.pendingAction
	a.pendingAction = pinActionNone

	switch action {
	case pinActionEditSchedule:
		a.syncFormFromConfig()
		a.mode = modeEditSchedule
	case pinActionPause:
		dur := a.pauseDuration
		if dur <= 0 {
			dur = 15 * time.Minute
		}
		var next config.Config
		if a.enforcer != nil {
			next = a.enforcer.PauseFor(dur)
		} else {
			next = a.cfg
			next.Enabled = true
			next.PausedUntil = time.Now().Add(dur)
		}
		_ = config.Save(a.cfgPath, next)
		a.cfg = next
		a.mode = modeSettings
		a.statusMsg = fmt.Sprintf("Paused until %s.", next.PausedUntil.Format("15:04"))
		a.refreshTrayMenu()
	case pinActionUnlockTonight:
		now := time.Now()
		st := schedule.Evaluate(a.cfg, now)
		until := st.WindowEnd
		if until.IsZero() {
			if !st.NextLock.IsZero() {
				dur := a.cfg.EndMinute - a.cfg.StartMinute
				if dur <= 0 {
					dur += 1440
				}
				until = st.NextLock.Add(time.Duration(dur) * time.Minute)
			} else {
				until = now.Add(8 * time.Hour)
			}
		}
		var next config.Config
		if a.enforcer != nil {
			next = a.enforcer.GrantOverride(until)
		} else {
			next = a.cfg
			next.OverrideUntil = until
		}
		_ = config.Save(a.cfgPath, next)
		a.cfg = next
		a.mode = modeSettings
		a.statusMsg = fmt.Sprintf("Unlocked until %s.", until.Format("15:04"))
		a.refreshTrayMenu()
	case pinActionChangePIN:
		a.newPIN = ""
		a.confirmPIN = ""
		a.formError = ""
		a.mode = modeChangePIN
	case pinActionCancelEmergency:
		next := a.cfg
		config.CancelEmergencyUnlock(&next)
		_ = config.Save(a.cfgPath, next)
		a.cfg = next
		if a.enforcer != nil {
			a.enforcer.SetConfig(next)
		}
		a.mode = modeSettings
		a.statusMsg = "Emergency countdown cancelled."
	case pinActionQuit:
		a.quitNow()
	case pinActionUninstall:
		a.performUninstall()
	default:
		a.mode = modeSettings
	}
}

func (a *lokiApp) viewChangePIN(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Center().Gap(14).Padding(24).Children(func() {
		ui.Text(c, "Set New Partner PIN").FontSize(20).Bold()
		ui.TextInput(c, &a.newPIN).Password().Label("New PIN").Placeholder("••••").Width(220)
		ui.TextInput(c, &a.confirmPIN).Password().Label("Confirm PIN").Placeholder("••••").Width(220).OnSubmit(func() {
			a.submitChangePIN()
		})
		if a.formError != "" {
			ui.Text(c, a.formError).TextColor(t.Danger)
		}
		ui.Row(c).Gap(10).Children(func() {
			if ui.PrimaryButton(c, "Update PIN").Clicked() {
				a.submitChangePIN()
			}
			if ui.Button(c, "Cancel").Clicked() {
				a.newPIN = ""
				a.confirmPIN = ""
				a.formError = ""
				a.mode = modeSettings
			}
		})
	})
}

func (a *lokiApp) submitChangePIN() {
	if a.newPIN != a.confirmPIN {
		a.formError = "PINs do not match."
		return
	}
	next := a.cfg
	if err := config.SetPIN(&next, a.newPIN); err != nil {
		a.formError = err.Error()
		return
	}
	config.CancelEmergencyUnlock(&next)
	if err := config.Save(a.cfgPath, next); err != nil {
		a.formError = fmt.Sprintf("Failed to save: %v", err)
		return
	}
	a.cfg = next
	if a.enforcer != nil {
		a.enforcer.SetConfig(next)
	}
	a.newPIN = ""
	a.confirmPIN = ""
	a.formError = ""
	a.mode = modeSettings
	a.statusMsg = "PIN updated."
}

func (a *lokiApp) promptView(c *ui.Context) {
	t, _ := applyLokiTheme(c)
	endStr := "morning"
	if !a.promptWindowEnd.IsZero() {
		endStr = a.promptWindowEnd.Format("15:04")
	}
	ui.Column(c).Fill().Center().Gap(12).Padding(20).Children(func() {
		ui.Icon(c, svgLock).Size(24, 24).TextColor(t.Danger)
		ui.Text(c, "Curfew Active").FontSize(18).Bold()
		ui.Text(c, fmt.Sprintf("Locking screen in %ds...", a.promptSeconds)).TextColor(t.Danger).Bold()
		ui.TextInput(c, &a.promptPIN).Password().Placeholder("Enter PIN to unlock").Width(220).OnSubmit(func() {
			a.submitCurfewPromptPIN()
		})
		if a.promptError != "" {
			ui.Text(c, a.promptError).TextColor(t.Danger)
		}
		ui.Row(c).Gap(10).Children(func() {
			if ui.PrimaryButton(c, fmt.Sprintf("Unlock Until %s", endStr)).Clicked() {
				a.submitCurfewPromptPIN()
			}
			if ui.Button(c, "Lock Now").Clicked() {
				if a.enforcer != nil {
					a.enforcer.PromptDismissed()
				}
			}
		})
	})
}

func (a *lokiApp) submitCurfewPromptPIN() {
	if !config.VerifyPIN(a.cfg, a.promptPIN) {
		a.promptError = "Incorrect PIN."
		a.promptPIN = ""
		return
	}
	a.promptPIN = ""
	a.promptError = ""
	until := a.promptWindowEnd
	if until.IsZero() {
		until = time.Now().Add(8 * time.Hour)
	}
	if a.enforcer != nil {
		next := a.enforcer.GrantOverride(until)
		_ = config.Save(a.cfgPath, next)
		a.cfg = next
	}
	a.refreshTrayMenu()
}

func (a *lokiApp) performUninstall() {
	plistPath, _ := macos.PlistPath()
	var appBundle string
	if execPath, err := os.Executable(); err == nil {
		appBundle, _ = macos.AppBundlePath(execPath)
	}
	_ = macos.ScheduleCleanUninstall(a.cfgDir, plistPath, appBundle)
	a.quitAuthorized = true
	os.Exit(0)
}
