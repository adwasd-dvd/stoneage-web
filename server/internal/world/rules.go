package world

import "time"

// Rules 是 config.yaml 的 rules 里可以调的游戏规则（cmd/saserver 在开机时设定，之后只读）。
// 预设值（DefaultRules）除了 ShareExp 都照原版。
type Rules struct {
	EquipmentExpRate int           // GMSV battleexp multiplier for EXPUP equipment awards
	ExpRate          float64       // 战斗经验的倍率
	ShareExp         bool          // EXPSHARE：击倒时按队伍中各存活可行动角色的等级分别计经验
	BattleGold       int           // BATTLEGOLD：普通 PvE 结算时每位存活角色取得的石币
	DropRate         float64       // 战利品机率的倍率（原版是敌人资料里的千分比）
	EncounterRate    float64       // 遇敌机率的倍率（0 不会遇敌）
	TurnTime         time.Duration // 每回合选指令的时间（原版 30 秒）
	LevelUpPoints    int           // 人物每升一级的加点（原版 3）
	GroundItem       time.Duration // 丢在地上的道具多久消失（原版 20 秒）
	GroundPet        time.Duration // 丢在地上的宠物（原版 30 秒）
	SharedGroundPets bool          // 普通宠物丢弃后允许其他角色领养
	GroundGold       time.Duration // 丢在地上的石币（原版 30 分钟）
	FamilyFee        int           // 成立家族的手续费
	// NoEscapeFloors 是 setup.cf 的 NOTESCAPE（_NOT_ESCAPE）：在这些楼层按逃跑会被"定身法"改成防御
	NoEscapeFloors  []int
	WatchOnly       bool  // GMSV WATCHFLOOR
	WatchOnlyFloors []int // GMSV WATCHFLOOR1–5
	NoHelpFloors    []int // GMSV nohelpmap
	// 世界频道（_THE_WORLD_SEND，setup.cf THEWORLDTRANS / THEWORLDLEVEL / THEWORLDSNED）：要几转、几级，
	// 每句扣多少声望（原版内部值，100 = 显示的 1 点）；两句之间至少隔 5 秒
	WorldTrans, WorldLevel, WorldFame int
	// 星球频道（_ALL_SERV_SEND，setup.cf ALLSERVTRANS / ALLSERVLEVEL / ALLSERVSEND）：跨线路广播，门槛写法同世界频道
	AllServTrans, AllServLevel, AllServFame int
	// BusStep 和 AirplaneStep 是行驶时的循环间隔，原版分别为 200 ms 和 100 ms。
	BusStep, AirplaneStep time.Duration
	// VendorTax 是摆摊卖出时抽的税（百分比；setup.cf STREETVENDORPOINT 的第一项是石币摊位的税率，原版 0）
	VendorTax int
	// WalkSpeed 是玩家走路速度的倍数（1 = 原版：服务端两步最少隔 MinStepGap、客户端一格 260 ms）；服务端的步频限制与客户端的步长都按它缩放
	WalkSpeed float64
	// BattleSpeed 是额外新功能：战斗画面演出的速度倍数（1 = 原版）。只影响客户端的演出（走过去、走回来、动作动画），
	// 经 BattleStart.speed（百分比）送给客户端；回合时限与服务端的结算不受影响
	BattleSpeed float64
	// PetDeathLoss 是额外新功能：出战宠物在对敌人的战斗里倒下时扣掉的成长，单位是"升几级的成长"（每项基本状态扣 成长率 × 档次倍率中间值 × 这个数，
	// 再加上升级时平均分到的 2.5 点随机成长；不低于 1）；0 不扣（原版只扣忠诚度）。决斗（PvP）不算。
	PetDeathLoss float64
	// EnemyGuardRate 是敌人选"防御"的机会的倍率（额外新功能）：行动方针 gu 的权重乘上它，1 = 原版，0 = 敌人不防御；预设 0.5
	EnemyGuardRate float64
	// AngelPlayerTime and AngelPlayerMin are ANGELPLAYERTIME and ANGELPLAYERMUN.
	AngelPlayerTime int
	AngelPlayerMin  int
	// PetFusion 开放原版的宠物融合（_NPC_FUSION：融合 NPC、宠物蛋喂养与孵化，#584）；预设关闭
	PetFusion bool
	// ResidentPetFusion 让 AI 居民也走融合的整条链路（挑父母、换蛋、买营养剂、按时喂、孵化，#584）；
	// 预设关闭，而且要 PetFusion 也开着才有作用
	ResidentPetFusion bool
	// CancelAngelTrans is the native CANCELANGLETRANS setting. Values at least 1
	// waive the hero mission requirement for the sixth rebirth.
	CancelAngelTrans int
}

// DefaultRules 是原版的规则，另外经验共享预设开着。
func DefaultRules() Rules {
	return Rules{ExpRate: 1, ShareExp: true, DropRate: 1, EncounterRate: 1, TurnTime: TurnTime, LevelUpPoints: LevelUpPoints,
		GroundItem: itemDeleteTime, GroundPet: petDeleteTime, GroundGold: goldDeleteTime, FamilyFee: fmFee,
		NoEscapeFloors: []int{12345, 142, 40001, 40002, 40003, 40004, 40005, 40006, 40007, 40008, 40009, 40010, 8252, 8253, 8254, 8256},
		WorldTrans:     5, WorldLevel: MaxLevel, WorldFame: 1, AllServTrans: 5, AllServLevel: MaxLevel, AllServFame: 1, BusStep: busLoopTime, AirplaneStep: airplaneLoopTime, WalkSpeed: 1, BattleSpeed: 1, EnemyGuardRate: 0.5, AngelPlayerTime: 1, AngelPlayerMin: 2}
}

// Resident yield proofs are written in battle XP at expRate 1. Samples record
// their own rate and convert back before comparing (residentTrainingSample.rateOneXP).
const (
	residentAbuSoloProofXP   = 250 // a solo Abu window that proves the spot is productive
	residentSoloRouteProofXP = 50  // a recent solo window that keeps a borderline route usable
)

// scaleExp 乘上经验倍率（至少 1，打倒了就有经验）。
func (r Rules) scaleExp(exp int) int {
	if exp <= 0 || r.ExpRate == 1 {
		return exp
	}
	return max(1, int(float64(exp)*r.ExpRate))
}
