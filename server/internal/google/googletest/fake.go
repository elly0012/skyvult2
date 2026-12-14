// Package googletest fakes Google's key server and signs ID tokens, for tests.
package googletest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
)

// FakeGoogle serves a JWKS and signs ID tokens like Google does.
type FakeGoogle struct {
	Key  *rsa.PrivateKey
	Kid  string
	URL  string
	Hits int
}

func NewFakeGoogle(t testing.TB) *FakeGoogle {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	f := &FakeGoogle{Key: key, Kid: "kid-1"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.Hits++
		w.Header().Set("Cache-Control", "public, max-age=21600")
		json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": f.Kid, "kty": "RSA", "alg": "RS256", "use": "sig",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	t.Cleanup(srv.Close)
	f.URL = srv.URL
	return f
}

// Token signs claims (with kid) using the fake's key.
func (f *FakeGoogle) Token(claims map[string]any, kid string, key *rsa.PrivateKey) string {
	enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	signing := enc(map[string]string{"alg": "RS256", "kid": kid, "typ": "JWT"}) + "." + enc(claims)
	sum := sha256.Sum256([]byte(signing))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	return signing + "." + base64.RawURLEncoding.EncodeToString(sig)
}
