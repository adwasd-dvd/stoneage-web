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

func TestProfessionAreaMagicTargetsAndNativeCosts(t *testing.T) {
	for _, tc := range []struct {
		id, mp, mode int
	}{{7, 50, data.MagicTargetAllOtherSide}, {8, 100, data.MagicTargetAllOtherSide}, {9, 50, data.MagicTargetOneRow}} {
		use, ok := ProfessionUse(data.ProfessionSkill{ID: tc.id, Use: 1}, 10000)
		if !ok || use.MP != tc.mp || use.TargetMode != tc.mode {
			t.Errorf("area skill %d has wrong cost or target mode: %+v", tc.id, use)
		}
	}
	b := New(rnd(5))
	caster := player(10)
	b.Add(caster)
	for _, slot := range []int{0, 1, 2, 3, 6, 7, 11} {
		b.Add(&Fighter{Slot: slot, HP: 10000, MaxHP: 10000})
	}
	row := ProfessionSkillUse{TargetMode: data.MagicTargetOneRow}
	area := ProfessionSkillUse{TargetMode: data.MagicTargetAllOtherSide}
	if !b.ValidProfessionTarget(caster, 26, row) || b.ValidProfessionTarget(caster, 23, row) ||
		!b.ValidProfessionTarget(caster, 20, area) || b.ValidProfessionTarget(caster, 21, area) ||
		b.ValidProfessionTarget(caster, 22, area) || b.ValidProfessionTarget(caster, 0, area) {
		t.Fatal("the caster on side 1 must target only the opposing row or opposing side")
	}
	c := Command{Kind: Profession, Target: 26, ProfessionRank: 10, ProfessionSkill: &data.ProfessionSkill{ID: 9}}
	var ev []Event
	b.useProfessionSkill(caster, c, &ev)
	if len(ev) != 4 || ev[0].Target != 0 || ev[3].Target != 3 || ev[3].Combo || !ev[0].Combo || b.F[6].HP != 10000 {
		t.Fatalf("fireball should strike only the selected row in one animation: %+v", ev)
	}
	for i := range 4 {
		b.F[i].HP = 0
	}
	ev = nil
	b.useProfessionSkill(caster, c, &ev)
	if len(ev) != 2 || ev[0].Target != 6 || ev[1].Target != 7 {
		t.Fatalf("empty row should retarget to the other opposing row: %+v", ev)
	}
	b.F[0].HP, b.F[1].HP, b.F[2].HP = 10000, 10000, 10000
	c.Target, c.ProfessionRank, c.ProfessionSkill.ID, ev = 20, 3, 8, nil
	b.useProfessionSkill(caster, c, &ev)
	if len(ev) != 3 || ev[0].Target == ev[1].Target || ev[0].Target == ev[2].Target || ev[1].Target == ev[2].Target {
		t.Fatalf("rank-three current should select three distinct opponents: %+v", ev)
	}
}

func TestProfessionStormWaterAndThunderInteraction(t *testing.T) {
	wet, amplified := 0, 0
	for seed := uint64(1); seed <= 96; seed++ {
		b := New(rnd(seed))
		a := player(0)
		b.Add(a)
		d := &Fighter{Slot: 10, HP: 10000, MaxHP: 10000}
		b.Add(d)
		storm := Command{Kind: Profession, Target: 21, ProfessionRank: 10, ProfessionSkill: &data.ProfessionSkill{ID: 7}}
		thunder := Command{Kind: Profession, Target: 10, ProfessionRank: 10, ProfessionSkill: &data.ProfessionSkill{ID: 6}}
		var ev []Event
		b.useProfessionSkill(a, storm, &ev)
		if d.status[StWater] > 0 {
			wet++
			if d.status[StWater] != 5 || ev[0].Status != StWater || ev[0].Result == Dodge {
				t.Fatalf("bad storm status event: %+v", ev)
			}
			ev = nil
			b.useProfessionSkill(a, thunder, &ev)
			if len(ev) == 1 && ev[0].Damage >= 882 && ev[0].Damage <= 918 {
				amplified++
			}
			for range 5 {
				b.statusSeq(d, Command{}, &ev)
			}
			if d.status[StWater] != 0 {
				t.Fatal("water status did not expire after five actions")
			}
		}
	}
	if wet == 0 || amplified == 0 || amplified >= wet {
		t.Fatalf("missing outcomes for storm and thunder: wet %d amplified %d", wet, amplified)
	}
}
