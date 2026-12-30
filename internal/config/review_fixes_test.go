package config

import (
	"bytes"
	"os"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/asimmons91/zilant/internal/workspace"
)

func TestTOMLAdapterPreciseInvalidUTFRangeAndSizeLimit(t *testing.T) {
	invalid := []byte("schema-version = 1\n[engine]\nversion = \"x\" \xff\n")
	aerr := decodeError(invalid)
	if aerr.Range.Start.Line != 3 || aerr.Range.Start.Column < 1 || aerr.Range.StartOffset != bytes.IndexByte(invalid, 0xff) || aerr.Range.EndOffset != aerr.Range.StartOffset+1 {
		t.Fatalf("invalid UTF-8 range = %+v", aerr.Range)
	}
	big := bytes.Repeat([]byte("a"), maxConfigBytes+1)
	aerr = decodeError(big)
	if aerr.Range.Start.Line != 1 || aerr.Range.Start.Column != 1 || aerr.Range.End.Line != 1 || aerr.Range.End.Column != 1 {
		t.Fatalf("size limit range = %+v", aerr.Range)
	}
}

func TestTOMLAdapterSyntaxRangeUsesCodePointColumnsAndBOMOffsets(t *testing.T) {
	doc := []byte("schema-version = 1\n[engine]\nversion = \"é\" bogus\n")
	aerr := decodeError(doc)
	if aerr == nil || aerr.Range.StartOffset == 0 {
		t.Fatalf("syntax error = %+v", aerr)
	}
	line3 := "version = \"é\" bogus"
	bogus := strings.Index(line3, "bogus")
	wantCol := utf8.RuneCountInString(line3[:bogus]) + 1
	if aerr.Range.Start.Column != wantCol {
		t.Fatalf("syntax column = %d, want %d (range %+v)", aerr.Range.Start.Column, wantCol, aerr.Range)
	}
	withBOM := append([]byte{0xEF, 0xBB, 0xBF}, doc...)
	bomErr := decodeError(withBOM)
	if bomErr == nil || bomErr.Range.StartOffset != aerr.Range.StartOffset+3 || bomErr.Range.Start.Column != aerr.Range.Start.Column {
		t.Fatalf("BOM syntax range = %+v, plain = %+v", bomErr.Range, aerr.Range)
	}
}

func decodeError(data []byte) *adapterError {
	_, err := decodeTOML(data)
	return err
}

func TestConfigDiscoveryRejectsOutOfScopeSymlink(t *testing.T) {
	fsys := workspace.NewMapFS()
	fsys.AddFile("/repo/game/app/main.rb", "")
	fsys.AddFile("/outside/zilant.toml", "schema-version = 1\n")
	fsys.AddSymlink("/repo/game/zilant.toml", "/outside/zilant.toml")
	if _, err := Discover(fsys, "/repo/game", "/repo"); err != os.ErrNotExist {
		t.Fatalf("out-of-scope config symlink err = %v, want ErrNotExist", err)
	}
	fsys2 := workspace.NewMapFS()
	fsys2.AddFile("/repo/game/app/main.rb", "")
	fsys2.AddFile("/repo/shared.toml", "schema-version = 1\n")
	fsys2.AddSymlink("/repo/game/zilant.toml", "/repo/shared.toml")
	if p, err := Discover(fsys2, "/repo/game", "/repo"); err != nil || p != "/repo/game/zilant.toml" {
		t.Fatalf("in-scope config symlink = %q, %v", p, err)
	}
}

func TestConfigManagerConcurrentRefreshFallbackAndRoots(t *testing.T) {
	fsys := workspace.NewMapFS()
	fsys.AddFile("/ws/g1/app/main.rb", "")
	fsys.AddFile("/ws/g2/app/main.rb", "")
	mgr := NewConfigManager(fsys, "/ws", "", testCatalog())
	mgr.SetGameRoots([]string{"/ws/g1", "/ws/g2"})
	version := "7.25"
	tier := "standard"
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				_, _ = mgr.RefreshAll()
				_ = mgr.Snapshots()
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 25; j++ {
			_, _ = mgr.SetClientFallbacks("/ws/g2", ClientFallbacks{EngineVersion: &version, Tier: &tier})
		}
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 10; j++ {
			mgr.SetGameRoots([]string{"/ws/g1"})
			mgr.SetGameRoots([]string{"/ws/g1", "/ws/g2"})
		}
	}()
	wg.Wait()
	if _, ok := mgr.Snapshot("/ws/g1"); !ok {
		t.Fatal("missing snapshot for /ws/g1")
	}
}

func TestTOMLInvalidUTF8BOMDoesNotShiftColumn(t *testing.T) {
	plain := []byte("schema-version = 1 \xff\n")
	withBOM := append([]byte{0xEF, 0xBB, 0xBF}, plain...)
	a := decodeError(plain)
	b := decodeError(withBOM)
	if a == nil || b == nil {
		t.Fatalf("expected invalid UTF-8 errors: %+v %+v", a, b)
	}
	if b.Range.Start.Line != a.Range.Start.Line || b.Range.Start.Column != a.Range.Start.Column {
		t.Fatalf("BOM shifted UTF-8 position: plain=%+v bom=%+v", a.Range, b.Range)
	}
	if b.Range.StartOffset != a.Range.StartOffset+3 {
		t.Fatalf("BOM UTF-8 offset = %d, want %d", b.Range.StartOffset, a.Range.StartOffset+3)
	}
}
