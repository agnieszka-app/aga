package cmd

import (
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
)

// helpPaths lists the command path of every command aga has, the root
// included; cobra's completion subtree is left out, its help being cobra's
// own shell lines (>> ~/.zshrc) that the shell expands
func helpPaths(c *cobra.Command, path []string) [][]string {
	paths := [][]string{path}
	for _, sub := range c.Commands() {
		if sub.Name() == "completion" || sub.Name() == "help" {
			continue
		}
		paths = append(paths, helpPaths(sub, append(append([]string{}, path...), sub.Name()))...)
	}
	return paths
}

// aga uses no home directory, so no help of it names one: not in English or
// Polish, not in a POSIX shell or in PowerShell
func TestHelp_NoHomeDirectory(t *testing.T) {
	paths := helpPaths(rootCmd, nil)
	assert.Greater(t, len(paths), 50, "every command is walked")
	for _, sh := range []shell{posixShell, powerShell} {
		setShell(t, sh)
		for _, l := range []i18n.Lang{i18n.EN, i18n.PL} {
			for _, path := range paths {
				out := helpIn(t, l, path...)
				for _, home := range []string{"~/", `~\`, "$HOME"} {
					assert.NotContains(t, out, home, "aga %s --help (%s, %v)", strings.Join(path, " "), l, sh == powerShell)
				}
			}
		}
	}
}
