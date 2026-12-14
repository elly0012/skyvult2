package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/elly0012/skyvult2/server/internal/game"
	"github.com/elly0012/skyvult2/server/internal/store"
)

type client struct {
	t    *testing.T
	base string
	http *http.Client
}

func newServer(t *testing.T) (*httptest.Server, *game.Engine) {
	ts, eng, _ := newServerFull(t)
	return ts, eng
}

func newServerFull(t *testing.T) (*httptest.Server, *game.Engine, *Server) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := game.New(st, log)
	if err := eng.Load(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	srv := New(Config{AdminEmails: map[string]bool{"boss@skyvult.test": true}, Notify: NotifyConfig{Secret: "test-secret"}}, st, eng, log)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() { ts.Close(); st.Close() })
	return ts, eng, srv
}

func newClient(t *testing.T, ts *httptest.Server) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: t, base: ts.URL, http: &http.Client{Jar: jar}}
}

// do sends a request like the browser app does (JSON, same origin) and decodes the reply into out.
func (c *client) do(method, path string, body any, out any) int {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = strings.NewReader(string(b))
	}
	req, _ := http.NewRequest(method, c.base+path, r)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil {
		json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode
}

type userResp struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Email        string   `json:"email"`
	Points       float64  `json:"points"`
	Role         string   `json:"role"`
	Badges       []string `json:"badges"`
	ReferralCode string   `json:"referralCode"`
	Error        string   `json:"error"`
}

func TestAuthFlow(t *testing.T) {
	ts, _ := newServer(t)
	c := newClient(t, ts)

	if code := c.do("GET", "/api/auth/session", nil, nil); code != 401 {
		t.Fatalf("signed-out session: %d", code)
	}
	var u userResp
	if code := c.do("POST", "/api/auth/signup", map[string]string{"name": "  Mika  ", "email": "Mika@Example.com", "password": "hunter2hunter2"}, &u); code != 200 {
		t.Fatalf("signup: %d %s", code, u.Error)
	}
	if u.Name != "Mika" || u.Email != "mika@example.com" || u.Points != 100 || u.Role != "player" || len(u.Badges) != 1 {
		t.Fatalf("new user: %+v", u)
	}
	if !strings.HasPrefix(u.ReferralCode, "MIKA-") {
		t.Fatalf("referral code: %q", u.ReferralCode)
	}
	if code := c.do("GET", "/api/auth/session", nil, nil); code != 200 {
		t.Fatalf("session after signup: %d", code)
	}

	// Same email again.
	other := newClient(t, ts)
	var e userResp
	if code := other.do("POST", "/api/auth/signup", map[string]string{"name": "Mika2", "email": "mika@example.com", "password": "hunter2hunter2"}, &e); code != 409 {
		t.Fatalf("duplicate signup: %d", code)
	}

	// Invite code: +10 to the friend.
	var friend userResp
	if code := other.do("POST", "/api/auth/signup", map[string]string{"name": "Juno", "email": "juno@example.com", "password": "hunter2hunter2", "referralCode": strings.ToLower(u.ReferralCode)}, &friend); code != 200 {
		t.Fatalf("signup with code: %d %s", code, friend.Error)
	}
	if friend.Points != 110 {
		t.Fatalf("friend bonus: %v", friend.Points)
	}

	if code := c.do("POST", "/api/auth/signout", nil, nil); code != 204 {
		t.Fatalf("signout: %d", code)
	}
	if code := c.do("GET", "/api/me", nil, nil); code != 401 {
		t.Fatalf("me after signout: %d", code)
	}
	if code := c.do("POST", "/api/auth/signin", map[string]string{"email": "mika@example.com", "password": "wrong-password"}, &e); code != 401 || e.Error != "Wrong email or password" {
		t.Fatalf("wrong password: %d %q", code, e.Error)
	}
	if code := c.do("POST", "/api/auth/signin", map[string]string{"email": "nobody@example.com", "password": "hunter2hunter2"}, &e); code != 401 || e.Error != "Wrong email or password" {
		t.Fatalf("unknown email must look the same: %d %q", code, e.Error)
	}
	if code := c.do("POST", "/api/auth/signin", map[string]string{"email": "MIKA@example.com", "password": "hunter2hunter2"}, &u); code != 200 {
		t.Fatalf("signin: %d", code)
	}

	// Reset never reveals whether the account exists.
	if c.do("POST", "/api/auth/password-reset", map[string]string{"email": "mika@example.com"}, nil) != 204 ||
		c.do("POST", "/api/auth/password-reset", map[string]string{"email": "ghost@example.com"}, nil) != 204 {
		t.Fatal("password reset must answer 204 either way")
	}
}

func TestAdminEmailGetsRole(t *testing.T) {
	ts, _ := newServer(t)
	var u userResp
	newClient(t, ts).do("POST", "/api/auth/signup", map[string]string{"name": "Boss", "email": "boss@skyvult.test", "password": "hunter2hunter2"}, &u)
	if u.Role != "admin" {
		t.Fatalf("role: %q", u.Role)
	}
}

func TestCrossSiteWriteRefused(t *testing.T) {
	ts, _ := newServer(t)
	req, _ := http.NewRequest("POST", ts.URL+"/api/auth/signup", strings.NewReader(`{"name":"Eve","email":"eve@example.com","password":"hunter2hunter2"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("cross-site POST: %d", res.StatusCode)
	}
}

func TestPlayAndWallet(t *testing.T) {
	ts, eng := newServer(t)
	c := newClient(t, ts)
	var u userResp
	c.do("POST", "/api/auth/signup", map[string]string{"name": "Pip", "email": "pip@example.com", "password": "hunter2hunter2"}, &u)

	var rooms []map[string]any
	if c.do("GET", "/api/rooms", nil, &rooms) != 200 || len(rooms) != 4 || rooms[0]["stake"].(float64) != 0.6 {
		t.Fatalf("rooms: %v", rooms)
	}

	// Live room state over the socket, with the session cookie, like the browser.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hdr := http.Header{}
	for _, ck := range c.http.Jar.Cookies(mustURL(ts.URL)) {
		hdr.Add("Cookie", ck.Name+"="+ck.Value)
	}
	ws, _, err := websocket.Dial(ctx, strings.Replace(ts.URL, "http", "ws", 1)+"/ws/rooms/demo", &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	var st game.RoundState
	readWS(t, ctx, ws, &st)
	if st.RoomID != "demo" || st.Phase != "open" || len(st.Ticks) != game.MaxTicks || st.ServerNow == 0 {
		t.Fatalf("snapshot: %+v", st)
	}

	var e userResp
	if code := c.do("POST", "/api/rooms/demo/rounds/"+st.RoundID+"/prediction", map[string]string{"pick": "up"}, &e); code != 204 {
		t.Fatalf("predict: %d %s", code, e.Error)
	}
	if code := c.do("POST", "/api/rooms/demo/rounds/"+st.RoundID+"/prediction", map[string]string{"pick": "down"}, &e); code != 409 {
		t.Fatalf("second pick: %d", code)
	}
	if code := c.do("POST", "/api/rooms/demo/rounds/old-round/prediction", map[string]string{"pick": "down"}, &e); code != 409 {
		t.Fatalf("stale round: %d", code)
	}
	if code := newClient(t, ts).do("POST", "/api/rooms/demo/rounds/"+st.RoundID+"/prediction", map[string]string{"pick": "up"}, nil); code != 401 {
		t.Fatalf("signed-out pick: %d", code)
	}
	// The socket now shows our pick.
	for st.MyPick == nil {
		readWS(t, ctx, ws, &st)
	}
	if *st.MyPick != "up" || st.PointsAtRisk != 0.6 {
		t.Fatalf("after pick: %v %v", *st.MyPick, st.PointsAtRisk)
	}

	var wallet struct {
		Balance float64 `json:"balance"`
		Daily   struct {
			Amount      float64 `json:"amount"`
			AvailableAt int64   `json:"availableAt"`
		} `json:"daily"`
		Ledger []struct {
			Kind    string  `json:"kind"`
			Amount  float64 `json:"amount"`
			Balance float64 `json:"balance"`
		} `json:"ledger"`
	}
	if c.do("GET", "/api/wallet", nil, &wallet) != 200 || wallet.Balance != 99.4 || len(wallet.Ledger) != 2 || wallet.Ledger[0].Amount != -0.6 {
		t.Fatalf("wallet: %+v", wallet)
	}
	if c.do("POST", "/api/wallet/daily", nil, &wallet) != 200 || wallet.Balance != 119.4 || wallet.Ledger[0].Kind != "daily" {
		t.Fatalf("daily claim: %+v", wallet)
	}
	if code := c.do("POST", "/api/wallet/daily", nil, &e); code != 409 {
		t.Fatalf("second daily claim: %d", code)
	}

	var log []map[string]any
	if c.do("GET", "/api/rooms/demo/rounds?limit=5", nil, &log) != 200 || log == nil {
		t.Fatalf("round log: %v", log)
	}
	_ = eng
}

func TestUnknownEndpoint(t *testing.T) {
	ts, _ := newServer(t)
	var e userResp
	if code := newClient(t, ts).do("GET", "/api/nothing-here", nil, &e); code != 404 || e.Error != "Not found" {
		t.Fatalf("unknown endpoint: %d %q", code, e.Error)
	}
}

func readWS(t *testing.T, ctx context.Context, ws *websocket.Conn, v any) {
	t.Helper()
	_, b, err := ws.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

func TestCheckPasswordRefusesBadHashes(t *testing.T) {
	good := hashPassword("right-password")
	if !checkPassword("right-password", good) || checkPassword("wrong-password", good) {
		t.Fatal("a real hash must work")
	}
	parts := strings.Split(good, "$")
	with := func(i int, v string) string {
		p := append([]string(nil), parts...)
		p[i] = v
		return strings.Join(p, "$")
	}
	for name, h := range map[string]string{
		"empty key":      with(5, ""), // would otherwise match every password
		"zero rounds":    with(3, "m=65536,t=0,p=1"),
		"zero threads":   with(3, "m=65536,t=1,p=0"),
		"huge memory":    with(3, "m=4194304,t=1,p=1"),
		"no hash at all": "",
		"not argon2":     with(1, "bcrypt"),
	} {
		if checkPassword("anything", h) || checkPassword("", h) {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestClientIPBehindProxy(t *testing.T) {
	s := &Server{cfg: Config{TrustProxy: true}}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:5000"
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 41.66.1.2") // the client wrote 6.6.6.6; Caddy added the real one
	if ip := s.clientIP(r); ip != "41.66.1.2" {
		t.Fatalf("spoofable: got %s", ip)
	}
	r.Header.Del("X-Forwarded-For")
	if ip := s.clientIP(r); ip != "127.0.0.1" {
		t.Fatalf("no header: %s", ip)
	}
	s.cfg.TrustProxy = false
	r.Header.Set("X-Forwarded-For", "41.66.1.2")
	if ip := s.clientIP(r); ip != "127.0.0.1" {
		t.Fatalf("header trusted without a proxy: %s", ip)
	}
}

func TestHashQueueAnswersBusy(t *testing.T) {
	ts, _ := newServer(t)
	// Fill every slot, as a sign-up rush would.
	for range cap(hashSlots) {
		hashSlots <- struct{}{}
	}
	defer func() {
		for range cap(hashSlots) {
			<-hashSlots
		}
	}()
	c := newClient(t, ts)
	start := time.Now()
	var e userResp
	code := c.do("POST", "/api/auth/signin", map[string]string{"email": "nobody@example.com", "password": "whatever-123"}, &e)
	if code != 503 || !strings.Contains(e.Error, "try again") || time.Since(start) < hashWait {
		t.Fatalf("busy: %d %q after %s", code, e.Error, time.Since(start))
	}
}
