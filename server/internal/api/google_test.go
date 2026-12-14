package api

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/elly0012/skyvult2/server/internal/game"
	"github.com/elly0012/skyvult2/server/internal/google"
	"github.com/elly0012/skyvult2/server/internal/google/googletest"
	"github.com/elly0012/skyvult2/server/internal/store"
)

func newGoogleServer(t *testing.T) (*httptest.Server, *Server, *googletest.FakeGoogle) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := game.New(st, log)
	eng.Load(context.Background(), time.Now())
	fake := googletest.NewFakeGoogle(t)
	srv := New(Config{AdminEmails: map[string]bool{"boss@skyvult.test": true}, Notify: NotifyConfig{Secret: "s"},
		Google: &google.Verifier{ClientID: "client-123", CertsURL: fake.URL}}, st, eng, log)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() { ts.Close(); st.Close() })
	return ts, srv, fake
}

func googleToken(f *googletest.FakeGoogle, sub, email string, verified bool) string {
	now := time.Now()
	return f.Token(map[string]any{"iss": "https://accounts.google.com", "aud": "client-123", "sub": sub, "email": email,
		"email_verified": verified, "name": "Kofi Mensah", "given_name": "Kofi", "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}, f.Kid, f.Key)
}

func TestGoogleSignIn(t *testing.T) {
	ts, srv, f := newGoogleServer(t)
	var u, e userResp

	// New player: an account is created, with the invite bonus.
	host := newClient(t, ts)
	h := signUp(t, host, "Mika", "mika@example.com")
	c := newClient(t, ts)
	if code := c.do("POST", "/api/auth/google", map[string]string{"credential": googleToken(f, "g-1", "Kofi@Gmail.com", true), "referralCode": h.ReferralCode}, &u); code != 200 {
		t.Fatalf("google sign-up: %d %s", code, u.Error)
	}
	if u.Name != "Kofi" || u.Email != "kofi@gmail.com" || u.Points != 110 || u.Role != "player" {
		t.Fatalf("new google player: %+v", u)
	}
	if code := c.do("GET", "/api/me", nil, nil); code != 200 {
		t.Fatalf("session after google: %d", code)
	}
	// No password on a Google-only account: password sign-in never matches.
	if code := newClient(t, ts).do("POST", "/api/auth/signin", map[string]string{"email": "kofi@gmail.com", "password": ""}, &e); code != 401 {
		t.Fatalf("empty password: %d", code)
	}

	// Same Google account again: the same player, no second account.
	var again userResp
	newClient(t, ts).do("POST", "/api/auth/google", map[string]string{"credential": googleToken(f, "g-1", "kofi@gmail.com", true)}, &again)
	if again.ID != u.ID || again.Points != 110 {
		t.Fatalf("second sign-in: %+v", again)
	}

	// An existing password account with the same verified email gets linked.
	var linked userResp
	newClient(t, ts).do("POST", "/api/auth/google", map[string]string{"credential": googleToken(f, "g-2", "mika@example.com", true)}, &linked)
	if linked.ID != h.ID {
		t.Fatalf("link by email: %+v", linked)
	}
	// …and a different Google account can't take it over.
	if code := newClient(t, ts).do("POST", "/api/auth/google", map[string]string{"credential": googleToken(f, "g-3", "mika@example.com", true)}, &e); code != 409 {
		t.Fatalf("takeover: %d", code)
	}

	// Refusals.
	if code := newClient(t, ts).do("POST", "/api/auth/google", map[string]string{"credential": googleToken(f, "g-4", "new@gmail.com", false)}, &e); code != 400 {
		t.Fatalf("unverified email: %d", code)
	}
	if code := newClient(t, ts).do("POST", "/api/auth/google", map[string]string{"credential": "forged.token.here"}, &e); code != 401 {
		t.Fatalf("forged token: %d", code)
	}
	if code := newClient(t, ts).do("POST", "/api/auth/google", map[string]string{"credential": googleToken(f, "g-5", "new2@gmail.com", true), "referralCode": "NOPE-0000"}, &e); code != 400 {
		t.Fatalf("bad invite code: %d", code)
	}
	srv.store.SetStatus(context.Background(), u.ID, "suspended")
	if code := newClient(t, ts).do("POST", "/api/auth/google", map[string]string{"credential": googleToken(f, "g-1", "kofi@gmail.com", true)}, &e); code != 403 {
		t.Fatalf("suspended: %d", code)
	}

	// Admin emails get the role through Google too.
	var boss userResp
	newClient(t, ts).do("POST", "/api/auth/google", map[string]string{"credential": googleToken(f, "g-boss", "boss@skyvult.test", true)}, &boss)
	if boss.Role != "admin" {
		t.Fatalf("admin via google: %+v", boss)
	}
}

func TestGoogleOff(t *testing.T) {
	ts, _ := newServer(t)
	var e userResp
	if code := newClient(t, ts).do("POST", "/api/auth/google", map[string]string{"credential": "x"}, &e); code != 503 {
		t.Fatalf("google not configured: %d", code)
	}
}
