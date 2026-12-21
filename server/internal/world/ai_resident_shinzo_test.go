package world

import (
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestResidentShinzo(t *testing.T) {
	t.Run("resumeAfterJade", func(t *testing.T) { testShinzoResident(t, false, false, true) })
	t.Run("roundtrip", func(t *testing.T) { testShinzoResident(t, false, false, false) })
	t.Run("lostReturn", func(t *testing.T) { testShinzoResident(t, false, true, false) })
	t.Run("legacyOutbound", func(t *testing.T) { testShinzoResident(t, true, false, false) })
}
func testShinzoResident(t *testing.T, legacy, lost, interrupted bool) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	// Every incarnation is stepped explicitly. setup(t) would leave the
	// first world's actor ticker running against the same DB and clock
	// through both reloads, allowing it to respawn the old resident.
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(g, db, slog.Default(), 1)
	defer close(w.saves)
	defer w.Flush(8 * time.Second)
	var e *entity
	var now time.Time
	const gold = 50000
	var cost int
	load := func(w *World) {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		now = w.now()
		w.now = func() time.Time { return now }
		w.rnd = rand.New(rand.NewPCG(1471, 2))
		w.Rules.EncounterRate = 0
	}
	advance := func(w *World) bool {
		now = now.Add(time.Second)
		e.stepTokens = StepBurst
		r := e.aiActor.resident
		if task := e.assistTask; task != nil {
			if shinzoGuideID(task.start.ID) {
				k := w.actorObservation(e).QuestKnowledge
				if k == nil || k.Quest != "精灵王后传 · 找新藏" || k.Next == "" {
					t.Errorf("missing model context %s", task.start.ID)
					return false
				}
			}

			w.advanceAssistTask(e, task)
			w.stepResidentSharedAssist(e)
			return true
		}
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(r.intent)
		if bid.Quest != shinzoQuest || !w.stepResidentSelectedSkill(e) || r.nextPetQuest.After(now) {
			t.Errorf("stopped at %d %d,%d active=%v next=%s selected=%s/%s goal=%s last=%s", e.floor, e.x, e.y, e.eventNow(69), w.shinzoLeg(e), bid.Goal, bid.Quest, e.aiActor.goal, r.lastScript)
			return false
		}
		return true
	}
	func() {
		load(w)
		if t.Failed() {
			return
		}
		e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 2000, 64, 58)
		e.char.Level = 100
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 3500, 3500, 600, 1400
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.char.Gold = gold
		if w.shinzoLeg(e) != "" {
			t.Error("missing adulthood")
		}
		e.setEventDone(4)
		// The original shell quest can stay active after obtaining its reward.
		e.setEventNow(2)
		w.addItem(e.inv, w.newItem(w.game.Items[2414]))
		offer := w.playerFeatherOffer(e, 5000)
		cost = offer.good.price + w.playerFeatherOffer(e, 2000).good.price
		if cost <= 0 {
			t.Error("no offer")
			return
		}
		e.char.Gold = cost
		if w.shinzoLeg(e) != "" {
			t.Error("spending reserve")
		}
		e.char.Gold = gold
		strong := e.char
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 30, 30, 50, 30
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if w.shinzoLeg(e) != "" {
			t.Error("unsafe departure")
		}
		e.char = strong
		gate := w.shinzoNPC(30606)
		orig := gate.npc
		replacement := *orig
		replacement.Arg += "|MONEY:1"
		gate.npc = &replacement
		if w.shinzoLeg(e) != "" {
			t.Error("should not depart with a changed gate")
		}
		gate.npc = orig
		if w.stepShinzo(e) {
			t.Error("no intent")
		}
		for range 500 {
			if !advance(w) {
				return
			}
			if e.eventNow(69) {
				if _, back := w.playerHeldFeather(e, 2000); back == nil {
					t.Error("accepted before preparing return")
					return
				}
				if _, out := w.playerHeldFeather(e, 5000); out == nil {
					t.Error("accepted without outbound ticket")
					return
				}
				break
			}
		}
		if !e.eventNow(69) || e.floor != 2000 || e.char.Gold != gold-cost || w.residentQuestFeatherCount(e, fordeFeather) != 1 {
			t.Errorf("no purchase %d %d cost %d", e.floor, e.char.Gold, cost)
			return
		}
		// Fill the remaining slots before logout. Flying frees the ticket slot.
		for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
			if e.inv[slot] == nil {
				e.inv[slot] = w.newItem(w.game.Items[13043])
			}
		}
		if legacy || lost {
			slot, item := w.playerHeldFeather(e, 2000)
			if item == nil {
				t.Error("no return ticket")
				return
			}
			e.inv[slot] = nil
			if w.shinzoLeg(e) != "" || w.advanceShinzo(e, shinzoFlight) {
				t.Error("fresh acceptance mistaken for legacy")
			}
		}
		if legacy {
			delete(e.aiActor.resident.milestones, shinzoPrepared)
		}
		w.removeAIActor(e.aiActor)
	}()
	if t.Failed() {
		return
	}
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush failed")
	}
	next := New(g, db, slog.Default(), 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	load(next)
	if t.Failed() {
		return
	}
	p := next.aiActors.profiles[aiCompanionProfiles]
	e = next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
	if lost {
		if _, ok := e.aiActor.resident.milestones[shinzoPrepared]; !ok || !e.eventNow(69) || next.shinzoLeg(e) != "" || next.advanceShinzo(e, shinzoFlight) || next.residentQuestFeatherCount(e, fordeFeather) != 1 || e.char.Gold != gold-cost {
			t.Fatal("lost return ticket authorized a flight or charge after rejoin")
		}
		return
	}
	if !e.eventNow(69) || next.shinzoLeg(e) != shinzoFlight || next.residentQuestFeatherCount(e, fordeFeather) != 1 {
		t.Fatalf("rejoin active=%v leg=%s tickets=%d position=%d %d,%d gold=%d returning=%v busy=%v low=%v cd=%v", e.eventNow(69), next.shinzoLeg(e), next.residentQuestFeatherCount(e, fordeFeather), e.floor, e.x, e.y, e.char.Gold, e.aiActor.resident.returning, e.busy(), next.belowEncounterHP(e, 65), e.aiActor.resident.nextPetQuest.Sub(now))
	}
	// A return to the village with event 69 but no ticket must not
	// purchase again, even with plenty of money and a free bag slot.
	slot, held := next.playerHeldFeather(e, 5000)
	if held == nil {
		t.Fatal("missing held feather")
	}
	e.inv[slot] = nil
	if next.shinzoLeg(e) != "" || e.char.Gold != gold-cost {
		t.Fatal("repeat purchase allowed")
	}
	e.inv[slot] = held
	_, back := next.playerHeldFeather(e, 2000)
	if legacy {
		if back != nil {
			t.Fatal("unexpected return ticket")
		}
		if !advance(next) || e.assistTask == nil || e.assistTask.training.budget != 0 {
			t.Fatal("legacy flight must not authorize any spending")
		}
		for range 300 {
			if e.floor == 5000 {
				break
			}
			if !advance(next) {
				return
			}
		}
		if e.floor != 5000 || e.char.Gold != gold-cost || next.residentQuestFeatherCount(e, fordeFeather) != 0 {
			t.Fatal("legacy flight missing or charged again")
		}
		return
	}
	if back == nil {
		t.Fatal("missing return ticket")
	}
	var fought, rejoined bool
	expected := gold - cost
	for range 3000 {
		if e.fight != nil {
			if rejoined {
				t.Fatal("fought again after jade")
			}
			if e.char.Gold != expected {
				t.Fatal("unexpected travel expense")
			}
			fought = true
			for i := 0; i < 100 && e.fight != nil; i++ {
				now = now.Add(time.Second)
				room := e.fight.room
				next.aiBattleCommands(e)
				next.resolveTurn(room)
			}
			expected = e.char.Gold // native combat rewards may change the balance
			if e.floor != 30607 {
				t.Fatalf("battle ended at %d", e.floor)
			}
		}
		if interrupted && !rejoined && e.eventNow(70) && !e.eventDone(69) {
			if e.floor != 30602 || next.hasItem(e, 19623) || !e.eventNow(69) {
				t.Fatal("bad hand-in checkpoint")
			}
			// Simulate an early return to Ford and persist the actual NPC flags.
			next.placeOnFloor(e, 5000, 45, 41, 0)
			next.removeAIActor(e.aiActor)
			if !next.Flush(8 * time.Second) {
				t.Fatal("flush jade")
			}
			next = New(g, db, slog.Default(), 1)
			defer close(next.saves)
			defer next.Flush(8 * time.Second)
			load(next)
			if t.Failed() {
				return
			}
			profile := next.aiActors.profiles[aiCompanionProfiles]
			e = next.placeAIActor(profile, profile.char.Floor, profile.char.X, profile.char.Y)
			if e.floor != 5000 || !e.eventNow(70) || !e.eventNow(69) || next.shinzoLeg(e) != shinzoFord {
				t.Fatalf("restart %d now=%v/%v leg=%q", e.floor, e.eventNow(69), e.eventNow(70), next.shinzoLeg(e))
			}
			rejoined = true
		}
		if e.eventNow(70) && e.eventDone(69) && e.floor == 5000 && e.assistTask == nil {
			break
		}
		if !advance(next) {
			return
		}
		if e.char.Gold != expected {
			t.Fatal("double charged")
		}
	}
	if interrupted != rejoined {
		t.Fatal("no interruption")
	}
	if !fought || !e.eventDone(69) || e.floor != 5000 || !e.eventNow(70) || next.hasItem(e, 19621) || next.hasItem(e, 19622) || next.hasItem(e, 19623) || next.shinzoLeg(e) != shinzoGrandma {
		t.Fatalf("incomplete at %d %d,%d fought=%v slots=%d pets=%d", e.floor, e.x, e.y, fought, next.freeBagSlots(e), e.pets.freeCount())
	}
	saved := e.pets.Pets
	for i := range e.pets.Pets {
		e.pets.Pets[i] = &Pet{TempNo: 1}
	}
	if next.shinzoLeg(e) != "" {
		t.Fatal("full pets allowed")
	}
	e.pets.Pets = saved

	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if e.inv[i] == nil {
			e.inv[i] = next.newItem(next.game.Items[13043])
		}
	}
	_, ticket := next.playerHeldFeather(e, 2000)
	if ticket == nil {
		t.Fatal("missing return fare")
	}
	ticket.Pile = 2
	if next.shinzoLeg(e) != "" {
		t.Fatal("stacked ticket would leave no necklace slot")
	}
	ticket.Pile = 1
	if next.shinzoLeg(e) != shinzoGrandma {
		t.Fatal("single ticket frees a slot")
	}
	for range 600 {
		if e.eventDone(70) {
			break
		}
		if !advance(next) {
			return
		}
	}
	if e.floor != 2000 || !e.eventDone(70) || !hasShinzoMarefia(e) || next.countItem(e, 19624) != 1 || e.char.Gold != expected || next.shinzoLeg(e) != "" {
		t.Fatalf("claim failed %d (%d,%d) done=%v gold=%d expected=%d", e.floor, e.x, e.y, e.eventDone(70), e.char.Gold, expected)
	}
}

func TestResidentShinzoExitRejoin(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 0
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 300, 266, 284)
		e.setEventDone(4)
		e.setEventDone(69)
		e.setEventNow(70)
		visitedHouse := false
		for range 500 {
			e.stepTokens = StepBurst
			visitedHouse = visitedHouse || e.floor == 30600
			if e.floor == 5000 {
				break
			}
			if w.shinzoLeg(e) != shinzoExit || !w.advanceShinzo(e, shinzoExit) {
				t.Errorf("return stalled on %d (%d,%d)", e.floor, e.x, e.y)
				return
			}
		}
		if !visitedHouse || e.floor != 5000 || !e.eventDone(69) || !e.eventNow(70) {
			t.Errorf("failed return on %d (%d,%d)", e.floor, e.x, e.y)
		}
	})
}

func TestResidentShinzoBackDoor(t *testing.T) {
	w, _, _ := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.suspended = false
		e := w.placeAIActor(p, 30606, 28, 9)
		e.setEventDone(4)
		e.setEventNow(69)
		e.setEventNow(70)
		seen := false
		for range 200 {
			if e.floor == 30600 {
				break
			}
			e.stepTokens = StepBurst
			seen = seen || e.floor == 300
			id, hint := w.shinzoHandoff(e)
			if id != "" || !strings.Contains(hint, "266,287") {
				t.Errorf("rear door %d %s %s", e.floor, id, hint)
				return
			}
			if w.shinzoLeg(e) != shinzoExit || !w.advanceShinzo(e, shinzoExit) {
				t.Errorf("stopped at %d %d,%d", e.floor, e.x, e.y)
				return
			}
		}
		if !seen || e.floor != 30600 || w.shinzoLeg(e) != shinzoFord {
			t.Errorf("not at Kui %d", e.floor)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestResidentShinzoFrontDoor(t *testing.T) {
	w, _, _ := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.suspended = false
		e := w.placeAIActor(p, 300, 279, 284)
		e.setEventDone(4)
		e.setEventNow(69)
		e.setEventNow(70)
		for range 200 {
			if e.floor != 300 {
				break
			}
			e.stepTokens = StepBurst
			id, hint := w.shinzoHandoff(e)
			if strings.Contains(hint, "后门") || id != shinzoFord || w.shinzoLeg(e) != shinzoFord || !w.advanceShinzo(e, shinzoFord) {
				t.Errorf("front %d,%d %s %s", e.x, e.y, id, hint)
				return
			}
		}
		if e.floor != 30600 || e.y != 21 {
			t.Errorf("wrong entrance %d %d,%d", e.floor, e.x, e.y)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
