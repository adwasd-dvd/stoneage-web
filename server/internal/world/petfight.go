package world

import (
	"fmt"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// 宠物在战斗里的世界层部分：捕获前的检查与捕获后变成宠物、宠物逃走、战斗结束时的经验与忠诚度。

// captureNeeds 是 battle_event.c 的 NeedEnemy（_CAPTURE_FREES，含 _WOLF_TAKE_AXE）：
// 这些敌人模板（CHAR_PETID）要身上同时带着表里的每一种道具才抓得到，抓到后那些道具全部收走。
var captureNeeds = map[int][]int{
	524: {2456}, 961: {20219}, 953: {20223}, 962: {20222}, 777: {20253}, 796: {20247}, 812: {20259},
	1105: {1690, 1691, 1692}, 8: {1810}, 145: {2236}, 146: {2236},
}

// Match battle_event.c's CHAR_PickAllPet exception before the client
// chooses a slot. The battle still rolls the actual capture probability.
func (w *World) offerCapture(e *entity, player, enemy *battle.Fighter) bool {
	return enemy.Seed != nil && enemy.Seed.Capture && (player.PickAllPets || player.Level+5 >= enemy.Level) && w.canCapture(e, enemy)
}

// canCapture 是 BATTLE_CaptureItemCheck 加上 PET_createPetFromCharaIndex 的宠物栏空位检查。
func (w *World) canCapture(e *entity, d *battle.Fighter) bool {
	if d.Seed == nil || e.pets.free() < 0 {
		return false
	}
	for _, id := range captureNeeds[d.Seed.TempNo] {
		found := false
		for _, it := range e.inv {
			found = found || it != nil && it.ID == id
		}
		if !found {
			return false
		}
	}
	return true
}

// STW #189-1017 is a one-shot request in a wild battle. The original
// manual switch can also recall a pet and has its own rules.
func (e *entity) canRequestBattleSwap() bool {
	return e.aiActor == nil && e.pets != nil && e.fight != nil && e.fight.room.practiceArea != nil &&
		!e.fight.room.pvp && e.fight.room.npc == nil && !e.assistOwnsLineup() &&
		(e.assistTask == nil || e.assistTask.state == "running" && e.assistTask.capture == nil)
}

// The manual window and STW share the same eligibility rule. Never
// convert a resting pet to standby or take the mount to fill a battle slot.
func (e *entity) standbyBattlePet(slot int) *Pet {
	if e.pets == nil || slot < 0 || slot >= PetSlots || slot == e.fight.pet || e.pets.state(slot) != "standby" {
		return nil
	}
	p := e.pets.Pets[slot]
	if p == nil || p.Egg != nil || p.Guard {
		return nil
	}
	return p
}

func (e *entity) validBattleSwap(slot int, guard string) bool {
	if !e.canRequestBattleSwap() {
		return false
	}
	p := e.standbyBattlePet(slot)
	// sendPets already supplies an owner-only identity for this exact slot.
	return p != nil && p.HP > 0 && necklaceTargetGuard(slot, p) == guard
}

// afterTurn 处理一回合里影响宠物栏的事：
// 捕获成功（BATTLE_Capture）：敌人变成宠物放进宠物栏，忠诚度最多 CHAR_DEFAULTMAXAI，收走必要道具（BATTLE_CaptureItemDelAll）；
// 宠物逃走（BATTLE_LostEscape）：改为休息，主人魅力 −1；
// 换宠物（BATTLE_PetIn / PetOut）：收回的宠物按离开战斗结算（settleRecalled），叫出的宠物成为出战的宠物（CHAR_DEFAULTPET）。
func (w *World) afterTurn(e *entity, ev []battle.Event) {
	ft := e.fight
	pets, items := false, false
	for _, x := range ev {
		if x.Kind == battle.Capture && x.Actor == ft.slot && x.Target >= 0 && x.Target < len(ft.b.F) &&
			e.aiActor != nil && e.aiActor.resident != nil {
			run, target := e.aiActor.resident.script, ft.b.F[x.Target]
			if run.huntTarget(target) {
				run.huntAttempts++
			}
		}
		switch {
		case x.Kind == battle.PetIn && x.Actor == ft.slot:
			for i, pf := range ft.b.Recalled { // 收回的宠物（组队时别人的也在这里，按位置认自己的）
				if pf.Slot == ft.slot+5 {
					w.settleRecalled(e, ft, pf)
					ft.b.Recalled = append(ft.b.Recalled[:i:i], ft.b.Recalled[i+1:]...)
					break
				}
			}
			ft.pet, e.pets.Battle = -1, -1
			pets = true
		case x.Kind == battle.PetOut && x.Actor == ft.slot:
			ft.pet, e.pets.Battle = ft.swapTo, ft.swapTo
			pets = true
		case x.Kind == battle.Capture && x.OK && x.Actor == ft.slot:
			t := ft.b.F[x.Target]
			p := petFromFighter(t, e.char.ID)
			p.VariableAI = 0
			if ai := battle.DefaultMaxAI - w.petLoyalty(e, p); ai < 0 {
				p.addVariableAI(ai * 100)
			}
			if e.aiActor != nil {
				order := e.aiActor.commission
				if order.Kind == "capture" && order.State == "accepted" && order.Target == p.TempNo && !e.pets.hasCommissionPet(order.ID) {
					p.CommissionID = order.ID
				}
			}
			if isResident(e) && e.assistTask == nil && !ft.room.pvp && ft.room.npc == nil && ft.room.onEnd == nil && len(ft.room.members) == 1 {
				if run := e.aiActor.resident.script; run != nil && run.fish != nil && !run.huntCaught && run.isPatrolEncounter(ft.room.practiceArea) && run.huntTarget(t) && w.katanHuntValid(e, run) {
					p.KatanCatch = true
				}
			}
			slot := w.addPet(e, p)
			if slot < 0 {
				continue
			}
			if ft.stwCatch != nil && ft.stwCatch == ft.cmd && ft.stwCatch.Target == x.Target &&
				e.aiActor == nil && e.assistTask == nil && ft.room != nil && !ft.room.pvp && ft.room.npc == nil && ft.room.onEnd == nil {
				p.stwCatch = stwCatchSerial.Add(1)
				p.stwSlot = stwSlotKey(e, slot, p)
			}
			if isResident(e) && marlonPet(p) && ft.room.practiceArea != nil && ft.room.practiceArea.Index == 143 {
				if trip := e.aiActor.resident.marlon; trip != nil && trip.caught == nil && e.floor == 200 && w.now().Before(trip.until) && p.Level == 15 && w.hasItem(e, 2456) {
					trip.caught = p
					trip.until = w.now().Add(marlonTravelTime)
				}
			}
			if isResident(e) && ft.room.practiceArea != nil && e.floor == 100 && e.eventNow(15) && p.TempNo == 74 && p.Level >= 15 && p.CommissionID == 0 && e.party == nil && ft.room.npc == nil && !ft.room.pvp && ft.room.onEnd == nil && len(ft.room.members) == 1 {
				if trip := e.aiActor.resident.doctorFirst; trip != nil && ft.room.practiceArea.Index == trip.huntArea() && trip.caught == nil && w.now().Before(trip.until) {
					trip.caught = p
				}
			}
			if task := e.assistTask; task.ranchHunt(ft) && e.floor == 20903 && e.party == nil && p.EnemyID == 1077 && p.TempNo == 558 && w.hasItem(e, 2596) {
				task.ranch.caught = p
			}
			w.recordPlayerAssistCapture(e, t, p)
			w.recordAssistGoalCapture(e, t)
			w.recordResidentPetAcquisition(e, p, "捕获", fmt.Sprintf("战斗中捕获 %s · Lv.%d", p.displayName(), p.Level))
			if e.aiActor != nil && e.aiActor.resident != nil {
				if p.Level == 1 && p.CommissionID == 0 && ft.backupCaptureAttempts == 0 {
					e.aiActor.resident.freshCapture = p
				}
				if run := e.aiActor.resident.script; run.huntTarget(t) && (p.GetLevel == 1 || run.fish != nil && p.TempNo == run.fish.temp && p.GetLevel == t.Level && p.CommissionID == 0) {
					run.huntCaught = true
				}
			}
			if e.aiActor != nil && ft.backupCaptureAttempts > 0 {
				w.recordAIProfile(e.aiActor, "养宠准备", fmt.Sprintf("抓到战宠替补%s Lv.%d · 当前忠诚 %d", p.displayName(), p.Level, w.petLoyalty(e, p)))
			}
			pets = true
			for _, id := range captureNeeds[t.Seed.TempNo] {
				for i, it := range e.inv {
					if it != nil && it.ID == id {
						e.inv[i], items = nil, true
					}
				}
			}
		case x.Kind == battle.Vary && x.Actor == ft.slot && x.Consume:
			// 战斗中的变身（ITEM_metamo / MAGIC_Metamo）：对自己是变回来，对出战的宠物是变成它 x.Damage 秒
			if x.Target == ft.slot || ft.pet < 0 || e.pets.Pets[ft.pet] == nil {
				e.metamo = nil
			} else {
				e.metamo = &metamoState{sprite: w.petSprite(e.pets.Pets[ft.pet]), until: w.now().Add(time.Duration(x.Damage) * time.Second), body: e.inv[data.SlotBody]}
			}
		case x.Kind == battle.Attack && x.Result == battle.Roared && (x.Actor == ft.slot+5 || x.Target == ft.slot+5):
			w.sysMsg(e, x.Name+"被吼声吓跑了！", colorYellow)
		case x.Kind == battle.Flee && x.Actor == ft.slot+5 && x.Result != battle.WithdrawnForFlight:
			// 怯战 / 旅程伙伴 / 狂狮怒吼：宠物被赶回主人身边（BATTLE_PetDefaultExit，CHAR_DEFAULTPET = -1）
			if x.Result == battle.Roared {
				if p := w.petAt(e, ft.pet); p != nil {
					p.HP = max(1, x.HP)
				}
			}
			e.pets.Battle = -1
			pets = true
		case x.Kind == battle.Steal && x.Result != battle.Donation && x.OK && x.Target == ft.slot:
			if w.stolen(e, string(x.Result)) {
				items = true
			}
		case x.Kind == battle.Leave && x.Actor == ft.slot+5:
			e.pets.Battle = -1
			e.char.Charm = max(0, min(100, e.char.Charm+battle.CHFixPetEscape))
			pets = true
		case x.Result == battle.AntBuried && x.Target == ft.slot+5:
			e.pets.Battle = -1
			if p := w.petAt(e, ft.pet); p != nil {
				p.HP = 1
			}
			pets = true
		case x.Fly > 0 && x.Target == ft.slot+5 || x.Recoil != nil && x.Recoil.Fly > 0 && x.Actor == ft.slot+5:
			// 宠物被击飞（BATTLE_UltimateExtra）：离开战斗、收回（CHAR_DEFAULTPET = -1），P_vs_E 扣忠诚度 AI_FIX_PETULTIMATE（主人 10 级以下减半）
			if pf := ft.b.F[ft.slot+5]; pf != nil {
				pf.Escaped = true
			}
			e.pets.Battle = -1
			if !ft.room.pvp && !ft.b.NoRisk && ft.pet >= 0 && e.pets.Pets[ft.pet] != nil {
				e.pets.Pets[ft.pet].addVariableAI(battle.AIFixPetUltimate / deadDiv(e))
			}
			pets = true
		case x.Fly > 0 && x.Target == ft.slot || x.Recoil != nil && x.Recoil.Fly > 0 && x.Actor == ft.slot:
			// 自己被击飞：宠物一起退场（BATTLE_PetDefaultExit），P_vs_E 扣魅力 CH_FIX_PLAYEULTIMATE 与出战宠物的忠诚度 AI_FIX_PLAYERULTIMATE；
			// 离开战斗与传回记录点在 resolveTurn → flownHome
			if pf := ft.b.F[ft.slot+5]; pf != nil {
				pf.Escaped = true
			}
			if !ft.room.pvp && !ft.b.NoRisk {
				e.char.Charm = max(0, min(100, e.char.Charm+battle.CHFixPlayerUltimate/deadDiv(e)))
				if ft.pet >= 0 && e.pets.Pets[ft.pet] != nil {
					e.pets.Pets[ft.pet].addVariableAI(battle.AIFixPlayerUltimate / deadDiv(e))
				}
			}
			pets = true
		}
	}
	if items {
		w.itemsChanged(e)
	}
	if pets {
		w.petsChanged(e)
	}
}

// deadDiv 是 BATTLE_NormalDeadExtra / UltimateExtra 的 levelflg：主人 10 级以下惩罚减半。
func deadDiv(e *entity) int {
	if e.char.Level <= 10 {
		return 2
	}
	return 1
}

// settlePet 在战斗结束时把出战宠物的状态写回宠物栏（任何结果都要做）：
// HP（倒下的回到 1，BATTLE_Exit）、这场累计的忠诚度变动（打主人的宠物、打倒敌人）、
// 倒下的惩罚（BATTLE_NormalDeadExtra：宠物倒下 AI_FIX_PETDEAD、主人倒下 AI_FIX_PLAYERDEAD，主人 10 级以下减半）。
func (w *World) settlePet(e *entity, ft *fight) {
	pf := ft.b.F[ft.slot+5]
	if ft.pet < 0 || pf == nil {
		return
	}
	p := e.pets.Pets[ft.pet]
	if p == nil {
		return
	}
	div := 1
	if e.char.Level <= 10 {
		div = 2
	}
	// BATTLE_AddExp：每打倒一只，敌人等级比宠物高时 +AI_FIX_PETGOLDWIN，否则 +AI_FIX_PETWIN
	if !ft.b.ShareExp && !ft.b.DuelPointBattle && !ft.b.NoRisk {
		for _, f := range petKills(ft) {
			if f.Level > pf.Level {
				pf.AIDelta += battle.AIFixPetGoldWin
			} else {
				pf.AIDelta += battle.AIFixPetWin
			}
		}
	}
	p.addVariableAI(pf.AIDelta)
	if pf.HP <= 0 && (!pf.Escaped || pf.OwnerFlown) && !ft.room.pvp && !ft.b.NoRisk {
		p.addVariableAI(battle.AIFixPetDead / div)
		w.petDeathLoss(e, p)
	}
	if ft.b.F[ft.slot].HP <= 0 && !ft.room.pvp && !ft.b.NoRisk && !ft.b.F[ft.slot].Flown {
		p.addVariableAI(battle.AIFixPlayerDead / div)
	}
	p.HP = max(1, pf.HP)
	if pf.HP <= 0 {
		e.assist.petSwap.fallen = p // the assist may send another pet before the next battle (#623)
	}
}

// settleRecalled 是收回宠物时的 BATTLE_Exit：HP 写回（倒下的回到 1）、累计的忠诚度变动与倒下的惩罚；
// 将逐次结算的经验按宠物栏保存，后来入场的宠物不会继承该经验。
func (w *World) settleRecalled(e *entity, ft *fight, pf *battle.Fighter) {
	for _, f := range ft.b.F {
		if !ft.b.ShareExp && f != nil && f.Enemy() && f.KilledBy == pf.Slot {
			f.KilledBy = -1
		}
	}

	if ft.pet < 0 || e.pets.Pets[ft.pet] == nil {
		return
	}
	p := e.pets.Pets[ft.pet]
	if !ft.b.ShareExp && pf.HP <= 0 {
		// Native settlement skips a defeated pet even after it is recalled.
		ft.recalledPetExp[ft.pet] = 0
	} else {
		ft.recalledPetExp[ft.pet] += pf.SharedExp
	}
	p.addVariableAI(pf.AIDelta)
	if pf.HP <= 0 && !pf.Escaped && !ft.b.NoRisk {
		div := 1
		if e.char.Level <= 10 {
			div = 2
		}
		p.addVariableAI(battle.AIFixPetDead / div)
		if !ft.room.pvp {
			w.petDeathLoss(e, p)
		}
	}
	if pf.HP <= 0 {
		e.assist.petSwap.fallen = p
	}
	p.HP = max(1, pf.HP)
}

// petDeathLoss 是额外新功能（rules.petDeathLoss）：宠物在对敌人的战斗里倒下时扣掉成长。
// 扣的量按 petLevelUp 的平均值算：每项基本状态扣 (成长率 + 2.5) × 档次倍率中间值 × petDeathLoss，不低于 1；原版只扣忠诚度，不扣成长。
func (w *World) petDeathLoss(e *entity, p *Pet) {
	n := w.Rules.PetDeathLoss
	if n <= 0 {
		return
	}
	rank := p.Rank
	if rank < 0 || rank > 5 {
		rank = 0
	}
	f := float64(rankRand[rank][0]+rankRand[rank][1]) / 2 * 0.01
	lose := func(v *int, grow int) { *v = max(1, *v-int((float64(grow)+2.5)*f*n)) }
	lose(&p.Vital, p.Alloc[0])
	lose(&p.Str, p.Alloc[1])
	lose(&p.Tgh, p.Alloc[2])
	lose(&p.Dex, p.Alloc[3])
	w.sysMsg(e, fmt.Sprintf("%s倒下了，成长减少了。", p.displayName()), colorYellow)
}

// petKills 是宠物打倒的敌人（BATTLE_AddExp 的 pBidList 是宠物时）。
func petKills(ft *fight) []*battle.Fighter {
	pf := ft.b.F[ft.slot+5]
	if ft.pet < 0 || pf == nil {
		return nil
	}
	var out []*battle.Fighter
	for _, f := range ft.b.F {
		if f.ExperienceFromLastHit(pf.Slot) {
			out = append(out, f)
		}
	}
	return out
}

// petKillExp 是 BATTLE_AddExp 里宠物的那一份：打倒的敌人的经验按宠物与敌人的等级差折算。
func (w *World) petKillExp(ft *fight) int {
	exp := 0
	for _, f := range petKills(ft) {
		exp += battle.KillExp(f.Exp, ft.b.F[ft.slot+5].Level, f.Level)
	}
	return exp
}

// petResult：战斗结束时出战宠物拿经验、升级，回传结果窗口的一行（宠物倒下时拿不到）。
func (w *World) petResult(e *entity, ft *fight, exp int) []proto.PetResult {
	pf := ft.b.F[ft.slot+5]
	if ft.pet < 0 || pf == nil || !pf.Alive() || e.pets.Pets[ft.pet] == nil {
		return []proto.PetResult{}
	}
	return []proto.PetResult{w.battlePetResult(e, ft, ft.pet, exp)}
}

func (w *World) battlePetResult(e *entity, ft *fight, slot, raw int) proto.PetResult {
	p := e.pets.Pets[slot]
	recipient := expBattlePet
	if ride := ft.b.F[ft.slot].Ride; slot == e.pets.Ride && ride != nil && !ride.Fell {
		recipient = expMount
	}
	exp := w.battlePetExperience(e, p, raw, recipient)
	from := p.Level
	ups := w.petGainExp(e, p, exp)
	w.recordResidentBabyGrowth(e, p, from)
	return proto.PetResult{Slot: slot, Name: p.displayName(), Exp: exp, LevelUp: ups, Level: p.Level}
}

func (w *World) battlePetResults(e *entity, ft *fight, active, mount int) []proto.PetResult {
	raw := ft.recalledPetExp
	results := make([]proto.PetResult, 0, 2)
	activeSlot, mountSlot := ft.pet, e.pets.Ride
	if activeSlot >= 0 && activeSlot == mountSlot {
		// The same pet is the mount and the battle pet. This is deliberate
		// (owner decision 2026-12-10, #623): the original "卡骑战" trick stays
		// as a server feature. BATTLE_AddExp adds both shares, the fighter's
		// and 60% for the mount, to the pet's one pending total, and
		// BATTLE_GetExpGold settles that total once. It skips a pet that is
		// down, so a fallen fighter loses the mount's share as well.
		total := raw[activeSlot]
		raw[activeSlot] = 0
		f := ft.b.F[ft.slot]
		if pf := ft.b.F[ft.slot+5]; pf == nil || pf.HP <= 0 {
			total = 0
		} else {
			if pf.Alive() {
				total += active
			}
			if f.Ride != nil {
				total += mount
			}
		}
		if total > 0 && e.pets.Pets[activeSlot] != nil {
			results = append(results, w.battlePetResult(e, ft, activeSlot, total))
		}
	} else if !ft.b.ShareExp {
		if activeSlot >= 0 {
			active += raw[activeSlot]
			raw[activeSlot] = 0
		}
		if mountSlot >= 0 {
			mount += raw[mountSlot]
			raw[mountSlot] = 0
		}
		results = append(results, w.petResult(e, ft, active)...)
		results = append(results, w.rideResult(e, ft, mount)...)
	} else {
		if activeSlot >= 0 {
			if f := ft.b.F[ft.slot+5]; f.Alive() {
				raw[activeSlot] += active
			} else if f != nil && f.HP <= 0 {
				raw[activeSlot] = 0
			}
		}
		if mountSlot >= 0 {
			raw[mountSlot] += mount
		}
	}
	for slot, exp := range raw {
		if pet := e.pets.Pets[slot]; exp > 0 && pet != nil && pet.HP > 0 {
			results = append(results, w.battlePetResult(e, ft, slot, exp))
		}
	}
	return results
}

// stolen 是偷窃得手（BATTLE_Steal）：偷钱扣 RAND(8,12)%，偷道具是随机一件没装备的道具（直接消失，偷的人拿不到）；
// 没钱 / 没道具时什么也没偷到。回传道具栏有没有变。
func (w *World) stolen(e *entity, what string) bool {
	if what == "gold" {
		if e.char.Gold <= 0 {
			return false
		}
		lose := e.char.Gold * (8 + w.rnd.IntN(5)) / 100
		e.char.Gold -= lose
		w.sysMsg(e, e.char.Name+"被偷了一些东西。", colorWhite)
		w.sendInventory(e)
		return false
	}
	var bag []int
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if e.inv[i] != nil {
			bag = append(bag, i)
		}
	}
	if len(bag) == 0 {
		return false
	}
	e.inv[bag[w.rnd.IntN(len(bag))]] = nil
	w.sysMsg(e, e.char.Name+"被偷了一些东西。", colorWhite)
	return true
}
