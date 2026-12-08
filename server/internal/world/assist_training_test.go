package world

import (
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestPlayerAssistTrainingFromFishingVillageToAbuSix(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "assist-abu-six", 2000, 106, 79)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		w.Rules.EncounterRate = 1
		e := w.players[id]
		if e.floor != 2000 {
			t.Errorf("training fixture entered map %d instead of the fishing village", e.floor)
		}
		e.char.Level, e.char.HP, e.noenemy = 30, -1, 1
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: "abu-sixth-floor-training", Action: "start"})
	w.Do(func() {
		e := w.players[id]
		now := w.now()
		clock := w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 1800 {
			if e.assistTask == nil || e.assistTask.state != "running" || e.assistTask.training.area > 0 {
				break
			}
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		if e.assistTask == nil || e.assistTask.training.area != 78 {
			if e.assistTask == nil {
				t.Error("Abu script stopped before arriving")
			} else {
				t.Errorf("Abu script stopped at %d (%d,%d): %s", e.floor, e.x, e.y, e.assistTask.detail)
			}
			return
		}
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if e.floor != 10006 || area == nil || area.Index != 78 || e.fight != nil {
			t.Errorf("arrived at incorrect native encounter area: %d (%d,%d)", e.floor, e.x, e.y)
			return
		}
		e.noenemy = 0
		now = now.Add(11 * time.Second)
		w.tickPlayerAssistTasks()
		if e.fight == nil || e.fight.room.practiceArea != area {
			t.Error("training must initiate a native encounter at the destination")
			return
		}
		e.fight.b.F[e.fight.slot].Escaped = true
		w.endBattle(e.fight.room, -1)
		if e.assistTask.training.wins != 0 {
			t.Error("escape was counted as a win")
		}
		for range assistTrainingWins {
			now = now.Add(11 * time.Second)
			w.tickPlayerAssistTasks()
			if e.fight == nil {
				t.Error("training failed to start the next native battle")
				return
			}
			w.endBattle(e.fight.room, 0)
		}
		w.tickPlayerAssistTasks()
		if e.assistTask != nil {
			t.Error("native training did not complete after ten wins")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("a native script tick panicked")
	}
}

func TestPlayerAssistTrainingBuysOnlyWithConsentAndReachesNamida(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "assist-namida", 100, 148, 632)
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	slot := givePet(t, w, id, petEnemy(t, game, 1), 48)
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.HP, e.char.Gold, e.char.Charm, e.noenemy = 53, -1, 1000, 100, 1
		e.pets.Battle = slot
		p := w.petAt(e, slot)
		p.VariableAI, p.HP = 10000, w.petMaxHP(p)
		w.Rules.EncounterRate = 1
	})
	const route = "jaruga-namida-training"
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: route, Action: "start"})
	advance := func(expectedArea int) {
		w.Do(func() {
			e := w.players[id]
			now := w.now()
			clock := w.now
			defer func() { w.now = clock }()
			w.now = func() time.Time { return now }
			for range 2200 {
				if e.assistTask == nil || e.assistTask.state != "running" || e.assistTask.training.area > 0 {
					break
				}
				now = now.Add(time.Second)
				w.tickPlayerAssistTasks()
			}
			if e.assistTask == nil {
				t.Error("Namida script ended prematurely")
				return
			}
			if expectedArea == 0 {
				if e.floor != 1100 || e.assistTask.state != "paused" || e.char.Gold != 1000 || w.hasItem(e, 2422) {
					t.Errorf("unapproved purchase: map=%d, gold=%d, status=%s", e.floor, e.char.Gold, e.assistTask.detail)
				}
			} else if e.assistTask.training.area != expectedArea || e.char.Gold != 800 || !w.hasItem(e, 2422) {
				t.Errorf("expected one native ticket and Namida area %d: map=%d (%d,%d), gold=%d, status=%s", expectedArea, e.floor, e.x, e.y, e.char.Gold, e.assistTask.detail)
			}
		})
	}
	advance(0)
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: route, Action: "start", ConfirmGold: true})
	advance(996)
	if w.Panics() != 0 {
		t.Fatal("a native script tick panicked")
	}
}

func TestStopTrainingDuringBattlePreventsNextEncounter(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "stop-abu-training", 10006, 25, 50)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	const route = "abu-sixth-floor-training"
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: route, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.HP = 30, -1
		w.Rules.EncounterRate = 1
		clock := w.now
		now := clock()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for tick := 0; tick < 30 && e.fight == nil; tick++ {
			w.tickPlayerAssistTasks()
			now = now.Add(11 * time.Second)
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: route, Action: "stop"})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != nil || e.fight == nil {
			t.Error("stopping the script should leave the current battle active")
			return
		}
		w.endBattle(e.fight.room, 0)
		clock := w.now
		now := clock()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range 6 {
			now = now.Add(11 * time.Second)
			w.tickPlayerAssistTasks()
			if e.fight != nil {
				t.Error("stopped route triggered a new encounter")
				return
			}
		}
	})
	for _, msg := range client.take() {
		if status, ok := msg.(*proto.AssistTaskStatus); ok && status.ID == route && status.State == "stopped" {
			return
		}
	}
	t.Fatal("client did not receive the stopped status for the active route")
}
