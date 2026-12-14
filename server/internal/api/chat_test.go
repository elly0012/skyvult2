package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// fakeClock makes the rate limiter's clock controllable, so tests don't sleep.
func fakeClock(srv *Server) func(time.Duration) {
	t := time.Now()
	srv.limits.now = func() time.Time { return t }
	return func(d time.Duration) { t = t.Add(d) }
}

// sock reads a socket in the background, so waiting for "nothing arrives" doesn't close it.
type sock struct{ msgs chan []byte }

func dial(t *testing.T, ts *httptest.Server, c *client, path string) *sock {
	t.Helper()
	hdr := http.Header{}
	for _, ck := range c.http.Jar.Cookies(mustURL(ts.URL)) {
		hdr.Add("Cookie", ck.Name+"="+ck.Value)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, strings.Replace(ts.URL, "http", "ws", 1)+path, &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.CloseNow() })
	s := &sock{msgs: make(chan []byte, 64)}
	go func() {
		for {
			_, b, err := ws.Read(context.Background())
			if err != nil {
				close(s.msgs)
				return
			}
			s.msgs <- b
		}
	}()
	return s
}

// next decodes the next message into v, or returns false if none arrives within a short wait.
func next(t *testing.T, s *sock, v any) bool {
	t.Helper()
	select {
	case b, ok := <-s.msgs:
		if !ok {
			t.Fatal("socket closed")
		}
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatal(err)
		}
		return true
	case <-time.After(300 * time.Millisecond):
		return false
	}
}

type chatMsg struct {
	ID       string `json:"id"`
	ThreadID string `json:"threadId"`
	Author   string `json:"author"`
	Text     string `json:"text"`
	Error    string `json:"error"`
}

func TestTeamChat(t *testing.T) {
	ts, _, srv := newServerFull(t)
	advance := fakeClock(srv)
	boss, mika, juno := newClient(t, ts), newClient(t, ts), newClient(t, ts)
	signUp(t, boss, "Boss", "boss@skyvult.test")
	m := signUp(t, mika, "Mika", "mika@example.com")
	signUp(t, juno, "Juno", "juno@example.com")

	bossWS, mikaWS, junoWS := dial(t, ts, boss, "/ws/chat"), dial(t, ts, mika, "/ws/chat"), dial(t, ts, juno, "/ws/chat")
	time.Sleep(50 * time.Millisecond) // let the sockets join

	var e chatMsg
	if code := mika.do("POST", "/api/chat", map[string]string{"text": "   "}, &e); code != 400 {
		t.Fatalf("empty message: %d", code)
	}
	if code := mika.do("POST", "/api/chat", map[string]string{"text": strings.Repeat("a", 501)}, &e); code != 400 {
		t.Fatalf("long message: %d", code)
	}
	var sent chatMsg
	if code := mika.do("POST", "/api/chat", map[string]string{"text": " Can we get a <b>dark</b> theme?\nPlease "}, &sent); code != 200 {
		t.Fatalf("send: %d %s", code, sent.Error)
	}
	if sent.Text != "Can we get a dark theme?\nPlease" || sent.Author != "player" || sent.ThreadID != m.ID {
		t.Fatalf("stored message: %+v", sent)
	}
	if code := mika.do("POST", "/api/chat", map[string]string{"text": "again"}, &e); code != 429 {
		t.Fatalf("2-second limit: %d", code)
	}
	advance(3 * time.Second)

	var got chatMsg
	if !next(t, bossWS, &got) || got.ID != sent.ID {
		t.Fatalf("admin socket should get every thread: %+v", got)
	}
	if !next(t, mikaWS, &got) || got.ID != sent.ID {
		t.Fatalf("player socket should get own message: %+v", got)
	}
	if next(t, junoWS, &got) {
		t.Fatalf("another player saw Mika's message: %+v", got)
	}

	var thread []chatMsg
	juno.do("GET", "/api/chat", nil, &thread)
	if len(thread) != 0 {
		t.Fatalf("Juno's thread has others' messages: %+v", thread)
	}

	// Admin inbox.
	if code := mika.do("GET", "/api/admin/chat", nil, &e); code != 403 {
		t.Fatalf("player reading inbox: %d", code)
	}
	var threads []struct {
		ID            string `json:"id"`
		PlayerName    string `json:"playerName"`
		AwaitingReply bool   `json:"awaitingReply"`
	}
	boss.do("GET", "/api/admin/chat", nil, &threads)
	if len(threads) != 1 || threads[0].ID != m.ID || threads[0].PlayerName != "Mika" || !threads[0].AwaitingReply {
		t.Fatalf("inbox: %+v", threads)
	}
	if code := boss.do("POST", "/api/admin/chat/u_nobody", map[string]string{"text": "hi"}, &e); code != 404 {
		t.Fatalf("reply to unknown thread: %d", code)
	}
	var reply chatMsg
	if code := boss.do("POST", "/api/admin/chat/"+m.ID, map[string]string{"text": "Noted, thanks!"}, &reply); code != 200 || reply.Author != "team" {
		t.Fatalf("reply: %d %+v", code, reply)
	}
	if !next(t, mikaWS, &got) || got.ID != reply.ID || got.Author != "team" {
		t.Fatalf("player didn't get the reply live: %+v", got)
	}
	if next(t, junoWS, &got) {
		t.Fatalf("another player saw the reply: %+v", got)
	}
	mika.do("GET", "/api/chat", nil, &thread)
	if len(thread) != 2 || thread[0].ID != sent.ID || thread[1].Author != "team" {
		t.Fatalf("thread oldest first: %+v", thread)
	}
	// The reply carries no admin identity anywhere in what the player receives.
	raw, _ := json.Marshal(thread)
	if strings.Contains(string(raw), "Boss") || strings.Contains(string(raw), "boss@") {
		t.Fatalf("admin identity leaked: %s", raw)
	}
	boss.do("GET", "/api/admin/chat", nil, &threads)
	if threads[0].AwaitingReply {
		t.Fatal("thread still awaiting a reply after the team answered")
	}
}

type communityMsg struct {
	ID   string `json:"id"`
	From struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Avatar string `json:"avatar"`
		Team   bool   `json:"team"`
	} `json:"from"`
	Text  string `json:"text"`
	Mine  bool   `json:"mine"`
	Error string `json:"error"`
}

type communityEvent struct {
	Type    string        `json:"type"`
	Message *communityMsg `json:"message"`
	ID      string        `json:"id"`
}

func TestCommunityChat(t *testing.T) {
	ts, _, srv := newServerFull(t)
	advance := fakeClock(srv)
	boss, pip, bao := newClient(t, ts), newClient(t, ts), newClient(t, ts)
	signUp(t, boss, "Boss", "boss@skyvult.test")
	p := signUp(t, pip, "Pip", "pip@example.com")
	signUp(t, bao, "Bao", "bao@example.com")

	if code := newClient(t, ts).do("GET", "/api/community", nil, nil); code != 401 {
		t.Fatalf("signed out: %d", code)
	}
	pipWS, baoWS := dial(t, ts, pip, "/ws/community"), dial(t, ts, bao, "/ws/community")
	time.Sleep(50 * time.Millisecond)

	var e communityMsg
	for _, bad := range []string{"", "   ", strings.Repeat("x", 281), "join me at http://scam.example", "www.scam", "see skyvult-cheats.com", "free points at bit.ly/x"} {
		advance(3 * time.Second)
		if code := pip.do("POST", "/api/community", map[string]string{"text": bad}, &e); code != 400 {
			t.Fatalf("%q accepted: %d", bad, code)
		}
	}
	advance(3 * time.Second)
	var mine communityMsg
	if code := pip.do("POST", "/api/community", map[string]string{"text": "  gg   everyone\n<script>x</script>! "}, &mine); code != 200 {
		t.Fatalf("post: %d %s", code, mine.Error)
	}
	if mine.Text != "gg everyone x!" || !mine.Mine || mine.From.ID != p.ID || mine.From.Name != "Pip" || mine.From.Team {
		t.Fatalf("posted: %+v", mine)
	}
	if code := pip.do("POST", "/api/community", map[string]string{"text": "fast"}, &e); code != 429 {
		t.Fatalf("2-second limit: %d", code)
	}

	var ev communityEvent
	if !next(t, pipWS, &ev) || ev.Type != "message" || !ev.Message.Mine {
		t.Fatalf("own socket: %+v", ev)
	}
	if !next(t, baoWS, &ev) || ev.Type != "message" || ev.Message.Mine || ev.Message.ID != mine.ID {
		t.Fatalf("other socket: %+v", ev)
	}
	raw, _ := json.Marshal(ev)
	if strings.Contains(string(raw), "@") {
		t.Fatalf("email exposed: %s", raw)
	}

	// 8 a minute.
	for i := 0; i < 7; i++ {
		advance(3 * time.Second)
		if code := pip.do("POST", "/api/community", map[string]string{"text": "msg"}, &e); code != 200 {
			t.Fatalf("message %d: %d %s", i+2, code, e.Error)
		}
	}
	advance(3 * time.Second)
	if code := pip.do("POST", "/api/community", map[string]string{"text": "ninth"}, &e); code != 429 {
		t.Fatalf("9th in a minute: %d", code)
	}

	// Team post: shown as the team, never the admin.
	var team communityMsg
	boss.do("POST", "/api/community", map[string]string{"text": "Welcome! Be kind."}, &team)
	if !team.From.Team || team.From.ID != "team" || team.From.Name != "Skyvult team" || !team.Mine {
		t.Fatalf("team post: %+v", team)
	}

	// Reports.
	if code := pip.do("POST", "/api/community/"+mine.ID+"/report", nil, &e); code != 400 {
		t.Fatalf("report own: %d", code)
	}
	if code := bao.do("POST", "/api/community/"+team.ID+"/report", nil, &e); code != 400 {
		t.Fatalf("report team: %d", code)
	}
	if code := bao.do("POST", "/api/community/"+mine.ID+"/report", nil, &e); code != 204 {
		t.Fatalf("report: %d %s", code, e.Error)
	}
	if n, _ := srv.store.OpenReports(context.Background()); n != 1 {
		t.Fatalf("open reports: %d", n)
	}

	// Removal: admins only, broadcast to everyone, gone from the list.
	for next(t, baoWS, &ev) { // skip everything before the removal
	}
	if code := bao.do("DELETE", "/api/admin/community/"+mine.ID, nil, &e); code != 403 {
		t.Fatalf("player removing: %d", code)
	}
	if code := boss.do("DELETE", "/api/admin/community/"+mine.ID, nil, &e); code != 204 {
		t.Fatalf("remove: %d", code)
	}
	if !next(t, baoWS, &ev) || ev.Type != "removed" || ev.ID != mine.ID {
		t.Fatalf("removal event: %+v", ev)
	}
	var list []communityMsg
	bao.do("GET", "/api/community", nil, &list)
	for _, m := range list {
		if m.ID == mine.ID {
			t.Fatal("removed message still listed")
		}
	}
	if len(list) != 8 || list[len(list)-1].ID != team.ID || list[len(list)-1].Mine {
		t.Fatalf("list after removal (oldest first, mine per viewer): %d %+v", len(list), list[len(list)-1])
	}
	if code := bao.do("POST", "/api/community/"+mine.ID+"/report", nil, &e); code != 404 {
		t.Fatalf("report removed: %d", code)
	}
}
