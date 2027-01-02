package loadgraph

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/workspace"
)

func fuzzLoadGraphOptions() Options {
	return Options{
		Parser: parser.Options{
			MaxInputBytes:   8 << 10,
			MaxNestingDepth: 32,
			MaxTokens:       4096,
			MaxDiagnostics:  20,
			MaxErrors:       20,
		},
		MaxFiles: 20, MaxCalls: 50, MaxEdges: 50,
		MaxReachabilityDepth: 8, MaxParseErrors: 4,
	}
}

func FuzzLoadGraph(f *testing.F) {
	seeds := []struct {
		main, helper, test string
		mode               uint8
	}{
		{"require 'app/helper'\n", "puts :helper\n", "require 'app/helper'\n", 1},
		{"\xef\xbb\xbfrequire 'app/helper'\r\n", "require_relative '../main'\r\n", "puts :test\r\n", 2},
		{"require 'app/helper'\nif cond\n  require 'app/helper'\nend\n", "def f\n  require 'app/helper'\nend\n", "require 'app/helper'\n", 19},
		{"require 'app/helper' + 'x'\nrequire x\nKernel.require 'y'\n", "require *args\n", "require 'missing'\n", 255},
		{"def broken(\n", "require 'app/helper'\n\xff", "", 0},
		{strings.Repeat("(", 200) + "1" + strings.Repeat(")", 200), "puts :x\n", "", 1},
		{"", "", "", 0},
	}
	for _, s := range seeds {
		f.Add(s.main, s.helper, s.test, s.mode)
	}
	f.Fuzz(func(t *testing.T, mainSrc, helperSrc, testSrc string, mode uint8) {
		files := map[string]string{
			"/ws/game/app/main.rb":      mainSrc,
			"/ws/game/app/helper.rb":    helperSrc,
			"/ws/game/tests/x_tests.rb": testSrc,
		}
		if mode&1 != 0 {
			files["/ws/game/app/helper.rbc"] = "compiled-helper"
		}
		if mode&2 != 0 {
			files["/ws/game/app/main.rbc"] = "compiled-main"
		}
		if mode&4 != 0 {
			files["/ws/game/repl.rb"] = helperSrc
		}
		if mode&8 != 0 {
			files["/ws/game/app/brotli.rb"] = "\xef\xbb\xbf" + helperSrc
		}
		fsys := newMapFS(files)
		ws, err := workspace.BuildSnapshot(fsys, "/ws", workspace.DiscoveryOptions{})
		if err != nil {
			t.Fatalf("workspace snapshot: %v", err)
		}
		opts := fuzzLoadGraphOptions()
		if mode&16 != 0 {
			opts.ExplicitTests = []string{"tests/x_tests.rb"}
		}
		if mode&32 != 0 {
			opts.ExplicitTests = append(opts.ExplicitTests, "tests/missing")
		}
		if mode&64 != 0 {
			opts.MaxReachabilityDepth = 1
			opts.MaxCalls = 2
		}
		ctx := context.Background()
		snap, err := Build(ctx, fsys, ws, opts)
		if err != nil {
			t.Fatalf("build: %v", err)
		}
		if len(snap.Graphs()) != 1 {
			t.Fatalf("graphs = %d", len(snap.Graphs()))
		}
		g := snap.Graphs()[0]
		// Deterministic repeated build from the same F06 snapshot.
		snap2, err := Build(ctx, fsys, ws, opts)
		if err != nil {
			t.Fatalf("repeat build: %v", err)
		}
		if snap.Revision() != snap2.Revision() {
			t.Fatalf("nondeterministic revision: %s vs %s", snap.Revision(), snap2.Revision())
		}
		ja, _ := json.Marshal(g.GraphSummary())
		jb, _ := json.Marshal(snap2.Graphs()[0].GraphSummary())
		if string(ja) != string(jb) {
			t.Fatalf("nondeterministic graph summary")
		}
		// All files/calls/edges have canonical sorted deterministic ordering.
		filesOut := g.Files()
		for i := 1; i < len(filesOut); i++ {
			if !fileIDLess(filesOut[i-1].ID, filesOut[i].ID) {
				t.Fatalf("files not sorted at %d", i)
			}
		}
		for _, c := range g.Calls() {
			if c.ID == "" || c.Source.Path == "" || c.Span.Start < 0 || c.Span.End < c.Span.Start {
				t.Fatalf("invalid call record: %+v", c)
			}
			if c.Status != CallExtracted && (c.Resolution != nil || len(g.EdgesForCall(c.ID)) != 0) {
				t.Fatalf("skipped call leaked resolution/edge: %+v", c)
			}
		}
		for _, e := range g.Edges() {
			if e.Source.Path == "" || e.Target.Path == "" || e.CallID == "" {
				t.Fatalf("invalid edge: %+v", e)
			}
			call, ok := g.Call(e.CallID)
			if !ok || call.Status != CallExtracted || call.Resolution == nil {
				t.Fatalf("edge references non-extracted call: %+v", e)
			}
			if e.Kind != EdgeConfirmedBoot && e.Kind != EdgeConfirmedExplicitTest && e.Kind != EdgeConditionalCandidate {
				t.Fatalf("invalid edge kind: %+v", e)
			}
			// Confirmed edges only from root-unconditional calls and resolved targets.
			if (e.Kind == EdgeConfirmedBoot || e.Kind == EdgeConfirmedExplicitTest) && !call.Unconditional {
				t.Fatalf("confirmed edge from conditional call: %+v call=%+v", e, call)
			}
			if call.Resolution.Status != TargetResolved && call.Resolution.Status != TargetCompiledTarget {
				t.Fatalf("edge target status not resolved: %+v", e)
			}
		}
		if g.Partial() && len(g.Limits()) == 0 {
			t.Fatal("partial graph missing typed limits")
		}
		// Explicit-test roots must never change boot reachability or boot edges.
		noExplicitOpts := opts
		noExplicitOpts.ExplicitTests = nil
		snapNo, err := Build(ctx, fsys, ws, noExplicitOpts)
		if err != nil {
			t.Fatalf("no-explicit build: %v", err)
		}
		gNo := snapNo.Graphs()[0]
		if !reflect.DeepEqual(filePaths(g.BootReachable()), filePaths(gNo.BootReachable())) {
			t.Fatalf("explicit tests changed boot reachability: %v vs %v", filePaths(g.BootReachable()), filePaths(gNo.BootReachable()))
		}
		if len(g.ConfirmedBootEdges()) != len(gNo.ConfirmedBootEdges()) {
			t.Fatalf("explicit tests changed confirmed boot edges: %d vs %d", len(g.ConfirmedBootEdges()), len(gNo.ConfirmedBootEdges()))
		}
		// Canceled contexts return promptly and do not panic.
		cctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := Build(cctx, fsys, ws, opts); err == nil {
			t.Fatal("canceled build succeeded")
		}
	})
}

func FuzzRequireResolve(f *testing.F) {
	f.Add("app/foo", "require", "", uint8(0))
	f.Add("app/foo.rb", "require_relative", "app/main.rb", uint8(1))
	f.Add("app/foo.rbc", "require", "app/main.rb", uint8(0))
	f.Add("../escape", "require_relative", "app/sub/x.rb", uint8(1))
	f.Add("/abs/path", "require", "", uint8(2))
	f.Add("app\\foo", "require", "", uint8(0))
	f.Add("shaders/a.hlsl", "require", "", uint8(0))
	f.Add("lib/foo.rbc/bar.rbc", "require", "", uint8(1))
	f.Add("~/x", "require", "", uint8(0))
	f.Add("\xff\x00", "require", "", uint8(2))
	f.Fuzz(func(t *testing.T, raw, callee, source string, mode uint8) {
		if len(raw) > 512 {
			raw = raw[:512]
		}
		if len(source) > 512 {
			source = source[:512]
		}
		indexed := []string{"app/foo.rb", "app/foo.rbc", "lib/bar.rb", "shaders/a.hlsl", "app/main.rb", "app/sub/x.rb"}
		c := callee
		switch mode % 3 {
		case 0:
			c = CalleeRequire
		case 1:
			c = CalleeRequireRelative
		case 2:
			c = callee
		}
		res := ResolveRequire(raw, c, source, indexed)
		validStatus := map[TargetStatus]bool{
			TargetResolved: true, TargetCompiledTarget: true, TargetMissingTarget: true,
			TargetOutOfRoot: true, TargetAbsolute: true, TargetUnsupported: true, TargetUnknown: true,
		}
		if !validStatus[res.Status] {
			t.Fatalf("invalid target status %q", res.Status)
		}
		if res.HasTarget != (res.Status == TargetResolved || res.Status == TargetCompiledTarget) {
			t.Fatalf("HasTarget/status mismatch: %+v", res)
		}
		if res.HasTarget {
			if res.TargetPath == "" || strings.HasPrefix(res.TargetPath, "/") ||
				strings.Contains(res.TargetPath, "\\") || strings.Contains(res.TargetPath, "..") {
				t.Fatalf("unsafe resolved target path: %+v", res)
			}
			if res.Status == TargetCompiledTarget && !strings.HasSuffix(res.TargetPath, ".rbc") {
				t.Fatalf("compiled target not .rbc: %+v", res)
			}
			if res.Status == TargetResolved && !strings.HasSuffix(res.TargetPath, ".rb") {
				t.Fatalf("resolved target not .rb: %+v", res)
			}
		}
		if res.ShaderTarget && res.Status != TargetUnsupported {
			t.Fatalf("shader target status: %+v", res)
		}
		// Resolution is pure/deterministic.
		again := ResolveRequire(raw, c, source, indexed)
		if !reflect.DeepEqual(res, again) {
			t.Fatalf("nondeterministic resolution: %+v vs %+v", res, again)
		}
	})
}
