// Package tooling implements F02 cross-platform build, test, fuzz, benchmark,
// release, policy, and license-inventory tooling.
package tooling

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"sort"
	"strings"
)

// Runner abstracts command execution for testable tooling workflows.
type Runner interface {
	Run(ctx context.Context, dir string, env []string, name string, args ...string) (stdout, stderr []byte, err error)
}

// ExecRunner runs real processes (only dev/release tooling; never zilant runtime).
type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if env != nil {
		merged := map[string]string{}
		for _, kv := range os.Environ() {
			if i := strings.IndexByte(kv, '='); i > 0 {
				merged[kv[:i]] = kv[i+1:]
			}
		}
		for _, kv := range env {
			if i := strings.IndexByte(kv, '='); i > 0 {
				merged[kv[:i]] = kv[i+1:]
			}
		}
		keys := make([]string, 0, len(merged))
		for k := range merged {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		outEnv := make([]string, 0, len(keys))
		for _, k := range keys {
			outEnv = append(outEnv, k+"="+merged[k])
		}
		cmd.Env = outEnv
	}
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	return out.Bytes(), errBuf.Bytes(), err
}
