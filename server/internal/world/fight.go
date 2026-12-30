package world

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const (
	// EncounterDivisor：每走一步 rand()%120 < 当前遇敌值 就遇敌（char_walk.c）。
	// setup.cf 的 ENEMYACTION=10 会把它放大 10 倍（_ENEMY_ACTION），那是那台私服调低遇敌率的设定，这里用原版的 120。
	EncounterDivisor = 120
	// TurnTime 是每回合选指令的时间（客户端 BATTLE_CNT_DOWN_TIME 30 秒）。
	TurnTime = 30 * time.Second
	// MaxLevel 是 setup.cf 的 MAXLEVEL。
	MaxLevel = 140
	// LevelUpPoints：每升一级得到的点数（battle.c：没有 _SKILLUPPOINT_CF 时为 3）。
	LevelUpPoints = 3
	// minDefQuick 是装备加减后防御力与敏捷的下限（item.c ITEM_equipEffect：max(-100, work)；攻击力是 max(0, work)）。
	minDefQuick = -100
	// CharmPerLevel：升级时魅力增加（CH_FIX_PLAYERLEVELUP），上限 100。

	CharmPerLevel = 2
)

// battleRoom 是一场战斗（BattleArray）：一起打的玩家（组队时最多 5 人，站 0..4，各自的宠物站 +5）共用一个 battle.Battle。
type battleRoom struct {
	b       *battle.Battle
	members []*entity // 还在这场战斗里的玩家（第一个是队长）
	turn    int
	timer   *time.Timer
	started time.Time
	// npc 是开这场战斗的 NPC（BattleArray.createindex，遇敌为 nil）；onEnd 在结果送出之后以首个有效席位的 "win" / "lose" / "escape" 调用
	// （原版 BattleArray.WinFunc 只在打赢时由 BATTLE_Finish 调用，见 startBattleWith）。
	npc          *entity
	onEnd        func(result string, members []*entity) // members 是打完时还在场的玩家（按参战顺序）
	no           int                                    // 战斗编号（地图上的战斗记号）
	help         bool                                   // 我方开着求救（BSIDE_FLG_HELP_OK），别人可以加入
	field        int                                    // 战斗背景（加入的人用同一张）
	practiceArea *data.EncountArea
	// pvp 是玩家对玩家（BATTLE_TYPE_P_vs_P，duel.go）；charaLost：已经有玩家倒下（BATTLE_FLG_CHARALOST，之后逃跑就要扣 DP）
	pvp, charaLost bool
	familyWar      bool
	lastEvents     int       // events in the last BattleTurn; sizes the final movie for battleScreenUntil
	watchers       []*entity // 观战的人（watch.go）：收 BattleStart / BattleTurn / BattleJoin / BattleEnd，不在场上
}

// The EN packet sends a presentation mode, which can differ from the room's combat type.
const (
	battleModePvE  = 1
	battleModePvP  = 2
	battleModeDP   = 5
	battleModeBoss = 6
)

func (r *battleRoom) baseMode() int {
	if r.pvp {
		return battleModePvP
	}
	return battleModePvE
}

func (r *battleRoom) encounterMode(slot int) int {
	if r.b.DuelPointBattle && slot == 0 {
		return battleModeDP
	}
	if r.npc != nil && !r.b.NoRisk {
		return battleModeBoss
	}
	return r.baseMode()
}

// member 是站在 slot（或它的宠物位置 slot+5）的玩家。
func (r *battleRoom) member(slot int) *entity {
	for _, m := range r.members {
		if m.fight != nil && (m.fight.slot == slot || m.fight.slot+5 == slot) {
			return m
		}
	}
	return nil
}

// fight 是一个玩家在一场战斗里的部分。
type fight struct {
	room *battleRoom
	b    *battle.Battle // = room.b
	slot int            // 玩家在战斗中的位置
	cmd  *battle.Command
	// Only the exact accepted auto-capture command can mark a fresh catch.
	stwCatch *battle.Command
	// pet 是出战的宠物在宠物栏的格位（-1 没带），站在 slot+5；petCmd 是它这回合的指令
	pet                     int
	petCmd                  *battle.Command
	recalledPetExp          [PetSlots]int
	heroWarp                *heroTokenWarp
	rescuePending           bool // BATTLE_CHARMODE_RESCUE until the next round.
	swapTo                  int  // 这回合要叫出的宠物格位（换宠物的指令）
	babyCaptureAttempts     int
	backupCaptureAttempts   int
	residentPetThreatAttack bool
	residentHunt            *residentEarnGoal // Set only by a step on the matching hunt or return leg.
	trainingApproach        *data.EncountArea // destination of the step that started this encounter
	residentGateReturn      bool              // this encounter started on a step back to the village
	initialTrainingLoadout  *residentTrainingLoadout
	genouUsedSkill          int
	withdrawalLoadout       *residentTrainingLoadout
	// itemsDirty：装备在战斗中坏掉或损坏等级变了，回合结束时重发道具栏
	equipped     bool
	itemsDirty   bool
	brokenGear   int  // vacant equipment slots from wear in this fight
	petsDirty    bool // 宠物身上的道具磨损了（_TAKE_ITEMDAMAGE_FOR_PET）
	dp           int  // PvP 这场的 DP 增减（CHAR_WORKGETEXP）
	dead         bool // PvP 倒下时算过 DP 了（CHAR_ISDIE）
	contribution residentBattleContribution
}

// rollEncounter 在走完一步后判定是否遇敌（char_walk.c CHAR_walk_check 的遇敌部分）：
// 遇敌值在区域的 [下限, 上限] 之间，每步 rand()%120 < 遇敌值 就遇敌并把遇敌值重置为下限，否则 +1。
func (w *World) rollEncounter(e *entity) {
	bd := w.game.Battle
	if bd == nil || e.fight != nil {
		return
	}
	a := bd.AreaAt(e.floor, e.x, e.y)
	if w.npcEnemyBump(e) { // 走到战斗 NPC 身上：不算遇敌，改由它开打（EVENY_npcEncount）
		return
	}
	if a == nil {
		return
	}
	// 驱魔中、装着太阳神的首饰在它管的楼层不遇敌（CHAR_walk：noen > 0 时整段跳过，遇敌值也不加）；8252 / 8253 / 8254 / 8256 号地图例外（noenemy.go）
	if w.encounterBlocked(e) {
		return
	}
	lo, hi := e.tohelos.bound(a.ProbMin), e.tohelos.bound(a.ProbMax)
	e.cep = max(lo, min(hi, e.cep))
	if float64(w.rnd.IntN(EncounterDivisor)) < float64(w.professionEncounterValue(e, e.cep))*w.Rules.EncounterRate { // 遇敌率倍率（rules.encounterRate）
		if !w.randEnemyPass(e) { // 月亮首饰 / 星星之守护：这次不遇敌，遇敌值不变
			return
		}
		if w.assistReducesWild(e) && w.rnd.IntN(4) == 0 {
			return
		}
		e.cep = lo
		w.startWildBattle(e, a, wildEncounterWalking)
	} else if e.cep < hi {
		e.cep++
	}
}

func (w *World) encounterCharacter(e *entity) battle.EncounterCharacter {
	return battle.EncounterCharacter{
		HasItem:  func(id int) bool { return w.hasItem(e, id) },
		EventNow: e.eventNow, EventDone: e.eventDone,
	}
}

func (w *World) startWildBattle(e *entity, a *data.EncountArea, mode wildEncounterMode) {
	if e.hasAngelEncounterProtection() {
		return
	}
	// Route selection cannot protect a resident already inside a closed area.
	// Check here so walking out and stationary encounter modes share the block.
	if e.aiActor != nil && e.aiActor.owner == nil && w.residentDownBlocked(e, a.Index) {
		return
	}
	if w.recoverBeforeWildEncounter(e) {
		if e.aiActor != nil && e.aiActor.resident != nil {
			_, state := e.fieldRecoveryPolicy()
			if state.paused {
				state.cycle.BlockedAttempts++
				state.cycle.LastBlockedMode = mode
				if state.reason == "no_recovery" {
					state.cycle.NoRecoveryAttempts++
				}
			}
		}
		return
	}
	before := e.fight
	w.startBattle(e, a)
	if e.aiActor == nil || e.aiActor.resident == nil || e.fight == nil || e.fight == before {
		return
	}
	policy, state := e.fieldRecoveryPolicy()
	if policy.pauseBelow == 0 || state.cycle.ResumedAtMS == 0 || state.cycle.FirstBattleAfterResume != nil {
		return
	}
	room := e.fight.room
	state.cycle.FirstBattleAfterResume = &residentRecoveryBattle{ID: room.no, AtMS: room.started.UnixMilli(), Mode: mode}
	cycle := state.cycle
	state.lastCompleted = &cycle
}

// startBattle 按遇敌区域生成敌人并开打（BATTLE_CreateVsEnemy）。
func (w *World) startBattle(e *entity, a *data.EncountArea) {
	if e.hasAngelEncounterProtection() {
		return
	}
	specs := battle.PickEnemies(w.game.Battle, a, w.rnd, w.encounterCharacter(e))
	if len(specs) == 0 {
		return
	}
	enemies := make([]*battle.Fighter, len(specs))
	for i, s := range specs {
		s.DropRate = w.Rules.DropRate
		enemies[i] = battle.NewEnemy(s, battle.EnemySlot(i), w.game.Battle.Skills, w.rnd)
	}
	w.startBattleEncounter(e, enemies, nil, nil, a)
}

// startBattleWith 是 BATTLE_CreateVsEnemy 共用的部分：e 对已经产生好、排好位置的 enemies 开打。
// npc、onEnd 见 fight；有 onEnd 的战斗不判定偷袭（BATTLE_SurpriseCheck：WinFunc 不为 NULL 时返回 0）。
func (w *World) startBattleWith(e *entity, enemies []*battle.Fighter, npc *entity, onEnd func(result string, members []*entity)) {
	w.startBattleEncounter(e, enemies, npc, onEnd, nil)
}

func (w *World) startBattleEncounter(e *entity, enemies []*battle.Fighter, npc *entity, onEnd func(result string, members []*entity), area *data.EncountArea) {
	b := battle.New(w.rnd)
	b.EndWithoutPlayers = true
	b.ShareExp = w.Rules.ShareExp
	b.NoRisk = npc != nil && npc.npc != nil && npc.npc.Function == "NPCEnemy" && npcArgNum(npc.npc.Arg, "gym") > 0
	b.GuardScale, b.NoEnemyGuard = w.Rules.EnemyGuardRate, w.Rules.EnemyGuardRate <= 0
	w.battleSeq++
	room := &battleRoom{b: b, started: w.now(), npc: npc, onEnd: onEnd, no: w.battleSeq, practiceArea: area}
	departing := w.soloGoldHunt(e, room) && !w.goldHuntTargetPresent(e, enemies)
	w.installBattleDonation(room)
	b.OnKnockout = func(f *battle.Fighter) (int, string) { return w.battleRevivalItem(room, f) }
	for i, m := range w.battleMembers(e) { // 队长在 0，队员依序 1..4（BATTLE_CreateVsEnemy 的 BATTLE_PartyNewEntry）
		w.joinEncounter(room, m, i, departing && m == e)
	}
	if (dreamGuard(npc) || heroRescueGuard(npc) || genouRetryGuard(npc) != 0 || w.guardAdviceActor(e) && w.residentGuardKey(npc) != "") && len(room.members) == 1 && isResident(e) {
		build := w.residentTrainingLoadout(e)
		e.fight.initialTrainingLoadout = &build
	}
	for _, f := range enemies {
		b.Add(f)
		b.DuelPointBattle = b.DuelPointBattle || f.DuelPoints > 0
	}
	if area != nil {
		if w.aiActors != nil && w.aiActors.adaptiveTraining {
			for _, member := range room.members {
				if member.aiActor == nil || member.aiActor.resident == nil || member.aiActor.owner != nil ||
					residentIsNewcomer(member) {
					continue
				}
				// Keep the starting build and support before equipment or party members are lost.
				loadout := w.residentTrainingLoadout(member)
				for _, ally := range room.members {
					if ally != member {
						loadout.Support += w.residentTrainingSupportAttack(ally, loadout)
					}
				}
				member.fight.initialTrainingLoadout = &loadout
			}
		}
		w.observeResidentPracticeBattle(e, area.Index, enemies)
		noteResidentTrainingRideBattle(room.members)
	}
	b.CanCapture = func(a, d *battle.Fighter) bool { m := room.member(a.Slot); return m != nil && w.canCapture(m, d) }
	b.NoAbduct = npc != nil || onEnd != nil         // BATTLE_Abduct：有 WinFunc 的战斗带不走人
	b.OnHit = func(a, d *battle.Fighter, dmg int) { // 装备磨损（crush.go）：打人的与挨打的各自的装备
		for _, m := range room.members {
			if m.fight != nil {
				w.battleCrush(m, m.fight, a, d, dmg)
			}
		}
	}
	b.OnTooth = func(a, d *battle.Fighter) {
		if m := room.member(d.Slot); m != nil && d.Slot == m.fight.slot {
			w.battleTooth(m, m.fight)
		}
	}
	b.AttMagics, b.Magics = w.game.Battle.AttMagics, w.game.Battle.Magics
	// 熟练度等讯息原版用 CHAR_talkToCli 送给施法者 / 受害者，宠物没有连线所以只有玩家自己看得到
	b.Notice = func(slot int, text string) {
		if m := room.member(slot); m != nil && slot == m.fight.slot {
			w.sysMsg(m, text, colorRed)
		}
	}
	surprise := 0 // 1 偷袭成功（敌人第一回合不动），2 被偷袭（自己第一回合不动）
	if onEnd == nil {
		surprise = b.Surprise(e.char.Luck)
	}
	field := w.battleField(e)
	room.field = field
	for _, m := range room.members {
		w.sendBattleStart(m, field, surprise, room.encounterMode(m.fight.slot))
		w.broadcastMark(m) // CHAR_sendBattleEffect(ON)
		w.observeHumanBattleStart(m)
	}
	if surprise == 2 {
		w.resolveTurn(room) // 被偷袭：第一回合不能下指令，直接结算
		return
	}
	w.armTurnTimer(room, 0)
}

// joinRoom 让 m 站到位置 slot（宠物在 slot+5）。
func (w *World) joinRoom(room *battleRoom, m *entity, slot int) {
	w.joinEncounter(room, m, slot, false)
}

func (w *World) joinEncounter(room *battleRoom, m *entity, slot int, departing bool) {
	w.cancelTrade(m)
	m.clearAction()
	if m.aiActor != nil {
		r := m.aiActor.resident
		if r == nil || !w.aiActors.adaptiveTraining {
			chooseAIActorBattlePet(m.pets, r != nil, &m.char)
		} else if !m.aiActor.inSceneryBattle && (r.script == nil || !r.script.battleChosen) && !w.selectResidentBrudePet(m, room.npc) {
			r.petChoiceRoom = room // choose for this battle's area, not the tile the resident joins from (#652)
			w.improveResidentBattlePet(m)
			r.petChoiceRoom = nil
		}
		if !room.pvp && room.npc == nil && room.onEnd == nil {
			w.restGuardianOffering(m)
		}
		if w.restKatanFish(m) {
			w.publishPets(m)
		}
		w.removeAIActorPet(m)
	}
	b := room.b
	if b.OnEquip == nil {
		b.OnEquip = func(f *battle.Fighter, c battle.Command) bool {
			return w.equipInBattle(room.member(f.Slot), f, c)
		}
	}
	if b.OnProfessionPractice == nil {
		b.OnProfessionPractice = func(f *battle.Fighter, practice battle.ProfessionPractice) {
			e := room.member(f.Slot)
			w.practiceProfessionPassive(e, f, practice)
			if practice == battle.PracticeProfessionWeapon && e != nil && e.char.Profession == professionFighter &&
				w.itemDef(e.inv[data.SlotArm]) != nil && w.itemDef(e.inv[data.SlotShield]) != nil {
				w.practiceProfessionPassive(e, f, battle.PracticeProfessionDualWeapon)
			}
		}
	}
	p := w.playerFighter(m, slot)
	b.Add(p)
	// The hunter can keep its pet resting for this escape without
	// changing its selected slot for the next (possibly target) fight.
	rest := false
	if departing && m.pets.Battle >= 0 && m.pets.Battle != m.pets.Ride {
		candidate := w.petAt(m, m.pets.Battle)
		rest = !w.residentLevelsPet(m, candidate) && !w.residentPetQualityAgainst(m, candidate, room.practiceArea).fits()
	}
	pet := -1
	if i := m.pets.Battle; !rest && i >= 0 && m.pets.Pets[i] != nil && m.pets.Pets[i].HP > 0 && m.pets.Pets[i].Egg == nil { // 宠物蛋不出战（#584）
		pet = i
		pf := w.petFighter(m, i, slot+5)
		b.Add(pf)
		if i == m.pets.Ride && p.Ride != nil {
			p.Ride.ShareHP(pf) // one pet in both roles has one HP (#623)
		}
	}
	m.fight = &fight{room: room, b: b, slot: slot, pet: pet}
	room.members = append(room.members, m)
}

// sendBattleStart 送 m 这场战斗的全部人（BATTLE_CharSendOne 的 B| 字串开头）。
func (w *World) sendBattleStart(m *entity, field, surprise, mode int) {
	b := m.fight.b
	msg := &proto.BattleStart{Field: field, MySlot: m.fight.slot, TurnTime: int(w.Rules.TurnTime / time.Millisecond), Surprise: surprise, Pvp: m.fight.room.pvp,
		Event: m.fight.room.npc != nil, // eventEnemyFlag：NPC 开的任务或道场战斗。
		Speed: w.battleSpeedPct(), BattleMode: mode}
	if t := m.assistTask; msg.Event && !msg.Pvp && t != nil && t.bridge != nil && t.bridge.token == "" && !t.bridge.won && t.bridge.guard == m.fight.room.npc {
		msg.AssistGuard = true
	}
	msg.Wild = !msg.Pvp && !msg.Event && m.fight.room.practiceArea != nil
	captureTemplate := 0
	if msg.Wild {
		msg.TimedExpGuard, msg.TimedWaterGuard = w.timedBattleItems(m)
		msg.AssistSwap = m.canRequestBattleSwap()
		msg.NoEscape = slices.Contains(w.Rules.NoEscapeFloors, m.floor)
		msg.StayEncounter = m.stay && !m.isFollower()
		msg.AssistEscape, msg.AssistTraining = w.playerAssistWildPolicy(m, m.fight.room.practiceArea)
		msg.AssistCapture, captureTemplate = m.assistTask.assistCaptureTarget(m.fight)
		msg.AssistTravel = m.assistTask.travelEncounter(m.fight.room.practiceArea, msg.AssistTraining)
		if msg.NoEscape || msg.AssistCapture != "" {
			msg.AssistEscape = false
		}
	}
	// Only the specific rock dialogue started by this task can opt an event
	// battle into automatic attacks. Ordinary event battles stay manual.
	if task := m.assistTask; msg.Event && !msg.Pvp && task != nil && task.state == "running" && task.mine != nil && task.mine.rock == m.fight.room.npc {
		msg.AssistTraining = true
	}
	if t := m.assistTask; msg.Event && !msg.Pvp && t != nil && t.state == "running" && t.meng != nil && t.meng.guard != nil && t.meng.guard == m.fight.room.npc {
		msg.AssistTraining = true
	}
	if t := m.assistTask; msg.Event && !msg.Pvp && t != nil && t.state == "running" && t.dream != nil && t.dream.guard != nil && t.dream.guard == m.fight.room.npc {
		msg.AssistTraining = true
	}
	msg.ProfessionSkills = w.professionBattleOptions(m)
	for _, f := range b.F {
		if f != nil && !f.Escaped && !f.Flown {
			info := w.fighterInfo(m.fight.room, f)
			if f.Enemy() {
				player := b.F[m.fight.slot]
				info.CaptureDenied = !w.offerCapture(m, player, f)
				if msg.AssistCapture != "" && f.Seed != nil {
					c := m.assistTask.capture
					if f.Seed.TempNo != captureTemplate || c != nil && (c.spot == doctorKatanSpot || c.spot.fishTarget() != nil) && !c.matchesLevel(f.Level) {
						info.CaptureDenied = true
					}
				}
			}
			msg.Fighters = append(msg.Fighters, info)
		}
	}
	m.client.Send(msg)
}

// fighterInfo 是一个战斗者在 B| 字串里的资料。
func (w *World) fighterInfo(room *battleRoom, f *battle.Fighter) proto.BattleFighter {
	bf := proto.BattleFighter{Slot: f.Slot, Name: f.Name, Sprite: f.Sprite,
		Level: f.Level, HP: f.HP, MaxHp: f.MaxHP, Mp: f.MP, MaxMp: f.MaxMP,
		Boundary: f.ProfessionBoundary(), Pet: f.Pet, Ranged: !f.NormalMelee()}
	if r := f.Ride; r != nil {
		// 落马后换回拿武器的形象（BATTLE_changeRideImage）
		bf.RideName, bf.RideLevel, bf.RideHp, bf.RideMaxHp = r.Name, r.Level, r.HP, r.MaxHP
		bf.RideState = &proto.BattleRideState{Slot: f.Slot, HP: r.HP, Fell: r.Fell}
		if o := room.member(f.Slot); o != nil {
			bf.FallSprite = w.weaponSprite(o)
		}
	}
	return bf
}

// battleField 是 BATTLE_getBattleFieldNo：脚下地块在 battlemap.txt 里对应的三个背景随机取一个。
func (w *World) battleField(e *entity) int {
	f := w.game.Floors[e.floor]
	if f == nil || !f.In(e.x, e.y) {
		return 0
	}
	m := w.game.Battle.BattleMap[int(f.Tiles[e.y*f.W+e.x])]
	return m[w.rnd.IntN(3)]
}

// workStats 是角色的工作值（CHAR_complianceParameter）：基本状态换算（点数是原版内部值 /100）再加上装备（ITEM_equipEffect）。
type workStats struct {
	battle.PhysicalEquipment
	Suit                                                        battle.EquipmentSuit
	Atk, Def, Quick, MaxHP, MaxMP, Charm, Luck, Avoid, Critical int
	Attr                                                        [4]int
	HitBonus, Parry, AttachPile, Sequence                       int
	EquippedMagic                                               battle.EquippedMagic
	Resist                                                      [6]int
}

func (w *World) stats(e *entity) workStats {
	c := e.char
	d := battle.Derive(float64(c.Vital*100), float64(c.Str*100), float64(rawToughness(&c)), float64(c.Dex*100))
	baseMP := 100
	if c.Profession == professionWizard {
		baseMP = 150
	}
	if c.ProfessionBaseMP > 0 {
		baseMP = c.ProfessionBaseMP
	}
	s := workStats{Atk: d.Atk, Def: d.Def, Quick: d.Quick, MaxHP: d.HP, MaxMP: baseMP, Charm: c.Charm, Luck: max(1, e.char.Luck),
		Attr: [4]int{c.Earth * 10, c.Water * 10, c.Fire * 10, c.Wind * 10}}
	if e.inv == nil {
		return s
	}
	offhandScale := 0
	if offhandWeapon(data.SlotShield, w.itemDef(e.inv[data.SlotShield])) {
		offhandScale = dualWeaponScale(e)
	}
	mods, attr, combat := w.equipMods(e.inv[:data.EquipSlots], [5]int{d.Atk, d.Def, d.Quick, d.HP, baseMP}, c.Profession, false, offhandScale)
	// ITEM_equipEffect：攻击力最少 0，防御力与敏捷最少 -100（会是负数，状态窗口照样显示负数）
	s.Atk = max(0, s.Atk+mods[data.ModAtk])
	s.Def = max(minDefQuick, s.Def+mods[data.ModDef])
	s.Quick = max(minDefQuick, s.Quick+mods[data.ModQuick])

	s.MaxHP = max(1, s.MaxHP+mods[data.ModHP])
	s.MaxMP = max(0, min(1000, s.MaxMP+mods[data.ModMP]))
	s.Luck = max(1, min(5, s.Luck+mods[data.ModLuck]))
	s.Charm = max(0, min(100, s.Charm+mods[data.ModCharm]))
	s.Avoid, s.Critical = mods[data.ModAvoid], mods[data.ModCritical]
	s.HitBonus, s.Parry, s.EquippedMagic = combat.hit, combat.parry, combat.magic
	s.PhysicalEquipment = combat.physical
	s.AttachPile, s.Sequence = combat.attachPile, combat.sequence
	for i, resist := range combat.resist {
		s.Resist[i] = max(-100, min(100, resist))
	}
	for i := range s.Attr {
		s.Attr[i] = max(0, min(100, s.Attr[i]+attr[i]))
	}
	e.equipmentSuit.apply(&s)
	return s
}

func (w *World) maxHPMP(e *entity) (int, int) {
	s := w.stats(e)
	return s.MaxHP, s.MaxMP
}

// playerFighter 把角色换算成战斗数值。
func (w *World) playerFighter(e *entity, slot int) *battle.Fighter {
	c := e.char
	s := w.stats(e)
	hp := c.HP
	if hp < 0 || hp > s.MaxHP {
		hp = s.MaxHP
	}
	f := &battle.Fighter{Slot: slot, Name: c.Name, Sprite: e.sprite, Level: c.Level, HP: hp, MaxHP: s.MaxHP,
		MP: min(c.MP, s.MaxMP), MaxMP: s.MaxMP, Atk: s.Atk, Def: s.Def, Quick: s.Quick, Charm: s.Charm,
		Base: [4]float64{float64(c.Vital * 100), float64(c.Str * 100), float64(rawToughness(&c)), float64(c.Dex * 100)},
		Attr: s.Attr, Luck: s.Luck, HitBonus: s.HitBonus, Parry: s.Parry, Sequence: s.Sequence, EquippedMagic: s.EquippedMagic,
		PhysicalEquipment: s.PhysicalEquipment, Suit: s.Suit,
		Player: true, Toxicated: e.toxicated, CharID: int(c.ID), Weapon: -1, DuelPoints: c.DP, PickAllPets: w.pickAllPets(e)}
	copy(f.Resist[battle.StPoison:battle.StConfusion+1], s.Resist[:])
	if wp := w.weapon(e); wp != nil {
		f.Weapon, f.AttackMin, f.AttackMax = wp.Type, wp.AttackMin, wp.AttackMax
	}
	w.applyProfessionPassives(e, f)
	f.Ride = w.mount(e)
	f.Pig, f.BaseSprite = e.char.Pig, w.weaponSprite(e) // 乌力化（item2.go）、变回自己用的形象
	if f.Pig > 0 {
		f.Ride = nil // 乌力不能骑宠
	}
	if e.magic == nil {
		e.magic = &battle.MagicSkill{}
	}
	f.Mag = e.magic
	return f
}

// armTurnTimer：玩家迟迟不下指令时按"无行动"结算。时限 = 客户端播放上一回合动画的时间 + 30 秒 + 余量。
func (w *World) armTurnTimer(room *battleRoom, events int) {
	if room.timer != nil {
		room.timer.Stop()
	}
	turn := room.turn
	d := w.Rules.TurnTime + time.Duration(events)*1500*time.Millisecond + 5*time.Second
	if room.professionChargeOnly() {
		d = min(d, time.Duration(events)*1500*time.Millisecond+time.Second)
	}
	room.timer = time.AfterFunc(d, func() {
		w.Do(func() {
			if room.turn != turn || len(room.members) == 0 {
				return
			}
			if w.now().Sub(room.started) > BattleTimeLimit {
				w.battleTimeout(room)
			}
			if len(room.members) > 0 {
				w.resolveTurn(room)
			}
		})
	})
}

func (r *battleRoom) professionChargeOnly() bool {
	charging := false
	for _, m := range r.members {
		ft := m.fight
		if ft.rescuePending {
			continue
		}
		f := r.b.F[ft.slot]
		if f.Alive() {
			if !f.ProfessionCharging() {
				return false
			}
			charging = true
		}
		if ft.pet >= 0 && r.b.F[ft.slot+5].Alive() {
			return false
		}
	}
	return charging
}

// BattleTimeLimit 是 BATTLE_TIME_LIMIT：一场战斗开打 60 分钟后，还没下指令的玩家被请出战斗。
const BattleTimeLimit = 60 * time.Minute

// battleTimeout 是 BATTLE_TimeOutCheck：时间到了还在等指令（BATTLE_CHARMODE_C_WAIT）的玩家离开战斗（BATTLE_Exit）、拆队，
// 说"时间到，结束战斗。"；他的人与宠物当作离场，其他人继续。
func (w *World) battleTimeout(room *battleRoom) {
	for _, m := range append([]*entity(nil), room.members...) {
		ft := m.fight
		if ft == nil || ft.rescuePending || ft.cmd != nil {
			continue
		}
		if ft.b.F[ft.slot].ProfessionCharging() {
			continue
		}
		w.sysMsg(m, "时间到，结束战斗。", colorYellow)
		room.removeMember(m)
		ft.b.F[ft.slot].Escaped = true
		if pf := ft.b.F[ft.slot+5]; pf != nil {
			pf.Escaped = true
		}
		w.endDepartingMember(m)
		room.b.ReleasePlayerSlots(ft.slot)
	}
	if len(room.members) == 0 {
		if room.timer != nil {
			room.timer.Stop()
		}
		w.endWatchers(room)
	}
}

// flownHome 是 BATTLE_UltimateExtra 里玩家被击飞的后续：传回记录点（CHAR_LASTTALKELDER）、拆队（CHAR_DischargePartyNoMsg）。
// 魅力与宠物忠诚度的惩罚在 afterTurn 里按事件扣。提示那一句是 H5 加的（原版只在 debug 时说）。
func (w *World) flownHome(e *entity) {
	w.leaveParty(e, false)
	h := w.elderPos(e)
	w.placeOnFloor(e, h.Floor, h.X, h.Y, e.dir)
	w.sysMsg(e, "你被击飞了，回到了记录点。", colorYellow)
	w.save(e)
}

// STW 1.13 #131-1432/1515. Offer the first eligible slot in each group
// to its owner only. A guard is a snapshot, never permission to skip checks.
func (w *World) timedBattleItems(e *entity) (exp, water string) {
	if e.aiActor != nil || e.inv == nil || e.fight == nil || e.fight.room.practiceArea == nil ||
		e.fight.room.pvp || e.fight.room.npc != nil {
		return "", ""
	}
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		it := e.inv[slot]
		if it == nil || it.QuestReward || it.Name != "" || it.Merged {
			continue
		}
		def := w.itemDef(it)
		if def == nil || def.Field == 2 || (e.char.Trans == 0 && e.char.Level < def.Level) {
			continue
		}
		switch def.UseFunc {
		case "ITEM_Addexp":
			if exp == "" && e.addExp.secs <= 0 && (strings.Contains(def.Name, "智慧之果") ||
				strings.Contains(def.Name, "聪明的豆子")) && argNum(def.Argument, "增", 0) > 0 && argNum(def.Argument, "分", 0) > 0 {
				exp = it.dropGuard()
			}
		case "ITEM_WaterWordStatus":
			// useWaterBreath removes the entire slot, and dropGuard omits pile.
			if water == "" && e.water == 0 && waterFloors[e.floor] && it.count() == 1 &&
				(def.Name == "鱼鳃草" || def.Name == "氧气草" || def.Name == "水肺草") && waterBreathMinutes(def) > 0 {
				water = it.dropGuard()
			}
		}
	}
	return
}

func (w *World) timedBattleItemValid(e *entity, slot, target int, guard string) bool {
	if guard == "" || slot < data.EquipSlots || slot >= data.ItemSlots || e.inv == nil ||
		e.inv[slot] == nil || target != e.fight.slot || e.inv[slot].dropGuard() != guard {
		return false
	}
	exp, water := w.timedBattleItems(e)
	return guard == exp || guard == water && e.inv[slot].count() == 1
}

// BattleCommand 收下玩家这回合的指令，人和宠物的指令都到了（或宠物不在场）就结算。kind 为 item 时 item 是道具栏的格位。
// 玩家倒下时只等宠物的指令（原客户端倒下后直接跳到宠物的指令选单）。
func (w *World) BattleCommand(charID int, kind string, target, item int) {
	w.CheckedBattleCommand(charID, proto.BattleCommand{Kind: kind, Target: target, Item: item})
}

// A human STW dose is bound to one visible stack across all three bag pages.
// Replacing it with an identical item or changing its count cancels the dose.
func (w *World) validBattleDose(e *entity, slot int, guard string) bool {
	if e.aiActor != nil || e.inv == nil || slot < data.EquipSlots || slot >= data.ItemSlots {
		return false
	}
	it := e.inv[slot]
	if it == nil || guard != fmt.Sprintf("%s:%s:%d", it.dropGuard(), necklaceID(it), it.count()) {
		return false
	}
	d := w.itemDef(it)
	if d == nil || data.EquipSlot(d.Type) >= 0 {
		return false
	}
	x := invItem(slot, it, d)
	switch x.BattleRecovery {
	case "revive":
		return true
	case "hp":
		return x.BattleRecoveryAmount == -1 || x.BattleRecoveryAmount > 0
	case "mp":
		return x.BattleRecoveryAmount > 0
	}
	return false
}

func (w *World) CheckedBattleCommand(charID int, msg proto.BattleCommand) {
	kind, target, item, timedGuard := msg.Kind, msg.Target, msg.Item, msg.TimedGuard
	w.Do(func() {
		e := w.players[charID]
		if e != nil && e.watch != nil { // 观战者只有"离开"
			if kind == "leave" {
				w.stopWatch(e, true)
				w.leaveParty(e, false)
				w.sysMsg(e, "战斗中止。", colorYellow)
			}
			return
		}
		if e == nil || e.fight == nil || e.fight.rescuePending || e.fight.cmd != nil || !e.fight.b.F[e.fight.slot].Alive() {
			return
		}
		if e.fight.b.F[e.fight.slot].ProfessionCharging() {
			if kind == string(battle.None) {
				w.tryResolve(e.fight.room)
			}
			return
		}
		c := battle.Command{Kind: battle.Kind(kind), Target: target}
		switch c.Kind {
		case battle.Escape:
			// battle_command.c _NOT_ESCAPE：NOTESCAPE 的楼层逃不掉，改成防御
			if slices.Contains(w.Rules.NoEscapeFloors, e.floor) {
				w.sysMsg(e, "大魔王使出定身法，定定定定定定把你定在战斗里。", colorYellow)
				c.Kind = battle.Guard
			}
		case battle.Attack, battle.Guard, battle.None:
		case battle.Capture:
			if task := e.assistTask; task != nil && task.state == "running" && task.capture != nil {
				if k := task.capture.spot.fishTarget(); k != nil {
					w.lockFishCapture(e, task.capture, *k, &c)
				} else if task.capture.spot == doctorKatanSpot && doctorKatanSpot.matchesBattle(e.fight) {
					w.lockDoctorCapture(e, &c, 46)
				}
			}

		case battle.Profession:
			c = w.prepareProfessionCommand(e, item, target)
		case battle.UseItem:
			if msg.DoseGuard != "" {
				if timedGuard != "" || !w.validBattleDose(e, item, msg.DoseGuard) {
					c = battle.Command{Kind: battle.None}
					break
				}
				c.DoseGuard = msg.DoseGuard
			}
			if timedGuard != "" {
				if !w.timedBattleItemValid(e, item, target, timedGuard) {
					c = battle.Command{Kind: battle.None}
					break
				}
				c.TimedGuard = timedGuard
			}
			// lssproto_B 的 "I|格位|目标"：目标要合道具的种类（ITEM_isTargetValid）；地图专用的道具由客户端挡（原版服务端不查）
			var def *data.ItemDef
			if item >= data.EquipSlots && item < data.ItemSlots && e.inv[item] != nil {
				def = w.game.Items[e.inv[item].ID]
			}
			if def != nil && data.EquipSlot(def.Type) >= 0 {
				if target != e.fight.slot || def.Field == 2 || (e.fight.b.PvP && item >= data.EquipSlots+15) {
					c = battle.Command{Kind: battle.None}
					break
				}
				c.ItemName, c.ItemSlot, c.EquipGuard = def.Name, item, e.inv[item].dropGuard()
				break
			}
			if def == nil || def.UseFunc == "" || def.Field == 2 || !itemTargetValid(def, target, e.fight.slot) {
				c = battle.Command{Kind: battle.None}
				break
			}
			c.ItemFunc, c.ItemArg, c.ItemName, c.ItemSlot, c.ItemID = def.UseFunc, def.Argument, def.Name, item, def.ID
			if def.MagicID >= 0 {
				c.ItemMagic = w.game.Battle.Magics[def.MagicID]
			}
			if def.UseFunc == "ITEM_useMagic" {
				// ITEM_useMagic_Battle → MAGIC_DirectUse(…, 0)：咒术是参数的编号，MP 照头上装备的 magicusemp（没戴东西就施不出来）
				c.ItemMagic, c.MP = w.game.Battle.Magics[data.Atoi(def.Argument)], 0
				if head := e.inv[data.SlotHead]; head == nil || w.game.Items[head.ID] == nil {
					c.ItemMagic = nil
				} else {
					c.MP = w.magicMP(e, c.ItemMagic, w.game.Items[head.ID].MagicMP)
				}
			}
		case battle.PetSwap:
			// A stale STW selection must never become a plain recall.
			if msg.SwapGuard != "" {
				if !e.validBattleSwap(item, msg.SwapGuard) {
					c = battle.Command{Kind: battle.None}
					break
				}
				c.SwapGuard = msg.SwapGuard
			} else if item != -1 && e.standbyBattlePet(item) == nil {
				// Only -1 is an explicit recall.
				c = battle.Command{Kind: battle.None}
				break
			}
			c.Target = -1
			e.fight.swapTo = -1
			if item >= 0 {
				e.fight.swapTo = item
				if e.pets.Pets[item].HP > 0 {
					c.Swap = w.petFighter(e, item, e.fight.slot+5)
				}
			}
		case battle.Magic:
			// lssproto_B 的 "J|装备位|目标"：装备着的道具上的咒术（MAGIC_GetArrayNo），目标要合咒术的种类（MAGIC_isTargetValid）
			m, mp := w.equipMagic(e, item)
			if m == nil || m.Field == 2 || !magicTargetValid(m, target, e.fight.slot) {
				c = battle.Command{Kind: battle.None}
				break
			}
			c.Magic, c.MP = m, mp
			if strings.Contains(m.Option, "SKILL") {
				c = w.attSkill(e, m, mp, target) // _ITEM_ATTSKILLMAGIC：装备的咒术其实是宠物技能
			}
		default:
			c = battle.Command{Kind: battle.None}
		}
		e.fight.cmd = &c
		if msg.StwCapture && kind == "capture" && c.Kind == battle.Capture && e.assistTask == nil && c.Target == target {
			e.fight.stwCatch = &c
		}
		w.observeHumanBattleCommand(e, string(c.Kind))
		w.tryResolve(e.fight.room)
	})
}

// BattlePetCommand 收下宠物这回合的指令：用第 skill 格的技能（lssproto_B 的 "W|技能|目标"），-1 为什么也不做。
// 只能用战斗中可用的技能（PETSKILL_FIELD_ALL / BATTLE）。
func (w *World) BattlePetCommand(charID, skill, target int) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil || e.fight == nil || e.fight.rescuePending || e.fight.petCmd != nil {
			return
		}
		ft := e.fight
		pf := ft.b.F[ft.slot+5]
		if ft.pet < 0 || !pf.Alive() {
			return
		}
		c := battle.Command{Kind: battle.None}
		if skill >= 0 && skill < len(pf.Skills) && pf.ForgottenSkillMask()&(1<<skill) == 0 {
			// GMSV char.c ('o' status) masks both skills named 浴血狂袭
			// above half HP. Check when accepting the order, before turn damage.
			if s := pf.Skills[skill]; s != nil && (s.Field == 0 || s.Field == 1) &&
				(s.Name != "浴血狂袭" || pf.HP <= pf.MaxHP/2) && (s.ID != 600 || !pf.WolfForm()) {
				c = battle.Command{Kind: battle.Attack, Target: target, Skill: s}
			}
		}
		ft.petCmd = &c
		w.tryResolve(ft.room)
	})
}

// tryResolve：这场战斗里每个玩家还在场上的人与宠物都下了指令就结算（BATTLE_ActionSelectCheck）。
func (w *World) tryResolve(room *battleRoom) {
	for _, m := range room.members {
		if !m.fight.rescuePending && m.aiActor != nil && m.aiActor.owner != nil && m.aiActor.tactic == "focus" {
			w.aiBattleCommands(m)
		}
	}
	for _, m := range room.members {
		ft := m.fight
		if ft.rescuePending {
			continue
		}
		if f := ft.b.F[ft.slot]; f.Alive() && !f.ProfessionCharging() && ft.cmd == nil {
			return
		}
		if pf := ft.b.F[ft.slot+5]; ft.pet >= 0 && pf.Alive() && ft.petCmd == nil {
			return
		}
	}
	w.resolveTurn(room)
}

func battleTurnEvents(ev []battle.Event) []proto.BattleEvent {
	messages := make([]proto.BattleEvent, 0, len(ev))
	var wakeAfterGroup []proto.BattleEvent
	for i, x := range ev {
		var equipment *proto.BattleEquipment
		if gear := x.Equipment; gear != nil {
			equipment = &proto.BattleEquipment{MaxMp: gear.MaxMP, FallSprite: gear.FallSprite, Ranged: gear.Ranged}
		}
		var recoil *proto.NeedleRecoil
		if back := x.Recoil; back != nil {
			recoil = &proto.NeedleRecoil{Damage: back.Damage, PetDamage: back.PetDamage, RideHp: back.RideHP,
				Status: back.Status, Fall: back.Fall, Dead: back.Dead, Fly: back.Fly}
		}
		var rideUpdates []proto.BattleRideState
		if len(x.RideUpdates) > 0 {
			rideUpdates = make([]proto.BattleRideState, len(x.RideUpdates))
			for i, update := range x.RideUpdates {
				rideUpdates[i] = proto.BattleRideState{Slot: update.Slot, HP: update.HP, Fell: update.Fell}
			}
		}
		messages = append(messages, proto.BattleEvent{Actor: x.Actor, Kind: string(x.Kind), Target: x.Target,
			Result: string(x.Result), Damage: x.Damage, HP: x.HP, Dead: x.Dead, OK: x.OK, Skill: x.Skill,
			Status: x.Status, Guardian: x.Guardian, Combo: x.Combo, Joint: x.Joint, ActorHp: x.ActorHP, MpDamage: x.MPDamage, Guarded: x.Guarded,
			PetDamage: x.PetDamage, RideHp: x.RideHP, Fall: x.Fall, Effect: x.Effect, ActorMp: x.ActorMP, Shoot: x.Shoot, Fly: x.Fly,
			Name: x.Name, Sprite: x.Sprite, Level: x.Level, MaxHp: x.MaxHP, Att: x.Att, Stat: x.Stat, StatVal: x.StatVal, Recoil: recoil, Equipment: equipment, RideUpdates: rideUpdates})
		if x.ActorWakeStatus != nil && x.ActorHP > 0 {
			wakeAfterGroup = append(wakeAfterGroup, proto.BattleEvent{Actor: x.Actor, Kind: string(battle.Cure),
				Target: -1, Guardian: -1, HP: x.ActorHP, Status: *x.ActorWakeStatus})
		}
		// Older H5 groups consecutive events from one actor while Combo is set;
		// the strikes of one multi-fighter combo play as one group as well.
		sameGroup := i+1 < len(ev) && (x.Combo && ev[i+1].Actor == x.Actor || x.Joint > 0 && ev[i+1].Joint == x.Joint)
		if len(wakeAfterGroup) > 0 && !sameGroup {
			messages = append(messages, wakeAfterGroup...)
			wakeAfterGroup = wakeAfterGroup[:0]
		}
	}
	return messages
}

func (w *World) resolveTurn(room *battleRoom) {
	if w.residentPace != nil && residentOnlyBattle(room) {
		w.residentPace.battleRounds++
	}
	cmds := map[int]battle.Command{}
	var waitingRescueSlots []int
	for _, m := range room.members {
		ft := m.fight
		if ft.rescuePending {
			waitingRescueSlots = append(waitingRescueSlots, ft.slot, ft.slot+5)
			continue
		}
		if w.aiActors != nil && w.aiActors.adaptiveTraining && m.aiActor != nil && m.aiActor.resident != nil {
			fighter := room.b.F[ft.slot]
			if fighter.Alive() && fighter.Status() == battle.StNone {
				ft.contribution.rounds++
			}
			for _, command := range []*battle.Command{ft.cmd, ft.petCmd} {
				if command != nil && (command.Kind == battle.Attack || command.Kind == battle.Magic || command.Kind == battle.Profession || command.Kind == battle.UseItem) {
					ft.contribution.attempts++
				}
			}
		}
		if ft.cmd != nil {
			cmds[ft.slot] = *ft.cmd
			if ft.cmd.SwapGuard != "" && !m.validBattleSwap(ft.swapTo, ft.cmd.SwapGuard) ||
				ft.cmd.DoseGuard != "" && !w.validBattleDose(m, ft.cmd.ItemSlot, ft.cmd.DoseGuard) {
				cmds[ft.slot] = battle.Command{Kind: battle.None}
			}
		}
		if ft.petCmd != nil {
			cmds[ft.slot+5] = *ft.petCmd
		}
	}
	ev := room.b.Resolve(cmds, waitingRescueSlots...)
	if genouRetryGuard(room.npc) != 0 && len(room.members) == 1 {
		ft := room.members[0].fight
		if ft != nil && ft.petCmd != nil && ft.petCmd.Skill != nil && ft.petCmd.Skill.ID == 541 {
			for _, x := range ev {
				if x.Actor == ft.slot+5 && x.Skill == ft.petCmd.Skill.Name {
					ft.genouUsedSkill = 541
					break
				}
			}
		}
	}
	room.lastEvents = len(ev)
	w.observeResidentTeamRound(room, ev)
	for _, m := range room.members {
		w.afterMemberTurn(m, ev)
	}
	room.turn++
	departures := room.rescueDepartures(waitingRescueSlots)
	msg := &proto.BattleTurn{Turn: room.turn, Events: battleTurnEvents(ev)}
	for _, m := range departures {
		for _, slot := range []int{m.fight.slot, m.fight.slot + 5} {
			if f := room.b.F[slot]; f != nil && !f.Escaped {
				msg.Events = append(msg.Events, proto.BattleEvent{Actor: slot, Kind: string(battle.Leave), Target: -1, Guardian: -1})
			}
		}
	}
	for _, m := range room.members {
		if !m.fight.rescuePending {
			slot := m.fight.slot
			if f := room.b.F[slot]; f != nil && (m.fight.pet >= 0 ||
				m.char.Profession > 0 && m.char.ProfessionSkills != "") {
				personal := *msg
				personal.Self = &proto.BattleSelfState{Mp: f.MP, ProfessionCharging: f.ProfessionCharging(),
					PetForgotten: int(room.b.F[slot+5].ForgottenSkillMask())}
				m.client.Send(&personal)
			} else {
				m.client.Send(msg)
			}
		}
	}
	w.sendWatchers(room, msg)
	for _, m := range departures {
		slot := m.fight.slot
		room.removeMember(m)
		w.endDepartingMember(m)
		room.b.ReleasePlayerSlots(slot)
	}
	w.activateBattleRescues(room)
	if room.pvp {
		w.duelDeaths(room) // BATTLE_AddDuelPoint
	}
	if over, win := room.b.Over(); over {
		w.endBattle(room, win)
		return
	}
	// 逃走的人马上离开战斗（BATTLE_Exit），其他人继续打；被击飞的人也离开（BATTLE_UltimateExtra），传回记录点
	for _, m := range append([]*entity(nil), room.members...) {
		p := room.b.F[m.fight.slot]
		if !p.Escaped && !p.Flown {
			continue
		}
		if room.pvp && p.Escaped {
			w.duelEscape(room, m)
		}
		slot := m.fight.slot
		room.removeMember(m)
		w.endDepartingMember(m)
		room.b.ReleasePlayerSlots(slot)
		if p.Flown {
			w.flownHome(m)
		}
	}
	if len(room.members) == 0 {
		if room.timer != nil {
			room.timer.Stop()
		}
		w.endWatchers(room) // 全跑光了：观战的人也回地图
		return
	}
	w.armTurnTimer(room, len(ev))
}

// removeMember 把 m 从这场战斗的玩家里拿掉（它的 fight 不动）。
func (r *battleRoom) removeMember(m *entity) {
	for i, x := range r.members {
		if x == m {
			r.members = append(r.members[:i:i], r.members[i+1:]...)
			return
		}
	}
}

// These actions share field validation and inventory updates. A refusal
// leaves the item intact, so the generic deduction must not run afterwards.
func (w *World) useBattleBuff(e *entity, slot int, def *data.ItemDef, target int) (handled, used bool) {
	switch def.UseFunc {
	case "ITEM_timeticket":
		return true, w.useTimeTicket(e, slot, def.Argument, false)
	case "ITEM_WaterWordStatus":
		return true, w.useWaterBreath(e, slot, def)
	case "ITEM_Addexp":
		var pet *Pet
		if target != e.fight.slot {
			pet = w.petAt(e, e.fight.pet)
			if target != e.fight.slot+5 || pet == nil {
				return true, false
			}
		}
		return true, w.useAddExp(e, slot, def, pet)
	}
	return false, false
}

// afterMemberTurn 是一回合结算后 m 自己的部分：宠物栏、装备磨损、道具消耗。
func (w *World) afterMemberTurn(e *entity, ev []battle.Event) {
	ft := e.fight
	w.afterTurn(e, ev)
	if ft.itemsDirty {
		ft.itemsDirty = false
		f, stats := ft.b.F[ft.slot], w.stats(e)
		f.HitBonus, f.Parry, f.Sequence, f.EquippedMagic = stats.HitBonus, stats.Parry, stats.Sequence, stats.EquippedMagic
		copy(f.Resist[battle.StPoison:battle.StConfusion+1], stats.Resist[:])
		if f.ProfessionWeaponBonus > 0 && w.weapon(e) == nil {
			f.FixAtk, f.ProfessionWeaponBonus = stats.Atk, 0
		}
		e.char.Items = e.inv.String()
		w.sendInventory(e)
		if ft.equipped {
			ft.equipped = false
			status := w.statusOf(e)
			status.HP, status.Mp = f.HP, f.MP
			e.client.Send(status)
			w.sendPets(e)
			w.saveProgress(e)
		}
	}
	if ft.petsDirty {
		ft.petsDirty = false
		if ft.pet >= 0 {
			if f, p := ft.b.F[ft.slot+5], e.pets.Pets[ft.pet]; f != nil && p != nil {
				stats, _ := w.petDerive(p)
				f.Parry, f.Sequence = stats.Parry, stats.Sequence
				copy(f.Resist[battle.StPoison:battle.StConfusion+1], stats.Resist[:])
			}
		}
		e.char.Pets = e.pets.String()
		w.sendPets(e)
	}
	// 道具在实际用出去时才消耗（行动前倒下就没用掉；没有效果的道具大多也照样用掉，见 battle/item.go）
	if ft.cmd != nil && ft.cmd.Kind == battle.UseItem {
		for i, x := range ev {
			if x.Actor == ft.slot && x.Kind == battle.UseItem && ft.cmd.ItemFunc == "ITEM_petFollow" {
				it := e.inv[ft.cmd.ItemSlot]
				if it != nil && it.ID == ft.cmd.ItemID && ft.cmd.Target == ft.slot+5 && ft.pet >= 0 {
					w.usePetFollow(e, w.game.Items[it.ID], ft.pet)
				}
				break
			}
			if x.Actor == ft.slot && x.Kind == battle.UseItem && ft.cmd.ItemFunc == "ITEM_HeroToken" {
				it := e.inv[ft.cmd.ItemSlot]
				if x.Target == ft.slot && (it == nil || it.ID != heroTokenID || !w.useAngelMissionToken(e, it)) {
					ev[i].Target, ev[i].Effect, ev[i].Result = -1, 0, ""
				}
				break
			}
			if x.Actor == ft.slot && x.Consume {
				it := e.inv[ft.cmd.ItemSlot]
				if ft.cmd.TimedGuard != "" && !w.timedBattleItemValid(e, ft.cmd.ItemSlot, x.Target, ft.cmd.TimedGuard) {
					ev[i].Target, ev[i].Effect, ev[i].Result, ev[i].Consume = -1, 0, "", false
					ev[i].HP, ev[i].Status = x.ActorHP, ft.b.F[ft.slot].Status()
					break
				}
				if ft.cmd.ItemFunc == "ITEM_useEffectTohelos" {
					// Recheck the actual slot when resolving the turn before removing an entire pile.
					if it == nil || it.ID != ft.cmd.ItemID || x.Target != ft.slot || !w.useTohelos(e, ft.cmd.ItemSlot, w.game.Items[it.ID]) {
						ev[i].Target, ev[i].Effect, ev[i].Result, ev[i].Consume = -1, 0, "", false
						ev[i].HP, ev[i].Status = x.ActorHP, ft.b.F[ft.slot].Status()
					}
					break
				}
				if it != nil {
					def := w.game.Items[it.ID]
					if def != nil {
						handled, used := w.useBattleBuff(e, ft.cmd.ItemSlot, def, x.Target)
						if handled {
							if !used {
								// Match battle.useItem's no-effect event before broadcasting the round.
								ev[i].Target, ev[i].Effect, ev[i].Result, ev[i].Consume = -1, 0, "", false
								ev[i].HP, ev[i].Status = x.ActorHP, ft.b.F[ft.slot].Status()
							}
							break
						}
					}
					if def != nil && def.UseFunc == "ITEM_useMagic" && def.Uses-it.Used > 0 {
						it.Used++ // 有次数（damagebreak）的施法道具先扣次数
					} else {
						count := 1
						if x.ConsumeAll {
							count = it.count()
						}
						if def != nil && def.UseFunc == "ITEM_ChikulaStone" {
							w.activateChikulaStone(e, def.Argument)
						}
						w.recordResidentTrainingSupply(e, def, count, ft.room.practiceArea)
						if it.Pile = it.count() - 1; it.Pile <= 0 || x.ConsumeAll {
							e.inv[ft.cmd.ItemSlot] = nil
						}
						w.observeHumanSupplyUsed(e, def, count)
					}
					e.char.Items = e.inv.String()
					w.sendInventory(e)
				}
				break
			}
		}
	}
	ft.cmd, ft.petCmd, ft.stwCatch = nil, nil, nil
}

// An individual departure has no room completion callback.
func (w *World) endDepartingMember(e *entity) {
	ft := e.fight
	flown := ft.b.F[ft.slot].Flown
	w.endMember(e, -1)
	if !flown {
		w.finishHeroWarp(ft.heroWarp)
	}
}

// endBattle 结算这场战斗的每个玩家，最后以首个有效席位的结果调用 onEnd。
func (w *World) endBattle(room *battleRoom, win int) {
	if room.timer != nil {
		room.timer.Stop()
	}
	result := ""
	var warps []*heroTokenWarp
	members := append([]*entity(nil), room.members...)
	// BATTLE_Exit precedes the NPCEnemy win callback even when the
	// last enemy falls on the same turn. Keep individual settlement intact.
	npcEnemy := room.npc != nil && room.npc.npc != nil && room.npc.npc.Function == "NPCEnemy"
	seats := members[:0]
	for _, m := range members {
		f := m.fight.b.F[m.fight.slot]
		flown := f.Flown
		eligible := !npcEnemy || !flown && !f.Escaped
		if !flown && m.fight.heroWarp != nil {
			warps = append(warps, m.fight.heroWarp)
		}
		r := w.endMember(m, win)
		if eligible {
			if len(seats) == 0 {
				result = r
			}
			seats = append(seats, m)
		}
		if flown { // 整场一起结束时被击飞的人也要传回记录点（BATTLE_UltimateExtra）
			w.flownHome(m)
		}
	}
	room.members = nil
	w.endWatchers(room)
	if room.onEnd != nil && result != "" {
		room.onEnd(result, seats)
	}
	for _, dest := range warps {
		w.finishHeroWarp(dest)
	}
}

// endMember 结算一个玩家：赢了按打倒的敌人给经验（battle.c 的经验分配 + CHAR_LevelUpCheck），倒下的人 HP 回到 1。回传结果。
func (w *World) endMember(e *entity, win int) string {
	ft := e.fight
	e.fight = nil
	p := ft.b.F[ft.slot]
	res := &proto.BattleEnd{Result: "lose"}
	switch {
	case p.Escaped:
		res.Result = "escape"
	case win == ft.slot/battle.SideOffset:
		res.Result = "win"
	}
	w.noteDreamGuardOutcome(e, ft, res.Result)
	w.noteHeroGuardOutcome(e, ft, res.Result)
	w.noteGenouGuardOutcome(e, ft, res.Result)
	w.noteResidentGuardFight(e, ft, res.Result)
	w.noteBridgeLoss(e, ft, res.Result)
	if t := e.assistTask; t != nil && t.bridge != nil {
		if t.bridge.token == "" && t.bridge.guard == ft.room.npc && res.Result == "win" && p.HP > 0 {
			t.bridge.won = true
		} else {
			e.cancelBridgeOffer()
		}
	}
	if t := e.assistTask; t != nil && t.dream != nil && t.dream.guard != nil && t.dream.guard == ft.room.npc {
		t.dream.guard = nil
		t.dream.passed = res.Result == "win"
	}
	if t := e.assistTask; t != nil && t.meng != nil && t.meng.guard != nil && t.meng.guard == ft.room.npc {
		t.meng.guard = nil
		if res.Result == "win" {
			t.meng.advance()
		}
	}
	if task := e.assistTask; task != nil && task.mine != nil && task.mine.rock != nil {
		defer func() { task.mine.rock = nil }()
	}
	// Settle a campaign encounter into its report before recovery can
	// pause the task or release a resident's shared assist.
	campaign := e.trainingBattle(ft)
	if campaign == nil && (res.Result == "lose" || res.Result == "escape" && ft.room.npc != nil) {
		// Only victory promises a landing beyond the bandits. The ordinary
		// pause below still requires a resume before another challenge.
		if task := e.assistTask; task != nil && task.jan != nil && ft.room.npc != nil {
			task.jan.challenged = false
		}
		if task := e.assistTask; task != nil && task.mine != nil && ft.room.npc != nil {
			task.mine.challenged = false
		}
		if task := e.assistTask; task != nil && task.sadonBattle && ft.room.npc != nil {
			task.sadonBattle = false
		}
		if task := e.assistTask; task != nil && task.rex == rexDuel && ft.room.npc != nil {
			task.rexChallenged = false
		}
		reason := assistReasonAction
		if res.Result == "lose" {
			reason = assistReasonBattleLost
		}
		detail := "任务战斗未完成，请整备后继续"
		if task := e.assistTask; task != nil && task.training != nil && task.training.destination.campaign {
			detail = "本场不属于当前练级点的野战，请手动整备并回到练级路线后继续"
		}
		w.pausePlayerAssistTaskFor(e, reason, detail)
	}
	w.recordPlayerAssistTrainingBattle(e, ft, res.Result)
	if e.activeSTWTrial() != nil {
		w.checkSTWTrial(e)
		if ft.room.pvp || ft.room.npc != nil || ft.b.DuelPointBattle || res.Result != "win" {
			w.cancelSTWTrial(e, "非野外胜利")
		}
	}
	if task := e.assistTask; task != nil && task.capture != nil && task.capture.caught {
		w.finishPlayerAssistTask(e, "done", "通过原生捕获收下 "+task.capture.targetName())
	}
	pvp := ft.room.pvp
	if !pvp && ft.room.npc == nil && !ft.b.DuelPointBattle && e.aiActor != nil && e.aiActor.resident != nil {
		if run := e.aiActor.resident.script; run != nil && res.Result != "lose" {
			if res.Result == "win" || !run.isPatrolEncounter(ft.room.practiceArea) {
				run.battlesCompleted++
			}
		}
	}
	c := &e.char
	goldBefore := c.Gold
	if win >= 0 && !pvp && !ft.b.DuelPointBattle && p.Alive() && w.Rules.BattleGold > 0 {
		var hunt *residentWorkBlock
		if ft.room.npc == nil && e.floor == fishingOutskirts && e.aiActor != nil && e.aiActor.resident != nil {
			r := e.aiActor.resident
			if ft.residentHunt != nil && r.gateFare == ft.residentHunt && r.script == nil && !r.returning && e.party == nil {
				hunt = w.residentFareBlock(e)
			}
		}
		c.Gold = min(maxGold(c.Trans), c.Gold+w.Rules.BattleGold)
		w.noteHuntFunding(e, hunt, goldBefore, true)
	}
	goldAfterReward := c.Gold
	levelBeforeFight := c.Level
	c.HP, c.MP = p.HP, p.MP
	c.Items = e.inv.String() // 战斗中的耐久磨损
	if p.HP <= 0 {
		c.HP = 1 // 原版：战斗结束时倒下的角色复活为 HP 1
	}
	res.Pets = []proto.PetResult{}
	rawExp := 0 // the award before expRate and timed boosts, for resident yield checks
	// BATTLE_GetExpGold skips a player still down at settlement, including their pets.
	if p.HP > 0 && !pvp && !ft.b.DuelPointBattle && (res.Result == "win" || win >= 0 && ft.b.ShareExp) {
		charExp, petExp, rideExp := w.battleExp(e, ft)
		res.Exp = w.battleExperience(e, charExp, c.Level, MaxLevel, expCharacter)
		if res.Exp > 0 {
			rawExp = charExp
		}
		res.LevelUp = w.gainExp(e, res.Exp)
		if res.Exp > 0 && e.aiActor != nil && e.aiActor.resident != nil {
			r := e.aiActor.resident
			r.lastXPAt, r.lastBattleXP = w.now(), res.Exp
			if res.Result == "win" {
				w.recordResidentSupportPractice(e, ft.room, res.Exp)
				w.settleHumanRecruitmentPractice(e, ft.room, res.Exp)
				w.noteSparringPractice(e, res.Exp)
			}
		}
		if res.Result == "win" {
			res.Items = w.giveDrops(e, p.Loot, ft.room.practiceArea)
		}
		res.Pets = w.battlePetResults(e, ft, petExp, rideExp)
	}
	if campaign != nil && e.assistTask == campaign {
		w.noteTrainingResult(e, campaign.training, ft, res, goldAfterReward-goldBefore)
		if res.Result == "lose" {
			w.handleTrainingDefeat(e, campaign, ft)
		}
	}
	if c.Gold != goldBefore && len(res.Items) == 0 {
		w.sendInventory(e)
	}
	w.settleRide(e, ft)
	w.restKatanFish(e)
	if p.HP <= 0 && !pvp && !ft.b.NoRisk && !p.Flown { // 被击飞的走 UltimateExtra 那一套（afterTurn），不再算普通倒下
		// BATTLE_NormalDeadExtra（只有 P_vs_E）：玩家倒下魅力 CH_FIX_PLAYERDEAD（10 级以下减半）
		div := 1
		if c.Level <= 10 {
			div = 2
		}
		c.Charm = max(0, min(100, c.Charm+battle.CHFixPlayerDead/div))
	}
	w.settlePet(e, ft)
	if e.aiActor != nil && e.aiActor.resident != nil && w.aiActors != nil && w.aiActors.adaptiveTraining {
		w.settleResidentTeam(e, ft, res.Result == "win")
		if npc := ft.room.npc; npc != nil && ft.room.onEnd != nil {
			outcome := map[string]string{"win": "获胜", "lose": "失败", "escape": "撤退"}[res.Result]
			w.recordAIProfile(e.aiActor, "挑战战报", fmt.Sprintf("%s · %s · 用时 %.0f 秒 · 实际伤害 %d，支援 %d 次",
				npc.name, outcome, w.now().Sub(ft.room.started).Seconds(), ft.contribution.damage, ft.contribution.support))
		}
	}
	if e.aiActor != nil && e.aiActor.resident != nil && e.aiActor.owner == nil && !pvp {
		r := e.aiActor.resident
		dead := p.HP <= 0 || p.Flown
		loss := residentTrainingScore{}
		loss.battle(0, 0, 0, res.Result, dead)
		pet := ft.b.F[ft.slot+5]
		battlePetDown := ft.pet >= 0 && pet != nil && (pet.HP <= 0 || pet.Flown)
		mountDown := p.Ride != nil && p.Ride.Fell
		if t := e.soloTraining(); t != nil && t.destination.petPair && (mountDown || battlePetDown) && ft.room.npc == nil && ft.room.onEnd == nil && ft.room.practiceArea != nil && ft.room.practiceArea.Index == t.area {
			t.pairDown, t.clinic = true, true
		}
		if battlePetDown {
			loss.PetDowns++
		}
		if mountDown {
			loss.PetDowns++
		}
		if w.aiActors.adaptiveTraining {
			w.chargeResidentBattleLoss(e, loss)
			if r.campTrial != nil {
				w.noteCampTrial(e, ft, res.Pets, res.Result == "win" && !dead && loss.PetDowns == 0)
			}
			if loss.PetDowns > 0 && w.RecordAIHistory {
				switch {
				case battlePetDown && mountDown:
					w.recordAIProfile(e.aiActor, "宠物战况", fmt.Sprintf("%s与骑宠%s均倒下", pet.Name, p.Ride.Name))
				case battlePetDown:
					w.recordAIProfile(e.aiActor, "宠物战况", fmt.Sprintf("出战宠%s倒下", pet.Name))
				case mountDown:
					w.recordAIProfile(e.aiActor, "宠物战况", fmt.Sprintf("骑宠%s倒下", p.Ride.Name))
				}
			}
			if battlePetDown && ft.room.npc == nil {
				area := ft.room.practiceArea
				if area == nil {
					area = w.game.Battle.AreaAt(e.floor, e.x, e.y)
				}
				w.noteResidentPetDown(e, area)
			}
			if dead && ft.room.npc == nil {
				area := ft.room.practiceArea
				if area == nil {
					area = w.game.Battle.AreaAt(e.floor, e.x, e.y)
				}
				w.noteResidentCharacterDown(e, area)
			}
			if dead || res.Result == "lose" {
				w.markResidentTrainingDanger(e, ft.room.practiceArea, len(ft.room.members), ft.initialTrainingLoadout)
			} else if ft.withdrawalLoadout != nil && res.Result == "escape" {
				w.markResidentTrainingRisk(e, ft.room.practiceArea, 1, ft.withdrawalLoadout, residentTrainingWithdrawal)
			} else if res.Result == "win" && loss.PetDowns > 0 && len(ft.room.members) == 1 {
				w.observeResidentTrainingPetLoss(e, ft.room.practiceArea, ft.initialTrainingLoadout)
			}
		}
		if !r.training.start.IsZero() {
			r.training.exp += res.Exp
			if area := ft.room.practiceArea; area != nil && area.Index == r.training.area && area.Floor == e.floor {
				if active := r.decision.active; active != nil && ft.room.npc == nil && (dead || res.Result == "lose") {
					active.experience.observeDefeat(area.Index, ft.room.started, w.now())
				}
				r.training.spotXP += res.Exp
				r.training.forumYield.add(rawExp, res.Exp, w.game.Battle.NextLevelExp(levelBeforeFight))
			}
			r.training.outcome.battle(res.Exp, w.game.Battle.NextLevelExp(levelBeforeFight), res.LevelUp, res.Result, dead)
			r.training.outcome.PetDowns += loss.PetDowns
			for _, pet := range res.Pets {
				r.training.outcome.PetLevels += pet.LevelUp
			}
			if res.Result == "lose" || dead {
				r.training.losses++
			}
		} else if w.aiActors.adaptiveTraining && !pvp {
			w.creditResidentUnmeasuredBattle(e, res, rawExp, levelBeforeFight)
		}
		if r.training.start.IsZero() {
			w.noteResidentBBSFieldBattle(e, ft.room, res, rawExp, levelBeforeFight, dead, loss.PetDowns)
		}
		if w.aiActors.adaptiveTraining {
			w.observeResidentOneXP(e, ft.room.practiceArea, rawExp, res.Result)
			if trial, area := r.training.abuTrial, ft.room.practiceArea; trial != nil && !trial.onWayHome &&
				r.training.gateTransport.floor == 0 && area != nil && !pvp && ft.room.npc == nil &&
				area.Floor == residentAbuTrialFloor && area.Index == residentAbuTrialArea {
				trial.battles++
				trial.experience += res.Exp
				trial.unsafe = trial.unsafe || dead || res.Result != "win" || loss.PetDowns > 0
				for _, pet := range res.Pets {
					if pet.Slot == ft.pet {
						trial.petExperience += pet.Exp
					}
				}
			}
		}
		if trial, area := r.training.fordePractice, ft.room.practiceArea; trial != nil && !trial.walkingBack &&
			ft.room.npc == nil && area != nil && area.Floor == trial.door.exitFloor && area.Index == trial.encounter {
			trial.battles++
			trial.xp += res.Exp
			trial.unsafe = dead || res.Result != "win" || loss.PetDowns > 0
			for _, pet := range res.Pets {
				if pet.Slot == ft.pet {
					trial.petXP += pet.Exp
				}
			}
		}
		if area := ft.room.practiceArea; e.aiActor.goal == residentAbuPetPracticeGoal && area != nil &&
			(area.Index == 72 || area.Index == 78) {
			for _, pet := range res.Pets {
				if pet.Slot == ft.pet && pet.LevelUp > 0 {
					if res.Result == "win" && pet.Exp > 0 {
						w.noteLedgerTrainingPet(e, pet.Slot, area.Index)
					}
					w.recordAIProfile(e.aiActor, "战宠补练", fmt.Sprintf("%s获得 %d 经验，升到 Lv.%d", pet.Name, pet.Exp, pet.Level))
					if route := residentNativeRouteByID(r.abuPracticeRoute); route != nil && r.abuPracticeTarget > 0 &&
						w.now().Before(r.abuPracticeRouteUntil) && w.residentBattlePetAvailable(e, pet.Slot) &&
						r.abuPracticePet == e.pets.Pets[pet.Slot] && w.residentRoutePetQualified(e, route, r.abuPracticePet) {
						r.abuPracticeTarget, r.abuPracticePet = 0, nil
						r.abuPracticeRouteUntil = w.now().Add(25 * time.Minute)
						r.intent, r.nextIntent = residentIntent{}, time.Time{}
						r.returning = true
						w.recordAIProfile(e.aiActor, "战宠补练", fmt.Sprintf("%s已达到「%s」的战宠要求，回村准备出发", pet.Name, route.Title))
					}
				}
			}
		}
		if res.Exp > 0 {
			r.lastProgress = w.now()
			if r.progress.Result == nil {
				r.progress.Experience += res.Exp
			}
		}
		if npc := ft.room.npc; npc != nil && ft.room.onEnd != nil && res.Result == "win" && p.HP > 0 && !p.Flown {
			key := fmt.Sprintf("challenge:%d:%d:%d:%s", npc.floor, npc.x, npc.y, npc.name)
			if w.awardResidentMilestone(e, key, 20) {
				w.recordAIProfile(e.aiActor, "挑战", "首次击败 "+npc.name+" · +20 分")
			}
		}
		if res.Result == "win" && p.HP > 0 {
			r.defeats = 0
			if ft.room.npc == nil && r.script == nil && w.fixedResidentLeveling(e) && w.freeBagSlots(e) < 3 {
				w.dropResidentTrainingMeat(e)
			}
		} else if res.Result == "lose" || p.HP <= 0 {
			r.defeats++
			if r.defeats == 2 {
				r.returning = true
				r.review = "连续战败两场，已按规则回村"
			}
		}
	}
	c.Magic = magicString(e.magic)
	if p.Pig > 0 && c.Pig != p.Pig { // 战斗中变成乌力（PETSKILL_BecomePig）：出来还是乌力，变身取消
		c.Pig, e.metamo = p.Pig, nil
		w.updateSprite(e)
	}
	res.Level = c.Level
	res.Seq = w.holdBattleScreen(e, ft.room)
	e.client.Send(res)
	if ft.b.DuelPointBattle && !p.Escaped && (win >= 0 || p.Flown) {
		w.sendDuelPoints(e, p.DuelDelta)
	}
	if pvp {
		w.duelResult(e, ft)
		if p.HP <= 0 || p.Escaped {
			w.warLose(e) // 家族对战：出局（CheckLeavePK 送出场）
		}
	}
	w.sendStatus(e)
	w.broadcastMark(e) // CHAR_sendBattleEffect(OFF)
	if !p.Flown {
		w.syncAIActorPet(e)
	}
	if p.Escaped {
		w.leaveParty(e, false) // 逃走：CHAR_DischargePartyNoMsg（队长逃走就解散）
	}
	// Rest the designated fish before the settlement save, even if the
	// player disconnects while looking at the results.
	if task := e.assistTask; task != nil && task.fishPractice != nil && task.fishPractice.pet.Level >= 25 && w.petAt(e, ft.pet) == task.fishPractice.pet {
		w.finishFishPractice(e, task.fishPractice)
	}
	if ft.pet >= 0 || p.Ride != nil || len(res.Pets) > 0 {
		e.char.Pets = e.pets.String()
		w.sendPets(e)
	}
	// History records the delta since the last save. Label only an isolated
	// credit and keep the label local even when saving is deferred.
	if p := e.aiActor; p != nil && p.resident != nil && goldAfterReward > goldBefore &&
		p.char.Gold == goldBefore && c.Gold == goldAfterReward {
		e.noteResidentGold("战斗奖励")
		w.saveProgress(e)
		e.residentGoldReason = ""
	} else {
		w.saveProgress(e)
	}
	if e.floor == ticketFloor && e.ticketEnd > 0 && e.ticketEnd < w.now().Unix() {
		w.checkTimeTicket(e)
	}
	return res.Result
}

// battleExp returns the raw encounter awards before the owner's equipment or timed bonus.
func (w *World) battleExp(e *entity, ft *fight) (char, pet, ride int) {
	f := ft.b.F[ft.slot]
	var rp *Pet
	// A living rider settles the mount's accrued experience after a fall.
	if f.Ride != nil && e.pets.Ride >= 0 && (!f.Ride.Fell || f.HP > 0) {
		rp = e.pets.Pets[e.pets.Ride]
	}
	char = f.SharedExp
	if pf := ft.b.F[ft.slot+5]; ft.pet >= 0 && pf.Alive() {
		pet = pf.SharedExp
	}
	if rp != nil {
		ride = f.Ride.SharedExp
	}
	if ft.b.ShareExp {
		return char, pet, ride
	}
	for _, x := range ft.b.F {
		if x.ExperienceFromLastHit(ft.slot) {
			char += battle.KillExp(x.Exp, e.char.Level, x.Level)
			if rp != nil && x.KilledRide {
				ride += int(float64(battle.KillExp(x.Exp, rp.Level, x.Level)) * 0.6)
			}
		}
	}
	return char, pet + w.petKillExp(ft), ride
}

// gainExp 加经验并检查升级，返回升了几级（CHAR_LevelUpCheck）：

// 每升一级 +3 点、魅力 +2（上限 100）、DP +（新等级 × 10）。
// gainExp 是 CHAR_LevelUpCheck + CHAR_HandleExp（_NEWOPEN_MAXEXP）：经验按级累计，够了就扣掉这一级所需、升一级，
// 扣完还有剩的话送 所需经验/20000 的声望（原版的 if( Myexp > 0 ) CHAR_earnFame）。回传升了几级。
func (w *World) gainExp(e *entity, exp int) int {
	c := &e.char
	c.Exp = min(c.Exp+exp, maxPendingExperience)
	ups, fame := 0, 0
	for c.Level < MaxLevel {
		next := w.game.Battle.NextLevelExp(c.Level)
		if next < 0 || c.Exp < next {
			break
		}
		c.Exp -= next
		if c.Exp > 0 {
			fame += next / 20000
		}
		c.DP += (c.Level + 1) * 10
		c.Level++
		ups++
		c.Points += w.Rules.LevelUpPoints
		if e.aiActor != nil && e.aiActor.resident != nil {
			w.distributeResidentPoints(e, w.Rules.LevelUpPoints, c.Level)
		} else if task := e.assistTask; task != nil && task.state == "running" && task.training != nil {
			if g := task.training.destination.goals; g != nil && g.weights != [4]int{} && c.Level <= g.target[0] {
				g.pending += w.Rules.LevelUpPoints
			}
		}
	}
	c.Charm = min(100, c.Charm+ups*CharmPerLevel)
	if fame > 0 {
		w.earnFame(e, fame)
	}
	if ups > 0 {
		w.broadcastPlayerLevel(e)
	}
	if e.aiActor != nil && e.aiActor.resident != nil && e.aiActor.resident.script != nil {
		run := e.aiActor.resident.script
		run.earnedXP += exp
		run.earnedLevels += ups
	}
	return ups
}

// StatUp 分配一点升级点数（原版 lssproto_SKUP：0 体力、1 腕力、2 耐力、3 敏捷）。
func (w *World) StatUp(charID, stat int) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil || e.fight != nil || e.char.Points <= 0 || stat < 0 || stat > 3 {
			return
		}
		if !spendStatPoint(e, stat) {
			w.sysMsg(e, "这个能力已达职业上限。", colorYellow)
			return
		}
		w.sendStatus(e)
		w.saveProgress(e)
		if e.char.Points == 0 {
			w.selectAngel(e)
		}
	})
}

// giveDrops puts the player's assigned battle loot into their inventory.
func (w *World) giveDrops(e *entity, got []int, area *data.EncountArea) []string {
	names := []string{}
	changed := false
	reserved := w.heroMiningLootReservation(e, area)
	// An NPC battle has no practice area. Reserve the five ore slots
	// only during settlement of the rock initiated by this task.
	if task := e.assistTask; area == nil && task != nil && task.state == "running" && task.mine != nil && task.mine.rock != nil {
		reserved = w.heroMiningOreNeeded(e)
	}
	// Keep enough space across encounters for the outstanding materials.
	// Only ordinary meat yields to this reservation, never an owned item.
	material, slots := 0, 0
	if j := arrivalLootJob(e, area); reserved == 0 && j != nil && j.need > 1 && j.received < j.need {
		material, slots = j.item, j.need-j.received
	}
	skippedOrdinary := false
	var observed map[int]bool
	for _, id := range got {
		if w.reserveAdultRiteBag(e) {
			break
		}
		def := w.game.Items[id]
		if def == nil {
			continue
		}
		if slots > 0 && id != material && residentMeat(def) && w.freeBagSlots(e) <= slots {
			continue
		}
		if reserved > 0 && w.freeBagSlots(e) <= reserved && (id == 2469 || id == 2470 || residentMeat(def)) {
			skippedOrdinary = true
			continue
		}
		if w.freeBagSlots(e) == 0 || w.addItem(e.inv, w.newItem(def)) < 0 {
			w.itemMsg(e, "道具栏已满，"+def.Name+"没能拿到。")
			continue
		}
		w.arrivalDrop(e, area, id)
		if area != nil && e.aiActor != nil && (personalMaterial(id) || fishingRation(id)) && !observed[id] {
			if observed == nil {
				observed = make(map[int]bool)
			}
			observed[id] = true
			w.noteResidentMaterial(e, area, id)
		}
		if slots > 0 && id == material {
			slots--
		}
		names = append(names, def.Name)
		changed = true
		if reserved > 0 && id == heroMiningOre {
			reserved--
		}
	}
	if skippedOrdinary {
		w.itemMsg(e, "已为任务矿石预留背包空间，本轮部分普通掉落未收入背包。")
	}
	if changed {
		e.char.Items = e.inv.String()
		w.sendInventory(e)
	}
	return names
}

// statusOf 生成状态窗口数据（原版 menu.cpp 状态窗口显示的 pc.* 字段）。
// 四属性在存储里是建角点数 0..10，原版 pc.earth 等是 0..100，这里乘 10。HP 为 -1 时表示满。
func (w *World) statusOf(e *entity) *proto.Status {
	c := e.char
	s := w.stats(e)
	hp := c.HP
	if hp < 0 || hp > s.MaxHP {
		hp = s.MaxHP
	}
	next := 0
	if w.game.Battle != nil {
		next = max(0, w.game.Battle.NextLevelExp(c.Level))
	}
	return &proto.Status{Name: c.Name, Face: c.Face, Level: c.Level, Exp: c.Exp, NextExp: next,
		HP: hp, MaxHp: s.MaxHP, Mp: min(c.MP, s.MaxMP), MaxMp: s.MaxMP, Atk: s.Atk, Def: s.Def, Agi: s.Quick,
		Charm: s.Charm, DP: c.DP, Vital: c.Vital, Str: c.Str, Tgh: c.Tgh, Dex: c.Dex,
		Attrs: s.Attr[:], Hometown: c.Hometown, Trans: c.Trans, NameColor: transNameColor(c.Trans),
		Points: c.Points, Detail: w.charDetail(e, s), MaterialExp: materialSnapshot(e), ProfessionFieldSkills: w.professionFieldOptions(e)}
}

// charDetail 是状态窗口旁边的详细资料（额外新功能，像宠物的扩展资料）：每行一段文字，客户端照着画。
// 本身 = 只按体腕耐敏换算（battle.Derive），装备 = 装备加减（equipMods），会心 / 回避是装备给的加成（原版 CHAR_WORKFIXCRITICAL 等）。
func (w *World) charDetail(e *entity, s workStats) []string {
	c := e.char
	d := battle.Derive(float64(c.Vital*100), float64(c.Str*100), float64(rawToughness(&c)), float64(c.Dex*100))
	sign := func(v int) string {
		if v >= 0 {
			return fmt.Sprintf("+%d", v)
		}
		return fmt.Sprint(v)
	}
	out := []string{
		fmt.Sprintf("攻击 %d（本身 %d　装备 %s）", s.Atk, d.Atk, sign(s.Atk-d.Atk)),
		fmt.Sprintf("防御 %d（本身 %d　装备 %s）", s.Def, d.Def, sign(s.Def-d.Def)),
		fmt.Sprintf("敏捷 %d（本身 %d　装备 %s）", s.Quick, d.Quick, sign(s.Quick-d.Quick)),
		fmt.Sprintf("耐久力 %d（本身 %d　装备 %s）", s.MaxHP, d.HP, sign(s.MaxHP-d.HP)),
		fmt.Sprintf("气力上限 %d　会心 %s　回避 %s", s.MaxMP, sign(s.Critical), sign(s.Avoid)),
		fmt.Sprintf("魅力 %d　运气 %d　转生 %d", s.Charm, s.Luck, c.Trans),
		fmt.Sprintf("属性 地%d 水%d 火%d 风%d", s.Attr[0], s.Attr[1], s.Attr[2], s.Attr[3]),
		fmt.Sprintf("声望 %d　DP %d", c.Fame/100, c.DP),
	}
	if c.Profession > professionNone && c.Profession < len(professionNames) {
		out = append(out, fmt.Sprintf("职业 %s Lv.%d　职业技能点 %d", professionNames[c.Profession], c.ProfessionLevel, c.ProfessionPoints))
	}
	next := -1
	if w.game.Battle != nil {
		next = w.game.Battle.NextLevelExp(c.Level)
	}
	if next > 0 && c.Level < MaxLevel {
		out = append(out, fmt.Sprintf("本级经验 %d / %d（还差 %d）", c.Exp, next, max(0, next-c.Exp)))
	}
	if e.addExp.power > 0 && e.addExp.secs > 0 {
		out = append(out, fmt.Sprintf("智慧之果 经验 +%d％（剩 %d 分钟）", e.addExp.power, (e.addExp.secs+59)/60))
	}
	if e.pets != nil {
		out = append(out, fmt.Sprintf("骑乘等级 %d", learnRide(e)))
	}
	if m := e.magic; m != nil {
		out = append(out, fmt.Sprintf("魔法 地%d 水%d 火%d 风%d", m.Lv[0], m.Lv[1], m.Lv[2], m.Lv[3]),
			fmt.Sprintf("抗魔 地%d 水%d 火%d 风%d", m.Res[0], m.Res[1], m.Res[2], m.Res[3]))
	}
	return out
}

// saveProgress 在后台保存等级与各项数值。
func (w *World) saveProgress(e *entity) {
	// The synchronous Marlon dialogue renames, removes and rewards in
	// separate callbacks. visitMarlon saves once after all three finish.
	if e.residentNPC != nil && e.residentNPC.marlon != nil {
		return
	}
	if e.inTransmigration || e.savingFollowTalk {
		return
	}
	if e.aiActor != nil {
		w.saveAIActor(e)
		return
	}
	c := e.char
	w.enqueue("prog:"+strconv.FormatInt(c.ID, 10), func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := w.db.SaveProgress(ctx, c); err != nil {
			w.log.Error("保存数值失败", "char", c.ID, "err", err)
		}
	})
}

// abandonBattle：战斗中下线，自己的部分作废（保留当前 HP，倒下的按 1），在场上的人与宠物当作离开；
// 没有别人了就整场作废，否则等其他人的指令。
func (w *World) abandonBattle(e *entity) {
	w.stopWatch(e, false) // 观战中下线
	ft := e.fight
	if ft == nil {
		return
	}
	room := ft.room
	if room.pvp {
		// CHAR_logout：决斗中下线 = BATTLE_EscapeDpSend（扣 DP 的 2 成给对方还站着的人平分），DP 马上记上
		w.duelEscape(room, e)
		e.char.DP = max(0, min(maxDuelPoint, e.char.DP+ft.dp))
	}
	room.removeMember(e)
	p := ft.b.F[ft.slot]
	p.Escaped = true

	if pf := ft.b.F[ft.slot+5]; pf != nil {
		pf.Escaped = true
	}
	e.char.HP, e.char.MP = max(1, p.HP), p.MP
	e.char.Magic = magicString(e.magic)
	w.settleRide(e, ft)
	if pf := ft.b.F[ft.slot+5]; ft.pet >= 0 && pf != nil && e.pets.Pets[ft.pet] != nil {
		e.pets.Pets[ft.pet].HP = max(1, pf.HP)
		e.char.Pets = e.pets.String()
	}
	e.fight = nil
	room.b.ReleasePlayerSlots(ft.slot)
	w.saveProgress(e)
	switch {
	case len(room.members) == 0:
		if room.timer != nil {
			room.timer.Stop()
		}
		w.endWatchers(room)
	default:
		w.tryResolve(room)
	}
}

// statusOfFor 测试用：在世界协程里取一份状态。
func (w *World) statusOfFor(charID int) (st *proto.Status) {
	w.Do(func() {
		if e := w.players[charID]; e != nil {
			st = w.statusOf(e)
		}
	})
	return
}
