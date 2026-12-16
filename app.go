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
)

type pinAction int

const (
	pinActionNone pinAction = iota
	pinActionEditSchedule
	pinActionToggleEnabled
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
		cfgPath: cfgPath,
		cfgDir:  cfgDir,
		cfg:     cfg,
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
	switch a.mode {
	case modeSetup:
		a.viewSetupOrEdit(c, true)
	case modeEditSchedule:
		a.viewSetupOrEdit(c, false)
	case modeChangePIN:
		a.viewChangePIN(c)
	case modePINGate:
		a.viewPINGate(c)
	default:
		a.viewSettings(c)
	}
}

func (a *lokiApp) viewSetupOrEdit(c *ui.Context, isSetup bool) {
	t := c.Theme()
	title := "Edit Curfew Schedule"
	subtitle := "Changes take effect immediately."
	if isSetup {
		title = "Welcome to Loki"
		subtitle = "Set your curfew hours and a partner PIN to protect them."
	}

	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Gap(14).Padding(24).Children(func() {
			ui.Text(c, title).FontSize(22).Bold()
			ui.Text(c, subtitle).TextColor(t.TextMuted)

			ui.Row(c).Gap(12).Children(func() {
				ui.TextInput(c, &a.startInput).Label("Lock at (HH:MM)").Placeholder("22:00").Width(140)
				ui.TextInput(c, &a.endInput).Label("Unlock at (HH:MM)").Placeholder("06:00").Width(140)
				ui.TextInput(c, &a.warnInput).Label("Warn (min)").Placeholder("5").Width(100)
			})

			ui.Text(c, "Active evenings").Bold()
			ui.Row(c).Gap(8).Children(func() {
				for i := 0; i < 7; i++ {
					idx := i
					ui.Checkbox(c, &a.days[idx], dayLabels[idx])
				}
			})

			if isSetup {
				ui.Divider(c)
				ui.Text(c, "Partner PIN (min 4 characters)").Bold()
				ui.Row(c).Gap(12).Children(func() {
					ui.TextInput(c, &a.newPIN).Password().Label("PIN").Placeholder("••••").Width(180)
					ui.TextInput(c, &a.confirmPIN).Password().Label("Confirm PIN").Placeholder("••••").Width(180)
				})
			}

			if a.formError != "" {
				ui.Text(c, a.formError).TextColor(t.Danger)
			}

			ui.Row(c).Gap(10).Children(func() {
				btnLabel := "Save Schedule"
				if isSetup {
					btnLabel = "Save & Activate Curfew"
				}
				if ui.PrimaryButton(c, btnLabel).Clicked() {
					a.submitSetupOrEdit(isSetup)
				}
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

func (a *lokiApp) viewSettings(c *ui.Context) {
	t := c.Theme()
	now := time.Now()
	st := schedule.Evaluate(a.cfg, now)

	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Gap(14).Padding(24).Children(func() {
			ui.Text(c, "Loki Curfew").FontSize(22).Bold()

			stateLabel := "Enabled"
			if !a.cfg.Enabled {
				stateLabel = "Paused"
			}
			ui.Text(c, fmt.Sprintf("Status: %s — %s", stateLabel, st.Summary)).Bold()
			ui.Text(c, fmt.Sprintf("Schedule: %s to %s (%d min warning)",
				schedule.FormatHHMM(a.cfg.StartMinute),
				schedule.FormatHHMM(a.cfg.EndMinute),
				a.cfg.WarnMinutes)).TextColor(t.TextMuted)

			if a.statusMsg != "" {
				ui.Text(c, a.statusMsg).TextColor(t.Accent)
			}

			ui.Divider(c)
			ui.Text(c, "PIN-Protected Controls").Bold()
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, "Edit Schedule (PIN)").Clicked() {
					a.requirePIN(pinActionEditSchedule)
				}
				toggleLabel := "Pause Curfew (PIN)"
				if !a.cfg.Enabled {
					toggleLabel = "Enable Curfew (PIN)"
				}
				if ui.Button(c, toggleLabel).Clicked() {
					a.requirePIN(pinActionToggleEnabled)
				}
			})
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, "Unlock for Tonight (PIN)").Clicked() {
					a.requirePIN(pinActionUnlockTonight)
				}
				if ui.Button(c, "Change PIN").Clicked() {
					a.requirePIN(pinActionChangePIN)
				}
			})

			ui.Divider(c)
			ui.Text(c, "Forgot PIN? (24-Hour Emergency Escape Hatch)").Bold()
			if a.cfg.EmergencyUnlockAt.IsZero() {
				ui.Text(c, "Starts a 24-hour countdown to reset your PIN or uninstall without the current PIN. Does not bypass tonight's curfew.").TextColor(t.TextMuted)
				if ui.Button(c, "Start 24h Emergency Unlock").Clicked() {
					next := a.cfg
					config.StartEmergencyUnlock(&next, now)
					if err := config.Save(a.cfgPath, next); err == nil {
						a.cfg = next
						if a.enforcer != nil {
							a.enforcer.SetConfig(next)
						}
						a.statusMsg = "24-hour emergency countdown started."
					}
				}
			} else if config.EmergencyUnlockReady(a.cfg, now) {
				ui.Text(c, "Emergency unlock is ready. You can now reset your PIN or uninstall Loki.").TextColor(t.Accent)
				ui.Row(c).Gap(8).Children(func() {
					if ui.PrimaryButton(c, "Emergency Reset PIN").Clicked() {
						a.openMainMode(modeChangePIN, pinActionNone)
					}
					if ui.Button(c, "Emergency Uninstall").Clicked() {
						a.performUninstall()
					}
				})
			} else {
				rem := config.EmergencyUnlockRemaining(a.cfg, now)
				hours := int(rem.Hours())
				mins := int(rem.Minutes()) % 60
				ui.Text(c, fmt.Sprintf("Emergency unlock ready in %dh %02dm.", hours, mins)).TextColor(t.TextMuted)
				if ui.Button(c, "Cancel Countdown (PIN)").Clicked() {
					a.requirePIN(pinActionCancelEmergency)
				}
			}

			ui.Divider(c)
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, "Quit (PIN)").Clicked() {
					a.requirePIN(pinActionQuit)
				}
				if ui.Button(c, "Uninstall (PIN)").Clicked() {
					a.requirePIN(pinActionUninstall)
				}
			})
		})
	})
}

func (a *lokiApp) viewPINGate(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Center().Gap(14).Padding(24).Children(func() {
		ui.Text(c, "Enter Partner PIN").FontSize(20).Bold()
		ui.Text(c, a.pinActionDescription()).TextColor(t.TextMuted)
		ui.TextInput(c, &a.pinInput).Password().Placeholder("••••").Width(220).OnSubmit(func() {
			a.submitPINGate()
		})
		if a.pinError != "" {
			ui.Text(c, a.pinError).TextColor(t.Danger)
		}
		ui.Row(c).Gap(10).Children(func() {
			if ui.PrimaryButton(c, "Confirm").Clicked() {
				a.submitPINGate()
			}
			if ui.Button(c, "Cancel").Clicked() {
				a.pinInput = ""
				a.pinError = ""
				a.pendingAction = pinActionNone
				a.mode = modeSettings
			}
		})
	})
}

func (a *lokiApp) pinActionDescription() string {
	switch a.pendingAction {
	case pinActionEditSchedule:
		return "Authorize editing the curfew schedule."
	case pinActionToggleEnabled:
		if a.cfg.Enabled {
			return "Authorize pausing curfew enforcement."
		}
		return "Authorize enabling curfew enforcement."
	case pinActionUnlockTonight:
		return "Authorize unlocking for the rest of this curfew window."
	case pinActionChangePIN:
		return "Authorize changing the partner PIN."
	case pinActionCancelEmergency:
		return "Authorize cancelling the 24-hour emergency countdown."
	case pinActionQuit:
		return "Authorize quitting Loki."
	case pinActionUninstall:
		return "Authorize uninstalling Loki and removing its LaunchAgent."
	default:
		return "Enter PIN to continue."
	}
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
	case pinActionToggleEnabled:
		next := a.cfg
		next.Enabled = !next.Enabled
		if err := config.Save(a.cfgPath, next); err == nil {
			a.cfg = next
			if a.enforcer != nil {
				a.enforcer.SetConfig(next)
			}
		}
		a.mode = modeSettings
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
	t := c.Theme()
	endStr := "morning"
	if !a.promptWindowEnd.IsZero() {
		endStr = a.promptWindowEnd.Format("15:04")
	}
	ui.Column(c).Fill().Center().Gap(12).Padding(20).Children(func() {
		ui.Text(c, "Loki Curfew Active").FontSize(20).Bold()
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
