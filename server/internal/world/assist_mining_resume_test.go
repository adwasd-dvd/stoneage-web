package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

// A funded quest can hit the bag gate before it owns a running script.
// Start at the counter with one ore: four more plus the book need five slots.
func TestMiningFundedResume(t *testing.T) {
	for _, mode := range []string{"pack", "protected", "expired", "unbound"} {
		t.Run(mode, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				e, now, _ := ledgerResident(t, w, "on")
				r := e.aiActor.resident
				p := &residentHeroWaterStoneScript
				w.aiActors.scripts[p.ID] = p
				w.aiActors.activityScripts = map[string]*activities.Script{heroWaterStonePlan: p}
				w.placeOnFloor(e, 100, 411, 337, 0)
				miningSpaceFixture(e)
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.inv = &inventory{}
				w.addItem(e.inv, w.newItem(game.Items[heroMiningOre]))
				for w.freeBagSlots(e) > 6 {
					if w.addItem(e.inv, w.newItem(game.Items[2469])) < 0 {
						t.Error("cannot fill bag")
						return
					}
				}
				e.char.Gold = 0
				w.observeResidentWorkLedger(e)
				bid := residentBid{Goal: "quest", Quest: heroWaterStonePlan, Script: p.ID}
				w.setResidentIntentRanking(e, bid.Goal, p.Title, &[13]residentBid{bid}, nil)
				w.stepResidentSelectedSkill(e)
				l := r.workLedger
				if r.earnGoal == nil || l.block("script:"+p.ID) == nil || r.script != nil {
					t.Error("missing native pre-start funding block")
					return
				}
				for range 3 {
					it := w.newItem(game.Items[1234])
					it.QuestReward = mode == "protected"
					w.addItem(e.inv, it)
				}
				e.char.Gold = 10000
				r.intent = residentIntent{}
				w.observeResidentWorkLedger(e)
				res := l.Resume
				if res == nil || res.Key != "quest:"+heroWaterStonePlan || residentSelectedBid(r.intent).fundedDispatch != res || res.Tries != 1 {
					t.Error("no dispatch for the original quest")
					return
				}
				plan := activityPlanByID(t, heroWaterStonePlan)
				step, ok := w.residentActivityStep(e, plan)
				if !ok || !miningBagShortage(step) || step.BagNeed != 5 || w.freeBagSlots(e) != 3 {
					t.Error("expected a two-slot shortfall")
					return
				}
				before, deadline := e.inv.String(), res.Deadline
				if !w.stepResidentSelectedSkill(e) || r.activityReview == nil || r.script != nil || e.inv.String() != before {
					t.Error("first obstruction must reach diagnosis before packing")
					return
				}
				*now = now.Add(time.Minute)
				switch mode {
				case "expired":
					res.Deadline = *now
				case "unbound":
					r.intent.Ranking = &[13]residentBid{bid}
				}
				w.stepResidentSelectedSkill(e)
				w.observeResidentWorkLedger(e)
				stats := &w.aiActors.workLedgerStats
				if r.script != nil || stats.Resumed != 0 || e.char.Gold != 10000 || w.hasItem(e, 2477) {
					t.Error("packing cannot start a script, charge or count a handback")
					return
				}
				if mode != "pack" {
					if e.inv.String() != before {
						t.Error("unavailable packing changed inventory")
					}
					return
				}
				if w.freeBagSlots(e) != 5 || w.countItem(e, 1234) != 3 || e.char.Items != e.inv.String() || l.Resume != res || res.Deadline != deadline {
					t.Errorf("funded retry did not preserve the dispatch and free two slots: free=%d", w.freeBagSlots(e))
					return
				}
				*now = now.Add(time.Second)
				w.stepResidentSelectedSkill(e)
				w.observeResidentWorkLedger(e)
				w.observeResidentWorkLedger(e)
				next, ok := w.residentActivityStep(e, plan)
				if !ok || next.Blocked != "" || next.Target.Action != "gate" || r.script == nil || r.script.entryID != p.ID ||
					w.countItem(e, 2477) != 1 || w.countItem(e, heroMiningOre) != 1 || e.char.Gold != 9000 ||
					l.Resume != nil || l.current.Key != res.Key || stats.ResumeApplied != 1 || stats.Resumed != 1 || stats.Model.ForageResumed != 0 {
					t.Errorf("wrong handback: action=%s book=%d gold=%d applied=%d resumed=%d", next.Target.Action, w.countItem(e, 2477), e.char.Gold, stats.ResumeApplied, stats.Resumed)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
