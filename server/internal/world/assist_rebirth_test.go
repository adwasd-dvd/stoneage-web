package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestPlayerAssistRebirthUsesNativeRequirementsAndConfirmation(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "assist-character-rebirth", spiritKingFloor, 31, 28)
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
