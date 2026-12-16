package world

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestSadonTrip(t *testing.T) {
	for _, ai := range []bool{false, true} {
		t.Run(fmt.Sprint(ai), func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "sadon", 1100, 48, 92)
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
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1100, 48, 92)
				}
				w.rnd = rand.New(rand.NewPCG(1551, 1))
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
				a, _ := w.sadonEntry(e)
				if ai {
					w.chooseResidentIntent(e)
					bid := residentSelectedBid(e.aiActor.resident.intent)
					if bid.Quest != sadonID || !w.runResidentScoredAction(e, bid) {
						t.Errorf("bid %s %s", bid.Goal, bid.Quest)
						return
					}
				} else if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: sadonID, ConfirmItems: a.MaterialIDs}); task == nil {
					t.Errorf("start %+v", out)
					return
				}
				task := e.assistTask
				fights, boss := 0, 0
				prev := sadonPhase(0)
				for range 9000 {
					if task.state != "running" {
						break
					}
					if task.sadon != prev {
						prev = task.sadon
						t.Log("stage", prev, e.floor, e.x, e.y)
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
				if task.state != "done" || !e.eventDone(13) || w.countItem(e, 2450) != 1 || boss != 3 || fights < 3 || e.char.Gold != 50000 {
					t.Errorf("state %+v detail %s at %d %d,%d phase %+v goal %+v fights %d gold %d", task.result(), task.detail, e.floor, e.x, e.y, task.sadon, task.goal, fights, e.char.Gold)
				}
			})
			if w.Panics() != 0 {
				t.Error("panic")
			}
		})
	}
}
func sadonEndCheck(t *testing.T, w *World, e *entity, gold int) {
	t.Helper()
	if !e.eventDone(13) || e.eventNow(13) || w.countItem(e, 2450) != 1 || w.hasItem(e, 2428) || w.hasItem(e, 2429) || w.hasItem(e, 2430) || w.hasItem(e, 2431) || e.char.Gold != gold || e.floor != 1112 {
		t.Errorf("wrong end state %d gold %d", e.floor, e.char.Gold)
	}
	if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: sadonID, ConfirmItems: []int{2428, 2429, 2430, 2431}}); task != nil {
		t.Error("repeated hand-in")
	}
}
func sadonAdvance(t *testing.T, w *World, e *entity, until sadonPhase, floor int) {
	t.Helper()
	task := e.assistTask
	now, clock := w.now(), w.now
	w.now = func() time.Time { return now }
	defer func() { w.now = clock }()
	for range 9000 {
		if task.state != "running" {
			break
		}
		if task.sadon == until && (floor == 0 || floor == e.floor) {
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
		}
	}
	if until != 0 || task.state != "done" {
		t.Errorf("expected %v %d at %d %d,%d %+v %+v", until, floor, e.floor, e.x, e.y, task.sadon, task.result())
	}
}

func TestSadonPlayerLogin(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "sadon-login", 1100, 48, 92)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, id, func(e *entity) {
		w.Rules.EncounterRate = 1
		rexSupplies(w, e)
		e.char.Level, e.char.Gold = 95, 5000
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.rnd = rand.New(rand.NewPCG(1551, 1))
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: sadonID, ConfirmItems: []int{2428, 2429, 2430, 2431}})
	for _, cp := range []struct {
		p     sadonPhase
		floor int
	}{{sadonOne, 10701}, {sadonTwo, 10702}, {sadonThree, 10704}, {sadonReturn, 10705}, {sadonReturn, 100}, {0, 0}} {
		exChar(w, id, func(e *entity) {
			if e.assistTask == nil {
				t.Error("lost run")
				return
			}
			sadonAdvance(t, w, e, cp.p, cp.floor)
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
			exChar(w, id, func(e *entity) { sadonEndCheck(t, w, e, 5000) })
			return
		}
		offer := waitAssistCheckpointOffer(t, w, cl)
		if offer == nil || offer.ID != sadonID || offer.Step != int(cp.p) {
			t.Fatalf("offer %v %+v", cp, offer)
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
		exChar(w, id, func(e *entity) {
			a, _ := w.sadonEntry(e)
			if task := e.assistTask; task == nil || task.resumed == nil || task.sadon != cp.p || task.goldRemaining != 0 || !sameIntSet(task.start.ConfirmItems, a.MaterialIDs) {
				t.Errorf("resume phase %v", cp)
			}
		})
	}
}

func TestSadonResidentReload(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "sadon.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for k, cp := range []struct {
		p     sadonPhase
		floor int
	}{{sadonTwo, 10702}, {sadonThree, 10704}, {sadonReturn, 100}, {0, 0}, {0, 0}} {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		defer w.Flush(8 * time.Second)
		w.rnd = rand.New(rand.NewPCG(1551, 1))
		w.Rules.EncounterRate = 1
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		if k == 0 {
			e := w.placeAIActor(profile, 1100, 48, 92)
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
			sadonEndCheck(t, w, e, 50000)
			if _, v := w.residentSadon(e); v != 0 {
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
		if bid.Quest != sadonID || !w.runResidentScoredAction(e, bid) {
			a, v := w.residentSadon(e)
			hp, _ := w.maxHPMP(e)
			t.Log(e.char.HP, hp, w.encounterHPReason(e, 65), w.countItem(e, 1507))
			if pet := w.petAt(e, e.pets.Battle); pet != nil {
				t.Log(pet.HP, w.petMaxHP(pet))
			}
			t.Fatalf("stage %d selected %s %s at %d %d,%d sadon %v %s", k, bid.Goal, bid.Quest, e.floor, e.x, e.y, v, a.Reason)
		}
		sadonAdvance(t, w, e, cp.p, cp.floor)
		if t.Failed() {
			return
		}
		for slot, it := range e.inv {
			if it != nil && sadonReserved(e, it.ID) && (!residentReservesQuestItem(e, it.ID) || w.residentJunk(e, slot) != nil || w.aiTradeItem(e, slot) != nil || w.bagJunk(e, slot, nil) != nil) {
				t.Errorf("unprotected %d", it.ID)
			}
		}
		w.saveAIActor(e)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
	}
}

func TestSadonHandIn(t *testing.T) {
	for _, mode := range []string{"no-footprints", "extra", "worn", "stale", "replace", "full"} {
		t.Run(mode, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "guard", 1112, 15, 15)
			w.Enter(c, &fakeClient{})
			exChar(w, int(c.ID), func(e *entity) {
				e.char.Level = 16
				e.setEventNow(13)
				add := func(id int) { w.addItem(e.inv, w.newItem(g.Items[id])) }
				for _, id := range []int{2428, 2429, 2430} {
					if mode != "replace" && mode != "full" || id == 2428 {
						add(id)
					}
				}
				switch mode {
				case "extra":
					add(2429)
				case "worn":
					e.inv[data.EquipSlot(g.Items[2428].Type)] = w.newItem(g.Items[2428])
				case "full":
					for w.freeBagSlots(e) > 0 {
						add(1206)
					}
				}
				a, p := w.sadonEntry(e)
				start := func(items []int) *playerAssistTask {
					task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: sadonID, ConfirmItems: items})
					return task
				}
				if mode == "extra" || mode == "worn" || mode == "full" {
					if a.Reason == "" || start(a.MaterialIDs) != nil || e.eventDone(13) {
						t.Error(a)
					}
					return
				}
				if mode == "replace" {
					if p != sadonReplace || !sameIntSet(a.MaterialIDs, []int{2428, 2429, 2430, 2431}) {
						t.Error(a)
						return
					}
					task := start(a.MaterialIDs)
					if task == nil {
						t.Error("no reissue")
						return
					}
					w.advanceAssistTask(e, task)
					if task.sadon != sadonTwo || w.countItem(e, 2431) != 1 || !w.hasItem(e, 2428) || !e.eventNow(13) {
						t.Error(task.result())
					}
					return
				}
				if p != sadonReturn || !sameIntSet(a.MaterialIDs, []int{2428, 2429, 2430}) || start([]int{2428, 2429, 2430, 2431}) != nil {
					t.Error(a)
					return
				}
				task := start(a.MaterialIDs)
				if task == nil {
					t.Error("no pledge")
					return
				}
				if mode == "stale" {
					add(2431)
					if w.assistTaskCheckpoint(e, task) != nil {
						t.Error("expanded consent")
					}
					w.advanceAssistTask(e, task)
					if task.state == "running" || w.hasItem(e, 2450) || !w.hasItem(e, 2431) || !w.hasItem(e, 2428) {
						t.Error("consumed unexpectedly")
					}
					return
				}
				gold := e.char.Gold
				w.advanceAssistTask(e, task)
				sadonEndCheck(t, w, e, gold)
			})
		})
	}
}

func TestSadonRetry(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "retry", 10701, 22, 51)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	exChar(w, id, func(e *entity) {
		e.char.Level = 16
		e.char.Gold = 5000
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.setEventNow(13)
		w.addItem(e.inv, w.newItem(g.Items[2431]))
		w.Rules.EncounterRate = 0
		w.rnd = rand.New(rand.NewPCG(1551, 1))
		a, _ := w.sadonEntry(e)
		task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: sadonID, ConfirmItems: a.MaterialIDs})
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
		if e.fight == nil || !task.sadonBattle || !w.hasItem(e, 2431) {
			t.Errorf("battle %+v", task.result())
			return
		}
		resolveSOTFight(w, e, false)
		if task.state != "paused" || task.reason != assistReasonBattleLost || task.sadonBattle || !w.hasItem(e, 2431) || w.hasItem(e, 2428) {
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
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ID: sadonID})
	exChar(w, id, func(e *entity) { sadonAdvance(t, w, e, 0, 0); sadonEndCheck(t, w, e, 5000) })
}

func TestSadonNoDrop(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "drop", 10701, 22, 51)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		w.Rules.DropRate = 0.0001
		w.Rules.EncounterRate = 0
		e.char.Level = 95
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.addItem(e.inv, w.newItem(g.Items[2431]))
		e.setEventNow(13)
		a, _ := w.sadonEntry(e)
		task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: sadonID, ConfirmItems: a.MaterialIDs})
		if task == nil {
			t.Error(out)
			return
		}
		w.advanceAssistTask(e, task)
		if !task.sadonBattle || e.fight == nil {
			t.Error(task.result())
			return
		}
		rexBattle(w, e)
		w.battleDone(e, e.battleScreenSeq)
		w.advanceAssistTask(e, task)
		if task.state == "running" || w.hasItem(e, 2428) || w.hasItem(e, 2450) || !w.hasItem(e, 2431) || !e.eventNow(13) {
			t.Error("skipped missing heirloom", task.result())
		}
		if _, p := w.sadonEntry(e); p != sadonOne {
			t.Error("wrong restart stage", p)
		}
	})
}

func TestSadonAlternateStarts(t *testing.T) {
	for _, start := range []struct {
		floor, x, y int
		active      bool
	}{{1000, 90, 98, false}, {1106, 17, 16, false}, {2000, 64, 58, true}} {
		w, db, g := setup(t)
		c := newChar(t, db, "start", start.floor, start.x, start.y)
		w.Enter(c, &fakeClient{})
		exChar(w, int(c.ID), func(e *entity) {
			e.char.Level = 16
			e.char.HP, e.char.MP = w.maxHPMP(e)
			w.Rules.EncounterRate = 0
			if start.active {
				e.setEventNow(13)
				w.addItem(e.inv, w.newItem(g.Items[2431]))
			}
			a, _ := w.sadonEntry(e)
			if task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: sadonID, ConfirmItems: a.MaterialIDs}); task == nil {
				t.Error(out)
				return
			}
			sadonAdvance(t, w, e, sadonOne, 10701)
			if w.countItem(e, 2431) != 1 || !e.eventNow(13) {
				t.Error("lost footprints")
			}
		})
	}
}

func TestSadonResidentCare(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 10701, 22, 51)
		e.char.Level = 90
		hp, mp := w.maxHPMP(e)
		e.char.HP, e.char.MP = hp*6/10, mp
		e.setEventNow(13)
		for _, id := range []int{2428, 2431, 1507} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		if _, v := w.residentSadon(e); v != 0 {
			t.Error("unsafe departure")
		}
		if !w.prepareAIResident(e) || w.belowEncounterHP(e, 65) || w.hasItem(e, 1507) || !w.hasItem(e, 2428) || !w.hasItem(e, 2431) {
			t.Error("field care failed")
		}
		if _, v := w.residentSadon(e); v <= 0 {
			t.Error("not ready after recovery")
		}
		if w.equipResidentLoot(e) || w.countItem(e, 2428) != 1 {
			t.Error("equipped hand-in")
		}
	})
}

func TestSadonBattleLogin(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "rejoin", 1112, 15, 15)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 0
		e.char.Level, e.char.Gold = 95, 5000
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
		e.char.HP, e.char.MP = w.maxHPMP(e)
		a, p := w.sadonEntry(e)
		task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: sadonID, ConfirmItems: a.MaterialIDs})
		if task == nil || p != sadonBegin {
			t.Error(out)
			return
		}
		// Obtain the footprint from the elder and the first treasure through
		// settlement so both are in the persisted inventory before disconnect.
		sadonAdvance(t, w, e, sadonTwo, 10703)
		if t.Failed() {
			return
		}
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		for range 2000 {
			if e.fight != nil || task.state != "running" {
				break
			}
			e.stepTokens = 2
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		if !task.sadonBattle || e.fight == nil || w.hasItem(e, 2429) {
			t.Error("expected unsettled encounter")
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
	offer := waitAssistCheckpointOffer(t, w, cl)
	if offer == nil || offer.ID != sadonID || offer.Step != int(sadonTwo) {
		t.Fatalf("wrong battle checkpoint %+v", offer)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	exChar(w, id, func(e *entity) {
		if e.assistTask == nil || e.assistTask.resumed == nil || w.hasItem(e, 2429) || !w.hasItem(e, 2428) {
			a, p := w.sadonEntry(e)
			t.Errorf("bad resume phase %d reason %s floor %d inventory %d %d %d", p, a.Reason, e.floor, w.countItem(e, 2431), w.countItem(e, 2428), w.countItem(e, 2429))
			return
		}
		sadonAdvance(t, w, e, 0, 0)
		sadonEndCheck(t, w, e, 5000)
	})
}
