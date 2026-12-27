// Package battle 是回合制战斗的规则核心，不涉及网络与存储，按原版 gmsv/battle 的语义实现：
//
//	行动顺序      battle.c BATTLE_DexCalc / EntrySort
//	普通攻击      battle_event.c BATTLE_AttackSeq：闪避 → 守护 → 会心 → 伤害 → 防御减伤
//	伤害          BATTLE_DamageCalc（_BATTLE_NEWPOWER：防御力 × 0.70；_NPCENEMY_ADDPOWER；属性相克；setup.cf dammagecalc）
//	闪避 / 会心   BATTLE_DuckCheck / BATTLE_CriticalCheckPlayer
//	防御          BATTLE_GuardAdjust
//	连击          battle.c：10 级以上空手的玩家按运气 1/2/3/5..10 下
//	反击          BATTLE_Counter：攻击结束后双方最多轮流反击 5 次，伤害 × 0.75
//	异常状态      BATTLE_StatusAttackCheck（附加机率）与行动前的状态处理（中毒扣血、麻痹/睡眠/石化不能动、混乱乱打）
//	逃跑          BATTLE_EscapeCheck
//	偷袭          BATTLE_SurpriseCheck
//	敌人行动      battle_ai.c BATTLE_ai_normal（at/gu/es/wa 权重），技能见 skill.go
//
// 一场战斗最多 20 个位置：0..4 己方人物、5..9 己方宠物、10..14 敌方后排、15..19 敌方前排（与客户端 p_party 下标一致）。
package battle

import (
	"math"
	"math/rand/v2"
	"sort"
	"strconv"
	"strings"

	"sa/server/internal/data"
)

const (
	Slots      = 20
	SideOffset = 10 // 敌方位置从 10 开始（原版 SIDE_OFFSET）

	// DamageCalcRate 是 setup.cf 的 dammagecalc（_DAMMAGE_CALC：最终伤害 × rate / 100）。
	DamageCalcRate = 70
	duckMaxRate    = 75   // KAWASHI_MAX_RATE
	kawashiPara    = 0.02 // gKawashiPara
	criticalPara   = 0.09 // gCriticalPara
	counterPara    = 0.08 // gCounterPara
)

// 异常状态编号（battle_event.c aszStatus / StatusTbl）。
const (
	StNone = iota
	StPoison
	StParalysis
	StSleep
	StStone
	StDrunk
	StConfusion
	StWeaken     // 虚弱（WORKWEAKEN）：攻防速 ×0.8
	StDeepPoison // 剧毒（WORKDEEPPOISON）：像中毒一样扣血，回合数到了就阵亡
	StBarrier    // 魔障（WORKBARRIER）：不能行动、不能守护
	StNocast     // 沉默（WORKNOCAST）：不能吟唱咒术
	StWater      // 职业暴风雨附加的水附体
	StIceArrow   // 冰箭术降敏
	StBloodWorms // 嗜血蛊持续扣血
	StFear       // 世界末日的攻防敏减益
	StEntwine    // 树根缠绕
	StDragnet    // 天罗地网
	StOblivion   // 遗忘
	StInstigate  // 挑拨
	StEncloseBurn
	StEncloseFrost
	StEncloseShock
	StFireEnclose
	StIceEnclose
	StThunderEnclose
	StSars
	stCount
)

// statusChar 是 battle_event.c aszStatus 的顺序（全 毒 麻 眠 石 醉 乱 虚 剧 障 默），下标 0 的"全"表示全部
var statusChar = []string{"全", "毒", "麻", "眠", "石", "醉", "乱", "虚", "剧", "障", "默"}

// statusOf 找出参数里写的是哪一种状态（最先出现的那个字），找不到回 -1。
func statusOf(opt string) int {
	best, at := -1, len(opt)+1
	for i, c := range statusChar {
		if k := strings.Index(opt, c); k >= 0 && k < at {
			best, at = i, k
		}
	}
	return best
}

// Fighter 是战斗中的一个角色。数值都是原版"工作值"（CHAR_WORK*），已从基本状态换算好。
type Fighter struct {
	Slot   int
	Name   string
	Sprite int // 战斗形象（动画编号）
	Level  int
	HP     int
	MaxHP  int
	MP     int
	MaxMP  int
	Atk    int    // CHAR_WORKATTACKPOWER；每回合从 FixAtk 重置，技能可临时改动
	Def    int    // CHAR_WORKDEFENCEPOWER
	Quick  int    // CHAR_WORKQUICK
	Attr   [4]int // 地水火风 0..100
	Luck   int    // 玩家的运气 1..5（敌人为 0）
	Player bool
	Pet    bool // 玩家带出场的宠物（CHAR_TYPEPET），站在主人位置 +5；Player 与 Pet 都不是的就是敌人
	CharID int  // 玩家的角色 ID
	Charm  int  // 玩家的魅力（CHAR_WORKFIXCHARM，捕获机率用）

	PetIndex   int    // owned pet's bag slot
	buriedPets uint32 // owned pets barred from rejoining this battle

	Toxicated bool // NPC event status, separate from battle poison
	Suit      EquipmentSuit
	PhysicalEquipment
	HitBonus                int    // 装备额外命中（WORKHITRIGHT）
	Parry                   int    // 装备物理格挡（WORKARRANGEPOWER）
	Sequence                int    // 装备的行动顺序加成（WORKSEQUENCEPOWER，_EQUIT_SEQUENCE）
	ProfessionDodge         int    // 职业回避对最终闪避率的百分比修正
	ProfessionRecoveryRank  int    // 状态回复的魔法技能阶，0 表示未学习
	ProfessionWeaponBonus   int    // 已匹配的职业武器专精
	ProfessionMagicPractice [3]int // fire, thunder, ice
	professionBoundary      int    // 地、水、火、风 = 1–4
	professionBoundaryTurns int
	EquippedMagic           EquippedMagic

	// Loyalty 是宠物的忠诚度 0..100（CHAR_WORKFIXAI），决定会不会听指令（BATTLE_PetLoyalCheck）
	Loyalty int
	// AIDelta 累计这场战斗里宠物忠诚度变动值（CHAR_PetAddVariableAi 的点数，×100 为 1 点），战斗结束时由世界层加到宠物上
	AIDelta int
	// Seed 是敌人变成宠物时要带走的资料（敌人才有）；Captured 表示已被捕获（离场，不给经验）
	Seed     *PetSeed
	Captured bool
	// KilledBy 是最后一击的战位（-1 为还没倒下）；合击的各个参与者另外记经验。
	// KilledRide 表示打倒的人那时骑着宠物（骑宠分到 6 成经验）
	KilledBy          int
	KilledRide        bool
	SharedExp         int   // raw experience awarded during each shared or combined defeat
	Loot              []int // up to three drops assigned to this player during combat
	experienceAwarded bool  // this defeat has already granted experience used by last-hit settlement
	rewardsCounted    bool  // a defeated enemy has already yielded its rewards
	DuelPoints        int
	DuelDelta         int
	dpDeathCounted    bool
	// Ride 是玩家骑着的宠物（BATTLE_getRidePet）：不占位置，攻防速并进骑乘者，挨打时两边分摊伤害（ride.go）
	Ride *Mount
	// Mag 是魔法熟练度与抗魔（玩家与宠物，指向世界层的资料，战斗中直接改；敌人为 nil，按等级算）
	Mag *MagicSkill
	// 魔法状态（MAGIC_MagicStatusChange：魔抗 / 铁壁…）：种类、剩下的回合、强度 %
	magStatus, magTurns, magN int
	recovered                 bool // 这场已经因被回复加过忠诚度（BATTLEFLG_RECOVERY）
	// Base 是四项基本状态的原版内部值（点数 × 100），异常状态的抗性要用体力占比。
	Base [4]float64
	// Resist 是异常状态抗性（敌人模板的毒/麻/眠/石/醉/乱，下标同 St*；玩家为 0）。
	Resist [stCount]int
	// Absorb / Reflect / Vanish 是光、镜、守的精灵（MAGIC_MagicDef）剩下的次数：受到物理攻击时吸收、反射、无效
	Absorb, Reflect, Vanish int
	acupuncture             bool // One pending needle-skin reaction.
	battleProperty          bool // The pet installed PET_PetskillPropertyEvent in this battle.
	sarsSource              bool
	// reversed 是彩虹 / 极光的精灵（MAGIC_AttReverse，BATTLEFLG_REVERSE）：地↔火、水↔风对调
	reversed bool

	// 敌人专用
	Tactics string // 行动方针（enemy.txt 第 2 栏）
	Skills  [7]*data.Skill
	Rare    int
	Exp     int // 打倒后给的经验
	Big     bool
	Drops   []int // 身上的道具（打倒后成为战利品），产生敌人时按机率决定

	// 装备的武器（data.Item* 种类，-1 为空手）与攻击次数（ITEM_ATTACKNUM_MIN/MAX）
	Weapon               int
	AttackMin, AttackMax int

	Escaped bool
	// OwnerFlown keeps an exit caused by the owner being blown away
	// distinct from a pet that fled on its own.
	OwnerFlown bool
	// absorbedWhileDown is native CHAR_HP gained through a remaining
	// absorb ward while CHAR_ISDIE still prevents actions and targeting.
	absorbedWhileDown int
	// Flown：被击飞（BENT_FLG_ULTIMATE，battle_event.c BATTLE_DamageSub）：一下伤害 ≥ 最大 HP × 1.2 + 20，或累计溢出的伤害（ultimate）达到该值，
	// 算倒下而且直接离开战斗（世界层 flownHome / afterTurn）；雷尔（101813 / 101814）不会被击飞
	Flown    bool
	ultimate int

	FixAtk, FixDef, FixQuick       int // 不含临时加成的工作值（WORKFIXSTR / FIXTOUGH / FIXDEX）
	entwineRound, entwineBaseQuick int
	fixed                          bool

	escapes int  // 逃跑失败次数（原版 Entry.escape）
	guard   bool // 本回合防御中
	com     Kind // 本回合的行动（反击只在攻击或不防守时发生）
	status  [stCount]int
	duckMod int    // 本回合被攻击时的闪避加成（不防守战法）
	ctrMod  int    // 本回合的反击加成（不防守战法）
	charge  int    // 蓄力剩余回合；-1 表示没在蓄力
	chargeP int    // 蓄力完成后的攻击力加成 %
	chargeT int    // 原选目标，失效后按普通攻击另选
	chargeN string // 跨回合保留技能名
	hidden  bool
	earthP  int    // 地球一周：下回合的伤害加成 %
	earthT  int    // 地球一周：钻地时选的目标（原版 CHAR_WORKBATTLECOM2，下回合 BATTLE_TargetAdjust 打它，倒了才另选）
	earthN  string // 地球一周：技能名（钻出来那一下照样显示）
	// CaptureUp 是捕获机率的加成（ITEM_useCaptureUp，WORKMODCAPTURE），捕捉一次后归零
	CaptureUp   int
	PickAllPets bool // CHAR_PickAllPet (驯兽戒指), 只免除捕获的等级差
	// TempNo 是宠物的模板编号（CHAR_PETID，鞭炮用；敌人的在 Seed 里）；Pig 是乌力化剩下的秒数（玩家，世界层带进带出）；
	// BaseSprite 是没变身时的形象（变回自己用）
	TempNo, Pig, BaseSprite int
	fox, foxSave            int       // 媚惑术：变成小狐狸的回合（0 没有）、原来的形象
	imprecate               [3][2]int // 咒 / 恩 / 祝：每回合的量、剩下的次数（item.go）
	// skill2.go 的持续效果
	dizzy            int // 晕眩（憾甲一击，CHAR_WORKDIZZY）：剩下的行动次数，> 0 不能行动
	skillDuck, duckP int // 闪避术（MYSKILLDUCK / DUCKPOWER）：剩下的回合、自动闪避的机率
	// GMSV shares MYSKILLSTR/TGH/DEX between pet magic and professions.
	professionModifiers   [3]professionModifier
	appliedModifiers      [3]int // captured at stat refresh, before the action ticks timers
	professionDuck        bool
	professionChaos       bool
	encloseRank           int
	encloseQuickRestore   int
	scapegoatDefRestore   int // FIXTOUGH is recomputed at the next round
	professionHit         int // current-turn adjustment to WORKHITRIGHT
	professionAimTurns    int
	professionAimAmount   int
	professionTrapTurns   int
	professionTrapDamage  int
	professionIceLoss     int
	iceLossThisTurn       int // Freeze the modifier applied by statusSeq until the next turn.
	forgottenSkills       uint8
	professionWormCaster  *Fighter
	professionWard        professionWard
	professionCharge      Command
	professionChargeTurns int
	chargeQueued          bool
	instigateLoss         int
	instigateRestore      [3]int
	vary                  int    // 暗月变身：变身中剩下的行动次数
	varySave              [4]int // 变身前的 FixAtk / FixDef / FixQuick / Sprite
}

func (f *Fighter) Side() int { return f.Slot / SideOffset }

// NormalInitiative is the pre-roll speed used for a regular attack.
func (f *Fighter) NormalInitiative() int { return int(f.rideQuick()) + 20 }

// Enemy：敌人（CHAR_TYPEENEMY），既不是玩家也不是宠物。
func (f *Fighter) Enemy() bool { return !f.Player && !f.Pet }

// PetSeed 是 ENEMY_createEnemy 存在敌人身上、捕获时 PET_createPetFromCharaIndex 照抄给宠物的资料。
type PetSeed struct {
	TempNo, EnemyID int    // CHAR_PETID（模板编号）与 CHAR_PETENEMYID
	Alloc           [4]int // CHAR_ALLOCPOINT：成长率 ±2 之后、随机加 10 点之前的体腕耐敏（宠物升级用）
	Rank            int    // CHAR_PETRANK（ENEMY_getRank）
	ModAI           int    // CHAR_MODAI
	Slot            int    // CHAR_SLOT：技能栏数
	LimitLevel      int    // CHAR_LIMITLEVEL
	Skills          [7]int // 技能编号（-1 为空）
	Critical        int
	Counter         int
	Capture         bool // ENEMY_PETFLG：可以捕获
	Get             int  // E_T_GET（CHAR_WORKMODCAPTUREDEFAULT）
}

// Alive：还在场上（没倒下也没逃走）。
func (f *Fighter) Alive() bool { return f != nil && f.HP > 0 && !f.Escaped }

// Status 返回当前的异常状态（同时只会有一种，原版附加时已有状态就不会再附加）。
func (f *Fighter) Status() int {
	for i := 1; i < stCount; i++ {
		if f.status[i] > 0 {
			return i
		}
	}
	return StNone
}

func (f *Fighter) canMove() bool {
	return f.status[StParalysis] <= 0 && f.status[StStone] <= 0 && f.status[StSleep] <= 0 &&
		f.status[StBarrier] <= 0 && f.status[StDragnet] <= 0 && f.status[StEncloseShock] <= 0 && f.dizzy <= 0
}

// attrs 是计算属性相克用的四属性：属性反转时地↔火、水↔风对调。
func (f *Fighter) attrs() [4]int {
	a := f.Attr
	if f.reversed {
		a[0], a[2], a[1], a[3] = a[2], a[0], a[3], a[1]
	}
	return a
}

// Kind 是指令种类。
type Kind string

const (
	Attack     Kind = "attack"
	Guard      Kind = "guard"
	Escape     Kind = "escape"
	None       Kind = "none" // 时间到、无法行动或待机
	Counter    Kind = "counter"
	Charge     Kind = "charge" // 蓄力中
	Hide       Kind = "hide"   // 地球一周：钻进地底
	Heal       Kind = "heal"
	Revive     Kind = "revive"
	Poison     Kind = "poison" // 中毒扣血
	Cure       Kind = "cure"   // 异常状态解除
	Stun       Kind = "stun"   // 因麻痹/睡眠/石化不能行动
	NoGuard    Kind = "noguard"
	UseItem    Kind = "item"
	Equip      Kind = "equip"   // BN: successful change of equipment
	Capture    Kind = "capture" // 捕获（BATTLE_Capture），OK 表示成功
	Disobey    Kind = "disobey" // 宠物不听指令（BATTLE_PetLoyalCheck 的 "BX"），之后照改过的行动做
	Leave      Kind = "leave"   // 宠物忠诚度太低逃走（BATTLE_LostEscape），回到主人身边休息
	Magic      Kind = "magic"   // 咒术（magic.go）：一个目标一个事件，同一次施法的事件 Combo 相连
	Profession Kind = "profession"
	// FieldAttr 是战场属性改变（"BV"）：Status 是新的属性 0 无 1 地 2 水 3 火 4 风；Actor -1 表示回合数到了回到无属性
	FieldAttr Kind = "field"
	// 换宠物（lssproto_B "S|n"，BATTLE_COM_PETIN / PETOUT）：玩家的行动。PetIn 收回 Target 位置的宠物，
	// PetOut 叫出新的宠物到 Target（事件带着它的名字、图、等级、HP），新宠物这回合不行动
	PetSwap Kind = "pet" // 玩家的指令
	PetIn   Kind = "petin"
	// StatChange 是能力变化的提示（原版 BD|…|d1 3..6 → "攻 上升N％"）：Stat 37 回避 38 攻 39 防 40 敏，StatVal 是百分比（负数下降）
	StatChange Kind = "stat"
	PetOut     Kind = "petout"
	NeedleCoat Kind = "needleCoat"
)

type Command struct {
	CaptureOnly     *Fighter `json:"-"` // Directed hunts must not retarget a vanished or replaced enemy.
	Kind            Kind
	Target          int
	Skill           *data.Skill // 敌人使用的技能（nil 为普通行动）
	ProfessionSkill *data.ProfessionSkill
	ProfessionRank  int

	chestnutShots int // selected when the pet commits to the skill

	// 使用道具（item.go）：道具的 usefunc、参数、名字、在道具栏的格位，以及道具带的咒术（光镜守的种类）
	ItemFunc, ItemArg, ItemName string
	ItemSlot, ItemID            int
	DoseGuard                   string `json:"-"` // automatic medicine, checked again before Resolve
	TimedGuard                  string `json:"-"` // auto-use only, rechecked before consumption
	EquipGuard                  string `json:"-"` // selected equipment instance, including binding
	EquipVacancy                int    `json:"-"` // resident replacement requires this empty slot bit
	ItemMagic                   *data.Magic
	FromItem                    bool // 道具借用咒术的执行（不做 _PREVENT_TEAMATTACK 的检查）

	// 咒术（Kind 为 Magic，magic.go）：用哪一个、要扣的 MP（敌人与宠物技能为 0）
	Magic *data.Magic
	MP    int

	// 换宠物（Kind 为 PetSwap）：叫出的宠物（世界层准备好，nil 为只收回）
	Swap      *Fighter
	SwapGuard string `json:"-"` // standby selected for a one-shot assisted swap
	swapWait  bool   // internal only, the outgoing pet has no action
}

// Result 是一次攻击的结果。
type Result string

const (
	Normal   Result = "normal"
	Critical Result = "critical"
	Dodge    Result = "dodge"
	Miss     Result = "miss"
	AllGuard Result = "guard" // 防御把伤害全挡掉
	Feint    Result = "feint" // 双重攻击的第一下虚招
	Parried  Result = "parry"
	Roared   Result = "roar" // A successful Roar has an attack animation but no damage.

	WithdrawnForFlight Result = "ownerFlown"

	AntBuried Result = "antBury"
	// 守 / 光 / 镜的精灵：攻击无效、伤害变成回复、伤害反射给攻击者（Damage 是被反射的伤害，ActorHP 是攻击者剩下的 HP）
	Vanished  Result = "vanish"
	Absorbed  Result = "absorb"
	Reflected Result = "reflect"
	Trapped   Result = "trap"
)

type EquipmentChange struct {
	MaxMP, FallSprite int
	Ranged            bool
}

// Event 是回合中按顺序发生的一个行动，客户端照此播放动画。
type Event struct {
	Actor    int
	Kind     Kind
	Target   int
	Result   Result
	Damage   int
	HP       int    // 目标（无目标时为本人）行动后的 HP
	Dead     bool   // 目标因此倒下
	OK       bool   // 逃跑是否成功
	Skill    string // 使用的技能名
	Status   int    // 目标（无目标时为本人）行动后的异常状态
	Guardian int    // 替目标挡下攻击的守护者位置，-1 为无
	Combo    bool   // 同一个人接下来还有一下（连击），不用走回原位
	// Joint numbers the strikes of one multi-fighter combo (BATTLE_Combo's
	// "BY" block). Events sharing it are played as one rush at the target.
	Joint    int
	ActorHP  int // 行动者行动后的 HP（吸血）
	MPDamage int
	Guarded  bool // 目标处于防御（客户端的命中特效用蓝色）
	// 目标骑着宠物时：骑宠分到的伤害、骑宠剩下的 HP、骑宠因此倒下而退出战斗（落马）
	PetDamage int
	RideHP    int
	Fall      bool
	// RideUpdates holds the rider slots changed by this finalized hit.
	RideUpdates []RideUpdate `json:"RideUpdates,omitempty"`
	// 咒术：目标身上的效果动画、施法者剩下的 MP
	Effect  int
	ActorMP int
	// 远程武器的演出（原版 BB|w0..2 与 BO）：0 近战、1 弓（射箭）、2 投掷斧、3 碎石器、4 回力镖（打一整排，一次飞过去）
	Shoot int
	// Fly：这一下把目标击飞了（BENT_FLG_ULTIMATE）：1 累计伤害到了（ATT_AKO1）、2 一下就到（ATT_AKO2）；目标同时 Dead
	Fly int
	// Icon：攻击者头上的技能图示（oft.cpp 6448-6530 set_damage_num 编号）：1 破除防御、2 E啮齿、3..6 强化攻击（地水火风）、7..10 属性转换、11 狂狮怒吼、12 爆裂 / 自爆
	Icon int
	// 能力变化（Kind StatChange）
	Stat, StatVal int

	Equipment       *EquipmentChange
	Recoil          *NeedleRecoil // Additional damage dealt to the attacker by 针刺外皮.
	ActorWakeStatus *int          // BM for a sleeping attacker injured by a redirected hit.
	// 道具用掉了（item.go，不送给客户端）：Consume 一个、ConsumeAll 整叠
	Consume, ConsumeAll bool `json:"-"`
	// 攻击魔法放动画的位置（attmagic.bin）："攻击方式|时间差|显示方式|x|y"
	Att string
	// 叫出宠物（PetOut）：新宠物的资料
	Name   string
	Sprite int
	Level  int
	MaxHP  int
}

// Battle 是一场战斗的状态。
type Battle struct {
	F    [Slots]*Fighter
	Turn int
	// jointSeq numbers the multi-fighter combos of this battle (Event.Joint).
	jointSeq int
	// sharedSeen is how many of this turn's events syncSharedMounts has
	// already looked at: the ones after it belong to the current action.
	sharedSeen int
	Rnd        *rand.Rand
	// GuardScale 是敌人选"防御"的权重倍率（rules.enemyGuardRate；0 当作 1 = 原版），NoEnemyGuard 为真时敌人完全不防御
	GuardScale   float64
	NoEnemyGuard bool
	// PvP 是玩家对玩家（BATTLE_TYPE_P_vs_P）：逃跑一定成功、复活不能用在玩家身上、可以回复对方与对自己人附加状态、爆裂攻击生效
	PvP bool
	// EndWithoutPlayers follows BATTLE_CountAlive in PvE: a pet cannot keep a defeated side in battle.
	EndWithoutPlayers bool
	ShareExp          bool
	NoRisk            bool // Original dojo mode suppresses death penalties and pet kill loyalty.
	DuelPointBattle   bool // PvE with ENEMY_DUELPOINT, using DP in place of experience
	waitingRescuers   [Slots]*Fighter
	// OnEquip rechecks the selected slot at the actual action, after control and knockout checks.
	OnEquip func(*Fighter, Command) bool
	// OnKnockout runs equipped revival before the action's victory check. It returns restored HP and the item name.
	OnKnockout func(*Fighter) (int, string)
	// CanCapture 是捕获前世界层的检查（BATTLE_CaptureItemCheck 的必要道具、宠物栏有空位），nil 为都可以
	CanCapture func(a, d *Fighter) bool
	// Surprised 是被偷袭的一方（第一回合不能行动），-1 为无（BATTLE_SurpriseCheck）
	Surprised int
	guardian  map[int]int // 被守护者位置 → 守护者位置（本回合）
	// 战场属性（MAGIC_FieldAttChange）：fieldAttr 0 无、1 地、2 水、3 火、4 风，fieldPow 强度，fieldTurns 剩下的回合
	fieldAttr, fieldPow, fieldTurns int
	// AttMagics 是攻击魔法的范围表（attmagic.bin）；Notice 把讯息送给某个位置的玩家（魔法熟练度、沉默中无法吟唱…）
	AttMagics []data.AttMagic
	Magics    map[int]*data.Magic // magic.txt（技能用的咒术）
	Notice    func(slot int, text string)
	// NoAbduct：NPC 开的战斗，旅程伙伴带不走人（skill2.go abduct）
	NoAbduct bool
	// DonationWallet and OnDonation connect BATTLE_StealMoney to the world wallets.
	// OnDonation succeeds only after the requested transfer is accepted.
	DonationWallet func(player *Fighter) (gold, limit int)
	OnDonation     func(owner, target *Fighter, gold int) bool
	// OnHit 是每一下有伤害的攻击（BATTLE_ItemCrushSeq：装备磨损由世界层做）；OnTooth 是 E啮齿术打中玩家（BATTLE_S_ToothCrushe）
	OnHit                func(a, d *Fighter, dmg int)
	OnTooth              func(a, d *Fighter)
	OnProfessionPractice func(*Fighter, ProfessionPractice)
	professionChargers   map[*Fighter]struct{}
	// Recalled 是换宠物时收回的宠物（petSwap），世界层在回合结束后结算
	Recalled []*Fighter
}

func New(rnd *rand.Rand) *Battle { return &Battle{Rnd: rnd, Surprised: -1, guardian: map[int]int{}} }

func (b *Battle) Add(f *Fighter) {
	if !f.fixed {
		f.FixAtk, f.FixDef, f.FixQuick, f.fixed = f.Atk, f.Def, f.Quick, true
	}
	f.charge = -1
	f.KilledBy = -1
	f.absorbedWhileDown = 0
	f.battleProperty = false
	f.sarsSource = false
	f.acupuncture = false
	f.buriedPets = 0
	b.F[f.Slot] = f
}

// ReleasePlayerSlots frees the player and pet positions after their progress
// has settled. A later rescuer at either position cannot inherit their kills.
func (b *Battle) ReleasePlayerSlots(playerSlot int) {
	petSlot := playerSlot + 5
	b.F[playerSlot], b.F[petSlot] = nil, nil
	for _, f := range b.F {
		if f != nil && (f.KilledBy == playerSlot || f.KilledBy == petSlot) {
			f.KilledBy, f.KilledRide = -1, false
		}
	}
}

// rand 是原版的 RAND(x, y) 宏：x + (int)((y - x + 1) × [0,1))，参数可以是小数。
func (b *Battle) rand(x, y float64) float64 {
	if y < x {
		return x
	}
	return x + float64(int((y-x+1)*b.Rnd.Float64()))
}

func (b *Battle) randi(x, y int) int { return int(b.rand(float64(x), float64(y))) }

// alive 返回某一方还在场上的位置。
func (b *Battle) alive(side int) []int {
	var out []int
	for i := side * SideOffset; i < (side+1)*SideOffset; i++ {
		if b.F[i].Alive() {
			out = append(out, i)
		}
	}
	return out
}

// targetable：还在场上、且没有钻进地底。
func (b *Battle) targetable(side int) []int {
	var out []int
	for _, i := range b.alive(side) {
		if !b.F[i].hidden {
			out = append(out, i)
		}
	}
	return out
}

// AutoAttackTarget mirrors the H5 order over the existing battle snapshot.
func (b *Battle) AutoAttackTarget(side int) int {
	best := -1
	for _, slot := range b.targetable(1 - side) {
		if best < 0 || autoAttackBefore(b.F[slot], b.F[best]) {
			best = slot
		}
	}
	return best
}

func autoAttackBefore(a, b *Fighter) bool {
	aFront := a.Slot%SideOffset >= SideOffset/2
	bFront := b.Slot%SideOffset >= SideOffset/2
	switch {
	case aFront != bFront:
		return aFront
	case a.HP != b.HP:
		return a.HP < b.HP
	case a.MaxHP != b.MaxHP:
		return a.MaxHP < b.MaxHP
	case a.Level != b.Level:
		return a.Level < b.Level
	default:
		return a.Slot < b.Slot
	}
}

// Surprise 是 BATTLE_SurpriseCheck：按己方第一个人的运气，1 己方偷袭成功（敌人第一回合不动），2 被敌人偷袭。
func (b *Battle) Surprise(luck int) int {
	a, c := 0, 7
	switch luck {
	case 5:
		a, c = 20, 0
	case 4:
		a, c = 15, 2
	case 3:
		a, c = 10, 3
	case 2:
		a, c = 5, 5
	}
	r := b.randi(1, 100)
	switch {
	case r <= a:
		b.Surprised = 1
		return 1
	case r < a+c:
		b.Surprised = 0
		return 2
	}
	return 0
}

// Over 返回战斗是否结束及胜方（0 己方、1 敌方；双方都没人时视作己方没赢，返回 1）。
func (b *Battle) Over() (bool, int) {
	var alive [2]bool
	for slot, f := range b.F {
		if f == nil {
			f = b.waitingRescuers[slot]
		}
		if f.Alive() && (!b.EndWithoutPlayers || !f.Pet) {
			alive[f.Side()] = true
		}
	}
	if !alive[0] {
		return true, 1
	}
	if !alive[1] {
		return true, 0
	}
	return false, -1
}

// Compute the loss on the complete stat before rounding, including temporary bonuses.
func fixedStatLoss(value, percent int) int { return value - value*(100-percent)/100 }

func (f *Fighter) applyTurnIceLoss() {
	if f.iceLossThisTurn > 0 {
		delta := fixedStatLoss(f.modifiedQuick(), f.iceLossThisTurn)
		f.Quick -= delta
		// BATTLE_StatusSeq also writes WORKFIXDEX for later actions this round.
		f.appliedModifiers[professionQuickMod] -= delta
	}
}

// These correspond to WORKFIX* after Other_DefcharWorkInt. Keep the
// permanent base intact and exclude subsequent per-command adjustments.
func (f *Fighter) modifiedAttack() int  { return f.FixAtk + f.appliedModifiers[professionAttackMod] }
func (f *Fighter) modifiedDefense() int { return f.FixDef + f.appliedModifiers[professionDefenseMod] }
func (f *Fighter) modifiedQuick() int   { return f.FixQuick + f.appliedModifiers[professionQuickMod] }

// Equipment can change mid-round. Recompute ongoing modifiers without
// advancing their timers a second time or reordering the current round.
func (f *Fighter) refreshWorkingStats() {
	f.Atk, f.Def, f.Quick = f.FixAtk, f.FixDef, f.FixQuick
	if f.status[StFear] > 0 {
		f.Atk, f.Def, f.Quick = f.Atk*9/10, f.Def*9/10, f.Quick*8/10
	}
	f.applyProfessionModifiers()
	if f.status[StWeaken] > 0 { // 虚弱：攻防速 ×0.8（Other_DefcharWorkInt）
		f.Atk, f.Def, f.Quick = f.Atk*8/10, f.Def*8/10, f.Quick*8/10
	}
	if f.status[StDrunk] > 0 {
		f.Quick /= 2
	}
}

// Resolve 执行一回合。刚参战的救援战位计入存活，这一轮暂不行动，也不可被选为目标。
func (b *Battle) Resolve(cmds map[int]Command, waitingRescueSlots ...int) []Event {
	for _, slot := range waitingRescueSlots {
		if f := b.F[slot]; f != nil {
			b.waitingRescuers[slot], b.F[slot] = f, nil
		}
	}
	b.Turn++
	b.guardian = map[int]int{}
	all := map[int]Command{}
	for i, f := range b.F {
		if f != nil {
			f.chargeQueued = false
			f.FixDef += f.scapegoatDefRestore
			f.scapegoatDefRestore = 0
			f.FixAtk += f.instigateRestore[0]
			f.FixDef += f.instigateRestore[1]
			f.FixQuick += f.instigateRestore[2]
			f.instigateRestore = [3]int{}
			f.FixQuick += f.encloseQuickRestore
			f.encloseQuickRestore = 0
		}
		if !f.Alive() {
			continue
		}
		if f.entwineRound != 0 {
			f.FixQuick, f.entwineRound = f.entwineBaseQuick, 0
		}
		f.professionHit, f.professionChaos = 0, false
		f.iceLossThisTurn = 0
		if f.professionAimTurns > 0 {
			// ITEM_equipEffect also applies this working value to the skill timer.
			f.professionAimTurns += f.FixDef * f.HitBonus / 100
		}
		f.refreshWorkingStats()
		f.guard, f.duckMod, f.ctrMod = false, 0, 0
		// BATTLE_Battling orders occupied slots before the owner swaps.
		// Keep the slot for status and loyalty, but discard the pet's
		// submitted command before setup can apply any skill or guard.
		if f.Pet && all[i-5].Kind == PetSwap {
			f.com = None
			all[i] = Command{Kind: None, swapWait: true}
			continue
		}
		var c Command
		switch {
		case b.Turn == 1 && f.Side() == b.Surprised:
			c = Command{Kind: None}
		case f.ProfessionCharging():
			c = Command{Kind: None}
		case f.charge >= 0 || f.hidden:
			c = Command{Kind: Attack, Target: -1} // 蓄力中 / 地底：不重新选指令（BATTLE_IsCharge）
		case f.Player || f.Pet:
			var ok bool
			if c, ok = cmds[i]; !ok {
				c = Command{Kind: None}
			}
		default:
			c = b.enemyAI(f)
		}
		all[i] = b.setup(f, c)
		f.chargeQueued = all[i].Kind == Profession && f.validProfessionCharge(all[i])
		f.professionChaos = c.Kind == Profession && c.ProfessionSkill != nil && c.ProfessionSkill.ID == 42
	}
	// 行动顺序：(速度 + 20) − RAND(0, 10%)，大的先动
	// Draw the rolls in slot order so that a seeded battle replays exactly.
	var order []turnAction
	for i := range b.F {
		c, ok := all[i]
		if !ok {
			continue
		}
		w := b.F[i].rideQuick() + 20
		penaltyMin, penaltyMax := 0.0, w*0.1
		if c.Kind == Profession && c.ProfessionSkill != nil {
			switch c.ProfessionSkill.ID {
			case 14:
				w = float64(b.F[i].Quick + 20)
				penaltyMin, penaltyMax = w*0.2, w*0.5
			case 15, 16, 17:
				w = float64(b.F[i].Quick + 20)
				penaltyMin, penaltyMax = w*0.3, w*0.5
			}
		}
		dex := w - b.rand(penaltyMin, penaltyMax)
		if c.Kind == UseItem {
			dex += w * 0.15 // BATTLE_DexCalc：用道具比较快
		}
		if c.Skill != nil {
			switch c.Skill.Func {
			case "PETSKILL_SpeedyAttack":
				dex = w * 1.3 // BATTLE_DexCalc：疾速攻击固定 ×1.3（不扣随机）
			case "PETSKILL_DamageToHp2":
				dex = w * 1.2
			}
		}
		// _EQUIT_SEQUENCE sorts on dex + WORKSEQUENCEPOWER (battle.c EsCmp).
		order = append(order, turnAction{i, int(dex) + b.F[i].Sequence, b.F[i]})
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].dex != order[j].dex {
			return order[i].dex > order[j].dex
		}
		return order[i].slot < order[j].slot
	})

	var ev []Event
	b.sharedSeen = 0
	b.withdrawPetsOfFlownPlayers(&ev)
	b.syncSharedMounts(&ev)
	b.settleActionRewards(nil, nil)
	combos := b.planCombos(order, all)
	for i := 0; i < len(order); {
		if done, _ := b.Over(); done {
			break
		}
		var combined []*Fighter
		var actor *Fighter
		if end := combos[i]; end > i {
			combined = b.executeCombo(order[i:end], all, &ev)
			i = end
		} else {
			a := order[i]
			actor = a.f
			tickBoundary := b.F[a.slot] == actor && actor.Alive()
			cmd := all[a.slot]
			c, ok := b.prepareTurnAction(a, cmd, &ev)
			f := a.f
			f.chargeQueued = false
			if !cmd.swapWait && f.ProfessionCharging() && f.Alive() {
				b.advanceProfessionCharge(f, &ev)
				b.afterAct(f, &ev)
			} else if ok && !cmd.swapWait {
				b.act(f, c, &ev)
				b.afterAct(f, &ev)
			}
			if tickBoundary {
				f.tickProfessionBoundary(&ev)
			}
			i++
		}
		b.withdrawPetsOfFlownPlayers(&ev)
		b.syncSharedMounts(&ev)
		b.reviveKnockedOutPlayers(all, &ev)
		b.settleActionRewards(actor, combined)
	}
	b.syncSharedMounts(&ev)
	b.tickMagicStatus()
	// 战场属性的回合数：到了就回到无属性（"BV|15|0|"）
	if b.fieldTurns > 0 {
		if b.fieldTurns--; b.fieldTurns == 0 {
			b.fieldAttr = 0
			ev = append(ev, Event{Actor: -1, Kind: FieldAttr, Target: -1, Guardian: -1})
		}
	}
	for _, slot := range waitingRescueSlots {
		if f := b.waitingRescuers[slot]; f != nil {
			b.F[slot], b.waitingRescuers[slot] = f, nil
		}
	}
	return ev
}

// BATTLE_UltimateExtra removes the active pet before the next action.
// Keep its fighter for the owner's HP and loyalty settlement.
func (b *Battle) withdrawPetsOfFlownPlayers(events *[]Event) {
	for slot, owner := range b.F {
		if owner == nil || !owner.Player || !owner.Flown || slot%SideOffset >= 5 {
			continue
		}
		pet := b.F[slot+5]
		if pet == nil || pet.Escaped || pet.Flown {
			continue
		}
		pet.Escaped, pet.OwnerFlown = true, true
		*events = append(*events, Event{Actor: pet.Slot, Kind: Flee, Target: -1, Guardian: -1,
			Result: WithdrawnForFlight, HP: pet.HP, Dead: pet.HP <= 0})
	}
}

func (b *Battle) reviveKnockedOutPlayers(cmds map[int]Command, ev *[]Event) {
	for f := range b.professionChargers {
		if !f.Alive() || b.F[f.Slot] != f {
			f.professionCharge, f.professionChargeTurns = Command{}, 0
			delete(b.professionChargers, f)
		}
	}
	if b.OnKnockout == nil {
		return
	}
	for _, f := range b.F {
		if f == nil || !f.Player || f.HP > 0 || f.Escaped || f.Flown {
			continue
		}
		hp, name := b.OnKnockout(f)
		if hp > 0 {
			f.HP, f.KilledBy = min(f.MaxHP, hp), -1
			cmds[f.Slot] = Command{Kind: None}
			*ev = append(*ev, Event{Actor: f.Slot, Target: f.Slot, Kind: Magic, Result: MagicRevive,
				HP: f.HP, Damage: f.HP, Skill: name, Effect: sprRevive3, Status: f.Status(),
				ActorHP: f.HP, RideHP: f.rideHP(), Guardian: -1})
		}
	}
}

// statusSeq 是行动前的状态处理（battle.c）：不能动的改为无行动；各状态回合数 −1，到 0 解除；
// 中毒扣血（不会扣死）；混乱时 80% 改成随机攻击任意一方的一个人。返回 false 表示这次不行动。
func (b *Battle) statusSeq(f *Fighter, c Command, ev *[]Event) (Command, bool) {
	stunned := !f.canMove()
	stunStatus := f.Status()
	if f.dizzy > 0 {
		f.dizzy--
	}
	// BATTLE_StatusSeq 最后：闪避术、技能加减的回合数
	if f.skillDuck > 0 {
		f.skillDuck--
		if f.skillDuck == 0 {
			f.professionDuck = false
			f.showProfessionModifier(37, -f.duckP, ev)
		}
	}
	f.tickProfessionModifiers(ev)
	// Weakness and barrier freeze the reference ward countdown.
	if f.professionWard.turns > 0 && f.status[StWeaken] == 0 && f.status[StBarrier] == 0 {
		f.professionWard.turns--
	}
	for i := 1; i < stCount; i++ {
		if f.status[i] <= 0 {
			continue
		}
		f.status[i]--
		// 剧毒（battle.c）：回合数剩 1 以下或 HP 只剩 1 就阵亡（"身中剧毒未解而阵亡了!!"）
		if i == StDeepPoison && (f.status[i] <= 1 || f.HP <= 1) {
			f.status = [stCount]int{}
			f.HP, f.charge = 0, -1
			*ev = append(*ev, Event{Actor: f.Slot, Kind: Poison, Target: -1, HP: 0, Dead: true, Status: StNone, Guardian: -1, Skill: "剧毒"})
			return c, false
		}
		if f.status[i] <= 0 {
			*ev = append(*ev, Event{Actor: f.Slot, Kind: Cure, Target: -1, HP: f.HP, Status: f.Status(), Guardian: -1})
			continue
		}
		switch i {
		case StIceArrow:
			f.iceLossThisTurn = f.professionIceLoss
			f.applyTurnIceLoss()
			f.showProfessionModifier(40, -f.professionIceLoss, ev)
		case StEncloseBurn:
			b.tickEncloseBurn(f, ev)
			if !f.Alive() {
				return c, false
			}
		case StEncloseFrost:
			f.tickEncloseFrost(ev)
		case StBloodWorms:
			b.tickProfessionWorms(f, ev)
			if !f.Alive() {
				return c, false
			}
		case StSars:
			b.tickSars(f, ev)
		case StPoison, StDeepPoison:
			// Compute_Down：(四项基本状态和 / 100 − 20) / 4，至少 1，最多扣到剩 1；骑着宠物时骑宠按自己的状态另外扣（也扣不死）
			down := poisonDown(f.Base, f.HP)
			pet := 0
			if f.riding() {
				pet = poisonDown(f.Ride.Base, f.Ride.HP)
				f.Ride.HP -= pet
				f.Ride.Sync()
			}
			if down > 0 || pet > 0 {
				f.HP -= down
				*ev = append(*ev, Event{Actor: f.Slot, Kind: Poison, Target: -1, Damage: down, PetDamage: pet, HP: f.HP, Status: f.Status(),
					Guardian: -1, RideHP: f.rideHP()})
			}
		case StConfusion:
			if !stunned && b.randi(1, 100) <= 80 {
				c = b.disorientedAttack(f, b.randi(0, 1))
			}
		case StInstigate:
			if !stunned && b.randi(1, 100) <= 80 {
				c = b.disorientedAttack(f, f.Side())
				f.guard, f.charge, f.com = false, -1, Attack
				f.applyInstigateLoss()
			}
		}
	}
	b.tickImprecate(f, ev)
	b.applyProfessionStatusRecovery(f, ev)
	if stunned {
		f.charge = -1
	}
	if stunned || f.entwineRound == b.Turn+1 {
		if stunStatus == StEncloseShock {
			stunStatus = f.Status()
		}
		*ev = append(*ev, Event{Actor: f.Slot, Kind: Stun, Target: -1, HP: f.HP, Status: stunStatus, Guardian: -1})
		return c, false
	}
	return c, true
}

// act 执行一个人这回合的行动。
func (b *Battle) act(f *Fighter, c Command, ev *[]Event) {
	name := ""
	if c.Skill != nil {
		name = c.Skill.Name
	}
	base := Event{Actor: f.Slot, Target: -1, HP: f.HP, Status: f.Status(), Guardian: -1, Skill: name}
	switch {
	case f.charge > 0:
		f.charge--
		e := base
		e.Kind, e.Skill = Charge, f.chargeN
		*ev = append(*ev, e)
		return
	case f.charge == 0:
		f.charge = -1
		f.Atk = f.modifiedAttack() + int(float64(f.FixAtk)*float64(f.chargeP)*0.01)
		b.attackSeq(f, f.chargeT, attackOpts{name: f.chargeN, encloseHit: true}, ev)
		return
	case f.hidden:
		f.hidden = false
		b.attackSeq(f, f.earthT, attackOpts{name: f.earthN, dmgMod: 1 + 0.01*float64(f.earthP), encloseHit: true}, ev)
		return
	}
	switch c.Kind {
	case Attack:
		b.skillAttack(f, c, ev)
	case Guard:
		e := base
		e.Kind = Guard
		*ev = append(*ev, e)
	case Escape:
		ok := b.escapeCheck(f)
		if ok {
			f.Escaped = true
			// BATTLE_Exit：玩家逃走时出场的宠物跟着离开
			if f.Player && f.Slot%SideOffset < 5 && b.F[f.Slot+5].Alive() {
				b.F[f.Slot+5].Escaped = true
			}
		} else {
			f.escapes++
		}
		e := base
		e.Kind, e.OK = Escape, ok
		*ev = append(*ev, e)
	case NoGuard:
		e := base
		e.Kind = NoGuard
		*ev = append(*ev, e)
	case Hide:
		f.hidden = true
		e := base
		e.Kind = Hide
		*ev = append(*ev, e)
	case Heal, Revive:
		b.support(f, c, ev)
	case UseItem:
		b.useItem(f, c, ev)
	case Magic:
		if c.Magic != nil {
			b.castMagic(f, c, ev)
		}
	case Profession:
		b.useProfessionSkill(f, c, ev)
	case PetSwap:
		b.petSwap(f, c, ev)
	case Capture:
		if c.CaptureOnly != nil && (!b.canTargetSlot(f, c.Target) || b.F[c.Target] != c.CaptureOnly) {
			base.Kind = None
			*ev = append(*ev, base)
			return
		}
		b.capture(f, c.Target, ev)
	default:
		e := base
		e.Kind = None
		*ev = append(*ev, e)
	}
}

type attackOpts struct {
	name     string
	hits     int     // 攻击次数（0 视为 1）
	div      float64 // 每下伤害除以这个数（连续攻击、狂暴攻击）
	dmgMod   float64 // 伤害倍率（一击必杀、地球一周），0 视为 1
	duckMod  int     // 目标闪避加成（一击必杀、狂暴攻击）
	status   int     // 附加的异常状态
	turns    int
	gbreak   int // 1 破除防御，2 破除防御之2
	drain    int // 吸血：伤害的百分比回到自己身上
	mpDamage int // MP 攻击：目标 MP 的百分比
	// skill2.go 的技能
	noCounter         bool    // 不会引起反击（只有普通攻击那一组 case 有反击，BATTLE_S_AttackDamage 等没有）
	criMod            float64 // 会心机率倍率（浴血狂袭 ×1.3），0 视为 1
	mercy             bool    // 手下留情：打不死对方（剩 1）
	tear              int     // 撕裂伤口：再加上对方缺的 HP 的 %
	modifyElem        int     // 强化攻击：对方有这个属性时伤害 +20%（地水火风 1..4，0 为没有）
	mdfyElem          int     // 属性转换：攻方属性当作只有这一种 100（1..4，0 为没有）
	fallRide          bool    // 落马术
	randomNext        bool    // 狂乱暴走：第二下起打对方随机的人
	retrace           bool    // 追迹攻击：首次被闪避才可能追打原目标
	shotTargets       []int   // Chestnut's preselected slots after the first shot.
	singleTarget      bool    // Not a BATTLE_CommandExec attack: a bow does not scatter (profession strikes).
	shootChestnuts    bool    // Render as a bow shot without changing the fighter's weapon.
	lightTake         string  // 穿透术 / 破镜重圆：对方的光镜守正好是这一种时，自己也得到一次
	noBarrier         bool    // 火线猎杀：不看光镜守（BATTLE_DamageSub_FIREKILL）
	explode           bool    // 爆裂攻击（PvP）
	tooth             bool    // E啮齿术（客户端画 SPR_tooth）
	roar              bool    // 狂狮怒吼（客户端画 CG_ICON_ROAR）
	combined          *comboImpact
	cavalryPetPercent int  // Seat attack's share for a live defending mount.
	summon            bool // A projected battle-model hit has no physical attacker in GMSV.
	summonPhysical    bool

	professionEnragePet bool
	// professionFirstHit is the strike battle_profession_attack_fun makes
	// itself: BATTLE_AttackSeq may read a guardian's stats, but the damage
	// lands on the selected fighter.
	professionFirstHit bool
	// noStatus marks a strike resolved outside BATTLE_Attack. Only that
	// function rolls the command's status and the suit's poison
	// (battle_event.c:2879).
	noStatus        bool
	encloseHit      bool
	fixedDefense    bool // Use WORKFIXTOUGH in place of the normal calculated defense.
	followUpPercent int  // Sonic and Regret scale the hit on the owner instead of applying Guard.
	skipItemWear    bool // A special attack settles item wear separately.
}

// icon 是攻击者头上要画的技能图示（Event.Icon）。
func (o attackOpts) icon() int {
	switch {
	case o.gbreak > 0:
		return 1
	case o.tooth:
		return 2
	case o.modifyElem > 0:
		return 2 + o.modifyElem
	case o.mdfyElem > 0:
		return 6 + o.mdfyElem
	case o.roar:
		return 11
	case o.explode:
		return 12
	}
	return 0
}

// statEvents 把技能参数里的 攻% / 防% / 敏% 变成能力变化的提示事件（原版 BD|…|4..6）。
func statEvents(f *Fighter, opt string, ev *[]Event) {
	for i, key := range []string{"攻%", "防%", "敏%"} {
		if v, ok := optNum(opt, key); ok && v != 0 {
			*ev = append(*ev, Event{Actor: f.Slot, Kind: StatChange, Target: f.Slot, Guardian: -1, HP: f.HP, Status: f.Status(), Stat: 38 + i, StatVal: v})
		}
	}
}

// attackSeq 是一次完整的攻击：可能连击几下，之后双方轮流反击。
func (b *Battle) attackSeq(a *Fighter, target int, o attackOpts, ev *[]Event) {
	if a.Weapon == data.ItemBow && !o.singleTarget && !o.randomNext && o.shotTargets == nil {
		b.bowAttackSeq(a, target, o, ev)
		return
	}
	hits := max(1, o.hits)
	t := b.pickTarget(a, target)
	if t == nil {
		*ev = append(*ev, Event{Actor: a.Slot, Kind: None, Target: -1, HP: a.HP, Status: a.Status(), Guardian: -1})
		return
	}
	first := len(*ev)
	cont := true
	var d *Fighter
	for n := 0; n < hits; n++ {
		if n > 0 {
			next := t.Slot
			if n-1 < len(o.shotTargets) {
				next = o.shotTargets[n-1]
			} else if o.randomNext {
				next = b.crazedTarget(t.Side())
			}
			if t = b.pickTarget(a, next); t == nil {
				break
			}
		}
		var e Event
		e, cont = b.attackOnce(a, t, o, false)
		d = b.F[e.Target]
		if g := e.Guardian; g >= 0 {
			d = b.F[g]
		}
		*ev = append(*ev, e)
		if n == 0 && o.retrace && e.Result == Dodge && b.randi(1, 100) < 80 {
			// GMSV uses FIXSTR for the new working attack and leaves the
			// first blow's counter eligibility in place.
			a.Atk = a.modifiedAttack() + a.modifiedAttack()/5
			followUp, _ := b.attackOnce(a, t, o, false)
			*ev = append(*ev, followUp)
		}
		if over, _ := b.Over(); over || !a.Alive() {
			cont = false
			break
		}
	}
	for i := first; i < len(*ev)-1; i++ {
		(*ev)[i].Combo = true
	}
	// 反击：守方先反击攻方，然后攻方再反击，最多 5 次
	for k := 0; k < 5 && cont && d != nil && !o.noCounter; k++ {
		x, y := d, a
		if k%2 == 1 {
			x, y = a, d
		}
		var e Event
		var ok bool
		if e, ok, cont = b.counter(x, y); !ok {
			break
		}
		*ev = append(*ev, e)
	}
}

// bowAttackSeq is the bow branch of BATTLE_CommandExec's attack loop. The
// list comes from BATTLE_TargetListSet (battle/battle.c:8863, 8222-8248).
// With no live entry among the first ten the bow does nothing (9403-9414).
// The loop starts at entry 0 and walks the list (9473-9518): a dead or
// missing entry is skipped without a shot or a count, the run ends after
// attack_max shots, when the attacker falls, at the first -1 (including the
// attacker's own slot), or when either side has no one left. Bows have no
// counter (CounterTbl row 5), so only the last struck fighter is kept.
func (b *Battle) bowAttackSeq(a *Fighter, target int, o attackOpts, ev *[]Event) {
	hits := max(1, o.hits)
	list := b.bowTargetList(a, target)
	found := false
	for _, slot := range list[:2*SideOffset] {
		if slot != a.Slot && b.bowTargetOK(slot) {
			found = true
			break
		}
	}
	none := Event{Actor: a.Slot, Kind: None, Target: -1, HP: a.HP, Status: a.Status(), Guardian: -1}
	if !found {
		*ev = append(*ev, none)
		return
	}
	first := len(*ev)
	shots := 0
	for k := 0; ; {
		if slot := list[k]; b.bowTargetOK(slot) {
			t := b.F[slot]
			e, _ := b.attackOnce(a, t, o, false)
			*ev = append(*ev, e)
			// _PETSKILL_RETRACE (9485-9499) runs after every effective shot: a dodged
			// arrow has an 80% follow-up on the same entry, with the working attack
			// set to FIXSTR * 1.2 for the rest of the volley.
			if o.retrace && e.Result == Dodge && b.randi(1, 100) < 80 {
				a.Atk = a.modifiedAttack() + a.modifiedAttack()/5
				followUp, _ := b.attackOnce(a, t, o, false)
				*ev = append(*ev, followUp)
			}
			if shots++; shots >= hits || !a.Alive() {
				break
			}
		}
		k++
		if list[k] < 0 {
			break
		}
		if over, _ := b.Over(); over {
			break
		}
	}
	if len(*ev) == first {
		*ev = append(*ev, none)
		return
	}
	for i := first; i < len(*ev)-1; i++ {
		(*ev)[i].Combo = true
	}
}

func (b *Battle) canTargetSlot(a *Fighter, slot int) bool {
	return slot >= 0 && slot < Slots && b.F[slot].Alive() && !b.F[slot].hidden && slot != a.Slot
}

// pickTarget：指定的目标还在就打它，否则改打对方随机一个（BATTLE_TargetAdjust / BATTLE_DefaultAttacker）。
func (b *Battle) pickTarget(a *Fighter, slot int) *Fighter {
	if b.canTargetSlot(a, slot) {
		return b.F[slot]
	}
	cand := b.targetable(1 - a.Side())
	if len(cand) == 0 {
		return nil
	}
	return b.F[cand[b.randi(0, len(cand)-1)]]
}

// attackOnce 是 BATTLE_Attack 的一下：闪避判定 → 守护者替挡 → 会心 / 普通伤害 → 防御 → 扣血、叫醒、附加异常状态。
// 返回事件与"之后能否反击"（会心、对方防御、对方倒下时不能）。
func (b *Battle) attackOnce(a, d *Fighter, o attackOpts, isCounter bool) (Event, bool) {
	if o.combined != nil {
		// The Joint caller can still settle accumulated damage on this hit.
		return b.resolveAttackOnce(a, d, o, isCounter)
	}
	before := b.readRideStates()
	e, cont := b.resolveAttackOnce(a, d, o, isCounter)
	e.RideUpdates = b.changedRides(before)
	return e, cont
}

func (b *Battle) resolveAttackOnce(a, d *Fighter, o attackOpts, isCounter bool) (Event, bool) {
	e := Event{Actor: a.Slot, Kind: Attack, Target: d.Slot, Guardian: -1, Skill: o.name}
	if isCounter {
		e.Kind = Counter
	} else {
		e.Shoot = shootKind(a.Weapon)
		if o.shootChestnuts {
			e.Shoot = 1
		}
		e.Icon = o.icon()
	}
	cont := true
	if d.Pet && d.Slot-5 == a.Slot {
		d.AIDelta += aiFixSekkan // 主人打自己的宠物
	}
	if o.combined == nil && (b.duck(a, d, o.duckMod) || d.Suit.Dodge > 0 && b.Rnd.IntN(100) < d.Suit.Dodge) {
		e.Result, e.HP, e.Status, e.ActorHP = Dodge, d.HP, d.Status(), a.HP
		return e, cont
	}
	originalTarget := d
	if !isCounter && o.combined == nil && !a.throwing() {
		if g, ok := b.guardian[d.Slot]; ok {
			gf := b.F[g]
			if g != d.Slot && gf.Alive() && !gf.hidden && gf.canMove() &&
				gf.status[StConfusion] <= 0 && gf.status[StInstigate] <= 0 && !gf.ProfessionCharging() && gf != a {
				d = gf
				e.Guardian = g
			}
		}
	}
	criPer := b.criticalPer(a, d)
	if o.criMod > 0 {
		criPer = int(float64(criPer) * o.criMod)
	}
	critical := b.Rnd.IntN(10000)+1 < criPer
	dmg := b.damageWithDefense(a, d, o.fixedDefense, o.mdfyElem)
	if critical {
		if a.Weapon != data.ItemBow {
			dmg += criticalDamageBonus(a, d)
		}
		e.Result = Critical
		cont = false
		if a.Player && b.OnProfessionPractice != nil {
			b.OnProfessionPractice(a, PracticeProfessionWeapon)
		}
	} else {
		e.Result = Normal
	}
	guarding := o.followUpPercent == 0 && d.guard && d.status[StConfusion] <= 0
	switch {
	case o.gbreak == 1:
		if !guarding {
			dmg, e.Result = 0, Miss // 破除防御只对防御中的对手有效
		}
	case o.gbreak == 2:
		if guarding {
			dmg = int(float64(dmg) * 1.3)
		} else {
			dmg = int(float64(dmg) * 0.7)
		}
	case o.followUpPercent != 0:
		dmg = dmg * o.followUpPercent / 100
	case guarding:
		dmg = b.guardAdjust(dmg)
	}
	if guarding {
		cont = false
		e.Guarded = true
	}
	if dmg < 1 && o.gbreak != 1 {
		dmg = b.randi(0, 1)
	}
	if d.Parry > 0 && !d.ProfessionCharging() && d.canAvoidPhysicalHit() && b.randi(1, 1000) <= min(d.Parry, 700) {
		dmg, e.Result, cont = dmg/10, Parried, true
		if d.Player && b.OnProfessionPractice != nil {
			b.OnProfessionPractice(d, PracticeProfessionParry)
		}
	}
	if dmg == 0 {
		e.Result = Miss
		switch {
		case e.Guardian >= 0:
			e.Result, dmg = Normal, 1
		case guarding && o.gbreak != 1:
			e.Result = AllGuard
		}
	}
	if o.dmgMod > 0 {
		dmg = int(float64(dmg) * o.dmgMod)
	}
	if isCounter && dmg > 0 {
		dmg = max(1, int(float64(dmg)*0.75))
	}
	if o.div > 1 && dmg > 0 {
		dmg = max(1, int(float64(dmg)/o.div))
	}
	barrier := d.hasDamageReaction()
	if o.tear > 0 && d.Side() != a.Side() && !barrier {
		// 撕裂伤口（BATTLE_S_AttackDamage）：加上对方（与骑宠）缺的 HP 的 %；对方满血时整下没有伤害
		lost := d.MaxHP - d.HP
		if d.riding() {
			lost += d.Ride.MaxHP - d.Ride.HP
		}
		if bonus := lost * o.tear / 100; bonus <= 0 {
			dmg = 0
		} else {
			dmg += bonus
			if e.Result == Miss || e.Result == AllGuard {
				e.Result = Normal
			}
		}
	}
	if o.modifyElem > 0 && dmg > 0 && !barrier {
		// BATTLE_S_Modifyattack：对方有这个属性时 +20%（第二项是整数除法，ModNum ≥ 96 时才可能多加一倍）
		if n := d.Attr[o.modifyElem-1]; n > 0 {
			dmg += int(float64(dmg) * (0.20 + float64(b.Rnd.IntN(n+5)/100)))
		}
	}
	if o.professionFirstHit || o.professionEnragePet {
		// BATTLE_AttackSeq may read the guardian's defenses, but
		// battle_profession_attack_fun applies the result to the selected
		// fighter (battle_event.c:8216-8226).
		d, e.Guardian = originalTarget, -1
	}
	if o.professionEnragePet && dmg >= d.HP {
		dmg = 0
	}
	if o.mercy && dmg >= d.HP {
		dmg = max(0, d.HP-1) // BATTLE_DamageSub 的 SHOWMERCY
	}
	if o.combined != nil {
		dmg = max(1, dmg)
		if e.Result == Miss || e.Result == AllGuard {
			e.Result = Normal
		}
	}
	if o.cavalryPetPercent != 0 {
		return b.finishProfessionCavalry(a, d, dmg, o.cavalryPetPercent, e), false
	}
	trapsHit := !o.noBarrier && d.Vanish == 0 && d.Absorb == 0 && d.Reflect == 0 &&
		d.professionTrapTurns > 0 && !a.throwing()
	var needleHit, attackerMounted bool
	if o.lightTake != "" && dmg > 0 {
		b.lightTake(a, d, o.lightTake)
	}
	// 守 / 光 / 镜的精灵（BATTLE_DamageSub 的 react）：无效 > 吸收 > 反射，各用掉一次；投掷类武器不会被反射
	switch {
	case o.noBarrier:
	case dmg > 0 && d.Vanish > 0:
		d.Vanish--
		dmg, e.Result = 0, Vanished
		// BATTLE_DamageSub still drops the rider of a ride pet with no HP.
		e.Fall = d.unseatDeadMount()
	case dmg > 0 && d.Absorb > 0:
		d.Absorb--
		d.HP = min(d.MaxHP, d.HP+dmg)
		e.Result, e.Damage, e.HP, e.Status, e.ActorHP = Absorbed, dmg, d.HP, d.Status(), a.HP
		return e, false
	case dmg > 0 && d.Reflect > 0 && !a.throwing():
		d.Reflect--
		a.HP -= dmg
		e.recordAttackerWake(a)
		if a.HP <= 0 {
			a.HP, a.KilledBy = 0, d.Slot
		}
		e.Fall = a.unseatDeadMount() // the reflected blow lands on the attacker
		e.Result, e.Damage, e.HP, e.Status, e.ActorHP = Reflected, dmg, d.HP, d.Status(), a.HP
		return e, false
	case dmg > 0 && trapsHit:
		springProfessionTrap(a, d, &e)
		return e, false
	case dmg > 0 && d.acupuncture && !a.throwing() && (!o.summon || o.summonPhysical):
		needleHit, attackerMounted, cont = true, a.riding(), false
		d.acupuncture = false
		dmg += dmg % 2
		if !o.summon {
			e.Recoil = a.needleRecoil(d, dmg)
		}
	}
	if dmg > 0 {
		d.status[StSleep] = 0 // BATTLE_DamageWakeUp only applies after resolving the reaction.
	}
	if dmg > 0 && b.OnHit != nil && !o.skipItemWear {
		b.OnHit(a, d, dmg)
	}
	// GMSV BATTLE_Combo settles needle skin immediately via BATTLE_DamageSub
	// (battle_event.c:5383-5395), outside the deferred combo damage.
	if o.combined != nil && !needleHit {
		o.combined.add(d, dmg, &e)
		e.HP, e.Status, e.ActorHP, e.RideHP = d.HP, d.Status(), a.HP, d.rideHP()
		return e, false
	}
	explode := o.explode && dmg > 0 && d.Side() != a.Side()
	if explode {
		// BATTLE_S_Explode（PvP）：打中就扣对方一半的 HP、自己剩 1，落马检定点数固定为 100
		dmg = max(1, d.HP/2)
		a.HP = 1
		e.ActorHP = a.HP
		if d.mounted() && 100 > 50+d.EquippedMagic.Dismount {
			d.Ride.Fell, e.Fall = true, true
		}
	}
	full := dmg // 分给骑宠之前的整下伤害（击飞的判定用它）
	if needleHit {
		// The original tests the attacking player's mount before attempting
		// to divide the defender's damage. Battle pets are normally unmounted.
		if attackerMounted && d.riding() {
			dmg, e.PetDamage = d.needleDamageSplit(dmg)
			e.Fall = d.applyNeedleMountDamage(e.PetDamage)
		}
	} else if dmg > 0 && !explode {
		e.PetDamage, e.Fall = d.rideSplit(&dmg)
	}
	// 落马术（BATTLE_S_FallGround）：打中、没有光镜守、不是自己人时 RAND(0,100) > 50 就落马
	if o.fallRide && dmg > 0 && d.Side() != a.Side() && d.mounted() && b.randi(0, 100) > 50+d.EquippedMagic.Dismount {
		d.Ride.Fell, e.Fall = true, true
	}
	d.HP -= dmg
	overkill := max(0, -d.HP)
	if d.HP <= 0 {
		d.HP, e.Dead, cont = 0, true, false
		d.KilledBy, d.KilledRide = a.Slot, a.riding() || attackerMounted
	}
	// BATTLE_DamageSub calculates flight from the full hit or accumulated overkill.
	// BATTLE_DefDieType only emits flight if the fighter actually ran out of HP.
	if full > 0 && !o.professionEnragePet && d.Sprite != 101813 && d.Sprite != 101814 {
		threshold := 6*d.MaxHP + 100
		flight := 0
		if full*5 >= threshold {
			flight = 2
		} else if overkill > 0 {
			d.ultimate += overkill
			if d.ultimate*5 >= threshold {
				flight = 1
			}
		}
		if flight > 0 {
			d.ultimate = 0
			if e.Dead {
				e.Fly, d.Flown = flight, true
			}
		}
	}
	status, turns, statusOffset := o.status, o.turns, 30
	if status == StNone && a.Suit.Poison > 0 {
		status, turns, statusOffset = StPoison, 3, a.Suit.Poison
	}
	if dmg > 0 && status > StNone && d.HP > 0 && !o.noStatus && o.combined == nil && b.statusChance(a, d, status, statusOffset, 40, 2) {
		d.status[status] = turns + 1
		if status == StSars {
			d.sarsSource = true
		}
	}
	if o.encloseHit && dmg > 0 && a.Player && d.Alive() {
		b.applyEncloseHit(a, d)
	}
	if dmg > 0 && o.drain > 0 {
		a.HP = min(a.MaxHP, a.HP+dmg*o.drain/100)
	}
	if dmg > 0 && o.mpDamage > 0 && d.Player && d.MP > 0 {
		e.MPDamage = d.MP * o.mpDamage / 100
		d.MP -= e.MPDamage
	}
	e.Damage, e.HP, e.Status, e.ActorHP = dmg, d.HP, d.Status(), a.HP
	e.RideHP = d.rideHP()
	return e, cont
}

// counter 是 BATTLE_Counter：x 反击 y。x 这回合必须是攻击或不防守战法；没击中就结束反击。
// 返回事件、是否发生、之后能否继续反击。
func (b *Battle) counter(x, y *Fighter) (Event, bool, bool) {
	if !x.Alive() || !y.Alive() || (x.com != Attack && x.com != NoGuard) {
		return Event{}, false, false
	}
	if !b.counterCheck(x, y) {
		return Event{}, false, false
	}
	e, cont := b.attackOnce(x, y, attackOpts{}, true)
	if e.Result == Miss {
		return Event{}, false, false
	}
	return e, true, cont
}

// counterCheck 是 BATTLE_CounterCheckPlayer / Pet 的机率。
func (b *Battle) counterCheck(a, d *Fighter) bool {
	at, df := float64(a.Quick), float64(d.Quick)
	div, root := counterPara, true
	switch {
	case a.Enemy() && d.Pet:
		div, root = 10, false
	case a.Pet && d.Enemy():
		df *= 0.8
	case !a.Player && d.Player:
		div, root = 10, false
	case a.Player && !d.Player:
		df *= 0.6
	}
	big, small, wari := at, df, 1.0
	if df > at {
		big, small = df, at
		if big <= 0 {
			wari = 0
		} else {
			wari = small / big
		}
	}
	work := math.Max(0, (big-small)/div)
	per := work
	if root {
		per = math.Sqrt(work)
	}
	per *= wari
	if a.Player {
		tbl := counterTable(a.Weapon, d.Weapon)
		if tbl == 0 {
			return false // 投掷类武器不会反击，也不会被反击
		}
		per = per*float64(tbl)*0.1 + float64(a.Luck+a.Suit.Counter)
		if per*100 <= 0 {
			return false
		}
		return float64(b.Rnd.IntN(10000)+1) < per*100
	}
	per = math.Min(100, per+float64(a.ctrMod))
	if per <= 0 {
		per = 0.01
	}
	return float64(b.Rnd.IntN(10000)+1) <= per*100
}

// statusCheck 是 BATTLE_StatusAttackCheck：已有异常状态就不会再中；麻痹固定 20% − 抗性；
// 其余为 30 + 等级差×2（±40 以内）+ 攻方运气 − 抗性 − 体力占比/0.25×10，最多 80%。
func (b *Battle) statusCheck(a, d *Fighter, st int) bool { return b.statusChance(a, d, st, 30, 40, 2) }

// statusChance 是 BATTLE_StatusAttackCheck(攻, 守, 状态, PerOffset, Range, Bai)：
// 物理攻击附带的是 (30, 40, 2)，咒术、道具与沉默 / 魔障 / 虚弱等技能是 (成, 30, 1.0)。
func (b *Battle) statusChance(a, d *Fighter, st int, offset, rng int, bai float64) bool {
	if d.Status() != StNone || d.professionWard.turns > 0 {
		return false
	}
	threshold := b.statusThreshold(a, d, st, offset, rng, bai)
	return b.randi(1, 100) < threshold
}

func (b *Battle) statusThreshold(a, d *Fighter, st, offset, rng int, bai float64) int {
	var per float64
	if st == StParalysis {
		per = math.Max(0, float64(20-d.Resist[st]))
	} else {
		sum := d.Base[0] + d.Base[1] + d.Base[2] + d.Base[3]
		vit := 0.0
		if sum > 0 {
			ratio := d.Base[0] / sum
			if st == StSars {
				ratio = (1 - ratio) * 0.9
			}
			vit = ratio / 0.25 * 10
		}
		if st == StSars && d.sarsSource {
			offset--
		}
		lv := 0.0
		if !b.PvP {
			lv = float64(int(float64(a.Level-d.Level) * bai))
			lv = math.Max(-float64(rng), math.Min(float64(rng), lv))
		}
		luck := 0
		if a.Player {
			luck = a.Luck
		}
		per = float64(offset) + lv + float64(luck) - float64(d.Resist[st]+d.Suit.StatusResist) - vit
		switch st {
		case StWeaken:
			per -= float64(d.EquippedMagic.Weakness + d.Suit.WeakenResist)
		case StBarrier:
			per -= float64(d.EquippedMagic.Barrier)
		case StNocast:
			per -= float64(d.EquippedMagic.Silence)
		}
		per = math.Min(80, per)
	}
	return int(per)
}

// duck 是 BATTLE_DuckCheck：防御中、不能动时不会闪避；敌人打玩家时攻方敏捷 × 0.6，玩家打敌人时守方敏捷 × 0.6。
// mod 是攻方技能的加成（一击必杀等降低命中），攻方酒醉时再加 20..30。
func (b *Battle) duck(a, d *Fighter, mod int) bool {
	if !d.canAvoidPhysicalHit() {
		return false
	}
	// 闪避术（BATTLE_CheckMySkillDuck）：rand()%100 <= 机率 就闪开
	if d.skillDuck > 0 && b.Rnd.IntN(100) <= d.duckP {
		return true
	}
	at, df := float64(a.Quick), float64(d.Quick)
	luck := 0.0
	if d.Player {
		luck = float64(d.Luck)
	}
	switch {
	case a.Enemy() && d.Pet:
		at *= 0.8
	case !a.Enemy() && d.Pet:
		df *= 0.8
	case !a.Player && d.Player:
		at *= 0.6
	case a.Player && !d.Player:
		df *= 0.6
	}
	big, small, wari := df, at, 1.0
	if at > df {
		big, small = at, df
		if big <= 0 {
			wari = 0
		} else {
			wari = small / big
		}
	}
	work := math.Max(0, (big-small)/kawashiPara)
	per := math.Sqrt(work)*wari + luck + float64(mod)
	if a.Weapon == data.ItemBow {
		per += 20 // 弓箭容易被闪开
	}
	if a.status[StDrunk] > 0 {
		per += b.rand(20, 30)
	}
	per += float64(d.duckMod)
	per = math.Min(per*100, duckMaxRate*100)
	if per <= 0 {
		per = 1
	}
	if hitBonus := a.HitBonus + a.professionHit; a.Player && hitBonus != 0 {
		// GMSV applies the hit adjustment after the dodge cap. The C RAND
		// calculation also accepts reversed endpoints for a negative modifier.
		hit := float64(hitBonus)
		lo, hi := hit*0.8, hit*1.2
		per = max(0, per-lo-float64(int((hi-lo+1)*b.Rnd.Float64())))
	}
	if d.ProfessionDodge > 0 {
		per = float64(int(per) * (100 + d.ProfessionDodge) / 100)
	}
	if a.professionChaos {
		per *= 1.4
	}
	dodged := float64(b.Rnd.IntN(10000)+1) <= per
	if dodged && d.Player && b.OnProfessionPractice != nil {
		b.OnProfessionPractice(d, PracticeProfessionDodge)
	}
	return dodged
}

func (f *Fighter) canAvoidPhysicalHit() bool {
	return !f.guard && f.canMove() && !f.hasDamageReaction()
}

func (f *Fighter) hasDamageReaction() bool {
	return f.Vanish > 0 || f.Absorb > 0 || f.Reflect > 0 || f.professionTrapTurns > 0 || f.acupuncture
}

// criticalPer 是 BATTLE_CriticalCheckPlayer 的机率（万分比）。没有装备，At_Soubi 为 0。
func (b *Battle) criticalPer(a, d *Fighter) int {
	at, df := float64(a.Quick), float64(d.Quick)
	luck := 0.0
	if a.Player {
		luck = float64(a.Luck)
	}
	div, root := criticalPara, true
	switch {
	case a.Pet && d.Enemy():
		df *= 0.8
	case a.Enemy() && d.Pet:
		div, root = 10.0, false
	case !a.Player && d.Player:
		div, root = 10.0, false
	case a.Player && !d.Player:
		df *= 0.6
	}
	big, small, wari := at, df, 1.0
	if df > at {
		big, small = df, at
		if big <= 0 {
			wari = 0
		} else {
			wari = small / big
		}
	}
	work := math.Max(0, (big-small)/div)
	per := work
	if root {
		per = math.Sqrt(work)
	}
	per = (per*wari + luck) * 100
	if per < 0 {
		per = 1
	}
	return int(math.Min(per, 10000))
}

// damage 是 BATTLE_DamageCalc。石化的目标防御力 ×2。
func (b *Battle) damage(a, d *Fighter) int {
	return b.damageWithDefense(a, d, false, 0)
}

func (b *Battle) damageWithDefense(a, d *Fighter, fixedDefense bool, offenseElement int) int {
	attack := a.rideAtk()
	defense := d.rideDef() * 0.70    // _BATTLE_NEWPOWER
	if d.magStatus == magSuperWall { // 铁壁（_MAGIC_SUPERWALL）：防御 +(n + rand%20)%
		defense += defense * float64(d.magN+b.Rnd.IntN(20)) / 100
	}
	if d.Enemy() {
		defense += (defense*float64(b.Rnd.IntN(10)) + 2) / 100 // _NPCENEMY_ADDPOWER
	}
	if a.Enemy() {
		attack += (attack*float64(b.Rnd.IntN(10)) + 2) / 100
	}
	if d.status[StStone] > 0 {
		defense *= 2
	}
	if fixedDefense {
		defense = float64(d.modifiedDefense())
	}
	defense = a.PhysicalEquipment.adjustDefense(defense)
	var dmg int
	switch {
	case defense <= attack && attack < defense*8.0/7.0:
		dmg = int(b.rand(0, attack/16))
	case defense > attack:
		dmg = int(b.rand(0, 1))
	default:
		k0 := b.rand(0, attack/8) - attack/16
		dmg = int((attack-defense)*2.0 + k0)
	}
	extra := 0
	if a.OtherDamage != 0 || d.OtherDefense != 0 {
		extra = int(rollPhysicalEquipment(a.OtherDamage, b.Rnd.Float64()) -
			rollPhysicalEquipment(d.OtherDefense, b.Rnd.Float64()))
	}
	return b.scalePhysicalDamage(a, d, dmg, extra, offenseElement)
}

func (b *Battle) scalePhysicalDamage(a, d *Fighter, dmg, extra, offenseElement int) int {
	baseAttack, baseDefense := a.physicalAttrs(), d.physicalAttrs()
	attackAttr, defenseAttr := baseAttack, baseDefense
	if offenseElement > 0 {
		attackAttr = [4]int{}
		attackAttr[offenseElement-1] = 100
	}
	attackNone := max(0, attrRemainder(attackAttr))
	defenseNone := max(0, attrRemainder(defenseAttr))
	if a.battleProperty {
		attackAttr = counterAttributes(baseDefense)
		attackNone = attrRemainder(attackAttr)
	}
	if d.battleProperty {
		defenseAttr = counterAttributes(baseAttack)
		defenseNone = attrRemainder(defenseAttr)
	}
	dmg = attrAdjustN(attackAttr, attackNone, defenseAttr, defenseNone, dmg)
	dmg = int(float64(dmg) * b.fieldPower(attackAttr) / b.fieldPower(defenseAttr))
	if element := d.ProfessionBoundary(); element != 0 {
		// The reference checks that the ward is present, then reads the
		// attacker's original working attribute, not its ward's strength.
		dmg = dmg * (200 - max(0, a.Attr[element-1])) / 200
	}
	return max(0, dmg+extra) * DamageCalcRate / 100
}

// EstimatePropertyForm previews the physical affinity callback without
// installing it on the live pet. Recasting an active callback has no benefit.
func (f *Fighter) EstimatePropertyForm() (Fighter, bool) {
	if f.battleProperty {
		return Fighter{}, false
	}
	adapted := *f
	adapted.battleProperty = true
	return adapted, true
}

// EstimateNormalHit uses the midpoint of the native physical damage roll.
// It is a planning estimate before dodge, critical hits and this turn's guard.
func (b *Battle) EstimateNormalHit(a, d *Fighter) int {
	if !a.Alive() || !d.Alive() || !a.canMove() {
		return 0
	}
	atk, def := a.rideAtk(), d.rideDef()*.70
	if a.Enemy() {
		atk = atk*1.045 + .02
	}
	if d.Enemy() {
		def = def*1.045 + .02
	}
	if d.magStatus == magSuperWall {
		def *= 1 + float64(d.magN+10)/100
	}
	if d.status[StStone] > 0 {
		def *= 2
	}
	def = a.PhysicalEquipment.adjustDefense(def)
	dmg := 1
	switch {
	case def > atk:
	case atk < def*8.0/7.0:
		dmg = int(atk / 32)
	default:
		dmg = int((atk - def) * 2)
	}
	extra := int(rollPhysicalEquipment(a.OtherDamage, 0.5) - rollPhysicalEquipment(d.OtherDefense, 0.5))
	return max(1, b.scalePhysicalDamage(a, d, dmg, extra, 0))
}

// PhysicalEquipment holds the combatant's work values from ITEM_equipEffect.
type PhysicalEquipment struct {
	OtherDamage, OtherDefense, NeglectGuard int
}

func (e PhysicalEquipment) adjustDefense(defense float64) float64 {
	if e.NeglectGuard <= 1 {
		return defense
	}
	return defense * float64(1-float32(e.NeglectGuard)/100)
}

// The C RAND macro keeps its fractional lower endpoint and accepts reversed
// bounds for negative modifiers. The caller truncates only after subtraction.
func rollPhysicalEquipment(value int, roll float64) float64 {
	lo := float64(value) * 0.3
	return lo + float64(int((float64(value)-lo+1)*roll))
}

// fieldPower 是 BATTLE_FieldAttAdjust：有战场属性时，那一种属性越高越有利（0.5 + 属性 × 强度 / 10000 × 0.5），没有时 0.5。
func (b *Battle) fieldPower(attr [4]int) float64 {
	if b.fieldAttr < 1 || b.fieldAttr > 4 {
		return 0.5
	}
	return 0.5 + float64(attr[b.fieldAttr-1])*float64(b.fieldPow)*0.01*0.01*0.5
}

// criDamage 是 BATTLE_CriDamageCalc：普通伤害 + 守方防御力 × 攻方等级 / 守方等级 × 0.5。
func (b *Battle) criDamage(a, d *Fighter) int {
	return b.damage(a, d) + criticalDamageBonus(a, d)
}

func criticalDamageBonus(a, d *Fighter) int {
	lv := 1.0
	if d.Level > 0 {
		lv = float64(a.Level) / float64(d.Level)
	}
	return int(float64(d.Def) * lv * 0.5)
}

// guardAdjust 是 BATTLE_GuardAdjust：原版防御时伤害随机减为 0%..50%（25% 的机会完全挡掉）。
// H5 改成只减伤、不会完全格挡：原版 0% 的那一档改成 10%，而且至少 1 点（AllGuard 只剩破除防御等特殊情况会出现）。
func (b *Battle) guardAdjust(dmg int) int {
	r := b.randi(1, 100)
	rate := 0.5
	switch {
	case r <= 25:
		rate = 0.1
	case r <= 50:
		rate = 0.1
	case r <= 70:
		rate = 0.2
	case r <= 85:
		rate = 0.3
	case r <= 95:
		rate = 0.4
	}
	return max(1, int(float64(dmg)*rate))
}

func attrRemainder(attr [4]int) int {
	none := 100
	for _, value := range attr {
		none -= max(0, value)
	}
	return none
}

// The reference reads the other fighter's normal properties for each hit.
// It rotates their properties to the elements that counter them.
func counterAttributes(other [4]int) [4]int {
	return [4]int{other[1], other[2], other[3], other[0]}
}

// AttrFactor is BATTLE_AttrCalc's multiplier for a normal hit from a side
// with attack elements on a side with defense elements (地水火风 0..100),
// without battle properties or field elements. Planning estimates use it.
func AttrFactor(attack, defense [4]int) float64 {
	const scale = 10000
	return float64(attrAdjustN(attack, max(0, attrRemainder(attack)), defense, max(0, attrRemainder(defense)), scale)) / scale
}

// attrAdjustN applies BATTLE_AttrCalc. The physical property callback may
// pass a negative neutral remainder when the other side's elements exceed 100.
func attrAdjustN(at [4]int, atNone int, df [4]int, dfNone int, dmg int) int {
	pow := func(a [4]int, n int) (earth, water, fire, wind, none float64) {
		return float64(max(0, a[0])), float64(max(0, a[1])), float64(max(0, a[2])), float64(max(0, a[3])), float64(n)
	}
	const up, same, down = 1.5, 1.0, 0.6
	ae, aw, af, ai, an := pow(at, atNone)
	de, dw, dfi, di, dn := pow(df, dfNone)
	d := float64(dmg)
	ae, aw, af, ai, an = ae*d, aw*d, af*d, ai*d, an*d
	fire := af*dn*up + af*dfi*same + af*dw*down + af*de*same + af*di*up
	water := aw*dn*up + aw*dfi*up + aw*dw*same + aw*de*down + aw*di*same
	earth := ae*dn*up + ae*dfi*same + ae*dw*up + ae*de*same + ae*di*down
	wind := ai*dn*up + ai*dfi*down + ai*dw*same + ai*de*up + ai*di*same
	none := an*dn*same + an*dfi*down + an*dw*down + an*de*down + an*di*down
	return int((fire + water + earth + wind + none) / (100 * 100))
}

// escapeCheck 是 BATTLE_EscapeCheck：运气决定基础机率，敌人平均等级比自己高越多越难逃。
func (b *Battle) escapeCheck(f *Fighter) bool {
	if b.PvP {
		return true // BATTLE_EscapeCheck：P_vs_P 一定逃得掉
	}
	luck := 1
	if f.Player {
		luck = min(5, max(1, f.Luck))
	} else {
		switch f.Rare {
		case 0:
			luck = 1
		case 1:
			luck = 3
		default:
			luck = 5
		}
	}
	cnt := f.escapes + 1
	lv, n := 0, 0
	for _, i := range b.alive(1 - f.Side()) {
		lv += b.F[i].Level
		n++
	}
	esc := 100
	if n > 0 {
		lv /= n
		diff := 2 * (lv - f.Level)
		switch {
		case luck >= 5:
			esc = 95 * cnt
		case luck >= 4:
			esc = 60*cnt - diff
		case luck >= 3:
			esc = 50*cnt - diff
		case luck >= 2:
			esc = 40*cnt - diff
		default:
			esc = 30*cnt - diff
		}
	}
	esc = max(1, esc)
	return b.randi(1, 100) < esc
}

// tactic 读出行动方针里某一项的数值，如 "at:10;1;1" 的 at → [10 1 1]。
func tactic(opt, key string, n int) []int {
	out := make([]int, n)
	for _, part := range strings.Split(opt, "|") {
		k, v, ok := strings.Cut(part, ":")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}
		for i, s := range strings.Split(v, ";") {
			if i >= n {
				break
			}
			out[i], _ = strconv.Atoi(strings.TrimSpace(s))
		}
	}
	return out
}

// enemyAI 是 BATTLE_ai_normal：按 at/gu/ma/es/wa 的权重随机决定攻击、防御、逃跑或用第几个技能。
// 攻击与技能的目标：at 第二项 1 全部 / 2 只打人物 / 3 只打宠物（找不到时改为全部）；第三项 1 随机 / 2 HP 最高 / 3 HP 最低。
// 魔法（ma）还没有实现，抽到时改为普通攻击。
func (b *Battle) enemyAI(f *Fighter) Command {
	at := tactic(f.Tactics, "at", 3)
	gu := tactic(f.Tactics, "gu", 1)
	switch {
	case b.NoEnemyGuard:
		gu[0] = 0
	case b.GuardScale > 0 && b.GuardScale != 1:
		gu[0] = int(math.Round(float64(gu[0]) * b.GuardScale))
	}
	ma := tactic(f.Tactics, "ma", 1)
	es := tactic(f.Tactics, "es", 1)
	wa := tactic(f.Tactics, "wa", 7)
	total := at[0] + gu[0] + ma[0] + es[0]
	for _, w := range wa {
		total += w
	}
	kind, skill := Attack, -1
	if total > 0 {
		r := b.randi(0, total-1)
		switch {
		case at[0] != 0 && r < at[0]:
		case gu[0] != 0 && r < at[0]+gu[0]:
			kind = Guard
		case ma[0] != 0 && r < at[0]+gu[0]+ma[0]:
		case es[0] != 0 && r < at[0]+gu[0]+ma[0]+es[0]:
			kind = Escape
		default:
			acc := at[0] + gu[0] + ma[0] + es[0]
			for i, w := range wa {
				acc += w
				if w != 0 && r < acc {
					skill = i
					break
				}
			}
		}
	}
	if kind != Attack {
		return Command{Kind: kind}
	}
	targets := func(filter int) []int {
		var out []int
		for _, i := range b.targetable(1 - f.Side()) {
			p := b.F[i].Player && i%SideOffset < 5
			if filter == 2 && !p || filter == 3 && p {
				continue
			}
			out = append(out, i)
		}
		return out
	}
	cand := targets(at[1])
	if len(cand) == 0 {
		cand = targets(1)
	}
	if len(cand) == 0 {
		return Command{Kind: None}
	}
	t := cand[0]
	switch at[2] {
	case 2, 3:
		for _, i := range cand[1:] {
			if at[2] == 2 && b.F[i].HP > b.F[t].HP || at[2] == 3 && b.F[i].HP < b.F[t].HP {
				t = i
			}
		}
	default:
		t = cand[b.randi(0, len(cand)-1)]
	}
	c := Command{Kind: Attack, Target: t}
	if skill >= 0 {
		c.Skill = f.Skills[skill]
	}
	return c
}

// poisonDown 是 Compute_Down 的一份：(四项基本状态和 / 100 − 20) / 4，至少 1，最多扣到剩 1。
func poisonDown(base [4]float64, hp int) int {
	down := max(1, int((base[0]+base[1]+base[2]+base[3])/100-20)/4)
	return max(0, min(down, hp-1))
}
