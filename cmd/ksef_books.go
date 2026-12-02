package cmd

import (
	"errors"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/types"
)

// booksKSeF is how the books in r log in to KSeF: the credentials stored
// under the id in their config.json, in their environment, for their NIP
func booksKSeF(r *repo.Repo) (*types.KSeFCredentials, error) {
	c, err := books.LoadConfig(r.FS())
	if err != nil {
		return nil, err
	}
	nip, err := booksNIP(r)
	if err != nil {
		return nil, err
	}
	return ksefCredentials(r, c, nip)
}

// ksefReadOnly reports whether the books in r only read KSeF; a config that
// does not load reads as not, its error left to the command that needs it
func ksefReadOnly(r *repo.Repo) bool {
	c, err := books.LoadConfig(r.FS())
	return err == nil && c.KSeFReadOnly()
}

// trialBooks reports whether the books in r are trial books: their
// config.json names the KSeF test or demo environment, whose invoices are no
// legal invoices
func trialBooks(r *repo.Repo) (bool, error) {
	c, err := books.LoadConfig(r.FS())
	if err != nil {
		return false, err
	}
	return c.KSeFEnvironment() != books.KSeFProd, nil
}

// notTrialBooksError refuses a document of the KSeF environment env in books
// on production
func notTrialBooksError(what string, env string) error {
	return i18n.Errorf("%s, but these books use KSeF prod: an invoice from the KSeF %s environment is no legal invoice (if these are trial books: aga ksef config --env %s)", what, env, env)
}

// ksefCredentials are the credentials config c of the books in r names, with
// the books' environment and NIP, which may be empty for books without
// settings; ksef.ErrNoCredentials says how to store some
func ksefCredentials(r *repo.Repo, c books.Config, nip string) (*types.KSeFCredentials, error) {
	id := ""
	if c.KSeF != nil {
		id = c.KSeF.Credentials
	}
	creds, err := ksef.LoadCredentials(r.Dir(), id)
	if errors.Is(err, ksef.ErrNoCredentials) {
		return nil, i18n.Wrap(err, "no KSeF credentials for the books in %s: run aga ksef config --token <token> there", r.Dir())
	}
	if err != nil {
		return nil, err
	}
	creds.Environment = c.KSeFEnvironment()
	creds.NIP = nip
	return creds, nil
}
