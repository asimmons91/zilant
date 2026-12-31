// Command zilant-rbs-syntax-gen is the maintainer-only RBS syntax schema generator.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/asimmons91/zilant/internal/rbssyntaxgen"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "zilant-rbs-syntax-gen: error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("zilant-rbs-syntax-gen", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	schemaDir := fs.String("schema", "internal/rbssyntax/schema", "RBS syntax schema directory")
	out := fs.String("out", "internal/rbssyntax/generated.go", "generated Go file")
	check := fs.Bool("check", false, "verify generated file is up to date")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *check {
		if err := rbssyntaxgen.Check(*schemaDir, *out); err != nil {
			return err
		}
		fmt.Printf("RBS syntax schema generated code up to date: %s\n", *out)
		return nil
	}
	if err := rbssyntaxgen.Write(*schemaDir, *out); err != nil {
		return err
	}
	fmt.Printf("wrote %s\n", *out)
	return nil
}
