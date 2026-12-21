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
			e.closeBattleScreen() // the client's BattleDone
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
		p.VariableAI = 10000
		prepareNamidaTeam(w, e, p)
		w.Rules.EncounterRate = 1
	})
	const route = "jaruga-namida-training"
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: route, Action: "start"})
	var token string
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
			} else if expectedArea < 0 {
				task := e.assistTask
				if task.state != "paused" || task.bridge == nil || e.fight != nil || e.char.Gold != 800 || !w.hasItem(e, 2422) {
					t.Errorf("expected a separate guard offer at (%d,%d): %s", e.x, e.y, task.detail)
					return
				}
				token = task.bridge.token
				now = now.Add(30 * time.Second)
				w.controlBridge(e, task, proto.AssistTaskControl{ID: route, Action: "guard", GuardToken: token})
				if e.fight == nil {
					t.Error("missing guard fight")
				}
			} else if e.assistTask.training.area != expectedArea || e.char.Gold != 800 || !w.hasItem(e, 2422) {
				t.Errorf("expected one native ticket and Namida area %d: map=%d (%d,%d), gold=%d, status=%s", expectedArea, e.floor, e.x, e.y, e.char.Gold, e.assistTask.detail)
			}
		})
	}
	advance(0)
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: route, Action: "start", ConfirmGold: true})
	advance(-1)
	if token == "" {
		t.Fatal("missing consent token")
	}
	for range 40 {
		var active bool
		w.Do(func() { active = w.players[id].fight != nil })
		if !active {
			break
		}
		w.BattlePetCommand(id, -1, -1)
		w.BattleCommand(id, "attack", -1, -1)
	}
	w.Do(func() { e := w.players[id]; e.closeBattleScreen(); w.tickPlayerAssistTasks() })
	advance(996)
	if w.Panics() != 0 {
		t.Fatal("a native script tick panicked")
	}
}
