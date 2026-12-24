package world

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"slices"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

func residentAngelRegionalWorld(t *testing.T, missions bool) (*World, store.Store) {
	t.Helper()
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the original fishing-area data pack")
	}
	_, db, base := setup(t)
	game := *base
	game.NPCs = maps.Clone(base.NPCs)
	game.Floors = maps.Clone(base.Floors)
	game.Elders = maps.Clone(base.Elders)
	game.Warps = maps.Clone(base.Warps)
	for floor, positions := range game.Warps {
		game.Warps[floor] = maps.Clone(positions)
	}
	if err := game.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	if missions {
		game.NPCs[angelRewardFloor] = slices.Clone(game.NPCs[angelRewardFloor])
		if err := game.ApplyAngelMissionData(pack); err != nil {
			t.Fatal(err)
		}
	}
	w := New(&game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	ctx, cancel := context.WithCancel(t.Context())
	go w.Run(ctx)
	t.Cleanup(cancel)
	return w, db
}

func TestResidentAngelMissionUsesNativeEdenFlightsBothWays(t *testing.T) {
	w, _ := residentAngelRegionalWorld(t, false)
	w.Do(func() {
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.Rules.EncounterRate = 0
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.Gold, p.char.EndEvents = 100, 100000, "4,81,102"
		e := w.placeAIActor(p, fishingVillage, 105, 86)
		// The fixture only grants prerequisite quest flags and funds. Every
		// movement, airport confirmation and ticket payment uses the server.
		e.inv = &inventory{}
		e.char.Gold = 5000
		if w.travelResidentEarthMission(e, earthWarriors, "往返伊甸") || e.party != nil || e.char.Gold != 5000 {
			t.Error("an unaffordable itinerary must not spend its first fare or join a flight")
			return
		}
		e.char.Gold = 100000
		var stops []int
		var fares, floors []int
		checkedPermit := false
		drive := func(target, end int) bool {
			idle := 0
			for range 15000 {
				if len(floors) == 0 || floors[len(floors)-1] != e.floor {
					floors = append(floors, e.floor)
				}
				now = now.Add(time.Second)
				w.tickBuses()
				if e.floor == end && e.party == nil {
					return true
				}
				if e.party != nil {
					continue
				}
				if !checkedPermit && e.floor == angelPolaris && target == earthWarriors {
					for _, n := range w.floors[e.floor] {
						if n.npc == nil || !slices.Contains(n.npc.Args, "file:add80/eden1/init/eden81_5w") ||
							chebyshev(e, n) > 1 {
							continue
						}
						flags := e.char.EndEvents
						e.char.EndEvents = "4,102"
						w.travelResidentAngelAir(e, true, false, "往返伊甸")
						e.char.EndEvents = flags
						if e.floor != angelPolaris || e.party != nil {
							t.Error("the native assistant admitted a resident without their original permit")
							return false
						}
						checkedPermit = true
						break
					}
				}
				gold := e.char.Gold
				if w.travelResidentEarthMission(e, target, "往返伊甸") {
					idle = 0
				} else {
					idle++
					if idle == 30 {
						return false
					}
				}
				if e.party != nil && e.party.leader().bus != nil {
					stops = append(stops, e.floor)
					fares = append(fares, gold-e.char.Gold)
				}
			}
			return false
		}
		if !drive(earthWarriors, earthWarriors) {
			t.Errorf("resident did not reach the warriors' hall: floor=%d pos=%d,%d goal=%s stops=%v floors=%v", e.floor, e.x, e.y, p.goal, stops, floors)
			return
		}
		if !drive(5542, 5542) {
			t.Errorf("resident did not return to the Poru market: floor=%d pos=%d,%d goal=%s stops=%v floors=%v", e.floor, e.x, e.y, p.goal, stops, floors)
			return
		}
		if !drive(2009, 2009) {
			t.Errorf("resident did not return to the fishing market: floor=%d pos=%d,%d goal=%s stops=%v floors=%v", e.floor, e.x, e.y, p.goal, stops, floors)
			return
		}
		if !checkedPermit {
			t.Error("the route never reached a native airport assistant")
		}
		wantStops := []int{fishingVillage, angelChinuiAirport, angelEdenAirport, angelEdenTown, angelMirandaAirport, angelChinuiAirport}
		if !slices.Equal(stops, wantStops) {
			t.Errorf("flight sequence %v, want %v", stops, wantStops)
		}
		if want := []int{1500, 1000, 10000, 10000, 1000, 1500}; !slices.Equal(fares, want) {
			t.Errorf("native fares %v, want %v", fares, want)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("isolated airport replay caught a world panic")
	}
}

func TestResidentAngelMissionRecoversAtRegionalClinic(t *testing.T) {
	w, _ := residentAngelRegionalWorld(t, true)
	w.Do(func() {
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.HP, p.char.Gold, p.char.Elder = 1, 10000, 36
		e := w.placeAIActor(p, earthInn, 20, 10)
		p.angelJourney, p.resident.returning = true, true
		for range 600 {
			now = now.Add(time.Second)
			w.stepResidentAngelClinic(e)
			if !p.resident.returning {
				break
			}
		}
		if p.resident.returning || e.floor != earthClinic || e.char.HP == 1 {
			var doors []string
			for _, warp := range w.game.Warps[e.floor] {
				if warp.ToFloor == earthClinic {
					goal := aiWaypoint{x: warp.X, y: warp.Y, exitFloor: earthClinic}
					doors = append(doors, fmt.Sprintf("%d,%d walkable=%t path=%d", warp.X, warp.Y,
						w.game.Tiles.Walkable(w.game.Floors[e.floor], warp.X, warp.Y), len(w.aiResidentPath(e, goal))))
				}
			}
			var npcs, tiles []string
			for _, n := range w.floors[e.floor] {
				if n.npc != nil {
					goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
					npcs = append(npcs, fmt.Sprintf("%s/%s@%d,%d path%d", n.name, n.npc.Function, n.x, n.y, len(w.aiResidentPath(e, goal))))
				}
			}
			for _, step := range MOVE {
				x, y := e.x+step[0], e.y+step[1]
				_, hasWarp := w.game.WarpAt(e.floor, x, y)
				tiles = append(tiles, fmt.Sprintf("%d,%d walking=%t exit=%t", x, y,
					w.game.Tiles.Walkable(w.game.Floors[e.floor], x, y), hasWarp))
			}
			t.Errorf("resident did not heal and resume: floor=%d pos=%d,%d HP=%d goal=%s clinic exits=%v npcs=%v tiles=%v",
				e.floor, e.x, e.y, e.char.HP, p.goal, doors, npcs, tiles)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("isolated regional treatment caught a world panic")
	}
}

func TestResidentAngelMissionLearnsCookingInFishingVillage(t *testing.T) {
	w, _ := residentAngelRegionalWorld(t, true)
	w.Do(func() {
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Gold = 100000
		e := w.placeAIActor(p, fishingVillage, 65, 58)
		for range 350 {
			now = now.Add(time.Second)
			w.teachResidentEarthCooking(e)
			for _, pet := range e.pets.Pets {
				if pet != nil && slices.Contains(pet.Skills[:], earthCookingSkill) {
					if e.floor != 2003 || e.char.Gold >= 100000 {
						t.Errorf("expected the local pet shop to teach cooking and charge its fare")
					}
					return
				}
			}
		}
		t.Errorf("resident did not reach the local teacher: floor=%d pos=%d,%d goal=%q", e.floor, e.x, e.y, p.goal)
	})
	if w.Panics() != 0 {
		t.Fatal("isolated local teaching caught a world panic")
	}
}

func TestResidentAngelMissionStocksNativeEarthHuntEquipment(t *testing.T) {
	w, _ := residentAngelRegionalWorld(t, true)
	w.Do(func() {
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.Trans, p.char.Vital, p.char.Gold = 140, 5, 80, 250000
		e := w.placeAIActor(p, earthInn, 20, 10)
		e.inv = &inventory{}
		hp, _ := w.maxHPMP(e)
		for range 1200 {
			now = now.Add(time.Second)
			if !w.prepareResidentEarthHunt(e) {
				break
			}
		}
		reserve := 0
		for _, item := range e.inv[data.EquipSlots:] {
			if item != nil {
				reserve += residentEarthHuntMedicine(w.itemDef(item)) * item.count()
			}
		}
		if e.floor != earthClinic || e.char.Gold >= 250000 || e.inv[data.SlotArm] == nil || e.inv[data.SlotBody] == nil ||
			reserve < min(1600, 2*hp) {
			t.Errorf("did not equip and buy supplies from the native counters: floor=%d gold=%d equipped=%t/%t medicine=%d goal=%s",
				e.floor, e.char.Gold, e.inv[data.SlotArm] != nil, e.inv[data.SlotBody] != nil, reserve, p.goal)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("isolated expedition preparation caught a world panic")
	}
}

func TestResidentAngelMissionRequestsNativeRescueForFangHunt(t *testing.T) {
	w, _ := residentAngelRegionalWorld(t, true)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.HP = 140, 1
		e := w.placeAIActor(p, earthIsland, 24, 20)
		peer := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], earthIsland, 24, 19)
		peer.char.Level, peer.char.HP = 140, -1
		bd := w.game.Battle
		var enemies []*battle.Fighter
		for i, id := range []int{1932, 1932, 2516} {
			enemy := bd.Enemies[id]
			spec := battle.EnemySpec{Enemy: enemy, Temp: bd.Temps[enemy.TempNo], Level: enemy.LvMax}
			enemies = append(enemies, battle.NewEnemy(spec, battle.EnemySlot(i), bd.Skills, w.rnd))
		}
		w.startBattleEncounter(e, enemies, nil, nil, bd.AreaAt(earthIsland, e.x, e.y))
		p.angelCombat = angelFangHunt
		w.aiBattleCommands(e)
		if !e.fight.room.help || !w.answerResidentHelpCall(peer) || peer.fight == nil ||
			e.fight.room != peer.fight.room {
			t.Error("a dangerous native fang encounter should let another resident answer the rescue")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("native expedition rescue caught a world panic")
	}
}

func TestResidentAngelMissionRescuerLeavesFangTargetForHero(t *testing.T) {
	w, _ := residentAngelRegionalWorld(t, true)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		hp, rp := w.aiActors.profiles[aiCompanionProfiles], w.aiActors.profiles[aiCompanionProfiles+1]
		hp.char.Level, hp.char.HP, hp.char.Vital = 140, -1, 110
		rp.char.Level, rp.char.HP, rp.char.Vital = 140, -1, 110
		hero := w.placeAIActor(hp, earthIsland, 24, 20)
		helper := w.placeAIActor(rp, earthIsland, 24, 19)
		hero.setEventNow(earthHunt)
		hp.angelJourney, hp.angelCombat = true, angelFangHunt
		area := w.game.Battle.AreaAt(earthIsland, hero.x, hero.y)
		if area == nil || area.Index != earthFangArea {
			t.Error("fixture did not find the original fang encounter")
			return
		}
		bd := w.game.Battle
		mob := func(id, slot int) *battle.Fighter {
			enemy := bd.Enemies[id]
			spec := battle.EnemySpec{Enemy: enemy, Temp: bd.Temps[enemy.TempNo], Level: enemy.LvMin}
			return battle.NewEnemy(spec, slot, bd.Skills, w.rnd)
		}
		fang, ghost := mob(earthFangEnemy, battle.EnemySlot(0)), mob(1932, battle.EnemySlot(1))
		w.startBattleEncounter(hero, []*battle.Fighter{fang, ghost}, nil, nil, area)
		if !w.setBattleHelp(hero, true) || !w.answerResidentHelpCall(helper) {
			t.Error("resident could not join the actual fight through rescue")
			return
		}
		w.activateBattleRescues(hero.fight.room)
		w.aiBattleCommands(hero)
		w.aiBattleCommands(helper)
		if cmd := hero.fight.cmd; cmd == nil || cmd.Kind != battle.Attack || cmd.Target != ghost.Slot {
			t.Errorf("the hero should join the rescue's first attacks against the ghost: %+v", cmd)
		}
		if cmd := helper.fight.cmd; cmd == nil || cmd.Kind != battle.Attack || cmd.Target != ghost.Slot {
			t.Errorf("rescue should clear the ghost instead of joining the fang attack: %+v", cmd)
		}
		ghost.HP = 0
		helper.fight.cmd, helper.fight.petCmd = nil, nil
		w.aiBattleCommands(helper)
		if cmd := helper.fight.cmd; cmd == nil || cmd.Kind != battle.Attack || cmd.Target != fang.Slot {
			t.Errorf("one eligible helper should help weaken a healthy lone fang enemy: %+v", cmd)
		}
		fang.HP = 1
		hero.fight.cmd, hero.fight.petCmd = nil, nil
		w.aiBattleCommands(hero)
		if cmd := hero.fight.cmd; cmd == nil || cmd.Kind != battle.Attack || cmd.Target != fang.Slot {
			t.Errorf("the hero should switch to the fang target after defeating the ghost: %+v", cmd)
		}
		heroFighter := hero.fight.b.F[hero.fight.slot]
		heroFighter.HP = heroFighter.MaxHP * 2 / 3
		w.addItem(helper.inv, w.newItem(w.game.Items[1506]))
		helper.fight.cmd, helper.fight.petCmd = nil, nil
		w.aiBattleCommands(helper)
		if cmd := helper.fight.cmd; cmd == nil || cmd.Kind != battle.UseItem || cmd.Target != heroFighter.Slot {
			t.Errorf("rescue should cover the hero's injury before it reaches half health: %+v", cmd)
		}
		heroFighter.HP = heroFighter.MaxHP
		helper.fight.cmd, helper.fight.petCmd = nil, nil
		w.aiBattleCommands(helper)
		if cmd := helper.fight.cmd; cmd == nil || cmd.Kind != battle.Guard {
			t.Errorf("rescue should guard when only the hero's target remains: %+v", cmd)
		}
		if cmd := helper.fight.petCmd; cmd != nil && cmd.Kind != battle.Guard {
			t.Errorf("the helper's combat pet should also avoid the reserved target: %+v", cmd)
		}
		hero.fight.b.F[hero.fight.slot].HP = 0
		helper.fight.cmd, helper.fight.petCmd = nil, nil
		w.aiBattleCommands(helper)
		if cmd := helper.fight.cmd; cmd == nil || cmd.Kind != battle.Attack || cmd.Target != fang.Slot {
			t.Errorf("rescue should defend itself once the hero is down: %+v", cmd)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("native fang rescue caught a world panic")
	}
}

func TestResidentEarthFangHuntReturnsToClinicBeforeNextBattle(t *testing.T) {
	w, _ := residentAngelRegionalWorld(t, true)
	w.Do(func() {
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.HP, p.char.Gold, p.char.Elder = 140, 1, 25000, 36
		e := w.placeAIActor(p, earthIsland, 24, 20)
		e.inv = &inventory{}
		p.angelJourney = true
		e.setEventNow(earthHunt)
		pet := w.petFromEnemy(w.game.Battle.Enemies[55])
		pet.HP = 1
		e.pets.Battle = w.addPet(e, pet)
		w.addItem(e.inv, w.newItem(w.game.Items[earthFang]))
		x, y := e.x, e.y
		if !w.huntResidentEarthFangs(e) || !p.resident.returning || e.fight != nil || e.x != x || e.y != y {
			t.Error("a depleted hero should request local treatment before moving into another fight")
			return
		}
		if home, block := w.checkReturnHome(e); home.Floor != earthInn || block != returnHomeAllowed {
			t.Fatalf("expected native inn eligibility before retreat, floor=%d block=%v", home.Floor, block)
		}
		for step := range 1800 {
			now = now.Add(2 * time.Second)
			w.stepResidentAngelClinic(e)
			if step == 0 && (e.floor != earthInn || !p.resident.returning || e.char.Gold != 25000) {
				t.Errorf("solo return did not use the registered inn before paid treatment: floor=%d gold=%d", e.floor, e.char.Gold)
				return
			}
			if !p.resident.returning {
				break
			}
		}
		if p.resident.returning || e.floor != earthClinic || w.residentEarthNeedsTreatment(e) ||
			e.char.Gold >= 25000 || w.countItem(e, earthFang) != 1 || !e.eventNow(earthHunt) {
			t.Errorf("native treatment did not preserve and resume the hunt: floor=%d pos=%d,%d gold=%d goal=%q", e.floor, e.x, e.y, e.char.Gold, p.goal)
			return
		}
		for range 1800 {
			now = now.Add(2 * time.Second)
			w.huntResidentEarthFangs(e)
			if e.floor == earthIsland {
				return
			}
		}
		t.Errorf("the healed hero could not return to the native encounter area: floor=%d pos=%d,%d", e.floor, e.x, e.y)
	})
	if w.Panics() != 0 {
		t.Fatal("the native clinic loop caught a world panic")
	}
}

func TestResidentEarthFangHuntRechecksDangerAfterClinic(t *testing.T) {
	w, _ := residentAngelRegionalWorld(t, true)
	w.Do(func() {
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.Rules.EncounterRate = 0
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.HP, p.char.Gold, p.char.Elder = 140, -1, 25000, 36
		e := w.placeAIActor(p, earthInn, 20, 10)
		p.angelJourney = true
		e.setEventNow(earthHunt)
		w.addItem(e.inv, w.newItem(w.game.Items[earthFang]))
		startX, startY := e.x, e.y
		r := p.resident
		r.downGuard.blocked = map[int]time.Time{earthFangArea: now.Add(time.Minute)}
		r.training.known = map[int]residentTrainingSample{earthFangArea: {UnsafeUntil: now.Add(2 * time.Minute), UnsafeLevel: e.char.Level, UnsafeParty: residentTrainingPartySize(e)}}
		for i := range 2 {
			if w.huntResidentEarthFangs(e) || e.floor != earthInn || e.x != startX || e.y != startY || e.char.Gold != 25000 || !p.angelJourney || !e.eventNow(earthHunt) || w.countItem(e, earthFang) != 1 {
				t.Errorf("attempt %d ignored danger or lost mission state", i)
				return
			}
			now = now.Add(time.Minute)
		}
		r.downGuard.blocked[earthFangArea+1] = now.Add(time.Hour)
		previous := w.residentTrainingLoadout(e)
		r.training.known[earthFangArea] = residentTrainingSample{UnsafeUntil: now, UnsafeLoadout: &previous}
		if !w.huntResidentEarthFangs(e) || e.floor == earthInn && e.x == startX && e.y == startY {
			t.Error("did not depart after the actual danger expired")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("danger check panicked")
	}
}
