package world

import (
	"math/rand/v2"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestDualWeaponEquipmentAndCriticalPractice(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "dual weapon student", 80, 60)
	id, bag := int(c.ID), data.EquipSlots
	w.Do(func() {
		game := *w.game
		game.Items = map[int]*data.ItemDef{
			1: {ID: 1, Type: data.ItemSpear, MagicID: 1},
			2: {ID: 2, Type: data.ItemAxe, Argument: "攻", MagicID: 1, Attrib: 2, AttribValue: 10, HitBonus: 11, Parry: 8, AttachPile: 7},
			3: {ID: 3, Type: data.ItemBow, MagicID: -1},
			4: {ID: 4, Type: data.ItemWShield, MagicID: 1},
		}
		game.ProfessionSkills = map[int]data.ProfessionSkill{
			26: {ID: 26, Class: professionFighter, Use: 1, Function: "PROFESSION_WEAPON_FOCUS", Options: "枪"},
			43: {ID: 43, Class: professionFighter, Use: 1, Function: "PROFESSION_DUAL_WEAPON"},
		}
		bd := *game.Battle
		bd.Magics = map[int]*data.Magic{1: {Name: "测试精灵"}}
		game.Battle = &bd
		w.game = &game
		e := w.players[id]
		e.char.Profession, e.char.ProfessionLevel = professionFighter, 9
		e.char.ProfessionSkills = `[{"ID":26,"Proficiency":1000},{"ID":43,"Proficiency":2000}]`
		axe := &Item{ID: 2, Magic: &[2]int{1, 5}}
		axe.Mods[data.ModAtk], axe.Mods[data.ModQuick] = 41, -9
		axe.Mods[data.ModCritical] = 11
		e.inv[bag], e.inv[bag+1], e.inv[bag+2], e.inv[bag+3] = &Item{ID: 1}, axe, &Item{ID: 3}, &Item{ID: 4}
	})
	w.ItemMove(id, bag, -1)
	inv, _ := find[*proto.Inventory](cl.take())
	if inv == nil {
		t.Fatal("inventory update missing after equipping the first weapon")
	}
	for _, item := range inv.Items {
		if item.ID == 2 && (item.Equip != data.SlotShield || item.Params != "攻+9 敏-2 必杀+2 水+1") {
			t.Fatalf("inventory reported incorrect offhand slot or scaled stats: %+v", item)
		}
	}
	var base workStats
	w.Do(func() { base = w.stats(w.players[id]) })
	w.ItemMove(id, bag+1, data.SlotArm)
	w.Do(func() {
		e := w.players[id]
		if e.inv[data.SlotArm].ID != 1 || e.inv[data.SlotShield] != nil {
			t.Fatal("explicit main-hand drag bypassed native slot choice")
		}
	})
	w.ItemUse(id, bag+1, 0)
	w.Do(func() {
		e := w.players[id]
		it, s := e.inv[data.SlotShield], w.stats(e)
		if it == nil || it.ID != 2 || s.Atk-base.Atk != 9 || s.Quick-base.Quick != -2 ||
			s.Critical-base.Critical != 2 || s.Attr[1]-base.Attr[1] != 10 || s.HitBonus != 2 ||
			s.Parry != 1 || s.AttachPile != 1 {
			t.Fatalf("incorrect rank-one offhand stats: item=%+v base=%+v actual=%+v", it, base, s)
		}
		if m, _ := w.equipMagic(e, data.SlotShield); m != nil {
			t.Fatal("an offhand weapon's inlaid spirit is available")
		}
		if m, _ := w.equipMagic(e, data.SlotArm); m == nil || w.playerFighter(e, 0).Weapon != data.ItemSpear {
			t.Fatal("the offhand weapon changed the main hand's spirit or weapon type")
		}
	})
	w.ItemMove(id, bag+2, -1)
	w.ItemMove(id, data.SlotShield, data.SlotArm)
	w.Do(func() {
		e := w.players[id]
		if e.inv[data.SlotArm].ID != 3 || e.inv[data.SlotShield].ID != 2 {
			t.Fatal("the bow did not replace only the main hand, or a direct hand swap was allowed")
		}
	})
	w.ItemMove(id, data.SlotShield, -1)
	w.ItemMove(id, bag+2, -1)
	w.ItemMove(id, bag+3, data.SlotShield)
	w.Do(func() {
		e := w.players[id]
		if e.inv[data.SlotArm].ID != 1 || e.inv[data.SlotShield].ID != 4 {
			t.Fatal("main weapon and shield did not equip")
		}
		if m, _ := w.equipMagic(e, data.SlotShield); m == nil {
			t.Fatal("a real shield lost its spirit")
		}
		w.startBattleWith(e, []*battle.Fighter{{Slot: 10, HP: 1000, MaxHP: 1000}}, nil, nil)
		for seed := uint64(1); ; seed++ {
			rng := rand.New(rand.NewPCG(seed, 9))
			if rng.IntN(10001) > 1000 {
				rng.IntN(1)
				if rng.IntN(10001) > 2000 {
					w.rnd = rand.New(rand.NewPCG(seed, 9))
					break
				}
			}
		}
		e.fight.b.OnProfessionPractice(e.fight.b.F[e.fight.slot], battle.PracticeProfessionWeapon)
		got := learnedProfessionSkills(e)
		if got[0].Proficiency != 1001 || got[1].Proficiency != 2001 {
			t.Fatalf("main weapon plus shield must practice both learned passives: %+v", got)
		}
	})
	w.Leave(id, cl)
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if e.inv[data.SlotArm].ID != 1 || e.inv[data.SlotShield].ID != 4 || learnedProfessionSkills(e)[1].Proficiency != 2001 {
			t.Fatal("equipment or skill progress failed to survive login")
		}
	})
	w.ItemMove(id, data.SlotShield, -1)
	w.ItemUse(id, bag, 0)
	w.Do(func() {
		e := w.players[id]
		if it := e.inv[data.SlotShield]; it == nil || it.ID != 2 {
			t.Fatal("could not restore a second weapon through the inventory")
		}
	})
	w.Leave(id, cl)
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if it := e.inv[data.SlotShield]; it == nil || it.ID != 2 || w.stats(e).Atk-base.Atk != 9 {
			t.Fatal("the second weapon and its scaled bonus failed to survive login")
		}
		w.leaveProfession(e)
		if e.inv[data.SlotShield] != nil || e.inv[bag] == nil || e.inv[bag].ID != 2 || w.stats(e).Atk != base.Atk {
			t.Fatal("leaving the profession must return the second weapon to the bag without its bonus")
		}
	})
}
