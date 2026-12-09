// Package petfusion 是原版宠物融合（_PET_FUSION、_NPC_FUSION、_PET_EVOLUTION、_ITEM_EDITBASES）的纯计算部分，
// 不碰世界状态：资格检查、查表定产物、成长折算、技能混合、生蛋、喂食、在线检查与孵化的数值。
// 随机数（Rand）和时间（unix 秒）都由呼叫的一方传进来，方便测试。
//
// 对照的 GMSV 位置：
//
//	npc/npc_petfusion.c:174-249        NPC_DoPetFusion（副宠成长 ÷ 只数 × 0.4，再加主宠）
//	char/char_data.c:1745-1833         PETFUSION_FusionPetSub / PETFUSION_FusionPetMain（按等级打折）
//	char/enemy.c:1980-2020             PETFUSION_getIndexForChar（二转、骑乘）
//	char/char_base.c:682-809           PetTable / PropertyTable / FusionTable
//	char/enemy.c:2428-2587             PETFUSION_SetNewEgg（±2、档次、技能混合、40 次）
//	char/enemy.c:2290-2424             PET_CheckIncubate（_USER_CHARLOOPS 那一支：1 小时可喂、2.5 小时变差）
//	item/item_event.c:3633-3766        ITEM_useFusionEditBase（喂食）
//	char/pet.c:589-626                 PET_showEditBaseMsg（营养值累加、上限 6000）
//	char/enemy.c:2056-2110             PET_getEvolutionAns（营养值换成成长）
//	char/enemy.c:2112-2288             EVOLUTION_createPetFromEnemyIndex（孵化）
//
// 和原版不同的地方（所有者 #584 决定）：
//   - 主宠不到 140 级时原版完全不计入成长（char_data.c:1824 的 else 放错位置），这里修正为按等级打折后一律加 0.6；
//   - 资格另外挡住家族守护兽、任务宠物、身上有装备的宠物和寄宠物邮件中的宠物，也挡住同一格选两次；
//   - 双属性宠取第一个属性（char_base.c:790 的 rand()%(k-1)）照原版。
package petfusion

// 常数（原版位置见各行）
const (
	FeedTimes      = 40      // PETFUSION_SetNewEgg：CHAR_FUSIONRAISE
	FeedInterval   = 60 * 60 // PETFEEDTIME（include/pet.h:10），秒
	NeglectAfter   = 9000    // PET_CheckIncubate：anhour*2.5 秒没喂就变差
	NeglectLoss    = 6       // 变差时四项成长各扣的量
	NutrientMax    = 6000    // PET_showEditBaseMsg maxnums
	EggEnemy       = 2055    // petfusion.arg 的 ADDEGGID（文件写了两行，原版取第一行）
	EggSlot        = 7       // SetNewEgg：CHAR_SLOT 设为 7
	FusedTrans     = 2       // _PET_2TRANS：蛋与孵出的宠物都是二转
	codeLimit      = 29      // MAXTABLE_X / MAXTABLE_Y
	evolutionWork  = 50      // PET_getEvolutionAns defwork
	evolutionTotal = 145     // PET_getEvolutionAns defbase
	growthCap      = 60
)

// IllegalSkills 是不能遗传的宠物技能（enemy.c:2122、2513 的 illegalpetskill）。
var IllegalSkills = [...]int{41, 52, 600, 601, 602, 603, 604, 614, 617, 628, 630, 631, 635, 638, 641}

// Rand 是随机数来源（math/rand/v2 的 *rand.Rand 就符合）。
type Rand interface{ IntN(n int) int }

// randRange 是原版的 RAND(x, y)：x..y 都可能。
func randRange(r Rand, x, y int) int { return x + r.IntN(y-x+1) }

// Parent 是拿来融合的一只宠物。Code 是它模板的融合种族码（-1 不能融合）。
type Parent struct {
	Slot   int // 宠物栏的格位（0 起）
	TempNo int
	Code   int
	Level  int
	Trans  int    // CHAR_TRANSMIGRATION
	Alloc  [4]int // CHAR_ALLOCPOINT：体、腕、耐、敏的成长
	Attr   [4]int // 地水火风
	Skills [7]int
	// 状态
	Riding   bool // 正在骑
	Egg      bool // 是蛋（还有喂食次数）
	Fused    bool // 融合宠（CHAR_FUSIONBEIT）
	Guard    bool // 家族守护兽
	Quest    bool // 任务给的宠物（CHAR_ENDEVENT）
	Equipped bool // 身上有宠物装备
	Away     bool // 宠物邮件寄出去了
}

// 拒绝融合时说的话。原版只有二转和骑乘有自己的话，其余都是“宠物融合失败！”。
const (
	MsgFailed   = "宠物融合失败！"
	MsgTrans    = "二转宠物不能融合。"
	MsgRiding   = "骑乘中的宠不能融合。"
	MsgGuard    = "家族守护兽不能融合。"
	MsgQuest    = "任务宠物不能融合。"
	MsgEquipped = "身上有装备的宠物不能融合。"
	MsgAway     = "寄宠物邮件中的宠物不能融合。"
	MsgSpecies  = "这种宠物不能融合。"
	MsgFusedPet = "融合过的宠物或宠物蛋不能融合。"
	MsgSameSlot = "同一只宠物不能选两次。"
	MsgNeedTwo  = "至少要选主宠和一只副宠。"
)

// Refuse 检查一只宠物能不能拿来融合，可以就回空字串。
// 顺序照原版：先二转、骑乘（PETFUSION_getIndexForChar），再种族码、融合宠（FusionPetSub/Main）；本服另加的放在最后。
func Refuse(p Parent) string {
	switch {
	case p.Trans > 1:
		return MsgTrans
	case p.Riding:
		return MsgRiding
	case p.Code < 0 || p.Code >= codeLimit:
		return MsgSpecies
	case p.Egg || p.Fused:
		return MsgFusedPet
	case p.Guard:
		return MsgGuard
	case p.Quest:
		return MsgQuest
	case p.Equipped:
		return MsgEquipped
	case p.Away:
		return MsgAway
	}
	return ""
}

// Plan 是检查通过的一次融合：产物模板与算好的成长（蛋的 ±2 还没加）。
type Plan struct {
	Main   Parent
	Subs   []Parent // 1 或 2 只，Subs[0] 是副宠1
	Result int      // 产物的模板编号
	Work   [4]int   // 蛋的成长（体腕耐敏）
}

// Prepare 做完全部检查与计算，不改任何东西；有问题回传要说的话。
// 原版先收走父母再生蛋（npc_petfusion.c:224-238），这里先算完，呼叫的一方再一次交换。
func Prepare(main Parent, subs []Parent) (Plan, string) {
	if len(subs) < 1 || len(subs) > 2 {
		return Plan{}, MsgNeedTwo
	}
	seen := map[int]bool{main.Slot: true}
	for _, s := range subs {
		if seen[s.Slot] {
			return Plan{}, MsgSameSlot
		}
		seen[s.Slot] = true
	}
	for _, p := range append([]Parent{main}, subs...) {
		if msg := Refuse(p); msg != "" {
			return Plan{}, msg
		}
	}
	result, ok := Result(main, subs[0])
	if !ok {
		return Plan{}, MsgFailed
	}
	return Plan{Main: main, Subs: subs, Result: result, Work: Growth(main, subs)}, ""
}

// Element 是 EVOLUTION_getPropertyTable 取的属性：地水火风里第一个大于 0 的（0..3），都没有回 -1。
// 原版想在几个属性里随机选，但 rand()%(k-1) 让两个属性的宠物永远取第一个；三个属性的取前两个之一，本服的宠物最多两个属性。
func Element(attr [4]int) int {
	for i, v := range attr {
		if v > 0 {
			return i
		}
	}
	return -1
}

// Result 是 NPC_getFusionTableForBase：只看主宠与副宠1。
func Result(main, sub1 Parent) (int, bool) {
	if main.Code < 0 || main.Code >= codeLimit || sub1.Code < 0 || sub1.Code >= codeLimit {
		return 0, false
	}
	series := petTable[sub1.Code][main.Code]
	e1, e2 := Element(main.Attr), Element(sub1.Attr)
	if e1 < 0 || e2 < 0 {
		return 0, false
	}
	combo := propertyTable[e1][e2]
	if series < 0 || series >= len(fusionTable) || combo < 0 || combo >= len(fusionTable[0]) {
		return 0, false
	}
	return fusionTable[series][combo], true
}

// discount 是 FusionPetSub / FusionPetMain 的“等级销弱”：不到 120 级 ×0.7，不到 140 级 ×0.8（整数截断）。
func discount(level int, a [4]int) [4]int {
	for i := range a {
		switch {
		case level < 120:
			a[i] = int(float64(a[i]) * 0.7)
		case level < 140:
			a[i] = int(float64(a[i]) * 0.8)
		}
	}
	return a
}

// Growth 是蛋的成长：副宠（打折后）相加 ÷ 只数 × 0.4，再加主宠（打折后）× 0.6。
// 原版主宠不到 140 级时不加（char_data.c:1824），这里修正为一律加。
func Growth(main Parent, subs []Parent) [4]int {
	var work [4]int
	if len(subs) == 0 {
		return work
	}
	for _, s := range subs {
		b := discount(s.Level, s.Alloc)
		for i := range work {
			work[i] += b[i]
		}
	}
	m := discount(main.Level, main.Alloc)
	for i := range work {
		work[i] /= len(subs)
		work[i] = int(float64(work[i]) * 0.4)
		work[i] = int(float64(work[i]) + float64(m[i])*0.6)
	}
	return work
}

// eggRanks 是 SetNewEgg 的 ranktbl：成长总和 ≥ num 就是第几档。
var eggRanks = [...]int{130, 100, 95, 85, 80, 0}

// Egg 是新蛋的数值。
type Egg struct {
	Alloc  [4]int // CHAR_ALLOCPOINT
	Rank   int    // CHAR_PETRANK
	Skills [7]int
}

// NewEgg 是 PETFUSION_SetNewEgg 的数值部分：成长各 ±2、按总和定档、技能逐格各半取主宠或副宠1 再滤掉不能遗传的。
// 成长限制在 0..255（原版用 8 位元打包，负数会弄坏别的栏）。
func NewEgg(r Rand, plan Plan) Egg {
	var egg Egg
	sum := 0
	for i, w := range plan.Work {
		egg.Alloc[i] = max(0, min(255, w+randRange(r, 0, 4)-2))
		sum += egg.Alloc[i]
	}
	egg.Rank = len(eggRanks) - 1
	for i, n := range eggRanks {
		if sum >= n {
			egg.Rank = i
			break
		}
	}
	egg.Skills = MixSkills(r, plan.Main.Skills, plan.Subs[0].Skills)
	return egg
}

// MixSkills 是 SetNewEgg 的技能：每一格 RAND(0,1)==0 时换成副宠1 同一格的，然后滤掉不能遗传的。
func MixSkills(r Rand, main, sub [7]int) [7]int {
	out := main
	for i := range out {
		if randRange(r, 0, 1) == 0 {
			out[i] = sub[i]
		}
	}
	return FilterSkills(out)
}

// FilterSkills 把不能遗传的技能换成 -1（孵化时还会再滤一次）。
func FilterSkills(s [7]int) [7]int {
	for i, id := range s {
		for _, bad := range IllegalSkills {
			if id == bad {
				s[i] = -1
				break
			}
		}
	}
	return s
}

// AddPoints 是生蛋与孵化时随机加的 10 点（各自 RAND(0,3)）。
func AddPoints(r Rand, base [4]int) [4]int {
	for i := 0; i < 10; i++ {
		base[randRange(r, 0, 3)]++
	}
	return base
}

// Stats 是 PARAM_CAL：((等级-1) × 每级成长 + 初始成长) × 成长率，体腕耐敏（原版内部值）。
func Stats(level, initNum, lvUp int, base [4]int) [4]int {
	grow := (level-1)*lvUp + initNum
	var s [4]int
	for i, b := range base {
		s[i] = grow * b
	}
	return s
}

// FeedWait 是还要等几秒才能喂（ITEM_useFusionEditBase：上次喂食 + 1 小时之后才行）；≤ 0 表示可以喂。
func FeedWait(last, now int64) int64 { return last + FeedInterval - now }

// 营养值累加时说的话（PET_showEditBaseMsg）。原版的四格是腕力、耐久力、速度、体力（ITEM_MODIFYATTACK..HP）。
var nutrientNames = [4]string{"体力成长率", "腕力成长率", "耐久力成长率", "速度成长率"}

// Nourish 是 PET_showEditBaseMsg：把道具的加值（体腕耐敏，对应 ITEM_MODIFYHP / ATTACK / DEFENCE / QUICK）
// 累加到蛋的营养值，限制在 0..6000，回传新的营养值与要说的话（照原版的顺序：腕、耐、速、体）。
func Nourish(n, add [4]int) ([4]int, []string) {
	var msgs []string
	for _, k := range [4]int{1, 2, 3, 0} {
		n[k] += add[k]
		msg := ""
		switch {
		case n[k] > NutrientMax:
			msg = nutrientNames[k] + " 已经达到最高了。"
			n[k] = NutrientMax
		case n[k] < 0:
			msg = nutrientNames[k] + " 已经为零了。"
			n[k] = 0
		case add[k] > 2:
			msg = nutrientNames[k] + " 大幅提高 。"
		case add[k] > 0:
			msg = nutrientNames[k] + " 略为提高 。"
		case add[k] < 0:
			msg = nutrientNames[k] + " 略为减少 。"
		}
		if msg != "" {
			msgs = append(msgs, msg)
		}
	}
	return n, msgs
}

// Incubation 是蛋的在线检查的结果。
type Incubation int

const (
	IncubateNone     Incubation = iota
	IncubateFeedable            // 超过 1 小时：“蛋〈…〉呈现可喂食状态。”
	IncubateNeglect             // 超过 2.5 小时：多喂 1 次、成长各 −6、“蛋〈…〉的品质变差了。”
)

// IncubatingEgg 是在线检查要改的蛋的状态。
type IncubatingEgg struct {
	Last  int64 // CHAR_FUSIONTIMELIMIT（unix 秒）
	Feeds int   // CHAR_FUSIONRAISE：还要喂几次
	Alloc [4]int
}

// Incubate 是 PET_CheckIncubate（_USER_CHARLOOPS 那一支，主人在线、蛋在宠物栏时每分钟一次）。
// 计时不合理（负数或在未来）就重设为现在；超过 2.5 小时没喂：还要喂的次数 +1（到 40 以上变 30）、
// 计时设为 现在 + 1 小时 − 1 秒、成长各扣 6；超过 1 小时：提示可以喂。
func Incubate(egg IncubatingEgg, now int64) (IncubatingEgg, Incubation) {
	if egg.Last < 0 || egg.Last > now {
		egg.Last = now
		return egg, IncubateNone
	}
	switch {
	case float64(now) > float64(egg.Last)+NeglectAfter:
		egg.Feeds++
		egg.Last = now + FeedInterval - 1
		if egg.Feeds < 0 {
			egg.Feeds = 0
		}
		if egg.Feeds >= FeedTimes {
			egg.Feeds = 30
		}
		for i := range egg.Alloc {
			egg.Alloc[i] = max(0, egg.Alloc[i]-NeglectLoss)
		}
		return egg, IncubateNeglect
	case now > egg.Last+FeedInterval:
		return egg, IncubateFeedable
	}
	return egg, IncubateNone
}

// HatchAlloc 是 PET_getEvolutionAns：蛋的成长（体腕耐敏）加上营养值换算的成长。
// 营养值 ×0.7÷100（0..60），合计超过 50 按比例压到 50；按 (原成长 + 营养/2) 的比例分配；
// 每项 1..60，总和超过 145 再按比例压回。浮点运算照原版用 float。
func HatchAlloc(alloc, nutrient [4]int) [4]int {
	var work [4]int
	base := alloc
	total1 := 0
	for i, v := range nutrient {
		work[i] = int(float64(v) * 0.7 / 100)
		work[i] = max(0, min(growthCap, work[i]))
		total1 += work[i]
	}
	total2 := 0
	for i := range base {
		if base[i] < 0 {
			base[i] = 5
		}
		base[i] = min(growthCap, base[i])
		total2 += base[i]
	}
	if total1 > evolutionWork {
		for i := range work {
			work[i] = max(0, min(growthCap, work[i]*evolutionWork/total1))
		}
	}
	total1 = work[0] + work[1] + work[2] + work[3]
	total := total1/2 + total2
	if total > 0 {
		for i := range base {
			fix := float32(base[i]) + float32(work[i]/2)
			base[i] += int(fix / float32(total) * float32(total1))
			base[i] = max(1, min(growthCap, base[i]))
		}
	}
	total2 = base[0] + base[1] + base[2] + base[3]
	if total2 > evolutionTotal {
		for i := range base {
			base[i] = max(1, min(growthCap, base[i]*evolutionTotal/total2))
		}
	}
	return base
}
