package cmd

import (
	"bytes"
	"runtime"
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBuildStamps(t *testing.T) {
	const rev = "4f8290fef61e39175e4e34014158cb369445afe1"
	vcs := func(revision string) []debug.BuildSetting {
		return []debug.BuildSetting{
			{Key: "vcs", Value: "git"},
			{Key: "vcs.revision", Value: revision},
			{Key: "vcs.time", Value: "2026-12-02T20:44:24Z"},
		}
	}
	tests := []struct {
		name            string
		version, commit string
		info            *debug.BuildInfo
		wantVersion     string
		wantCommit      string
	}{
		{
			name:    "stamped by the linker: the build info changes nothing",
			version: "v0.1.0", commit: "4f8290f",
			info:        &debug.BuildInfo{Main: debug.Module{Version: "v0.2.0"}, Settings: vcs("0123456789abcdef")},
			wantVersion: "v0.1.0", wantCommit: "4f8290f",
		},
		{
			name:    "partly stamped: only the missing commit is filled",
			version: "v0.1.0", commit: "unknown",
			info:        &debug.BuildInfo{Main: debug.Module{Version: "v0.2.0"}, Settings: vcs(rev)},
			wantVersion: "v0.1.0", wantCommit: "4f8290f",
		},
		{
			name:    "go install from the proxy: the module version, no revision",
			version: "dev", commit: "unknown",
			info:        &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}},
			wantVersion: "v0.1.0", wantCommit: "unknown",
		},
		{
			name:    "a build in a checkout: the pseudo-version kept as it is, with the revision",
			version: "dev", commit: "unknown",
			info:        &debug.BuildInfo{Main: debug.Module{Version: "v0.1.1-0.20261202204424-4f8290fef61e+dirty"}, Settings: vcs(rev)},
			wantVersion: "v0.1.1-0.20261202204424-4f8290fef61e+dirty", wantCommit: "4f8290f",
		},
		{
			name:    "(devel) without VCS settings: the defaults stay",
			version: "dev", commit: "unknown",
			info:        &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}},
			wantVersion: "dev", wantCommit: "unknown",
		},
		{
			name:    "a revision shorter than seven characters is kept whole",
			version: "dev", commit: "unknown",
			info:        &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}, Settings: vcs("abc")},
			wantVersion: "dev", wantCommit: "abc",
		},
		{
			name:    "an empty revision is no revision",
			version: "dev", commit: "unknown",
			info:        &debug.BuildInfo{Settings: vcs("")},
			wantVersion: "dev", wantCommit: "unknown",
		},
		{
			name:    "no build info: the defaults stay",
			version: "dev", commit: "unknown",
			wantVersion: "dev", wantCommit: "unknown",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, c := buildStamps(tt.version, tt.commit, tt.info)
			assert.Equal(t, tt.wantVersion, v)
			assert.Equal(t, tt.wantCommit, c)
		})
	}
}

func TestVersionCommand(t *testing.T) {
	var out bytes.Buffer
	versionCmd.SetOut(&out)
	t.Cleanup(func() { versionCmd.SetOut(nil) })
	versionCmd.Run(versionCmd, nil)

	got := out.String()
	// a test binary carries no stamps, so the version is the default or the
	// module version go test found
	assert.Regexp(t, `^aga \S+\n`, got)
	assert.Contains(t, got, "Build Date: unknown\n")
	assert.Regexp(t, `\nGit Commit: \S+\n`, got)
	assert.Contains(t, got, "Go Version: "+runtime.Version()+"\n")
	assert.Contains(t, got, "OS/Arch:    "+runtime.GOOS+"/"+runtime.GOARCH+"\n")
}
