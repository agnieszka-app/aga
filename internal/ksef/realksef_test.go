//go:build realksef

package ksef

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestRealKSeFReadToken makes, in the KSeF test environment, a token that
// may only read invoices, for cmd's TestRealKSeFReadOnly (docs/BOOKS.md,
// Books next to another program). It logs in
// with a test token that may manage tokens and writes the new one to a file
// it never overwrites:
//
//	AGA_REAL_KSEF_TOKEN_FILE=dev/ksef-test-token AGA_REAL_KSEF_NIP=5253003362 \
//	  AGA_REAL_KSEF_READ_TOKEN_FILE=dev/ksef-test-read-token \
//	  go test -tags realksef -run TestRealKSeFReadToken -v ./internal/ksef
//
// The log names the token's reference number, to revoke it later
// (DELETE /tokens/{referenceNumber}) when it is no longer needed
func TestRealKSeFReadToken(t *testing.T) {
	tokenFile, nip, outFile := os.Getenv("AGA_REAL_KSEF_TOKEN_FILE"), os.Getenv("AGA_REAL_KSEF_NIP"), os.Getenv("AGA_REAL_KSEF_READ_TOKEN_FILE")
	if tokenFile == "" || nip == "" || outFile == "" {
		t.Skip("AGA_REAL_KSEF_TOKEN_FILE, AGA_REAL_KSEF_NIP and AGA_REAL_KSEF_READ_TOKEN_FILE name a KSeF test token, its NIP and the file for the new token")
	}
	fromRoot := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join("..", "..", p) // the tests run in internal/ksef/
	}
	tokenFile, outFile = fromRoot(tokenFile), fromRoot(outFile)
	if _, err := os.Stat(outFile); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%s exists already; it is never overwritten", outFile)
	}
	token, err := os.ReadFile(tokenFile)
	require.NoError(t, err)
	api := NewAPI(EnvTest, TokenAuthenticator{NIP: nip, Token: strings.TrimSpace(string(token))})
	ctx := context.Background()

	var made struct {
		ReferenceNumber string `json:"referenceNumber"`
		Token           string `json:"token"`
	}
	req := map[string]any{
		"permissions": []string{"InvoiceRead"},
		"description": "aga: read-only check " + time.Now().UTC().Format("2006-01-02 15:04"),
	}
	require.NoError(t, api.call(ctx, http.MethodPost, "/tokens", req, &made))
	require.NotEmpty(t, made.Token, "KSeF gave no token")
	require.NoError(t, os.WriteFile(outFile, []byte(made.Token+"\n"), 0o600))
	t.Logf("token %s written to %s", made.ReferenceNumber, outFile)

	// a new token is pending until KSeF activates it
	deadline := time.Now().Add(3 * time.Minute)
	for {
		var st struct {
			Status      string   `json:"status"`
			Permissions []string `json:"requestedPermissions"`
		}
		require.NoError(t, api.call(ctx, http.MethodGet, "/tokens/"+url.PathEscape(made.ReferenceNumber), nil, &st))
		t.Logf("status %s, permissions %v", st.Status, st.Permissions)
		if st.Status == "Active" {
			return
		}
		if st.Status == "Failed" || time.Now().After(deadline) {
			t.Fatalf("the token is %s", st.Status)
		}
		time.Sleep(10 * time.Second)
	}
}
