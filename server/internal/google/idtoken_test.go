package google

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"testing"
	"time"

	"github.com/elly0012/skyvult2/server/internal/google/googletest"
)

func claims(now time.Time, over map[string]any) map[string]any {
	c := map[string]any{"iss": "https://accounts.google.com", "aud": "client-123", "sub": "1098", "email": "kofi@gmail.com",
		"email_verified": true, "name": "Kofi Mensah", "given_name": "Kofi", "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}
	for k, v := range over {
		c[k] = v
	}
	return c
}

func TestVerify(t *testing.T) {
	f := googletest.NewFakeGoogle(t)
	v := &Verifier{ClientID: "client-123", CertsURL: f.URL}
	now := time.Unix(1_800_000_000, 0)
	ctx := context.Background()

	c, err := v.Verify(ctx, f.Token(claims(now, nil), f.Kid, f.Key), now)
	if err != nil || c.Subject != "1098" || c.Email != "kofi@gmail.com" || !c.EmailVerified || c.GivenName != "Kofi" {
		t.Fatalf("valid token: %+v %v", c, err)
	}
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	bad := map[string]string{
		"wrong audience":  f.Token(claims(now, map[string]any{"aud": "someone-else"}), f.Kid, f.Key),
		"wrong issuer":    f.Token(claims(now, map[string]any{"iss": "https://evil.example"}), f.Kid, f.Key),
		"expired":         f.Token(claims(now, map[string]any{"exp": now.Add(-time.Hour).Unix()}), f.Kid, f.Key),
		"from the future": f.Token(claims(now, map[string]any{"iat": now.Add(time.Hour).Unix()}), f.Kid, f.Key),
		"other key":       f.Token(claims(now, nil), f.Kid, other),
		"unknown kid":     f.Token(claims(now, nil), "kid-unknown", f.Key),
		"no subject":      f.Token(claims(now, map[string]any{"sub": ""}), f.Kid, f.Key),
		"garbage":         "not.a.jwt",
	}
	for name, tok := range bad {
		if _, err := v.Verify(ctx, tok, now); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Keys are cached (Cache-Control max-age), and an unknown kid refetches at most once a minute.
	if f.Hits != 1 {
		t.Fatalf("JWKS fetched %d times", f.Hits)
	}
	v.Verify(ctx, f.Token(claims(now, nil), f.Kid, f.Key), now.Add(7*time.Hour))
	if f.Hits != 2 {
		t.Fatalf("stale keys not refreshed: %d", f.Hits)
	}
	// No client ID configured: nothing passes.
	if _, err := (&Verifier{CertsURL: f.URL}).Verify(ctx, f.Token(claims(now, nil), f.Kid, f.Key), now); err == nil {
		t.Fatal("verified without a client ID")
	}
}
