package world

import (
	"fmt"
	"math/rand/v2"

	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Controlled dispatch, not spontaneous selection. A previous acceptance and
// a fresh gate crossing are not progress toward the mountain.
func TestResidentHeroStorageWindow(t *testing.T) {
	for _, mode := range []string{"full-store", "full-store-busy", "full-store-cooling"} {
		for _, probe := range []string{"no-gift", "gift", "cancel", "redirect", "rerank", "reload", "refill", "short", "exact", "late", "boundary", "margin", "margin-delayed", "delayed", "three-seconds", "paced-late", "paced-boundary", "expired", "completed", "cooldown"} {
			scenario := fmt.Sprintf("%s/%s", mode, probe)
			t.Run(scenario, func(t *testing.T) {
				w, _, g := setup(t)
				w.Do(func() {
					e, now, _ := ledgerResident(t, w, "on")
					*now = time.Unix(saEra+3700, 0)
					w.rnd = rand.New(rand.NewPCG(32, 99))
					w.EnableResidentPacing()
					w.Rules.EncounterRate = 0
					w.aiActors.adaptiveTraining = true
					const id = "hero-island-entry"
					entry, rescue := &residentHeroIslandEntryScript, &residentHeroIslandRescueScript
					plan, next := activityPlanByID(t, id), activityPlanByID(t, heroIslandRescuePlan)
					w.aiActors.activityScripts = map[string]*activities.Script{id: entry, heroIslandRescuePlan: rescue, heroWaterStonePlan: &residentHeroWaterStoneScript}
					for _, p := range w.aiActors.activityScripts {
						w.aiActors.scripts[p.ID] = p
					}
					r := e.aiActor.resident
					r.circuit = w.fishingResidentCircuit()
					r.nextGearSupply = now.Add(time.Hour)
					e.inv = &inventory{}
					shell := w.newItem(g.Items[2414])
					w.addItem(e.inv, shell)
					for i := 1; i <= 4; i++ {
						e.inv[data.EquipSlots+i] = w.newItem(g.Items[1612])
					}
					space := 1
					for j := data.EquipSlots + 5; j < data.ItemSlots-space; j++ {
						v := w.newItem(g.Items[2414])
						v.QuestReward = true
						e.inv[j] = v
					}
					bag := *e.inv
					e.setEventNow(2)
					e.setEventDone(4)
					e.setEventNow(63)
					e.char.Hometown = 1
					e.char.Gold, e.noenemy = 100000, 1
					growHeroHunter(w, e)
					e.char.HP, e.char.MP = w.maxHPMP(e)
					escort := w.petAt(e, e.pets.Battle)
					escort.VariableAI = 10000
					escort.HP = w.petMaxHP(escort)
					spare := func() *Pet {
						p := w.petFromEnemy(g.Battle.Enemies[95])
						p.Owner, p.Level, p.HP = e.char.ID, 1, 20
						p.TempNo, p.Rare, p.LimitLevel = 95, 0, 0
						return p
					}
					for i, p := range e.pets.Pets {
						if p == nil {
							e.pets.Pets[i] = spare()
						}
					}
					e.pets.Standby = 14
					for i := 0; i < 4; i++ {
						e.pets.Pool = append(e.pets.Pool, spare())
					}
					pets := append([]*Pet{}, e.pets.Pets[:]...)
					pets = append(pets, e.pets.Pool...)
					fee := petPoolCost(e)
					offer := w.residentFeatherOffer(e, e.floor, "feather:1000", maxGold(e.char.Trans))
					if offer.shop == nil {
						t.Error("missing counter")
						return
					}
					c := residentCounter(offer.shop)
					w.placeOnFloor(e, fishingVillage, c.x, c.y, 0)
					bid := residentBid{Goal: "quest", Quest: id, Script: entry.ID}
					w.observeResidentWorkLedger(e)
					old := now.Add(-22 * time.Minute)
					r.workLedger.add(residentWorkEntry{Tier: residentTierShort, Key: "script:" + entry.ID, Title: entry.Title, Status: residentWorkDone, Bid: &bid, Created: old, Touched: old}, &w.aiActors.workLedgerStats)
					until := old.Add(20 * time.Minute)
					r.rememberHeroFare(until)
					r.scriptExperience = map[string]residentScriptExperience{entry.ID: {Useful: true, InputValue: 7500, Until: until}}
					if mode == "full-store-cooling" {
						r.scriptExperience[rescue.ID] = residentScriptExperience{Deaths: 1, Until: now.Add(20 * time.Minute)}
					}
					{
						load := w.residentTrainingLoadout(e)
						risks := 0
						for i := range g.Battle.Areas {
							a := &g.Battle.Areas[i]
							if a.Floor != 500 {
								continue
							}
							w.observeResidentTrainingPetLoss(e, a, &load)
							w.observeResidentTrainingPetLoss(e, a, &load)
							if w.residentTrainingAreaDanger(e, a, r.training.known[a.Index]) {
								risks++
							}
						}
						if risks == 0 {
							t.Error("missing danger evidence")
							return
						}
						r.returning = false // already back and treated
					}
					w.aiActors.activeScriptTrials = 5
					if mode == "full-store-busy" {
						w.aiActors.activeScriptTrials = 6
					}
					w.setResidentIntentRanking(e, "quest", plan.Title, &[13]residentBid{bid}, nil)

					if probe != "gift" {
						r.ledger.GiftStage = nil
					} else if r.ledger.GiftStage == nil {
						t.Error("missing gift")
						return
					}
					if !w.runResidentScoredAction(e, bid) || r.rescueStorage == nil || r.intent.Until.Sub(*now) != 2*time.Minute {
						t.Error("storage did not start with a bounded selection")
						return
					}
					deadline := r.intent.Until
					stored, paid, flight, gate, mountain, count := -1, -1, -1, -1, -1, 0
					original := e.char.Gold
					prev := original
					expected := probe == "gift" || probe == "no-gift" || probe == "exact" || (probe == "margin" || probe == "margin-delayed")
					for sec := 1; sec <= 1150; sec++ {
						*now = now.Add(time.Second)
						// Exercise the ordinary decision path when the first decision after
						// checkout arrives one second later than in the one-second control.
						if sec == 55 && (probe == "delayed" || probe == "margin-delayed") {
							*now = now.Add(time.Second)
						}
						e.stepTokens = 2
						if sec == 28 {
							switch probe {
							case "cancel", "redirect", "rerank":
								switch probe {
								case "cancel":
									r.intent = residentIntent{}
								case "redirect":
									r.intent.Goal = "train"
								case "rerank":
									r.intent.Ranking = &[13]residentBid{bid}
								}
								if w.stepRescueStorage(e) || r.rescueStorage != nil {
									t.Error("old trip survived cancellation")
								}
							}
							if r.rescueStorage == nil {
								break
							}
						}
						if sec == 53 {
							if !c.reached(e.x, e.y) || e.floor != fishingVillage || !deadline.Equal(r.intent.Until) || !w.rescueNeedsLastSlot(e) {
								t.Errorf("counter not ready at 53s floor=%d remaining=%s reserved=%v", e.floor, r.intent.Until.Sub(*now), w.rescueNeedsLastSlot(e))
								return
							}
							switch probe {
							case "reload":
								w.saveAIActor(e)
								w.removeAIActor(e.aiActor)
								if !w.Flush(8 * time.Second) {
									t.Error("flush")
									return
								}
								if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
									t.Error(err)
									return
								}
								profile := w.aiActors.profiles[aiCompanionProfiles]
								profile.resident.circuit = w.fishingResidentCircuit()
								w.startAIResident(profile)
								loaded := profile.entity
								if loaded == nil || loaded.aiActor.resident.rescueStorage != nil || residentSelectedBid(loaded.aiActor.resident.intent).Quest == id || loaded.char.Gold != original-fee || len(loaded.pets.Pool) != 5 || loaded.pets.freeCount() != 1 || w.residentQuestFeatherCount(loaded, "feather:1000") != 0 {
									t.Error("deposit lost or old selection replayed")
								}
								return
							case "refill":
								e.pets.Pets[4] = spare()
							case "short", "exact":
								e.char.Gold = w.residentProtectedGold(e) + w.residentTravelWorkingGold(e, plan) + 7500
								if probe == "short" {
									e.char.Gold--
								}
								prev = e.char.Gold
								original = prev + fee
							case "late", "paced-late":
								*now = deadline.Add(-time.Second)
							case "boundary", "paced-boundary":
								*now = deadline.Add(-2 * time.Second)
							case "margin", "margin-delayed":
								*now = deadline.Add(-4 * time.Second)
							case "three-seconds", "delayed":
								*now = deadline.Add(-3 * time.Second)
							case "expired":
								*now = deadline
							case "completed":
								e.setEventDone(63)
							case "cooldown":
								r.rememberHeroFare(now.Add(time.Minute))
							}
							if !expected && probe != "delayed" && probe != "three-seconds" && probe != "paced-late" && probe != "paced-boundary" {
								if w.stepResidentQuestTravel(e, plan) {
									t.Errorf("unexpected checkout %s", probe)
								}
								break
							}
						}
						w.stepAIActors(*now, true, false, false)
						if len(e.pets.Pool) == 5 && stored < 0 {
							if prev-e.char.Gold != fee || e.pets.Pool[4] != pets[4] || e.pets.freeCount() != 1 {
								t.Error("incorrect deposit")
							}
							stored = sec
						}
						if prev-e.char.Gold == 7500 {
							paid = sec
							count++
							if e.pets.freeCount() != 1 || w.residentQuestFeatherCount(e, "feather:1000") != 1 || !now.Before(deadline) {
								t.Error("unsafe debit")
							}
						}
						prev = e.char.Gold
						if flight < 0 && e.floor == 1000 {
							flight = sec
							if paid < 0 || w.residentQuestFeatherCount(e, "feather:1000") != 0 || !now.Before(deadline) {
								t.Error("flight out of order")
							}
						}
						if gate < 0 && e.floor == 500 {
							gate = sec
							step, ok := w.residentActivityStep(e, next)
							if !ok || step.Blocked != "" || step.Target.To != 5501 {
								t.Error("missing rescue route")
							}
						}
						if e.floor == 5501 {
							mountain = sec
							break
						}
						if sec == 56 && (probe == "paced-late" || probe == "paced-boundary") {
							break
						}
						if sec >= 180 && flight < 0 {
							break
						}
					}
					t.Logf("tick stored=%d debit=%d flight=%d island=%d mountain=%d cost=%d balance=%d", stored, paid, flight, gate, mountain, original-e.char.Gold, e.char.Gold)
					if expected && (count != 1 || paid != 53 || flight != 55 || gate <= flight || mountain <= gate || e.pets.freeCount() != 1 || !e.eventNow(63)) {
						t.Error("rescue did not reach mountain once")
					}
					if !expected && (count != 0 || w.residentQuestFeatherCount(e, "feather:1000") != 0) {
						t.Errorf("unwanted payment: held=%d", w.residentQuestFeatherCount(e, "feather:1000"))
					}
					if stored != 27 || len(e.pets.Pool) != 5 || e.pets.Pool[4] != pets[4] || original-e.char.Gold != fee+7500*count || w.petAt(e, e.pets.Battle) != escort {
						t.Error("deposit, money or escort mismatch")
					}
					if expected && e.char.Gold < w.residentProtectedGold(e)+500 {
						t.Error("reserve breached")
					}
					for _, p := range pets {
						if p == nil {
							continue
						}
						found := 0
						for _, q := range e.pets.Pets {
							if p == q {
								found++
							}
						}
						for _, q := range e.pets.Pool {
							if p == q {
								found++
							}
						}
						if found != 1 {
							t.Error("pet missing or duplicated")
						}
					}
					for i, v := range bag {
						if v != nil && e.inv[i] != v {
							t.Errorf("protected slot changed %d", i)
							break
						}
					}
				})
			})
		}
	}
}
