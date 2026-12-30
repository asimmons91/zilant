// Command zilant-metadata-gen is a maintainer-only metadata generator. It reads
// a local licensed DragonRuby SDK (read-only, never executed) plus committed
// strict-JSON overlays and writes deterministic canonical metadata packs.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/asimmons91/zilant/internal/metadata/generator"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "zilant-metadata-gen: error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("zilant-metadata-gen", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	sdkPath := fs.String("sdk", os.Getenv("ZILANT_DRAGONRUBY_PATH"), "path to local licensed DragonRuby SDK (read-only)")
	overlayDir := fs.String("overlay", "internal/metadata/overlays", "directory containing strict-JSON curated overlay layers")
	outDir := fs.String("out", "internal/metadata/packs", "output directory for canonical metadata packs")
	coverageOut := fs.String("coverage-out", "docs/metadata-coverage.json", "optional machine-readable coverage report path (empty disables)")
	check := fs.Bool("check", false, "verify committed pack/coverage are up to date without writing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	res, err := generator.Generate(generator.Options{
		SDKPath:     *sdkPath,
		OverlayDir:  *overlayDir,
		OutDir:      *outDir,
		CoverageOut: *coverageOut,
		Check:       *check,
	})
	if err != nil {
		return err
	}
	if *check {
		fmt.Printf("metadata pack up to date: %s\n", res.OutputPath)
	} else if res.Changed {
		fmt.Printf("wrote metadata pack: %s\n", res.OutputPath)
	} else {
		fmt.Printf("metadata pack unchanged: %s\n", res.OutputPath)
	}
	return nil
}
