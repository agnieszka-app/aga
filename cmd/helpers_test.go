package cmd

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/testenv"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	// books commands run git: no identity, signing or hooks from this machine
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	// no background git maintenance: a detached repack in a books .git races
	// the removal of the test's temp directory ("directory not empty")
	os.Setenv("GIT_CONFIG_COUNT", "1")
	os.Setenv("GIT_CONFIG_KEY_0", "maintenance.auto")
	os.Setenv("GIT_CONFIG_VALUE_0", "false")
	// a whole identity, as a user with one in git has: commits and tags then
	// skip the identity lookup (internal/books/repo tests every identity case)
	os.Setenv("GIT_AUTHOR_NAME", "aga test")
	os.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	os.Setenv("GIT_COMMITTER_NAME", "aga test")
	os.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	// never the MF white list: a test that needs it starts the fake and sets
	// AGA_WL_URL; any other lookup fails at once on a closed local port
	os.Setenv("AGA_WL_URL", "http://127.0.0.1:9")
	// assertions are in English whatever the developer's AGA_LANG
	os.Unsetenv("AGA_LANG")
	// and never the developer's own books
	os.Unsetenv(booksDirEnv)
	// nor their keychain: KSeF credentials are files in each test's books
	// (.credentials/, which their .gitignore leaves out of git)
	os.Setenv("AGA_INSECURE_STORAGE", "true")
	// suggested commands in POSIX syntax on every system; tests of the
	// PowerShell syntax set it themselves
	userShell = posixShell
	os.Exit(runWithFakeHome(m))
}

// runWithFakeHome runs the suite with the home directory at a throwaway one, so a test
// that forgets testenv.SetHome(t, ...) still never touches the real config
func runWithFakeHome(m *testing.M) int {
	home, err := os.MkdirTemp("", "aga-cmd-home-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create test HOME: %v\n", err)
		return 1
	}
	defer os.RemoveAll(home)
	testenv.SetHomeForSuite(home)
	return m.Run()
}

// a test that sets no home of its own sees the suite's, on Windows too
func TestRunWithFakeHome_IsTheUserHomeDir(t *testing.T) {
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(filepath.Base(home), "aga-cmd-home-"), "home is %s", home)
}

// testStreams returns streams reading input and writing to two separate
// buffers, so tests can check which stream text went to
func testStreams(input string) (ioStreams, *bytes.Buffer, *bytes.Buffer) {
	var out, errOut bytes.Buffer
	return withPrompter(ioStreams{in: strings.NewReader(input), out: &out, errOut: &errOut}), &out, &errOut
}

// flagBinder is implemented by every command options struct
type flagBinder interface {
	bindFlags(cmd *cobra.Command)
}

// parseOpts binds o's flags to a throwaway command and parses args, so o holds
// the real flag defaults plus whatever args set. It returns the command for
// tests that need flag state such as Changed.
func parseOpts(t *testing.T, o flagBinder, args ...string) *cobra.Command {
	t.Helper()
	cmd := &cobra.Command{Use: "test"}
	o.bindFlags(cmd)
	require.NoError(t, cmd.ParseFlags(args))
	return cmd
}
