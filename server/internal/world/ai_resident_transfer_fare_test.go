package world

import (
	"encoding/json"
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentTransferFare(t *testing.T) {
	for _, reload := range []bool{false, true} {
		name := "current"
		if reload {
			name = "unbooked-old-fare"
		}
		t.Run(name, func(t *testing.T) { testResidentTransferFare(t, reload) })
	}
}

func testResidentTransferFare(t *testing.T, reload bool) {
	w, _, game := setup(t)
	w.Do(func() {
		w.rnd = rand.New(rand.NewPCG(32, 99))
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		plan := activityPlanByID(t, "hero-island-entry")
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		p := &residentHeroIslandEntryScript
		w.aiActors.activityScripts = map[string]*activities.Script{plan.ID: p}
		w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
		e.char.Level, e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 85, 180, 180, 180, 100
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pet := w.petAt(e, e.pets.Battle)
		for pet.Level < e.char.Level {
			pet.Level++
			w.petLevelUp(pet)
		}
		pet.VariableAI = 10000
		pet.HP = w.petMaxHP(pet)
		e.inv = &inventory{}
		e.inv[data.EquipSlots] = w.newItem(game.Items[2414])
		for i := 1; i <= 6; i++ {
			e.inv[data.EquipSlots+i] = w.newItem(game.Items[1612])
		}
		e.setEventNow(2)
		e.setEventDone(4)
		target := w.residentProtectedGold(e) + 8000
		e.char.Gold = target - 20
		if reload {
			e.char.Gold = target - 501
		}
		w.observeResidentWorkLedger(e)
		bid := residentBid{Goal: "quest", Quest: plan.ID, Script: p.ID}
		key := "script:" + p.ID
		var retry time.Time
		if reload {
			// The server stopped after preflight, before a funding trip was booked.
			b := w.blockResidentWork(e, key, residentBlockGold, "old fare", residentWorkNeed{Gold: target - 500})
			if b == nil || b.Filler != nil {
				t.Fatal("expected an unbooked block")
			}
			retry = b.RetryAfter
			raw, err := json.Marshal(r.workLedger)
			var restored residentWorkLedger
			if err != nil || json.Unmarshal(raw, &restored) != nil {
				t.Fatal("ledger reload")
			}
			r.workLedger, r.earnGoal, r.intent = &restored, nil, residentIntent{}
			w.observeResidentWorkLedger(e)
			b = restored.block(key)
			if b == nil || b.NeedGold != target-500 || b.earnQuest != "" {
				t.Fatal("reload changed fare")
			}
			*now = now.Add(2 * time.Minute)
		}
		r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
		w.runResidentScoredAction(e, bid)
		if r.earnGoal == nil || r.earnGoal.Target != target {
			t.Fatal("missing fare shortfall")
		}

		if reload {
			b := r.workLedger.block(key)
			if b == nil {
				t.Fatal("lost preflight block")
			}
			if b.NeedGold != target || b.earnQuest != plan.ID || !b.RetryAfter.Equal(retry) {
				t.Fatalf("target=%d ledger=%d bound=%q goal=%+v", target, b.NeedGold, b.earnQuest, r.earnGoal)
			}
			e.char.Gold = target - 20
			if w.residentGapReadyForRelease(e, b, *now) {
				t.Fatal("old price released quest")
			}
		}
		// An external payment closes the gap before any hunt is dispatched.
		e.char.Gold += 20
		w.stepResidentRuleAction(e)
		w.observeResidentWorkLedger(e)
		res := r.workLedger.Resume
		if res == nil || !w.waitForTransferredFare(e) {
			t.Fatalf("no cooldown protection, queued=%v ready in %v", res != nil, r.nextPetQuest.Sub(*now))
		}
		deadline, ready := res.Deadline, r.nextPetQuest
		res.Deadline = ready
		if w.waitForTransferredFare(e) {
			t.Error("waited past deadline")
		}
		res.Deadline = deadline
		delete(w.aiActors.activityScripts, plan.ID)
		if w.waitForTransferredFare(e) {
			t.Error("waited for cancelled trip")
		}
		w.aiActors.activityScripts[plan.ID] = p
		e.char.Gold--
		if w.waitForTransferredFare(e) {
			t.Error("waited with insufficient fare")
		}
		e.char.Gold++
		hp := pet.HP
		pet.HP = hp / 2
		if w.waitForTransferredFare(e) {
			t.Error("blocked escort care")
		}
		pet.HP = hp
		selected := r.intent
		r.intent = residentIntent{Goal: "train"}
		if w.waitForTransferredFare(e) {
			t.Error("held an obsolete choice")
		}
		r.intent = selected
		paid := 0
		for tick := 1; tick <= 2400; tick++ {
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			gold, floor := e.char.Gold, e.floor
			w.stepAIResident(e)
			w.observeResidentWorkLedger(e)
			if now.Before(ready) && (e.floor != fishingVillage || res.Deadline != deadline || r.nextPetQuest != ready) {
				t.Fatalf("diverted or extended cooldown at %d", tick)
			}
			if gold != e.char.Gold {
				if paid != 0 || now.Before(ready) || floor != fishingVillage || gold-e.char.Gold != 7500 {
					t.Fatalf("unexpected debit at %d", tick)
				}
				paid = tick
			}
			if e.floor == 500 && r.script == nil {
				break
			}
		}
		s := w.aiActors.workLedgerStats
		m := s.Model
		t.Log("debit tick", paid, "balance", e.char.Gold, "floor", e.floor, "resumed", s.Resumed)
		if paid == 0 || e.char.Gold != target-7500 || e.floor != 500 || !w.nativeActivityComplete(e, plan) || !w.hasItem(e, 2414) || w.countItem(e, 1612) != 6 || s.Resumed != 1 || s.ResumeFailed != 0 || s.ResumeQuests.Completed != 1 {
			t.Error("missing handback")
		}
		if m.ForageTrips != 0 || m.ForageEarned != 0 || m.ForageFunded != 0 || m.ForageResumed != 0 || m.QuestsCompleted != 0 {
			t.Error("external payment attributed to the model")
		}
	})
}
