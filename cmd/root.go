package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/spf13/cobra"
)

var (
	// Global flags
	langFlag string
)

// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:   "aga",
	Short: "Polish accounting CLI for freelancers",
	Long: `Agnieszka is a terminal-based accounting tool for Polish freelancers on ryczałt.
It keeps git-backed books of service invoices to businesses in the EU and in
Poland (books), issues FA(3) invoices (invoice, fa) and sends them to KSeF
(ksef).

Use at your own risk: aga is not tax or legal advice and comes with no
warranty. Check every figure before you file or pay.`,
	Run: func(cmd *cobra.Command, args []string) {
		// When no subcommand is provided, show help
		cmd.Help()
	},
	// Execute reports errors itself, once, and only points at --help when the
	// command line was wrong
	SilenceErrors: true,
	SilenceUsage:  true,
}

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
func Execute() {
	// a classic Windows console shows colour only with VT processing on; what
	// setup changed is put back on every way out, os.Exit included
	restore := cli.SetupConsole()
	defer restore()
	exit := func(code int) {
		restore()
		os.Exit(code)
	}

	// Create context with cancellation support
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Setup signal handling for graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	// Goroutine to handle signals
	go func() {
		sig := <-sigChan
		fmt.Fprintf(os.Stderr, "\n%s\n", cli.PainterFor(os.Stderr).Warning(i18n.Sprintf("Received signal: %v", sig)))
		i18n.Fprintf(os.Stderr, "Gracefully shutting down... (press Ctrl+C again to force)\n")
		cancel()

		// Second signal forces immediate exit
		<-sigChan
		fmt.Fprintln(os.Stderr, cli.PainterFor(os.Stderr).Error(i18n.T("Forced shutdown")))
		exit(130) // Standard exit code for SIGINT
	}()

	markRunErrors(rootCmd)

	// the language must be known before cobra runs, so help is translated too
	warning, err := resolveLanguage(os.Args[1:], os.Getenv("AGA_LANG"))
	if warning != "" {
		cli.FprintWarning(os.Stderr, warning)
	}
	if err != nil {
		// the language is not known yet, so this stays in English
		fmt.Fprintln(os.Stderr, cli.PainterFor(os.Stderr).Error("Error: "+err.Error()))
		exit(1)
	}
	if err := checkTodayEnv(os.Getenv(types.TodayEnv)); err != nil {
		fmt.Fprintln(os.Stderr, cli.PainterFor(os.Stderr).Error("Error: "+err.Error()))
		exit(1)
	}
	localizeHelp(rootCmd)

	// Execute command with context
	if cmd, err := rootCmd.ExecuteContextC(ctx); err != nil {
		// Check if error is due to context cancellation
		if ctx.Err() == context.Canceled {
			fmt.Fprintln(os.Stderr, cli.PainterFor(os.Stderr).Warning(i18n.T("Operation cancelled by user")))
			exit(130)
		}
		reportError(os.Stderr, cmd, err)
		exit(1)
	}
}

// checkTodayEnv rejects a malformed AGA_TODAY, which types.Today would
// otherwise ignore
func checkTodayEnv(env string) error {
	if _, _, err := types.ParseToday(env); err != nil {
		return fmt.Errorf("AGA_TODAY: %w", err)
	}
	return nil
}

// groupCommand makes a command that only holds subcommands print its help when
// run bare, and fail on anything else, so a mistyped subcommand is an error
// rather than a silent help page with exit code 0
func groupCommand(cmd *cobra.Command) *cobra.Command {
	cmd.Args = cobra.NoArgs
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	}
	return cmd
}

// runError marks an error returned by a command's RunE, as opposed to one cobra
// raised before running it (unknown command or flag, bad arguments, a missing
// required flag)
type runError struct {
	err error
}

func (e runError) Error() string { return e.err.Error() }

func (e runError) Unwrap() error { return e.err }

// markRunErrors wraps the RunE of cmd and all its subcommands so their errors
// are recognizable as runError
func markRunErrors(cmd *cobra.Command) {
	if run := cmd.RunE; run != nil {
		cmd.RunE = func(c *cobra.Command, args []string) error {
			if err := run(c, args); err != nil {
				return runError{err: err}
			}
			return nil
		}
	}
	for _, sub := range cmd.Commands() {
		markRunErrors(sub)
	}
}

// reportError prints err, in red on a terminal; errors in how cmd was invoked
// also get a hint pointing at its help
func reportError(w io.Writer, cmd *cobra.Command, err error) {
	fmt.Fprintln(w, cli.PainterFor(w).Error(i18n.Sprintf("Error: %s", i18n.Localize(err))))
	if hint := sendHint(err); hint != "" {
		fmt.Fprintln(w, hint)
	}
	if hint := strayHint(err); hint != "" {
		fmt.Fprintln(w, hint)
	}

	var runErr runError
	if !errors.As(err, &runErr) {
		i18n.Fprintf(w, "Run '%s --help' for usage.\n", cmd.CommandPath())
	}
}

func init() {
	// Global persistent flags available to all subcommands
	rootCmd.PersistentFlags().StringVar(&langFlag, "lang", "", "Output language: en or pl (default: AGA_LANG, else the language in config.json of the books, else pl for books init and next, en for the rest); books init saves it in the books")
}

// langFromArgs finds --lang in the command line before cobra parses it
func langFromArgs(args []string) string { return flagFromArgs(args, "--lang") }

// booksDirFromArgs finds the books directory before cobra parses the command
// line: --books-dir in args, else AGA_BOOKS_DIR, else the current directory,
// each as given (the command itself refuses a ~)
func booksDirFromArgs(args []string) string {
	if dir := flagFromArgs(args, "--books-dir"); dir != "" {
		return dir
	}
	if dir := os.Getenv(booksDirEnv); dir != "" {
		return dir
	}
	return "."
}

// flagFromArgs finds the value of the flag name in args, up to "--"
func flagFromArgs(args []string, name string) string {
	for i, a := range args {
		switch {
		case a == "--":
			return ""
		case a == name && i+1 < len(args):
			return args[i+1]
		case strings.HasPrefix(a, name+"="):
			return strings.TrimPrefix(a, name+"=")
		}
	}
	return ""
}

// resolveLanguage sets the output language from --lang in args, then env
// (AGA_LANG), then config.json of the books; a broken config.json only warns
func resolveLanguage(args []string, env string) (string, error) {
	flag := langFromArgs(args)
	var booksLang, warning string
	if flag == "" && env == "" {
		lang, _, err := booksLanguage(booksDirFromArgs(args))
		if err != nil {
			warning = fmt.Sprintf("ignoring the language in the books: %v", err)
		}
		booksLang = lang
	}
	l, w, err := i18n.Resolve(flag, env, booksLang)
	if w != "" {
		warning = w
	}
	if err != nil {
		return warning, err
	}
	i18n.Set(l)
	return warning, nil
}
