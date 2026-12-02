//go:build !windows

package cli

import "os"

// SetupConsole has nothing to set up outside Windows: terminals draw escape
// codes as colour
func SetupConsole() (cleanup func()) { return func() {} }

// vtReady is true for every terminal outside Windows
func vtReady(*os.File) bool { return true }
