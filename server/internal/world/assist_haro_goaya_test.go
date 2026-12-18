package world

import (
	"log/slog"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// South Island collections 35 and 38 disagree on dropping the charm.
// Keep it through the actual flight, pet exchange and reply on one character.
func TestHaroGoaya(t *testing.T) {
	for _, kind := range []string{"player", "resident", "player-cedar", "resident-cedar", "player-fooba", "resident-fooba", "resident-marlon", "resident-dragon", "player-dragon"} {
		t.Run(kind, func(t *testing.T) {
			ai := strings.HasPrefix(kind, "resident")
			dragon := strings.HasSuffix(kind, "-dragon")
			marlon := dragon || kind == "resident-marlon"
			fare := janFare * boolInt(!marlon)
			afterJan := 50000 - fare
			fooba := marlon || strings.HasSuffix(kind, "-fooba")
			cedar := fooba || strings.HasSuffix(kind, "-cedar")
			if (ai || dragon) && os.Getenv("STONEAGE_SCRIPT_TEST_DATA") == "" {
				t.Skip("set STONEAGE_SCRIPT_TEST_DATA")
			}
			var w *World
			var db store.Store
			if fooba {
				w, db = setupQuestChains(t)
			} else {
				w, db, _ = setup(t)
			}
			g := w.game
			spare := 2*boolInt(fooba) + boolInt(dragon)
			var chainActor *entity
			var prize int // The actual random Jan award, carried through delivery and reload.
			c := newChar(t, db, "south", 3100, 81, 70)
			id := int(c.ID)
			cl := &fakeClient{}
			if !ai {
				w.Enter(c, cl)
			}
			freePets := 0
			check := func(w *World, e *entity, gold int) {
				t.Helper()
				if e.pets.freeCount() != freePets-1 || !e.eventDone(1) || !e.eventDone(6) || w.countItem(e, 2427) != 1 || w.hasItem(e, 13064) || w.hasItem(e, 13069) || w.hasItem(e, 2401) {
					t.Errorf("wrong settlement floor=%d charm=%d gold=%d", e.floor, w.countItem(e, 2427), e.char.Gold)
				}
				if gold == afterJan {
					checkMailReward(t, w, e)
				} else {
					// A resident can equip the earlier bracelet during the permit trip.
					if !e.eventDone(7) || !e.eventDone(8) || e.eventNow(7) || e.eventNow(8) || w.countItem(e, 2414) != 1 || countItem(e, 1206) != 1 || w.hasItem(e, 2424) || w.hasItem(e, 2425) || w.hasItem(e, 2426) {
						t.Errorf("mail changed: done=%v/%v active=%v/%v shell=%d bracelet=%d", e.eventDone(7), e.eventDone(8), e.eventNow(7), e.eventNow(8), w.countItem(e, 2414), countItem(e, 1206))
					}
				}
				janCheckTickets(t, w, e, gold, boolInt(marlon))
			}
			token := ""
			var permitClock time.Time
			settled := func(w *World, e *entity) {
				if !cedar {
					check(w, e, afterJan)
					return
				}
				check(w, e, afterJan+20000)
				if w.countItem(e, 2481) != 1 || w.hasItem(e, 2478) || w.hasItem(e, 2468) || !w.hasItem(e, 2484) {
					t.Error("wrong cedar settlement")
				}
				if fooba && prize != 0 {
					if e.floor != 3305 || w.countItem(e, prize) != 1 || w.countItem(e, 13071) != boolInt(dragon) || w.hasItem(e, 2449) || w.hasItem(e, 2446) || countItem(e, 2447) != 1 || countItem(e, 1264) != 1 {
						t.Errorf("father settlement %d %v", e.floor, residentScriptItemCounts(e))
					}
				} else if e.floor != 3000 || w.countItem(e, 13071) != spare {
					t.Error("wrong cedar handoff")
				}
			}
			w.Do(func() {
				e := w.players[id]
				if ai {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 3100, 81, 70)
					e.aiActor.resident.disposition.Style = "养宠"
				}
				if dragon && !ai {
					if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
						t.Error(err)
						return
					}
					pet := petFromFighter(enemyFighter(w, g.Battle.Enemies[307], 125, battle.EnemySlot(0)), e.char.ID)
					pet.VariableAI, pet.HP = 10000, w.petMaxHP(pet)
					e.pets.Pets[0], e.pets.Battle = pet, 0
					w.petsChanged(e)
				}
				freePets = e.pets.freeCount()
				w.Rules.EncounterRate = 0
				if dragon {
					// Train through the normal level-up allocation. The boosted
					// 95-level fixture is below the resident dragon hunt threshold.
					e.char.Gold = 50000
					for e.char.Level < 125 {
						if w.gainExp(e, g.Battle.NextLevelExp(e.char.Level)) != 1 {
							t.Error("level")
							return
						}
					}
					if !ai {
						for i := 0; e.char.Points > 0; i++ {
							if !spendStatPoint(e, i%4) {
								t.Error("allocate")
								return
							}
						}
					}
				} else {
					e.char.Level, e.char.Gold = 95, 50000
					e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
				}
				e.char.HP, e.char.MP = w.maxHPMP(e)
				tickets := []int{13069, 13064, 13066}
				if cedar {
					tickets = append(tickets, 13071, 13063)
					for range spare {
						tickets = append(tickets, 13071)
					}
				}
				if marlon {
					// Two single feathers for Jan, one group feather for Marlon.
					tickets = append(tickets, 13066, 13046)
					e.char.Charm = 100
					// Start with a mercy skill for the eventual high-attack capture.
					pet := w.petAt(e, e.pets.Battle)
					if pet == nil {
						t.Error("missing starter")
						return
					}
					pet.Skills[0] = 626
				}
				if dragon {
					tickets = append(tickets, dragonJajaFeather)
					for _, id := range []int{1948, 1944, 1950} {
						it := w.newItem(g.Items[id])
						slot := data.EquipSlot(g.Items[id].Type)
						if err := w.canEquip(e, it, slot); err != nil {
							t.Error(err)
							return
						}
						e.inv[slot] = it
					}
					e.char.HP, e.char.MP = w.maxHPMP(e)
					for range 6 {
						w.addItem(e.inv, w.newItem(g.Items[1507]))
					}
				}
				for _, ticket := range tickets {
					w.addItem(e.inv, w.newItem(g.Items[ticket]))
				}
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				runHaroMail(t, w, e, &now)
				if t.Failed() {
					return
				}
				if cedar {
					w.rnd = rand.New(rand.NewPCG(1527, 1))
					if ai {
						pet := w.petAt(e, e.pets.Battle)
						if pet == nil {
							t.Error("missing main pet")
							return
						}
						level := 90
						if dragon {
							level = 125
						}
						for pet.Level < level {
							if w.petGainExp(e, pet, g.Battle.NextLevelExp(pet.Level)) != 1 {
								t.Error("pet level")
								return
							}
						}
						pet.HP = w.petMaxHP(pet)
					}
				}
				checkSouthNext(t, w, e, southSeven, janID)
				a, phase := w.janEntry(e)
				if phase != janFlower || a.Reason != "" || a.GoldBudget != fare || countIntValue(a.MaterialIDs, 13066) != 2 || e.char.Gold != 50000 {
					t.Errorf("jan departure at %d: %s, items %v cost %d", e.floor, a.Reason, a.MaterialIDs, a.GoldBudget)
					return
				}
				if ai {
					w.chooseResidentIntent(e)
					bid := residentSelectedBid(e.aiActor.resident.intent)
					if bid.Quest != janID || !w.runResidentScoredAction(e, bid) {
						t.Errorf("expected jan, got %s/%s", bid.Goal, bid.Quest)
						return
					}
				} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: janID, ConfirmItems: a.MaterialIDs, ConfirmTicket: true, ConfirmGold: true, GoldLimit: janFare}); task == nil {
					t.Errorf("start jan %+v", out)
					return
				}
				janAdvance(t, w, e, 0, 0)
				check(w, e, afterJan)
				if !cedar {
					if ai {
						// A resident may put the bracelet and flute on between quest completion and reload.
						for range len(e.inv) {
							if (w.countItem(e, 1206) == 0 && w.countItem(e, 2489) == 0) || !w.equipResidentLoot(e) {
								break
							}
						}
						if w.countItem(e, 1206) != 0 || countItem(e, 1206) != 1 {
							t.Error("expected equipped bracelet before saving")
						}
						if w.countItem(e, 2489) != 0 || countItem(e, 2489) != 1 {
							t.Error("expected equipped flute before saving")
						}
						w.saveAIActor(e)
					}
					return
				}
				now = now.Add(time.Hour)
				if e.floor != 3406 {
					t.Errorf("Jan ended at %d", e.floor)
					return
				}
				if ai {
					w.Rules.EncounterRate = 1
					if !w.cedarAfterJan(e) {
						t.Errorf("not ready island=%v battle=%v hero=%v bag=%d cooldown=%s hp=%s", w.residentIslandQuestReady(e), w.cedarBattleReady(e), w.cedarHeroNeedsPermit(e), w.freeBagSlots(e), e.aiActor.resident.nextPetQuest.Sub(w.now()), w.encounterHPReason(e, 65))
						return
					}
					slot, ticket := w.playerHeldFeather(e, 3000)
					if ticket == nil {
						t.Error("missing Jaja ticket")
						return
					}
					e.inv[slot] = nil
					// The dragon itinerary has a second Jaja ticket for the trip home.
					if w.cedarAfterJan(e) != dragon {
						t.Error("wrong spare ticket")
					}
					e.inv[slot] = ticket
					e.setEventNow(56)
					if w.cedarAfterJan(e) {
						t.Error("hero permit reserved")
					}
					e.clearEventNow(56)
					w.chooseResidentIntent(e)
					b := residentSelectedBid(e.aiActor.resident.intent)
					if b.Quest != "forestry-permit" || !w.runResidentScoredAction(e, b) {
						t.Errorf("expected permit got %s/%s", b.Goal, b.Quest)
						return
					}
				} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: "quest:forestry-permit", ConfirmTicket: true}); task == nil {
					t.Error(out)
					return
				}
				permitClock = advancePermit(t, w, e, w.now())
				if !ai {
					if task := e.assistTask; task == nil || task.state != "paused" || task.ticketPrompt == "" || e.floor != 3406 || !w.hasItem(e, 13071) || !w.hasItem(e, 13063) {
						t.Error("first ticket not reserved")
						return
					}
					token = e.assistTask.ticketPrompt
				}
			})
			if t.Failed() {
				return
			}
			if cedar && !ai {
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true, RouteHash: token})
				first := token
				exChar(w, id, func(e *entity) {
					permitClock = advancePermit(t, w, e, permitClock)
					if task := e.assistTask; task == nil || task.state != "paused" || task.ticketPrompt == "" || task.ticketPrompt == first || e.floor != 3300 || w.countItem(e, 13071) != spare || !w.hasItem(e, 13063) {
						t.Error("second ticket not reserved")
						return
					}
					token = e.assistTask.ticketPrompt
				})
				if t.Failed() {
					return
				}
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true, RouteHash: first})
				exChar(w, id, func(e *entity) {
					if e.assistTask == nil || e.assistTask.state != "paused" || !w.hasItem(e, 13063) {
						t.Error("stale confirmation")
					}
				})
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true, RouteHash: token})
			}
			w.Do(func() {
				if !cedar {
					return
				}
				e := w.players[id]
				if ai {
					e = w.aiActors.profiles[aiCompanionProfiles].entity
				} else {
					permitClock = advancePermit(t, w, e, permitClock)
				}
				if e.floor != 3000 || !e.eventDone(18) || !e.eventDone(19) || w.countItem(e, 2478) != 1 || w.countItem(e, 13071) != spare || w.countItem(e, 13063) != boolInt(dragon) || !w.hasItem(e, 2484) {
					t.Errorf("permit at %d %v", e.floor, residentScriptItemCounts(e))
					return
				}
				clock := w.now
				now := permitClock.Add(4 * time.Minute)
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				w.Rules.EncounterRate = 1
				checkSouthNext(t, w, e, southSeven, cedarID)
				if !cedarStart(t, w, e) {
					return
				}
				runGemTest(t, w, e, 0)
				settled(w, e)
				if fooba {
					chainActor = e
					for n := 2490; n <= 2494; n++ {
						if w.hasItem(e, n) {
							prize = n
						}
					}
					return
				}
				if ai {
					w.saveAIActor(e)
				}
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("route failed")
			}
			if fooba {
				if prize == 0 || chainActor == nil {
					t.Fatal("missing Jan prize")
				}
				continueSouthFooba(t, w, chainActor, id, permitClock.Add(time.Hour))
				if t.Failed() || w.Panics() != 0 {
					t.Fatal("fooba route failed")
				}
				w.Do(func() {
					settled(w, chainActor)
					if ai {
						w.saveAIActor(chainActor)
					}
				})
			}
			if !ai {
				<-w.Leave(id, cl)
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				cl = &fakeClient{}
				w.Enter(saved, cl)
				exChar(w, id, func(e *entity) { settled(w, e) })
				if dragon && !t.Failed() {
					continuePlayerSouth(t, w, db, cl, c, prize, freePets-1, afterJan+20000)
				}
				return
			}
			if !w.Flush(8 * time.Second) {
				t.Fatal("flush")
			}
			next := New(g, db, slog.Default(), 1)
			defer close(next.saves)
			defer next.Flush(8 * time.Second)
			if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			p := next.aiActors.profiles[aiCompanionProfiles]
			if marlon {
				if p.char.ID != chainActor.char.ID {
					t.Fatal("changed resident after Fooba")
				}
				if _, err := next.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
					t.Fatal(err)
				}
			}
			actor := next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
			settled(next, actor)
			if marlon && !t.Failed() {
				next.EnableAIResidentExpeditions()
				now := permitClock.Add(24 * time.Hour)
				next.now = func() time.Time { return now }
				next.rnd = rand.New(rand.NewPCG(1283, 1))
				next.Rules.EncounterRate = 1
				next.maintainAIActorMount(actor)
				next.improveResidentBattlePet(actor)
				runMarlonTrip(t, next, actor, &now, "fooba", true)
				if t.Failed() {
					return
				}
				checkSouthMarlon(t, next, actor, prize, freePets-1, afterJan+20000)
				if !next.Flush(8 * time.Second) {
					t.Fatal("Marlon flush")
				}
				last := New(g, db, slog.Default(), 1)
				defer close(last.saves)
				defer last.Flush(8 * time.Second)
				if err := last.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				saved := last.aiActors.profiles[aiCompanionProfiles]
				if saved.char.ID != actor.char.ID {
					t.Fatal("changed resident")
				}
				traveller := last.placeAIActor(saved, saved.char.Floor, saved.char.X, saved.char.Y)
				checkSouthMarlon(t, last, traveller, prize, freePets-1, afterJan+20000)
				if dragon && !t.Failed() {
					continueSouthDragon(t, last, traveller, db, prize, freePets-1, afterJan+20000)
				}
			}
		})
	}
}

func advancePermit(t *testing.T, w *World, e *entity, now time.Time) time.Time {
	t.Helper()
	clock := w.now
	defer func() { w.now = clock }()
	w.now = func() time.Time { return now }
	for range 6200 {
		now = now.Add(time.Second)
		if ft := e.fight; ft != nil {
			if isResident(e) {
				w.aiBattleCommands(e)
			} else if flee, _ := w.playerAssistWildPolicy(e, ft.room.practiceArea); flee {
				ft.cmd = &battle.Command{Kind: battle.Escape, Target: -1}
				ft.petCmd = &battle.Command{Kind: battle.Guard, Target: -1}
			} else {
				t.Errorf("unexpected permit battle at %d", e.floor)
				return now
			}
			w.resolveTurn(ft.room)
			continue
		}
		if isResident(e) {
			if e.aiActor.resident.script == nil {
				return now
			}
			if !now.Before(e.aiActor.nextStep) {
				w.stepResidentScript(e)
			}
		} else {
			if e.assistTask == nil || e.assistTask.state != "running" {
				return now
			}
			w.tickPlayerAssistTasks()
		}
	}
	t.Error("permit timeout")
	return now
}

// Keep the real battle pet, earlier rewards, flight inventory and location.
// Only advance the decision clock and select a reproducible encounter stream.
func continueSouthFooba(t *testing.T, w *World, e *entity, id int, now time.Time) {
	t.Helper()
	var task *playerAssistTask
	var clock func() time.Time
	w.Do(func() {
		clock = w.now
		w.now = func() time.Time { return now }
		w.rnd = rand.New(rand.NewPCG(1744, 1))
		group := southEight
		if e.eventDone(21) {
			group = southSeven
		}
		checkSouthNext(t, w, e, group, southHerb)
		if isResident(e) {
			// Follow the resident tick after the hunt. The last battle can
			// leave a different pet active from the one chosen for travel.
			w.maintainAIActorMount(e)
			w.improveResidentBattlePet(e)
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(e.aiActor.resident.intent)
			if bid.Quest != foobaPlan || !w.runResidentScoredAction(e, bid) {
				t.Errorf("expected fooba got %s/%s %s", bid.Goal, bid.Quest, bid.Reason)
			}
			return
		}
		plan, _ := playerAssistPlan(playerQuestPrefix + foobaPlan)
		var out assistTaskResult
		task, out = w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + foobaPlan, ConfirmItems: plan.Reward.SpendItems})
		if task == nil {
			t.Error(out)
		}
	})
	defer w.Do(func() { w.now = clock })
	if t.Failed() {
		return
	}
	runFoobaTrip(t, w, e, id, 3000, task, &now)
	if t.Failed() {
		return
	}
	w.Do(func() {
		group := southEight
		if e.eventDone(21) {
			group = southSeven
		}
		checkSouthNext(t, w, e, group, southFather)
		now = now.Add(4 * time.Minute)
		runFoobaFather(t, w, e, &now)
	})
}

func checkSouthMarlon(t *testing.T, w *World, e *entity, prize, freePets, gold int) {
	t.Helper()
	if e.floor != 3400 {
		t.Errorf("expected Marlon return, floor %d", e.floor)
	}
	checkSouthRewards(t, w, e, prize, freePets, gold)
}

func checkSouthRewards(t *testing.T, w *World, e *entity, prize, freePets, gold int) {
	t.Helper()
	for _, id := range []int{2414, 1206, 2427, 2489, prize, 2481, 2484, 2447, 1264} {
		if countItem(e, id) != 1 {
			t.Errorf("changed earlier reward %d", id)
		}
	}
	grapes := 0
	for id := 2451; id <= 2454; id++ {
		grapes += w.countItem(e, id)
	}
	if grapes != 1 || e.char.Gold != gold || e.pets.freeCount() != freePets || len(e.pets.Pool) != 0 || w.hasItem(e, 13046) || w.hasItem(e, 13066) || w.hasItem(e, 2455) || w.hasItem(e, 2456) {
		t.Errorf("Marlon settlement floor=%d gold=%d free=%d grapes=%d items=%v", e.floor, e.char.Gold, e.pets.freeCount(), grapes, residentScriptItemCounts(e))
	}
}

func continueSouthDragon(t *testing.T, w *World, e *entity, db store.Store, prize, free, gold int) {
	t.Helper()
	if w.countItem(e, dragonUliFeather) != 1 || w.countItem(e, dragonJajaFeather) != 1 {
		t.Fatal("missing final flights")
	}
	for _, id := range dragonInputs {
		if w.hasItem(e, id) {
			t.Fatalf("unexpected dragon input %d", id)
		}
	}
	gemLibrary(t, w)
	w.EnableAIResidentExpeditions()
	w.maintainAIActorMount(e)
	w.improveResidentBattlePet(e)
	w.chooseResidentIntent(e)
	bid := residentSelectedBid(e.aiActor.resident.intent)
	checkSouthNext(t, w, e, southSeven, bid.Quest)
	d := dragonChoice(bid.Quest)
	if k := w.actorObservation(e).QuestKnowledge; d == nil || k == nil || !strings.Contains(k.Quest, d.name) {
		t.Fatalf("resident reward mismatch %+v", k)
	}
	if d == nil || !w.runResidentScoredAction(e, bid) {
		a, v := w.residentDragon(e)
		t.Fatalf("bid %s/%s offer %s %f equipped=%v meds=%d items=%v", bid.Goal, bid.Quest, a.Reason, v, w.residentHuntEquipped(e), w.gemDoses(e), residentScriptItemCounts(e))
	}
	runGemTest(t, w, e, 3300)
	if t.Failed() {
		return
	}
	runGemTest(t, w, e, 20807)
	if t.Failed() {
		return
	}
	for _, id := range dragonInputs {
		if w.countItem(e, id) != 1 {
			t.Fatalf("missing dragon input %d", id)
		}
	}
	runGemTest(t, w, e, 0)
	dragonSettlement(t, w, e, d, gold)
	if e.floor != 20807 || w.hasItem(e, dragonUliFeather) || w.countItem(e, dragonJajaFeather) != 1 {
		t.Fatal("unexpected dragon handoff")
	}
	w.saveAIActor(e)
	if !w.Flush(8 * time.Second) {
		t.Fatal("dragon flush")
	}
	for _, home := range []bool{false, true} {
		next := New(w.game, db, slog.Default(), 1)
		defer close(next.saves)
		defer next.Flush(8 * time.Second)
		gemLibrary(t, next)
		if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		next.EnableAIResidentExpeditions()
		p := next.aiActors.profiles[aiCompanionProfiles]
		if p.char.ID != e.char.ID {
			t.Fatal("different dragon resident")
		}
		next.startAIResident(p)
		actor := p.entity
		if actor == nil {
			t.Fatal("missing dragon resident")
		}
		checkSouthRewards(t, next, actor, prize, free, gold)
		dragonSettlement(t, next, actor, d, gold)
		if !home {
			if actor.floor != 20807 || next.countItem(actor, dragonJajaFeather) != 1 || next.hasItem(actor, dragonUliFeather) {
				t.Fatal("missing reward stop")
			}
			next.chooseResidentIntent(actor)
			bid := residentSelectedBid(p.resident.intent)
			if bid.Quest != dragonReturnID || !next.runResidentScoredAction(actor, bid) {
				t.Fatalf("unexpected return %s %s", bid.Goal, bid.Quest)
			}
			runGemTest(t, next, actor, 0)
			next.saveAIActor(actor)
			if !next.Flush(8 * time.Second) {
				t.Fatal("return flush")
			}
		}
		if actor.floor != 3000 || actor.x != 94 || actor.y != 97 || next.hasItem(actor, dragonJajaFeather) || next.hasItem(actor, dragonUliFeather) {
			t.Fatal("wrong return")
		}
	}
}

func continuePlayerSouth(t *testing.T, w *World, db store.Store, cl *fakeClient, c store.Character, prize, free, gold int) {
	t.Helper()
	id := int(c.ID)
	n := findNPC(t, w, "ExChangeMan", "jaruga/event/kikukuev")
	var roster [PetSlots]int
	slot := -1
	exChar(w, id, func(e *entity) {
		w.Rules.EncounterRate = 0
		w.rnd = rand.New(rand.NewPCG(1275, 2))
		slot = e.pets.free()
		for i, p := range e.pets.Pets {
			if p != nil {
				roster[i] = p.TempNo
			}
		}
		if e.pets.Battle != 0 || e.pets.Pets[0] == nil || e.pets.Pets[0].Skills[0] != 626 || e.pets.Pets[1] == nil {
			t.Error("missing battle pet or Goaya reward")
		}
	})
	if slot != 2 || t.Failed() {
		t.Fatal("missing earlier pets")
	}
	deliverTiger(t, w, cl, id, n, data.EncountArea{}, gold, true, 13046, slot, true)
	if t.Failed() {
		return
	}
	reload := func() {
		<-w.Leave(id, cl)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		cl = &fakeClient{}
		w.Enter(saved, cl)
		exChar(w, id, func(e *entity) {
			checkSouthRewards(t, w, e, prize, free, gold)
			if e.pets.Pets[0] == nil || e.pets.Pets[0].Skills[0] != 626 {
				t.Error("lost mercy skill")
			}
			for i, no := range roster {
				pet := e.pets.Pets[i]
				if no == 0 && pet != nil || no != 0 && (pet == nil || pet.TempNo != no) {
					t.Errorf("changed pet slot %d", i)
				}
			}
		})
		if t.Failed() {
			t.FailNow()
		}
	}
	reload()
	d := &dragonRewards[0]
	exChar(w, id, func(e *entity) {
		if e.floor != 3412 || w.countItem(e, dragonUliFeather) != 1 || w.countItem(e, dragonJajaFeather) != 1 {
			t.Error("missing final flights")
			return
		}
		for _, item := range dragonInputs {
			if w.hasItem(e, item) {
				t.Errorf("unexpected dragon input %d", item)
				return
			}
		}
		w.Rules.EncounterRate = 1
		e.assist.fieldRecovery = basicResidentFieldRecovery()
		checkSouthNext(t, w, e, southSeven, d.id)
		if dragonStart(t, w, e, d) {
			runGemTest(t, w, e, 3300)
		}
	})
	if t.Failed() {
		return
	}
	reload()
	if cp := waitAssistCheckpointOffer(t, w, cl); cp == nil || cp.ID != d.id {
		t.Fatalf("checkpoint %+v", cp)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	exChar(w, id, func(e *entity) {
		if e.assistTask == nil || e.assistTask.resumed == nil || w.hasItem(e, dragonUliFeather) {
			t.Error("missing resumed trip")
			return
		}
		runGemTest(t, w, e, 20807)
		for _, item := range dragonInputs {
			if w.countItem(e, item) != 1 {
				t.Errorf("missing %d", item)
				return
			}
		}
		runGemTest(t, w, e, 0)
		dragonSettlement(t, w, e, d, gold)
	})
	if t.Failed() {
		return
	}
	reload()
	exChar(w, id, func(e *entity) {
		dragonSettlement(t, w, e, d, gold)
		if e.floor != 20807 || w.countItem(e, dragonJajaFeather) != 1 {
			t.Error("expected seven-floor handoff")
		}
	})
	if t.Failed() {
		return
	}
	exChar(w, id, func(e *entity) { checkSouthNext(t, w, e, southSeven, dragonReturnID) })
	a := gapEntry(t, w, cl, id, dragonReturnID)
	if a.Reason != "" || len(a.MaterialIDs) != 1 || a.MaterialIDs[0] != dragonJajaFeather {
		t.Fatalf("return %+v", a)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: a.ID, ConfirmItems: a.MaterialIDs})
	exChar(w, id, func(e *entity) {
		if e.assistTask == nil {
			t.Error("no return")
			return
		}
		runGemTest(t, w, e, 0)
	})
	reload()
	exChar(w, id, func(e *entity) {
		dragonSettlement(t, w, e, d, gold)
		if e.floor != 3000 || e.x != 94 || e.y != 97 || w.hasItem(e, dragonJajaFeather) {
			t.Error("wrong return")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

// The same handoff is used from Tam Tam and after walking from Jaja.
func runHaroMail(t *testing.T, w *World, e *entity, now *time.Time) {
	t.Helper()
	ai := isResident(e)
	group := southSeven
	if e.eventDone(17) {
		group = southEight
	}
	tick := func() { *now = now.Add(3 * time.Second); e.stepTokens = 2 }
	run := func(command proto.AssistTaskControl) bool {
		checkSouthNext(t, w, e, group, command.ID)
		t.Helper()
		if ai {
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(e.aiActor.resident.intent)
			if bid.Quest != command.ID || !w.runResidentScoredAction(e, bid) {
				t.Errorf("wanted %s got %s/%s", command.ID, bid.Goal, bid.Quest)
				return false
			}
		} else if task, out := w.startAssistTask(e, command); task == nil {
			t.Errorf("start %s: %+v", command.ID, out)
			return false
		}
		task := e.assistTask
		for range 3200 {
			if task == nil || task.state != "running" {
				break
			}
			tick()
			w.advanceAssistTask(e, task)
			if ai {
				w.stepResidentSharedAssist(e)
			}
		}
		if task == nil || task.state != "done" {
			t.Errorf("failed %s at %d (%d,%d)", command.ID, e.floor, e.x, e.y)
			return false
		}
		return true
	}
	if !run(proto.AssistTaskControl{ID: haroID, ConfirmItems: []int{2401, 13069}, ConfirmTicket: true}) {
		return
	}
	if e.floor != 3110 || !e.eventDone(1) || w.countItem(e, 2427) != 1 {
		t.Error("missing handoff at the herb recipient")
		return
	}
	*now = now.Add(4 * time.Minute)
	if ai && w.countItem(e, 2414) == 0 {
		probe, bag := *e, *e.inv
		probe.inv = &bag
		for w.freeBagSlots(&probe) > 3 {
			w.addItem(&bag, &Item{ID: 1206, Pile: 1})
		}
		if !w.canPlanGoayaMail(&probe) {
			t.Error("missed merchant route with three free slots")
			return
		}
		w.addItem(&bag, w.newItem(w.game.Items[2414]))
		if w.canPlanGoayaMail(&probe) {
			t.Error("pet consumes only shell")
			return
		}
	}
	if !ai {
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: "quest:goaya", ConfirmTicket: true}); task != nil || !w.hasItem(e, 13064) {
			t.Error("started without shell consent")
			return
		}
	}
	if ai {
		w.chooseResidentIntent(e)
		b := residentSelectedBid(e.aiActor.resident.intent)
		if b.Quest != "goaya" || !w.runResidentScoredAction(e, b) {
			t.Errorf("no goaya selection %s %s %s", b.Goal, b.Quest, b.Reason)
			return
		}
		for range 3200 {
			tick()
			if e.aiActor.resident.script != nil {
				w.stepResidentScript(e)
			} else if e.eventDone(6) {
				break
			} else {
				w.runResidentScoredAction(e, b)
			}
		}
	} else if !run(proto.AssistTaskControl{ID: "quest:goaya", ConfirmItems: []int{2414}, ConfirmTicket: true}) {
		return
	}
	if !e.eventDone(6) || w.countItem(e, 2414) != 1 || w.countItem(e, 2427) != 1 {
		t.Errorf("pet stage at %d (%d,%d) shells=%d charm=%d", e.floor, e.x, e.y, w.countItem(e, 2414), w.countItem(e, 2427))
		return
	}
	*now = now.Add(4 * time.Minute)
	if !run(proto.AssistTaskControl{ID: goayaMailID, ConfirmItems: []int{2425, 2424, 2426}}) {
		return
	}
	*now = now.Add(4 * time.Minute)
}
