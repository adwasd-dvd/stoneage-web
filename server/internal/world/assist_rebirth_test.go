package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestPlayerAssistRebirthUsesNativeRequirementsAndConfirmation(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "assist-character-rebirth", spiritKingFloor, 29, 57)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	var prompt string
	var guardian *Pet
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Points = 80, 0
		if _, reason := w.characterRebirthReadiness(e); !strings.Contains(reason, "碧青洞窟") {
			t.Errorf("missing native cave prerequisites: %s", reason)
		}
		for _, ev := range transNeedEvents {
			e.setEventDone(ev)
		}
		guardian = w.petFromEnemy(game.Battle.Enemies[1373])
		w.addPet(e, guardian)
		e.char.Points = 2
		if entry := w.playerAssistRebirthEntry(e); entry.Rebirth != "" || !strings.Contains(entry.Reason, "属性点") {
			t.Errorf("point allocation should be required before requesting consent: %+v", entry)
		}
		e.char.Points = 0
		e.pets.Pets[1] = &Pet{TempNo: transPetRebel, Level: 80}
		if entry := w.playerAssistRebirthEntry(e); entry.Rebirth != "" || !strings.Contains(entry.Reason, "玛蕾菲雅") {
			t.Errorf("character script must not trigger native pet rebirth or removal: %+v", entry)
		}
		e.pets.Pets[1] = nil
		prompt = w.playerAssistRebirthEntry(e).Rebirth
		if !strings.Contains(prompt, guardian.displayName()) || !strings.Contains(prompt, "1 级") {
			t.Errorf("missing explicit native consequences in prompt: %s", prompt)
		}
	})
	if t.Failed() {
		return
	}
	for _, confirmation := range []string{"", "另一只宠物"} {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: residentRebirthScript.ID, Action: "start", ConfirmRebirth: confirmation})
		w.Do(func() {
			w.tickPlayerAssistTasks()
			e := w.players[id]
			if e.assistTask != nil || e.char.Trans != 0 || e.pets.Pets[0] != guardian {
				t.Error("missing or stale approval must leave the character and guardian unchanged")
			}
		})
	}
	// A differently named eligible pet after consent must not be handed over.
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: residentRebirthScript.ID, Action: "start", ConfirmRebirth: prompt})
	w.Do(func() {
		e := w.players[id]
		other := w.petFromEnemy(game.Battle.Enemies[1373])
		other.Name = "另一个守护兽"
		e.pets.Pets[0] = other
		w.tickPlayerAssistTasks()
		if e.assistTask != nil || e.char.Trans != 0 || e.pets.Pets[0] != other {
			t.Error("changing the selected guardian must invalidate the current run")
		}
		e.pets.Pets[0] = guardian
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: residentRebirthScript.ID, Action: "start", ConfirmRebirth: prompt})
	w.Do(func() {
		e := w.players[id]
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 90 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		if e.assistTask != nil || e.char.Trans != 1 || e.char.Level != 1 || e.floor == spiritKingFloor ||
			transFindPet(e, func(pet *Pet) bool { return pet == guardian }) >= 0 {
			t.Errorf("expected native rebirth and village arrival, got level %d, rebirth %d, floor %d", e.char.Level, e.char.Trans, e.floor)
		}
	})
	if w.Panics() != 0 {
		t.Error("rebirth script panicked")
	}
}

func TestPlayerRebirthPartyRespectsNativeGates(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "rebirth-party-route", 32001, 29, 3)
	c.Level, c.Points = 80, 0
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	var companion *entity
	var confirmation string
	exChar(w, id, func(e *entity) {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		w.addPet(e, w.petFromEnemy(game.Battle.Enemies[1373]))
		companion = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], e.floor, e.x, e.y)
		w.joinPartyMain(companion, e)
		entry := w.playerAssistRebirthEntry(e)
		if entry.Reason != "" || entry.Rebirth == "" {
			t.Errorf("party leader could not start inside the cave: %+v", entry)
		}
		confirmation = entry.Rebirth
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: residentRebirthScript.ID, Action: "start", ConfirmRebirth: confirmation})
	clock, now := w.now, w.now()
	advance := func(e *entity, untilFloor int) {
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 3600 {
			if e.floor == untilFloor || e.fight != nil || e.assistTask == nil || e.assistTask.state != "running" {
				return
			}
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
	}
	finishBoss := func(e *entity, boss, landing int) {
		if e.floor != boss || e.fight == nil || companion.fight == nil || e.fight.room != companion.fight.room {
			t.Errorf("party did not reach native boss %d together (leader on %d, companion on %d)", boss, e.floor, companion.floor)
			return
		}
		// Exercise the native post-win callback without depending on battle rolls.
		room := e.fight.room
		for _, fighter := range e.fight.b.F {
			if fighter != nil && fighter.Enemy() {
				fighter.HP = 0
			}
		}
		e.fight.cmd = &battle.Command{Kind: battle.Guard, Target: -1}
		w.aiBattleCommands(companion)
		w.tryResolve(room)
		if e.floor != landing || companion.floor != landing || !e.isLeader() || companion.party != e.party {
			t.Errorf("native boss win did not move the party to %d together", landing)
		}
	}
	exChar(w, id, func(e *entity) {
		advance(e, 0)
		finishBoss(e, 32010, 32011)
		if t.Failed() {
			return
		}
		advance(e, 0)
		if e.floor != 32016 || companion.floor != 32016 || e.assistTask == nil ||
			e.assistTask.state != "paused" || !strings.Contains(e.assistTask.detail, "先离开队伍") {
			t.Errorf("native solo gate failed to pause the party on floor 32016")
			return
		}
		w.leaveParty(e, false)
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: residentRebirthScript.ID, Action: "resume"})
	exChar(w, id, func(e *entity) {
		advance(e, 32017)
		if e.floor != 32017 || e.assistTask == nil || e.assistTask.state != "running" {
			t.Error("the same script did not resume through the native solo gate")
			return
		}
		// Recreate a party whose other member already crossed the solo gate.
		w.placeOnFloor(companion, e.floor, e.x, e.y, e.dir)
		w.joinPartyMain(companion, e)
		advance(e, 0)
		finishBoss(e, 32020, spiritKingFloor)
		if t.Failed() {
			return
		}
		advance(e, 0)
		if e.assistTask == nil || e.assistTask.state != "paused" ||
			!strings.Contains(e.assistTask.detail, "精灵王房间守门人") || e.char.Trans != 0 {
			t.Error("expected the final solo gate to pause before rebirth")
		}
	})
}
