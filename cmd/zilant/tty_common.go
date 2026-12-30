//go:build !windows

package main

import (
	"os"

	"github.com/asimmons91/zilant/internal/cli"
)

func detectTerminalCapabilities(stdout, stderr *os.File) cli.TerminalCapabilities {
	return cli.TerminalCapabilities{
		StdoutTTY: isTerminalFile(stdout),
		StderrTTY: isTerminalFile(stderr),
		WindowsVT: true,
	}
}
