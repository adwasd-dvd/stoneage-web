package world

import (
	"strings"
	"testing"

	"sa/server/internal/proto"
)

// Isolate the native exchanges and SQLite round trips from travel.
func TestHaroHerbDelivery(t *testing.T) {
	w, db, _ := setup(t)
	girl := findNPC(t, w, "ExChangeMan", "jaruga/event/event01_1")
	doc := findNPC(t, w, "ExChangeMan", "jaruga/event/event01_2")
	c, cl := besideNPC(t, w, db, "herb", girl)
	id := int(c.ID)
	talk := func(n *entity) {
		t.Helper()
		exChar(w, id, func(e *entity) { w.placeOnFloor(e, n.floor, n.x, n.y+1, 0) })
		cl.take()
		win, _ := exTalk(w, cl, id, n)
		if win == nil {
			t.Fatal("missing window")
		}
		exFinish(w, cl, id, n, win)
	}
	reload := func() {
		<-w.Leave(id, cl)
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
	}
	talk(girl)
	exChar(w, id, func(e *entity) {
		if !e.eventNow(1) {
			t.Error("request failed")
		}
	})
	talk(doc)
	talk(doc)
	reload()
	if exCount(w, id, 2401) != 1 {
		t.Fatal("expected exactly one herb after reload")
	}
	exChar(w, id, func(e *entity) {
		e.char.HP = 1
		maxHP, _ := w.maxHPMP(e)
		if w.assistHealTarget(e, fieldRecovery{medicine: true}, nil, 0, maxHP, 1) {
			t.Error("field assist consumed the quest herb")
		}
	})
	talk(girl)
	reload()
	cl.take()
	win, msgs := exTalk(w, cl, id, girl)
	if say, ok := find[*proto.NpcTalk](msgs); win != nil || !ok || !strings.Contains(say.Text, "大恩大德") {
		t.Error("expected completed dialogue after reload")
	}
	exChar(w, id, func(e *entity) {
		if !e.eventDone(1) || w.countItem(e, 2401) != 0 || w.countItem(e, 2427) != 1 {
			t.Errorf("delivery done=%v herb=%d charm=%d", e.eventDone(1), w.countItem(e, 2401), w.countItem(e, 2427))
		}
	})
}

func TestHaroHerbChoices(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "ExChangeMan", "jaruga/event/event01_1")
	c, _ := besideNPC(t, w, db, "choices", n)
	id := int(c.ID)
	giveItem(w, id, 2401)
	var manual int
	exChar(w, id, func(e *entity) {
		herb := w.recoveryItemSlot(e)
		manual = herb
		if herb < 0 {
			t.Error("ordinary recovery unavailable")
			return
		}
		check := func(want int) {
			t.Helper()
			for _, slot := range []int{w.recoveryItemSlot(e), w.residentRecoverySlotFor(e, true, false, 100), w.residentRecoverySlotFor(e, true, true, 100)} {
				if slot != want {
					t.Errorf("unexpected auto recovery slot %d want %d", slot, want)
				}
			}
		}
		check(herb)
		e.setEventNow(87)
		check(-1)
		e.clearEventNow(87)
		e.setEventDone(87)
		check(-1)
		w.addItem(e.inv, w.newItem(g.Items[20122]))
		check(herb)
		e.setEventNow(1)
		check(-1)
		key := fieldMedicineKey(e.inv[herb], g.Items[2401], true)
		if key == "" || w.recoverySlotForChoice(e, true, false, 100, key, false) != herb {
			t.Error("explicit herb choice ignored")
		}
		w.addItem(e.inv, w.newItem(g.Items[1501]))
		other := w.recoveryItemSlot(e)
		if other < 0 || e.inv[other].ID != 1501 {
			t.Error("missing fallback")
			return
		}
		check(other)
		e.char.HP = 1
	})
	if manual >= 0 {
		w.ItemUse(id, manual, 0)
		exChar(w, id, func(e *entity) {
			// Even the minimum roll fills this level-one character. Full HP is stored as -1.
			if e.char.HP != -1 || w.countItem(e, 2401) != 0 || w.countItem(e, 1501) != 1 {
				t.Errorf("manual use hp=%d herb=%d other=%d", e.char.HP, w.countItem(e, 2401), w.countItem(e, 1501))
			}
		})
	}
}

func TestHaroHerbDoctorBranches(t *testing.T) {
	w, db, g := setup(t)
	doc := findNPC(t, w, "ExChangeMan", "jaruga/event/event01_2")
	c, cl := besideNPC(t, w, db, "branches", doc)
	id := int(c.ID)
	talk := func() {
		t.Helper()
		win, _ := exTalk(w, cl, id, doc)
		if win == nil {
			t.Fatal("no doctor window")
		}
		exFinish(w, cl, id, doc, win)
	}
	exChar(w, id, func(e *entity) {
		e.setEventNow(1)
		for w.freeBagSlots(e) > 0 {
			w.addItem(e.inv, w.newItem(g.Items[1501]))
		}
	})
	talk()
	if exCount(w, id, 2401) != 0 {
		t.Fatal("herb given despite full bag")
	}
	exChar(w, id, func(e *entity) {
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(g.Items[1982]))
		w.addItem(e.inv, w.newItem(g.Items[1983]))
	})
	talk()
	if exCount(w, id, 1984) != 1 || exCount(w, id, 1983) != 0 || exCount(w, id, 2401) != 0 {
		t.Error("powder exchange must take precedence")
	}
}
