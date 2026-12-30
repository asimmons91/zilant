package buildinfo

import (
	"runtime"
	"strings"
	"testing"
)

func TestDisplayVersionDefaultsToDevSnapshot(t *testing.T) {
	Version = ""
	Commit = "abcdef1234567890"
	BuildDate = ""
	Dirty = "true"
	v := DisplayVersion()
	if !strings.HasPrefix(v, "0.0.0-dev+abcdef123456") || !strings.HasSuffix(v, ".dirty") {
		t.Fatalf("unexpected dev version %q", v)
	}
	Version = "1.2.3"
	Commit = "abcdef"
	Dirty = ""
	if got := DisplayVersion(); got != "1.2.3" {
		t.Fatalf("release version = %q, want 1.2.3", got)
	}
	Version = ""
	Commit = "unknown"
	Dirty = "false"
	if got := DisplayVersion(); got != "0.0.0-dev+unknown" {
		t.Fatalf("clean unknown commit version = %q", got)
	}
}

func TestCurrentKnownValues(t *testing.T) {
	Version = "0.1.0"
	Commit = "0123456789abcdef"
	BuildDate = "2026-12-30T00:00:00Z"
	Dirty = ""
	info := Current()
	if info.Version != "0.1.0" || info.Commit != Commit || info.BuildDate != BuildDate || info.Dirty {
		t.Fatalf("unexpected info: %+v", info)
	}
	if info.GoVersion != runtime.Version() {
		t.Fatalf("go version = %q, want %q", info.GoVersion, runtime.Version())
	}
}
