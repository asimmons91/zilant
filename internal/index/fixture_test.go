package index

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/engine"
	"github.com/asimmons91/zilant/internal/loadgraph"
	"github.com/asimmons91/zilant/internal/typecheck"
	"github.com/asimmons91/zilant/internal/workspace"
)

const fixturePrefix = "/fixture-workspace"

func loadFixtureTree(t *testing.T) map[string][]byte {
	t.Helper()
	root := filepath.Join("..", "..", "testdata", "fixtures", "f19")
	files := map[string][]byte{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Name() == "manifest.yaml" || d.Name() == "expectations.json" || d.Name() == "coverage.json" {
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		files[filepath.ToSlash(rel)] = b
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("F19 fixture tree is empty")
	}
	return files
}

func fixtureFS(files map[string][]byte) *workspace.MapFS {
	fs := workspace.NewMapFS()
	// Ensure root directories exist in the virtual filesystem.
	fs.AddDir(fixturePrefix)
	fs.AddDir(fixturePrefix + "/workspace")
	fs.AddDir(fixturePrefix + "/workspace/game-a")
	fs.AddDir(fixturePrefix + "/workspace/game-a/nested")
	fs.AddDir(fixturePrefix + "/workspace/game-b")
	fs.AddDir(fixturePrefix + "/workspace/fallback")
	keys := make([]string, 0, len(files))
	for rel := range files {
		keys = append(keys, rel)
	}
	sort.Strings(keys)
	for _, rel := range keys {
		fs.AddFile(fixturePrefix+"/"+rel, string(files[rel]))
	}
	return fs
}

func fixtureEngine() *engine.ResolvedEngine {
	return &engine.ResolvedEngine{
		ProfileID: "dragonruby-7.25", ProfileVersion: "7.25",
		Confidence: "exact", MatchKind: engine.MatchExact,
		Tier: "indie", TierSource: "config", TierStatus: "configured",
	}
}

func fixtureTypeEnvironment(t *testing.T, files map[string][]byte) *typecheck.Environment {
	t.Helper()
	var rbsFiles, rubyFiles []typecheck.File
	for rel, b := range files {
		const rootRel = "workspace/game-a/"
		if !strings.HasPrefix(rel, rootRel) || strings.HasPrefix(rel, rootRel+"nested/") {
			continue
		}
		scopeRel := strings.TrimPrefix(rel, rootRel)
		switch {
		case strings.HasSuffix(scopeRel, ".rb"):
			rubyFiles = append(rubyFiles, typecheck.File{Path: scopeRel, Content: b})
		case strings.HasSuffix(scopeRel, ".rbs"):
			if strings.HasPrefix(scopeRel, "sig/") || workspace.MatchGlob("custom_rbs/*.rbs", scopeRel) {
				rbsFiles = append(rbsFiles, typecheck.File{Path: scopeRel, Content: b})
			}
		}
	}
	sort.Slice(rbsFiles, func(i, j int) bool { return rbsFiles[i].Path < rbsFiles[j].Path })
	sort.Slice(rubyFiles, func(i, j int) bool { return rubyFiles[i].Path < rubyFiles[j].Path })
	env, err := typecheck.Build(context.Background(), typecheck.Options{
		ProfileID: "dragonruby-7.25", RBSFiles: rbsFiles, RubyFiles: rubyFiles,
	})
	if err != nil {
		t.Fatal(err)
	}
	return env
}

func fixtureOptions(t *testing.T, files map[string][]byte) Options {
	return Options{
		Engine:          fixtureEngine(),
		TypeEnvironment: fixtureTypeEnvironment(t, files),
		ConfigRBSPaths:  []string{"custom_rbs/*.rbs"},
		LoadGraphOptions: loadgraph.Options{
			ExplicitTests: []string{"tests/foo_tests.rb"},
		},
	}
}

func buildFixtureSet(t *testing.T) (*IndexSet, map[string][]byte, *workspace.MapFS) {
	t.Helper()
	files := loadFixtureTree(t)
	fsys := fixtureFS(files)
	set, err := BuildWorkspace(context.Background(), fsys, fixturePrefix+"/workspace", fixtureOptions(t, files))
	if err != nil {
		t.Fatal(err)
	}
	return set, files, fsys
}
