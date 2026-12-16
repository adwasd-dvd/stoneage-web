package world

import (
	"log/slog"
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestSigTrialResident(t *testing.T) {
	w, db, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		clock := w.now
		now := clock()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.rnd = rand.New(rand.NewPCG(1371, 83))
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.suspended = false
		e := w.placeAIActor(p, 60040, 17, 16)
		e.pets = parsePets("")
		e.char.Level = 135
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 3500, 3500, 3500, 1400
		e.char.HP, e.char.MP = w.maxHPMP(e)
		gold := e.char.Gold
		w.Rules.EncounterRate = 1
		e.setEventDone(81)
		for _, n := range []int{71, 82, 83} {
			e.setEventNow(n)
		}
		if w.sigReady(e) {
			t.Error("missing radish")
		}
		w.addItem(e.inv, w.newItem(w.game.Items[sigRadish]))
		for _, n := range []int{71, 82, 83} {
			e.clearEventNow(n)
			if w.sigReady(e) {
				t.Errorf("missing event %d", n)
			}
			e.setEventNow(n)
		}
		e.setEventDone(83)
		e.setEventNow(174)
		if w.sigReady(e) {
			t.Error("wrong mission")
		}
		e.clearEvent(83)
		e.clearEventNow(174)
		e.setEventNow(83)
		for i := range e.pets.Pets {
			e.pets.Pets[i] = &Pet{}
		}
		if w.sigReady(e) {
			t.Error("full pets")
		}
		e.pets = parsePets("")
		for range 15 {
			w.addItem(e.inv, w.newItem(w.game.Items[2187]))
		}
		flag, maze := false, false
		battles, boss := 0, 0
		for i := 0; i < 4000 && !e.eventDone(83); i++ {
			now = now.Add(11 * time.Second)
			e.stepTokens = StepBurst
			if e.fight != nil {
				if e.floor == 60044 {
					boss++
				} else {
					battles++
				}
				for n := 0; n < 100 && e.fight != nil; n++ {
					room := e.fight.room
					w.aiBattleCommands(e)
					w.resolveTurn(room)
				}
				if e.fight != nil {
					t.Error("stuck fight")
					return
				}
				continue
			}
			if w.hasItem(e, sigFlag) {
				flag = true
			}
			if task := e.assistTask; task != nil {
				if !flag {
					t.Error("started before flag")
					return
				}
				maze = true
				w.advanceAssistTask(e, task)
				if task.state == "paused" || task.state == "failed" {
					t.Errorf("route %d %+v", e.floor, task.result())
					return
				}
				w.stepResidentSharedAssist(e)
				continue
			}
			if w.belowEncounterHP(e, 65) && w.prepareAIResident(e) {
				continue
			}
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(p.resident.intent)
			if bid.Quest != sigQuest || !w.stepResidentSelectedSkill(e) {
				t.Errorf("stopped %d %d,%d %s ready=%v hp=%d gate=%v boss=%v reward=%v flag=%v fights=%d", e.floor, e.x, e.y, bid.Quest, w.sigEligible(e), e.char.HP, w.shinzoContactAt(60040, sigGate) != nil, w.shinzoContactAt(60044, sigBoss) != nil, w.shinzoContactAt(60045, sigReward) != nil, flag, battles)
				return
			}
		}
		t.Logf("wild=%d boss=%d flag=%v route=%v floor=%d done=%v", battles, boss, flag, maze, e.floor, e.eventDone(83))
		if !flag || !maze || boss != 1 || battles == 0 || w.hasItem(e, sigFlag) || !w.hasItem(e, sigRadish) || !e.eventDone(83) || e.floor != 60045 || e.char.Gold != gold || e.pets.freeCount() != PetSlots-1 || w.sigReady(e) {
			t.Errorf("invalid settlement gold=%d/%d radish=%v pets=%d", e.char.Gold, gold, w.hasItem(e, sigRadish), e.pets.freeCount())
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
	e := next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
	if !e.eventDone(83) || e.pets.freeCount() != PetSlots-1 || next.sigReady(e) {
		t.Fatal("reward lost or selectable again")
	}
	for _, pet := range e.pets.Pets {
		if pet != nil && pet.TempNo == g.Battle.Enemies[1733].TempNo {
			return
		}
	}
	t.Fatal("missing Laski")
}

func TestSigTrialBacktrack(t *testing.T) {
	w, db, _ := setup(t)
	loadSealLibrary(t, w, false)
	c := newChar(t, db, "flags", 60044, 6, 7)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	gold := 0
	w.Do(func() { e := w.players[id]; e.char.Level = 135; e.noenemy = 1 << 30; gold = e.char.Gold })
	walk := classicWalkReplay(t, w, id, gold)
	walk(sigReturn, 60043, 34, 33)
	giveItem(w, id, sigFlag)
	walk(sigMaze, 60044, 6, 7)
}

func TestSigTrialHuntButton(t *testing.T) {
	w, client, id, _, now := gapPlayer(t, "sig-hunt")
	loadSealLibrary(t, w, false)
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 60041, 3, 29, 0)
		e.char.Level = 135
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.noenemy = 0
		w.Rules.EncounterRate = 1
		task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: sigMaze})
		if task == nil {
			t.Errorf("fixture %v", result)
			return
		}
		w.pausePlayerAssistTaskFor(e, sigWaiting, sigHuntHint)
	})
	if t.Failed() {
		return
	}
	client.take()
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "sig-flag-start"})
	status, ok := findLast[*proto.AssistTaskStatus](client.take())
	if !ok || status.PauseKind != string(sigHunting) {
		t.Fatalf("hunt not armed %+v", status)
	}
	w.Do(func() {
		e := w.players[id]
		*now = now.Add(11 * time.Second)
		w.tickPlayerAssistTasks()
		if e.fight == nil || e.assistTask.state != "paused" || e.assist.hunt != "" {
			t.Error("expected a task-scoped encounter")
		}
	})
}
