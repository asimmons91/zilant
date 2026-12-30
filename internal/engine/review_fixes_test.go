package engine

import (
	"testing"

	"github.com/asimmons91/zilant/internal/workspace"
)

func TestResolverReevaluatesWorkspaceCandidateAppearance(t *testing.T) {
	reg := embeddedRegistry(t)
	fsys := workspace.NewMapFS()
	addValidSDK(fsys, "/ws/vendor/dragonruby", "7.25")
	resolver := NewResolver(fsys, reg, map[string]string{}, "linux")
	opts := ResolveOptions{
		FS: fsys, Registry: reg, Config: defaultConfig("/ws/mygame", ""),
		GameRoot: "/ws/mygame", WorkspaceRoot: "/ws", ConfigScopeRoot: "/ws", CWD: "/ws",
		Env: map[string]string{}, Platform: "linux",
	}
	first, err := resolver.Resolve(opts)
	if err != nil {
		t.Fatal(err)
	}
	if first.SDK.Root != "/ws/vendor/dragonruby" {
		t.Fatalf("initial SDK = %+v", first.SDK)
	}
	addValidSDK(fsys, "/ws/.dragonruby-sdk", "7.26")
	second, err := resolver.Resolve(opts)
	if err != nil {
		t.Fatal(err)
	}
	if second.SDK.Root != "/ws/.dragonruby-sdk" || second.SDK.VersionRaw != "7.26" {
		t.Fatalf("new higher-priority workspace SDK not selected: %+v", second.SDK)
	}
}
