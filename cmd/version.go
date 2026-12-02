package cmd

import (
	"fmt"
	"runtime"
	"runtime/debug"

	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

// stamped by the linker (-X) in the Makefile and GoReleaser; a go install or a
// plain go build leaves them as they are, and buildStamps fills what it can
var (
	version   = "dev"
	buildDate = "unknown"
	gitCommit = "unknown"
)

// versionCmd represents the version command
var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Show version information",
	Long:  `Display version, build date, and other build information for Agnieszka.`,
	Run: func(cmd *cobra.Command, args []string) {
		info, _ := debug.ReadBuildInfo()
		v, commit := buildStamps(version, gitCommit, info)
		w := cmd.OutOrStdout()
		fmt.Fprintf(w, "aga %s\n", v)
		var f cli.Fields
		f.Add(i18n.T("Build Date"), buildDate)
		f.Add(i18n.T("Git Commit"), commit)
		f.Add(i18n.T("Go Version"), runtime.Version())
		f.Add(i18n.T("OS/Arch"), runtime.GOOS+"/"+runtime.GOARCH)
		f.Fprint(w, "")
	},
}

// buildStamps fills what the linker left unset from the build info, each value
// only when its own stamp is missing: the module version of a go install (a
// tag or a pseudo-version, +dirty kept), and the revision of a build in a git
// checkout. The build date has no such source: vcs.time is the commit's time
func buildStamps(version, commit string, info *debug.BuildInfo) (string, string) {
	if info == nil {
		return version, commit
	}
	if version == "dev" && info.Main.Version != "" && info.Main.Version != "(devel)" {
		version = info.Main.Version
	}
	if commit == "unknown" {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && s.Value != "" {
				commit = s.Value
				if len(commit) > 7 {
					commit = commit[:7]
				}
			}
		}
	}
	return version, commit
}

func init() {
	rootCmd.AddCommand(versionCmd)
}
