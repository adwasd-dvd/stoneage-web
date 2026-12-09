package battle

import (
	"testing"

	"sa/server/internal/data"
)

func TestProfessionCallNatureUsesWholeProficiency(t *testing.T) {
	skill := data.ProfessionSkill{ID: 67, Name: "号召自然", Use: 1, MP: 14, ReadySprite: 101773}
	for _, tc := range []struct{ percent, hp int }{
		{10, 500}, {20, 500}, {21, 1000}, {40, 1000}, {41, 2000}, {60, 2000},
		{61, 2500}, {80, 2500}, {81, 3000}, {85, 3000}, {86, 3500}, {90, 3500},
		{91, 4000}, {95, 4000}, {96, 4500}, {99, 4500}, {100, 5000},
	} {
		use, ok := ProfessionUse(skill, tc.percent*100)
		if !ok || use.MP != 50 || use.Rank != tc.percent || use.TargetMode != data.MagicTargetAllMySide {
			t.Fatalf("wrong native skill parameters for %d: %+v", tc.percent, use)
		}
		b := New(rnd(1))
		caster := &Fighter{Slot: 10, Player: true, HP: 1, MaxHP: 6000}
		b.Add(caster)
		var events []Event
		b.useProfessionSkill(caster, Command{Kind: Profession, Target: 21, ProfessionRank: use.Rank, ProfessionSkill: &skill}, &events)
		if len(events) != 1 || events[0].Damage != tc.hp || events[0].Att != "0|0|0|0|0|101773" || caster.HP != tc.hp+1 {
			t.Fatalf("wrong heal at %d%%: %+v", tc.percent, events)
		}
	}
}

func TestProfessionCallNatureSplitsRiderAndPetShares(t *testing.T) {
	skill := &data.ProfessionSkill{ID: 67, Name: "号召自然"}
	b := New(rnd(1))
	caster := &Fighter{Slot: 0, Player: true, HP: 450, MaxHP: 500, MP: 20, Ride: &Mount{HP: 20, MaxHP: 500}}
	pet := &Fighter{Slot: 5, Pet: true, HP: 32, MaxHP: 500}
	dead := &Fighter{Slot: 1, Player: true, MaxHP: 500}
	hidden := &Fighter{Slot: 2, Pet: true, hidden: true, HP: 10, MaxHP: 500}
	enemy := &Fighter{Slot: 10, HP: 5, MaxHP: 500}
	for _, f := range []*Fighter{caster, pet, dead, hidden, enemy} {
		b.Add(f)
	}
	var events []Event
	cmd := Command{Kind: Profession, Target: 21, ProfessionRank: 10, ProfessionSkill: skill}
	b.useProfessionSkill(caster, cmd, &events)
	if len(events) != 0 || enemy.HP != 5 {
		t.Fatal("outside party was healed")
	}
	cmd.Target = 20
	b.NoRisk = true
	b.useProfessionSkill(caster, cmd, &events)
	if len(events) != 2 || events[0].Damage != 50 || events[0].PetDamage != 166 || events[0].RideHP != 186 ||
		events[0].ActorMP != 20 || events[0].Effect != sprHeal2 || events[0].Att != "0|0|0|0|0|101772" ||
		!events[0].Combo || events[1].Combo || events[1].Target != 5 || events[1].Damage != 166 || pet.HP != 198 ||
		pet.AIDelta != 0 || dead.HP != 0 || hidden.HP != 10 || enemy.HP != 5 {
		t.Fatalf("wrong party shares or targets: %+v", events)
	}
	b.NoRisk = false
	b.useProfessionSkill(caster, cmd, &events)
	b.useProfessionSkill(caster, cmd, &events)
	if pet.AIDelta != aiFixPetRecovery {
		t.Fatalf("pet recovery affinity must be granted once: %d", pet.AIDelta)
	}
}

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
	// _PREVENT_TEAMATTACK is off, so the caster's own row and side are valid too (#567).
	if !b.ValidProfessionTarget(caster, 26, row) || !b.ValidProfessionTarget(caster, 23, row) ||
		b.ValidProfessionTarget(caster, 22, row) ||
		!b.ValidProfessionTarget(caster, 20, area) || !b.ValidProfessionTarget(caster, 21, area) ||
		b.ValidProfessionTarget(caster, 22, area) || b.ValidProfessionTarget(caster, 0, area) {
		t.Fatal("the caster on side 1 may target any occupied row or either side")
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

func TestProfessionIceArrowSlowsForNativeDuration(t *testing.T) {
	for seed := uint64(1); seed <= 60; seed++ {
		b := New(rnd(seed))
		f := player(0)
		d := &Fighter{Slot: 10, HP: 1000, MaxHP: 1000, Quick: 160, Tactics: "gu:1"}
		b.Add(f)
		b.Add(d)
		cmd := Command{Kind: Profession, Target: 10, ProfessionRank: 10,
			ProfessionSkill: &data.ProfessionSkill{ID: 12, Name: "冰箭术", AttackSprite: 101648}}
		var ev []Event
		b.useProfessionSkill(f, cmd, &ev)
		if len(ev) != 1 || ev[0].Damage < 245 || ev[0].Damage > 255 {
			t.Fatalf("ice arrow should hit within the rank-ten range: %+v", ev)
		}
		if d.status[StIceArrow] == 0 {
			continue
		}
		if ev[0].Status != StIceArrow || d.status[StIceArrow] != 4 || d.Quick != 160 {
			t.Fatalf("ice arrow should apply the slow just before following actions: %+v", ev)
		}
		for range 3 {
			b.Resolve(nil)
			if d.Quick != 120 || !d.canMove() {
				t.Fatalf("ice arrow should reduce agility by one quarter without blocking actions: %d", d.Quick)
			}
		}
		b.Resolve(nil)
		if d.Quick != 160 || d.Status() != StNone {
			t.Fatal("ice arrow did not expire")
		}
		return
	}
	t.Fatal("no tested seed triggered the ice arrow status")
}

func TestProfessionBloodWormsTransfersImmediateAndPeriodicHealth(t *testing.T) {
	b := New(rnd(1))
	f := player(0)
	f.HP, f.MaxHP = 100, 300
	d := &Fighter{Slot: 10, HP: 500, MaxHP: 500, Ride: &Mount{HP: 500, MaxHP: 500}}
	b.Add(f)
	b.Add(d)
	var ev []Event
	b.useProfessionSkill(f, Command{Kind: Profession, Target: 10, ProfessionRank: 10,
		ProfessionSkill: &data.ProfessionSkill{ID: 10, Name: "嗜血蛊"}}, &ev)
	if len(ev) != 2 || ev[0].Status != StBloodWorms || ev[1].Kind != Regen ||
		ev[1].Damage != (ev[0].Damage+ev[0].PetDamage)/5 || d.status[StBloodWorms] != 6 {
		t.Fatalf("expected immediate blood transfer and five ticks: %+v", ev)
	}
	for range 4 {
		ev = nil
		if _, ok := b.statusSeq(d, Command{Kind: Guard}, &ev); !ok ||
			len(ev) != 2 || ev[0].Damage != 20 || ev[0].PetDamage != 20 || ev[1].Damage != 2 {
			t.Fatalf("periodic rank bug should still split 40 damage and heal 2: %+v", ev)
		}
	}
	d.HP, d.Ride.HP = 20, 20
	ev = nil
	if _, ok := b.statusSeq(d, Command{Kind: Guard}, &ev); ok || len(ev) != 2 ||
		!ev[0].Dead || !ev[0].Fall || d.KilledBy != f.Slot || ev[1].Damage != 2 {
		t.Fatalf("lethal blood worms must stop the action and record the kill: %+v", ev)
	}
}

func TestProfessionBloodConvertsHealthAtZeroMP(t *testing.T) {
	cmd := Command{Kind: Profession, Target: 0, ProfessionRank: 10,
		ProfessionSkill: &data.ProfessionSkill{ID: 11, Use: 1, Name: "嗜血成性"}}
	use, ok := ProfessionUse(*cmd.ProfessionSkill, 10000)
	if !ok || !use.Self || use.MP != 0 {
		t.Fatalf("blood conversion must be available at zero MP: %+v", use)
	}
	b := New(rnd(7))
	f := player(0)
	f.HP, f.MaxHP, f.MP, f.MaxMP, f.Luck = 200, 200, 0, 40, 0
	b.Add(f)
	var ev []Event
	b.useProfessionSkill(f, cmd, &ev)
	if len(ev) != 2 || ev[0].Damage < 117 || ev[0].Damage > 122 || ev[0].ActorHP != f.HP ||
		f.MP != 40 || ev[1].Kind != Regen || ev[1].MPDamage != 40 {
		t.Fatalf("expected life cost and capped MP restoration: %+v, HP %d MP %d", ev, f.HP, f.MP)
	}
	f.HP, f.MP, ev = 1, 0, nil
	b.useProfessionSkill(f, cmd, &ev)
	if len(ev) != 1 || ev[0].Damage != 0 || f.HP != 1 || f.MP != 0 {
		t.Fatalf("at one HP blood conversion should have no effect: %+v", ev)
	}
}

func TestProfessionChargedSpellsUseNativeReleaseTurns(t *testing.T) {
	for _, tc := range []struct{ id, target, release int }{{13, 10, 2}, {3, 21, 3}} {
		b := New(rnd(12))
		f := player(0)
		b.Add(f)
		for i := 10; i < 14; i++ {
			b.Add(&Fighter{Slot: i, HP: 2000, MaxHP: 2000, Atk: 100, Def: 100, Quick: 100, Tactics: "gu:1"})
		}
		spell := &data.ProfessionSkill{ID: tc.id, Name: "charged spell"}
		ev := b.Resolve(map[int]Command{0: {Kind: Profession, Target: tc.target, ProfessionRank: 10, ProfessionSkill: spell}})
		if len(ev) == 0 || !f.ProfessionCharging() {
			t.Fatalf("skill %d is missing the initial charge", tc.id)
		}
		if tc.id == 13 {
			b.F[10].HP = 0
		}
		for round := 2; round <= tc.release; round++ {
			ev = b.Resolve(map[int]Command{0: {Kind: Escape}})
			var own []Event
			for _, e := range ev {
				if e.Actor == f.Slot {
					own = append(own, e)
				}
			}
			if round < tc.release {
				if len(own) != 1 || own[0].Kind != Charge || !f.ProfessionCharging() {
					t.Fatalf("skill %d released too soon in round %d: %+v", tc.id, round, own)
				}
				continue
			}
			if len(own) == 0 || own[0].Kind != Magic || f.ProfessionCharging() || f.Escaped {
				t.Fatalf("skill %d failed to release in round %d: %+v", tc.id, round, own)
			}
			if tc.id == 13 && (len(own) != 1 || own[0].Target <= 10) {
				t.Fatalf("fire spear should retarget the fallen foe: %+v", own)
			}
			if tc.id == 3 {
				if len(own) != 4 {
					t.Fatalf("max-rank doom should target the whole opposing side: %+v", own)
				}
				scared := false
				for _, e := range own {
					if e.Result == MagicDamage {
						scared = true
						if e.Status != StFear || e.Damage < 539 || e.Damage > 561 {
							t.Fatalf("max-rank doom did not deal expected damage or cause fear: %+v", e)
						}
					}
				}
				if !scared {
					t.Fatal("test should exercise a successful doom hit")
				}
			}
		}
	}
}

func TestProfessionChargeCancelsWhenCasterIsKnockedOut(t *testing.T) {
	b := New(rnd(18))
	f := player(0)
	b.Add(f)
	b.Add(player(1))
	b.Add(&Fighter{Slot: 10, HP: 2000, MaxHP: 2000, Tactics: "gu:1"})
	b.Resolve(map[int]Command{0: {Kind: Profession, Target: 21, ProfessionRank: 10, ProfessionSkill: &data.ProfessionSkill{ID: 3}}})
	f.HP = 0
	b.OnKnockout = func(who *Fighter) (int, string) { return 40, "替身娃娃" }
	ev := b.Resolve(nil)
	if !f.Alive() || f.ProfessionCharging() || len(b.professionChargers) != 0 {
		t.Fatalf("revival resumed a cancelled charge: %+v", ev)
	}
	for _, e := range b.Resolve(nil) {
		if e.Actor == f.Slot && (e.Kind == Charge || e.Kind == Magic) {
			t.Fatalf("stale magic after recovering from a knockout: %+v", e)
		}
	}
}

func TestProfessionMagicEquipmentLayers(t *testing.T) {
	caster, target := player(0), player(10)
	caster.ProfessionMagicPractice = [3]int{20, 0, 25}
	target.EquippedMagic.ProfessionResist = [3]int{10, 20, 25}
	target.EquippedMagic.ProfessionSuit = [3]int{20, 10, 0}
	target.magStatus, target.magN = magFire, 50
	if damage := professionMagicDamage(caster, target, ProfessionFire, 200, false); damage != 84 {
		t.Fatalf("fire equipment and spirit resistance should combine in two factors: %d", damage)
	}
	if damage := professionMagicDamage(caster, target, ProfessionThunder, 200, false); damage != 162 {
		t.Fatalf("thunder should use the reference's ice resistance and thunder suit slots: %d", damage)
	}
	caster.ProfessionMagicPractice = [3]int{}
	target.EquippedMagic.ProfessionSuit = [3]int{}
	target.EquippedMagic.ProfessionResist[ProfessionIce] = 30
	target.magN = 20
	if damage := professionMagicDamage(caster, target, -1, 100, true); damage != 64 {
		t.Fatalf("doom should average the reference's three equipment-modified components: %d", damage)
	}
	if damage := professionMagicDamage(caster, target, -1, 100, false); damage != 100 {
		t.Fatalf("elemental armor should leave neutral profession magic alone: %d", damage)
	}
}

func TestProfessionAndSpiritMagicEquipmentDodge(t *testing.T) {
	var spiritDodges, professionDodges [2]int
	for i, qu := range []int{0, 60} {
		for seed := uint64(1); seed <= 300; seed++ {
			b := New(rnd(seed))
			f, d := player(0), player(10)
			d.Luck = 0
			d.EquippedMagic.Dodge = qu
			if b.magicDodge(d, 2) {
				spiritDodges[i]++
			}
			b.Add(f)
			b.Add(d)
			var ev []Event
			b.useProfessionSkill(f, Command{Kind: Profession, Target: 10, ProfessionRank: 1,
				ProfessionSkill: &data.ProfessionSkill{ID: 1}}, &ev)
			if ev[0].Result == Dodge {
				professionDodges[i]++
			}
		}
	}
	if spiritDodges[0] != 0 || professionDodges[0] != 0 || professionDodges[1] == 0 || spiritDodges[1] <= professionDodges[1] {
		t.Fatalf("QU should protect against both systems at different rates: spirit %v, profession %v",
			spiritDodges, professionDodges)
	}
}

func TestSpiritMagicUsesEquipmentElementalResistance(t *testing.T) {
	hit := func(resistance [4]int) int {
		b := New(rnd(9))
		f, d := player(0), player(10)
		d.Luck, d.HP, d.MaxHP = 0, 1000, 1000
		d.EquippedMagic.SpiritResist = resistance
		f.Mag = &MagicSkill{Lv: [4]int{100, 100, 100, 100}}
		b.Add(f)
		b.Add(d)
		b.AttMagics = make([]data.AttMagic, 2)
		b.AttMagics[1].Field[1][2] = true
		var ev []Event
		b.attackMagic(f, Command{Target: d.Slot, Magic: &data.Magic{Name: "火系精灵", Option: "火|100|1"}}, &ev)
		if len(ev) != 1 || ev[0].Result != MagicDamage {
			t.Fatalf("expected a single spirit spell impact: %+v", ev)
		}
		return ev[0].Damage
	}
	if baseline, wrong, fire := hit([4]int{}), hit([4]int{0, 40}), hit([4]int{0, 0, 40}); wrong != baseline || fire >= baseline {
		t.Fatalf("expected only the matching spirit element to reduce damage: base %d, water %d, fire %d", baseline, wrong, fire)
	}
}

func TestProfessionIceMirrorUsesDefenderAndOriginalCosts(t *testing.T) {
	for _, tc := range []struct{ raw, rank, mp int }{
		{100, 1, 20}, {2100, 3, 25}, {4100, 5, 30}, {6100, 7, 35}, {8100, 9, 40}, {10000, 10, 40},
	} {
		use, ok := ProfessionUse(data.ProfessionSkill{ID: 14, Use: 1, MP: 10}, tc.raw)
		if !ok || use.Self || use.Rank != tc.rank || use.MP != tc.mp {
			t.Errorf("wrong Ice Mirror cost or rank for %+v: %+v", tc, use)
		}
	}
	target := &Fighter{Player: true, Def: 400, Base: [4]float64{0, 0, 10099}}
	if got := professionIceMirrorPower(target, 1); got != 175 {
		t.Errorf("rank one power = %d, want 175", got)
	}
	target.Def = 1500
	if got := professionIceMirrorPower(target, 10); got != 1440 {
		t.Errorf("player power = %d, want 1440", got)
	}
	target.Player, target.Pet = false, true
	if got := professionIceMirrorPower(target, 10); got != 1440 {
		t.Errorf("battle pet power = %d, want 1440", got)
	}
	target.Pet = false
	if got := professionIceMirrorPower(target, 10); got != 800 {
		t.Errorf("enemy power = %d, want capped 800", got)
	}
	target.Player, target.Def = true, 100
	target.Ride = &Mount{HP: 400, Def: 500}
	if got := professionIceMirrorPower(target, 10); got != 468 {
		t.Errorf("mounted defender power = %d, want 468", got)
	}
}

func TestProfessionIceMirrorRetargetsAndUsesElementalResistance(t *testing.T) {
	skill := &data.ProfessionSkill{ID: 14, Name: "冰镜术", ReadySprite: 101697, AttackSprite: 101652,
		Options: "冰|0|1|0|0|0|0|0|0|50|0|-50"}
	for _, tc := range []struct {
		casterSlot, targetSlot, retiredSlot, wantDamage int
		animation                                       string
	}{
		{0, 12, 10, 315, "0|0|0|0|-50|101697"},
		{10, 2, 0, 315, "0|0|0|0|50|101697"},
	} {
		b := New(rnd(3))
		caster := &Fighter{Slot: tc.casterSlot, Player: true, HP: 1000, MP: 15}
		target := &Fighter{Slot: tc.targetSlot, HP: 1000, Def: 600, Base: [4]float64{0, 0, 10000}}
		target.EquippedMagic.ProfessionSuit[ProfessionIce] = 50
		b.Add(caster)
		b.Add(target)
		b.Add(&Fighter{Slot: tc.retiredSlot, HP: 0})
		var practice int
		b.OnProfessionPractice = func(f *Fighter, skill ProfessionPractice) {
			if f == caster && skill == PracticeProfessionIce {
				practice++
			}
		}
		var events []Event
		b.useProfessionSkill(caster, Command{Kind: Profession, Target: tc.retiredSlot, ProfessionSkill: skill, ProfessionRank: 10}, &events)
		if len(events) != 1 || events[0].Target != target.Slot || events[0].Effect != 101652 ||
			events[0].Damage != tc.wantDamage || events[0].ActorMP != 15 || events[0].Att != tc.animation || practice != 1 {
			t.Fatalf("unexpected Ice Mirror event: %+v, practice %d", events, practice)
		}
	}
}

func TestProfessionIceMirrorInitiativeUsesCasterQuickness(t *testing.T) {
	b := New(rnd(4))
	caster := &Fighter{Slot: 0, Player: true, HP: 1000, Quick: 120,
		Ride: &Mount{HP: 1000, Quick: 1000}}
	target := &Fighter{Slot: 10, Player: true, HP: 1000, Quick: 106}
	b.Add(caster)
	b.Add(target)
	skill := &data.ProfessionSkill{ID: 14}
	events := b.Resolve(map[int]Command{
		caster.Slot: {Kind: Profession, Target: target.Slot, ProfessionSkill: skill, ProfessionRank: 10},
		target.Slot: {Kind: Guard},
	})
	if len(events) != 2 || events[0].Actor != target.Slot || events[0].Kind != Guard || events[1].Kind != Magic {
		t.Fatalf("Ice Mirror should use the original 20–50%% initiative penalty before the mount's speed: %+v", events)
	}
}
