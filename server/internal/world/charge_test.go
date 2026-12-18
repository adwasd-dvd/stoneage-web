package world

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestResidentCharge(t *testing.T) {
	w, _, g := setup(t)
	en := petEnemy(t, g, 1)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		profile.char.Level = 95
		profile.char.Pets = "" // Isolate skill choice from the resident’s pre-battle pet selection.
		e := w.placeAIActor(profile, 1000, 60, 70)
		p := w.petFromEnemy(en)
		p.Owner = e.char.ID
		p.VariableAI = 10000
		p.Skills[0], p.Skills[1] = 31, 30
		e.pets.Battle = w.addPet(e, p)
		foe := &battle.Fighter{Slot: 10, Level: 12, HP: 2000, MaxHP: 2000, Atk: 2, Def: 200, Quick: 1, Tactics: "gu:1"}
		w.rnd = rand.New(rand.NewPCG(2370, 503))
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
		ft := e.fight
		if ft == nil || ft.pet < 0 || e.pets.Pets[ft.pet] != p {
			t.Error("charge pet not deployed")
			return
		}
		player, pet := ft.b.F[ft.slot], ft.b.F[ft.slot+5]
		player.HP, player.MaxHP, player.Def = 800, 800, 300
		pet.HP, pet.MaxHP, pet.Atk, pet.FixAtk, pet.Def = 500, 500, 100, 100, 150
		w.aiBattleCommands(e)
		if ft.petCmd == nil || ft.petCmd.Skill == nil || ft.petCmd.Skill.ID != 31 {
			t.Errorf("expected double charge %+v %+v %+v", ft.cmd, ft.petCmd, pet.Skills)
			return
		}
		for _, tc := range []struct{ def, hp, want int }{{150, 500, 30}, {150, 200, 0}, {50, 500, 0}, {210, 500, 0}} {
			foe.FixDef, pet.HP = tc.def, tc.hp
			s := residentFieldAttack(e, ft, pet, 10)
			if (tc.want == 0 && s != nil) || (tc.want != 0 && (s == nil || s.ID != tc.want)) {
				t.Error(tc, s)
			}
		}
		foe.FixDef = 150
		ft.cmd.Kind = battle.Capture
		if residentFieldAttack(e, ft, pet, 10) != nil {
			t.Error("capture")
		}
		foe.FixDef, ft.cmd.Kind = 200, battle.Attack
		for _, kind := range []battle.Kind{battle.Charge, battle.Charge, battle.Attack} {
			events := ft.b.Resolve(map[int]battle.Command{ft.slot: *ft.cmd, pet.Slot: *ft.petCmd})
			found := false
			for _, ev := range events {
				if ev.Actor == pet.Slot && ev.Skill == "双重突击" && ev.Kind == kind && (kind == battle.Charge || ev.Target == 10) {
					found = true
				}
			}
			if !found {
				t.Error(kind, events)
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestPlayerCharge(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "PetSkillShop", "psks_2003_18_14")
	c, cl := besideNPC(t, w, db, "charge trainer", n)
	id := int(c.ID)
	slot := givePet(t, w, id, petEnemy(t, g, 1), 3)
	w.Do(func() { w.players[id].char.Gold = 5000 })
	cl.take()
	w.Talk(id, n.id)
	menu, _ := find[*proto.NpcWindow](cl.take())
	if menu == nil {
		t.Fatal("shop")
	}
	row := 0
	fields := strings.Split(menu.Text, "|")
	for i := 3; i < len(fields); i += 3 {
		if fields[i] == "突击" {
			row = i / 3
		}
	}
	if row == 0 {
		t.Fatal(menu.Text)
	}
	w.NpcWindowReply(id, n.id, menu.Seq, 0, fmt.Sprintf("%d|%d|2|0", row, slot+1))
	<-w.Leave(id, cl)
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	actor := -1
	w.Do(func() {
		e := w.players[id]
		p := e.pets.Pets[slot]
		if p.Skills[1] != 30 || e.char.Gold != 1000 {
			t.Error(p.Skills, e.char.Gold)
			return
		}
		e.pets.Battle = slot
		p.VariableAI = 10000
		foes := []*battle.Fighter{}
		for _, i := range []int{10, 11} {
			foes = append(foes, &battle.Fighter{Slot: i, Level: 12, HP: 2000, MaxHP: 2000, Atk: 2, Def: 2, Tactics: "gu:1"})
		}
		w.rnd = rand.New(rand.NewPCG(2370, 503))
		w.startBattleWith(e, foes, nil, nil)
		actor = e.fight.slot + 5
	})
	if actor < 0 {
		t.Fatal("missing battle")
	}
	cl.take()
	for i, kind := range []string{"charge", "attack"} {
		w.BattlePetCommand(id, 1, 11-i)
		w.BattleCommand(id, "guard", -1, 0)
		turn, _ := find[*proto.BattleTurn](cl.take())
		if turn == nil {
			t.Fatal("missing turn", i)
		}
		found := false
		for _, ev := range turn.Events {
			if ev.Actor == actor && ev.Kind == kind && ev.Skill == "突击" && (i == 0 || ev.Target == 11) {
				found = true
			}
		}
		if !found {
			t.Fatal(turn.Events)
		}
	}
}
