package tooling

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestReleaseTagAndChangelogValidation(t *testing.T) {
	for _, tag := range []string{"v0.1.0", "v1.2.3", "v10.20.30"} {
		v, err := ParseReleaseTag(tag)
		if err != nil || "v"+v != tag {
			t.Errorf("tag %q => %q %v", tag, v, err)
		}
	}
	for _, tag := range []string{"1.2.3", "v1.2", "v01.2.3", "v1.2.3-rc1", "v1.2.3+build", "v1.2.3.4", "vv1.2.3"} {
		if _, err := ParseReleaseTag(tag); err == nil {
			t.Errorf("tag %q should be rejected", tag)
		}
	}
	changelog := []byte(`# Changelog

## [Unreleased]

- next

## [1.2.3] - 2026-12-30

### Added

- feature one

## [1.2.2] - 2026-12-01

- fix one
`)
	sections, err := ParseChangelog(changelog)
	if err != nil || len(sections) != 3 || !sections[0].Unreleased || sections[1].Version != "1.2.3" {
		t.Fatalf("sections = %+v err=%v", sections, err)
	}
	sec, err := ExtractChangelogSection(changelog, "1.2.3")
	if err != nil || !strings.Contains(sec, "feature one") || strings.Contains(sec, "fix one") {
		t.Fatalf("extract 1.2.3 = %q err=%v", sec, err)
	}
	if _, err := ExtractChangelogSection(changelog, "9.9.9"); err == nil {
		t.Fatal("missing version should fail")
	}
	empty := []byte("## [1.0.0] - 2026-01-01\n\n## [0.9.0] - 2025-01-01\n- x\n")
	if _, err := ExtractChangelogSection(empty, "1.0.0"); err == nil {
		t.Fatal("empty matching section should fail")
	}
	badOrder := []byte("## [1.0.0] - 2026-01-01\n- a\n## [2.0.0] - 2026-01-02\n- b\n")
	if _, err := ParseChangelog(badOrder); err == nil {
		t.Fatal("out-of-order changelog should fail")
	}
	badDate := []byte("## [1.0.0] - 2026-13-99\n- a\n")
	if _, err := ParseChangelog(badDate); err == nil {
		t.Fatal("invalid date should fail")
	}
	badHeading := []byte("## v1.0.0\n- a\n")
	if _, err := ParseChangelog(badHeading); err == nil {
		t.Fatal("invalid heading should fail")
	}
}

func TestPreflightAndReleaseNotes(t *testing.T) {
	changelog := []byte("## [1.2.3] - 2026-12-30\n\n- change\n")
	base := PreflightInput{
		Tag: "v1.2.3", Version: "1.2.3", Commit: "abc123", ExpectedCommit: "abc123",
		Clean: true, RequireCI: true, CIConfirmed: true, Changelog: changelog,
	}
	sec, err := Preflight(base)
	if err != nil || !strings.Contains(sec, "change") {
		t.Fatalf("preflight valid = %q %v", sec, err)
	}
	mod := func(f func(*PreflightInput)) error {
		in := base
		f(&in)
		_, err := Preflight(in)
		return err
	}
	if err := mod(func(i *PreflightInput) { i.Tag = "v1.2" }); err == nil {
		t.Fatal("bad tag should fail")
	}
	if err := mod(func(i *PreflightInput) { i.Version = "1.2.4" }); err == nil {
		t.Fatal("version mismatch should fail")
	}
	if err := mod(func(i *PreflightInput) { i.Clean = false }); err == nil {
		t.Fatal("dirty worktree should fail")
	}
	if err := mod(func(i *PreflightInput) { i.CIConfirmed = false }); err == nil {
		t.Fatal("unconfirmed CI should fail")
	}
	if err := mod(func(i *PreflightInput) { i.ExpectedCommit = "def456" }); err == nil {
		t.Fatal("commit mismatch should fail")
	}
	if err := mod(func(i *PreflightInput) { i.Changelog = changelog; i.Version = "1.2.3"; i.Tag = "v1.2.2" }); err == nil {
		t.Fatal("missing changelog section should fail")
	}
	meta := BuildMeta{Version: "1.2.3", Commit: "abc123", BuildDate: "2026-12-30T00:00:00Z"}
	notes := AssembleReleaseNotes("1.2.3", meta, sec, []ProfileFact{{ProfileID: "dragonruby-7.25", ReleaseVersion: "7.25", SchemaVersion: 1}}, ChecksumFileName("1.2.3"))
	if err := ValidateReleaseNotes("1.2.3", notes); err != nil {
		t.Fatalf("notes validation: %v\n%s", err, notes)
	}
	for _, want := range []string{"UNSIGNED", "SHA-256", "dragonruby-7.25", "zilant_1.2.3_checksums.txt", "Gatekeeper", "SmartScreen"} {
		if !strings.Contains(notes, want) {
			t.Errorf("release notes missing %q", want)
		}
	}
	if err := ValidateReleaseNotes("1.2.3", "notes without label"); err == nil {
		t.Fatal("unlabeled notes should fail validation")
	}
}

func TestArchiveDeterminismContentsAndChecksums(t *testing.T) {
	for _, target := range []Target{{GOOS: "linux", GOARCH: "amd64"}, {GOOS: "darwin", GOARCH: "arm64"}, {GOOS: "windows", GOARCH: "amd64"}} {
		entries := []ArchiveEntry{
			{Name: "NOTICE", Data: []byte("notices\n")},
			{Name: BinaryName(target), Data: []byte("binary-" + target.GOOS)},
			{Name: "LICENSE", Data: []byte("MIT\n")},
		}
		a1, err := BuildArchive(target, entries, 1700000000)
		if err != nil {
			t.Fatalf("%s archive: %v", target.GOOS, err)
		}
		a2, err := BuildArchive(target, entries, 1700000000)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(a1, a2) {
			t.Errorf("%s archive not byte-deterministic", target.GOOS)
		}
		members, err := ReadArchive(target, a1)
		if err != nil {
			t.Fatal(err)
		}
		if len(members) != 3 || members[0].Name != "LICENSE" || members[1].Name != "NOTICE" || members[2].Name != BinaryName(target) {
			t.Errorf("%s members = %+v", target.GOOS, members)
		}
		for _, m := range members {
			if m.Name == BinaryName(target) {
				if target.GOOS != "windows" && m.Mode.Perm() != 0o755 {
					t.Errorf("%s binary mode = %o", target.GOOS, m.Mode.Perm())
				}
			} else if m.Mode.Perm() != 0o644 {
				t.Errorf("%s doc mode = %o", target.GOOS, m.Mode.Perm())
			}
			if !m.ModTime.UTC().Equal(unixTime(1700000000)) {
				t.Errorf("%s mtime = %v", target.GOOS, m.ModTime)
			}
		}
		// Reject unexpected/SDK-like entries and missing required files.
		if _, err := BuildArchive(target, []ArchiveEntry{{Name: BinaryName(target), Data: []byte("x")}}, 1700000000); err == nil {
			t.Errorf("%s missing LICENSE should fail", target.GOOS)
		}
		if _, err := BuildArchive(target, []ArchiveEntry{{Name: BinaryName(target), Data: []byte("x")}, {Name: "LICENSE", Data: []byte("x")}, {Name: "dragonruby", Data: []byte("x")}}, 1700000000); err == nil {
			t.Errorf("%s unexpected entry should fail", target.GOOS)
		}
	}
	// Checksums sorted/lowercase/coverage.
	version := "1.2.3"
	files := map[string][]byte{}
	for _, target := range ReleaseTargets {
		files[ArchiveName(version, target)] = []byte("artifact-" + target.GOOS + target.GOARCH)
	}
	name, data, err := BuildChecksums(version, files, true)
	if err != nil || name != "zilant_1.2.3_checksums.txt" {
		t.Fatalf("checksums = %s %v", name, err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != len(ReleaseTargets) {
		t.Fatalf("checksum lines = %d", len(lines))
	}
	prev := ""
	for _, l := range lines {
		parts := strings.SplitN(l, "  ", 2)
		if len(parts) != 2 || len(parts[0]) != 64 || parts[0] != strings.ToLower(parts[0]) {
			t.Fatalf("bad checksum line %q", l)
		}
		if prev != "" && parts[1] <= prev {
			t.Fatalf("checksum lines not sorted: %q", l)
		}
		prev = parts[1]
	}
	if err := VerifyChecksumsData(version, data, files, true); err != nil {
		t.Fatalf("verify valid checksums: %v", err)
	}
	tampered := map[string][]byte{}
	for k, v := range files {
		tampered[k] = v
	}
	first := ArchiveName(version, ReleaseTargets[0])
	tampered[first] = []byte("tampered")
	if err := VerifyChecksumsData(version, data, tampered, true); err == nil {
		t.Fatal("tampered artifact should fail checksum verification")
	}
	delete(files, first)
	if _, _, err := BuildChecksums(version, files, true); err == nil {
		t.Fatal("missing archive should fail required checksums")
	}
	if _, _, err := BuildChecksums(version, map[string][]byte{"zilant_1.2.3_linux_amd64.tar.gz": {}, "extra": {}}, true); err == nil {
		t.Fatal("unexpected checksum input should fail")
	}
}

func TestBuildLDFlagsEpochAndBinaryInfoFailure(t *testing.T) {
	flags := BuildLDFlags(BuildMeta{Version: "1.2.3", Commit: "abc123", BuildDate: "2026-12-30T00:00:00Z", Dirty: true})
	for _, want := range []string{"-trimpath", "buildinfo.Version=1.2.3", "buildinfo.Commit=abc123", "buildinfo.BuildDate=2026-12-30T00:00:00Z", "buildinfo.Dirty=true"} {
		if want == "-trimpath" {
			continue
		}
		if !strings.Contains(flags, want) {
			t.Errorf("ldflags missing %q: %s", want, flags)
		}
	}
	if got := ResolveBuildEpoch(map[string]string{"SOURCE_DATE_EPOCH": "1700000000"}, 100); got != 1700000000 {
		t.Fatalf("epoch env = %d", got)
	}
	if got := ResolveBuildEpoch(map[string]string{}, 123); got != 123 {
		t.Fatalf("epoch commit = %d", got)
	}
	if got := ResolveBuildEpoch(map[string]string{}, 0); got != 0 {
		t.Fatalf("epoch default = %d", got)
	}
	if FormatBuildDate(0) != "unknown" || FormatBuildDate(1700000000) != "2023-11-14T22:13:20Z" {
		t.Fatalf("build date format")
	}
	if err := VerifyBinaryBuildInfo([]byte("not a binary"), ReleaseTargets[0], BuildMeta{Version: "1.2.3"}); err == nil {
		t.Fatal("garbage binary info should fail")
	}
}

func unixTime(sec int64) time.Time { return time.Unix(sec, 0).UTC() }

func TestValidateRequiredCIJSON(t *testing.T) {
	good := `{"check_runs":[
		{"name":"format-vet-policy","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"release-snapshot","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"fuzz-smoke","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"bench-smoke","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"test (ubuntu-24.04 amd64)","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"test (ubuntu-24.04-arm arm64)","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"test (macos-15 arm64)","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"test (macos-15-intel amd64)","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"test (windows-2022 amd64)","status":"completed","conclusion":"success","head_sha":"abc"}
	]}`
	if err := ValidateRequiredCIJSON([]byte(good), "abc"); err != nil {
		t.Fatalf("valid check-runs failed: %v", err)
	}
	for name, bad := range map[string]string{
		"pending":       strings.Replace(good, `"status":"completed","conclusion":"success","head_sha":"abc"`, `"status":"in_progress","conclusion":null,"head_sha":"abc"`, 1),
		"failed":        strings.Replace(good, `"conclusion":"success"`, `"conclusion":"failure"`, 1),
		"missing arm64": strings.Replace(good, `"name":"test (ubuntu-24.04-arm arm64)"`, `"name":"other"`, 1),
		"wrong commit":  strings.Replace(good, `"head_sha":"abc"`, `"head_sha":"zzz"`, 1),
	} {
		if err := ValidateRequiredCIJSON([]byte(bad), "abc"); err == nil {
			t.Errorf("%s: expected required CI validation failure", name)
		}
	}
	if err := ValidateRequiredCIJSON([]byte(`{"check_runs":[]}`), "abc"); err == nil {
		t.Fatal("empty check runs should fail")
	}
}
