package battle

import (
	"sa/server/internal/data"
)

// 骑宠在战斗中的规则（battle_event.c）：
//   BATTLE_adjustRidePet3A  攻击力：近战 人×0.8 + 宠×0.8，投掷（弓、回力镖、投掷类）人 + 宠×0.4；防御力 人×0.7 + 宠×0.7；
//                           速度（行动顺序）：近战 人×0.2 + 宠×0.8，投掷 人×0.8 + 宠×0.2。闪避、会心、反击用的还是人自己的敏捷。
//   BATTLE_DamageSub        挨打时按双方防御力分摊：人 = 伤害×宠防/(人防+宠防) + 1，宠 = 伤害 − 人 + 1；
//                           骑宠 HP 到 0 就落马（RIDEPET = -1、换回人的形象、WORKPETFALL）。
// 中毒 / 剧毒每回合（Compute_Down）：人与骑宠各按自己的基本状态扣，都扣不死（剧毒的阵亡只看人）。

// Mount 是骑着的宠物。
type Mount struct {
	Name            string
	Level           int
	SharedExp       int // raw mount experience awarded while mounted
	HP, MaxHP       int
	Atk, Def, Quick int
	Fell            bool       // 这场战斗里落马了
	Attr            [4]int     // 骑宠的四属性（攻击魔法对骑乘者的属性取两者平均）
	Base            [4]float64 // 骑宠的四项基本状态内部值（中毒扣血用）

	// Fighter is set when the mount is also the battle pet (#623). The
	// original has one character behind both roles, so there is one HP: what
	// the pet loses carrying its owner and what it loses fighting come off
	// the same number. Here the two roles keep their own HP field and Sync
	// brings them to the one shared value; synced is that value.
	Fighter *Fighter
	synced  int
	unseen  int // lost as the mount and not yet shown on the fighter
}

// ShareHP makes the mount and the battle pet fighter one pet with one HP.
func (m *Mount) ShareHP(pet *Fighter) {
	m.Fighter = pet
	m.HP = min(m.HP, pet.HP)
	pet.HP, m.synced = m.HP, m.HP
}

// effectiveHP reads the value Sync would settle without changing either
// role or the loss still owed to the battle-pet display.
func (m *Mount) effectiveHP() int {
	pet := m.Fighter
	if pet == nil {
		return m.HP
	}
	hp := m.HP + pet.HP - m.synced
	if m.synced <= 0 && pet.HP <= 0 {
		hp = 0
	}
	return max(0, min(hp, m.MaxHP))
}

// Sync applies what either role lost or regained since the last call to the
// one shared HP. A pet that is down stays down until it is revived as a
// fighter: healing meant for the mount does not stand it up again.
func (m *Mount) Sync() {
	pet := m.Fighter
	if pet == nil {
		return
	}
	hp := m.effectiveHP()
	m.unseen += max(0, pet.HP-hp)
	m.HP, pet.HP, m.synced = hp, hp, hp
}

// RideUpdate describes the resulting state of one rider, not the pet slot.
type RideUpdate struct {
	Slot, HP int
	Fell     bool
}

type rideReading struct {
	hp            int
	fell, present bool
}

func (b *Battle) readRideStates() (states [Slots]rideReading) {
	for slot, f := range b.F {
		if f != nil && f.Ride != nil {
			m := f.Ride
			states[slot] = rideReading{hp: m.effectiveHP(), fell: m.Fell, present: true}
		}
	}
	return states
}

func (b *Battle) changedRides(before [Slots]rideReading) []RideUpdate {
	var updates []RideUpdate
	for slot, after := range b.readRideStates() {
		if after.present && before[slot].present && after != before[slot] {
			updates = append(updates, RideUpdate{Slot: slot, HP: after.hp, Fell: after.fell})
		}
	}
	return updates
}

// riding：还骑着（骑宠 HP 大于 0）。
func (f *Fighter) riding() bool {
	if f.Ride == nil {
		return false
	}
	f.Ride.Sync()
	return f.Ride.HP > 0 && !f.Ride.Fell
}

// mounted: still in the saddle for attack, defence and speed. For an
// ordinary mount this is the same as riding. A mount that went down as the
// battle pet (#623) no longer takes a share of the damage, but as in the
// original its owner keeps the mounted stats until the next blow throws
// them off (rideSplit).
func (f *Fighter) mounted() bool {
	if f.riding() {
		return true
	}
	return f.Ride != nil && f.Ride.Fighter != nil && !f.Ride.Fell
}

// unseatDeadMount throws the owner off a mount that already went down as the
// battle pet (#623) and reports whether it did. The original does this in
// the physical damage routines (BATTLE_DamageSub and its variants), which
// drop the rider whenever the ride pet has no HP left, and in the skills
// that unseat by the ride slot alone. Spell damage does not: there a ride
// pet without HP is treated as no ride pet, and the owner stays up.
func (f *Fighter) unseatDeadMount() bool {
	if f.riding() || !f.mounted() {
		return false
	}
	f.Ride.Fell = true
	return true
}

func (f *Fighter) rideHP() int {
	if f.Ride == nil {
		return 0
	}
	f.Ride.Sync()
	return f.Ride.HP
}

// syncSharedMounts runs between actions. It settles the one HP of a pet that
// is both mount and battle pet, and tells the clients when the share it took
// as the mount changed the HP of the fighter they see, including when that
// brought it down.
func (b *Battle) syncSharedMounts(ev *[]Event) {
	// Only the events of the action that just ended can already have shown
	// this fall. An earlier action of the same turn may have shown an earlier
	// one, before the pet was revived, and that must not hide this one.
	action := (*ev)[min(b.sharedSeen, len(*ev)):]
	defer func() { b.sharedSeen = len(*ev) }()
	for slot, owner := range b.F {
		if owner == nil || owner.Ride == nil || owner.Ride.Fighter == nil || slot%SideOffset >= 5 {
			continue
		}
		m := owner.Ride
		pet := m.Fighter
		m.Sync()
		lost := m.unseen
		m.unseen = 0
		if lost <= 0 || b.F[slot+5] != pet || pet.Escaped {
			continue
		}
		if pet.HP <= 0 && shownDown(action, pet.Slot) {
			continue // a hit in this same action already showed it down
		}
		*ev = append(*ev, Event{Actor: pet.Slot, Kind: Poison, Target: -1, Damage: lost, HP: pet.HP,
			Dead: pet.HP <= 0, Status: pet.Status(), Guardian: -1})
	}
}

// shownDown reports whether the last of these events aimed at the slot left
// it down. A fall followed by a revive inside the same action does not count.
func shownDown(action []Event, slot int) bool {
	for i := len(action) - 1; i >= 0; i-- {
		if action[i].Target == slot {
			return action[i].Dead
		}
	}
	return false
}

// heal 是 battle_magic.c Magic_RideGetHP（_MAGIC_REHPAI）：骑着时回复量按人与骑宠各缺多少的比例分给两边（都不超过上限），
// 没骑就全给人。咒术、道具、宠物技能的回复都走这里，回传两边实际回复的量。
func (f *Fighter) heal(amount int) (ch, pet int) {
	if amount < 0 {
		amount = 0
	}
	ch = amount
	if f.riding() {
		cm, pm := f.MaxHP-f.HP, f.Ride.MaxHP-f.Ride.HP
		ch = amount * cm / max(1, cm+pm)
		pet = min(pm, amount-ch)
		f.Ride.HP += pet
		f.Ride.Sync()
	}
	ch = min(ch, f.MaxHP-f.HP)
	f.HP += ch
	return ch, pet
}

// throwing 是 BATTLE_IsThrowWepon：弓、回力镖、投掷类。
func (f *Fighter) throwing() bool {
	switch f.Weapon {
	case data.ItemBow, data.ItemBoomerang, data.ItemBreakThrow, data.ItemBoundThrow:
		return true
	}
	return false
}

func (f *Fighter) rideAtk() float64 {
	if !f.mounted() {
		return float64(f.Atk)
	}
	if f.throwing() {
		return float64(f.Atk) + float64(f.Ride.Atk)*0.4
	}
	return float64(f.Atk)*0.8 + float64(f.Ride.Atk)*0.8
}

func (f *Fighter) rideDef() float64 {
	if !f.mounted() {
		return float64(f.Def)
	}
	return float64(f.Def)*0.7 + float64(f.Ride.Def)*0.7
}

// rideQuick 是行动顺序用的速度（BATTLE_DexCalc 的 ATTACKSIDE）。
func (f *Fighter) rideQuick() float64 {
	if !f.mounted() {
		return float64(f.Quick)
	}
	if f.throwing() {
		return float64(f.Quick)*0.8 + float64(f.Ride.Quick)*0.2
	}
	return float64(f.Quick)*0.2 + float64(f.Ride.Quick)*0.8
}

// EffectivePhysicalStats is the attack/defence/initiative input before a turn's
// random roll, elemental matchup and other situational combat effects.
func (f *Fighter) EffectivePhysicalStats() Stats {
	return Stats{Atk: int(f.rideAtk()), Def: int(f.rideDef()), Quick: int(f.rideQuick())}
}

// NormalMelee reports whether the current weapon can strike at close range.
func (f *Fighter) NormalMelee() bool { return !f.throwing() }

// RiderDamageShare returns the proportional share taken by the player when
// mounted, before the native one-point adjustment and any fall.
func (f *Fighter) RiderDamageShare() (int, int) {
	if !f.riding() {
		return 1, 1
	}
	mountDefense := max(1, f.Ride.Def)
	return mountDefense, max(1, f.Def) + mountDefense
}

// rideSplit 是 BATTLE_DamageSub 的分摊：*dmg 改成人分到的伤害，回传骑宠分到的伤害与是否因此落马。
func (f *Fighter) rideSplit(dmg *int) (int, bool) {
	if !f.riding() {
		// A mount that already went down as the battle pet (#623): the
		// owner takes this blow whole and is thrown off by it.
		return 0, f.unseatDeadMount()
	}
	numerator, denominator := f.RiderDamageShare()
	player := *dmg*numerator/denominator + 1
	pet := *dmg - player + 1
	*dmg = player
	f.Ride.HP -= pet
	f.Ride.Sync()
	if f.Ride.HP <= 0 {
		f.Ride.HP, f.Ride.Fell = 0, true
		return pet, true
	}
	return pet, false
}
