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
			if k.Caves.CounterReference == "" || !strings.Contains(k.summary(), strings.TrimSuffix(fordCaveReference(), "。")) {
				t.Errorf("missing counter: %s", k.summary())
			}
			if e == resident {
				l := &residentWorkLedger{Life: e.char.ID}
				r := e.aiActor.resident
				r.sharedAssist = &residentSharedAssist{transferObjective: p.ID}
				l.current = w.residentCurrentWork(e)
				e.aiActor.resident.workLedger = l
				if fact := w.actorObservation(e).QuestKnowledge; fact == nil || fact.Quest != p.Title || len(fact.Caves.Feathers) != 2 || fact.Caves.CounterReference != k.Caves.CounterReference {
					t.Errorf("ledger %+v", fact)
				}
				r.sharedAssist = &residentSharedAssist{id: "other"}
				if fact := w.actorObservation(e).QuestKnowledge; fact != nil {
					t.Errorf("previous quest after switching work: %s", fact.Quest)
				}
				r.sharedAssist = &residentSharedAssist{id: caveCampaignID}
				l.current = w.residentCurrentWork(e)
				if fact := w.actorObservation(e).QuestKnowledge; fact == nil || fact.Quest != p.Title {
					t.Errorf("missing live campaign: %+v", fact)
				}
				r.sharedAssist = nil
				if w.actorObservation(e).QuestKnowledge != nil {
					t.Error("stopped campaign still attached to observation")
				}
			}
			for _, id := range []int{13046, 13046, 13045} {
				w.addItem(e.inv, w.newItem(g.Items[id]))
			}
			ready := w.assistHelpPlan(e, task)
			k = ready.QuestKnowledge
			if k.Caves.CounterReference != "" || ready.matches(before) || k.Caves.Blocked || strings.Contains(k.summary(), "还缺") {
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

func TestCaveKnowledgeRuriFallback(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "ruri-gap")
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 90
		e.setEventDone(4)
		e.setEventDone(42)
		task := &playerAssistTask{caveCampaign: true, plan: caveCampaignPlans[1], state: "running"}
		e.assistTask = task
		step := w.playerCaveCampaignStep(e, task.plan)
		if step.Lack == nil {
			t.Error("expected missing Ruri ticket")
			return
		}
		w.stepPlayerNativeActivity(e, task, step)
		if task.gap == nil || task.reason != assistReasonMissingItem {
			t.Error("expected native item pause")
			return
		}
		first := w.assistHelpPlan(e, task)
		k := first.QuestKnowledge
		if k == nil || k.Caves == nil || len(k.Caves.Feathers) != 1 || k.Caves.Feathers[0].Floor != 3400 || k.Caves.Feathers[0].Need != 1 || !strings.Contains(k.summary(), "3400") {
			t.Errorf("missing campaign ticket %+v", k)
			return
		}
		e.inv[data.EquipSlots] = &Item{ID: 1568}
		if !first.matches(w.assistHelpPlan(e, task)) {
			t.Error("unrelated inventory invalidated the request")
		}
		e.inv[data.EquipSlots+1] = w.newItem(w.game.Items[13046])
		ready := w.assistHelpPlan(e, task)
		if first.matches(ready) {
			t.Error("new ticket did not invalidate old gap")
		}
		e.inv[data.EquipSlots+2] = w.newItem(w.game.Items[13046])
		spare := w.assistHelpPlan(e, task)
		spare.QuestKnowledge.PastExchange = true
		if ready.Have != 1 || spare.Have != 2 || !slices.Contains(ready.Options, "retry") || !ready.matches(spare) || spare.QuestKnowledge.Caves.Feathers[0].Have != 2 || !spare.QuestKnowledge.PastExchange {
			t.Error("surplus or new evidence changed a valid retry or mutated the snapshot")
		}
		if ready.Checkpoint.TargetFloor != 3400 || ready.Checkpoint.Action != caveDepartureFeather {
			t.Fatalf("missing destination in original checkpoint %+v", ready.Checkpoint)
		}
		var stats ScriptHelpStats
		q := &assistHelpRequest{stats: &stats, plan: ready}
		q.recordRequest()
		task.confirmCaveFeather = true
		task.help.progress = q
		task.state = "running"
		w.stepPlayerNativeActivity(e, task, w.playerCaveCampaignStep(e, task.plan))
		if e.floor != 3400 || stats.Advanced != 1 || stats.Guide.Advanced != 1 {
			t.Fatalf("landing floor=%d progress=%+v", e.floor, stats)
		}
		spare.FillGold++
		if ready.matches(spare) {
			t.Error("accepted changed price")
		}
	})
}

func TestRuriTravelSpace(t *testing.T) {
	w, cl, id, _, _ := gapPlayer(t, "ruri-space")
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Gold = 100, 100000
		e.setEventDone(4)
		e.setEventDone(42)
		e.inv = &inventory{}
		for i := data.EquipSlots + 1; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(w.game.Items[1568])
		}
	})
	for _, key := range []string{playerQuestPrefix + "ruri-cave", caveCampaignID} {
		for _, pile := range []int{0, 1, 2} {
			w.Do(func() {
				e := w.players[id]
				e.inv[data.EquipSlots+1] = w.newItem(w.game.Items[1568])
				if pile > 0 {
					feather := w.newItem(w.game.Items[13046])
					feather.Pile = pile
					e.inv[data.EquipSlots+1] = feather
				}
				k := w.questKnowledgeFor(e, key)
				if k == nil || k.NeedFree != 2 || k.FreeBag != 1 || k.Caves.DepartureFreesSlot != (pile == 1) {
					t.Errorf("%s pile %d knowledge %+v", key, pile, k)
				}
			})
			entry := gapEntry(t, w, cl, id, key)
			if pile == 0 && (entry.FillGold <= 0 || len(entry.FillItems) != 1) {
				t.Errorf("%s quote %+v", key, entry.Gaps)
			}
			if strings.Contains(entry.Progress, "琉璃脚本为领取项链和日记") != (pile != 1) {
				t.Errorf("%s pile %d progress %q", key, pile, entry.Progress)
			}
		}
	}
	w.Do(func() { w.players[id].inv[data.EquipSlots+1] = nil })
	for _, key := range []string{playerQuestPrefix + "ruri-cave", caveCampaignID} {
		if strings.Contains(gapEntry(t, w, cl, id, key).Progress, "琉璃脚本为领取项链和日记") {
			t.Error("already enough space")
		}
	}
	w.Do(func() {
		w.players[id].inv[data.EquipSlots+1] = w.newItem(w.game.Items[1568])
		w.players[id].setEventNow(39)
	})
	for _, key := range []string{playerQuestPrefix + "ruri-cave", caveCampaignID} {
		if strings.Contains(gapEntry(t, w, cl, id, key).Progress, "琉璃脚本为领取项链和日记") {
			t.Error("already accepted")
		}
	}
}
