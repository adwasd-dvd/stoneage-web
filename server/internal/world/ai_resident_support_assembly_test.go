package world

import (
	"testing"
	"time"
)

func TestResidentSupportAssemblyUsesTwoHelpersAndNativeRoute(t *testing.T) {
	t.Run("village", func(t *testing.T) { testResidentSupportAssembly(t, false, false) })
	t.Run("outskirts", func(t *testing.T) { testResidentSupportAssembly(t, true, false) })
	t.Run("giiru", func(t *testing.T) { testResidentSupportAssembly(t, true, true) })
}

func testResidentSupportAssembly(t *testing.T, outdoors, sea bool) {
	t.Helper()
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		roster := w.aiActors.profiles[aiCompanionProfiles:]
		leader := roster[0]
		r := leader.resident
		exit := r.circuit.leaveVillage[r.doorOffset]
		landing, ok := game.WarpAt(r.circuit.villageFloor, exit.x, exit.y)
		if !ok {
			t.Fatal("no original fishing village exit")
		}
		floor, x, y := r.circuit.villageFloor, exit.x-2, exit.y
		if outdoors {
			floor, x, y = fishingOutskirts, landing.ToX, landing.ToY
		}
		if sea {
			x, y = 238, 606
		}
		e := w.placeAIActor(leader, floor, x, y)
		if e == nil {
			t.Fatal("could not place resident leader")
		}
		next := [2]*entity{}
		for i := range next {
			for dx := -4; dx <= 1; dx++ {
				x, y := e.x+dx+i, e.y-2-i
				if w.aiWalkable(e.floor, x, y) && len(w.searchAIResidentPath(e, e.x, e.y, aiWaypoint{x: x, y: y, radius: 1}, 12)) > 0 {
					next[i] = w.placeAIActor(roster[i+1], e.floor, x, y)
					break
				}
			}
			if next[i] == nil {
				t.Error("no second or third resident could walk to the village rendezvous")
				return
			}
		}
		now := w.now()
		w.now = func() time.Time { return now }
		for _, p := range []*entity{e, next[0], next[1]} {
			p.char.Level, p.char.HP, p.char.Gold, p.char.Charm = 53, -1, 2000, 100
			p.char.Vital, p.char.Str, p.char.Tgh, p.char.Dex = 100, 150, 120, 100
			p.setEventDone(4)
			p.noenemy = 1
			p.aiActor.resident.intent = residentIntent{}
			pet := w.petAt(p, p.pets.Battle)
			pet.Level, pet.VariableAI = 45, 10000
			pet.HP = w.petMaxHP(pet)
			p.pets.Ride = -1
		}
		previous := w.residentTrainingLoadout(e)
		encounter, expectedRoute := 996, "jaruga-namida-training"
		if sea {
			encounter, expectedRoute = 478, "giiru-danna-training"
		}
		r.training.known = map[int]residentTrainingSample{encounter: {UnsafeLoadout: &previous, UnsafeUntil: now.Add(time.Hour)}}
		if sea {
			// The observed party chose Giiru after ruling out the other routes.
			for _, destination := range residentTrainingDestinations {
				route := destination.script
				if route != nil && route.ID != expectedRoute {
					r.training.known[route.Destination.Encounter] = residentTrainingSample{
						Level: e.char.Level, Avoid: true, Until: now.Add(time.Hour),
					}
				}
			}
		}
		for _, peer := range next {
			if w.residentTrainingSupportAttack(peer, previous) >= previous.requiredSupport() {
				t.Error("the fixture must require help from both residents")
				return
			}
		}
		// This character is seeking a land route to Namida; a recent
		// personal sea failure is still in effect even with company.
		if !sea {
			r.training.known[-31401] = residentTrainingSample{UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 5}
		}
		probe := *e
		if !outdoors {
			probe.floor, probe.x, probe.y = landing.ToFloor, landing.ToX, landing.ToY
		}
		if sea {
			partner := next[1]
			savedGold := partner.char.Gold
			partner.char.Gold = w.residentCashReserve(partner) + 299
			id, viable := w.residentSupportAssemblyRoute(&probe, next)
			partner.char.Gold = savedGold
			if viable && id == expectedRoute {
				t.Fatal("the team should rule out Giiru before departing if a partner cannot reserve the full passage fee")
			}
		}
		planID, viable := w.residentSupportAssemblyRoute(&probe, next)
		started := false
		if outdoors {
			w.seekResidentTraining(e)
			started = r.supportAssembly != nil
		} else {
			started, _ = w.startResidentSupportAssembly(e, &probe)
		}
		if !viable || planID != expectedRoute || !started {
			t.Errorf("combined support did not qualify: viable=%t plan=%q started=%t goal=%q", viable, planID, started, leader.goal)
			return
		}
		for range 40 {
			if r.supportAssembly == nil {
				break
			}
			now = now.Add(time.Second)
			w.stepResidentSupportAssembly(e)
		}
		if r.supportAssembly != nil || r.supportRoute != planID || !residentOwnTeam(e) || next[0].party != e.party || next[1].party != e.party ||
			!w.residentTrainingHasSupport(e, previous) {
			t.Error("residents never formed the native party after walking into range")
			return
		}
		if r.helpPoints != 0 {
			t.Error("forming a party alone must not award help points")
		}
		if sea {
			e.noenemy = 0
			for range 400 {
				now = now.Add(2 * time.Second)
				if e.fight != nil {
					break
				}
				if !w.travelAIResident(e) {
					t.Fatal("the sea team did not depart")
				}
			}
			if e.fight == nil || e.fight.room.npc != nil || e.fight.room.practiceArea == nil {
				t.Fatal("the journey did not produce an incidental wild encounter")
			}
			fight := e.fight
			if w.residentEscapesWildEncounter(e, fight) {
				t.Fatal("a team able to handle this encounter should keep traveling together")
			}
			player := fight.b.F[fight.slot]
			hp := player.HP
			player.HP = 1
			retreat := w.residentEscapesWildEncounter(e, fight)
			player.HP = hp
			if !retreat {
				t.Fatal("a dangerous encounter should retain the native escape option")
			}
			for range 40 {
				if e.fight == nil {
					break
				}
				now = now.Add(time.Second)
				for _, member := range fight.room.members {
					w.aiBattleCommands(member)
				}
				w.tryResolve(fight.room)
			}
			if e.fight != nil || !residentOwnTeam(e) || next[0].party != e.party || next[1].party != e.party {
				t.Fatal("the road encounter broke up the team before it could reach the gate")
			}
			e.noenemy = 1
		}
		for range 100 {
			if e.floor == fishingOutskirts {
				break
			}
			now = now.Add(time.Second)
			w.walkAIResident(e, exit)
		}
		found := false
		for range 1800 {
			area := game.Battle.AreaAt(e.floor, e.x, e.y)
			if area != nil && area.Index == encounter {
				found = true
				break
			}
			now = now.Add(time.Second)
			if e.fight != nil {
				for _, member := range e.fight.room.members {
					w.aiBattleCommands(member)
				}
				w.tryResolve(e.fight.room)
				continue
			}
			if r.returning || !w.travelAIResident(e) {
				break
			}
		}
		if !found || !residentOwnTeam(e) || next[0].party != e.party || next[1].party != e.party {
			t.Errorf("real party failed to reunite and reach the projected native encounter: floor=%d position=(%d,%d) goal=%q",
				e.floor, e.x, e.y, leader.goal)
			return
		}
		for _, member := range []*entity{e, next[0], next[1]} {
			wantGold := 1800
			if sea {
				wantGold = 1700
			}
			if member.floor != e.floor || member.char.Gold != wantGold || !sea && !w.hasItem(member, 2422) {
				t.Errorf("each member must buy their own pass and use the original gate: floor=%d gold=%d pass=%t",
					member.floor, member.char.Gold, w.hasItem(member, 2422))
				return
			}
		}
		r.residentTeamUntil = now.Add(7 * time.Second)
		if !w.travelAIResident(e) || r.nativeRouteID != "" || !r.residentTeamUntil.Equal(now.Add(5*time.Minute)) {
			t.Fatal("original team should start its practice window at the verified encounter")
		}
		deadline := r.residentTeamUntil
		now = now.Add(8 * time.Second)
		w.expireResidentTrainingTeam(e, now)
		if !residentOwnTeam(e) || next[0].party != e.party || next[1].party != e.party {
			t.Fatal("team should stay together past the old travel deadline")
		}
		w.travelAIResident(e)
		if !r.residentTeamUntil.Equal(deadline) {
			t.Fatal("staying at the encounter should not renew the practice window")
		}
		beforeLevel, beforeXP := e.char.Level, e.char.Exp
		e.noenemy = 0
		for range 300 {
			now = now.Add(2 * time.Second)
			if e.fight != nil {
				for _, member := range e.fight.room.members {
					w.aiBattleCommands(member)
				}
				w.tryResolve(e.fight.room)
			} else if e.char.Level > beforeLevel || e.char.Exp > beforeXP {
				settlements := 0
				arrived := false
				for _, event := range leader.history {
					switch event.Kind {
					case "路线完成":
						arrived = true
					case "组队练级结算":
						if !arrived {
							t.Error("a road battle was recorded before arrival at the planned encounter")
						}
						settlements++
					}
				}
				if settlements != 1 {
					t.Errorf("expected one native three-resident settlement after arrival, got %d", settlements)
				}
				r.returning = true
				w.expireResidentTrainingTeam(e, now)
				if e.party != nil || next[0].party != nil || next[1].party != nil {
					t.Error("a team needing supplies should still split before its practice deadline")
				}
				return
			} else {
				w.travelAIResident(e)
			}
		}
		t.Errorf("the regrouped residents did not earn native fight experience: floor=%d goal=%q XP=%d→%d",
			e.floor, leader.goal, beforeXP, e.char.Exp)
	})
	if w.Panics() != 0 {
		t.Error("support assembly caused a world panic")
	}
}
