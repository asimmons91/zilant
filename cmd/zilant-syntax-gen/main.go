// Command zilant-syntax-gen is the maintainer-only syntax schema generator.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/asimmons91/zilant/internal/syntaxgen"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "zilant-syntax-gen: error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("zilant-syntax-gen", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	schemaDir := fs.String("schema", "internal/syntax/schema", "syntax schema directory")
	out := fs.String("out", "internal/syntax/generated.go", "generated Go file")
	check := fs.Bool("check", false, "verify generated file is up to date")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *check {
		if err := syntaxgen.Check(*schemaDir, *out); err != nil {
			return err
		}
		fmt.Printf("syntax schema generated code up to date: %s\n", *out)
		return nil
	}
	if err := syntaxgen.Write(*schemaDir, *out); err != nil {
		return err
	}
	fmt.Printf("wrote %s\n", *out)
	return nil
}
