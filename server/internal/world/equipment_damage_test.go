package world

import (
	"strings"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestEquipmentDamageLiveItemAndSocketing(t *testing.T) {
	w, db, _ := setup(t)
	c, _ := petOwner(t, w, db, "test gear", 80, 60)
	w.Do(func() {
		e := w.players[int(c.ID)]
		if def := w.game.Items[1877]; def == nil || def.OtherDamage != 125 {
			t.Errorf("live item 1877 = %+v, want 125 damage before the work-value cap", def)
			return
		}
		// Old inventory does not have an instance override for fixed table values.
		e.inv[data.SlotArm] = &Item{ID: 1877}
		e.inv = parseInventory(e.inv.String())
		if got := w.playerFighter(e, 0).OtherDamage; got != 100 {
			t.Errorf("fixed damage from legacy save = %d, want 100", got)
		}
		e.inv[data.SlotArm] = nil
		if got := w.playerFighter(e, 0).OtherDamage; got != 0 {
			t.Errorf("removed item retained %d damage in the next battle", got)
		}

		const sword, gem, claw = -175, -176, -177
		game := *w.game
		game.Items = map[int]*data.ItemDef{
			sword: {ID: sword, Type: data.ItemAxe, OtherDamage: 20, OtherDefense: -20, NeglectGuard: 70, TypeCode: "INSLAY"},
			gem:   {ID: gem, OtherDamage: 25, OtherDefense: -8, NeglectGuard: 2, TypeCode: "TEST"},
			claw:  {ID: claw, OtherDamage: 18, OtherDefense: 12, NeglectGuard: 7},
		}
		w.game = &game
		bag := data.EquipSlots
		e.inv[bag], e.inv[bag+1] = &Item{ID: sword}, &Item{ID: gem}
		if !w.inslay(e, bag, bag+1, 3) || !strings.Contains(e.inv[bag].Memo, "伤+45 吸-28") {
			t.Errorf("socketed item did not preserve both bonuses: %+v", e.inv[bag])
			return
		}
		e.inv = parseInventory(e.inv.String())
		e.inv[data.SlotArm], e.inv[bag] = e.inv[bag], nil
		e.inv[data.SlotShield] = &Item{ID: sword}
		e.char.Profession, e.char.ProfessionSkills = professionFighter, `[{"ID":43,"Proficiency":1000}]`
		scale := dualWeaponScale(e)
		want := battle.PhysicalEquipment{OtherDamage: 45 + 20*scale/100, OtherDefense: -28 - 20*scale/100, NeglectGuard: 70 + 70*scale/100}
		f := w.playerFighter(e, 0)
		if scale <= 0 || f.PhysicalEquipment != want {
			t.Errorf("socketed main hand and scaled offhand = %+v, want %+v (scale %d)", f.PhysicalEquipment, want, scale)
		}
		// Native durability loss deletes the item immediately but does not
		// recalculate the active fighter's cached work values.
		fight := &fight{b: battle.New(w.rnd), slot: 0}
		fight.b.Add(f)
		w.setDur(e, fight, e.inv[:], data.SlotArm, game.Items[sword], 0, false)
		if e.inv[data.SlotArm] != nil || f.PhysicalEquipment != want {
			t.Errorf("breakage changed cached active-battle equipment values: %+v", f.PhysicalEquipment)
			return
		}

		p := &Pet{}
		p.setItem(data.PetSlotClaw, &Item{ID: claw})
		e.pets.Pets[0] = p
		if got := w.petFighter(e, 0, 5).PhysicalEquipment; got != (battle.PhysicalEquipment{OtherDamage: 18, OtherDefense: 12, NeglectGuard: 7}) {
			t.Errorf("the active pet did not receive its own equipment: %+v", got)
		}
	})
}
