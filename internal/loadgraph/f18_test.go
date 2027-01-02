package loadgraph

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/asimmons91/zilant/internal/engine"
	"github.com/asimmons91/zilant/internal/golden"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/syntax"
	"github.com/asimmons91/zilant/internal/workspace"
)

func newMapFS(files map[string]string) *workspace.MapFS {
	fsys := workspace.NewMapFS()
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		fsys.AddFile(p, files[p])
	}
	return fsys
}

func buildTestSnapshot(t *testing.T, files map[string]string, root string, opts Options) (*Snapshot, workspace.Snapshot) {
	t.Helper()
	fsys := newMapFS(files)
	if opts.Context == nil {
		opts.Context = context.Background()
	}
	ws, err := workspace.BuildSnapshot(fsys, root, workspace.DiscoveryOptions{Context: opts.Context, Layout: opts.Layout})
	if err != nil {
		t.Fatalf("workspace snapshot: %v", err)
	}
	snap, err := Build(context.Background(), fsys, ws, opts)
	if err != nil {
		t.Fatalf("loadgraph build: %v", err)
	}
	return snap, ws
}

func findPathNode(t *testing.T, g *LoadGraph, rel string) FileNode {
	t.Helper()
	for _, n := range g.Files() {
		if n.ID.Path == rel {
			return n
		}
	}
	t.Fatalf("file %q not found in graph %+v", rel, g.Files())
	return FileNode{}
}

func callForPath(t *testing.T, g *LoadGraph, rel, raw string) CallRecord {
	t.Helper()
	for _, c := range g.Calls() {
		if c.Source.Path == rel && c.RawPath == raw {
			return c
		}
	}
	t.Fatalf("call %s raw %q not found in %+v", rel, raw, g.Calls())
	return CallRecord{}
}

func TestF18BasicGraphRolesExtractionResolutionAndReachability(t *testing.T) {
	files := map[string]string{
		"/ws/game/app/main.rb":        "require 'app/a'\nrequire_relative 'helper'\nrequire \"lib/\" + \"util\"\n",
		"/ws/game/app/a.rb":           "require 'app/b'\n",
		"/ws/game/app/b.rb":           "puts :b\n",
		"/ws/game/app/helper.rb":      "require_relative 'b'\n",
		"/ws/game/lib/util.rb":        "puts :util\n",
		"/ws/game/app/repl.rb":        "require 'app/only_repl'\n",
		"/ws/game/app/only_repl.rb":   "puts :repl\n",
		"/ws/game/tests/foo_tests.rb": "require 'app/test_helper'\n",
		"/ws/game/app/test_helper.rb": "puts :test\n",
		"/ws/game/sig/game.rbs":       "class Foo\nend\n",
	}
	snap, _ := buildTestSnapshot(t, files, "/ws", Options{ExplicitTests: []string{"tests/foo_tests.rb"}})
	if snap.GraphCount() != 1 {
		t.Fatalf("graphs = %d", snap.GraphCount())
	}
	g, ok := snap.GraphForRoot("/ws/game")
	if !ok {
		t.Fatal("game graph missing")
	}
	if g.RootStatus() != string(workspace.RootConfirmed) || g.NoGameRoot() {
		t.Fatalf("root status = %q noGameRoot=%v", g.RootStatus(), g.NoGameRoot())
	}
	br := g.BootRoot()
	if !br.HasSelected || br.Selected.Path != "app/main.rb" || br.Status != BootRootConfirmed {
		t.Fatalf("boot root = %+v", br)
	}
	// Roles per DESIGN 3.6 and preserved non-Ruby role.
	wantRoles := map[string]workspace.Role{
		"app/main.rb":        workspace.RoleBootEntry,
		"app/a.rb":           workspace.RoleOrdinary,
		"app/b.rb":           workspace.RoleOrdinary,
		"app/helper.rb":      workspace.RoleOrdinary,
		"lib/util.rb":        workspace.RoleOrdinary,
		"app/repl.rb":        workspace.RoleConditionalSpecial,
		"tests/foo_tests.rb": workspace.RoleAutoTest,
		"sig/game.rbs":       workspace.RoleRBS,
	}
	for rel, role := range wantRoles {
		n := findPathNode(t, g, rel)
		if n.Role != role {
			t.Errorf("role %s = %q want %q", rel, n.Role, role)
		}
	}
	if n := findPathNode(t, g, "tests/foo_tests.rb"); !n.ExplicitTest || n.EffectiveRole() != workspace.RoleExplicitTest {
		t.Fatalf("explicit test node = %+v", n)
	}
	if len(g.FilesByRole(workspace.RoleExplicitTest)) != 1 {
		t.Fatalf("explicit-test role files = %+v", g.FilesByRole(workspace.RoleExplicitTest))
	}
	if len(g.RubyFiles()) != 9 {
		t.Fatalf("ruby files = %d", len(g.RubyFiles()))
	}
	// Call extraction/folding.
	aCall := callForPath(t, g, "app/main.rb", "app/a")
	if aCall.Status != CallExtracted || aCall.Callee != CalleeRequire || aCall.ArgForm != ArgStringLiteral || !aCall.Unconditional {
		t.Fatalf("a call = %+v", aCall)
	}
	if aCall.Resolution == nil || aCall.Resolution.Status != TargetResolved || aCall.Resolution.TargetPath != "app/a.rb" {
		t.Fatalf("a resolution = %+v", aCall.Resolution)
	}
	foldCall := callForPath(t, g, "app/main.rb", "lib/util")
	if foldCall.ArgForm != ArgConcat || foldCall.Resolution.Status != TargetResolved || foldCall.Resolution.TargetPath != "lib/util.rb" {
		t.Fatalf("fold call = %+v res=%+v", foldCall, foldCall.Resolution)
	}
	helperCall := callForPath(t, g, "app/main.rb", "helper")
	if helperCall.Callee != CalleeRequireRelative || helperCall.Resolution == nil ||
		helperCall.Resolution.Base != "containing-file" || helperCall.Resolution.TargetPath != "app/helper.rb" {
		t.Fatalf("helper call = %+v res=%+v", helperCall, helperCall.Resolution)
	}
	// Boot reachability includes main + confirmed unconditional chain only.
	wantBoot := []string{"app/a.rb", "app/b.rb", "app/helper.rb", "app/main.rb", "lib/util.rb"}
	if got := filePaths(g.BootReachable()); !reflect.DeepEqual(got, wantBoot) {
		t.Fatalf("boot reachable = %v want %v", got, wantBoot)
	}
	// Explicit-test reachability is separate and never adds boot reachability.
	explicit, ok := g.ExplicitTestReachable("tests/foo_tests.rb")
	if !ok {
		t.Fatal("explicit test root missing")
	}
	wantExplicit := []string{"app/test_helper.rb", "tests/foo_tests.rb"}
	if got := filePaths(explicit); !reflect.DeepEqual(got, wantExplicit) {
		t.Fatalf("explicit reachable = %v want %v", got, wantExplicit)
	}
	if got := filePaths(g.CombinedReachable()); !reflect.DeepEqual(got, []string{"app/a.rb", "app/b.rb", "app/helper.rb", "app/main.rb", "app/test_helper.rb", "lib/util.rb", "tests/foo_tests.rb"}) {
		t.Fatalf("combined reachable = %v", got)
	}
	brInfo := g.Reachability(findPathNode(t, g, "app/a.rb").ID)
	if brInfo.Status != ReachabilityReachable || !brInfo.BootReachable || len(brInfo.ExplicitRoots) != 0 {
		t.Fatalf("app/a reachability = %+v", brInfo)
	}
	// Conditional-special and auto-test files are indexable but not boot-reachable.
	for _, rel := range []string{"app/repl.rb", "app/only_repl.rb", "tests/foo_tests.rb", "app/test_helper.rb"} {
		info := g.Reachability(findPathNode(t, g, rel).ID)
		if info.BootReachable {
			t.Fatalf("%s must not be boot reachable: %+v", rel, info)
		}
	}
	// Edges: confirmed boot chain + confirmed explicit-test edge.
	if edges := g.ConfirmedBootEdges(); len(edges) != 5 {
		t.Fatalf("confirmed boot edges = %+v", edges)
	}
	exEdges := g.ConfirmedExplicitTestEdges()
	if len(exEdges) != 1 || exEdges[0].RootContext != "explicit-test:tests/foo_tests.rb" {
		t.Fatalf("explicit test edges = %+v", exEdges)
	}
	if len(g.ConfirmedExplicitTestEdges("explicit-test:tests/foo_tests.rb")) != 1 {
		t.Fatal("explicit edge root filter failed")
	}
	// Call-site span exact.
	for _, c := range g.CallsForFile(findPathNode(t, g, "app/main.rb").ID) {
		rawSpan := syntax.Span{Start: c.Span.Start, End: c.Span.End}
		if rawSpan.End <= rawSpan.Start {
			t.Fatalf("empty span for call %+v", c)
		}
	}
	cov := g.Coverage()
	if cov.Files != 10 || cov.RubyFiles != 9 || cov.Calls != 7 || cov.Edges != 7 {
		t.Fatalf("coverage = %+v", cov)
	}
	if cov.Roles[string(workspace.RoleExplicitTest)] != 1 || cov.Roles[string(workspace.RoleConditionalSpecial)] != 1 {
		t.Fatalf("role coverage = %+v", cov.Roles)
	}
}

func TestF18ConditionalContextsAndUnknownSilence(t *testing.T) {
	src := strings.Join([]string{
		"require 'app/ok'",
		"if cond",
		"  require 'app/if_target'",
		"end",
		"unless cond",
		"  require 'app/unless_target'",
		"end",
		"case x",
		"when 1 then require 'app/case_target'",
		"end",
		"require 'app/modifier_target' if cond",
		"cond && require('app/and_target')",
		"def run",
		"  require 'app/method_target'",
		"end",
		"2.times do",
		"  require 'app/block_target'",
		"end",
		"while cond",
		"  require 'app/loop_target'",
		"end",
		"begin",
		"  puts :ok",
		"rescue",
		"  require 'app/rescue_target'",
		"ensure",
		"  require 'app/ensure_target'",
		"end",
		"require x",
		"require \"app/#{dynamic}\"",
		"require %q(app/percent)",
		"require 'a', 'b'",
		"require(*paths)",
		"require key: 'x'",
		"Kernel.require 'app/kernel_target'",
		"Object.require_relative 'app/object_target'",
		"obj.require 'app/obj_target'",
		"File.join('app', 'x')",
		"require File.join('app', 'x')",
		"require_relative 'ok'",
		"require()",
		"",
	}, "\n")
	files := map[string]string{
		"/ws/game/app/main.rb": src,
		"/ws/game/app/ok.rb":   "", "/ws/game/app/if_target.rb": "",
		"/ws/game/app/unless_target.rb": "", "/ws/game/app/case_target.rb": "",
		"/ws/game/app/modifier_target.rb": "", "/ws/game/app/and_target.rb": "",
		"/ws/game/app/method_target.rb": "", "/ws/game/app/block_target.rb": "",
		"/ws/game/app/loop_target.rb": "", "/ws/game/app/rescue_target.rb": "",
		"/ws/game/app/ensure_target.rb": "",
	}
	snap, _ := buildTestSnapshot(t, files, "/ws", Options{})
	g, _ := snap.GraphForRoot("/ws/game")
	if got := filePaths(g.BootReachable()); !reflect.DeepEqual(got, []string{"app/main.rb", "app/ok.rb"}) {
		t.Fatalf("boot reachable = %v", got)
	}
	conditionalTargets := map[string]string{
		"app/if_target.rb": "conditional", "app/unless_target.rb": "conditional",
		"app/case_target.rb": "conditional", "app/modifier_target.rb": "conditional",
		"app/and_target.rb": "conditional", "app/method_target.rb": "method",
		"app/block_target.rb": "block", "app/loop_target.rb": "loop",
		"app/rescue_target.rb": "rescue", "app/ensure_target.rb": "ensure",
	}
	condEdges := g.ConditionalCandidates()
	if len(condEdges) != len(conditionalTargets) {
		t.Fatalf("conditional edges = %d: %+v", len(condEdges), condEdges)
	}
	for _, e := range condEdges {
		if e.Kind != EdgeConditionalCandidate || e.Target.Path == "" {
			t.Fatalf("bad conditional edge %+v", e)
		}
		reason, ok := conditionalTargets[e.Target.Path]
		if !ok {
			t.Fatalf("unexpected conditional target %q", e.Target.Path)
		}
		if len(e.ContextReasons) == 0 || e.ContextReasons[0] != reason {
			t.Errorf("target %s context reasons = %v want %q", e.Target.Path, e.ContextReasons, reason)
		}
		info := g.Reachability(e.Target)
		if info.Status != ReachabilityConditionalCandidate || !info.Conditional {
			t.Errorf("conditional target %s reachability = %+v", e.Target.Path, info)
		}
	}
	if got := filePaths(g.ConditionalCandidateFiles()); !reflect.DeepEqual(got, sortPaths(mapKeys(conditionalTargets))) {
		t.Fatalf("conditional files = %v", got)
	}
	// Unknown/dynamic/unrecognized calls produce skip records, no edge/diagnostic.
	skipped := g.SkippedCalls()
	if len(skipped) != 11 {
		t.Fatalf("skipped calls = %d: %+v", len(skipped), skipped)
	}
	statuses := map[CallStatus]int{}
	for _, c := range skipped {
		statuses[c.Status]++
		if len(g.EdgesForCall(c.ID)) != 0 {
			t.Fatalf("skipped call has edge: %+v", c)
		}
	}
	if statuses[CallUnknown] == 0 || statuses[CallUnrecognizedReceiver] == 0 || statuses[CallInvalidArguments] == 0 {
		t.Fatalf("skip statuses = %+v", statuses)
	}
	// Dynamic paths never get Resolution target records.
	for _, c := range g.Calls() {
		if c.Status != CallExtracted && c.Resolution != nil {
			t.Fatalf("skipped call got resolution: %+v", c)
		}
	}
	// No diagnostics are exposed by the loadgraph API.
	cov := g.Coverage()
	if cov.CallsByStatus[string(CallUnknown)] == 0 || cov.ConditionalCalls != len(conditionalTargets) {
		t.Fatalf("coverage = %+v", cov)
	}
}

func mapKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func sortPaths(in []string) []string {
	for i := 1; i < len(in); i++ {
		for j := i; j > 0 && in[j] < in[j-1]; j-- {
			in[j], in[j-1] = in[j-1], in[j]
		}
	}
	return in
}

var _ = json.Marshal
var _ = fmt.Sprintf
var _ = os.ReadFile
var _ = filepath.Join
var _ = golden.Assert
var _ = sync.WaitGroup{}

func TestF18ResolutionMatrixAndStatuses(t *testing.T) {
	indexed := []string{
		"app/foo.rb", "app/foo.rbc", "app/only.rb", "app/rbonly.rbc",
		"app/foo.rbc/inner.rbc", "app/foo.rb/inner.rbc",
		"lib/x.js.rb", "lib/y.js.rbc", "foo.txt.rb", "shaders/a.hlsl",
		"app/main.rb", "app/sub/a.rb", "app/sub/b.rb", "app/c.rb", "app/dir.rbc/z.rbc",
		"app/dir.rb/z.rb", "app/dir.rb/z.rbc",
	}
	cases := []struct {
		name                string
		raw, callee, source string
		status              TargetStatus
		target              string
		candidates          []string
		shader              bool
		base                string
		reason              string
	}{
		{"ext omitted prefers rbc", "app/foo", "require", "", TargetCompiledTarget, "app/foo.rbc", []string{"app/foo.rb", "app/foo.rbc"}, false, "game-root", ""},
		{"ext rb with both prefers rbc", "app/foo.rb", "require", "", TargetCompiledTarget, "app/foo.rbc", []string{"app/foo.rb", "app/foo.rbc"}, false, "game-root", ""},
		{"ext rb only resolves", "app/only.rb", "require", "", TargetResolved, "app/only.rb", []string{"app/only.rb", "app/only.rbc"}, false, "game-root", ""},
		{"ext omitted only rbc", "app/rbonly", "require", "", TargetCompiledTarget, "app/rbonly.rbc", []string{"app/rbonly.rb", "app/rbonly.rbc"}, false, "game-root", ""},
		{"input rbc prefers compiled", "app/foo.rbc", "require", "", TargetCompiledTarget, "app/foo.rbc", []string{"app/foo.rb", "app/foo.rbc"}, false, "game-root", ""},
		{"embedded rbc gsub", "app/foo.rbc/inner.rbc", "require", "", TargetCompiledTarget, "app/foo.rb/inner.rbc", []string{"app/foo.rb/inner.rb", "app/foo.rb/inner.rbc"}, false, "game-root", ""},
		{"embedded rbc multiple", "app/dir.rbc/z.rbc", "require", "", TargetCompiledTarget, "app/dir.rb/z.rbc", []string{"app/dir.rb/z.rb", "app/dir.rb/z.rbc"}, false, "game-root", ""},
		{"non-rb extension appends", "lib/x.js", "require", "", TargetResolved, "lib/x.js.rb", []string{"lib/x.js.rb", "lib/x.js.rbc"}, false, "game-root", ""},
		{"non-rb extension rbc", "lib/y.js", "require", "", TargetCompiledTarget, "lib/y.js.rbc", []string{"lib/y.js.rb", "lib/y.js.rbc"}, false, "game-root", ""},
		{"txt appends", "foo.txt", "require", "", TargetResolved, "foo.txt.rb", []string{"foo.txt.rb", "foo.txt.rbc"}, false, "game-root", ""},
		{"lexical dot clean", "./app/../app/only.rb", "require", "", TargetResolved, "app/only.rb", []string{"app/only.rb", "app/only.rbc"}, false, "game-root", ""},
		{"relative containing dir", "b", "require_relative", "app/sub/a.rb", TargetResolved, "app/sub/b.rb", []string{"app/sub/b.rb", "app/sub/b.rbc"}, false, "containing-file", ""},
		{"relative parent dotdot", "../c", "require_relative", "app/sub/a.rb", TargetResolved, "app/c.rb", []string{"app/c.rb", "app/c.rbc"}, false, "containing-file", ""},
		{"relative fallback app main", "foo", "require_relative", "", TargetCompiledTarget, "app/foo.rbc", []string{"app/foo.rb", "app/foo.rbc"}, false, "fallback-app-main", ""},
		{"case exact missing", "App/Only", "require", "", TargetMissingTarget, "", []string{"App/Only.rb", "App/Only.rbc"}, false, "game-root", "no-candidate-exists"},
		{"missing candidates", "missing/x", "require", "", TargetMissingTarget, "", []string{"missing/x.rb", "missing/x.rbc"}, false, "game-root", "no-candidate-exists"},
		{"out of root require", "../escape", "require", "", TargetOutOfRoot, "", nil, false, "game-root", "lexical-escape"},
		{"out of root relative", "../../escape", "require_relative", "app/main.rb", TargetOutOfRoot, "", nil, false, "containing-file", "lexical-escape"},
		{"absolute slash", "/app/main.rb", "require", "", TargetAbsolute, "", nil, false, "game-root", "absolute-path"},
		{"absolute drive", "C:/game/app/main.rb", "require", "", TargetAbsolute, "", nil, false, "game-root", "drive-path"},
		{"absolute drive relative", "C:app/main.rb", "require", "", TargetAbsolute, "", nil, false, "game-root", "drive-path"},
		{"absolute unc", "//server/share/app/main.rb", "require", "", TargetAbsolute, "", nil, false, "game-root", "unc-path"},
		{"absolute tilde", "~/app/main.rb", "require", "", TargetAbsolute, "", nil, false, "game-root", "tilde-path"},
		{"backslash separator", `app\main.rb`, "require", "", TargetUnsupported, "", nil, false, "game-root", "backslash-separator"},
		{"hlsl shader target", "shaders/a.hlsl", "require", "", TargetUnsupported, "", []string{"shaders/a.hlsl"}, true, "game-root", "hlsl-shader-target"},
		{"hlsl relative target", "shaders/a.hlsl", "require_relative", "app/main.rb", TargetUnsupported, "", []string{"app/shaders/a.hlsl"}, true, "containing-file", "hlsl-shader-target"},
		{"empty path", "", "require", "", TargetUnsupported, "", nil, false, "game-root", "empty-path"},
		{"trailing separator", "app/foo/", "require", "", TargetUnsupported, "", nil, false, "game-root", "trailing-separator"},
		{"nul path", "app/\x00x", "require", "", TargetUnsupported, "", nil, false, "game-root", "invalid-path-characters"},
		{"unsupported callee", "app/foo", "load", "", TargetUnknown, "", nil, false, "game-root", "unsupported-callee"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := ResolveRequire(tc.raw, tc.callee, tc.source, indexed)
			if res.Status != tc.status || res.TargetPath != tc.target || res.ShaderTarget != tc.shader ||
				res.Base != tc.base || (tc.reason != "" && res.Reason != tc.reason) {
				t.Fatalf("ResolveRequire(%q,%q,%q) = %+v, want status=%s target=%s shader=%v base=%s reason=%s",
					tc.raw, tc.callee, tc.source, res, tc.status, tc.target, tc.shader, tc.base, tc.reason)
			}
			if !reflect.DeepEqual(res.Candidates, tc.candidates) {
				t.Fatalf("candidates = %v want %v", res.Candidates, tc.candidates)
			}
			if (res.Status == TargetResolved || res.Status == TargetCompiledTarget) && !res.HasTarget {
				t.Fatalf("resolved result lacks HasTarget: %+v", res)
			}
			if res.Status != TargetResolved && res.Status != TargetCompiledTarget && res.Status != TargetUnsupported && !res.HasTarget {
				// no target expected for missing/absolute/out-of-root/unknown
			}
		})
	}
	// Graph behavior: missing/out-of-root/absolute/unsupported statuses produce
	// call records but no edges and no diagnostics.
	mainSrc := strings.Join([]string{
		"require 'app/missing'",
		"require '../escape'",
		"require '/abs/path'",
		"require 'shaders/a.hlsl'",
		"require 'app/ok'",
		"",
	}, "\n")
	files := map[string]string{
		"/ws/game/app/main.rb":    mainSrc,
		"/ws/game/app/ok.rb":      "puts :ok\n",
		"/ws/game/shaders/a.hlsl": "float4 main() : SV_Target { return 0; }\n",
	}
	snap, _ := buildTestSnapshot(t, files, "/ws", Options{})
	g, _ := snap.GraphForRoot("/ws/game")
	unresolved := g.UnresolvedCalls()
	if len(unresolved) != 4 {
		t.Fatalf("unresolved calls = %d: %+v", len(unresolved), unresolved)
	}
	statuses := map[TargetStatus]bool{}
	for _, c := range unresolved {
		if c.Status != CallExtracted || c.Resolution == nil {
			t.Fatalf("unresolved call shape = %+v", c)
		}
		statuses[c.Resolution.Status] = true
		if len(c.Resolution.Candidates) == 0 && !c.Resolution.ShaderTarget && c.Resolution.Status != TargetAbsolute && c.Resolution.Status != TargetOutOfRoot {
			t.Errorf("missing candidates for %+v", c.Resolution)
		}
		if len(g.EdgesForCall(c.ID)) != 0 {
			t.Fatalf("unresolved call produced edge: %+v", c)
		}
	}
	if !statuses[TargetMissingTarget] || !statuses[TargetOutOfRoot] || !statuses[TargetAbsolute] || !statuses[TargetUnsupported] {
		t.Fatalf("unresolved statuses = %+v", statuses)
	}
	if got := filePaths(g.BootReachable()); !reflect.DeepEqual(got, []string{"app/main.rb", "app/ok.rb"}) {
		t.Fatalf("boot reachable = %v", got)
	}
	// HLSL is a preserved non-Ruby node and never a Ruby load edge target.
	h := findPathNode(t, g, "shaders/a.hlsl")
	if h.Role != workspace.RoleHLSL || h.Language != workspace.LangHLSL || h.ParseStatus != ParseNotApplicable {
		t.Fatalf("hlsl node = %+v", h)
	}
}

func TestF18DualBootCandidateMissingAndCompiledTarget(t *testing.T) {
	files := map[string]string{
		"/ws/dual/app/main.rb":                     "require 'app/rb_side'\n",
		"/ws/dual/app/main.rbc":                    "\xffnot ruby source require 'app/never'\n",
		"/ws/dual/app/rb_side.rb":                  "puts :rb\n",
		"/ws/dual/app/never.rb":                    "puts :never\n",
		"/ws/candidate/app/placeholder.rb":         "require 'app/x'\n",
		"/ws/candidate/app/x.rb":                   "puts :x\n",
		"/ws/candidate/metadata/game_metadata.txt": "x=y\n",
		"/ws/rbconly/app/main.rbc":                 "compiled bytes",
	}
	snap, ws := buildTestSnapshot(t, files, "/ws", Options{})
	if len(ws.GameRoots) != 3 {
		t.Fatalf("workspace roots = %+v", ws.GameRoots)
	}
	dual, ok := snap.GraphForRoot("/ws/dual")
	if !ok {
		t.Fatal("dual graph missing")
	}
	br := dual.BootRoot()
	if !br.HasSelected || br.Selected.Path != "app/main.rbc" || !br.Compiled || !br.DualPresent || br.Reason != "dual-boot-entries-rbc-preferred" {
		t.Fatalf("dual boot root = %+v", br)
	}
	if got := filePaths(dual.BootReachable()); !reflect.DeepEqual(got, []string{"app/main.rbc"}) {
		t.Fatalf("dual boot reachable = %v", got)
	}
	mainRB := findPathNode(t, dual, "app/main.rb")
	if mainRB.Role != workspace.RoleBootEntry || mainRB.ParseStatus != ParseParsed {
		t.Fatalf("main.rb independent indexing = %+v", mainRB)
	}
	mainRBC := findPathNode(t, dual, "app/main.rbc")
	if mainRBC.ParseStatus != ParseCompiledTarget || mainRBC.SourceSHA256 != "" {
		t.Fatalf("main.rbc marker = %+v", mainRBC)
	}
	if calls := dual.CallsForFile(mainRBC.ID); len(calls) != 0 {
		t.Fatalf("compiled target produced calls: %+v", calls)
	}
	// main.rb call is an unconditional call in an unreachable source -> conditional candidate.
	if edges := dual.ConfirmedBootEdges(); len(edges) != 0 {
		t.Fatalf("dual confirmed boot edges = %+v", edges)
	}
	if cands := dual.ConditionalCandidates(); len(cands) != 1 || cands[0].Reason != "source-not-root-reachable" {
		t.Fatalf("dual conditional candidates = %+v", cands)
	}
	cand, ok := snap.GraphForRoot("/ws/candidate")
	if !ok {
		t.Fatal("candidate graph missing")
	}
	cbr := cand.BootRoot()
	if cbr.Status != BootRootCandidateMissingEntry || cbr.HasSelected {
		t.Fatalf("candidate boot root = %+v", cbr)
	}
	if len(cand.ConfirmedBootEdges()) != 0 || len(cand.BootReachable()) != 0 {
		t.Fatalf("candidate graph invented boot edges/reachability: %+v %v", cand.Edges(), cand.BootReachable())
	}
	if len(cand.ConditionalCandidates()) != 1 {
		t.Fatalf("candidate conditional candidates = %+v", cand.ConditionalCandidates())
	}
	rbconly, ok := snap.GraphForRoot("/ws/rbconly")
	if !ok {
		t.Fatal("rbc-only graph missing")
	}
	if br := rbconly.BootRoot(); !br.HasSelected || br.Selected.Path != "app/main.rbc" || !br.Compiled || br.DualPresent {
		t.Fatalf("rbc-only boot root = %+v", br)
	}
	if got := filePaths(rbconly.BootReachable()); !reflect.DeepEqual(got, []string{"app/main.rbc"}) {
		t.Fatalf("rbc-only reachable = %v", got)
	}
}

func TestF18ExplicitTestRootsContextAndIsolation(t *testing.T) {
	files := map[string]string{
		"/ws/game/app/main.rb":          "require 'app/core'\n",
		"/ws/game/app/core.rb":          "puts :core\n",
		"/ws/game/app/core_helper.rb":   "puts :helper\n",
		"/ws/game/tests/foo_tests.rb":   "require 'app/test_helper'\nif cond\n  require 'app/test_cond'\nend\n",
		"/ws/game/tests/bare_test":      "", // not resolved unless explicit with extension? missing
		"/ws/game/tests/units.rb":       "require_relative 'unit_helper'\n",
		"/ws/game/tests/unit_helper.rb": "require 'app/core_helper'\n",
		"/ws/game/app/test_helper.rb":   "puts :th\n",
		"/ws/game/app/test_cond.rb":     "puts :tc\n",
		"/ws/game/tests/wrong_tests.rb": "require 'app/wrong'\n",
		"/ws/game/app/wrong.rb":         "puts :wrong\n",
	}
	// Without explicit roots, filename is never inferred as explicit-test.
	snapNo, _ := buildTestSnapshot(t, files, "/ws", Options{})
	gNo, _ := snapNo.GraphForRoot("/ws/game")
	if len(gNo.ExplicitTestRoots()) != 0 || len(gNo.FilesByRole(workspace.RoleExplicitTest)) != 0 {
		t.Fatalf("inferred explicit tests without caller input: %+v %+v", gNo.ExplicitTestRoots(), gNo.FilesByRole(workspace.RoleExplicitTest))
	}
	if got := filePaths(gNo.BootReachable()); !reflect.DeepEqual(got, []string{"app/core.rb", "app/main.rb"}) {
		t.Fatalf("no-explicit boot reachable = %v", got)
	}
	if info := gNo.Reachability(findPathNode(t, gNo, "tests/foo_tests.rb").ID); info.Status != ReachabilityNotReachable {
		t.Fatalf("auto test without explicit root = %+v", info)
	}

	snap, _ := buildTestSnapshot(t, files, "/ws", Options{ExplicitTests: []string{
		"tests/foo_tests.rb", "tests/units", "tests/missing", "/abs/test.rb", "tests/foo_tests.rb",
	}})
	g, _ := snap.GraphForRoot("/ws/game")
	roots := g.ExplicitTestRoots()
	if len(roots) != 4 {
		t.Fatalf("explicit roots = %+v", roots)
	}
	byRaw := map[string]ExplicitTestRoot{}
	for _, r := range roots {
		byRaw[r.RawPath] = r
	}
	if r := byRaw["tests/foo_tests.rb"]; !r.HasTarget || r.Status != TargetResolved || r.Target.Path != "tests/foo_tests.rb" ||
		len(r.RawPaths) != 1 {
		t.Fatalf("foo explicit root = %+v", r)
	}
	if r := byRaw["tests/foo_tests.rb"]; !reflect.DeepEqual(filePaths(r.Reachable), []string{"app/test_helper.rb", "tests/foo_tests.rb"}) {
		t.Fatalf("foo reachable = %+v", r.Reachable)
	}
	if r := byRaw["tests/units"]; !r.HasTarget || r.Target.Path != "tests/units.rb" {
		t.Fatalf("units root resolution = %+v", r)
	}
	if got, _ := g.ExplicitTestReachable("tests/units"); !reflect.DeepEqual(filePaths(got), []string{"app/core_helper.rb", "tests/unit_helper.rb", "tests/units.rb"}) {
		t.Fatalf("units reachable = %v", got)
	}
	if r := byRaw["tests/missing"]; r.HasTarget || r.Status != TargetMissingTarget {
		t.Fatalf("missing root = %+v", r)
	}
	if r := byRaw["/abs/test.rb"]; r.HasTarget || r.Status != TargetAbsolute {
		t.Fatalf("absolute root = %+v", r)
	}
	// Explicit test node role contextual; base role preserved.
	node := findPathNode(t, g, "tests/foo_tests.rb")
	if node.Role != workspace.RoleAutoTest || node.EffectiveRole() != workspace.RoleExplicitTest || !node.ExplicitTest {
		t.Fatalf("explicit node = %+v", node)
	}
	// Helper reached via explicit-test chain produces only explicit-test confirmed edges.
	exEdges := g.ConfirmedExplicitTestEdges()
	if len(exEdges) != 3 {
		t.Fatalf("explicit edges = %d: %+v", len(exEdges), exEdges)
	}
	for _, e := range exEdges {
		if e.Kind != EdgeConfirmedExplicitTest || e.RootContext == "" {
			t.Fatalf("bad explicit edge %+v", e)
		}
	}
	if len(g.ConfirmedBootEdges()) != 1 {
		t.Fatalf("boot edges = %+v", g.ConfirmedBootEdges())
	}
	// Explicit reachability never leaks to boot reachability.
	bootPaths := filePaths(g.BootReachable())
	for _, path := range []string{"tests/foo_tests.rb", "app/test_helper.rb", "tests/units.rb", "app/core_helper.rb"} {
		for _, b := range bootPaths {
			if b == path {
				t.Fatalf("explicit-only file %s leaked into boot reachability %v", path, bootPaths)
			}
		}
	}
	// Conditional call inside explicit root is a candidate, not a confirmed edge.
	cond := filePaths(g.ConditionalCandidateFiles())
	if !reflect.DeepEqual(cond, []string{"app/test_cond.rb", "app/wrong.rb"}) {
		t.Fatalf("conditional candidate files = %v", cond)
	}
	if info := g.Reachability(findPathNode(t, g, "app/test_cond.rb").ID); info.Status != ReachabilityConditionalCandidate {
		t.Fatalf("conditional target explicit = %+v", info)
	}
	// Combined reachability unions boot + explicit roots but boot remains separate.
	combined := filePaths(g.CombinedReachable())
	for _, want := range []string{"app/core.rb", "app/main.rb", "tests/foo_tests.rb", "tests/units.rb", "app/test_helper.rb", "app/core_helper.rb"} {
		found := false
		for _, got := range combined {
			if got == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("combined reachable %v missing %s", combined, want)
		}
	}
	for _, not := range []string{"app/test_cond.rb", "tests/wrong_tests.rb", "app/wrong.rb"} {
		for _, got := range combined {
			if got == not {
				t.Fatalf("combined reachable wrongly includes %s: %v", not, combined)
			}
		}
	}
}

func TestF18FallbackAndSingleFileContexts(t *testing.T) {
	files := map[string]string{
		"/ws/plain/app/tool.rb":  "require 'app/other'\n",
		"/ws/plain/app/other.rb": "puts :other\n",
	}
	snap, _ := buildTestSnapshot(t, files, "/ws/plain", Options{ExplicitTests: []string{"app/tool.rb"}})
	if snap.GraphCount() != 1 {
		t.Fatalf("fallback graphs = %d", snap.GraphCount())
	}
	g := snap.Graphs()[0]
	if !g.NoGameRoot() || g.RootStatus() != string(workspace.ScopeWorkspaceFallback) {
		t.Fatalf("fallback graph status = %+v noGameRoot=%v", g.RootStatus(), g.NoGameRoot())
	}
	if g.BootRoot().Status != BootRootNoGameRoot || g.BootRoot().HasSelected {
		t.Fatalf("fallback boot root = %+v", g.BootRoot())
	}
	if len(g.Calls()) != 0 || len(g.Edges()) != 0 || len(g.BootReachable()) != 0 {
		t.Fatalf("fallback invented project graph: calls=%+v edges=%+v reach=%+v", g.Calls(), g.Edges(), g.BootReachable())
	}
	if len(g.Files()) != 2 || findPathNode(t, g, "app/tool.rb").ParseStatus != ParseNotIndexedNoRoot {
		t.Fatalf("fallback files = %+v", g.Files())
	}
	if info := g.Reachability(findPathNode(t, g, "app/tool.rb").ID); info.Status != ReachabilityUnknown {
		t.Fatalf("fallback reachability = %+v", info)
	}
	fsys := newMapFS(map[string]string{"/ws/plain/app/tool.rb": "puts :single\n"})
	single, err := BuildSingleFile(context.Background(), fsys, "/ws/plain/app/tool.rb", Options{})
	if err != nil {
		t.Fatalf("single file build: %v", err)
	}
	if single.GraphCount() != 1 {
		t.Fatalf("single file graphs = %d", single.GraphCount())
	}
	sg := single.Graphs()[0]
	if !sg.NoGameRoot() || sg.RootStatus() != string(workspace.ScopeSingleFile) || sg.BootRoot().Status != BootRootSingleFile {
		t.Fatalf("single file graph = status %q noGameRoot=%v boot=%+v", sg.RootStatus(), sg.NoGameRoot(), sg.BootRoot())
	}
	if len(sg.Calls()) != 0 || len(sg.Edges()) != 0 {
		t.Fatalf("single file invented edges: %+v %+v", sg.Calls(), sg.Edges())
	}
	if _, ok := single.GraphForPath("/ws/plain/app/tool.rb"); !ok {
		t.Fatal("GraphForPath missing single file")
	}
	if _, ok := single.GraphForPath("/ws/plain/other.rb"); ok {
		t.Fatal("GraphForPath matched outside root")
	}
}

func TestF18CyclesUnreachableAndConditionalGating(t *testing.T) {
	files := map[string]string{
		"/ws/game/app/main.rb":               "require 'app/a'\nrequire 'app/a'\n",
		"/ws/game/app/a.rb":                  "require 'app/b'\n",
		"/ws/game/app/b.rb":                  "require 'app/a'\nrequire 'app/c'\n",
		"/ws/game/app/c.rb":                  "puts :c\n",
		"/ws/game/app/unreachable_chase.rb":  "puts :never\n",
		"/ws/game/app/orphan.rb":             "require 'app/orphan_target'\n",
		"/ws/game/app/orphan_target.rb":      "require 'app/orphan_child'\n",
		"/ws/game/app/orphan_child.rb":       "puts :oc\n",
		"/ws/game/app/conditional_source.rb": "if cond\n  require 'app/cond_a'\nend\n",
		"/ws/game/app/cond_a.rb":             "require 'app/cond_b'\n",
		"/ws/game/app/cond_b.rb":             "puts :cb\n",
	}
	snap, _ := buildTestSnapshot(t, files, "/ws", Options{})
	g, _ := snap.GraphForRoot("/ws/game")
	// Cycle a<->b does not hang and reachable set is deterministic/deduped.
	if got := filePaths(g.BootReachable()); !reflect.DeepEqual(got, []string{"app/a.rb", "app/b.rb", "app/c.rb", "app/main.rb"}) {
		t.Fatalf("cycle boot reachable = %v", got)
	}
	// Duplicate call sites retained as calls/edges; reachability set deduped.
	bootEdges := g.ConfirmedBootEdges()
	if len(bootEdges) != 5 { // main->a twice, a->b, b->a, b->c
		t.Fatalf("cycle edges = %d: %+v", len(bootEdges), bootEdges)
	}
	// Orphan source unconditional call is a conditional candidate with reason
	// source-not-root-reachable; its child is never confirmed.
	cands := g.ConditionalCandidates()
	var orphanCand *Edge
	for i := range cands {
		if cands[i].Source.Path == "app/orphan.rb" && cands[i].Target.Path == "app/orphan_target.rb" {
			orphanCand = &cands[i]
		}
		if cands[i].Reason == "" {
			t.Fatalf("conditional candidate missing reason: %+v", cands[i])
		}
	}
	if orphanCand == nil || orphanCand.Reason != "source-not-root-reachable" {
		t.Fatalf("orphan conditional candidate = %+v", cands)
	}
	if info := g.Reachability(findPathNode(t, g, "app/orphan.rb").ID); info.Status != ReachabilityNotReachable || info.BootReachable {
		t.Fatalf("orphan reachability = %+v", info)
	}
	if info := g.Reachability(findPathNode(t, g, "app/orphan_target.rb").ID); info.Status != ReachabilityConditionalCandidate || !info.Conditional {
		t.Fatalf("orphan target reachability = %+v", info)
	}
	// Conditional source is itself unreachable; its conditional call target is
	// candidate, and unconditional child of conditional target is not confirmed.
	for _, rel := range []string{"app/cond_a.rb", "app/cond_b.rb", "app/conditional_source.rb"} {
		info := g.Reachability(findPathNode(t, g, rel).ID)
		if info.BootReachable {
			t.Fatalf("%s unexpectedly boot reachable", rel)
		}
	}
	for _, e := range g.ConfirmedBootEdges() {
		if e.Target.Path == "app/cond_a.rb" || e.Target.Path == "app/cond_b.rb" || e.Target.Path == "app/orphan_target.rb" {
			t.Fatalf("conditional target confirmed in boot edges: %+v", e)
		}
	}
	// Deterministic across repeated builds.
	snap2, _ := buildTestSnapshot(t, files, "/ws", Options{})
	g2, _ := snap2.GraphForRoot("/ws/game")
	if snap.Revision() != snap2.Revision() {
		t.Fatalf("snapshot revisions differ: %s vs %s", snap.Revision(), snap2.Revision())
	}
	if !reflect.DeepEqual(g.GraphSummary(), g2.GraphSummary()) {
		t.Fatal("graph summary not deterministic")
	}
}

func TestF18MalformedBOMInvalidUTF8AndReadErrors(t *testing.T) {
	files := map[string]string{
		"/ws/game/app/main.rb":   "\xef\xbb\xbfrequire 'app/ok'\r\nrequire 'app/bad'\r\n",
		"/ws/game/app/ok.rb":     "puts :ok\r\n",
		"/ws/game/app/bad.rb":    "require 'app/ok'\ndef broken(\n",
		"/ws/game/app/badutf.rb": "puts :x\n\xff\xfe",
		"/ws/game/app/deep.rb":   strings.Repeat("(", 300) + "1" + strings.Repeat(")", 300) + "\n",
	}
	opts := Options{Parser: parserOptionsForTest()}
	snap, _ := buildTestSnapshot(t, files, "/ws", opts)
	g, _ := snap.GraphForRoot("/ws/game")
	mainNode := findPathNode(t, g, "app/main.rb")
	if mainNode.ParseStatus != ParseParsed || mainNode.SourceSHA256 == "" {
		t.Fatalf("BOM/CRLF main node = %+v", mainNode)
	}
	if got := filePaths(g.BootReachable()); !reflect.DeepEqual(got, []string{"app/bad.rb", "app/main.rb", "app/ok.rb"}) {
		t.Fatalf("BOM/CRLF reachable = %v", got)
	}
	// require span starts after BOM/CRLF absolute offsets and decodes path.
	mainCalls := g.CallsForFile(mainNode.ID)
	if len(mainCalls) != 2 || mainCalls[0].Span.Start < 3 || mainCalls[0].RawPath != "app/ok" {
		t.Fatalf("BOM main calls = %+v", mainCalls)
	}
	badNode := findPathNode(t, g, "app/bad.rb")
	if badNode.ParseStatus != ParseMalformed || badNode.ParseErrors == 0 {
		t.Fatalf("malformed node = %+v", badNode)
	}
	// Best-effort extraction: valid recovered require call before malformed tail is kept.
	if len(g.CallsForFile(badNode.ID)) != 1 || g.CallsForFile(badNode.ID)[0].RawPath != "app/ok" {
		t.Fatalf("malformed recovered calls = %+v", g.CallsForFile(badNode.ID))
	}
	utfNode := findPathNode(t, g, "app/badutf.rb")
	if utfNode.ParseStatus != ParseInvalidUTF8 || len(g.CallsForFile(utfNode.ID)) != 0 {
		t.Fatalf("invalid utf8 node = %+v calls=%+v", utfNode, g.CallsForFile(utfNode.ID))
	}
	if info := g.Reachability(utfNode.ID); info.Status != ReachabilityUnknown {
		t.Fatalf("invalid utf8 reachability = %+v", info)
	}
	deepNode := findPathNode(t, g, "app/deep.rb")
	if deepNode.ParseStatus != ParseLimitExceeded || !g.Partial() {
		t.Fatalf("deep parse node = %+v partial=%v limits=%+v", deepNode, g.Partial(), g.Limits())
	}
	// Read errors are typed statuses, not panics or speculative edges.
	fsys := newMapFS(map[string]string{"/ws/game/app/main.rb": "require 'app/ok'\n", "/ws/game/app/ok.rb": ""})
	ws, err := workspace.BuildSnapshot(fsys, "/ws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if fsys.ReadErrors == nil {
		fsys.ReadErrors = map[string]error{}
	}
	fsys.ReadErrors["/ws/game/app/ok.rb"] = fmt.Errorf("synthetic read error")
	snapErr, err := Build(context.Background(), fsys, ws, Options{})
	if err != nil {
		t.Fatalf("read error build: %v", err)
	}
	ge, _ := snapErr.GraphForRoot("/ws/game")
	if n := findPathNode(t, ge, "app/ok.rb"); n.ParseStatus != ParseReadError {
		t.Fatalf("read error node = %+v", n)
	}
}

func parserOptionsForTest() parser.Options {
	return parser.Options{MaxNestingDepth: 32}
}

func TestF18ConfigExcludesSymlinksAndOutOfScopeRecords(t *testing.T) {
	files := map[string]string{
		"/ws/game/app/main.rb":     "require 'app/excluded'\nrequire 'app/linked'\nrequire 'app/ext'\n",
		"/ws/game/app/excluded.rb": "puts :excluded\n",
		"/ws/game/real.rb":         "puts :real\n",
		"/outside/evil.rb":         "require 'app/main'\n",
	}
	fsys := newMapFS(files)
	fsys.AddSymlink("/ws/game/app/linked.rb", "/ws/game/real.rb")
	fsys.AddSymlink("/ws/game/app/ext.rb", "/outside/evil.rb")
	ws, err := workspace.BuildSnapshot(fsys, "/ws", workspace.DiscoveryOptions{
		ExcludePatterns: []string{"app/excluded.rb"},
	})
	if err != nil {
		t.Fatal(err)
	}
	snap, err := Build(context.Background(), fsys, ws, Options{})
	if err != nil {
		t.Fatal(err)
	}
	g, _ := snap.GraphForRoot("/ws/game")
	for _, absent := range []string{"app/excluded.rb", "app/ext.rb"} {
		for _, n := range g.Files() {
			if n.ID.Path == absent {
				t.Fatalf("excluded/out-of-scope file present: %+v", n)
			}
		}
	}
	// F06 dedupes a symlink whose real path is already included (real.rb wins),
	// so the symlink path is not an indexed graph node; out-of-scope/duplicate
	// requires remain status-only missing targets.
	findPathNode(t, g, "real.rb")
	unresolved := g.UnresolvedCalls()
	statusByRaw := map[string]TargetStatus{}
	for _, c := range unresolved {
		statusByRaw[c.RawPath] = c.Resolution.Status
	}
	if statusByRaw["app/excluded"] != TargetMissingTarget || statusByRaw["app/ext"] != TargetMissingTarget ||
		statusByRaw["app/linked"] != TargetMissingTarget {
		t.Fatalf("excluded/out-of-scope require statuses = %+v", statusByRaw)
	}
	// Crafted F06 record pointing outside the game root is never read/extracted.
	craftedFS := newMapFS(map[string]string{"/outside/evil.rb": "require 'app/main'\n"})
	if craftedFS.ReadErrors == nil {
		craftedFS.ReadErrors = map[string]error{}
	}
	craftedFS.ReadErrors["/outside/evil.rb"] = fmt.Errorf("must not read outside scope")
	scope := workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/ws/game"}
	rec := workspace.FileRecord{
		ID: workspace.FileID{Scope: scope, Path: "app/evil.rb"}, AbsPath: "/outside/evil.rb",
		RawPath: "app/evil.rb", Role: workspace.RoleOrdinary, Language: workspace.LangRuby,
	}
	wsCrafted := workspace.Snapshot{
		WorkspaceRoot: "/ws", WorkspaceRoots: []string{"/ws"},
		GameRoots: []workspace.GameRoot{{Root: "/ws/game", Status: workspace.RootConfirmed, Marker: "app/main.rb"}},
		Files:     []workspace.FileRecord{rec},
		Index:     map[string]workspace.FileRecord{rec.ID.String(): rec},
		Revision:  "crafted",
	}
	snapCrafted, err := Build(context.Background(), craftedFS, wsCrafted, Options{})
	if err != nil {
		t.Fatal(err)
	}
	gc, _ := snapCrafted.GraphForRoot("/ws/game")
	if n := findPathNode(t, gc, "app/evil.rb"); n.ParseStatus != ParseOutOfScope || n.SourceSHA256 != "" {
		t.Fatalf("out-of-scope crafted node = %+v", n)
	}
}

func TestF18LimitsCancellationAndDeterminism(t *testing.T) {
	files := map[string]string{
		"/ws/game/app/main.rb": "require 'app/a'\nrequire 'app/b'\n",
		"/ws/game/app/a.rb":    "require 'app/b'\n",
		"/ws/game/app/b.rb":    "puts :b\n",
	}
	// files limit
	snap, _ := buildTestSnapshot(t, files, "/ws", Options{MaxFiles: 2})
	g, _ := snap.GraphForRoot("/ws/game")
	if !g.Partial() || len(g.Files()) != 2 || len(g.Limits()) == 0 || g.Limits()[0].Kind != "files" {
		t.Fatalf("file limit = files=%d partial=%v limits=%+v", len(g.Files()), g.Partial(), g.Limits())
	}
	// calls limit
	snap, _ = buildTestSnapshot(t, files, "/ws", Options{MaxCalls: 1})
	g, _ = snap.GraphForRoot("/ws/game")
	if !g.Partial() || len(g.Calls()) != 1 || !hasLimitKind(g.Limits(), "calls") {
		t.Fatalf("call limit = calls=%d limits=%+v", len(g.Calls()), g.Limits())
	}
	// edges limit
	snap, _ = buildTestSnapshot(t, files, "/ws", Options{MaxEdges: 1})
	g, _ = snap.GraphForRoot("/ws/game")
	if !g.Partial() || len(g.Edges()) != 1 || !hasLimitKind(g.Limits(), "edges") {
		t.Fatalf("edge limit = edges=%d limits=%+v", len(g.Edges()), g.Limits())
	}
	// depth limit: main -> a (depth1) allowed; a -> b (depth2) suppressed.
	depthFiles := map[string]string{
		"/ws/game/app/main.rb": "require 'app/a'\n",
		"/ws/game/app/a.rb":    "require 'app/b'\n",
		"/ws/game/app/b.rb":    "puts :b\n",
	}
	snap, _ = buildTestSnapshot(t, depthFiles, "/ws", Options{MaxReachabilityDepth: 1})
	g, _ = snap.GraphForRoot("/ws/game")
	if !g.Partial() || !hasLimitKind(g.Limits(), "depth") {
		t.Fatalf("depth limit = limits=%+v", g.Limits())
	}
	if got := filePaths(g.BootReachable()); !reflect.DeepEqual(got, []string{"app/a.rb", "app/main.rb"}) {
		t.Fatalf("depth-limited boot reachable = %v", got)
	}
	// parse-errors limit: two malformed files; second skipped with typed status.
	badFiles := map[string]string{
		"/ws/game/app/main.rb":   "puts :ok\n",
		"/ws/game/app/z_bad1.rb": "def broken(\n",
		"/ws/game/app/z_bad2.rb": "def broken2(\n",
	}
	snap, _ = buildTestSnapshot(t, badFiles, "/ws", Options{MaxParseErrors: 1})
	g, _ = snap.GraphForRoot("/ws/game")
	if !g.Partial() || !hasLimitKind(g.Limits(), "parse-errors") {
		t.Fatalf("parse error limit = limits=%+v", g.Limits())
	}
	skipped := 0
	for _, n := range g.Files() {
		if n.ParseStatus == ParseSkippedLimit {
			skipped++
		}
	}
	if skipped != 1 {
		t.Fatalf("parse skipped files = %d files=%+v", skipped, g.Files())
	}
	// Pre-canceled context returns context.Canceled promptly.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fsys := newMapFS(files)
	ws, err := workspace.BuildSnapshot(fsys, "/ws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Build(ctx, fsys, ws, Options{Context: ctx}); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("canceled build err = %v", err)
	}
	// Deterministic repeat build under same inputs.
	first, _ := buildTestSnapshot(t, files, "/ws", Options{ExplicitTests: []string{"app/a.rb"}})
	second, _ := buildTestSnapshot(t, files, "/ws", Options{ExplicitTests: []string{"app/a.rb"}})
	b1, _ := json.Marshal(first.Graphs()[0].GraphSummary())
	b2, _ := json.Marshal(second.Graphs()[0].GraphSummary())
	if string(b1) != string(b2) || first.Revision() != second.Revision() {
		t.Fatalf("non-deterministic build:\n%s\n%s", b1, b2)
	}
}

func hasLimitKind(limits []LimitStatus, kind string) bool {
	for _, l := range limits {
		if l.Kind == kind {
			return true
		}
	}
	return false
}

func TestF18MultiRootNestedIsolationAndGraphForPath(t *testing.T) {
	files := map[string]string{
		"/ws/game-a/app/main.rb":       "require 'app/shared'\n",
		"/ws/game-a/app/shared.rb":     "puts :a\n",
		"/ws/game-b/app/main.rb":       "require 'app/shared'\n",
		"/ws/outer/app/main.rb":        "require 'app/parent'\n",
		"/ws/outer/app/parent.rb":      "puts :parent\n",
		"/ws/outer/inner/app/main.rb":  "require 'app/inner'\n",
		"/ws/outer/inner/app/inner.rb": "puts :inner\n",
	}
	snap, ws := buildTestSnapshot(t, files, "/ws", Options{})
	if len(ws.GameRoots) != 4 {
		t.Fatalf("workspace game roots = %+v", ws.GameRoots)
	}
	if snap.GraphCount() != 4 {
		t.Fatalf("graphs = %d", snap.GraphCount())
	}
	for _, root := range []string{"/ws/game-a", "/ws/game-b", "/ws/outer", "/ws/outer/inner"} {
		if _, ok := snap.GraphForRoot(root); !ok {
			t.Fatalf("graph missing for %s", root)
		}
	}
	ga, _ := snap.GraphForRoot("/ws/game-a")
	gb, _ := snap.GraphForRoot("/ws/game-b")
	outer, _ := snap.GraphForRoot("/ws/outer")
	inner, _ := snap.GraphForRoot("/ws/outer/inner")
	if got := filePaths(ga.BootReachable()); !reflect.DeepEqual(got, []string{"app/main.rb", "app/shared.rb"}) {
		t.Fatalf("game-a reachable = %v", got)
	}
	if got := gb.UnresolvedCalls(); len(got) != 1 || got[0].Resolution.Status != TargetMissingTarget || got[0].Resolution.TargetID.Scope.Root != "" {
		t.Fatalf("game-b cross-root call = %+v", got)
	}
	if len(gb.BootReachable()) != 1 {
		t.Fatalf("game-b reachable = %v", filePaths(gb.BootReachable()))
	}
	// Nested inner root files are isolated from outer graph and vice versa.
	for _, n := range outer.Files() {
		if strings.HasPrefix(n.ID.Path, "inner/") {
			t.Fatalf("nested file leaked into outer graph: %+v", n)
		}
	}
	for _, n := range inner.Files() {
		if !strings.HasPrefix(n.ID.Path, "app/") {
			t.Fatalf("outer file leaked into inner graph: %+v", n)
		}
	}
	for _, n := range outer.Files() {
		if n.ID.Scope.Root != "/ws/outer" {
			t.Fatalf("outer node scope leaked: %+v", n)
		}
	}
	for _, n := range inner.Files() {
		if n.ID.Scope.Root != "/ws/outer/inner" {
			t.Fatalf("inner node scope leaked: %+v", n)
		}
	}
	g, ok := snap.GraphForPath("/ws/outer/inner/app/main.rb")
	if !ok || g.Root() != "/ws/outer/inner" {
		t.Fatalf("GraphForPath inner = %v %v", g, ok)
	}
	g, ok = snap.GraphForPath("/ws/outer/app/main.rb")
	if !ok || g.Root() != "/ws/outer" {
		t.Fatalf("GraphForPath outer = %v %v", g, ok)
	}
}

func TestF18ManagerIncrementalUpdatesAndAtomicReaders(t *testing.T) {
	files := map[string]string{
		"/ws/game/app/main.rb":  "require 'app/a'\n",
		"/ws/game/app/a.rb":     "require 'app/b'\n",
		"/ws/game/app/b.rb":     "puts :b\n",
		"/ws/game/app/c.rb":     "puts :c\n",
		"/ws/other/app/main.rb": "require 'app/o'\n",
		"/ws/other/app/o.rb":    "puts :o\n",
	}
	fsys := newMapFS(files)
	wm := workspace.NewManager(fsys, "/ws", workspace.DiscoveryOptions{})
	ws0, _, err := wm.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	lm := NewManager(fsys, Options{})
	snap0, err := lm.Build(context.Background(), ws0)
	if err != nil {
		t.Fatal(err)
	}
	if lm.Current() != snap0 {
		t.Fatal("manager Current did not store initial snapshot")
	}
	game0, _ := snap0.GraphForRoot("/ws/game")
	other0, _ := snap0.GraphForRoot("/ws/other")
	if got := filePaths(game0.BootReachable()); !reflect.DeepEqual(got, []string{"app/a.rb", "app/b.rb", "app/main.rb"}) {
		t.Fatalf("initial game reachable = %v", got)
	}
	// Modify app/a.rb to require app/c; only game graph should rebuild.
	fsys.SetFile("/ws/game/app/a.rb", "require 'app/b'\nrequire 'app/c'\n")
	ws1, events1, err := wm.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	if len(events1) == 0 {
		t.Fatal("expected workspace modification event")
	}
	snap1, rebuilt, err := lm.Update(context.Background(), ws1, events1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rebuilt, []string{"/ws/game"}) {
		t.Fatalf("rebuilt roots = %v want [/ws/game]", rebuilt)
	}
	if snap1.GraphForRootMust(t, "/ws/other") != other0 {
		t.Fatal("unchanged game root graph was not reused")
	}
	game1, _ := snap1.GraphForRoot("/ws/game")
	if got := filePaths(game1.BootReachable()); !reflect.DeepEqual(got, []string{"app/a.rb", "app/b.rb", "app/c.rb", "app/main.rb"}) {
		t.Fatalf("updated game reachable = %v", got)
	}
	if snap1.Revision() == snap0.Revision() {
		t.Fatal("snapshot revision did not change after graph change")
	}
	// Equivalence with full rebuild from same F06 snapshot.
	full1, err := Build(context.Background(), fsys, ws1, Options{})
	if err != nil {
		t.Fatal(err)
	}
	assertSnapshotsEquivalent(t, snap1, full1)
	// File create event without modifying main: node appears, reachability unchanged.
	fsys.AddFile("/ws/game/app/new.rb", "puts :new\n")
	ws2, events2, err := wm.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	snap2, rebuilt, err := lm.Update(context.Background(), ws2, events2)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rebuilt, []string{"/ws/game"}) {
		t.Fatalf("create rebuilt roots = %v", rebuilt)
	}
	game2, _ := snap2.GraphForRoot("/ws/game")
	findPathNode(t, game2, "app/new.rb")
	full2, _ := Build(context.Background(), fsys, ws2, Options{})
	assertSnapshotsEquivalent(t, snap2, full2)
	// File delete event removes node.
	removeMapFile(fsys, "/ws/game/app/new.rb")
	ws3, events3, err := wm.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	snap3, _, err := lm.Update(context.Background(), ws3, events3)
	if err != nil {
		t.Fatal(err)
	}
	game3, _ := snap3.GraphForRoot("/ws/game")
	for _, n := range game3.Files() {
		if n.ID.Path == "app/new.rb" {
			t.Fatalf("deleted file still present: %+v", n)
		}
	}
	full3, _ := Build(context.Background(), fsys, ws3, Options{})
	assertSnapshotsEquivalent(t, snap3, full3)
	// Explicit rename event hook: old a.rb replaced by renamed.rb with same content.
	removeMapFile(fsys, "/ws/game/app/a.rb")
	fsys.AddFile("/ws/game/app/renamed.rb", "require 'app/b'\nrequire 'app/c'\n")
	ws4, err := workspace.BuildSnapshot(fsys, "/ws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	renameEvents := []workspace.Event{{Kind: workspace.EventFileRenamed, Path: "/ws/game/app/renamed.rb", OldPath: "/ws/game/app/a.rb", Scope: string(workspace.ScopeGameRoot)}}
	snap4, rebuilt, err := lm.Update(context.Background(), ws4, renameEvents)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rebuilt, []string{"/ws/game"}) {
		t.Fatalf("rename rebuilt roots = %v", rebuilt)
	}
	game4, _ := snap4.GraphForRoot("/ws/game")
	findPathNode(t, game4, "app/renamed.rb")
	full4, _ := Build(context.Background(), fsys, ws4, Options{})
	assertSnapshotsEquivalent(t, snap4, full4)
	// Root change event: new game root added; all roots rebuild.
	fsys.AddFile("/ws/newgame/app/main.rb", "puts :newgame\n")
	ws5, events5, err := wm.Refresh()
	if err != nil {
		t.Fatal(err)
	}
	snap5, _, err := lm.Update(context.Background(), ws5, events5)
	if err != nil {
		t.Fatal(err)
	}
	if snap5.GraphCount() != 3 {
		t.Fatalf("root-change graphs = %d", snap5.GraphCount())
	}
	if _, ok := snap5.GraphForRoot("/ws/newgame"); !ok {
		t.Fatal("new game root graph missing")
	}
	full5, _ := Build(context.Background(), fsys, ws5, Options{})
	assertSnapshotsEquivalent(t, snap5, full5)
	// Config and workspace events trigger full dirty rebuilds and still match full.
	for _, ev := range []workspace.Event{
		{Kind: workspace.EventConfigChanged, Path: "/ws/zilant.toml"},
		{Kind: workspace.EventWorkspaceChanged, Path: "/ws"},
	} {
		s, _, err := lm.Update(context.Background(), ws5, []workspace.Event{ev})
		if err != nil {
			t.Fatalf("event %s update: %v", ev.Kind, err)
		}
		full, _ := Build(context.Background(), fsys, ws5, Options{})
		assertSnapshotsEquivalent(t, s, full)
	}
	// Canceled update returns error and preserves previous snapshot.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	prev := lm.Current()
	if _, _, err := lm.Update(ctx, ws5, []workspace.Event{{Kind: workspace.EventFileModified, Path: "/ws/game/app/main.rb"}}); err == nil {
		t.Fatal("canceled update succeeded")
	}
	if lm.Current() != prev {
		t.Fatal("canceled update swapped snapshot")
	}
	// Atomic concurrent readers with writer updates (race test).
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				cur := lm.Current()
				if cur == nil {
					continue
				}
				for _, g := range cur.Graphs() {
					_ = g.Coverage()
					_ = g.BootReachable()
					_ = g.Edges()
					_ = g.Calls()
					_ = g.GraphSummary()
				}
				_ = cur.Limits()
				_ = cur.Revision()
			}
		}()
	}
	for i := 0; i < 8; i++ {
		fsys.SetFile("/ws/game/app/b.rb", fmt.Sprintf("puts :b%d\n", i))
		wsu, evu, err := wm.Refresh()
		if err != nil {
			t.Fatalf("refresh: %v", err)
		}
		if _, _, err := lm.Update(context.Background(), wsu, evu); err != nil {
			t.Fatalf("update: %v", err)
		}
	}
	close(stop)
	wg.Wait()
}

func (s *Snapshot) GraphForRootMust(t *testing.T, root string) *LoadGraph {
	t.Helper()
	g, ok := s.GraphForRoot(root)
	if !ok {
		t.Fatalf("graph %s missing", root)
	}
	return g
}

func removeMapFile(fsys *workspace.MapFS, p string) {
	p = workspace.CanonicalAbsolute(p)
	delete(fsys.Files, p)
	delete(fsys.Mtimes, p)
	delete(fsys.ReadErrors, p)
	delete(fsys.Symlinks, p)
}

func assertSnapshotsEquivalent(t *testing.T, a, b *Snapshot) {
	t.Helper()
	if a.Revision() != b.Revision() {
		t.Fatalf("snapshot revisions differ: %s vs %s", a.Revision(), b.Revision())
	}
	if len(a.Graphs()) != len(b.Graphs()) {
		t.Fatalf("graph counts differ: %d vs %d", len(a.Graphs()), len(b.Graphs()))
	}
	for i := range a.Graphs() {
		ga, gb := a.Graphs()[i], b.Graphs()[i]
		if ga.Root() != gb.Root() {
			t.Fatalf("graph roots differ: %s vs %s", ga.Root(), gb.Root())
		}
		ja, _ := json.Marshal(ga.GraphSummary())
		jb, _ := json.Marshal(gb.GraphSummary())
		if string(ja) != string(jb) {
			t.Fatalf("graph %s differs:\n%s\n%s", ga.Root(), ja, jb)
		}
	}
}

func TestF18ProfileLayoutConsumptionAndReachabilityStates(t *testing.T) {
	files := map[string]string{
		"/ws/game/app/main.rb":       "require 'app/ok'\n",
		"/ws/game/app/ok.rb":         "puts :ok\n",
		"/ws/game/app/unused.rb":     "puts :unused\n",
		"/ws/game/app/malformed.rb":  "def broken(\n",
		"/ws/game/generated/skip.rb": "puts :skip\n",
		"/ws/game/sig/game.rbs":      "class X\nend\n",
	}
	fsys := newMapFS(files)
	layout := workspace.DefaultLayout()
	layout.BuiltinExclusions = append(layout.BuiltinExclusions, "generated")
	ws, err := workspace.BuildSnapshot(fsys, "/ws", workspace.DiscoveryOptions{Layout: &layout})
	if err != nil {
		t.Fatal(err)
	}
	// F05/F17 layout supplied to F06 discovery excludes generated/ files.
	for _, rec := range ws.Files {
		if rec.ID.Path == "generated/skip.rb" {
			t.Fatalf("layout exclusion not consumed by F06: %+v", rec)
		}
	}
	engineExact := &engine.ResolvedEngine{
		ProfileID: "dragonruby-7.25", ProfileVersion: "7.25", Confidence: "exact",
		VersionSensitiveDiagnosticsEnabled: true,
	}
	snap, err := Build(context.Background(), fsys, ws, Options{Layout: &layout, Engine: engineExact})
	if err != nil {
		t.Fatal(err)
	}
	g, _ := snap.GraphForRoot("/ws/game")
	id, ver, conf, exact, vs := g.Profile()
	if id != "dragonruby-7.25" || ver != "7.25" || conf != "exact" || !exact || !vs {
		t.Fatalf("exact profile = %q/%q/%q/%v/%v", id, ver, conf, exact, vs)
	}
	if cov := g.Coverage(); !cov.ExactProfile || !cov.VersionSensitive {
		t.Fatalf("exact coverage profile flags = %+v", cov)
	}
	// Fallback/non-exact profiles suppress version-sensitive facts.
	engineFallback := &engine.ResolvedEngine{
		ProfileID: "dragonruby-7.25", ProfileVersion: "7.25", Confidence: "fallback",
		VersionSensitiveDiagnosticsEnabled: true,
	}
	snapFB, err := Build(context.Background(), fsys, ws, Options{Layout: &layout, Engine: engineFallback})
	if err != nil {
		t.Fatal(err)
	}
	gFB, _ := snapFB.GraphForRoot("/ws/game")
	_, _, confFB, exactFB, vsFB := gFB.Profile()
	if confFB != "fallback" || exactFB || vsFB {
		t.Fatalf("fallback profile = %q/%v/%v", confFB, exactFB, vsFB)
	}
	if cov := gFB.Coverage(); cov.ExactProfile || cov.VersionSensitive {
		t.Fatalf("fallback coverage profile flags = %+v", cov)
	}
	// Reachability state distinction.
	info := g.Reachability(findPathNode(t, g, "app/ok.rb").ID)
	if info.Status != ReachabilityReachable || !info.BootReachable {
		t.Fatalf("reachable state = %+v", info)
	}
	info = g.Reachability(findPathNode(t, g, "app/unused.rb").ID)
	if info.Status != ReachabilityNotReachable {
		t.Fatalf("not-reachable state = %+v", info)
	}
	info = g.Reachability(findPathNode(t, g, "app/malformed.rb").ID)
	if info.Status != ReachabilityNotReachable && info.Status != ReachabilityUnknown {
		// Malformed ordinary file is unknown because extraction may be incomplete.
		t.Fatalf("malformed state = %+v", info)
	}
	if info.Status != ReachabilityUnknown {
		t.Fatalf("malformed state should be unknown: %+v", info)
	}
	info = g.Reachability(findPathNode(t, g, "sig/game.rbs").ID)
	if info.Status != ReachabilityNotApplicable {
		t.Fatalf("non-ruby reachability = %+v", info)
	}
	missingID := workspace.FileID{Scope: workspace.ScopeID{Kind: workspace.ScopeGameRoot, Root: "/ws/game"}, Path: "missing.rb"}
	if info = g.Reachability(missingID); info.Status != ReachabilityUnindexed {
		t.Fatalf("unindexed state = %+v", info)
	}
	// Coverage maps expose all enumerated status keys deterministically.
	cov := g.Coverage()
	for _, status := range allParseStatuses() {
		if _, ok := cov.ParseStatuses[string(status)]; !ok {
			t.Fatalf("coverage missing parse status %s", status)
		}
	}
	for _, status := range allTargetStatuses() {
		if _, ok := cov.Resolutions[string(status)]; !ok {
			t.Fatalf("coverage missing target status %s", status)
		}
	}
	for _, kind := range []EdgeKind{EdgeConfirmedBoot, EdgeConfirmedExplicitTest, EdgeConditionalCandidate} {
		if _, ok := cov.EdgesByKind[string(kind)]; !ok {
			t.Fatalf("coverage missing edge kind %s", kind)
		}
	}
	if cov.Roles[string(workspace.RoleBootEntry)] != 1 || cov.Roles[string(workspace.RoleOrdinary)] != 3 ||
		cov.Roles[string(workspace.RoleRBS)] != 1 {
		t.Fatalf("coverage roles = %+v", cov.Roles)
	}
	// GraphSummary returns host-path-free stable paths for reachability lists.
	sum := g.GraphSummary()
	boot := sum["bootReachable"].([]string)
	if !reflect.DeepEqual(boot, []string{"app/main.rb", "app/ok.rb"}) {
		t.Fatalf("summary boot reachable = %v", boot)
	}
}

func TestF18ExtractionCallFormsPathFoldingAndClassBodies(t *testing.T) {
	src := strings.Join([]string{
		"require(\"app/a\")",
		"self.require 'app/b'",
		"$gtk.require_relative('c')",
		"require(('app/' + 'd'))",
		"require 'app/' + ('e' + 'f')",
		"require 'app/triple' + 'x' + 'y'",
		"class Foo",
		"  require 'app/class_target'",
		"  def run",
		"    require 'app/method_target'",
		"  end",
		"end",
		"module Bar",
		"  require 'app/module_target'",
		"end",
		"require 'app/unless_mod' unless cond",
		"require 'app/rescue_mod' rescue nil",
		"cond && require('app/and_cond')",
		"require(\"app/paren_cond\" if cond)",
		"require %q(app/percent)",
		"require `app/backtick`",
		"require :symbol",
		"require 123",
		"",
	}, "\n")
	files := map[string]string{"/ws/game/app/main.rb": src}
	for _, target := range []string{
		"a", "b", "c", "d", "ef", "triplexy", "class_target", "method_target",
		"module_target", "unless_mod", "rescue_mod", "and_cond", "paren_cond",
	} {
		files["/ws/game/app/"+target+".rb"] = "puts :" + target + "\n"
	}
	snap, _ := buildTestSnapshot(t, files, "/ws", Options{})
	g, _ := snap.GraphForRoot("/ws/game")
	// Confirmed boot reachable: literal/paren/folded/class+module body edges.
	wantBoot := []string{
		"app/a.rb", "app/b.rb", "app/c.rb", "app/class_target.rb", "app/d.rb",
		"app/ef.rb", "app/main.rb", "app/module_target.rb", "app/triplexy.rb",
	}
	if got := filePaths(g.BootReachable()); !reflect.DeepEqual(got, wantBoot) {
		t.Fatalf("call-form boot reachable = %v want %v", got, wantBoot)
	}
	callByRaw := map[string]CallRecord{}
	for _, c := range g.Calls() {
		if c.RawPath != "" {
			callByRaw[c.RawPath] = c
		}
	}
	if c := callByRaw["app/a"]; c.ArgForm != ArgStringLiteral || c.Callee != CalleeRequire || c.Receiver != ReceiverImplicit {
		t.Fatalf("a call = %+v", c)
	}
	if c := callByRaw["app/b"]; c.Receiver != ReceiverSelf {
		t.Fatalf("b call receiver = %+v", c)
	}
	if c := callByRaw["c"]; c.Receiver != ReceiverGTK || c.Callee != CalleeRequireRelative ||
		c.Resolution == nil || c.Resolution.TargetPath != "app/c.rb" {
		t.Fatalf("c call = %+v res=%+v", c, c.Resolution)
	}
	if c := callByRaw["app/d"]; c.ArgForm != ArgParenthesized {
		t.Fatalf("d call form = %+v", c)
	}
	if c := callByRaw["app/ef"]; c.ArgForm != ArgConcat {
		t.Fatalf("ef call form = %+v", c)
	}
	if c := callByRaw["app/triplexy"]; c.ArgForm != ArgConcat {
		t.Fatalf("triplexy call form = %+v", c)
	}
	if c := callByRaw["app/class_target"]; !c.Unconditional {
		t.Fatalf("class body call not unconditional: %+v", c)
	}
	if c := callByRaw["app/module_target"]; !c.Unconditional {
		t.Fatalf("module body call not unconditional: %+v", c)
	}
	// Conditional contexts: method, unless modifier, rescue modifier, && rhs.
	condReasons := map[string]string{
		"app/method_target": "method", "app/unless_mod": "conditional",
		"app/rescue_mod": "rescue", "app/and_cond": "conditional",
	}
	for raw, wantReason := range condReasons {
		c := callByRaw[raw]
		if c.Status != CallExtracted || c.Unconditional || len(c.ContextReasons) == 0 || c.ContextReasons[0] != wantReason {
			t.Errorf("conditional call %s = %+v want reason %s", raw, c, wantReason)
		}
	}
	// Parenthesized conditional argument is not a static require edge.
	skippedByReason := map[string]string{}
	for _, c := range g.SkippedCalls() {
		skippedByReason[fmt.Sprintf("%d", c.Span.Start)] = c.SkipReason
		if len(g.EdgesForCall(c.ID)) != 0 {
			t.Fatalf("skipped call got edge: %+v", c)
		}
	}
	// Locate paren conditional arg by source substring offset.
	parenOff := strings.Index(src, `require("app/paren_cond"`)
	foundParenSkip := false
	for _, c := range g.SkippedCalls() {
		if c.Span.Start == parenOff && c.Status == CallUnknown && c.SkipReason == "non-static-expression" {
			foundParenSkip = true
		}
	}
	if !foundParenSkip {
		t.Fatalf("parenthesized conditional argument was not skipped: %+v", g.SkippedCalls())
	}
	// Percent/backtick/symbol/number produce no edges/resolutions.
	unknownCount := 0
	for _, c := range g.SkippedCalls() {
		if c.Status == CallUnknown {
			unknownCount++
		}
	}
	if unknownCount < 5 {
		t.Fatalf("unknown skip count = %d skipped=%+v", unknownCount, g.SkippedCalls())
	}
	// Method target is conditional candidate, not boot reachable.
	if info := g.Reachability(findPathNode(t, g, "app/method_target.rb").ID); info.BootReachable ||
		info.Status != ReachabilityConditionalCandidate {
		t.Fatalf("method target reachability = %+v", info)
	}
}

type f18FixtureExpectations struct {
	SchemaVersion int      `json:"schemaVersion"`
	WorkspaceRoot string   `json:"workspaceRoot"`
	ExplicitTests []string `json:"explicitTests"`
	FeatureTags   []string `json:"featureTags"`
	Roots         []struct {
		Root                      string              `json:"root"`
		Tags                      []string            `json:"tags"`
		RootStatus                string              `json:"rootStatus"`
		BootStatus                string              `json:"bootStatus"`
		BootSelected              string              `json:"bootSelected"`
		BootDual                  bool                `json:"bootDual"`
		FileRoles                 map[string]string   `json:"fileRoles"`
		ParseStatuses             map[string]int      `json:"parseStatuses"`
		CallStatusCounts          map[string]int      `json:"callStatusCounts"`
		TargetStatusCounts        map[string]int      `json:"targetStatusCounts"`
		EdgeKindCounts            map[string]int      `json:"edgeKindCounts"`
		BootReachable             []string            `json:"bootReachable"`
		ConditionalCandidateFiles []string            `json:"conditionalCandidateFiles"`
		ExplicitReachable         map[string][]string `json:"explicitReachable"`
		Coverage                  map[string]int      `json:"coverage"`
	} `json:"roots"`
}

func loadF18FixtureFS(t *testing.T) (*workspace.MapFS, f18FixtureExpectations) {
	t.Helper()
	base := filepath.Join("..", "..", "testdata", "fixtures", "f18")
	expRaw, err := os.ReadFile(filepath.Join(base, "expectations.json"))
	if err != nil {
		t.Fatal(err)
	}
	var exp f18FixtureExpectations
	if err := json.Unmarshal(expRaw, &exp); err != nil {
		t.Fatal(err)
	}
	if exp.SchemaVersion != 1 || exp.WorkspaceRoot != "/fixture-workspace" || len(exp.Roots) == 0 {
		t.Fatalf("fixture expectations header = %+v", exp)
	}
	wsDir := filepath.Join(base, "workspace")
	files := map[string]string{}
	err = filepath.WalkDir(wsDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(wsDir, path)
		if rerr != nil {
			return rerr
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		files["/fixture-workspace/"+filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return newMapFS(files), exp
}

func TestF18FixtureExpectationsCoverageAndGolden(t *testing.T) {
	fsys, exp := loadF18FixtureFS(t)
	snap, ws, err := func() (*Snapshot, workspace.Snapshot, error) {
		ws, err := workspace.BuildSnapshot(fsys, "/fixture-workspace", workspace.DiscoveryOptions{})
		if err != nil {
			return nil, workspace.Snapshot{}, err
		}
		snap, err := Build(context.Background(), fsys, ws, Options{ExplicitTests: exp.ExplicitTests})
		return snap, ws, err
	}()
	if err != nil {
		t.Fatalf("fixture build: %v", err)
	}
	if len(ws.GameRoots) != len(exp.Roots) {
		t.Fatalf("fixture game roots = %+v want %d", ws.GameRoots, len(exp.Roots))
	}
	seenTags := map[string]bool{}
	for _, rootExp := range exp.Roots {
		for _, tag := range rootExp.Tags {
			seenTags[tag] = true
		}
		root := exp.WorkspaceRoot + "/" + rootExp.Root
		g, ok := snap.GraphForRoot(root)
		if !ok {
			t.Fatalf("fixture graph missing for %s (have %v)", root, graphRoots(snap))
		}
		if g.RootStatus() != rootExp.RootStatus {
			t.Errorf("%s root status = %q want %q", rootExp.Root, g.RootStatus(), rootExp.RootStatus)
		}
		br := g.BootRoot()
		selected := ""
		if br.HasSelected {
			selected = br.Selected.Path
		}
		if string(br.Status) != rootExp.BootStatus || selected != rootExp.BootSelected || br.DualPresent != rootExp.BootDual {
			t.Errorf("%s boot = %+v want status=%s selected=%s dual=%v", rootExp.Root, br, rootExp.BootStatus, rootExp.BootSelected, rootExp.BootDual)
		}
		for rel, role := range rootExp.FileRoles {
			n := findPathNode(t, g, rel)
			if string(n.Role) != role {
				t.Errorf("%s role %s = %s want %s", rootExp.Root, rel, n.Role, role)
			}
		}
		cov := g.Coverage()
		checkCounts := func(label string, want map[string]int, got map[string]int) {
			t.Helper()
			for k, v := range want {
				if got[k] != v {
					t.Errorf("%s %s[%s] = %d want %d (all=%v)", rootExp.Root, label, k, got[k], v, got)
				}
			}
		}
		checkCounts("parseStatuses", rootExp.ParseStatuses, cov.ParseStatuses)
		checkCounts("callStatusCounts", rootExp.CallStatusCounts, cov.CallsByStatus)
		checkCounts("targetStatusCounts", rootExp.TargetStatusCounts, cov.Resolutions)
		checkCounts("edgeKindCounts", rootExp.EdgeKindCounts, cov.EdgesByKind)
		if rootExp.BootReachable != nil {
			if got := filePaths(g.BootReachable()); !reflect.DeepEqual(got, rootExp.BootReachable) {
				t.Errorf("%s bootReachable = %v want %v", rootExp.Root, got, rootExp.BootReachable)
			}
		}
		if rootExp.ConditionalCandidateFiles != nil {
			if got := filePaths(g.ConditionalCandidateFiles()); !reflect.DeepEqual(got, rootExp.ConditionalCandidateFiles) {
				t.Errorf("%s conditionalCandidateFiles = %v want %v", rootExp.Root, got, rootExp.ConditionalCandidateFiles)
			}
		}
		for raw, wantPaths := range rootExp.ExplicitReachable {
			got, ok := g.ExplicitTestReachable(raw)
			if !ok {
				t.Errorf("%s explicit root %s missing", rootExp.Root, raw)
				continue
			}
			if gotPaths := filePaths(got); !reflect.DeepEqual(gotPaths, wantPaths) {
				t.Errorf("%s explicit %s = %v want %v", rootExp.Root, raw, gotPaths, wantPaths)
			}
		}
		coverageCounts := map[string]int{
			"files": cov.Files, "rubyFiles": cov.RubyFiles, "calls": cov.Calls,
			"edges": cov.Edges, "bootReachable": cov.BootReachable,
			"explicitTestReachable":     cov.ExplicitTestReachable,
			"combinedReachable":         cov.CombinedReachable,
			"conditionalCandidateFiles": cov.ConditionalCandidateFiles,
		}
		checkCounts("coverage", rootExp.Coverage, coverageCounts)
	}
	for _, tag := range exp.FeatureTags {
		if !seenTags[tag] {
			t.Errorf("fixture feature tag %q not mapped to any root expectation", tag)
		}
	}
	// Golden snapshot shape: stable virtual IDs, ranks/calls/edges/statuses/coverage.
	type goldenRoot struct {
		Root    string         `json:"root"`
		Summary map[string]any `json:"summary"`
	}
	var roots []goldenRoot
	for _, g := range snap.Graphs() {
		roots = append(roots, goldenRoot{Root: strings.TrimPrefix(g.Root(), "/fixture-workspace/"), Summary: g.GraphSummary()})
	}
	doc := map[string]any{
		"schemaVersion": 1,
		"explicitTests": exp.ExplicitTests,
		"roots":         roots,
	}
	got, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	golden.Assert(t, filepath.Join("..", "..", "testdata", "goldens", "f18", "fixture-graph.json"), got)
}

func graphRoots(s *Snapshot) []string {
	var roots []string
	for _, g := range s.Graphs() {
		roots = append(roots, g.Root())
	}
	return roots
}

func TestF18BuildWorkspaceAndBoundaryImports(t *testing.T) {
	// BuildWorkspace consumes F06 discovery with the supplied F05/F17 layout.
	fsys := newMapFS(map[string]string{
		"/ws/game/app/main.rb":      "require 'app/generated'\n",
		"/ws/game/app/generated.rb": "puts :gen\n",
	})
	layout := workspace.DefaultLayout()
	layout.BuiltinExclusions = append(layout.BuiltinExclusions, "generated")
	// BuiltinExclusions matches path segments/directories, so use generated dir.
	fsys = newMapFS(map[string]string{
		"/ws/game/app/main.rb":       "require 'generated/skip'\n",
		"/ws/game/generated/skip.rb": "puts :skip\n",
	})
	snap, err := BuildWorkspace(context.Background(), fsys, "/ws", Options{Layout: &layout})
	if err != nil {
		t.Fatal(err)
	}
	g, _ := snap.GraphForRoot("/ws/game")
	for _, n := range g.Files() {
		if strings.HasPrefix(n.ID.Path, "generated/") {
			t.Fatalf("BuildWorkspace did not consume layout exclusion: %+v", n)
		}
	}
	if got := g.UnresolvedCalls(); len(got) != 1 || got[0].Resolution.Status != TargetMissingTarget {
		t.Fatalf("excluded target require = %+v", got)
	}
	// F19/F27-style consumer mock uses only typed query APIs.
	consumer := &f18ConsumerMock{}
	consumer.consume(snap)
	if consumer.graphs != 1 || consumer.files == 0 || consumer.bootReachable != 1 || consumer.unresolved != 1 {
		t.Fatalf("consumer mock = %+v", consumer)
	}
	// Boundary: production package imports only approved layers and never
	// CLI/LSP/config/typecheck/rules/formatter/network/process APIs.
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	allowedInternal := []string{
		"github.com/asimmons91/zilant/internal/diag",
		"github.com/asimmons91/zilant/internal/engine",
		"github.com/asimmons91/zilant/internal/metadata",
		"github.com/asimmons91/zilant/internal/parser",
		"github.com/asimmons91/zilant/internal/syntax",
		"github.com/asimmons91/zilant/internal/workspace",
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		text := string(src)
		for _, forbidden := range []string{
			`"os"`, `"os/exec"`, `"net"`, `"net/http"`, `"io/ioutil"`, `"os.WriteFile"`,
			`"github.com/asimmons91/zilant/internal/cli"`,
			`"github.com/asimmons91/zilant/internal/config"`,
			`"github.com/asimmons91/zilant/internal/typecheck"`,
			`"github.com/asimmons91/zilant/internal/fix"`,
			`"github.com/asimmons91/zilant/internal/formatio"`,
			`"github.com/asimmons91/zilant/internal/lexer"`,
		} {
			if strings.Contains(text, forbidden) {
				t.Errorf("%s contains forbidden boundary import/token %s", name, forbidden)
			}
		}
		for _, imp := range strings.Split(text, "\n") {
			trim := strings.TrimSpace(imp)
			if !strings.HasPrefix(trim, `"github.com/asimmons91/zilant/`) {
				continue
			}
			allowed := false
			for _, a := range allowedInternal {
				if strings.Contains(trim, a) {
					allowed = true
					break
				}
			}
			if !allowed {
				t.Errorf("%s imports unapproved internal package: %s", name, trim)
			}
		}
	}
}

type f18ConsumerMock struct {
	graphs        int
	files         int
	bootReachable int
	unresolved    int
}

func (m *f18ConsumerMock) consume(snap *Snapshot) {
	for _, g := range snap.Graphs() {
		m.graphs++
		m.files += len(g.Files())
		m.bootReachable += len(g.BootReachable())
		m.unresolved += len(g.UnresolvedCalls())
		for _, f := range g.Files() {
			_ = g.Reachability(f.ID)
		}
		for _, role := range []workspace.Role{workspace.RoleBootEntry, workspace.RoleOrdinary, workspace.RoleConditionalSpecial, workspace.RoleAutoTest, workspace.RoleExplicitTest} {
			_ = g.FilesByRole(role)
		}
		for _, c := range g.Calls() {
			_ = g.EdgesForCall(c.ID)
			_ = g.CallsAtSpan(c.Source, c.Span)
		}
		_ = g.ConditionalCandidates()
		_ = g.ConfirmedBootEdges()
		_ = g.ConfirmedExplicitTestEdges()
		_ = g.CombinedReachable()
		_ = g.Coverage()
		_ = g.Limits()
		_ = g.BootRoot()
		_ = g.ExplicitTestRoots()
	}
}

func TestF18Round1ReviewRegressions(t *testing.T) {
	// 1. Short-circuit assignment operators are conditional contexts.
	src := strings.Join([]string{
		"SETTINGS ||= require 'app/settings'",
		"loaded &&= require 'app/extra'",
		"begin",
		"  work",
		"rescue",
		"  require 'app/rescued'",
		"else",
		"  require 'app/begin_else'",
		"end",
		"class Foo",
		"  begin",
		"    work",
		"  rescue",
		"    require 'app/class_rescued'",
		"  else",
		"    require 'app/class_else'",
		"  end",
		"end",
		"$gtk&.require 'app/safe_gtk'",
		"self&.require_relative('safe_self')",
		"",
	}, "\n")
	files := map[string]string{"/ws/game/app/main.rb": src}
	for _, target := range []string{
		"settings", "extra", "rescued", "begin_else", "class_rescued", "class_else",
		"safe_gtk", "safe_self",
	} {
		files["/ws/game/app/"+target+".rb"] = "puts :" + target + "\n"
	}
	snap, _ := buildTestSnapshot(t, files, "/ws", Options{})
	g, _ := snap.GraphForRoot("/ws/game")
	if got := filePaths(g.BootReachable()); !reflect.DeepEqual(got, []string{"app/main.rb"}) {
		t.Fatalf("conditional contexts leaked into boot reachability: %v", got)
	}
	if len(g.ConfirmedBootEdges()) != 0 {
		t.Fatalf("conditional contexts produced confirmed boot edges: %+v", g.ConfirmedBootEdges())
	}
	candTargets := map[string]bool{}
	for _, e := range g.ConditionalCandidates() {
		candTargets[e.Target.Path] = true
		if e.Reason != "conditional-context" || len(e.ContextReasons) == 0 {
			t.Errorf("candidate edge missing context: %+v", e)
		}
	}
	for _, path := range []string{
		"app/settings.rb", "app/extra.rb", "app/rescued.rb", "app/begin_else.rb",
		"app/class_rescued.rb", "app/class_else.rb", "app/safe_gtk.rb", "app/safe_self.rb",
	} {
		if !candTargets[path] {
			t.Errorf("missing conditional candidate target %s in %v", path, candTargets)
		}
	}
	for _, call := range g.Calls() {
		if call.Callee == "" || call.Status != CallExtracted {
			continue
		}
		if call.Unconditional {
			t.Errorf("call should be conditional: %+v", call)
		}
	}
	// 5. Non-exact Parser.Profile suppresses VersionSensitive.
	fbSnap, _ := buildTestSnapshot(t, map[string]string{"/ws/game/app/main.rb": "puts 1\n"}, "/ws", Options{
		Parser: parser.Options{Profile: syntax.Profile{
			ID: "dragonruby-7.25", ReleaseVersion: "7.25", Confidence: "fallback",
			Exact: false, VersionSensitive: true,
		}},
	})
	fbGraph, _ := fbSnap.GraphForRoot("/ws/game")
	_, _, conf, exact, vs := fbGraph.Profile()
	if conf != "fallback" || exact || vs {
		t.Fatalf("fallback parser profile exact=%v versionSensitive=%v", exact, vs)
	}
	if cov := fbGraph.Coverage(); cov.ExactProfile || cov.VersionSensitive {
		t.Fatalf("fallback coverage profile flags = %+v", cov)
	}
}

func TestF18CancellationMidBuildAndOptionsContext(t *testing.T) {
	files := map[string]string{
		"/ws/game/app/main.rb": "require 'app/a'\n",
		"/ws/game/app/a.rb":    "puts :a\n",
	}
	baseFS := newMapFS(files)
	ws, err := workspace.BuildSnapshot(baseFS, "/ws", workspace.DiscoveryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// Explicit method context wins.
	if _, err := Build(ctx, baseFS, ws, Options{}); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("explicit canceled context err = %v", err)
	}
	// Options.Context is honored when method context is nil or Background.
	if _, err := Build(nil, baseFS, ws, Options{Context: ctx}); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("Options.Context nil method err = %v", err)
	}
	if _, err := Build(context.Background(), baseFS, ws, Options{Context: ctx}); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("Options.Context Background method err = %v", err)
	}
	// Manager configured with Options.Context honors cancellation on nil ctx.
	mgr := NewManager(baseFS, Options{Context: ctx})
	if _, err := mgr.Build(nil, ws); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("manager Options.Context Build err = %v", err)
	}
	if _, _, err := mgr.Update(nil, ws, nil); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("manager Options.Context Update err = %v", err)
	}
	// Mid-build cancellation after the first file read aborts promptly.
	readCtx, readCancel := context.WithCancel(context.Background())
	wrapper := &cancelAfterReadFS{MapFS: baseFS, cancel: readCancel, cancelAfter: 1}
	if _, err := Build(readCtx, wrapper, ws, Options{}); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("mid-build cancellation err = %v", err)
	}
	// bfsReach observes context cancellation directly.
	live, err := Build(context.Background(), baseFS, ws, Options{})
	if err != nil {
		t.Fatal(err)
	}
	lg, _ := live.GraphForRoot("/ws/game")
	if _, _, _, err := lg.bfsReach(ctx, lg.BootRoot().Selected, 10); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("bfsReach canceled err = %v", err)
	}
	// Extraction observes context cancellation directly.
	pres, err := parser.Parse(context.Background(), []byte("require 'app/a'\n"), parser.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := extractCallsContext(ctx, lg.BootRoot().Selected, pres); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("extractCallsContext canceled err = %v", err)
	}
	// Snapshot revision hashing observes cancellation directly.
	if _, err := computeSnapshotRevision(ctx, live); err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("computeSnapshotRevision canceled err = %v", err)
	}
}

type cancelAfterReadFS struct {
	*workspace.MapFS
	cancel      context.CancelFunc
	cancelAfter int
	reads       int
}

func (f *cancelAfterReadFS) ReadFile(name string) ([]byte, error) {
	data, err := f.MapFS.ReadFile(name)
	if err == nil {
		f.reads++
		if f.reads >= f.cancelAfter {
			f.cancel()
		}
	}
	return data, err
}
