package world

import (
	"math/rand/v2"
	"testing"
	"time"
)

// The three Namida routes share a guarded bridge. Level alone is not
// enough to survive the native challenge, even with wild encounters off.
func prepareNamidaTeam(w *World, e *entity, pet *Pet) {
	w.rnd = rand.New(rand.NewPCG(2545, 1))
	e.char.Vital, e.char.Str, e.char.Tgh = 60, 60, 40
	e.char.HP, e.char.MP = w.maxHPMP(e)
	pet.Vital, pet.Str, pet.Tgh = 7500, 7500, 5200
	pet.HP = w.petMaxHP(pet)
}

func stepNamidaTrip(w *World, e *entity) bool {
	if e.fight == nil {
		return w.travelAIResident(e)
	}
	room := e.fight.room
	w.aiBattleCommands(e)
	w.tryResolve(room)
	return true
}

func TestResidentNamidaBridge(t *testing.T) {
	for _, ready := range []bool{true, false} {
		name := "unready"
		if ready {
			name = "ready"
		}
		t.Run(name, func(t *testing.T) {
			w, _, game := setup(t)
			guard := findNPC(t, w, "NPCEnemy", "sb_kinzo.arg")
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				p := w.aiActors.profiles[aiCompanionProfiles]
				e := w.placeAIActor(p, 200, 479, 503)
				e.char.Level, e.char.Charm, e.noenemy = 49, 100, 1
				w.addItem(e.inv, w.newItem(game.Items[2422]))
				pet := w.petAt(e, e.pets.Battle)
				pet.Level, pet.VariableAI = 45, 10000
				prepareNamidaTeam(w, e, pet)
				if !ready {
					e.char.HP = 1
				}
				now := w.now()
				w.now = func() time.Time { return now }
				route := residentNativeRouteByID("jaruga-namida-training")
				d := residentTrainingDestination{script: route, floor: route.Destination.Floor}
				r := p.resident
				const cross = 29
				w.startResidentNativeRoute(e, route, cross)
				for range 8 {
					now = now.Add(time.Second)
					e.stepTokens = 2
					w.travelResidentNativeRoute(e, d)
					if r.nativeRouteStep != cross || e.y > 506 {
						t.Errorf("advanced before a win at (%d,%d), step %d", e.x, e.y, r.nativeRouteStep)
						return
					}
					if r.nativeRouteFailures > 0 || r.nativeKinzoAttempted {
						break
					}
				}
				if e.x != 479 || e.y != 506 || r.nativeKinzoAttempted != ready || (!ready && (r.nativeRouteFailures == 0 || e.fight != nil || guard.hidden())) {
					t.Log("ready", kinzoBattle.ready(w, e), "danger", w.residentReadyForDangerRetry(e), "busy", e.busy(), "pet", pet.Level, pet.HP, "level", e.char.Level, "window", e.window != nil)
					t.Errorf("bridge (%d,%d) attempted=%t blocked=%d fight=%t hidden=%t", e.x, e.y, r.nativeKinzoAttempted, r.nativeRouteFailures, e.fight != nil, guard.hidden())
					return
				}
				if !ready {
					return
				}
				if e.fight == nil || e.fight.room.npc != guard {
					t.Error("guard challenge did not start")
					return
				}
				for n := 0; n < 60 && e.fight != nil; n++ {
					stepNamidaTrip(w, e)
				}
				if e.fight != nil || !guard.hidden() {
					t.Error("guard not defeated")
					return
				}
				for n := 0; n < 60 && r.nativeRouteStep == cross; n++ {
					now = now.Add(time.Second)
					e.stepTokens = 2
					w.travelResidentNativeRoute(e, d)
				}
				if r.nativeRouteStep != cross+1 || !nativeRouteWaypoint(route.Steps[cross]).reached(e.x, e.y) {
					t.Errorf("did not resume at south bank (%d,%d), step %d", e.x, e.y, r.nativeRouteStep)
				}
			})
		})
	}
}
