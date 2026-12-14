package api

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/elly0012/skyvult2/server/internal/game"
	"github.com/elly0012/skyvult2/server/internal/store"
)

// ── Avatar shop: fixed prices, points only, no refunds ───────────────────

type shopItemOut struct {
	ID       string  `json:"id"`
	Kind     string  `json:"kind"`
	Name     string  `json:"name"`
	Asset    string  `json:"asset"`
	Price    float64 `json:"price"`
	Owned    bool    `json:"owned"`
	Equipped bool    `json:"equipped"`
}

func (s *Server) listShop(w http.ResponseWriter, r *http.Request, u *store.User) {
	owned, err := s.store.OwnedItems(r.Context(), u.ID)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	out := make([]shopItemOut, len(store.Shop))
	for i, it := range store.Shop {
		out[i] = shopItemOut{it.ID, it.Kind, it.Name, it.Asset, pts(it.Price), it.Price == 0 || owned[it.ID], u.Avatar == it.Asset}
	}
	writeJSON(w, 200, out)
}

func (s *Server) buyItem(w http.ResponseWriter, r *http.Request, u *store.User) {
	if u.Status != "active" {
		writeError(w, 403, "Your account is suspended")
		return
	}
	it, ok := store.ShopItemByID(r.PathValue("id"))
	if !ok {
		writeError(w, 404, "Item not found")
		return
	}
	switch err := s.store.BuyItem(r.Context(), u.ID, it, s.now().UnixMilli()); {
	case errors.Is(err, store.ErrDuplicate):
		writeError(w, 409, "You already own this")
	case errors.Is(err, store.ErrNotEnough):
		writeError(w, 400, "You need "+fmtPts(it.Price)+" points for this")
	case err != nil:
		s.internal(w, r, err)
	default:
		s.log.Info("shop purchase", "user", u.ID, "item", it.ID)
		s.pushUsers([]string{u.ID})
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) equipItem(w http.ResponseWriter, r *http.Request, u *store.User) {
	it, ok := store.ShopItemByID(r.PathValue("id"))
	if !ok {
		writeError(w, 404, "Item not found")
		return
	}
	owns, err := s.store.Owns(r.Context(), u.ID, it)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if !owns {
		writeError(w, 400, "Buy this first")
		return
	}
	if err := s.store.SetAvatar(r.Context(), u.ID, it.Asset); err != nil {
		s.internal(w, r, err)
		return
	}
	s.pushUsers([]string{u.ID})
	w.WriteHeader(http.StatusNoContent)
}

func fmtPts(c int64) string { return strconv.FormatFloat(pts(c), 'f', -1, 64) }

// ── Invites ──────────────────────────────────────────────────────────────

func (s *Server) referral(w http.ResponseWriter, r *http.Request, u *store.User) {
	friends, err := s.store.Friends(r.Context(), u.ID)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	earned, err := s.store.ReferralEarnings(r.Context(), u.ID)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	type friend struct {
		Name     string `json:"name"`
		JoinedAt int64  `json:"joinedAt"`
		Status   string `json:"status"`
	}
	list := make([]friend, len(friends))
	for i, f := range friends {
		status := "joined"
		if f.Qualified {
			status = "qualified"
		}
		list[i] = friend{f.Name, f.JoinedAt, status}
	}
	writeJSON(w, 200, struct {
		Code            string   `json:"code"`
		Link            string   `json:"link"`
		RewardPerFriend float64  `json:"rewardPerFriend"`
		FriendBonus     float64  `json:"friendBonus"`
		Friends         []friend `json:"friends"`
		PointsEarned    float64  `json:"pointsEarned"`
	}{u.ReferralCode, s.publicURL(r) + "/#/join?ref=" + url.QueryEscape(u.ReferralCode),
		pts(game.ReferralReward), pts(friendBonus), list, pts(earned)})
}

// publicURL is where players open the app: SKYVULT_PUBLIC_URL if set (do set it in production).
// Otherwise the page the request came from, then the request's host. A dev proxy such as
// Vite's rewrites Host to the backend's own address, so the page's address comes first.
// The link only goes back to the same player, so a forged header can only fool its sender.
func (s *Server) publicURL(r *http.Request) string {
	if s.cfg.PublicURL != "" {
		return strings.TrimRight(s.cfg.PublicURL, "/")
	}
	for _, h := range []string{r.Header.Get("Origin"), r.Header.Get("Referer")} {
		if u, err := url.Parse(h); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			return u.Scheme + "://" + u.Host
		}
	}
	scheme := "http"
	if r.TLS != nil || (s.cfg.TrustProxy && r.Header.Get("X-Forwarded-Proto") == "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
