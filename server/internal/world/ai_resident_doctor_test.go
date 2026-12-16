package world

import (
	"log/slog"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/store"
)

func TestResidentDoctor(t *testing.T) {
	for _, mode := range []string{"complete", "reload", "wrong-reward"} {
		t.Run(mode, func(t *testing.T) { replayResidentDoctor(t, mode) })
	}
}
func replayResidentDoctor(t *testing.T, mode string) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "doctor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(g, db, slog.Default(), 1)
	defer close(w.saves)
	defer w.Flush(8 * time.Second)
	func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 11006, 11, 12)
		r := e.aiActor.resident
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0.000001
		w.Rules.ShareExp = true
		e.char.Level, e.char.Charm = 120, 100
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 350, 100, 200, 100
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if w.startResidentDoctor(e) {
			t.Error("missing first assignment")
			return
		}
		e.setEventDone(15)
		dispatch := func() bool {
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(r.intent)
			if bid.Quest != doctorQuest || !w.runResidentScoredAction(e, bid) {
				t.Errorf("floor %d bid %s/%s doctor %v now16 %t", e.floor, bid.Goal, bid.Quest, w.residentDoctorChoice(e), e.eventNow(16))
				return false
			}
			return true
		}
		if !dispatch() || !e.eventNow(16) {
			t.Error("request")
			return
		}
		if w.startResidentDoctor(e) || !e.eventNow(16) {
			t.Error("reopened active assignment")
			return
		}
		// Isolate the two village departures from the inter-island journey.
		w.placeOnFloor(e, 3300, 43, 66, 0)
		now = now.Add(time.Hour)
		if !dispatch() {
			return
		}
		task := e.assistTask
		if task == nil || task.capture == nil || !task.capture.doctor {
			t.Error("missing doctor capture")
			return
		}
		for range 1500 {
			if task.state != "running" || !task.capture.startedAt.IsZero() {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.advanceAssistTask(e, task)
		}
		area := g.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || area.Index != 150 || task.capture.startedAt.IsZero() {
			t.Errorf("approach %v at %d %d %d", task.result(), e.floor, e.x, e.y)
			return
		}
		for seed := uint64(1); seed <= 10000 && r.doctorPet == nil; seed++ {
			specs := battle.PickEnemies(g.Battle, area, rand.New(rand.NewPCG(seed, 17)), w.encounterCharacter(e))
			baby := false
			for _, s := range specs {
				if s.Temp.TempNo == 191 && s.Level == 1 {
					baby = true
				}
			}
			if !baby {
				continue
			}
			w.rnd = rand.New(rand.NewPCG(seed, 17))
			now = now.Add(11 * time.Second)
			w.advanceAssistTask(e, task)
			for round := 0; e.fight != nil; round++ {
				if round >= 100 {
					t.Error("battle stalled")
					return
				}
				ft := e.fight
				w.aiBattleCommands(e)
				w.tryResolve(ft.room)
			}
			if task.state != "running" {
				break
			}
		}
		p := r.doctorPet
		for _, other := range e.pets.Pets {
			if other != nil && other.TempNo == 191 && other != p {
				t.Errorf("unexpected second catch level %d enemy %d", other.Level, other.EnemyID)
			}
		}
		if !doctorRecruit(e, p) || p.Level != 1 || w.residentPetPracticeTarget(e, p) != 30 {
			t.Errorf("capture failed %v bound=%t", task.result(), p != nil)
			return
		}
		now = now.Add(time.Second)
		w.advanceAssistTask(e, task)
		w.stepResidentSharedAssist(e)
		slot := -1
		for i, v := range e.pets.Pets {
			if v == p {
				slot = i
			}
		}
		if slot < 0 || !w.residentPetSaleProtected(e, slot) {
			t.Error("unprotected")
			return
		}
		// Training and the return journey are separately replayed.
		w.placeOnFloor(e, 11006, 11, 12, 0)
		now = now.Add(time.Hour)
		if w.startResidentDoctor(e) {
			t.Error("too young")
			return
		}
		p.Level = 16
		if w.residentBabyForPractice(e) != slot {
			t.Error("practice stopped at level 16")
			return
		}
		p.Level = 30
		clone := *p
		e.pets.Pets[slot] = &clone
		if w.startResidentDoctor(e) || e.eventDone(16) {
			t.Error("substitution")
			return
		}
		e.pets.Pets[slot] = p
		other := e.pets.free()
		if other < 0 {
			t.Error("need spare slot")
			return
		}
		e.pets.Pets[other] = &clone
		if slot > other {
			slot, other = other, slot
		}
		e.pets.Pets[slot], e.pets.Pets[other] = &clone, p
		if w.startResidentDoctor(e) || e.eventDone(16) {
			t.Error("older pet selected")
			return
		}
		e.pets.Pets[slot], e.pets.Pets[other] = p, &clone
		if mode == "reload" {
			w.saveAIActor(e)
			return
		}
		if mode == "wrong-reward" {
			n := w.doctorNPC()
			def := *n.npc
			def.Arg = strings.Replace(def.Arg, "GetPet:95", "GetPet:96", 1)
			n.npc = &def
			if w.startResidentDoctor(e) || e.eventDone(16) || e.pets.Pets[slot] != p {
				t.Error("accepted different reward")
			}
			return
		}
		if !dispatch() {
			return
		}
		if !e.eventDone(16) || e.eventNow(16) || r.doctorPet != nil || e.pets.Pets[other] != &clone || e.pets.Pets[slot] == nil || e.pets.Pets[slot].EnemyID != 95 {
			t.Error("wrong hand-in")
		}
		w.saveAIActor(e)
	}()
	if t.Failed() || mode == "wrong-reward" {
		return
	}
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	next := New(g, db, slog.Default(), 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	next.EnableAIResidentExpeditions()
	profile := next.aiActors.profiles[aiCompanionProfiles]
	e := next.placeAIActor(profile, profile.char.Floor, profile.char.X, profile.char.Y)
	if e.floor != 11006 || e.aiActor.resident.doctorPet != nil || next.startResidentDoctor(e) {
		t.Fatal("unauthorized restart")
	}
	count, rewards := 0, 0
	for _, p := range e.pets.Pets {
		if p != nil {
			if p.TempNo == 191 {
				count++
			}
			if p.EnemyID == 95 {
				rewards++
			}
		}
	}
	done := mode == "complete"
	if e.eventDone(16) != done || e.eventNow(16) == done || count != 2-boolInt(done) || rewards != boolInt(done) {
		t.Errorf("reload done=%t target=%d reward=%d", e.eventDone(16), count, rewards)
	}
}
