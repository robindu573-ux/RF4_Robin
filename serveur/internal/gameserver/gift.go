package gameserver

import (
	"context"

	"rf4server/internal/store"
)

// GrantCoinsOnce crédite un joueur une seule fois par cadeau. Un joueur qui n'a
// pas encore de profil n'est pas marqué : il recevra le cadeau plus tard.
func GrantCoinsOnce(ctx context.Context, db *store.DB, uid, coins int64, gift string) (bool, error) {
	tx, err := db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM profile WHERE uid=?`, uid).Scan(&n); err != nil || n == 0 {
		return false, err
	}
	res, err := store.KVInsertMarkerTx(ctx, tx, "boost:cadeau:"+gift)
	if err != nil {
		return false, err
	}
	if added, err := res.RowsAffected(); err != nil || added == 0 {
		return false, err
	}
	if err := applyWalletTx(ctx, tx, uid, coins*100, 0, "gift", "", "", gift); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
