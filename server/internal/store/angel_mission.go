package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type AngelMissionState int

// These values match MISSION_WAIT_ANSWER through MISSION_TIMEOVER.
const (
	AngelMissionOffered AngelMissionState = iota + 1
	AngelMissionActive
	AngelMissionHeroComplete
	AngelMissionExpired
)

type AngelMission struct {
	ID                        int64
	AngelID                   int64
	HeroID                    int64
	Mission                   int
	State                     AngelMissionState
	Deadline                  int64
	AngelClaimed, HeroClaimed bool
}

type AngelMissionEntry struct {
	AngelMission
	AngelAccount, AngelName string
	HeroAccount, HeroName   string
}

var ErrAngelMissionUnavailable = errors.New("angel mission unavailable")

const AngelMissionSweepSeconds = 5 * 60

type AngelMissionEvents struct {
	Done string
	Now  string
}

// OfferAngelMission reserves both members and clears the original event bank
// reserved for angel missions. The database is shared by all game lines.
func (s *sqliteStore) OfferAngelMission(ctx context.Context, m AngelMission, events [2]AngelMissionEvents) (AngelMission, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AngelMission{}, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx,
		"INSERT INTO angel_missions(angel_id,hero_id,mission,state,deadline) "+
			"SELECT ?,?,?,?,? WHERE (SELECT count(*) FROM angel_missions) < 200 "+
			"AND NOT EXISTS (SELECT 1 FROM angel_missions WHERE angel_id IN (?,?) OR hero_id IN (?,?)) "+
			"RETURNING id",
		m.AngelID, m.HeroID, m.Mission, AngelMissionOffered, m.Deadline,
		m.AngelID, m.HeroID, m.AngelID, m.HeroID).Scan(&m.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return AngelMission{}, ErrAngelMissionUnavailable
	}
	if err != nil {
		return AngelMission{}, err
	}
	for i, id := range []int64{m.AngelID, m.HeroID} {
		if _, err := tx.ExecContext(ctx, "UPDATE characters SET endevent=?,nowevent=? WHERE id=?",
			events[i].Done, events[i].Now, id); err != nil {
			return AngelMission{}, err
		}
	}
	m.State = AngelMissionOffered
	if err := tx.Commit(); err != nil {
		return AngelMission{}, err
	}
	return m, nil
}

func (s *sqliteStore) FindAngelMission(ctx context.Context, characterID int64) (AngelMission, error) {
	var m AngelMission
	err := s.db.QueryRowContext(ctx,
		"SELECT id,angel_id,hero_id,mission,state,deadline,angel_claimed,hero_claimed FROM angel_missions WHERE angel_id=? OR hero_id=?",
		characterID, characterID).Scan(&m.ID, &m.AngelID, &m.HeroID, &m.Mission, &m.State, &m.Deadline, &m.AngelClaimed, &m.HeroClaimed)
	if errors.Is(err, sql.ErrNoRows) {
		return AngelMission{}, nil
	}
	return m, err
}

func (s *sqliteStore) ListAngelMissions(ctx context.Context, account string) ([]AngelMissionEntry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.id,m.angel_id,m.hero_id,m.mission,m.state,m.deadline,
		m.angel_claimed,m.hero_claimed,aa.name,a.name,ha.name,h.name
		FROM angel_missions m
		JOIN characters a ON a.id=m.angel_id JOIN accounts aa ON aa.id=a.account_id
		JOIN characters h ON h.id=m.hero_id JOIN accounts ha ON ha.id=h.account_id
		WHERE ?='all' OR aa.name=? OR ha.name=? ORDER BY m.id`, account, account, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []AngelMissionEntry
	for rows.Next() {
		var e AngelMissionEntry
		if err := rows.Scan(&e.ID, &e.AngelID, &e.HeroID, &e.Mission, &e.State, &e.Deadline,
			&e.AngelClaimed, &e.HeroClaimed, &e.AngelAccount, &e.AngelName, &e.HeroAccount, &e.HeroName); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func (s *sqliteStore) ClearAngelMission(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM angel_missions WHERE id=?", id)
	return angelMissionChanged(res, err)
}

// SweepAngelMissions mirrors the account server's checkMissionTimelimit.
// Every world line can request a sweep. The database runs it once per interval.
func (s *sqliteStore) SweepAngelMissions(ctx context.Context, now int64) error {
	s.angelSweepMu.Lock()
	defer s.angelSweepMu.Unlock()
	if now < s.lastAngelSweep+AngelMissionSweepSeconds {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM angel_missions
		WHERE state IN (?,?) AND deadline>0 AND deadline<?`, AngelMissionOffered, AngelMissionExpired, now); err != nil {
		return err
	}
	const retention = 24 * 60 * 60
	if _, err := tx.ExecContext(ctx, `UPDATE angel_missions SET state=?, deadline=?
		WHERE state IN (?,?) AND deadline>0 AND deadline<?`,
		AngelMissionExpired, now+retention, AngelMissionActive, AngelMissionHeroComplete, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.lastAngelSweep = now
	return nil
}

// AcceptAngelMission activates the exact offer and writes both bound tokens
// in the angel's inventory atomically. The caller serializes this with the
// character's earlier saves.
func (s *sqliteStore) AcceptAngelMission(ctx context.Context, id, angelID, now, deadline int64, items string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		"UPDATE angel_missions SET state=?,deadline=?,limit_seconds=? WHERE id=? AND angel_id=? AND state=?",
		AngelMissionActive, deadline, deadline-now, id, angelID, AngelMissionOffered)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return ErrAngelMissionUnavailable
	}
	res, err = tx.ExecContext(ctx, "UPDATE characters SET items=? WHERE id=?", items, angelID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return fmt.Errorf("angel character %d is unavailable", angelID)
	}
	return tx.Commit()
}

func (s *sqliteStore) DeclineAngelMission(ctx context.Context, id, angelID int64) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM angel_missions WHERE id=? AND angel_id=? AND state=?", id, angelID, AngelMissionOffered)
	return err
}

func (s *sqliteStore) CompleteAngelMission(ctx context.Context, id, heroID, now, fallbackLimit int64, items string, events AngelMissionEvents) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE angel_missions
		SET state=?,deadline=?+CASE WHEN limit_seconds>0 THEN limit_seconds ELSE ? END
		WHERE id=? AND hero_id=? AND state=?`,
		AngelMissionHeroComplete, now, fallbackLimit, id, heroID, AngelMissionActive)
	if err := angelMissionChanged(res, err); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE characters SET items=?,endevent=?,nowevent=? WHERE id=?",
		items, events.Done, events.Now, heroID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO angel_hero_counts(hero_id,completions) VALUES(?,1) "+
		"ON CONFLICT(hero_id) DO UPDATE SET completions=completions+1", heroID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *sqliteStore) ClaimAngelMissionReward(ctx context.Context, id, characterID int64, items string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE angel_missions "+
		"SET angel_claimed=CASE WHEN angel_id=? THEN 1 ELSE angel_claimed END, "+
		"hero_claimed=CASE WHEN hero_id=? THEN 1 ELSE hero_claimed END "+
		"WHERE id=? AND state=? AND "+
		"((angel_id=? AND angel_claimed=0) OR (hero_id=? AND hero_claimed=0))",
		characterID, characterID, id, AngelMissionHeroComplete, characterID, characterID)
	if err := angelMissionChanged(res, err); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE characters SET items=? WHERE id=?", items, characterID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *sqliteStore) AngelHeroCompletions(ctx context.Context, heroID int64) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, "SELECT completions FROM angel_hero_counts WHERE hero_id=?", heroID).Scan(&count)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return count, err
}

func angelMissionChanged(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return ErrAngelMissionUnavailable
	}
	return nil
}
