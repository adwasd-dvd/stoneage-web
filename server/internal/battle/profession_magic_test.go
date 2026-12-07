package battle

import (
	"testing"

	"sa/server/internal/data"
)

func TestProfessionAttackMagicNativeCosts(t *testing.T) {
	for _, tc := range []struct{ id, raw, rank, mp int }{
		{1, 100, 1, 10}, {1, 2100, 3, 15}, {1, 4100, 5, 20}, {1, 6100, 7, 30}, {1, 9100, 10, 35},
		{6, 1000, 1, 10}, {6, 2100, 3, 20}, {6, 4100, 5, 25}, {6, 7100, 8, 30},
	} {
		use, ok := ProfessionUse(data.ProfessionSkill{ID: tc.id, Use: 1, MP: 10}, tc.raw)
		if !ok || use.Self || use.Rank != tc.rank || use.MP != tc.mp {
			t.Errorf("wrong cost or rank for %+v: %+v, available=%v", tc, use, ok)
		}
	}
}

func TestProfessionAttackMagicDamageAndEffects(t *testing.T) {
	volcano := &data.ProfessionSkill{ID: 1, Name: "火山泉", ReadySprite: 101697, AttackSprite: 101686,
		Options: "火|0|1|0|0|0|0|0|0|50|0|-50"}
	for rank, expectedSprite := range map[int]int{1: 101688, 5: 101687, 10: 101686} {
		normal, critical := 0, 0
		for seed := uint64(1); seed <= 72; seed++ {
			b := New(rnd(seed))
			f := player(0)
			f.MP = 0
			d := &Fighter{Slot: 10, HP: 1000, MaxHP: 1000, Reflect: 1, Parry: 700}
			b.Add(f)
			b.Add(d)
			d.status[StSleep] = 3
			var events []Event
			b.useProfessionSkill(f, Command{Kind: Profession, Target: 10, ProfessionRank: rank, ProfessionSkill: volcano}, &events)
			if len(events) != 1 || events[0].Result != MagicDamage || events[0].Effect != expectedSprite ||
				events[0].Att != "0|0|0|0|-50|101697" || events[0].ActorMP != 0 || d.status[StSleep] != 0 || d.Reflect != 1 {
				t.Fatalf("wrong fire spell hit and effects: %+v", events)
			}
			base, dmg := 100+rank*10, events[0].Damage
			if dmg >= base*98/100 && dmg <= base*102/100 {
				normal++
			} else if dmg >= (base*3/2)*98/100 && dmg <= (base*3/2)*102/100 {
				critical++
			} else {
				t.Fatalf("fire rank %d hit outside the native ranges: %d", rank, dmg)
			}
		}
		if normal == 0 || critical == 0 {
			t.Fatalf("did not exercise both fire rank %d ranges: normal %d, critical %d", rank, normal, critical)
		}
	}
}

func TestProfessionThunderRetargetsAndSplitsMountedDamage(t *testing.T) {
	b := New(rnd(5))
	f := player(0)
	f.ProfessionMagicPractice[ProfessionIce] = 25
	dead := &Fighter{Slot: 10, MaxHP: 1000}
	tgt := &Fighter{Slot: 11, HP: 40, MaxHP: 1000}
	tgt.Ride = &Mount{HP: 250, MaxHP: 250}
	b.Add(f)
	b.Add(dead)
	b.Add(tgt)
	spell := &data.ProfessionSkill{ID: 6, Name: "召雷术", ReadySprite: 101697, AttackSprite: 101628, Options: "电|0|1|0|0|0|0|0"}
	cmd := Command{Kind: Profession, Target: 10, ProfessionRank: 10, ProfessionSkill: spell}
	var events []Event
	trained := 0
	b.OnProfessionPractice = func(who *Fighter, kind ProfessionPractice) {
		if who != f || kind != PracticeProfessionThunder {
			t.Fatalf("wrong elemental training: %v", kind)
		}
		trained++
	}
	b.useProfessionSkill(f, cmd, &events)
	if len(events) != 1 || events[0].Target != 11 || events[0].Damage != 40 || !events[0].Fall || !events[0].Dead ||
		events[0].Damage+events[0].PetDamage < 367 || events[0].Damage+events[0].PetDamage > 382 || tgt.KilledBy != f.Slot || trained != 1 {
		t.Fatalf("thunder did not retarget, split and credit damage: %+v", events)
	}
	tgt.hidden, tgt.HP = true, 40
	cmd.Target, events = 11, nil
	b.useProfessionSkill(f, cmd, &events)
	if len(events) != 1 || events[0].Result != Dodge || tgt.HP != 40 {
		t.Fatalf("an underground enemy should dodge the spell: %+v", events)
	}
}
