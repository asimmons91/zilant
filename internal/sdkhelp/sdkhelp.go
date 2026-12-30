// Package sdkhelp implements the F02/F07 two-tier licensed SDK test helper.
// Absent SDK -> clean skip with reason; explicitly configured invalid/incomplete
// SDK -> test failure. SDK is read-only and never executed/copied into repo.
package sdkhelp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/asimmons91/zilant/internal/engine"
	"github.com/asimmons91/zilant/internal/workspace"
)

type Result struct {
	Path   string
	Skip   bool
	Reason string
	SDK    engine.SDKInfo
}

// Locate resolves SDK only through explicit env/config input. The explicit env
// convention is ZILANT_DRAGONRUBY_PATH (single path, no PATH splitting).
func Locate(env map[string]string) Result {
	raw := ""
	if env != nil {
		raw = env["ZILANT_DRAGONRUBY_PATH"]
	}
	if strings.TrimSpace(raw) == "" {
		return Result{Skip: true, Reason: "ZILANT_DRAGONRUBY_PATH is not configured; skipping licensed SDK test"}
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return Result{Path: raw, Reason: "configured ZILANT_DRAGONRUBY_PATH is invalid", SDK: engine.SDKInfo{Status: engine.SDKStatusInvalidVersion, Reason: "path resolution failed"}}
	}
	abs = workspace.CanonicalAbsolute(abs)
	info := engine.InspectSDK(workspace.OSFS{}, abs)
	if info.Status != engine.SDKStatusValid {
		return Result{Path: abs, Reason: "configured SDK is invalid/incomplete: " + info.Reason, SDK: info}
	}
	return Result{Path: abs, SDK: info}
}

// RequireOrSkip is a convenience helper usable from tests: it returns skip
// reason when SDK is absent, or fails via error when explicitly configured SDK
// is invalid. Callers should call t.Skip(reason) or t.Fatal(err) accordingly.
func RequireOrSkip(env map[string]string) (path string, skipReason string, err error) {
	res := Locate(env)
	if res.Skip {
		return "", res.Reason, nil
	}
	if res.Reason != "" {
		return res.Path, "", fmt.Errorf("%s", res.Reason)
	}
	return res.Path, "", nil
}

// SkipCountReason returns a standard visible CI summary line.
func SkipCountReason(env map[string]string) string {
	res := Locate(env)
	if res.Skip {
		return "skipped SDK tests: 1 (" + res.Reason + ")"
	}
	if res.Reason != "" {
		return "SDK tests failed: " + res.Reason
	}
	return "SDK tests executed: " + res.Path
}

var _ = os.Getenv
