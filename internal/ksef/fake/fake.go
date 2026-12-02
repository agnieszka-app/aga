// Package fake is an in-memory KSeF 2.0 API for tests: it serves the
// endpoints aga uses, checks what aga encrypts with its own key pair, and
// can be told to fail in the ways KSeF does
package fake

import (
	"bytes"
	"cmp"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Server is a fake KSeF; its fields may be set before the first request
type Server struct {
	// URL is the API root to give the client (the server's URL plus /v2)
	URL string
	// NIP and Token are the credentials the fake accepts
	NIP   string
	Token string
	// Certificate, when set, is the KSeF certificate the fake accepts for a
	// login signed with XAdES
	Certificate *x509.Certificate
	// AuthPolls is how many times the authentication status answers "in
	// progress" before it finishes
	AuthPolls int
	// AuthStatus, when not zero, is the final status code of every
	// authentication (450 for a bad token, 460 for a bad certificate, 415 for
	// missing permissions)
	AuthStatus int
	// Now is the fake's clock
	Now time.Time

	// InvoicePolls is how many times an invoice's status answers "processing"
	// before it is final
	InvoicePolls int
	// Reject, when set, is the final status of every invoice sent
	Reject *Status
	// DropSendResponse makes the fake take the next invoice and then drop the
	// connection before answering, as when the answer is lost
	DropSendResponse bool
	// LoseSendRequest makes the fake drop the next invoice before taking it,
	// as when the request never arrives
	LoseSendRequest bool
	// ListDelay is how many times a session's invoice list leaves out an
	// invoice after it was sent
	ListDelay int
	// FailClose and FailUPO make closing a session and fetching an UPO fail
	FailClose bool
	FailUPO   bool
	// MetadataDelay is how many metadata queries leave out the invoices, as
	// when KSeF has not indexed them yet
	MetadataDelay int
	// DownloadsBefore429, when not zero, is how many invoice downloads the
	// fake serves before it answers every further one with HTTP 429
	DownloadsBefore429 int

	key  *rsa.PrivateKey
	cert []byte
	srv  *httptest.Server

	mu         sync.Mutex
	requests   []string
	challenges map[string]int64 // challenge → timestampMs
	auths      map[string]*authOp
	access     map[string]bool
	refresh    map[string]bool
	seq        int
	sessions   map[string]*session
	invoices   []*Invoice
	purchases  []Purchase
	sales      []Sale
	downloads  int
}

// Status is an invoice's status as KSeF reports it
type Status struct {
	Code        int               `json:"code"`
	Description string            `json:"description"`
	Details     []string          `json:"details,omitempty"`
	Extensions  map[string]string `json:"extensions,omitempty"`
}

// Invoice is an invoice the fake received
type Invoice struct {
	Session    string
	Reference  string
	Number     string
	SellerNIP  string
	XML        []byte
	Hash       string // Base64 SHA-256 of the XML
	KSeFNumber string
	Status     Status
	Acquired   time.Time
	polls      int
	listDelay  int
}

type session struct {
	key, iv []byte
	open    bool
}

type authOp struct {
	token    string // authentication token
	method   map[string]any
	polls    int
	status   int
	details  []string
	redeemed bool
}

// the authentication methods the fake reports
var (
	methodToken       = map[string]any{"category": "Token", "code": "token.ksef", "displayName": "Token KSeF"}
	methodCertificate = map[string]any{"category": "XadesSignature", "code": "xades.ksef-certificate", "displayName": "Certyfikat KSeF"}
)

// New starts a fake KSeF that accepts nip and token; it stops with the test
func New(t testing.TB, nip, token string) *Server {
	t.Helper()
	s, err := Start(nip, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// Start starts a fake KSeF that accepts nip and token outside a test, on a
// loopback port, until Close
func Start(nip, token string) (*Server, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("fake KSeF key: %w", err)
	}
	now := time.Date(2026, 10, 31, 9, 0, 0, 0, time.UTC)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "fake KSeF"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.AddDate(1, 0, 0),
	}
	cert, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, fmt.Errorf("fake KSeF certificate: %w", err)
	}
	s := &Server{
		NIP: nip, Token: token, Now: now,
		key: key, cert: cert,
		challenges: map[string]int64{}, auths: map[string]*authOp{},
		access: map[string]bool{}, refresh: map[string]bool{},
		sessions: map[string]*session{},
	}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	s.URL = s.srv.URL + "/v2"
	return s, nil
}

// Close stops the server
func (s *Server) Close() {
	s.srv.Close()
}

// Requests lists "METHOD /path" of every request so far
func (s *Server) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

// Count is how many requests matched "METHOD /path" exactly
func (s *Server) Count(request string) int {
	n := 0
	for _, r := range s.Requests() {
		if r == request {
			n++
		}
	}
	return n
}

// ExpireAccessTokens makes every issued access token invalid, as when they
// run out
func (s *Server) ExpireAccessTokens() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.access = map[string]bool{}
}

// ExpireRefreshTokens makes every issued refresh token invalid, so a client
// has to authenticate again
func (s *Server) ExpireRefreshTokens() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh = map[string]bool{}
}

// Invoices returns the invoices the fake received, in order
func (s *Server) Invoices() []Invoice {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Invoice, len(s.invoices))
	for i, inv := range s.invoices {
		out[i] = *inv
	}
	return out
}

// FinishProcessing ends the processing of every invoice, so its next status is
// final
func (s *Server) FinishProcessing() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, inv := range s.invoices {
		inv.polls = 0
	}
}

// SessionOpen tells whether a session is still open
func (s *Server) SessionOpen(ref string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[ref] != nil && s.sessions[ref].open
}

// CloseSession closes a session as KSeF does after 12 hours
func (s *Server) CloseSession(ref string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ses := s.sessions[ref]; ses != nil {
		ses.open = false
	}
}

// PrivateKey is the key the fake decrypts with, for tests of encryption
func (s *Server) PrivateKey() *rsa.PrivateKey { return s.key }

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/v2")
	s.requests = append(s.requests, r.Method+" "+path)

	switch {
	case r.Method == http.MethodGet && path == "/security/public-key-certificates":
		s.publicKeys(w)
	case r.Method == http.MethodPost && path == "/auth/challenge":
		s.challenge(w)
	case r.Method == http.MethodPost && path == "/auth/ksef-token":
		s.ksefToken(w, r)
	case r.Method == http.MethodPost && path == "/auth/xades-signature":
		s.xadesSignature(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/auth/") && path != "/auth/sessions":
		s.authStatus(w, r, strings.TrimPrefix(path, "/auth/"))
	case r.Method == http.MethodPost && path == "/auth/token/redeem":
		s.redeem(w, r)
	case r.Method == http.MethodPost && path == "/auth/token/refresh":
		s.refreshToken(w, r)
	case strings.HasPrefix(path, "/sessions"):
		if s.authorized(w, r) {
			s.sessionRoute(w, r, path)
		}
	case r.Method == http.MethodPost && path == "/invoices/query/metadata":
		if s.authorized(w, r) {
			s.queryMetadata(w, r)
		}
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/invoices/ksef/"):
		if s.authorized(w, r) {
			s.download(w, strings.TrimPrefix(path, "/invoices/ksef/"))
		}
	case r.Method == http.MethodGet && path == "/auth/sessions":
		// a protected endpoint for tests of authorization
		if s.authorized(w, r) {
			writeJSON(w, http.StatusOK, map[string]any{"items": []any{}})
		}
	default:
		writeError(w, http.StatusNotFound, 21000, "unknown endpoint "+r.Method+" "+path)
	}
}

func (s *Server) publicKeys(w http.ResponseWriter) {
	cert := map[string]any{
		"certificate":   s.cert,
		"certificateId": base64.StdEncoding.EncodeToString([]byte("fake-certificate-1")),
		"publicKeyId":   base64.StdEncoding.EncodeToString(sha256Of(s.cert)),
		"validFrom":     s.Now.Add(-time.Hour),
		"validTo":       s.Now.AddDate(1, 0, 0),
		"usage":         []string{"KsefTokenEncryption", "SymmetricKeyEncryption"},
	}
	writeJSON(w, http.StatusOK, []any{cert})
}

func (s *Server) challenge(w http.ResponseWriter) {
	s.seq++
	ch := fmt.Sprintf("20261031-CR-%024d", s.seq)
	ts := s.Now.UnixMilli() + int64(s.seq)
	s.challenges[ch] = ts
	writeJSON(w, http.StatusOK, map[string]any{
		"challenge": ch, "timestamp": time.UnixMilli(ts).UTC(), "timestampMs": ts, "clientIp": "127.0.0.1",
	})
}

func (s *Server) ksefToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Challenge         string `json:"challenge"`
		ContextIdentifier struct {
			Type  string `json:"type"`
			Value string `json:"value"`
		} `json:"contextIdentifier"`
		EncryptedToken []byte `json:"encryptedToken"`
		PublicKeyID    string `json:"publicKeyId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, 21405, "bad request: "+err.Error())
		return
	}
	ts, ok := s.challenges[req.Challenge]
	if !ok {
		writeError(w, http.StatusBadRequest, 21401, "unknown challenge")
		return
	}
	delete(s.challenges, req.Challenge)

	// like KSeF, the token is checked after the request is accepted: a wrong
	// token shows in the authentication status
	status := 200
	plain, err := rsa.DecryptOAEP(sha256.New(), nil, s.key, req.EncryptedToken, nil)
	switch {
	case err != nil:
		status = 450
	case string(plain) != s.Token+"|"+strconv.FormatInt(ts, 10):
		status = 450
	case req.ContextIdentifier.Type != "Nip" || req.ContextIdentifier.Value != s.NIP:
		status = 415
	}
	s.startAuth(w, &authOp{method: methodToken, status: status})
}

// startAuth answers the start of an authentication whose final status is
// op's, or AuthStatus when set
func (s *Server) startAuth(w http.ResponseWriter, op *authOp) {
	if s.AuthStatus != 0 {
		op.status = s.AuthStatus
	}
	op.polls = s.AuthPolls
	s.seq++
	ref := fmt.Sprintf("20261031-AU-%010d-00", s.seq)
	op.token = "auth-" + ref
	s.auths[ref] = op
	writeJSON(w, http.StatusAccepted, map[string]any{
		"referenceNumber":     ref,
		"authenticationToken": map[string]any{"token": op.token, "validUntil": s.Now.Add(10 * time.Minute)},
	})
}

// signedRequest is the part of a signed login request the fake checks
type signedRequest struct {
	XMLName   xml.Name `xml:"http://ksef.mf.gov.pl/auth/token/2.0 AuthTokenRequest"`
	Challenge string   `xml:"Challenge"`
	NIP       string   `xml:"ContextIdentifier>Nip"`
	Signature *struct {
		Method struct {
			Algorithm string `xml:"Algorithm,attr"`
		} `xml:"SignedInfo>SignatureMethod"`
		Value       string `xml:"SignatureValue"`
		Certificate string `xml:"KeyInfo>X509Data>X509Certificate"`
		CertDigest  string `xml:"Object>QualifyingProperties>SignedProperties>SignedSignatureProperties>SigningCertificate>Cert>CertDigest>DigestValue"`
	} `xml:"http://www.w3.org/2000/09/xmldsig# Signature"`
}

var signedInfoPattern = regexp.MustCompile(`(?s)<ds:SignedInfo>.*?</ds:SignedInfo>`)

// xadesSignature takes a login request signed with XAdES. It checks the
// structure, the challenge, the digest of the certificate and the signature
// value over SignedInfo, which it takes as aga writes it (only declaring
// ds on it); it does not canonicalize, so the digests of the request and of
// the signed properties go unchecked
func (s *Server) xadesSignature(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/xml") {
		writeError(w, http.StatusBadRequest, 21001, "Nieczytelna treść.")
		return
	}
	var req signedRequest
	if err := xml.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, 21401, "Dokument nie jest zgodny ze schemą (xsd).")
		return
	}
	if _, ok := s.challenges[req.Challenge]; !ok {
		writeError(w, http.StatusBadRequest, 21111, "Nieprawidłowe wyzwanie autoryzacyjne.")
		return
	}
	delete(s.challenges, req.Challenge)
	if req.Signature == nil {
		writeError(w, http.StatusBadRequest, 9102, "Brak podpisu.")
		return
	}
	der, err := base64.StdEncoding.DecodeString(req.Signature.Certificate)
	if err != nil {
		writeError(w, http.StatusBadRequest, 21115, "Nieprawidłowy certyfikat.")
		return
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		writeError(w, http.StatusBadRequest, 21115, "Nieprawidłowy certyfikat.")
		return
	}
	value, _ := base64.StdEncoding.DecodeString(req.Signature.Value)
	signed := signedInfoPattern.Find(body)
	signed = bytes.Replace(signed, []byte("<ds:SignedInfo>"), []byte(`<ds:SignedInfo xmlns:ds="http://www.w3.org/2000/09/xmldsig#">`), 1)
	if req.Signature.CertDigest != base64.StdEncoding.EncodeToString(sha256Of(der)) || !verifySignature(cert, req.Signature.Method.Algorithm, signed, value) {
		writeError(w, http.StatusBadRequest, 9105, "Nieprawidłowy podpis.")
		return
	}

	// like KSeF, the certificate and the permissions are checked after the
	// request is accepted: a problem shows in the authentication status
	op := &authOp{method: methodCertificate, status: 200}
	switch {
	case s.Certificate == nil || !bytes.Equal(cert.Raw, s.Certificate.Raw):
		op.status, op.details = 460, []string{"Niepoprawny certyfikat"}
	case s.Now.After(cert.NotAfter):
		op.status, op.details = 460, []string{"Nieważny certyfikat"}
	case req.NIP != s.NIP:
		op.status, op.details = 415, []string{"Brak przypisanych uprawnień"}
	}
	s.startAuth(w, op)
}

// verifySignature checks an XML signature value over signed: RSA PKCS#1
// v1.5, or ECDSA as R || S
func verifySignature(cert *x509.Certificate, method string, signed, value []byte) bool {
	sum := sha256.Sum256(signed)
	switch k := cert.PublicKey.(type) {
	case *rsa.PublicKey:
		return method == "http://www.w3.org/2001/04/xmldsig-more#rsa-sha256" && rsa.VerifyPKCS1v15(k, crypto.SHA256, sum[:], value) == nil
	case *ecdsa.PublicKey:
		size := (k.Curve.Params().BitSize + 7) / 8
		if method != "http://www.w3.org/2001/04/xmldsig-more#ecdsa-sha256" || len(value) != 2*size {
			return false
		}
		return ecdsa.Verify(k, sum[:], new(big.Int).SetBytes(value[:size]), new(big.Int).SetBytes(value[size:]))
	}
	return false
}

func (s *Server) authStatus(w http.ResponseWriter, r *http.Request, ref string) {
	op, ok := s.auths[ref]
	if !ok || bearer(r) != op.token {
		writeError(w, http.StatusUnauthorized, 21301, "not authorized")
		return
	}
	status := map[string]any{"code": op.status, "description": "Uwierzytelnianie zakończone sukcesem"}
	switch {
	case op.polls > 0:
		op.polls--
		status = map[string]any{"code": 100, "description": "Uwierzytelnianie w toku"}
	case op.status == 460:
		status["description"] = "Uwierzytelnianie zakończone niepowodzeniem z powodu błędu certyfikatu"
		status["details"] = op.details
	case op.status != 200:
		status["description"] = "Uwierzytelnianie zakończone niepowodzeniem"
		if len(op.details) > 0 {
			status["details"] = op.details
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"startDate":                s.Now,
		"authenticationMethodInfo": op.method,
		"status":                   status,
	})
}

func (s *Server) redeem(w http.ResponseWriter, r *http.Request) {
	for _, op := range s.auths {
		if bearer(r) != op.token {
			continue
		}
		if op.polls > 0 || op.status != 200 || op.redeemed {
			writeError(w, http.StatusBadRequest, 21304, "tokens cannot be redeemed")
			return
		}
		op.redeemed = true
		writeJSON(w, http.StatusOK, map[string]any{"accessToken": s.newAccess(), "refreshToken": s.newRefresh()})
		return
	}
	writeError(w, http.StatusUnauthorized, 21301, "not authorized")
}

func (s *Server) refreshToken(w http.ResponseWriter, r *http.Request) {
	if !s.refresh[bearer(r)] {
		writeError(w, http.StatusUnauthorized, 21301, "not authorized")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"accessToken": s.newAccess()})
}

func (s *Server) newAccess() map[string]any {
	s.seq++
	t := fmt.Sprintf("access-%d", s.seq)
	s.access[t] = true
	return map[string]any{"token": t, "validUntil": s.Now.Add(15 * time.Minute)}
}

func (s *Server) newRefresh() map[string]any {
	s.seq++
	t := fmt.Sprintf("refresh-%d", s.seq)
	s.refresh[t] = true
	return map[string]any{"token": t, "validUntil": s.Now.AddDate(0, 0, 7)}
}

// authorized checks the access token of a protected endpoint
func (s *Server) authorized(w http.ResponseWriter, r *http.Request) bool {
	if !s.access[bearer(r)] {
		writeError(w, http.StatusUnauthorized, 21301, "not authorized")
		return false
	}
	return true
}

func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

func sha256Of(b []byte) []byte {
	sum := sha256.Sum256(b)
	return sum[:]
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError answers in the KSeF ExceptionResponse format
func writeError(w http.ResponseWriter, status, code int, desc string) {
	writeJSON(w, status, map[string]any{"exception": map[string]any{
		"exceptionDetailList": []any{map[string]any{"exceptionCode": code, "exceptionDescription": desc}},
		"serviceCode":         "fake",
		"timestamp":           time.Now().UTC(),
	}})
}

// sessionRoute serves the online session endpoints
func (s *Server) sessionRoute(w http.ResponseWriter, r *http.Request, path string) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case r.Method == http.MethodPost && path == "/sessions/online":
		s.openSession(w, r)
	case r.Method == http.MethodPost && len(parts) == 4 && parts[1] == "online" && parts[3] == "invoices":
		s.sendInvoice(w, r, parts[2])
	case r.Method == http.MethodPost && len(parts) == 4 && parts[1] == "online" && parts[3] == "close":
		s.closeSession(w, parts[2])
	case r.Method == http.MethodGet && len(parts) == 2:
		s.sessionStatus(w, parts[1])
	case r.Method == http.MethodGet && len(parts) == 3 && parts[2] == "invoices":
		s.listInvoices(w, parts[1])
	case r.Method == http.MethodGet && len(parts) == 4 && parts[2] == "invoices":
		s.invoiceStatus(w, parts[1], parts[3])
	case r.Method == http.MethodGet && len(parts) == 5 && parts[2] == "invoices" && parts[4] == "upo":
		s.upo(w, s.find(parts[1], parts[3]))
	case r.Method == http.MethodGet && len(parts) == 6 && parts[2] == "invoices" && parts[3] == "ksef" && parts[5] == "upo":
		s.upo(w, s.byKSeFNumber(parts[1], parts[4]))
	default:
		writeError(w, http.StatusNotFound, 21000, "unknown endpoint "+r.Method+" "+path)
	}
}

func (s *Server) openSession(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FormCode   map[string]string `json:"formCode"`
		Encryption struct {
			EncryptedSymmetricKey []byte `json:"encryptedSymmetricKey"`
			InitializationVector  []byte `json:"initializationVector"`
		} `json:"encryption"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, 21405, "bad request: "+err.Error())
		return
	}
	if req.FormCode["systemCode"] != "FA (3)" || req.FormCode["schemaVersion"] != "1-0E" || req.FormCode["value"] != "FA" {
		writeError(w, http.StatusBadRequest, 21405, "unsupported form code")
		return
	}
	key, err := rsa.DecryptOAEP(sha256.New(), nil, s.key, req.Encryption.EncryptedSymmetricKey, nil)
	if err != nil || len(key) != 32 || len(req.Encryption.InitializationVector) != 16 {
		writeError(w, http.StatusBadRequest, 21405, "bad encryption")
		return
	}
	s.seq++
	ref := fmt.Sprintf("20261031-SO-%010d-00", s.seq)
	s.sessions[ref] = &session{key: key, iv: req.Encryption.InitializationVector, open: true}
	writeJSON(w, http.StatusCreated, map[string]any{"referenceNumber": ref, "validUntil": s.Now.Add(12 * time.Hour)})
}

func (s *Server) sendInvoice(w http.ResponseWriter, r *http.Request, ref string) {
	ses := s.sessions[ref]
	if ses == nil || !ses.open {
		writeError(w, http.StatusBadRequest, 21180, "session is not open")
		return
	}
	var req struct {
		InvoiceHash             string `json:"invoiceHash"`
		InvoiceSize             int    `json:"invoiceSize"`
		EncryptedInvoiceHash    string `json:"encryptedInvoiceHash"`
		EncryptedInvoiceSize    int    `json:"encryptedInvoiceSize"`
		EncryptedInvoiceContent []byte `json:"encryptedInvoiceContent"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, 21405, "bad request: "+err.Error())
		return
	}
	if s.LoseSendRequest {
		s.LoseSendRequest = false
		panic(http.ErrAbortHandler)
	}
	enc := req.EncryptedInvoiceContent
	if len(enc) != req.EncryptedInvoiceSize || base64.StdEncoding.EncodeToString(sha256Of(enc)) != req.EncryptedInvoiceHash {
		writeError(w, http.StatusBadRequest, 21405, "encrypted invoice hash or size mismatch")
		return
	}
	xml, err := decryptCBC(ses.key, ses.iv, enc)
	if err != nil || len(xml) != req.InvoiceSize || base64.StdEncoding.EncodeToString(sha256Of(xml)) != req.InvoiceHash {
		writeError(w, http.StatusBadRequest, 21405, "invoice hash or size mismatch")
		return
	}
	s.seq++
	inv := &Invoice{
		Session:   ref,
		Reference: fmt.Sprintf("20261031-EE-%010d-00", s.seq),
		Number:    element(xml, "P_2"),
		SellerNIP: element(xml, "NIP"),
		XML:       xml,
		Hash:      req.InvoiceHash,
		polls:     s.InvoicePolls,
		listDelay: s.ListDelay,
	}
	inv.Status = s.finalStatus(inv)
	if orig := s.original(inv); orig != nil {
		inv.Status = Status{Code: 440, Description: "Duplikat faktury", Extensions: map[string]string{
			"originalKsefNumber": orig.KSeFNumber, "originalSessionReferenceNumber": orig.Session,
		}}
		inv.KSeFNumber, inv.Acquired = "", time.Time{}
	}
	s.invoices = append(s.invoices, inv)
	if s.DropSendResponse {
		s.DropSendResponse = false
		panic(http.ErrAbortHandler)
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"referenceNumber": inv.Reference})
}

// finalStatus decides what KSeF will say about a new invoice
func (s *Server) finalStatus(inv *Invoice) Status {
	if s.Reject != nil {
		return *s.Reject
	}
	s.seq++
	inv.KSeFNumber = fmt.Sprintf("%s-%s-%012X-%02X", inv.SellerNIP, s.Now.Format("20060102"), s.seq, s.seq%256)
	inv.Acquired = s.Now.Add(time.Duration(s.seq) * time.Second)
	return Status{Code: 200, Description: "Sukces"}
}

// original is an accepted invoice of the same seller and number, as KSeF's
// duplicate check finds it
func (s *Server) original(inv *Invoice) *Invoice {
	for _, o := range s.invoices {
		if o.Status.Code == 200 && o.SellerNIP == inv.SellerNIP && o.Number == inv.Number {
			return o
		}
	}
	// a sale issued elsewhere has its number too; its session is not known
	for _, sale := range s.sales {
		if inv.SellerNIP == s.NIP && sale.InvoiceNumber == inv.Number {
			return &Invoice{KSeFNumber: sale.KSeFNumber, Number: sale.InvoiceNumber, SellerNIP: s.NIP}
		}
	}
	return nil
}

func (s *Server) find(sessionRef, invoiceRef string) *Invoice {
	for _, inv := range s.invoices {
		if inv.Session == sessionRef && inv.Reference == invoiceRef {
			return inv
		}
	}
	return nil
}

func (s *Server) invoiceStatus(w http.ResponseWriter, sessionRef, invoiceRef string) {
	inv := s.find(sessionRef, invoiceRef)
	if inv == nil {
		writeError(w, http.StatusNotFound, 21170, "invoice not found")
		return
	}
	writeJSON(w, http.StatusOK, s.statusOf(inv))
}

func (s *Server) statusOf(inv *Invoice) map[string]any {
	out := map[string]any{
		"ordinalNumber": 1, "referenceNumber": inv.Reference, "invoiceNumber": inv.Number,
		"invoiceHash": inv.Hash, "invoicingDate": s.Now, "invoicingMode": "Online",
	}
	if inv.polls > 0 {
		inv.polls--
		out["status"] = Status{Code: 150, Description: "Trwa przetwarzanie"}
		return out
	}
	out["status"] = inv.Status
	if inv.KSeFNumber != "" {
		out["ksefNumber"] = inv.KSeFNumber
		out["acquisitionDate"] = inv.Acquired
	}
	return out
}

func (s *Server) listInvoices(w http.ResponseWriter, sessionRef string) {
	list := []any{}
	for _, inv := range s.invoices {
		if inv.Session != sessionRef {
			continue
		}
		if inv.listDelay > 0 {
			inv.listDelay--
			continue
		}
		list = append(list, map[string]any{
			"ordinalNumber": 1, "referenceNumber": inv.Reference, "invoiceNumber": inv.Number,
			"invoiceHash": inv.Hash, "invoicingDate": s.Now, "status": Status{Code: 150, Description: "Trwa przetwarzanie"},
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"invoices": list})
}

func (s *Server) closeSession(w http.ResponseWriter, ref string) {
	ses := s.sessions[ref]
	switch {
	case s.FailClose:
		writeError(w, http.StatusInternalServerError, 0, "close failed")
	case ses == nil || !ses.open:
		writeError(w, http.StatusBadRequest, 21180, "session is not open")
	default:
		ses.open = false
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) sessionStatus(w http.ResponseWriter, ref string) {
	ses := s.sessions[ref]
	if ses == nil {
		writeError(w, http.StatusNotFound, 21170, "session not found")
		return
	}
	code, desc := 100, "Sesja interaktywna otwarta"
	if !ses.open {
		code, desc = 170, "Sesja interaktywna zamknięta"
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": Status{Code: code, Description: desc}, "dateCreated": s.Now, "dateUpdated": s.Now})
}

func (s *Server) byKSeFNumber(sessionRef, number string) *Invoice {
	for _, inv := range s.invoices {
		if inv.Session == sessionRef && inv.KSeFNumber == number {
			return inv
		}
	}
	return nil
}

func (s *Server) upo(w http.ResponseWriter, inv *Invoice) {
	switch {
	case s.FailUPO:
		writeError(w, http.StatusInternalServerError, 0, "upo failed")
	case inv == nil || inv.KSeFNumber == "":
		writeError(w, http.StatusNotFound, 21178, "no UPO for this invoice")
	default:
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<Potwierdzenie><NumerKSeFDokumentu>%s</NumerKSeFDokumentu></Potwierdzenie>\n", inv.KSeFNumber)
	}
}

// element returns the text of the first element named name, enough for the
// numbers aga writes
func element(xml []byte, name string) string {
	open, close := "<"+name+">", "</"+name+">"
	text := string(xml)
	i := strings.Index(text, open)
	if i < 0 {
		return ""
	}
	j := strings.Index(text[i:], close)
	if j < 0 {
		return ""
	}
	return strings.TrimSpace(text[i+len(open) : i+j])
}

func decryptCBC(key, iv, data []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data)%block.BlockSize() != 0 {
		return nil, fmt.Errorf("bad length")
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, data)
	pad := int(out[len(out)-1])
	if pad < 1 || pad > block.BlockSize() {
		return nil, fmt.Errorf("bad padding")
	}
	return out[:len(out)-pad], nil
}

// queryMetadata serves POST /invoices/query/metadata for the seller's own
// invoices (Subject1) and, with Purchases, invoices bought (Subject2)
func (s *Server) queryMetadata(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SubjectType string `json:"subjectType"`
		DateRange   struct {
			DateType string    `json:"dateType"`
			From     time.Time `json:"from"`
			To       time.Time `json:"to"`
		} `json:"dateRange"`
		KSeFNumber    string `json:"ksefNumber"`
		InvoiceNumber string `json:"invoiceNumber"`
		SellerNIP     string `json:"sellerNip"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, 21405, "bad request: "+err.Error())
		return
	}
	if req.DateRange.DateType == "" || req.DateRange.From.IsZero() || req.DateRange.To.Sub(req.DateRange.From) > 100*24*time.Hour {
		writeError(w, http.StatusBadRequest, 21405, "dateRange is required and covers at most 100 days")
		return
	}
	var all []map[string]any
	if s.MetadataDelay > 0 {
		s.MetadataDelay--
	} else {
		for _, m := range s.metadata(req.SubjectType) {
			if (req.KSeFNumber == "" || m["ksefNumber"] == req.KSeFNumber) &&
				(req.InvoiceNumber == "" || m["invoiceNumber"] == req.InvoiceNumber) &&
				(req.SellerNIP == "" || m["seller"].(map[string]any)["nip"] == req.SellerNIP) &&
				inRange(m[dateKey(req.DateRange.DateType)], req.DateRange.From, req.DateRange.To) {
				all = append(all, m)
			}
		}
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("pageOffset"))
	size, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	if size == 0 {
		size = 10
	}
	page := []map[string]any{}
	if start := offset * size; start < len(all) {
		page = all[start:min(start+size, len(all))]
	}
	writeJSON(w, http.StatusOK, map[string]any{"invoices": page, "hasMore": (offset+1)*size < len(all), "isTruncated": false})
}

// Purchase is an invoice another seller issued to the fake's NIP; Invoicing
// is when KSeF accepted it, IssueDate when it is zero. With XML it can be
// downloaded, and its metadata carries its hash
type Purchase struct {
	KSeFNumber, InvoiceNumber, SellerNIP, SellerName, Currency string
	IssueDate, Invoicing                                       time.Time
	Net, VAT, Gross                                            string
	XML                                                        []byte
	// Hash, when set, is the invoiceHash the metadata gives instead of the
	// XML's, as for an XML that changed
	Hash string
}

// Sale is an invoice the fake's NIP issued elsewhere than through the fake
// (in inFakt, say), for queries as the seller (Subject1)
type Sale struct {
	KSeFNumber, InvoiceNumber, BuyerName, BuyerID, Currency string
	IssueDate, Invoicing                                    time.Time
	Net, Gross                                              string
	XML                                                     []byte
	// Hash overrides the hash the metadata gives, to test a mismatch
	Hash string
	// Type is the invoiceType of the metadata: Vat when empty, Kor for a
	// correction
	Type string
	// BuyerIDType is the type of BuyerID in the metadata: VatUe when empty,
	// Nip for a Polish buyer
	BuyerIDType string
}

// AddSale stores an invoice the fake's NIP issued elsewhere
func (s *Server) AddSale(sale Sale) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sales = append(s.sales, sale)
}

// Downloads is how many invoices the fake served
func (s *Server) Downloads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.downloads
}

// hashOf is the Base64 SHA-256 KSeF gives as invoiceHash, empty without XML
func hashOf(xml []byte) string {
	if xml == nil {
		return ""
	}
	sum := sha256.Sum256(xml)
	return base64.StdEncoding.EncodeToString(sum[:])
}

// download serves the XML of an invoice by its KSeF number
func (s *Server) download(w http.ResponseWriter, number string) {
	if s.DownloadsBefore429 > 0 && s.downloads >= s.DownloadsBefore429 {
		writeError(w, http.StatusTooManyRequests, 0, "too many requests")
		return
	}
	var xml []byte
	for _, inv := range s.invoices {
		if inv.KSeFNumber == number && inv.Status.Code == 200 {
			xml = inv.XML
		}
	}
	for _, p := range s.purchases {
		if p.KSeFNumber == number {
			xml = p.XML
		}
	}
	for _, sale := range s.sales {
		if sale.KSeFNumber == number {
			xml = sale.XML
		}
	}
	if xml == nil {
		writeError(w, http.StatusNotFound, 21164, "invoice "+number+" not found")
		return
	}
	s.downloads++
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(xml)
}

// AddPurchase stores an invoice issued to the fake's NIP, for queries as the
// buyer (Subject2)
func (s *Server) AddPurchase(p Purchase) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purchases = append(s.purchases, p)
}

func (s *Server) metadata(subject string) []map[string]any {
	var out []map[string]any
	switch subject {
	case "Subject1":
		for _, inv := range s.invoices {
			if inv.Status.Code != 200 || inv.SellerNIP != s.NIP {
				continue
			}
			// the issue date and type the XML says, as KSeF reads them
			issued := element(inv.XML, "P_1")
			if issued == "" {
				issued = s.Now.Format("2006-01-02")
			}
			out = append(out, map[string]any{
				"ksefNumber": inv.KSeFNumber, "invoiceNumber": inv.Number, "issueDate": issued,
				"invoicingDate": inv.Acquired, "acquisitionDate": inv.Acquired, "permanentStorageDate": inv.Acquired,
				"seller": map[string]any{"nip": inv.SellerNIP}, "buyer": map[string]any{"identifier": map[string]any{"type": "VatUe", "value": "LT123456789"}},
				"netAmount": 0, "grossAmount": 0, "vatAmount": 0, "currency": "EUR", "invoiceType": invoiceType(element(inv.XML, "RodzajFaktury")), "invoiceHash": inv.Hash,
			})
		}
		for _, sale := range s.sales {
			invoicing := sale.Invoicing
			if invoicing.IsZero() {
				invoicing = sale.IssueDate
			}
			out = append(out, map[string]any{
				"ksefNumber": sale.KSeFNumber, "invoiceNumber": sale.InvoiceNumber, "issueDate": sale.IssueDate.Format("2006-01-02"),
				"invoicingDate": invoicing, "acquisitionDate": invoicing, "permanentStorageDate": invoicing,
				"seller":    map[string]any{"nip": s.NIP},
				"buyer":     map[string]any{"identifier": map[string]any{"type": cmp.Or(sale.BuyerIDType, "VatUe"), "value": sale.BuyerID}, "name": sale.BuyerName},
				"netAmount": json.Number(sale.Net), "vatAmount": 0, "grossAmount": json.Number(sale.Gross),
				"currency": sale.Currency, "invoiceType": cmp.Or(sale.Type, "Vat"), "invoiceHash": cmp.Or(sale.Hash, hashOf(sale.XML)),
			})
		}
	case "Subject2":
		for _, p := range s.purchases {
			invoicing := p.Invoicing
			if invoicing.IsZero() {
				invoicing = p.IssueDate
			}
			out = append(out, map[string]any{
				"ksefNumber": p.KSeFNumber, "invoiceNumber": p.InvoiceNumber, "issueDate": p.IssueDate.Format("2006-01-02"),
				"invoicingDate": invoicing, "acquisitionDate": invoicing, "permanentStorageDate": invoicing,
				"seller":    map[string]any{"nip": p.SellerNIP, "name": p.SellerName},
				"buyer":     map[string]any{"identifier": map[string]any{"type": "Nip", "value": s.NIP}, "name": "Buyer"},
				"netAmount": json.Number(p.Net), "vatAmount": json.Number(p.VAT), "grossAmount": json.Number(p.Gross),
				"currency": p.Currency, "invoiceType": "Vat", "invoiceHash": cmp.Or(p.Hash, hashOf(p.XML)),
			})
		}
	}
	return out
}

// invoiceType is the invoiceType of the metadata for an XML's RodzajFaktury
func invoiceType(rodzaj string) string {
	if rodzaj == "KOR" {
		return "Kor"
	}
	return "Vat"
}

func dateKey(dateType string) string {
	switch dateType {
	case "Issue":
		return "issueDate"
	case "PermanentStorage":
		return "permanentStorageDate"
	}
	return "invoicingDate"
}

func inRange(v any, from, to time.Time) bool {
	var t time.Time
	switch d := v.(type) {
	case time.Time:
		t = d
	case string:
		t, _ = time.Parse("2006-01-02", d)
	}
	return !t.Before(from) && !t.After(to)
}
