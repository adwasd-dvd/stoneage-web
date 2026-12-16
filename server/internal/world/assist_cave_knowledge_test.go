package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestCaveKnowledgeShared(t *testing.T) {
	w, db, g := setup(t)
	ch := newChar(t, db, "cave-guide", fishingVillage, 91, 90)
	w.Enter(ch, &fakeClient{})
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		w.aiActors.workLedger = residentLedgerOn
		resident := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 92, 90)
		if resident == nil {
			t.Error("no resident")
			return
		}
		for _, e := range []*entity{w.players[int(ch.ID)], resident} {
			e.char.Level, e.char.HP = 90, -1
			e.inv = &inventory{}
			e.setEventDone(4)
			for _, p := range caveCampaignPlans[:3] {
				e.setEventDone(p.Event)
			}
			p := caveCampaignPlans[3]
			task := &playerAssistTask{caveCampaign: true, reason: assistReasonNPC}
			before := w.assistHelpPlan(e, task)
			k := before.QuestKnowledge
			if k == nil || k.Caves == nil || !slices.Equal(k.Caves.Remaining, []string{p.Title}) || k.Quest != p.Title || k.NeedFree != 2 || len(k.Caves.Feathers) != 2 || !strings.Contains(k.summary(), "5000") {
				t.Errorf("departure %+v", k)
				continue
			}
			if e == resident {
				l := &residentWorkLedger{Life: e.char.ID}
				l.current.Bid.Quest = p.ID
				e.aiActor.resident.workLedger = l
				if fact := w.actorObservation(e).QuestKnowledge; fact == nil || fact.Quest != p.Title || len(fact.Caves.Feathers) != 2 {
					t.Errorf("ledger %+v", fact)
				}
			}
			for _, id := range []int{13046, 13046, 13045} {
				w.addItem(e.inv, w.newItem(g.Items[id]))
			}
			ready := w.assistHelpPlan(e, task)
			k = ready.QuestKnowledge
			if ready.matches(before) || k.Caves.Blocked || strings.Contains(k.summary(), "还缺") {
				t.Errorf("ready %+v", k.Caves)
			}
			for _, f := range k.Caves.Feathers {
				if f.Have != f.Need || f.Floor == 3400 && f.Need != 2 || f.Floor == 5000 && f.Need != 1 {
					t.Errorf("group tickets %+v", f)
				}
			}
			if !e.inv.mergePile(data.EquipSlots+1, data.EquipSlots, w.inventoryPileLimit(e)) {
				t.Error("stack")
				continue
			}
			for w.freeBagSlots(e) > 1 {
				w.addItem(e.inv, w.newItem(g.Items[1568]))
			}
			if fact := w.questKnowledgeFor(e, caveCampaignID); !fact.Caves.StackedDeparture && !fact.Caves.Blocked {
				t.Errorf("missed stack %+v", fact)
			}
			e.inv = &inventory{}
			w.placeOnFloor(e, 3400, 63, 73, 0)
			for _, floor := range []int{3400, 5000} {
				for _, def := range g.Items {
					if playerFeatherFits(e, def, floor) && strings.Fields(def.Argument)[0] == "0" {
						w.addItem(e.inv, w.newItem(def))
						break
					}
				}
			}
			k = w.questKnowledgeFor(e, caveCampaignID)
			if len(k.Caves.Feathers) != 2 || k.Caves.Blocked {
				t.Errorf("at village %+v", k.Caves)
			}
			for _, f := range k.Caves.Feathers {
				if f.Have != 1 || f.Need != 1 {
					t.Errorf("at village %+v", f)
				}
			}
			e.setEventNow(p.Event)
			if fact := w.questKnowledgeFor(e, p.ID); fact.Phase == "accept" || len(fact.Caves.Feathers) > 1 {
				t.Errorf("already accepted %+v", fact)
			}
			e.setEventDone(p.Event)
			if fact := w.questKnowledgeFor(e, caveCampaignID); fact.Phase != "done" || len(fact.Caves.Remaining) != 0 || len(fact.Caves.Feathers) != 0 {
				t.Errorf("done %+v", fact)
			}
		}
	})
}

func TestCaveKnowledgeProgress(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "cave-progress")
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 90
		if fact := w.questKnowledgeFor(e, caveCampaignID); !fact.Caves.Blocked || !strings.Contains(fact.Next, "成人礼") {
			t.Errorf("rite %+v", fact)
		}
		e.setEventDone(4)
		if fact := w.questKnowledgeFor(e, "quest:hekisei-cave"); !fact.Caves.Blocked || !strings.Contains(fact.Next, "任意一洞") {
			t.Errorf("entry %+v", fact)
		}
		for i, p := range caveCampaignPlans {
			fact := w.questKnowledgeFor(e, caveCampaignID)
			if !slices.Contains(transNeedEvents, p.Event) || fact.Quest != p.Title || len(fact.Caves.Remaining) != 4-i {
				t.Errorf("progress %+v", fact)
			}
			if i == 0 && (len(fact.Caves.Feathers) != 1 || fact.Caves.Feathers[0].Need != 2) {
				t.Errorf("repeat trip %+v", fact.Caves)
			}
			e.setEventDone(p.Event)
			if done := w.questKnowledgeFor(e, p.ID); done.Phase != "done" || len(done.Caves.Feathers) != 0 {
				t.Errorf("single %+v", done)
			}
		}
		e.clearEvent(39)
		e.clearEvent(46)
		e.setEventNow(46)
		if fact := w.questKnowledgeFor(e, caveCampaignID); fact.Quest != caveCampaignPlans[3].Title {
			t.Errorf("interrupted quest %+v", fact)
		}
	})
}
