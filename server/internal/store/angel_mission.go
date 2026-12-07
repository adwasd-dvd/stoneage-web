package store

import (
	"context"
	"database/sql"
	"encoding/json"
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
	AngelProfile, HeroProfile string
}

// The profile key identifies a resident's save slot and ID distinguishes its
// generations. Human characters have an empty profile.
type AngelMissionActor struct {
	ID      int64
	Profile string
}

func (m AngelMission) Angel() AngelMissionActor {
	return AngelMissionActor{ID: m.AngelID, Profile: m.AngelProfile}
}

func (m AngelMission) Hero() AngelMissionActor {
	return AngelMissionActor{ID: m.HeroID, Profile: m.HeroProfile}
}

func (a AngelMissionActor) characterID() any {
	if a.Profile != "" {
		return nil
	}
	return a.ID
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

// Existing assignments used character foreign keys for both roles. Preserve
// those links for humans while admitting residents from the profile store.
func upgradeAngelMissionActors(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var migrated bool
	err = tx.QueryRow("SELECT EXISTS (SELECT 1 FROM pragma_table_info('angel_missions') WHERE name='angel_profile')").Scan(&migrated)
	if err != nil || migrated {
		return err
	}
	for _, statement := range []string{
		`CREATE TABLE angel_missions_upgrade(
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			angel_id INTEGER NOT NULL,
			hero_id INTEGER NOT NULL,
			mission INTEGER NOT NULL CHECK(mission > 0 AND mission < 100),
			state INTEGER NOT NULL CHECK(state BETWEEN 1 AND 4),
			deadline INTEGER NOT NULL,
			angel_claimed INTEGER NOT NULL DEFAULT 0,
			hero_claimed INTEGER NOT NULL DEFAULT 0,
			limit_seconds INTEGER NOT NULL DEFAULT 0,
			angel_profile TEXT NOT NULL DEFAULT '',
			hero_profile TEXT NOT NULL DEFAULT '',
			angel_character_id INTEGER REFERENCES characters(id) ON DELETE CASCADE,
			hero_character_id INTEGER REFERENCES characters(id) ON DELETE CASCADE,
			CHECK(angel_id <> hero_id),
			CHECK((angel_profile='') = (angel_character_id IS NOT NULL)),
			CHECK((hero_profile='') = (hero_character_id IS NOT NULL)),
			CHECK(angel_character_id IS NULL OR angel_character_id=angel_id),
			CHECK(hero_character_id IS NULL OR hero_character_id=hero_id)
		)`,
		`INSERT INTO angel_missions_upgrade(id,angel_id,hero_id,mission,state,deadline,
			angel_claimed,hero_claimed,limit_seconds,angel_character_id,hero_character_id)
		SELECT id,angel_id,hero_id,mission,state,deadline,angel_claimed,hero_claimed,limit_seconds,angel_id,hero_id
		FROM angel_missions`,
		// An expired mission's ID may still be stamped on a token. Preserve
		// the high-water mark even when the original table is empty.
		`INSERT INTO sqlite_sequence(name,seq)
		SELECT 'angel_missions_upgrade',seq FROM sqlite_sequence WHERE name='angel_missions'
		AND NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name='angel_missions_upgrade')`,
		`UPDATE sqlite_sequence SET seq=max(seq,COALESCE((SELECT seq FROM sqlite_sequence WHERE name='angel_missions'),0))
		WHERE name='angel_missions_upgrade'`,
		"DROP TABLE angel_missions",
		"ALTER TABLE angel_missions_upgrade RENAME TO angel_missions",
		"CREATE INDEX angel_missions_angel ON angel_missions(angel_id)",
		"CREATE INDEX angel_missions_hero ON angel_missions(hero_id)",
	} {
		if _, err := tx.Exec(statement); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// OfferAngelMission reserves both members and clears the original event bank
// reserved for angel missions. The database is shared by all game lines.
func (s *sqliteStore) OfferAngelMission(ctx context.Context, m AngelMission, events [2]AngelMissionEvents) (AngelMission, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AngelMission{}, err
	}
	defer tx.Rollback()
	angel, hero := m.Angel(), m.Hero()
	err = tx.QueryRowContext(ctx,
		"INSERT INTO angel_missions(angel_id,hero_id,angel_profile,hero_profile,angel_character_id,hero_character_id,mission,state,deadline) "+
			"SELECT ?,?,?,?,?,?,?,?,? WHERE (SELECT count(*) FROM angel_missions) < 200 "+
			"AND NOT EXISTS (SELECT 1 FROM angel_missions WHERE angel_id IN (?,?) OR hero_id IN (?,?)) "+
			"RETURNING id",
		angel.ID, hero.ID, angel.Profile, hero.Profile, angel.characterID(), hero.characterID(),
		m.Mission, AngelMissionOffered, m.Deadline,
		m.AngelID, m.HeroID, m.AngelID, m.HeroID).Scan(&m.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return AngelMission{}, ErrAngelMissionUnavailable
	}
	if err != nil {
		return AngelMission{}, err
	}
	for i, actor := range []AngelMissionActor{angel, hero} {
		if err := saveAngelProgress(ctx, tx, actor, nil, &events[i]); err != nil {
			return AngelMission{}, err
		}
	}
	m.State = AngelMissionOffered
	if err := tx.Commit(); err != nil {
		return AngelMission{}, err
	}
	return m, nil
}

func (s *sqliteStore) FindAngelMission(ctx context.Context, actor AngelMissionActor) (AngelMission, error) {
	var m AngelMission
	err := s.db.QueryRowContext(ctx,
		"SELECT id,angel_id,hero_id,mission,state,deadline,angel_claimed,hero_claimed,angel_profile,hero_profile FROM angel_missions "+
			"WHERE (angel_id=? AND angel_profile=?) OR (hero_id=? AND hero_profile=?)",
		actor.ID, actor.Profile, actor.ID, actor.Profile).
		Scan(&m.ID, &m.AngelID, &m.HeroID, &m.Mission, &m.State, &m.Deadline, &m.AngelClaimed, &m.HeroClaimed, &m.AngelProfile, &m.HeroProfile)
	if errors.Is(err, sql.ErrNoRows) {
		return AngelMission{}, nil
	}
	return m, err
}

func (s *sqliteStore) ListAngelMissions(ctx context.Context, account string) ([]AngelMissionEntry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.id,m.angel_id,m.hero_id,m.mission,m.state,m.deadline,
		m.angel_claimed,m.hero_claimed,m.angel_profile,m.hero_profile,
		COALESCE(aa.name,m.angel_profile),COALESCE(a.name,json_extract(ak.value,'$.Name'),''),
		COALESCE(ha.name,m.hero_profile),COALESCE(h.name,json_extract(hk.value,'$.Name'),'')
		FROM angel_missions m
		LEFT JOIN characters a ON a.id=m.angel_character_id LEFT JOIN accounts aa ON aa.id=a.account_id
		LEFT JOIN characters h ON h.id=m.hero_character_id LEFT JOIN accounts ha ON ha.id=h.account_id
		LEFT JOIN kv ak ON ak.key=m.angel_profile AND json_extract(ak.value,'$.ID')=m.angel_id
		LEFT JOIN kv hk ON hk.key=m.hero_profile AND json_extract(hk.value,'$.ID')=m.hero_id
		WHERE ?='all' OR COALESCE(aa.name,m.angel_profile)=? OR COALESCE(ha.name,m.hero_profile)=?
		ORDER BY m.id`, account, account, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []AngelMissionEntry
	for rows.Next() {
		var e AngelMissionEntry
		if err := rows.Scan(&e.ID, &e.AngelID, &e.HeroID, &e.Mission, &e.State, &e.Deadline,
			&e.AngelClaimed, &e.HeroClaimed, &e.AngelProfile, &e.HeroProfile,
			&e.AngelAccount, &e.AngelName, &e.HeroAccount, &e.HeroName); err != nil {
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
func (s *sqliteStore) AcceptAngelMission(ctx context.Context, id int64, actor AngelMissionActor, now, deadline int64, items string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		"UPDATE angel_missions SET state=?,deadline=?,limit_seconds=? WHERE id=? AND angel_id=? AND angel_profile=? AND state=?",
		AngelMissionActive, deadline, deadline-now, id, actor.ID, actor.Profile, AngelMissionOffered)
	if err := angelMissionChanged(res, err); err != nil {
		return err
	}
	if err := saveAngelProgress(ctx, tx, actor, &items, nil); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *sqliteStore) DeclineAngelMission(ctx context.Context, id int64, actor AngelMissionActor) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM angel_missions WHERE id=? AND angel_id=? AND angel_profile=? AND state=?",
		id, actor.ID, actor.Profile, AngelMissionOffered)
	return err
}

func (s *sqliteStore) CompleteAngelMission(ctx context.Context, id int64, actor AngelMissionActor, now, fallbackLimit int64, items string, events AngelMissionEvents) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE angel_missions
		SET state=?,deadline=?+CASE WHEN limit_seconds>0 THEN limit_seconds ELSE ? END
		WHERE id=? AND hero_id=? AND hero_profile=? AND state=?`,
		AngelMissionHeroComplete, now, fallbackLimit, id, actor.ID, actor.Profile, AngelMissionActive)
	if err := angelMissionChanged(res, err); err != nil {
		return err
	}
	if err := saveAngelProgress(ctx, tx, actor, &items, &events); err != nil {
		return err
	}
	if actor.Profile == "" {
		_, err = tx.ExecContext(ctx, "INSERT INTO angel_hero_counts(hero_id,completions) VALUES(?,1) "+
			"ON CONFLICT(hero_id) DO UPDATE SET completions=completions+1", actor.ID)
	} else {
		_, err = tx.ExecContext(ctx, "INSERT INTO angel_resident_hero_counts(profile,actor_id,completions) VALUES(?,?,1) "+
			"ON CONFLICT(profile,actor_id) DO UPDATE SET completions=completions+1", actor.Profile, actor.ID)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *sqliteStore) ClaimAngelMissionReward(ctx context.Context, id int64, actor AngelMissionActor, items string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "UPDATE angel_missions "+
		"SET angel_claimed=CASE WHEN angel_id=? THEN 1 ELSE angel_claimed END, "+
		"hero_claimed=CASE WHEN hero_id=? THEN 1 ELSE hero_claimed END "+
		"WHERE id=? AND state=? AND "+
		"((angel_id=? AND angel_profile=? AND angel_claimed=0) OR (hero_id=? AND hero_profile=? AND hero_claimed=0))",
		actor.ID, actor.ID, id, AngelMissionHeroComplete, actor.ID, actor.Profile, actor.ID, actor.Profile)
	if err := angelMissionChanged(res, err); err != nil {
		return err
	}
	if err := saveAngelProgress(ctx, tx, actor, &items, nil); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *sqliteStore) CommitAngelMissionHandoff(ctx context.Context, m AngelMission, angelItems, heroItems string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var assigned bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM angel_missions WHERE id=? AND
		angel_id=? AND angel_profile=? AND hero_id=? AND hero_profile=? AND state=?)`,
		m.ID, m.AngelID, m.AngelProfile, m.HeroID, m.HeroProfile, AngelMissionActive).Scan(&assigned)
	if err != nil {
		return err
	}
	if !assigned {
		return ErrAngelMissionUnavailable
	}
	if err := saveAngelProgress(ctx, tx, m.Angel(), &angelItems, nil); err != nil {
		return err
	}
	if err := saveAngelProgress(ctx, tx, m.Hero(), &heroItems, nil); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *sqliteStore) AngelHeroCompletions(ctx context.Context, actor AngelMissionActor) (int, error) {
	var count int
	var err error
	if actor.Profile == "" {
		err = s.db.QueryRowContext(ctx, "SELECT completions FROM angel_hero_counts WHERE hero_id=?", actor.ID).Scan(&count)
	} else {
		err = s.db.QueryRowContext(ctx, "SELECT completions FROM angel_resident_hero_counts WHERE profile=? AND actor_id=?",
			actor.Profile, actor.ID).Scan(&count)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return count, err
}

func saveAngelProgress(ctx context.Context, tx *sql.Tx, actor AngelMissionActor, items *string, events *AngelMissionEvents) error {
	if actor.Profile == "" {
		var done, ongoing *string
		if events != nil {
			done, ongoing = &events.Done, &events.Now
		}
		res, err := tx.ExecContext(ctx, `UPDATE characters SET items=COALESCE(?,items),
			endevent=COALESCE(?,endevent),nowevent=COALESCE(?,nowevent) WHERE id=?`, items, done, ongoing, actor.ID)
		return angelMissionChanged(res, err)
	}
	patch := make(map[string]string, 3)
	if items != nil {
		patch["Items"] = *items
	}
	if events != nil {
		patch["EndEvents"], patch["NowEvents"] = events.Done, events.Now
	}
	raw, err := json.Marshal(patch)
	if err != nil {
		return fmt.Errorf("encode resident mission progress: %w", err)
	}
	res, err := tx.ExecContext(ctx, "UPDATE kv SET value=json_patch(value,?) WHERE key=? AND json_extract(value,'$.ID')=?",
		string(raw), actor.Profile, actor.ID)
	return angelMissionChanged(res, err)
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
