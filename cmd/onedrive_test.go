package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// noOneDrive clears the OneDrive variables for the test, as on macOS and Linux
func noOneDrive(t *testing.T) {
	t.Helper()
	for _, name := range oneDriveVars {
		t.Setenv(name, "")
	}
}

func TestOneDriveFolder(t *testing.T) {
	root := t.TempDir()
	oneDrive := filepath.Join(root, "OneDrive")
	inside := filepath.Join(oneDrive, "Documents", "books")
	for _, name := range oneDriveVars {
		t.Run(name, func(t *testing.T) {
			noOneDrive(t)
			t.Setenv(name, oneDrive)
			folder, ok := oneDriveFolder(inside)
			assert.True(t, ok)
			assert.Equal(t, oneDrive, folder)
			_, ok = oneDriveFolder(oneDrive)
			assert.True(t, ok, "the OneDrive folder itself")
			_, ok = oneDriveFolder(filepath.Join(root, "books"))
			assert.False(t, ok, "next to OneDrive")
			_, ok = oneDriveFolder(filepath.Join(root, "OneDriveX", "books"))
			assert.False(t, ok, "a folder whose name only starts the same")
		})
	}
	noOneDrive(t)
	_, ok := oneDriveFolder(inside)
	assert.False(t, ok, "no OneDrive")
}

func TestNext_BooksInOneDrive(t *testing.T) {
	noOneDrive(t)
	r := newTestBooks(t)
	assert.NotContains(t, runNext(t), "inside OneDrive")

	t.Setenv("OneDrive", filepath.Dir(r.Dir()))
	out := runNext(t)
	assert.Contains(t, out, "Books: "+r.Dir()+" (AGA_BOOKS_DIR)\nWarning: "+r.Dir()+" is inside OneDrive ("+filepath.Dir(r.Dir())+
		"), which syncs .git and can lock its files or make conflicting copies: keep the books in a directory outside OneDrive\n")
}

// before the books exist, the step that creates them says so
func TestNext_NoBooksInOneDrive(t *testing.T) {
	noOneDrive(t)
	oneDrive := t.TempDir()
	t.Setenv("OneDrive", oneDrive)
	missing := filepath.Join(oneDrive, "Documents", "books")
	t.Setenv(booksDirEnv, missing)
	out := runNext(t)
	assert.Contains(t, out, "   the books directory "+missing+" (AGA_BOOKS_DIR) does not exist yet: books init creates it with the books\n"+
		"   "+missing+" is inside OneDrive ("+oneDrive+"), which syncs .git")

	empty := filepath.Join(oneDrive, "empty")
	require.NoError(t, os.Mkdir(empty, 0o700))
	t.Setenv(booksDirEnv, empty)
	assert.Contains(t, runNext(t), "   "+empty+" is inside OneDrive")

	other := filepath.Join(oneDrive, "other")
	require.NoError(t, os.Mkdir(other, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(other, "notes.txt"), nil, 0o600))
	t.Setenv(booksDirEnv, other)
	assert.NotContains(t, runNext(t), "inside OneDrive", "the books go elsewhere anyway")
}

func TestBooksInit_InOneDrive(t *testing.T) {
	noOneDrive(t)
	oneDrive := t.TempDir()
	t.Setenv("OneDrive", oneDrive)
	t.Setenv(booksDirEnv, filepath.Join(oneDrive, "books"))
	out, err := runBooksInit(t)
	require.NoError(t, err)
	assert.Contains(t, out, "Warning: "+absPath(filepath.Join(oneDrive, "books"))+" is inside OneDrive", "created, with the warning")
}
