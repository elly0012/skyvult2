package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/elly0012/skyvult2/server/internal/game"
)

type shopItem struct {
	ID       string  `json:"id"`
	Price    float64 `json:"price"`
	Owned    bool    `json:"owned"`
	Equipped bool    `json:"equipped"`
}

func shopByID(t *testing.T, c *client) map[string]shopItem {
	t.Helper()
	var items []shopItem
	if code := c.do("GET", "/api/shop", nil, &items); code != 200 {
		t.Fatalf("shop: %d", code)
	}
	out := map[string]shopItem{}
	for _, it := range items {
		out[it.ID] = it
	}
	return out
}

func TestShop(t *testing.T) {
	ts, _ := newServer(t)
	c := newClient(t, ts)
	signUp(t, c, "Pip", "pip@example.com")
	var e userResp

	items := shopByID(t, c)
	if len(items) != 6 || !items["avatars-cat"].Owned || !items["avatars-cat"].Equipped || !items["avatars-owl"].Owned || items["avatars-fox"].Owned || items["avatars-fox"].Price != 25 {
		t.Fatalf("new player's shop: %+v", items)
	}
	if code := newClient(t, ts).do("GET", "/api/shop", nil, nil); code != 401 {
		t.Fatalf("signed-out shop: %d", code)
	}

	// Free item: owned already, wearable straight away.
	if code := c.do("POST", "/api/shop/avatars-owl/buy", nil, &e); code != 409 {
		t.Fatalf("buy free item: %d", code)
	}
	if code := c.do("POST", "/api/shop/avatars-owl/equip", nil, &e); code != 204 {
		t.Fatalf("equip owl: %d %s", code, e.Error)
	}
	// Paid item: wear only after buying.
	if code := c.do("POST", "/api/shop/avatars-fox/equip", nil, &e); code != 400 || e.Error != "Buy this first" {
		t.Fatalf("equip unbought: %d %q", code, e.Error)
	}
	if code := c.do("POST", "/api/shop/avatars-fox/buy", nil, &e); code != 204 {
		t.Fatalf("buy fox: %d %s", code, e.Error)
	}
	if code := c.do("POST", "/api/shop/avatars-fox/buy", nil, &e); code != 409 || e.Error != "You already own this" {
		t.Fatalf("buy twice: %d %q", code, e.Error)
	}
	if code := c.do("POST", "/api/shop/avatars-fox/equip", nil, &e); code != 204 {
		t.Fatalf("equip fox: %d", code)
	}
	var me userResp
	c.do("GET", "/api/me", nil, &me)
	if me.Points != 75 {
		t.Fatalf("balance after fox: %v", me.Points)
	}
	if items := shopByID(t, c); !items["avatars-fox"].Owned || !items["avatars-fox"].Equipped || items["avatars-owl"].Equipped {
		t.Fatalf("after buying fox: %+v", items)
	}

	// 75 left: the 100-point elephant is out of reach, and nothing changes.
	if code := c.do("POST", "/api/shop/avatars-elephant/buy", nil, &e); code != 400 || e.Error != "You need 100 points for this" {
		t.Fatalf("too expensive: %d %q", code, e.Error)
	}
	if code := c.do("POST", "/api/shop/avatars-dragon/buy", nil, &e); code != 404 {
		t.Fatalf("unknown item: %d", code)
	}
	var wallet struct {
		Balance float64 `json:"balance"`
		Ledger  []struct {
			Kind   string  `json:"kind"`
			Label  string  `json:"label"`
			Amount float64 `json:"amount"`
		} `json:"ledger"`
	}
	c.do("GET", "/api/wallet", nil, &wallet)
	if wallet.Balance != 75 || len(wallet.Ledger) != 2 || wallet.Ledger[0].Kind != "shop" || wallet.Ledger[0].Label != "Avatar · Fox" || wallet.Ledger[0].Amount != -25 {
		t.Fatalf("ledger: %+v", wallet)
	}
}

type referralResp struct {
	Code            string  `json:"code"`
	Link            string  `json:"link"`
	RewardPerFriend float64 `json:"rewardPerFriend"`
	FriendBonus     float64 `json:"friendBonus"`
	Friends         []struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	} `json:"friends"`
	PointsEarned float64 `json:"pointsEarned"`
}

func TestReferral(t *testing.T) {
	ts, eng := newServer(t)
	host, friend := newClient(t, ts), newClient(t, ts)
	h := signUp(t, host, "Mika", "mika@example.com")

	var ref referralResp
	if code := host.do("GET", "/api/referral", nil, &ref); code != 200 {
		t.Fatalf("referral: %d", code)
	}
	if ref.Code != h.ReferralCode || !strings.HasSuffix(ref.Link, "/#/join?ref="+h.ReferralCode) || !strings.HasPrefix(ref.Link, ts.URL) ||
		ref.RewardPerFriend != 20 || ref.FriendBonus != 10 || len(ref.Friends) != 0 || ref.PointsEarned != 0 {
		t.Fatalf("fresh referral: %+v", ref)
	}

	var f userResp
	friend.do("POST", "/api/auth/signup", map[string]string{"name": "Juno", "email": "juno@example.com", "password": "hunter2hunter2", "referralCode": h.ReferralCode}, &f)
	host.do("GET", "/api/referral", nil, &ref)
	if len(ref.Friends) != 1 || ref.Friends[0].Name != "Juno" || ref.Friends[0].Status != "joined" || ref.PointsEarned != 0 {
		t.Fatalf("after friend joined: %+v", ref)
	}

	// The friend plays 4 up/down rounds; then the inviter gets 20.
	ctx := context.Background()
	for i := 0; i < game.QualifyRounds; i++ {
		sub, leave, _ := eng.Subscribe("calm", "")
		st := <-sub.C
		leave()
		var e userResp
		if code := friend.do("POST", "/api/rooms/calm/rounds/"+st.RoundID+"/prediction", map[string]string{"pick": "down"}, &e); code != 204 {
			t.Fatalf("round %d pick: %d %s", i, code, e.Error)
		}
		lock := time.UnixMilli(st.PhaseEndsAt)
		eng.Step(ctx, lock)
		eng.Step(ctx, lock.Add(game.LockedFor))
		eng.Step(ctx, lock.Add(game.LockedFor+game.ShowFor))
	}
	host.do("GET", "/api/referral", nil, &ref)
	if ref.Friends[0].Status != "qualified" || ref.PointsEarned != 20 {
		t.Fatalf("after 4 rounds: %+v", ref)
	}
	var me userResp
	host.do("GET", "/api/me", nil, &me)
	if me.Points != 120 {
		t.Fatalf("inviter balance: %v", me.Points)
	}
	// Behind a dev proxy that rewrites Host, the link follows the page the player is on.
	req, _ := http.NewRequest("GET", ts.URL+"/api/referral", nil)
	req.Header.Set("Referer", "http://192.168.1.20:5173/#/invite")
	res, err := host.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	json.NewDecoder(res.Body).Decode(&ref)
	res.Body.Close()
	if ref.Link != "http://192.168.1.20:5173/#/join?ref="+h.ReferralCode {
		t.Fatalf("link from the page's address: %q", ref.Link)
	}

	// The invite page needs a signed-in player.
	if code := newClient(t, ts).do("GET", "/api/referral", nil, nil); code != 401 {
		t.Fatalf("signed out: %d", code)
	}
}
