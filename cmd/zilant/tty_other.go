//go:build !windows

package main

import (
	"os"

	"github.com/asimmons91/zilant/internal/cli"
)

func isTerminalFile(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func detectTerminalCapabilities(stdout, stderr *os.File) cli.TerminalCapabilities {
	return cli.TerminalCapabilities{
		StdoutTTY: isTerminalFile(stdout),
		StderrTTY: isTerminalFile(stderr),
		WindowsVT: true,
	}
}
