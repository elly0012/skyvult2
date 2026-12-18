package api

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/elly0012/skyvult2/server/internal/notify"
	"github.com/elly0012/skyvult2/server/internal/store"
)

const (
	teamName         = "Skyvult team"
	teamChatMax      = 500
	communityMax     = 280
	communityHistory = 80
	threadHistory    = 300
)

var (
	tagRe   = regexp.MustCompile(`<[^>]*>`)
	spaceRe = regexp.MustCompile(`\s+`)
	// Links aren't allowed in the community chat: http(s), www. and bare domains.
	linkRe = regexp.MustCompile(`(?i)(https?://|www\.|\b[a-z0-9-]+\.(com|net|org|io|xyz|app|gg|ly|co|me|info|biz|site|online|link|click|top|tk|ru|cn|uk|gh|ng|sn|ci)\b)`)
)

// cleanText strips HTML tags and trims. collapse also folds all whitespace (newlines too) to single spaces.
func cleanText(s string, collapse bool) string {
	s = tagRe.ReplaceAllString(s, "")
	if collapse {
		s = spaceRe.ReplaceAllString(s, " ")
	}
	return strings.TrimSpace(s)
}

// ── Team chat: one private thread per player with the team ───────────────

type chatOut struct {
	ID       string `json:"id"`
	ThreadID string `json:"threadId"`
	Author   string `json:"author"`
	Text     string `json:"text"`
	At       int64  `json:"at"`
}

func chatJSON(m store.ChatMessage) chatOut { return chatOut{m.ID, m.ThreadID, m.Author, m.Text, m.At} }

func chatList(ms []store.ChatMessage) []chatOut {
	out := make([]chatOut, len(ms))
	for i, m := range ms {
		out[i] = chatJSON(m)
	}
	return out
}

func (s *Server) myThread(w http.ResponseWriter, r *http.Request, u *store.User) {
	ms, err := s.store.Thread(r.Context(), u.ID, threadHistory)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, 200, chatList(ms))
}

// readChatText validates a team-chat message; it writes the error and returns ok=false if bad.
func readChatText(w http.ResponseWriter, r *http.Request) (string, bool) {
	var in struct{ Text string }
	if !readJSON(w, r, &in) {
		return "", false
	}
	text := cleanText(in.Text, false)
	switch {
	case text == "":
		writeError(w, 400, "Message is empty")
		return "", false
	case utf8.RuneCountInString(text) > teamChatMax:
		writeError(w, 400, "Keep it under 500 characters")
		return "", false
	}
	return text, true
}

func (s *Server) sendToTeam(w http.ResponseWriter, r *http.Request, u *store.User) {
	text, ok := readChatText(w, r)
	if !ok {
		return
	}
	if !s.limits.allow("chat:gap:"+u.ID, 1, 2*time.Second) {
		writeError(w, 429, "Slow down a little — one message every 2 seconds")
		return
	}
	if !s.limits.allow("chat:min:"+u.ID, 10, time.Minute) {
		writeError(w, 429, "You're sending a lot — take a short break")
		return
	}
	m := store.ChatMessage{ID: store.NewID("m"), ThreadID: u.ID, Author: "player", Text: text, At: s.now().UnixMilli()}
	if err := s.store.AddChatMessage(r.Context(), m, ""); err != nil {
		s.internal(w, r, err)
		return
	}
	s.chat.publish(m)
	writeJSON(w, 200, chatJSON(m))
	// One alert per player per 10 minutes, so a back-and-forth doesn't buzz every line.
	s.alert("chat:"+u.ID, 10*time.Minute, fmt.Sprintf("💬 Support message from %s\n“%s”%s", u.Name, preview(text, 300), s.adminLink("inbox")))
}

func (s *Server) listThreads(w http.ResponseWriter, r *http.Request, _ *store.User) {
	ts, err := s.store.Threads(r.Context())
	if err != nil {
		s.internal(w, r, err)
		return
	}
	type thread struct {
		ID            string `json:"id"`
		PlayerName    string `json:"playerName"`
		LastText      string `json:"lastText"`
		UpdatedAt     int64  `json:"updatedAt"`
		AwaitingReply bool   `json:"awaitingReply"`
	}
	out := make([]thread, len(ts))
	for i, t := range ts {
		out[i] = thread{t.ID, t.PlayerName, t.LastText, t.UpdatedAt, t.AwaitingReply}
	}
	writeJSON(w, 200, out)
}

func (s *Server) adminThread(w http.ResponseWriter, r *http.Request, _ *store.User) {
	ms, err := s.store.Thread(r.Context(), r.PathValue("threadId"), threadHistory)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, 200, chatList(ms))
}

// Team replies show as "team" and never carry the admin's identity; who wrote it is kept for audit.
func (s *Server) replyToThread(w http.ResponseWriter, r *http.Request, admin *store.User) {
	threadID := r.PathValue("threadId")
	if _, err := s.store.UserByID(r.Context(), threadID); errors.Is(err, store.ErrNotFound) {
		writeError(w, 404, "Thread not found")
		return
	} else if err != nil {
		s.internal(w, r, err)
		return
	}
	text, ok := readChatText(w, r)
	if !ok {
		return
	}
	m := store.ChatMessage{ID: store.NewID("m"), ThreadID: threadID, Author: "team", Text: text, At: s.now().UnixMilli()}
	if err := s.store.AddChatMessage(r.Context(), m, admin.ID); err != nil {
		s.internal(w, r, err)
		return
	}
	s.audit(admin, "team reply", threadID)
	s.notifyUser(r.Context(), threadID, "team-reply", notify.Data{Text: text}, "team-reply:"+m.ID)
	s.chat.publish(m)
	writeJSON(w, 200, chatJSON(m))
}

// ── Community chat: public, everyone signed in ───────────────────────────

type fromOut struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Avatar string `json:"avatar"`
	Team   bool   `json:"team"`
}

type communityOut struct {
	ID   string  `json:"id"`
	From fromOut `json:"from"`
	Text string  `json:"text"`
	At   int64   `json:"at"`
	Mine bool    `json:"mine"`
}

// communityJSON shows display name + avatar only, never the email; team posts never show the admin.
func communityJSON(m store.CommunityMessage, viewerID string) communityOut {
	from := fromOut{ID: m.UserID, Name: m.Name, Avatar: m.Avatar}
	if m.Team {
		from = fromOut{ID: "team", Name: teamName, Team: true}
	}
	return communityOut{m.ID, from, m.Text, m.At, viewerID != "" && m.UserID == viewerID}
}

func (s *Server) getCommunity(w http.ResponseWriter, r *http.Request, u *store.User) {
	ms, err := s.store.Community(r.Context(), communityHistory)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	out := make([]communityOut, len(ms))
	for i, m := range ms {
		out[i] = communityJSON(m, u.ID)
	}
	writeJSON(w, 200, out)
}

func (s *Server) postCommunity(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct{ Text string }
	if !readJSON(w, r, &in) {
		return
	}
	text := cleanText(in.Text, true)
	switch {
	case u.Status != "active":
		writeError(w, 403, "Your account is suspended")
		return
	case text == "":
		writeError(w, 400, "Write something first")
		return
	case utf8.RuneCountInString(text) > communityMax:
		writeError(w, 400, "Keep it under 280 characters")
		return
	case linkRe.MatchString(text):
		writeError(w, 400, "Links aren't allowed in the community chat")
		return
	}
	if !s.limits.allow("community:gap:"+u.ID, 1, 2*time.Second) {
		writeError(w, 429, "Slow down a little — one message every 2 seconds")
		return
	}
	if !s.limits.allow("community:min:"+u.ID, 8, time.Minute) {
		writeError(w, 429, "You're sending a lot — take a short break")
		return
	}
	m := store.CommunityMessage{ID: store.NewID("c"), UserID: u.ID, Name: u.Name, Avatar: u.Avatar, Team: u.Role == "admin", Text: text, At: s.now().UnixMilli()}
	if err := s.store.AddCommunityMessage(r.Context(), m); err != nil {
		s.internal(w, r, err)
		return
	}
	if m.Team {
		s.audit(u, "community post as team", m.ID)
	}
	s.community.publish(m, "")
	writeJSON(w, 200, communityJSON(m, u.ID))
}

func (s *Server) reportCommunity(w http.ResponseWriter, r *http.Request, u *store.User) {
	id := r.PathValue("id")
	author, team, err := s.store.CommunityAuthor(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, 404, "That message is gone")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if author == u.ID || team {
		writeError(w, 400, "You can't report this message")
		return
	}
	if !s.limits.allow("report:"+u.ID, 20, time.Hour) {
		writeError(w, 429, "That's a lot of reports — the team will take a look")
		return
	}
	if err := s.store.ReportCommunity(r.Context(), id, u.ID, s.now().UnixMilli()); err != nil {
		s.internal(w, r, err)
		return
	}
	s.log.Info("community report", "message", id, "by", u.ID)
	s.alert("report:"+id, 24*time.Hour, "🚩 A community message was reported. Review it in the app's community chat (the team can remove it)."+s.adminLink("overview"))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) removeCommunity(w http.ResponseWriter, r *http.Request, admin *store.User) {
	id := r.PathValue("id")
	removed, err := s.store.RemoveCommunity(r.Context(), id, admin.ID, s.now().UnixMilli())
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if removed {
		s.audit(admin, "remove community message", id)
		s.community.publish(store.CommunityMessage{}, id)
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── Live feeds ───────────────────────────────────────────────────────────

// listener is one open socket. Sends never block: a socket that falls this far behind
// is closed, and the client reconnects (and reloads) on its own.
type listener struct {
	userID string
	admin  bool
	ch     chan any
	drop   func()
}

type feed struct {
	mu   sync.Mutex
	subs map[*listener]struct{}
}

func newFeed() *feed { return &feed{subs: map[*listener]struct{}{}} }

func (f *feed) join(l *listener) func() {
	f.mu.Lock()
	f.subs[l] = struct{}{}
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		delete(f.subs, l)
		f.mu.Unlock()
	}
}

func (f *feed) each(fn func(*listener) (any, bool)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for l := range f.subs {
		v, ok := fn(l)
		if !ok {
			continue
		}
		select {
		case l.ch <- v:
		default:
			l.drop()
		}
	}
}

type chatFeed struct{ *feed }

// A player hears only their own thread; an admin hears every thread.
func (c chatFeed) publish(m store.ChatMessage) {
	out := chatJSON(m)
	c.each(func(l *listener) (any, bool) { return out, l.admin || l.userID == m.ThreadID })
}

type communityFeed struct{ *feed }

// publish sends a new message (mine computed per viewer) or, with removedID, a removal.
func (c communityFeed) publish(m store.CommunityMessage, removedID string) {
	type event struct {
		Type    string        `json:"type"`
		Message *communityOut `json:"message,omitempty"`
		ID      string        `json:"id,omitempty"`
	}
	c.each(func(l *listener) (any, bool) {
		if removedID != "" {
			return event{Type: "removed", ID: removedID}, true
		}
		out := communityJSON(m, l.userID)
		return event{Type: "message", Message: &out}, true
	})
}

// serveFeed upgrades the request and relays the feed's events until the socket closes.
// With needUser, signed-out requests are refused; otherwise they listen anonymously.
func (s *Server) serveFeed(w http.ResponseWriter, r *http.Request, f *feed, needUser bool) {
	u, err := s.currentUser(r)
	switch {
	case errors.Is(err, store.ErrNotFound) && needUser:
		writeError(w, http.StatusUnauthorized, "Please sign in")
		return
	case errors.Is(err, store.ErrNotFound):
		u = &store.User{}
	case err != nil:
		s.internal(w, r, err)
		return
	}
	c, err := s.accept(w, r)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx := c.CloseRead(r.Context())
	l := &listener{userID: u.ID, admin: u.Role == "admin" && u.Status == "active", ch: make(chan any, 32)}
	l.drop = func() { go c.Close(websocket.StatusTryAgainLater, "too far behind") }
	defer f.join(l)()
	for {
		select {
		case <-ctx.Done():
			return
		case v := <-l.ch:
			if err := send(ctx, c, v); err != nil {
				return
			}
		}
	}
}

func (s *Server) wsChat(w http.ResponseWriter, r *http.Request) { s.serveFeed(w, r, s.chat.feed, true) }
func (s *Server) wsCommunity(w http.ResponseWriter, r *http.Request) {
	s.serveFeed(w, r, s.community.feed, true)
}
