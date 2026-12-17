package world

import (
	"log/slog"
	"maps"
	"math/rand/v2"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestCedarDeparture(t *testing.T) {
	for _, at := range [][4]int{{2000, 62, 58, 1}, {2000, 62, 58, 2}, {2000, 62, 58}, {7407, 25, 6}, {7119, 19, 9}, {7119, 19, 9, 3}, {7119, 19, 9, 4}, {7203, 8, 12}, {7305, 20, 10}} {
		t.Run(strconv.Itoa(at[0])+[]string{"", "-rite", "-meng", "-dragon", "-dragon-train"}[at[3]], func(t *testing.T) {
			g := testWorldGame(t)
			db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "departure.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			line := 1
			if at[3] == 3 {
				line = 5
			} // Same template, naturally task-oriented disposition.
			load := func() *World {
				w := New(g, db, slog.Default(), 1)
				t.Cleanup(func() { w.Flush(8 * time.Second); close(w.saves) })
				if err := w.LoadAIActors(t.Context(), line, 1); err != nil {
					t.Fatal(err)
				}
				w.EnableAIResidentExpeditions()
				gemLibrary(t, w)
				return w
			}
			w := load()
			e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], at[0], at[1], at[2])
			e.char.Level, e.char.Gold, e.char.Charm = 125, 50000, 100
			e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 350, 200, 200, 250
			for _, i := range []int{1948, 1944, 1950} {
				it := w.newItem(w.game.Items[i])
				slot := data.EquipSlot(w.game.Items[i].Type)
				if err := w.canEquip(e, it, slot); err != nil {
					t.Error(err)
					return
				}
				e.inv[slot] = it
			}
			e.char.HP, e.char.MP = w.maxHPMP(e)
			pet := petFromFighter(enemyFighter(w, w.game.Battle.Enemies[307], 125, battle.EnemySlot(0)), e.char.ID)
			pet.Skills[0], pet.VariableAI, pet.HP = 626, 10000, w.petMaxHP(pet)
			if at[3] == 3 {
				// Start this long trip with room for the Goaya reward and two
				// free slots for the eventual tiger capture.
				for i := 1; i < len(e.pets.Pets); i++ {
					if p := e.pets.Pets[i]; p != nil {
						e.pets.Pool = append(e.pets.Pool, p)
						e.pets.Pets[i] = nil
					}
				}
				e.pets.Ride = -1
			}
			e.pets.Pets[0], e.pets.Battle = pet, 0
			w.petsChanged(e)

			w.Rules.EncounterRate = 1
			dragon := at[3] >= 3
			if dragon {
				for range 6 {
					w.addItem(e.inv, w.newItem(g.Items[1507]))
				}
			}
			mixed := at[0] == 7407
			if mixed {
				for _, id := range []int{13051, 13043} {
					w.addItem(e.inv, w.newItem(g.Items[id]))
				}
			}
			e.char.Pool = poolString([]*Item{w.newItem(g.Items[13066]), w.newItem(g.Items[13071])})
			if w.planCedarDeparture(e).value > 0 {
				t.Error("missing Jaja")
			}
			e.char.Pool = poolString([]*Item{w.newItem(g.Items[13066]), w.newItem(g.Items[13071]), w.newItem(g.Items[13063])})
			karuta := at[3] == 3
			if karuta {
				// Established traveller with the rite and village errands already done.
				for _, event := range []int{4, 9, 10, 11, 12, 13, 14, 15, 16} {
					e.setEventDone(event)
				}
				e.char.Pool = poolString(append(parsePool(e.char.Pool), w.newItem(g.Items[13064])))
			}
			if at[0] == 2000 && at[3] != 1 {
				e.setEventDone(4) // The unfinished rite takes precedence in the fishing village.
			}
			if at[0] == 2000 && at[3] == 0 {
				for _, id := range []int{9, 10, 11, 12} {
					e.setEventDone(id)
				}
			}
			if w.planCedarDeparture(e).value <= 0 {
				t.Fatal("no departure candidate")
			}
			if at[3] == 1 || at[3] == 2 {
				before := e.char.Pool
				w.stepAIResident(e)
				if e.char.Pool != before || residentSelectedBid(e.aiActor.resident.intent).Quest == cedarDeparture {
					t.Error("overrode earlier work")
				}
				if at[3] == 2 && residentSelectedBid(e.aiActor.resident.intent).Quest != mengID {
					t.Errorf("expected Meng, got %s", e.aiActor.goal)
				}
				if at[3] == 1 && (!strings.HasPrefix(e.aiActor.goal, "成人礼 · ") || e.x == at[1] && e.y == at[2]) {
					t.Errorf("expected rite, got %s", e.aiActor.goal)
				}
				return
			}
			floor := e.floor
			if floor == 2000 {
				floor = 2009
			}
			entities := w.floors[floor]
			w.floors[floor] = nil
			if w.planCedarDeparture(e).value > 0 {
				t.Error("no counter")
			}
			w.floors[floor] = entities
			bag := *e.inv
			for _, cargo := range []int{2402, 2405} {
				before := e.char.Pool
				w.addItem(e.inv, w.newItem(g.Items[cargo]))
				if !residentHasFreight(e) || w.stepCedarDeparture(e) || e.char.Pool != before || e.floor != at[0] {
					t.Fatal("freight should prevent withdrawal")
				}
				for _, id := range []int{13071, 13063} {
					w.addItem(e.inv, w.newItem(g.Items[id]))
				}
				if w.canPlanCedar(e) || w.stepCedarDeparture(e) || e.floor != at[0] || !w.hasItem(e, 13071) || !w.hasItem(e, 13063) {
					t.Fatal("freight should prevent flight")
				}
				*e.inv = bag
			}
			for i := data.EquipSlots; i < data.ItemSlots; i++ {
				e.inv[i] = w.newItem(g.Items[1507])
			}
			if w.planCedarDeparture(e).value > 0 {
				t.Error("full bag")
			}
			*e.inv = bag
			e.char.Gold = maxGold(e.char.Trans) - cedarPay
			if w.planCedarDeparture(e).value > 0 {
				t.Error("no room for payment")
			}
			e.char.Gold = 50000
			now := w.now()
			w.now = func() time.Time { return now }
			selected := false
			stocked := false
			reloaded := false
			for range 200 {
				now = now.Add(time.Second)
				e.aiActor.nextStep, e.aiActor.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
				e.stepTokens = StepBurst
				w.stepAIResident(e)
				b := residentSelectedBid(e.aiActor.resident.intent)
				selected = selected || b.Quest == cedarDeparture
				if b.Quest == cedarDeparture && e.floor == 3300 && !mixed {
					checkSouthFareGuards(t, w, e)
				}
				if !reloaded && w.hasItem(e, 13071) && !w.hasItem(e, 13063) {
					if !w.Flush(8 * time.Second) {
						t.Fatal("save")
					}
					w = load()
					w.now = func() time.Time { return now }
					p := w.aiActors.profiles[aiCompanionProfiles]
					w.startAIResident(p)
					e = p.entity
					if e == nil || w.countItem(e, 13071) != 1 || len(parsePool(e.char.Pool)) != 2+boolInt(karuta) {
						t.Fatal("ticket reload")
					}
					reloaded = true
					continue
				}
				if e.floor == 3300 && w.countItem(e, 13071) == 2 && !stocked {
					if b.Quest != southTickets || e.char.Gold != 46000 || !w.Flush(8*time.Second) {
						t.Fatal("ticket purchase")
					}
					w = load()
					w.now = func() time.Time { return now }
					p := w.aiActors.profiles[aiCompanionProfiles]
					w.startAIResident(p)
					e = p.entity
					if e == nil || w.countItem(e, 13071) != 2 || e.char.Gold != 46000 || w.stepSouthTickets(e) {
						t.Fatal("repeat purchase")
					}
					stocked = true
					continue
				}
				if b.Quest == "forestry-permit" && e.floor == 3300 && e.aiActor.resident.script != nil {
					if !selected || !reloaded {
						t.Error("missing departure decision")
					}
					pool := parsePool(e.char.Pool)
					if stocked == mixed || len(pool) != 1+boolInt(karuta) || pool[0].ID != 13066 || w.countItem(e, 13071) != 2*boolInt(stocked) || w.countItem(e, 13063) != 1 || e.char.Gold != 50000-4000*boolInt(stocked) {
						t.Errorf("ticket accounting gold %d stocked %v pos %d,%d", e.char.Gold, stocked, e.x, e.y)
					}
					now = advancePermit(t, w, e, w.now())
					if !e.eventDone(18) || !w.hasItem(e, 2478) || w.hasItem(e, 13063) || e.floor != 3000 {
						t.Fatalf("no permit at %d %v", e.floor, residentScriptItemCounts(e))
					}
					if mixed && (!w.hasItem(e, 13051) || !w.hasItem(e, 13043)) {
						t.Error("spent group ticket")
					}
					now = now.Add(time.Minute)
					if cedarStart(t, w, e) {
						runGemTest(t, w, e, 0)
						if !stocked {
							cedarEnd(t, w, e)
						} else {
							if e.floor != 3000 || w.countItem(e, 2481) != 1 || !w.hasItem(e, 2484) || w.hasItem(e, 2468) || e.char.Gold != 66000 || w.hasItem(e, 2478) || w.countItem(e, 13071) != 2 {
								t.Error("settlement")
							}
							now = e.lastStep.Add(time.Minute)
							w.maintainAIActorMount(e)
							w.improveResidentBattlePet(e)
							if dragon {
								checkJajaGuards(t, w, e)
								for range 60 {
									now = now.Add(time.Second)
									e.stepTokens = StepBurst
									w.chooseResidentIntent(e)
									bid := residentSelectedBid(e.aiActor.resident.intent)
									if bid.Quest != jajaReturnTicket || !w.runResidentScoredAction(e, bid) {
										t.Fatalf("return ticket %d,%d choice %s %s hp %d doses %d, bag %v", e.x, e.y, bid.Quest, bid.Reason, e.char.HP, w.gemDoses(e), residentScriptItemCounts(e))
									}
									if w.hasItem(e, 13063) {
										break
									}
								}
								if !w.Flush(8 * time.Second) {
									t.Fatal("save")
								}
								w = load()
								w.now = func() time.Time { return now }
								p := w.aiActors.profiles[aiCompanionProfiles]
								w.startAIResident(p)
								e = p.entity
								if e == nil || w.countItem(e, 13063) != 1 || e.char.Gold != 64000 || w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: jajaReturnTicket}) {
									t.Fatal("Jaja reload")
								}
								now = now.Add(time.Minute)
							}
							w.chooseResidentIntent(e)
							bid := residentSelectedBid(e.aiActor.resident.intent)
							if bid.Quest != foobaPlan || !w.runResidentScoredAction(e, bid) {
								p, _ := playerAssistPlan(playerQuestPrefix + foobaPlan)
								step, _ := w.residentActivityStep(e, p)
								state := w.residentDecisionState(e)
								t.Fatalf("next %s hp %d pet %d/%d blocked %s score %+v", bid.Quest, state.HP, state.PetLevel, state.PetHP, step.Blocked, w.residentQuestOpportunity(e, p, step, state))
							}
							replayFoobaTrip(t, w, e, 0, 3000, nil, &now, func(f func()) { f() })
							now = now.Add(4 * time.Minute)
							runFoobaFather(t, w, e, &now)
							if e.floor != 3305 || !w.hasItem(e, 1264) || w.hasItem(e, 2449) || w.hasItem(e, 13071) || e.char.Gold != 66000-2000*boolInt(dragon) {
								t.Fatal("father settlement")
							}
							if dragon {
								southDragonHaro(t, w, e, &now, at[3] == 3)
								if karuta {
									southKaruta(t, w, e, &now, load)
								}
							}
						}
					}
					return
				}
			}
			b := residentSelectedBid(e.aiActor.resident.intent)
			t.Errorf("stuck %d %d,%d %s %s %s %.2f", e.floor, e.x, e.y, b.Goal, b.Quest, e.aiActor.goal, w.planCedarDeparture(e).value)
		})
	}
}

// Revalidate the offer just before committing personal funds.
func checkSouthFareGuards(t *testing.T, w *World, e *entity) {
	t.Helper()
	quote := func() residentSupplyPurchase {
		offer, _ := w.southTicketOffer(e, w.residentDecisionState(e))
		return offer
	}
	offer := quote()
	if offer.shop == nil || offer.count != 2 {
		t.Fatal("missing two-ticket offer")
	}
	gold, pool, bag := e.char.Gold, e.char.Pool, *e.inv
	e.char.Gold = w.residentProtectedGold(e) + 3999
	if quote().shop != nil {
		t.Error("spent reserve")
	}
	e.char.Gold = gold
	e.char.Pool = poolString([]*Item{w.newItem(w.game.Items[13071])})
	if quote().shop != nil {
		t.Error("ignored stored return ticket")
	}
	e.char.Pool = pool
	delete(w.floors[e.floor], offer.shop.id)
	if quote().shop != nil {
		t.Error("closed shop")
	}
	w.floors[e.floor][offer.shop.id] = offer.shop
	for _, id := range []int{18554, 1264, 2405, 2449} {
		w.addItem(e.inv, w.newItem(w.game.Items[id]))
		if quote().shop != nil {
			t.Errorf("ignored conflict %d", id)
		}
		*e.inv = bag
	}
	w.addItem(e.inv, w.newItem(w.game.Items[13071]))
	if quote().count != 1 {
		t.Error("missing single top-up")
	}
	*e.inv = bag
}

func southDragonHaro(t *testing.T, w *World, e *entity, now *time.Time, herb bool) {
	t.Helper()
	*now = now.Add(5 * time.Minute)
	w.chooseResidentIntent(e)
	bid := residentSelectedBid(e.aiActor.resident.intent)
	reward := dragonChoice(bid.Quest)
	if reward == nil || !w.runResidentScoredAction(e, bid) {
		t.Fatalf("dragon %s %s hp %d doses %d bag %v", bid.Quest, bid.Reason, e.char.HP, w.gemDoses(e), residentScriptItemCounts(e))
	}
	runGemTest(t, w, e, 0)
	dragonSettlement(t, w, e, reward, 64000)
	*now = e.lastStep.Add(time.Minute)
	w.chooseResidentIntent(e)
	bid = residentSelectedBid(e.aiActor.resident.intent)
	if bid.Quest != dragonReturnID || !w.runResidentScoredAction(e, bid) {
		t.Fatalf("return %s", bid.Quest)
	}
	*now = now.Add(time.Second)
	w.advanceAssistTask(e, e.assistTask)
	w.stepResidentSharedAssist(e)
	if e.floor != 3000 || e.x != 94 || e.y != 97 || w.hasItem(e, 13063) {
		t.Fatal("Jaja landing")
	}
	if !herb {
		if _, v := w.residentHaro(e); v <= 0 {
			t.Error("herb unavailable")
		}
		w.chooseResidentIntent(e)
		if b := residentSelectedBid(e.aiActor.resident.intent); b.Goal != "train" || e.char.Gold != 64000 || w.hasItem(e, 13069) {
			t.Errorf("training alternative %s %s", b.Goal, b.Quest)
		}
		return
	}
	for range 10 {
		*now = now.Add(time.Second)
		e.stepTokens = 2
		w.maintainAIActorMount(e)
		w.improveResidentBattlePet(e)
		w.stepAIResident(e)
		if e.assistTask != nil {
			break
		}
	}
	if e.assistTask == nil || e.assistTask.start.ID != haroID {
		t.Fatalf("herb %s %s", e.aiActor.goal, residentSelectedBid(e.aiActor.resident.intent).Quest)
	}
	runGemTest(t, w, e, 0)
	dragonSettlement(t, w, e, reward, 62000)
	if !e.eventDone(1) || !w.hasItem(e, 2427) || w.hasItem(e, 2401) || w.hasItem(e, 13069) {
		t.Fatal("herb settlement")
	}
}

func checkJajaGuards(t *testing.T, w *World, e *entity) {
	t.Helper()
	quote := func() residentSupplyPurchase {
		offer, _ := w.jajaReturnOffer(e, w.residentDecisionState(e))
		return offer
	}
	offer := quote()
	if offer.shop == nil || offer.count != 1 {
		t.Fatal("no Jaja quote")
	}
	checkSouthCounter(t, w, e, offer.shop)
	gold, pool, bag := e.char.Gold, e.char.Pool, *e.inv
	e.char.Gold = w.residentProtectedGold(e) + 1999
	if quote().shop != nil {
		t.Error("spent reserve")
	}
	e.char.Gold = gold
	e.char.Pool = poolString([]*Item{w.newItem(w.game.Items[13063])})
	if quote().shop != nil {
		t.Error("ignored stored Jaja ticket")
	}
	e.char.Pool = pool
	delete(w.floors[e.floor], offer.shop.id)
	if quote().shop != nil {
		t.Error("closed Jaja shop")
	}
	w.floors[e.floor][offer.shop.id] = offer.shop
	for _, id := range []int{18554, 1264, 2405, 13063, 13066, 2478} {
		w.addItem(e.inv, w.newItem(w.game.Items[id]))
		if quote().shop != nil {
			t.Errorf("ignored conflict %d", id)
		}
		*e.inv = bag
	}
}

func southKaruta(t *testing.T, w *World, e *entity, now *time.Time, load func() *World) {
	t.Helper()
	*now = now.Add(5 * time.Minute)
	reload := func() {
		t.Helper()
		if !w.Flush(8 * time.Second) {
			t.Fatal("save")
		}
		w = load()
		w.now = func() time.Time { return *now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		w.startAIResident(p)
		e = p.entity
		if e == nil {
			t.Fatal("missing traveller")
		}
		*now = now.Add(time.Minute)
	}
	pool := e.char.Pool
	e.char.Pool = ""
	if w.stepKarutaDeparture(e) || e.floor != 3110 {
		t.Fatal("departed without a deposit")
	}
	e.char.Pool = pool
	checkKarutaDoor(t, w, e)
	w.chooseResidentIntent(e)
	if b := residentSelectedBid(e.aiActor.resident.intent); b.Quest != karutaDepartureID {
		t.Fatalf("herb exit %s %s", b.Quest, b.Reason)
	}
	drawn, landed, janDrawn := false, false, false

	for range 240 {
		*now = now.Add(time.Second)
		e.stepTokens = StepBurst
		w.stepAIResident(e)

		if !drawn && e.floor == 2009 && w.countItem(e, 13064) == 1 {
			reload()
			rest := parsePool(e.char.Pool)
			if e.floor != 2009 || w.countItem(e, 13064) != 1 || len(rest) != 1 || rest[0].ID != 13066 || e.char.Gold != 62000 {
				t.Fatal("draw reload")
			}
			checkJanPoolGuards(t, w, e)
			drawn = true
		}
		if !janDrawn && e.floor == 2009 && w.countItem(e, 13066) == 1 {
			reload()
			if e.floor != 2009 || len(parsePool(e.char.Pool)) != 0 || w.countItem(e, 13064) != 1 || w.countItem(e, 13066) != 1 || e.char.Gold != 62000 {
				t.Fatal("Jan draw reload")
			}
			janDrawn = true
		}
		if !landed && e.floor == 4000 {
			if !drawn || !janDrawn || w.hasItem(e, 13064) || e.char.Gold != 62000 {
				t.Fatal("flight")
			}
			landed = true
			checkKarutaGuards(t, w, e)
		}
		if landed && w.countItem(e, 13064) == 1 && e.char.Gold == 60000 {
			break
		}
	}
	if !landed || w.countItem(e, 13064) != 1 || e.char.Gold != 60000 {
		b := residentSelectedBid(e.aiActor.resident.intent)
		t.Fatalf("stuck %d %d,%d %s/%s %s %s", e.floor, e.x, e.y, b.Goal, b.Quest, b.Reason, e.aiActor.goal)
	}
	reload()
	if e.floor != 4000 || w.stepKarutaDeparture(e) || e.char.Gold != 60000 || w.countItem(e, 13064) != 1 {
		t.Fatal("repeat purchase")
	}
	before := e.pets.freeCount()
	w.chooseResidentIntent(e)
	b := residentSelectedBid(e.aiActor.resident.intent)
	if b.Quest != "goaya" || !w.runResidentScoredAction(e, b) {
		t.Fatalf("village %s %s", b.Quest, b.Reason)
	}
	w.Rules.EncounterRate = 0
	for range 3200 {
		*now = now.Add(3 * time.Second)
		e.stepTokens = 2
		if e.aiActor.resident.script != nil {
			w.stepResidentScript(e)
		} else if e.eventDone(6) {
			break
		} else {
			w.runResidentScoredAction(e, b)
		}
	}
	if !e.eventDone(6) || e.pets.freeCount() != before-1 || w.countItem(e, 13064) != 1 {
		t.Fatalf("goaya %d %s", e.floor, e.aiActor.goal)
	}
	*now = now.Add(4 * time.Minute)
	w.chooseResidentIntent(e)
	b = residentSelectedBid(e.aiActor.resident.intent)
	if b.Quest != goayaMailID || !w.runResidentScoredAction(e, b) {
		t.Fatalf("mail %s %s", b.Quest, b.Reason)
	}
	runGemTest(t, w, e, 0)
	checkMailReward(t, w, e)
	reload()
	checkMailReward(t, w, e)
	if e.floor != 20401 || e.pets.freeCount() != before-1 || w.countItem(e, 13064) != 1 || e.char.Gold != 60000 {
		t.Fatal("mail reload")
	}
	w.Rules.EncounterRate = 1
	w.chooseResidentIntent(e)
	b = residentSelectedBid(e.aiActor.resident.intent)
	if b.Quest != ranchID || !w.runResidentScoredAction(e, b) {
		t.Fatalf("ranch handoff %s %s", b.Quest, b.Reason)
	}
	if w.countItem(e, 13066) != 1 || len(parsePool(e.char.Pool)) != 0 {
		t.Fatal("missing Jan ticket")
	}
	runRanchPayroll(t, w, e, now, 20401, nil)
	if t.Failed() {
		return
	}
	for range 10 {
		*now = now.Add(time.Second)
		e.stepTokens = 2
		w.maintainAIActorMount(e)
		w.improveResidentBattlePet(e)
		w.stepAIResident(e)
		if e.assistTask != nil {
			break
		}
	}
	if e.assistTask == nil || e.assistTask.start.ID != janID || residentSelectedBid(e.aiActor.resident.intent).Quest != janID {
		t.Fatalf("Jan handoff %d %s", e.floor, e.aiActor.goal)
	}
	*now = janAdvance(t, w, e, 0, 0)
	janCheckTickets(t, w, e, 58450, 0)
	if t.Failed() {
		return
	}
	w.rnd = rand.New(rand.NewPCG(1283, 1))
	if e.pets.freeCount() < 2 {
		t.Fatal("insufficient room for Marlon")
	}
	runMarlonTrip(t, w, e, now, "jan", true)
	if t.Failed() {
		return
	}
	w.saveAIActor(e)
	reload()
	janCheckTickets(t, w, e, 58450, 0)
	checkSouthCarry(t, w, e, before)

}

func checkKarutaGuards(t *testing.T, w *World, e *entity) {
	t.Helper()
	gold, pool := e.char.Gold, e.char.Pool
	checkKarutaDoor(t, w, e)
	pet := w.petAt(e, e.pets.Battle)
	skill := pet.Skills[0]
	pet.Skills[0] = -1
	if w.stepKarutaDeparture(e) {
		t.Error("bought without mercy")
	}
	pet.Skills[0] = skill
	shops := w.floors[4000]
	w.floors[4000] = nil
	if w.stepKarutaDeparture(e) {
		t.Error("absent vendor")
	}
	w.floors[4000] = shops
	e.char.Gold = w.residentProtectedGold(e) + 1999
	if w.stepKarutaDeparture(e) {
		t.Error("spent reserve")
	}
	e.char.Gold = gold
	for _, id := range []int{13064, 13044} {
		e.char.Pool = poolString([]*Item{w.newItem(w.game.Items[id])})
		if w.stepKarutaDeparture(e) {
			t.Errorf("ignored deposit %d", id)
		}
	}
	e.char.Pool = pool
	if e.char.Gold != gold || w.hasItem(e, 13064) {
		t.Fatal("unapproved transaction")
	}
}

func checkKarutaDoor(t *testing.T, w *World, e *entity) {
	t.Helper()
	plan, _ := playerAssistPlan("quest:goaya")
	youth := w.residentActivityNPC(plan.Stage[0].Target)
	if youth == nil {
		t.Fatal("missing reference NPC")
	}
	delete(w.floors[20401], youth.id)
	if w.stepKarutaDeparture(e) {
		t.Fatal("accepted missing Goaya youth")
	}
	w.floors[20401][youth.id] = youth
	original := w.game
	game := *original
	game.Warps = maps.Clone(game.Warps)
	game.Warps[200] = maps.Clone(game.Warps[200])
	w.game = &game
	defer func() { w.game = original }()
	key := [2]int{98, 425}
	gate, ok := game.Warps[200][key]
	if !ok || gate.ToFloor != 20401 {
		t.Fatal("missing reference entrance")
	}
	delete(game.Warps[200], key)
	if w.stepKarutaDeparture(e) {
		t.Fatal("accepted missing entrance")
	}
	gate.Period = "1"
	game.Warps[200][key] = gate
	if w.stepKarutaDeparture(e) {
		t.Fatal("accepted restricted entrance")
	}
}

func checkJanPoolGuards(t *testing.T, w *World, e *entity) {
	t.Helper()
	wants := func() bool { return w.karutaDeparture(e, w.residentDecisionState(e)).draw.npc != nil }
	if !wants() {
		t.Fatal("no Jan pickup at the counter")
	}
	gold, pool, bag := e.char.Gold, e.char.Pool, *e.inv
	e.char.Gold = w.residentProtectedGold(e) + 2000 + janFare - 1
	if wants() {
		t.Error("used protected money for onward fare")
	}
	e.char.Gold = gold
	e.char.Pool = ""
	if wants() {
		t.Error("no Jan deposit")
	}
	one := w.newItem(w.game.Items[13066])
	stack := w.newItem(w.game.Items[13066])
	stack.Pile = 2
	e.char.Pool = poolString([]*Item{stack, one})
	if wants() {
		t.Error("would draw entire stack")
	}
	e.char.Pool = poolString([]*Item{one, stack})
	if !wants() {
		t.Error("single ticket before stack")
	}
	e.char.Pool = pool
	for _, id := range []int{13066, 13046, 2486, 2402} {
		w.addItem(e.inv, w.newItem(w.game.Items[id]))
		if wants() {
			t.Errorf("offered Jan pickup with %d", id)
		}
		*e.inv = bag
	}
	shop := w.janNPC(janShop)
	delete(w.floors[3400], shop.id)
	if wants() {
		t.Error("missing return vendor")
	}
	w.floors[3400][shop.id] = shop
	for i := w.freeBagSlots(e); i > 6; i-- {
		w.addItem(e.inv, w.newItem(w.game.Items[1206]))
	}
	if wants() {
		t.Error("no room for onward work")
	}
	*e.inv = bag
	if !wants() || e.char.Pool != pool || e.char.Gold != gold {
		t.Fatal("preview changed property")
	}
}

// A counter allows two tiles on a straight line, not a knight's move.
func checkSouthCounter(t *testing.T, w *World, e, shop *entity) {
	t.Helper()
	at := residentCounter(shop)
	x, y := e.x, e.y
	defer func() { e.x, e.y = x, y }()
	// Choose a walkable side with a one-step approach on the loaded map.
	found := false
	for _, d := range [][2]int{{1, 2}, {-1, 2}, {2, 1}, {-2, 1}, {1, -2}, {-1, -2}, {2, -1}, {-2, -1}} {
		e.x, e.y = shop.x+d[0], shop.y+d[1]
		if w.game.Tiles.Walkable(w.game.Floors[e.floor], e.x, e.y) && len(w.searchAIResidentPath(e, e.x, e.y, at, 1)) == 1 {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("no walkable side of counter")
	}
	quote := func() residentSupplyPurchase {
		offer, _ := w.jajaReturnOffer(e, w.residentDecisionState(e))
		return offer
	}
	if !w.game.Tiles.Walkable(w.game.Floors[e.floor], e.x, e.y) || w.residentScriptStartDistance(e, at) != 3 || quote().shop != shop {
		t.Fatalf("expected a one-step approach %d,%d distance %d shop %v", e.x, e.y, w.residentScriptStartDistance(e, at), quote().shop == shop)
	}
	original := w.floors[e.floor]
	w.floors[e.floor] = maps.Clone(original)
	defer func() { w.floors[e.floor] = original }()
	for i, d := range MOVE {
		id := -900000 - i
		w.floors[e.floor][id] = &entity{id: id, kind: "player", floor: e.floor, x: e.x + d[0], y: e.y + d[1]}
	}
	gold := e.char.Gold
	if w.residentScriptStartDistance(e, at) != -1 || quote().shop != nil || w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: jajaReturnTicket}) || e.char.Gold != gold || w.hasItem(e, 13063) {
		t.Fatal("offered blocked purchase")
	}
	ordinary := at
	ordinary.counter = false
	if w.residentScriptStartDistance(e, ordinary) != 2 {
		t.Error("ordinary radius")
	}
	for _, dx := range []int{0, 2} {
		e.x, e.y = shop.x+dx, shop.y+2
		if w.residentScriptStartDistance(e, at) != 2 {
			t.Error("straight counter reach")
		}
	}
}
