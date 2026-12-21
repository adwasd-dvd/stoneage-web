package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentTrainingPassSpace(t *testing.T) {
	for _, tc := range []struct {
		free       int
		pass, herb bool
	}{{3, false, false}, {4, false, false}, {5, false, false}, {4, true, false}, {4, false, true}, {3, true, true}} {
		free := tc.free
		t.Run(itoa(free), func(t *testing.T) {
			w, _, game := setupWithGame(t, namidaRouteGame(t, false))
			finished := false
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.EnableResidentGoalSegments()
				p := w.aiActors.profiles[aiCompanionProfiles]
				e := w.placeAIActor(p, fishingOutskirts, 114, 662)
				e.char.Level, e.char.HP, e.char.Gold, e.char.Charm = 53, -1, 1000, 0
				pet := w.petAt(e, e.pets.Battle)
				pet.Level, pet.VariableAI = 45, 10000
				// This route crosses Kinzo's guarded bridge. Supply a team
				// capable of winning while keeping the bag and fare unchanged.
				e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 200, 200, 200, 80
				pet.Vital, pet.Str, pet.Tgh, pet.Dex = 8500, 8500, 8500, 6000
				pet.HP = w.petMaxHP(pet)
				e.noenemy = 1 << 30
				now := w.now()
				w.now = func() time.Time { return now }
				p.resident.training.known = map[int]residentTrainingSample{-31401: {UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1}}
				e.inv = &inventory{}
				for slot := data.EquipSlots; slot < data.ItemSlots-free; slot++ {
					e.inv[slot] = &Item{ID: 1500, QuestReward: true}
				}
				gold := 800
				if tc.pass {
					e.inv[data.EquipSlots] = w.newItem(game.Items[2422])
					gold = 1000
				}
				if tc.herb {
					e.inv[data.EquipSlots+1] = w.newItem(game.Items[waterBreathHerb])
				}
				d, ok := w.residentNativeTrainingDestination(e)
				if free < 5 && !tc.pass && !tc.herb {
					if ok || e.char.Gold != 1000 || e.assistTask != nil || w.freeBagSlots(e) != free {
						t.Error("left too early")
					}
					w.aiActors.goalSegments = false
					if d, ok := w.residentNativeTrainingDestination(e); !ok || d.script.ID != "jaruga-namida-training" {
						t.Error("changed native-only route")
					}
					finished = true
					return
				}
				if !ok {
					t.Error("should have room for remaining supplies")
					return
				}
				if d.script.ID != "jaruga-namida-training" || !w.travelResidentNativeRoute(e, d) || p.resident.sharedAssist == nil {
					t.Errorf("no shared route %s %v", d.script.ID, p.goal)
					return
				}
				run := p.resident.sharedAssist
				for range 2500 {
					if run.task.state != "running" {
						break
					}
					if area := game.Battle.AreaAt(e.floor, e.x, e.y); area != nil && area.Index == 996 {
						break
					}
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if e.fight != nil {
						room := e.fight.room
						w.aiBattleCommands(e)
						if e.fight != nil {
							w.tryResolve(room)
						}
						continue
					}
					w.advanceAssistTask(e, run.task)
				}
				t.Logf("floor=%d gold=%d pass=%t free=%d state=%+v", e.floor, e.char.Gold, w.hasItem(e, 2422), w.freeBagSlots(e), run.task.result())
				if area := game.Battle.AreaAt(e.floor, e.x, e.y); area == nil || area.Index != 996 || run.task.state != "running" || e.char.Gold != gold || !w.hasItem(e, 2422) {
					t.Error("did not reach training area with one purchase")
				}
				finished = true
			})
			if !finished || w.Panics() != 0 {
				t.Error("world incomplete")
			}
		})
	}
}

func TestResidentTrainingPassSale(t *testing.T) {
	w, _, _ := setupWithGame(t, namidaRouteGame(t, false))
	done := false
	w.Do(func() {
		p, e, _, _ := bagFullResident(t, w)
		w.EnableResidentGoalSegments()
		w.placeOnFloor(e, fishingVillage, 91, 90, 0)
		e.char.Level, e.char.HP, e.char.Charm, e.char.Points = 53, -1, 100, 0
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 45, 10000
		pet.HP = w.petMaxHP(pet)
		p.resident.training.known = map[int]residentTrainingSample{-31401: {UnsafeUntil: w.now().Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1}}
		for i := data.ItemSlots - 3; i < data.ItemSlots; i++ {
			e.inv[i] = nil
		}
		keep := e.inv[data.EquipSlots]
		keep.QuestReward = true
		if need := w.residentRouteBagNeed(e); need != 5 {
			t.Errorf("wait ladder needs %d, want 5", need)
		}
		l, q := trainingOffer(t, w, e, residentBlockNoSpot, ledgerSellJunk)
		if q == nil {
			return
		}
		if q.training.route != "jaruga-namida-training" || q.training.fact.Recoverable != 2 || w.freeBagSlots(e) != 3 {
			t.Errorf("quote %+v", q.training.fact)
			return
		}
		if !w.applyResidentLedgerPlan(e, l, q) {
			t.Error("sale not applied")
			return
		}
		runResidentSupply(t, w, e)
		if w.freeBagSlots(e) != 5 || e.inv[data.EquipSlots] != keep {
			t.Error("sale did not preserve supplies")
		}
		done = true
	})
	if !done || w.Panics() != 0 {
		t.Error("sale incomplete")
	}
}
