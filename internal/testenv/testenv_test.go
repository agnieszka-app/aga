package testenv

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetHome_IsTheUserHomeDir(t *testing.T) {
	dir := t.TempDir()
	SetHome(t, dir)

	home, err := os.UserHomeDir()
	require.NoError(t, err)
	assert.Equal(t, dir, home)
}

// windows powershell 5.1 builds $HOME from HOMEDRIVE and HOMEPATH
func TestHomeEnv_DriveAndPathMakeTheHome(t *testing.T) {
	dir := t.TempDir()
	env := HomeEnv(dir)

	assert.Equal(t, dir, env["HOME"])
	assert.Equal(t, dir, env["USERPROFILE"])
	assert.Equal(t, dir, env["HOMEDRIVE"]+env["HOMEPATH"])
	assert.Equal(t, filepath.VolumeName(dir), env["HOMEDRIVE"])
}
