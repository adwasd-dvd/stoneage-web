package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestResidentPetHealingAccountsForQueuedTeamSkill(t *testing.T) {
	w, _, game := setup(t)
	skill := game.Battle.Skills[712]
	if residentPetHealing(skill) != 600 {
		t.Fatalf("missing native group heal: %+v", skill)
	}
	for _, tc := range []struct {
		name       string
		loyalty    int
		mountMaxHP int
		wantBackup bool
	}{
		{name: "healing already sufficient", loyalty: 100, mountMaxHP: 300},
		{name: "mount still at risk", loyalty: 100, mountMaxHP: 1600, wantBackup: true},
		{name: "first pet may disobey", loyalty: 79, mountMaxHP: 300, wantBackup: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := battle.New(rand.New(rand.NewPCG(17, 3)))
			room := &battleRoom{b: b}
			first := &fight{room: room, b: b, slot: 0, pet: 0}
			second := &fight{room: room, b: b, slot: 1, pet: 0}
			room.members = []*entity{{fight: first}, {fight: second}}
			b.Add(&battle.Fighter{Slot: 0, HP: 100, MaxHP: 450, Def: 500, Player: true,
				Ride: &battle.Mount{HP: 50, MaxHP: tc.mountMaxHP}})
			b.Add(&battle.Fighter{Slot: 1, HP: 150, MaxHP: 450, Def: 500, Player: true})
			b.Add(&battle.Fighter{Slot: 5, HP: 800, MaxHP: 800, Def: 500, Pet: true, Loyalty: tc.loyalty})
			b.Add(&battle.Fighter{Slot: 6, HP: 800, MaxHP: 800, Def: 500, Pet: true, Loyalty: 100})
			b.F[5].Skills[0], b.F[6].Skills[0] = skill, skill
			enemy := battle.EnemySlot(0)
			b.Add(&battle.Fighter{Slot: enemy, HP: 1800, MaxHP: 1800, Atk: 1, Tactics: "gu:1"})

			first.petCmd = w.residentPetHealingCommand(first, b.F[5])
			if first.petCmd == nil {
				t.Fatal("the first pet should offer to heal its wounded team")
			}
			backup := w.residentPetHealingCommand(second, b.F[6])
			if (backup != nil) != tc.wantBackup {
				t.Fatalf("unexpected second pet action: %+v", backup)
			}
			if !tc.wantBackup {
				b.Resolve(map[int]battle.Command{5: *first.petCmd, 6: {Kind: battle.Attack, Target: enemy}})
				if b.F[0].HP != 450 || b.F[0].Ride.HP != tc.mountMaxHP || b.F[1].HP != 450 {
					t.Fatalf("native healing left avoidable damage: character %d, mount %d, ally %d",
						b.F[0].HP, b.F[0].Ride.HP, b.F[1].HP)
				}
			}
		})
	}
}

func TestResidentAdoptsDroppedPetAndPreservesFollowingPet(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.SharedGroundPets = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 48, 50)
		donor := w.aiActors.profiles[aiCompanionProfiles+1]
		d := w.placeAIActor(donor, fishingVillage, 48, 50)
		pet := w.petAt(d, d.pets.Battle)
		if pet == nil {
			t.Error("no pet to drop")
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		w.dropPet(d, d.pets.Battle)
		if w.collectResidentLoot(e) {
			t.Error("another owner must have time to reclaim the dropped pet")
		}
		now = now.Add(6 * time.Second)
		before := e.pets.freeCount()
		if !w.collectResidentLoot(e) || e.pets.freeCount() != before-1 {
			t.Error("resident did not adopt the eligible pet")
		}
		var adopted *Pet
		for _, candidate := range e.pets.Pets {
			if candidate != nil && candidate.TempNo == pet.TempNo && candidate.Owner == e.char.ID && candidate != pet &&
				candidate.VariableAI == pet.VariableAI {
				adopted = candidate
			}
		}
		if adopted == nil {
			t.Error("adopted pet did not retain its stats and gain the new owner")
		}
		follow := w.putGround(e.floor, e.x, e.y, "pet", pet.Name, pet.Sprite, &ground{pet: pet, follow: true, owner: d.char.ID})
		now = now.Add(6 * time.Second)
		if w.collectResidentLoot(e) || w.floors[e.floor][follow.id] == nil {
			t.Error("a pet following another character must remain theirs")
		}
	})
}

func TestResidentOpensNativeBoxAndLearnsHealingSkill(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 48, 50)
		box, manual := g.Items[25833], g.Items[26043]
		if box == nil || manual == nil {
			t.Error("native whale box or its healing manual was missing")
			return
		}
		bag, empty := data.EquipSlots, e.pets.free()
		w.putGround(e.floor, e.x, e.y, "item", box.Name, box.Image, &ground{item: w.newItem(box), owner: 999})
		if !w.collectResidentLoot(e) || !w.stepResidentUsefulItems(e) || w.countItem(e, box.ID) != 0 {
			t.Error("resident could not pick up and open the native gift box")
			return
		}
		whale := w.petAt(e, empty)
		if whale == nil {
			t.Error("opening the gift box did not award a pet")
			return
		}
		e.inv[bag] = w.newItem(manual)
		p.resident.nextPetResourceCheck = time.Time{}
		whale.VariableAI = 10000
		// Preserve native attack slots, while providing room to learn on a
		// whale whose sampled template may already know the same skill.
		for i := range whale.Skills {
			if residentPetHealing(g.Battle.Skills[whale.Skills[i]]) > 0 || i == 1 {
				whale.Skills[i] = -1
			}
		}
		if !w.stepResidentUsefulItems(e) || w.residentPetHealPower(whale) != 600 || w.countItem(e, manual.ID) != 0 {
			t.Error("resident did not learn T水灵滋润 on the eligible whale")
			return
		}
		e.pets.Battle = empty
		enemy := &battle.Fighter{Slot: battle.EnemySlot(0), HP: 2000, MaxHP: 2000, Atk: 1, Def: 1}
		w.startBattleWith(e, []*battle.Fighter{enemy}, nil, nil)
		ft := e.fight
		if ft == nil {
			t.Error("native combat did not start")
			return
		}
		player := ft.b.F[ft.slot]
		player.HP = player.MaxHP * 55 / 100
		before := player.HP
		w.aiBattleCommands(e)
		if ft.petCmd == nil || ft.petCmd.Skill == nil || ft.petCmd.Skill.ID != 712 {
			t.Errorf("battle pet did not choose its learned healing skill: %+v", ft.petCmd)
			return
		}
		w.tryResolve(ft.room)
		if player.HP <= before {
			t.Error("the native skill did not actually heal the owner")
		}
	})
}
