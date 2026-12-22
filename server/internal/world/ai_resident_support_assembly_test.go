package world

import (
	"os"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestResidentTrainingTeamExtendsLongTripOnlyAfterRouteProgress(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Error(err)
			return
		}
		roster := w.aiActors.profiles[aiCompanionProfiles:]
		leader := w.placeAIActor(roster[0], 200, 209, 949)
		first := w.placeAIActor(roster[1], 200, 209, 948)
		second := w.placeAIActor(roster[2], 200, 208, 948)
		w.attachCompanion(leader, first.aiActor)
		w.attachCompanion(leader, second.aiActor)

		r := leader.aiActor.resident
		r.supportPeers = [2]*entity{first, second}
		r.supportRoute, r.nativeRouteID = "jaruga-namida-training", "jaruga-namida-training"
		now := w.now()
		r.residentTeamUntil = now
		originalLimit := now.Add(5 * time.Minute)
		r.residentTeamTravelUntil = originalLimit
		r.nativeRouteStep, r.lastMoved = 20, now
		w.expireResidentTrainingTeam(leader, now)
		if r.supportTravelStep != 20 || !r.residentTeamUntil.Equal(originalLimit) {
			t.Error("the regular renewal should remember the current route step")
			return
		}

		r.nativeRouteStep, r.lastMoved = 25, originalLimit
		w.expireResidentTrainingTeam(leader, originalLimit)
		extendedLimit := originalLimit.Add(5 * time.Minute)
		if _, ok := residentSupportTrainingMembers(leader); !ok || !r.residentTeamUntil.Equal(extendedLimit) {
			t.Error("an advancing original team should get time to finish the long route")
			return
		}

		r.nativeRouteStep, r.lastMoved = 24, extendedLimit
		w.expireResidentTrainingTeam(leader, extendedLimit)
		if leader.party != nil || first.party != nil || second.party != nil {
			t.Error("movement on an earlier route step should not renew the party again")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("the team renewal test panicked")
	}
}

func TestResidentTrainingTeamRecoversAnInjuredHelperAfterDannaGate(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		now := w.now()
		roster := w.aiActors.profiles[aiCompanionProfiles:]
		var members [3]*entity
		for i, profile := range roster[:len(members)] {
			e := w.placeAIActor(profile, 31301, 21+i, 102)
			members[i] = e
			e.char.Level, e.char.HP, e.char.MP, e.char.Charm = 53, -1, 0, 100
			e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 100, 150, 120, 100
			e.pets.Ride = -1
			pet := w.petAt(e, e.pets.Battle)
			pet.Level, pet.VariableAI = 45, 10000
			pet.HP = w.petMaxHP(pet)
		}
		leader, hurt := members[0], members[1]
		for _, peer := range members[1:] {
			w.attachCompanion(leader, peer.aiActor)
		}
		r := leader.aiActor.resident
		r.residentTeamUntil = now.Add(5 * time.Minute)
		r.residentTeamTravelUntil = now.Add(30 * time.Minute)
		r.supportRoute, r.nativeRouteID, r.nativeRouteStep = "giiru-danna-training", "giiru-danna-training", 2
		r.supportPeers = [2]*entity{hurt, members[2]}
		previous := w.residentTrainingLoadout(leader)
		r.training.known = map[int]residentTrainingSample{478: {UnsafeLoadout: &previous}}
		if _, ok := w.residentNativeTrainingDestination(leader); !ok {
			t.Error("both healthy helpers should open the original route")
			return
		}

		var ration *data.ItemDef
		for _, item := range game.Items {
			if item.Field == 0 && item.UseFunc == "ITEM_useRecovery" && argNum(item.Argument, "体", 0) > 0 &&
				(ration == nil || item.ID < ration.ID) {
				ration = item
			}
		}
		if ration == nil {
			t.Error("no native field healing item")
			return
		}
		for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
			hurt.inv[slot] = nil
		}
		hurt.inv[data.EquipSlots] = w.newItem(ration)
		hp, _ := w.maxHPMP(hurt)
		woundedHP := (3*hp - 1) / 4
		hurt.char.HP = woundedHP
		if _, ok := w.residentNativeTrainingDestination(leader); ok {
			t.Error("one injured helper should leave insufficient support")
			return
		}
		if !w.travelAIResident(leader) || r.returning || r.nativeRouteStep != 2 ||
			hurt.char.HP <= woundedHP || hurt.inv[data.EquipSlots] != nil {
			t.Error("the original team should wait while the helper uses its own native ration")
			return
		}
		if _, ok := w.residentNativeTrainingDestination(leader); !ok {
			t.Error("the healed helper should reopen the route")
			return
		}
		hurt.char.HP = woundedHP
		if !w.travelAIResident(leader) || !r.returning || r.nativeRouteID != "" {
			t.Error("the team should seek supplies when it has no usable recovery left")
		}
	})
}

func TestResidentSupportAssemblyUsesTwoHelpersAndNativeRoute(t *testing.T) {
	t.Run("village", func(t *testing.T) { testResidentSupportAssemblyNativeRoute(t, false) })
	t.Run("outdoors", func(t *testing.T) { testResidentSupportAssemblyNativeRoute(t, true) })
}

func testResidentSupportAssemblyNativeRoute(t *testing.T, outdoors bool) {
	checkTransport := os.Getenv("STONEAGE_TEST_DATA") != "" && os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA") != ""
	w, _, game := setupWithGame(t, namidaRouteGame(t, checkTransport))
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
		if !ok || landing.ToFloor != fishingOutskirts {
			t.Error("no original fishing village exit")
			return
		}
		floor, x, y := r.circuit.villageFloor, exit.x-2, exit.y
		if outdoors {
			floor, x, y = landing.ToFloor, landing.ToX, landing.ToY
		}
		e := w.placeAIActor(leader, floor, x, y)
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
			// Protect the helpers during the bridge fight without boosting
			// their attack. Neither may qualify as the sole helper.
			pet.Vital, pet.Tgh = 7500, 5200
			pet.HP = w.petMaxHP(pet)
			p.pets.Ride = -1
		}
		previous := w.residentTrainingLoadout(e)
		r.training.known = map[int]residentTrainingSample{996: {UnsafeLoadout: &previous, UnsafeUntil: now.Add(time.Hour)}}
		for _, peer := range next {
			if w.residentTrainingSupportAttack(peer, previous) >= previous.requiredSupport() {
				t.Error("the fixture must require help from both residents")
				return
			}
		}
		// This character is seeking a land route to Namida; a recent
		// personal sea failure is still in effect even with company.
		r.training.known[-31401] = residentTrainingSample{UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 5}
		probe := *e
		probe.floor, probe.x, probe.y = landing.ToFloor, landing.ToX, landing.ToY
		planID, viable := w.residentSupportAssemblyRoute(&probe, next)
		if !viable || planID != "jaruga-namida-training" || !w.startResidentSupportAssembly(e, &probe) {
			t.Error("combined support did not qualify for the original training route")
			return
		}
		if !outdoors {
			r.training.gateBounces = 4
			r.training.gateHoldState = residentGateStateOf(e)
			r.training.gateRecheck = now.Add(12 * time.Minute)
			r.training.gateProbe = now.Add(45 * time.Second)
			if e.party != nil || w.stepResidentGateHold(e) {
				t.Error("gate hold intercepted the approach to the first helper")
				return
			}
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
		if checkTransport && !outdoors {
			// The local training transporter would normally offer this stocked
			// team an alternative. They have already agreed to the land route.
			npc := w.fishingTrainingTransport()
			if npc == nil {
				t.Error("missing the fishing village training transporter")
				return
			}
			seaFailure := r.training.known[-31401]
			delete(r.training.known, -31401)
			originalX, originalY := npc.x, npc.y
			npc.x, npc.y = e.x, e.y
			r.resupplied, r.intent.Goal = true, "train"
			w.travelAIResident(e)
			npc.x, npc.y = originalX, originalY
			r.training.known[-31401] = seaFailure
			if e.floor != fishingVillage || r.nativeRouteID != "" || r.supportRoute != planID || !residentOwnTeam(e) {
				t.Error("the village transporter replaced the team's agreed land route")
				return
			}
		}
		for range 100 {
			if e.floor == fishingOutskirts {
				break
			}
			now = now.Add(time.Second)
			w.walkAIResident(e, exit)
		}
		found, foughtOnApproach := false, false
		checkedBridge, foughtKinzo := false, false
		for range 1800 {
			if e.fight != nil {
				room := e.fight.room
				if room.npc == nil || room.npc.name != kinzoBattle.name || len(room.members) != 3 {
					t.Error("expected all three residents to face Kinzo")
					return
				}
				foughtKinzo = true
				now = now.Add(3 * time.Second)
				for _, member := range room.members {
					w.aiBattleCommands(member)
				}
				w.tryResolve(room)
				continue
			}
			if !checkedBridge && e.floor == 200 && e.x == 479 && e.y == 506 {
				guard := kinzoBattle.guard(w, e, kinzoBattle.point)
				if guard == nil || !kinzoBattle.ready(w, e) {
					t.Error("expected a guard and ready leader on the north bank")
					return
				}
				hp := next[1].char.HP
				next[1].char.HP = 1
				unsafe := w.challengeNamidaBridge(e, guard)
				next[1].char.HP = hp
				peers := r.supportPeers
				r.supportPeers[1] = nil
				changed := w.challengeNamidaBridge(e, guard)
				r.supportPeers = peers
				e.party.slots[3] = &entity{party: e.party}
				human := w.challengeNamidaBridge(e, guard)
				e.party.slots[3] = nil
				if human || unsafe || changed || r.nativeKinzoAttempted || e.fight != nil || guard.hidden() {
					t.Error("an injured helper or changed roster must block the challenge")
					return
				}
				checkedBridge = true
			}
			area := game.Battle.AreaAt(e.floor, e.x, e.y)
			if area != nil && area.Index == 996 {
				found = true
				break
			}
			if !foughtOnApproach && e.floor == fishingOutskirts && r.nativeRouteID == planID && area != nil {
				w.startBattle(e, area)
				if e.fight != nil {
					if len(e.fight.room.members) != 3 {
						t.Error("the three original residents did not enter the approach encounter")
						return
					}
					for turn := 0; turn < 20 && e.fight != nil; turn++ {
						now = now.Add(3 * time.Second)
						room := e.fight.room
						for _, member := range room.members {
							if member.fight != nil {
								w.aiBattleCommands(member)
							}
						}
						if turn == 0 && e.fight.cmd != nil && e.fight.cmd.Kind == battle.Escape {
							t.Error("the route's default escape would dissolve a healthy resident team")
							return
						}
						w.tryResolve(room)
					}
					if e.fight != nil || !residentOwnTeam(e) || next[0].party != e.party || next[1].party != e.party {
						t.Error("the original team did not finish the approach encounter together")
						return
					}
					foughtOnApproach = true
				}
			}
			now = now.Add(time.Second)
			if r.returning || !w.travelAIResident(e) {
				break
			}
		}
		if !checkedBridge || !foughtKinzo {
			t.Error("the assembled team did not challenge Kinzo")
		}
		if !foughtOnApproach || !found || !residentOwnTeam(e) || next[0].party != e.party || next[1].party != e.party {
			t.Errorf("real party failed to reunite and reach the Namida encounter: floor=%d position=(%d,%d) goal=%q",
				e.floor, e.x, e.y, leader.goal)
			return
		}
		for _, member := range []*entity{e, next[0], next[1]} {
			if member.floor != e.floor || !w.hasItem(member, 2422) || member.char.Gold != 1800 {
				t.Errorf("each member must buy their own pass and use the original gate: floor=%d gold=%d pass=%t",
					member.floor, member.char.Gold, w.hasItem(member, 2422))
				return
			}
		}
		r.residentTeamUntil = now.Add(7 * time.Second)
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
				count := 0
				for _, event := range leader.history {
					if event.Kind == "组队练级结算" {
						count++
					}
				}
				if count != 1 || r.residentTeamUntil.Before(now) || !residentOwnTeam(e) {
					t.Errorf("expected original team with renewed practice time and one payout, receipts=%d", count)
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

func TestNativeRouteSupplyBuyerSupportsHumanPartyLeader(t *testing.T) {
	w, db, _ := setup(t)
	leader := newChar(t, db, "human-leader", 1000, 47, 82)
	follower := newChar(t, db, "human-follower", 1000, 48, 82)
	w.Enter(leader, &fakeClient{})
	w.Enter(follower, &fakeClient{})
	id := int(leader.ID)
	const pass = 2422
	w.Do(func() {
		e := w.players[id]
		w.joinPartyMain(w.players[int(follower.ID)], e)
		if buyer := w.residentNativeSupplyBuyer(e, pass); buyer != e {
			t.Error("the human leader should buy their own pass")
		}
	})
	giveItem(w, id, pass)
	w.Do(func() {
		if buyer := w.residentNativeSupplyBuyer(w.players[id], pass); buyer != nil {
			t.Error("the human leader's party must not be charged for a second pass")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("checking route supplies for a human party panicked")
	}
}

func TestResidentPartyGateFare(t *testing.T) {
	for _, tc := range []struct {
		name, npc         string
		destination, fare int
		short             bool
	}{
		{"paid", "wpm_40_12_18", 31501, 300, false},
		{"short on reserve", "wpm_40_12_18", 31501, 300, true},
		{"free", "wpm_800_34_23", 811, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			gate := findNPC(t, w, "WarpMan", tc.npc)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
					t.Error(err)
					return
				}
				var members [3]*entity
				var balances [3]int
				for i := range members {
					p := w.aiActors.profiles[aiCompanionProfiles+i]
					m := w.placeAIActor(p, gate.floor, gate.x, gate.y+1)
					members[i] = m
					m.char.Level = 1
					m.char.Gold = w.residentCashReserve(m) + tc.fare
					if tc.short && i == 2 {
						m.char.Gold--
					}
					balances[i] = m.char.Gold
					if i > 0 {
						w.attachCompanion(members[0], p)
					}
				}
				leader := members[0]
				leader.aiActor.resident.residentTeamUntil = w.now().Add(time.Minute)
				leader.aiActor.resident.supportPeers = [2]*entity{members[1], members[2]}
				w.useResidentNativeRouteGate(leader, gate, tc.destination, "test")
				for i := 0; i < 3 && leader.aiActor.resident.supportGate != nil; i++ {
					w.stepResidentSupportGate(leader)
				}
				for i, m := range members {
					floor, gold := tc.destination, balances[i]-tc.fare
					if tc.short {
						floor, gold = gate.floor, balances[i]
					}
					if m.floor != floor || m.char.Gold != gold || leader.party == nil || m.party != leader.party {
						t.Errorf("member %d floor %d want %d, gold %d want %d, together %v", i, m.floor, floor, m.char.Gold, gold, leader.party != nil && m.party == leader.party)
					}
				}
			})
		})
	}
}
