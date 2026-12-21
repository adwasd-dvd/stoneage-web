package world

import (
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestCompassTrip(t *testing.T) {
	w, _, id, _, now := gapPlayer(t, "compass-trip")
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("needs 1.82 scripts")
	}
	if _, err := w.LoadAIResidentScripts(path); err != nil {
		t.Fatal(err)
	}
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 5000, 47, 32, 0)
		w.rnd = rand.New(rand.NewPCG(1565, 1))
		w.Rules.EncounterRate = 1
		e.noenemy = 0 // gapPlayer normally suppresses wild battles.
		rexSupplies(w, e)
		e.char.Level = 100
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
		e.char.HP, e.char.MP = w.maxHPMP(e)
		replayCompassPlayer(t, w, e, now)
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func replayCompassPlayer(t *testing.T, w *World, e *entity, now *time.Time) {
	t.Helper()
	bosses := 0
	for i, job := range []string{compassWalk, "quest:compass-guardians", "quest:compass-summit", compassPrizeID} {
		checkGiiru(t, w, e, job)
		cmd := proto.AssistTaskControl{ID: job}
		if i == 3 {
			for gem := 2528; gem <= 2531; gem++ {
				if !w.singleCompassGem(e, gem) {
					t.Error("summit did not preserve gems")
					return
				}
			}
			if declined, _ := w.startAssistTask(e, cmd); declined != nil {
				t.Error("prize without consent")
				return
			}
		}
		if i == 1 || i == 3 {
			cmd.ConfirmItems = []int{2528, 2529, 2530, 2531}
		}
		task, out := w.startAssistTask(e, cmd)
		if task == nil {
			t.Errorf("start %s %+v", job, out)
			return
		}
		for range 5000 {
			if task.state != "running" {
				break
			}
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			if e.fight != nil {
				if e.fight.room.npc != nil {
					bosses++
					t.Log("boss", bosses, e.floor, e.x, e.y, e.char.HP)
				}
				rexBattle(w, e)
			}
		}
		if task.state != "done" || e.floor != []int{31603, 31609, 31610, 31610}[i] {
			t.Errorf("stop %s %s %s at %d %d %d", job, task.state, task.detail, e.floor, e.x, e.y)
			return
		}
	}
	checkCompassPrize(t, w, e)
	if bosses != 12 {
		t.Errorf("bosses %d", bosses)
	}
}

func TestCompassResidentTrip(t *testing.T) {
	w, _, _, _, now := gapPlayer(t, "compass-ai")
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("needs 1.82 scripts")
	}
	if _, err := w.LoadAIResidentScripts(path); err != nil {
		t.Fatal(err)
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 5000, 47, 32)
		w.rnd = rand.New(rand.NewPCG(1565, 1))
		w.Rules.EncounterRate = 1
		pet := w.petAt(e, e.pets.Battle)
		for pet.Level < 110 {
			if w.petGainExp(e, pet, w.game.Battle.NextLevelExp(pet.Level)) != 1 {
				t.Error("pet")
				return
			}
		}
		pet.HP = w.petMaxHP(pet)
		rexSupplies(w, e)
		for e.char.Level < 110 {
			if w.gainExp(e, w.game.Battle.NextLevelExp(e.char.Level)) != 1 {
				t.Error("level")
				return
			}
		}
		e.char.Gold = 50000
		e.char.HP, e.char.MP = w.maxHPMP(e)
		replayCompassResident(t, w, e, now)
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func replayCompassResident(t *testing.T, w *World, e *entity, now *time.Time) {
	t.Helper()
	bosses := 0
	last := 0
	selected := map[string]bool{}
	for i := range 10000 {
		*now = now.Add(time.Second)
		e.stepTokens = StepBurst
		if e.assistTask != nil {
			w.advanceAssistTask(e, e.assistTask)
			w.stepResidentSharedAssist(e)
		} else {
			if w.belowEncounterHP(e, 65) && w.prepareAIResident(e) {
				continue
			}
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(e.aiActor.resident.intent)
			selected[bid.Quest] = true
			if last != e.floor || i%1000 == 0 {
				last = e.floor
				t.Log(i, e.char.HP, w.petAt(e, e.pets.Battle).HP, w.countItem(e, 1507), e.floor, e.x, e.y, bid.Goal, bid.Quest, e.aiActor.goal)
			}
			w.stepResidentSelectedSkill(e)
		}
		if e.fight != nil {
			if e.fight.room.npc != nil {
				bosses++
			}
			rexBattle(w, e)
		}
		if e.floor == 31610 && !w.hasItem(e, 2528) {
			break
		}
	}
	for _, id := range []string{compassWalk, "compass-guardians", "compass-summit", compassPrizeID} {
		if !selected[id] {
			t.Errorf("never selected %s", id)
		}
	}
	checkCompassPrize(t, w, e)
	if e.floor != 31610 || bosses != 12 || w.hasItem(e, 2528) {
		t.Errorf("end %d %d,%d bosses %d goal %s", e.floor, e.x, e.y, bosses, e.aiActor.goal)
	}
}

func TestCompassBattleReconnect(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "compass-login", 31603, 31, 31)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	const job = "quest:compass-guardians"
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 0
		w.rnd = rand.New(rand.NewPCG(1565, 1))
		e.char.Level = 100
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
		e.char.HP, e.char.MP = w.maxHPMP(e)
		task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: job, ConfirmItems: []int{2528, 2529, 2530, 2531}})
		if task == nil {
			t.Error(out)
			return
		}
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range 600 {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			if e.fight != nil {
				if w.countItem(e, 2528) == 1 && !w.hasItem(e, 2529) {
					return
				}
				rexBattle(w, e)
			}
		}
		t.Errorf("not in second fight %+v", task.result())
	})
	if t.Failed() {
		return
	}
	<-w.Leave(id, cl)
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	cl = &fakeClient{}
	w.Enter(saved, cl)
	offer := waitAssistCheckpointOffer(t, w, cl)
	if offer == nil || offer.ID != job {
		t.Fatalf("checkpoint %+v", offer)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	exChar(w, id, func(e *entity) {
		if e.assistTask == nil || e.assistTask.resumed == nil || w.countItem(e, 2528) != 1 || w.hasItem(e, 2529) {
			t.Errorf("incorrect resume %d %d,%d", e.floor, e.x, e.y)
			return
		}
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		battles := 0
		for range 5000 {
			if e.assistTask == nil {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			if e.fight != nil {
				battles++
				rexBattle(w, e)
			}
		}
		if battles != 7 || e.floor != 31609 {
			t.Errorf("battles %d end %d", battles, e.floor)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestCompassDefeat(t *testing.T) {
	w, _, id, _, now := gapPlayer(t, "compass-loss")
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 31603, 31, 31, 0)
		e.char.Level = 10
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.Rules.EncounterRate = 0
		w.rnd = rand.New(rand.NewPCG(1565, 1))
		task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: "quest:compass-guardians", ConfirmItems: []int{2528, 2529, 2530, 2531}})
		if task == nil {
			t.Error(out)
			return
		}
		for range 10 {
			*now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
			if e.fight != nil {
				rexBattle(w, e)
				break
			}
		}
		if task.state != "paused" || task.reason != assistReasonBattleLost || w.hasItem(e, 2528) {
			t.Errorf("defeat %+v floor %d", task.result(), e.floor)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestCompassPrizeSafety(t *testing.T) {
	w, _, id, _, now := gapPlayer(t, "compass-safe")
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 31610, 25, 35, 0)
		cmd := proto.AssistTaskControl{ID: compassPrizeID, ConfirmItems: []int{2528, 2529, 2530, 2531}}
		for _, gem := range cmd.ConfirmItems {
			if task, _ := w.startAssistTask(e, cmd); task != nil {
				t.Error("accepted missing gem")
				return
			}
			w.addItem(e.inv, w.newItem(w.game.Items[gem]))
		}
		e.inv[0] = w.newItem(w.game.Items[2528])
		if task, _ := w.startAssistTask(e, cmd); task != nil {
			t.Error("accepted equipped gem")
			return
		}
		e.inv[0] = nil
		task, out := w.startAssistTask(e, cmd)
		if task == nil {
			t.Error(out)
			return
		}
		w.addItem(e.inv, w.newItem(w.game.Items[2528]))
		*now = now.Add(time.Second)
		w.tickPlayerAssistTasks()
		if task.state != "stopped" || w.countItem(e, 2528) != 2 || w.countItem(e, 2531) != 1 {
			t.Errorf("stale consent %+v", task.result())
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestCompassResidentReload(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "compass.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	reward := 0
	for phase := range 3 {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		if phase == 0 {
			e := w.placeAIActor(p, 31610, 25, 35)
			for e.char.Level < 90 {
				if w.gainExp(e, g.Battle.NextLevelExp(e.char.Level)) != 1 {
					t.Fatal("level")
				}
			}
			e.char.HP, e.char.MP = w.maxHPMP(e)
			for id := 2528; id <= 2531; id++ {
				w.addItem(e.inv, w.newItem(g.Items[id]))
			}
		} else {
			w.startAIResident(p)
		}
		e := p.entity
		if e == nil || e.floor != 31610 {
			t.Fatal("missing resident")
		}
		if phase == 2 {
			if w.countItem(e, reward) != 1 {
				t.Fatal("missing reward")
			}
			for id := 2528; id <= 2531; id++ {
				if w.hasItem(e, id) {
					t.Fatal("gem restored")
				}
			}
			if _, v := w.residentCompass(e); v != 0 {
				t.Error("repeat")
			}
			return
		}
		for slot, it := range e.inv {
			if it != nil && compassGem(it.ID) && (!residentReservesQuestItem(e, it.ID) || w.residentJunk(e, slot) != nil || w.aiTradeItem(e, slot) != nil || w.bagJunk(e, slot, nil) != nil) {
				t.Fatalf("unprotected gem %d", it.ID)
			}
		}
		if phase == 1 {
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(e.aiActor.resident.intent)
			// Also exercise an exchange dispatched as fallback when the
			// preferred action cannot start. Both scores predate the prize.
			r := e.aiActor.resident
			r.intent.Goal = "unavailable"
			r.intent.Ranking = &[13]residentBid{{Goal: r.intent.Goal}, bid}
			r.intent.Until = w.now().Add(time.Hour)
			r.nextIntent = r.intent.Until
			if bid.Quest != compassPrizeID || !w.stepResidentSelectedSkill(e) {
				t.Fatalf("choice %s %s", bid.Goal, bid.Quest)
			}
			now := w.now()
			w.now = func() time.Time { return now }
			for range 100 {
				if e.assistTask == nil {
					break
				}
				now = now.Add(time.Second)
				e.stepTokens = StepBurst
				w.advanceAssistTask(e, e.assistTask)
				w.stepResidentSharedAssist(e)
			}
			for _, id := range compassPrizes {
				if w.hasItem(e, id) {
					if reward != 0 {
						t.Fatal("multiple rewards")
					}
					reward = id
				}
			}
			if now.Before(r.intent.Until) || now.Before(r.nextIntent) {
				t.Fatal("fallback exchange kept stale scores")
			}
			if reward == 0 {
				t.Fatal("missing reward")
			}
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
	}
}

func checkCompassPrize(t *testing.T, w *World, e *entity) {
	t.Helper()
	for gem := 2528; gem <= 2531; gem++ {
		if w.hasItem(e, gem) {
			t.Errorf("retained %d", gem)
		}
	}
	prizes := 0
	for _, id := range compassPrizes {
		prizes += w.countItem(e, id)
	}
	if prizes != 1 {
		t.Errorf("prize count %d", prizes)
	}
}
