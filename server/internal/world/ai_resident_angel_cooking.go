package world

import (
	"fmt"
	"slices"
	"strconv"

	"sa/server/internal/data"
)

const earthCookingSkill = 201

type earthRecipe struct {
	result      int
	ingredients []int
}

var earthRecipes = []earthRecipe{
	{12907, []int{12145, 12213, 12217, 12089}},
	{12640, []int{12143, 12207, 12087, 12179}},
	{earthLunchSet, []int{12143, 12051, 2345, 12195, 12063}},
	{12748, []int{12128, 12108, 12188, 12176, 12180}},
	{12822, []int{12143, 12119, 12183, 12158}},
}

func isEarthQuestDish(item int) bool {
	return slices.ContainsFunc(earthRecipes, func(recipe earthRecipe) bool { return recipe.result == item })
}

func (w *World) residentEarthRecipe(e *entity) *earthRecipe {
	for i := range earthRecipes {
		if w.countItem(e, earthRecipes[i].result) == 0 {
			return &earthRecipes[i]
		}
	}
	return nil
}

func (w *World) prepareResidentEarthDish(e *entity, recipe *earthRecipe) bool {
	dish := w.game.Items[recipe.result]
	if dish == nil || w.game.Battle == nil || w.game.Battle.Skills[earthCookingSkill] == nil {
		return false
	}
	if w.freeBagSlots(e) == 0 {
		return w.sellResidentMeat(e) || w.discardResidentOverflow(e, false) || w.clearResidentEarthCookingOverflow(e)
	}
	var cook *Pet
	for _, pet := range e.pets.Pets {
		if pet != nil && !pet.Away && pet.HP > 0 && slices.Contains(pet.Skills[:], earthCookingSkill) {
			cook = pet
			break
		}
	}
	if cook == nil {
		return w.teachResidentEarthCooking(e)
	}
	var slots []int
	for _, ingredient := range recipe.ingredients {
		slot := -1
		for i, item := range e.inv[data.EquipSlots:] {
			if item != nil && item.ID == ingredient {
				slot = i + data.EquipSlots
				break
			}
		}
		if slot < 0 {
			return w.buyResidentEarthIngredient(e, ingredient)
		}
		slots = append(slots, slot)
	}
	e.aiActor.goal = "精灵召唤 · 料理 " + dish.Name
	w.petMerge(e, cook, slots)
	return true
}

// A failed recipe can leave another ordinary meal. Keep the first
// serving and its useful effects, and make room for the next attempt.
func (w *World) clearResidentEarthCookingOverflow(e *entity) bool {
	seen := make(map[int]bool)
	for i, it := range e.inv[data.EquipSlots:] {
		def := w.itemDef(it)
		if it == nil || !it.Merged || it.QuestReward || def == nil || def.Type != data.ItemDish ||
			isEarthQuestDish(it.ID) || slices.ContainsFunc(earthRecipes, func(recipe earthRecipe) bool {
			return slices.Contains(recipe.ingredients, it.ID)
		}) {
			continue
		}
		if !seen[it.ID] && it.count() == 1 {
			seen[it.ID] = true
			continue
		}
		slot := i + data.EquipSlots
		for _, n := range w.floors[e.floor] {
			if n.npc != nil && !n.hidden() && ordinaryAIShop(n) && residentCounter(n).reached(e.x, e.y) {
				w.face(e, n)
				if w.shopSell(e, n, strconv.Itoa(slot)) {
					return true
				}
			}
		}
		before := it.count()
		w.dropItem(e, slot)
		if e.inv[slot] == nil || it.count() < before {
			return true
		}
	}
	return false
}

// The original Eden inn sells this dish ready-made. Buy it on arrival
// before taking the return feather to the mainland ingredient markets.
func (w *World) buyResidentEarthLunch(e *entity) bool {
	if w.freeBagSlots(e) == 0 {
		return false
	}
	budget := w.residentDiscretionaryGold(e)
	for _, n := range w.floors[earthEdenInnShop] {
		if n.npc == nil || n.hidden() || !ordinaryAIShop(n) || !slices.Contains(n.npc.Args, "file:add80/genout/ss_7012_8_4") {
			continue
		}
		for _, good := range w.npcShopGoods(n) {
			if good.def.ID != earthLunchSet || good.fame > e.char.Fame || good.price < 0 || good.price > budget {
				continue
			}
			const title = "购买伊甸旅馆的豪华游乐套餐"
			if e.floor == n.floor {
				return w.buyResidentAngelItem(e, n, good, title)
			}
			return w.travelResidentEarthMission(e, n.floor, title)
		}
	}
	return false
}

// Stock the dishes still owed while already at one of the markets. The
// markets share some ingredients, but buying by recipe caused extra flights.
func (w *World) stockResidentEarthIngredients(e *entity) bool {
	if (e.floor != 2009 && e.floor != 5542) || w.freeBagSlots(e) <= 5 {
		return false
	}
	stock := w.residentEarthIngredientStock(e, e.floor)
	need := make(map[int]int)
	for _, recipe := range earthRecipes {
		if w.hasItem(e, recipe.result) {
			continue
		}
		for _, id := range recipe.ingredients {
			need[id]++
			if offer, sold := stock[id]; sold && w.countItem(e, id) < need[id] &&
				w.buyResidentAngelItem(e, offer.shop, offer.good, "采购料理材料 "+offer.good.def.Name) {
				return true
			}
		}
	}
	return false
}

func (w *World) residentEarthIngredientStock(e *entity, floor int) map[int]residentSupplyPurchase {
	budget := w.residentDiscretionaryGold(e)
	stock := make(map[int]residentSupplyPurchase)
	for _, shop := range w.floors[floor] {
		if shop.npc == nil || shop.hidden() || !ordinaryAIShop(shop) {
			continue
		}
		for _, good := range w.npcShopGoods(shop) {
			if !good.def.CanMergeFrom || good.fame > e.char.Fame || good.price < 0 || good.price > budget {
				continue
			}
			best := stock[good.def.ID]
			if best.shop == nil || good.price < best.good.price || good.price == best.good.price && shop.id < best.shop.id {
				stock[good.def.ID] = residentSupplyPurchase{shop, good, 1}
			}
		}
	}
	return stock
}

func (w *World) buyResidentEarthIngredient(e *entity, itemID int) bool {
	floors := []int{2009, 5542}
	if e.floor == 5542 || e.floor == angelPolaris {
		slices.Reverse(floors)
	}
	for _, floor := range floors {
		offer, sold := w.residentEarthIngredientStock(e, floor)[itemID]
		if !sold {
			continue
		}
		title := "采购料理材料 " + offer.good.def.Name
		if e.floor == floor {
			return w.buyResidentAngelItem(e, offer.shop, offer.good, title)
		}
		if w.travelResidentEarthMission(e, floor, title) {
			return true
		}
	}
	return false
}

func (w *World) teachResidentEarthCooking(e *entity) bool {
	petSlot, skillSlot := -1, -1
	for i, pet := range e.pets.Pets {
		if pet == nil || pet.Away || pet.HP <= 0 {
			continue
		}
		for j, skill := range pet.Skills[:min(petSkillMax, max(0, pet.Slot))] {
			if skill < 0 {
				petSlot, skillSlot = i, j
				break
			}
		}
		if petSlot >= 0 {
			break
		}
	}
	if petSlot < 0 {
		return false
	}
	const title = "给宠物学习料理"
	budget := w.residentDiscretionaryGold(e)
	floors := []int{2003, 1003}
	if e.floor == angelRewardFloor || e.floor == 1003 {
		slices.Reverse(floors)
	}
	floors = append([]int{e.floor}, floors...)
	for _, floor := range floors {
		var shop *entity
		var line, price int
		for _, n := range w.floors[floor] {
			if n.npc == nil || n.hidden() || n.npc.Function != "PetSkillShop" {
				continue
			}
			for i, skill := range w.petSkillShopList(n) {
				cost := int(float64(skill.Price) * petSkillRate(n))
				if skill.ID == earthCookingSkill && cost >= 0 && cost <= budget &&
					(shop == nil || cost < price || cost == price && n.id < shop.id) {
					shop, line, price = n, i+1, cost
				}
			}
		}
		if shop == nil {
			continue
		}
		if e.floor != floor {
			if w.travelResidentEarthMission(e, floor, title) {
				return true
			}
			continue
		}
		e.aiActor.goal = "精灵召唤 · " + title
		if counter := residentCounter(shop); !counter.reached(e.x, e.y) {
			return w.walkResidentAngel(e, counter)
		}
		w.talkNPC(e, shop)
		defer func() { e.window = nil }()
		if win := e.window; win != nil && win.npc == shop.id && win.seq == seqPetSkillShop {
			e.noteResidentGold("为精灵召唤学习料理")
			w.npcWindowReply(e.id, shop.id, win.seq, BtnOK, fmt.Sprintf("%d|%d|%d|%d", line, petSlot+1, skillSlot+1, price))
			return e.pets.Pets[petSlot].Skills[skillSlot] == earthCookingSkill
		}
		return false
	}
	return false
}
