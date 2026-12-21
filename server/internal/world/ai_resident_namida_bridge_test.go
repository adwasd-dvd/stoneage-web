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

func TestResidentNamidaBridgePetRecovery(t *testing.T) {
	for _, mode := range []string{
		"readyAfterDose", "partial", "joinedAfterDose", "defeatAfterDose",
		"party", "recentDefeat", "fragile", "attempted", "reward", "injuredResident",
	} {
		t.Run(mode, func(t *testing.T) {
			w, _, game := setup(t)
			guard := findNPC(t, w, "NPCEnemy", "sb_kinzo.arg")
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				p := w.aiActors.profiles[aiCompanionProfiles]
				e := w.placeAIActor(p, 200, 479, 506)
				e.char.Level, e.char.Charm, e.noenemy = 49, 100, 1
				e.inv = &inventory{}
				w.addItem(e.inv, w.newItem(game.Items[2422]))
				ration := w.newItem(game.Items[1612])
				ration.QuestReward = mode == "reward"
				w.addItem(e.inv, ration)
				if mode == "partial" {
					w.addItem(e.inv, w.newItem(game.Items[1612]))
				}
				pet := w.petAt(e, e.pets.Battle)
				pet.Level, pet.VariableAI = 45, 10000
				prepareNamidaTeam(w, e, pet)
				now := w.now()
				w.now = func() time.Time { return now }
				route := residentNativeRouteByID("jaruga-namida-training")
				d := residentTrainingDestination{script: route, floor: route.Destination.Floor}
				r := p.resident
				const cross = 29
				w.startResidentNativeRoute(e, route, cross)
				join := func() { e.party = &party{slots: [partyMax]*entity{e}} }
				down := func() { r.downGuard.noteFloorDown(e.floor, now) }
				switch mode {
				case "party":
					join()
				case "recentDefeat":
					down()
				case "attempted":
					r.nativeKinzoAttempted = true
				case "injuredResident":
					e.char.HP = 1
				case "fragile":
					pet = w.petFromEnemy(w.game.Battle.Enemies[1])
					pet.Owner, pet.Level, pet.VariableAI = e.char.ID, 1, 10000
					pet.HP = w.petMaxHP(pet)
					e.pets.Pets[e.pets.Battle] = pet
					if !w.residentReadyForDangerRetry(e) || w.kinzoFightReady(e) {
						t.Error("expected a healthy pet unable to survive retaliation")
						return
					}
				}
				pet.HP = (w.petMaxHP(pet)*9+9)/10 - 1
				if mode == "partial" {
					pet.HP = w.petMaxHP(pet) * 4 / 5
				}
				hp, human, gold, count := pet.HP, e.char.HP, e.char.Gold, w.countItem(e, 1612)
				defer func() {
					st := &w.aiActors.workLedgerStats
					if st.ResumeQueued != 0 || st.Resumed != 0 || st.ResumeFailed != 0 ||
						st.Model.DispatchByAction.Buy != 0 || st.Model.ForumTraining.Practice != (ledgerTrainingStages{}) {
						t.Error("local recovery credited a model action or ledger handback")
					}
				}()
				step := func() {
					now = now.Add(time.Second)
					e.stepTokens = 2
					w.travelResidentNativeRoute(e, d)
				}
				onBank := func() bool {
					return r.nativeRouteID == route.ID && r.nativeRouteStep == cross && !r.returning &&
						e.floor == 200 && e.x == 479 && e.y == 506 && !guard.hidden() && w.petAt(e, e.pets.Battle) == pet
				}
				step()
				if !onBank() || e.fight != nil || r.nativeKinzoAttempted != (mode == "attempted") ||
					e.char.Gold != gold || e.char.HP != human {
					t.Error("first action changed the route, challenged or spent unrelated resources")
					return
				}
				switch mode {
				case "readyAfterDose", "partial", "joinedAfterDose", "defeatAfterDose":
					if !r.nativeKinzoPetTreated || pet.HP <= hp || w.countItem(e, 1612) != count-1 || r.nativeRouteFailures != 0 {
						t.Error("expected a single recovery action without a failed attempt")
						return
					}
				default:
					if r.nativeKinzoPetTreated || pet.HP != hp || w.countItem(e, 1612) != count || r.nativeRouteFailures != 1 {
						t.Error("ineligible team should wait without using a ration")
					}
					return
				}
				if kinzoBattle.ready(w, e) != (mode != "partial") {
					t.Error("unexpected readiness after one dose")
					return
				}
				switch mode {
				case "joinedAfterDose":
					join()
				case "defeatAfterDose":
					down()
				}
				step()
				if !onBank() || w.countItem(e, 1612) != count-1 {
					t.Error("advanced or consumed a second dose before victory")
					return
				}
				if mode != "readyAfterDose" {
					if e.fight != nil || r.nativeKinzoAttempted || r.nativeRouteFailures != 1 {
						t.Error("did not recheck actual eligibility")
					}
					return
				}
				if !r.nativeKinzoAttempted || e.fight == nil || e.fight.room.npc != guard {
					t.Error("expected a native challenge on the next action")
					return
				}
				for n := 0; n < 60 && e.fight != nil; n++ {
					stepNamidaTrip(w, e)
				}
				if e.fight != nil || !guard.hidden() {
					t.Error("guard was not defeated")
					return
				}
				for n := 0; n < 60 && r.nativeRouteStep == cross; n++ {
					step()
				}
				if r.nativeRouteStep != cross+1 || r.nativeRouteID != route.ID || !nativeRouteWaypoint(route.Steps[cross]).reached(e.x, e.y) {
					t.Error("did not reach the original checkpoint after victory")
				}
			})
		})
	}
}
