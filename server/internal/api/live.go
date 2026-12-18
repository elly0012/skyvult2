package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/elly0012/skyvult2/server/internal/store"
)

const writeTimeout = 5 * time.Second

// accept upgrades to a WebSocket. The library refuses cross-origin upgrades unless the
// origin is trusted, so another site can't open a socket with the player's cookie.
func (s *Server) accept(w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	var patterns []string
	for _, o := range s.cfg.TrustedOrigins {
		if u, err := urlHost(o); err == nil {
			patterns = append(patterns, u)
		}
	}
	return websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: patterns})
}

func send(ctx context.Context, c *websocket.Conn, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return c.Write(ctx, websocket.MessageText, b)
}

// /ws/rooms/:roomId — a full RoundState on connect, then on every tick.
func (s *Server) wsRoom(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("roomId")
	if !s.engine.HasRoom(roomID) {
		writeError(w, 404, "Room not found")
		return
	}
	var userID string
	if u, err := s.currentUser(r); err == nil {
		userID = u.ID
	}
	c, err := s.accept(w, r)
	if err != nil {
		return // Accept has already answered
	}
	defer c.CloseNow()
	sub, leave, err := s.engine.Subscribe(roomID, userID)
	if err != nil {
		c.Close(websocket.StatusPolicyViolation, "room not found")
		return
	}
	defer leave()
	ctx := c.CloseRead(r.Context()) // the client never sends; this notices it going away
	for {
		select {
		case <-ctx.Done():
			return
		case st := <-sub.C:
			if st.Encoded != nil {
				wctx, cancel := context.WithTimeout(ctx, writeTimeout)
				err := c.Write(wctx, websocket.MessageText, st.Encoded)
				cancel()
				if err != nil {
					return
				}
			} else if err := send(ctx, c, st); err != nil {
				return
			}
		}
	}
}

// /ws/me — the User on connect, then on every balance / badge / role change.
func (s *Server) wsMe(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "Please sign in")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	c, err := s.accept(w, r)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ch, leave := s.users.join(u.ID)
	defer leave()
	s.visits.connect(u.ID, s.now())
	defer func() { s.visits.disconnect(u.ID, s.now()) }()
	ctx := c.CloseRead(r.Context())
	if err := send(ctx, c, userJSON(u)); err != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case v := <-ch:
			if err := send(ctx, c, v); err != nil {
				return
			}
		}
	}
}

// userHub fans User updates out to each player's open /ws/me sockets.
type userHub struct {
	mu   sync.Mutex
	subs map[string]map[chan userOut]struct{}
}

func newUserHub() *userHub { return &userHub{subs: map[string]map[chan userOut]struct{}{}} }

func (h *userHub) join(id string) (chan userOut, func()) {
	ch := make(chan userOut, 4)
	h.mu.Lock()
	if h.subs[id] == nil {
		h.subs[id] = map[chan userOut]struct{}{}
	}
	h.subs[id][ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs[id], ch)
		if len(h.subs[id]) == 0 {
			delete(h.subs, id)
		}
		h.mu.Unlock()
	}
}

func (h *userHub) has(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs[id]) > 0
}

func (h *userHub) send(id string, u userOut) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[id] {
		select {
		case ch <- u:
		default:
			// Full: drop the oldest so the newest (complete) User always gets through.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- u:
			default:
			}
		}
	}
}
