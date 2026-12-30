package sdkhelp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocateAbsentSkipsCleanly(t *testing.T) {
	res := Locate(map[string]string{})
	if !res.Skip || !strings.Contains(res.Reason, "ZILANT_DRAGONRUBY_PATH") {
		t.Fatalf("absent SDK = %+v", res)
	}
	path, reason, err := RequireOrSkip(map[string]string{"ZILANT_DRAGONRUBY_PATH": ""})
	if err != nil || path != "" || reason == "" {
		t.Fatalf("skip semantics = %q %q %v", path, reason, err)
	}
}

func TestLocateConfiguredInvalidFails(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := RequireOrSkip(map[string]string{"ZILANT_DRAGONRUBY_PATH": dir}); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("incomplete SDK should fail, got %v", err)
	}
	if _, _, err := RequireOrSkip(map[string]string{"ZILANT_DRAGONRUBY_PATH": filepath.Join(dir, "missing")}); err == nil {
		t.Fatal("missing configured SDK should fail")
	}
}

func TestLocateValidFakeSDKReadsOnlyIdentity(t *testing.T) {
	dir := t.TempDir()
	must := func(rel, content string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	must("docs/version.txt", "7.25\n")
	must("CHANGELOG-CURR.txt", "* 7.25\n")
	must("VERSION.txt", "date: 2026-12-30\ngit: abc\n")
	must("eula.txt", "must not be read")
	path, reason, err := RequireOrSkip(map[string]string{"ZILANT_DRAGONRUBY_PATH": dir})
	if err != nil || reason != "" || path == "" {
		t.Fatalf("valid fake SDK = %q %q %v", path, reason, err)
	}
	res := Locate(map[string]string{"ZILANT_DRAGONRUBY_PATH": dir})
	if res.SDK.VersionRaw != "7.25" || res.SDK.Status != "valid" {
		t.Fatalf("SDK info = %+v", res.SDK)
	}
}
