package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

// Interrupt the real three-line order after the specified shop receipt,
// before the supply script has handed back to the Shinku leg.
func TestCaveFillInterruption(t *testing.T) {
	for _, tc := range []struct {
		name string
		paid int
	}{
		{"lost-rite", 1}, {"lost-level", 2}, {"changed-leg", 1}, {"changed-pet", 2},
		{"reload-one", 1}, {"reload-two", 2}, {"reload-all", 3},
		{"reload-release-battle", 1}, {"reload-release-ride", 2},
		{"reload-retain-spare", 1}, {"reload-retain-mounted", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkCaveFillInterruption(t, tc.name, tc.paid)
		})
	}
}

func checkCaveFillInterruption(t *testing.T, mode string, paid int) {
	w, db, _ := setup(t)
	c := newChar(t, db, "cave-fill", fishingVillage, 91, 90)
	c.Hometown, c.Elder, c.Level, c.Gold = 1, -1, 100, 23000
	c.Sprite, c.Charm = 100080, 100
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	var now time.Time
	tick := func(e *entity) {
		now = now.Add(time.Second)
		e.stepTokens = StepBurst
		w.tickPlayerAssistTasks()
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(24 * time.Hour)
		now = w.now()
		w.now = func() time.Time { return now }
		e := w.players[id]
		e.inv = &inventory{}
		e.noenemy = 1 << 30
		e.char.HP, e.char.MP = w.maxHPMP(e)
		for _, ev := range []int{4, 42, 39} {
			e.setEventDone(ev)
		}
		e.pets = &petBag{Ride: -1, Battle: -1}
		pair := drawTrainingPair(t, w, e)
		if pair.battle == nil {
			return
		}
		other := *pair.battle
		other.FreeName = "alternate"
		e.pets.Pets[2] = &other
		// As with a real roster change, publish the third slot to the
		// character snapshot. Item purchases only serialize the bag.
		w.petsChanged(e)
	})
	if t.Failed() {
		return
	}
	entry := gapEntry(t, w, cl, id, caveCampaignID)
	if entry.FillGold != 23000 || len(entry.FillItems) != 3 {
		t.Fatalf("expected three fares, got %v %d", entry.FillItems, entry.FillGold)
	}
	cmd := proto.AssistTaskControl{ID: caveCampaignID, Action: "fill", ConfirmTicket: true, FillItems: entry.FillItems, FillGold: entry.FillGold}
	w.AssistTaskControl(id, cmd)
	var gold int
	var items []int
	held := func(e *entity) []int {
		var result []int
		for _, item := range entry.FillItems {
			for n := w.countItem(e, item); n > 0; n-- {
				result = append(result, item)
			}
		}
		return result
	}
	w.Do(func() {
		e := w.players[id]
		child := e.assistTask
		if child == nil || child.after == nil || child.care == nil || child.care.supply == nil {
			t.Error("missing child")
			return
		}
		for i := 0; i < 800 && e.assistTask == child && child.care.supply.next < paid; i++ {
			tick(e)
		}
		gold, items = e.char.Gold, held(e)
		if e.assistTask != child || len(items) != paid || gold >= 23000 || gold < 0 || !e.assistOwnsLineup() {
			t.Errorf("receipt %d: held=%v balance=%d", paid, items, gold)
			return
		}
		switch mode {
		case "lost-rite":
			e.clearEvent(4)
		case "lost-level":
			e.char.Level = 1
		case "changed-leg":
			e.setEventDone(caveCampaignPlans[2].Event)
		case "changed-pet":
			e.pets.Battle = 2
		default:
			child.retryAt = now.Add(time.Hour)
			return
		}
		for i := 0; i < 800 && e.assistTask != nil; i++ {
			tick(e)
		}
		if e.assistTask != nil || e.char.Gold != gold || !slices.Equal(held(e), items) || e.floor != fishingVillage {
			t.Error("invalid checkout advanced or spent")
		}
	})
	if t.Failed() || !strings.HasPrefix(mode, "reload-") {
		return
	}
	<-w.Leave(id, cl)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	roster := parsePets(saved.Pets)
	if roster.Ride != 0 || roster.Battle != 1 || roster.Pets[2] == nil || roster.Pets[2].FreeName != "alternate" {
		t.Fatal("saved roster missing original pair or substitute")
	}
	cl = &fakeClient{}
	w.Enter(saved, cl)
	offer := waitAssistCheckpointOffer(t, w, cl)
	if offer == nil || offer.ID != caveCampaignID || offer.Step != 3 || offer.State != "checkpoint" {
		t.Fatal("missing Shinku parent checkpoint")
	}
	checkIdle := func() {
		t.Helper()
		w.Do(func() {
			e := w.players[id]
			e.noenemy = 1 << 30
			cp := e.assistOffer
			if cp == nil || cp.Assist == nil || cp.Assist.Pair == nil || cp.Assist.Command.ConfirmTicket || len(cp.Assist.Command.FillItems) != 0 || cp.Assist.Command.FillGold != 0 ||
				e.char.Gold != gold || !slices.Equal(held(e), items) || e.assistTask != nil || e.floor != fishingVillage {
				t.Error("unsafe or missing login offer")
			}
		})
	}
	checkIdle()
	if t.Failed() {
		return
	}
	resume := proto.AssistTaskControl{ID: caveCampaignID, Action: "resume_checkpoint"}
	w.PetState(id, 2, "battle")
	w.Do(func() {
		e := w.players[id]
		if e.pets.Ride != 0 || e.pets.Battle != 2 || e.assistOffer.Assist.boundPair != (trainingPair{e.pets.Pets[0], e.pets.Pets[1]}) {
			t.Error("substitute must be active and checkpoint must still bind the original pair before resume")
		}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, resume)
	checkIdle()
	w.Do(func() {
		if w.players[id].pets.Battle != 2 || w.players[id].pets.Ride != 0 {
			t.Error("substitute was not active")
		}
	})
	if paid < 3 {
		fresh := gapEntry(t, w, cl, id, caveCampaignID)
		if fresh.FillGold != gold || len(fresh.FillItems) != 3-paid {
			t.Fatalf("remaining quote %v %d, balance %d", fresh.FillItems, fresh.FillGold, gold)
		}
		for _, item := range items {
			if slices.Contains(fresh.FillItems, item) {
				t.Fatal("already paid line in quote")
			}
		}
		fill := proto.AssistTaskControl{ID: caveCampaignID, Action: "fill", FillItems: fresh.FillItems, FillGold: fresh.FillGold}
		w.AssistTaskControl(id, fill)
		checkIdle()
		// A temporary substitution can be undone. Losing a bound pet instead
		// must clear the stored offer, even across another unanswered login.
		if mode == "reload-release-battle" || mode == "reload-release-ride" {
			slot, ride := 1, 0
			if mode == "reload-release-ride" {
				slot, ride = 0, -1
				w.PetState(id, slot, "rest")
			}
			w.PetDrop(id, slot)
			w.Do(func() {
				e := w.players[id]
				if e.pets.Pets[slot] != nil || e.pets.Battle != 2 || e.pets.Ride != ride {
					t.Error("original pet did not leave the roster with the substitute still active")
				}
			})
			if t.Failed() {
				return
			}
			w.AssistTaskControl(id, resume)
			w.AssistTaskControl(id, fill)
			checkIdle()
			<-w.Leave(id, cl)
			raw, err := db.GetKV(t.Context(), assistCheckpointKey(id))
			if err != nil || raw != "" {
				t.Fatal("lost original pet left a stored checkpoint")
			}
			again, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal("missing second login character")
			}
			cl = &fakeClient{}
			w.Enter(again, cl)
			flushSaves(w)
			w.AssistTaskControl(id, resume)
			w.Do(func() {
				e := w.players[id]
				tick(e)
				if e.assistOffer != nil || e.assistTask != nil || e.floor != fishingVillage ||
					e.char.Gold != gold || !slices.Equal(held(e), items) ||
					e.pets.Pets[slot] != nil || e.pets.Battle != 2 || e.pets.Ride != ride {
					t.Error("second login revived a stale order or changed the fares or lineup")
				}
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
			return
		}
		w.PetState(id, 1, "battle")
		// Neither dropping an unrelated pet nor a refused drop of the
		// current mount should invalidate the original pair on next login.
		if mode == "reload-retain-spare" || mode == "reload-retain-mounted" {
			dropSpare := mode == "reload-retain-spare"
			if dropSpare {
				w.PetDrop(id, 2)
			} else {
				cl.take()
				w.PetDrop(id, 0)
				if !chatHas(cl.take(), "骑乘中的宠物无法丢出") {
					t.Fatal("expected explicit mounted pet refusal")
				}
			}
			checkPair := func() {
				checkIdle()
				w.Do(func() {
					e := w.players[id]
					if e.pets.Ride != 0 || e.pets.Battle != 1 || (e.pets.Pets[2] == nil) != dropSpare ||
						e.assistOffer == nil || e.assistOffer.Assist == nil ||
						e.assistOffer.Assist.boundPair != w.selectedTrainingPair(e) {
						t.Error("wrong roster or lost original cave pair")
					}
				})
			}
			checkPair()
			<-w.Leave(id, cl)
			again, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			cl = &fakeClient{}
			w.Enter(again, cl)
			next := waitAssistCheckpointOffer(t, w, cl)
			if next == nil || next.ID != caveCampaignID || next.Step != 3 || next.State != "checkpoint" {
				t.Fatal("second login lost Shinku checkpoint")
			}
			checkPair()
			remaining := gapEntry(t, w, cl, id, caveCampaignID)
			if remaining.FillGold != gold || !slices.Equal(remaining.FillItems, fresh.FillItems) {
				t.Fatal("second login changed unpaid lines")
			}
			fill.FillItems, fill.FillGold = remaining.FillItems, remaining.FillGold
		}
		w.AssistTaskControl(id, resume)
		w.AssistTaskControl(id, cmd)
		checkIdle()
		w.AssistTaskControl(id, fill)
	} else {
		w.PetState(id, 1, "battle")
		w.AssistTaskControl(id, resume)
	}
	w.Do(func() {
		e := w.players[id]
		for i := 0; i < 800 && e.assistTask != nil && e.assistTask.state == "running"; i++ {
			tick(e)
		}
		task := e.assistTask
		if e.floor != fishingVillage || e.char.Gold != 0 || !slices.Equal(held(e), entry.FillItems) || e.assistOffer != nil ||
			task == nil || !task.caveCampaign || task.plan.ID != "shinku-cave" || task.state != "paused" || task.ticket == "" || e.pets.Ride != 0 || e.pets.Battle != 1 {
			t.Errorf("expected original leg waiting for fresh consent: held=%v gold=%d task=%t", held(e), e.char.Gold, task != nil)
		}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: caveCampaignID, Action: "resume", ConfirmTicket: true})
	w.Do(func() {
		e := w.players[id]
		tick(e)
		_, first := w.playerHeldFeather(e, 3300)
		_, second := w.playerHeldFeather(e, 30502)
		_, flight := w.playerHeldFeather(e, 5106)
		if e.floor != 5106 || first == nil || second == nil || flight != nil || e.char.Gold != 0 || e.pets.Ride != 0 || e.pets.Battle != 1 {
			t.Error("wrong flight, remaining fares or lineup")
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

// The resident uses its own native fare planner, not the player's login
// prompt. Stop after the first debit and invalidate the next quote.
func TestResidentShinkuInterruptedCheckout(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		w.Rules.EncounterRate = 0
		e.aiActor.resident.training.gateLayover = false
		e.inv = &inventory{}
		e.char.Level, e.char.HP = 85, -1
		e.setEventDone(4)
		pair := w.selectedTrainingPair(e)
		if pair.ride == nil || pair.battle == nil {
			t.Error("missing resident formation")
			return
		}
		pair.battle.Level, pair.battle.VariableAI = 80, 10000
		pair.battle.HP = w.petMaxHP(pair.battle)
		plan := activityPlanByID(t, "shinku-cave")
		start := w.residentProtectedGold(e) + w.residentTravelWorkingGold(e, plan) + 23000
		e.char.Gold = start
		first, ok := w.residentQuestTravelQuote(e, plan)
		if !ok || first.cost != 23000 || first.offer.shop == nil {
			t.Error("missing three-fare resident quote")
			return
		}
		step := func() bool {
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			return w.stepResidentQuestTravel(e, plan)
		}
		for i := 0; i < 350 && e.char.Gold == start; i++ {
			if !step() {
				break
			}
		}
		paid := first.offer.good
		balance := start - paid.price
		if e.char.Gold != balance || w.countItem(e, paid.def.ID) != 1 {
			t.Error("missing first receipt")
			return
		}
		e.char.Level = 1
		if step() || e.char.Gold != balance || w.countItem(e, paid.def.ID) != 1 || e.floor != fishingVillage {
			t.Error("ineligible resident advanced")
			return
		}
		e.char.Level = 85
		rest, ok := w.residentQuestTravelQuote(e, plan)
		if !ok || rest.cost != 23000-paid.price || rest.offer.shop == nil || rest.offer.good.def.ID == paid.def.ID {
			t.Error("paid line re-quoted")
			return
		}
		for i := 0; i < 350 && e.floor == fishingVillage; i++ {
			if !step() {
				break
			}
		}
		if e.floor != 5106 || e.char.Gold != start-23000 || w.selectedTrainingPair(e) != pair ||
			w.residentQuestFeatherCount(e, "feather:3300") != 1 || w.residentQuestFeatherCount(e, "feather:30502") != 1 || w.residentQuestFeatherCount(e, "feather:5106") != 0 {
			t.Errorf("failed to resume with original pair and two onward fares, spent=%d", start-e.char.Gold)
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

// A running parent can lose its destination ticket after preflight.
// Snapshot after the last payment, before the child returns control.
func TestCaveFillPausedParent(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "parent-fill", fishingVillage, 91, 90)
	c.Hometown, c.Elder, c.Level, c.Gold = 1, -1, 90, 100000
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		now := w.now()
		w.now = func() time.Time { return now }
		e := w.players[id]
		e.noenemy, e.char.HP = 1<<30, -1
		e.setEventDone(4)
		for _, p := range caveCampaignPlans[:3] {
			e.setEventDone(p.Event)
		}
		e.inv = &inventory{}
		for _, item := range []int{13046, 13046, 13045} {
			w.addItem(e.inv, w.newItem(g.Items[item]))
		}
		parent, result := w.startAssistTask(e, proto.AssistTaskControl{ID: caveCampaignID, Action: "start", ConfirmTicket: true})
		if parent == nil {
			t.Errorf("start failed: %s", result.Detail)
			return
		}
		for slot, it := range e.inv {
			if it != nil && it.ID == 13045 {
				e.inv[slot] = nil
			}
		}
		tick := func() {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		tick()
		if parent.state != "paused" || parent.gap == nil || parent.plan.ID != "hekisei-cave" || parent.gapView.fillGold != 7500 {
			t.Error("expected paused Hekisei")
			return
		}
		w.fillPausedGap(e, parent, proto.AssistTaskControl{ID: caveCampaignID, Action: "fill", FillItems: []int{13045}, FillGold: 7500})
		child := e.assistTask
		if child == nil || child.after == nil || child.after.resume != parent {
			t.Error("missing original parent")
			return
		}
		for i := 0; i < 800 && e.char.Gold == 100000; i++ {
			tick()
		}
		cp := w.captureLogoutCheckpoint(e)
		if e.assistTask != child || e.char.Gold != 92500 || cp == nil || cp.Program != caveCampaignID || cp.Step != 4 || cp.Assist == nil || cp.Assist.Command.ConfirmTicket || cp.Assist.Command.FillGold != 0 {
			t.Error("expected fourth leg without authorization")
			return
		}
		tick()
		if e.assistTask != parent || parent.state != "running" || parent.gap != nil || w.countItem(e, 13045) != 1 || w.countItem(e, 13046) != 2 || e.char.Gold != 92500 {
			t.Error("did not hand back to original step with paid tickets")
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}
