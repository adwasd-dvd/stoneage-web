package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

// Exercise the actual exchange windows and persistence. The fixture moves
// between NPCs; this is not a route or a resident authorization test.
func TestKugaHandoffs(t *testing.T) {
	t.Run("armor", func(t *testing.T) { checkKugaHandoffs(t, false) })
	t.Run("spear", func(t *testing.T) { checkKugaHandoffs(t, true) })
}

func checkKugaHandoffs(t *testing.T, spear bool) {
	w, db := setupQuestChains(t)
	hans := npcAt(t, w, 7129, 34, 16, "汉斯")
	carf := npcAt(t, w, 7129, 35, 21, "卡尔夫")
	chosen, other, reward, excluded := hans, carf, 20150, 20149
	if spear {
		chosen, other, reward, excluded = carf, hans, 20149, 20150
	}
	eigior := npcAt(t, w, 7000, 155, 147, "伊吉欧")
	osma := npcAt(t, w, 3008, 24, 13, "欧司马")
	muruei := npcAt(t, w, 830, 23, 14, "姆罗伊")
	authu := npcAt(t, w, 2009, 18, 45, "雅修")
	engua := npcAt(t, w, 7133, 12, 11, "英嘉")
	c := newChar(t, db, "handoff", 7129, 30, 16)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 101
		e.setEventDone(98)
	})
	relog := func() {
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
	}
	check := func(event int, active bool, pet, item int) {
		t.Helper()
		w.Do(func() {
			e := w.players[id]
			if e.eventNow(event) != active || e.eventDone(event) == active {
				t.Errorf("event %d now=%t done=%t", event, e.eventNow(event), e.eventDone(event))
			}
			count := 0
			for _, p := range e.pets.Pets {
				if p == nil || p.TempNo != 913 && p.TempNo != 914 {
					continue
				}
				count++
				if p.TempNo != pet || p.EventPet != (pet == 914) || pet == 914 && p.Level != 100 || pet == 913 && p.Level != 1 {
					t.Errorf("pet %d event=%t level=%d", p.TempNo, p.EventPet, p.Level)
				}
			}
			if pet == 0 && count != 0 || pet != 0 && count != 1 {
				t.Errorf("pet count %d", count)
			}
			if item != 0 && w.countItem(e, item) != 1 {
				t.Errorf("event %d item %d count %d", event, item, w.countItem(e, item))
			}
		})
		if t.Failed() {
			t.FailNow()
		}
	}
	talk := func(n *entity) { talkThrough(w, cl, id, n) }
	guide := func(want string) {
		t.Helper()
		w.Do(func() {
			k := w.questKnowledgeFor(w.players[id], kugaPlan)
			var entry proto.AssistScript
			w.describeAssistQuestStep(w.players[id], activityPlanByID(t, kugaPlan), &entry)
			if !strings.Contains(entry.Reason, want) || entry.StartAnyway {
				t.Errorf("player advice %q", entry.Reason)
			}
			if k == nil || !strings.Contains(k.Next, want) {
				t.Errorf("guide missing %s: %+v", want, k)
			}
		})
	}
	decline := func(n *entity) {
		t.Helper()
		moveBeside(w, cl, id, n)
		offer, _ := exTalk(w, cl, id, n)
		if offer == nil || offer.Buttons&BtnNo == 0 || !strings.Contains(offer.Text, "交出以下 1 只") {
			t.Fatalf("missing pet confirmation %+v", offer)
		}
		exReply(w, cl, id, n, offer, BtnNo)
	}
	talk(hans)
	check(103, false, 913, 0)
	talk(eigior)
	check(99, true, 913, 0)
	talk(authu)
	check(99, true, 913, 0)
	guide("欧司马")
	decline(osma)
	check(99, true, 913, 0)
	talk(osma)
	relog()
	check(99, false, 0, 0)
	guide("姆罗伊")
	talk(muruei)
	relog()
	check(100, true, 914, 0)
	talk(muruei)
	check(100, true, 914, 0)
	guide("10 万石币")
	w.Do(func() { w.players[id].char.Gold = 99999 })
	talk(authu)
	check(100, true, 914, 0)
	w.Do(func() {
		e := w.players[id]
		if e.char.Gold != 99999 || w.countItem(e, 20167) != 0 {
			t.Error("insufficient funds changed assets")
		}
		e.char.Gold = 200001
	})
	talk(authu)
	talk(authu)
	w.Do(func() {
		if w.players[id].char.Gold != 100001 {
			t.Error("expected one 100000 charge")
		}
	})
	guide("伊吉欧")
	check(100, false, 914, 20167)
	talk(eigior)
	check(101, true, 914, 20167)
	talk(engua)
	check(101, false, 914, 20168)
	guide("汉斯")
	decline(chosen)
	check(101, false, 914, 20168)
	talk(chosen)
	check(102, false, 0, 0)
	w.Do(func() {
		if w.countItem(w.players[id], 20168) != 0 {
			t.Error("千年枪铠 retained")
		}
	})
	talk(engua)
	check(104, false, 0, 20169)
	guide("战士铠")
	guide("战士枪")
	talk(chosen)
	check(105, false, 0, reward)
	relog()
	talk(chosen)
	talk(other)
	check(105, false, 0, reward)
	w.Do(func() {
		if w.countItem(w.players[id], excluded) != 0 {
			t.Error("both rewards issued")
		}
	})
}
