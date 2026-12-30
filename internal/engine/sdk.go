package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/asimmons91/zilant/internal/version"
	"github.com/asimmons91/zilant/internal/workspace"
)

const (
	maxVersionFileBytes = 8 << 10
	maxChangelogBytes   = 64 << 10
	maxProvenanceBytes  = 16 << 10
	maxTierSignalBytes  = 16 << 10
)

type prefixReader interface {
	ReadPrefix(name string, maxBytes int) ([]byte, error)
}

func readPrefix(fsys workspace.FileSystem, path string, maxBytes int) ([]byte, error) {
	if pr, ok := fsys.(prefixReader); ok {
		return pr.ReadPrefix(path, maxBytes)
	}
	b, err := fsys.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) > maxBytes {
		b = b[:maxBytes]
	}
	return b, nil
}

// InspectSDK performs bounded read-only SDK identity inspection: only
// docs/version.txt, top of CHANGELOG-CURR.txt, and optional VERSION.txt are read.
func InspectSDK(fsys workspace.FileSystem, root string) SDKInfo {
	if fsys == nil {
		fsys = workspace.OSFS{}
	}
	root = workspace.CanonicalAbsolute(root)
	info := SDKInfo{Root: root, Status: SDKStatusInvalidVersion}
	dirInfo, err := fsys.Stat(root)
	if err != nil || !dirInfo.IsDir() {
		info.Reason = "SDK root is not a readable directory"
		return info
	}
	versionBytes, err := readPrefix(fsys, workspace.CanonicalAbsolute(filepath.Join(filepath.FromSlash(root), "docs", "version.txt")), maxVersionFileBytes)
	if err != nil {
		info.Reason = "docs/version.txt missing or unreadable"
		return info
	}
	versionText := strings.TrimSpace(strings.TrimPrefix(string(versionBytes), "\ufeff"))
	if !utf8.ValidString(versionText) {
		info.Reason = "docs/version.txt is not valid UTF-8"
		return info
	}
	v, verr := version.Parse(versionText)
	if verr != nil {
		info.Reason = "docs/version.txt: " + verr.Error()
		return info
	}
	changelogBytes, err := readPrefix(fsys, workspace.CanonicalAbsolute(filepath.Join(filepath.FromSlash(root), "CHANGELOG-CURR.txt")), maxChangelogBytes)
	if err != nil {
		info.Reason = "CHANGELOG-CURR.txt missing or unreadable"
		return info
	}
	changelogText := strings.TrimPrefix(string(changelogBytes), "\ufeff")
	top := topChangelogVersion(changelogText)
	if top == "" {
		info.Reason = "CHANGELOG-CURR.txt has no version line"
		return info
	}
	cv, cerr := version.Parse(top)
	if cerr != nil {
		info.Reason = "CHANGELOG-CURR.txt top version: " + cerr.Error()
		return info
	}
	if !v.Equal(cv) {
		info.Reason = "docs/version.txt and CHANGELOG-CURR.txt top version disagree"
		return info
	}
	info.Status = SDKStatusValid
	info.VersionRaw = v.String()
	vcopy := v
	info.Version = &vcopy
	info.ProvenanceStatus = ProvisionStatus("provenance-unavailable")
	if provBytes, err := readPrefix(fsys, workspace.CanonicalAbsolute(filepath.Join(filepath.FromSlash(root), "VERSION.txt")), maxProvenanceBytes); err == nil {
		date, git := parseBuildProvenance(string(provBytes))
		if date != "" || git != "" {
			info.BuildDate = date
			info.GitSHA = git
			info.ProvenanceStatus = ProvisionStatus("available")
		}
	}
	return info
}

func topChangelogVersion(text string) string {
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" {
			continue
		}
		line = strings.TrimSpace(strings.TrimLeft(line, "*#"))
		fields := strings.Fields(line)
		if len(fields) == 0 {
			return ""
		}
		return fields[0]
	}
	return ""
}

func parseBuildProvenance(text string) (date, git string) {
	text = strings.TrimPrefix(text, "\ufeff")
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "date:") {
			date = strings.TrimSpace(line[len("date:"):])
		}
		if strings.HasPrefix(lower, "git:") {
			git = strings.TrimSpace(line[len("git:"):])
		}
	}
	return date, git
}

type SDKSearchOptions struct {
	FS              workspace.FileSystem
	WorkspaceRoot   string
	ConfigScopeRoot string
	CWD             string
	LSP             bool
	SDKPathValue    string
	SDKPathSet      bool
	SDKPathSource   string // "config" | "client-fallback" | ...
	DetectedSDKRoot string
	Env             map[string]string
	Platform        string
}

type SDKSearchResult struct {
	Info               SDKInfo
	DetectedInvalidSDK *SDKInfo
}

func EnvFromOS() map[string]string {
	out := map[string]string{}
	for _, kv := range os.Environ() {
		if i := strings.IndexByte(kv, '='); i > 0 {
			out[kv[:i]] = kv[i+1:]
		}
	}
	return out
}

func envGet(env map[string]string, key string, platform string) string {
	if env == nil {
		return ""
	}
	if v, ok := env[key]; ok {
		return v
	}
	if platform == "windows" {
		lower := strings.ToLower(key)
		for k, v := range env {
			if strings.ToLower(k) == lower {
				return v
			}
		}
	}
	return ""
}

func isAbsPath(p string) bool {
	if filepath.IsAbs(p) {
		return true
	}
	p = strings.ReplaceAll(p, "\\", "/")
	if len(p) >= 3 && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) && p[1] == ':' && p[2] == '/' {
		return true
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "\\\\") {
		return true
	}
	return false
}

func resolvePath(raw, base string) string {
	raw = strings.ReplaceAll(raw, "\\", "/")
	if isAbsPath(raw) {
		if len(raw) >= 3 && raw[1] == ':' {
			return workspace.CanonicalRootIdentity(raw)
		}
		return workspace.CanonicalAbsolute(filepath.FromSlash(raw))
	}
	// No '~' or environment expansion: literal relative join.
	return workspace.CanonicalAbsolute(filepath.Join(filepath.FromSlash(workspace.CanonicalAbsolute(base)), filepath.FromSlash(raw)))
}

// DiscoverSDK evaluates F07 SDK source precedence with explicit-vs-opportunistic
// validity handling. First valid candidate wins; explicit configured invalid
// paths stop fallback.
func DiscoverSDK(opts SDKSearchOptions) SDKSearchResult {
	fsys := opts.FS
	if fsys == nil {
		fsys = workspace.OSFS{}
	}
	platform := opts.Platform
	if platform == "" {
		platform = runtime.GOOS
	}
	env := opts.Env
	if env == nil {
		env = EnvFromOS()
	}
	candidates := []SDKCandidate{}
	inspected := map[string]SDKInfo{}
	inspect := func(path string, source Source, explicit bool) SDKInfo {
		path = workspace.CanonicalAbsolute(path)
		if info, ok := inspected[path]; ok {
			return info
		}
		info := InspectSDK(fsys, path)
		info.Source = source
		inspected[path] = info
		return info
	}
	record := func(info SDKInfo, path string, source Source, explicit bool) SDKCandidate {
		c := SDKCandidate{Source: source, Path: workspace.CanonicalAbsolute(path), Status: info.Status, Reason: info.Reason, Explicit: explicit}
		if info.Version != nil {
			c.Version = info.VersionRaw
		}
		candidates = append(candidates, c)
		return c
	}
	finishValid := func(info SDKInfo) SDKSearchResult {
		info.Candidates = dedupeCandidates(candidates)
		return SDKSearchResult{Info: info}
	}
	finishInvalidExplicit := func(path string, source Source, info SDKInfo) SDKSearchResult {
		record(info, path, source, true)
		out := SDKInfo{
			Status: SDKStatusInvalidConfigured, Root: workspace.CanonicalAbsolute(path), Source: source,
			Reason: info.Reason, Candidates: dedupeCandidates(candidates),
		}
		return SDKSearchResult{Info: out}
	}

	// 1. Project config [engine] sdk-path (explicit).
	source := opts.SDKPathSource
	if opts.SDKPathSet && source != string(SourceClient) {
		if strings.TrimSpace(opts.SDKPathValue) == "" {
			return finishInvalidExplicit(resolvePath(opts.SDKPathValue, opts.ConfigScopeRoot), SourceConfig, SDKInfo{Status: SDKStatusInvalidConfigured, Reason: "empty configured sdk-path"})
		}
		base := opts.ConfigScopeRoot
		path := resolvePath(opts.SDKPathValue, base)
		info := inspect(path, SourceConfig, true)
		if info.Status != SDKStatusValid {
			return finishInvalidExplicit(path, SourceConfig, info)
		}
		record(info, path, SourceConfig, true)
		return finishValid(info)
	}
	// 2. LSP client setting (LSP only; CLI skips).
	if opts.SDKPathSet && source == string(SourceClient) && opts.LSP {
		if strings.TrimSpace(opts.SDKPathValue) == "" {
			return finishInvalidExplicit(resolvePath(opts.SDKPathValue, opts.WorkspaceRoot), SourceClient, SDKInfo{Status: SDKStatusInvalidConfigured, Reason: "empty client sdk-path setting"})
		}
		path := resolvePath(opts.SDKPathValue, opts.WorkspaceRoot)
		info := inspect(path, SourceClient, true)
		if info.Status != SDKStatusValid {
			return finishInvalidExplicit(path, SourceClient, info)
		}
		record(info, path, SourceClient, true)
		return finishValid(info)
	}
	// 3. Environment ZILANT_DRAGONRUBY_PATH (explicit configured).
	if envPath := envGet(env, "ZILANT_DRAGONRUBY_PATH", platform); envPath != "" {
		base := opts.CWD
		if opts.LSP {
			base = opts.WorkspaceRoot
		}
		path := resolvePath(envPath, base)
		info := inspect(path, SourceEnv, true)
		if info.Status != SDKStatusValid {
			return finishInvalidExplicit(path, SourceEnv, info)
		}
		record(info, path, SourceEnv, true)
		return finishValid(info)
	}

	var detectedInvalid *SDKInfo
	// 4. Workspace-local / vendored candidates.
	wsRoot := ""
	if opts.WorkspaceRoot != "" {
		wsRoot = workspace.CanonicalAbsolute(opts.WorkspaceRoot)
	}
	var localPaths []string
	if opts.DetectedSDKRoot != "" {
		localPaths = append(localPaths, workspace.CanonicalAbsolute(opts.DetectedSDKRoot))
	}
	if wsRoot != "" {
		for _, rel := range []string{"", ".dragonruby-sdk", "sdk/dragonruby", "vendor/dragonruby", "dragonruby"} {
			p := wsRoot
			if rel != "" {
				p = workspace.CanonicalAbsolute(filepath.Join(filepath.FromSlash(wsRoot), filepath.FromSlash(rel)))
			}
			localPaths = append(localPaths, p)
		}
	}
	seenLocal := map[string]bool{}
	for _, p := range localPaths {
		p = workspace.CanonicalAbsolute(p)
		if seenLocal[p] {
			continue
		}
		seenLocal[p] = true
		if infoStat, err := fsys.Stat(p); err != nil || !infoStat.IsDir() {
			continue
		}
		info := inspect(p, SourceWorkspace, false)
		if info.Status == SDKStatusValid {
			record(info, p, SourceWorkspace, false)
			return finishValid(info)
		}
		record(info, p, SourceWorkspace, false)
		if opts.DetectedSDKRoot != "" && p == workspace.CanonicalAbsolute(opts.DetectedSDKRoot) {
			copyInfo := info
			detectedInvalid = &copyInfo
		}
	}
	// 5. Executable on PATH: static lookup, no execution.
	pathSep := ":"
	if platform == "windows" {
		pathSep = ";"
	}
	exeNames := []string{"dragonruby"}
	if platform == "windows" {
		exeNames = []string{"dragonruby.exe", "dragonruby"}
	}
	seenPathRoot := map[string]bool{}
	for _, dir := range strings.Split(envGet(env, "PATH", platform), pathSep) {
		if dir == "" {
			continue
		}
		for _, name := range exeNames {
			exe := workspace.CanonicalAbsolute(filepath.Join(filepath.FromSlash(dir), name))
			st, err := fsys.Stat(exe)
			if err != nil || st.IsDir() {
				continue
			}
			real, rerr := fsys.RealPath(exe)
			if rerr != nil {
				real = exe
			}
			real = workspace.CanonicalAbsolute(real)
			parent := workspace.CanonicalAbsolute(filepath.Dir(filepath.FromSlash(real)))
			if seenPathRoot[parent] {
				continue
			}
			seenPathRoot[parent] = true
			info := inspect(parent, SourcePATH, false)
			if info.Status == SDKStatusValid {
				record(info, parent, SourcePATH, false)
				return finishValid(info)
			}
			record(info, parent, SourcePATH, false)
		}
	}
	// 6. Conservative per-OS standard locations (fixed table, no recursion).
	for _, loc := range standardLocations(platform, env) {
		p := workspace.CanonicalAbsolute(loc)
		if st, err := fsys.Stat(p); err != nil || !st.IsDir() {
			continue
		}
		info := inspect(p, SourceStandard, false)
		if info.Status == SDKStatusValid {
			record(info, p, SourceStandard, false)
			return finishValid(info)
		}
		record(info, p, SourceStandard, false)
	}
	// 7. None -> SDK absent (normal).
	info := SDKInfo{Status: SDKStatusAbsent, Candidates: dedupeCandidates(candidates)}
	return SDKSearchResult{Info: info, DetectedInvalidSDK: detectedInvalid}
}

func standardLocations(platform string, env map[string]string) []string {
	home := envGet(env, "HOME", platform)
	if home == "" {
		home = envGet(env, "USERPROFILE", platform)
	}
	var out []string
	switch platform {
	case "darwin":
		out = append(out, "/Applications/DragonRuby")
		if home != "" {
			out = append(out, filepath.Join(home, "Applications", "DragonRuby"), filepath.Join(home, "dragonruby"))
		}
	case "windows":
		if pf := envGet(env, "ProgramFiles", platform); pf != "" {
			out = append(out, filepath.Join(pf, "DragonRuby"))
		}
		if pf86 := envGet(env, "ProgramFiles(x86)", platform); pf86 != "" {
			out = append(out, filepath.Join(pf86, "DragonRuby"))
		}
		if local := envGet(env, "LOCALAPPDATA", platform); local != "" {
			out = append(out, filepath.Join(local, "DragonRuby"))
		}
		if profile := envGet(env, "USERPROFILE", platform); profile != "" {
			out = append(out, filepath.Join(profile, "dragonruby"))
		}
	default:
		out = append(out, "/opt/dragonruby")
		if home != "" {
			out = append(out, filepath.Join(home, "dragonruby"), filepath.Join(home, ".local", "share", "dragonruby"))
		}
	}
	seen := map[string]bool{}
	dedup := out[:0]
	for _, p := range out {
		c := workspace.CanonicalAbsolute(p)
		if !seen[c] {
			seen[c] = true
			dedup = append(dedup, c)
		}
	}
	return dedup
}

func dedupeCandidates(cands []SDKCandidate) []SDKCandidate {
	if len(cands) == 0 {
		return nil
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].Source != cands[j].Source {
			return cands[i].Source < cands[j].Source
		}
		if cands[i].Path != cands[j].Path {
			return cands[i].Path < cands[j].Path
		}
		return cands[i].Status < cands[j].Status
	})
	out := cands[:0]
	for _, c := range cands {
		if len(out) > 0 {
			p := out[len(out)-1]
			if p.Source == c.Source && p.Path == c.Path && p.Status == c.Status {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

func sdkCandidateSummary(c SDKCandidate) string {
	extra := c.Reason
	if extra == "" && c.Version != "" {
		extra = "version " + c.Version
	}
	return fmt.Sprintf("%s %s [%s]%s", c.Source, c.Path, c.Status, func() string {
		if extra == "" {
			return ""
		}
		return ": " + extra
	}())
}
