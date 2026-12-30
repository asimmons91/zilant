package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/config"
	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/version"
	"github.com/asimmons91/zilant/internal/workspace"
)

type ResolveOptions struct {
	FS              workspace.FileSystem
	Registry        *metadata.Registry
	Config          config.Effective
	GameRoot        string
	WorkspaceRoot   string
	ConfigScopeRoot string
	CWD             string
	LSP             bool
	Env             map[string]string
	Platform        string
	DetectedSDKRoot string
}

// Resolve computes an immutable per-scope ResolvedEngine per F07.
func Resolve(opts ResolveOptions) (*ResolvedEngine, error) {
	if opts.Registry == nil || opts.Registry.Newest() == nil {
		return nil, ErrMetadataUnavailable
	}
	fsys := opts.FS
	if fsys == nil {
		fsys = workspace.OSFS{}
	}
	reg := opts.Registry
	env := opts.Env
	if env == nil {
		env = EnvFromOS()
	}
	platform := opts.Platform
	if platform == "" {
		platform = runtime.GOOS
	}
	gameRoot := canonicalOr(opts.GameRoot, opts.WorkspaceRoot)
	workspaceRoot := canonicalOr(opts.WorkspaceRoot, gameRoot)
	configScopeRoot := canonicalOr(opts.ConfigScopeRoot, opts.Config.ScopeRoot)
	if configScopeRoot == "" {
		configScopeRoot = workspaceRoot
	}
	cwd := canonicalOr(opts.CWD, workspaceRoot)
	if cwd == "" {
		cwd = gameRoot
	}

	effVersion := opts.Config.Engine.Version
	sourceIsClient := effVersion.Source == config.SourceClientFallback
	versionPresent := effVersion.Source != config.SourceDefault && effVersion.Source != "" &&
		(!sourceIsClient || opts.LSP)
	effSDKPath := opts.Config.Engine.SDKPath
	sdkRes := DiscoverSDK(buildSDKSearchOptions(opts, workspaceRoot, configScopeRoot, cwd, env, platform))
	sdkInfo := sdkRes.Info

	res := &ResolvedEngine{
		GameRoot:       gameRoot,
		WorkspaceRoot:  workspaceRoot,
		ConfigPath:     opts.Config.ConfigPath,
		ConfigRevision: opts.Config.Revision,
		SDK:            sdkInfo,
	}
	warnings := []Warning{}
	var statuses []string
	addStatus := func(s string) {
		if s == "" {
			return
		}
		for _, e := range statuses {
			if e == s {
				return
			}
		}
		statuses = append(statuses, s)
	}
	configFieldMeta := func(engineSource config.Source, v config.Value[string], field string) (fieldPath, cfgPath string, rng diag.Range) {
		if engineSource == config.SourceConfig {
			return field, opts.Config.ConfigPath, v.Range
		}
		return "", "", diag.Range{}
	}

	newest := reg.Newest()
	if newest == nil {
		return nil, ErrMetadataUnavailable
	}

	selectExactOrFloor := func(raw string, parsed version.Version, src Source, engineSource config.Source, v config.Value[string]) (*metadata.Pack, MatchKind, bool, *Warning) {
		if exact, ok := reg.ProfileByVersion(parsed); ok {
			return exact, MatchExact, true, nil
		}
		floor, kind, ok := reg.Floor(parsed)
		if !ok || floor == nil {
			floor = newest
		}
		mk := MatchFloor
		edge := "floor"
		switch kind {
		case "oldest-edge":
			mk = MatchOldestEdge
			edge = "oldest bundled"
		case "newest-edge":
			mk = MatchNewestEdge
			edge = "newest bundled"
		default:
			mk = MatchFloor
			edge = "floor"
		}
		fieldPath, cfgPath, rng := configFieldMeta(engineSource, v, "engine.version")
		if src == SourceSDK {
			fieldPath, cfgPath, rng = "", "", diag.Range{}
		}
		msg := fmt.Sprintf("target version %s is not bundled; using %s profile %s", displayRaw(raw), edge, floor.ProfileID)
		w := &Warning{
			Code: CodeVersionUnbundled, Severity: diag.SeverityWarning, Message: msg,
			FieldPath: fieldPath, ConfigPath: cfgPath, Range: rng,
			RawTarget: sanitizeRaw(raw), SelectedProfile: floor.ProfileID,
			SDKVersion: sdkVersionString(src == SourceSDK, sdkInfo), SDKPath: sdkPathString(src == SourceSDK || sdkInfo.Status == SDKStatusInvalidVersion, sdkInfo),
			Source: src,
		}
		return floor, mk, false, w
	}

	if versionPresent {
		src := mapConfigSource(effVersion.Source)
		res.RequestedTarget.Raw = effVersion.Value
		res.RequestedTarget.Trimmed = strings.TrimSpace(effVersion.Value)
		res.RequestedTarget.Source = src
		parsed, perr := version.Parse(effVersion.Value)
		if perr != nil {
			res.ProfileID = newest.ProfileID
			res.ProfileVersion = newest.ReleaseVersion
			res.MatchKind = MatchNewestBundledUnparseable
			res.Confidence = "fallback"
			res.VersionSensitiveDiagnosticsEnabled = false
			res.RequestedTarget.Status = "unparseable"
			addStatus("version-unparseable")
			fieldPath, cfgPath, rng := configFieldMeta(effVersion.Source, effVersion, "engine.version")
			warnings = append(warnings, Warning{
				Code: CodeVersionUnparseable, Severity: diag.SeverityWarning,
				Message:   fmt.Sprintf("target version %s cannot be parsed (%s); using newest bundled profile %s", displayRaw(effVersion.Value), perr.Error(), newest.ProfileID),
				FieldPath: fieldPath, ConfigPath: cfgPath, Range: rng,
				RawTarget: sanitizeRaw(effVersion.Value), SelectedProfile: newest.ProfileID, Source: src,
			})
		} else {
			pcopy := parsed
			res.RequestedTarget.Parsed = &pcopy
			profile, mk, exact, warn := selectExactOrFloor(effVersion.Value, parsed, src, effVersion.Source, effVersion)
			res.ProfileID = profile.ProfileID
			res.ProfileVersion = profile.ReleaseVersion
			res.MatchKind = mk
			if exact {
				res.Confidence = "exact"
				res.VersionSensitiveDiagnosticsEnabled = true
				res.RequestedTarget.Status = "exact"
				addStatus("exact")
			} else {
				res.Confidence = "fallback"
				res.VersionSensitiveDiagnosticsEnabled = false
				res.RequestedTarget.Status = "unbundled"
				addStatus("version-unbundled")
				if warn != nil {
					warnings = append(warnings, *warn)
				}
			}
			if sdkInfo.Status == SDKStatusValid && sdkInfo.Version != nil && parsed.Compare(*sdkInfo.Version) != 0 {
				fieldPath, cfgPath, rng := configFieldMeta(effVersion.Source, effVersion, "engine.version")
				warnings = append(warnings, Warning{
					Code: CodeSDKVersionMismatch, Severity: diag.SeverityInfo,
					Message:   fmt.Sprintf("configured target version %s differs from detected SDK version %s; configured target wins", displayRaw(effVersion.Value), sdkInfo.VersionRaw),
					FieldPath: fieldPath, ConfigPath: cfgPath, Range: rng,
					RawTarget: sanitizeRaw(effVersion.Value), SelectedProfile: profile.ProfileID,
					SDKVersion: sdkInfo.VersionRaw, SDKPath: sdkInfo.Root, Source: src,
				})
			}
		}
	} else if sdkInfo.Status == SDKStatusValid && sdkInfo.Version != nil {
		raw := sdkInfo.VersionRaw
		res.RequestedTarget.Raw = raw
		res.RequestedTarget.Trimmed = raw
		res.RequestedTarget.Source = SourceSDK
		parsed := *sdkInfo.Version
		pcopy := parsed
		res.RequestedTarget.Parsed = &pcopy
		profile, mk, exact, warn := selectExactOrFloor(raw, parsed, SourceSDK, config.SourceDefault, effVersion)
		res.ProfileID = profile.ProfileID
		res.ProfileVersion = profile.ReleaseVersion
		res.MatchKind = mk
		if exact {
			res.Confidence = "exact"
			res.VersionSensitiveDiagnosticsEnabled = true
			res.RequestedTarget.Status = "exact"
			addStatus("exact")
			addStatus("sdk-valid")
		} else {
			res.Confidence = "fallback"
			res.VersionSensitiveDiagnosticsEnabled = false
			res.RequestedTarget.Status = "unbundled"
			addStatus("version-unbundled")
			if warn != nil {
				warnings = append(warnings, *warn)
			}
		}
	} else if sdkInfo.Status == SDKStatusInvalidConfigured {
		res.ProfileID = newest.ProfileID
		res.ProfileVersion = newest.ReleaseVersion
		res.MatchKind = MatchInferredNewest
		res.Confidence = "fallback"
		res.VersionSensitiveDiagnosticsEnabled = false
		res.RequestedTarget.Source = mapConfigSource(config.SourceDefault)
		res.RequestedTarget.Source = SourceInferred
		res.RequestedTarget.Status = "unset"
		addStatus("sdk-invalid-configured")
		addStatus("inferred-newest")
	} else if sdkRes.DetectedInvalidSDK != nil {
		bad := *sdkRes.DetectedInvalidSDK
		res.ProfileID = newest.ProfileID
		res.ProfileVersion = newest.ReleaseVersion
		res.MatchKind = MatchNewestBundledUnparseable
		res.Confidence = "fallback"
		res.VersionSensitiveDiagnosticsEnabled = false
		res.RequestedTarget.Source = SourceSDK
		res.RequestedTarget.Status = "unparseable"
		addStatus("sdk-version-invalid")
		warnings = append(warnings, Warning{
			Code: CodeSDKVersionInvalid, Severity: diag.SeverityWarning,
			Message:         fmt.Sprintf("detected SDK at %s has invalid version identity (%s); using newest bundled profile %s", displayRaw(bad.Root), bad.Reason, newest.ProfileID),
			SelectedProfile: newest.ProfileID, SDKPath: bad.Root, Source: SourceWorkspace,
		})
	} else {
		res.ProfileID = newest.ProfileID
		res.ProfileVersion = newest.ReleaseVersion
		res.MatchKind = MatchInferredNewest
		res.Confidence = "fallback"
		res.VersionSensitiveDiagnosticsEnabled = false
		res.RequestedTarget.Source = SourceInferred
		res.RequestedTarget.Status = "unset"
		addStatus("inferred-newest")
		if sdkInfo.Status == SDKStatusAbsent {
			addStatus("sdk-absent")
		}
	}

	// Explicit configured SDK invalid warning applies regardless of target state.
	if sdkInfo.Status == SDKStatusInvalidConfigured {
		fieldPath, cfgPath, rng := "", "", diag.Range{}
		if sdkInfo.Source == SourceConfig {
			fieldPath = "engine.sdk-path"
			cfgPath = opts.Config.ConfigPath
			rng = effSDKPath.Range
		}
		sourceLabel := string(sdkInfo.Source)
		if sourceLabel == "" {
			sourceLabel = "configured"
		}
		warnings = append(warnings, Warning{
			Code: CodeSDKInvalidConfigured, Severity: diag.SeverityWarning,
			Message:   fmt.Sprintf("configured SDK path from %s is invalid at %s (%s); analysis continues without SDK", sourceLabel, displayRaw(sdkInfo.Root), sdkInfo.Reason),
			FieldPath: fieldPath, ConfigPath: cfgPath, Range: rng,
			SelectedProfile: res.ProfileID, SDKPath: sdkInfo.Root, Source: sdkInfo.Source,
		})
	}
	if sdkInfo.Status == SDKStatusValid {
		addStatus("sdk-valid")
	}
	if sdkInfo.Status == SDKStatusValid && sdkInfo.ProvenanceStatus == ProvenanceUnavailable {
		addStatus("provenance-unavailable")
	}

	// Tier resolution.
	tierSourceStr := string(opts.Config.Engine.Tier.Source)
	if tierSourceStr == string(config.SourceDefault) || tierSourceStr == "" {
		tierSourceStr = ""
	}
	if opts.Config.Engine.Tier.Source == config.SourceClientFallback && !opts.LSP {
		tierSourceStr = ""
	}
	if opts.Config.Engine.Tier.Source == config.SourceDefault {
		tierSourceStr = ""
	}
	tier := ResolveTier(fsys, reg, opts.Config.Engine.Tier.Value, tierSourceStr, sdkInfo)
	res.Tier = tier.Tier
	res.TierSource = tier.Source
	res.TierStatus = tier.Status
	if res.Tier == "" {
		res.Tier = "unknown"
	}
	if res.TierSource == "" {
		res.TierSource = "unknown"
	}

	res.Warnings = sortDedupeWarnings(warnings)
	sort.Strings(statuses)
	res.Statuses = statuses
	res.ResolutionRevision = resolutionRevision(res, opts.Config, reg, platform)
	return res, nil
}

func canonicalOr(a, b string) string {
	if a != "" {
		return workspace.CanonicalAbsolute(a)
	}
	if b != "" {
		return workspace.CanonicalAbsolute(b)
	}
	return ""
}

func mapConfigSource(s config.Source) Source {
	switch s {
	case config.SourceCLI:
		return SourceCLI
	case config.SourceConfig:
		return SourceConfig
	case config.SourceClientFallback:
		return SourceClient
	default:
		return SourceUnknown
	}
}

func displayRaw(raw string) string {
	s := sanitizeRaw(raw)
	if s == "" {
		return `"" (empty/whitespace)`
	}
	return fmt.Sprintf("%q", s)
}

func sanitizeRaw(s string) string {
	s = strings.ReplaceAll(s, "\r", "\\r")
	s = strings.ReplaceAll(s, "\n", "\\n")
	s = strings.ReplaceAll(s, "\t", "\\t")
	if len(s) > 64 {
		s = s[:64] + "..."
	}
	return s
}

func sdkVersionString(include bool, info SDKInfo) string {
	if !include {
		return ""
	}
	return info.VersionRaw
}

func sdkPathString(include bool, info SDKInfo) string {
	if !include {
		return ""
	}
	return info.Root
}

func resolutionRevision(res *ResolvedEngine, cfg config.Effective, reg *metadata.Registry, platform string) string {
	h := sha256.New()
	write := func(parts ...string) {
		for _, p := range parts {
			h.Write([]byte(p))
			h.Write([]byte{0})
		}
	}
	write("game", res.GameRoot, "ws", res.WorkspaceRoot, "cfgpath", res.ConfigPath, "cfgrevision", res.ConfigRevision)
	write("requested", res.RequestedTarget.Raw, string(res.RequestedTarget.Source), res.RequestedTarget.Status)
	write("profile", res.ProfileID, res.ProfileVersion, string(res.MatchKind), res.Confidence, fmt.Sprintf("%v", res.VersionSensitiveDiagnosticsEnabled))
	write("tier", res.Tier, res.TierSource, res.TierStatus)
	write("sdk", string(res.SDK.Status), res.SDK.Root, string(res.SDK.Source), res.SDK.VersionRaw, res.SDK.Reason)
	for _, w := range res.Warnings {
		write("warning", w.Code, w.Message, w.FieldPath, w.ConfigPath, w.RawTarget)
	}
	for _, p := range reg.Profiles() {
		write("registry", p.ProfileID, p.ReleaseVersion, p.ContentSHA256)
	}
	write("platform", platform)
	return hex.EncodeToString(h.Sum(nil))
}

// buildSDKSearchOptions derives the F07 SDK search options from resolve
// options; shared with Resolver cache validation.
func buildSDKSearchOptions(opts ResolveOptions, workspaceRoot, configScopeRoot, cwd string, env map[string]string, platform string) SDKSearchOptions {
	effSDKPath := opts.Config.Engine.SDKPath
	sdkSet := effSDKPath.Source != config.SourceDefault && effSDKPath.Source != "" &&
		(!(effSDKPath.Source == config.SourceClientFallback) || opts.LSP)
	sdkSourceStr := string(effSDKPath.Source)
	if !sdkSet {
		sdkSourceStr = ""
	}
	return SDKSearchOptions{
		FS: opts.FS, WorkspaceRoot: workspaceRoot, ConfigScopeRoot: configScopeRoot,
		CWD: cwd, LSP: opts.LSP,
		SDKPathValue: effSDKPath.Value, SDKPathSet: sdkSet, SDKPathSource: sdkSourceStr,
		DetectedSDKRoot: opts.DetectedSDKRoot, Env: env, Platform: platform,
	}
}
