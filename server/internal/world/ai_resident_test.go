package world

import (
	"context"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestAIResidentsWalkFishingVillageCircuitWithoutPlayers(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(context.Background(), 1); err != nil {
			t.Error(err)
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0 // Movement test; native encounters are exercised separately.
		w.tickAIActors()
		type trace struct {
			actor                *entity
			visitedShop, trained bool
			returned             bool
		}
		var traces []trace
		for _, profile := range w.aiActors.profiles {
			if profile.resident == nil {
				if profile.entity != nil {
					t.Error("a reserve companion spawned without being requested")
				}
				continue
			}
			if profile.entity == nil || profile.entity.floor != fishingElderHouse {
				t.Error("resident did not start in the fishing village elder's house")
				return
			}
			traces = append(traces, trace{actor: profile.entity})
		}
		if len(traces) != 2 {
			t.Errorf("expected two residents, got %d", len(traces))
			return
		}
		for range 450 {
			now = now.Add(2 * time.Second)
			w.tickAIActors()
			for i := range traces {
				tr := &traces[i]
				e := tr.actor
				p := e.aiActor
				if p.entity != e || w.players[e.id] != e {
					t.Error("resident disappeared without players nearby")
					return
				}
				tr.visitedShop = tr.visitedShop || (e.floor == fishingVillage && fishingCounter.reached(e.x, e.y))
				if e.floor == fishingOutskirts && p.goal == "train" {
					area := game.Battle.AreaAt(e.floor, e.x, e.y)
					tr.trained = tr.trained || (area != nil && area.ProbMax > 0)
				}
				tr.returned = tr.returned || (tr.trained && e.floor == fishingElderHouse)
			}
			if traces[0].returned && traces[1].returned && traces[0].visitedShop && traces[1].visitedShop {
				return
			}
		}
		for _, tr := range traces {
			e := tr.actor
			t.Errorf("%s did not finish circuit (shop %t, training %t, returned %t): floor=%d position=(%d,%d), destination=%+v",
				e.name, tr.visitedShop, tr.trained, tr.returned, e.floor, e.x, e.y, e.aiActor.resident.destination)
		}
	})
}

func TestAIResidentUsesNativeClinicOnReturn(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(context.Background(), 1); err != nil {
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
