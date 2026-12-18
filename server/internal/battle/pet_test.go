package battle

import (
	"testing"

	"sa/server/internal/data"
)

func pet(slot, loyalty int) *Fighter {
	d := Derive(1000, 1000, 1000, 1000)
	f := &Fighter{Slot: slot, Name: "pet", Level: 1, HP: d.HP, MaxHP: d.HP, Atk: d.Atk, Def: d.Def, Quick: d.Quick,
		Pet: true, Loyalty: loyalty, Base: [4]float64{1000, 1000, 1000, 1000}}
	f.Skills[0] = &data.Skill{ID: 1, Name: "攻击", Func: "PETSKILL_NormalAttack", Field: 1, Target: 6}
	return f
}

func foe(slot int) *Fighter {
	d := Derive(500, 100, 100, 100)
	return &Fighter{Slot: slot, Name: "e", Level: 1, HP: d.HP, MaxHP: d.HP, Atk: 1, Def: d.Def, Quick: d.Quick,
		Tactics: "gu:1", Base: [4]float64{500, 100, 100, 100}}
}

// 忠诚度 80 以上一定听话；不到 10 的宠物会打主人或逃走。
func TestPetLoyalCheck(t *testing.T) {
	b := New(rnd(1))
	b.Add(player(0))
	b.Add(pet(5, 100))
	b.Add(foe(15))
	for i := 0; i < 50; i++ {
		var ev []Event
		c, ok := b.loyalCheck(b.F[5], Command{Kind: Attack, Target: 15}, &ev)
		if !ok || len(ev) != 0 || c.Target != 15 {
			t.Fatalf("忠诚度 100 应听话：%+v %+v", c, ev)
		}
	}
	b.F[5].Loyalty = 0
	owner, leave := 0, 0
	for i := 0; i < 200; i++ {
		b.F[5].Escaped = false
		var ev []Event
		c, ok := b.loyalCheck(b.F[5], Command{Kind: Attack, Target: 15}, &ev)
		if len(ev) == 0 || ev[0].Kind != Disobey {
			t.Fatal("不听话时先送出 Disobey")
		}
		switch {
		case !ok:
			leave++
			if !b.F[5].Escaped || ev[len(ev)-1].Kind != Leave {
				t.Fatal("逃走的宠物离开战场")
			}
		case c.Kind == Attack && c.Target == 0:
			owner++
		default:
			t.Fatalf("忠诚度 0 只会打主人或逃走：%+v", c)
		}
	}
	// 60% 打主人、40% 逃走
	if owner < 90 || leave < 50 {
		t.Errorf("打主人 %d 次、逃走 %d 次", owner, leave)
	}
	// 没有技能的宠物不听话时什么也不做
	b.F[5].Escaped = false
	b.F[5].Skills = [7]*data.Skill{}
	b.F[5].Loyalty = 0
	var ev []Event
	if c, ok := b.loyalCheck(b.F[5], Command{Kind: Attack, Target: 15}, &ev); !ok || c.Kind != None {
		t.Errorf("没有技能的宠物不听话时不行动：%+v", c)
	}
}

// 主人逃走时宠物跟着离开；打自己的宠物忠诚度下降。
func TestPetEscapeWithOwner(t *testing.T) {
	for seed := uint64(1); seed < 50; seed++ {
		b := New(rnd(seed))
		p := player(0)
		p.Luck = 5 // 运气 5 的逃跑机率 95%
		b.Add(p)
		b.Add(pet(5, 100))
		b.Add(foe(15))
		b.Resolve(map[int]Command{0: {Kind: Escape}, 5: {Kind: Guard}})
		if p.Escaped {
			if b.F[5].Alive() {
				t.Fatal("主人逃走时宠物也要离开")
			}
			return
		}
	}
	t.Fatal("一直逃不掉")
}

func TestSekkan(t *testing.T) {
	b := New(rnd(3))
	b.Add(player(0))
	b.Add(pet(5, 100))
	b.Add(foe(15))
	b.attackOnce(b.F[0], b.F[5], attackOpts{}, false)
	if b.F[5].AIDelta != aiFixSekkan {
		t.Errorf("主人打自己的宠物，忠诚度变动 %d", b.F[5].AIDelta)
	}
}

// 捕获机率（BATTLE_CaptureCheck）：HP 越少越好抓，最多 99%。
func TestCaptureRate(t *testing.T) {
	a := player(0)
	a.Charm, a.Level, a.Luck = 60, 10, 1
	d := foe(15)
	d.Level, d.Seed = 5, &PetSeed{Capture: true, Get: 11}
	New(rnd(1)).Add(a)
	full := CaptureRate(a, d)
	d.HP = 1
	low := CaptureRate(a, d)
	if low <= full || low > 99 {
		t.Errorf("HP 越少越好抓：满血 %v、剩 1 %v", full, low)
	}
	// (10 − 1/MaxHP + 10/2 − 5/2 + 敏捷差/15 + 11 + 1) × 60 / 50
	want := (10 - 1.0/float64(d.MaxHP) + 5 - 2.5 + float64(a.FixQuick)/15 - float64(d.FixQuick)/15 + 12) * 60 / 50
	if low != want {
		t.Errorf("机率应为 %v，实际 %v", want, low)
	}
	d.Seed.Capture = false
	if CaptureRate(a, d) != 0 {
		t.Error("不能捕获的敌人机率为 0")
	}
}

func TestProfessionDocileStacksAndCanOffsetNegativeCaptureRate(t *testing.T) {
	b := New(rnd(3))
	caster, catcher, enemy := player(0), player(1), foe(10)
	for _, f := range []*Fighter{caster, catcher, enemy} {
		b.Add(f)
	}
	catcher.Level, catcher.CharID, catcher.Charm, catcher.Luck, catcher.FixQuick = 20, 1, 50, 0, 0
	enemy.Level, enemy.HP, enemy.MaxHP, enemy.FixQuick = 20, 25, 25, 0
	enemy.Seed = &PetSeed{Capture: true, Get: 10}
	initial := CaptureRate(catcher, enemy)
	if initial != -5 {
		t.Fatalf("fixture should require a capture bonus, got %.2f", initial)
	}

	skill := &data.ProfessionSkill{ID: 56, Name: "驯服宠物", Use: 1, MP: 10, ReadySprite: 29221, AttackSprite: 101625}
	use, active := ProfessionUse(*skill, 10000)
	if !active || use.MP != 10 || use.TargetMode != data.MagicTargetOther || use.Rank != 10 {
		t.Fatalf("incorrect native activation: %+v", use)
	}
	var ev []Event
	b.useProfessionSkill(caster, Command{Kind: Profession, Target: catcher.Slot, ProfessionRank: use.Rank, ProfessionSkill: skill}, &ev)
	if catcher.CaptureUp < 27 || catcher.CaptureUp > 33 || caster.CaptureUp != 0 ||
		CaptureRate(catcher, enemy) != initial+float64(catcher.CaptureUp) || len(ev) != 1 ||
		ev[0].Target != catcher.Slot || ev[0].Effect != 101625 {
		t.Fatalf("wrong capture bonus %d, rate %.2f or effect %+v", catcher.CaptureUp, CaptureRate(catcher, enemy), ev)
	}
	earlier := catcher.CaptureUp
	b.useItem(catcher, Command{Kind: UseItem, ItemFunc: "ITEM_useCaptureUp", ItemArg: "50", Target: catcher.Slot}, &ev)
	if added := catcher.CaptureUp - earlier; added < 45 || added > 55 {
		t.Fatalf("capture fruit did not stack with the profession: %d", added)
	}
	b.useProfessionSkill(caster, Command{Kind: Profession, Target: enemy.Slot, ProfessionRank: use.Rank, ProfessionSkill: skill}, &ev)
	if enemy.CaptureUp != 0 {
		t.Fatal("the skill must not grant capture ability to enemies")
	}

	enemy.Level = catcher.Level + 6
	if CaptureRate(catcher, enemy) != 0 {
		t.Fatal("capture bonus incorrectly bypassed the level requirement")
	}
	b.capture(catcher, enemy.Slot, &ev)
	if ev[len(ev)-1].OK || catcher.CaptureUp != 0 {
		t.Fatal("ineligible attempt succeeded or retained its bonus")
	}

	enemy.Level, catcher.CaptureUp = catcher.Level, 200
	if CaptureRate(catcher, enemy) != 99 {
		t.Fatal("valid capture should be capped even with stacked bonuses")
	}
	enemy.Seed.Capture = false
	if CaptureRate(catcher, enemy) != 0 {
		t.Fatal("non-capturable enemy received a chance from the bonus")
	}
}

func TestCaptureOnly(t *testing.T) {
	for _, change := range []string{"escape", "hidden", "replace", "dead", "invalid"} {
		t.Run(change, func(t *testing.T) {
			b := New(rnd(1))
			p, baby, other := player(0), foe(15), foe(16)
			b.Add(p)
			b.Add(baby)
			b.Add(other)
			c := Command{Kind: Capture, Target: baby.Slot, CaptureOnly: baby}
			switch change {
			case "escape":
				baby.Escaped = true
			case "hidden":
				baby.hidden = true
			case "replace":
				b.Add(foe(15))
			case "dead":
				baby.HP = 0
			case "invalid":
				c.Target = -1
			}
			var ev []Event
			b.CanCapture = func(a, d *Fighter) bool { return false }
			b.act(p, c, &ev)
			if len(ev) != 1 || ev[0].Kind != None || ev[0].Target != -1 {
				t.Fatalf("redirected locked catch: %+v", ev)
			}
			c.CaptureOnly = nil
			ev = nil
			b.act(p, c, &ev)
			if len(ev) != 1 || ev[0].Kind != Capture || ev[0].Target < 0 {
				t.Fatalf("normal capture lost retargeting: %+v", ev)
			}
		})
	}
}

func TestCaptureOnlySwappedTwins(t *testing.T) {
	b := New(rnd(1))
	p, baby, twin := player(0), foe(15), foe(16)
	p.CaptureUp = 100
	b.Add(p)
	for _, f := range []*Fighter{baby, twin} {
		f.Name, f.Level, f.HP = "同名幼宠", 1, 1
		f.Seed = &PetSeed{Capture: true}
		b.Add(f)
	}
	cmd := Command{Kind: Capture, Target: baby.Slot, CaptureOnly: baby}
	baby.Slot, twin.Slot = twin.Slot, baby.Slot
	b.F[baby.Slot], b.F[twin.Slot] = baby, twin

	var checked []*Fighter
	b.CanCapture = func(_, target *Fighter) bool {
		checked = append(checked, target)
		return true
	}
	var ev []Event
	b.act(p, cmd, &ev)
	if len(ev) != 1 || ev[0].Kind != None || ev[0].Target != -1 || len(checked) != 0 ||
		p.CaptureUp != 100 || baby.Captured || twin.Captured {
		t.Fatalf("stale command: events=%+v checks=%d bonus=%d", ev, len(checked), p.CaptureUp)
	}

	cmd.Target = baby.Slot
	ev = nil
	b.act(p, cmd, &ev)
	if len(ev) != 1 || ev[0].Kind != Capture || ev[0].Target != baby.Slot || !ev[0].OK ||
		len(checked) != 1 || checked[0] != baby || p.CaptureUp != 0 || !baby.Captured || twin.Captured {
		t.Fatalf("renewed command: events=%+v checks=%d bonus=%d", ev, len(checked), p.CaptureUp)
	}
}

// BATTLE_PetRandomSkill under _FIXWOLF excludes only skill 600, not
// empty slots. A normal, obedient order must still be able to transform.
func TestWolfRandomSkill(t *testing.T) {
	wolf := &data.Skill{ID: 600, Func: "PETSKILL_Vary", Field: 1, Target: 5}
	for _, id := range []int{980, 981, 982, 983, 984, 985} {
		b, p := skillBattle(17, bigFoe(15))
		p.TempNo = id
		p.Skills[2] = wolf
		hits, rests, changes := 0, 0, 0
		for range 256 {
			c := b.petRandomSkill(p)
			switch {
			case c.Skill == wolf:
				changes++
			case c.Skill == p.Skills[0] && c.Target == 15:
				hits++
			case c.Kind == None:
				rests++
			default:
				t.Fatal(id, c)
			}
		}
		if hits == 0 || rests == 0 || (changes > 0) != (id == 980 || id == 985) {
			t.Fatalf("template %d hits=%d rests=%d changes=%d", id, hits, rests, changes)
		}
		if id == 981 {
			for i := range p.Skills {
				p.Skills[i] = wolf
			}
			if b.petRandomSkill(p).Kind != None {
				t.Fatal("no alternative")
			}
			petUse(b, wolf, p.Slot)
			if !p.WolfForm() {
				t.Fatal("ordinary command refused")
			}
		}
	}
}
