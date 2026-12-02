package cmd

import (
	"context"
	"errors"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
)

// outputOutsideBooks refuses a file aga would write for you inside the books
// directory: an untracked file there would stop every books command
func outputOutsideBooks(r *repo.Repo, path string) error {
	_, inside, err := r.Inside(path)
	if err != nil {
		return err
	}
	if inside {
		return i18n.Errorf("%s is inside the books (%s): write it elsewhere, it is not part of the books", path, r.Dir())
	}
	return nil
}

// inputOutsideBooks refuses a file you give aga that lies inside the books
// directory and that git does not track: put there by hand, it stops every
// books command. aga's own files there, such as the XML of a sale under
// documents/, are read as they are; "-" is standard input
func inputOutsideBooks(ctx context.Context, r *repo.Repo, path string) error {
	if path == "" || path == "-" {
		return nil
	}
	rel, inside, err := r.Inside(path)
	if err != nil || !inside {
		return err
	}
	entries, err := r.StatusEntries(ctx)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Path == rel && e.Untracked() {
			return i18n.Errorf("%s is inside the books (%s): aga keeps only what it writes there, so move it out and pass its new path", path, r.Dir())
		}
	}
	return nil
}

// agaPlaces are the directories and files aga writes in the books; an
// untracked path anywhere else was put there by hand
var agaPlaces = []string{
	books.InputsDir + "/", books.DerivedDir + "/", books.PeriodsDir + "/", books.DocumentsDir + "/",
	invoices.Dir + "/", books.JPKDir + "/", books.ZUSDir + "/", repo.CredentialsDir + "/",
	books.ConfigFile, ".gitattributes", ".gitignore",
}

// strayPaths are the untracked paths, relative to the books, that lie outside
// aga's places
func strayPaths(untracked []string) []string {
	var strays []string
	for _, p := range untracked {
		ours := false
		for _, place := range agaPlaces {
			if p == place || strings.HasSuffix(place, "/") && strings.HasPrefix(p, place) {
				ours = true
				break
			}
		}
		if !ours {
			strays = append(strays, p)
		}
	}
	return strays
}

// strayText says that strays are not part of the books and what to do with
// them
func strayText(strays []string) string {
	if len(strays) == 1 {
		return i18n.Sprintf("%s is not part of the books: aga commits only what it writes there, so move it out of the books, and if aga needs it, pass its new path", strays[0])
	}
	return i18n.Sprintf("%s are not part of the books: aga commits only what it writes there, so move them out of the books, and if aga needs them, pass their new paths", strings.Join(strays, ", "))
}

// strayHint explains the untracked files of a DirtyError that are not aga's;
// "" when it names none
func strayHint(err error) string {
	var dirty *repo.DirtyError
	if !errors.As(err, &dirty) {
		return ""
	}
	strays := strayPaths(dirty.Untracked)
	if len(strays) == 0 {
		return ""
	}
	return strayText(strays)
}
