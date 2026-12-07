package store

import (
	"context"
	"fmt"
)

func petDepotKey(accountID int64) string {
	return fmt.Sprintf("pet-depot:%d", accountID)
}

func (s *sqliteStore) GetPetDepot(ctx context.Context, accountID int64) (string, error) {
	return s.GetKV(ctx, petDepotKey(accountID))
}

// CommitPetDepot moves a pet between the character and the account as one write.
// The comparison prevents another character from confirming an outdated selection.
func (s *sqliteStore) CommitPetDepot(ctx context.Context, c Character, before, after string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE characters SET gold=?, pets=? WHERE id=? AND account_id=? AND deleted=0`, c.Gold, c.Pets, c.ID, c.AccountID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotFound
	}
	res, err = tx.ExecContext(ctx, `INSERT INTO kv(key,value)
		SELECT ?, ? WHERE COALESCE((SELECT value FROM kv WHERE key=?), '') = ?
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, petDepotKey(c.AccountID), after, petDepotKey(c.AccountID), before)
	if err != nil {
		return err
	}
	n, err = res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrExists
	}
	return tx.Commit()
}
