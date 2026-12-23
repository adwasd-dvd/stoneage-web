package world

import (
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
)

// A funding resume, unlike a fresh village bid, stays selected for three
// minutes. Start with no tickets and make the real counter close both legs.
func TestGenouFundedArrival(t *testing.T) {
	for _, mode := range []string{"ready", "slot-opens", "cooldown"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, _ := ledgerResident(t, w, "on")
				*now = time.Unix(saEra+3700, 0)
				w.rnd = rand.New(rand.NewPCG(32, 99))
				w.EnableResidentPacing()
				if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
					t.Error("catalog missing")
					return
				}
				const id = "genou-cave"
				const ticket = "feather:1400"
				plan := activityPlanByID(t, id)
				p := w.aiActors.activityScripts[id]
				if p == nil {
					t.Error("missing Genou program")
					return
				}
				w.aiActors.activityScripts = map[string]*activities.Script{id: p}
				w.aiActors.scripts = map[string]*activities.Script{p.ID: p, residentFreightScript.ID: &residentFreightScript}
				r := e.aiActor.resident
				r.circuit = w.fishingResidentCircuit()
				r.nextGearSupply = now.Add(time.Hour)
				e.inv = &inventory{}
				e.setEventDone(4)
				e.char.Hometown, e.char.Elder = 1, -1
				e.char.Level, e.noenemy = 104, 1
				e.char.HP, e.char.MP = w.maxHPMP(e)
				pet := w.petAt(e, e.pets.Battle)
				pet.Level, pet.VariableAI = e.char.Level, 10000
				pet.HP = w.petMaxHP(pet)
				offer := w.residentFeatherOffer(e, e.floor, ticket, maxGold(e.char.Trans))
				if offer.shop == nil || offer.good.price != 7500 {
					t.Error("no travel counter")
					return
				}
				goal := residentCounter(offer.shop)
				w.placeOnFloor(e, fishingVillage, goal.x, goal.y, 0)
				e.char.Gold = 1000
				fare, ok := w.residentQuestTravelQuote(e, plan)
				if ok || fare.goldGap == nil || fare.cost != 15000 {
					t.Error("missing two-ticket funding gap")
					return
				}
				w.observeResidentWorkLedger(e)
				bid := residentBid{Goal: "quest", Quest: id, Script: p.ID}
				w.setResidentIntentRanking(e, bid.Goal, "test", &[13]residentBid{bid}, nil)
				e.stepTokens = StepBurst
				w.stepResidentSelectedSkill(e)
				w.observeResidentWorkLedger(e)
				if b := w.residentFareBlock(e); b == nil || b.NeedGold != fare.goldGap.Need || b.Filler == nil {
					t.Errorf("no resumable funding gap, blocked=%t", b != nil)
					return
				}
				e.char.Gold = fare.goldGap.Need
				cash := e.char.Gold - fare.cost
				w.observeResidentWorkLedger(e)
				res := r.workLedger.Resume
				if res == nil || !res.fundedActivity() || residentSelectedBid(r.intent).fundedDispatch != res {
					t.Error("original funded dispatch missing")
					return
				}
				for range 3 {
					e.stepTokens = StepBurst
					w.stepResidentSelectedSkill(e)
				}
				_, spare := w.residentScriptNamedItem(e, ticket)
				if !res.ticketPaid || e.char.Gold != cash || e.floor != plan.StartFeather || spare == nil ||
					w.residentQuestFeatherCount(e, ticket) != 1 || r.intent.genou == nil || r.intent.genou.ticket != nil {
					t.Errorf("arrival paid=%t cash=%d landed=%t count=%d proof=%t", res.ticketPaid, e.char.Gold, e.floor == plan.StartFeather, w.residentQuestFeatherCount(e, ticket), r.intent.genou != nil)
					return
				}
				// Model a short interaction delay only after landing.
				// The live history does not record the cooldown clock.
				if mode == "cooldown" {
					r.nextPetQuest = now.Add(3 * time.Second)
				}
				if mode == "slot-opens" {
					w.aiActors.activeScriptTrials = 6
				}
				for sec := 1; sec <= 30; sec++ {
					if mode == "slot-opens" && sec == 5 {
						w.aiActors.activeScriptTrials = 5
					}
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.stepAIActors(*now, true, false, false)
					_, held := w.residentScriptNamedItem(e, ticket)
					if e.floor != plan.StartFeather || e.char.Gold != cash || held != spare || w.residentQuestFeatherCount(e, ticket) != 1 || w.petAt(e, e.pets.Battle) != pet {
						t.Errorf("second %d lost arrival: floor=%d cash=%d spare=%t pet=%t", sec, e.floor, e.char.Gold, held == spare, w.petAt(e, e.pets.Battle) == pet)
						if e.floor == w.elderPos(e).Floor && held == spare {
							traceGenouRecall(t, w, e, now, res, spare, cash)
						}
						return
					}
					if run := r.script; run != nil {
						if now.Before(r.nextPetQuest) || mode == "slot-opens" && sec < 5 {
							t.Error("started while admission was blocked")
						}
						if run.activityID != id || run.script != p || w.aiActors.workLedgerStats.Resumed != 1 || r.workLedger.Resume != nil {
							t.Errorf("wrong handback: same=%t resumed=%d pending=%t", run.activityID == id, w.aiActors.workLedgerStats.Resumed, r.workLedger.Resume != nil)
						}
						t.Logf("resumed at %ds, paid 15000, retained one ticket and %d gold", sec, cash)
						return
					}
				}
				t.Errorf("no interpreter handoff, tries=%d, active=%d", res.Tries, w.aiActors.activeScriptTrials)
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}

// Observe a failed handoff without issuing another bid or moving the
// resident. A new quote for the spent first leg is distinct from a debit.
func traceGenouRecall(t *testing.T, w *World, e *entity, now *time.Time, res *residentWorkResume, spare *Item, cash int) {
	r := e.aiActor.resident
	plan := activityPlanByID(t, "genou-cave")
	quoteAt, blockedAt := -1, -1
	for sec := 1; sec <= 630; sec++ {
		*now = now.Add(time.Second)
		e.stepTokens = StepBurst
		w.stepAIActors(*now, true, false, false)
		if quoteAt < 0 && e.floor == fishingVillage {
			if q, _ := w.residentQuestTravelQuote(e, plan); q.goldGap != nil {
				quoteAt = sec
				t.Logf("after recall +%ds quote=%d need=%d cash=%d", sec, q.cost, q.goldGap.Need, e.char.Gold)
			}
		}
		if blockedAt < 0 && r.earnGoal != nil && r.earnGoal.For == plan.Title && r.earnGoal.Target > e.char.Gold {
			blockedAt = sec
			t.Logf("after recall +%ds savings target=%d", sec, r.earnGoal.Target)
		}
		_, held := w.residentScriptNamedItem(e, "feather:1400")
		if r.workLedger.Resume != res || held != spare || e.char.Gold < cash || r.script != nil || sec == 630 {
			t.Logf("after recall +%ds tries=%d expired=%t pending=%t script=%t cash=%d spare=%t", sec, res.Tries, !now.Before(res.Deadline), r.workLedger.Resume == res, r.script != nil, e.char.Gold, held == spare)
			return
		}
	}
}
