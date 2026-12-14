// Package google verifies Google Sign-In ID tokens (the "credential" the Google button gives the
// browser): an RS256 JWT signed with one of Google's published keys. Standard library only.
package google

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

const certsURL = "https://www.googleapis.com/oauth2/v3/certs"

// Claims are the parts of the token we use.
type Claims struct {
	Subject       string `json:"sub"` // Google's stable id for the account
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	GivenName     string `json:"given_name"`
	Issuer        string `json:"iss"`
	Audience      string `json:"aud"`
	Expires       int64  `json:"exp"`
	IssuedAt      int64  `json:"iat"`
}

type Verifier struct {
	ClientID string       // the OAuth client ID the token must be issued for
	CertsURL string       // default: Google's JWKS
	Client   *http.Client // default: 10 s timeout

	mu        sync.Mutex
	keys      map[string]*rsa.PublicKey
	expires   time.Time
	lastFetch time.Time
}

var ErrInvalid = errors.New("invalid Google token")

// Verify checks the signature, issuer, audience and expiry, and returns the claims.
func (v *Verifier) Verify(ctx context.Context, token string, now time.Time) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, ErrInvalid
	}
	var header struct{ Alg, Kid string }
	if err := decodePart(parts[0], &header); err != nil || header.Alg != "RS256" || header.Kid == "" {
		return nil, ErrInvalid
	}
	var c Claims
	if err := decodePart(parts[1], &c); err != nil {
		return nil, ErrInvalid
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, ErrInvalid
	}
	key, err := v.key(ctx, header.Kid, now)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig) != nil {
		return nil, ErrInvalid
	}
	const leeway = 60 // seconds of clock skew
	switch {
	case c.Issuer != "accounts.google.com" && c.Issuer != "https://accounts.google.com":
		return nil, ErrInvalid
	case v.ClientID == "" || c.Audience != v.ClientID:
		return nil, ErrInvalid
	case c.Expires+leeway < now.Unix() || c.IssuedAt-leeway > now.Unix():
		return nil, fmt.Errorf("%w: expired", ErrInvalid)
	case c.Subject == "":
		return nil, ErrInvalid
	}
	return &c, nil
}

func decodePart(s string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// key returns the public key for kid, fetching Google's keys when the cache is stale or the
// kid is new (Google rotates keys), at most once a minute.
func (v *Verifier) key(ctx context.Context, kid string, now time.Time) (*rsa.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if k, ok := v.keys[kid]; ok && now.Before(v.expires) {
		return k, nil
	}
	if now.Sub(v.lastFetch) < time.Minute {
		if k, ok := v.keys[kid]; ok {
			return k, nil
		}
		return nil, ErrInvalid
	}
	v.lastFetch = now
	if err := v.fetch(ctx, now); err != nil {
		if k, ok := v.keys[kid]; ok { // Google unreachable: keep using what we had
			return k, nil
		}
		return nil, err
	}
	if k, ok := v.keys[kid]; ok {
		return k, nil
	}
	return nil, ErrInvalid
}

func (v *Verifier) fetch(ctx context.Context, now time.Time) error {
	url := v.CertsURL
	if url == "" {
		url = certsURL
	}
	client := v.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("fetch Google keys: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("fetch Google keys: status %d", res.StatusCode)
	}
	var set struct {
		Keys []struct{ Kid, Kty, N, E string }
	}
	if err := json.NewDecoder(res.Body).Decode(&set); err != nil {
		return fmt.Errorf("fetch Google keys: %w", err)
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		if k.Kty != "RSA" {
			continue
		}
		n, err1 := base64.RawURLEncoding.DecodeString(k.N)
		e, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil {
			continue
		}
		keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	if len(keys) == 0 {
		return errors.New("fetch Google keys: none found")
	}
	v.keys = keys
	v.expires = now.Add(maxAge(res.Header.Get("Cache-Control")))
	return nil
}

// maxAge reads Cache-Control's max-age (Google sends ~6 h); defaults to 1 h.
func maxAge(cc string) time.Duration {
	for _, part := range strings.Split(cc, ",") {
		var secs int
		if _, err := fmt.Sscanf(strings.TrimSpace(part), "max-age=%d", &secs); err == nil && secs > 0 {
			return time.Duration(secs) * time.Second
		}
	}
	return time.Hour
}
