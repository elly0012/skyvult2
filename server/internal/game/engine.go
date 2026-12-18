// Package game runs the rounds. The server alone decides when a round locks, the open value
// and the close value; a pick is accepted only while the round is open by the server's clock.
//
// Each room cycles open (10 s) → locked (12 s) → settled (4 s). The open value is the chart
// value at the tick the round locks, never at click time (see API.md, "late-pick edge").
package game

import (
	"context"
	crand "crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"strconv"
	"sync"
	"time"

	"github.com/elly0012/skyvult2/server/internal/store"
)

const (
	TickEvery = 400 * time.Millisecond
	OpenFor   = 10 * time.Second
	LockedFor = 12 * time.Second
	ShowFor   = 4 * time.Second
	MaxTicks  = 90

	// Middle is where every chart is pulled back toward. Players are told (How scoring works),
	// and it's drawn on the chart: reading the pull is the skill in the game.
	Middle = 100.0
	// FarFromMiddle is "far" in units of a room's volatility: about one standard deviation of
	// where the chart sits (vol·√(1/3)/√(1−0.99²) ≈ 4.1·vol), so roughly a third of the time.
	FarFromMiddle = 4.1

	QualifyRounds  = 4    // up/down rounds a referred friend plays before the inviter is rewarded
	ReferralReward = 2000 // 20 pts to the inviter
)

type Tick struct {
	T int64   `json:"t"`
	V float64 `json:"v"`
}

type Result struct {
	CloseValue float64 `json:"closeValue"`
	Outcome    string  `json:"outcome"`
	MyDelta    float64 `json:"myDelta"`
}

// RoundState is what /ws/rooms/:id sends: a full object every time, personalised per viewer.
type RoundState struct {
	RoomID       string   `json:"roomId"`
	RoundID      string   `json:"roundId"`
	RoundIndex   int      `json:"roundIndex"`
	RoundsTotal  int      `json:"roundsTotal"`
	Phase        string   `json:"phase"`
	PhaseEndsAt  int64    `json:"phaseEndsAt"`
	ServerNow    int64    `json:"serverNow"`
	OpenValue    *float64 `json:"openValue"`
	LockedAt     *int64   `json:"lockedAt"`
	Ticks        []Tick   `json:"ticks"`
	Participants int      `json:"participants"`
	PointsAtRisk float64  `json:"pointsAtRisk"`
	// The room's split so far (saved picks; passes not counted), for the live crowd odds:
	// winners split the losers' stakes, so a side's win pays 1 + other side ÷ this side.
	Up     int     `json:"up"`
	Down   int     `json:"down"`
	Middle float64 `json:"middle"`
	MyPick *string `json:"myPick"`
	Result *Result `json:"result"`

	// Encoded is this state as JSON, made once per broadcast for everyone who sees the same
	// thing (most viewers do), so the live feeds don't each encode it again.
	Encoded []byte `json:"-"`
}

type pick struct {
	choice  string // up | down | pass
	stake   int64
	pending bool // being saved: holds the player's place, but doesn't show or count yet
	// towardFar: picked toward Middle while the chart was more than FarFromMiddle of the
	// room's spread away from it (the "Read the pull" mission).
	towardFar bool
}

type round struct {
	id          string
	index       int
	phase       string
	phaseEndsAt int64
	openValue   float64
	lockedAt    int64
	closeValue  float64
	outcome     string
	picks       map[string]pick
	deltas      map[string]int64
	staked      int64 // sum of picks' stakes, kept as picks arrive
	ups, downs  int   // saved up / down picks, kept as picks arrive
	pending     int   // picks still being saved; the round settles only once there are none
	settling    bool  // the result is decided and being saved
}

type sim struct {
	room  store.Room
	value float64
	ticks []Tick
	round round
	subs  map[*Sub]struct{}
	// Viewer counts kept as people come and go: signed-in players count once however many
	// tabs they have open.
	users map[string]int
	anon  int
}

// Sub is one live viewer of a room. Messages are full snapshots, so a slow viewer just
// misses intermediate ones (the buffer never blocks the engine).
type Sub struct {
	UserID string // "" when signed out
	C      chan RoundState
}

type Engine struct {
	store *store.Store
	log   *slog.Logger
	rnd   *rand.Rand

	mu    sync.Mutex
	rooms map[string]*sim
	order []string

	// Saving a round's result runs outside mu, so the charts keep moving and picks in
	// other rooms keep going while it's written. saves tracks the ones in flight.
	saves sync.WaitGroup

	// UsersChanged is called (outside the lock) with players whose balance or badges changed.
	UsersChanged func(ids []string)
	// InviteRewarded is called (outside the lock) when an invited friend qualifies.
	InviteRewarded func(inviterID, friendID, friendName string)
	// Problem is called (outside the lock) with a short, team-facing description of a failure.
	Problem func(msg string)
}

type reward struct{ inviter, friendID, friend string }

func New(st *store.Store, log *slog.Logger) *Engine {
	// ChaCha8, seeded from the OS: a player who records every chart value still can't work out the
	// generator's state and predict the next move (a plain PCG's state can be recovered that way).
	var seed [32]byte
	crand.Read(seed[:])                                                                                 // never fails on supported platforms (Go 1.24+ crashes rather than return an error)
	return &Engine{store: st, log: log, rnd: rand.New(rand.NewChaCha8(seed)), rooms: map[string]*sim{}} // #nosec G404 -- ChaCha8 is a CSPRNG
}

// Load reads the rooms, refunds picks from rounds a previous run never settled, and seeds each chart.
func (e *Engine) Load(ctx context.Context, now time.Time) error {
	refunded, err := e.store.RefundUnsettled(ctx, now.UnixMilli())
	if err != nil {
		return fmt.Errorf("refund unsettled picks: %w", err)
	}
	if len(refunded) > 0 {
		e.log.Warn("refunded stakes from rounds cut short by a restart", "players", len(refunded))
	}
	rooms, err := e.store.Rooms(ctx)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	ms := now.UnixMilli()
	for _, r := range rooms {
		s := &sim{room: r, value: 100, subs: map[*Sub]struct{}{}, users: map[string]int{}}
		for i := MaxTicks; i > 0; i-- {
			s.value = e.step(s.value, r.Volatility)
			s.ticks = append(s.ticks, Tick{T: ms - int64(i)*TickEvery.Milliseconds(), V: s.value})
		}
		s.round = e.newRound(1, ms)
		e.rooms[r.ID] = s
		e.order = append(e.order, r.ID)
	}
	return nil
}

// Run ticks every room until ctx ends.
func (e *Engine) Run(ctx context.Context) {
	t := time.NewTicker(TickEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			e.saves.Wait() // results being saved still finish (their own timeout bounds them)
			return
		case now := <-t.C:
			e.tick(ctx, now)
		}
	}
}

func (e *Engine) newRound(index int, now int64) round {
	return round{
		id: store.NewID("r"), index: index, phase: "open", phaseEndsAt: now + OpenFor.Milliseconds(),
		picks: map[string]pick{}, deltas: map[string]int64{},
	}
}

// step moves the fictional chart: a random walk with a gentle pull back toward 100.
func (e *Engine) step(v, vol float64) float64 {
	drift := (Middle - v) * 0.01
	return math.Max(1, round2(v+drift+(e.rnd.Float64()-0.5)*2*vol))
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// Step advances every room to time now, like a tick, and returns once any results it decided
// are saved and shown. Tests use it to move time on; Run ticks without waiting.
func (e *Engine) Step(ctx context.Context, at time.Time) {
	e.tick(ctx, at)
	e.saves.Wait()
}

// tick advances every room to time now and sends each viewer a fresh snapshot. A round that
// ends has its result decided here, at this tick's chart value, and saved in the background.
func (e *Engine) tick(ctx context.Context, at time.Time) {
	now := at.UnixMilli()
	e.mu.Lock()
	for _, id := range e.order {
		s := e.rooms[id]
		s.value = e.step(s.value, s.room.Volatility)
		s.ticks = append(s.ticks, Tick{T: now, V: s.value})
		if len(s.ticks) > MaxTicks {
			s.ticks = append([]Tick(nil), s.ticks[len(s.ticks)-MaxTicks:]...)
		}
		r := &s.round
		switch {
		case r.phase == "open" && now >= r.phaseEndsAt:
			// Lock and take the open value in the same tick (API.md, "Round timing for the entry marker").
			r.phase, r.phaseEndsAt, r.openValue, r.lockedAt = "locked", now+LockedFor.Milliseconds(), s.value, now
		case r.phase == "locked" && now >= r.phaseEndsAt && !r.settling && r.pending == 0:
			res := e.decide(s, now)
			e.saves.Add(1)
			go e.save(ctx, s, res, at)
		case r.phase == "settled" && now >= r.phaseEndsAt && !s.room.Paused:
			next := r.index + 1
			if next > s.room.RoundsPerSession {
				next = 1
			}
			s.round = e.newRound(next, now)
		}
		e.broadcast(s, now)
	}
	e.mu.Unlock()
}

// Payout splits the losers' stakes evenly among the winners (rounded down to 0.01 pt, so
// the house never pays out more than was staked). A loss forfeits the stake; flat returns it.
func Payout(outcome, choice string, stake int64, winners, losers int) int64 {
	if choice == "pass" || outcome == "flat" {
		return 0
	}
	if choice != outcome {
		return -stake
	}
	return int64(losers) * stake / int64(winners)
}

// outcome is a round's decided result and a copy of what's needed to save it, so the save can
// run without the engine lock.
type outcome struct {
	room      store.Room
	round     store.SettledRound
	picks     map[string]pick
	deltas    map[string]int64
	decidedAt int64
}

// decide fixes the result at this tick's chart value and works out every payout. It only
// touches memory (the caller holds mu); save writes it.
func (e *Engine) decide(s *sim, now int64) outcome {
	r := &s.round
	r.closeValue = s.value
	switch {
	case r.closeValue > r.openValue:
		r.outcome = "up"
	case r.closeValue < r.openValue:
		r.outcome = "down"
	default:
		r.outcome = "flat"
	}
	up, down := 0, 0
	for _, p := range r.picks {
		switch p.choice {
		case "up":
			up++
		case "down":
			down++
		}
	}
	winners, losers := up, down
	if r.outcome == "down" {
		winners, losers = down, up
	}
	o := outcome{
		room: s.room,
		round: store.SettledRound{
			ID: r.id, RoomID: s.room.ID, RoundIndex: r.index, OpenValue: r.openValue, CloseValue: r.closeValue,
			Outcome: r.outcome, Up: up, Down: down, LockedAt: r.lockedAt, SettledAt: now,
		},
		picks:     make(map[string]pick, len(r.picks)),
		deltas:    make(map[string]int64, len(r.picks)),
		decidedAt: now,
	}
	for uid, p := range r.picks {
		o.picks[uid] = p
		o.deltas[uid] = Payout(r.outcome, p.choice, p.stake, winners, losers)
	}
	r.settling = true
	return o
}

// save writes a decided result in one transaction, without the engine lock, then shows it.
// If the save fails the picks stay unsettled in the database, are refunded on the next
// start, and the result is shown with no gains or losses.
func (e *Engine) save(ctx context.Context, s *sim, o outcome, decided time.Time) {
	defer e.saves.Done()
	// A shutdown mustn't cut a result off halfway: finish it, within a time limit.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	changed, rewards, err := e.write(ctx, o)
	if err != nil {
		e.log.Error("settle failed", "room", o.room.ID, "round", o.round.ID, "err", err)
		o.deltas, changed, rewards = map[string]int64{}, nil, nil
	}

	e.mu.Lock()
	if r := &s.round; r.id == o.round.ID {
		r.deltas = o.deltas
		r.settling = false
		// The result shows until the round's fixed end, so rounds keep their 26 s rhythm.
		r.phase, r.phaseEndsAt = "settled", o.decidedAt+ShowFor.Milliseconds()
		e.broadcast(s, o.decidedAt+time.Since(decided).Milliseconds())
	}
	e.mu.Unlock()

	if err != nil && e.Problem != nil {
		e.Problem(fmt.Sprintf("A round in %s couldn't be saved; its picks will be refunded at the next restart. %v", o.room.Name, err))
	}
	if len(changed) > 0 && e.UsersChanged != nil {
		e.UsersChanged(changed)
	}
	if e.InviteRewarded != nil {
		for _, r := range rewards {
			e.InviteRewarded(r.inviter, r.friendID, r.friend)
		}
	}
}

func (e *Engine) write(ctx context.Context, o outcome) (changed []string, rewards []reward, err error) {
	now := o.decidedAt
	side := map[string]int{}
	for _, p := range o.picks {
		side[p.choice]++
	}
	err = e.store.Tx(ctx, func(tx *sql.Tx) error {
		for uid, p := range o.picks {
			delta := o.deltas[uid]
			if back := p.stake + delta; back > 0 {
				label := "Stake returned · " + o.room.Name
				if delta > 0 {
					label = "Won · " + o.room.Name
				}
				if _, err := store.Credit(ctx, tx, uid, back, "round", label, now); err != nil {
					return fmt.Errorf("credit %s: %w", uid, err)
				}
			}
			if err := store.SettlePick(ctx, tx, o.round.ID, uid, delta); err != nil {
				return err
			}
			if p.choice == "pass" {
				if done, err := store.ProgressMissions(ctx, tx, uid, store.CallInfo{Choice: "pass"}, now); err != nil {
					return err
				} else if len(done) > 0 {
					changed = append(changed, uid)
				}
				continue
			}
			if err := store.AddScore(ctx, tx, uid, delta, now); err != nil {
				return err
			}
			changed = append(changed, uid)
			if _, err := store.AddBadge(ctx, tx, uid, "First pick"); err != nil {
				return err
			}
			result := 0
			if o.round.Outcome != "flat" {
				result = -1
				if p.choice == o.round.Outcome {
					result = 1
				}
			}
			call, err := store.RecordCall(ctx, tx, uid, result, now)
			if err != nil {
				return err
			}
			if err := store.LeagueCall(ctx, tx, uid, result, now); err != nil {
				return err
			}
			other := map[string]string{"up": "down", "down": "up"}[p.choice]
			if _, err := store.ProgressMissions(ctx, tx, uid, store.CallInfo{Choice: p.choice, Result: result,
				Minority: side[p.choice] < side[other], TowardFar: p.towardFar, Streak: call.Streak}, now); err != nil {
				return err
			}
			if inviter, friend, err := e.maybeRewardInviter(ctx, tx, uid, now); err != nil {
				return err
			} else if inviter != "" {
				changed = append(changed, inviter)
				rewards = append(rewards, reward{inviter, uid, friend})
			}
		}
		return store.InsertRound(ctx, tx, o.round)
	})
	return changed, rewards, err
}

// The inviter gets their reward once the friend has played QualifyRounds up/down rounds,
// not at sign-up, so making throwaway accounts earns nothing by itself.
func (e *Engine) maybeRewardInviter(ctx context.Context, tx *sql.Tx, uid string, now int64) (inviter, friend string, err error) {
	var rewarded bool
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(referred_by, ''), referral_rewarded, name FROM users WHERE id = ?`, uid).Scan(&inviter, &rewarded, &friend)
	if err != nil || inviter == "" || rewarded {
		return "", "", err
	}
	n, err := store.PlayedRounds(ctx, tx, uid)
	if err != nil || n < QualifyRounds {
		return "", "", err
	}
	if ok, err := store.MarkReferralRewarded(ctx, tx, uid); err != nil || !ok {
		return "", "", err
	}
	if _, err := store.Credit(ctx, tx, inviter, ReferralReward, "referral", "Invite reward", now); err != nil {
		return "", "", err
	}
	return inviter, friend, nil
}

var (
	ErrNoRoom    = errors.New("Room not found")
	ErrPaused    = errors.New("This room is paused")
	ErrClosed    = errors.New("Round is no longer open")
	ErrPicked    = errors.New("You already chose for this round")
	ErrNotEnough = errors.New("Not enough points — claim your daily points in the Wallet")
	ErrBadPick   = errors.New("Pick up, down or pass")
	ErrSuspended = errors.New("Your account is suspended")
)

// Predict records a pick for the open round, debiting the stake now. Late picks are refused
// by the server clock, even if the lock tick hasn't run yet.
func (e *Engine) Predict(ctx context.Context, u *store.User, roomID, roundID, choice string, at time.Time) error {
	if choice != "up" && choice != "down" && choice != "pass" {
		return ErrBadPick
	}
	if u.Status != "active" {
		return ErrSuspended
	}
	now := at.UnixMilli()
	e.mu.Lock()
	s, ok := e.rooms[roomID]
	if !ok {
		e.mu.Unlock()
		return ErrNoRoom
	}
	if s.room.Paused {
		e.mu.Unlock()
		return ErrPaused
	}
	r := &s.round
	if r.id != roundID || r.phase != "open" || now >= r.phaseEndsAt {
		e.mu.Unlock()
		return ErrClosed
	}
	if _, done := r.picks[u.ID]; done {
		e.mu.Unlock()
		return ErrPicked
	}
	var stake int64
	if choice != "pass" {
		stake = s.room.Stake
	}
	// Hold the player's place, then save without the lock: the database is shared by every
	// room, and the charts shouldn't wait on it. The round doesn't settle while a pick is
	// being saved, so the pick is either in the result or refused.
	far := FarFromMiddle * s.room.Volatility
	towardFar := (choice == "up" && s.value < Middle-far) || (choice == "down" && s.value > Middle+far)
	r.picks[u.ID] = pick{choice: choice, stake: stake, pending: true, towardFar: towardFar}
	r.pending++
	roomName := s.room.Name
	e.mu.Unlock()

	err := e.store.Tx(ctx, func(tx *sql.Tx) error {
		if stake > 0 {
			if _, err := store.Credit(ctx, tx, u.ID, -stake, "round", "Stake · "+roomName, now); err != nil {
				return err
			}
		}
		return store.InsertPick(ctx, tx, roundID, u.ID, roomID, choice, stake, now)
	})

	e.mu.Lock()
	defer e.mu.Unlock()
	r = &s.round // still this round: it can't settle while the pick is pending
	r.pending--
	if err != nil {
		delete(r.picks, u.ID)
	}
	switch {
	case errors.Is(err, store.ErrNotEnough):
		return ErrNotEnough
	case errors.Is(err, store.ErrAlreadyPicked):
		return ErrPicked
	case err != nil:
		return err
	}
	r.picks[u.ID] = pick{choice: choice, stake: stake, towardFar: towardFar}
	r.staked += stake
	switch choice {
	case "up":
		r.ups++
	case "down":
		r.downs++
	}
	// Only the player who picked needs to see it straight away (their screen waits for it).
	// Everyone else gets the new count with the next tick, at most 400 ms later: sending the
	// whole room an update per pick made a busy round cost viewers × picks updates.
	for sub := range s.subs {
		if sub.UserID == u.ID {
			e.sendTo(sub, e.stateFor(s, u.ID, now))
		}
	}
	return nil
}

// Subscribe adds a viewer and sends them the current snapshot straight away, so a
// (re)connecting client never waits for the next tick (API.md, "WebSocket join race").
func (e *Engine) Subscribe(roomID, userID string) (*Sub, func(), error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.rooms[roomID]
	if !ok {
		return nil, nil, ErrNoRoom
	}
	sub := &Sub{UserID: userID, C: make(chan RoundState, 4)}
	s.subs[sub] = struct{}{}
	if userID == "" {
		s.anon++
	} else {
		s.users[userID]++
	}
	sub.C <- e.stateFor(s, userID, time.Now().UnixMilli())
	return sub, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if _, ok := s.subs[sub]; !ok {
			return
		}
		delete(s.subs, sub)
		if userID == "" {
			s.anon--
		} else if s.users[userID]--; s.users[userID] <= 0 {
			delete(s.users, userID)
		}
	}, nil
}

// broadcast sends every viewer the current state. Viewers who see the same thing (same pick,
// same result) share one encoded message: a room has a handful of variants, not one per viewer.
func (e *Engine) broadcast(s *sim, now int64) {
	base := e.sharedState(s, now)
	encoded := map[string][]byte{}
	for sub := range s.subs {
		st := e.personal(s, base, sub.UserID)
		key := "-"
		if st.MyPick != nil {
			key = *st.MyPick
		}
		if st.Result != nil {
			key += "|" + strconv.FormatFloat(st.Result.MyDelta, 'f', -1, 64)
		}
		b, ok := encoded[key]
		if !ok {
			var err error
			if b, err = json.Marshal(st); err != nil {
				e.log.Error("encode round state", "err", err)
				return
			}
			encoded[key] = b
		}
		st.Encoded = b
		e.sendTo(sub, st)
	}
}

func (e *Engine) sendTo(sub *Sub, st RoundState) {
	select {
	case sub.C <- st:
	default: // viewer is behind; the next snapshot replaces this one
	}
}

func (s *sim) viewers() int { return len(s.users) + s.anon }

func (e *Engine) stateFor(s *sim, userID string, now int64) RoundState {
	return e.personal(s, e.sharedState(s, now), userID)
}

// sharedState is the part of the state that's the same for every viewer.
func (e *Engine) sharedState(s *sim, now int64) RoundState {
	r := &s.round
	st := RoundState{
		RoomID: s.room.ID, RoundID: r.id, RoundIndex: r.index, RoundsTotal: s.room.RoundsPerSession,
		Phase: r.phase, PhaseEndsAt: r.phaseEndsAt, ServerNow: now,
		Ticks:        s.ticks,
		Participants: max(s.viewers(), len(r.picks)),
		PointsAtRisk: float64(r.staked) / 100,
		Up:           r.ups,
		Down:         r.downs,
		Middle:       Middle,
	}
	if r.phase != "open" {
		ov, la := r.openValue, r.lockedAt
		st.OpenValue, st.LockedAt = &ov, &la
	}
	return st
}

// personal adds what only this viewer sees: their pick and their result.
func (e *Engine) personal(s *sim, st RoundState, userID string) RoundState {
	r := &s.round
	if p, ok := r.picks[userID]; ok && userID != "" && !p.pending {
		c := p.choice
		st.MyPick = &c
	}
	if r.phase == "settled" {
		st.Result = &Result{CloseValue: r.closeValue, Outcome: r.outcome, MyDelta: float64(r.deltas[userID]) / 100}
	}
	return st
}

// RoomInfo is a room as listed to players, with its live viewer count.
type RoomInfo struct {
	store.Room
	Participants int
}

func (e *Engine) Rooms() []RoomInfo {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]RoomInfo, 0, len(e.order))
	for _, id := range e.order {
		s := e.rooms[id]
		out = append(out, RoomInfo{Room: s.room, Participants: s.viewers()})
	}
	return out
}

func (e *Engine) HasRoom(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.rooms[id]
	return ok
}

// SetPaused stops a room after its current round: the round in play settles as usual,
// then no new round starts until the room is resumed. New picks are refused while paused.
func (e *Engine) SetPaused(roomID string, paused bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.rooms[roomID]
	if !ok {
		return ErrNoRoom
	}
	s.room.Paused = paused
	return nil
}

// ActiveNow is how many people are watching any room right now.
func (e *Engine) ActiveNow() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	seen := map[string]bool{}
	anon := 0
	for _, s := range e.rooms {
		for id := range s.users {
			seen[id] = true
		}
		anon += s.anon
	}
	return len(seen) + anon
}
