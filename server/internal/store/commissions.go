package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type Commission struct {
	ID, Player     int64
	Resident, Kind string
	Target, Gold   int
	State          string
}

type CommissionStore interface {
	ReadyCommission(ctx context.Context, id int64, mailBody string) (bool, error)
	AcceptCommission(context.Context, Commission) (int64, error)
	ActiveCommission(context.Context, string) (Commission, error)
	AdvanceCommission(context.Context, int64, string, string) (bool, error)
}

func (s *sqliteStore) AcceptCommission(ctx context.Context, c Commission) (int64, error) {
	if c.Resident == "" {
		return 0, errors.New("missing resident profile")
	}
	result, err := s.db.ExecContext(ctx, "INSERT INTO resident_commissions(player,resident,kind,target,gold) VALUES(?,?,?,?,?)", c.Player, c.Resident, c.Kind, c.Target, c.Gold)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}

func (s *sqliteStore) ActiveCommission(ctx context.Context, resident string) (Commission, error) {
	var c Commission
	err := s.db.QueryRowContext(ctx, "SELECT id,player,resident,kind,target,gold,state FROM resident_commissions WHERE resident=? AND state IN ('accepted','ready')", resident).Scan(&c.ID, &c.Player, &c.Resident, &c.Kind, &c.Target, &c.Gold, &c.State)
	if errors.Is(err, sql.ErrNoRows) {
		return Commission{}, nil
	}
	return c, err
}

func (s *sqliteStore) AdvanceCommission(ctx context.Context, id int64, from, to string) (bool, error) {
	if to != "cancelled" || (from != "accepted" && from != "ready") {
		return false, errors.New("invalid commission transition")
	}
	result, err := s.db.ExecContext(ctx, "UPDATE resident_commissions SET state=? WHERE id=? AND state=?", to, id, from)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

// ReadyCommission queues the agreed notification in the same transaction as readiness.
// An empty body is used when the player chose to return in person.
func (s *sqliteStore) ReadyCommission(ctx context.Context, id int64, mailBody string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var player int64
	err = tx.QueryRowContext(ctx, "UPDATE resident_commissions SET state='ready' WHERE id=? AND state='accepted' RETURNING player", id).Scan(&player)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if mailBody != "" {
		result, err := tx.ExecContext(ctx, "INSERT INTO mails(to_char,body,created_at) SELECT ?,?,? WHERE (SELECT COUNT(*) FROM mails WHERE to_char=?) < ?", player, mailBody, time.Now().Unix(), player, MailMax)
		if err != nil {
			return false, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return false, err
		}
		if n == 0 {
			return false, ErrMailFull
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
