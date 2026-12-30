package world

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentStockReturn(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	run := func(name string, sample int, report *activities.Script, response string) {
		t.Run(name, func(t *testing.T) {
			// Repeat C at the legal departure threshold. Leave all subsequent
			// damage, healing, market sales and ticket purchases to the game.
			seed := sample
			injured := sample == 13
			if injured {
				seed = 2
			}
			w, _, game := setup(t)
			w.Do(func() {
				w.rnd = rand.New(rand.NewPCG(32, 99))
				e, now, _ := waitCapResident(t, w, false)
				r := e.aiActor.resident
				if err := w.EnableResidentBBS(); err != nil {
					t.Fatal(err)
				}
				plan := activityPlanByID(t, "hero-island-entry")
				if err := w.EnableResidentWorkLedger("on"); err != nil {
					t.Fatal(err)
				}
				w.aiActors.activityScripts = map[string]*activities.Script{plan.ID: &residentHeroIslandEntryScript}
				w.aiActors.scripts = map[string]*activities.Script{residentHeroIslandEntryScript.ID: &residentHeroIslandEntryScript}
				w.Rules.DropRate = 1

				e.char.Level, e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 85, 180, 180, 180, 100
				e.char.HP, e.char.MP = w.maxHPMP(e)
				pet := w.petAt(e, e.pets.Battle)
				// Raising only the level left the escort with a starter's HP.
				// Grow it before seeding the hunt so the same nine cases still
				// exercise the stock, sale and resume paths.
				for pet.Level < e.char.Level {
					pet.Level++
					w.petLevelUp(pet)
				}
				pet.VariableAI = 10000
				w.rnd = rand.New(rand.NewPCG(145+uint64(seed%5), 19))
				pet.HP = w.petMaxHP(pet)
				e.inv = &inventory{}
				e.inv[data.EquipSlots] = w.newItem(game.Items[2414])
				e.setEventNow(2)
				e.setEventDone(4)
				e.char.Gold = w.residentProtectedGold(e) + 7999
				for i := data.EquipSlots + 1; i < data.ItemSlots; i++ {
					if i <= data.EquipSlots+4 {
						e.inv[i] = w.newItem(game.Items[1612])
						continue
					}
					e.inv[i] = w.newItem(game.Items[11899])
					e.inv[i].Pile = w.inventoryPileLimit(e)
					e.inv[i].QuestReward = i >= data.EquipSlots+12
				}
				w.observeResidentWorkLedger(e)
				retry := strings.HasPrefix(name, "peer-retry")
				if retry {
					// Let one previous block expire to get the native second backoff.
					prev := w.blockResidentWork(e, "script:"+residentHeroIslandEntryScript.ID, residentBlockGold, "prior preflight", residentWorkNeed{Gold: e.char.Gold + 1})
					*now = prev.RetryAfter
				}
				bid := residentBid{Goal: "quest", Quest: plan.ID, Script: residentHeroIslandEntryScript.ID}
				r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
				w.runResidentScoredAction(e, bid)
				if r.earnGoal == nil {
					t.Fatalf("no earnGoal %s", e.aiActor.goal)
				}
				target := r.earnGoal.Target
				// No sale is allowed after funding. The final sale may have
				// freed exactly one slot, which is enough for the consumed ticket.
				probe, bag := *e, *e.inv
				probe.inv = &bag
				probe.char.Gold = target
				if q, ok := w.residentQuestTravelQuote(&probe, plan); ok || !q.needsBagSpace {
					t.Fatal("zero slots allowed")
				}
				bag[data.ItemSlots-1] = nil
				if q, ok := w.residentQuestTravelQuote(&probe, plan); !ok || q.cost != 7500 {
					t.Fatal("one free slot could not hold the ticket")
				}

				// Enough money and a free slot cannot bypass escort care.
				full := pet.HP
				pet.HP = (3*full - 1) / 4
				if _, ok := w.residentQuestTravelQuote(&probe, plan); ok {
					t.Fatal("injured escort allowed")
				}
				pet.HP = full
				if q, ok := w.residentQuestTravelQuote(&probe, plan); !ok || q.cost != 7500 {
					t.Fatal("recovered escort still blocked")
				}
				if seed == 4 {
					for i := data.EquipSlots + 5; i < data.EquipSlots+8; i++ {
						e.inv[i] = w.newItem(game.Items[1612])
					}
					e.stepTokens = 1
					if !w.stepResidentGateLayover(e) || r.gateFare == nil || e.floor != fishingVillage {
						t.Fatal("no fare bound before market walk")
					}
					before := e.inv.String()
					r.workLedger.Blocked = append(r.workLedger.Blocked, residentWorkBlock{Reason: residentBlockGold, NeedGold: target + 500, RetryAfter: now.Add(time.Hour)})
					delete(w.aiActors.activityScripts, plan.ID)
					if w.resumeGateForage(e) || !r.gateForageUntil.IsZero() || e.inv.String() != before {
						t.Fatal("cancelled trip continued")
					}
					return
				}
				lastSale := seed == 8
				mixed := seed == 11
				villageSale := seed == 12
				batch := seed == 9 || mixed || villageSale
				var saleValue int
				model := seed >= 5 && !lastSale && !villageSale
				battleGold := seed == 6
				if battleGold {
					w.Rules.BattleGold = 10
					if name == "G-100" {
						w.Rules.BattleGold = 100
					}
				}
				if lastSale {
					// Four rations, one surplus, all remaining slots protected.
					e.inv[data.EquipSlots+5] = w.newItem(game.Items[1612])
					for i := data.EquipSlots + 6; i < data.ItemSlots; i++ {
						e.inv[i].QuestReward = true
					}
					offer, _ := w.gateForageOffer(e, r.circuit.marketFloor, false)
					if offer.shop == nil || offer.total < 1 || w.freeBagSlots(e) != 0 {
						t.Fatal("expected a full bag and one surplus")
					}
					saleValue = offer.total
					before := e.inv.String()
					e.char.Gold = target - saleValue - 1
					if _, ok := w.gateForageMarket(e); ok {
						t.Fatal("one slot cannot fund an unfinished hunt")
					}
					e.char.Gold = target - 1
					petHP := pet.HP
					pet.HP = 0
					if _, ok := w.gateForageMarket(e); ok {
						t.Fatal("cannot travel with an unavailable escort")
					}
					pet.HP = petHP
					if e.inv.String() != before {
						t.Fatal("sale preview changed inventory")
					}
					e.stepTokens = StepBurst
					if !w.stepResidentGateLayover(e) || r.gateFare == nil {
						t.Fatal("one sale should unlock the original trip")
					}
				} else if villageSale {
					// Same two meat stacks as the model case, but no forage dispatch.
					for i := data.EquipSlots + 5; i < data.ItemSlots-1; i++ {
						e.inv[i] = nil
					}
					e.inv[data.EquipSlots+5] = w.newItem(game.Items[1612])
					e.inv[data.EquipSlots+6] = w.newItem(game.Items[1612])
					e.inv[data.ItemSlots-1] = w.newItem(game.Items[11899])
					e.inv[data.ItemSlots-1].QuestReward = true
					offer, _ := w.gateForageOffer(e, r.circuit.marketFloor, false)
					saleValue = 2 * offer.total
					if saleValue <= 0 {
						t.Fatal("no saleable surplus")
					}
					e.char.Gold = target - saleValue - 1
					if _, ok := w.gateForageMarket(e); ok {
						t.Fatal("offered incomplete sale")
					}
					e.char.Gold++
					full := pet.HP
					pet.HP = 0
					if _, ok := w.gateForageMarket(e); ok {
						t.Fatal("offered sale without escort")
					}
					pet.HP = full
					e.stepTokens = 1
					if !w.stepResidentGateLayover(e) || r.gateFare == nil {
						t.Fatal("did not take fully funded market route")
					}
				} else if model {
					e.inv[data.ItemSlots-1], e.inv[data.ItemSlots-2] = nil, nil
					if batch {
						// Two saleable piles above the four-ration reserve.
						// Leave the rest of the bag empty except for one protected reward.
						for i := data.EquipSlots + 5; i < data.ItemSlots-1; i++ {
							e.inv[i] = nil
						}
						e.inv[data.EquipSlots+5] = w.newItem(game.Items[1612])
						if mixed {
							_, extra := residentTestJunk(t, w, e)
							e.inv[data.EquipSlots+6] = w.newItem(extra)
						} else {
							e.inv[data.EquipSlots+6] = w.newItem(game.Items[1612])
						}
						e.inv[data.ItemSlots-1] = w.newItem(game.Items[11899])
						e.inv[data.ItemSlots-1].QuestReward = true
						offer, _ := w.gateForageOffer(e, r.circuit.marketFloor, false)
						if offer.shop == nil || offer.total <= 0 {
							t.Fatal("missing market quote")
						}
						saleValue = 2 * offer.total
						if mixed {
							junk := w.residentJunkOffer(e, r.circuit.marketFloor, false)
							if junk.shop == nil || junk.slot != data.EquipSlots+6 || junk.total <= 0 {
								t.Fatal("missing second quote")
							}
							saleValue = offer.total + junk.total
							t.Log("combined sale", offer.total, junk.total)
						}
						e.char.Gold = target - saleValue
					}
					if seed == 7 {
						e.inv[data.ItemSlots-3], e.inv[data.ItemSlots-4] = nil, nil
					}
					e.stepTokens = StepBurst
					if seed == 10 {
						// A budget-limited resident finished the previous return at home.
						c := r.circuit
						w.placeOnFloor(e, c.homeFloor, c.home.x, c.home.y, 0)
						if !w.residentLedgerForageAvailable(e, w.residentDecisionState(e)) {
							t.Fatal("missing native forage option at home")
						}
					}
					q := &residentLedgerPlanRequest{hunt: w.ledgerHuntQuote(e), blocked: true, reply: "action/forage//", options: []string{"action/forage//"}}
					if q.hunt == nil {
						t.Fatal("missing active fare quote")
					}
					if batch {
						before, gold := e.inv.String(), e.char.Gold
						g := residentLedgerGoldFact{Work: q.hunt.key, Need: target, Shortfall: target - gold}
						facts := &residentLedgerPlanningFacts{GoldGaps: []residentLedgerGoldFact{g, g}}
						facts.GoldGaps[1].Work += "-other"
						w.finalizeLedgerGoldFacts(e, q, facts)
						a, b := facts.GoldGaps[0], facts.GoldGaps[1]
						if !a.Forage || a.FareOption != q.reply || a.SaleQuote != saleValue || b.FareOption != "" || b.SaleQuote != 0 || e.inv.String() != before || e.char.Gold != gold {
							t.Fatalf("wrong fare binding or mutation %+v", facts.GoldGaps)
						}
						filtered := *q
						filtered.options = []string{"keep"}
						w.finalizeLedgerGoldFacts(e, &filtered, facts)
						if facts.GoldGaps[0] != g {
							t.Fatal("filtered forage still advertised")
						}
						e.char.Gold--
						facts.GoldGaps[0].Shortfall++
						w.finalizeLedgerGoldFacts(e, q, facts)
						if facts.GoldGaps[0].SaleQuote != 0 {
							t.Fatal("one coin short presented as funded")
						}
						e.char.Gold++
					}
					r.stockTrip = &residentStockTrip{}
					if w.ledgerQuestionReady(e, r.workLedger) || w.applyResidentLedgerPlan(e, r.workLedger, q) {
						t.Fatal("interrupted stock trip")
					}
					r.stockTrip = nil
					r.earnGoal.Target++
					if w.applyResidentLedgerPlan(e, r.workLedger, q) {
						t.Fatal("accepted changed target")
					}
					r.earnGoal.Target--
					goal := r.earnGoal
					r.earnGoal = nil
					if w.applyResidentLedgerPlan(e, r.workLedger, q) {
						t.Fatal("accepted cancelled fare")
					}
					r.earnGoal = goal
					if report != nil {
						dispatchPeerFare(t, w, e, q.hunt, report, saleValue, response)
						if retry || name == "peer-short-window" {
							if !retryExpiredPeerFare(t, w, e, now, q.hunt, name) {
								return
							}
						}
						if name == "peer-expired" {
							checkPeerHuntExpiry(t, w, e, now, q, saleValue)
							return
						}
						if response != "forage" {
							return
						}
					} else if !w.applyResidentLedgerPlan(e, r.workLedger, q) {
						t.Fatalf("not dispatched, floor %d, active %t, available %t", e.floor, w.residentLedgerActiveBlock(e, residentBlockGold), w.residentLedgerForageAvailable(e, w.residentDecisionState(e)))
					}
					if r.gateFare == nil {
						t.Fatal("model dispatched but no fare handoff")
					}
				} else if !w.startResidentStock(e, nil) {
					t.Fatalf("no stock %s %d %d", e.aiActor.goal, e.char.Gold, target)
				}
				if batch {
					before := e.inv.String()
					e.char.Gold--
					if w.gateSaleDue(e) {
						t.Fatal("counted protected stock or returned one coin short")
					}
					e.char.Gold++
					if !w.gateSaleDue(e) || before != e.inv.String() || e.char.Gold != target-saleValue {
						t.Fatal("missed combined surplus or changed the live bag")
					}
				} else if target != e.char.Gold+1 {
					t.Fatal("fixture needs a one-coin shortfall")
				}
				sales, paid, payments := 0, 0, 0
				waited, earlySale := false, false
				peak := 0
				ready := false
				escort := false
				last := ""
				minSpace := 99

				if injured {
					pet.HP = (3*full + 3) / 4
				}
				initialHP := pet.HP
				checked, treated := false, false
				for sec := range 2400 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if e.fight != nil {
						w.aiBattleCommands(e)
						w.tryResolve(e.fight.room)
						continue
					}
					if e.char.Gold >= target && e.floor == fishingVillage {
						minSpace = min(minSpace, w.freeBagSlots(e))
						_, ok := w.residentQuestTravelQuote(e, plan)
						ready = ready || ok
						escort = escort || w.residentQuestTravelPet(e) >= 0
					}
					peak = max(peak, e.char.Gold)
					if now.Before(r.gateForageUntil) {
						last = e.aiActor.goal
					}
					before, floor := e.char.Gold, e.floor
					hp := pet.HP
					if injured && !checked && floor == fishingVillage && hp < initialHP && w.gateCatchNeedsClinic(e) {
						checked = true
						until := r.gateForageUntil
						r.gateForageUntil = *now
						if w.gateCatchNeedsClinic(e) {
							t.Error("expired catch")
						}
						r.gateForageUntil = until
						delete(w.aiActors.activityScripts, plan.ID)
						if w.gateCatchNeedsClinic(e) {
							t.Error("cancelled quest")
						}
						w.aiActors.activityScripts[plan.ID] = &residentHeroIslandEntryScript
						if _, ok := w.gateForageMarket(e); ok || e.char.Gold != before || pet.HP != hp {
							t.Error("preview changed readiness")
						}
						t.Log("blocked before sale", sec, hp, full, before)
					}
					w.stepAIResident(e)
					if injured && floor == r.circuit.clinicFloor && pet.HP > hp {
						t.Log("treated", sec, hp, pet.HP, before, e.char.Gold)
						if !checked || e.char.Gold != before || before >= target {
							t.Error("expected free pet care before final sale")
						}
						treated = true
					}
					if injured && before < target && e.char.Gold >= target && !treated {
						t.Error("sold before treatment")
					}
					waited = waited || e.aiActor.goal == "路费已足，在渔村等候原任务冷却"
					w.observeResidentWorkLedger(e)
					if e.char.Gold > before && floor == r.circuit.marketFloor {
						t.Log("battles at sale", w.battleSeq)
						sales += e.char.Gold - before
						earlySale = w.freeBagSlots(e) > 2
					}
					if e.char.Gold < before && floor == fishingVillage {
						if lastSale {
							if name == "ticket-return" || name == "ticket-lost" || name == "ticket-deadline" || name == "ticket-defeat" {
								res := r.workLedger.Resume
								deadline, tries := res.Deadline, res.Tries
								if !residentFullBag(e) || !res.ticketPaid || res.paidFeatherID <= 0 || w.residentQuestFeatherCount(e, "feather:1000") != 1 {
									t.Fatal("missing fully loaded paid departure")
								}
								r.returning = true
								w.observeResidentWorkLedger(e)
								if r.workLedger.Resume != res || !res.ticketReturn {
									t.Fatal("did not hold original resume")
								}
								*now = now.Add(10 * time.Second)
								switch name {
								case "ticket-lost":
									for i, it := range e.inv {
										if it != nil && it.ID == res.paidFeatherID {
											e.inv[i] = nil
										}
									}
								case "ticket-deadline":
									*now = deadline
								case "ticket-defeat":
									r.defeats++
								}
								r.returning = false
								w.observeResidentWorkLedger(e)
								stats := w.aiActors.workLedgerStats
								if name != "ticket-return" {
									if r.workLedger.Resume != nil || stats.ResumeFailed != 1 || stats.Resumed != 0 || (name == "ticket-deadline" && stats.ResumeMisses.Deadline != 1) || (name != "ticket-deadline" && stats.ResumeMisses.Interrupted != 1) {
										t.Fatalf("stale ticket retained or misclassified: %+v", stats.ResumeMisses)
									}
									return
								}
								if r.workLedger.Resume != res || res.Deadline != deadline || res.Tries != tries || res.ticketReturn || stats.ResumeFailed != 0 || stats.Resumed != 0 {
									t.Fatalf("paid attempt lost or reset, interrupted=%d", w.aiActors.workLedgerStats.ResumeMisses.Interrupted)
								}
							} else {
								checkPaidQuestAdmission(t, w, e, *now)
								e = checkPaidQuestWake(t, w, e)
							}
						}
						payments++
						paid += before - e.char.Gold
					}
					if e.floor == 500 && r.script == nil {
						break
					}
				}
				if injured && (!checked || !treated) {
					t.Error("missed injured escort detour")
				}
				m := w.aiActors.workLedgerStats.Model
				var peer ledgerFareStats
				if report == &residentHeroIslandEntryScript {
					peer = ledgerFareStats{Requests: 1, ForageReplies: 1, Trips: 1, Funded: 1, Resumed: 1, Completed: 1}
				}
				var own ledgerFareStats
				if retry {
					own = ledgerFareStats{Requests: 1, ForageReplies: 1, Trips: 1, Funded: 1, Resumed: 1, Completed: 1}
				}
				if m.OwnFareGap != own {
					t.Errorf("previous shortfall outcomes %+v, want %+v", m.OwnFareGap, own)
				}
				if retry && report == &residentHeroIslandEntryScript {
					peer.Requests, peer.ForageReplies, peer.Trips, peer.ExpiredShort = 2, 2, 2, 1
				}
				if m.PeerFare != peer {
					t.Errorf("peer fare outcomes %+v, want %+v", m.PeerFare, peer)
				}
				t.Log("trips, funded, resumed", m.ForageTrips, m.ForageFunded, m.ForageResumed)
				var want uint64
				if model {
					want = 1
				}
				// Observe the actual interpreter end, including the tick after landing.
				proof := w.aiActors.workLedgerStats.ResumeQuests
				if proof.Tracked != 1 || proof.Completed != 1 || proof.ModelForageTracked != want || proof.ModelForageCompleted != want {
					t.Errorf("hero island handback proof %+v, model want %d, active %t", proof, want, r.script != nil)
				}
				if got := len(w.aiActors.bbs.fareWitnesses); got != int(want) {
					t.Errorf("shared fare witnesses=%d, want %d", got, want)
				}
				if mixed {
					found := false
					for _, post := range w.aiActors.bbs.posts {
						if post.Event != nil && post.Event.Kind == fareCompletionEvent && post.Event.Fare != nil && post.Event.Fare.Quest == plan.ID && post.AuthorName == "匿名居民" {
							found = true
						}
					}
					if !found {
						t.Error("verified mixed sale did not publish the completed quest")
					}
				}
				for _, stage := range []string{"派出采猎", "已筹足", "已接回原任务", "原任务完成"} {
					if historyHas(e, "模型筹款", stage) != model {
						t.Errorf("wrong model receipt %s", stage)
					}
				}
				trips := want
				if retry {
					trips++
				}
				if m.DispatchByAction.FareForage != trips || m.DispatchByAction.Forage != 0 || m.ForageTrips != trips || m.ForageEarned != want || m.ForageFunded != want || m.ForageResumed != want {
					t.Error("incorrect attribution")
				}
				// Only the stock route incurs the 100-coin deposit fee.
				if !model && !lastSale && !villageSale && (len(parsePool(e.char.Pool)) != 2 || sales < 101) {
					t.Error("missing storage or deposit cost recovery")
				}
				if lastSale && (minSpace != 1 || sales != saleValue || len(parsePool(e.char.Pool)) != 0) {
					t.Errorf("expected a single sale without storage, slots=%d sales=%d want=%d", minSpace, sales, saleValue)
				}
				if batch && (!earlySale || sales != saleValue || w.battleSeq != 0 || w.countItem(e, 1612) != 4 || w.countItem(e, 11899) != 1) {
					t.Errorf("unexpected batch sales=%d want=%d battles=%d meat=%d reward=%d", sales, saleValue, w.battleSeq, w.countItem(e, 1612), w.countItem(e, 11899))
				}
				if seed == 7 && !earlySale || (battleGold || villageSale) && !waited {
					t.Error("missing early sale or cooldown wait")
				}
				if battleGold && (sales != 0 || m.ForageBattleFunded != 1) || !battleGold && (sales < 1 || m.ForageBattleFunded != 0) || payments != 1 || paid != 7500 || !lastSale && !batch && w.battleSeq == 0 || w.aiActors.workLedgerStats.Resumed != 1 || !w.hasItem(e, 2414) {
					t.Error("missing hunt, sale or quest receipt")
				}
				if e.floor != 500 {
					t.Error("original trip not completed", peak, ready, escort, minSpace, last, w.aiActors.workLedgerStats.ResumeQueued, w.aiActors.workLedgerStats.ResumeFailed)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("stock return scenario panicked")
			}
		})
	}
	for _, name := range []string{"ticket-return", "ticket-lost", "ticket-deadline", "ticket-defeat"} {
		run(name, 8, nil, "")
	}
	for seed := range 14 {
		run(string(rune(65+seed)), seed, nil, "")
	}
	run("G-100", 6, nil, "")
	// Repeat the two-stack case with identical funds, options and model choice.
	// Only the current report may count, and neither report grants permission.
	old := residentHeroIslandEntryScript
	old.Code = [][]string{{"end"}}
	run("peer-short-window", 9, &residentHeroIslandEntryScript, "forage")
	for _, name := range []string{"peer-retry", "peer-retry-busy", "peer-retry-keep", "peer-retry-cancel", "peer-retry-expire"} {
		run(name, 9, &residentHeroIslandEntryScript, "forage")
	}
	run("peer-retry-old", 9, &old, "forage")
	run("peer-expired", 9, &residentHeroIslandEntryScript, "forage")
	run("peer-current", 9, &residentHeroIslandEntryScript, "forage")
	run("peer-old", 9, &old, "forage")
	run("peer-cancelled", 9, &residentHeroIslandEntryScript, "cancel")
	run("peer-keep", 9, &residentHeroIslandEntryScript, "keep")
}

func dispatchPeerFare(t *testing.T, w *World, e *entity, hunt *ledgerHuntQuote, report *activities.Script, sale int, response string) {
	t.Helper()
	const author = "peer-fare-author"
	const option = "action/forage//"
	w.publishResidentBBS(&ResidentBBSPost{
		Board: "chat", Author: author, AuthorName: "匿名居民", Created: w.now().Unix(),
		Event: &ResidentBBSEvent{Kind: fareCompletionEvent, Target: residentLedgerQuestTitle(hunt.quest),
			Fare: &residentFareReport{Quest: hunt.quest, Revision: residentSupplyRevision(report)}},
	})
	w.EnableResidentLedgerModel()
	choice := option
	if response == "keep" {
		choice = "keep"
	}
	model := residentDecisionModel{reply: `{"goal":"` + choice + `"}`, requests: make(chan loreRequest, 1)}
	r := e.aiActor.resident
	stats := &w.aiActors.workLedgerStats
	before, gold, bag := stats.Model, e.char.Gold, e.inv.String()
	dispatched := dispatchLedgerChoice(t, w, e, r.workLedger, model, "", choice, func(q *residentLedgerPlanRequest) {
		if q != r.workLedger.planner.pending || q.hunt == nil || *q.hunt != *hunt || r.earnGoal == nil || *r.earnGoal != hunt.fare {
			t.Fatal("reply lost the original active fare")
		}
		var want ledgerFareStats
		if report == &residentHeroIslandEntryScript {
			want.Requests = 1
			if choice == option {
				want.ForageReplies = 1
			}
		}
		if got := stats.Model.PeerFare; got != want {
			t.Fatalf("before revalidation peer fare %+v, want %+v", got, want)
		}
		if response == "cancel" {
			r.earnGoal = nil
		}
	})
	select {
	case request := <-model.requests:
		var input actorObservation
		if json.Unmarshal([]byte(request.input), &input) != nil || strings.Contains(request.input, author) ||
			!slices.Contains(input.Options, "keep") || !slices.Contains(input.Options, option) ||
			input.LedgerPlanFacts == nil || len(input.LedgerPlanFacts.GoldGaps) != 1 {
			t.Fatal("missing fare choices, ambiguous gap or exposed peer identity")
		}
		want := 0
		if report == &residentHeroIslandEntryScript {
			want = 1
		}
		g := input.LedgerPlanFacts.GoldGaps[0]
		if g.Work != hunt.key || g.Need != hunt.fare.Target || g.Shortfall != sale || g.SaleQuote != sale ||
			!g.Forage || g.FareOption != option || g.PeerCompletions != want {
			t.Fatalf("expected %d peers for the bound fare, got %+v", want, g)
		}
	default:
		t.Fatal("no planner request")
	}
	if response == "keep" {
		if dispatched || stats.Model.Kept != before.Kept+1 || stats.Model.PeerFare != (ledgerFareStats{Requests: 1}) || r.gateFare != nil {
			t.Fatal("keeping the rule plan counted as peer forage")
		}
		return
	}
	if response == "cancel" {
		// The fixture also probes synchronous rejection before asking the model.
		// Only the additional rejection after this callback counts here.
		m := stats.Model
		if dispatched || m.PeerFare != (ledgerFareStats{Requests: 1, ForageReplies: 1}) || m.Dispatched != before.Dispatched || m.DispatchFailed != before.DispatchFailed ||
			m.Stale != before.Stale+1 || m.StaleAfterCallback.Action != before.StaleAfterCallback.Action+1 {
			t.Fatal("cancelled fare was not rejected as a stale action after the callback")
		}
		if r.earnGoal != nil || r.gateFare != nil || !r.gateForageUntil.IsZero() ||
			e.char.Gold != gold || e.inv.String() != bag || m.GoldSpentAtDispatch != before.GoldSpentAtDispatch ||
			m.ForageTrips != 0 || m.ForageEarned != 0 || m.ForageFunded != 0 || m.ForageResumed != 0 ||
			stats.Resumed != 0 || stats.ResumeQuests != (residentResumeQuestStats{}) || historyHas(e, "模型筹款", "") {
			t.Fatal("cancelled fare changed funds, started a trip or credited the original quest")
		}
		return
	}
	var want ledgerFareStats
	if report == &residentHeroIslandEntryScript {
		want = ledgerFareStats{Requests: 1, ForageReplies: 1, Trips: 1}
	}
	if !dispatched || stats.Model.PeerFare != want {
		t.Fatalf("after dispatch peer fare %+v, want %+v", stats.Model.PeerFare, want)
	}
}

func TestResidentStockFareWindow(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		p := &residentHeroIslandEntryScript
		const quest = "hero-island-entry"
		w.aiActors.activityScripts = map[string]*activities.Script{quest: p}
		w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
		w.aiActors.workLedger = residentLedgerOn
		until := now.Add(time.Minute)
		g := &residentEarnGoal{Target: e.char.Gold + 1, For: residentLedgerQuestTitle(quest), Until: until}
		r.earnGoal = g
		r.workLedger = &residentWorkLedger{Life: e.char.ID, Blocked: []residentWorkBlock{{Reason: residentBlockGold, Bid: residentBid{Goal: "script", Script: p.ID}, Key: "script:" + p.ID, NeedGold: g.Target, Released: *now, earnQuest: quest, earnStartUntil: until}}}
		if w.gateFareNeeded(e) {
			t.Fatal("released gap started a new hunt")
		}
		r.gateFare = w.gateFareSnapshot(e)
		w.allowQuestHunt(e)
		if !r.gateForageUntil.Equal(until) || !w.gateFareNeeded(e) {
			t.Fatal("lost remaining savings window")
		}
		w.aiActors.workLedger = residentLedgerShadow
		if w.gateFareNeeded(e) {
			t.Fatal("shadow kept control")
		}
		w.aiActors.workLedger = residentLedgerOn
		r.workLedger.Blocked[0].Released = time.Time{}
		r.workLedger.Blocked[0].RetryAfter = until
		r.workLedger.Blocked = append(r.workLedger.Blocked, residentWorkBlock{Reason: residentBlockGold, NeedGold: g.Target + 500, RetryAfter: until})
		g.Target++
		if w.gateFareNeeded(e) {
			t.Fatal("another active gap took over")
		}
		g.Target--
		delete(w.aiActors.activityScripts, quest)
		if w.gateFareNeeded(e) {
			t.Fatal("removed quest kept control")
		}
		w.aiActors.activityScripts[quest] = p
		e.char.Gold++
		if w.gateFareNeeded(e) {
			t.Fatal("funded quest kept hunting")
		}
		e.char.Gold--
		*now = until
		if w.gateFareNeeded(e) || w.savingResidentQuestFare(e) {
			t.Fatal("expired savings kept control")
		}
	})
}

func TestResidentHuntFirstCredit(t *testing.T) {
	w, _, _ := setup(t)
	done := false
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		g := &residentEarnGoal{For: "英雄岛入岛", Target: 100}
		b := &residentWorkBlock{modelFare: g, NeedGold: 100}
		r.gateFare = &residentEarnGoal{}
		r.gateForageUntil = now.Add(time.Minute)
		e.char.Gold = 60
		w.noteHuntFunding(e, b, 50, false)
		r.gateFare = g
		r.gateForageUntil = *now
		w.noteHuntFunding(e, b, 50, false)
		r.gateForageUntil = now.Add(time.Minute)
		w.noteHuntFunding(e, b, 60, true)
		m := &w.aiActors.workLedgerStats.Model
		if b.modelEarned || m.ForageEarned != 0 {
			t.Error("stale or empty payment credited")
		}
		start := len(e.aiActor.history)
		w.noteHuntFunding(e, b, 50, false)
		e.char.Gold = 80
		w.noteHuntFunding(e, b, 60, true)
		if !historyHas(e, "模型筹款", "卖店首次到账 10 石币，还差 40") || len(e.aiActor.history) != start+1 || m.ForageEarned != 1 || m.ForageFunded != 0 {
			t.Error("partial credit attribution")
		}
		e.char.Gold = 101
		w.noteHuntFunding(e, b, 80, true)
		w.noteHuntFunding(e, b, 80, true)
		if m.ForageEarned != 1 || m.ForageFunded != 1 || m.ForageBattleFunded != 1 || len(e.aiActor.history) != start+2 || !historyHas(e, "模型筹款", "战斗到账 21 石币，已筹足") {
			t.Error("final credit attribution")
		}
		done = true
	})
	if !done || w.Panics() != 0 {
		t.Fatal("incomplete credit check")
	}
}

func TestResidentHuntMarketBatch(t *testing.T) {
	for _, stock := range []int{8, 18} {
		for _, model := range []bool{false, true} {
			w, _, game := setup(t)
			w.Do(func() {
				e, now, _ := waitCapResident(t, w, false)
				r := e.aiActor.resident
				p := &residentHeroIslandEntryScript
				const quest = "hero-island-entry"
				w.aiActors.activityScripts = map[string]*activities.Script{quest: p}
				w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
				w.aiActors.workLedger = residentLedgerOn
				w.Rules.DropRate = 1
				e.char.Gold = 1000
				e.inv = &inventory{}
				for i := data.EquipSlots; i < data.ItemSlots-1; i++ {
					e.inv[i] = w.newItem(game.Items[1612])
					e.inv[i].QuestReward = i >= data.EquipSlots+stock
				}
				until := now.Add(15 * time.Minute)
				g := &residentEarnGoal{Target: 8000, For: residentLedgerQuestTitle(quest), Until: until}
				r.earnGoal = g
				r.workLedger = &residentWorkLedger{Life: e.char.ID, Blocked: []residentWorkBlock{{Reason: residentBlockGold, Bid: residentBid{Goal: "script", Script: p.ID}, Key: "script:" + p.ID, NeedGold: g.Target, earnQuest: quest, earnStartUntil: until}}}
				r.gateFare = w.gateFareSnapshot(e)
				w.allowQuestHunt(e)
				b := &r.workLedger.Blocked[0]
				if model {
					b.modelFare = r.gateFare
				}
				c := r.circuit
				// The market-only exception must never call a resident back early.
				saved := e.inv[data.EquipSlots+1]
				e.inv[data.EquipSlots+1] = nil
				if w.gateSaleDue(e) {
					t.Error("partial batch started a new trip")
				}
				e.inv[data.EquipSlots+1] = saved
				entry, ok := w.gateArrival(e, c.enterMarket[r.doorOffset], c.marketFloor)
				if !ok {
					t.Fatal("no market")
				}
				w.placeOnFloor(e, entry.floor, entry.x, entry.y, 0)
				for i := range 120 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if !w.stepGateSale(e) {
						t.Fatalf("interrupted at %d", i)
					}
					if e.floor == fishingVillage {
						break
					}
				}
				for slot := data.EquipSlots + stock; slot < data.ItemSlots-1; slot++ {
					if it := e.inv[slot]; it == nil || !it.QuestReward {
						t.Fatal("sold reward")
					}
				}
				t.Logf("model=%t floor=%d sold=%d free=%d balance=%d", model, e.floor, (e.char.Gold-1000)/10, w.freeBagSlots(e), e.char.Gold)
				want := 1
				if model {
					want = min(stock-residentMeatReserve, residentTownJunkFree-1)
				}
				if e.floor != fishingVillage || e.char.Gold != 1000+10*want || w.freeBagSlots(e) != 1+want || w.countItem(e, 1612) != data.ItemSlots-data.EquipSlots-1-want || b.modelFunded || b.modelEarned != model || !r.earnGoal.Until.Equal(until) {
					t.Error("wrong market handoff")
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		}
	}
}

// Exercise a real slot request between the ticket payment and script start.
func checkPaidQuestAdmission(t *testing.T, w *World, e *entity, now time.Time) {
	t.Helper()
	r := e.aiActor.resident
	actor := e.aiActor
	if r.script != nil || r.sharedAssist != nil || e.assistTask != nil || !w.residentCanPause(actor) || r.workLedger.Resume == nil {
		t.Fatalf("not at pausable payment boundary: script=%t shared=%t eligible=%t resume=%t", r.script != nil, r.sharedAssist != nil, w.residentCanPause(actor), r.workLedger.Resume != nil)
	}
	idle := &aiActorProfile{key: actor.key + "-idle", resident: &aiResident{}}
	res := r.workLedger.Resume
	if w.compareResidentPause(actor, idle, 0, 1, now) >= 0 || w.compareResidentPause(actor, idle, 0, 0, r.intent.Until) != 0 || w.compareResidentPause(actor, idle, 0, 0, res.Deadline) != 0 {
		t.Fatal("dispatch overrode priority or expired window")
	}
	other := *res
	r.workLedger.Resume = &other
	if w.compareResidentPause(actor, idle, 0, 0, now) != 0 {
		t.Fatal("stale dispatch reserved a slot")
	}
	r.workLedger.Resume = res
	roster, pace := w.aiActors.profiles, w.residentPace
	w.aiActors.profiles = []*aiActorProfile{actor, idle}
	w.EnableResidentPacing()
	w.residentPace.admissionLimit = 2
	admitted := w.admitSummonWake()
	w.aiActors.profiles, w.residentPace = roster, pace
	if !admitted || actor.suspended || !idle.suspended {
		t.Fatal("paid quest lost its slot ahead of idle peer")
	}
}

func checkPaidQuestWake(t *testing.T, w *World, e *entity) *entity {
	t.Helper()
	a := e.aiActor
	res := a.resident.workLedger.Resume
	if !res.ticketPaid {
		t.Fatal("no ticket receipt")
	}
	roster, pace := w.aiActors.profiles, w.residentPace
	defer func() { w.aiActors.profiles, w.residentPace = roster, pace }()
	w.EnableResidentPacing()
	w.aiActors.profiles = []*aiActorProfile{a}
	for i := range 16 {
		w.aiActors.profiles = append(w.aiActors.profiles, &aiActorProfile{key: "worker" + itoa(i), resident: &aiResident{script: &residentScriptRun{}}})
	}
	a.suspended = true
	w.removeAIActor(a)
	w.adjustResidentAdmission()
	if !a.suspended || res.ticketWakeUsed {
		t.Fatal("displaced active work")
	}
	idle := w.aiActors.profiles[16]
	idle.resident.script = nil
	idle.char = a.char
	idle.char.ID -= 10000
	idle.char.Items = ""
	idle.char.Pets = ""
	idle.resident.circuit = w.fishingResidentCircuit()
	if w.placeAIActor(idle, fishingVillage, 91, 90) == nil {
		t.Fatal("missing idle villager")
	}
	idle.resident.intent.Until = w.now().Add(time.Minute)
	w.adjustResidentAdmission()
	if !a.suspended || res.ticketWakeUsed {
		t.Fatal("displaced active intent")
	}
	idle.resident.intent = residentIntent{}
	w.residentPace.admissionPriority = map[string]int{idle.key: 1}
	w.adjustResidentAdmission()
	if !a.suspended || res.ticketWakeUsed {
		t.Fatal("displaced priority resident")
	}
	w.residentPace.admissionPriority = nil
	deadline := res.Deadline
	res.Deadline = w.now()
	w.adjustResidentAdmission()
	if !a.suspended || res.ticketWakeUsed {
		t.Fatal("revived expired dispatch")
	}
	res.Deadline = deadline
	if _, paused := w.adjustResidentAdmission(); paused != 1 || a.suspended || !idle.suspended || !res.ticketWakeUsed {
		t.Fatal("missed ticket wake")
	}
	a.suspended, idle.suspended = true, false
	w.adjustResidentAdmission()
	if !a.suspended || idle.suspended {
		t.Fatal("repeated swap")
	}
	a.suspended, idle.suspended = false, true
	w.startAIResident(a)
	if a.entity == nil || a.entity.char.Gold != e.char.Gold || res.Deadline != deadline {
		t.Fatal("lost funds or extended deadline")
	}
	return a.entity
}

func checkPeerHuntExpiry(t *testing.T, w *World, e *entity, now *time.Time, q *residentLedgerPlanRequest, gap int) {
	t.Helper()
	r := e.aiActor.resident
	l := r.workLedger
	b := l.block(q.hunt.key)
	stats := &w.aiActors.workLedgerStats
	if b == nil || !b.fareEvidence.peer || b.modelFare == nil || b.modelFare != r.gateFare || b.NeedGold-e.char.Gold != gap || !now.Before(r.gateForageUntil) {
		t.Fatal("missing active peer trip")
	}
	before := *b
	forum := func() string {
		var posts []*ResidentBBSPost
		for _, p := range w.aiActors.bbs.posts {
			if p.Event != nil && p.Event.Kind == fareCompletionEvent {
				posts = append(posts, p)
			}
		}
		if len(posts) != 1 || len(w.aiActors.bbs.fareWitnesses) != 0 {
			t.Fatal("unexpected success record")
		}
		raw, err := json.Marshal(posts)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	post := forum()
	w.noteExpiredHunt(e)
	*now = r.gateForageUntil
	b.modelFunded = true
	w.noteExpiredHunt(e)
	b.modelFunded = false
	other := *r.gateFare
	r.gateFare = &other
	w.noteExpiredHunt(e)
	r.gateFare = b.modelFare
	r.earnGoal.Target++
	w.noteExpiredHunt(e)
	r.earnGoal.Target--
	if stats.Model.ForageExpiredShort != 0 {
		t.Fatal("premature or unrelated expiry")
	}
	if w.resumeGateForage(e) || r.gateFare != nil {
		t.Fatal("expired trip still running")
	}
	w.observeResidentWorkLedger(e)
	b = l.block(q.hunt.key)
	if b == nil || b.lastHuntGap != gap || b.modelFare != nil || b.Failures != before.Failures || b.RetryAfter != before.RetryAfter {
		t.Fatal("lost expiry or penalized original work")
	}
	r.gateFare, r.gateForageUntil = before.modelFare, *now
	w.noteExpiredHunt(e)
	if stats.Model.PeerFare != (ledgerFareStats{Requests: 1, ForageReplies: 1, Trips: 1, ExpiredShort: 1}) || stats.Model.ForageExpiredShort != 1 || stats.ResumeQueued != 0 || stats.ResumeFailed != 0 || post != forum() {
		t.Fatal("duplicate or misattributed expiry")
	}
	r.gateFare, r.gateForageUntil = nil, time.Time{}
	// Only the original active gap carries the previous shortfall. A
	// resident evaluating alternatives may no longer be allowed to forage.
	state := w.residentDecisionState(e)
	facts, _ := w.residentLedgerPlanFacts(e, l, w.residentLedgerPlanRanking(e, state), state)
	next := &residentLedgerPlanRequest{options: []string{"keep"}}
	w.finalizeLedgerGoldFacts(e, next, facts)
	found := false
	for _, g := range facts.GoldGaps {
		if g.Work == b.Key {
			found = true
			if g.LastHuntGap != gap || g.FareOption != "" || g.Forage || g.PeerCompletions != 0 {
				t.Fatalf("wrong personal evidence %+v", g)
			}
		} else if g.LastHuntGap != 0 {
			t.Fatal("unrelated task inherited expiry")
		}
	}
	payload, err := json.Marshal(facts)
	if err != nil || !found || !strings.Contains(string(payload), "ownPreviousForageExpiredShortBy") {
		t.Fatal("missing next planner evidence")
	}
}

func retryExpiredPeerFare(t *testing.T, w *World, e *entity, now *time.Time, h *ledgerHuntQuote, name string) bool {
	t.Helper()
	r := e.aiActor.resident
	l := r.workLedger
	b := l.block(h.key)
	if b == nil || r.gateFare == nil || !now.Before(r.gateForageUntil) {
		t.Fatal("missing first dispatch")
	}
	retry, failures, first, gap := b.RetryAfter, b.Failures, r.gateFare, b.NeedGold-e.char.Gold
	posts, err := json.Marshal(w.aiActors.bbs.posts)
	if err != nil {
		t.Fatal(err)
	}
	*now = r.gateForageUntil
	if w.resumeGateForage(e) || r.gateFare != nil {
		t.Fatal("first attempt still active")
	}
	w.observeResidentWorkLedger(e)
	b = l.block(h.key)
	if b == nil || ledgerGapOf(b) != h.gap || b.lastHuntGap != gap || gap <= 0 || b.RetryAfter != retry || b.Failures != failures {
		t.Fatal("first attempt changed goal")
	}
	// The ordinary filler has priority. Do not cut it short for the planner.
	if !b.filling(*now) || w.ledgerQuestionReady(e, l) || w.ledgerHuntQuote(e) != nil {
		t.Fatal("ordinary funding not protected")
	}
	t.Logf("remaining=%v gap=%d filler=%s duration=%v", retry.Sub(*now), gap, b.Filler.Bid.Goal, b.Filler.Until.Sub(*now))
	stats := &w.aiActors.workLedgerStats.Model
	if stats.OwnFareGap != (ledgerFareStats{}) {
		t.Fatal("first trip credited as a request with a previous shortfall")
	}
	if name == "peer-short-window" {
		if b.Filler.Until.Before(retry) || w.aiActors.workLedgerStats.Model.ForageExpiredShort != 1 {
			t.Fatal("unexpected retry window")
		}
		return false
	}
	*now = b.Filler.Until
	w.observeResidentWorkLedger(e)
	e.stepTokens = StepBurst
	b = l.block(h.key)
	if b == nil || b.lastHuntGap != gap || !w.ledgerQuestionReady(e, l) || now.Before(l.planner.next) || !now.Before(retry) || w.ledgerHuntQuote(e) == nil {
		t.Fatalf("no second window remaining=%v ready=%v quote=%v", retry.Sub(*now), w.ledgerQuestionReady(e, l), w.ledgerHuntQuote(e) != nil)
	}
	const option = "action/forage//"
	choice := option
	want := ledgerFareStats{Requests: 1, ForageReplies: 1}
	if name == "peer-retry-keep" {
		choice = "keep"
		want.ForageReplies = 0
	}
	model := residentDecisionModel{reply: `{"goal":"` + choice + `"}`, requests: make(chan loreRequest, 1)}
	if l.planner.events != ledgerPlanHuntRefresh || l.planner.until.After(retry) {
		t.Fatal("missing automatic retry")
	}
	gold := e.char.Gold
	e.char.Gold = b.NeedGold
	if w.ledgerDispatchEvents(e, l) != 0 {
		t.Fatal("funded trip still requests a review")
	}
	e.char.Gold = gold
	if name == "peer-retry-busy" {
		brain := NewAIDialogue(model, fishingVillage, "", "").NewActorBrain()
		w.UseAIActorBrain(brain)
		brain.decisions <- struct{}{}
		calls := stats.Calls
		w.stepResidentLedgerPlanner(e)
		<-brain.decisions
		if stats.Calls != calls || l.planner.pending != nil || stats.OwnFareGap != (ledgerFareStats{}) {
			t.Fatal("occupied planner counted as a second request")
		}
		return false
	}
	before := *stats
	acted := dispatchQueuedLedgerChoice(t, w, e, l, model, choice, func(q *residentLedgerPlanRequest) {
		if q.hunt == nil || *q.hunt != *h || b.lastHuntGap != gap || stats.OwnFareGap != want {
			t.Fatalf("wrong pre-dispatch shortfall evidence %+v", stats.OwnFareGap)
		}
		if name == "peer-retry-cancel" {
			r.earnGoal = nil
		}
	})
	select {
	case req := <-model.requests:
		var obs actorObservation
		if json.Unmarshal([]byte(req.input), &obs) != nil || !slices.Contains(obs.Options, option) || obs.LedgerPlanFacts == nil || len(obs.LedgerPlanFacts.GoldGaps) != 1 {
			t.Fatal("second offer missing")
		}
		g := obs.LedgerPlanFacts.GoldGaps[0]
		peers := 1
		if name == "peer-retry-old" {
			peers = 0
		}
		if g.Work != h.key || g.LastHuntGap != gap || g.FareOption != option || g.PeerCompletions != peers {
			t.Fatalf("wrong second offer %+v", g)
		}
	default:
		t.Fatal("no second request")
	}
	after, err := json.Marshal(w.aiActors.bbs.posts)
	if err != nil || string(posts) != string(after) || len(w.aiActors.bbs.fareWitnesses) != 0 {
		t.Fatal("premature evidence")
	}
	m := w.aiActors.workLedgerStats.Model
	if choice == "keep" || name == "peer-retry-cancel" {
		if acted || r.gateFare != nil || m.OwnFareGap != want || m.ForageTrips != before.ForageTrips || e.char.Gold != gold ||
			(choice == "keep" && m.Kept != before.Kept+1) || (name == "peer-retry-cancel" && m.StaleAfterCallback.Action != before.StaleAfterCallback.Action+1) {
			t.Fatalf("unaccepted retry changed trip or credited progress %+v", m.OwnFareGap)
		}
		return false
	}
	want.Trips = 1
	if m.OwnFareGap != want || !acted || r.gateFare == nil || r.gateFare == first || b.modelFare != r.gateFare || b.lastHuntGap != 0 || b.RetryAfter != retry || b.Failures != failures || m.ForageExpiredShort != 1 || m.ForageTrips != 2 {
		t.Fatal("incorrect second dispatch")
	}
	if name == "peer-retry-expire" {
		*now = r.gateForageUntil
		w.noteExpiredHunt(e)
		w.noteExpiredHunt(e)
		want.ExpiredShort = 1
		if stats.OwnFareGap != want || stats.ForageExpiredShort != 2 || b.fareEvidence != (ledgerFareEvidence{}) {
			t.Fatalf("wrong second expiry %+v", stats.OwnFareGap)
		}
		return false
	}
	return true
}
