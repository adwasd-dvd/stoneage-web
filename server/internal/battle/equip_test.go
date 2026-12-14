package battle

import "testing"

func TestEquipAtAction(t *testing.T) {
	b, p, e := itemBattle()
	p.Quick, p.FixQuick = 999, 999
	p.HP, p.MP = 20, 40
	p.Reflect = 2
	p.professionModifiers[1].turns = 3
	p.professionModifiers[1].percent = 20
	used := 0
	cmd := Command{Kind: UseItem, Target: p.Slot, EquipGuard: "selected"}
	b.OnEquip = func(f *Fighter, _ Command) bool {
		used++
		f.ChangeEquipment(&Fighter{Atk: 15, Def: 20, Quick: 17, MaxHP: 30, MaxMP: 25, Sprite: 100002})
		return true
	}
	ev := b.Resolve(map[int]Command{p.Slot: cmd})
	if used != 1 || len(ev) == 0 || ev[0].Kind != Equip || ev[0].Consume || ev[0].ActorMP != 25 || ev[0].HP != 20 || ev[0].Equipment == nil || ev[0].Sprite != 100002 {
		t.Fatalf("missing gear transition: %+v", ev)
	}
	if p.FixDef != 20 || p.Def != 24 || p.professionModifiers[1].turns != 2 {
		t.Error("lost or double applied modifier")
	}
	// No action after the owner has fallen, even if a surviving ally can fight.
	p.HP = 0
	b.Add(player(1))
	b.Resolve(map[int]Command{p.Slot: cmd})
	if used != 1 || e.HP <= 0 {
		t.Error("acted while down")
	}
}
