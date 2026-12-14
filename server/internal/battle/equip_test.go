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

func TestEquipKeepsIceArrowForRemainingActions(t *testing.T) {
	for _, turns := range []int{1, 2} {
		b, p, enemy := itemBattle()
		enemy.Player = true // Use the explicit later attack instead of a random enemy command.
		p.Quick, p.FixQuick = 999, 999
		p.status[StIceArrow], p.professionIceLoss = turns, 25
		b.OnEquip = func(f *Fighter, _ Command) bool {
			f.ChangeEquipment(&Fighter{MaxHP: 300, Atk: 30, Def: 40, Quick: 101})
			return true
		}
		ev := b.Resolve(map[int]Command{p.Slot: {Kind: UseItem, Target: p.Slot, EquipGuard: "selected"}, enemy.Slot: {Kind: Attack, Target: p.Slot}})
		equip, attacked := -1, false
		for i, a := range ev {
			if a.Kind == Equip && a.Actor == p.Slot {
				equip = i
			}
			if equip >= 0 && i > equip && a.Actor == enemy.Slot && a.Target == p.Slot {
				attacked = true
			}
		}
		want := 101
		if turns == 2 {
			want = 75
		}
		if !attacked || p.Quick != want || p.FixQuick != 101 || p.status[StIceArrow] != turns-1 {
			t.Errorf("turns=%d quick=%d expected=%d attacked=%v events=%+v", turns, p.Quick, want, attacked, ev)
		}
	}
}
