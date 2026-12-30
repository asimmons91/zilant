// Package engine implements F07 DragonRuby version/profile matching, read-only
// SDK discovery/inspection, tier resolution, warnings, and per-scope snapshots.
package engine

import (
	"errors"
	"sort"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/version"
)

var ErrMetadataUnavailable = errors.New("metadata profile registry is unavailable")

type Source string

const (
	SourceCLI       Source = "cli"
	SourceConfig    Source = "config"
	SourceClient    Source = "client-fallback"
	SourceSDK       Source = "sdk"
	SourceInferred  Source = "inferred"
	SourceEnv       Source = "env"
	SourceWorkspace Source = "workspace-local"
	SourcePATH      Source = "path"
	SourceStandard  Source = "standard-location"
	SourceUnknown   Source = "unknown"
	SourceSDKSignal Source = "sdk-signal"
)

type MatchKind string

const (
	MatchExact                    MatchKind = "exact"
	MatchFloor                    MatchKind = "floor"
	MatchOldestEdge               MatchKind = "oldest-edge"
	MatchNewestEdge               MatchKind = "newest-edge"
	MatchNewestBundledUnparseable MatchKind = "newest-bundled-unparseable"
	MatchInferredNewest           MatchKind = "inferred-newest"
)

const (
	CodeVersionUnbundled     = "engine/version-unbundled"
	CodeVersionUnparseable   = "engine/version-unparseable"
	CodeSDKVersionMismatch   = "engine/sdk-version-mismatch"
	CodeSDKInvalidConfigured = "engine/sdk-invalid-configured"
	CodeSDKVersionInvalid    = "engine/sdk-version-invalid"
)

type TargetInfo struct {
	Raw     string
	Trimmed string
	Source  Source
	Parsed  *version.Version
	Status  string // exact | unbundled | unparseable | unset | sdk
}

type SDKStatus string

const (
	SDKStatusValid             SDKStatus = "valid"
	SDKStatusAbsent            SDKStatus = "absent"
	SDKStatusInvalidVersion    SDKStatus = "invalid-version"
	SDKStatusInvalidConfigured SDKStatus = "invalid-configured"
)

type ProvisionStatus string

const (
	ProvenanceAvailable   ProvisionStatus = "available"
	ProvenanceUnavailable ProvisionStatus = "provenance-unavailable"
)

type SDKCandidate struct {
	Source   Source
	Path     string
	Status   SDKStatus
	Reason   string
	Version  string
	Explicit bool
}

type SDKInfo struct {
	Status           SDKStatus
	Root             string
	Source           Source
	VersionRaw       string
	Version          *version.Version
	BuildDate        string
	GitSHA           string
	ProvenanceStatus ProvisionStatus
	Reason           string
	Candidates       []SDKCandidate
}

type Warning struct {
	Code            string        `json:"code"`
	Severity        diag.Severity `json:"severity"`
	Message         string        `json:"message"`
	FieldPath       string        `json:"fieldPath,omitempty"` // engine.version / engine.sdk-path / engine.tier
	ConfigPath      string        `json:"configPath,omitempty"`
	Range           diag.Range    `json:"range,omitempty"`
	RawTarget       string        `json:"rawTarget,omitempty"`
	SelectedProfile string        `json:"selectedProfile,omitempty"`
	SDKVersion      string        `json:"sdkVersion,omitempty"`
	SDKPath         string        `json:"sdkPath,omitempty"`
	Source          Source        `json:"source,omitempty"`
}

type ResolvedEngine struct {
	GameRoot                           string
	WorkspaceRoot                      string
	ConfigPath                         string
	ConfigRevision                     string
	RequestedTarget                    TargetInfo
	ProfileID                          string
	ProfileVersion                     string
	MatchKind                          MatchKind
	Confidence                         string // exact | fallback
	VersionSensitiveDiagnosticsEnabled bool
	Tier                               string // standard | indie | pro | unknown
	TierSource                         string // cli | config | sdk-signal | unknown
	TierStatus                         string
	SDK                                SDKInfo
	Warnings                           []Warning
	Statuses                           []string
	ResolutionRevision                 string
}

func sortDedupeWarnings(in []Warning) []Warning {
	if len(in) == 0 {
		return nil
	}
	sort.SliceStable(in, func(i, j int) bool {
		a, b := in[i], in[j]
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		if a.FieldPath != b.FieldPath {
			return a.FieldPath < b.FieldPath
		}
		if a.RawTarget != b.RawTarget {
			return a.RawTarget < b.RawTarget
		}
		return a.Message < b.Message
	})
	out := in[:0]
	for _, w := range in {
		if len(out) > 0 {
			p := out[len(out)-1]
			if p.Code == w.Code && p.FieldPath == w.FieldPath && p.RawTarget == w.RawTarget && p.Message == w.Message && p.SDKPath == w.SDKPath {
				continue
			}
		}
		out = append(out, w)
	}
	return out
}
