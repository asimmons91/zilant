//go:build windows

package main

import (
	"os"
	"syscall"
	"unsafe"

	"github.com/asimmons91/zilant/internal/cli"
)

const enableVirtualTerminalProcessing = 0x0004

var (
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleMode = kernel32.NewProc("GetConsoleMode")
	procSetConsoleMode = kernel32.NewProc("SetConsoleMode")
)

func consoleMode(f *os.File) (uint32, bool) {
	if f == nil {
		return 0, false
	}
	var mode uint32
	r, _, _ := procGetConsoleMode.Call(f.Fd(), uintptr(unsafe.Pointer(&mode)))
	if r == 0 {
		return 0, false
	}
	return mode, true
}

func enableVirtualTerminal(f *os.File) bool {
	mode, ok := consoleMode(f)
	if !ok {
		return false
	}
	if mode&enableVirtualTerminalProcessing != 0 {
		return true
	}
	r, _, _ := procSetConsoleMode.Call(f.Fd(), uintptr(mode|enableVirtualTerminalProcessing))
	return r != 0
}

func detectTerminalCapabilities(stdout, stderr *os.File) cli.TerminalCapabilities {
	_, outConsole := consoleMode(stdout)
	_, errConsole := consoleMode(stderr)
	vt := false
	if outConsole || errConsole {
		outOK := !outConsole || enableVirtualTerminal(stdout)
		errOK := !errConsole || enableVirtualTerminal(stderr)
		vt = outOK && errOK
	}
	return cli.TerminalCapabilities{
		StdoutTTY: outConsole,
		StderrTTY: errConsole,
		WindowsVT: vt,
	}
}
