package world

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/data"
)

func residentExchangeItem(w *World, e *entity, def *data.ItemDef) *Item {
	item := w.newItem(def)
	item.QuestReward = e.aiActor != nil && e.aiActor.resident != nil && (data.EquipSlot(def.Type) >= 0 || def.ID == 2506)
	return item
}

func (w *World) recordResidentPetAcquisition(e *entity, pet *Pet, kind, text string) {
	if e.aiActor != nil && !pet.EventPet && w.awardResidentMilestone(e, fmt.Sprintf("pet-acquired:%d", pet.TempNo), 3) {
		text += " · 首次获得此种宠物 +3 分"
	}
	w.recordAIProfile(e.aiActor, kind, text)
}

// Choose a practical equipment slot, including the weaker accessory slot.
func residentGearSlot(e *entity, def *data.ItemDef, score func(*Item) int) int {
	slot := data.EquipSlot(def.Type)
	if slot == data.SlotDeco1 && score(e.inv[data.SlotDeco2]) < score(e.inv[slot]) {
		return data.SlotDeco2
	}
	return slot
}

func (w *World) residentSpareGear(e *entity, slot int) *data.ItemDef {
	def := w.aiTradeItem(e, slot)
	if def == nil || def.DropAtLogout || !def.CanPetMail || def.UseFunc != "" ||
		def.AttachFunc != "" || def.DetachFunc != "" {
		return nil
	}
	item := e.inv[slot]
	if item.Inlay != "" || item.Magic != nil {
		return nil
	}
	target := residentGearSlot(e, def, w.residentItemValue)
	if target < 0 || e.inv[target] == nil || w.residentItemValue(e.inv[target]) <= w.residentItemValue(item) {
		return nil
	}
	if def.MagicID >= 0 {
		worn := w.itemDef(e.inv[target])
		if worn == nil || worn.MagicID != def.MagicID || worn.MagicMP > def.MagicMP {
			return nil
		}
	}
	return def
}

func (w *World) residentGearOffer(e *entity, floor int, nearby bool) residentShopOffer {
	var best residentShopOffer
	if !w.aiActors.adaptiveTraining {
		return best
	}
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		def := w.residentSpareGear(e, slot)
		if def == nil || w.residentListingHeld(e, slot) {
			continue
		}
		for _, n := range w.floors[floor] {
			if n.npc == nil || n.hidden() || !ordinaryAIShop(n) || (nearby && !residentCounter(n).reached(e.x, e.y)) {
				continue
			}
			price, ok := w.npcSellPrice(n, def)
			if ok && price > 0 && price < maxGold(e.char.Trans)-e.char.Gold &&
				(best.shop == nil || price > best.total || (price == best.total && n.id < best.shop.id)) {
				best = residentShopOffer{shop: n, slot: slot, count: 1, total: price}
			}
		}
	}
	return best
}

func (w *World) sellResidentGear(e *entity) bool {
	offer := w.residentGearOffer(e, e.floor, true)
	if offer.shop == nil {
		return false
	}
	item := e.inv[offer.slot]
	name, gold := w.itemName(item), e.char.Gold
	w.face(e, offer.shop)
	if !w.shopSell(e, offer.shop, fmt.Sprintf("%d|1", offer.slot)) {
		return false
	}
	source := "旧装备"
	if item.QuestReward {
		source = "退役任务装备"
	} else if item.Merged {
		source = "备用合成装备"
	}
	entry := fmt.Sprintf("向%s卖出%s「%s」，收入%d石币", offer.shop.name, source, name, e.char.Gold-gold)
	if w.awardResidentMilestone(e, fmt.Sprintf("gear-sale:%d", item.ID), 2) {
		entry += " · 首次处理 +2 分"
	}
	w.recordAIProfile(e.aiActor, "出售", entry)
	w.saveAIActor(e)
	return true
}

const residentCraftSkill = 200

func (w *World) residentCrafter(e *entity) *Pet {
	return w.residentRecipeCrafter(e, nil)
}

func (w *World) residentRecipeCrafter(e *entity, eligible []string) *Pet {
	for _, pet := range e.pets.Pets {
		if pet == nil || pet.Away || pet.HP <= 0 || pet.EventPet || pet.Guard ||
			len(eligible) != 0 && !slices.Contains(eligible, strconv.Itoa(pet.TempNo)) {
			continue
		}
		for _, id := range pet.Skills {
			if id == residentCraftSkill {
				return pet
			}
		}
	}
	return nil
}

func residentCraftMaterials(e *entity) (thread, hide int, ready bool) {
	thread, hide, threads := -1, -1, 0
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		if it := e.inv[slot]; it != nil {
			switch it.ID {
			case 11881: // 草的蔓
				thread, threads = slot, threads+it.count()
			case 11841: // 易破的皮
				hide = slot
			}
		}
	}
	return thread, hide, threads >= 2 && hide >= 0
}

func (w *World) residentCraftTrainer(e *entity, floor int) (trainer *entity, purchase string) {
	trainer, purchase, price := w.residentCraftLesson(e, floor)
	if trainer == nil || e.char.Gold-price < 300 {
		return nil, ""
	}
	return trainer, purchase
}

func (w *World) residentCraftLesson(e *entity, floor int) (trainer *entity, purchase string, cost int) {
	if !w.aiActors.adaptiveTraining || w.game.Battle == nil || e.aiActor.resident.returning {
		return nil, "", 0
	}
	if _, _, ready := residentCraftMaterials(e); !ready || w.residentCrafter(e) != nil {
		return nil, "", 0
	}
	petSlot, skillSlot := -1, -1
	for i, pet := range e.pets.Pets {
		if pet == nil || pet.Away || pet.HP <= 0 || pet.EventPet || pet.Guard {
			continue
		}
		for j, id := range pet.Skills {
			if id < 0 && (petSlot < 0 || petSlot == e.pets.Battle) {
				petSlot, skillSlot = i, j
				break
			}
		}
	}
	if petSlot < 0 {
		return nil, "", 0
	}
	for _, n := range w.floors[floor] {
		if n.npc == nil || n.npc.Function != "PetSkillShop" || n.hidden() {
			continue
		}
		for i, skill := range w.petSkillShopList(n) {
			price := int(float64(skill.Price) * petSkillRate(n))
			if skill.ID == residentCraftSkill && price >= 0 {
				return n, fmt.Sprintf("%d|%d|%d|%d", i+1, petSlot+1, skillSlot+1, price), price
			}
		}
	}
	return nil, "", 0
}

func (w *World) trainResidentCrafter(e *entity, trainer *entity, purchase string) {
	gold := e.char.Gold
	w.face(e, trainer)
	w.petSkillShopReply(e, trainer, purchase)
	e.window = nil
	if pet := w.residentCrafter(e); pet != nil {
		if r := e.aiActor.resident; r.credit.Principal > 0 && r.credit.Purpose == "学习加工" && e.char.Gold < gold {
			r.credit.Used = true
		}
		w.recordAIProfile(e.aiActor, "合成", fmt.Sprintf("花%d石币教%s学会加工，准备试做装备", gold-e.char.Gold, pet.displayName()))
		w.saveAIActor(e)
	}
}

// Basic clothing uses the thread and hide combination described by players.
// The native skill consumes the materials and rolls the actual result.
func (w *World) craftResidentEquipment(e *entity) bool {
	r := e.aiActor.resident
	if w.game.Battle == nil || r.returning || w.now().Before(r.nextCraft) || w.freeBagSlots(e) == 0 {
		return false
	}
	thread, hide, ready := residentCraftMaterials(e)
	if !ready {
		return false
	}
	crafter := w.residentCrafter(e)
	if crafter == nil {
		return false
	}
	r.nextCraft = w.now().Add(5 * time.Minute)
	var existing [data.ItemSlots]*Item
	copy(existing[:], e.inv[:])
	w.tryResidentCraft(e, crafter, []int{thread, hide}, residentClothingRecipe)
	result := "试做合成服，未产出装备"
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		it := e.inv[slot]
		def := w.itemDef(it)
		if it != nil && it != existing[slot] && it.Merged && def != nil && data.EquipSlot(def.Type) >= 0 {
			result = "用草的蔓和易破的皮合成了「" + def.Name + "」"
			break
		}
	}
	w.recordAIProfile(e.aiActor, "制作", result)
	w.saveAIActor(e)
	return true
}

type scriptCraftPreparation struct {
	target  *data.ItemDef
	crafter *Pet
	slots   []int
	missing []*data.ItemDef
}

func (w *World) prepareScriptCraft(e *entity, args []string) (prep scriptCraftPreparation, reason string) {
	if len(args) < 4 || w.game.Battle == nil {
		return prep, "加工配方缺少成品或材料"
	}
	prep.target = w.game.Items[scriptNumber(args[0])]
	if prep.target == nil || !prep.target.CanMergeTo {
		return prep, "本服目录没有该加工成品"
	}
	prep.crafter = w.residentRecipeCrafter(e, strings.Split(args[1], "|"))
	if prep.crafter == nil {
		return prep, "先准备本配方已实测适用、学会加工且健康的宠物"
	}
	for _, id := range args[2:] {
		def := w.game.Items[scriptNumber(id)]
		if def == nil || !def.CanMergeFrom || def.DropAtLogout || def.VanishDrop {
			return prep, "本服目录没有可安全使用的加工材料"
		}
		slot := -1
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if item := e.inv[i]; item != nil && item.ID == def.ID && !item.QuestReward && !slices.Contains(prep.slots, i) {
				slot = i
				break
			}
		}
		if slot < 0 {
			prep.missing = append(prep.missing, def)
		} else {
			prep.slots = append(prep.slots, slot)
		}
	}
	return prep, ""
}

func (w *World) residentScriptCraft(e *entity, attempt bool, args []string) string {
	prep, reason := w.prepareScriptCraft(e, args)
	if attempt && len(prep.missing) > 0 {
		return "缺少加工材料「" + prep.missing[0].Name + "」"
	}
	if reason != "" {
		return reason
	}
	if w.freeBagSlots(e) <= len(prep.missing) {
		return "加工需要预留材料格和一个成品格"
	}
	if !attempt {
		missingCost := 0
		for _, material := range prep.missing {
			missingCost += material.Cost
		}
		if w.residentDiscretionaryGold(e) < missingCost {
			return "保留补给钱后，买不起本次加工材料"
		}
		return ""
	}
	if w.now().Unix()-e.lastMerge < 1 {
		return "原生加工仍在冷却"
	}
	before := *e.inv
	w.tryResidentCraft(e, prep.crafter, prep.slots, prep.target.ID)
	outcome := w.scriptCraftOutcome(e, before, args[2:])
	w.recordAIProfile(e.aiActor, "制作", "尝试加工「"+prep.target.Name+"」 · "+outcome+" · 本次脚本只加工一次")
	w.saveAIActor(e)
	return ""
}

func (w *World) scriptCraftOutcome(e *entity, before inventory, materialIDs []string) string {
	outcome := "本次未见成品"
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if item := e.inv[i]; item != nil && item != before[i] && item.Merged {
			outcome = "产出「" + w.itemName(item) + "」"
			if slices.Contains(materialIDs, strconv.Itoa(item.ID)) {
				outcome = "返还材料「" + w.itemName(item) + "」"
			}
			break
		}
	}
	return outcome
}

func (w *World) pursueResidentPetQuest(e *entity) bool {
	return w.pursueResidentActivity(e, "goaya")
}
