package gameserver

import (
	"context"
	"database/sql"
	"errors"

	"rf4server/internal/store"
)

// Gift est un cadeau unique : des pièces, un niveau minimal, les
// compétences à 100 %, ou plusieurs à la fois.
type Gift struct {
	ID    string
	Coins int64
	Level int64
	// Skills met toutes les compétences au maximum.
	Skills bool
}

// GrantOnce donne un cadeau une seule fois à un joueur. Un joueur qui n'a
// pas encore de profil n'est pas marqué : il recevra le cadeau plus tard.
func GrantOnce(ctx context.Context, db *store.DB, uid int64, gift Gift) (bool, error) {
	tx, err := db.SQL.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var level int64
	err = tx.QueryRowContext(ctx, `SELECT level FROM profile WHERE uid=?`, uid).Scan(&level)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	res, err := store.KVInsertMarkerTx(ctx, tx, "boost:cadeau:"+gift.ID)
	if err != nil {
		return false, err
	}
	if added, err := res.RowsAffected(); err != nil || added == 0 {
		return false, err
	}
	if gift.Coins > 0 {
		if err := applyWalletTx(ctx, tx, uid, gift.Coins*100, 0, "gift", "", "", gift.ID); err != nil {
			return false, err
		}
	}
	// Le niveau se recalcule depuis l'XP totale : les deux avancent ensemble, et
	// un joueur déjà plus haut garde les siens.
	if gift.Level > level {
		if _, err := tx.ExecContext(ctx, `UPDATE profile SET level=?, xp=MAX(xp,?) WHERE uid=?`,
			gift.Level, baseXp(gift.Level), uid); err != nil {
			return false, err
		}
	}
	if gift.Skills {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO skill(uid, skill_id, points) SELECT ?, cat_id, ? FROM skill_cat_def WHERE true
			ON CONFLICT(uid, skill_id) DO UPDATE SET points=excluded.points`, uid, profCap); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}
