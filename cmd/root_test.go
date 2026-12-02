package cmd

import (
	"bytes"
	"errors"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
)

// executeTree runs args against a root with one "add" subcommand that requires
// --name and fails with "boom" when run, and returns what reportError prints
func executeTree(t *testing.T, args ...string) string {
	t.Helper()
	root := &cobra.Command{Use: "aga", SilenceErrors: true, SilenceUsage: true}
	add := &cobra.Command{
		Use:  "add",
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error { return errors.New("boom") },
	}
	add.Flags().String("name", "", "")
	add.MarkFlagRequired("name")
	root.AddCommand(add)
	markRunErrors(root)

	var stdout, stderr bytes.Buffer
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetArgs(args)

	cmd, err := root.ExecuteC()
	if !assert.Error(t, err) {
		return ""
	}
	assert.Empty(t, stdout.String(), "cobra must not print usage")
	assert.Empty(t, stderr.String(), "cobra must not print the error itself")

	var out bytes.Buffer
	reportError(&out, cmd, err)
	return out.String()
}

func TestReportError_RunErrorIsPrintedOnceWithoutHint(t *testing.T) {
	got := executeTree(t, "add", "--name", "x")
	assert.Equal(t, "Error: boom\n", got, "no colour in a buffer")
}

func TestReportError_UsageErrorsPointAtHelp(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
		path    string
	}{
		{"missing required flag", []string{"add"}, `required flag(s) "name" not set`, "aga add"},
		{"unknown flag", []string{"add", "--nope"}, "unknown flag: --nope", "aga add"},
		{"unexpected argument", []string{"add", "--name", "x", "extra"}, `unknown command "extra" for "aga add"`, "aga add"},
		{"unknown command", []string{"remove"}, `unknown command "remove" for "aga"`, "aga"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := executeTree(t, tt.args...)
			assert.Contains(t, got, tt.wantErr)
			assert.Contains(t, got, "\nRun '"+tt.path+" --help' for usage.\n")
		})
	}
}

func TestGroupCommand(t *testing.T) {
	newTree := func() (*cobra.Command, *bytes.Buffer) {
		root := &cobra.Command{Use: "aga", SilenceErrors: true, SilenceUsage: true}
		group := groupCommand(&cobra.Command{Use: "inv", Short: "Manage invoices"})
		group.AddCommand(&cobra.Command{Use: "list", Run: func(*cobra.Command, []string) {}})
		root.AddCommand(group)
		markRunErrors(root)
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		return root, &out
	}

	t.Run("bare group prints help", func(t *testing.T) {
		root, out := newTree()
		root.SetArgs([]string{"inv"})
		assert.NoError(t, root.Execute())
		assert.Contains(t, out.String(), "Available Commands:")
	})

	t.Run("unknown subcommand is a usage error", func(t *testing.T) {
		root, _ := newTree()
		root.SetArgs([]string{"inv", "frobnicate"})
		cmd, err := root.ExecuteC()
		assert.EqualError(t, err, `unknown command "frobnicate" for "aga inv"`)

		var out bytes.Buffer
		reportError(&out, cmd, err)
		assert.Contains(t, out.String(), "Run 'aga inv --help' for usage.")
	})
}

func TestCheckTodayEnv(t *testing.T) {
	assert.NoError(t, checkTodayEnv(""))
	assert.NoError(t, checkTodayEnv("2026-01-20"))
	assert.EqualError(t, checkTodayEnv("20.01.2026"), `AGA_TODAY: parsing time "20.01.2026" as "2006-01-02": cannot parse "20.01.2026" as "2006"`)
}
