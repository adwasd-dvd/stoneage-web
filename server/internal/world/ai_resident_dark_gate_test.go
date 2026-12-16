package world

import (
	"log/slog"
	"math/rand/v2"
	"os"
	"testing"
	"time"
)

func TestResidentDarkTrial(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, g := setup(t)
	var e *entity
	var now time.Time
	var bid residentBid
	var gold, slots int
	w.Do(func() {
		now = w.now()
		w.now = func() time.Time { return now }
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 30695, 28, 45)
		e.char.Level = 135
		w.rnd = rand.New(rand.NewPCG(1371, 1))
		// Deliberately overpowered battle fixture, not a claim about live builds.
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 3500, 3500, 600, 1400
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.noenemy = 1 << 30
		gold, slots = e.char.Gold, e.pets.freeCount()
		for _, event := range []int{4, 69, 70, 71} {
			e.setEventDone(event)
		}
		if w.darkTrialReady(e) {
			t.Error("missing quest")
		}
		e.setEventNow(72)
		if w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: darkTrialQuest}) {
			t.Error("no selected quest")
		}
		w.chooseResidentIntent(e)
		bid = residentSelectedBid(e.aiActor.resident.intent)
		if bid.Quest != darkTrialQuest {
			t.Errorf("no quest bid %+v ready=%v", bid, w.darkTrialReady(e))
			return
		}
		for _, event := range []int{4, 69, 70, 71} {
			e.clearEvent(event)
			if w.runResidentScoredAction(e, bid) {
				t.Error("stale flags", event)
			}
			e.setEventDone(event)
		}
		n := w.darkTrialNPC(30695)
		original := n.npc
		copyDef := *original
		n.npc = &copyDef
		n.npc.Arg += "|DelItem:2456"
		if w.runResidentScoredAction(e, bid) {
			t.Error("changed gate")
		}
		n.npc = original
		roster := *e.pets
		for i := range e.pets.Pets {
			e.pets.Pets[i] = &Pet{}
		}
		if w.runResidentScoredAction(e, bid) {
			t.Error("full roster")
		}
		*e.pets = roster
		var approach, maze, declined bool
		advance := func() {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			if task := e.assistTask; task != nil {
				if run := e.aiActor.resident.sharedAssist; run != nil {
					approach = approach || run.id == darkTrialApproach
					maze = maze || run.id == darkTrialMaze
				}
				w.advanceAssistTask(e, task)
				w.stepResidentSharedAssist(e)
			} else {
				if e.floor == 30689 && chebyshev(e, w.darkTrialNPC(30689)) == 1 && !declined {
					w.chooseResidentIntent(e)
					old := e.char
					e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 80, 100, 80, 50
					e.char.HP, e.char.MP = w.maxHPMP(e)
					if w.runResidentScoredAction(e, bid) || e.fight != nil || !e.aiActor.resident.nextPetQuest.After(now) {
						t.Error("unsafe challenge")
					}
					e.char = old
					declined = true
					now = now.Add(4 * time.Minute)
				}
				w.chooseResidentIntent(e)
				w.stepResidentSelectedSkill(e)
			}
		}
		for i := 0; i < 2000 && e.fight == nil; i++ {
			advance()
		}
		if e.fight == nil {
			if n := w.darkTrialNPC(30689); n != nil {
				t.Log("risk", w.guardAttackRisk(e, n, n.name), "HP", e.char.HP, "ready", w.darkTrialReady(e), "next", e.aiActor.resident.nextPetQuest.Sub(now), "valid", w.npcEnemyValid(n))
			}
			t.Errorf("no challenge at %d %d,%d task %v goal %s", e.floor, e.x, e.y, e.assistTask != nil, e.aiActor.goal)
			return
		}
		t.Logf("challenge HP %d ATK %d", e.char.HP, w.stats(e).Atk)
		if !approach || !maze || !declined {
			t.Errorf("approach=%v maze=%v declined=%v", approach, maze, declined)
		}
		for turn := 0; turn < 100 && e.fight != nil; turn++ {
			now = now.Add(time.Second)
			room := e.fight.room
			w.aiBattleCommands(e)
			w.resolveTurn(room)
		}
		if e.floor != 30670 {
			t.Errorf("victory at %d fight=%v", e.floor, e.fight != nil)
			return
		}
		for i := 0; i < 30 && !e.eventDone(72); i++ {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.chooseResidentIntent(e)
			w.stepResidentSelectedSkill(e)
		}
		if !e.eventDone(72) || e.pets.freeCount() != slots-1 || e.char.Gold != gold || w.runResidentScoredAction(e, bid) {
			t.Errorf("reward %d,%d done=%v slots=%d/%d gold=%d/%d", e.x, e.y, e.eventDone(72), e.pets.freeCount(), slots, e.char.Gold, gold)
		}
	})
	if t.Failed() {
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
	p := next.aiActors.profiles[aiCompanionProfiles]
	saved := next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
	if !saved.eventDone(72) || saved.pets.freeCount() != slots-1 || next.runResidentScoredAction(saved, bid) {
		t.Fatal("reward lost or repeated after rejoin")
	}

	var bonda bool
	for _, pet := range saved.pets.Pets {
		if pet != nil && pet.TempNo == g.Battle.Enemies[484].TempNo {
			bonda = true
		}
	}
	if !bonda {
		t.Error("missing native reward")
	}
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

func TestResidentDarkTrialMazeRejoin(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 30689, 28, 11)
		for _, event := range []int{4, 69, 70, 71} {
			e.setEventDone(event)
		}
		e.setEventNow(72)
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.saveAIActor(e)
	})
	if t.Failed() || !w.Flush(8*time.Second) {
		t.Fatal("flush")
	}
	next := New(g, db, slog.Default(), 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := next.LoadAIResidentScripts(path); err != nil {
		t.Fatal(err)
	}
	next.EnableAIResidentExpeditions()
	p := next.aiActors.profiles[aiCompanionProfiles]
	e := next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
	if e.floor != 30689 || e.x != 28 || e.y != 11 {
		t.Fatal("lost maze position")
	}
	e.noenemy = 1 << 30
	now := next.now()
	next.now = func() time.Time { return now }
	n := next.darkTrialNPC(30689)
	for i := 0; i < 250 && chebyshev(e, n) > 1; i++ {
		now = now.Add(time.Second)
		e.stepTokens = StepBurst
		next.chooseResidentIntent(e)
		if !next.stepDarkTrial(e) {
			t.Fatalf("stuck at %d,%d ready=%v", e.x, e.y, next.darkTrialReady(e))
		}
	}
	if chebyshev(e, n) > 1 || e.eventDone(72) || e.fight != nil {
		t.Fatalf("wrong destination %d,%d", e.x, e.y)
	}
}
