// Package fix implements conflict-aware, validated, multi-pass fix orchestration
// shared by lint --fix and editor code actions (F03-R8).
package fix

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"unicode/utf8"

	"github.com/asimmons91/zilant/internal/diag"
)

var (
	ErrInvalidFix = errors.New("fix produced invalid result")
	ErrFixLoop    = errors.New("fix loop detected")
)

type Provider interface {
	Analyze(path string, content []byte) ([]diag.Diagnostic, error)
}

type Options struct {
	ApplyUnsafe bool
	MaxPasses   int
	// Validate must reparse/validate edited content; nil means no extra check.
	Validate  func(path string, oldContent, newContent []byte) error
	ReadFile  func(path string) ([]byte, error)
	WriteFile func(path string, data []byte) error
	Write     bool
}

type Rejection struct {
	Path   string
	Code   string
	Reason string
	Range  diag.Range
}

type Result struct {
	Contents  map[string][]byte
	Applied   int
	Rejected  []Rejection
	Remaining []diag.Diagnostic
	Passes    int
	Changed   []string
}

type span struct {
	start, end int
}

type candidateFix struct {
	primaryPath string
	diag        diag.Diagnostic
	edits       []diag.FixEdit
	spansByPath map[string][]span
}

type byteEdit struct {
	path    string
	start   int
	end     int
	newText string
}

func Apply(ctx context.Context, paths []string, provider Provider, opts Options) (Result, error) {
	if provider == nil {
		return Result{}, fmt.Errorf("fix provider is required")
	}
	if opts.ReadFile == nil {
		return Result{}, fmt.Errorf("ReadFile is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	maxPasses := opts.MaxPasses
	if maxPasses <= 0 {
		maxPasses = 5
	}
	if maxPasses > 20 {
		maxPasses = 20
	}
	sortedPaths := uniqueSorted(paths)
	contents := map[string][]byte{}
	original := map[string][]byte{}
	for _, p := range sortedPaths {
		b, err := opts.ReadFile(p)
		if err != nil {
			return Result{}, err
		}
		contents[p] = append([]byte(nil), b...)
		original[p] = append([]byte(nil), b...)
	}
	seenHashes := map[string]map[string]bool{}
	for _, p := range sortedPaths {
		seenHashes[p] = map[string]bool{hashBytes(contents[p]): true}
	}
	applied := 0
	var rejected []Rejection
	passes := 0
	lastPassApplied := 0
	for passes < maxPasses {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		passes++
		// Analyze all targets on current snapshot.
		diagsByPath := map[string][]diag.Diagnostic{}
		for _, p := range sortedPaths {
			d, err := provider.Analyze(p, contents[p])
			if err != nil {
				return Result{}, err
			}
			diagsByPath[p] = d
		}
		// Collect applicable fixes deterministically.
		var candidates []candidateFix
		for _, p := range sortedPaths {
			ds := diag.Normalize(diagsByPath[p])
			for _, d := range ds {
				if d.Fix == nil {
					continue
				}
				app := d.Fix.Applicability
				if app != "safe" && app != "unsafe" {
					rejected = append(rejected, Rejection{Path: p, Code: d.Code, Reason: "invalid applicability", Range: d.Range})
					continue
				}
				if app == "unsafe" && !opts.ApplyUnsafe {
					continue
				}
				candidates = append(candidates, candidateFix{primaryPath: p, diag: d, edits: append([]diag.FixEdit(nil), d.Fix.Edits...)})
			}
		}
		if len(candidates) == 0 {
			break
		}
		sort.SliceStable(candidates, func(i, j int) bool {
			a, b := candidates[i], candidates[j]
			if a.primaryPath != b.primaryPath {
				return a.primaryPath < b.primaryPath
			}
			if c := a.diag.Range.Compare(b.diag.Range); c != 0 {
				return c < 0
			}
			if a.diag.Code != b.diag.Code {
				return a.diag.Code < b.diag.Code
			}
			return a.diag.Message < b.diag.Message
		})
		// Convert edits to byte spans and resolve conflicts.
		occupied := map[string][]span{}
		var accepted []candidateFix
		for _, cf := range candidates {
			if len(cf.edits) == 0 {
				rejected = append(rejected, Rejection{Path: cf.primaryPath, Code: cf.diag.Code, Reason: "fix has no edits", Range: cf.diag.Range})
				continue
			}
			spansByPath := map[string][]span{}
			ok := true
			reason := ""
			bothNoop := true
			for _, e := range cf.edits {
				if _, exists := contents[e.Path]; !exists {
					ok = false
					reason = "edit target is not in target set"
					break
				}
				s, epos, valid := rangeOffsets(contents[e.Path], e.Range)
				if !valid {
					ok = false
					reason = "invalid edit range"
					break
				}
				if string(contents[e.Path][s:epos]) != e.NewText {
					bothNoop = false
				}
				sp := span{s, epos}
				// Overlap inside the same fix is invalid.
				for _, ex := range spansByPath[e.Path] {
					if overlaps(sp, ex) {
						ok = false
						reason = "overlapping edits within fix"
						break
					}
				}
				if !ok {
					break
				}
				for _, ex := range occupied[e.Path] {
					if overlaps(sp, ex) {
						ok = false
						reason = "conflicting edit"
						break
					}
				}
				if !ok {
					break
				}
				spansByPath[e.Path] = append(spansByPath[e.Path], sp)
			}
			if ok && bothNoop {
				ok = false
				reason = "no-op fix"
			}
			if !ok {
				rejected = append(rejected, Rejection{Path: cf.primaryPath, Code: cf.diag.Code, Reason: reason, Range: cf.diag.Range})
				continue
			}
			for path, sps := range spansByPath {
				occupied[path] = append(occupied[path], sps...)
			}
			cf.spansByPath = spansByPath
			accepted = append(accepted, cf)
		}
		if len(accepted) == 0 {
			break
		}
		// Group accepted fixes by affected path and try batch validation.
		changedPaths := map[string]bool{}
		for _, cf := range accepted {
			for p := range cf.spansByPath {
				changedPaths[p] = true
			}
		}
		var changedSorted []string
		for p := range changedPaths {
			changedSorted = append(changedSorted, p)
		}
		sort.Strings(changedSorted)
		batchNew := map[string][]byte{}
		validBatch := true
		for _, p := range changedSorted {
			edits := make([]byteEdit, 0)
			for _, cf := range accepted {
				for _, e := range cf.edits {
					if e.Path != p {
						continue
					}
					s, epos, ok := rangeOffsets(contents[p], e.Range)
					if !ok {
						validBatch = false
						break
					}
					edits = append(edits, byteEdit{path: p, start: s, end: epos, newText: e.NewText})
				}
			}
			next := applyByteEdits(contents[p], edits)
			if string(next) == string(contents[p]) {
				// All edits were no-ops; reject them below via fallback.
				validBatch = false
				break
			}
			if opts.Validate != nil {
				if err := opts.Validate(p, contents[p], next); err != nil {
					validBatch = false
					break
				}
			}
			batchNew[p] = next
		}
		acceptedFixes := accepted
		if !validBatch {
			// Validate each accepted fix independently against the pre-pass
			// snapshot; validated independent fixes may proceed without rejected
			// dependent edits.
			acceptedFixes = nil
			batchNew = map[string][]byte{}
			passBase := make(map[string][]byte, len(contents))
			for p, b := range contents {
				passBase[p] = b
			}
			for _, cf := range accepted {
				editsByPath := map[string][]byteEdit{}
				ok := true
				for _, e := range cf.edits {
					s, epos, valid := rangeOffsets(passBase[e.Path], e.Range)
					if !valid {
						ok = false
						rejected = append(rejected, Rejection{Path: e.Path, Code: cf.diag.Code, Reason: "invalid edit range", Range: cf.diag.Range})
						break
					}
					editsByPath[e.Path] = append(editsByPath[e.Path], byteEdit{path: e.Path, start: s, end: epos, newText: e.NewText})
				}
				if !ok {
					continue
				}
				for p, edits := range editsByPath {
					next := applyByteEdits(passBase[p], edits)
					if string(next) == string(passBase[p]) {
						ok = false
						rejected = append(rejected, Rejection{Path: p, Code: cf.diag.Code, Reason: "no-op fix", Range: cf.diag.Range})
						break
					}
					if opts.Validate != nil {
						if err := opts.Validate(p, passBase[p], next); err != nil {
							ok = false
							rejected = append(rejected, Rejection{Path: p, Code: cf.diag.Code, Reason: "validation failed: " + err.Error(), Range: cf.diag.Range})
							break
						}
					}
				}
				if !ok {
					continue
				}
				acceptedFixes = append(acceptedFixes, cf)
			}
			// Apply the validated independent fixes together to the pre-pass snapshot.
			if len(acceptedFixes) > 0 {
				editsByPath := map[string][]byteEdit{}
				for _, cf := range acceptedFixes {
					for _, e := range cf.edits {
						s, epos, valid := rangeOffsets(passBase[e.Path], e.Range)
						if !valid {
							continue
						}
						editsByPath[e.Path] = append(editsByPath[e.Path], byteEdit{path: e.Path, start: s, end: epos, newText: e.NewText})
					}
				}
				for p, edits := range editsByPath {
					next := applyByteEdits(passBase[p], edits)
					if opts.Validate != nil {
						if err := opts.Validate(p, passBase[p], next); err != nil {
							// Should not occur because individual fixes validated;
							// reject the whole batch deterministically.
							rejected = append(rejected, Rejection{Path: p, Code: "fix/batch", Reason: "validation failed: " + err.Error()})
							acceptedFixes = nil
							batchNew = map[string][]byte{}
							break
						}
					}
					batchNew[p] = next
				}
				if len(acceptedFixes) > 0 {
					for p, next := range batchNew {
						contents[p] = next
					}
				}
			}
		} else {
			for p, next := range batchNew {
				contents[p] = next
			}
		}
		if len(acceptedFixes) == 0 {
			break
		}
		// Loop detection against previously seen content hashes.
		anyChanged := false
		for _, p := range changedSorted {
			if _, changed := batchNew[p]; !changed {
				continue
			}
			h := hashBytes(contents[p])
			if seenHashes[p][h] {
				return Result{}, fmt.Errorf("%w: %s", ErrFixLoop, p)
			}
			seenHashes[p][h] = true
			anyChanged = true
		}
		if !anyChanged {
			break
		}
		applied += len(acceptedFixes)
		lastPassApplied = len(acceptedFixes)
	}
	if passes >= maxPasses && lastPassApplied > 0 {
		return Result{}, fmt.Errorf("%w: maximum passes (%d) exceeded", ErrFixLoop, maxPasses)
	}
	// Re-analyze final contents for remaining diagnostics.
	var remaining []diag.Diagnostic
	for _, p := range sortedPaths {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		ds, err := provider.Analyze(p, contents[p])
		if err != nil {
			return Result{}, err
		}
		for _, d := range ds {
			nd := d
			if nd.Path == "" {
				nd.Path = p
			}
			remaining = append(remaining, nd)
		}
	}
	remaining = diag.Normalize(remaining)
	// Determine changed paths and optionally write atomically via callback.
	var changed []string
	for _, p := range sortedPaths {
		if string(contents[p]) != string(original[p]) {
			changed = append(changed, p)
		}
	}
	if opts.Write && opts.WriteFile != nil {
		for _, p := range changed {
			if err := ctx.Err(); err != nil {
				return Result{}, err
			}
			if err := opts.WriteFile(p, contents[p]); err != nil {
				return Result{}, err
			}
		}
	}
	sort.SliceStable(rejected, func(i, j int) bool {
		if rejected[i].Path != rejected[j].Path {
			return rejected[i].Path < rejected[j].Path
		}
		if rejected[i].Code != rejected[j].Code {
			return rejected[i].Code < rejected[j].Code
		}
		return rejected[i].Reason < rejected[j].Reason
	})
	return Result{Contents: contents, Applied: applied, Rejected: rejected, Remaining: remaining, Passes: passes, Changed: changed}, nil
}

func uniqueSorted(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range in {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func overlaps(a, b span) bool {
	if a.start == a.end && b.start == b.end {
		return a.start == b.start
	}
	return a.start < b.end && b.start < a.end
}

// rangeOffsets converts a 1-based Unicode code-point half-open Range into byte
// offsets within content.
func rangeOffsets(content []byte, r diag.Range) (int, int, bool) {
	s, ok := positionOffset(content, r.Start)
	if !ok {
		return 0, 0, false
	}
	e, ok := positionOffset(content, r.End)
	if !ok || e < s {
		return 0, 0, false
	}
	return s, e, true
}

// PositionOffset converts a 1-based line/Unicode code-point column to a byte
// offset. End-of-line and end-of-file positions are valid.
func positionOffset(content []byte, p diag.Pos) (int, bool) {
	if p.Line < 1 || p.Column < 1 {
		return 0, false
	}
	line := 1
	i := 0
	for line < p.Line {
		if i >= len(content) {
			return 0, false
		}
		if content[i] == '\n' {
			line++
		}
		i++
	}
	// i is at start of target line.
	col := 1
	for col < p.Column {
		if i >= len(content) || content[i] == '\n' || content[i] == '\r' {
			return 0, false
		}
		_, size := utf8.DecodeRune(content[i:])
		if size == 0 {
			return 0, false
		}
		i += size
		col++
	}
	return i, true
}

func applyByteEdits(content []byte, edits []byteEdit) []byte {
	sorted := append([]byteEdit(nil), edits...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].start != sorted[j].start {
			return sorted[i].start > sorted[j].start
		}
		return sorted[i].end > sorted[j].end
	})
	out := append([]byte(nil), content...)
	for _, e := range sorted {
		if e.start < 0 || e.end > len(out) || e.start > e.end {
			continue
		}
		next := make([]byte, 0, len(out)-(e.end-e.start)+len(e.newText))
		next = append(next, out[:e.start]...)
		next = append(next, []byte(e.newText)...)
		next = append(next, out[e.end:]...)
		out = next
	}
	return out
}
