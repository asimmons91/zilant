package engine

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/asimmons91/zilant/internal/config"
	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/workspace"
)

func embeddedRegistry(t *testing.T) *metadata.Registry {
	t.Helper()
	reg, err := metadata.Default()
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func addValidSDK(fsys *workspace.MapFS, root, version string) {
	fsys.AddFile(root+"/docs/version.txt", version+"\n")
	fsys.AddFile(root+"/CHANGELOG-CURR.txt", "* "+version+"\n** synthetic\n* 0.1\n")
	fsys.AddFile(root+"/VERSION.txt", "date: 2026-12-30\ngit: 0123456789abcdef\n")
}

func defaultConfig(scopeRoot, configPath string) config.Effective {
	return config.Default(scopeRoot, configPath)
}

func TestInspectSDKValidVariantsAndErrors(t *testing.T) {
	fsys := workspace.NewMapFS()
	addValidSDK(fsys, "/sdk", "7.25")
	info := InspectSDK(fsys, "/sdk")
	if info.Status != SDKStatusValid || info.VersionRaw != "7.25" || info.BuildDate != "2026-12-30" || info.GitSHA != "0123456789abcdef" || info.ProvenanceStatus != "available" {
		t.Fatalf("valid inspect = %+v", info)
	}
	// BOM/CRLF/numeric-equal spellings.
	fsys2 := workspace.NewMapFS()
	fsys2.AddFile("/sdk/docs/version.txt", "\ufeff 7.25.0 \r\n")
	fsys2.AddFile("/sdk/CHANGELOG-CURR.txt", "\ufeff* 7.25\r\n* 7.24\r\n")
	info = InspectSDK(fsys2, "/sdk")
	if info.Status != SDKStatusValid || info.VersionRaw != "7.25.0" || info.ProvenanceStatus != ProvenanceUnavailable {
		t.Fatalf("BOM/CRLF inspect = %+v", info)
	}
	// Missing/mismatch/invalid version files.
	cases := []struct {
		name   string
		files  map[string]string
		reason string
	}{
		{"missing docs", map[string]string{"CHANGELOG-CURR.txt": "* 7.25\n"}, "docs/version.txt"},
		{"missing changelog", map[string]string{"docs/version.txt": "7.25\n"}, "CHANGELOG-CURR.txt"},
		{"unparseable docs", map[string]string{"docs/version.txt": "v7.25\n", "CHANGELOG-CURR.txt": "* 7.25\n"}, "leading v"},
		{"mismatch", map[string]string{"docs/version.txt": "7.25\n", "CHANGELOG-CURR.txt": "* 7.24\n"}, "disagree"},
		{"bad changelog top", map[string]string{"docs/version.txt": "7.25\n", "CHANGELOG-CURR.txt": "* abc\n"}, "top version"},
	}
	for _, tc := range cases {
		m := workspace.NewMapFS()
		for p, c := range tc.files {
			m.AddFile("/sdk/"+p, c)
		}
		got := InspectSDK(m, "/sdk")
		if got.Status != SDKStatusInvalidVersion || !strings.Contains(got.Reason, tc.reason) {
			t.Errorf("%s: inspect = %+v", tc.name, got)
		}
	}
	// Invalid UTF-8.
	m := workspace.NewMapFS()
	m.AddFile("/sdk/docs/version.txt", string([]byte{0xff, 0xfe}))
	m.AddFile("/sdk/CHANGELOG-CURR.txt", "* 7.25\n")
	if got := InspectSDK(m, "/sdk"); got.Status != SDKStatusInvalidVersion || !strings.Contains(got.Reason, "UTF-8") {
		t.Fatalf("invalid UTF-8 = %+v", got)
	}
	// Malformed optional VERSION.txt -> provenance unavailable but valid version.
	m = workspace.NewMapFS()
	addValidSDK(m, "/sdk", "7.25")
	m.SetFile("/sdk/VERSION.txt", "garbage\n")
	got := InspectSDK(m, "/sdk")
	if got.Status != SDKStatusValid || got.ProvenanceStatus != ProvenanceUnavailable {
		t.Fatalf("malformed VERSION = %+v", got)
	}
	// Never reads EULA/license key files.
	m = workspace.NewMapFS()
	addValidSDK(m, "/sdk", "7.25")
	m.ReadErrors["/sdk/eula.txt"] = errors.New("must not read")
	m.ReadErrors["/sdk/license.key"] = errors.New("must not read")
	if got := InspectSDK(m, "/sdk"); got.Status != SDKStatusValid {
		t.Fatalf("inspection touched forbidden files: %+v", got)
	}
	// Directory path missing is invalid.
	if got := InspectSDK(workspace.NewMapFS(), "/missing"); got.Status != SDKStatusInvalidVersion {
		t.Fatalf("missing root = %+v", got)
	}
}

func TestResolveTargetMatrixAndWarnings(t *testing.T) {
	reg := embeddedRegistry(t)
	fsys := workspace.NewMapFS()
	fsys.AddFile("/ws/mygame/app/main.rb", "")
	base := defaultConfig("/ws", "")

	resolve := func(t *testing.T, content string, lsp bool, fs *workspace.MapFS, env map[string]string, detected string) *ResolvedEngine {
		t.Helper()
		cfg := base
		if content != "" {
			var diags []diag.Diagnostic
			cfg, diags = config.Parse([]byte(content), "/ws/zilant.toml", nil)
			if len(diags) > 0 {
				t.Fatalf("config parse failed: %+v", diags)
			}
		}
		if fs == nil {
			fs = fsys
		}
		envCopy := map[string]string{}
		for k, v := range env {
			envCopy[k] = v
		}
		res, err := Resolve(ResolveOptions{FS: fs, Registry: reg, Config: cfg, GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", LSP: lsp, Env: envCopy, Platform: "linux", DetectedSDKRoot: detected})
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		return res
	}

	// Unset target, no SDK: inferred newest, quiet, version-sensitive suppressed.
	res := resolve(t, "", false, nil, nil, "")
	if res.ProfileID != "dragonruby-7.25" || res.MatchKind != MatchInferredNewest || res.VersionSensitiveDiagnosticsEnabled || len(res.Warnings) != 0 {
		t.Fatalf("inferred newest = %+v", res)
	}
	if res.SDK.Status != SDKStatusAbsent || res.RequestedTarget.Source != SourceInferred {
		t.Fatalf("inferred status = %+v", res)
	}
	// Explicit exact forms 7.25 / 7.25.0 / padded numeric match.
	for _, v := range []string{"7.25", "7.25.0"} {
		r := resolve(t, "schema-version = 1\n[engine]\nversion = \""+v+"\"\n", false, nil, nil, "")
		if r.MatchKind != MatchExact || !r.VersionSensitiveDiagnosticsEnabled || r.Confidence != "exact" || len(r.Warnings) != 0 || r.RequestedTarget.Source != SourceConfig {
			t.Fatalf("exact %s = %+v", v, r)
		}
	}
	// Explicit unbundled older/newer clamps with warnings.
	r24 := resolve(t, "schema-version = 1\n[engine]\nversion = \"7.24\"\n", false, nil, nil, "")
	if r24.MatchKind != MatchOldestEdge || r24.VersionSensitiveDiagnosticsEnabled || len(r24.Warnings) != 1 || r24.Warnings[0].Code != CodeVersionUnbundled || r24.Warnings[0].Severity != diag.SeverityWarning {
		t.Fatalf("7.24 = %+v", r24)
	}
	if r24.Warnings[0].FieldPath != "engine.version" || r24.Warnings[0].ConfigPath != "/ws/zilant.toml" || r24.Warnings[0].Range.Start.Line != 3 {
		t.Fatalf("config warning metadata = %+v", r24.Warnings[0])
	}
	if r24.Warnings[0].SelectedProfile != "dragonruby-7.25" || !strings.Contains(r24.Warnings[0].Message, "7.24") {
		t.Fatalf("unbundled warning = %+v", r24.Warnings[0])
	}
	r26 := resolve(t, "schema-version = 1\n[engine]\nversion = \"7.26\"\n", false, nil, nil, "")
	if r26.MatchKind != MatchNewestEdge || len(r26.Warnings) != 1 || r26.Warnings[0].Code != CodeVersionUnbundled {
		t.Fatalf("7.26 = %+v", r26)
	}
	// Unparseable/empty targets fall back to newest bundled with warning.
	for _, raw := range []string{"v7.25", "7.25-beta", "07.25", ""} {
		r := resolve(t, "schema-version = 1\n[engine]\nversion = \""+raw+"\"\n", false, nil, nil, "")
		if r.MatchKind != MatchNewestBundledUnparseable || r.VersionSensitiveDiagnosticsEnabled || len(r.Warnings) != 1 || r.Warnings[0].Code != CodeVersionUnparseable {
			t.Fatalf("unparseable %q = %+v", raw, r)
		}
		if r.Warnings[0].Severity != diag.SeverityWarning {
			t.Fatalf("unparseable severity = %+v", r.Warnings[0])
		}
	}
	// CLI override wins over config and warnings carry no config field metadata.
	rCLI := resolve(t, "schema-version = 1\n[engine]\nversion = \"7.24\"\n", false, nil, nil, "")
	// apply CLI override manually through effective clone
	cfg := base
	cfg, _ = config.Parse([]byte("schema-version = 1\n[engine]\nversion = \"7.24\"\n"), "/ws/zilant.toml", nil)
	cliVer := "7.25"
	cfg.ApplyOverrides(config.Overrides{EngineVersion: &cliVer})
	res, err := Resolve(ResolveOptions{FS: fsys, Registry: reg, Config: cfg, GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", Env: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if res.RequestedTarget.Source != SourceCLI || res.MatchKind != MatchExact || len(res.Warnings) != 0 {
		t.Fatalf("cli override = %+v", res)
	}
	_ = rCLI
	// CLI unbundled warning has no config path metadata.
	cliVer = "7.26"
	cfg.ApplyOverrides(config.Overrides{EngineVersion: &cliVer})
	res, _ = Resolve(ResolveOptions{FS: fsys, Registry: reg, Config: cfg, GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", Env: map[string]string{}})
	if len(res.Warnings) != 1 || res.Warnings[0].ConfigPath != "" || res.Warnings[0].FieldPath != "" {
		t.Fatalf("cli warning metadata = %+v", res.Warnings)
	}

	// Explicit target + SDK mismatch info warning; target wins; mismatch info separate.
	sdkFS := workspace.NewMapFS()
	sdkFS.AddFile("/ws/mygame/app/main.rb", "")
	addValidSDK(sdkFS, "/ws/sdk", "7.25")
	rm := resolve(t, "schema-version = 1\n[engine]\nversion = \"7.24\"\n", false, sdkFS, map[string]string{"ZILANT_DRAGONRUBY_PATH": "/ws/sdk"}, "")
	if len(rm.Warnings) != 2 {
		t.Fatalf("expected unbundled+mismatch warnings, got %+v", rm.Warnings)
	}
	codes := map[string]Warning{}
	for _, w := range rm.Warnings {
		codes[w.Code] = w
	}
	if codes[CodeVersionUnbundled].Code == "" || codes[CodeSDKVersionMismatch].Severity != diag.SeverityInfo {
		t.Fatalf("mismatch warnings = %+v", codes)
	}
	if rm.ProfileID != "dragonruby-7.25" || rm.RequestedTarget.Source != SourceConfig {
		t.Fatalf("explicit target win = %+v", rm)
	}
	// Numeric-equal SDK/target (7.25 vs 7.25.0) -> no mismatch.
	sdkEq := workspace.NewMapFS()
	sdkEq.AddFile("/ws/mygame/app/main.rb", "")
	addValidSDK(sdkEq, "/ws/sdk", "7.25.0")
	req := resolve(t, "schema-version = 1\n[engine]\nversion = \"7.25\"\n", false, sdkEq, map[string]string{"ZILANT_DRAGONRUBY_PATH": "/ws/sdk"}, "")
	if len(req.Warnings) != 0 || req.MatchKind != MatchExact {
		t.Fatalf("numeric equal SDK = %+v", req)
	}
	// Unset target + valid SDK version exact -> source sdk exact no warning.
	rsdk := resolve(t, "", false, sdkFS, map[string]string{"ZILANT_DRAGONRUBY_PATH": "/ws/sdk"}, "")
	if rsdk.RequestedTarget.Source != SourceSDK || rsdk.MatchKind != MatchExact || !rsdk.VersionSensitiveDiagnosticsEnabled || len(rsdk.Warnings) != 0 {
		t.Fatalf("sdk exact = %+v", rsdk)
	}
	// Unset target + valid SDK unbundled -> warning from SDK source, no config field.
	sdkUnb := workspace.NewMapFS()
	addValidSDK(sdkUnb, "/sdk", "7.26")
	runb := resolve(t, "", false, sdkUnb, map[string]string{"ZILANT_DRAGONRUBY_PATH": "/sdk"}, "")
	if runb.RequestedTarget.Source != SourceSDK || runb.MatchKind != MatchNewestEdge || len(runb.Warnings) != 1 || runb.Warnings[0].Code != CodeVersionUnbundled || runb.Warnings[0].FieldPath != "" {
		t.Fatalf("sdk unbundled = %+v", runb)
	}
	// Detected SDK root invalid with unset target -> sdk-version-invalid fallback warning.
	badDet := workspace.NewMapFS()
	badDet.AddFile("/ws/mygame/app/main.rb", "")
	badDet.AddFile("/bad/docs/version.txt", "nonsense\n")
	badDet.AddFile("/bad/CHANGELOG-CURR.txt", "* 7.25\n")
	rbad := resolve(t, "", false, badDet, map[string]string{}, "/bad")
	if rbad.MatchKind != MatchNewestBundledUnparseable || len(rbad.Warnings) != 1 || rbad.Warnings[0].Code != CodeSDKVersionInvalid {
		t.Fatalf("detected invalid sdk = %+v", rbad)
	}
	// Nil/empty registry is internal error.
	if _, err := Resolve(ResolveOptions{Registry: nil}); !errors.Is(err, ErrMetadataUnavailable) {
		t.Fatalf("nil registry err = %v", err)
	}
	if _, err := Resolve(ResolveOptions{Registry: &metadata.Registry{}}); !errors.Is(err, ErrMetadataUnavailable) {
		t.Fatalf("empty registry err = %v", err)
	}
}

func TestSDKDiscoveryPrecedenceAndInvalidHandling(t *testing.T) {
	reg := embeddedRegistry(t)
	fsys := workspace.NewMapFS()
	fsys.AddFile("/ws/mygame/app/main.rb", "")
	addValidSDK(fsys, "/cfg/sdkconfig", "7.25")
	addValidSDK(fsys, "/ws/sdkclient", "7.25")
	addValidSDK(fsys, "/env/sdkenv", "7.25")
	addValidSDK(fsys, "/ws/.dragonruby-sdk", "7.25")
	addValidSDK(fsys, "/ws/vendor/dragonruby", "7.25")
	addValidSDK(fsys, "/opt/dragonruby", "7.25")
	baseCfg := func(sdkPath string, source config.Source) config.Effective {
		cfg := defaultConfig("/cfg", "/cfg/zilant.toml")
		cfg.Engine.SDKPath = config.Value[string]{Value: sdkPath, Source: source, Set: true}
		return cfg
	}
	// 1. Config sdk-path wins over client/env/workspace/standard; relative to config scope root.
	res, err := Resolve(ResolveOptions{
		FS: fsys, Registry: reg, Config: baseCfg("sdkconfig", config.SourceConfig),
		GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", ConfigScopeRoot: "/cfg", CWD: "/ws",
		LSP: true, Env: map[string]string{"ZILANT_DRAGONRUBY_PATH": "/env/sdkenv"}, Platform: "linux",
	})
	if err != nil || res.SDK.Root != "/cfg/sdkconfig" || res.SDK.Source != SourceConfig || res.MatchKind != MatchExact || len(res.Warnings) != 0 {
		t.Fatalf("config sdk precedence = %+v err=%v", res, err)
	}
	// 2. LSP client setting wins over env; relative to workspace root.
	clientCfg := config.Default("/cfg", "")
	clientSDK := "/ws/sdkclient"
	clientCfg.ApplyClientFallbacks(config.ClientFallbacks{SDKPath: &clientSDK})
	res, err = Resolve(ResolveOptions{
		FS: fsys, Registry: reg, Config: clientCfg,
		GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", ConfigScopeRoot: "/cfg", CWD: "/ws",
		LSP: true, Env: map[string]string{"ZILANT_DRAGONRUBY_PATH": "/env/sdkenv"}, Platform: "linux",
	})
	if err != nil || res.SDK.Root != "/ws/sdkclient" || res.SDK.Source != SourceClient {
		t.Fatalf("client sdk precedence = %+v err=%v", res, err)
	}
	// CLI skips client setting and uses env.
	res, _ = Resolve(ResolveOptions{
		FS: fsys, Registry: reg, Config: clientCfg,
		GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", ConfigScopeRoot: "/cfg", CWD: "/ws",
		LSP: false, Env: map[string]string{"ZILANT_DRAGONRUBY_PATH": "/env/sdkenv"}, Platform: "linux",
	})
	if res.SDK.Root != "/env/sdkenv" || res.SDK.Source != SourceEnv {
		t.Fatalf("cli skip client = %+v", res.SDK)
	}
	// 3. Env relative to CLI cwd vs LSP workspace root.
	res, _ = Resolve(ResolveOptions{
		FS: fsys, Registry: reg, Config: defaultConfig("/cfg", ""),
		GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", ConfigScopeRoot: "/cfg", CWD: "/env",
		LSP: false, Env: map[string]string{"ZILANT_DRAGONRUBY_PATH": "sdkenv"}, Platform: "linux",
	})
	if res.SDK.Root != "/env/sdkenv" || res.SDK.Source != SourceEnv {
		t.Fatalf("env relative cwd = %+v", res.SDK)
	}
	// 4. Workspace-local candidates in fixed order.
	noEnv := map[string]string{}
	res, _ = Resolve(ResolveOptions{FS: fsys, Registry: reg, Config: defaultConfig("/ws", ""), GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", Env: noEnv, Platform: "linux"})
	if res.SDK.Root != "/ws/.dragonruby-sdk" || res.SDK.Source != SourceWorkspace {
		t.Fatalf("workspace local order = %+v", res.SDK)
	}
	// F06 detected SDK root takes priority over fixed workspace-local list.
	detDetected := workspace.NewMapFS()
	detDetected.AddFile("/ws/mygame/app/main.rb", "")
	addValidSDK(detDetected, "/ws/detected", "7.25")
	addValidSDK(detDetected, "/ws/.dragonruby-sdk", "7.25")
	res, _ = Resolve(ResolveOptions{FS: detDetected, Registry: reg, Config: defaultConfig("/ws", ""), GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", DetectedSDKRoot: "/ws/detected", Env: noEnv, Platform: "linux"})
	if res.SDK.Root != "/ws/detected" || res.SDK.Source != SourceWorkspace {
		t.Fatalf("detected root priority = %+v", res.SDK)
	}
	// 5. PATH executable symlink resolves to parent SDK root.
	pathFS := workspace.NewMapFS()
	pathFS.AddFile("/ws/mygame/app/main.rb", "")
	addValidSDK(pathFS, "/tools/sdk", "7.25")
	pathFS.AddFile("/tools/sdk/runner", "binary")
	pathFS.AddSymlink("/bin/dragonruby", "/tools/sdk/runner")
	res, _ = Resolve(ResolveOptions{FS: pathFS, Registry: reg, Config: defaultConfig("/ws", ""), GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", Env: map[string]string{"PATH": "/bin"}, Platform: "linux"})
	if res.SDK.Root != "/tools/sdk" || res.SDK.Source != SourcePATH {
		t.Fatalf("PATH lookup = %+v", res.SDK)
	}
	// 6. Standard locations per OS (fake env paths).
	for _, tc := range []struct {
		platform string
		env      map[string]string
		root     string
	}{
		{"linux", map[string]string{"HOME": "/home/u"}, "/opt/dragonruby"},
		{"darwin", map[string]string{"HOME": "/home/u"}, "/Applications/DragonRuby"},
		{"windows", map[string]string{"ProgramFiles": "/prog"}, "/prog/DragonRuby"},
	} {
		stdFS := workspace.NewMapFS()
		stdFS.AddFile("/ws/mygame/app/main.rb", "")
		addValidSDK(stdFS, tc.root, "7.25")
		r, _ := Resolve(ResolveOptions{FS: stdFS, Registry: reg, Config: defaultConfig("/ws", ""), GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", Env: tc.env, Platform: tc.platform})
		if r.SDK.Root != tc.root || r.SDK.Source != SourceStandard {
			t.Errorf("%s standard lookup = %+v", tc.platform, r.SDK)
		}
	}
	// Explicit configured invalid stops fallback even when env/workspace valid.
	res, _ = Resolve(ResolveOptions{
		FS: fsys, Registry: reg, Config: baseCfg("/missing/sdk", config.SourceConfig),
		GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", ConfigScopeRoot: "/cfg",
		Env: map[string]string{"ZILANT_DRAGONRUBY_PATH": "/env/sdkenv"}, Platform: "linux",
	})
	if res.SDK.Status != SDKStatusInvalidConfigured || len(res.Warnings) != 1 || res.Warnings[0].Code != CodeSDKInvalidConfigured {
		t.Fatalf("invalid config SDK fallback = %+v", res)
	}
	if res.Warnings[0].FieldPath != "engine.sdk-path" || res.Warnings[0].ConfigPath != "/cfg/zilant.toml" {
		t.Fatalf("invalid config warning field = %+v", res.Warnings[0])
	}
	if res.ProfileID != "dragonruby-7.25" || res.MatchKind != MatchInferredNewest || res.VersionSensitiveDiagnosticsEnabled {
		t.Fatalf("invalid config target fallback = %+v", res)
	}
	// Empty config sdk-path explicit invalid.
	res, _ = Resolve(ResolveOptions{FS: fsys, Registry: reg, Config: baseCfg("", config.SourceConfig), GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", ConfigScopeRoot: "/cfg", Env: noEnv, Platform: "linux"})
	if res.SDK.Status != SDKStatusInvalidConfigured || len(res.Warnings) != 1 || res.Warnings[0].Code != CodeSDKInvalidConfigured {
		t.Fatalf("empty sdk-path = %+v", res)
	}
	// Invalid env explicit stops fallback.
	envBadFS := workspace.NewMapFS()
	envBadFS.AddFile("/ws/mygame/app/main.rb", "")
	addValidSDK(envBadFS, "/ws/.dragonruby-sdk", "7.25")
	res, _ = Resolve(ResolveOptions{FS: envBadFS, Registry: reg, Config: defaultConfig("/ws", ""), GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", Env: map[string]string{"ZILANT_DRAGONRUBY_PATH": "/nope"}, Platform: "linux"})
	if res.SDK.Status != SDKStatusInvalidConfigured || res.SDK.Source != SourceEnv || len(res.Warnings) != 1 || res.Warnings[0].Code != CodeSDKInvalidConfigured || res.Warnings[0].FieldPath != "" {
		t.Fatalf("invalid env SDK = %+v", res)
	}
	// Tilde is not expanded.
	res, _ = Resolve(ResolveOptions{FS: fsys, Registry: reg, Config: baseCfg("~/sdk", config.SourceConfig), GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", ConfigScopeRoot: "/cfg", Env: noEnv, Platform: "linux"})
	if res.SDK.Status != SDKStatusInvalidConfigured || res.SDK.Root != "/cfg/~/sdk" {
		t.Fatalf("tilde expansion unexpected = %+v", res.SDK)
	}
	// Opportunistic invalid candidates skipped, recorded, no noisy warnings.
	oppFS := workspace.NewMapFS()
	oppFS.AddFile("/ws/mygame/app/main.rb", "")
	oppFS.AddFile("/ws/.dragonruby-sdk/docs/version.txt", "bad\n")
	oppFS.AddFile("/ws/.dragonruby-sdk/CHANGELOG-CURR.txt", "* bad\n")
	addValidSDK(oppFS, "/ws/vendor/dragonruby", "7.25")
	res, _ = Resolve(ResolveOptions{FS: oppFS, Registry: reg, Config: defaultConfig("/ws", ""), GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", Env: noEnv, Platform: "linux"})
	if res.SDK.Root != "/ws/vendor/dragonruby" || len(res.Warnings) != 0 || len(res.SDK.Candidates) < 2 {
		t.Fatalf("opportunistic skip = %+v", res.SDK)
	}
}

func strptr(s string) *string { return &s }

func TestTierResolutionAndFutureSignals(t *testing.T) {
	reg := embeddedRegistry(t)
	fsys := workspace.NewMapFS()
	fsys.AddFile("/ws/mygame/app/main.rb", "")
	addValidSDK(fsys, "/ws/sdk", "7.25")
	// Base/default and Pro SDK never infer tier.
	res, _ := Resolve(ResolveOptions{FS: fsys, Registry: reg, Config: defaultConfig("/ws", ""), GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", Env: map[string]string{"ZILANT_DRAGONRUBY_PATH": "/ws/sdk"}, Platform: "linux"})
	if res.Tier != "unknown" || res.TierSource != "unknown" || res.TierStatus != "sdk-signal-unavailable" {
		t.Fatalf("tier inference leaked: %+v %q %q", res.Tier, res.TierSource, res.TierStatus)
	}
	// CLI/config precedence.
	cliCfg := defaultConfig("/ws", "")
	cli := "pro"
	cliCfg.ApplyOverrides(config.Overrides{Tier: &cli})
	res, _ = Resolve(ResolveOptions{FS: fsys, Registry: reg, Config: cliCfg, GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", Env: map[string]string{}, Platform: "linux"})
	if res.Tier != "pro" || res.TierSource != "cli" || res.TierStatus != "explicit" {
		t.Fatalf("cli tier = %+v %q %q", res.Tier, res.TierSource, res.TierStatus)
	}
	cfgTier, _ := config.Parse([]byte("schema-version = 1\n[engine]\ntier = \"indie\"\n"), "/ws/zilant.toml", nil)
	res, _ = Resolve(ResolveOptions{FS: fsys, Registry: reg, Config: cfgTier, GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", Env: map[string]string{}, Platform: "linux"})
	if res.Tier != "indie" || res.TierSource != "config" {
		t.Fatalf("config tier = %+v %q", res.Tier, res.TierSource)
	}
	// LSP client fallback tier recognized when silent.
	clientCfg := defaultConfig("/ws", "")
	clientTier := "standard"
	clientCfg.ApplyClientFallbacks(config.ClientFallbacks{Tier: &clientTier})
	res, _ = Resolve(ResolveOptions{FS: fsys, Registry: reg, Config: clientCfg, GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", LSP: true, Env: map[string]string{}, Platform: "linux"})
	if res.Tier != "standard" || res.TierSource != "config" || res.TierStatus != "client-fallback" {
		t.Fatalf("client tier = %+v %q %q", res.Tier, res.TierSource, res.TierStatus)
	}
	// CLI ignores client fallback tier.
	res, _ = Resolve(ResolveOptions{FS: fsys, Registry: reg, Config: clientCfg, GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", LSP: false, Env: map[string]string{}, Platform: "linux"})
	if res.Tier != "unknown" || res.TierSource != "unknown" {
		t.Fatalf("cli client tier leak = %+v %q", res.Tier, res.TierSource)
	}

	// Future verified static SDK signal descriptors.
	base, _ := reg.ProfileByID(metadata.ProfileID725)
	custom := *base
	custom.TierSignals = []metadata.TierSignalDescriptor{
		{ID: "license.file", Path: "license.txt", Format: "key-value", Key: "tier", Values: map[string]string{"pro": "pro", "indie": "indie", "standard": "standard"}, Status: "verified", Provenance: "test", Reviewer: "reviewer"},
	}
	if err := metadata.SealPack(&custom); err != nil {
		t.Fatal(err)
	}
	raw, _ := custom.MarshalCanonical()
	reg2, err := metadata.LoadPacks([][]byte{raw})
	if err != nil {
		t.Fatalf("custom registry: %v", err)
	}
	sigFS := workspace.NewMapFS()
	sigFS.AddFile("/ws/mygame/app/main.rb", "")
	addValidSDK(sigFS, "/ws/sdk", "7.25")
	sigFS.AddFile("/ws/sdk/license.txt", "tier=pro\n")
	res, _ = Resolve(ResolveOptions{FS: sigFS, Registry: reg2, Config: defaultConfig("/ws", ""), GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", Env: map[string]string{"ZILANT_DRAGONRUBY_PATH": "/ws/sdk"}, Platform: "linux"})
	if res.Tier != "pro" || res.TierSource != "sdk-signal" || res.TierStatus != "verified" {
		t.Fatalf("verified signal = %+v %q %q", res.Tier, res.TierSource, res.TierStatus)
	}
	// Missing signal file -> unknown invalid status.
	delete(sigFS.Files, "/ws/sdk/license.txt")
	res, _ = Resolve(ResolveOptions{FS: sigFS, Registry: reg2, Config: defaultConfig("/ws", ""), GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", Env: map[string]string{"ZILANT_DRAGONRUBY_PATH": "/ws/sdk"}, Platform: "linux"})
	if res.Tier != "unknown" || !strings.HasPrefix(res.TierStatus, "sdk-signal-invalid") {
		t.Fatalf("missing signal = %+v %q", res.Tier, res.TierStatus)
	}
	// Conflicting descriptors -> unknown conflicting.
	custom2 := *base
	custom2.TierSignals = []metadata.TierSignalDescriptor{
		{ID: "a", Path: "a.txt", Format: "key-value", Key: "tier", Values: map[string]string{"pro": "pro"}, Status: "verified", Provenance: "test", Reviewer: "rev"},
		{ID: "b", Path: "b.txt", Format: "key-value", Key: "tier", Values: map[string]string{"indie": "indie"}, Status: "verified", Provenance: "test", Reviewer: "rev"},
	}
	if err := metadata.SealPack(&custom2); err != nil {
		t.Fatalf("seal custom2: %v", err)
	}
	raw2, _ := custom2.MarshalCanonical()
	reg3, err := metadata.LoadPacks([][]byte{raw2})
	if err != nil {
		t.Fatalf("load custom2: %v", err)
	}
	confFS := workspace.NewMapFS()
	confFS.AddFile("/ws/mygame/app/main.rb", "")
	addValidSDK(confFS, "/ws/sdk", "7.25")
	confFS.AddFile("/ws/sdk/a.txt", "tier=pro")
	confFS.AddFile("/ws/sdk/b.txt", "tier=indie")
	res, _ = Resolve(ResolveOptions{FS: confFS, Registry: reg3, Config: defaultConfig("/ws", ""), GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", Env: map[string]string{"ZILANT_DRAGONRUBY_PATH": "/ws/sdk"}, Platform: "linux"})
	if res.Tier != "unknown" || res.TierStatus != "sdk-signal-conflicting" {
		t.Fatalf("conflicting signal = %+v %q", res.Tier, res.TierStatus)
	}
}

func TestResolverCacheConcurrencyAndInvalidation(t *testing.T) {
	reg := embeddedRegistry(t)
	fsys := workspace.NewMapFS()
	fsys.AddFile("/ws/mygame/app/main.rb", "")
	addValidSDK(fsys, "/sdk", "7.25")
	env := map[string]string{"ZILANT_DRAGONRUBY_PATH": "/sdk"}
	resolver := NewResolver(fsys, reg, env, "linux")
	cfg := defaultConfig("/ws", "")
	opts := ResolveOptions{FS: fsys, Registry: reg, Config: cfg, GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", Env: env, Platform: "linux"}
	var wg sync.WaitGroup
	results := make([]*ResolvedEngine, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r, err := resolver.Resolve(opts)
			if err != nil {
				t.Errorf("Resolve: %v", err)
				return
			}
			results[i] = r
		}(i)
	}
	wg.Wait()
	for i := 1; i < len(results); i++ {
		if results[i].ResolutionRevision != results[0].ResolutionRevision || results[i].ProfileID != "dragonruby-7.25" {
			t.Fatalf("concurrent resolution mismatch: %+v vs %+v", results[i], results[0])
		}
	}
	if snap, ok := resolver.Snapshot("/ws/mygame"); !ok || snap.ResolutionRevision != results[0].ResolutionRevision {
		t.Fatalf("snapshot = %+v ok=%v", snap, ok)
	}
	// SDK file change invalidates cache fingerprint and re-resolves.
	fsys.SetFile("/sdk/docs/version.txt", "7.26\n")
	fsys.SetFile("/sdk/CHANGELOG-CURR.txt", "* 7.26\n")
	r2, err := resolver.Resolve(opts)
	if err != nil {
		t.Fatal(err)
	}
	if r2.SDK.VersionRaw != "7.26" || r2.MatchKind != MatchNewestEdge || len(r2.Warnings) != 1 {
		t.Fatalf("cache did not reflect SDK change: %+v", r2)
	}
	resolver.Refresh()
	if snap, ok := resolver.Snapshot("/ws/mygame"); ok && snap.SDK.VersionRaw != "7.26" {
		t.Fatalf("snapshot after refresh stale: %+v", snap)
	}
	resolver.Invalidate("/ws/mygame")
	if _, ok := resolver.Snapshot("/ws/mygame"); ok {
		t.Fatal("invalidate did not remove scope snapshot")
	}
}

func FuzzInspectSDK(f *testing.F) {
	f.Add("7.25\n", "* 7.25\n", "date: 2026-12-30\ngit: abc\n")
	f.Add("v7.25\n", "* 7.25\n", "")
	f.Add("7.25\n", "* 7.24\n", "garbage")
	f.Fuzz(func(t *testing.T, docsVersion, changelog, versionTxt string) {
		m := workspace.NewMapFS()
		m.AddFile("/sdk/docs/version.txt", docsVersion)
		m.AddFile("/sdk/CHANGELOG-CURR.txt", changelog)
		if versionTxt != "" {
			m.AddFile("/sdk/VERSION.txt", versionTxt)
		}
		_ = InspectSDK(m, "/sdk")
	})
}

func BenchmarkInspectSDK(b *testing.B) {
	m := workspace.NewMapFS()
	addValidSDK(m, "/sdk", "7.25")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = InspectSDK(m, "/sdk")
	}
}
