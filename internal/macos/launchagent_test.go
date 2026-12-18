//go:build darwin

package macos

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderPlist(t *testing.T) {
	data, err := RenderPlist("/Applications/Loki.app/Contents/MacOS/Loki")
	if err != nil {
		t.Fatalf("RenderPlist: %v", err)
	}
	s := string(data)
	for _, want := range []string{
		"<string>com.loki.app</string>",
		"<string>/Applications/Loki.app/Contents/MacOS/Loki</string>",
		"<key>SuccessfulExit</key>",
		"<false/>",
		"<key>RunAtLoad</key>",
		"<string>Aqua</string>",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("plist missing %q:\n%s", want, s)
		}
	}

	if _, err := RenderPlist(""); err == nil {
		t.Fatalf("expected error for empty execPath")
	}
}

func TestIsTempExecutable(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/var/folders/xx/go-build123/b001/exe/main", true},
		{"/tmp/loki-test", true},
		{"/Applications/Loki.app/Contents/MacOS/Loki", false},
		{"/Users/example/loki/build/Loki.app/Contents/MacOS/Loki", false},
	}
	for _, tc := range cases {
		if got := IsTempExecutable(tc.path); got != tc.want {
			t.Errorf("IsTempExecutable(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestAppBundlePathAndApplicationsCheck(t *testing.T) {
	bundle, ok := AppBundlePath("/Applications/Loki.app/Contents/MacOS/Loki")
	if !ok || bundle != "/Applications/Loki.app" {
		t.Fatalf("AppBundlePath = (%q, %v)", bundle, ok)
	}
	if !IsInApplicationsDir(bundle) {
		t.Fatalf("expected /Applications/Loki.app to be in Applications dir")
	}

	devBundle, ok := AppBundlePath("/Users/example/loki/build/Loki.app/Contents/MacOS/Loki")
	if !ok || devBundle != "/Users/example/loki/build/Loki.app" {
		t.Fatalf("dev AppBundlePath = (%q, %v)", devBundle, ok)
	}
	if IsInApplicationsDir(devBundle) {
		t.Fatalf("dev build bundle should not be treated as /Applications")
	}

	if _, ok := AppBundlePath("/usr/local/bin/loki"); ok {
		t.Fatalf("non-bundle binary should return ok=false")
	}
}

func TestScheduleCleanUninstallTempFiles(t *testing.T) {
	dir := t.TempDir()
	cfgDir := filepath.Join(dir, "LokiConfig")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Pass empty plistPath and non-Applications bundle so no launchctl or Trash side effects occur.
	if err := ScheduleCleanUninstall(cfgDir, "", ""); err != nil {
		t.Fatalf("ScheduleCleanUninstall: %v", err)
	}
	if _, err := os.Stat(cfgDir); !os.IsNotExist(err) {
		t.Fatalf("expected cfgDir to be removed, stat err=%v", err)
	}
}

func TestRenderBlockerPlistAndAppleScriptEscape(t *testing.T) {
	data, err := RenderBlockerPlist(BlockerHelperPath, "/Users/example/Library/Application Support/Loki/blocklist.json")
	if err != nil {
		t.Fatalf("RenderBlockerPlist: %v", err)
	}
	s := string(data)
	for _, want := range []string{
		"<string>com.loki.blocker</string>",
		"<string>/Library/PrivilegedHelperTools/com.loki.blocker</string>",
		"<string>--blocker-daemon</string>",
		"<string>--state</string>",
		"<string>/Users/example/Library/Application Support/Loki/blocklist.json</string>",
		"<key>KeepAlive</key>",
		"<true/>",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("blocker plist missing %q:\n%s", want, s)
		}
	}

	// XML escaping for special characters
	escaped, err := RenderBlockerPlist(BlockerHelperPath, "/Users/example/A&B/blocklist.json")
	if err != nil {
		t.Fatalf("RenderBlockerPlist escape: %v", err)
	}
	if !strings.Contains(string(escaped), "/Users/example/A&amp;B/blocklist.json") {
		t.Fatalf("expected XML-escaped ampersand:\n%s", string(escaped))
	}

	if _, err := RenderBlockerPlist("", "/tmp/state.json"); err == nil {
		t.Fatalf("expected error for empty helperPath")
	}
	if _, err := RenderBlockerPlist(BlockerHelperPath, ""); err == nil {
		t.Fatalf("expected error for empty statePath")
	}

	gotEsc := escapeAppleScriptString(`echo "hi" \ there`)
	wantEsc := `echo \"hi\" \\ there`
	if gotEsc != wantEsc {
		t.Fatalf("escapeAppleScriptString = %q, want %q", gotEsc, wantEsc)
	}
}
