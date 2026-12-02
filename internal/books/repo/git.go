// Package repo manages a books directory: its layout, file writes and the git
// repository that versions it. It knows nothing about tax rules.
package repo

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// ErrGitNotFound means the git binary is not on PATH
var ErrGitNotFound = i18n.NewError("git not found on PATH; books need git")

// fallback identity for commits when the user has none configured, e.g. in a
// fresh environment; commits are bookkeeping records, not authored work
const (
	fallbackName  = "Agnieszka"
	fallbackEmail = "aga@localhost"
)

// gitCalls counts the git processes this process started
var gitCalls atomic.Int64

// GitCalls returns how many git processes this process has started so far;
// the count is never reset, so tests and diagnosis compare two readings
func GitCalls() int64 { return gitCalls.Load() }

// identityEnv are the variables that give git a whole identity: with all
// four set and not empty they beat both git's config and -c, so a commit or
// a tag needs no lookup
var identityEnv = []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"}

// git runs git commands in one directory with settings that keep aga's own
// commits non-interactive: no signing, no hooks
type git struct {
	dir string
	// identity is the -c values the identity lookup gave (nil when git has
	// an email), kept for the Repo's life once looked is set
	identity []string
	looked   bool
}

// run executes git with args and returns trimmed stdout; stderr is part of the error
func (g *git) run(ctx context.Context, args ...string) (string, error) {
	return g.runInput(ctx, nil, args...)
}

func (g *git) runInput(ctx context.Context, stdin []byte, args ...string) (string, error) {
	out, err := g.runRaw(ctx, stdin, nil, args...)
	return strings.TrimRight(string(out), "\n"), err
}

// runRaw executes git and returns stdout untouched, for binary output; each
// of config is one -c value ("user.name=Agnieszka") put before args, whose
// first element is the subcommand that names an error
func (g *git) runRaw(ctx context.Context, stdin []byte, config []string, args ...string) ([]byte, error) {
	path, err := exec.LookPath("git")
	if err != nil {
		return nil, ErrGitNotFound
	}

	full := []string{
		"-C", g.dir,
		"-c", "commit.gpgsign=false",
		"-c", "tag.gpgsign=false",
		"-c", "core.hooksPath=/dev/null",
	}
	for _, c := range config {
		full = append(full, "-c", c)
	}
	full = append(full, args...)

	cmd := exec.CommandContext(ctx, path, full...)
	gitCalls.Add(1)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, i18n.Errorf("git %s: %s", args[0], msg)
	}
	return stdout.Bytes(), nil
}

// envIdentity reports whether all four identity variables are set and not
// empty
func envIdentity() bool {
	for _, name := range identityEnv {
		if os.Getenv(name) == "" {
			return false
		}
	}
	return true
}

// identityConfig returns the -c values supplying an identity when git has
// none: nothing when the four variables give one, else the lookup of
// user.email, run once per Repo
func (g *git) identityConfig(ctx context.Context) []string {
	if envIdentity() {
		return nil
	}
	if !g.looked {
		if email, _ := g.run(ctx, "config", "user.email"); email == "" {
			g.identity = []string{"user.name=" + fallbackName, "user.email=" + fallbackEmail}
		}
		g.looked = true
	}
	return g.identity
}

// commit records the staged changes; an empty commit is an error so every
// aga command leaves exactly one record
func (g *git) commit(ctx context.Context, message string) error {
	_, err := g.runRaw(ctx, []byte(message), g.identityConfig(ctx), "commit", "--quiet", "-F", "-")
	return err
}

// tag creates an annotated tag at HEAD
func (g *git) tag(ctx context.Context, name, message string) error {
	_, err := g.runRaw(ctx, []byte(message), g.identityConfig(ctx), "tag", "--annotate", name, "-F", "-")
	return err
}
