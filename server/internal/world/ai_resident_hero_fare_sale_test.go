package world

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// Only the initial quest selection is directed. Sales, funding and departure
// must all be native actions, including rescue acceptance after landing.
func TestHeroFareSale2178(t *testing.T) {
	var roster string
	for _, tc := range []struct {
		name              string
		cash, space, meat int
	}{
		{"freight-six", 7964, 1, 6}, {"freight-seven", 7964, 1, 7}, {"freight-eight", 7964, 1, 8}, {"freight-permanent", 7964, 1, 8},
		{"freight-short", 7964, 1, 5}, {"freight-exact", 7980, 1, 8}, {"freight-hurt", 7964, 1, 8}, {"freight-other", 7964, 1, 8},
		{"freight-loss", 7964, 1, 8}, {"freight-slot-lost", 7964, 1, 8},
		{"freight-cancel", 7964, 1, 8}, {"freight-expired", 7964, 1, 8}, {"freight-reassign", 7964, 1, 8}, {"freight-reload", 7964, 1, 8},
		{"freight-hunt-funded", 7939, 1, 8}, {"freight-hunt-no-drop", 7939, 1, 8},
		{"freight-hunt-before", 7939, 1, 8}, {"freight-hunt-expiry", 7939, 1, 8}, {"freight-hunt-late", 7939, 1, 8},
		{"freight-hunt-cancel", 7939, 1, 8}, {"freight-hunt-reassign", 7939, 1, 8}, {"freight-hunt-expired", 7939, 1, 8},
		{"freight-hunt-loss", 7939, 1, 8}, {"freight-hunt-reload", 7939, 1, 8}, {"freight-hunt-slot-lost", 7939, 1, 8},
		{"freight-hunt-injured", 7939, 1, 8}, {"freight-covered", 7940, 1, 8}, {"freight-spare", 7939, 1, 9},
		{"seven", 8076, 7, 9}, {"eight", 8076, 8, 9}, {"room", 8076, 0, 9}, {"exact", 8074, 7, 9}, {"small", 8123, 7, 9},
		{"short", 8076, 7, 8}, {"reward", 8076, 7, 9}, {"full", 8076, 7, 9},
		{"cancel", 8076, 7, 9}, {"reassign", 8076, 7, 9}, {"expired", 8076, 7, 9}, {"reload", 8076, 7, 9}, {"loss", 8076, 7, 9}, {"reload-village", 8076, 7, 9}, {"slot-lost", 8076, 7, 9},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				scenario, hunt := strings.CutPrefix(tc.name, "freight-hunt-")
				if hunt {
					w.rnd = rand.New(rand.NewPCG(801, 2178))
				}
				e, now, _ := ledgerResident(t, w, "on")
				start := time.Unix(saEra+3700, 0)
				*now = start
				w.rnd = rand.New(rand.NewPCG(32, 99))
				w.EnableResidentPacing()
				plan := activityPlanByID(t, "hero-island-entry")
				w.aiActors.scripts[residentFreightScript.ID] = &residentFreightScript
				w.aiActors.activityScripts = map[string]*activities.Script{plan.ID: &residentHeroIslandEntryScript, heroIslandRescuePlan: &residentHeroIslandRescueScript, heroWaterStonePlan: &residentHeroWaterStoneScript}
				for _, p := range w.aiActors.activityScripts {
					w.aiActors.scripts[p.ID] = p
				}
				r := e.aiActor.resident
				r.circuit = w.fishingResidentCircuit()
				r.nextGearSupply = now.Add(time.Hour)
				e.inv = &inventory{}
				w.addItem(e.inv, w.newItem(g.Items[2414]))
				for j := 0; j < tc.meat; j++ {
					e.inv[data.EquipSlots+1+j] = w.newItem(g.Items[1612])
				}
				protected := 0
				// The ordinary padding item expires at logout. Use permanent
				// marked rewards for cold-load checks.
				padding := 2507
				if tc.name == "reload" || tc.name == "reload-village" || strings.HasSuffix(tc.name, "-reload") || tc.name == "freight-permanent" {
					padding = 2414
					if g.Items[padding].DropAtLogout {
						t.Error("temporary reward in reload fixture")
						return
					}
				}
				if tc.space > 0 {
					for j := data.EquipSlots; j < data.ItemSlots-tc.space; j++ {
						if e.inv[j] == nil {
							item := w.newItem(g.Items[padding])
							item.QuestReward = true
							e.inv[j] = item
							protected++
						}
					}
					if w.freeBagSlots(e) != tc.space {
						t.Error("bag setup")
						return
					}
				}
				e.setEventNow(2)
				e.setEventDone(4)
				e.char.Hometown = 1
				e.char.Level, e.char.Gold, e.noenemy = 125, tc.cash, 1
				e.char.HP, e.char.MP = w.maxHPMP(e)
				if hunt {
					growHeroHunter(t, w, e)
					e.char.HP, e.char.MP = w.maxHPMP(e)
				} else if roster == "" {
					roster = e.pets.String()
				} else {
					e.pets = parsePets(roster)
				}
				pet := w.petAt(e, e.pets.Battle)
				pet.Level, pet.VariableAI = 125, 10000
				pet.HP = w.petMaxHP(pet)
				offer := w.residentFeatherOffer(e, e.floor, "feather:1000", maxGold(e.char.Trans))
				if offer.shop == nil {
					t.Error("no shop")
					return
				}
				goal := residentCounter(offer.shop)
				path := w.aiResidentPath(e, goal)
				x, y := e.x, e.y
				for _, dir := range path[:max(0, len(path)-6)] {
					x += MOVE[dir][0]
					y += MOVE[dir][1]
				}
				w.placeOnFloor(e, fishingVillage, x, y, 0)
				w.aiActors.activeScriptTrials = 5
				w.observeResidentWorkLedger(e)
				entry := residentBid{Goal: "quest", Quest: plan.ID, Script: residentHeroIslandEntryScript.ID}

				q, ok := w.residentQuestTravelQuote(e, plan)
				gap := 0
				if q.goldGap != nil {
					gap = q.goldGap.Need - q.goldGap.Have
				}
				if q.cost != 7500 || gap != 8124-tc.cash || ok != (gap == 0) {
					t.Errorf("unexpected quote cost=%d gap=%d ok=%v", q.cost, gap, ok)
					return
				}

				if tc.name == "reward" {
					e.inv[data.EquipSlots+1].QuestReward = true
				}
				if tc.name == "full" {
					w.aiActors.activeScriptTrials = 6
				}
				w.setResidentIntentRanking(e, entry.Goal, "hero", &[13]residentBid{entry}, nil)
				w.runResidentScoredAction(e, entry)
				w.observeResidentWorkLedger(e)
				b := w.residentFareBlock(e)
				if b == nil || b.earnQuest != plan.ID || b.Filler == nil {
					t.Error("missing bound fare")
					return
				}
				if tc.name == "short" || tc.name == "reward" || tc.name == "full" {
					if b.Filler.Bid.fareSale || r.gateBatch != nil || e.char.Gold != tc.cash {
						t.Error("ineligible sale")
					}
					return
				}
				opening := tc.cash
				var deadline time.Time
				if mode, freight := strings.CutPrefix(tc.name, "freight-"); freight {
					deadline = b.earnStartUntil
					if !heroFreightReturn(t, w, e, now, b, mode) {
						return
					}
					if hunt {
						if !r.gateBatch.makeRoom || w.freeBagSlots(e) != 1 || e.char.Gold != 8083 {
							t.Error("expected a one-slot sale on backhaul")
							return
						}
						switch scenario {
						case "funded", "no-drop", "before", "expiry", "late":
							checkHeroHunt(t, w, e, now, deadline, scenario, pet, protected)
							return
						}
					}
					opening += 144
					gap -= 144
				} else if !b.Filler.Bid.fareSale || r.gateBatch == nil {
					t.Errorf("unexpected filler=%s selected=%s gate=%t available=%t stock=%t hold=%t", b.Filler.Bid.Goal, r.intent.Goal, r.gateFare != nil, w.heroFareSaleSafe(e), w.wholeRationsCover(e, 8124), r.workLedger.find(residentTierShort, b.Key) != nil)
					return
				}
				if tc.name == "reload-village" {
					checkHeroSaleReload(t, w, e, plan)
					return
				}
				interrupted := false
				clinic := 0
				income, spent, paid, landed, accepted := 0, 0, 0, 0, false
				for sec := 1; sec <= 600; sec++ {
					*now = now.Add(time.Second)
					e.stepTokens = 2
					before, floor := e.char.Gold, e.floor
					fee := r.nativeRouteFees[heroEntryFareKey]
					w.stepAIActors(*now, true, false, false)
					diff := e.char.Gold - before
					if diff > 0 {
						if e.floor != r.circuit.marketFloor || diff != 10 {
							t.Error("unexpected receipt")
							return
						}
						income += diff
					} else if diff < 0 {
						spent -= diff
						if diff == -7500 && r.nativeRouteFees[heroEntryFareKey].After(fee) {
							paid++
						}
					}
					if floor == 1000 && e.floor == 500 {
						landed++
					}
					stats := w.aiActors.workLedgerStats
					if opening+income-clinic < 8124 && (stats.ResumeQueued != 0 || spent != 0) {
						t.Error("premature handoff")
						return
					}
					if income == 10 && !interrupted {
						switch strings.TrimPrefix(strings.TrimPrefix(tc.name, "freight-"), "hunt-") {
						case "injured":
							e.char.HP = 1
							interrupted = true
						case "loss":
							for _, n := range w.floors[r.circuit.clinicFloor] {
								if n.npc != nil && n.npc.Function == "WindowHealer" {
									e.char.HP = 1
									w.healerReply(e, n, healHP, BtnYes, "")
									break
								}
							}
							if e.char.Gold >= opening {
								t.Error("missing debit")
								return
							}
							if w.gateSaleDue(e) {
								t.Error("insufficient remaining proceeds")
								return
							}
							interrupted = true
							clinic = opening + income - e.char.Gold
						case "slot-lost":
							w.aiActors.activeScriptTrials = 6
							interrupted = true
						case "cancel":
							r.earnGoal = nil
							interrupted = true
						case "reassign":
							r.intent = residentIntent{Goal: "train", Until: now.Add(time.Minute)}
							interrupted = true
						case "expired":
							*now = r.gateForageUntil
							interrupted = true
						case "reload":
							checkHeroSaleReload(t, w, e, plan)
							return
						}
					}
					if interrupted && e.floor == fishingVillage {
						break
					}
					if e.eventNow(63) || e.eventDone(63) {
						accepted = true
						break
					}
				}
				stats := w.aiActors.workLedgerStats
				stock := w.countItem(e, 1612)
				t.Logf("RESULT %s income=%d spent=%d clinic=%d cash=%d stock=%d paid=%d landed=%d queued=%d applied=%d resumed=%d accepted=%t", tc.name, income, spent, clinic, e.char.Gold, stock, paid, landed, stats.ResumeQueued, stats.ResumeApplied, stats.Resumed, accepted)
				original := false
				for _, p := range e.pets.Pets {
					if p == pet {
						original = true
					}
				}
				rewards := 0
				for _, item := range e.inv {
					if item != nil && item.ID == padding && item.QuestReward {
						rewards++
					}
				}

				if !original || !w.hasItem(e, 2414) || rewards != protected || stock < 4 || stock*10+income != tc.meat*10 || e.char.Gold != opening+income-spent-clinic {
					t.Error("asset drift")
				}
				if interrupted {
					if e.floor != fishingVillage || r.gateFare != nil || income != 10 || spent != 0 || paid != 0 || stats.ResumeQueued != 0 || r.gateBatch != nil || r.workLedger.Resume != nil {
						t.Error("interrupted trip continued")
					}
					if b := r.workLedger.block("script:" + entry.Script); b != nil {
						if now.Before(b.RetryAfter) {
							*now = b.RetryAfter
						}
						w.observeResidentWorkLedger(e)
						if b := r.workLedger.block("script:" + entry.Script); b != nil && !b.earnStartUntil.IsZero() {
							t.Error("late funding still armed")
						}
					}
					return
				}
				if !deadline.IsZero() && !now.Before(deadline) {
					t.Error("late rescue")
				}
				if !accepted || income != 10*((gap+9)/10) || paid != 1 || spent != 7500 || e.char.Gold < 624 || landed != 1 || stats.ResumeQueued != 1 || stats.ResumeApplied != 1 || stats.Resumed != 1 {
					t.Error("expected one funded handoff, flight and rescue acceptance")
				}
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}

func checkHeroSaleReload(t *testing.T, old *World, before *entity, plan activities.Plan) {
	t.Helper()
	bag, gold, pet := before.inv.String(), before.char.Gold, old.petAt(before, before.pets.Battle)
	now := old.now()
	inShop := before.floor == before.aiActor.resident.circuit.marketFloor
	snap := old.aiActorSnapshot(before, before.char)
	if snap.Intent != nil {
		t.Error("would restore a market order")
		return
	}
	old.removeAIActor(before.aiActor)
	if !old.Flush(8 * time.Second) {
		t.Error("resident save did not finish")
		return
	}
	w := New(old.game, old.db, old.log, 1)
	defer func() {
		if !w.Flush(8 * time.Second) {
			t.Error("reload save queue")
		}
		close(w.saves)
	}()
	w.now = func() time.Time { return now }
	w.UseAIDialogue(t.Context())
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Error(err)
		return
	}
	w.EnableAIResidentExpeditions()
	w.RecordAIHistory = true
	w.Rules.EncounterRate, w.Rules.DropRate = old.Rules.EncounterRate, old.Rules.DropRate
	w.rnd = old.rnd
	w.aiActors.workLedger = residentLedgerOn
	p := old.aiActors.activityScripts[plan.ID]
	w.aiActors.activityScripts = map[string]*activities.Script{plan.ID: p}
	w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
	a := w.aiActors.profiles[aiCompanionProfiles]
	w.startAIResident(a)
	e, r := a.entity, a.resident

	if e == nil || r.workLedger == nil {
		t.Error("resident or ledger missing")
		return
	}
	if e.inv.String() != bag || e.char.Gold != gold {
		t.Errorf("reload inventory=%t cashDelta=%d", e.inv.String() == bag, e.char.Gold-gold)
		return
	}
	if r.gateBatch != nil || r.gateFare != nil || r.workLedger.Resume != nil || r.intent.Goal != "" || r.heroSaleExit != inShop {
		t.Errorf("invalid reload order=%s resume=%t exit=%t", r.intent.Goal, r.workLedger.Resume != nil, r.heroSaleExit)
		return
	}
	current := w.petAt(e, e.pets.Battle)
	if current == nil || current.EnemyID != pet.EnemyID || current.TempNo != pet.TempNo || current.Owner != pet.Owner {
		t.Error("pet changed")
	}
	for step := 0; step < 120 && e.floor == r.circuit.marketFloor; step++ {
		now = now.Add(time.Second)
		e.stepTokens = 2
		w.stepAIResident(e)
		w.observeResidentWorkLedger(e)
	}
	if e.floor != fishingVillage || e.inv.String() != bag || e.char.Gold != gold || r.heroSaleExit {
		t.Errorf("unexpected exit village=%t inventory=%t cashDelta=%d", e.floor == fishingVillage, e.inv.String() == bag, e.char.Gold-gold)
		return
	}
	now = now.Add(residentBlockFillerGap)
	w.observeResidentWorkLedger(e)
	if r.workLedger.Resume != nil || r.intent.Goal == "market" || e.char.Gold != gold || w.residentFareBlock(e) != nil {
		t.Error("replayed sale or inherited fare")
	}
}

// Exercise both real loads through the closed depot window. The settlement
// must leave exactly the observed gap before any native market receipt.
func heroFreightReturn(t *testing.T, w *World, e *entity, now *time.Time, b *residentWorkBlock, mode string) bool {
	t.Helper()
	r := e.aiActor.resident
	until := b.earnStartUntil
	if b.Filler.Bid.Goal != "freight" {
		t.Error("expected freight first")
		return false
	}
	changes := []int{-8, 80, -8, 80}
	start, stock := e.char.Gold, w.countItem(e, 1612)
	step := func() {
		*now = now.Add(time.Second)
		e.stepTokens = 2
		if mode != "hurt" || len(changes) != 0 {
			w.stepAIActors(*now, true, false, false)
			return
		}
		// Recovery may begin inside the depot. Match each consumed
		// ration to an HP gain on that step, without a sale or debit.
		hp, meat := e.char.HP, w.countItem(e, 1612)
		w.stepAIActors(*now, true, false, false)
		used := meat - w.countItem(e, 1612)
		if used < 0 || used > 1 || (used == 1) != (e.char.HP > hp) || r.gateBatch != nil || r.workLedger.Resume != nil || e.char.Gold != start+144 {
			t.Errorf("unexpected care step hpDelta=%d used=%d", e.char.HP-hp, used)
		}
	}
	for now.Before(until) {
		before := e.char.Gold
		step()
		if delta := e.char.Gold - before; delta != 0 {
			if len(changes) == 0 || changes[0] != delta {
				t.Errorf("unexpected freight delta %d", delta)
				return false
			}
			changes = changes[1:]
			if len(changes) == 0 {
				if mode == "other" {
					r.intent = residentIntent{Goal: "freight", Ranking: &[13]residentBid{{Goal: "freight"}}, Until: now.Add(time.Minute)}
				}
				if mode == "hurt" {
					e.char.HP = 1
				}
			}
		}
		if len(changes) > 0 || e.floor != fishingVillage {
			continue
		}
		if residentHasFreight(e) || e.char.Gold != start+144 {
			t.Error("unsettled cargo")
			return false
		}
		if mode == "short" || mode == "hurt" || mode == "exact" || mode == "other" {
			if r.gateBatch != nil || (mode != "exact" && r.workLedger.Resume != nil) {
				t.Error("unexpected freight sale or resume")
			}
			if mode == "hurt" {
				hp, _ := w.maxHPMP(e)
				for sec := 0; sec < 180 && e.char.HP*2 < hp; sec++ {
					step()
				}
				eaten := stock - w.countItem(e, 1612)
				if e.char.HP*2 < hp || eaten != 3 || stock-eaten < residentMeatReserve || e.char.Gold != start+144 {
					t.Errorf("recovery hp=%d max=%d eaten=%d cost=%d", e.char.HP, hp, eaten, start+144-e.char.Gold)
				} else {
					t.Logf("recovery hp=%d max=%d eaten=%d cost=0", e.char.HP, hp, eaten)
				}
			}
			return mode == "exact"
		}
		if r.gateBatch == nil || !residentSelectedBid(r.intent).fareSale || r.gateForageUntil.After(until) {
			t.Errorf("missing sale on depot exit goal=%s safe=%t block=%t", r.intent.Goal, w.heroFareSaleSafe(e), w.residentFareBlock(e) != nil)
			return false
		}
		return true
	}
	t.Error("missed freight return")
	return false
}

// Use the ordinary level grants and a reproducible starter. StarterPetBag
// normally rolls separately from the world's random source.
func growHeroHunter(t *testing.T, w *World, e *entity) {
	t.Helper()
	for level := 2; level <= 125; level++ {
		e.char.Level = level
		e.char.Points += w.Rules.LevelUpPoints
		w.distributeResidentPoints(e, w.Rules.LevelUpPoints, level)
	}
	source := w.petAt(e, e.pets.Battle)
	d := w.game.Battle
	spec := battle.EnemySpec{Enemy: d.Enemies[source.EnemyID], Temp: d.Temps[source.TempNo], Level: 1}
	k := 0
	for j := 1; j <= 4096; j++ {
		p := petFromFighter(battle.NewEnemy(spec, battle.EnemySlot(0), d.Skills, rand.New(rand.NewPCG(uint64(j), 2178))), source.Owner)
		if w.petMaxHP(p) != 31 {
			continue
		}
		k++
		if k < 2 {
			continue
		}
		t.Logf("starter roll=%d", j)
		old := w.rnd
		w.rnd = rand.New(rand.NewPCG(2178, 125))
		for p.Level < 125 {
			w.petLevelUp(p)
			p.Level++
		}
		w.rnd = old
		e.pets.Pets[e.pets.Battle] = p
		return
	}
	t.Error("starter not found")
}

// Only the boundary probes add cash. The funded case must earn the
// shortfall, resume the original request once and reach the rescue event.
func checkHeroHunt(t *testing.T, w *World, e *entity, now *time.Time, deadline time.Time, scenario string, pet *Pet, protected int) {
	t.Helper()
	r := e.aiActor.resident
	seed := uint64(2)
	if scenario == "funded" {
		seed = 1
	}
	w.rnd = rand.New(rand.NewPCG(seed, 99))
	e.noenemy, w.Rules.EncounterRate = 0, 1
	var limit time.Time
	var income, paid, used, landed, fights int
	var foraged, entered, accepted bool
	end := deadline
	if scenario == "funded" {
		end = deadline.Add(10 * time.Minute)
	}
	for now.Before(end) {
		*now = now.Add(time.Second)
		e.stepTokens = 2
		gold, floor, fighting := e.char.Gold, e.floor, e.fight != nil
		ticket := w.residentQuestFeatherCount(e, "feather:1000")
		fee := r.nativeRouteFees[heroEntryFareKey]
		w.stepAIActors(*now, true, false, false)
		if floor == r.circuit.marketFloor && e.floor == fishingVillage && limit.IsZero() {
			limit = r.gateForageUntil
			if income != 10 || w.freeBagSlots(e) != 2 || w.countItem(e, 1612) != 7 || r.gateFare == nil || limit.After(deadline) || !limit.Equal(now.Add(residentForagePartialWait)) {
				t.Error("missing one-ration handoff")
				return
			}
		}
		if paid == 0 {
			foraged = foraged || residentActivityOf(e) == activityForage
			if !entered && floor == fishingVillage && e.floor == fishingOutskirts {
				if income != 10 || w.freeBagSlots(e) != 2 {
					t.Error("wrong field load")
					return
				}
				entered = true
			}
			if entered && !fighting && e.fight != nil {
				fights++
			}
		}
		delta := e.char.Gold - gold
		if delta > 0 {
			if e.floor != r.circuit.marketFloor || w.countItem(e, 1612) < residentMeatReserve {
				t.Error("non-market income or rations sold")
				return
			}
			income += delta
		}
		if delta < 0 {
			if delta != -7500 || !now.Before(deadline) || !r.nativeRouteFees[heroEntryFareKey].After(fee) || w.residentQuestFeatherCount(e, "feather:1000") != ticket+1 || e.char.Gold < 624 {
				t.Error("unexpected charge")
				return
			}
			paid++
		}
		if floor != 1000 && e.floor == 1000 && ticket == w.residentQuestFeatherCount(e, "feather:1000")+1 {
			used++
		}
		if floor == 1000 && e.floor == 500 {
			landed++
		}
		if e.eventNow(63) || e.eventDone(63) {
			accepted = true
			break
		}
		if scenario != "funded" && now.Equal(limit) && (r.gateFare != nil || w.residentFareBlock(e) == nil || !now.Before(deadline)) {
			t.Error("hunt and savings expired together")
			return
		}
		if scenario != "funded" && now.Equal(deadline.Add(-time.Second)) {
			break
		}
	}
	rewards := 0
	for _, item := range e.inv {
		if item != nil && item.QuestReward && item.ID == 2507 {
			rewards++
		}
	}
	if rewards != protected || !w.hasItem(e, 2414) || w.petAt(e, e.pets.Battle) != pet || e.char.Gold != 8083+income-7500*paid || limit.IsZero() || !foraged || !entered || fights == 0 {
		t.Error("asset drift or missing hunt")
		return
	}
	stats := w.aiActors.workLedgerStats
	t.Logf("market=%d fights=%d paid=%d rescue=%t balance=%d", income, fights, paid, accepted, e.char.Gold)
	if scenario == "funded" {
		if !accepted || paid != 1 || used != 1 || landed != 1 || stats.ResumeQueued != 1 || stats.ResumeApplied != 1 || stats.Resumed != 1 {
			t.Error("expected one funded rescue")
		}
		return
	}
	if !now.After(limit) || income != 10 || w.countItem(e, 1612) != 7 || paid != 0 || used != 0 || landed != 0 || stats.ResumeQueued != 0 || accepted || e.char.Gold != 8093 {
		t.Error("no-drop hunt incorrectly funded")
		return
	}
	switch scenario {
	case "no-drop":
		return
	case "expiry":
		*now = deadline
	case "late":
		*now = deadline.Add(time.Second)
	}
	e.char.Gold += 31
	w.observeResidentWorkLedger(e)
	res := r.workLedger.Resume
	if scenario == "before" {
		if res == nil || res.Bid.Quest != "hero-island-entry" || w.aiActors.workLedgerStats.ResumeQueued != 1 {
			t.Error("lost timely credit")
		}
	} else if res != nil || w.aiActors.workLedgerStats.ResumeQueued != 0 || r.intent.heroGate || r.intent.heroFeather != nil || e.char.Gold != 8124 {
		t.Error("late credit restored the trip")
	}
}
