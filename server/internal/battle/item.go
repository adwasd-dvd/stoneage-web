package battle

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"sa/server/internal/data"
)

// 战斗中使用道具（battle_item.c，"I|格位|目标"）：Command{Kind: UseItem, ItemFunc, ItemArg, ItemName, Target}。
// 目标编号同咒术（0..19 单人、20 / 21 一边、22 全体）；单人的对象不在时改为同一边随机一个还站着的（BATTLE_MultiList）。
//
//	ITEM_useRecovery       体 → HP、否则 气 → MP（只用一种；MP 的数值正好是 1 时补满，_MAGICPET_SKILL 的写法）；骑着时按两边缺的 HP 分
//	ITEM_useStatusChange   附加状态："毒 turn 10 成 300"（BATTLE_StatusAttackCheck(成, 30, 1.0)）
//	ITEM_useStatusRecovery 解除状态（只解最高编号的那一个）
//	ITEM_useCaptureUp      玩家的捕获机率 +RAND(0.9p, 1.1p)（累加，捕捉一次后归零）
//	ITEM_useImprecate      咒（每回合扣 MP，只对玩家）/ 恩（每回合回 HP）/ 祝（每回合回 MP，只对玩家）："咒:5x3" = 每回合 5、3 回合；整叠用掉
//	ITEM_useMRecovery      光 / 镜 / 守（道具的咒术决定种类，"单:3" 是次数）；不能对敌方用（_PREVENT_TEAMATTACK）
//	ITEM_useRessurect      复活倒下的人（0 为全满）
// Event.Consume 表示道具用掉了（世界层扣掉）；ConsumeAll 是整叠。原版大多数道具没有效果也照样用掉。

// itemArgNum 照原版 sscanf(p + 字节数, "%d")：找到 key 之后再跳过 skip 个字（原版跳的是字节，GBK 的一个中文是 2 字节），
// 再读一个整数（前面的空白可以跳过）；读不到时回传 def。
func itemArgNum(arg, key string, skip, def int) int {
	i := strings.Index(arg, key)
	if i < 0 {
		return def
	}
	s := arg[i+len(key):]
	for k := 0; k < skip && s != ""; k++ {
		_, n := utf8.DecodeRuneInString(s)
		s = s[n:]
	}
	s = strings.TrimLeft(s, " \t")
	end := 0
	for end < len(s) && (s[end] >= '0' && s[end] <= '9' || end == 0 && s[end] == '-') {
		end++
	}
	v, err := strconv.Atoi(s[:end])
	if err != nil {
		return def
	}
	return v
}

// itemEvents 把 fn 产生的事件补上施法者的 MP、连成一组，第一个标上用掉；没有事件时补一个"没有效果"。
func (b *Battle) itemEvents(f *Fighter, c Command, ev *[]Event, fn func()) {
	first := len(*ev)
	fn()
	if len(*ev) == first {
		*ev = append(*ev, Event{Actor: f.Slot, Kind: UseItem, Target: -1, Guardian: -1, Skill: c.ItemName, HP: f.HP, Status: f.Status()})
	}
	for i := first; i < len(*ev); i++ {
		(*ev)[i].ActorMP = f.MP
		(*ev)[i].Combo = i < len(*ev)-1
	}
	(*ev)[first].Consume = true
	(*ev)[first].ConsumeAll = c.ItemFunc == "ITEM_useImprecate"
}

// itemMagic 把道具的效果包成咒术，借用 magic.go 的执行（FromItem：不做 _PREVENT_TEAMATTACK 的检查）。
func itemMagic(c Command, fn, opt string) Command {
	m := &data.Magic{Name: c.ItemName, Func: fn, Option: opt, Idx: -1}
	return Command{Kind: Magic, Magic: m, Target: c.Target, FromItem: true}
}

// ItemRecovery describes the effect usable in battle, without rolling its amount.
func ItemRecovery(arg string) (kind string, amount int) {
	switch {
	case strings.Contains(arg, "体"):
		return "hp", itemArgNum(arg, "体", 0, 0)
	case strings.Contains(arg, "气"):
		return "mp", itemArgNum(arg, "气", 0, 0)
	default:
		return "", 0
	}
}

// ChikulaRecovery decodes the persistent-in-session effect for both entry points.
func ChikulaRecovery(arg string) (hp, mp int) {
	kind, raw, ok := strings.Cut(arg, ":")
	amount, err := strconv.Atoi(raw)
	if !ok || err != nil || amount <= 0 {
		return 0, 0
	}
	switch kind {
	case "hp":
		return amount, 0
	case "mp":
		return 0, amount
	}
	return 0, 0
}

// CanSTWRecoveryTarget is a read-only test of the recipient the player
// picked. Reuse it at receipt and at actual action time; unlike native
// manual target selection it must not redirect a stale choice to an ally.
func (b *Battle) CanSTWRecoveryTarget(actor, target int, useFunc, arg string) bool {
	kind, amount := ItemRecovery(arg)
	switch useFunc {
	case "ITEM_useRecovery":
		if amount <= 0 && !(kind == "hp" && amount == -1) {
			return false
		}
	case "ITEM_useRessurect", "ITEM_ResAndDef":
		kind = "revive"
	default:
		return false
	}
	side := actor / SideOffset
	valid := func(f *Fighter) bool {
		if f == nil || f.Escaped || f.Flown || f.hidden {
			return false
		}
		if kind == "revive" {
			return f.HP <= 0
		}
		if !f.Alive() {
			return false
		}
		if kind == "mp" {
			return f.MP < f.MaxMP
		}
		if f.Toxicated {
			return false
		}
		if m := f.Ride; m != nil && !m.Fell {
			hp := m.effectiveHP()
			if hp > 0 && hp < m.MaxHP {
				return true
			}
		}
		return f.HP < f.MaxHP
	}
	if target >= 0 && target < Slots {
		return target/SideOffset == side && valid(b.F[target])
	}
	if target == 20+side {
		for i := side * SideOffset; i < (side+1)*SideOffset; i++ {
			if valid(b.F[i]) {
				return true
			}
		}
	}
	return false
}

func (b *Battle) useItem(f *Fighter, c Command, ev *[]Event) {
	none := func() {
		*ev = append(*ev, Event{Actor: f.Slot, Kind: UseItem, Target: -1, Guardian: -1, Skill: c.ItemName, HP: f.HP, Status: f.Status()})
	}
	if c.DoseGuard != "" && !b.CanSTWRecoveryTarget(f.Slot, c.Target, c.ItemFunc, c.ItemArg) {
		none() // no fallback target, no Consume event
		return
	}
	if c.EquipGuard != "" {
		if !f.Player || c.Target != f.Slot || b.OnEquip == nil || !b.OnEquip(f, c) {
			none()
			return
		}
		// battle.c BATTLE_COM_ITEM: BN changes the actor image, no BJ or consumption.
		*ev = append(*ev, Event{Actor: f.Slot, Kind: Equip, Target: f.Slot, Guardian: -1,
			Skill: c.ItemName, Sprite: f.Sprite, HP: f.HP, ActorHP: f.HP, MaxHP: f.MaxHP,
			ActorMP: f.MP, Status: f.Status(), Equipment: &EquipmentChange{
				MaxMP: f.MaxMP, FallSprite: f.BaseSprite, Ranged: !f.NormalMelee(),
			}})
		return
	}
	arg := c.ItemArg
	switch c.ItemFunc {
	case "ITEM_HeroToken":
		if c.Target != f.Slot {
			none()
			return
		}
		// Reusable. The world checks the mission binding before broadcasting.
		event := b.itemEvent(f, f, c, MagicHit, sprStatus)
		event.ActorMP = f.MP
		*ev = append(*ev, event)
	case "ITEM_petFollow":
		// PET_dropPetFollow refuses during battle. The world sends the reason
		// for the owner's active pet without dropping it or consuming the item.
		none()
	case "ITEM_useEffectTohelos":
		if c.Target != f.Slot {
			none()
			return
		}
		b.itemEvents(f, c, ev, func() { *ev = append(*ev, b.itemEvent(f, f, c, MagicHit, sprStatus)) })
	case "ITEM_timeticket", "ITEM_WaterWordStatus":
		// The world checks these session effects before confirming consumption.
		b.itemEvents(f, c, ev, func() { *ev = append(*ev, b.itemEvent(f, f, c, MagicHit, sprStatus)) })
	case "ITEM_Addexp":
		// Only the owner or their own fielded pet. The server resolves battle
		// slots to fighters, never to global character indices.
		if c.Target != f.Slot && (c.Target != f.Slot+5 || c.Target >= Slots || b.F[c.Target] == nil || b.F[c.Target].Escaped || b.F[c.Target].Flown) {
			none()
			if b.Notice != nil {
				b.Notice(f.Slot, "只能为自己或自己的宠物使用！")
			}
			return
		}
		b.itemEvents(f, c, ev, func() { *ev = append(*ev, b.itemEvent(f, b.F[c.Target], c, MagicHit, sprStatus)) })
	case "ITEM_ChikulaStone":
		if hp, mp := ChikulaRecovery(arg); hp == 0 && mp == 0 {
			none()
			return
		}
		b.itemEvents(f, c, ev, func() { *ev = append(*ev, b.itemEvent(f, f, c, MagicHit, sprStatus)) })
	case "ITEM_useRecovery":
		kind, p := ItemRecovery(arg)
		if kind == "" {
			none() // 忠 / 魅 / 全 在战斗中没有作用，也不会用掉
			return
		}
		b.itemEvents(f, c, ev, func() { b.itemRecovery(f, c, kind, p, ev) })
	case "ITEM_useStatusChange":
		st := statusOf(arg)
		if st < 0 {
			none()
			return
		}
		turn, per := itemArgNum(arg, "turn", 1, 0), itemArgNum(arg, "成", 1, 15)
		opt := statusChar[st] + " turn " + strconv.Itoa(turn) + " 成 " + strconv.Itoa(per)
		b.itemEvents(f, c, ev, func() { b.magicStatusChange(f, itemMagic(c, "MAGIC_StatusChange", opt), ev) })
	case "ITEM_useStatusRecovery":
		if statusOf(arg) < 0 {
			none()
			return
		}
		b.itemEvents(f, c, ev, func() { b.magicStatusRecovery(f, itemMagic(c, "MAGIC_StatusRecovery", arg), ev) })
	case "ITEM_useRessurect":
		b.itemEvents(f, c, ev, func() { b.magicRessurect(f, itemMagic(c, "MAGIC_Ressurect", strconv.Itoa(leadNum(arg))), ev) })
	case "ITEM_useCaptureUp":
		p := leadNum(arg)
		if p == 0 {
			p = 5
		}
		b.itemEvents(f, c, ev, func() {
			for _, i := range b.magicTargets(c.Target, false) {
				if t := b.F[i]; t.Player {
					b.addCaptureBonus(t, p)
					*ev = append(*ev, b.itemEvent(f, t, c, MagicHit, sprStatus))
				}
			}
		})
	case "ITEM_useImprecate":
		b.itemEvents(f, c, ev, func() { b.imprecate(f, c, ev) })
	case "ITEM_useMRecovery":
		p := strings.Split(arg, ":")
		turn := 0
		if len(p) > 1 {
			turn = data.Atoi(p[1])
		}
		kind := ""
		if c.ItemMagic != nil {
			for _, k := range []string{"吸", "反", "无"} {
				if strings.Contains(c.ItemMagic.Option, k) {
					kind = k
					break
				}
			}
		}
		list := b.magicTargets(c.Target, false)
		if turn <= 0 || kind == "" {
			none()
			return
		}
		if f.Player && otherSide(f, list, true) {
			b.say(f, "光镜守..不得施予非玩家敌方。")
			none()
			return
		}
		b.itemEvents(f, c, ev, func() {
			for _, i := range list {
				t := b.F[i]
				setMagicDef(t, kind+" turn "+strconv.Itoa(turn))
				*ev = append(*ev, b.itemEvent(f, t, c, MagicHit, sprMagicDef))
			}
		})
	default:
		if !b.useItem2(f, c, ev) {
			none() // 其余道具在战斗中没有效果
		}
	}
}

func (b *Battle) itemEvent(f, t *Fighter, c Command, r Result, effect int) Event {
	return Event{Actor: f.Slot, Kind: UseItem, Target: t.Slot, Guardian: -1, Skill: c.ItemName, Result: r, Effect: effect,
		HP: t.HP, Status: t.Status(), ActorHP: f.HP, RideHP: t.rideHP()}
}

// itemRecovery 是 BATTLE_MultiRecovery：HP 或 MP 回复 RAND(0.9p, 1.1p)（-1 为补满），宠物第一次被回复忠诚度 +AI_FIX_PETRECOVERY。
func (b *Battle) itemRecovery(f *Fighter, c Command, kind string, p int, ev *[]Event) {
	effect := sprHeal3
	switch {
	case p <= 100:
		effect = sprHeal1
	case p <= 300:
		effect = sprHeal2
	}
	for _, i := range b.magicTargets(c.Target, false) {
		t := b.F[i]
		up := int(b.rand(float64(p)*0.9, float64(p)*1.1))
		e := b.itemEvent(f, t, c, MagicHeal, effect)
		if kind == "hp" {
			if b.toxicationBlocksHealing(t) {
				continue
			}
			if p == -1 {
				up = t.MaxHP
			}
			if p == -1 && t.riding() {
				up += t.Ride.MaxHP // 全回复：骑宠也补满
			}
			up, e.PetDamage = t.heal(up) // 骑着时连骑宠一起回复
			e.Damage, e.HP, e.RideHP = up, t.HP, t.rideHP()
		} else {
			if p == 1 {
				up = t.MaxMP
			}
			up = min(up, t.MaxMP-t.MP)
			t.MP += up
			e.MPDamage = up
		}
		if t.Pet && !t.recovered {
			t.recovered = true
			t.AIDelta += aiFixPetRecovery
		}
		e.HP, e.RideHP = t.HP, t.rideHP()
		*ev = append(*ev, e)
	}
}

// imprecate 是 BATTLE_ImprecateRecovery："咒:5x3" / "恩:10x8" / "祝:100x3"（第一个出现的那一种）。
// 咒与祝只对玩家；已经有同一种在作用中的人不会再上。效果在每次行动前（statusSeq）发生。
func (b *Battle) imprecate(f *Fighter, c Command, ev *[]Event) {
	kind := -1
	var spec string
	for _, seg := range strings.Split(c.ItemArg, "|") {
		for k, key := range []string{"咒", "恩", "祝"} {
			if kind < 0 && strings.Contains(seg, key) {
				kind = k
				if _, v, ok := strings.Cut(seg, ":"); ok {
					spec = v
				}
			}
		}
	}
	if kind < 0 {
		return
	}
	pw, rounds, _ := strings.Cut(spec, "x")
	power, n := data.Atoi(pw), data.Atoi(rounds)
	for _, i := range b.magicTargets(c.Target, false) {
		t := b.F[i]
		if (kind != 1 && !t.Player) || t.imprecate[kind][1] > 0 {
			continue
		}
		if kind == 1 && b.toxicationBlocksHealing(t) {
			continue
		}
		t.imprecate[kind] = [2]int{power, n}
		if t.Pet && !t.recovered {
			t.recovered = true
			t.AIDelta += aiFixPetRecovery
		}
		*ev = append(*ev, b.itemEvent(f, t, c, MagicHit, sprStatus))
	}
}

// tickImprecate 是 BATTLE_StatusSeq 里的套装与咒 / 恩 / 祝结算。
func (b *Battle) tickImprecate(f *Fighter, ev *[]Event) {
	hp, mp := f.Suit.RoundHP, f.Suit.RoundMP
	for k := range f.imprecate {
		if f.imprecate[k][1] <= 0 {
			continue
		}
		p := f.imprecate[k][0]
		switch k {
		case 0:
			mp -= p
		case 1:
			hp += p
		case 2:
			mp += p
		}
		f.imprecate[k][1]--
	}
	if f.Toxicated {
		hp = 0
	}
	if hp == 0 && mp == 0 {
		return
	}
	oldHP, oldMP := f.HP, f.MP
	if hp != 0 {
		f.HP = max(1, min(f.MaxHP, f.HP+hp))
		if f.riding() {
			f.Ride.HP = max(1, min(f.Ride.MaxHP, f.Ride.HP+hp))
			f.Ride.Sync()
		}
	}
	if mp != 0 {
		f.MP = max(0, min(f.MaxMP, f.MP+mp))
	}
	*ev = append(*ev, Event{Actor: f.Slot, Kind: Regen, Target: -1, Guardian: -1, Damage: f.HP - oldHP, MPDamage: f.MP - oldMP,
		HP: f.HP, Status: f.Status(), ActorMP: f.MP, RideHP: f.rideHP()})
}

// Regen 是咒 / 恩 / 祝每回合的增减（BD）：Damage 是 HP 的变化、MPDamage 是 MP 的变化（可以是负的）。
const Regen Kind = "regen"

// ChangeEquipment copies only gear-derived values. Never replace the live
// fighter, its mount, accumulated damage, statuses or pending actions.
func (f *Fighter) ChangeEquipment(next *Fighter) {
	f.MaxHP, f.MaxMP = next.MaxHP, next.MaxMP
	f.HP, f.MP = min(f.HP, f.MaxHP), min(f.MP, f.MaxMP)
	f.Attr, f.Luck, f.Charm = next.Attr, next.Luck, next.Charm
	f.PhysicalEquipment, f.Suit = next.PhysicalEquipment, next.Suit
	f.HitBonus, f.Parry, f.Sequence = next.HitBonus, next.Parry, next.Sequence
	f.EquippedMagic, f.PickAllPets = next.EquippedMagic, next.PickAllPets
	copy(f.Resist[StPoison:StConfusion+1], next.Resist[StPoison:StConfusion+1])
	f.Weapon, f.AttackMin, f.AttackMax = next.Weapon, next.AttackMin, next.AttackMax
	f.ProfessionWeaponBonus = next.ProfessionWeaponBonus
	f.BaseSprite = next.BaseSprite
	if f.Pig > 0 {
		f.Weapon = data.ItemFist
	} else if f.Ride != nil && f.Ride.Fell {
		f.Sprite = f.BaseSprite
	} else {
		f.Sprite = next.Sprite
	}

	// Resolve adds these reductions back at the start of the next turn.
	f.FixAtk = next.Atk - f.instigateRestore[0]
	f.FixDef = next.Def - f.instigateRestore[1] - f.scapegoatDefRestore
	f.FixQuick = next.Quick - f.instigateRestore[2] - f.encloseQuickRestore
	if f.entwineRound != 0 {
		f.FixQuick += next.Quick - f.entwineBaseQuick
		f.entwineBaseQuick = next.Quick
	}
	f.refreshWorkingStats()
	f.applyTurnIceLoss()
}
