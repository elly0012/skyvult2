package api

import (
	"net/http"
	"sync"
	"time"

	"github.com/elly0012/skyvult2/server/internal/store"
)

// stickerIDs must match the keys of STICKERS in frontend/src/stickers/catalog.ts
// (TestStickerIDsMatchCatalog checks). Anything else is refused: no free text.
var stickerIDs = map[string]bool{
	"owl-wow": true, "frog-laugh": true, "fox-wink": true, "sky-scout": true, "soro": true, "fam": true,
	"lock-in": true, "reveal": true, "miss": true, "room-chat": true, "correct": true, "champion": true,
	"first-pick": true, "spark-spin": true, "ambassador": true, "host": true, "invite": true, "refund": true,
}

type reactionOut struct {
	ID        string `json:"id"`
	RoomID    string `json:"roomId"`
	StickerID string `json:"stickerId"`
	From      struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Avatar string `json:"avatar"`
	} `json:"from"`
	At   int64 `json:"at"`
	Mine bool  `json:"mine"`
}

// reactionFeeds holds one live feed per room. Reactions are broadcast and forgotten, never stored.
type reactionFeeds struct {
	mu    sync.Mutex
	rooms map[string]*feed
}

func (f *reactionFeeds) get(roomID string) *feed {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rooms == nil {
		f.rooms = map[string]*feed{}
	}
	if f.rooms[roomID] == nil {
		f.rooms[roomID] = newFeed()
	}
	return f.rooms[roomID]
}

// POST /api/rooms/:roomId/reactions — one per 3 s and at most 5 per 30 s per player.
func (s *Server) sendReaction(w http.ResponseWriter, r *http.Request, u *store.User) {
	roomID := r.PathValue("roomId")
	var in struct {
		StickerID string `json:"stickerId"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	switch {
	case !s.engine.HasRoom(roomID):
		writeError(w, 404, "Room not found")
		return
	case u.Status != "active":
		writeError(w, 403, "Your account is suspended")
		return
	case !stickerIDs[in.StickerID]:
		writeError(w, 400, "Unknown sticker")
		return
	}
	if !s.limits.allow("react:gap:"+u.ID, 1, 3*time.Second) {
		writeError(w, 429, "Easy! One sticker every 3 seconds")
		return
	}
	if !s.limits.allow("react:30s:"+u.ID, 5, 30*time.Second) {
		writeError(w, 429, "That's a lot of stickers — take a short break")
		return
	}
	out := reactionOut{ID: store.NewID("r"), RoomID: roomID, StickerID: in.StickerID, At: s.now().UnixMilli()}
	// Display name and avatar only, never the email.
	out.From.ID, out.From.Name, out.From.Avatar = u.ID, u.Name, u.Avatar
	// Everyone in the room gets it, the sender too (for their other devices).
	s.reactions.get(roomID).each(func(l *listener) (any, bool) {
		v := out
		v.Mine = l.userID == u.ID
		return v, true
	})
	out.Mine = true
	writeJSON(w, 200, out)
}

// /ws/rooms/:roomId/reactions — works signed out too (mine is then always false).
func (s *Server) wsReactions(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("roomId")
	if !s.engine.HasRoom(roomID) {
		writeError(w, 404, "Room not found")
		return
	}
	s.serveFeed(w, r, s.reactions.get(roomID), false)
}
