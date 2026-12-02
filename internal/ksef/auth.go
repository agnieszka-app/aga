package ksef

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// Authenticator obtains access tokens for an API: TokenAuthenticator with a
// KSeF token, CertificateAuthenticator with a KSeF certificate
type Authenticator interface {
	Authenticate(ctx context.Context, api *API) (Tokens, error)
}

// TokenAuthenticator authenticates with a KSeF token in the context of a NIP
type TokenAuthenticator struct {
	NIP   string
	Token string
}

// authLimit is how long aga waits for KSeF to finish an authentication
const authLimit = 2 * time.Minute

// status codes of an authentication operation
const (
	authInProgress = 100
	authSucceeded  = 200
)

type rsaKey struct {
	key *rsa.PublicKey
	id  string
}

type statusInfo struct {
	Code        int      `json:"code"`
	Description string   `json:"description"`
	Details     []string `json:"details"`
}

func (s statusInfo) text() string {
	if len(s.Details) == 0 {
		return strconv.Itoa(s.Code) + " " + s.Description
	}
	return strconv.Itoa(s.Code) + " " + s.Description + ": " + strings.Join(s.Details, "; ")
}

// Authenticate runs the KSeF token flow: challenge, the token and the
// challenge's timestamp encrypted with the MF key, waiting for KSeF to check
// them, then redeeming the access and refresh tokens
func (t TokenAuthenticator) Authenticate(ctx context.Context, api *API) (Tokens, error) {
	key, err := api.publicKey(ctx, UsageTokenEncryption)
	if err != nil {
		return Tokens{}, err
	}

	challenge, err := api.challenge(ctx)
	if err != nil {
		return Tokens{}, err
	}

	encrypted, err := encryptRSA(key.key, []byte(t.Token+"|"+strconv.FormatInt(challenge.TimestampMs, 10)))
	if err != nil {
		return Tokens{}, err
	}
	req := map[string]any{
		"challenge":         challenge.Challenge,
		"contextIdentifier": map[string]string{"type": "Nip", "value": t.NIP},
		"encryptedToken":    base64.StdEncoding.EncodeToString(encrypted),
		"publicKeyId":       key.id,
	}
	var init authInit
	if err := api.do(ctx, http.MethodPost, "/auth/ksef-token", "", req, &init); err != nil {
		return Tokens{}, err
	}
	return api.finishAuthentication(ctx, init, func(status statusInfo) error {
		return i18n.NewError("KSeF refused the authentication: %s (check the token and its permissions for the books' NIP; aga ksef config stores another)", status.text())
	})
}

// authChallenge is the challenge every authentication starts with
type authChallenge struct {
	Challenge   string `json:"challenge"`
	TimestampMs int64  `json:"timestampMs"`
}

func (a *API) challenge(ctx context.Context) (authChallenge, error) {
	var challenge authChallenge
	err := a.do(ctx, http.MethodPost, "/auth/challenge", "", nil, &challenge)
	return challenge, err
}

// authInit is KSeF's answer to the start of an authentication
type authInit struct {
	ReferenceNumber     string    `json:"referenceNumber"`
	AuthenticationToken TokenInfo `json:"authenticationToken"`
}

// finishAuthentication waits for KSeF to check an authentication, then
// redeems the access and refresh tokens; refused is the error of a final
// status other than success
func (a *API) finishAuthentication(ctx context.Context, init authInit, refused func(statusInfo) error) (Tokens, error) {
	var status statusInfo
	err := a.poll(ctx, authLimit, func() (bool, error) {
		var resp struct {
			Status statusInfo `json:"status"`
		}
		if err := a.do(ctx, http.MethodGet, "/auth/"+init.ReferenceNumber, init.AuthenticationToken.Token, nil, &resp); err != nil {
			return false, err
		}
		status = resp.Status
		return status.Code != authInProgress, nil
	})
	if errors.Is(err, errPollTimeout) {
		return Tokens{}, i18n.NewError("KSeF did not finish the authentication within %s; try again later", authLimit)
	}
	if err != nil {
		return Tokens{}, err
	}
	if status.Code != authSucceeded {
		return Tokens{}, refused(status)
	}

	var tokens Tokens
	if err := a.do(ctx, http.MethodPost, "/auth/token/redeem", init.AuthenticationToken.Token, nil, &tokens); err != nil {
		return Tokens{}, err
	}
	return tokens, nil
}
