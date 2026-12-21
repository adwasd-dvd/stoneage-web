package world

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func rexBattle(w *World, e *entity) {
	for range 100 {
		if e.fight == nil {
			return
		}
		f := e.fight
		if isResident(e) {
			w.aiBattleCommands(e)
		} else if flee, _ := w.playerAssistWildPolicy(e, f.room.practiceArea); flee {
			f.cmd = &battle.Command{Kind: battle.Escape, Target: -1}
		} else {
			for _, foe := range f.b.F {
				if foe.Alive() && foe.Enemy() {
					f.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
					break
				}
			}
		}
		skipPlayerPetTurn(e)
		w.tryResolve(f.room)
	}
}

func rexSupplies(w *World, e *entity) {
	for range 8 {
		w.addItem(e.inv, w.newItem(w.game.Items[1507]))
	}
	if !isResident(e) {
		e.assist.fieldRecovery = basicResidentFieldRecovery()
	}
}

func TestRexTrip(t *testing.T) {
	for _, ai := range []bool{false, true} {
		t.Run(fmt.Sprint(ai), func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "rex", 5106, 19, 36)
			cl := &fakeClient{}
			if !ai {
				w.Enter(c, cl)
			}
			w.Do(func() {
				e := w.players[int(c.ID)]
				if ai {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 5106, 19, 36)
				}
				w.rnd = rand.New(rand.NewPCG(1544, 1))
				w.Rules.EncounterRate = 1
				if ai {
					pet := w.petAt(e, e.pets.Battle)
					for pet.Level < 90 {
						if w.petGainExp(e, pet, g.Battle.NextLevelExp(pet.Level)) != 1 {
							t.Error("pet")
							return
						}
					}
					pet.HP = w.petMaxHP(pet)
				}
				rexSupplies(w, e)
				e.char.Level, e.char.Gold = 95, 50000
				e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
				e.char.HP, e.char.MP = w.maxHPMP(e)
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				a, _ := w.rexEntry(e)
				if ai {
					w.chooseResidentIntent(e)
					bid := residentSelectedBid(e.aiActor.resident.intent)
					if bid.Quest != rexID || !w.runResidentScoredAction(e, bid) {
						t.Errorf("bid %s %s", bid.Goal, bid.Quest)
						return
					}
				} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: rexID, ConfirmItems: a.MaterialIDs}); task == nil {
					t.Errorf("start %+v", out)
					return
				}
				task := e.assistTask
				fights, boss := 0, 0
				for range 4000 {
					if task.state != "running" {
						break
					}
					now = now.Add(time.Second)
					e.stepTokens = 2
					w.advanceAssistTask(e, task)
					if e.fight != nil {
						fights++
						if e.fight.room.npc != nil {
							boss++
						}
						rexBattle(w, e)
					}
					if ai {
						w.stepResidentSharedAssist(e)
					}
				}
				hp, _ := w.maxHPMP(e)
				t.Log(e.char.HP, hp, w.encounterHPReason(e, 65))
				t.Logf("fights=%d boss=%d", fights, boss)
				if task.state != "done" || !e.eventDone(27) || w.countItem(e, 2527) != 1 || boss != 1 || fights < 2 || e.char.Gold != 50000 {
					t.Errorf("state %+v detail %s at %d %d,%d phase %+v goal %+v fights %d gold %d", task.result(), task.detail, e.floor, e.x, e.y, task.rex, task.goal, fights, e.char.Gold)
				}
			})
			if w.Panics() != 0 {
				t.Error("panic")
			}
		})
	}
}
func rexEndCheck(t *testing.T, w *World, e *entity, gold int) {
	t.Helper()
	if !e.eventDone(27) || e.eventNow(27) || w.countItem(e, 2527) != 1 || w.hasItem(e, 2533) || w.hasItem(e, 2535) || w.hasItem(e, 2536) || e.char.Gold != gold || e.floor != 31805 {
		t.Errorf("wrong end state %d gold %d", e.floor, e.char.Gold)
	}
	if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: rexID, ConfirmItems: []int{2533}}); task != nil {
		t.Error("repeated hand-in")
	}
}
func rexAdvance(t *testing.T, w *World, e *entity, until rexPhase, floor int) {
	t.Helper()
	task := e.assistTask
	now, clock := w.now(), w.now
	w.now = func() time.Time { return now }
	defer func() { w.now = clock }()
	for range 3000 {
		if task.state != "running" {
			break
		}
		if task.rex == until && (floor == 0 || floor == e.floor) {
			return
		}
		now = now.Add(time.Second)
		e.stepTokens = 2
		if isResident(e) {
			w.advanceAssistTask(e, task)
			w.stepResidentSharedAssist(e)
		} else {
			w.tickPlayerAssistTasks()
		}
		if e.fight != nil {
			rexBattle(w, e)
			// Let the simulated client acknowledge the matching settlement.
			if !isResident(e) && e.fight == nil {
				w.battleDone(e, e.battleScreenSeq)
			}
		}
	}
	if until != 0 || task.state != "done" {
		t.Errorf("expected %v %d at %d %d,%d %+v %+v", until, floor, e.floor, e.x, e.y, task.rex, task.result())
	}
}

func TestRexPlayerLogin(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "rex-login", 5106, 19, 36)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, id, func(e *entity) {
		w.Rules.EncounterRate = 1
		rexSupplies(w, e)
		e.char.Level, e.char.Gold = 95, 5000
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.rnd = rand.New(rand.NewPCG(1544, 1))
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: rexID, ConfirmItems: []int{2536, 2534, 2535, 2533}})
	for _, cp := range []struct {
		p     rexPhase
		floor int
	}{{rexLicense, 0}, {rexMining, 31803}, {rexSwap, 0}, {rexDuel, 0}, {rexFinish, 0}, {0, 0}} {
		exChar(w, id, func(e *entity) {
			if e.assistTask == nil {
				t.Error("lost run")
				return
			}
			rexAdvance(t, w, e, cp.p, cp.floor)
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
		if cp.p == 0 {
			exChar(w, id, func(e *entity) { rexEndCheck(t, w, e, 5000) })
			return
		}
		offer := waitAssistCheckpointOffer(t, w, cl)
		if offer == nil || offer.ID != rexID || offer.Step != int(cp.p) {
			t.Fatalf("offer %v %+v", cp, offer)
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
		exChar(w, id, func(e *entity) {
			a, _ := w.rexEntry(e)
			if task := e.assistTask; task == nil || task.resumed == nil || task.rex != cp.p || task.goldRemaining != 0 || !sameIntSet(task.start.ConfirmItems, a.MaterialIDs) {
				t.Errorf("resume phase %v", cp)
			}
		})
	}
}

func TestRexResidentReload(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "rex.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for k, cp := range []struct {
		p     rexPhase
		floor int
	}{{rexMining, 31803}, {rexDuel, 0}, {rexFinish, 0}, {0, 0}, {0, 0}} {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		w.rnd = rand.New(rand.NewPCG(1544, 1))
		w.Rules.EncounterRate = 1
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		if k == 0 {
			e := w.placeAIActor(profile, 5106, 19, 36)
			pet := w.petAt(e, e.pets.Battle)
			if pet == nil {
				t.Fatal("starter")
			}
			for e.char.Level < 90 {
				if w.gainExp(e, g.Battle.NextLevelExp(e.char.Level)) != 1 {
					t.Fatal("level")
				}
			}
			for pet.Level < 90 {
				if w.petGainExp(e, pet, g.Battle.NextLevelExp(pet.Level)) != 1 {
					t.Fatal("pet level")
				}
			}
			pet.HP = w.petMaxHP(pet)
			e.char.HP, e.char.MP = w.maxHPMP(e)
			rexSupplies(w, e)
			e.char.Gold = 50000
		} else {
			w.startAIResident(profile)
		}
		e := profile.entity
		if e == nil {
			t.Fatal("resident missing")
		}
		if k == 4 {
			rexEndCheck(t, w, e, 50000)
			if _, v := w.residentRex(e); v != 0 {
				t.Error("completed quest reconsidered")
			}
			return
		}
		// Run the field preparation used by stepAIResident before ranking.
		for attempts := 0; attempts < 8 && w.belowEncounterHP(e, 65); attempts++ {
			if !w.prepareAIResident(e) {
				break
			}
		}
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(e.aiActor.resident.intent)
		if bid.Quest != rexID || !w.runResidentScoredAction(e, bid) {
			a, v := w.residentRex(e)
			hp, _ := w.maxHPMP(e)
			t.Log(e.char.HP, hp, w.encounterHPReason(e, 65), w.countItem(e, 1507))
			if pet := w.petAt(e, e.pets.Battle); pet != nil {
				t.Log(pet.HP, w.petMaxHP(pet))
			}
			t.Fatalf("stage %d selected %s %s at %d %d,%d rex %v %s", k, bid.Goal, bid.Quest, e.floor, e.x, e.y, v, a.Reason)
		}
		rexAdvance(t, w, e, cp.p, cp.floor)
		if t.Failed() {
			return
		}
		for slot, it := range e.inv {
			if it != nil && rexReserved(it.ID) && (w.residentJunk(e, slot) != nil || w.aiTradeItem(e, slot) != nil || w.bagJunk(e, slot, nil) != nil) {
				t.Errorf("unprotected %d", it.ID)
			}
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
	}
}

func TestRexGuards(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "guard", 31805, 19, 22)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Level, e.char.Gold = 30, 5000
		a, _ := w.rexEntry(e)
		if a.Reason != "" || !sameIntSet(a.MaterialIDs, []int{2536, 2534, 2535, 2533}) {
			t.Error(a)
			return
		}
		reject := func(items []int) {
			if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: rexID, ConfirmItems: items}); task != nil || e.eventNow(27) || e.char.Gold != 5000 || w.hasItem(e, 2527) {
				t.Error("unexpected start")
			}
		}
		reject([]int{2533})
		e.char.Level = 29
		reject(a.MaterialIDs)
		e.char.Level = 30
		e.party = &party{slots: [partyMax]*entity{e, {}}}
		reject(a.MaterialIDs)
		e.party = nil
		for w.freeBagSlots(e) > 0 {
			w.addItem(e.inv, w.newItem(g.Items[1206]))
		}
		reject(a.MaterialIDs)
	})
}

func TestRexNoReissue(t *testing.T) {
	for _, hero := range []bool{false, true} {
		w, db, g := setup(t)
		c := newChar(t, db, "hero", 31805, 19, 22)
		w.Enter(c, &fakeClient{})
		exChar(w, int(c.ID), func(e *entity) {
			e.char.Level, e.char.Gold = 90, 5000
			e.setEventDone(27)
			if hero {
				for _, id := range []int{2391, 2393} {
					w.addItem(e.inv, w.newItem(g.Items[id]))
				}
			}
			if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: rexID, ConfirmItems: []int{2533}, ConfirmGold: true, GoldLimit: 1000}); task != nil || e.char.Gold != 5000 || w.hasItem(e, 2527) || w.hasItem(e, 2394) || w.hasItem(e, 2391) != hero {
				t.Error("unwanted reissue or hero exchange")
			}
		})
	}
}

func TestRexRetry(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "retry", 31805, 25, 23)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	exChar(w, id, func(e *entity) {
		e.char.Level = 30
		e.char.Gold = 5000
		e.char.HP, e.char.MP = w.maxHPMP(e)
		for key, h := range g.Elders {
			if h.Floor == 5106 {
				e.char.Elder = key
				break
			}
		}
		if w.elderPos(e).Floor != 5106 {
			t.Error("missing Dana record point")
			return
		}
		e.setEventNow(27)
		w.addItem(e.inv, w.newItem(g.Items[2535]))
		w.Rules.EncounterRate = 0
		w.rnd = rand.New(rand.NewPCG(1544, 1))
		a, _ := w.rexEntry(e)
		task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: rexID, ConfirmItems: a.MaterialIDs})
		if task == nil {
			t.Error(out)
			return
		}
		for range 4 {
			w.advanceAssistTask(e, task)
			if e.fight != nil {
				break
			}
		}
		if e.fight == nil || !task.rexChallenged || !w.hasItem(e, 2535) {
			t.Errorf("battle %+v", task.result())
			return
		}
		resolveSOTFight(w, e, false)
		if task.state != "paused" || task.reason != assistReasonBattleLost || task.rexChallenged || !w.hasItem(e, 2535) || w.hasItem(e, 2533) {
			t.Errorf("defeat %+v at %d", task.result(), e.floor)
			return
		}
		e.char.Level = 95
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
		e.char.HP, e.char.MP = w.maxHPMP(e)
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ID: rexID})
	exChar(w, id, func(e *entity) { rexAdvance(t, w, e, 0, 0); rexEndCheck(t, w, e, 5000) })
}

func TestRexRecoveryPause(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "rest", 31803, 20, 17)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		w.Rules.EncounterRate = 1
		e.char.Level = 65
		e.setEventNow(27)
		w.addItem(e.inv, w.newItem(g.Items[2536]))
		e.assist.fieldRecovery.setEncounterThresholds(70, 90)
		hp, _ := w.maxHPMP(e)
		e.char.HP = hp / 2
		a, _ := w.rexEntry(e)
		task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: rexID, ConfirmItems: a.MaterialIDs})
		if task == nil {
			t.Error(out)
			return
		}
		w.advanceAssistTask(e, task)
		if task.state != "paused" || task.resume.encounterHP != 90 || e.fight != nil {
			t.Error(task.result())
			return
		}
		e.char.HP = hp * 8 / 10
		w.advanceAssistTask(e, task)
		if task.state != "paused" {
			t.Error("resumed too early")
		}
		e.char.HP = hp
		w.advanceAssistTask(e, task)
		if task.state != "running" || !w.hasItem(e, 2536) {
			t.Error("lost progress")
		}
	})
}

// A winning party may still miss the drop. Use a sub-per-mille multiplier
// to exercise the original NPC's unconditional ticket collection on victory.
func TestRexWinWithoutDeed(t *testing.T) {
	for _, spare := range []bool{false, true} {
		w, db, g := setup(t)
		c := newChar(t, db, "spare", 31805, 25, 23)
		w.Enter(c, &fakeClient{})
		exChar(w, int(c.ID), func(e *entity) {
			e.char.Level, e.char.Gold = 95, 5000
			e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
			e.char.HP, e.char.MP = w.maxHPMP(e)
			e.setEventNow(27)
			w.addItem(e.inv, w.newItem(g.Items[2535]))
			if spare {
				w.addItem(e.inv, w.newItem(g.Items[2534]))
			}
			w.Rules.EncounterRate = 0
			w.Rules.DropRate = 0.0001
			w.rnd = rand.New(rand.NewPCG(1544, 1))
			start := func(items []int) *playerAssistTask {
				task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: rexID, ConfirmItems: items})
				if task == nil {
					t.Error(out)
				}
				return task
			}
			task := start([]int{2535, 2533})
			if task == nil {
				return
			}
			w.advanceAssistTask(e, task)
			if !task.rexChallenged || e.fight == nil {
				t.Error(task.result())
				return
			}
			rexBattle(w, e)
			if !w.battleScreenOpen(e) {
				t.Error("missing settlement screen")
				return
			}
			w.battleDone(e, e.battleScreenSeq)
			w.advanceAssistTask(e, task)
			if task.state == "running" || w.hasItem(e, 2533) || w.hasItem(e, 2535) || e.eventDone(27) || !e.eventNow(27) {
				t.Errorf("missing drop %+v", task.result())
				return
			}
			a, p := w.rexEntry(e)
			if !spare {
				if p != rexLicense || !sameIntSet(a.MaterialIDs, []int{2536, 2534, 2535, 2533}) {
					t.Error(a)
				}
				return
			}
			if p != rexSwap || !sameIntSet(a.MaterialIDs, []int{2534, 2535, 2533}) {
				t.Error(a)
				return
			}
			if start(a.MaterialIDs) == nil {
				return
			}
			rexAdvance(t, w, e, rexDuel, 31805)
			if !w.hasItem(e, 2535) || w.hasItem(e, 2534) || w.hasItem(e, 2536) || e.char.Gold != 5000 {
				t.Error("failed to register with spare ore")
			}
		})
	}
}

func TestRexSpareOreConsent(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "consent", 31805, 34, 23)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Level = 65
		e.setEventNow(27)
		w.addItem(e.inv, w.newItem(g.Items[2534]))
		task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: rexID, ConfirmItems: []int{2534, 2535, 2533}})
		if task == nil || w.assistTaskCheckpoint(e, task) == nil {
			t.Error(out)
			return
		}
		w.addItem(e.inv, w.newItem(g.Items[2536]))
		if w.assistTaskCheckpoint(e, task) != nil {
			t.Error("new hand-in added to checkpoint")
		}
		w.advanceAssistTask(e, task)
		if task.state == "running" || !w.hasItem(e, 2534) || !w.hasItem(e, 2536) || w.hasItem(e, 2535) {
			t.Error("spent unconfirmed permit")
		}
	})
}

func TestRexFieldPreparation(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 31805, 26, 25)
		e.char.Level = 90
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pet := w.petAt(e, e.pets.Battle)
		pet.HP = w.petMaxHP(pet) * 6 / 10
		e.setEventNow(27)
		w.addItem(e.inv, w.newItem(g.Items[2533]))
		if _, v := w.residentRex(e); v != 0 {
			t.Error("low HP should not start")
		}
		w.addItem(e.inv, w.newItem(g.Items[1507]))
		if !w.prepareAIResident(e) || w.belowEncounterHP(e, 65) || !w.hasItem(e, 2533) || w.hasItem(e, 1507) {
			t.Error("expected field ration before hand-in")
		}
		if a, v := w.residentRex(e); v <= 0 || !sameIntSet(a.MaterialIDs, []int{2533}) {
			t.Error("not ready after recovery")
		}
	})
}

// A deployed pet also needs an order before tryResolve will advance.
// Match BattlePetCommand with a negative skill, leaving the player's attack intact.
func skipPlayerPetTurn(e *entity) {
	f := e.fight
	if !isResident(e) && f != nil && f.pet >= 0 && f.petCmd == nil && f.b.F[f.slot+5].Alive() {
		f.petCmd = &battle.Command{Kind: battle.None}
	}
}
