package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"loki/internal/blocker"
	"loki/internal/config"
	"loki/internal/enforcer"
	"loki/internal/macos"
	"loki/internal/schedule"
	"loki/internal/totp"
)

type screenMode int

const (
	modeSetup screenMode = iota
	modeSettings
	modeEditSchedule
	modeChangePIN
	modeSetupTOTP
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
	pinActionSetupTOTP
	pinActionRemoveTOTP
	pinActionCancelEmergency
	pinActionPauseSites
	pinActionDisablePreset
	pinActionRemoveDomain
	pinActionDisableBlocker
	pinActionQuit
	pinActionUninstall
)

func actionAllowsOTP(action pinAction) bool {
	switch action {
	case pinActionPause, pinActionUnlockTonight, pinActionPauseSites:
		return true
	default:
		return false
	}
}

type lokiApp struct {
	cfgPath   string
	cfgDir    string
	cfg       config.Config
	enforcer  *enforcer.Enforcer
	mainWin   *mygo.Window
	promptWin *mygo.Window
	tray      *mygo.Tray

	mode          screenMode
	activeTab     int
	pendingAction pinAction
	hideAfterPIN  bool
	pauseDuration time.Duration
	pinInput      string
	pinError      string

	// Websites tab state & hooks
	domainInput        string
	domainError        string
	pendingPresetID    string
	pendingDomain      string
	blockerBusy        bool
	blockerError       string
	isBlockerInstalled func() bool
	installBlocker     func() error
	uninstallBlocker   func() error

	// Setup / Edit form fields
	startInput string
	endInput   string
	warnInput  string
	days       [7]bool
	newPIN     string
	confirmPIN string
	formError  string

	// Curfew active prompt fields
	promptPIN       string
	promptError     string
	promptWindowEnd time.Time
	promptSeconds   int
	promptDuration  time.Duration
	quitAuthorized  bool

	// OTP Code setup fields
	totpSetupSecret string
	totpSetupQR     ui.ImageSource
	totpVerifyCode  string
	totpError       string
	totpCopied      bool
	totpShowKey     bool
	copyClipboard   func(string)
}

var dayLabels = [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

func newLokiApp(cfgPath, cfgDir string, cfg config.Config) *lokiApp {
	a := &lokiApp{
		cfgPath:            cfgPath,
		cfgDir:             cfgDir,
		cfg:                cfg,
		pauseDuration:      15 * time.Minute,
		promptDuration:     15 * time.Minute,
		isBlockerInstalled: macos.IsBlockerDaemonInstalled,
		uninstallBlocker:   macos.UninstallBlockerDaemon,
		copyClipboard: func(s string) {
			mygo.Clipboard.WriteText(s)
		},
	}
	a.installBlocker = func() error {
		execPath, err := os.Executable()
		if err != nil {
			return err
		}
		return macos.InstallBlockerDaemon(execPath, blocker.StatePath(a.cfgDir))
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
	a.hideAfterPIN = false
	a.pinInput = ""
	a.pinError = ""
	a.formError = ""
	a.blockerError = ""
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
	if action == pinActionPause || action == pinActionPauseSites {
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
		a.promptDuration = 15 * time.Minute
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
	case modeSetupTOTP:
		a.viewSetupTOTP(c)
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
		subtitle = "Set your curfew hours and a PIN."
	}

	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(560).Gap(16).Padding(20).Children(func() {
				ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				if src := appIconSource(); src != nil {
					ui.Image(c, src).Size(40, 40).Shrink(0)
				}
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, title).FontSize(20).Bold()
					ui.Text(c, subtitle).FontSize(12).TextColor(t.TextMuted)
				})
			})

			ui.Column(c).FillWidth().Gap(12).Background(t.Surface).Border(1, t.Border).Radius(12).Padding(16).Children(func() {
				ui.Row(c).FillWidth().Gap(12).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
						ui.Text(c, "Lock at (HH:MM)").FontSize(12).Bold().TextColor(t.TextMuted)
						ui.TextInput(c, &a.startInput).Label("Lock at input").Placeholder("22:00").FillWidth()
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
						ui.Text(c, "Unlock at (HH:MM)").FontSize(12).Bold().TextColor(t.TextMuted)
						ui.TextInput(c, &a.endInput).Label("Unlock at input").Placeholder("06:00").FillWidth()
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
						ui.Text(c, "Warn before (min)").FontSize(12).Bold().TextColor(t.TextMuted)
						ui.TextInput(c, &a.warnInput).Label("Warn input").Placeholder("5").FillWidth()
					})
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
					ui.Text(c, "Set a PIN").FontSize(13).Bold()
					ui.Text(c, "Minimum 4 characters. Required for all changes.").FontSize(12).TextColor(t.TextMuted)
					ui.Row(c).FillWidth().Gap(12).Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
							ui.Text(c, "PIN").FontSize(12).Bold().TextColor(t.TextMuted)
							ui.TextInput(c, &a.newPIN).Password().Label("PIN input").Placeholder("••••").FillWidth()
						})
						ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
							ui.Text(c, "Confirm PIN").FontSize(12).Bold().TextColor(t.TextMuted)
							ui.TextInput(c, &a.confirmPIN).Password().Label("Confirm PIN input").Placeholder("••••").FillWidth()
						})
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

func tabPillSwitcher(c *ui.Context, selected *int, labels ...string) {
	t := c.Theme()
	ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
		parts := ui.SegmentedBase(c, selected, len(labels))
		parts.Track.Padding(4).Gap(4).Radius(999).Background(t.Surface).Border(1, t.Border).Children(func() {
			for i, label := range labels {
				idx := i
				lbl := label
				seg := parts.Segment(idx).Center().MinWidth(124).PaddingX(24).PaddingY(9).Radius(999).Cursor(ui.CursorPointer)
				if idx == *selected {
					seg.Background(t.Accent)
					seg.Children(func() {
						ui.Text(c, lbl).FontSize(14).Bold().TextColor(t.AccentText)
					})
				} else {
					seg.Children(func() {
						ui.Text(c, lbl).FontSize(14).TextColor(t.TextMuted)
					})
				}
			}
		})
	})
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
		ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(560).Gap(16).Padding(20).Children(func() {
				tabPillSwitcher(c, &a.activeTab, "Curfew", "Websites")

			if a.activeTab == 1 {
				a.viewWebsitesTab(c, now)
			} else {
				// Hero status card
				ui.Column(c).FillWidth().MinHeight(92).Justify(ui.Center).Gap(8).Background(t.Surface).Border(1, t.Border).Radius(12).Padding(16).Children(func() {
					ui.Row(c).FillWidth().Gap(14).AlignItems(ui.Center).Children(func() {
						if src := appIconSource(); src != nil {
							ui.Image(c, src).Size(44, 44).Shrink(0)
						}
						ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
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
					} else if actionCard(c, svgMoon, "Skip Curfew", fmt.Sprintf("Until %s", schedule.FormatHHMM(a.cfg.EndMinute))) {
						a.requirePIN(pinActionUnlockTonight)
					}

					if actionCard(c, svgKey, "Change PIN", "Update your PIN") {
						a.requirePIN(pinActionChangePIN)
					}
				})

				// OTP Code section
				ui.Text(c, "OTP Code").FontSize(12).Bold().TextColor(t.TextMuted)
				ui.Column(c).FillWidth().Gap(10).Background(t.Surface).Border(1, t.Border).Radius(12).Padding(14).Children(func() {
					if !config.HasTOTP(a.cfg) {
						ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, svgQR).Size(18, 18).TextColor(t.TextMuted)
							ui.Column(c).Gap(2).Children(func() {
								ui.Text(c, "Authenticator App").FontSize(13).Bold()
								ui.Text(c, "Use 6-digit OTP codes for temporary pauses").FontSize(12).TextColor(t.TextMuted)
							})
							ui.Spacer(c)
							if ui.Button(c, "Set Up").Clicked() {
								a.requirePIN(pinActionSetupTOTP)
							}
						})
					} else {
						ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, svgQR).Size(18, 18).TextColor(p.iconAccent)
							ui.Column(c).Gap(2).Children(func() {
								ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
									ui.Text(c, "Authenticator App").FontSize(13).Bold()
									ui.Text(c, "● Enabled").FontSize(12).Bold().TextColor(p.statusActive)
								})
								ui.Text(c, "Works for pauses and skipping curfew").FontSize(12).TextColor(t.TextMuted)
							})
							ui.Spacer(c)
							if ui.Button(c, "Remove").Clicked() {
								a.requirePIN(pinActionRemoveTOTP)
							}
						})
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
			}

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
	})
}

func (a *lokiApp) viewWebsitesTab(c *ui.Context, now time.Time) {
	t := c.Theme()
	p := currentPalette(c)
	installed := a.isBlockerInstalled != nil && a.isBlockerInstalled()
	siteCount := len(a.cfg.BlockedPresets) + len(a.cfg.BlockedDomains)
	paused := isSitesPaused(a.cfg, now)

	badgeText := "○ Not enabled"
	badgeColor := t.TextMuted
	if installed {
		switch {
		case paused:
			badgeText = "○ Paused"
			badgeColor = p.statusPaused
		case siteCount > 0:
			badgeText = "● Active"
			badgeColor = p.statusActive
		default:
			badgeText = "○ Idle"
			badgeColor = t.TextMuted
		}
	}

	// Hero status card
	ui.Column(c).FillWidth().MinHeight(92).Justify(ui.Center).Gap(8).Background(t.Surface).Border(1, t.Border).Radius(12).Padding(16).Children(func() {
		ui.Row(c).FillWidth().Gap(14).AlignItems(ui.Center).Children(func() {
			if src := appIconSource(); src != nil {
				ui.Image(c, src).Size(44, 44).Shrink(0)
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "Bloki").FontSize(18).Bold()
					ui.Text(c, badgeText).FontSize(12).Bold().TextColor(badgeColor)
				})
				switch {
				case !installed:
					ui.Text(c, "Block distracting websites across your Mac").FontSize(13).TextColor(t.TextMuted)
					ui.Text(c, "Requires your Mac password once to enable").FontSize(12).TextColor(t.TextMuted)
				case paused:
					rem := time.Until(a.cfg.SitesPausedUntil)
					mins := int(rem.Minutes()) + 1
					if mins < 1 {
						mins = 1
					}
					ui.Text(c, fmt.Sprintf("Paused until %s (%dm left)", a.cfg.SitesPausedUntil.Format("15:04"), mins)).FontSize(13).TextColor(t.TextMuted)
					ui.Text(c, "PIN required to unblock").FontSize(12).TextColor(t.TextMuted)
				case siteCount > 0:
					ui.Text(c, fmt.Sprintf("Blocking %d %s", siteCount, pluralize(siteCount, "site", "sites"))).FontSize(13).TextColor(t.TextMuted)
					ui.Text(c, "PIN required to unblock").FontSize(12).TextColor(t.TextMuted)
				default:
					ui.Text(c, "No sites blocked yet").FontSize(13).TextColor(t.TextMuted)
					ui.Text(c, "PIN required to unblock").FontSize(12).TextColor(t.TextMuted)
				}
			})
			if !installed {
				btnLabel := "Enable"
				if a.blockerBusy {
					btnLabel = "Installing..."
				}
				btn := ui.PrimaryButton(c, btnLabel).Shrink(0)
				if a.blockerBusy {
					btn.Disabled(true)
				}
				if btn.Clicked() && !a.blockerBusy {
					a.startEnableBlocker()
				}
			} else {
				ui.Row(c).Gap(6).Shrink(0).AlignItems(ui.Center).Children(func() {
					if a.blockerBusy {
						ui.Button(c, "Disabling...").Disabled(true)
					} else {
						if paused {
							if ui.PrimaryButton(c, "Resume Now").Clicked() {
								a.resumeSites()
							}
						} else if siteCount > 0 {
							if ui.Button(c, "Pause...").Clicked() {
								a.requirePIN(pinActionPauseSites)
							}
						}
						if ui.Button(c, "Disable").Clicked() {
							a.requirePIN(pinActionDisableBlocker)
						}
					}
				})
			}
		})
		if a.blockerError != "" {
			ui.Text(c, a.blockerError).FontSize(12).TextColor(t.Danger)
		}
	})

	// Popular Sites presets
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "Popular Sites").FontSize(12).Bold().TextColor(t.TextMuted)
		ui.Icon(c, svgLock).Size(12, 12).TextColor(t.TextMuted)
	})
	ui.Grid(c).Columns(2).Gap(8).Children(func() {
		for _, preset := range blocker.Presets {
			pr := preset
			wasOn := hasPreset(a.cfg, pr.ID)
			on := wasOn
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Background(t.Surface).Border(1, t.Border).Radius(10).Padding(10).Children(func() {
				ui.Text(c, pr.Name).FontSize(13)
				ui.Spacer(c)
				ui.Switch(c, &on).Label("Toggle " + pr.Name)
			})
			if on != wasOn {
				if on {
					a.enablePreset(pr.ID)
				} else {
					a.pendingPresetID = pr.ID
					a.requirePIN(pinActionDisablePreset)
				}
			}
		}
	})

	// Custom Domains
	ui.Text(c, "Custom Domains").FontSize(12).Bold().TextColor(t.TextMuted)
	ui.Column(c).FillWidth().Gap(10).Background(t.Surface).Border(1, t.Border).Radius(12).Padding(14).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c, &a.domainInput).Label("Domain").Placeholder("example.com").FillWidth().OnSubmit(func() {
				a.addCustomDomain()
			})
			if ui.PrimaryButton(c, "Add").Clicked() {
				a.addCustomDomain()
			}
		})
		if a.domainError != "" {
			ui.Text(c, a.domainError).FontSize(12).TextColor(t.Danger)
		}
		if len(a.cfg.BlockedDomains) == 0 {
			ui.Text(c, "No custom domains added yet.").FontSize(12).TextColor(t.TextMuted)
		} else {
			for _, dom := range a.cfg.BlockedDomains {
				d := dom
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, d).FontSize(13)
					ui.Spacer(c)
					if ui.Button(c, "Remove").Label("Remove " + d).Clicked() {
						a.pendingDomain = d
						a.requirePIN(pinActionRemoveDomain)
					}
				})
			}
		}
	})
}

func pluralize(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}

func hasBlockedSites(cfg config.Config) bool {
	return len(cfg.BlockedPresets) > 0 || len(cfg.BlockedDomains) > 0
}

func isSitesPaused(cfg config.Config, now time.Time) bool {
	return !cfg.SitesPausedUntil.IsZero() && now.Before(cfg.SitesPausedUntil)
}

func hasPreset(cfg config.Config, id string) bool {
	for _, p := range cfg.BlockedPresets {
		if p == id {
			return true
		}
	}
	return false
}

func (a *lokiApp) saveAndSyncSites(next config.Config) {
	if err := config.Save(a.cfgPath, next); err != nil {
		a.blockerError = fmt.Sprintf("Failed to save: %v", err)
		return
	}
	a.cfg = next
	if a.enforcer != nil {
		a.enforcer.SetConfig(next)
	}
	a.syncBlocklist()
	a.refreshTrayMenu()
}

func (a *lokiApp) syncBlocklist() {
	if a.cfgDir == "" {
		return
	}
	hosts := blocker.ResolveHosts(a.cfg.BlockedPresets, a.cfg.BlockedDomains)
	_ = blocker.SaveState(blocker.StatePath(a.cfgDir), blocker.DesiredState{
		Hosts:       hosts,
		PausedUntil: a.cfg.SitesPausedUntil,
	})
}

func (a *lokiApp) enablePreset(id string) {
	if hasPreset(a.cfg, id) {
		return
	}
	next := a.cfg
	next.BlockedPresets = append(append([]string(nil), a.cfg.BlockedPresets...), id)
	a.blockerError = ""
	a.saveAndSyncSites(next)
}

func (a *lokiApp) disablePreset(id string) {
	next := a.cfg
	filtered := make([]string, 0, len(a.cfg.BlockedPresets))
	for _, p := range a.cfg.BlockedPresets {
		if p != id {
			filtered = append(filtered, p)
		}
	}
	next.BlockedPresets = filtered
	a.saveAndSyncSites(next)
}

func (a *lokiApp) addCustomDomain() {
	norm, err := blocker.NormalizeDomain(a.domainInput)
	if err != nil {
		a.domainError = err.Error()
		return
	}
	for _, existing := range a.cfg.BlockedDomains {
		if existing == norm {
			a.domainError = "Domain is already blocked."
			return
		}
	}
	a.domainError = ""
	a.domainInput = ""
	next := a.cfg
	next.BlockedDomains = append(append([]string(nil), a.cfg.BlockedDomains...), norm)
	a.blockerError = ""
	a.saveAndSyncSites(next)
}

func (a *lokiApp) removeCustomDomain(domain string) {
	next := a.cfg
	filtered := make([]string, 0, len(a.cfg.BlockedDomains))
	for _, d := range a.cfg.BlockedDomains {
		if d != domain {
			filtered = append(filtered, d)
		}
	}
	next.BlockedDomains = filtered
	a.saveAndSyncSites(next)
}

func (a *lokiApp) resumeSites() {
	next := a.cfg
	next.SitesPausedUntil = time.Time{}
	a.saveAndSyncSites(next)
}

func (a *lokiApp) runBlockerTask(op func() error, onSuccess func()) {
	if op == nil {
		return
	}
	a.blockerBusy = true
	a.blockerError = ""

	run := func() {
		err := op()
		update := func() {
			a.blockerBusy = false
			if err != nil {
				a.blockerError = err.Error()
			} else {
				a.blockerError = ""
				onSuccess()
			}
		}
		if a.mainWin != nil {
			a.mainWin.Update(update)
		} else {
			update()
		}
	}

	if a.mainWin != nil {
		go run()
	} else {
		run()
	}
}

func (a *lokiApp) startEnableBlocker() {
	a.runBlockerTask(a.installBlocker, func() {
		a.syncBlocklist()
		a.refreshTrayMenu()
	})
}

func (a *lokiApp) startDisableBlocker() {
	a.runBlockerTask(a.uninstallBlocker, func() {
		next := a.cfg
		next.SitesPausedUntil = time.Time{}
		_ = config.Save(a.cfgPath, next)
		a.cfg = next
		if a.enforcer != nil {
			a.enforcer.SetConfig(next)
		}
		if a.cfgDir != "" {
			_ = os.Remove(blocker.StatePath(a.cfgDir))
		}
		a.refreshTrayMenu()
	})
}

func dangerButton(c *ui.Context, label string) ui.Element {
	t := c.Theme()
	return ui.PrimaryButton(c, label).Background(t.Danger).Border(1, t.Danger).TextColor(t.AccentText)
}

func (a *lokiApp) viewConfirmUninstall(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Center().Gap(14).Padding(24).Children(func() {
		if src := appIconSource(); src != nil {
			ui.Image(c, src).Size(40, 40).Shrink(0)
		}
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

func (a *lokiApp) canUseOTPForPending() bool {
	return config.HasTOTP(a.cfg) && actionAllowsOTP(a.pendingAction)
}

func (a *lokiApp) viewPINGate(c *ui.Context) {
	t := c.Theme()
	allowOTP := a.canUseOTPForPending()
	heading := "Enter PIN"
	inputLabel := "PIN"
	inputPlaceholder := "••••"
	if allowOTP {
		heading = "Enter PIN or OTP Code"
		inputLabel = "PIN or OTP Code"
		inputPlaceholder = "PIN or 6-digit code"
	}

	ui.Column(c).Fill().Center().Gap(14).Padding(24).Children(func() {
		if src := appIconSource(); src != nil {
			ui.Image(c, src).Size(40, 40).Shrink(0)
		}
		ui.Text(c, heading).FontSize(18).Bold()
		ui.Text(c, a.pinActionDescription()).FontSize(13).TextColor(t.TextMuted)
		if a.pendingAction == pinActionPause || a.pendingAction == pinActionPauseSites {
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
		ui.TextInput(c, &a.pinInput).Password().Label(inputLabel).Placeholder(inputPlaceholder).Width(220).OnSubmit(func() {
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
			case pinActionRemoveTOTP:
				confirmClicked = dangerButton(c, "Remove").Clicked()
			case pinActionDisableBlocker:
				confirmClicked = ui.PrimaryButton(c, "Disable").Clicked()
			case pinActionPause, pinActionPauseSites:
				confirmClicked = ui.PrimaryButton(c, "Pause").Clicked()
			case pinActionUnlockTonight:
				confirmClicked = ui.PrimaryButton(c, "Skip Curfew").Clicked()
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
		return "Choose a duration to pause curfew"
	case pinActionPauseSites:
		return "Choose a duration to pause website blocking"
	case pinActionDisablePreset:
		if p, ok := blocker.FindPreset(a.pendingPresetID); ok {
			return fmt.Sprintf("Unblock %s", p.Name)
		}
		return "Unblock site"
	case pinActionRemoveDomain:
		return fmt.Sprintf("Remove %s from blocklist", a.pendingDomain)
	case pinActionDisableBlocker:
		return "Disable website blocking and remove the system helper"
	case pinActionUnlockTonight:
		return "Skip curfew tonight"
	case pinActionChangePIN:
		return "Change PIN"
	case pinActionSetupTOTP:
		return "Set up OTP Code"
	case pinActionRemoveTOTP:
		return "Remove OTP Code"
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
	}
	a.refreshTrayMenu()
}

func (a *lokiApp) submitPINGate() {
	now := time.Now()
	allowOTP := actionAllowsOTP(a.pendingAction)
	ok, usedOTP := config.VerifyAuth(&a.cfg, a.pinInput, allowOTP, now)
	if !ok {
		if allowOTP && config.HasTOTP(a.cfg) {
			a.pinError = "Incorrect PIN or OTP code."
		} else {
			a.pinError = "Incorrect PIN."
		}
		a.pinInput = ""
		return
	}
	a.pinInput = ""
	a.pinError = ""
	action := a.pendingAction
	a.pendingAction = pinActionNone

	if usedOTP && a.enforcer != nil {
		a.enforcer.SetConfig(a.cfg)
	}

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
			next.PausedUntil = now.Add(dur)
		}
		_ = config.Save(a.cfgPath, next)
		a.cfg = next
		a.mode = modeSettings
		a.refreshTrayMenu()
	case pinActionUnlockTonight:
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
		a.refreshTrayMenu()
	case pinActionChangePIN:
		a.newPIN = ""
		a.confirmPIN = ""
		a.formError = ""
		a.mode = modeChangePIN
	case pinActionSetupTOTP:
		a.beginSetupTOTP()
	case pinActionRemoveTOTP:
		next := a.cfg
		config.ClearTOTP(&next)
		_ = config.Save(a.cfgPath, next)
		a.cfg = next
		if a.enforcer != nil {
			a.enforcer.SetConfig(next)
		}
		a.mode = modeSettings
	case pinActionCancelEmergency:
		next := a.cfg
		config.CancelEmergencyUnlock(&next)
		_ = config.Save(a.cfgPath, next)
		a.cfg = next
		if a.enforcer != nil {
			a.enforcer.SetConfig(next)
		}
		a.mode = modeSettings
	case pinActionPauseSites:
		dur := a.pauseDuration
		if dur <= 0 {
			dur = 15 * time.Minute
		}
		next := a.cfg
		next.SitesPausedUntil = now.Add(dur)
		a.mode = modeSettings
		a.saveAndSyncSites(next)
	case pinActionDisablePreset:
		id := a.pendingPresetID
		a.pendingPresetID = ""
		a.mode = modeSettings
		a.disablePreset(id)
	case pinActionRemoveDomain:
		dom := a.pendingDomain
		a.pendingDomain = ""
		a.mode = modeSettings
		a.removeCustomDomain(dom)
	case pinActionDisableBlocker:
		a.mode = modeSettings
		a.startDisableBlocker()
	case pinActionQuit:
		a.quitNow()
	case pinActionUninstall:
		a.performUninstall()
	default:
		a.mode = modeSettings
	}
	if a.hideAfterPIN && a.mainWin != nil {
		a.mainWin.Hide()
	}
}

func (a *lokiApp) beginSetupTOTP() {
	secret, err := totp.GenerateSecret()
	if err != nil {
		a.totpError = fmt.Sprintf("Failed to generate key: %v", err)
		a.mode = modeSettings
		return
	}
	a.totpSetupSecret = secret
	a.totpVerifyCode = ""
	a.totpError = ""
	a.totpCopied = false
	a.totpShowKey = false
	a.totpSetupQR = nil
	uri := totp.BuildURI("Loki", "Mac", secret)
	if png, err := totp.EncodeQRPNG(uri, 220); err == nil {
		if src, err := ui.DecodeImage(png); err == nil {
			a.totpSetupQR = src
		}
	}
	a.mode = modeSetupTOTP
}

func (a *lokiApp) clearSetupTOTP() {
	a.totpSetupSecret = ""
	a.totpSetupQR = nil
	a.totpVerifyCode = ""
	a.totpError = ""
	a.totpCopied = false
	a.totpShowKey = false
}

func (a *lokiApp) viewSetupTOTP(c *ui.Context) {
	t := c.Theme()
	p := currentPalette(c)
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(360).Gap(14).Padding(24).AlignItems(ui.Center).Children(func() {
				if src := appIconSource(); src != nil {
					ui.Image(c, src).Size(40, 40).Shrink(0)
				}
				ui.Text(c, "Set Up OTP Code").FontSize(20).Bold()
				ui.Column(c).AlignItems(ui.Center).Gap(2).Children(func() {
					ui.Text(c, "Scan the QR code with an authenticator app or").FontSize(13).TextColor(t.TextMuted)
					ui.Text(c, "password manager, then enter the OTP code below.").FontSize(13).TextColor(t.TextMuted)
				})

				if a.totpSetupQR != nil {
					ui.Column(c).Background(ui.Hex("#FFFFFF")).Radius(10).Padding(8).Children(func() {
						ui.Image(c, a.totpSetupQR).Size(172, 172)
					})
				}

				toggleLabel := "Trouble scanning?"
				if a.totpShowKey {
					toggleLabel = "Hide setup key"
				}
				if ui.ButtonBase(c).Cursor(ui.CursorPointer).PaddingX(6).PaddingY(2).Label(toggleLabel).Children(func() {
					ui.Text(c, toggleLabel).FontSize(13).Bold().TextColor(p.iconAccent)
				}).Clicked() {
					a.totpShowKey = !a.totpShowKey
				}

				if a.totpShowKey {
					ui.Column(c).FillWidth().Gap(8).Padding(12).AlignItems(ui.Center).Background(t.Surface).Border(1, t.Border).Radius(10).Children(func() {
						ui.Text(c, "Copy and paste this setup key into your app:").FontSize(12).TextColor(t.TextMuted)
						ui.Text(c, totp.FormatSecret(a.totpSetupSecret)).FontSize(12).Bold()
						copyLabel := "Copy Key"
						if a.totpCopied {
							copyLabel = "Copied"
						}
						if ui.Button(c, copyLabel).Clicked() {
							if a.copyClipboard != nil {
								a.copyClipboard(a.totpSetupSecret)
							}
							a.totpCopied = true
						}
					})
				}

				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Height(1).Background(t.Border)
					ui.Text(c, "THEN").FontSize(11).Bold().TextColor(t.TextMuted)
					ui.Column(c).Grow(1).Height(1).Background(t.Border)
				})

				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, "Enter the 6-digit OTP code").FontSize(13).TextColor(t.TextMuted)
					ui.TextInput(c, &a.totpVerifyCode).Label("OTP Code").Placeholder("123456").FillWidth().OnSubmit(func() {
						a.submitSetupTOTP()
					})
					if a.totpError != "" {
						ui.Text(c, a.totpError).FontSize(12).TextColor(t.Danger)
					}
				})

				if ui.PrimaryButton(c, "Enable OTP Code").FillWidth().Clicked() {
					a.submitSetupTOTP()
				}
				if ui.ButtonBase(c).Cursor(ui.CursorPointer).PaddingX(8).PaddingY(4).Label("Cancel").Children(func() {
					ui.Text(c, "Cancel").FontSize(13).TextColor(t.TextMuted)
				}).Clicked() {
					a.clearSetupTOTP()
					a.mode = modeSettings
				}
			})
		})
	})
}

func (a *lokiApp) submitSetupTOTP() {
	step, ok := totp.Verify(a.totpSetupSecret, a.totpVerifyCode, time.Now(), totp.DefaultSkew, 0)
	if !ok {
		a.totpError = "Enter the current 6-digit OTP code from your app."
		return
	}
	next := a.cfg
	config.SetTOTP(&next, a.totpSetupSecret)
	next.TOTPLastUsedStep = step
	if err := config.Save(a.cfgPath, next); err != nil {
		a.totpError = fmt.Sprintf("Failed to save: %v", err)
		return
	}
	a.cfg = next
	if a.enforcer != nil {
		a.enforcer.SetConfig(next)
	}
	a.clearSetupTOTP()
	a.mode = modeSettings
}

func (a *lokiApp) viewChangePIN(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Center().Gap(14).Padding(24).Children(func() {
		if src := appIconSource(); src != nil {
			ui.Image(c, src).Size(40, 40).Shrink(0)
		}
		ui.Text(c, "Set New PIN").FontSize(20).Bold()
		ui.Column(c).FillWidth().MaxWidth(260).Gap(10).Children(func() {
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ui.Text(c, "New PIN").FontSize(12).Bold().TextColor(t.TextMuted)
				ui.TextInput(c, &a.newPIN).Password().Label("New PIN input").Placeholder("••••").FillWidth()
			})
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ui.Text(c, "Confirm PIN").FontSize(12).Bold().TextColor(t.TextMuted)
				ui.TextInput(c, &a.confirmPIN).Password().Label("Confirm PIN input").Placeholder("••••").FillWidth().OnSubmit(func() {
					a.submitChangePIN()
				})
			})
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
}

func (a *lokiApp) promptView(c *ui.Context) {
	t, _ := applyLokiTheme(c)
	endStr := "morning"
	if !a.promptWindowEnd.IsZero() {
		endStr = a.promptWindowEnd.Format("15:04")
	}

	options := []struct {
		label string
		dur   time.Duration
	}{
		{"15 min", 15 * time.Minute},
		{"30 min", 30 * time.Minute},
		{"1 hour", time.Hour},
		{"Skip Curfew", 0},
	}

	submitLabel := fmt.Sprintf("Skip Until %s", endStr)
	switch a.promptDuration {
	case 15 * time.Minute:
		submitLabel = "Unlock for 15 min"
	case 30 * time.Minute:
		submitLabel = "Unlock for 30 min"
	case time.Hour:
		submitLabel = "Unlock for 1 hour"
	}

	inputLabel := "PIN"
	inputPlaceholder := "Enter PIN to unlock"
	if config.HasTOTP(a.cfg) {
		inputLabel = "PIN or OTP Code"
		inputPlaceholder = "Enter PIN or OTP code"
	}

	ui.Column(c).Fill().Center().Gap(12).Padding(20).Children(func() {
		if src := appIconSource(); src != nil {
			ui.Image(c, src).Size(40, 40).Shrink(0)
		}
		ui.Text(c, "Curfew Active").FontSize(18).Bold()
		ui.Text(c, fmt.Sprintf("Locking screen in %ds...", a.promptSeconds)).TextColor(t.Danger).Bold()
		ui.Row(c).Gap(6).Children(func() {
			for _, opt := range options {
				var clicked bool
				if a.promptDuration == opt.dur {
					clicked = ui.PrimaryButton(c, opt.label).Clicked()
				} else {
					clicked = ui.Button(c, opt.label).Clicked()
				}
				if clicked {
					a.promptDuration = opt.dur
				}
			}
		})
		ui.TextInput(c, &a.promptPIN).Password().Label(inputLabel).Placeholder(inputPlaceholder).Width(220).OnSubmit(func() {
			a.submitCurfewPromptPIN()
		})
		if a.promptError != "" {
			ui.Text(c, a.promptError).TextColor(t.Danger)
		}
		ui.Row(c).Gap(10).Children(func() {
			if ui.PrimaryButton(c, submitLabel).Clicked() {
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
	now := time.Now()
	ok, usedOTP := config.VerifyAuth(&a.cfg, a.promptPIN, true, now)
	if !ok {
		if config.HasTOTP(a.cfg) {
			a.promptError = "Incorrect PIN or OTP code."
		} else {
			a.promptError = "Incorrect PIN."
		}
		a.promptPIN = ""
		return
	}
	a.promptPIN = ""
	a.promptError = ""

	if usedOTP && a.enforcer != nil {
		a.enforcer.SetConfig(a.cfg)
	}

	if a.promptDuration > 0 {
		var next config.Config
		if a.enforcer != nil {
			next = a.enforcer.PauseFor(a.promptDuration)
		} else {
			next = a.cfg
			next.Enabled = true
			next.PausedUntil = now.Add(a.promptDuration)
		}
		_ = config.Save(a.cfgPath, next)
		a.cfg = next
	} else {
		until := a.promptWindowEnd
		if until.IsZero() {
			until = now.Add(8 * time.Hour)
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
	}

	if a.mainWin != nil {
		a.mainWin.Hide()
	}
	a.refreshTrayMenu()
}

func (a *lokiApp) performUninstall() {
	if a.isBlockerInstalled != nil && a.isBlockerInstalled() && a.uninstallBlocker != nil {
		if err := a.uninstallBlocker(); err != nil {
			a.mode = modeSettings
			a.blockerError = fmt.Sprintf("Uninstall cancelled: %v", err)
			return
		}
	}
	plistPath, _ := macos.PlistPath()
	var appBundle string
	if execPath, err := os.Executable(); err == nil {
		appBundle, _ = macos.AppBundlePath(execPath)
	}
	_ = macos.ScheduleCleanUninstall(a.cfgDir, plistPath, appBundle)
	a.quitAuthorized = true
	os.Exit(0)
}
