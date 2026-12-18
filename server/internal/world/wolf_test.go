package world

import (
	"math/rand/v2"
	"sa/server/internal/battle"
	"sa/server/internal/proto"
	"testing"
)

func TestPlayerWolf(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "wolf", 95, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, petEnemy(t, g, 981), 30)
	actor := -1
	w.Do(func() {
		e := w.players[id]
		e.pets.Battle = slot
		p := e.pets.Pets[slot]
		p.VariableAI = 10000
		if p.Skills[2] != 600 {
			t.Error(p.Skills)
			return
		}
		w.rnd = rand.New(rand.NewPCG(2370, 503))
		w.startBattleWith(e, []*battle.Fighter{{Slot: 10, Level: 12, HP: 50000, MaxHP: 50000, Atk: 2, Def: 2, Tactics: "gu:1"}}, nil, nil)
		actor = e.fight.slot + 5
	})
	if actor < 0 {
		t.Fatal("battle")
	}
	cl.take()
	for i := 0; i < 7; i++ {
		skill := 1
		if i == 0 || i == 1 || i == 6 {
			skill = 2
		}
		w.BattlePetCommand(id, skill, actor)
		if i == 1 {
			w.Do(func() {
				if cmd := w.players[id].fight.petCmd; cmd == nil || cmd.Kind != battle.None || cmd.Skill != nil {
					t.Error("recast", cmd)
				}
			})
		}
		w.BattleCommand(id, "guard", -1, 0)
		turn, _ := find[*proto.BattleTurn](cl.take())
		if turn == nil {
			t.Fatal("turn", i)
		}
		changes := 0
		for _, ev := range turn.Events {
			if ev.Actor == actor && ev.Kind == "vary" {
				changes++
				if (i == 5) == (ev.Sprite == 101428) {
					t.Error(i, ev.Sprite)
				}
			}
		}
		if changes != boolInt(i == 0 || i == 5 || i == 6) {
			t.Fatalf("turn %d: %+v", i, turn.Events)
		}
	}
}

func TestResidentWolf(t *testing.T) {
	w, _, g := setup(t)
	en := petEnemy(t, g, 981)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		profile.char.Level = 95
		profile.char.Pets = ""
		e := w.placeAIActor(profile, 1000, 60, 70)
		p := w.petFromEnemy(en)
		p.Owner = e.char.ID
		p.VariableAI = 10000
		e.pets.Battle = w.addPet(e, p)
		foe := &battle.Fighter{Slot: 10, Level: 12, HP: 50000, MaxHP: 50000, Atk: 2, Def: 80, Quick: 1, Tactics: "gu:1"}
		w.rnd = rand.New(rand.NewPCG(2370, 503))
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
		ft := e.fight
		player, pet := ft.b.F[ft.slot], ft.b.F[ft.slot+5]
		player.HP, player.MaxHP, player.Def = 800, 800, 300
		pet.HP, pet.MaxHP, pet.Atk, pet.FixAtk, pet.Def, pet.FixDef = 500, 500, 100, 100, 150, 150
		w.aiBattleCommands(e)
		if cmd := ft.petCmd; cmd == nil || cmd.Skill == nil || cmd.Skill.ID != 600 || cmd.Target != pet.Slot {
			t.Error("missing wolf", cmd, pet.Skills)
			return
		}
		for _, tc := range []struct{ hp, foeHP, foeAtk int }{
			{300, 50000, 2}, {500, 1, 2}, {500, 50000, 500},
		} {
			pet.HP, foe.HP, foe.Atk = tc.hp, tc.foeHP, tc.foeAtk
			if residentFieldAttack(e, ft, pet, 10) != nil {
				t.Error("unsafe wolf", tc)
			}
		}
		pet.HP, foe.HP, foe.Atk = 500, 50000, 2
		ft.b.Resolve(map[int]battle.Command{ft.slot: *ft.cmd, pet.Slot: *ft.petCmd})
		if !pet.WolfForm() || pet.FixAtk != 130 || residentFieldAttack(e, ft, pet, 10) != nil {
			t.Error("wolf", pet.Sprite, pet.FixAtk)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}
