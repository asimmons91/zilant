package main

import (
	"os"
	"testing"
)

func TestDetectTerminalCapabilitiesForRegularFiles(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "not-a-tty")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	caps := detectTerminalCapabilities(f, f)
	if caps.StdoutTTY || caps.StderrTTY {
		t.Fatalf("regular file reported as TTY: %+v", caps)
	}
}
