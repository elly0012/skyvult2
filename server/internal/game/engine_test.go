package game

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/elly0012/skyvult2/server/internal/store"
)

func TestPayout(t *testing.T) {
	cases := []struct {
		name            string
		outcome, choice string
		stake           int64
		winners, losers int
		want            int64
	}{
		{"winner splits losers' stakes", "up", "up", 60, 2, 3, 90},
		{"rounds down to 0.01 pt", "up", "up", 100, 3, 1, 33},
		{"loser forfeits", "up", "down", 60, 2, 3, -60},
		{"flat returns stake", "flat", "up", 60, 2, 3, 0},
		{"pass is free", "up", "pass", 0, 2, 3, 0},
		{"nobody to win from", "down", "down", 250, 4, 0, 0},
	}
	for _, c := range cases {
		if got := Payout(c.outcome, c.choice, c.stake, c.winners, c.losers); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}

func newTestEngine(t *testing.T) (*Engine, *store.Store, time.Time) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	start := time.UnixMilli(1_800_000_000_000)
	if err := e.Load(context.Background(), start); err != nil {
		t.Fatal(err)
	}
	return e, st, start
}

func addUser(t *testing.T, st *store.Store, points int64) *store.User {
	t.Helper()
	ctx := context.Background()
	u := &store.User{ID: store.NewID("u"), Name: "Test", Email: store.NewID("e") + "@x.io", PassHash: "x", Role: "player",
		Badges: []string{}, Avatar: "avatars-cat", ReferralCode: store.NewID("c"), Status: "active"}
	err := st.Tx(ctx, func(tx *sql.Tx) error {
		if err := store.InsertUser(ctx, tx, u); err != nil {
			return err
		}
		_, err := store.Credit(ctx, tx, u.ID, points, "signup", "Welcome points", 0)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	u, _ = st.UserByID(ctx, u.ID)
	return u
}

func points(t *testing.T, st *store.Store, id string) int64 {
	u, err := st.UserByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return u.Points
}

func TestRoundLifecycle(t *testing.T) {
	e, st, start := newTestEngine(t)
	ctx := context.Background()
	alice := addUser(t, st, 10000)
	bob := addUser(t, st, 10000)
	carol := addUser(t, st, 10000)

	sub, leave, err := e.Subscribe("demo", alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer leave()
	first := <-sub.C
	if first.Phase != "open" || first.OpenValue != nil || first.MyPick != nil || len(first.Ticks) != MaxTicks {
		t.Fatalf("snapshot on subscribe: %+v", first)
	}
	roundID := first.RoundID

	at := start.Add(time.Second)
	if err := e.Predict(ctx, alice, "demo", roundID, "up", at); err != nil {
		t.Fatal(err)
	}
	if err := e.Predict(ctx, bob, "demo", roundID, "down", at); err != nil {
		t.Fatal(err)
	}
	if err := e.Predict(ctx, carol, "demo", roundID, "pass", at); err != nil {
		t.Fatal(err)
	}
	if err := e.Predict(ctx, alice, "demo", roundID, "down", at); !errors.Is(err, ErrPicked) {
		t.Fatalf("second pick: %v", err)
	}
	if got := points(t, st, alice.ID); got != 10000-60 {
		t.Fatalf("stake not debited at pick time: %d", got)
	}
	if got := points(t, st, carol.ID); got != 10000 {
		t.Fatalf("pass cost points: %d", got)
	}

	// The lock is decided by the server clock: a pick at phaseEndsAt is late even before the lock tick runs.
	late := addUser(t, st, 10000)
	if err := e.Predict(ctx, late, "demo", roundID, "up", start.Add(OpenFor)); !errors.Is(err, ErrClosed) {
		t.Fatalf("late pick: %v", err)
	}

	// Lock: open value and lockedAt are set in the same tick.
	e.Step(ctx, start.Add(OpenFor))
	locked := drain(sub)
	if locked.Phase != "locked" || locked.OpenValue == nil || locked.LockedAt == nil || *locked.LockedAt != start.Add(OpenFor).UnixMilli() {
		t.Fatalf("lock: %+v", locked)
	}
	if locked.PointsAtRisk != 1.2 || locked.MyPick == nil || *locked.MyPick != "up" {
		t.Fatalf("locked state: risk %v pick %v", locked.PointsAtRisk, locked.MyPick)
	}

	e.Step(ctx, start.Add(OpenFor+LockedFor))
	done := drain(sub)
	if done.Phase != "settled" || done.Result == nil {
		t.Fatalf("settle: %+v", done)
	}
	a, b, c := points(t, st, alice.ID), points(t, st, bob.ID), points(t, st, carol.ID)
	switch done.Result.Outcome {
	case "up":
		if a != 10060 || b != 9940 || done.Result.MyDelta != 0.6 {
			t.Fatalf("up: alice %d bob %d delta %v", a, b, done.Result.MyDelta)
		}
	case "down":
		if a != 9940 || b != 10060 || done.Result.MyDelta != -0.6 {
			t.Fatalf("down: alice %d bob %d delta %v", a, b, done.Result.MyDelta)
		}
	case "flat":
		if a != 10000 || b != 10000 {
			t.Fatalf("flat: alice %d bob %d", a, b)
		}
	}
	if c != 10000 {
		t.Fatalf("carol passed but has %d", c)
	}

	hist, err := st.History(ctx, alice.ID, 10)
	if err != nil || len(hist) != 1 || hist[0].Pick != "up" {
		t.Fatalf("history: %+v %v", hist, err)
	}
	log, err := st.RoundLog(ctx, "demo", bob.ID, 10)
	if err != nil || len(log) != 1 || log[0].Up != 1 || log[0].Down != 1 || log[0].MyPick != "down" {
		t.Fatalf("round log: %+v %v", log, err)
	}
	u, _ := st.UserByID(ctx, alice.ID)
	if len(u.Badges) != 1 || u.Badges[0] != "First pick" {
		t.Fatalf("badges: %v", u.Badges)
	}

	// After the result is shown, the next round starts.
	e.Step(ctx, start.Add(OpenFor+LockedFor+ShowFor))
	next := drain(sub)
	if next.Phase != "open" || next.RoundIndex != 2 || next.RoundID == roundID || next.MyPick != nil {
		t.Fatalf("next round: %+v", next)
	}
}

func TestNotEnoughPoints(t *testing.T) {
	e, st, start := newTestEngine(t)
	poor := addUser(t, st, 50) // 0.50 pts; Demo stake is 0.60
	_, leave, _ := e.Subscribe("demo", "")
	defer leave()
	roundID := e.rooms["demo"].round.id
	if err := e.Predict(context.Background(), poor, "demo", roundID, "up", start); !errors.Is(err, ErrNotEnough) {
		t.Fatalf("got %v", err)
	}
	if p := points(t, st, poor.ID); p != 50 {
		t.Fatalf("balance changed: %d", p)
	}
}

// A restart mid-round must give stakes back, not swallow them.
func TestRestartRefundsOpenStakes(t *testing.T) {
	e, st, start := newTestEngine(t)
	ctx := context.Background()
	u := addUser(t, st, 10000)
	if err := e.Predict(ctx, u, "storm", e.rooms["storm"].round.id, "down", start); err != nil {
		t.Fatal(err)
	}
	if p := points(t, st, u.ID); p != 9750 {
		t.Fatalf("after stake: %d", p)
	}
	e2 := New(st, e.log)
	if err := e2.Load(ctx, start.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if p := points(t, st, u.ID); p != 10000 {
		t.Fatalf("after restart: %d", p)
	}
	ledger, _ := st.Ledger(ctx, u.ID, 10)
	if ledger[0].Amount != 250 || ledger[0].Balance != 10000 {
		t.Fatalf("refund ledger row: %+v", ledger[0])
	}
}

func TestInviterRewardedAfterFourRounds(t *testing.T) {
	e, st, start := newTestEngine(t)
	ctx := context.Background()
	inviter := addUser(t, st, 10000)
	friend := addUser(t, st, 10000)
	if _, err := st.DB.Exec(`UPDATE users SET referred_by = ? WHERE id = ?`, inviter.ID, friend.ID); err != nil {
		t.Fatal(err)
	}
	now := start
	roundLen := OpenFor + LockedFor + ShowFor
	for i := 1; i <= QualifyRounds; i++ {
		if err := e.Predict(ctx, friend, "calm", e.rooms["calm"].round.id, "up", now); err != nil {
			t.Fatal(err)
		}
		e.Step(ctx, now.Add(OpenFor))
		e.Step(ctx, now.Add(OpenFor+LockedFor))
		want := int64(10000)
		if i == QualifyRounds {
			want += ReferralReward
		}
		if p := points(t, st, inviter.ID); p != want {
			t.Fatalf("after round %d inviter has %d, want %d", i, p, want)
		}
		now = now.Add(roundLen)
		e.Step(ctx, now)
	}
}

func drain(s *Sub) RoundState {
	var last RoundState
	for {
		select {
		case st := <-s.C:
			last = st
		default:
			return last
		}
	}
}
