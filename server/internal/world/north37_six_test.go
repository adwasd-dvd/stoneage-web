package world

import (
	"strconv"
	"testing"

	"sa/server/internal/proto"
)

func checkNorth37Awards(t *testing.T, w *World, e *entity, gold int) {
	t.Helper()
	count := residentScriptItemCounts(e)
	for _, it := range parsePool(e.char.Pool) {
		count[it.ID] += it.count()
	}
	if count[2688]+count[2689]+count[2690] != 1 {
		t.Error("Marju weapon")
	}
	for _, i := range []int{2415, 1052, 1357, 2421, 2474, 2448, 2450, 2697, 2477, 13066, 13041} {
		if count[i] != 1 {
			t.Errorf("item %d count %d", i, count[i])
		}
	}
	for _, i := range []int{2, 3, 5, 9, 10, 11, 12, 13, 37, 38} {
		if !e.eventDone(i) {
			t.Error("event", i)
		}
	}
	if e.floor != 1112 || e.char.Gold != gold {
		t.Error("finish", e.floor, e.char.Gold)
	}
	for _, i := range []int{2414, 2416, 2419, 2420, 2423, 2428, 2429, 2430, 2431, 2687} {
		if count[i] != 0 {
			t.Errorf("unspent quest material %d", i)
		}
	}
	t.Log("eight awards, final balance", e.char.Gold)
}

func north37Continue(t *testing.T, w *World, e *entity, stage int) bool {
	t.Helper()
	var a proto.AssistScript
	switch stage {
	case 9:
		a = w.samugirStoreEntry(e)
	case 10:
		a = w.mineEntry(e)
	case 11, 13:
		a = w.yamTripEntry(e)
	case 12:
		return playYam(t, w, e)
	case 14:
		a, _ = w.sadonEntry(e)
	}
	t.Log("stage", stage, a.Title, "map", e.floor, "balance", e.char.Gold)
	if a.Reason != "" {
		t.Error(a.Reason)
		return false
	}
	if isResident(e) {
		w.chooseResidentIntent(e)
		b := residentSelectedBid(e.aiActor.resident.intent)
		if b.Quest != a.ID || !w.runResidentScoredAction(e, b) {
			_, s := w.residentSamugirStore(e)
			_, m := w.residentMine(e)
			_, y := w.residentYamTrip(e)
			_, d := w.residentSadon(e)
			pet := w.petAt(e, e.pets.Battle)
			if pet != nil {
				t.Log("pet", pet.HP, w.petMaxHP(pet), w.petLoyalty(e, pet), w.residentReadyForDangerRetry(e))
			}
			t.Errorf("stage %d wanted %s got %s %s %s ready=%t offers=%v/%v/%v/%v", stage, a.ID, b.Goal, b.Quest, b.Reason, w.residentIslandQuestReady(e), s, m, y, d)
			return false
		}
	} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs, GoldLimit: a.GoldBudget, ConfirmGold: a.GoldBudget > 0}); task == nil {
		t.Error(out)
		return false
	}
	if guards := runGemTest(t, w, e, 0); stage == 14 && guards != 3 {
		t.Error("Sadon battles", guards)
	}
	return !t.Failed()
}

func north37FinishPlayer(t *testing.T, w *World, id int, cl *fakeClient, reload func()) {
	t.Helper()
	for stage := 9; stage <= 14; stage++ {
		var slots []int
		var clerk int
		exChar(w, id, func(e *entity) {
			checkNorthNext(t, w, e, northSix, map[int]string{9: samugirStoreID, 10: mineID, 11: yamTripID, 12: northAxe, 13: yamTripID, 14: sadonID}[stage])
			if !north37Continue(t, w, e, stage) || stage != 9 {
				return
			}
			clerk = w.samugirClerk().id
			for _, item := range []int{2688, 2689, 2690, 1052, 1357, 2421} {
				if slot := residentFreightFeatherItemSlot(e, item); slot >= 0 {
					slots = append(slots, slot+1)
				}
			}
		})
		if t.Failed() || w.Panics() != 0 {
			t.Fatal("stage", stage)
		}
		if stage == 9 {
			if len(slots) != 4 {
				t.Fatal("missing prizes")
			}
			cl.take()
			w.Talk(id, clerk)
			menu, ok := find[*proto.NpcWindow](cl.take())
			if !ok || menu.Seq != seqPoolStart {
				t.Fatal("no menu")
			}
			w.NpcWindowReply(id, clerk, menu.Seq, 0, "1")
			for _, slot := range slots {
				m, ok := find[*proto.ShopWindow](cl.take())
				if !ok {
					t.Fatal("no shop")
				}
				w.NpcWindowReply(id, clerk, windowWire2799(t, w, id, clerk, seqPoolPool, m.Seq), 0, strconv.Itoa(slot))
			}
			reload()
			exChar(w, id, func(e *entity) {
				if len(parsePool(e.char.Pool)) != 5 || e.char.Gold != 39800 {
					t.Error("stored")
				}
				south35Walk(w, e, aiWaypoint{x: 10, y: 25, exitFloor: 1000})
			})
		}
		reload()
	}
	exChar(w, id, func(e *entity) { checkNorth37Awards(t, w, e, 34800) })
}

// A resident returning by feather and one arriving on foot both see
// the continuation. A trip back to the village alone is not a quest.
func TestNorth37SadonChoices(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "sachoice", 1000, 85, 100)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(_ *entity) {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		gemLibrary(t, w)
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1000, 92, 99)
		equipGemTraveller(t, w, e)
		removeAntelopeFeather(e)
		if _, v := w.residentSadon(e); v > 0 {
			t.Error("unrelated arrival")
		}
		for _, i := range []int{2, 4, 37, 38} {
			e.setEventDone(i)
		}
		for _, i := range []int{2415, 2697, 13061, 13072} {
			w.addItem(e.inv, w.newItem(g.Items[i]))
		}
		r := e.aiActor.resident
		r.disposition.Style = "做任务"
		if _, v := w.residentMeng(e); v != 5 {
			t.Error("qualified quest preference", v, w.mengEntry(e).Reason, w.north37MengGuardsReady(e))
		}
		r.disposition.Style = "冲级"
		if _, v := w.residentMeng(e); v >= 5 {
			t.Error("changed other preference")
		}
		r.disposition.Style = "做任务"
		w.addItem(e.inv, w.newItem(g.Items[2477]))
		if _, v := w.residentMeng(e); v >= 5 {
			t.Error("paid mining displaced")
		}
		for _, event := range []int{9, 10, 11, 12} {
			e.setEventDone(event)
		}
		e.setEventDone(3)
		e.setEventDone(5)
		w.addItem(e.inv, w.newItem(g.Items[2474]))
		if _, v := w.residentSadon(e); v > 0 {
			t.Error("no axe")
		}
		w.addItem(e.inv, w.newItem(g.Items[2448]))
		if _, v := w.residentSadon(e); v <= 0 {
			t.Error("flight landing")
		}
		e.clearEvent(4)
		if _, v := w.residentSadon(e); v > 0 {
			t.Error("not adult")
		}
		e.setEventDone(4)
		pet := w.petAt(e, e.pets.Battle)
		hp := pet.HP
		pet.HP = 0
		if _, v := w.residentSadon(e); v > 0 {
			t.Error("injured pet")
		}
		pet.HP = hp
		for w.freeBagSlots(e) >= 4 {
			if w.addItem(e.inv, w.newItem(g.Items[2414])) < 0 {
				t.Error("fill")
				return
			}
		}
		if _, v := w.residentSadon(e); v > 0 {
			t.Error("insufficient bag")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
