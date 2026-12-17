package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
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

func TestDarkDepartureGuide(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "dark-village")
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 2000, 91, 90, 0)
		e.char.Level, e.char.Points, e.char.Gold = 100, 0, 100000
		e.inv = &inventory{}
		e.pets = &petBag{Battle: -1, Ride: -1}
		for _, ev := range transNeedEvents {
			e.setEventDone(ev)
		}
		task := &playerAssistTask{rebirth: &playerAssistRebirth{chain: true}}
		quote := w.assistHelpPlan(e, task)
		check := func(want string) {
			k := w.assistHelpPlan(e, task).QuestKnowledge
			entry := w.darkChainEntry(e)
			if k.Phase != "departure" || !strings.Contains(k.Next, want) || !strings.Contains(entry.Purpose, want) || !slices.Equal(k.Dark.Missing, []string{"地"}) {
				t.Errorf("want %q, got %q / %q", want, k.Next, entry.Purpose)
			}
		}
		check("7500")
		e.char.Gold = 1
		check("石币不足")
		e.char.Gold = 100000
		e.party = &party{slots: [partyMax]*entity{e}}
		check("单独行动")
		e.party = nil
		for _, item := range []int{13045, 13065} {
			slot := w.addItem(e.inv, w.newItem(w.game.Items[item]))
			check("已有福尔德")
			if quote.matches(w.assistHelpPlan(e, task)) {
				t.Error("accepted outdated guidance")
			}
			e.inv[slot] = nil
		}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(w.game.Items[transShard])
		}
		check("腾出 1 格")
		w.placeOnFloor(e, 5000, 57, 23, 0)
		if k := w.darkKnowledgeFor(e); k.Phase == "departure" || strings.Contains(k.Next, "羽毛") {
			t.Error("unnecessary flight")
		}
	})
}

func TestResidentDarkFareAtCounter(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableFixedResidentLevelingCampaign()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.key = "ai-player:v1:1:reef"
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		p.resident.circuit = &fishingCircuit
		e.char.Level, e.char.Charm, e.char.HP, e.char.Points, e.char.Gold = 105, 75, -1, 0, 100000
		e.inv = &inventory{}
		e.pets = &petBag{Battle: 0, Ride: -1}
		pet := w.petFromEnemy(g.Battle.Enemies[1481])
		pet.Level, pet.VariableAI = 100, 10000
		pet.HP = w.petMaxHP(pet)
		e.pets.Pets[0] = pet
		for _, ev := range transNeedEvents {
			e.setEventDone(ev)
		}
		offer := w.residentFeatherOffer(e, e.floor, fordeFeather, w.residentDiscretionaryGold(e))
		if offer.shop == nil {
			t.Error("no local offer")
			return
		}
		w.placeOnFloor(e, e.floor, offer.shop.x+1, offer.shop.y, 0)
		slot := w.addItem(e.inv, w.newItem(g.Items[1528]))
		if w.approachResidentRebirth(e) || e.char.Gold != 100000 || !strings.Contains(w.darkKnowledgeFor(e).Next, "货物") {
			t.Errorf("cargo: %d %s", e.char.Gold, w.darkKnowledgeFor(e).Next)
		}
		e.inv[slot] = nil
		if !strings.Contains(w.darkKnowledgeFor(e).Next, "7500") || !w.approachResidentRebirth(e) || e.char.Gold != 92500 || !w.hasItem(e, offer.good.def.ID) {
			t.Errorf("valid fare: %s gold=%d seeking=%v travel=%d", w.darkKnowledgeFor(e).Next, e.char.Gold, w.residentSeeksRebirthGuardian(e), w.residentQuestTravelPet(e))
		}
	})
}

func TestDarkCavePrerequisiteProgress(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "cave-link")
	checked := 0
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		w.aiActors.workLedger = residentLedgerOn
		resident := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 92, 90)
		for _, e := range []*entity{w.players[id], resident} {
			w.placeOnFloor(e, fishingVillage, 91, 90, 0)
			e.char.Level, e.char.Gold, e.char.Points = 100, 100000, 0
			e.char.SavePoints = 1
			e.inv = &inventory{}
			task := &playerAssistTask{rebirth: &playerAssistRebirth{chain: true}}
			if e == resident {
				r := e.aiActor.resident
				r.sharedAssist = &residentSharedAssist{id: residentRebirthScript.ID}
				r.workLedger = &residentWorkLedger{Life: e.char.ID}
				r.workLedger.current = w.residentCurrentWork(e)
			}
			check := func(want string) string {
				k := w.assistHelpPlan(e, task).QuestKnowledge
				if k == nil || k.Dark == nil || k.Phase != "prepare" || !strings.Contains(k.Next, want) || !strings.Contains(k.Next, caveCampaignTitle) || w.darkDepartureReason(e) != k.Next || w.darkChainEntry(e).Ticket != "" {
					t.Errorf("expected %s before departure: %+v", want, k)
					return ""
				}
				if e == resident {
					if observed := w.actorObservation(e).QuestKnowledge; observed == nil || observed.Next != k.Next {
						t.Error("resident observation disagreed")
					}
				}
				return k.Next
			}
			check("先完成成人礼")
			e.setEventDone(4)
			check("从" + caveCampaignPlans[0].Title)
			active := caveCampaignPlans[2]
			e.setEventNow(active.Event)
			check("接续已开始的" + active.Title)
			for _, p := range caveCampaignPlans[:3] {
				e.setEventDone(p.Event)
			}
			before := w.assistHelpPlan(e, task)
			tip := check("碧青")
			for _, done := range []string{"玄黄", "琉璃", "深红"} {
				if strings.Contains(tip, done) {
					t.Error(tip)
				}
			}
			e.setEventDone(caveCampaignPlans[3].Event)
			after := w.assistHelpPlan(e, task)
			if before.matches(after) || after.QuestKnowledge.Phase != "departure" || w.darkChainEntry(e).Ticket == "" || e.char.Gold != 100000 || task.rebirth.approval != "" {
				t.Errorf("departure did not refresh safely: %+v", after.QuestKnowledge)
			}
			checked++
		}
	})
	if checked != 2 || w.Panics() != 0 {
		t.Fatal("incomplete progress checks")
	}
}

func TestDarkChainHelpAtGuardianStop(t *testing.T) {
	w, client, id, _, _ := gapPlayer(t, "dark-stop")
	checked := 0
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Points, e.char.Trans = 100, 0, 0
		e.pets = &petBag{Battle: -1, Ride: -1}
		for _, floor := range []int{32008, 32012, 32013, 32009} {
			w.placeOnFloor(e, floor, 10, 10, 0)
			task := &playerAssistTask{state: "running", rebirth: &playerAssistRebirth{chain: true}}
			e.assistTask = task
			w.stepPlayerAssistRebirth(e, task)
			before := w.assistHelpPlan(e, task)
			k := before.QuestKnowledge
			if task.state != "paused" || k == nil || k.Dark == nil || !strings.Contains(k.Next, "碧青") {
				t.Errorf("floor %d missing prerequisites or pause", floor)
				return
			}
			if floor == 32009 {
				if k.Dark.GuardianStop != "" || task.detail != k.Next {
					t.Error("non-stop floor should only report prerequisites")
				}
			} else if k.Dark.GuardianStop != task.detail || task.detail != w.darkDepartureReason(e) || !strings.Contains(task.detail, "地守护兽") {
				t.Errorf("floor %d help disagrees with actual pause %q", floor, task.detail)
			}
			q := &assistHelpRequest{plan: before, deadline: w.now().Add(time.Second)}
			task.help.request = q
			w.settleAssistHelp(e, task, q, "check", false)
			found := false
			for _, msg := range client.take() {
				if status, ok := msg.(*proto.AssistHelpStatus); ok && status.State == "kept" {
					found = strings.HasPrefix(status.Detail, task.detail) && strings.Contains(status.Detail, k.Next)
				}
			}
			if !found || task.state != "paused" || q.previewID != "" {
				t.Errorf("floor %d check must explain the stop and preserve the pause", floor)
			}
			plain := &playerAssistTask{rebirth: &playerAssistRebirth{}}
			if w.assistHelpPlan(e, plain).QuestKnowledge.Dark.GuardianStop != "" {
				t.Error("ordinary rebirth inherited a chain stop")
			}
			e.pets.Pets[0] = &Pet{TempNo: transGuardians[0]}
			after := w.assistHelpPlan(e, task)
			if before.matches(after) || after.QuestKnowledge.Dark.GuardianStop != "" || after.QuestKnowledge.Next != k.Next || task.rebirth.approval != "" {
				t.Error("guardian change did not safely refresh help")
			}
			e.pets.Pets[0], e.assistTask = nil, nil
			checked++
		}
	})
	if checked != 4 || w.Panics() != 0 {
		t.Fatal("incomplete guardian stop checks")
	}
}
