# aga Testing Documentation

This document describes the testing strategy and test coverage for the aga accounting tool.

## Test Structure

```
e2e_test.go                      # end-to-end: runs the built binary (package main)
e2e_next_test.go                 # aga next walkthroughs: full next output, then the suggested command
cmd/*_test.go                    # each command's parse/run against test books or the fake KSeF,
                                 #   the books lookup, language selection, translated help
internal/types/*_test.go         # calendar dates and AGA_TODAY
internal/cli/*_test.go           # writer-based output helpers
internal/nip/*_test.go           # NIP checksum and normalisation
internal/i18n/*_test.go          # catalogs complete and used, untranslated output, plural forms
internal/credentials/*_test.go   # file credential store; keychain entries, split ones too, against go-keyring's mock
internal/textfile/*_test.go      # UTF-8 byte order mark dropped, UTF-16 refused
internal/fa3/*_test.go           # FA(3): draft checks, goldens in testdata/ (correction-*.xml for KOR; an anonymized inFakt
                                 #   invoice in testdata/real/), xmllint against the vendored schema with
                                 #   invalid fixtures, strict and lenient readers, QR code, client copy
internal/ksef/*_test.go          # KSeF 2.0 client against internal/ksef/fake: auth, encryption,
                                 #   sending, resume after lost answers and failed saves, 440, queries;
                                 #   certificate and key files, the XAdES login request (an RSA golden in
                                 #   testdata/xades/, its digests recomputed with xmllint --exc-c14n)
internal/books/*_test.go         # books rules, replay, corrections; golden scenarios in testdata/
internal/books/repo/*_test.go    # books git repo in temp dirs (isolated git config): refs read as git
                                 #   reads them, every identity case, the history and its changes
internal/books/nbp/*_test.go     # NBP client against httptest
```

Golden books scenarios: `go test ./internal/books -run TestGolden -update` regenerates
`internal/books/testdata/*/expected` (review the diff before committing). The same `-update`
regenerates the FA(3) goldens (`go test ./internal/fa3 -run 'TestBuildGolden|TestBuildCorrectionGolden' -update`),
the printed copies (`go test ./internal/fa3 -run TestRenderHTML -update`), the
client copy views (`go test ./cmd -run TestFaView -update`) and the signed KSeF login request
(`go test ./internal/ksef -run TestSignAuthRequestGolden -update`). The certificates and keys in
`internal/ksef/testdata/xades/` were made once with openssl (password `test-password`; valid
until 2036).

Tests that need `xmllint`, `python3` or `git` skip without them. The fake KSeF
(`internal/ksef/fake`) runs in the test process; e2e tests point the binary at it with
`AGA_KSEF_URL`.

## Running

```bash
make test                          # go test ./...
go test ./...                      # everything, e2e included (builds the binary first)
go test ./cmd -run TestNext        # one package, some tests
go test -v -run TestE2E .          # e2e only; see E2E_TESTING.md
go test -cover ./internal/books
```

## Isolation

- `cmd` tests run with the home at a throwaway directory and without the developer's
  `AGA_LANG` and `AGA_BOOKS_DIR` (`TestMain` in `cmd/helpers_test.go`); `newTestBooks`
  creates books in a temp directory and points `AGA_BOOKS_DIR` at them. A test that needs a
  home of its own calls `testenv.SetHome`, which sets `HOME` and, for Windows, `USERPROFILE`
  (what `os.UserHomeDir` reads there) and `HOMEDRIVE`/`HOMEPATH` (Windows PowerShell 5.1's
  `$HOME`); never `t.Setenv("HOME", …)` alone.
- The commands aga suggests are in POSIX syntax in `cmd` tests on every system (`TestMain`
  pins `userShell`); tests of the PowerShell syntax call `setShell(t, powerShell)`.
- KSeF credentials are files in the test books' `.credentials/`, never the keychain: `TestMain`
  of `cmd` and of the e2e tests sets `AGA_INSECURE_STORAGE=true`; a test of the keychain path
  uses `keyring.MockInit()`. Tests set KSeF up the way `ksef config` does: a
  `ksef` block committed in the test books and the token saved under its id (`storeKSeF`,
  `setKSeFCredentials`, `withFakeKSeF`, which makes test books when there are none), so the
  environment has one source, `config.json`.
- git runs without the developer's config, signing or hooks (`GIT_CONFIG_GLOBAL=/dev/null`).
- git has an identity of the tests' own: `TestMain` of `cmd` and of the e2e tests exports
  `GIT_AUTHOR_NAME`, `GIT_AUTHOR_EMAIL`, `GIT_COMMITTER_NAME` and `GIT_COMMITTER_EMAIL`
  ("aga test <test@example.com>"), so commits skip the identity lookup as a user's do when the
  four are set; `internal/books/repo` exports none and tests every identity case
  (`TestCommitIdentity`).
- The KSeF and NBP APIs are fakes started by the tests (`internal/ksef/fake`, `httptest`).

## Git calls

Starting git is most of the suite's time, so `TestGitCalls` (`cmd/git_calls_test.go`) holds
how many git processes a few commands start, with the tests' identity: `books pay` 3 (status,
add, commit), `period close` 4 (and the tag), `aga revert` 2 (the history and the changes
above the stop), the `invoice book` walk of two purchases answered `y` 9. When it fails, find
the new call: `repo.GitCalls()` read before and after a part of the command narrows it down,
and a wrapper named `git` first on `PATH` that appends its arguments to a file and runs the
real git lists every call of a test or a walkthrough. Read what the call asks from what the
command already has (the refs, the history it read), or raise the count when the call is
needed.

## On Windows

`.github/workflows/test.yml` runs `go vet ./...` for Linux, macOS and Windows, `go test ./...`
and govulncheck. With the repository variable `FULL_CI` set to `true` it runs on every push to
main and on a `v*` tag, on Linux, macOS and Windows; without it, by hand on ubuntu-24.04-arm
only, and the suite on Windows runs in a Windows VM before a release, with
`go test -timeout 40m ./...` as CI runs it: `cmd` alone takes about 15 minutes in an ARM64 VM,
past `go test`'s default 10, and the step took 29 minutes on GitHub's Windows runner. The repository's `.gitattributes` checks every text file out with LF, so the goldens compare byte for byte under Git for Windows too. On Windows the e2e
suite builds `aga.exe` and sets `MSYSTEM`, so aga suggests POSIX syntax as it does in Git
Bash; the POSIX walkthroughs and the unix permission test skip there. Locally,
`GOOS=windows go vet ./...` type-checks everything, tests included, for Windows.

## What's NOT Tested

- The KSeF 2.0 client against the real KSeF: the tests use a fake, and a send is checked by
  hand on the KSeF test environment (`api-test`: log in with a token or a certificate, send an
  invoice, fetch its UPO), and again on `demo` before the first production invoice; the fake
  checks the XAdES signature value but not its canonicalization, which the xmllint test and the
  KSeF test environment cover
- The NBP API itself (only a fake with its response format)

## Contributing Tests

- Unit-test `parse` and `run` of a command with options built by `parseOpts`, and assert on
  separate `out` / `errOut` buffers.
- Add an e2e case for new user-facing behaviour; for `aga next`, a walkthrough step whose
  expected output is pasted from a real run, never generated.
- Every new message needs a pl catalog entry; `go test ./internal/i18n` lists the missing and
  unused ones.
