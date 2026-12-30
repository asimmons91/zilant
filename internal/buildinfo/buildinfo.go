// Package buildinfo exposes build-time metadata injected by the release toolchain.
package buildinfo

import (
	"runtime"
	"strings"
)

// Variables are overridden via -ldflags "-X github.com/asimmons91/zilant/internal/buildinfo.<Name>=...".
var (
	Version   = ""
	Commit    = "unknown"
	BuildDate = "unknown"
	Dirty     = ""
	// Marker embeds a verifiable build metadata marker in the binary via -X so
	// release postflight can verify version/commit injection without execution.
	Marker = ""
)

// BuildMarker returns the deterministic marker value injected by linker flags.
func BuildMarker(version, commit, buildDate string) string {
	return "zilant-buildmeta:" + version + "|" + commit + "|" + buildDate
}

// Info is deterministic build metadata rendered by version/doctor commands and tests.
type Info struct {
	Version   string
	Commit    string
	BuildDate string
	Dirty     bool
	GoVersion string
	Marker    string
}

// DisplayVersion returns the release semver when injected, otherwise a clearly
// non-release development snapshot identity.
func DisplayVersion() string {
	v := strings.TrimSpace(Version)
	if v != "" {
		return v
	}
	commit := strings.TrimSpace(Commit)
	if commit == "" || commit == "unknown" {
		commit = "unknown"
	} else if len(commit) > 12 {
		commit = commit[:12]
	}
	v = "0.0.0-dev+" + commit
	if strings.TrimSpace(Dirty) != "" && Dirty != "false" && Dirty != "0" {
		v += ".dirty"
	}
	return v
}

// Current returns build metadata using the compiled Go runtime version.
func Current() Info {
	return Info{
		Version:   DisplayVersion(),
		Commit:    valueOrUnknown(Commit),
		BuildDate: valueOrUnknown(BuildDate),
		Dirty:     Dirty != "" && Dirty != "false" && Dirty != "0",
		GoVersion: runtime.Version(),
		Marker:    Marker,
	}
}

func valueOrUnknown(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "unknown"
	}
	return v
}
