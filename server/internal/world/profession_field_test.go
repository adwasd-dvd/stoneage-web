package world

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestProfessionFieldSkillsUseAndEncounter(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "tracking student", 80, 60)
	id := int(c.ID)
	now := time.Unix(10_000, 0)
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = skills
		w.game = &game
		w.now = func() time.Time { return now }
		e := w.players[id]
		e.char.Profession, e.char.MP = professionHunter, 45
		e.char.ProfessionSkills = `[{"ID":47,"Proficiency":1000},{"ID":44,"Proficiency":10000},{"ID":45,"Proficiency":10000}]`
		w.sendStatus(e)
	})
	msg, ok := find[*proto.Status](cl.take())
	if !ok || len(msg.ProfessionFieldSkills) != 2 ||
		msg.ProfessionFieldSkills[0] != (proto.ProfessionFieldSkill{Slot: 1, Name: "追寻敌踪", Mp: 13}) ||
		msg.ProfessionFieldSkills[1] != (proto.ProfessionFieldSkill{Slot: 2, Name: "回避战斗", Mp: 13}) {
		t.Fatalf("unexpected field skill status: %+v", msg)
	}
	w.ProfessionFieldUse(id, 0)
	w.ProfessionFieldUse(id, -1)
	w.ProfessionFieldUse(id, 1)
	w.Do(func() {
		e := w.players[id]
		if e.char.MP != 32 || e.professionEncounter.percent != 50 || !e.professionEncounter.until.Equal(now.Add(3*time.Minute)) {
			t.Errorf("tracking did not apply once: MP=%d, effect=%+v", e.char.MP, e.professionEncounter)
		}
		e.fight = &fight{}
	})
	w.ProfessionFieldUse(id, 2)
	w.Do(func() {
		e := w.players[id]
		e.fight = nil
		if e.char.MP != 32 || e.professionEncounter.percent != 50 {
			t.Error("the map skill charged or changed effect during battle")
		}
		now = now.Add(time.Minute)
	})
	w.ProfessionFieldUse(id, 2)
	w.Do(func() {
		e := w.players[id]
		if e.char.MP != 19 || e.professionEncounter.percent != -50 || !e.professionEncounter.until.Equal(now.Add(3*time.Minute)) {
			t.Errorf("escape did not replace tracking: MP=%d, effect=%+v", e.char.MP, e.professionEncounter)
		}
		now = now.Add(3 * time.Minute)
		if v := w.professionEncounterValue(e, 60); v != 30 {
			t.Errorf("effect should still apply in its final second, got %d", v)
		}
		now = now.Add(time.Second)
		if v := w.professionEncounterValue(e, 60); v != 60 || e.professionEncounter != (professionEncounterEffect{}) {
			t.Errorf("expired effect carried over to the next roll: %d, %+v", v, e.professionEncounter)
		}
	})
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil || saved.MP != 19 {
		t.Fatalf("map skill MP must persist: %d, %v", saved.MP, err)
	}

	w.Do(func() {
		e := w.players[id]
		bd := *w.game.Battle
		bd.Areas = []data.EncountArea{{
			Floor: e.floor, X1: e.x, Y1: e.y, X2: e.x, Y2: e.y, ZOrder: 1,
			ProbMin: 60, ProbMax: 60, EnemyMax: 1, Groups: []int{1}, GroupProbs: []int{1},
		}}
		bd.Groups = map[int]*data.Group{1: {Enemies: []int{1}, Probs: []int{1}, AppearItem: -1, HideItem: -1}}
		w.game.Battle = &bd
		var seed uint64
		for {
			seed++
			r := rand.New(rand.NewPCG(seed, 1))
			if v := r.IntN(EncounterDivisor); v >= 60 && v < 90 {
				break
			}
		}
		w.rnd = rand.New(rand.NewPCG(seed, 1))
		w.rollEncounter(e)
		if e.fight != nil {
			t.Error("base encounter threshold should miss with the chosen seed")
			return
		}
		e.professionEncounter = professionEncounterEffect{percent: 50, until: now.Add(time.Minute)}
		w.rnd = rand.New(rand.NewPCG(seed, 1))
		w.rollEncounter(e)
		if e.fight == nil {
			t.Error("the real walk encounter gate did not use the tracking modifier")
		}
	})
}
