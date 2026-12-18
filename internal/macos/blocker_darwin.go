//go:build darwin

package macos

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

const (
	BlockerLabel      = "com.loki.blocker"
	BlockerHelperPath = "/Library/PrivilegedHelperTools/com.loki.blocker"
	BlockerPlistPath  = "/Library/LaunchDaemons/com.loki.blocker.plist"
)

// RenderBlockerPlist generates the root LaunchDaemon plist XML for com.loki.blocker.
func RenderBlockerPlist(helperPath, statePath string) ([]byte, error) {
	if strings.TrimSpace(helperPath) == "" {
		return nil, errors.New("helper path is empty")
	}
	if strings.TrimSpace(statePath) == "" {
		return nil, errors.New("state path is empty")
	}

	var escHelper, escState bytes.Buffer
	if err := xml.EscapeText(&escHelper, []byte(helperPath)); err != nil {
		return nil, fmt.Errorf("escape helper path: %w", err)
	}
	if err := xml.EscapeText(&escState, []byte(statePath)); err != nil {
		return nil, fmt.Errorf("escape state path: %w", err)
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
		<string>--blocker-daemon</string>
		<string>--state</string>
		<string>%s</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>2</integer>
</dict>
</plist>
`, BlockerLabel, escHelper.String(), escState.String())
	return []byte(plist), nil
}

// IsBlockerDaemonInstalled reports whether both the root LaunchDaemon plist and helper binary exist.
func IsBlockerDaemonInstalled() bool {
	if _, err := os.Stat(BlockerPlistPath); err != nil {
		return false
	}
	if _, err := os.Stat(BlockerHelperPath); err != nil {
		return false
	}
	return true
}

// FlushDNS clears macOS's local DNS cache after /etc/hosts updates.
func FlushDNS() {
	_ = exec.Command("/usr/bin/dscacheutil", "-flushcache").Run()
	_ = exec.Command("/usr/bin/killall", "-HUP", "mDNSResponder").Run()
}

// InstallBlockerDaemon installs the root helper and LaunchDaemon using a macOS admin prompt.
func InstallBlockerDaemon(execPath, statePath string) error {
	if strings.TrimSpace(execPath) == "" {
		return errors.New("executable path is empty")
	}
	if IsTempExecutable(execPath) {
		return errors.New("install Loki in /Applications first")
	}
	if strings.TrimSpace(statePath) == "" {
		return errors.New("state path is empty")
	}

	plistData, err := RenderBlockerPlist(BlockerHelperPath, statePath)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp("", "loki-blocker-*.plist")
	if err != nil {
		return fmt.Errorf("create temp plist: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp plist: %w", err)
	}
	if _, err := tmp.Write(plistData); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp plist: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp plist: %w", err)
	}

	script := strings.Join([]string{
		"install -d -m 755 /Library/PrivilegedHelperTools",
		fmt.Sprintf("cp -f %s %s", shellQuote(execPath), shellQuote(BlockerHelperPath)),
		fmt.Sprintf("chown root:wheel %s && chmod 755 %s", shellQuote(BlockerHelperPath), shellQuote(BlockerHelperPath)),
		fmt.Sprintf("cp -f %s %s", shellQuote(tmpPath), shellQuote(BlockerPlistPath)),
		fmt.Sprintf("chown root:wheel %s && chmod 644 %s", shellQuote(BlockerPlistPath), shellQuote(BlockerPlistPath)),
		fmt.Sprintf("launchctl bootout system/%s 2>/dev/null || true", BlockerLabel),
		fmt.Sprintf("launchctl bootstrap system %s", shellQuote(BlockerPlistPath)),
	}, " && ")

	return runWithAdminPrivileges(script)
}

// UninstallBlockerDaemon removes the root blocker daemon and clears Loki entries from /etc/hosts.
func UninstallBlockerDaemon() error {
	if !IsBlockerDaemonInstalled() {
		return nil
	}
	script := strings.Join([]string{
		fmt.Sprintf("launchctl bootout system/%s 2>/dev/null || true", BlockerLabel),
		fmt.Sprintf("%s --clean-hosts || true", shellQuote(BlockerHelperPath)),
		fmt.Sprintf("rm -f %s %s", shellQuote(BlockerPlistPath), shellQuote(BlockerHelperPath)),
	}, "; ")
	return runWithAdminPrivileges(script)
}

func escapeAppleScriptString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}

func runWithAdminPrivileges(shellScript string) error {
	appleScript := fmt.Sprintf(`do shell script "%s" with administrator privileges`, escapeAppleScriptString(shellScript))
	out, err := exec.Command("/usr/bin/osascript", "-e", appleScript).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return err
		}
		return fmt.Errorf("%s", msg)
	}
	return nil
}
