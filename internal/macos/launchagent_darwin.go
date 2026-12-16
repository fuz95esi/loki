//go:build darwin

package macos

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const Label = "com.loki.app"

// PlistPath returns ~/Library/LaunchAgents/com.loki.app.plist.
func PlistPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, "Library", "LaunchAgents", Label+".plist"), nil
}

// RenderPlist generates the launchd plist XML for execPath.
func RenderPlist(execPath string) ([]byte, error) {
	if strings.TrimSpace(execPath) == "" {
		return nil, fmt.Errorf("executable path is empty")
	}
	var escaped bytes.Buffer
	if err := xml.EscapeText(&escaped, []byte(execPath)); err != nil {
		return nil, fmt.Errorf("escape executable path: %w", err)
	}
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>ThrottleInterval</key>
	<integer>2</integer>
	<key>LimitLoadToSessionType</key>
	<string>Aqua</string>
</dict>
</plist>
`, Label, escaped.String())
	return []byte(plist), nil
}

// IsTempExecutable reports whether execPath appears to be a temporary go run / test binary.
func IsTempExecutable(execPath string) bool {
	clean := filepath.Clean(execPath)
	return strings.HasPrefix(clean, "/var/folders/") ||
		strings.HasPrefix(clean, "/private/var/folders/") ||
		strings.HasPrefix(clean, "/tmp/") ||
		strings.HasPrefix(clean, "/private/tmp/") ||
		strings.Contains(clean, "go-build")
}

// AppBundlePath returns the enclosing .app bundle path if execPath resides inside one.
func AppBundlePath(execPath string) (string, bool) {
	clean := filepath.Clean(execPath)
	parts := strings.Split(clean, string(filepath.Separator))
	for i := len(parts) - 1; i >= 0; i-- {
		if strings.HasSuffix(parts[i], ".app") {
			prefix := strings.Join(parts[:i+1], string(filepath.Separator))
			if strings.HasPrefix(clean, string(filepath.Separator)) && !strings.HasPrefix(prefix, string(filepath.Separator)) {
				prefix = string(filepath.Separator) + prefix
			}
			return prefix, true
		}
	}
	return "", false
}

// IsInApplicationsDir reports whether appBundlePath is inside /Applications or ~/Applications.
func IsInApplicationsDir(appBundlePath string) bool {
	if appBundlePath == "" {
		return false
	}
	clean := filepath.Clean(appBundlePath)
	parent := filepath.Dir(clean)
	if parent == "/Applications" {
		return true
	}
	if home, err := os.UserHomeDir(); err == nil {
		if parent == filepath.Join(home, "Applications") {
			return true
		}
	}
	return false
}

// IsLaunchAgentInstalled reports whether the LaunchAgent plist exists on disk.
func IsLaunchAgentInstalled() bool {
	p, err := PlistPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

// InstallLaunchAgent writes the LaunchAgent plist and bootstraps it into the current GUI session.
func InstallLaunchAgent(execPath string) error {
	plistPath, err := PlistPath()
	if err != nil {
		return err
	}
	data, err := RenderPlist(execPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(plistPath), 0o755); err != nil {
		return fmt.Errorf("create LaunchAgents dir: %w", err)
	}
	if err := os.WriteFile(plistPath, data, 0o644); err != nil {
		return fmt.Errorf("write LaunchAgent plist: %w", err)
	}

	domain := "gui/" + strconv.Itoa(os.Getuid())
	_ = exec.Command("launchctl", "bootout", domain, plistPath).Run()
	if out, err := exec.Command("launchctl", "bootstrap", domain, plistPath).CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl bootstrap: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ScheduleCleanUninstall removes cfgDir immediately and spawns a detached shell that
// unloads and deletes plistPath, and moves appBundlePath to ~/.Trash if it is in Applications.
func ScheduleCleanUninstall(cfgDir, plistPath, appBundlePath string) error {
	if cfgDir != "" {
		if err := os.RemoveAll(cfgDir); err != nil {
			return fmt.Errorf("remove config dir: %w", err)
		}
	}

	domain := "gui/" + strconv.Itoa(os.Getuid())
	var script strings.Builder
	script.WriteString("sleep 0.6\n")
	if plistPath != "" {
		script.WriteString(fmt.Sprintf("launchctl bootout %s %s 2>/dev/null || true\n",
			shellQuote(domain), shellQuote(plistPath)))
		script.WriteString(fmt.Sprintf("rm -f %s\n", shellQuote(plistPath)))
	}
	if IsInApplicationsDir(appBundlePath) {
		if home, err := os.UserHomeDir(); err == nil {
			trashName := fmt.Sprintf("Loki-%d.app", time.Now().Unix())
			trashDest := filepath.Join(home, ".Trash", trashName)
			script.WriteString(fmt.Sprintf("mv %s %s 2>/dev/null || true\n",
				shellQuote(appBundlePath), shellQuote(trashDest)))
		}
	}

	cmd := exec.Command("/bin/sh", "-c", script.String())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("spawn uninstall cleanup: %w", err)
	}
	return nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}
