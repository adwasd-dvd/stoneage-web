package battle

import (
	"strings"

	"sa/server/internal/data"
)

// 其余的宠物技能（pet_skill.c 的设定 + battle.c / battle_event.c 的执行），只实现这台服务端的宏开着的部分：
//
//	FallGround      落马术：攻%，打中骑着的人时 RAND(0,100) > 50 就落马
//	AttackCrazed    狂乱暴走：攻 ×0.8 防 ×0.7，打 N 下（第二下起打对方随机的人，不含 9 / 19 号位），会被反击；参数不是数字时只打一下
//	BattleTearDamage 撕裂伤口：攻 ×0.9 防 ×0.8，再加上对方缺的 HP 的 %（对方满血时没有伤害）
//	Gyrate          回旋攻击：攻%，打目标那一整排每人一下
//	Abduct          旅程伙伴：带着对方一起离开战场（对方是宠物时按忠诚度），自己一定离开；对玩家没有效果
//	SetMagicPet     大地铠甲 / 束缚 / 脱力 / 乏劲：N 回合的加减；与职业技能共用攻防敏计时，HP 是回复
//	Mdfyattack      属性转换攻击：攻方属性当作只有那一种；Modifyattack 强化攻击：对方有那个属性时 +20%
//	BattleTimid     怯战：攻 ×0.7 防 ×0.4 敏 ×0.8，打中后 15% 把对方赶出战场；2BattleTimid 狂狮怒吼：命% 的机率把宠物赶回去
//	Refresh         破除沉默 / 净化：同 MAGIC_StatusRecovery；Deeppoison 剧毒：同 MAGIC_StatusChange（回合数 +2）
//	Regret          憾甲一击：打目标，目标是宠物时连主人一起打（×0.8），每下 20% 晕眩（这回合与下回合不能行动）
//	BattleModel     群蜂乱舞 / 肆无忌蛋：N 个物件分给敌方每人，打中时附加状态
//	ShowMercy       手下留情：普通攻击，打不死对方
//	Vary            暗月变身：变成狼人 6 次行动（攻 ×1.3、防 ×0.5、敏 ×1.3），原版这些加减只改到 WORKFIX*，这里直接加在工作值上
//	SetDuck         闪避术：3 回合 61% 自动闪避
//	SpeedyAttack    疾速攻击：防按参数扣减，出手速度 ×1.3；DamageToHp2 浴血狂袭：攻敏 ×1.2、会心 ×1.3、出手 ×1.2、吸血 50%
//	Lighttakeed     穿透术 / 破镜重圆：对方的光镜守正好是这种时，自己也得到一次
//	Steal           偷窃：50% 偷走玩家的钱（8..12%）或随机一件道具（不会给偷的人），之后离开战场（由世界层处理）
//	BatFly / DivideAttack  群蝠四窜 / 分身地裂：敌方每人扣 HP 的固定比例（不会闪避），群蝠的伤害回到自己身上
// 除了普通攻击那一组（连续攻击、一击必杀、狂暴攻击、疾速攻击、狂乱暴走、手下留情…），技能攻击都不会引起反击。
// 乌力化 / 媚惑术的变身与火线猎杀的火魔法在 item2.go；E啮齿术的损坏装备由世界层做（crush.go OnTooth）。
// 名字没有登记在 PETSKILL_functbl 的（MpDamage2、deadattack、Relifeact、SelfExplodeAttack、BecomeEatting）什么也不做。

// 世界层要处理的事件
const (
	Flee     Kind   = "flee"   // 被赶出 / 自己离开战场（怯战、旅程伙伴、偷窃）：Actor 是离开的人
	Abduct   Kind   = "abduct" // 旅程伙伴：OK 表示带走了对方
	Steal    Kind   = "steal"  // 偷窃：OK 表示得手，Result 是 "gold" 或 "item"（由世界层扣）
	Donation Result = "donation"
	Vary     Kind   = "vary" // 变身 / 变回：Sprite 是新的图
)

// unregistered 是 petskill.txt 里写了、但 PETSKILL_functbl 没有的函数名（PETSKILL_Use 失败，什么也不做）。
// petskill2.txt 新出现的进化、挑衅反击、食物化、偷窃T改、黏液攻击、魔幻之术、骑乘术、增时等也都没有登记。
// 技能 502 写成 EnemyHELP，原版回调表里的 EnemyHelp 区分大小写。
var unregistered = map[string]bool{"PETSKILL_MpDamage2": true, "PETSKILL_deadattack": true, "PETSKILL_Relifeact": true,
	"PETSKILL_SelfExplodeAttack": true, "PETSKILL_BecomeEatting": true, "PETSKILL_Evolution": true, "PETSKILL_ProvokeFight": true,
	"PETSKILL_Becomefood": true, "PETSKILL_FixBecomefood": true, "PETSKILL_Steal2": true, "PETSKILL_Mucus": true, "PETSKILL_Take": true,
	"PETSKILL_Ride": true, "PETSKILL_Additemtime": true, "ENEMYSKILL_EnemyHELP": true,
	"PETSKILL_Awaken": true, "PETSKILL_Temptation": true, "PETSKILL_Intensify": true, "PETSKILL_Upinslay": true, "PETSKILL_CallBus": true}

// UnregisteredSkill reports callbacks known to have no handler in this build.
// Absence from this set alone does not prove a skill works.
func UnregisteredSkill(fn string) bool { return unregistered[fn] }

// elemCode 是 "EA|20" 的属性：EA 地、WA 水、FI 火、WI 风 → 1..4。
func elemCode(opt string) int {
	switch strings.TrimSpace(strings.Split(opt, "|")[0]) {
	case "EA":
		return 1
	case "WA":
		return 2
	case "FI":
		return 3
	case "WI":
		return 4
	}
	return 0
}

// scale 把本回合的攻防敏设成基本值的倍数（设定函数里的 WORKFIX* × 倍率）。
func scale(f *Fighter, atk, def, quick float64) {
	if atk > 0 {
		f.Atk = int(float64(f.modifiedAttack()) * atk)
	}
	if def > 0 {
		f.Def = int(float64(f.modifiedDefense()) * def)
	}
	if quick > 0 {
		f.Quick = int(float64(f.modifiedQuick()) * quick)
	}
}

func (f *Fighter) speedyDefense(option string) {
	// PETSKILL_SpeedyAttack truncates the change before adding it.
	// BATTLE_DexCalc applies the speed bonus only to turn order.
	if v, ok := optNum(option, "防%"); ok {
		base := f.modifiedDefense()
		f.Def = base + int(float32(base)*(float32(v)/100))
	}
}

// EstimatePhysicalStance leaves the current turn and its RNG unchanged.
func (f *Fighter) EstimatePhysicalStance(s *data.Skill) Fighter {
	stance := *f
	switch s.Func {
	case "PETSKILL_WildViolentAttack":
		applyMods(&stance, s.Option)
	case "PETSKILL_SpeedyAttack":
		stance.speedyDefense(s.Option)
	}
	return stance
}

// setup2 是 skill2.go 这些技能下指令时的处理；handled 为 false 表示不是这里的技能。
func (b *Battle) setup2(f *Fighter, c Command) (Command, bool) {
	s := c.Skill
	none := Command{Kind: None, Skill: s}
	sameSide := c.Target >= 0 && c.Target < Slots && c.Target/SideOffset == f.Side()
	switch s.Func {
	case "PETSKILL_FallGround", "PETSKILL_Gyrate", "PETSKILL_Regret":
		if s.Func == "PETSKILL_FallGround" && sameSide { // _SKILLLIMIT：不能对自己人用
			return none, true
		}
		applyMods(f, s.Option)
	case "PETSKILL_AttackCrazed":
		if f.Player {
			return none, true
		}
		scale(f, 0.8, 0.7, 0)
	case "PETSKILL_AttackShoot":
		first, last, valid := strings.Cut(s.Option, "|")
		lo, hi := data.Atoi(first), data.Atoi(last)
		if f.Player || sameSide || !valid || lo <= 0 || hi < lo || hi >= Slots {
			return none, true
		}
		c.chestnutShots = b.randi(lo, hi)
		if f.Loyalty >= 100 && (b.randi(1, 300) == 300 || f.HP < 20 && b.randi(1, 50) == 50) {
			c.chestnutShots = 8
		}
	case "PETSKILL_BattleTearDamage":
		if f.Player {
			return none, true
		}
		scale(f, 0.9, 0.8, 0)
	case "PETSKILL_BattleTimid":
		if f.Player || sameSide {
			return none, true
		}
		scale(f, 0.7, 0.4, 0.8)
	case "PETSKILL_2BattleTimid":
		timidMods(f, s.Option)
	case "PETSKILL_Lighttakeed":
		if f.Player {
			return none, true
		}
		scale(f, 0.7, 0.5, 0)
	case "PETSKILL_SpeedyAttack":
		f.speedyDefense(s.Option)
	case "PETSKILL_DamageToHp2":
		scale(f, 1.2, 0, 1.2)
	case "PETSKILL_Firekill":
		scale(f, 0.8, 0, 0)
	case "PETSKILL_BattleModel":
		// 第 6 段以空白分开，第一项含"攻"才算（基准是 WORKATTACKPOWER）；其余两项按原版写法实际没有作用
		p := strings.Split(s.Option, "|")
		if len(p) > 5 {
			if tok := strings.Fields(p[5]); len(tok) > 0 && strings.Contains(tok[0], "攻") {
				if v, ok := optNum(tok[0], "攻%"); ok {
					f.Atk += f.Atk * v / 100
				}
			}
		}
	case "PETSKILL_Vary":
		applyMods(f, s.Option)
	case "PETSKILL_Mdfyattack", "PETSKILL_Modifyattack":
		if elemCode(s.Option) == 0 {
			return none, true
		}
	case "PETSKILL_DamageToHp", "PETSKILL_MpDamage":
		if sameSide {
			return none, true
		}
		// 原版 atoi(第一段) / 100 是整数除法：只有 -100 的那一种攻击力加倍
		if k := field(s.Option, 1) / 100; k != 0 {
			f.Atk = f.modifiedAttack() - f.modifiedAttack()*k
		}
	case "PETSKILL_WildViolentAttack":
		if sameSide {
			return none, true
		}
		applyMods(f, s.Option)
	case "PETSKILL_Hector":
		applyMods(f, s.Option)
	case "PETSKILL_BattleProperty":
		if f.Player {
			return none, true
		}
	case "PETSKILL_Explode":
		// 爆裂攻击：不是 PvP 时就是普通攻击（PETSKILL_Explode 改成 BATTLE_COM_ATTACK）；PvP 时命中 + 腕力 ×50%、攻击力 = 腕力 ×70%
		if !b.PvP {
			c.Skill = nil
			break
		}
		f.Quick += int(f.Base[1] / 100 * 0.5) // WORKFIXDEX 只在这一回合
		f.Atk = int(f.Base[1] / 100 * 0.7)
	case "PETSKILL_Sacrifice":
		if f.HP <= f.MaxHP/5 {
			b.say(f, f.Name+"自身耐久力不足 救援失败!!")
			return none, true
		}
	case "PETSKILL_ShowMercy", "PETSKILL_BecomePig", "PETSKILL_BecomeFox", "PETSKILL_ToothCrushe",
		"PETSKILL_SetMagicPet", "PETSKILL_SetDuck", "PETSKILL_Abduct", "PETSKILL_Steal", "PETSKILL_BatFly", "PETSKILL_DivideAttack",
		"PETSKILL_Sonic", "PETSKILL_Roar", "PETSKILL_Retrace", "PETSKILL_AntInter", "PETSKILL_Acupuncture", "PETSKILL_StealMoney":
	default:
		if UnregisteredSkill(s.Func) {
			return none, true
		}
		return c, false
	}
	return c, true
}

// timidMods 是狂狮怒吼的 "-攻%50+敏%30"：- 设为基本值的 p%，+ 设为基本值 + p%。
func timidMods(f *Fighter, opt string) {
	for _, k := range []struct {
		key  string
		fix  int
		dest *int
	}{{"攻%", f.modifiedAttack(), &f.Atk}, {"防%", f.modifiedDefense(), &f.Def}, {"敏%", f.modifiedQuick(), &f.Quick}} {
		if v, ok := optNum(opt, "-"+k.key); ok {
			*k.dest = k.fix * v / 100
		}
		if v, ok := optNum(opt, "+"+k.key); ok {
			*k.dest = k.fix + k.fix*v/100
		}
	}
}

// skill2 执行这些技能；handled 为 false 表示不是这里的技能。
func (b *Battle) skill2(f *Fighter, c Command, ev *[]Event) bool {
	s := c.Skill
	o := attackOpts{name: s.Name, noCounter: true}
	switch s.Func {
	case "PETSKILL_FallGround":
		o.fallRide = true
	case "PETSKILL_AttackCrazed":
		o.noCounter, o.randomNext = false, true
		o.hits = max(1, leadNum(s.Option))
	case "PETSKILL_AttackShoot":
		b.chestnutAttack(f, c, o, ev)
		return true
	case "PETSKILL_Retrace":
		f.com = Attack
		o.noCounter, o.retrace = false, true
	case "PETSKILL_BattleTearDamage":
		o.tear = leadNum(s.Option)
	case "PETSKILL_Mdfyattack":
		o.mdfyElem = elemCode(s.Option)
	case "PETSKILL_Modifyattack":
		o.modifyElem = elemCode(s.Option)
	case "PETSKILL_Lighttakeed":
		o.lightTake = strings.TrimSpace(s.Option)
	case "PETSKILL_ShowMercy":
		o.noCounter, o.mercy = false, true
	case "PETSKILL_Explode":
		o.explode = true
	case "PETSKILL_SpeedyAttack":
		o.noCounter = false
	case "PETSKILL_DamageToHp2":
		o.criMod, o.drain = 1.3, leadNum(s.Option)
	case "PETSKILL_ToothCrushe":
		// E啮齿术：打一下（不会反击），有伤害、没被光镜守挡掉时咬坏对方玩家的一件装备
		first := len(*ev)
		o.tooth = true
		b.attackSeq(f, c.Target, o, ev)
		for i := len(*ev) - 1; i >= first; i-- {
			x := (*ev)[i]
			if x.Actor != f.Slot || x.Kind != Attack {
				continue
			}
			if x.Damage > 0 && x.Result != Vanished && x.Result != Absorbed && x.Result != Reflected && b.OnTooth != nil {
				t := x.Target
				if x.Guardian >= 0 {
					t = x.Guardian
				}
				if d := b.F[t]; d != nil && d.Player {
					b.OnTooth(f, d)
				}
			}
			break
		}
		return true
	case "PETSKILL_Firekill":
		b.firekill(f, c, ev)
		return true
	case "PETSKILL_BecomeFox", "PETSKILL_BecomePig":
		first := len(*ev)
		o.noCounter = false
		b.attackSeq(f, c.Target, o, ev)
		b.transformAfter(f, s, first, ev)
		return true
	case "PETSKILL_BattleTimid", "PETSKILL_2BattleTimid":
		b.timid(f, c, o, ev)
		return true
	case "PETSKILL_Gyrate":
		b.gyrate(f, c, o, ev)
		return true
	case "PETSKILL_Sonic":
		b.sonic(f, c.Target, o, ev)
		return true
	case "PETSKILL_Roar":
		b.roar(f, c, ev)
		return true
	case "PETSKILL_Sacrifice":
		b.sacrifice(f, c, ev)
		return true
	case "PETSKILL_AntInter":
		b.antBury(f, c, o, ev)
		return true
	case "PETSKILL_Hector":
		b.hector(f, c, o, ev)
		return true
	case "PETSKILL_BattleProperty":
		f.battleProperty = s.Option == "PET_PetskillPropertyEvent"
		*ev = append(*ev, Event{Actor: f.Slot, Kind: None, Target: -1, Skill: s.Name, HP: f.HP, Status: f.Status(), Guardian: -1})
		return true
	case "PETSKILL_Acupuncture":
		f.acupuncture = true
		if c.Target != f.Slot {
			o.noCounter = false
			b.attackSeq(f, c.Target, o, ev)
		} else {
			*ev = append(*ev, Event{Actor: f.Slot, Kind: NeedleCoat, Target: -1, Skill: s.Name, HP: f.HP, Status: f.Status(), Guardian: -1})
		}
		return true
	case "PETSKILL_Regret":
		b.regret(f, c, o, ev)
		return true
	case "PETSKILL_BattleModel":
		b.battleModel(f, c, o, ev)
		return true
	case "PETSKILL_SetMagicPet":
		b.setMagicPet(f, c, ev)
		return true
	case "PETSKILL_SetDuck":
		b.setDuck(f, c, ev)
		return true
	case "PETSKILL_Vary":
		b.vary(f, c, ev)
		return true
	case "PETSKILL_Abduct":
		b.abduct(f, c, ev)
		return true
	case "PETSKILL_Steal":
		b.steal(f, c, ev)
		return true
	case "PETSKILL_StealMoney":
		b.donation(f, c, ev)
		return true
	case "PETSKILL_BatFly", "PETSKILL_DivideAttack":
		b.drainAll(f, s, ev)
		return true
	default:
		return false
	}
	b.attackSeq(f, c.Target, o, ev)
	return true
}

// crazedTarget 是狂乱暴走的第二下起：对方还站着的人里随机一个（BATTLE_TargetListSet 只取 0..8 / 10..18）。
func (b *Battle) crazedTarget(side int) int {
	cand := b.crazedCandidates(side)
	if len(cand) == 0 {
		return -1
	}
	return cand[b.randi(0, len(cand)-1)]
}

func (b *Battle) crazedCandidates(side int) []int {
	var cand []int
	for _, i := range b.targetable(side) {
		if i%SideOffset != 9 {
			cand = append(cand, i)
		}
	}
	return cand
}

func (b *Battle) chestnutAttack(f *Fighter, c Command, o attackOpts, ev *[]Event) {
	o.hits, o.div = c.chestnutShots, float64(c.chestnutShots)
	o.noCounter, o.shootChestnuts = false, true
	if c.Target < 0 || c.Target >= Slots {
		o.hits = 1 // BATTLE_TargetListSet terminates the list after the initial target adjustment.
	} else if cand := b.crazedCandidates(c.Target / SideOffset); len(cand) > 0 {
		// The original samples all slots before rolling any damage. The
		// first sample is overwritten by the player's selected target.
		_ = b.randi(0, len(cand)-1)
		o.shotTargets = make([]int, max(0, o.hits-1))
		for i := range o.shotTargets {
			o.shotTargets[i] = cand[b.randi(0, len(cand)-1)]
		}
	}
	b.attackSeq(f, c.Target, o, ev)
}

// lightTake：对方的光镜守里排第一的（无效 > 吸收 > 反射）正好是参数那一种时，自己的那一种 = 对方剩下的 + 1
// （打中前判定，对方的那一次照样会用掉；反射时原版的"对方"已经换成自己，所以是自己的镜 +1）。
func (b *Battle) lightTake(a, d *Fighter, kind string) {
	switch {
	case d.Vanish > 0:
		if kind == "VANISH" {
			a.Vanish = d.Vanish
		}
	case d.Absorb > 0:
		if kind == "ABSROB" {
			a.Absorb = d.Absorb
		}
	case d.Reflect > 0:
		if kind == "REFLEC" {
			a.Reflect++
		}
	}
}

// lastHit 是 ev 里 a 最后一下攻击打到的人（被守护时是守护者）与伤害。
func (b *Battle) lastHit(a *Fighter, ev []Event, from int) (*Fighter, int) {
	for i := len(ev) - 1; i >= from; i-- {
		e := ev[i]
		if e.Actor == a.Slot && e.Kind == Attack {
			t := e.Target
			if e.Guardian >= 0 {
				t = e.Guardian
			}
			if t >= 0 && t < Slots {
				return b.F[t], e.Damage
			}
		}
	}
	return nil, 0
}

// flee 让 t 离开战场（BATTLE_Exit / BATTLE_PetDefaultExit）：玩家离开时出场的宠物跟着走。
func (b *Battle) flee(t *Fighter, ev *[]Event) {
	if t == nil || t.Escaped {
		return
	}
	t.Escaped = true
	*ev = append(*ev, Event{Actor: t.Slot, Kind: Flee, Target: -1, Guardian: -1, HP: t.HP, Status: t.Status()})
	if t.Player && t.Slot%SideOffset < 5 {
		if p := b.F[t.Slot+5]; p.Alive() {
			p.Escaped = true
			*ev = append(*ev, Event{Actor: p.Slot, Kind: Flee, Target: -1, Guardian: -1, HP: p.HP, Status: p.Status()})
		}
	}
}

// roar is BATTLE_S_Roar. The option lists CHAR_PETID values, which
// correspond to template IDs for both owned pets and wild enemies.
func (b *Battle) roar(f *Fighter, c Command, ev *[]Event) {
	if c.Target == f.Slot {
		return
	}
	target := b.pickTarget(f, c.Target)
	if target == nil || target.Player {
		return
	}
	template := target.TempNo
	if target.Pet {
		if target.Slot%SideOffset < 5 {
			return
		}
		owner := b.F[target.Slot-5]
		if owner == nil || owner.Escaped || owner.Flown {
			return
		}
	} else if target.Seed != nil {
		template = target.Seed.TempNo
	}
	if template <= 0 {
		return
	}
	for _, id := range strings.Split(c.Skill.Option, "|") {
		if template != data.Atoi(id) {
			continue
		}
		*ev = append(*ev, Event{Actor: f.Slot, Kind: Attack, Target: target.Slot, Result: Roared,
			Skill: c.Skill.Name, Name: target.Name, HP: target.HP, Status: target.Status(), Guardian: -1, ActorHP: f.HP, RideHP: target.rideHP()})
		b.flee(target, ev)
		(*ev)[len(*ev)-1].Result = Roared
		return
	}
}

// timid 是怯战（BATTLE_S_Timid）与狂狮怒吼：先打一下，伤害大于 1 时按机率把对方赶走
// （怯战 15%：宠物回去休息、其余离开战场；狂狮怒吼 命%：只对宠物，被叫回主人身边）。
func (b *Battle) timid(f *Fighter, c Command, o attackOpts, ev *[]Event) {
	first := len(*ev)
	o.roar = c.Skill.Func != "PETSKILL_BattleTimid" // 狂狮怒吼：攻击者头上画 CG_ICON_ROAR
	b.attackSeq(f, c.Target, o, ev)
	t, dmg := b.lastHit(f, *ev, first)
	if t == nil || !t.Alive() || dmg <= 1 {
		return
	}
	if c.Skill.Func == "PETSKILL_BattleTimid" {
		if b.Rnd.IntN(100) < 15 {
			b.flee(t, ev)
		}
		return
	}
	per, _ := optNum(c.Skill.Option, "命%")
	if t.Pet && b.Rnd.IntN(100) < per {
		b.flee(t, ev)
	}
}

// gyrate 是回旋攻击：目标所在的那一排（0..4 / 5..9 / 10..14 / 15..19）每个还站着的人各打一下。
func (b *Battle) gyrate(f *Fighter, c Command, o attackOpts, ev *[]Event) {
	t := b.pickTarget(f, c.Target)
	if t == nil {
		*ev = append(*ev, Event{Actor: f.Slot, Kind: None, Target: -1, HP: f.HP, Status: f.Status(), Guardian: -1})
		return
	}
	row := t.Slot / 5 * 5
	first := len(*ev)
	for i := row; i < row+5; i++ {
		if x := b.F[i]; x.Alive() && !x.hidden && f.Alive() {
			e, _ := b.attackOnce(f, x, o, false)
			*ev = append(*ev, e)
		}
	}
	for i := first; i < len(*ev)-1; i++ {
		(*ev)[i].Combo = true
	}
}

// regret 是憾甲一击：打目标；目标在宠物那一排时再打它的主人（伤害 ×0.8）。每一下 命% 的机率晕眩。
func (b *Battle) regret(f *Fighter, c Command, o attackOpts, ev *[]Event) {
	t := b.pickTarget(f, c.Target)
	if t == nil {
		*ev = append(*ev, Event{Actor: f.Slot, Kind: None, Target: -1, HP: f.HP, Status: f.Status(), Guardian: -1})
		return
	}
	per := 20
	if v, ok := optNum(c.Skill.Option, "命%"); ok {
		per = v
	}
	o.fixedDefense = true
	hit := func(d *Fighter, o attackOpts) {
		reaction := d.hasDamageReaction()
		e, _ := b.attackOnce(f, d, o, false)
		if x := b.F[e.Target]; !reaction && e.Damage > 0 && x.Alive() && x.Status() == StNone && x.dizzy <= 0 && b.randi(1, 100) < per {
			x.dizzy = 2 // PROFESSION_BATTLE_StatusAttackCheck(…, 12, 20)：WORKDIZZY = 2
			x.charge = -1
		}
		*ev = append(*ev, e)
	}
	hit(t, o)
	if t.Slot%SideOffset >= 5 && f.Alive() {
		if owner := b.F[t.Slot-5]; owner.Alive() {
			(*ev)[len(*ev)-1].Combo = true
			if !owner.hasDamageReaction() {
				o.followUpPercent = 80
			}
			hit(owner, o)
		}
	}
}

func (b *Battle) hector(f *Fighter, c Command, o attackOpts, ev *[]Event) {
	if c.Target < 0 || c.Target >= Slots || b.F[c.Target] == nil || b.F[c.Target].Side() == f.Side() {
		*ev = append(*ev, Event{Actor: f.Slot, Kind: None, Target: -1, HP: f.HP, Status: f.Status(), Guardian: -1})
		return
	}
	target, option := b.F[c.Target], c.Skill.Option
	chance := magicNum(option, "命%", 60)
	// The original status roll happens before the physical attack. The
	// existing profession-status rule ignores elemental resistance.
	if b.randi(1, 100) < chance && target.Alive() && !target.hasBattleStatus() {
		if status := statusOf(option); status > StNone {
			target.status[status] = magicNum(option, "turn", 3)
		}
	}
	f.com = Attack
	o.noCounter = false
	b.attackSeq(f, c.Target, o, ev)
}

func (b *Battle) antBury(f *Fighter, c Command, o attackOpts, ev *[]Event) {
	if c.Target >= 0 && c.Target < Slots && c.Target%SideOffset >= 5 {
		pet, owner := b.F[c.Target], b.F[c.Target-5]
		if pet != nil && pet.Pet && pet.HP <= 0 && pet.absorbedWhileDown == 0 && !pet.Escaped && owner != nil && owner.Player {
			if pet.hasDamageReaction() {
				*ev = append(*ev, b.antBuryAgainstWard(f, pet, o))
				return
			}
			// BATTLE_S_AttackDamage passes an internal damage of one to
			// BATTLE_ItemCrushSeq, then sends zero HP damage to the client.
			if b.OnHit != nil {
				b.OnHit(f, pet, 1)
			}
			pet.Escaped = true
			owner.buriedPets |= 1 << pet.PetIndex
			*ev = append(*ev, Event{Actor: f.Slot, Kind: Attack, Target: pet.Slot, Skill: c.Skill.Name,
				Result: AntBuried, Dead: true, Fly: 2, Guardian: -1, ActorHP: f.HP})
			return
		}
	}
	if c.Target == f.Slot {
		*ev = append(*ev, Event{Actor: f.Slot, Kind: None, Target: -1, HP: f.HP, Status: f.Status(), Guardian: -1})
		return
	}
	// Invalid burial targets fall through to the normal attack group in GMSV.
	f.com = Attack
	o.noCounter = false
	b.attackSeq(f, c.Target, o, ev)
}

// BATTLE_S_AttackDamage uses the generic attack packet when the target
// has a ward. It still forces one point of item wear on the effective pet
// defender. The generic branch does not take the original pet out of battle.
func (b *Battle) antBuryAgainstWard(attacker, pet *Fighter, opts attackOpts) Event {
	before := b.readRideStates()
	redirectOnMiss := pet.Vanish == 0 && pet.Absorb == 0 &&
		(pet.Reflect > 0 || pet.professionTrapTurns > 0 || pet.acupuncture)
	flownBefore := pet.Flown
	opts.skipItemWear = true
	hit, _ := b.resolveAttackOnce(attacker, pet, opts, false)
	recipient, wearDamage := pet, hit.Damage
	// The reference keeps react unchanged when BATTLE_DamageSub returns
	// early on zero damage, so a reflected miss still redirects the wear.
	if hit.Result == Reflected || hit.Result == Trapped || hit.Recoil != nil ||
		hit.Damage == 0 && redirectOnMiss {
		recipient = attacker
	}
	if recipient.Pet {
		recipient.ultimate = 0
		wearDamage = 1
	}
	if b.OnHit != nil && wearDamage > 0 {
		b.OnHit(attacker, recipient, wearDamage)
	}
	// The selected pet was already down. The generic wire flags can claim
	// flight even when the old server does not actually remove that pet.
	if hit.Guardian < 0 && recipient == pet {
		pet.Flown, hit.Fly = flownBefore, 0
		if hit.Result == Absorbed {
			// Unlike resurrection, BATTLE_DamageSub writes HP without
			// clearing CHAR_ISDIE. Carry it into an actual resurrection.
			pet.absorbedWhileDown = pet.HP
			pet.HP, hit.HP, hit.Damage = 0, 0, 0
		}
	}
	// The generic hit can transiently add HP to a downed pet. Publish
	// only the difference after the burial branch finishes the hit.
	hit.RideUpdates = b.changedRides(before)
	return hit
}

func (b *Battle) sacrifice(f *Fighter, c Command, ev *[]Event) {
	slot := c.Target
	if slot < 0 || slot >= Slots || !b.F[slot].Alive() || b.F[slot].hidden {
		slot = b.defaultAttacker(1 - f.Side())
	}
	if slot < 0 {
		*ev = append(*ev, Event{Actor: f.Slot, Kind: None, Target: -1, HP: f.HP, Status: f.Status(), Guardian: -1})
		return
	}
	target := b.F[slot]
	// GMSV reports the new half-HP value for both popups, even when the
	// caster paid one more HP or the recipient ran into their maximum HP.
	f.HP /= 2
	amount := f.HP
	*ev = append(*ev, Event{Actor: f.Slot, Kind: Magic, Target: f.Slot, Skill: c.Skill.Name, Result: MagicHPCost,
		HP: f.HP, Damage: amount, Status: f.Status(), Guardian: -1, Combo: true, Dead: f.HP == 0,
		ActorHP: f.HP, ActorMP: f.MP, RideHP: f.rideHP()})
	target.HP = min(target.MaxHP, target.HP+amount)
	*ev = append(*ev, Event{Actor: f.Slot, Kind: Magic, Target: target.Slot, Skill: c.Skill.Name, Result: MagicHeal,
		HP: target.HP, Damage: amount, Status: target.Status(), Guardian: -1, Effect: sprHeal2,
		ActorHP: f.HP, ActorMP: f.MP, RideHP: target.rideHP()})
}

func (b *Battle) sonic(f *Fighter, slot int, o attackOpts, ev *[]Event) {
	target := b.pickTarget(f, slot)
	if target == nil {
		*ev = append(*ev, Event{Actor: f.Slot, Kind: None, Target: -1, HP: f.HP, Status: f.Status(), Guardian: -1})
		return
	}
	reaction := target.hasDamageReaction()
	hit, _ := b.attackOnce(f, target, o, false)
	if !reaction {
		hit.Effect = 101704
		if target.Side() == 1 {
			hit.Effect = 101703
		}
	}
	*ev = append(*ev, hit)
	if target.Slot%SideOffset >= 5 && f.Alive() {
		if owner := b.F[target.Slot-5]; owner.Alive() {
			(*ev)[len(*ev)-1].Combo = true
			// BATTLE_S_AttackDamage removes the special mode when a
			// pre-existing magic reaction is on the selected target.
			if !owner.hasDamageReaction() {
				o.followUpPercent = 50
			}
			followUp, _ := b.attackOnce(f, owner, o, false)
			*ev = append(*ev, followUp)
		}
	}
}

// battleModel 是群蜂乱舞 / 肆无忌蛋（BATTLE_BattleModel）："种类|物件数|状态|回合|机率|加减|图"。
// 物件数 ≥ 敌方人数时每人一个、多的随机分；否则前几个人各一个（种类有 1 时其余的人也各一个）。
// 每个物件是一下不会被反击的攻击，打中且对方还站着时按机率附加状态。
func (b *Battle) battleModel(f *Fighter, c Command, o attackOpts, ev *[]Event) {
	p := strings.Split(c.Skill.Option, "|")
	for len(p) < 6 {
		p = append(p, "")
	}
	typ, objs := data.Atoi(p[0]), data.Atoi(p[1])
	o.summon, o.summonPhysical = true, typ&4 != 0
	st, turns, per := statusOf(p[2]), data.Atoi(p[3]), data.Atoi(p[4])
	if objs <= 0 {
		objs = b.randi(1, 10)
	}
	objs = min(objs, 10)
	targets := b.targetable(1 - f.Side())
	if len(targets) == 0 {
		*ev = append(*ev, Event{Actor: f.Slot, Kind: None, Target: -1, HP: f.HP, Status: f.Status(), Guardian: -1})
		return
	}
	var order []int
	if objs >= len(targets) {
		order = append(order, targets...)
		for n := len(targets); n < objs; n++ {
			order = append(order, targets[b.randi(0, len(targets)-1)])
		}
	} else {
		order = append(order, targets[:objs]...)
		if typ&1 != 0 {
			order = append(order, targets[objs:]...)
		}
	}
	first := len(*ev)
	for _, i := range order {
		d := b.F[i]
		if !d.Alive() || !f.Alive() {
			continue
		}
		e, _ := b.attackOnce(f, d, o, false)
		if x := b.F[e.Target]; st > 0 && e.Damage > 0 && x.Alive() && b.statusChance(f, x, st, per, 30, 1) {
			x.status[st] = turns
			if st == StParalysis || st == StSleep || st == StStone || st == StBarrier {
				x.charge = -1
			}
			e.Status = x.Status()
		}
		*ev = append(*ev, e)
	}
	for i := first; i < len(*ev)-1; i++ {
		(*ev)[i].Combo = true
	}
}

// skillTargets 把技能的目标种类换成咒术的目标编号：我方全体 20 / 21、对方全体 21 / 20，其余照点的人。
func skillTargets(f *Fighter, s *data.Skill, target int) int {
	switch s.Target {
	case data.MagicTargetAllMySide:
		return 20 + f.Side()
	case data.MagicTargetAllOtherSide:
		return 21 - f.Side()
	}
	return target
}

// skillEffect 是技能放在某人身上的效果（BD / BM 之类的显示），客户端照咒术播放。
func (b *Battle) skillEffect(f, t *Fighter, s *data.Skill, r Result, effect int) Event {
	return Event{Actor: f.Slot, Kind: Magic, Target: t.Slot, Guardian: -1, Skill: s.Name, Result: r, Effect: effect,
		HP: t.HP, Status: t.Status(), ActorHP: f.HP, ActorMP: f.MP, RideHP: t.rideHP()}
}

func (b *Battle) combo(ev []Event, first int) {
	for i := first; i < len(ev)-1; i++ {
		ev[i].Combo = true
	}
}

// PETSKILL_SetMagicPet_Battle stores the effect for the next stat refresh.
// Other_DefcharWorkInt uses unmodified defense for all three percentages.
func (b *Battle) setMagicPet(f *Fighter, c Command, ev *[]Event) {
	s := c.Skill
	p := strings.Split(s.Option, "|")
	if len(p) < 3 {
		return
	}
	turns, nums, kind := data.Atoi(p[0]), data.Atoi(p[1]), strings.TrimSpace(p[2])
	mod := -1
	switch kind {
	case "STR":
		mod = professionAttackMod
	case "TGH":
		mod = professionDefenseMod
	case "DEX":
		mod = professionQuickMod
	}
	first := len(*ev)
	for _, i := range b.magicTargets(skillTargets(f, s, c.Target), false) {
		t := b.F[i]
		if kind == "HP" {
			heal, petHeal := t.heal(nums)
			e := b.skillEffect(f, t, s, MagicHeal, sprHeal1)
			e.Damage, e.PetDamage = heal, petHeal
			*ev = append(*ev, e)
			continue
		}
		if mod < 0 || turns <= 0 {
			continue
		}
		*ev = append(*ev, b.skillEffect(f, t, s, MagicHit, sprStatus))
	}
	if len(*ev) == first {
		*ev = append(*ev, Event{Actor: f.Slot, Kind: Magic, Target: -1, Guardian: -1, Skill: s.Name, Result: MagicFail, HP: f.HP, Status: f.Status()})
		return
	}
	b.combo(*ev, first)
	// Keep magic hits together. Each BD popup is a separate client step.
	if mod >= 0 {
		for _, hit := range (*ev)[first:] {
			// BATTLE_MagicEffect includes everyone. Only eligible targets get BD.
			t := b.F[hit.Target]
			if !t.CanReceivePetModifier() {
				continue
			}
			t.professionModifiers[mod] = professionModifier{nums, turns}
			t.showProfessionModifier(38+mod, nums, ev)
		}
	}
}

// CanReceivePetModifier mirrors the per-recipient exclusion in PETSKILL_SetMagicPet_Battle.
func (f *Fighter) CanReceivePetModifier() bool {
	return f.Alive() && !f.DodgeActive() && !f.hasStatModifier()
}

func (f *Fighter) DodgeActive() bool { return f.skillDuck > 0 }

func (f *Fighter) hasStatModifier() bool {
	for _, m := range f.professionModifiers {
		if m.turns > 0 {
			return true
		}
	}
	return false
}

// setDuck 是闪避术（PETSKILL_SetDuck_Battle）："回合|机率"，只能对自己；已经在闪避中时不会重来。
func (b *Battle) setDuck(f *Fighter, c Command, ev *[]Event) {
	if c.Target != f.Slot {
		return
	}
	// The reference plays the effect even on repeat, but never refreshes it.
	*ev = append(*ev, b.skillEffect(f, f, c.Skill, MagicHit, sprStatus))
	if f.skillDuck > 0 {
		return
	}
	f.skillDuck, f.duckP = field(c.Skill.Option, 1), field(c.Skill.Option, 2)
	f.showProfessionModifier(37, f.duckP, ev)
}

// WolfForm matches PETSKILL_Use (_FIXWOLF and _EXPANSION_VARY_WOLF).
// Check the current battle image, not the saved pet or its species.
func (f *Fighter) WolfForm() bool {
	return f.Sprite == 101428 || f.Sprite == 104109
}

// EstimateWolfForm previews PETSKILL_Vary without changing combat state.
func (f *Fighter) EstimateWolfForm(s *data.Skill) Fighter {
	wolf := *f
	applyMods(&wolf, s.Option)
	return wolf
}

// varySprite 是暗月变身的狼人图（PETSKILL_Vary：没有 "图%" 时 101428）。
func varySprite(opt string) int {
	if v, ok := optNum(opt, "图%"); ok && v > 0 {
		return v
	}
	return 101428
}

// vary 是暗月变身：这回合不攻击，变成狼人，6 次行动后（含这次）变回来（afterAct）。
func (b *Battle) vary(f *Fighter, c Command, ev *[]Event) {
	if f.vary <= 0 {
		f.varySave = [4]int{f.FixAtk, f.FixDef, f.FixQuick, f.Sprite}
		f.FixAtk += f.FixAtk * magicNum(c.Skill.Option, "攻%", 0) / 100
		f.FixDef += f.FixDef * magicNum(c.Skill.Option, "防%", 0) / 100
		f.FixQuick += f.FixQuick * magicNum(c.Skill.Option, "敏%", 0) / 100
		f.Sprite = varySprite(c.Skill.Option)
	}
	f.vary = 6
	*ev = append(*ev, Event{Actor: f.Slot, Kind: Vary, Target: -1, Guardian: -1, Skill: c.Skill.Name, Sprite: f.Sprite, HP: f.HP, Status: f.Status()})
}

// afterAct：每次行动之后变身的次数减一，到了就变回来（battle.c 的 WORKTURN）。
func (b *Battle) afterAct(f *Fighter, ev *[]Event) {
	b.transformTick(f, ev)
	if f.vary <= 0 {
		return
	}
	if f.vary--; f.vary == 0 {
		f.FixAtk, f.FixDef, f.FixQuick, f.Sprite = f.varySave[0], f.varySave[1], f.varySave[2], f.varySave[3]
		f.Atk, f.Def, f.Quick = f.modifiedAttack(), f.modifiedDefense(), f.modifiedQuick()
		*ev = append(*ev, Event{Actor: f.Slot, Kind: Vary, Target: -1, Guardian: -1, Sprite: f.Sprite, HP: f.HP, Status: f.Status()})
	}
}

// NoAbduct：这场战斗不能被带走（原版战斗有 WinFunc 或是 LUA NPC 开的，即 NPC 战斗）。
// abduct 是旅程伙伴（BATTLE_Abduct）：对玩家没有效果；对宠物写了数字时忠诚度低于它才成功（机率 200），
// 否则机率 max((对方等级 − 自己等级) × 0.6 + 30, 50)。不论成功与否自己都离开战场。
func (b *Battle) abduct(f *Fighter, c Command, ev *[]Event) {
	t := b.pickTarget(f, c.Target)
	e := Event{Actor: f.Slot, Kind: Abduct, Target: -1, Guardian: -1, Skill: c.Skill.Name, HP: f.HP, Status: f.Status()}
	if t == nil || t.Player {
		if t != nil {
			e.Target = t.Slot
		}
		*ev = append(*ev, e)
		return
	}
	e.Target = t.Slot
	per := 0.0
	if ai := leadNum(c.Skill.Option); t.Pet && ai > 0 {
		if t.Loyalty < ai {
			per = 200
		}
	} else {
		per = max(float64(t.Level-f.Level)*0.6+30, 50)
	}
	if b.NoAbduct {
		per = 0
	}
	e.OK = float64(b.randi(1, 100)) < per
	*ev = append(*ev, e)
	if e.OK {
		b.flee(t, ev)
	}
	b.flee(f, ev)
}

// steal 是偷窃（BATTLE_Steal）：只偷玩家，50% 得手，再一半一半偷钱或道具（世界层照 Result 扣），得手后自己离开战场。
func (b *Battle) steal(f *Fighter, c Command, ev *[]Event) {
	t := b.pickTarget(f, c.Target)
	e := Event{Actor: f.Slot, Kind: Steal, Target: -1, Guardian: -1, Skill: c.Skill.Name, HP: f.HP, Status: f.Status()}
	if t != nil {
		e.Target = t.Slot
	}
	if t != nil && t.Player && b.randi(1, 100) < 50 {
		e.OK = true
		e.Result = "gold"
		if b.Rnd.IntN(2) == 1 {
			e.Result = "item"
		}
	}
	*ev = append(*ev, e)
	if e.OK {
		b.flee(f, ev)
	}
}

// donation implements BATTLE_StealMoney. A successful pet returns to its owner.
func (b *Battle) donation(f *Fighter, c Command, ev *[]Event) {
	t := b.pickTarget(f, c.Target)
	if t == nil || !f.Pet || f.Slot%SideOffset < 5 || b.DonationWallet == nil || b.OnDonation == nil {
		*ev = append(*ev, Event{Actor: f.Slot, Kind: None, Target: -1, Guardian: -1})
		return
	}
	owner := b.F[f.Slot-5]
	if owner == nil || !owner.Player {
		return
	}
	e := Event{Actor: f.Slot, Kind: Steal, Target: t.Slot, Guardian: -1, Skill: c.Skill.Name, Result: Donation, HP: f.HP, Status: f.Status()}
	gold, limit := b.DonationWallet(owner)
	chance := 0
	if gold < limit {
		switch {
		case t.Player && t.Side() != f.Side():
			chance = ((50+t.Level)/4 + 10) >> 1
		case !t.Player && !t.Pet:
			chance = 5
		}
	}
	if b.randi(1, 100) < chance {
		var amount int
		if t.Player {
			targetGold, _ := b.DonationWallet(t)
			amount = int(float64(float32(targetGold)*float32(b.randi(1, 15))) * 0.01)
		} else {
			amount = b.randi(10, 100)
		}
		if amount = min(amount, limit-gold); amount > 0 {
			e.OK = b.OnDonation(owner, t, amount)
		}
	}
	*ev = append(*ev, e)
	if e.OK {
		b.flee(f, ev)
	}
}

// drainAll 是群蝠四窜（BATTLE_BatFly）与分身地裂（BATTLE_DivideAttack）：敌方每人扣固定比例，不会闪避、不看光镜守。
// 群蝠：没骑宠的扣 HP/10，骑着的人与骑宠各扣 HP/20（至少 1），扣的总量回到自己身上；
// 分身：玩家 MP 减半，没骑宠的扣 HP/5，骑着的人与骑宠各扣 HP/10。
func (b *Battle) drainAll(f *Fighter, s *data.Skill, ev *[]Event) {
	bat := s.Func == "PETSKILL_BatFly"
	first, total := len(*ev), 0
	for _, i := range b.targetable(1 - f.Side()) {
		t := b.F[i]
		e := Event{Actor: f.Slot, Kind: Attack, Target: t.Slot, Guardian: -1, Skill: s.Name, Result: Normal}
		div, rideDiv := 5, 10
		if bat {
			div, rideDiv = 10, 20
		}
		var dmg int
		if t.riding() {
			dmg = max(1, t.HP/rideDiv)
			pd := max(1, t.Ride.HP/rideDiv)
			t.Ride.HP -= pd
			t.Ride.Sync()
			if t.Ride.HP <= 0 {
				t.Ride.HP, t.Ride.Fell, e.Fall = 0, true, true
			}
			e.PetDamage = pd
			total += pd
		} else if t.unseatDeadMount() {
			// The mount already went down as the battle pet (#623). Both
			// routines still treat the owner as riding: the owner loses the
			// riding share, the ride pet "loses" its minimum of 1, and with
			// no HP left it drops the owner.
			dmg = max(1, t.HP/rideDiv)
			e.PetDamage, e.Fall = 1, true
			total++
		} else {
			dmg = max(1, t.HP/div)
		}
		if !bat && t.Player && t.MP > 0 {
			e.MPDamage = t.MP / 2
			t.MP -= e.MPDamage
		}
		t.HP -= dmg
		total += dmg
		if t.HP <= 0 {
			t.HP, e.Dead = 0, true
			t.KilledBy, t.KilledRide = f.Slot, f.riding()
		}
		e.Damage, e.HP, e.Status, e.RideHP = dmg, t.HP, t.Status(), t.rideHP()
		*ev = append(*ev, e)
	}
	if bat {
		f.HP = min(f.MaxHP, f.HP+total)
	}
	for i := first; i < len(*ev); i++ {
		(*ev)[i].ActorHP = f.HP
	}
	if len(*ev) == first {
		*ev = append(*ev, Event{Actor: f.Slot, Kind: None, Target: -1, HP: f.HP, Status: f.Status(), Guardian: -1})
	}
	b.combo(*ev, first)
}
