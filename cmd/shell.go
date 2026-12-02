package cmd

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// shell is the syntax of the commands aga writes for the user to type: a
// POSIX shell on macOS, Linux and in Git Bash, PowerShell on Windows. Its
// methods build the syntax by concatenation, so the catalog test does not
// take it for untranslated text.
type shell int

const (
	posixShell shell = iota
	powerShell
)

// userShell is the shell aga writes commands for; tests set it
var userShell = detectShell(runtime.GOOS, os.Getenv("MSYSTEM"))

// detectShell is PowerShell on Windows, unless MSYSTEM says aga runs in
// Git Bash (MSYS2)
func detectShell(goos, msystem string) shell {
	if goos == "windows" && msystem == "" {
		return powerShell
	}
	return posixShell
}

// characters a POSIX shell splits a word at or expands
const posixSpecial = " \t'\"$`\\!*?[]{}()&;|<>#~"

// characters PowerShell splits a bare argument at, expands, or reads as
// quotes (it takes the typographic quotes Polish text uses for quotes too)
const powerShellSpecial = " \t`'\"‘’‚‛“”„$&(){}[];,|<>@#"

// powerShellQuotes doubles what PowerShell reads as a single quote, the way
// one is written inside '...'
var powerShellQuotes = strings.NewReplacer("'", "''", "‘", "‘‘", "’", "’’", "‚", "‚‚", "‛", "‛‛")

// path writes an absolute path for a suggested command, as it is: quoted
// when the shell would split or expand it
func (s shell) path(abs string) string {
	if s == powerShell {
		if !strings.ContainsAny(abs, powerShellSpecial) {
			return abs
		}
		return "'" + powerShellQuotes.Replace(abs) + "'"
	}
	// Git Bash takes C:/... on Windows; elsewhere ToSlash changes nothing
	shown := filepath.ToSlash(abs)
	if !strings.ContainsAny(shown, posixSpecial) {
		return shown
	}
	return "'" + strings.ReplaceAll(shown, "'", `'\''`) + "'"
}

// within is abs relative to parent, "." for parent itself, when abs is inside
// it
func within(parent, abs string) (string, bool) {
	if parent == "" {
		return "", false
	}
	rel, err := filepath.Rel(parent, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// assign writes name=value as the shell sets a variable, value already
// written by path or a placeholder
func (s shell) assign(name, value string) string {
	if s == powerShell {
		if strings.HasPrefix(value, "'") {
			return "$env:" + name + " = " + value
		}
		// double quotes, so a variable in an example ($PWD) expands
		return "$env:" + name + ` = "` + value + `"`
	}
	return name + "=" + value
}

// export writes the line that sets an environment variable for the commands
// that follow
func (s shell) export(name, value string) string {
	if s == powerShell {
		return s.assign(name, value)
	}
	return "export " + s.assign(name, value)
}

// then writes commands run one after another on one line
func (s shell) then(cmds ...string) string {
	if s == powerShell {
		// && needs PowerShell 7; ; works in Windows PowerShell 5.1 too
		return strings.Join(cmds, "; ")
	}
	return strings.Join(cmds, " && ")
}

// sha256 writes the command that prints the SHA-256 of file in lowercase hex,
// as aga takes it
func (s shell) sha256(file string) string {
	if s == powerShell {
		return "(Get-FileHash " + file + ").Hash.ToLower()"
	}
	return "shasum -a 256 " + file
}

// continuation ends a line that a command goes on after
func (s shell) continuation() string {
	if s == powerShell {
		return " `"
	}
	return ` \`
}

// an example line setting an environment variable
var exampleExport = regexp.MustCompile(`^(\s*)export (\w+)=(\S+)$`)

// examples rewrites help examples, written for a POSIX shell, in the syntax
// of s: export lines, && and line continuations
func (s shell) examples(text string) string {
	if s == posixShell {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if m := exampleExport.FindStringSubmatch(line); m != nil {
			line = m[1] + s.export(m[2], m[3])
		}
		line = strings.ReplaceAll(line, " && ", "; ")
		if strings.HasSuffix(line, ` \`) {
			line = strings.TrimSuffix(line, ` \`) + s.continuation()
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}
