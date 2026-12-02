// Package testenv holds environment helpers shared by the tests of several
// packages; only _test.go files import it.
package testenv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// HomeEnv is the environment that makes dir the home directory: HOME for
// macOS and Linux, USERPROFILE for os.UserHomeDir and PowerShell 7 on Windows,
// HOMEDRIVE and HOMEPATH for Windows PowerShell 5.1's $HOME
func HomeEnv(dir string) map[string]string {
	volume := filepath.VolumeName(dir)
	return map[string]string{
		"HOME":        dir,
		"USERPROFILE": dir,
		"HOMEDRIVE":   volume,
		"HOMEPATH":    strings.TrimPrefix(dir, volume),
	}
}

// SetHome points the home directory at dir for the duration of the test
func SetHome(t testing.TB, dir string) {
	t.Helper()
	for name, value := range HomeEnv(dir) {
		t.Setenv(name, value)
	}
}

// SetHomeForSuite points the home directory at dir for the rest of the
// process, for a TestMain that gives the whole suite a fake home
func SetHomeForSuite(dir string) {
	for name, value := range HomeEnv(dir) {
		os.Setenv(name, value)
	}
}
