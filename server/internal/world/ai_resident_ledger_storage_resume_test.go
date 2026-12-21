package world

import (
	"sa/server/internal/activities"
	"testing"
	"time"
)

func TestResidentLedgerStorageResume(t *testing.T) {
	for _, kind := range []string{"resume", "wrong map", "expired", "different run", "changed program", "changed step", "lost checkpoint", "changed cooldown"} {
		t.Run(kind, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, p := ledgerResident(t, w, "on")
				r := e.aiActor.resident
				e.char.Gold = 100000
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.char.Points = 0
				r.nextGearSupply = now.Add(time.Hour)
				e.inv = &inventory{}
				away, _ := w.residentScriptFeatherQuote(e, 3000)
				if away == nil {
					t.Error("no feather")
					return
				}
				w.placeOnFloor(e, 2009, 10, 25, 0)
				e.char.Pool = poolString([]*Item{w.newItem(away)})
				missing := activities.ContractItem{Name: "feather:3000", Count: 1}
				p.Floor = 2000
				p.Code = [][]string{{"end"}, {"useitem", missing.Name}, {"delay", "30000"}, {"end"}}
				p.Contract = contractProgram(e, activities.ContractRequires{Items: []activities.ContractItem{missing}}).Contract
				w.EnableResidentLedgerModel()
				w.observeResidentWorkLedger(e)
				l := r.workLedger
				key := "script:" + p.ID
				bid := residentBid{Goal: "script", Script: p.ID}
				run := w.newResidentScriptRun(e, p, time.Hour)
				run.pc = 1
				r.lastScript, r.lastScriptUntil = p.ID, now.Add(10*time.Minute)
				r.nextScriptTrial = r.lastScriptUntil
				cp := &residentItemCheckpoint{run: run, floor: e.floor}
				l.Entries = append(l.Entries, residentWorkEntry{Key: key, ID: 99, Tier: residentTierShort, Status: residentWorkPaused, Bid: &bid, Title: p.Title})
				l.Blocked = []residentWorkBlock{{Key: key, Title: p.Title, Bid: bid, Reason: residentBlockItem, At: *now, Since: *now, NeedItem: missing, NeedCount: 1, RetryAfter: now.Add(time.Hour), checkpoint: cp, Fill: true}}
				if kind == "wrong map" {
					cp.floor = p.Floor
				}
				state := w.residentDecisionState(e)
				facts, quotes := w.residentLedgerPlanFacts(e, l, w.residentLedgerPlanRanking(e, state), state)
				if len(facts.Supply) != 1 {
					t.Error("no facts")
					return
				}
				f := facts.Supply[0]
				if kind == "wrong map" {
					if f.Option != "" {
						t.Error("quoted wrong map")
					}
					return
				}
				if f.Method != remedyWithdraw {
					t.Errorf("missing withdrawal %s", f.Failure)
					return
				}
				apply := func() bool {
					return w.applyResidentLedgerPlan(e, l, &residentLedgerPlanRequest{options: []string{"keep", f.Option}, reply: f.Option, supply: quotes})
				}
				if kind == "different run" {
					other := *run
					cp.run = &other
					if apply() {
						t.Error("callback accepted replacement")
					}
					return
				}
				if !apply() || l.planner.withdrawal == nil {
					t.Error("did not start walk")
					return
				}
				pool := e.char.Pool
				switch kind {
				case "expired":
					run.expires = *now
				case "changed program":
					p.Code[2][1] = "1234"
				case "changed step":
					run.pc++
				case "lost checkpoint":
					l.Blocked[0].checkpoint = nil
				case "changed cooldown":
					r.lastScriptUntil = now.Add(time.Hour)
				}
				for range 55 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.stepAIResident(e)
					if l.planner.withdrawal == nil {
						break
					}
				}
				if kind != "resume" {
					if l.planner.withdrawal != nil || e.char.Pool != pool || w.aiActors.workLedgerStats.Model.SuppliesWithdrawn != 0 {
						t.Error("took stale stock")
					}
					return
				}
				if e.char.Pool != "" || w.contractItemCount(e, missing) != 1 {
					t.Error("did not withdraw")
					return
				}
				w.observeResidentWorkLedger(e)
				if l.Resume == nil || l.Resume.checkpoint != cp {
					t.Errorf("no original resume %+v", l.Resume)
					return
				}
				for range 60 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.stepAIResident(e)
					w.observeResidentWorkLedger(e)
					if e.floor == 3000 {
						break
					}
				}
				if r.script != run || run.pc != 2 || e.floor != 3000 || w.contractItemCount(e, missing) != 0 || e.char.Gold != 100000 {
					t.Errorf("goal=%s floor=%d pc=%d same=%v", e.aiActor.goal, e.floor, run.pc, r.script == run)
				}
			})
			if w.Panics() != 0 {
				t.Error("simulation panic")
			}
		})
	}
}
