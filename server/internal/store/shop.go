package store

import (
	"context"
	"database/sql"
)

const shopSchema = `
CREATE TABLE IF NOT EXISTS user_items (
  user_id TEXT NOT NULL REFERENCES users(id),
  item_id TEXT NOT NULL,
  bought_at INTEGER NOT NULL,
  PRIMARY KEY (user_id, item_id)
);
`

// ShopItem is an avatar for sale. Prices are fixed, in hundredths; 0 means every player owns it.
type ShopItem struct {
	ID    string
	Kind  string
	Name  string
	Asset string
	Price int64
}

// Shop is the avatar shop (the same items and prices as the front end's mock).
var Shop = []ShopItem{
	{ID: "avatars-cat", Kind: "avatar", Name: "Cat", Asset: "avatars-cat", Price: 0},
	{ID: "avatars-owl", Kind: "avatar", Name: "Owl", Asset: "avatars-owl", Price: 0},
	{ID: "avatars-fox", Kind: "avatar", Name: "Fox", Asset: "avatars-fox", Price: 2500},
	{ID: "avatars-frog", Kind: "avatar", Name: "Frog", Asset: "avatars-frog", Price: 4000},
	{ID: "avatars-lion", Kind: "avatar", Name: "Lion", Asset: "avatars-lion", Price: 6000},
	{ID: "avatars-elephant", Kind: "avatar", Name: "Elephant", Asset: "avatars-elephant", Price: 10000},
}

func ShopItemByID(id string) (ShopItem, bool) {
	for _, it := range Shop {
		if it.ID == id {
			return it, true
		}
	}
	return ShopItem{}, false
}

// OwnedItems lists the paid items a player has bought (free ones are always owned).
func (s *Store) OwnedItems(ctx context.Context, userID string) (map[string]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT item_id FROM user_items WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (s *Store) Owns(ctx context.Context, userID string, it ShopItem) (bool, error) {
	if it.Price == 0 {
		return true, nil
	}
	var one int
	err := s.DB.QueryRowContext(ctx, `SELECT 1 FROM user_items WHERE user_id = ? AND item_id = ?`, userID, it.ID).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

// BuyItem debits the price and records the item, in one transaction. No refunds.
// Returns ErrDuplicate if already owned and ErrNotEnough if the player can't afford it.
func (s *Store) BuyItem(ctx context.Context, userID string, it ShopItem, now int64) error {
	if it.Price == 0 {
		return ErrDuplicate
	}
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_items (user_id, item_id, bought_at) VALUES (?,?,?)`, userID, it.ID, now); err != nil {
			if isUnique(err) {
				return ErrDuplicate
			}
			return err
		}
		_, err := Credit(ctx, tx, userID, -it.Price, "shop", "Avatar · "+it.Name, now)
		return err
	})
}

func (s *Store) SetAvatar(ctx context.Context, userID, asset string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE users SET avatar = ? WHERE id = ?`, asset, userID)
	return err
}

type Friend struct {
	Name      string
	JoinedAt  int64
	Qualified bool
}

// Friends are the players who signed up with this player's invite code, newest first.
func (s *Store) Friends(ctx context.Context, userID string) ([]Friend, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT name, created_at, referral_rewarded FROM users WHERE referred_by = ? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Friend{}
	for rows.Next() {
		var f Friend
		if err := rows.Scan(&f.Name, &f.JoinedAt, &f.Qualified); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// ReferralEarnings is what the invite rewards have actually paid this player, from the ledger.
func (s *Store) ReferralEarnings(ctx context.Context, userID string) (int64, error) {
	var n int64
	err := s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount), 0) FROM ledger WHERE user_id = ? AND kind = 'referral' AND label = 'Invite reward'`, userID).Scan(&n)
	return n, err
}
