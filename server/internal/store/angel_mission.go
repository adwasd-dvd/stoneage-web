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
	ID       int64
	AngelID  int64
	HeroID   int64
	Mission  int
	State    AngelMissionState
	Deadline int64
}

var ErrAngelMissionUnavailable = errors.New("angel mission unavailable")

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
		"SELECT id,angel_id,hero_id,mission,state,deadline FROM angel_missions WHERE angel_id=? OR hero_id=?",
		characterID, characterID).Scan(&m.ID, &m.AngelID, &m.HeroID, &m.Mission, &m.State, &m.Deadline)
	if errors.Is(err, sql.ErrNoRows) {
		return AngelMission{}, nil
	}
	return m, err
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
		"UPDATE angel_missions SET state=?,deadline=? WHERE id=? AND angel_id=? AND state=? AND (deadline=0 OR deadline>?)",
		AngelMissionActive, deadline, id, angelID, AngelMissionOffered, now)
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
