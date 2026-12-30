package tooling

import (
	"context"
	"strings"
	"testing"
	"time"
)

type deadlineCaptureRunner struct {
	remaining time.Duration
	deadline  bool
}

func (r *deadlineCaptureRunner) Run(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, []byte, error) {
	if dl, ok := ctx.Deadline(); ok {
		r.remaining = time.Until(dl)
		r.deadline = true
	}
	return []byte("ok"), nil, nil
}

func TestFuzzSmokeDerivesPerTargetTimeoutFromFuzzTime(t *testing.T) {
	r := &deadlineCaptureRunner{}
	report := RunFuzzSmoke(context.Background(), r, "/repo", []FuzzTarget{{Package: "pkg", Name: "FuzzLong"}}, FuzzConfig{FuzzTime: 60 * time.Second})
	if report.Failure != nil || len(report.Executed) != 1 {
		t.Fatalf("report = %+v", report)
	}
	if !r.deadline || r.remaining <= 60*time.Second {
		t.Fatalf("per-target timeout remaining = %v (deadline=%v); want >60s for --time 60s", r.remaining, r.deadline)
	}
}

func TestReleaseArchivesRequireNoticeAndCIValidationIgnoresOptionalChecks(t *testing.T) {
	target := ReleaseTargets[0]
	if _, err := BuildArchive(target, []ArchiveEntry{
		{Name: BinaryName(target), Data: []byte("x")},
		{Name: "LICENSE", Data: []byte("MIT\n")},
	}, 1700000000); err == nil || !strings.Contains(err.Error(), "NOTICE") {
		t.Fatalf("missing NOTICE archive err = %v", err)
	}
	good := `{"check_runs":[
		{"name":"format-vet-policy","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"release-snapshot","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"fuzz-smoke","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"bench-smoke","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"test (ubuntu-24.04 amd64)","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"test (ubuntu-24.04-arm arm64)","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"test (macos-15 arm64)","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"test (macos-15-intel amd64)","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"test (windows-2022 amd64)","status":"completed","conclusion":"success","head_sha":"abc"},
		{"name":"optional-docs-check","status":"in_progress","conclusion":null,"head_sha":"abc"},
		{"name":"release / release","status":"in_progress","conclusion":null,"head_sha":"abc"},
		{"name":"optional-skipped","status":"completed","conclusion":"skipped","head_sha":"abc"}
	]}`
	if err := ValidateRequiredCIJSON([]byte(good), "abc"); err != nil {
		t.Fatalf("optional/unrelated check runs broke validation: %v", err)
	}
	skipped := strings.Replace(good, `"name":"fuzz-smoke","status":"completed","conclusion":"success"`, `"name":"fuzz-smoke","status":"completed","conclusion":"skipped"`, 1)
	if err := ValidateRequiredCIJSON([]byte(skipped), "abc"); err == nil {
		t.Fatal("skipped required job should fail validation")
	}
}
