package main

import (
	"bufio"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"loki/internal/config"
	"loki/internal/enforcer"
	"loki/internal/macos"
	"loki/internal/schedule"
)

//go:embed assets/tray.png
var trayIconPNG []byte

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

type macLocker struct{}

func (macLocker) LockScreen() error    { return macos.LockScreen() }
func (macLocker) IsScreenLocked() bool { return macos.IsScreenLocked() }

type mygoNotifier struct{}

func (mygoNotifier) Notify(title, body string) {
	if !mygo.NotificationsSupported() {
		return
	}
	n := mygo.NewNotification(mygo.NotificationOptions{
		ID:    "loki-curfew-warning",
		Title: title,
		Body:  body,
	})
	_ = n.Show()
}

func main() {
	uninstallFlag := flag.Bool("uninstall", false, "Verify PIN (or matured 24h emergency unlock) and cleanly uninstall Loki")
	flag.Parse()

	cfgDir, err := config.DefaultConfigDir()
	if err != nil {
		log.Fatalf("resolve config dir: %v", err)
	}
	cfgPath, err := config.DefaultConfigPath()
	if err != nil {
		log.Fatalf("resolve config path: %v", err)
	}

	if *uninstallFlag {
		if err := runCLIUninstall(cfgDir, cfgPath); err != nil {
			fmt.Fprintf(os.Stderr, "loki uninstall failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Loki uninstalled cleanly.")
		return
	}

	releaseLock, err := acquireSingleInstanceLock(cfgDir)
	if err != nil {
		// Another instance is already running; exit cleanly so launchd doesn't loop.
		os.Exit(0)
	}
	defer releaseLock()

	cfg, err := config.Load(cfgPath)
	if err != nil {
		log.Printf("load config failed, using defaults: %v", err)
		cfg = config.DefaultConfig()
	}

	a := newLokiApp(cfgPath, cfgDir, cfg)
	enf := enforcer.New(realClock{}, macLocker{}, mygoNotifier{}, a, cfg)
	a.enforcer = enf

	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)

	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if e.SessionEnding || a.quitAuthorized || a.canQuitWithoutPIN() {
			a.quitAuthorized = true
			return
		}
		e.PreventDefault()
		a.requirePIN(pinActionQuit)
	})

	mygo.App.WhenReady(func() {
		if config.HasPIN(a.cfg) {
			if execPath, err := os.Executable(); err == nil && !macos.IsTempExecutable(execPath) {
				if !macos.IsLaunchAgentInstalled() {
					_ = macos.InstallLaunchAgent(execPath)
				}
			}
		}

		a.mainWin = mygo.NewWindow(mygo.WindowOptions{
			Title:       "Loki",
			Width:       500,
			Height:      580,
			MinWidth:    440,
			MinHeight:   500,
			AlwaysOnTop: true,
			Hidden:      config.HasPIN(a.cfg),
			StateKey:    "main",
			Content:     ui.View(a.mainView),
		})
		a.mainWin.OnClose(func(e *mygo.CloseEvent) {
			if a.quitAuthorized {
				return
			}
			e.PreventDefault()
			a.mainWin.Hide()
		})

		a.promptWin = mygo.NewWindow(mygo.WindowOptions{
			Title:         "Loki — Curfew Active",
			Width:         400,
			Height:        250,
			DisableResize: true,
			AlwaysOnTop:   true,
			Hidden:        true,
			Content:       ui.View(a.promptView),
		})
		a.promptWin.OnClose(func(e *mygo.CloseEvent) {
			if a.quitAuthorized {
				return
			}
			e.PreventDefault()
			a.enforcer.PromptDismissed()
		})

		tray, err := mygo.NewTray(mygo.TrayOptions{
			ID:             "loki-status",
			Icon:           trayIconPNG,
			IconIsTemplate: true,
			ToolTip:        "Loki Curfew",
			Menu:           a.buildTrayMenu(),
		})
		if err != nil {
			log.Printf("create tray: %v", err)
		} else {
			a.tray = tray
		}

		go a.runEnforcerLoop()
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *lokiApp) buildTrayMenu() *mygo.Menu {
	cfg := a.cfg
	if a.enforcer != nil {
		cfg = a.enforcer.Config()
	}
	st := schedule.Evaluate(cfg, time.Now())
	hasPIN := config.HasPIN(cfg)

	statusText := "Setup Required"
	if hasPIN {
		switch {
		case st.Paused:
			if !st.PausedUntil.IsZero() {
				statusText = fmt.Sprintf("○ Paused · Until %s", st.PausedUntil.Format("15:04"))
			} else {
				statusText = "○ Paused"
			}
		case st.InCurfew:
			statusText = fmt.Sprintf("● Curfew · Until %s", schedule.FormatHHMM(cfg.EndMinute))
		case st.Overridden:
			statusText = fmt.Sprintf("● Unlocked · Until %s", schedule.FormatHHMM(cfg.EndMinute))
		case !st.NextLock.IsZero():
			statusText = fmt.Sprintf("● Active · Locks %s", schedule.FormatHHMM(cfg.StartMinute))
		default:
			statusText = "● Active"
		}
	}

	items := []*mygo.MenuItem{
		{ID: "status", Label: statusText, Disabled: true},
		mygo.Separator(),
	}
	if hasPIN {
		now := time.Now()
		if isPaused(cfg, now) {
			items = append(items, &mygo.MenuItem{
				Label: "Resume Curfew",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					a.resumeCurfew()
				},
			})
		} else {
			items = append(items, &mygo.MenuItem{
				Label: "Pause Curfew...",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					a.requirePIN(pinActionPause)
				},
			})
		}
		if hasActiveOverride(cfg, now) {
			items = append(items, &mygo.MenuItem{
				Label: "Re-lock Tonight",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					a.relockTonight()
				},
			})
		} else {
			items = append(items, &mygo.MenuItem{
				Label: "Unlock Tonight...",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					a.requirePIN(pinActionUnlockTonight)
				},
			})
		}

		items = append(items,
			mygo.Separator(),
			&mygo.MenuItem{
				Label: "Schedule...",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					a.requirePIN(pinActionEditSchedule)
				},
			},
			&mygo.MenuItem{
				Label: "Change PIN...",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					a.requirePIN(pinActionChangePIN)
				},
			},
			&mygo.MenuItem{
				Label: "Settings...",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					a.openMainMode(modeSettings, pinActionNone)
				},
			},
			mygo.Separator(),
			&mygo.MenuItem{
				Label: "Quit Loki",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					a.requirePIN(pinActionQuit)
				},
			},
			&mygo.MenuItem{
				Label: "Uninstall...",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					a.requirePIN(pinActionUninstall)
				},
			},
		)
	} else {
		items = append(items,
			&mygo.MenuItem{
				Label: "Settings...",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					a.openMainMode(modeSetup, pinActionNone)
				},
			},
			mygo.Separator(),
			&mygo.MenuItem{
				Label: "Quit Loki",
				Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
					a.quitNow()
				},
			},
		)
	}
	return mygo.NewMenu(items)
}

func (a *lokiApp) refreshTrayMenu() {
	if a.tray == nil {
		return
	}
	a.tray.SetMenu(a.buildTrayMenu())
}

func (a *lokiApp) runEnforcerLoop() {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	ticks := 0
	for range ticker.C {
		a.enforcer.Tick()
		ticks++
		if ticks%30 == 0 {
			a.refreshTrayMenu()
		}
	}
}

func acquireSingleInstanceLock(cfgDir string) (func(), error) {
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		return nil, err
	}
	lockPath := filepath.Join(cfgDir, "loki.lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

func runCLIUninstall(cfgDir, cfgPath string) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	if config.HasPIN(cfg) && !config.EmergencyUnlockReady(cfg, time.Now()) {
		pin, err := readPINFromStdin("Enter Loki PIN to uninstall: ")
		if err != nil {
			return err
		}
		if !config.VerifyPIN(cfg, pin) {
			return errors.New("incorrect PIN")
		}
	}
	plistPath, _ := macos.PlistPath()
	var appBundle string
	if execPath, err := os.Executable(); err == nil {
		appBundle, _ = macos.AppBundlePath(execPath)
	}
	return macos.ScheduleCleanUninstall(cfgDir, plistPath, appBundle)
}

func readPINFromStdin(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	if info, err := os.Stdin.Stat(); err == nil && (info.Mode()&os.ModeCharDevice) != 0 {
		off := exec.Command("stty", "-echo")
		off.Stdin = os.Stdin
		_ = off.Run()
		defer func() {
			on := exec.Command("stty", "echo")
			on.Stdin = os.Stdin
			_ = on.Run()
			fmt.Fprintln(os.Stderr)
		}()
	}
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
