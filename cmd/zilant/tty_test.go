package main

import (
	"os"
	"runtime"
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

func TestDetectTerminalCapabilitiesRejectsDevNull(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/dev/null is Unix-specific")
	}
	f, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	caps := detectTerminalCapabilities(f, f)
	if caps.StdoutTTY || caps.StderrTTY {
		t.Fatalf("character device %s reported as TTY: %+v", os.DevNull, caps)
	}
}
