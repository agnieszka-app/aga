package ksef

import (
	"context"
	"crypto/rand"
	"net/http"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// CertificateAuthenticator authenticates with a KSeF certificate in the
// context of a NIP, signing the login request with XAdES
type CertificateAuthenticator struct {
	NIP         string
	Certificate *Certificate
}

// Authenticate runs the KSeF certificate flow: challenge, the login request
// signed with the certificate, waiting for KSeF to check the signature and
// the certificate (this may take a while), then redeeming the access and
// refresh tokens
func (c CertificateAuthenticator) Authenticate(ctx context.Context, api *API) (Tokens, error) {
	now := api.Now()
	if c.Certificate.Expired(now) {
		return Tokens{}, i18n.NewError("the KSeF certificate expired on %s; request a new one in KSeF and store it with aga ksef config", c.Certificate.Cert.NotAfter.Format(time.DateOnly))
	}

	challenge, err := api.challenge(ctx)
	if err != nil {
		return Tokens{}, err
	}
	signed, err := signAuthRequest(c.Certificate, challenge.Challenge, c.NIP, now, rand.Reader)
	if err != nil {
		return Tokens{}, err
	}
	var init authInit
	if err := api.doXML(ctx, http.MethodPost, "/auth/xades-signature", signed, &init); err != nil {
		return Tokens{}, err
	}
	return api.finishAuthentication(ctx, init, func(status statusInfo) error {
		return i18n.NewError("KSeF refused the authentication: %s (check the certificate, its owner's permissions for NIP %s and aga ksef config)", status.text(), c.NIP)
	})
}
