package world

import (
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func gemLibrary(t *testing.T, w *World) {
	t.Helper()
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("requires original script library")
	}
	if _, err := w.LoadAIResidentScripts(path); err != nil {
		t.Fatal(err)
	}
	w.rnd = rand.New(rand.NewPCG(1569, 1))
	w.Rules.EncounterRate = 1
}

func levelTripPet(t *testing.T, w *World, e *entity, level int) {
	t.Helper()
	// StarterPetBag seeds a separate RNG. Generate the same starter
	// from its native template with a reproducible roll for the long trip.
	bd := w.game.Battle
	enemy := bd.Enemies[e.aiActor.starterPet]
	spec := battle.EnemySpec{Enemy: enemy, Temp: bd.Temps[enemy.TempNo], Level: 1}
	pet := petFromFighter(battle.NewEnemy(spec, battle.EnemySlot(0), bd.Skills, rand.New(rand.NewPCG(1569, 3))), e.char.ID)
	e.pets.Pets[e.pets.Battle] = pet
	for pet.Level < level {
		if w.petGainExp(e, pet, w.game.Battle.NextLevelExp(pet.Level)) != 1 {
			t.Error("pet")
			return
		}
	}
	pet.HP = w.petMaxHP(pet)
}

func equipGemTraveller(t *testing.T, w *World, e *entity) {
	t.Helper()
	equipGemTravellerAt(t, w, e, 125, []int{1948, 1944, 1950})
}

func equipGemTravellerAt(t *testing.T, w *World, e *entity, level int, gear []int) {
	t.Helper()
	w.rnd = rand.New(rand.NewPCG(1569, 2))
	e.char.Gold = 50000
	if isResident(e) {
		levelTripPet(t, w, e, level)
		for e.char.Level < level {
			if w.gainExp(e, w.game.Battle.NextLevelExp(e.char.Level)) != 1 {
				t.Error("level")
				return
			}
		}
		for _, id := range gear {
			d := w.game.Items[id]
			slot := data.EquipSlot(d.Type)
			it := w.newItem(d)
			if err := w.canEquip(e, it, slot); err != nil {
				t.Error(err)
				return
			}
			e.inv[slot] = it
		}
	} else {
		e.char.Level = level
		e.char.Str, e.char.Tgh, e.char.Dex, e.char.Vital = 600, 600, 600, 600
	}
	e.char.HP, e.char.MP = w.maxHPMP(e)
	e.setEventDone(4)
	rexSupplies(w, e)
	if isResident(e) {
		for range 20 {
			w.addItem(e.inv, w.newItem(w.game.Items[1507]))
		}
	}
	for _, item := range []int{13065, 13065, 13064, 13062} {
		w.addItem(e.inv, w.newItem(w.game.Items[item]))
	}
}

func startGemTest(t *testing.T, w *World, e *entity) bool {
	t.Helper()

	a, trip := w.gemEntry(e)
	if a.Reason != "" || trip == nil {
		t.Errorf("offer %+v", a)
		return false
	}
	if isResident(e) {
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(e.aiActor.resident.intent)
		if bid.Quest != gemsID || !w.runResidentScoredAction(e, bid) {
			t.Errorf("bid %+v", bid)
			return false
		}
	} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: gemsID, ConfirmItems: a.MaterialIDs}); task == nil {
		t.Error(out)
		return false
	}
	return true
}

func runGemTest(t *testing.T, w *World, e *entity, until int) int {
	t.Helper()
	return runHuntTest(t, w, e, until, 0, 0)
}
func runCedarUntil(t *testing.T, w *World, e *entity, wood int) {
	t.Helper()
	runHuntTest(t, w, e, 0, 2468, wood)
}
func runHuntTest(t *testing.T, w *World, e *entity, until, item, amount int) int {
	t.Helper()
	// Seeding after actor/profile creation isolates encounters from setup RNG.
	w.rnd = rand.New(rand.NewPCG(1569, uint64(e.floor)))
	task := e.assistTask
	battles, guards := 0, 0
	now, clock := w.now(), w.now
	defer func() { w.now = clock }()
	w.now = func() time.Time { return now }
	for range 20000 {
		if task.state != "running" {
			break
		}
		if until != 0 && e.floor == until || amount > 0 && w.countItem(e, item) >= amount {
			t.Log("checkpoint", e.floor, e.x, e.y, e.char.HP, w.countItem(e, 1507), battles)
			return guards
		}
		now = now.Add(11 * time.Second)
		e.stepTokens = StepBurst
		if isResident(e) {
			w.advanceAssistTask(e, task)
		} else {
			w.tickPlayerAssistTasks()
		}
		if e.fight != nil {
			battles++
			if e.fight.room.npc != nil {
				guards++
			}
			rexBattle(w, e)
		}
		if isResident(e) {
			w.stepResidentSharedAssist(e)
		}
	}
	if amount > 0 || until != 0 || task.state != "done" {
		t.Log("supply", e.floor, w.countItem(e, 1507), w.freeBagSlots(e), task.reason)
		t.Errorf("end %s %s at %d %d,%d fights %d guards %d hp %d", task.state, task.detail, e.floor, e.x, e.y, battles, guards, e.char.HP)
	}
	return guards
}

func gemEnd(t *testing.T, w *World, e *entity) {
	t.Helper()
	if !e.eventDone(45) || w.countItem(e, 2765) != 1 || e.char.Gold != 50000 {
		t.Errorf("end %d gold %d", e.floor, e.char.Gold)
	}
	for _, id := range []int{13042, 13044, 13045, 13062, 13064, 13065, 2760, 2761, 2762, 2763, 2764} {
		if w.hasItem(e, id) {
			t.Errorf("retained %d", id)
		}
	}
	if a, _ := w.gemEntry(e); a.Reason == "" {
		t.Error("repeat")
	}
}

func TestGemTrip(t *testing.T) {
	for _, who := range []string{"player", "resident", "resident-mixed"} {
		t.Run(who, func(t *testing.T) {
			ai := who != "player"
			w, db, _ := setup(t)
			gemLibrary(t, w)
			c := newChar(t, db, "gem-trip", 5000, 45, 53)
			if !ai {
				w.Enter(c, &fakeClient{})
			}
			w.Do(func() {
				e := w.players[int(c.ID)]
				if ai {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 5000, 45, 53)
				}
				equipGemTraveller(t, w, e)
				if ai {
					// This uninterrupted trip has no resupply stops. Fill the
					// remaining slots with normal medicine, keeping five for
					// quest items. The separate shortage case must hand back.
					for w.freeBagSlots(e) > 5 {
						if w.addItem(e.inv, w.newItem(w.game.Items[1507])) < 0 {
							t.Error("stock")
							return
						}
					}
					if who == "resident-mixed" {
						for i, it := range e.inv {
							if it != nil && it.ID == 13065 {
								e.inv[i] = w.newItem(w.game.Items[13045])
								break
							}
						}
						a, _ := w.gemEntry(e)
						if !slices.Contains(a.MaterialIDs, 13065) || !slices.Contains(a.MaterialIDs, 13045) {
							t.Errorf("resident tickets %v %s", a.MaterialIDs, a.Reason)
							return
						}
					}
					t.Log("start doses", w.countItem(e, 1507))
					body := e.inv[data.SlotBody]
					e.inv[data.SlotBody] = nil
					if _, score := w.residentGems(e); score != 0 {
						t.Error("bid without armor")
					}
					e.inv[data.SlotBody] = body
				}
				if startGemTest(t, w, e) {
					if runGemTest(t, w, e, 0) != 1 {
						t.Error("expected one bridge challenge")
					}
					gemEnd(t, w, e)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}

func TestGemLogin(t *testing.T) {
	for _, hazard := range []string{"none", "cargo", "switch"} {
		t.Run(hazard, func(t *testing.T) { gemLogin(t, hazard) })
	}
}
func gemLogin(t *testing.T, hazard string) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "gem-login", 5000, 45, 53)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, id, func(e *entity) {
		equipGemTraveller(t, w, e)
		if startGemTest(t, w, e) {
			runGemTest(t, w, e, 30305)
		}
	})
	if t.Failed() {
		return
	}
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
	if cp := waitAssistCheckpointOffer(t, w, cl); cp == nil || cp.ID != gemsID || cp.State != "checkpoint" {
		t.Fatalf("checkpoint %+v", cp)
	}
	if hazard != "none" {
		exChar(w, id, func(e *entity) {
			if hazard == "switch" {
				for i, it := range e.inv {
					if it != nil && it.ID == 13065 {
						e.inv[i] = w.newItem(w.game.Items[13045])
						return
					}
				}
				t.Error("missing return ticket")
				return
			}
			if w.addItem(e.inv, w.newItem(w.game.Items[2704])) < 0 {
				t.Error("no room")
			}
		})
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
		exChar(w, id, func(e *entity) {
			if e.assistTask != nil || e.floor != 30305 || hazard == "switch" && w.countItem(e, 13045) != 1 || hazard == "cargo" && (!w.hasItem(e, 2704) || w.countItem(e, 13065) != 1) {
				t.Error("unsafe resume")
			}
		})
		if w.Panics() != 0 {
			t.Fatal("panic")
		}
		return
	}
	// The reconnected client reapplies its original field-care profile.
	w.ConfigureAssist(id, proto.AssistConfig{HealHP: 65, PetHP: 70, KeepMP: 25, Medicine: true, Spirits: true})
	exChar(w, id, func(e *entity) {
		if e.assist.fieldRecovery != basicResidentFieldRecovery() {
			t.Error("failed to restore original field care")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	exChar(w, id, func(e *entity) {
		if e.assistTask == nil || e.assistTask.resumed == nil || w.countItem(e, 13065) != 1 || w.countItem(e, 2763) != 1 {
			t.Error("missing gem or changed flight")
			return
		}
		runGemTest(t, w, e, 0)
		gemEnd(t, w, e)
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestGemResidentReload(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "gem.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, until := range []int{30306, 4000, 2000, 0, 0} {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		gemLibrary(t, w)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		if i == 0 {
			e := w.placeAIActor(p, 5000, 45, 53)
			equipGemTravellerAt(t, w, e, 125, []int{1948, 1944, 1950, 2518})
			// Several legs have no shop. Carry field healing and MP rations
			// from first departure; reloading cannot replenish the bag.
			for w.freeBagSlots(e) > 5 {
				food := w.newItem(g.Items[1245])
				if !g.Items[1245].CanPile {
					t.Fatal("unstackable rations")
				}
				food.Pile = w.inventoryPileLimit(e)
				if w.addItem(e.inv, food) < 0 {
					t.Fatal("medicine capacity")
				}
			}
		} else {
			w.startAIResident(p)
		}
		e := p.entity
		if e == nil {
			t.Fatal("missing actor")
		}
		if i == 4 {
			gemEnd(t, w, e)
			return
		}
		if !startGemTest(t, w, e) {
			return
		}
		if k := w.currentQuestKnowledge(e); k == nil || k.Phase != e.assistTask.gems.legs[0].route.Action || k.NeedFree != []int{5, 3, 2, 1}[i] || !strings.Contains(k.Next, "月光的手镯") {
			t.Fatalf("resident guide %+v", k)
		}
		runGemTest(t, w, e, until)
		if t.Failed() {
			return
		}
		for slot, it := range e.inv {
			if it != nil && gemReserved(it.ID) && (!residentReservesQuestItem(e, it.ID) || w.residentJunk(e, slot) != nil || w.aiTradeItem(e, slot) != nil || w.bagJunk(e, slot, nil) != nil) {
				t.Fatalf("unprotected gem %d", it.ID)
			}
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
	}
}

func TestGemSafety(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "gem-safe", 5000, 45, 53)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		equipGemTraveller(t, w, e)
		e.char.Level = 64
		if a, _ := w.gemEntry(e); a.Reason == "" {
			t.Error("fire gate")
		}
		e.char.Level = 65
		a, _ := w.gemEntry(e)
		if a.Reason != "" {
			t.Error(a.Reason)
			return
		}
		for _, ids := range [][]int{nil, a.MaterialIDs[1:]} {
			if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: gemsID, ConfirmItems: ids}); task != nil {
				t.Error("partial confirmation")
				return
			}
		}
		e.inv[0] = w.newItem(g.Items[2760])
		if a, _ := w.gemEntry(e); a.Reason == "" {
			t.Error("equipped")
		}
		e.inv[0] = nil
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if e.inv[i] == nil {
				e.inv[i] = w.newItem(g.Items[1507])
			}
		}
		if a, _ := w.gemEntry(e); a.Reason == "" {
			t.Error("full bag")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestGemDeliveryChange(t *testing.T) {
	for _, mode := range []string{"duplicate", "missing", "move", "moveBeforeFlight"} {
		t.Run(mode, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "gem-delivery", 6000, 58, 45)
			w.Enter(c, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				e.char.Level = 60
				e.setEventNow(45)
				for id := 2760; id <= 2764; id++ {
					w.addItem(e.inv, w.newItem(g.Items[id]))
				}
				if mode == "moveBeforeFlight" {
					w.placeOnFloor(e, 100, 629, 373, 0)
					w.addItem(e.inv, w.newItem(g.Items[13065]))
				}
				if !startGemTest(t, w, e) {
					return
				}
				task := e.assistTask
				switch mode {
				case "duplicate":
					w.addItem(e.inv, w.newItem(g.Items[2760]))
				case "missing":
					for i, it := range e.inv {
						if it != nil && it.ID == 2763 {
							e.inv[i] = nil
							break
						}
					}
				default:
					n := w.gemScholarNow()
					w.exWarpNpc(n, n.npc.Arg)
				}
				if k := w.assistQuestKnowledge(e, task); k == nil || k.Phase != "unconfirmed" || k.Next == "" {
					t.Errorf("changed delivery guide %+v", k)
				}
				for range 3 {
					if task.state == "running" {
						w.advanceAssistTask(e, task)
					}
				}
				if task.state != "stopped" || !e.eventNow(45) || !w.hasItem(e, 2764) || w.hasItem(e, 2765) || mode == "moveBeforeFlight" && w.countItem(e, 13065) != 1 || mode == "duplicate" && w.countItem(e, 2760) != 2 {
					t.Errorf("unexpected delivery %+v", task.result())
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}

// A deliberately unprepared traveller resumes on the south bank.
// This loss test supplies earlier progress, unlike the full trips above.
func TestGemBridgeLoss(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "gem-defeat", 100, 472, 298)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Level = 65
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.setEventNow(45)
		for _, id := range []int{2761, 2762, 2763, 2764, 13065} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		if !startGemTest(t, w, e) {
			return
		}
		task := e.assistTask
		for range 5 {
			w.advanceAssistTask(e, task)
			if e.fight != nil {
				rexBattle(w, e)
				break
			}
		}
		if task.state != "paused" || task.reason != assistReasonBattleLost || w.hasItem(e, 2760) || w.hasItem(e, 2765) || !e.eventNow(45) || w.countItem(e, 13065) != 1 {
			t.Errorf("loss %+v floor %d hp %d", task.result(), e.floor, e.char.HP)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

// ExChangeMan releases the four or five inputs before giving the prize.
func TestGemFullBagHandIn(t *testing.T) {
	for _, job := range []string{gemsID, compassPrizeID} {
		t.Run(job, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "full-hand", 6000, 58, 45)
			w.Enter(c, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				e.char.Level = 70
				ids := []int{2760, 2761, 2762, 2763, 2764}
				if job == gemsID {
					e.setEventNow(45)
				} else {
					w.placeOnFloor(e, 31610, 25, 26, 0)
					ids = []int{2528, 2529, 2530, 2531}
				}
				for _, id := range ids {
					w.addItem(e.inv, w.newItem(g.Items[id]))
				}
				for i := data.EquipSlots; i < data.ItemSlots; i++ {
					if e.inv[i] == nil {
						e.inv[i] = w.newItem(g.Items[1507])
					}
				}
				before := w.countItem(e, 1507)
				task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: job, ConfirmItems: ids})
				if task == nil {
					t.Error(out)
					return
				}
				for range 4 {
					if task.state == "running" {
						w.advanceAssistTask(e, task)
					}
				}
				if task.state != "done" || w.countItem(e, 1507) != before || w.freeBagSlots(e) != len(ids)-1 {
					t.Errorf("unexpected hand-in %+v slots %d", task.result(), w.freeBagSlots(e))
				}
				if job == gemsID {
					if !e.eventDone(45) || w.countItem(e, 2765) != 1 {
						t.Error("missing bracelet")
					}
				} else {
					checkCompassPrize(t, w, e)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		})
	}
}

func TestGemFlightHazards(t *testing.T) {
	for _, ai := range []bool{false, true} {
		for _, item := range []int{2609, 2704, 1528, fishingFreight.cargo} {
			w, db, _ := setup(t)
			gemLibrary(t, w)
			c := newChar(t, db, "hazard", 5000, 45, 53)
			id := int(c.ID)
			if !ai {
				w.Enter(c, &fakeClient{})
			}
			w.Do(func() {
				e := w.players[id]
				if ai {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 5000, 45, 53)
				}
				equipGemTraveller(t, w, e)
				if !startGemTest(t, w, e) {
					return
				}
				task := e.assistTask
				if w.addItem(e.inv, w.newItem(w.game.Items[item])) < 0 {
					t.Error("no room for protected item")
					return
				}
				if a, _ := w.gemEntry(e); a.Reason == "" {
					t.Error("offered unsafe flight", item)
				}
				if !ai && w.assistTaskCheckpoint(e, task) != nil {
					t.Error("unsafe checkpoint")
				}
				w.stepGems(e, task)
				if task.state != "stopped" || e.floor != 5000 || !w.hasItem(e, item) || w.countItem(e, 13065) != 2 || e.char.Gold != 50000 {
					t.Error("unsafe departure", item, task.state, e.floor)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
		}
	}
}

func TestGemMixedFeathers(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "gem-mixed", 5000, 45, 53)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		equipGemTraveller(t, w, e)
		original, _ := w.gemEntry(e)
		replaced := false
		for i, it := range e.inv {
			if it == nil {
				continue
			}
			switch it.ID {
			case 13065:
				if !replaced {
					e.inv[i] = w.newItem(g.Items[13045])
					replaced = true
				}
			case 13064:
				e.inv[i] = w.newItem(g.Items[13044])
			case 13062:
				e.inv[i] = w.newItem(g.Items[13045])
				if a, _ := w.gemEntry(e); a.Reason == "" {
					t.Error("wrong village accepted")
				}
				e.inv[i] = w.newItem(g.Items[13042])
			}
		}
		a, _ := w.gemEntry(e)
		if a.Reason != "" || slices.Index(a.MaterialIDs, 13065) < 0 || slices.Index(a.MaterialIDs, 13045) <= slices.Index(a.MaterialIDs, 13065) || !slices.Contains(a.MaterialIDs, 13042) || !slices.Contains(a.MaterialIDs, 13044) || strings.Count(strings.Join(a.Materials, ""), "集体羽毛") != 3 {
			t.Errorf("mixed %v %v %s", a.MaterialIDs, a.Materials, a.Reason)
			return
		}
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: gemsID, ConfirmItems: original.MaterialIDs}); task != nil {
			t.Error("old flight list accepted")
			return
		}
		if startGemTest(t, w, e) {
			for slot, it := range e.inv {
				if it == nil || it.ID != 13045 {
					continue
				}
				e.inv[slot] = w.newItem(g.Items[13065])
				if k := w.assistQuestKnowledge(e, e.assistTask); k == nil || k.Phase != "unconfirmed" || !strings.Contains(k.Next, "已确认") {
					t.Errorf("replaced group ticket %+v", k)
				}
				e.inv[slot] = it
				break
			}
			runGemTest(t, w, e, 0)
			gemEnd(t, w, e)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestGemPreparationList(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "gem-list", 5000, 45, 53)
	w.Enter(c, &fakeClient{})
	checked := false
	exChar(w, int(c.ID), func(e *entity) {
		equipGemTraveller(t, w, e)
		slot := -1
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			it := e.inv[i]
			if it != nil && (it.ID == 13065 || it.ID == 13064 || it.ID == 13062) {
				slot = i
				e.inv[i] = nil
			}
			if e.inv[i] == nil {
				e.inv[i] = w.newItem(g.Items[1507])
			}
		}
		a, _ := w.gemEntry(e)
		for _, part := range []string{"还差 5 格", w.assistFloorName(5000) + " 2 根", w.assistFloorName(4000) + " 1 根", w.assistFloorName(2000) + " 1 根"} {
			if !strings.Contains(a.Reason, part) {
				t.Errorf("missing %q in %q", part, a.Reason)
			}
		}
		if k := w.questKnowledgeFor(e, gemsID); k == nil || k.Next != a.Reason || k.Phase != "unconfirmed" {
			t.Errorf("prep guide %+v", k)
		}
		if slot < 0 {
			return
		}
		e.inv[slot] = w.newItem(g.Items[13045])
		a, _ = w.gemEntry(e)
		if !strings.Contains(a.Reason, w.assistFloorName(5000)+" 1 根") || w.countItem(e, 13045) != 1 {
			t.Errorf("partial ticket %s", a.Reason)
		}
		checked = true
	})
	if !checked || w.Panics() != 0 {
		t.Fatal("preparation check incomplete")
	}
}

func TestGemManualRequest(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "gem-manual", 5000, 45, 53)
	w.Enter(c, &fakeClient{})
	checked := false
	exChar(w, int(c.ID), func(e *entity) {
		equipGemTraveller(t, w, e)
		if !startGemTest(t, w, e) {
			return
		}
		task := e.assistTask
		before := w.assistQuestKnowledge(e, task)
		e.setEventNow(45)
		w.addItem(e.inv, w.newItem(g.Items[2764]))
		after := w.assistQuestKnowledge(e, task)
		if before == nil || before.Phase == "unconfirmed" || after == nil || after.Phase != "unconfirmed" || after.Next != "委托已变化，请核对结晶石" || w.countItem(e, 2764) != 1 {
			t.Errorf("manual request %+v -> %+v", before, after)
		}
		checked = true
	})
	if !checked || w.Panics() != 0 {
		t.Fatal("manual request check incomplete")
	}
}
