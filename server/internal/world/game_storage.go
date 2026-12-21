package world

import (
	"fmt"
	"slices"
)

// Shared with the native counters. Fees are per deposit, never per withdrawal.
const (
	petBaseSlots    = 5
	petTransSlots   = 2
	petBaseCost     = 50
	petLevelCost    = 4
	itemBaseSlots   = 10
	itemTransSlots  = 4
	villageItemCost = 50
)

type StorageFact struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Scope        string `json:"scope"`
	BaseSlots    int    `json:"baseSlots"`
	PerTrans     int    `json:"slotsPerTrans"`
	MaxSlots     int    `json:"maxSlots"`
	FeeBasis     string `json:"feeBasis"`
	BaseGold     int    `json:"baseGold"`
	PerLevel     int    `json:"goldPerCharacterLevel"`
	WithdrawGold int    `json:"withdrawGold"`
	Restrictions string `json:"restrictions"`
}

const followPickupAdvice = "宠物栏先留一格。满栏可到宠物店寄放闲置宠物，再右键点脚下或身边的跟宠。别用丢弃。重登时有空位会自动收回，满栏会继续跟随。"

func StorageReferences() []StorageFact {
	const pets = "骑乘、送信中的宠物和家族守护兽不能寄放。取回需空宠位。"
	const items = "先从装备栏卸下。登出消失、丢弃消失或不可宠邮的道具不能寄放。取回需空背包格。"
	return []StorageFact{
		{ID: "pet-pool", Name: "宠物寄放", Scope: "character", BaseSlots: petBaseSlots, PerTrans: petTransSlots, MaxSlots: PoolPetMax, FeeBasis: "characterLevel", BaseGold: petBaseCost, PerLevel: petLevelCost, Restrictions: pets + followPickupAdvice},
		{ID: "pet-depot", Name: "宠物仓库", Scope: "humanAccount", BaseSlots: petDepotSlots, MaxSlots: petDepotSlots, FeeBasis: "characterLevel", BaseGold: petBaseCost, PerLevel: petLevelCost, Restrictions: pets + "仅账号宠物仓库另有限制，原名以 * 开头或送信中的宠物不能存取。取回还需已转生、宠物等级不超过人物等级加 20，或已装备可照顾高等级宠物的特殊装备，三者满足其一。"},
		{ID: "item-pool", Name: "道具寄放", Scope: "character", BaseSlots: itemBaseSlots, PerTrans: itemTransSlots, MaxSlots: maxPoolItems, FeeBasis: "counterOrDefault", BaseGold: defaultPoolCost, Restrictions: items},
		{ID: "item-depot", Name: "道具仓库", Scope: "humanAccount", BaseSlots: itemDepotSlots, MaxSlots: itemDepotSlots, FeeBasis: "counterOrDefault", BaseGold: defaultPoolCost, Restrictions: items},
	}
}

func storageGuide(q string) (residentGuideExcerpt, bool) {
	var pets bool
	switch q {
	case "跟宠怎么收回", "宠物栏满了怎么收回跟宠", "溜宠怎么收回", "MM怎么收回", "跟宠":
		return residentGuideExcerpt{Title: "收回跟宠", Text: followPickupAdvice}, true
	case "宠物寄放", "寄放宠物", "宠物仓库", "宠物怎么寄放", "宠物寄放多少钱":
		pets = true
	case "宠物怎么取回", "宠物仓库为什么取不出", "宠物仓库怎么取回":
		return residentGuideExcerpt{Title: "宠物取回", Text: "先留空宠位，取回免费。账号宠物仓库不能取回送信中或原名以 * 开头的宠物。还需满足其中一项。人物已转生、宠物等级不超过人物等级加 20、或已穿戴可照顾高等级宠物的装备。普通寄放没有这项等级限制。"}, true
	case "道具寄放", "寄放道具", "道具仓库", "道具怎么寄放", "道具寄放多少钱", "道具怎么取回":
	case "寄放", "仓库", "寄放和仓库有什么区别":
		return residentGuideExcerpt{Title: "寄放和仓库", Text: "普通寄放只供当前角色使用。选择「使用仓库」或「使用宠物仓库」才能在同一真人账号的角色间共享，AI 居民只能用普通寄放。按存入收费，取回免费。可分别查询「宠物寄放」或「道具寄放」。"}, true
	default:
		return residentGuideExcerpt{}, false
	}
	facts := StorageReferences()
	a, b := facts[2], facts[3]
	fee := fmt.Sprintf("每件看柜台报价，萨村参考 %d 石币。", villageItemCost)
	restrictions := "先卸下装备。登出或丢弃消失、不可宠邮的道具不能存。取回留空背包格。"
	if pets {
		a, b = facts[0], facts[1]
		fee = fmt.Sprintf("每只收 %d 加人物等级乘 %d 石币。", a.BaseGold, a.PerLevel)
		restrictions = "骑乘、送信、家族守护兽不能存。取回条件可问「宠物怎么取回」。"
	}
	return residentGuideExcerpt{Title: a.Name + "与" + b.Name, Text: fmt.Sprintf("角色%s %d 格，每转加 %d 格，上限 %d 格。真人同账号共享%s %d 格。%s取回免费。%s", a.Name, a.BaseSlots, a.PerTrans, a.MaxSlots, b.Name, b.MaxSlots, fee, restrictions)}, true
}

// Only the current character's ordinary pool. Do not query account storage
// for a hint or expose item names, slots, raw saves or account identifiers.
type storageStatus struct {
	ID         string `json:"id"`
	Free       int    `json:"free"`
	Gold       int    `json:"depositGold"`
	Affordable bool   `json:"affordable"`
}

func (w *World) ordinaryItemStorage(e *entity, n *entity) *storageStatus {
	if n == nil || n.npc == nil || n.npc.Function != "PoolItemShop" || n.hidden() {
		return nil
	}
	pool := parsePool(e.char.Pool)
	if slices.Contains(pool, nil) || poolString(pool) != e.char.Pool {
		return nil
	}
	cost := poolCost(n.npc.Arg)
	gold := e.char.Gold
	if isResident(e) {
		gold = w.residentDiscretionaryGold(e)
	}
	return &storageStatus{ID: "item-pool", Free: max(0, itemPoolLimit(e)-len(pool)), Gold: cost, Affordable: gold >= cost}
}

// Only explain the existing rebirth stop. Never select a pet or open a shop.
func (w *World) marefiaStorageHint(e *entity, slot int) string {
	pet := e.pets.Pets[slot]
	cost := petPoolCost(e)
	free := max(0, poolLimit(e)-len(e.pets.Pool))
	text := fmt.Sprintf("请先将 79 级或以上的玛蕾菲雅寄放，再进行人物转生。普通寄放剩 %d 格，每只 %d 石币。", free, cost)
	switch {
	case slot == e.pets.Ride:
		text += "请先解除骑乘。"
	case pet.Away:
		text += "送信中无法寄放。"
	case pet.Guard:
		text += "家族守护兽无法寄放。"
	case free == 0:
		text += "普通寄放已满。"
	case isResident(e) && w.residentDiscretionaryGold(e) < cost:
		text += "可用石币不足。"
	case e.char.Gold < cost:
		text += "石币不足。"
	}
	return text
}
