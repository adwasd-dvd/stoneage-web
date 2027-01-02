package store

import (
	"context"
	"database/sql"
	"fmt"
)

func depotKey(kind string, accountID int64) string {
	return fmt.Sprintf("%s-depot:%d", kind, accountID)
}

func (s *sqliteStore) GetPetDepot(ctx context.Context, accountID int64) (string, error) {
	return s.GetKV(ctx, depotKey("pet", accountID))
}

func (s *sqliteStore) GetItemDepot(ctx context.Context, accountID int64) (string, error) {
	return s.GetKV(ctx, depotKey("item", accountID))
}

// CommitPetDepot moves a pet between the character and the account as one write.
// The comparison prevents another character from confirming an outdated selection.
func (s *sqliteStore) CommitPetDepot(ctx context.Context, c Character, before, after string) error {
	return s.commitDepot(ctx, c, depotKey("pet", c.AccountID), before, after, c.Pets,
		`UPDATE characters SET gold=?, pets=? WHERE id=? AND account_id=? AND deleted=0`)
}

func (s *sqliteStore) CommitItemDepot(ctx context.Context, c Character, before, after string) error {
	return s.commitDepot(ctx, c, depotKey("item", c.AccountID), before, after, c.Items,
		`UPDATE characters SET gold=?, items=? WHERE id=? AND account_id=? AND deleted=0`)
}

func (s *sqliteStore) commitDepot(ctx context.Context, c Character, key, before, after, inventory, updateCharacter string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, updateCharacter, c.Gold, inventory, c.ID, c.AccountID)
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
	return commitComparedKV(ctx, tx, key, before, after)
}

// CommitSecondhand serializes sales and purchases across lines sharing a database.
// An outdated shelf rolls the wallet and inventory back in the same transaction.
func (s *sqliteStore) CommitSecondhand(ctx context.Context, c Character, profileKey, profile, before, after string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if profileKey != "" {
		if err := putAIProfile(ctx, tx, profileKey, profile); err != nil {
			return err
		}
	} else {
		res, err := tx.ExecContext(ctx, `UPDATE characters SET gold=?, items=? WHERE id=? AND account_id=? AND deleted=0`, c.Gold, c.Items, c.ID, c.AccountID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return ErrNotFound
		}
	}
	return commitComparedKV(ctx, tx, SecondhandKey, before, after)
}

const SecondhandKey = "fishing-department:secondhand:v1"

func commitComparedKV(ctx context.Context, tx *sql.Tx, key, before, after string) error {
	res, err := tx.ExecContext(ctx, `INSERT INTO kv(key,value)
		SELECT ?, ? WHERE COALESCE((SELECT value FROM kv WHERE key=?), '') = ?
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, after, key, before)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrExists
	}
	return tx.Commit()
}
