package world

import (
	"fmt"
	"slices"
	"strings"
)

// A possible output of native pet processing. Inputs are spent even on a miss.
type CraftExample struct {
	Target         int    `json:"target"`
	Name           string `json:"name"`
	Inputs         []int  `json:"inputs"`
	Random         bool   `json:"random"`
	ConsumesInputs bool   `json:"consumesInputs"`
}

// MaterialFact describes a reviewed source, never an instruction to buy.
type MaterialFact struct {
	Example     CraftExample `json:"example"`
	Source      string       `json:"source"`
	ItemID      int          `json:"itemId"`
	Name        string       `json:"name"`
	Memo        string       `json:"memo"`
	SkillID     int          `json:"skillId"`
	Ingredient  string       `json:"ingredient"`
	Value       int          `json:"ingredientValue"`
	ShopFloor   int          `json:"shopFloor"`
	ShopX       int          `json:"shopX"`
	ShopY       int          `json:"shopY"`
	UnitGold    int          `json:"unitGold"`
	Route       string       `json:"route"`
	ReturnRoute string       `json:"returnRoute"`
}

func wellHerb() MaterialFact {
	return MaterialFact{Example: CraftExample{Target: wellAxe, Name: "合成斧头1", Inputs: []int{11800, 11820, 11950}, Random: true, ConsumesInputs: true}, Source: "8801-reference", ItemID: 11950, Name: "双子草", Memo: "混乱的成分 1", SkillID: 200, Ingredient: "混乱", Value: 10, ShopFloor: 10408, ShopX: 28, ShopY: 24, UnitGold: 26, Route: wellRouteID, ReturnRoute: wellReturnID}
}

func MaterialReferences() []MaterialFact { return []MaterialFact{wellHerb()} }

func publicGameGuide(question string) (residentGuideExcerpt, bool) {
	q := strings.TrimRight(strings.Join(strings.Fields(question), ""), "？?。！!")
	if note, ok := trainingHint(q); ok {
		return note, true
	}
	if note, ok := stoneGuide(q, false); ok {
		return note, true
	}
	if note, ok := petGrowthGuide(q); ok {
		return note, true
	}
	if note, ok := darkCaveGuide(q); ok {
		return note, true
	}
	if note, ok := katanPublicGuide(q); ok {
		return note, true
	}
	if note, ok := jotGuide(q); ok {
		return note, true
	}
	if note, ok := brothersGuide(q); ok {
		return note, true
	}
	if note, ok := storageGuide(q); ok {
		return note, true
	}
	switch q {
	case "MP攻击", "MP攻击怎么学", "MP攻击怎么用", "mp攻击", "mp攻击怎么学", "mp攻击怎么用":
		return residentGuideExcerpt{Title: "渔村宠技 · MP攻击", Text: "凯恩在渔村（72,38）补学，需2000石币。打出伤害后扣玩家当前气力的一半，向下取整。对野怪和宠物不扣气力。"}, true
	case "怯战", "怯战怎么学", "怯战怎么用":
		return residentGuideExcerpt{Title: "渔村宠技 · 怯战", Text: "帖尼布、帖尼贝、帖尼恩、帖尼斯在渔村（72,38）补学，需3000石币。伤害大于1时有15%机会赶走对方。本回合防御只剩四成，捕捉时别用。"}, true
	case "沉默", "沉默怎么学", "沉默怎么用":
		return residentGuideExcerpt{Title: "渔村宠技 · 沉默", Text: "蒙奇在渔村（72,38）补学，需1000石币。点敌方，逐个判定能否封住咒术，持续3回合。宠物免疫，已有异常状态时不叠加。"}, true
	case "乌力化", "乌力化怎么学", "乌力化怎么用":
		return residentGuideExcerpt{Title: "渔村宠技 · 乌力化", Text: "乌力王在渔村（72,38）补学，需20000石币。命中仍存活的敌方玩家后有30%机会变成乌力并落马，每次60秒，可累加。野怪和宠物不会变。"}, true
	case "闪避术", "闪避术怎么学", "闪避术怎么用":
		return residentGuideExcerpt{Title: "渔村宠技 · 闪避术", Text: "蒙奇在渔村（72,38）补学，需1000石币。只点出招宠物自己，持续3回合，重复使用不续时。回避提示为60，实际额外判定为61%。"}, true
	case "大地铠甲", "大地铠甲怎么学", "大地铠甲怎么用":
		return villageTeamGuide("大地铠甲", "赫拉克勒斯", "防御", "15%"), true
	case "火焰威能", "火焰威能怎么学", "火焰威能怎么用":
		return villageTeamGuide("火焰威能", "翟贝里恩", "攻击", "10%"), true
	case "风之吹息", "风之吹息怎么学", "风之吹息怎么用":
		return villageTeamGuide("风之吹息", "缪那", "敏捷", "15%"), true
	case "狂暴攻击", "狂暴攻击怎么学", "狂暴攻击怎么用":
		return residentGuideExcerpt{Title: "渔村宠技 · 狂暴攻击", Text: "布尔摩、鲁比、朵巴奈特可到渔村（72,38）核对资格，补学需1000石币。选敌后攻击加100%，实战防御降35%，分3到10次攻击，敌方更易闪避。"}, true
	case "疾速攻击", "疾速攻击怎么学", "疾速攻击怎么用":
		return residentGuideExcerpt{Title: "渔村宠技 · 疾速攻击", Text: "艾迪希洛可到渔村（72,38）补学，需1000石币。选敌后本回合防御降30%，出手顺序按敏捷加20后乘1.3计算。适合抢先出手。"}, true
	case "南岛七连", "南岛七连怎么做", "南岛38":
		return residentGuideExcerpt{Title: "南岛七连 · 按进度继续", Text: sevenGuide}, true
	case "南岛八连", "南岛八连怎么做", "南岛35":
		return residentGuideExcerpt{Title: "南岛八连 · 按进度继续", Text: eightGuide}, true
	case "吉鲁岛五连", "吉鲁岛五连怎么做", "吉鲁岛39", "吉鲁五连":
		return residentGuideExcerpt{Title: "吉鲁岛五连 · 按进度继续", Text: giiruGuide}, true
	case "北岛六连", "北岛六连怎么做", "北岛37":
		return residentGuideExcerpt{Title: "北岛六连 · 按进度继续", Text: northSixGuide}, true
	case "北岛十连", "北岛十连怎么做", "北岛34":
		return residentGuideExcerpt{Title: "北岛十连 · 按进度继续", Text: northTenGuide}, true
	case "恐龙博士", "恐龙博士①", "恐龙博士②", "恐龙博士怎么做", "哈鲁", "哈鲁任务", "哈鲁怎么交宠", "恐龙博士怎么交宠":
		return residentGuideExcerpt{Title: "恐龙博士 · 两项委托", Text: doctorGuide}, true
	case "萨岛环岛C线怎么走", "萨岛环岛C线怎么买票", "萨岛环岛C线怎么领赏", "萨岛环岛C线怎么领取奖励":
		return residentGuideExcerpt{Title: "萨岛环岛 C · 返程", Text: sotBranchHint + "C 线报名领到第一颗检查石后，可在萨村（94,101）向少女补购单人羽毛 13061，参考单价 2000 石币。" + sotCLastFareHint + "第十二站后回萨村（108,28）交石，留一个宠物空位。"}, true
	case "萨岛环岛", "萨岛环岛怎么报名", "萨岛环岛怎么选线", "萨岛环岛C线", "萨岛环岛D线", "萨岛环岛怎么去", "萨岛环岛检查石":
		return residentGuideExcerpt{Title: "萨岛环岛 · 报名与分线", Text: sotBranchHint + sotApproachHint + "已有检查石按原路线继续，返回报名处可能退赛。十二站完成后留一个宠物空位，C 线在萨村领奖，D 线在渔村领奖。"}, true
	case "#20624", "宠物魔术笔", "宠物魔术笔怎么用", "交易来的宠物怎么改名":
		return residentGuideExcerpt{Title: "宠物魔术笔", Text: "宠物魔术笔 #20624 可解除他人起的昵称限制。用道具选中宠物，成功消耗一支，再到宠物详情改名。已能改名的宠物不用笔。只解锁，不会自动改名或改变转生归属。"}, true
	case "#2400", "阿布的水", "阿布的水在哪买", "阿布的水多少钱", "阿布的水有什么用", "阿布之泉怎么去":
		return residentGuideExcerpt{Title: "阿布之泉 · 阿布的水", Text: fmt.Sprintf("渔村（65,58）可带路到七层。挑战查罕胜利后，到地图 10007（37,24）面东说「%s」。阿布的水 #2400 参考单价 %d 石币，回复约 100 气力。购买可跳过，保留仙尼亚的花。", abuPassword, abuPrice)}, true
	case "#11950", "双子草", "双子草在哪买", "双子草哪里买", "双子草多少钱", "双子草有什么用", "迷幻洞窟怎么去":
		f := wellHerb()
		return residentGuideExcerpt{Title: "迷幻洞窟 · 双子草", Text: fmt.Sprintf("从卡坦村走水井免费入洞，商人（地图 %d，%d,%d）出售%s #%d，参考单价 %d 石币。可供宠物加工（%s %d），配长青苔的石 11800、骨的碎片 11820 可尝试合成斧头1（3003），结果随机，加工会消耗材料。送斧后可跳过。需要才买，留一格，商人旁可步行回卡坦。", f.ShopFloor, f.ShopX, f.ShopY, f.Name, f.ItemID, f.UnitGold, f.Ingredient, f.Value)}, true
	}
	return travelGuide(question)
}

// The well walk stops outside the shop. Inspect the live counter without
// opening a window, reserving funds, or turning shopping into a route gate.
func (w *World) wellHint(e *entity) string {
	f := wellHerb()
	const skip = "双子草是宠物加工材料，可跳过，商人旁可步行返回卡坦。"
	if w.hasItem(e, f.ItemID) {
		return "已有双子草，保留即可，无需重复购买。商人旁可步行返回卡坦。"
	}
	offer := w.wellOffer(e)
	if offer.shop == nil {
		return "未确认柜台报价。" + skip
	}
	g := offer.good
	hint := fmt.Sprintf("双子草当前单价 %d 石币，按需手动购买，需一格。", g.price)
	if w.freeBagSlots(e) == 0 {
		hint += "背包已满。"
	}
	if e.char.Gold < g.price {
		hint += "石币不足。"
	}
	return hint + skip
}

func (w *World) wellOffer(e *entity) residentSupplyPurchase {
	f := wellHerb()
	var offer residentSupplyPurchase
	for _, n := range w.floors[f.ShopFloor] {
		if n.npc == nil || n.hidden() || n.x != f.ShopX || n.y != f.ShopY || n.npc.Function != "ItemShop" || !slices.Contains(n.npc.Args, "file:genout/ss_10408_28_24") {
			continue
		}
		for _, g := range w.buyerShopGoods(e, n) {
			if g.def == nil || g.def.ID != f.ItemID || g.def.Name != f.Name || g.price <= 0 || g.fame > 0 {
				continue
			}
			if offer.shop != nil {
				return residentSupplyPurchase{}
			}
			offer = residentSupplyPurchase{shop: n, good: g}
		}
	}
	return offer
}

func wellWalk(id string) bool { return id == wellRouteID || id == wellReturnID }

// JourneyFact contains public directions only. Live decisions stay in
// AssistCatalog and are recomputed for the signed-in character.
type JourneyFact struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

func JourneyReferences() []JourneyFact {
	return []JourneyFact{
		{"吉鲁岛五连", giiruGuide},
		{"南岛七连", sevenGuide}, {"南岛八连", eightGuide},
		{"北岛六连", northSixGuide},
		{"北岛十连", northTenGuide},
		{"恐龙博士", doctorGuide},
	}
}

func villageTeamGuide(skill, pet, stat, rate string) residentGuideExcerpt {
	return residentGuideExcerpt{Title: "渔村宠技 · " + skill, Text: pet + "在渔村（72,38）补学，需2500石币。选己方，持续3回合。各自按基础防御的" + rate + "增加" + stat + "。已有闪避或攻防敏临时效果者跳过。"}
}
