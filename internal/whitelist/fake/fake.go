// Package fake is an in-memory MF white list for tests: it answers the
// search by NIP and the check of an account as the register does, refuses
// what the register refuses, and can be told to fail
package fake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/nip"
)

// statuses of the register, as statusVat spells them
const (
	Active        = "Czynny"
	Exempt        = "Zwolniony"
	NotRegistered = "Niezarejestrowany"
)

// Entry is a NIP's entry in the register
type Entry struct {
	Name             string
	Status           string
	ResidenceAddress string
	WorkingAddress   string
	Accounts         []string
}

// Asked is one request the fake answered or refused
type Asked struct {
	Kind string // "search" or "check"
	NIP  string
	Date string
	// Account is the account of a check
	Account string
}

// Server is a fake white list; its fields may be set before the first
// request, or with its methods afterwards
type Server struct {
	// URL is the base URL to give the client (AGA_WL_URL)
	URL string
	// Today is the fake's clock: a later date is refused as the register
	// refuses a future one
	Today time.Time

	mu      sync.Mutex
	entries map[string]Entry
	fail    *failure
	asked   []Asked
	seq     int
	srv     *httptest.Server
}

type failure struct {
	status        int
	code, message string
}

// New starts a fake white list that stops with the test
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{Today: time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC), entries: map[string]Entry{}}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	s.URL = s.srv.URL
	t.Cleanup(s.srv.Close)
	return s
}

// Add puts a NIP's entry into the register
func (s *Server) Add(taxID string, e Entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[taxID] = e
}

// Fail makes every later request fail with status and the register's error
// JSON; status 0 makes it answer again
func (s *Server) Fail(status int, code, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if status == 0 {
		s.fail = nil
		return
	}
	s.fail = &failure{status, code, message}
}

// Limit makes every later request fail as over a daily limit. The real
// register's limit response is not documented; any refusal is a failed
// lookup to aga, so only the status matters
func (s *Server) Limit() { s.Fail(http.StatusTooManyRequests, "LIMIT", "limit reached (fake)") }

// Asked returns the requests made so far
func (s *Server) Asked() []Asked {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.asked)
}

var (
	searchPath = regexp.MustCompile(`^/api/search/nip/([^/]+)$`)
	checkPath  = regexp.MustCompile(`^/api/check/nip/([^/]+)/bank-account/([^/]+)$`)
)

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	date := r.URL.Query().Get("date")
	var taxID, account, kind string
	if m := searchPath.FindStringSubmatch(r.URL.Path); m != nil {
		kind, taxID = "search", m[1]
	} else if m := checkPath.FindStringSubmatch(r.URL.Path); m != nil {
		kind, taxID, account = "check", m[1], m[2]
	} else {
		http.NotFound(w, r)
		return
	}
	s.asked = append(s.asked, Asked{Kind: kind, NIP: taxID, Date: date, Account: account})

	if s.fail != nil {
		writeError(w, s.fail.status, s.fail.code, s.fail.message)
		return
	}
	if date == "" {
		writeError(w, http.StatusBadRequest, "WL-101", "Pole 'data' nie może być puste.")
		return
	}
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		// the register's code for a malformed date is not known; aga
		// always sends YYYY-MM-DD
		writeError(w, http.StatusBadRequest, "FAKE", "bad date (fake)")
		return
	}
	if day.After(s.Today) {
		writeError(w, http.StatusBadRequest, "WL-103", "Data nie może być datą przyszłą.")
		return
	}
	if _, err := nip.Validate(taxID); err != nil || len(taxID) != 10 {
		writeError(w, http.StatusBadRequest, "WL-115", "Nieprawidłowy NIP.")
		return
	}
	s.seq++
	meta := map[string]any{
		"requestId":       fmt.Sprintf("fake-%04d", s.seq),
		"requestDateTime": s.Today.Format("02-01-2006 15:04:05"),
	}
	entry, listed := s.entries[taxID]
	if kind == "check" {
		meta["accountAssigned"] = "NIE"
		if listed && entry.Status == Active && slices.Contains(entry.Accounts, account) {
			meta["accountAssigned"] = "TAK"
		}
		writeJSON(w, map[string]any{"result": meta})
		return
	}
	meta["subject"] = nil
	if listed {
		accounts := entry.Accounts
		if accounts == nil {
			accounts = []string{}
		}
		meta["subject"] = map[string]any{
			"name":             entry.Name,
			"nip":              taxID,
			"statusVat":        entry.Status,
			"residenceAddress": nullable(entry.ResidenceAddress),
			"workingAddress":   nullable(entry.WorkingAddress),
			"accountNumbers":   accounts,
		}
	}
	writeJSON(w, map[string]any{"result": meta})
}

func nullable(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": message, "code": code})
}
