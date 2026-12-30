package tooling

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const mitText = `MIT License

Copyright (c) 2026 Example

Permission is hereby granted, free of charge, to any person obtaining a copy of this software...`

func TestDetectLicenseAllowlistAndDualBranch(t *testing.T) {
	cases := []struct {
		text    string
		expr    string
		allowed bool
	}{
		{mitText, "MIT", true},
		{"SPDX-License-Identifier: BSD-3-Clause\n", "BSD-3-Clause", true},
		{"SPDX-License-Identifier: MIT OR MPL-2.0\n", "MIT OR MPL-2.0", true},
		{"SPDX-License-Identifier: MIT AND Apache-2.0\n", "MIT AND Apache-2.0", true},
		{"SPDX-License-Identifier: GPL-3.0\n", "GPL-3.0", false},
		{"SPDX-License-Identifier: MIT AND GPL-3.0\n", "MIT AND GPL-3.0", false},
		{"SPDX-License-Identifier: MPL-2.0\n", "MPL-2.0", false},
		{"Apache License\nVersion 2.0, January 2004\n", "Apache-2.0", true},
		{"some proprietary custom license", "UNKNOWN", false},
	}
	for _, tc := range cases {
		got := DetectLicense(tc.text)
		if got.Expression != tc.expr || got.Allowed != tc.allowed {
			t.Errorf("DetectLicense(%q) = %+v, want expr %s allowed %v", tc.text, got, tc.expr, tc.allowed)
		}
	}
	d := DetectLicense("SPDX-License-Identifier: MIT OR Apache-2.0\n")
	if d.Selected != "MIT" || len(d.Dual) != 2 {
		t.Fatalf("dual selection = %+v", d)
	}
}

func TestInventoryModulesAndNoticeGeneration(t *testing.T) {
	dir := t.TempDir()
	makeMod := func(name, version, license string, notice string) string {
		d := filepath.Join(dir, name+"@"+version)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if license != "" {
			if err := os.WriteFile(filepath.Join(d, "LICENSE"), []byte(license), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if notice != "" {
			if err := os.WriteFile(filepath.Join(d, "NOTICE"), []byte(notice), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return d
	}
	mitDir := makeMod("example.com/mit", "v1.0.0", mitText, "")
	apacheDir := makeMod("example.com/apache", "v2.0.0", "Apache License\nVersion 2.0\n", "Apache NOTICE text")
	gplDir := makeMod("example.com/gpl", "v3.0.0", "SPDX-License-Identifier: GPL-3.0\n", "")
	_ = apacheDir
	_ = gplDir
	type modLine struct {
		Path     string `json:"Path"`
		Version  string `json:"Version,omitempty"`
		Dir      string `json:"Dir"`
		Main     bool   `json:"Main,omitempty"`
		Indirect bool   `json:"Indirect,omitempty"`
	}
	var lines []string
	for _, m := range []modLine{
		{Path: "example.com/app", Dir: dir, Main: true},
		{Path: "example.com/mit", Version: "v1.0.0", Dir: mitDir},
		{Path: "example.com/apache", Version: "v2.0.0", Dir: apacheDir},
		{Path: "example.com/gpl", Version: "v3.0.0", Dir: gplDir, Indirect: true},
	} {
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(b))
	}
	modJSON := strings.Join(lines, "\n")
	runner := &fakeRunner{responses: map[string]fakeResponse{
		"go list -m -json all": {stdout: []byte(modJSON)},
		"go list -deps -f {{with .Module}}{{.Path}} {{.Version}}{{end}} ./cmd/zilant": {stdout: []byte("example.com/mit v1.0.0\nexample.com/apache v2.0.0\n")},
	}}
	mods, err := InventoryModules(context.Background(), runner, "/repo")
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 4 {
		t.Fatalf("mods = %+v", mods)
	}
	var gpl, mit ModuleInfo
	for _, m := range mods {
		switch m.Path {
		case "example.com/gpl":
			gpl = m
		case "example.com/mit":
			mit = m
		}
	}
	if gpl.Allowed || mit.Allowed != true || !mit.LinkedInBinary || mit.LicenseSelected != "MIT" {
		t.Fatalf("module classification = %+v / %+v", mit, gpl)
	}
	if err := CheckInventory(mods); err == nil || !strings.Contains(err.Error(), "GPL") {
		t.Fatalf("GPL should fail inventory: %v", err)
	}
	// Remove prohibited module -> passes, NOTICE includes linked modules and Apache NOTICE.
	okMods := mods[:0]
	for _, m := range mods {
		if m.Path != "example.com/gpl" {
			okMods = append(okMods, m)
		}
	}
	if err := CheckInventory(okMods); err != nil {
		t.Fatalf("allowed inventory failed: %v", err)
	}
	notice := GenerateNotice(okMods)
	for _, want := range []string{"example.com/mit", "example.com/apache", "Apache NOTICE text", "Permission is hereby granted", "License: MIT"} {
		if !strings.Contains(notice, want) {
			t.Errorf("NOTICE missing %q", want)
		}
	}
	if strings.Contains(notice, "example.com/gpl") {
		t.Errorf("NOTICE includes prohibited/non-linked module")
	}
	// Missing license file fails.
	missing := []ModuleInfo{{Path: "example.com/x", Version: "v1", LicenseExpr: "MISSING"}}
	if err := CheckInventory(missing); err == nil {
		t.Fatal("missing license should fail")
	}
}
