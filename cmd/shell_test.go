package cmd

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/testenv"

	"github.com/stretchr/testify/assert"
)

// setShell makes the commands aga suggests use s for the test
func setShell(t *testing.T, s shell) {
	t.Helper()
	saved := userShell
	userShell = s
	t.Cleanup(func() { userShell = saved })
}

func TestDetectShell(t *testing.T) {
	assert.Equal(t, powerShell, detectShell("windows", ""))
	assert.Equal(t, posixShell, detectShell("windows", "MINGW64"), "Git Bash")
	assert.Equal(t, posixShell, detectShell("darwin", ""))
	assert.Equal(t, posixShell, detectShell("linux", ""))
}

// a path aga suggests is written as it is, never under the home directory:
// quoted when the shell would split or expand it
func TestShell_Path(t *testing.T) {
	sep := string(filepath.Separator)
	in := func(parts ...string) string { return filepath.Join(append([]string{sep, "home", "jan"}, parts...)...) }
	// Git Bash on Windows shows paths with /; elsewhere they are as built
	slash := filepath.ToSlash
	quotePOSIX := func(p string) string { return `'` + strings.ReplaceAll(slash(p), "'", `'\''`) + `'` }
	tests := []struct {
		name, abs, posix, power string
	}{
		{"plain", in("books"), slash(in("books")), in("books")},
		{"deeper", in("work", "books"), slash(in("work", "books")), in("work", "books")},
		{"a space", in("my books"), quotePOSIX(in("my books")), `'` + in("my books") + `'`},
		{"a '", in("jan's books"), quotePOSIX(in("jan's books")), `'` + in("jan''s books") + `'`},
		{"typographic quotes", in("„books”"), slash(in("„books”")), `'` + in("„books”") + `'`},
		{"a $", in("$books"), quotePOSIX(in("$books")), `'` + in("$books") + `'`},
		{"a &", in("a&b"), quotePOSIX(in("a&b")), `'` + in("a&b") + `'`},
		{"a ~ in a name", in("a~b"), quotePOSIX(in("a~b")), in("a~b")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.posix, posixShell.path(tt.abs), "POSIX")
			assert.Equal(t, tt.power, powerShell.path(tt.abs), "PowerShell")
		})
	}
}

// the home directory changes nothing in what aga suggests
func TestShell_PathIgnoresHome(t *testing.T) {
	home := t.TempDir()
	testenv.SetHome(t, home)
	books := filepath.Join(home, "books")
	for _, sh := range []shell{posixShell, powerShell} {
		shown := sh.path(books)
		assert.NotContains(t, shown, "$HOME")
		assert.False(t, strings.HasPrefix(strings.Trim(shown, "'"), "~"), shown)
		assert.Contains(t, filepath.ToSlash(shown), filepath.ToSlash(books), "the whole path, quoted or not")
	}
}

func TestShell_PathWindowsPaths(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("drive letters are paths only on Windows")
	}
	assert.Equal(t, `C:\Users\Jan\books`, powerShell.path(`C:\Users\Jan\books`))
	assert.Equal(t, "C:/Users/Jan/books", posixShell.path(`C:\Users\Jan\books`), "Git Bash")
	assert.Equal(t, `'C:\Users\Jan Kowalski\books'`, powerShell.path(`C:\Users\Jan Kowalski\books`))
	assert.Equal(t, `'D:\my books'`, powerShell.path(`D:\my books`))
}

func TestWithin(t *testing.T) {
	sep := string(filepath.Separator)
	parent := filepath.Join(sep, "Users", "jan", "OneDrive")
	rel, ok := within(parent, filepath.Join(parent, "books"))
	assert.True(t, ok)
	assert.Equal(t, "books", rel)
	rel, ok = within(parent, parent)
	assert.True(t, ok)
	assert.Equal(t, ".", rel)
	_, ok = within(parent, filepath.Join(sep, "Users", "jan", "OneDriveOld", "books"))
	assert.False(t, ok, "a sibling with the same prefix")
	_, ok = within("", parent)
	assert.False(t, ok, "no parent")
}

func TestShell_Syntax(t *testing.T) {
	assert.Equal(t, "AGA_BOOKS_DIR=/srv/books", posixShell.assign("AGA_BOOKS_DIR", "/srv/books"))
	assert.Equal(t, `$env:AGA_BOOKS_DIR = "C:\books"`, powerShell.assign("AGA_BOOKS_DIR", `C:\books`))
	assert.Equal(t, `$env:AGA_BOOKS_DIR = "$PWD/books"`, powerShell.assign("AGA_BOOKS_DIR", `$PWD/books`), "double quotes, so $PWD expands")
	assert.Equal(t, `$env:AGA_BOOKS_DIR = 'C:\my books'`, powerShell.assign("AGA_BOOKS_DIR", `'C:\my books'`), "a quoted path stays")
	assert.Equal(t, "export AGA_BOOKS_DIR=$PWD/books", posixShell.export("AGA_BOOKS_DIR", "$PWD/books"))
	assert.Equal(t, `$env:AGA_BOOKS_DIR = "$PWD/books"`, powerShell.export("AGA_BOOKS_DIR", `$PWD/books`))

	assert.Equal(t, "mkdir books && cd books", posixShell.then("mkdir books", "cd books"))
	assert.Equal(t, "a && b && c", posixShell.then("a", "b", "c"))
	assert.Equal(t, `mkdir books; cd books`, powerShell.then(`mkdir books`, `cd books`))
	assert.Equal(t, "a; b; c", powerShell.then("a", "b", "c"))

	assert.Equal(t, ` \`, posixShell.continuation())
	assert.Equal(t, " `", powerShell.continuation())
}
