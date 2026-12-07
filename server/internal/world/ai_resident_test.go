package world

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestResidentCanTrainAtZeroMPWithoutRepeatedRetreats(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 156, 628)
		e.inv = &inventory{}
		e.char.HP, e.char.MP = -1, 0
		p.resident.criticalSince = w.now().Add(-3 * time.Minute)
		w.prepareAIResident(e)
		if p.resident.returning || !p.resident.criticalSince.IsZero() {
			t.Error("a healthy resident with zero MP was sent to rest again")
		}
		e.char.HP = 1
		p.resident.criticalSince = w.now().Add(-3 * time.Minute)
		w.prepareAIResident(e)
		if !p.resident.returning {
			t.Error("a resident with sustained critical HP should still return")
		}
	})
}

func TestAIResidentsPlayOnRegularWorldClock(t *testing.T) {
	w, db, _ := setup(t)
	// Startup, movement pacing, and the queued floor-change save all use the
	// real clock. Leave room for contention with the other release packages.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	w.Do(func() {
		if err := w.LoadAIActors(ctx, 1, 2); err != nil {
			t.Error(err)
		}
		w.EnableAIResidentExpeditions()
	})
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal("resident did not walk from the elder house into the village and save")
		case <-ticker.C:
			raw, err := db.GetKV(ctx, "ai-player:v1:1:reef")
			if err != nil {
				t.Fatal(err)
			}
			if raw == "" {
				continue
			}
			var saved aiActorSave
			if err := json.Unmarshal([]byte(raw), &saved); err != nil {
				t.Fatal(err)
			}
			if saved.Floor == fishingVillage && saved.Mount != nil {
				return
			}
		}
	}
}

func TestAIResidentsWalkFishingVillageCircuitWithoutPlayers(t *testing.T) {
	for _, count := range []int{2, MaxAIResidents} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			checkAIResidentCircuit(t, count)
		})
	}
}

func checkAIResidentCircuit(t *testing.T, count int) {
	t.Helper()
	w, _, game := setup(t)
	w.Do(func() {
		now := w.now()
		w.now = func() time.Time { return now }
		if err := w.LoadAIActors(context.Background(), 1, count); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0 // Movement test; native encounters are exercised separately.
		type trace struct {
			actor                *entity
			visitedShop, trained bool
			returned             bool
		}
		traces := make(map[int]*trace)
		for range 500 {
			now = now.Add(2 * time.Second)
			w.tickAIActors()
			for _, p := range w.aiActors.profiles {
				e := p.entity
				if p.resident == nil {
					if e != nil {
						t.Error("a reserve companion spawned without being requested")
						return
					}
					continue
				}
				id := int(p.char.ID)
				tr := traces[id]
				if tr == nil && e != nil {
					if e.floor != p.resident.circuit.homeFloor {
						t.Error("resident did not start in the fishing village elder's house")
						return
					}
					tr = &trace{actor: e}
					traces[id] = tr
				}
				if tr == nil {
					continue
				}
				if tr.actor != e || w.players[e.id] != e {
					t.Error("resident disappeared without players nearby")
					return
				}
				tr.visitedShop = tr.visitedShop || (e.floor == p.resident.circuit.villageFloor && p.resident.circuit.counter.reached(e.x, e.y))
				if e.floor == fishingOutskirts && p.goal == "train" {
					area := game.Battle.AreaAt(e.floor, e.x, e.y)
					tr.trained = tr.trained || (area != nil && area.ProbMax > 0)
				}
				tr.returned = tr.returned || (tr.trained && e.floor == p.resident.circuit.homeFloor)
			}
		}
		if len(traces) != count {
			t.Errorf("seen %d of %d residents", len(traces), count)
		}
		for _, tr := range traces {
			if tr.visitedShop && tr.trained && tr.returned {
				continue
			}
			e := tr.actor
			t.Errorf("%s did not finish circuit (shop %t, training %t, returned %t): floor=%d position=(%d,%d), destination=%+v",
				e.name, tr.visitedShop, tr.trained, tr.returned, e.floor, e.x, e.y, e.aiActor.resident.destination)
		}
	})
}

func TestAIResidentUsesNativeClinicOnReturn(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(context.Background(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.HP, p.char.MP, p.char.Gold = 12, 1, 10, 1000
		p.resident.returning = true
		if w.placeAIActor(p, fishingOutskirts, 118, 663) == nil {
			t.Error("could not place the resident in the training area")
			return
		}
		visited := false
		for range 450 {
			now = now.Add(2 * time.Second)
			w.tickAIActors()
			e := p.entity
			visited = visited || e.floor == fishingClinic
			if e.floor == fishingElderHouse && !p.resident.returning {
				_, maxMP := w.maxHPMP(e)
				if !visited || e.char.HP != -1 || e.char.MP != maxMP || e.char.Gold != 970 {
					t.Errorf("expected the original clinic to recharge HP and MP for 30 stone: visited=%t HP=%d MP=%d gold=%d",
						visited, e.char.HP, e.char.MP, e.char.Gold)
				}
				return
			}
		}
		e := p.entity
		t.Errorf("resident stuck returning via clinic: floor=%d pos=(%d,%d), goal=%+v",
			e.floor, e.x, e.y, p.resident.destination)
	})
}

func TestAIActorRollingModelBudget(t *testing.T) {
	profile := new(aiActorProfile)
	start := time.Unix(100000, 0)
	for i := range 3 {
		if !profile.takeModelCall(start.Add(time.Minute * time.Duration(i))) {
			t.Fatal("model quota closed before three calls")
		}
	}
	if profile.takeModelCall(start.Add(9 * time.Minute)) {
		t.Fatal("fourth request escaped the rolling budget")
	}
	if !profile.takeModelCall(start.Add(10*time.Minute)) || profile.takeModelCall(start.Add(10*time.Minute+time.Second)) {
		t.Fatal("only the expired call should release its slot")
	}
}

func TestAIResidentSpendsPointsAndSelectsRecovery(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		e := &entity{inv: &inventory{}}
		for _, level := range []int{30, 31, 61} {
			e.char.Points = 3
			w.distributeResidentPoints(e, 3, level)
		}
		if c := e.char; c.Points != 0 || c.Vital != 0 || c.Str != 1 || c.Tgh != 4 || c.Dex != 4 {
			t.Errorf("incorrect allocation across level bands: %+v", c)
		}
		const hp, mp = data.EquipSlots, data.EquipSlots + 1
		e.inv[hp], e.inv[mp] = w.newItem(game.Items[1500]), w.newItem(game.Items[1510])
		f := &battle.Fighter{Slot: 1, HP: 49, MaxHP: 100, MP: 39, MaxMP: 100}
		if cmd := w.residentBattleRecovery(e, f); cmd == nil || cmd.ItemSlot != hp || cmd.Target != f.Slot {
			t.Errorf("expected self-heal before MP recovery, got %+v", cmd)
		}
		f.HP = 50
		if cmd := w.residentBattleRecovery(e, f); cmd == nil || cmd.ItemSlot != mp {
			t.Errorf("expected MP recovery under 40%%, got %+v", cmd)
		}
		f.MP = 40
		if cmd := w.residentBattleRecovery(e, f); cmd != nil {
			t.Errorf("expected to save medicine above the thresholds, got %+v", cmd)
		}
	})
}

func TestAIResidentsSpreadPassesAcrossPlayers(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		const floorID, side = 9999, 64
		floor := &data.Floor{ID: floorID, W: side, H: side, Tiles: make([]uint16, side*side), Objs: make([]uint16, side*side)}
		tile := game.Floors[fishingVillage]
		for i, id := range tile.Tiles {
			if tile.Objs[i] == 0 && game.Tiles.Walkable(tile, i%tile.W, i/tile.W) {
				for j := range floor.Tiles {
					floor.Tiles[j] = id
				}
				break
			}
		}
		fixture := *game
		fixture.Floors = map[int]*data.Floor{floorID: floor}
		w.game = &fixture
		w.floors[floorID] = make(map[int]*entity)
		now := w.now()
		oldest := &entity{id: 1, floor: floorID, x: 14, y: 45, kind: "player"}
		closer := &entity{id: 2, floor: floorID, x: 14, y: 16, kind: "player", aiResidentSeen: now.Add(-time.Minute)}
		w.players[oldest.id], w.players[closer.id] = oldest, closer
		w.floors[floorID][oldest.id], w.floors[floorID][closer.id] = oldest, closer
		w.aiActors = &aiActorRoster{}
		for i, want := range []*entity{oldest, closer} {
			p := &aiActorProfile{resident: newAIResident(i)}
			actor := &entity{id: 10 + i, floor: floorID, x: 10, y: 30, aiActor: p}
			p.resident.path = []int{5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5}
			w.considerResidentPass(actor)
			if !want.aiResidentPass.After(now) || (i == 0 && closer.aiResidentPass.After(now)) {
				t.Errorf("pass %d did not prioritize the waiting player %d", i, want.id)
			}
			x, y, seen := actor.x, actor.y, false
			for _, dir := range p.resident.path {
				x, y = x+MOVE[dir][0], y+MOVE[dir][1]
				seen = seen || max(abs(x-want.x), abs(y-want.y)) <= residentScreenRadius
			}
			if !seen || x != 22 || y != 30 || len(p.resident.path) > 16 {
				t.Errorf("pass %d did not enter view and rejoin the same route: path %v", i, p.resident.path)
			}
		}
	})
}
