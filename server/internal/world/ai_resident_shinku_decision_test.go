package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// The training decision runs its selection before committing an intent.
// Only the chosen, current rule dispatch may book the missing Shinku fare.
func TestResidentShinkuDecision(t *testing.T) {
	for _, mode := range []string{"selected", "fallback", "stale", "blocked", "existing", "shadow"} {
		t.Run(mode, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				e, now, _ := waitCapResident(t, w, false)
				w.EnableResidentDecisionPoint()
				w.aiActors.workLedger = residentLedgerOn
				const id = "shinku-cave"
				plan := activityPlanByID(t, id)
				p := &activities.Script{ID: "test-shinku", Title: plan.Title, Category: "任务", Code: [][]string{{"activity", id}}}
				w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
				w.aiActors.activityScripts = map[string]*activities.Script{id: p}
				e.setEventDone(4)
				e.char.Level, e.char.HP, e.char.Gold = 85, -1, 1000
				pet := w.petAt(e, e.pets.Battle)
				pet.Level, pet.VariableAI = 80, 10000
				pet.HP = w.petMaxHP(pet)
				e.inv = &inventory{}
				reward := w.newItem(game.Items[1612])
				reward.QuestReward = true
				e.inv[data.EquipSlots] = reward
				w.observeResidentWorkLedger(e)
				r := e.aiActor.resident
				l := r.workLedger
				c := &r.waitCap
				c.reason, c.since = residentVillageWait, now.Add(-40*time.Minute)
				r.decision.episode = c.since
				// Gear was tried and competing quests are cooling down.
				r.decision.tried = []string{"gear"}
				for _, quest := range []string{"hero-shell", "hero-island-entry", "five-brothers", "ruri-cave", "genou-cave", "hekisei-cave"} {
					l.Blocked = append(l.Blocked, residentWorkBlock{Key: "quest:" + quest, Reason: residentBlockItem, RetryAfter: now.Add(time.Hour)})
				}
				diag := w.diagnoseResidentTraining(e, c.reason)
				opts := w.residentDecisionCandidates(e, diag, *now)
				bids := w.residentWaitAlternatives(e)
				if len(opts) != 1 || opts[0].ID != "activity:quest" || len(bids) < 2 || bids[0].Quest != id || bids[0].Script != p.ID || bids[1].Goal != "forage" {
					t.Errorf("expected Shinku ahead of forage, got %d options and %d bids", len(opts), len(bids))
					return
				}
				quote, _ := w.residentQuestTravelQuote(e, plan)
				key := "script:" + p.ID
				if quote.goldGap == nil || quote.cost != 23000 || r.earnGoal != nil || l.block(key) != nil {
					t.Error("preview must only quote the fare")
					return
				}
				target := quote.goldGap.Need
				e.stepTokens = StepBurst
				before := e.inv.String()
				if mode != "selected" {
					source := "rule"
					pending := &residentDecisionPending{started: *now, options: opts, diag: diag}
					until := now.Add(time.Hour)
					switch mode {
					case "fallback":
						source = "fallback"
					case "stale":
						*now = now.Add(time.Minute)
					case "blocked":
						l.Blocked = append(l.Blocked, residentWorkBlock{Key: "quest:" + id, Reason: residentBlockItem, RetryAfter: until})
					case "existing":
						l.Blocked = append(l.Blocked, residentWorkBlock{Key: key, Bid: residentWorkKeyBid(key), Reason: residentBlockGold, NeedGold: target, RetryAfter: until})
					case "shadow":
						w.aiActors.workLedger = residentLedgerShadow
					}
					if w.executeResidentDecision(e, c, *now, pending, 0, source, "") || e.char.Gold != 1000 || e.inv.String() != before {
						t.Error("ineligible selection booked or spent money")
					}
					b := l.block(key)
					if mode == "existing" {
						if b == nil || b.earnQuest != "" || !b.earnStartUntil.IsZero() || !b.RetryAfter.Equal(until) {
							t.Error("a previous order was claimed or extended")
						}
					} else if b != nil {
						t.Error("unexpected fare booking")
					}
					return
				}
				handled, acted := w.stepResidentTrainingDecision(e, c, *now)
				events := decisionEvents(e, "练级决策")
				if !handled || acted || len(events) != 1 || !events[0].Decision.NotApplied || events[0].Decision.Source != "rule" ||
					r.intent.Goal == "quest" || e.char.Gold != 1000 || e.inv.String() != before || !r.decision.unavailable["activity:quest"].Equal(now.Add(residentDecisionUnavailableFor)) {
					t.Error("a savings goal must not count as a quest start")
					return
				}
				b := w.residentFareBlock(e)
				if b == nil || b.Key != key || b.earnQuest != id || b.NeedGold != target {
					t.Error("selected Shinku fare is not bound to the quest")
					return
				}
				w.observeResidentWorkLedger(e)
				if b = w.residentFareBlock(e); b == nil || b.Filler == nil || !b.Filler.Frame.Resumable || b.Filler.Bid.Goal != "forage" {
					t.Error("missing resumable earning action")
					return
				}

				// Model partial earnings, then sell the final surplus ration at
				// the native counter. Never inject a resume or a new quest bid.
				e.char.Gold = target - 10
				w.observeResidentWorkLedger(e)
				if l.Resume != nil || w.residentFareBlock(e) == nil {
					t.Error("resumed below the travel budget")
					return
				}
				for i := 1; i <= 5; i++ {
					e.inv[data.EquipSlots+i] = w.newItem(game.Items[1612])
				}
				shop := w.residentMeatOffer(e, r.circuit.marketFloor, false).shop
				if shop == nil {
					t.Error("missing meat shop")
					return
				}
				w.placeOnFloor(e, shop.floor, shop.x, shop.y+1, 0)
				if !w.sellResidentMeat(e) || e.char.Gold != target {
					t.Errorf("sale did not close the gap: got %d, want %d", e.char.Gold, target)
					return
				}
				w.placeOnFloor(e, fishingVillage, 91, 90, 0)
				w.observeResidentWorkLedger(e)
				if l.Resume == nil || !l.Resume.fundedActivity() || l.Resume.Bid.Quest != id || l.Resume.Bid.Script != p.ID || residentSelectedBid(r.intent).fundedDispatch != l.Resume {
					t.Error("did not dispatch the original quest")
					return
				}
				for range 160 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.stepResidentSelectedSkill(e)
					w.observeResidentWorkLedger(e)
					if r.script != nil {
						break
					}
				}
				stats := w.aiActors.workLedgerStats
				t.Logf("target=%d paid=%d floor=%d queued=%d resumed=%d", target, target-e.char.Gold, e.floor, stats.ResumeQueued, stats.Resumed)
				if e.floor != plan.StartFeather || r.script == nil || r.script.activityID != id || stats.ResumeQueued != 1 || stats.Resumed != 1 ||
					target-e.char.Gold != quote.cost || e.char.Gold < w.residentProtectedGold(e)+w.residentTravelWorkingGold(e, plan) ||
					e.inv[data.EquipSlots] != reward || !reward.QuestReward || w.petAt(e, e.pets.Battle) != pet {
					t.Error("expected one funded departure with reward, pet and reserves intact")
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
