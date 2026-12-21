package world

import (
	"math/rand/v2"
	"sa/server/internal/battle"
	"testing"
	"time"
)

func TestResidentBoraAdviceDoesNotBlockVillageReturn(t *testing.T) {
	t.Run("route cooldown", func(t *testing.T) { checkBoraReturn(t, false, false) })
	t.Run("full bag", func(t *testing.T) { checkBoraReturn(t, true, false) })
	t.Run("interrupted by wild battle", func(t *testing.T) { checkBoraReturn(t, true, true) })
}
func checkBoraReturn(t *testing.T, full, encounter bool) {
	t.Helper()
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		w.placeOnFloor(e, fishingOutskirts, 119, 663, 0)
		r := e.aiActor.resident
		r.training.gateLayover = false
		e.char.Level, e.char.Gold, e.char.Charm = 85, 2000, 100
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.LimitLevel = 85, 85
		pet.HP = w.petMaxHP(pet)
		if full {
			fillResidentBag(t, w, e, 3)
			if w.freeBagSlots(e) != 0 {
				t.Error("fixture requires full bag")
				return
			}
		} else {
			r.retryTrainingRoute = now.Add(time.Minute)
		}
		var bora bool
		for _, d := range residentTrainingDestinations {
			if d.name == "波拉岛普通区" {
				_, bora = w.residentTrainingAnchor(e, d)
			}
		}
		if !bora {
			t.Error("fixture must have a remote suggestion")
			return
		}
		if _, ok := w.residentNativeTrainingDestination(e); ok {
			t.Error("unexpected travel route")
			return
		}
		w.noteResidentStall(e, residentTrainingRouteStall, residentStallAttempt{Direction: "练级", Result: "无可达路线"})
		c, waiting := w.observeResidentWait(e, *now)
		if !waiting {
			t.Fatal("expected route wait")
		}
		start := c.since
		if encounter {
			w.Rules.EncounterRate = 1000
			e.cep = 120
		} else {
			e.noenemy = 1
		}
		*now = now.Add(5 * time.Second)
		e.stepTokens = 2
		if !w.seekResidentTraining(e) || !r.training.gateLayover {
			t.Errorf("stayed outside with goal %q", e.aiActor.goal)
			return
		}
		if e.floor != fishingOutskirts {
			t.Fatal("expected intermediate walking step")
		}
		if encounter {
			ft := e.fight
			if ft == nil || ft.room.practiceArea == nil {
				t.Fatal("expected a wild encounter on first step")
			}
			if ft.room.timer != nil {
				ft.room.timer.Stop()
			}
			// A later training encounter can have the same stale gate and destination.
			if w.residentEscapesWildEncounter(e, &fight{room: ft.room, b: ft.b, slot: ft.slot, pet: ft.pet}) {
				t.Error("mistook a separate training battle for the return trip")
			}
			if !w.residentEscapesWildEncounter(e, ft) {
				t.Fatal("missing solo travel policy")
			}
			r.training.gateLayover = false
			if w.residentEscapesWildEncounter(e, ft) {
				t.Error("would flee after return ended")
			}
			r.training.gateLayover = true
			e.party = &party{}
			if w.residentEscapesWildEncounter(e, ft) {
				t.Error("would leave party")
			}
			e.party = nil
			ft.room.npc = &entity{}
			if w.residentEscapesWildEncounter(e, ft) {
				t.Error("would flee NPC battle")
			}
			ft.room.npc = nil
			ft.b.Rnd = rand.New(rand.NewPCG(1, 1))
			for range 8 {
				w.aiBattleCommands(e)
				if ft.cmd == nil || ft.cmd.Kind != battle.Escape || ft.petCmd == nil || ft.petCmd.Kind != battle.Guard {
					t.Fatalf("travel commands: player=%v pet=%v", ft.cmd, ft.petCmd)
				}
				*now = now.Add(30 * time.Second)
				w.tryResolve(ft.room)
				if ft.room.timer != nil {
					ft.room.timer.Stop()
				}
				if e.fight == nil {
					break
				}
			}
			if e.fight != nil || !ft.b.F[ft.slot].Escaped || !r.training.gateLayover {
				t.Fatal("did not escape into the original trip")
			}
			w.Rules.EncounterRate = 0
		}
		for range 12 {
			if _, ok := w.observeResidentWait(e, *now); !ok || !c.since.Equal(start) {
				t.Errorf("lost original wait on floor %d", e.floor)
				return
			}
			if e.floor == fishingVillage {
				break
			}
			*now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepResidentGateLayover(e)
		}
		if e.floor != fishingVillage || !r.training.gateRecheck.After(*now) {
			t.Errorf("no native return or recheck, floor %d at %d,%d fight=%v layover=%v", e.floor, e.x, e.y, e.fight != nil, r.training.gateLayover)
		}
	})
	if w.Panics() != 0 {
		t.Error("panic during village return")
	}
}
