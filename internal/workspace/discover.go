package workspace

import (
	"context"
	"os"
	"path"
	"runtime"
	"sort"
	"strings"
)

type DiscoveryOptions struct {
	ExcludePatterns      []string
	IncludePatterns      []string
	AssetExcludePatterns []string
	PatternRoot          string // config scope root for relative pattern matching
	IgnoreRoot           string // workspace/config scope root for ancestor .gitignore rules (defaults to root)
	ScopeRoot            string // enclosing game/workspace root for explicit directory operands
	StartPrefix          string // optional root-relative directory prefix to scan
	AssetInventory       bool
	Layout               *Layout
	Context              context.Context
	MaxDepth             int
	MaxEntries           int
	Mode                 DiscoveryMode
	ScopeKind            ScopeKind
	Platform             string
}

type FileRecord struct {
	ID            FileID
	AbsPath       string
	RawPath       string
	Role          Role
	Language      Language
	Category      string
	AssetKind     string
	Excluded      bool
	Reason        string
	Symlink       string // resolved real path for file symlinks
	SymlinkStatus string
	Explicit      bool
	Mode          DiscoveryMode
	Size          int64
	ModTimeNanos  int64
	CaseAmbiguous bool
}

type Skipped struct {
	Path    string
	Reason  string
	Pattern string
	Source  string
}

func compilePatterns(patterns []string) IgnoreSet {
	var rules []IgnoreRule
	for _, p := range patterns {
		rules = append(rules, ParseIgnore("", "config", []byte(p))...)
	}
	return IgnoreSet{Rules: rules}
}

func (s IgnoreSet) matchConfig(rel string) bool {
	m, _ := s.Match(rel, false)
	return m
}

// loadGitignore reads dir/.gitignore applying implicit symlink scope safety;
// base is the rule base relative to the ignore root.
func loadGitignore(fsys FileSystem, dir, base, ignoreRoot string) []IgnoreRule {
	gi := CanonicalAbsolute(path.Join(dir, ".gitignore"))
	li, err := fsys.Lstat(gi)
	if err != nil || li.IsDir() {
		return nil
	}
	if li.Mode()&os.ModeSymlink != 0 {
		real, rerr := fsys.RealPath(gi)
		if rerr != nil || !IsWithinResolved(fsys, ignoreRoot, real) {
			return nil
		}
		ti, terr := fsys.Stat(gi)
		if terr != nil || ti.IsDir() {
			return nil
		}
	}
	b, err := fsys.ReadFile(gi)
	if err != nil {
		return nil
	}
	return ParseIgnore(base, gi, b)
}

// Discover walks root and returns deterministic included file records.
func Discover(fsys FileSystem, root string, opts DiscoveryOptions) ([]FileRecord, []Skipped, error) {
	root = CanonicalAbsolute(root)
	layout := DefaultLayout()
	if opts.Layout != nil {
		layout = *opts.Layout
	}
	if opts.MaxDepth <= 0 {
		opts.MaxDepth = 64
	}
	if opts.MaxEntries <= 0 {
		opts.MaxEntries = 100000
	}
	ctx := opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	patternRoot := root
	if opts.PatternRoot != "" {
		patternRoot = CanonicalAbsolute(opts.PatternRoot)
	}
	ignoreRoot := root
	if opts.IgnoreRoot != "" {
		candidate := CanonicalAbsolute(opts.IgnoreRoot)
		if IsWithin(candidate, root) {
			ignoreRoot = candidate
		}
	}
	prefix := CanonicalizeRelative(opts.StartPrefix)
	startDir := root
	if prefix != "" {
		startDir = CanonicalAbsolute(path.Join(root, prefix))
		if !IsWithin(root, startDir) {
			return nil, nil, &TargetError{Message: "scan prefix escapes scope root"}
		}
		if link, ok := SymlinkDirectoryInPath(fsys, startDir, []string{root}, root); ok {
			return nil, nil, &TargetError{Message: "directory symlink is not traversed: " + link}
		}
	}
	excludes := compilePatterns(opts.ExcludePatterns)
	includes := compilePatterns(opts.IncludePatterns)
	assetExcludes := compilePatterns(opts.AssetExcludePatterns)
	_, sdkRoot := LooksLikeSDKRoot(fsys, root)
	scopeKind := opts.ScopeKind
	if scopeKind == "" {
		if sdkRoot || rootIsGameRoot(fsys, root) {
			scopeKind = ScopeGameRoot
		} else {
			scopeKind = ScopeWorkspaceFallback
		}
	}
	mode := opts.Mode
	if mode == "" {
		if opts.AssetInventory {
			mode = ModeAssetInventory
		} else {
			mode = ModeDirectoryWalk
		}
	}
	var records []FileRecord
	var skipped []Skipped
	entryCount := 0
	matchRelFor := func(full string) string {
		if rel, ok := RelUnder(patternRoot, full); ok {
			return rel
		}
		return ""
	}
	ignoreBaseFor := func(dir string) string {
		if rel, ok := RelUnder(ignoreRoot, dir); ok {
			return rel
		}
		if rel, ok := RelUnder(root, dir); ok {
			return rel
		}
		return ""
	}
	ignoreRelFor := func(full string) string {
		if rel, ok := RelUnder(ignoreRoot, full); ok {
			return rel
		}
		return ""
	}
	// Load ancestor .gitignore files from the enclosing ignore/workspace scope
	// root down to the parent of the scan start directory.
	var preloaded []IgnoreRule
	if startDir != ignoreRoot {
		if relStart, ok := RelUnder(ignoreRoot, startDir); ok && relStart != "" {
			dir := ignoreRoot
			preloaded = append(preloaded, loadGitignore(fsys, dir, ignoreBaseFor(dir), ignoreRoot)...)
			segs := strings.Split(relStart, "/")
			for i := 0; i < len(segs)-1; i++ {
				dir = CanonicalAbsolute(path.Join(dir, segs[i]))
				preloaded = append(preloaded, loadGitignore(fsys, dir, ignoreBaseFor(dir), ignoreRoot)...)
			}
		}
	}
	var walk func(dir, relDir string, depth int, parentRules []IgnoreRule) error
	walk = func(dir, relDir string, depth int, parentRules []IgnoreRule) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > opts.MaxDepth {
			skipped = append(skipped, Skipped{Path: relDir, Reason: "limit-exceeded"})
			return nil
		}
		rules := parentRules
		if local := loadGitignore(fsys, dir, ignoreBaseFor(dir), ignoreRoot); len(local) > 0 {
			rules = append(append([]IgnoreRule{}, parentRules...), local...)
		}
		entries, err := fsys.ReadDir(dir)
		if err != nil {
			skipped = append(skipped, Skipped{Path: relDir, Reason: "unreadable-directory"})
			return nil
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			name := entry.Name()
			full := CanonicalAbsolute(path.Join(dir, name))
			rel := name
			if relDir != "" {
				rel = relDir + "/" + name
			}
			rel = CanonicalizeRelative(rel)
			entryCount++
			if entryCount > opts.MaxEntries {
				skipped = append(skipped, Skipped{Path: rel, Reason: "limit-exceeded"})
				return nil
			}
			matchRel := matchRelFor(full)
			if matchRel == "" {
				matchRel = rel
			}
			ignoreRel := ignoreRelFor(full)
			if ignoreRel == "" {
				ignoreRel = rel
			}
			linfo, lerr := fsys.Lstat(full)
			isSymlink := lerr == nil && linfo.Mode()&os.ModeSymlink != 0
			isDirEntry := entry.IsDir() && !isSymlink
			if BuiltinExcludedWithLayout(rel, isDirEntry, sdkRoot, layout) {
				skipped = append(skipped, Skipped{Path: rel, Reason: "builtin-exclude"})
				continue
			}
			if ex, rule := excludes.Match(matchRel, isDirEntry); ex {
				skipped = append(skipped, Skipped{Path: rel, Reason: "config-exclude", Pattern: rule.Pattern, Source: rule.Source})
				continue
			}
			if lerr != nil {
				reason := "unreadable"
				if entry.IsDir() {
					reason = "unreadable-directory"
				}
				skipped = append(skipped, Skipped{Path: rel, Reason: reason})
				continue
			}
			var symlinkReal, symlinkStatus string
			if isSymlink {
				targetInfo, terr := fsys.Stat(full)
				if terr != nil {
					skipped = append(skipped, Skipped{Path: rel, Reason: "broken-symlink"})
					continue
				}
				if targetInfo.IsDir() {
					skipped = append(skipped, Skipped{Path: rel, Reason: "directory-symlink"})
					continue
				}
				real, rerr := fsys.RealPath(full)
				if rerr != nil || !IsWithinResolved(fsys, root, real) {
					skipped = append(skipped, Skipped{Path: rel, Reason: "symlink-out-of-scope"})
					continue
				}
				symlinkReal = CanonicalAbsolute(real)
				symlinkStatus = "symlink-in-scope"
			}
			info, ierr := fsys.Stat(full)
			if ierr != nil {
				skipped = append(skipped, Skipped{Path: rel, Reason: "unreadable"})
				continue
			}
			if info.IsDir() {
				ignored, rule := (IgnoreSet{Rules: rules}).Match(ignoreRel, true)
				if ignored {
					allowedTraverse := false
					if len(includes.Rules) > 0 {
						allowedTraverse = includes.CouldInclude(matchRel, true)
					}
					if !allowedTraverse {
						skipped = append(skipped, Skipped{Path: rel, Reason: "gitignore", Pattern: rule.Pattern, Source: rule.Source})
						continue
					}
				}
				if err := walk(full, rel, depth+1, rules); err != nil {
					return err
				}
				continue
			}
			ignored, rule := (IgnoreSet{Rules: rules}).Match(ignoreRel, false)
			if ignored {
				included, _ := includes.Match(matchRel, false)
				if !included {
					skipped = append(skipped, Skipped{Path: rel, Reason: "gitignore", Pattern: rule.Pattern, Source: rule.Source})
					continue
				}
			}
			role, lang, category, assetKind := ClassifyWithLayout(rel, layout)
			if (opts.AssetInventory || mode == ModeAssetInventory) && role == RoleAsset {
				if ex, rule := assetExcludes.Match(matchRel, false); ex {
					skipped = append(skipped, Skipped{Path: rel, Reason: "asset-exclude", Pattern: rule.Pattern, Source: rule.Source})
					continue
				}
			}
			rec := FileRecord{
				ID:            FileID{Scope: ScopeID{Kind: scopeKind, Root: root}, Path: rel},
				AbsPath:       full,
				RawPath:       rel,
				Role:          role,
				Language:      lang,
				Category:      category,
				AssetKind:     assetKind,
				Mode:          mode,
				Size:          info.Size(),
				ModTimeNanos:  info.ModTime().UTC().UnixNano(),
				Symlink:       symlinkReal,
				SymlinkStatus: symlinkStatus,
			}
			records = append(records, rec)
		}
		return nil
	}
	if err := walk(startDir, prefix, 0, preloaded); err != nil {
		return records, skipped, err
	}
	// Deterministic order and implicit symlink real-target dedupe: prefer the real
	// path over symlinks, else the lexical-first symlink path.
	sort.Slice(records, func(i, j int) bool { return records[i].ID.Path < records[j].ID.Path })
	realFiles := map[string]bool{}
	for _, r := range records {
		if r.Symlink == "" {
			realFiles[resolvedPath(fsys, r.AbsPath)] = true
		}
	}
	seenReal := map[string]bool{}
	kept := make([]FileRecord, 0, len(records))
	for _, r := range records {
		if r.Symlink != "" {
			key := CanonicalAbsolute(r.Symlink)
			if realFiles[key] || seenReal[key] {
				skipped = append(skipped, Skipped{Path: r.RawPath, Reason: "symlink-duplicate"})
				continue
			}
			seenReal[key] = true
		}
		kept = append(kept, r)
	}
	records = kept
	// Annotate case-only ambiguous path collisions.
	caseGroups := map[string][]int{}
	for i, r := range records {
		key := strings.ToLower(r.ID.Path)
		caseGroups[key] = append(caseGroups[key], i)
	}
	for _, idxs := range caseGroups {
		if len(idxs) > 1 {
			for _, i := range idxs {
				records[i].CaseAmbiguous = true
			}
		}
	}
	sort.Slice(skipped, func(i, j int) bool {
		if skipped[i].Path != skipped[j].Path {
			return skipped[i].Path < skipped[j].Path
		}
		return skipped[i].Reason < skipped[j].Reason
	})
	return records, skipped, nil
}

func rootIsGameRoot(fsys FileSystem, root string) bool {
	_, ok := checkGameRootAt(fsys, root)
	return ok
}

func compactFields(fs []string) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		if strings.TrimSpace(f) != "" {
			out = append(out, f)
		}
	}
	return out
}

type TargetError struct{ Message string }

func (e *TargetError) Error() string { return e.Message }

type Target struct {
	Path    string
	Record  *FileRecord
	Virtual bool
	Stdin   bool
	Display string
}

// ResolveTargets resolves literal paths/globs/directories per F03/F06 rules.
// Stdin ('-') handling is performed by the CLI; callers must not pass "-".
func ResolveTargets(fsys FileSystem, cwd string, operands []string, opts DiscoveryOptions, allowed func(FileRecord) bool) ([]Target, error) {
	cwd = CanonicalAbsolute(cwd)
	if len(operands) == 0 {
		return nil, nil
	}
	layout := DefaultLayout()
	if opts.Layout != nil {
		layout = *opts.Layout
	}
	platform := opts.Platform
	if platform == "" {
		platform = runtime.GOOS
	}
	excludes := compilePatterns(opts.ExcludePatterns)
	patternRoot := cwd
	if opts.PatternRoot != "" {
		patternRoot = CanonicalAbsolute(opts.PatternRoot)
	}
	seen := map[string]bool{}
	var out []Target
	addFile := func(abs string, explicit bool, strictExcluded bool, strictUnsupported bool) error {
		abs = CanonicalAbsolute(abs)
		if link, ok := SymlinkDirectoryInPath(fsys, path.Dir(abs), []string{cwd}, opts.IgnoreRoot, opts.ScopeRoot, opts.PatternRoot, cwd); ok {
			return &TargetError{Message: "directory symlink is not traversed: " + link}
		}
		linfo, lerr := fsys.Lstat(abs)
		if lerr != nil {
			return &TargetError{Message: "path does not exist or is unreadable: " + abs}
		}
		var explicitExternal bool
		isSymlink := linfo.Mode()&os.ModeSymlink != 0
		if isSymlink {
			targetInfo, terr := fsys.Stat(abs)
			if terr != nil {
				return &TargetError{Message: "broken symlink: " + abs}
			}
			if targetInfo.IsDir() {
				return &TargetError{Message: "directory symlink is not supported: " + abs}
			}
			real, rerr := fsys.RealPath(abs)
			if rerr != nil {
				return &TargetError{Message: "unresolvable symlink: " + abs}
			}
			if gr, _ := FindGameRoot(fsys, abs); gr != nil {
				explicitExternal = !IsWithinResolved(fsys, gr.Root, real)
			} else {
				explicitExternal = !IsWithinResolved(fsys, cwd, real)
			}
		}
		info, err := fsys.Stat(abs)
		if err != nil {
			return &TargetError{Message: "path does not exist or is unreadable: " + abs}
		}
		if info.IsDir() {
			return &TargetError{Message: "expected file, found directory: " + abs}
		}
		var root string
		scopeKind := ScopeSingleFile
		if gr, ferr := FindGameRoot(fsys, abs); ferr == nil && gr != nil {
			root = gr.Root
			scopeKind = ScopeGameRoot
		} else if wr := FindWorkspaceRoot(fsys, abs); wr != "" && wr != CanonicalAbsolute(path.Dir(abs)) {
			root = wr
			scopeKind = ScopeWorkspace
		} else {
			root = CanonicalAbsolute(path.Dir(abs))
			scopeKind = ScopeSingleFile
		}
		rel, ok := RelUnder(root, abs)
		if !ok {
			root = CanonicalAbsolute(path.Dir(abs))
			rel = path.Base(abs)
			scopeKind = ScopeSingleFile
		}
		if BuiltinExcludedWithLayout(rel, false, false, layout) {
			if strictExcluded {
				return &TargetError{Message: "path is excluded by built-in rules: " + abs}
			}
			return nil
		}
		matchRel, ok := RelUnder(patternRoot, abs)
		if !ok {
			matchRel = rel
		}
		if ex, _ := excludes.Match(matchRel, false); ex {
			if strictExcluded {
				return &TargetError{Message: "path is excluded by config: " + abs}
			}
			return nil
		}
		role, lang, category, assetKind := ClassifyWithLayout(rel, layout)
		symlinkReal := ""
		symlinkStatus := ""
		if isSymlink {
			if real, derr := fsys.RealPath(abs); derr == nil {
				symlinkReal = CanonicalAbsolute(real)
			}
			if explicitExternal {
				symlinkStatus = "explicit-external-symlink"
			} else {
				symlinkStatus = "symlink-in-scope"
			}
		}
		rec := &FileRecord{
			ID:            FileID{Scope: ScopeID{Kind: scopeKind, Root: root}, Path: rel},
			AbsPath:       abs,
			RawPath:       rel,
			Role:          role,
			Language:      lang,
			Category:      category,
			AssetKind:     assetKind,
			Symlink:       symlinkReal,
			SymlinkStatus: symlinkStatus,
			Explicit:      explicit,
			Mode:          ModeExplicitFile,
			Size:          info.Size(),
			ModTimeNanos:  info.ModTime().UTC().UnixNano(),
		}
		if allowed != nil && !allowed(*rec) {
			if strictUnsupported {
				return &TargetError{Message: "unsupported file kind for this command: " + abs}
			}
			return nil
		}
		key := rec.ID.String()
		if seen[key] {
			return nil
		}
		seen[key] = true
		out = append(out, Target{Path: abs, Record: rec, Display: displayPath(cwd, abs)})
		return nil
	}
	addDir := func(absDir string, explicit bool) error {
		absDir = CanonicalAbsolute(absDir)
		if link, ok := SymlinkDirectoryInPath(fsys, absDir, []string{cwd}, opts.IgnoreRoot, opts.ScopeRoot, opts.PatternRoot, cwd); ok {
			return &TargetError{Message: "directory symlink is not traversed: " + link}
		}
		if linfo, err := fsys.Lstat(absDir); err == nil && linfo.Mode()&os.ModeSymlink != 0 {
			if info, serr := fsys.Stat(absDir); serr == nil && info.IsDir() {
				if absDir != cwd && !IsWithin(absDir, cwd) {
					return &TargetError{Message: "directory symlink is not traversed: " + absDir}
				}
			}
		}
		if _, rerr := fsys.ReadDir(absDir); rerr != nil {
			return &TargetError{Message: "cannot read directory: " + absDir}
		}
		scopeRoot := ""
		scopeKind := ScopeWorkspaceFallback
		if gr, gerr := FindGameRoot(fsys, absDir); gerr == nil && gr != nil {
			scopeRoot = gr.Root
			scopeKind = ScopeGameRoot
		} else if opts.ScopeRoot != "" && IsWithin(opts.ScopeRoot, absDir) {
			scopeRoot = CanonicalAbsolute(opts.ScopeRoot)
		} else {
			scopeRoot = absDir
		}
		prefix, ok := RelUnder(scopeRoot, absDir)
		if !ok {
			scopeRoot = absDir
			prefix = ""
		}
		sdkRoot := false
		if _, ok := LooksLikeSDKRoot(fsys, scopeRoot); ok {
			sdkRoot = true
		}
		if BuiltinExcludedWithLayout(prefix, true, sdkRoot, layout) {
			return &TargetError{Message: "path is excluded by built-in rules: " + absDir}
		}
		patternRootDir := patternRoot
		if patternRootDir == "" {
			patternRootDir = absDir
		}
		matchDir := absDir
		if rel, ok := RelUnder(patternRootDir, absDir); ok {
			matchDir = rel
		} else if rel, ok := RelUnder(scopeRoot, absDir); ok {
			matchDir = rel
		}
		if ex, _ := excludes.Match(matchDir, true); ex {
			return &TargetError{Message: "path is excluded by config: " + absDir}
		}
		walkOpts := opts
		walkOpts.Mode = ModeDirectoryWalk
		walkOpts.ScopeKind = scopeKind
		walkOpts.ScopeRoot = scopeRoot
		walkOpts.StartPrefix = prefix
		if walkOpts.IgnoreRoot != "" && IsWithin(walkOpts.IgnoreRoot, scopeRoot) {
			walkOpts.IgnoreRoot = CanonicalAbsolute(walkOpts.IgnoreRoot)
		} else {
			walkOpts.IgnoreRoot = scopeRoot
		}
		recs, _, derr := Discover(fsys, scopeRoot, walkOpts)
		if derr != nil {
			return derr
		}
		for i := range recs {
			if allowed != nil && !allowed(recs[i]) {
				continue
			}
			key := recs[i].ID.String()
			if seen[key] {
				continue
			}
			seen[key] = true
			r := recs[i]
			out = append(out, Target{Path: r.AbsPath, Record: &r, Display: displayPath(cwd, r.AbsPath)})
		}
		return nil
	}
	for _, op := range operands {
		abs := CanonicalAbsolute(joinPathFor(cwd, op, platform))
		if link, ok := SymlinkDirectoryInPath(fsys, path.Dir(abs), []string{cwd}, opts.IgnoreRoot, opts.ScopeRoot, opts.PatternRoot, cwd); ok {
			return nil, &TargetError{Message: "directory symlink is not traversed: " + link}
		}
		if _, err := fsys.Stat(abs); err == nil {
			info, _ := fsys.Stat(abs)
			if info.IsDir() {
				if err := addDir(abs, true); err != nil {
					return nil, err
				}
				continue
			}
			if err := addFile(abs, true, true, true); err != nil {
				return nil, err
			}
			continue
		}
		if hasGlobMeta(op) {
			matches, err := expandGlob(fsys, cwd, op, platform, opts.IgnoreRoot, opts.ScopeRoot, opts.PatternRoot)
			if err != nil {
				return nil, &TargetError{Message: "glob error: " + err.Error()}
			}
			if len(matches) == 0 {
				return nil, &TargetError{Message: "no files matched: " + op}
			}
			for _, m := range matches {
				info, serr := fsys.Stat(m)
				if serr != nil {
					continue
				}
				if info.IsDir() {
					if err := addDir(m, true); err != nil {
						return nil, err
					}
					continue
				}
				if err := addFile(m, true, true, false); err != nil {
					return nil, err
				}
			}
			continue
		}
		return nil, &TargetError{Message: "path does not exist: " + op}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Display != out[j].Display {
			return out[i].Display < out[j].Display
		}
		return out[i].Record.ID.String() < out[j].Record.ID.String()
	})
	return out, nil
}

func hasGlobMeta(p string) bool {
	return strings.ContainsAny(p, "*?[")
}

// expandGlob expands F03 glob patterns relative to cwd without invoking a shell.
func expandGlob(fsys FileSystem, cwd, pattern, platform string, boundaries ...string) ([]string, error) {
	pattern = ResolveOperandPathFor(cwd, pattern, platform)
	parts := strings.Split(pattern, "/")
	baseParts := []string{}
	for _, p := range parts {
		if hasGlobMeta(p) {
			break
		}
		baseParts = append(baseParts, p)
	}
	base := strings.Join(baseParts, "/")
	if base == "" {
		base = "/"
	}
	base = CanonicalAbsolute(base)
	allBoundaries := append(append([]string(nil), boundaries...), cwd)
	if link, ok := SymlinkDirectoryInPath(fsys, base, []string{cwd}, allBoundaries...); ok {
		return nil, &TargetError{Message: "directory symlink is not traversed: " + link}
	}
	patParts := parts[len(baseParts):]
	var matches []string
	var walk func(dir string, patParts []string, depth int)
	walk = func(dir string, patParts []string, depth int) {
		if depth > 64 {
			return
		}
		if len(patParts) == 0 {
			if _, err := fsys.Stat(dir); err == nil {
				matches = append(matches, dir)
			}
			return
		}
		seg := patParts[0]
		if seg == "**" {
			walk(dir, patParts[1:], depth)
			entries, err := fsys.ReadDir(dir)
			if err != nil {
				return
			}
			for _, e := range entries {
				if e.Type()&os.ModeSymlink != 0 || !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				full := CanonicalAbsolute(path.Join(dir, e.Name()))
				walk(full, patParts, depth+1)
			}
			return
		}
		entries, err := fsys.ReadDir(dir)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !matchGlobSegment(seg, e.Name()) {
				continue
			}
			full := CanonicalAbsolute(path.Join(dir, e.Name()))
			if len(patParts) == 1 {
				matches = append(matches, full)
			} else if e.IsDir() && e.Type()&os.ModeSymlink == 0 {
				walk(full, patParts[1:], depth+1)
			}
		}
	}
	walk(base, patParts, 0)
	sort.Strings(matches)
	out := matches[:0]
	for _, m := range matches {
		if len(out) == 0 || out[len(out)-1] != m {
			out = append(out, m)
		}
	}
	return out, nil
}

// ResolveStdinVirtualPath validates and canonicalizes --stdin-filepath without
// reading or requiring the path on disk.
func ResolveStdinVirtualPath(cwd, raw string) (FileRecord, error) {
	return ResolveStdinVirtualPathForPlatform(cwd, raw, runtime.GOOS)
}

// ResolveStdinVirtualPathForPlatform is the platform-aware stdin virtual path
// resolver used by the CLI entry layer.
func ResolveStdinVirtualPathForPlatform(cwd, raw, platform string) (FileRecord, error) {
	if raw == "" || strings.TrimSpace(raw) != raw || raw == "-" || strings.ContainsRune(raw, 0) {
		return FileRecord{}, &TargetError{Message: "invalid --stdin-filepath"}
	}
	if strings.HasSuffix(raw, "/") || strings.HasSuffix(raw, "\\") {
		return FileRecord{}, &TargetError{Message: "invalid --stdin-filepath: directory-like path"}
	}
	cwd = CanonicalAbsolute(cwd)
	rawSlash := strings.ReplaceAll(raw, "\\", "/")
	rawClean := path.Clean(rawSlash)
	if rawClean == "." || rawClean == ".." || rawClean == "/" || strings.HasSuffix(rawClean, "/..") || strings.HasSuffix(rawClean, "/.") {
		return FileRecord{}, &TargetError{Message: "invalid --stdin-filepath: directory-like path"}
	}
	_ = isSlashAbsolute(rawSlash)
	cleanAbs := ResolveOperandPathFor(cwd, rawSlash, platform)
	base := path.Base(CanonicalizeRelative(cleanAbs))
	if base == "" || base == "." || base == ".." || base == "/" {
		return FileRecord{}, &TargetError{Message: "invalid --stdin-filepath: directory-like path"}
	}
	display := cleanAbs
	scopeRoot := CanonicalAbsolute(path.Dir(cleanAbs))
	idPath := base
	if rel, ok := RelUnder(cwd, cleanAbs); ok && rel != "" {
		display = rel
		scopeRoot = cwd
		idPath = rel
	}
	rel := CanonicalizeRelative(display)
	if rel == "" {
		rel = base
	}
	role, lang, category, assetKind := ClassifyWithLayout(rel, DefaultLayout())
	if lang == LangUnknown {
		lang = SniffLanguageFromName(rel)
	}
	rec := FileRecord{
		ID:            FileID{Scope: ScopeID{Kind: ScopeStdinVirtual, Root: scopeRoot}, Path: idPath},
		AbsPath:       cleanAbs,
		RawPath:       display,
		Role:          role,
		Language:      lang,
		Category:      category,
		AssetKind:     assetKind,
		Explicit:      true,
		Mode:          ModeExplicitFile,
		SymlinkStatus: "virtual",
	}
	return rec, nil
}

// SniffLanguageFromName classifies by filename only (never reads disk); used
// for virtual stdin paths.
func SniffLanguageFromName(rel string) Language {
	lower := strings.ToLower(rel)
	switch {
	case strings.HasSuffix(lower, ".rb"):
		return LangRuby
	case strings.HasSuffix(lower, ".rbc"):
		return LangRBC
	case strings.HasSuffix(lower, ".rbs"):
		return LangRBS
	case strings.HasSuffix(lower, ".hlsl") || strings.HasSuffix(lower, ".glsl"):
		return LangHLSL
	case strings.HasSuffix(lower, ".toml"):
		return LangTOML
	case strings.HasSuffix(lower, ".txt"):
		return LangConfig
	default:
		return LangUnknown
	}
}

// CwdTargets implements F03 no-operand behavior for lint/fmt.
func CwdTargets(fsys FileSystem, cwd, workspaceRoot string) ([]string, []GameRoot, error) {
	cwd = CanonicalAbsolute(cwd)
	if gr, err := FindGameRoot(fsys, cwd); err == nil && gr != nil {
		return []string{gr.Root}, []GameRoot{*gr}, nil
	}
	ws := CanonicalAbsolute(workspaceRoot)
	if workspaceRoot == "" {
		ws = FindWorkspaceRoot(fsys, cwd)
	}
	roots, err := ResolveGameRoots(fsys, ws, nil)
	if err != nil {
		return nil, nil, err
	}
	if len(roots) == 0 {
		return nil, nil, &TargetError{Message: "no game root found; run inside a game root or pass explicit target paths"}
	}
	var ops []string
	for _, gr := range roots {
		ops = append(ops, gr.Root)
	}
	return ops, roots, nil
}

// ConfigPackagingRisk reports whether configPath lies inside gameRoot (and is
// therefore packaged by DragonRuby, per the verified F01-GAP-12 spike).
func ConfigPackagingRisk(configPath, gameRoot string) bool {
	if configPath == "" || gameRoot == "" {
		return false
	}
	rel, ok := RelUnder(gameRoot, configPath)
	return ok && rel != ""
}
