package config

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/workspace"
)

// ConfigDiscovery describes resolved config/scope placement for one game root.
type ConfigDiscovery struct {
	GameRoot       string
	WorkspaceRoot  string
	ConfigPath     string
	Found          bool
	ScopeRoot      string
	InsideGameRoot bool
	PackagingRisk  bool
	Misplaced      []string
}

// DiscoverConfig performs F04-R7 discovery plus misplaced/packaging metadata.
func DiscoverConfig(fsys workspace.FileSystem, gameRoot, workspaceRoot string) (ConfigDiscovery, error) {
	game := workspace.CanonicalAbsolute(gameRoot)
	ws := ""
	if workspaceRoot != "" {
		ws = workspace.CanonicalAbsolute(workspaceRoot)
	}
	out := ConfigDiscovery{GameRoot: game, WorkspaceRoot: ws}
	path, err := Discover(fsys, game, ws)
	if err == nil {
		out.Found = true
		out.ConfigPath = path
		out.ScopeRoot = workspace.ConfigScopeRoot(path)
		out.PackagingRisk = workspace.ConfigPackagingRisk(path, game)
		out.InsideGameRoot = out.PackagingRisk
	} else if err != os.ErrNotExist {
		return out, err
	} else {
		if ws != "" {
			out.ScopeRoot = ws
		} else {
			out.ScopeRoot = game
		}
	}
	out.Misplaced = findMisplacedConfigs(fsys, game)
	return out, nil
}

func findMisplacedConfigs(fsys workspace.FileSystem, gameRoot string) []string {
	gameRoot = workspace.CanonicalAbsolute(gameRoot)
	layout := workspace.DefaultLayout()
	var out []string
	var walk func(dir, relDir string, depth int)
	walk = func(dir, relDir string, depth int) {
		if depth > 64 {
			return
		}
		entries, err := fsys.ReadDir(dir)
		if err != nil {
			return
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, e := range entries {
			name := e.Name()
			full := workspace.CanonicalAbsolute(filepath.Join(filepath.FromSlash(dir), name))
			rel := name
			if relDir != "" {
				rel = relDir + "/" + name
			}
			rel = workspace.CanonicalizeRelative(rel)
			if e.Type()&os.ModeSymlink != 0 {
				continue
			}
			if e.IsDir() {
				if workspace.BuiltinExcludedWithLayout(rel, true, false, layout) {
					continue
				}
				walk(full, rel, depth+1)
				continue
			}
			if name == "zilant.toml" && rel != "zilant.toml" {
				out = append(out, full)
			}
		}
	}
	walk(gameRoot, "", 0)
	sort.Strings(out)
	return out
}

// MisplacedDiagnostics converts misplaced config paths into warning diagnostics.
func MisplacedDiagnostics(discovery ConfigDiscovery) []diag.Diagnostic {
	var out []diag.Diagnostic
	for _, p := range discovery.Misplaced {
		out = append(out, diag.Diagnostic{
			Path: p,
			Range: diag.Range{
				Start: diag.Pos{Line: 1, Column: 1},
				End:   diag.Pos{Line: 1, Column: 1},
			},
			Severity: diag.SeverityWarning,
			Code:     "config/misplaced",
			Message:  fmtMisplaced(),
			Provider: "config",
			KeyPath:  "zilant.toml",
		})
	}
	return out
}

func fmtMisplaced() string {
	return "zilant.toml is in a subdirectory of a game root and is not used for that game root; place it at the game root or an enclosing config scope"
}

// RelativeConfigDisplay renders a config path relative to cwd when possible.
func RelativeConfigDisplay(cwd, p string) string {
	if p == "" {
		return ""
	}
	if rel, ok := workspace.RelUnder(workspace.CanonicalAbsolute(cwd), workspace.CanonicalAbsolute(p)); ok {
		if rel == "" {
			return "."
		}
		return strings.TrimPrefix(rel, "./")
	}
	return workspace.CanonicalAbsolute(p)
}
