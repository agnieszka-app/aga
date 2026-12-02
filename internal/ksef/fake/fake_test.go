package fake

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestStartServesAndClose(t *testing.T) {
	s, err := Start("5555555555", "token")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(s.URL, "http://127.0.0.1:") || !strings.HasSuffix(s.URL, "/v2") {
		t.Fatalf("URL = %q, want a loopback API root ending in /v2", s.URL)
	}

	resp, err := http.Get(s.URL + "/security/public-key-certificates")
	if err != nil {
		t.Fatal(err)
	}
	var certs []map[string]any
	err = json.NewDecoder(resp.Body).Decode(&certs)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || len(certs) != 1 {
		t.Fatalf("public keys: status %d, %d certificates, err %v", resp.StatusCode, len(certs), err)
	}

	resp, err = http.Post(s.URL+"/auth/challenge", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	var challenge map[string]any
	err = json.NewDecoder(resp.Body).Decode(&challenge)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || challenge["challenge"] == nil {
		t.Fatalf("challenge: status %d, body %v, err %v", resp.StatusCode, challenge, err)
	}
	if got := s.Requests(); len(got) != 2 || got[1] != "POST /auth/challenge" {
		t.Fatalf("requests = %v", got)
	}

	s.Close()
	if resp, err := http.Get(s.URL + "/security/public-key-certificates"); err == nil {
		resp.Body.Close()
		t.Fatal("the server still answers after Close")
	}
}

func TestNewClosesWithTheTest(t *testing.T) {
	var url string
	t.Run("server", func(t *testing.T) {
		url = New(t, "5555555555", "token").URL
		resp, err := http.Get(url + "/security/public-key-certificates")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	})
	if resp, err := http.Get(url + "/security/public-key-certificates"); err == nil {
		resp.Body.Close()
		t.Fatal("the server still answers after its test ended")
	}
}
