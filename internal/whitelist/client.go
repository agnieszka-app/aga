// Package whitelist asks the Ministry of Finance's register of VAT payers
// (Wykaz podatników VAT, the "white list") about a NIP and its bank accounts.
//
// What the API answers (Rejestr WL 1.6.2, checked 2026-11-14):
//   - GET /api/search/nip/{nip}?date=YYYY-MM-DD gives result.subject (null
//     when the NIP is not in the register), result.requestId and
//     result.requestDateTime ("14-11-2026 19:38:10")
//   - GET /api/check/nip/{nip}/bank-account/{nrb}?date= gives
//     result.accountAssigned TAK or NIE
//   - errors are HTTP 400 with {"message", "code"}: WL-101 no date, WL-103 a
//     future date, WL-115 an invalid NIP, WL-118 a date before the register's
//     range (about five years back); the daily limits are not documented
//   - wl-test.mf.gov.pl answers with test data only
package whitelist

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/nip"
)

// DefaultBaseURL is the public white-list API
const DefaultBaseURL = "https://wl-api.mf.gov.pl"

// BaseURLEnv overrides the API base URL, for tests against a fake server
const BaseURLEnv = "AGA_WL_URL"

// userAgent names the program only: nothing about the user goes to MF but
// the NIP and account asked about
const userAgent = "aga"

// State is what the register says of a NIP on a day
type State string

// the states of a NIP: the three VAT statuses of the register, and a NIP the
// register does not list
const (
	StateActive        State = "active"         // Czynny
	StateExempt        State = "exempt"         // Zwolniony
	StateNotRegistered State = "not_registered" // Niezarejestrowany
	StateNotFound      State = "not_found"      // no subject
)

// statusVat maps the register's statusVat to a state
var statusVat = map[string]State{
	"Czynny":            StateActive,
	"Zwolniony":         StateExempt,
	"Niezarejestrowany": StateNotRegistered,
}

// ErrLookup marks a lookup the register did not answer: a network error, an
// error response, the daily limit. A caller stores it as not checked, never
// as StateNotFound
var ErrLookup = i18n.NewError("the MF white list did not answer")

// Result is the register's answer about a NIP on a day
type Result struct {
	NIP   string
	State State
	// Name, Address and Accounts are empty for StateNotFound; Address is the
	// seat (residenceAddress), else workingAddress, as one line of text
	Name     string
	Address  string
	Accounts []string
	// RequestID is the register's id of the answer, its proof
	RequestID string
	// ForDate is the day asked about; AskedOn the day the register answered
	ForDate books.Date
	AskedOn books.Date
}

// AccountResult is the register's answer whether an account is a NIP's
type AccountResult struct {
	NIP       string
	Account   string
	Assigned  bool
	RequestID string
	ForDate   books.Date
	AskedOn   books.Date
}

// Client asks the white-list API
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// NewClient returns a client for the white-list API, or the URL in AGA_WL_URL
func NewClient() *Client {
	base := os.Getenv(BaseURLEnv)
	if base == "" {
		base = DefaultBaseURL
	}
	return &Client{BaseURL: strings.TrimRight(base, "/"), HTTP: &http.Client{Timeout: 30 * time.Second}}
}

// search is the JSON of a search by NIP
type search struct {
	Result struct {
		Subject *struct {
			Name             string   `json:"name"`
			NIP              string   `json:"nip"`
			StatusVat        string   `json:"statusVat"`
			ResidenceAddress *string  `json:"residenceAddress"`
			WorkingAddress   *string  `json:"workingAddress"`
			AccountNumbers   []string `json:"accountNumbers"`
		} `json:"subject"`
		RequestID       string `json:"requestId"`
		RequestDateTime string `json:"requestDateTime"`
	} `json:"result"`
}

// check is the JSON of a check of an account
type check struct {
	Result struct {
		AccountAssigned string `json:"accountAssigned"`
		RequestID       string `json:"requestId"`
		RequestDateTime string `json:"requestDateTime"`
	} `json:"result"`
}

// apiError is the JSON of an error response
type apiError struct {
	Message string `json:"message"`
	Code    string `json:"code"`
}

// Search asks what the register says of a NIP on date. The NIP is checked
// before any call; a lookup that fails wraps ErrLookup
func (c *Client) Search(ctx context.Context, taxID string, date books.Date) (Result, error) {
	n, err := nip.Validate(taxID)
	if err != nil {
		return Result{}, err
	}
	var parsed search
	if err := c.get(ctx, fmt.Sprintf("/api/search/nip/%s?date=%s", n, date), n, &parsed); err != nil {
		return Result{}, err
	}
	r := parsed.Result
	asked, err := askedOn(r.RequestDateTime)
	if err != nil || r.RequestID == "" {
		return Result{}, lookupError(n, i18n.M("an answer without its request id or time"))
	}
	out := Result{NIP: n, State: StateNotFound, RequestID: r.RequestID, ForDate: date, AskedOn: asked}
	if s := r.Subject; s != nil {
		state, ok := statusVat[s.StatusVat]
		if !ok {
			return Result{}, lookupError(n, i18n.M("an unknown VAT status %q", s.StatusVat))
		}
		out.State, out.Name, out.Accounts = state, strings.TrimSpace(s.Name), s.AccountNumbers
		out.Address = firstText(s.ResidenceAddress, s.WorkingAddress)
	}
	return out, nil
}

// nrbPattern is a Polish account number (NRB): 26 digits
var nrbPattern = regexp.MustCompile(`^[0-9]{26}$`)

// CheckAccount asks whether account is on the NIP's entry on date; account
// is an NRB, with or without spaces and the PL prefix
func (c *Client) CheckAccount(ctx context.Context, taxID, account string, date books.Date) (AccountResult, error) {
	n, err := nip.Validate(taxID)
	if err != nil {
		return AccountResult{}, err
	}
	nrb := strings.TrimPrefix(strings.ToUpper(strings.ReplaceAll(account, " ", "")), "PL")
	if !nrbPattern.MatchString(nrb) {
		return AccountResult{}, i18n.Errorf("%s is not a Polish account number (26 digits): the white list lists only those", account)
	}
	var parsed check
	if err := c.get(ctx, fmt.Sprintf("/api/check/nip/%s/bank-account/%s?date=%s", n, nrb, date), n, &parsed); err != nil {
		return AccountResult{}, err
	}
	r := parsed.Result
	asked, err := askedOn(r.RequestDateTime)
	if err != nil || r.RequestID == "" {
		return AccountResult{}, lookupError(n, i18n.M("an answer without its request id or time"))
	}
	out := AccountResult{NIP: n, Account: nrb, RequestID: r.RequestID, ForDate: date, AskedOn: asked}
	switch r.AccountAssigned {
	case "TAK":
		out.Assigned = true
	case "NIE":
	default:
		return AccountResult{}, lookupError(n, i18n.M("an unknown answer %q about the account", r.AccountAssigned))
	}
	return out, nil
}

// get fetches path into into; every failure wraps ErrLookup
func (c *Client) get(ctx context.Context, path, n string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return lookupError(n, i18n.Text(err.Error()))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return lookupError(n, i18n.Text(err.Error()))
	}
	if resp.StatusCode != http.StatusOK {
		var e apiError
		if json.Unmarshal(body, &e) == nil && e.Code != "" {
			// the register's own code and Polish message, verbatim
			return lookupError(n, i18n.Text(fmt.Sprintf("%s %s (%s)", e.Code, strings.TrimSpace(e.Message), resp.Status)))
		}
		return lookupError(n, i18n.Text(resp.Status))
	}
	if err := json.Unmarshal(body, into); err != nil {
		return lookupError(n, i18n.M("an answer that is not JSON: %v", err))
	}
	return nil
}

// lookupError is a failed lookup of n, for why
func lookupError(n string, why i18n.Msg) error {
	return i18n.Wrap(ErrLookup, "the MF white list did not answer about NIP %s: %s", n, why)
}

// askedOn reads the day of the register's requestDateTime
func askedOn(s string) (books.Date, error) {
	t, err := time.Parse("02-01-2006 15:04:05", s)
	if err != nil {
		return books.Date{}, err
	}
	return books.NewDate(t.Year(), t.Month(), t.Day()), nil
}

// firstText is the first of the texts that is not empty
func firstText(texts ...*string) string {
	for _, t := range texts {
		if t != nil && strings.TrimSpace(*t) != "" {
			return strings.TrimSpace(*t)
		}
	}
	return ""
}
