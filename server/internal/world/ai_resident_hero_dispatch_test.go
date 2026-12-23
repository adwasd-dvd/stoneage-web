package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestHeroEntryDispatch(t *testing.T) {
	for _, mode := range []string{"hurt", "short", "held", "expiry", "changed", "saving"} {
		t.Run(mode, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				e, now, _ := ledgerResident(t, w, "on")
				r := e.aiActor.resident
				r.circuit = w.fishingResidentCircuit()
				p := &residentHeroIslandEntryScript
				plan := activityPlanByID(t, "hero-island-entry")
				w.aiActors.activityScripts = map[string]*activities.Script{plan.ID: p}
				w.aiActors.scripts[p.ID] = p
				e.inv = &inventory{}
				shell := w.newItem(game.Items[2414])
				e.inv[data.EquipSlots] = shell
				e.setEventNow(2)
				e.setEventDone(4)
				e.char.Level = 85
				e.char.HP, e.char.MP = w.maxHPMP(e)
				escort := w.petAt(e, e.pets.Battle)
				escort.Level, escort.VariableAI = 85, 10000
				escort.HP = w.petMaxHP(escort)
				target := w.residentProtectedGold(e) + 8000
				e.char.Gold = target
				q, ok := w.residentQuestTravelQuote(e, plan)
				if !ok || q.cost != 7500 || q.offer.shop == nil {
					t.Error("missing initial quote")
					return
				}
				counter := residentCounter(q.offer.shop)
				w.placeOnFloor(e, fishingVillage, counter.x, counter.y, 0)
				w.observeResidentWorkLedger(e)
				l := r.workLedger
				bid := residentBid{Goal: "quest", Quest: plan.ID, Script: p.ID}
				if mode == "saving" {
					e.char.Gold--
					w.setResidentIntentRanking(e, "quest", "entry", &[13]residentBid{bid}, nil)
					w.stepResidentSelectedSkill(e)
					if g := r.earnGoal; g == nil || g.Target != target || g.For != plan.Title || w.residentFareBlock(e) == nil || r.activityReview != nil {
						t.Error("a new savings goal should book the fare once without reporting a stuck quest")
					}
					return
				}
				deadline := now.Add(residentLedgerResumeWindow)
				if mode == "hurt" || mode == "held" {
					bid.Script = "" // ordinary interrupted quest, no funding proof
				}
				res := &residentWorkResume{Bid: bid, Key: "quest:" + plan.ID, Title: plan.Title, Since: *now, Deadline: deadline}
				l.Resume = res
				hp := e.char.HP
				if mode == "changed" {
					w.observeResidentWorkLedger(e)
					if res.Tries != 1 || residentSelectedBid(r.intent).fundedDispatch != res {
						t.Error("initial dispatch refused")
						return
					}
					e.char.Gold--
					if w.stepResidentSelectedSkill(e) || r.activityReview != nil || r.earnGoal != nil || !r.nextPetQuest.IsZero() {
						t.Error("a stale dispatch took the turn, rebooked funding or blocked other quests")
					}
					return
				}
				if mode == "short" || mode == "expiry" {
					e.char.Gold--
				} else if mode == "held" {
					r.paidHeroFare(deadline)
				} else {
					e.char.HP = 1
				}
				balance := e.char.Gold
				r.intent = residentIntent{Goal: "train", Until: deadline}
				for range 3 {
					w.observeResidentWorkLedger(e)
					*now = now.Add(residentLedgerResumeIntent)
				}
				if res.Tries != 0 || !res.NextTry.IsZero() || r.intent.Goal != "train" || w.aiActors.workLedgerStats.ResumeApplied != 0 ||
					l.Resume != res || !res.Deadline.Equal(deadline) || e.char.Gold != balance || r.earnGoal != nil {
					t.Errorf("unavailable trip consumed %d attempts or displaced other work", res.Tries)
					return
				}
				e.char.HP, e.char.Gold = hp, target
				if mode == "expiry" {
					*now = deadline
					w.observeResidentWorkLedger(e)
					if l.Resume != nil || w.aiActors.workLedgerStats.ResumeMisses.Deadline != 1 || r.intent.Goal != "train" || res.Tries != 0 {
						t.Error("restoring the balance revived an expired dispatch")
					}
					return
				}
				if mode == "held" {
					w.addItem(e.inv, w.newItem(q.offer.good.def))
				}
				w.observeResidentWorkLedger(e)
				if res.Tries != 1 || r.intent.Goal != "quest" || w.aiActors.workLedgerStats.ResumeApplied != 1 || res.fundedActivity() && !r.intent.Until.Equal(deadline) {
					t.Error("missed the first eligible observation or extended funding")
					return
				}
				if mode != "held" && (!w.stepResidentSelectedSkill(e) || e.char.Gold != target-7500 || w.residentQuestFeatherCount(e, "feather:1000") != 1) {
					t.Error("expected exactly one paid ticket")
					return
				}
				before := e.char.Gold
				if !w.stepResidentSelectedSkill(e) || e.floor != 1000 || e.inv[data.EquipSlots] != shell || e.char.Gold != before {
					t.Error("normal departure did not consume only the held ticket")
					return
				}
				w.observeResidentWorkLedger(e)
				if l.Resume != nil || w.aiActors.workLedgerStats.Resumed != 1 || r.script == nil || r.script.activityID != plan.ID {
					t.Error("no actual quest handback")
				}
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}
