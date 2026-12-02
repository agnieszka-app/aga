//go:build windows

package cli

import (
	"os"
	"sync"

	"golang.org/x/sys/windows"
)

// vtFlags are the console output modes that make a console draw escape codes
// as colour instead of printing them as text
const vtFlags = windows.ENABLE_PROCESSED_OUTPUT | windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING

// SetupConsole turns VT processing on for stdout and stderr where each is a
// console without it: a classic console (conhost) starts with it off, and
// with stdout redirected nothing else turns it on for stderr. Both modes are
// read before either is set, as the two can share a screen buffer. The
// cleanup puts back only what was changed, in reverse order, once; call it
// before the process exits. stdout's mode from before fatih/color's init (a
// dependency of tablewriter, which turns VT on for stdout) is not known, so
// it is not restored
func SetupConsole() (cleanup func()) {
	type saved struct {
		h    windows.Handle
		mode uint32
	}
	var original []saved
	for _, f := range []*os.File{os.Stdout, os.Stderr} {
		h := windows.Handle(f.Fd())
		var mode uint32
		if windows.GetConsoleMode(h, &mode) == nil {
			original = append(original, saved{h, mode})
		}
	}
	var changed []saved
	for _, s := range original {
		// read again: turning it on for one handle may have turned it on for
		// the other, when both are the same screen buffer
		var mode uint32
		if windows.GetConsoleMode(s.h, &mode) != nil || mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0 {
			continue
		}
		if windows.SetConsoleMode(s.h, mode|vtFlags) == nil {
			changed = append(changed, s)
		}
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			for i := len(changed) - 1; i >= 0; i-- {
				_ = windows.SetConsoleMode(changed[i].h, changed[i].mode)
			}
		})
	}
}

// vtReady reports whether f is a console that draws escape codes as colour
func vtReady(f *os.File) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(f.Fd()), &mode) == nil &&
		mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0
}
