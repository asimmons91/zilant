package tooling

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// License allowlist per F02-R1/F02 resolved decision.
var allowedSPDX = map[string]bool{
	"MIT": true, "BSD-2-Clause": true, "BSD-3-Clause": true, "ISC": true,
	"0BSD": true, "Zlib": true, "BSL-1.0": true, "Apache-2.0": true,
	"Unlicense": true, "CC0-1.0": true,
}

var reviewRequiredSPDX = map[string]bool{
	"MPL-2.0": true, "EPL-2.0": true, "LGPL-2.1": true, "LGPL-3.0": true,
}

var prohibitedSPDX = map[string]bool{
	"GPL-2.0": true, "GPL-3.0": true, "AGPL-3.0": true, "SSPL-1.0": true,
	"BUSL-1.1": true, "Commons-Clause": true, "Non-Commercial": true,
	"NOASSERTION": true, "UNKNOWN": true,
}

type DetectedLicense struct {
	Expression string
	Selected   string
	Dual       []string
	Allowed    bool
	Review     bool
	Reason     string
}

// DetectLicense classifies a module license file using SPDX lines or common
// license text signatures. Dual-licensed expressions require an allowlisted
// branch (OR) or all allowlisted branches (AND).
func DetectLicense(text string) DetectedLicense {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return DetectedLicense{Expression: "UNKNOWN", Reason: "empty license text"}
	}
	// Explicit SPDX expression line wins.
	for _, line := range strings.Split(trimmed, "\n") {
		l := strings.TrimSpace(line)
		if strings.HasPrefix(l, "SPDX-License-Identifier:") {
			expr := strings.TrimSpace(strings.TrimPrefix(l, "SPDX-License-Identifier:"))
			return classifyExpression(expr)
		}
	}
	lower := strings.ToLower(trimmed)
	switch {
	case strings.Contains(lower, "gnu affero general public license"):
		return DetectedLicense{Expression: "AGPL-3.0", Reason: "AGPL prohibited"}
	case strings.Contains(lower, "server side public license"):
		return DetectedLicense{Expression: "SSPL-1.0", Reason: "SSPL prohibited"}
	case strings.Contains(lower, "business source license"):
		return DetectedLicense{Expression: "BUSL-1.1", Reason: "BUSL prohibited"}
	case strings.Contains(lower, "commons clause"):
		return DetectedLicense{Expression: "Commons-Clause", Reason: "Commons Clause prohibited"}
	case strings.Contains(lower, "gnu lesser general public license"):
		return DetectedLicense{Expression: "LGPL-3.0", Review: true, Reason: "LGPL requires explicit review"}
	case strings.Contains(lower, "gnu general public license"):
		return DetectedLicense{Expression: "GPL-3.0", Reason: "GPL prohibited"}
	case strings.Contains(lower, "eclipse public license"):
		return DetectedLicense{Expression: "EPL-2.0", Review: true, Reason: "EPL requires explicit review"}
	case strings.Contains(lower, "mozilla public license"):
		return DetectedLicense{Expression: "MPL-2.0", Review: true, Reason: "MPL requires explicit review"}
	case strings.Contains(lower, "apache license") && strings.Contains(lower, "version 2.0"):
		return classifyExpression("Apache-2.0")
	case strings.Contains(lower, "boost software license"):
		return classifyExpression("BSL-1.0")
	case strings.Contains(lower, "permission is hereby granted, free of charge"):
		return classifyExpression("MIT")
	case strings.Contains(lower, "redistribution and use in source and binary forms"):
		if strings.Contains(lower, "neither the name") {
			return classifyExpression("BSD-3-Clause")
		}
		return classifyExpression("BSD-2-Clause")
	case strings.Contains(lower, "permission to use, copy, modify, and/or distribute this software for any purpose with or without fee"):
		return classifyExpression("ISC")
	case strings.Contains(lower, "altered source versions must be plainly marked"):
		return classifyExpression("Zlib")
	case strings.Contains(lower, "this is free and unencumbered software released into the public domain"):
		return classifyExpression("Unlicense")
	case strings.Contains(lower, "cc0 1.0 universal"):
		return classifyExpression("CC0-1.0")
	case strings.Contains(lower, "non-commercial") || strings.Contains(lower, "noncommercial"):
		return DetectedLicense{Expression: "Non-Commercial", Reason: "non-commercial license prohibited"}
	}
	return DetectedLicense{Expression: "UNKNOWN", Reason: "unrecognized license text"}
}

func classifyExpression(expr string) DetectedLicense {
	expr = strings.TrimSpace(expr)
	// Normalize common aliases.
	norm := strings.ReplaceAll(expr, "(", "")
	norm = strings.ReplaceAll(norm, ")", "")
	var dual []string
	var parts []string
	var op string
	if strings.Contains(strings.ToUpper(norm), " OR ") {
		op = "OR"
		parts = strings.Split(strings.ToUpper(norm), " OR ")
		// preserve original tokens by splitting original on whitespace? use normalized uppercase IDs
	} else if strings.Contains(strings.ToUpper(norm), " AND ") {
		op = "AND"
		parts = strings.Split(strings.ToUpper(norm), " AND ")
	} else {
		parts = []string{strings.TrimSpace(norm)}
	}
	var allowedTokens []string
	var reviewTokens []string
	var prohibited []string
	for _, p := range parts {
		token := canonicalSPDX(strings.TrimSpace(p))
		dual = append(dual, token)
		if allowedSPDX[token] {
			allowedTokens = append(allowedTokens, token)
		} else if reviewRequiredSPDX[token] {
			reviewTokens = append(reviewTokens, token)
		} else {
			prohibited = append(prohibited, token)
		}
	}
	if len(dual) == 1 {
		dual = nil
	}
	if op == "AND" {
		if len(prohibited) > 0 {
			return DetectedLicense{Expression: expr, Dual: dual, Reason: "contains prohibited license branch: " + strings.Join(prohibited, ", ")}
		}
		if len(reviewTokens) > 0 {
			return DetectedLicense{Expression: expr, Dual: dual, Review: true, Reason: "requires explicit review: " + strings.Join(reviewTokens, ", ")}
		}
		return DetectedLicense{Expression: expr, Selected: strings.Join(allowedTokens, " AND "), Dual: dual, Allowed: true}
	}
	// OR / single: accept if an allowlisted branch exists; avoid prohibited when alternative allowed?
	if len(allowedTokens) > 0 {
		return DetectedLicense{Expression: expr, Selected: allowedTokens[0], Dual: dual, Allowed: true}
	}
	if len(reviewTokens) > 0 {
		return DetectedLicense{Expression: expr, Dual: dual, Review: true, Reason: "requires explicit review: " + strings.Join(reviewTokens, ", ")}
	}
	return DetectedLicense{Expression: expr, Dual: dual, Reason: "license not in allowlist"}
}

func canonicalSPDX(s string) string {
	switch strings.ToLower(s) {
	case "mit", "mit license":
		return "MIT"
	case "bsd-2-clause", "bsd-2":
		return "BSD-2-Clause"
	case "bsd-3-clause", "bsd-3":
		return "BSD-3-Clause"
	case "isc":
		return "ISC"
	case "0bsd":
		return "0BSD"
	case "zlib":
		return "Zlib"
	case "bsl-1.0", "bsl":
		return "BSL-1.0"
	case "apache-2.0", "apache 2.0", "apache-2":
		return "Apache-2.0"
	case "unlicense":
		return "Unlicense"
	case "cc0-1.0", "cc0":
		return "CC0-1.0"
	case "mpl-2.0":
		return "MPL-2.0"
	case "epl-2.0":
		return "EPL-2.0"
	case "lgpl-2.1", "lgpl-3.0":
		return s
	case "gpl-2.0", "gpl-3.0", "agpl-3.0", "sspl-1.0", "busl-1.1":
		return s
	}
	return s
}

type ModuleInfo struct {
	Path            string   `json:"path"`
	Version         string   `json:"version"`
	Dir             string   `json:"dir,omitempty"`
	Main            bool     `json:"main,omitempty"`
	Indirect        bool     `json:"indirect,omitempty"`
	LicenseFile     string   `json:"licenseFile,omitempty"`
	LicenseExpr     string   `json:"licenseExpr"`
	LicenseSelected string   `json:"licenseSelected,omitempty"`
	LicenseText     string   `json:"-"`
	Dual            []string `json:"dual,omitempty"`
	NoticeFile      string   `json:"noticeFile,omitempty"`
	NoticeText      string   `json:"-"`
	LinkedInBinary  bool     `json:"linkedInBinary"`
	Allowed         bool     `json:"allowed"`
	Reason          string   `json:"reason,omitempty"`
}

type goModuleJSON struct {
	Path     string `json:"Path"`
	Version  string `json:"Version"`
	Dir      string `json:"Dir"`
	Main     bool   `json:"Main"`
	Indirect bool   `json:"Indirect"`
}

// InventoryModules scans the Go module graph and optional binary-linked module
// list, reading license files from module cache directories.
func InventoryModules(ctx context.Context, runner Runner, repoDir string) ([]ModuleInfo, error) {
	if runner == nil {
		runner = ExecRunner{}
	}
	out, stderr, err := runner.Run(ctx, repoDir, nil, "go", "list", "-m", "-json", "all")
	if err != nil {
		return nil, fmt.Errorf("go list -m -json all: %w: %s", err, strings.TrimSpace(string(stderr)))
	}
	linked := map[string]bool{}
	depsOut, _, derr := runner.Run(ctx, repoDir, nil, "go", "list", "-deps", "-f", "{{with .Module}}{{.Path}} {{.Version}}{{end}}", "./cmd/zilant")
	if derr == nil {
		for _, line := range strings.Split(string(depsOut), "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				linked[line] = true
			}
		}
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	var mods []ModuleInfo
	for {
		var gm goModuleJSON
		if err := dec.Decode(&gm); err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("decode go list output: %w", err)
		}
		mi := ModuleInfo{Path: gm.Path, Version: gm.Version, Dir: gm.Dir, Main: gm.Main, Indirect: gm.Indirect}
		if gm.Main {
			mi.Allowed = true
			mi.LicenseExpr = "MIT"
			mi.LicenseSelected = "MIT"
			mods = append(mods, mi)
			continue
		}
		mi.LinkedInBinary = linked[gm.Path+" "+gm.Version]
		if gm.Dir != "" {
			licenseFile, licenseText := findLicenseFile(gm.Dir)
			mi.LicenseFile = licenseFile
			mi.LicenseText = licenseText
			if licenseFile == "" {
				mi.LicenseExpr = "MISSING"
				mi.Reason = "license file missing from module"
			} else {
				det := DetectLicense(licenseText)
				mi.LicenseExpr = det.Expression
				mi.LicenseSelected = det.Selected
				mi.Dual = det.Dual
				mi.Allowed = det.Allowed
				mi.Reason = det.Reason
				if det.Review {
					mi.Allowed = false
					mi.Reason = det.Reason
				}
			}
			if noticeFile, noticeText := findNoticeFile(gm.Dir); noticeFile != "" {
				mi.NoticeFile = noticeFile
				mi.NoticeText = noticeText
			}
		} else {
			mi.LicenseExpr = "MISSING"
			mi.Reason = "module source directory unavailable"
		}
		mods = append(mods, mi)
	}
	sort.Slice(mods, func(i, j int) bool {
		if mods[i].Path != mods[j].Path {
			return mods[i].Path < mods[j].Path
		}
		return mods[i].Version < mods[j].Version
	})
	return mods, nil
}

func findLicenseFile(dir string) (string, string) {
	candidates := []string{"LICENSE", "LICENSE.txt", "LICENSE.md", "COPYING", "COPYING.txt", "COPYING.md", "LICENCE"}
	for _, name := range candidates {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Size() <= 2<<20 {
			if b, err := os.ReadFile(p); err == nil {
				return p, string(b)
			}
		}
	}
	// Case-insensitive fallback for unusual module caches.
	entries, err := os.ReadDir(dir)
	if err == nil {
		for _, e := range entries {
			lower := strings.ToLower(e.Name())
			if !e.IsDir() && (strings.HasPrefix(lower, "license") || strings.HasPrefix(lower, "copying") || strings.HasPrefix(lower, "licence")) {
				p := filepath.Join(dir, e.Name())
				if b, err := os.ReadFile(p); err == nil {
					return p, string(b)
				}
			}
		}
	}
	return "", ""
}

func findNoticeFile(dir string) (string, string) {
	for _, name := range []string{"NOTICE", "NOTICE.txt", "NOTICE.md"} {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Size() <= 2<<20 {
			if b, err := os.ReadFile(p); err == nil {
				return p, string(b)
			}
		}
	}
	return "", ""
}

// CheckInventory fails on prohibited/unknown/missing/review-required licenses
// or missing linked-module notice text.
func CheckInventory(mods []ModuleInfo) error {
	for _, m := range mods {
		if m.Main {
			continue
		}
		if !m.Allowed {
			return fmt.Errorf("module %s@%s license %q is not allowed: %s", m.Path, m.Version, m.LicenseExpr, m.Reason)
		}
		if m.LicenseExpr == "" || m.LicenseExpr == "UNKNOWN" || m.LicenseExpr == "MISSING" {
			return fmt.Errorf("module %s@%s has unknown/missing license", m.Path, m.Version)
		}
		if m.LinkedInBinary && strings.TrimSpace(m.LicenseText) == "" {
			return fmt.Errorf("linked module %s@%s missing license text for NOTICE", m.Path, m.Version)
		}
	}
	return nil
}

// GenerateNotice builds third-party notices for modules linked into the binary
// (or all non-main modules if none flagged) with project MIT attribution.
func GenerateNotice(mods []ModuleInfo) string {
	var sb strings.Builder
	sb.WriteString("Zilant — third-party notices\n")
	sb.WriteString("================================\n\n")
	sb.WriteString("Zilant is licensed under the MIT License (see LICENSE).\n\n")
	sb.WriteString("This file lists third-party Go modules linked into release binaries and their license notices.\n")
	anyLinked := false
	for _, m := range mods {
		if m.LinkedInBinary {
			anyLinked = true
		}
	}
	include := func(m ModuleInfo) bool {
		if m.Main {
			return false
		}
		if anyLinked {
			return m.LinkedInBinary
		}
		return true
	}
	var selected []ModuleInfo
	for _, m := range mods {
		if include(m) {
			selected = append(selected, m)
		}
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].Path < selected[j].Path })
	for _, m := range selected {
		sb.WriteString("----------------------------------------------------------------\n")
		sb.WriteString(fmt.Sprintf("%s %s\n", m.Path, m.Version))
		sb.WriteString(fmt.Sprintf("License: %s\n", m.LicenseSelected))
		if len(m.Dual) > 0 {
			sb.WriteString(fmt.Sprintf("Detected expression: %s (selected allowlisted branch: %s)\n", m.LicenseExpr, m.LicenseSelected))
		}
		sb.WriteString("\n")
		sb.WriteString(strings.TrimSpace(m.LicenseText))
		sb.WriteString("\n")
		if strings.TrimSpace(m.NoticeText) != "" {
			sb.WriteString("\nNOTICE:\n")
			sb.WriteString(strings.TrimSpace(m.NoticeText))
			sb.WriteString("\n")
		}
		sb.WriteString("\n")
	}
	sb.WriteString(fixtureNoticeSection)
	return sb.String()
}

// fixtureNoticeSection lists verified-permissive upstream test/fixture imports
// whose attribution is required in NOTICE in addition to linked Go modules.
const fixtureNoticeSection = `----------------------------------------------------------------
Upstream conformance fixture excerpt: mruby/mruby 3.0.0 test/t/syntax.rb
Source: https://github.com/mruby/mruby at commit 0f45836b5954accf508f333f932741b925214471
License: MIT (verified-permissive import; excerpted for parser conformance)
Copyright (c) 2010-2021 mruby developers

Permission is hereby granted, free of charge, to any person obtaining a copy of
this software and associated documentation files (the "Software"), to deal in
the Software without restriction, including without limitation the rights to
use, copy, modify, merge, publish, distribute, sublicense, and/or sell copies
of the Software, and to permit persons to whom the Software is furnished to do
so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.

----------------------------------------------------------------
RBS-derived core signature reference: ruby/rbs 4.4.1 (BSD-2-Clause elected)
Source: https://github.com/ruby/rbs at commit 2a7370da4fbd9241a670a7f07d7b6cf626c05099
License: BSD-2-Clause
Copyright (C) 2019 Soutaro Matsumoto. All rights reserved.

Zilant's embedded core signature packs are Zilant-owned signatures filtered and
adapted against the RBS 4.4.1 type reference for mRuby 3.0.0 plus DragonRuby
patches; no upstream core/stdlib files are bundled. Structural mRuby and
DragonRuby OSS runtime facts retain MIT provenance as recorded in
docs/research/f14/ and the metadata/signature pack manifests; no SDK content,
samples, docs, or assets are included.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met:

1. Redistributions of source code must retain the above copyright notice, this
   list of conditions and the following disclaimer.
2. Redistributions in binary form must reproduce the above copyright notice,
   this list of conditions and the following disclaimer in the documentation
   and/or other materials provided with the distribution.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS"
AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE
IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE
DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE
FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL
DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR
SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER
CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY,
OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.

`

var _ = prohibitedSPDX
