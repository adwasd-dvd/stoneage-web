package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestDarkKnowledgeRequirements(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "dark-facts")
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Points = 100, 0
		e.pets = &petBag{Battle: -1, Ride: -1}
		task := &playerAssistTask{rebirth: &playerAssistRebirth{chain: true}}
		if k := w.assistHelpPlan(e, task).QuestKnowledge; k == nil || !strings.Contains(k.Next, "碧青") {
			t.Errorf("missing cave %+v", k)
		}
		for _, ev := range transNeedEvents {
			e.setEventDone(ev)
		}
		for i, name := range []string{"地", "水", "火", "风"} {
			e.char.Trans = i
			k := w.questKnowledgeFor(e, "quest:dark-cave-maze")
			if k == nil || k.Dark == nil || !slices.Equal(k.Dark.Missing, []string{name}) {
				t.Errorf("trans %d %+v", i, k)
			}
		}
		e.char.Trans = 4
		for i, temp := range []int{693, 694, 903, 94} {
			e.pets.Pets[i] = &Pet{TempNo: temp}
		}
		k := w.assistHelpPlan(e, task)
		if d := k.QuestKnowledge.Dark; d.Reserve != 1 || !slices.Equal(d.Missing, []string{"火", "风"}) {
			t.Errorf("fifth %+v", d)
		}
		e.pets.Pets[0].Away = true
		if k.matches(w.assistHelpPlan(e, task)) {
			t.Error("accepted stale pet eligibility")
		}
		e.char.Trans = 5
		e.setEventDone(175)
		for i := range 14 {
			e.inv[data.EquipSlots+i] = w.newItem(w.game.Items[transShard])
		}
		six := w.questKnowledgeFor(e, residentRebirthScript.ID)
		if d := six.Dark; len(d.Missing) != 0 || d.Short != 1 || !d.NeedsElder || len(d.SixthQuests) != 3 || d.Reserve != 0 {
			t.Errorf("sixth %+v", d)
		}
		e.pets.Pets[0] = &Pet{TempNo: transElderPets[0], Trans: 2}
		for _, ev := range transSixEvents {
			e.setEventDone(ev)
		}
		e.inv[data.EquipSlots+14] = w.newItem(w.game.Items[transShard])
		w.placeOnFloor(e, spiritKingFloor, 31, 28, 0)
		ready := w.questKnowledgeFor(e, darkChainID)
		if ready.Phase != "handoff" || ready.Dark.Shards != 15 || ready.Dark.Short != 0 || ready.Dark.NeedsElder || e.char.Trans != 5 || e.window != nil || w.countItem(e, transShard) != 15 || task.rebirth.approval != "" {
			t.Errorf("handoff %+v", ready)
		}
		e.char.Trans = transMax
		if w.questKnowledgeFor(e, darkChainID).Phase != "done" {
			t.Error("max rebirth")
		}
	})
}

func TestDarkKnowledgeLedger(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		w.aiActors.workLedger = residentLedgerOn
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 91, 90)
		e.char.Level, e.char.Points = 100, 0
		for _, ev := range transNeedEvents {
			e.setEventDone(ev)
		}
		l := &residentWorkLedger{Life: e.char.ID}
		r := e.aiActor.resident
		r.sharedAssist = &residentSharedAssist{id: residentRebirthScript.ID}
		l.current = w.residentCurrentWork(e)
		e.aiActor.resident.workLedger = l
		if k := w.actorObservation(e).QuestKnowledge; k == nil || k.Dark == nil || k.Dark.SpawnHere {
			t.Errorf("ledger %+v", k)
		}
		r.sharedAssist = nil
		if k := w.actorObservation(e).QuestKnowledge; k != nil {
			t.Error("leaked rebirth goal")
		}
		for _, floor := range []int{32004, 32006, 32008, 32012, 32005} {
			w.placeOnFloor(e, floor, 12, 12, 0)
			if k := w.actorObservation(e).QuestKnowledge; k == nil || k.Dark == nil || k.Dark.SpawnHere != (floor != 32005) {
				t.Errorf("floor %d %+v", floor, k)
			}
		}
	})
}
