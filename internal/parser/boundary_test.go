package parser

import (
	goparser "go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackageLayeringAndForbiddenImports(t *testing.T) {
	repoRoot := filepath.Join("..", "..")
	forbiddenCore := []string{
		"github.com/asimmons91/zilant/internal/config",
		"github.com/asimmons91/zilant/internal/engine",
		"github.com/asimmons91/zilant/internal/workspace",
		"github.com/asimmons91/zilant/internal/metadata",
		"github.com/asimmons91/zilant/internal/cli",
	}
	checkDir := func(rel string, forbidden []string) {
		t.Helper()
		dir := filepath.Join(repoRoot, filepath.FromSlash(rel))
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		fset := token.NewFileSet()
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			f, err := goparser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, goparser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range f.Imports {
				p := strings.Trim(imp.Path.Value, `"`)
				for _, bad := range forbidden {
					if p == bad || strings.HasPrefix(p, bad+"/") {
						t.Errorf("%s imports forbidden package %s", rel+"/"+e.Name(), p)
					}
				}
			}
		}
	}
	checkDir("internal/syntax", append([]string{
		"github.com/asimmons91/zilant/internal/lexer",
		"github.com/asimmons91/zilant/internal/parser",
	}, forbiddenCore...))
	checkDir("internal/lexer", append([]string{
		"github.com/asimmons91/zilant/internal/parser",
	}, forbiddenCore...))
	checkDir("internal/parser", forbiddenCore)
}
