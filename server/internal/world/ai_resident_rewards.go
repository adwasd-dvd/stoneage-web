package world

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

//go:embed resident_pet_reference.json
var residentPetReferenceJSON []byte

type residentPetReference struct {
	Growth [4]float64 `json:"growth"` // HP, attack, defense, speed.
	Where  string     `json:"where"`
}

var residentPetReferences = func() map[string]residentPetReference {
	var refs map[string]residentPetReference
	if err := json.Unmarshal(residentPetReferenceJSON, &refs); err != nil {
		panic(err)
	}
	return refs
}()

func residentGrowthFit(e *entity, growth [4]float64) float64 {
	hp, atk, def, speed := growth[0], growth[1], growth[2], growth[3]
	switch e.aiActor.resident.disposition.Style {
	case "冲级":
		return hp + 7*atk + 3*def + 4*speed
	case "结伴":
		return hp + 4*atk + 5*def + 5*speed
	case "养宠":
		return 2*hp + 5*(atk+def+speed)
	default:
		return hp + 5*atk + 5*def + 4*speed
	}
}

func (w *World) residentBuybackQuote(e *entity, def *data.ItemDef) int {
	if def.DropAtLogout || def.VanishDrop || def.Cost <= 0 || strings.HasPrefix(def.Name, "*") {
		return 0
	}
	c := e.aiActor.resident.circuit
	best := 0
	for _, floor := range []int{c.marketFloor, c.gearShopFloor, c.accessoryShopFloor} {
		for _, shop := range w.floors[floor] {
			if shop.npc == nil || shop.hidden() || !ordinaryAIShop(shop) {
				continue
			}
			if quote, ok := w.npcSellPrice(shop, def); ok && quote > best && quote < maxGold(e.char.Trans)-e.char.Gold {
				best = quote
			}
		}
	}
	return best
}

func (w *World) residentRewardGearValue(e *entity, def *data.ItemDef, state residentDecisionState) (float64, string) {
	slot := residentGearSlot(e, def, w.residentItemValue)
	if slot < 0 {
		return 0, ""
	}
	if w.canEquip(e, &Item{ID: def.ID}, slot) == nil {
		if gain := w.residentEquipmentOfferValue(def) - w.residentItemValue(e.inv[slot]); gain > 0 {
			return min(12, float64(gain)/8), "可自用升级"
		}
	}
	// Only value spare gear with a better, compatible replacement already worn.
	// Match the regular resident sale policy for spirits and special gear.
	worn := w.itemDef(e.inv[slot])
	if worn == nil || w.residentItemValue(e.inv[slot]) <= w.residentEquipmentOfferValue(def) ||
		!def.CanPetMail || def.UseFunc != "" || def.AttachFunc != "" || def.DetachFunc != "" ||
		def.MagicID >= 0 && (worn.MagicID != def.MagicID || worn.MagicMP > def.MagicMP) {
		return 0, ""
	}
	if quote := w.residentBuybackQuote(e, def); quote > 0 {
		return min(6, float64(quote)/float64(max(80, state.Reserve))), fmt.Sprintf("已有更好的装备，村里收购报价 %d 石币", quote)
	}
	return 0, ""
}

func (w *World) residentQuestOpportunity(e *entity, plan activities.Plan, step activities.Step, state residentDecisionState) residentChoice {
	bid, _ := w.timedQuestOpportunity(e, plan, step, state)
	return bid
}

// Return the scoring estimate directly so the planner never parses localized text.
func (w *World) timedQuestOpportunity(e *entity, plan activities.Plan, step activities.Step, state residentDecisionState) (residentChoice, int) {
	if w.deferIslandForMM(e, plan.ID) {
		return residentChoice{}, 0
	}
	// Dream Light is a handoff. Until the delivery route is available,
	// picking it up alone must not attract residents or score travel.
	if plan.ID == "dream-light" {
		return residentChoice{}, 0
	}
	reward := plan.Reward
	rewardTemp := 0
	if plan.ID == "five-brothers" && len(reward.Pets) == len(fiveBrothersRewards) {
		choice := w.residentFiveBrothersReward(e)
		rewardTemp = choice.petTemplate
		reward.Item, reward.Pets = choice.item, []string{choice.pet}
	}
	value := 4.0
	if residentRebirthCavePlan(plan.ID) {
		value = 24
	}
	var reasons []string
	if plan.ID == "hero-shell" && e.eventDone(2) {
		reasons = append(reasons, "重领入岛需要的贝壳")
	}
	if _, earned := e.aiActor.resident.milestones[fmt.Sprintf("quest:%d", plan.Event)]; !earned {
		for _, quest := range w.game.Quests {
			if quest.ID == plan.Event && quest.State == "已完成" {
				points := residentQuestMilestonePoints(plan.Event)
				value = float64(points)
				reasons = append(reasons, fmt.Sprintf("首次完成 +%d 行为分", points))
				break
			}
		}
	}
	if item := w.game.Items[reward.Item]; reward.Item > 0 && item != nil {
		reasons = append(reasons, item.Name)
		if reward.Unlock == "" {
			if gear, reason := w.residentRewardGearValue(e, item, state); gear > 0 {
				value += gear
				reasons = append(reasons, reason)
			}
		}
	}
	// The bracelets exchange 37 points of attack for agility or vice versa.
	if plan.ID == lovePower && e.char.Str > e.char.Dex || plan.ID == loveHeart && e.char.Dex > e.char.Str {
		value += 12
		reasons = append(reasons, "手环契合自身加点")
	}
	if reward.Unlock != "" && (reward.Item == 0 || !w.hasItem(e, reward.Item)) {
		reasons = append(reasons, reward.Unlock)
		value += 9
		if state.Career == "完成成人礼" || state.Level >= 80 && plan.ID == "hero-water-stone" {
			value += 5
		}
		if state.Level >= 65 && e.eventDone(4) && state.PetLevel+8 >= state.Level && state.PetHP >= 75 {
			// A resident with a combat-ready main pet can invest in
			// unlocks instead of paying to collect another Lv.1 pet first.
			value += 8
		}
	}
	if len(reward.Pets) > 0 {
		value += w.residentQuestPetValue(e, reward.Pets, rewardTemp, state)
		reasons = append(reasons, strings.Join(reward.Pets, "／"))
	}
	if reward.SpendPet != 0 {
		for _, pet := range e.pets.Pets {
			if pet != nil && pet.TempNo == reward.SpendPet && pet.Level == 30 {
				value -= 3
				if pet == w.petAt(e, e.pets.Battle) || pet == w.petAt(e, e.pets.Ride) {
					value -= 9
				}
				reasons = append(reasons, "需交出已练好的宠物")
				break
			}
		}
	}
	// The gates have no event flag. Include the optional final reward
	// in the value of continuing the climb, without committing to a trade.
	if (plan.ID == "compass-guardians" || plan.ID == "compass-summit") && e.floor >= 31603 && e.floor <= 31609 {
		if prize := w.compassRewardValue(e); prize > 0 {
			value += prize
			reasons = append(reasons, "十楼随机奖池中有尚未持有的物品")
		}
	}
	distance := max(abs(e.x-step.Target.At[0]), abs(e.y-step.Target.At[1]))
	if (plan.ID == foobaPlan || plan.ID == "five-brothers" || plan.ID == shellFlowerPlan || plan.ID == "dark-cave-entry") && step.Target.Action == "feather" {
		// The flight starts in place. (0,0) is not a walking destination.
		distance = 0
	}
	minutes := float64(max(3, reward.Minutes)) + float64(distance)/30
	// The accepted rescue is on its hand-in leg even though its borrowed
	// gate step describes the start of the independent entry activity.
	if step.Phase == "submit" || plan.ID == heroIslandRescuePlan && step.PlanID == "hero-island-entry" {
		minutes = 2 + float64(distance)/30
		if plan.ID == foobaFatherPlan {
			// Same room, one exchange, no return trip.
			minutes = 1 + float64(distance)/30
		}
	} else if e.eventNow(plan.Event) {
		minutes *= .65
	}
	if step.Target.Action == "battle" && (state.HP < 80 || state.PetHP < 60 || state.PetLevel+12 < state.Level) {
		minutes *= 1.5
		reasons = append(reasons, "计入挑战风险")
	}
	if plan.ID == "five-brothers" && step.Phase == "accept" && step.Target.Action == "feather" && step.Target.To == 5106 && e.floor == 31610 {
		if score := w.brothersFollowUp(e); score > 0 {
			// Estimate the two opportunities together, without committing to either reward.
			value = (value + minutes*score) / 2
			reasons = append(reasons, "领奖后余票可接黄金羚羊，届时重新评估")
		}
	}
	if plan.ID == "goaya" && step.Phase == "accept" && (e.floor == 3110 && step.Target.To == 4000 || e.floor == 4000) && w.canPlanGoayaMail(e) {
		value = (value + minutes*mailStartValue) / 2
		reasons = append(reasons, "领宠后可带贝壳送信换红玉手环，届时再评估")
		if e.floor == 4000 && preferredQuestFeather(e, 13064, 13044) >= 0 && e.pets.freeCount() >= 2 && w.freeBagSlots(e) >= 5 && w.residentRanchReady(e) {
			value += minutes * ranchWorkValue / 2
			reasons = append(reasons, "留票可在送信后返村打工")
		}
	}
	if plan.ID == foobaPlan && step.Phase == "accept" && e.floor == 3000 {
		if score, reason := w.foobaFollowUp(e, state); score > 0 {
			value += minutes * score
			reasons = append(reasons, reason)
		}
	}
	// From the feather landing or beside Baal, credit only a
	// feasible logging job and rank it again once the permit is earned.
	if plan.ID == "forestry-permit" && step.Phase == "accept" && e.floor == 3300 && step.Target.Floor == 3300 && (distance <= 1 || southFeatherStop(e)) && w.canPlanCedar(e) {
		value = max(value, minutes*cedarWorkValue)
		reasons = append(reasons, "已到乌鲁力村，持加加羽毛，领证后可伐木换手环和 20000 石币")
	}
	if plan.ID == "forestry-permit" && step.Phase == "accept" && step.Target.To == 3300 && w.cedarAfterJan(e) {
		// Split the value of the wood job over preparation and collection.
		value += minutes * (cedarWorkValue / 2)
		reasons = append(reasons, "自备乌鲁力和加加羽毛，领证后可伐木换手环和 20000 石币")
	}
	return residentChoice{"quest", fmt.Sprintf("%s · %s · 预计还需 %.1f 分钟", plan.Title, strings.Join(reasons, "，"), minutes),
		max(0, min(6, value/minutes))}, int(math.Round(minutes * 60))
}

// A selected native exchange identifies its reward by template. An imported
// script may supply only names, which remain estimates for that script.
func rewardPetMatch(name string, rewardTemp int, candidate string, temp int) bool {
	if rewardTemp != 0 {
		return rewardTemp == temp
	}
	return name == candidate
}

// A different template with the same name has no independent growth
// estimate in the name-indexed guide. Do not count it as an equal substitute.
func rewardPetAlternative(e *entity, names []string, rewardTemp int, candidate string, temp int, expected float64) (exact, comparable bool) {
	for _, name := range names {
		if rewardPetMatch(name, rewardTemp, candidate, temp) {
			return true, false
		}
		if name == candidate {
			return false, false
		}
	}
	ref, known := residentPetReferences[candidate]
	return false, known && expected > 0 && residentGrowthFit(e, ref.Growth) >= expected
}

func (w *World) residentQuestPetValue(e *entity, names []string, rewardTemp int, state residentDecisionState) float64 {
	value := 3.0
	if state.PetLevel == 0 || state.PetLevel+12 < state.Level || state.PetHP < 40 {
		value += 6
	}
	if e.aiActor.resident.disposition.Style == "养宠" {
		value += 3
	}
	if e.pets.freeCount() <= 1 {
		value -= 2
	}
	for _, pet := range e.pets.Pets {
		if pet == nil {
			continue
		}
		for _, name := range names {
			if rewardPetMatch(name, rewardTemp, pet.Name, pet.TempNo) && pet.Level >= max(5, state.PetLevel-5) {
				value -= 5
			}
		}
	}
	var expected float64
	for _, name := range names {
		expected += residentGrowthFit(e, residentPetReferences[name].Growth)
	}
	expected /= float64(len(names))
	if pet := w.petAt(e, e.pets.Battle); expected > 0 && measuredResidentGrowth(pet) {
		if growth := w.petExt(pet).Real; len(growth) == 4 {
			measured := [4]float64{float64(growth[3]) / 100, float64(growth[0]) / 100,
				float64(growth[1]) / 100, float64(growth[2]) / 100}
			if observed := residentGrowthFit(e, measured); observed > 0 {
				value += min(5, max(-4, 12*(expected/observed-1)))
			}
		}
	}
	if _, wild := w.residentBabyHuntTarget(e, 2); wild != nil {
		exact, comparable := rewardPetAlternative(e, names, rewardTemp, wild.Name, wild.TempNo, expected)
		if exact {
			return max(0, value-3)
		}
		if comparable {
			value -= 2
		}
	}
	for _, peer := range w.floors[e.floor] {
		if peer == e || peer.aiActor == nil || peer.aiActor.resident == nil || peer.busy() ||
			peer.party != nil || peer.fs&fsTrade == 0 || chebyshev(e, peer) > 2 {
			continue
		}
		offer := w.residentPetMarketOffer(peer)
		if offer == nil || !w.residentPetWorthBuying(e, offer) {
			continue
		}
		exact, comparable := rewardPetAlternative(e, names, rewardTemp, offer.pet.Name, offer.pet.TempNo, expected)
		if exact || comparable {
			return max(0, value-2.5)
		}
	}
	return max(0, value)
}

// A prepared resident leaving Jaja can trade the antidote in the same room.
// Count half the potential follow-up score and rank the actual exchange anew.
func (w *World) foobaFollowUp(e *entity, state residentDecisionState) (float64, string) {
	if !w.hasItem(e, 2481) || w.residentQuestFeatherCount(e, "feather:3300") < 2 {
		return 0, ""
	}
	return w.foobaRewardOpportunity(e, state)
}
func (w *World) foobaRewardOpportunity(e *entity, state residentDecisionState) (float64, string) {
	if w.hasItem(e, 1264) ||
		!w.residentIslandQuestReady(e) || state.PetLevel < 60 || w.residentDownBlocked(e, 138) || w.residentSharedTrainingDanger(e, 138) {
		return 0, ""
	}
	follow, ok := playerAssistPlan(playerQuestPrefix + foobaFatherPlan)
	if !ok || len(follow.Stage) != 1 || w.residentActivityNPC(follow.Stage[0].Target) == nil {
		return 0, ""
	}
	prize := w.game.Items[follow.Reward.Item]
	if prize == nil {
		return 0, ""
	}
	gear, reason := w.residentRewardGearValue(e, prize, state)
	if gear <= 0 {
		return 0, ""
	}
	return min(6, (4+gear)/(1+3.0/30)) / 2, prize.Name + "可另换，" + reason
}

// Quote the existing hunt on a private copy after the tower ticket.
// One pet slot is needed for each quest. Never assign a pet or spend a
// ticket here; actual travel and the next bid both check live state.
func (w *World) brothersFollowUp(e *entity) float64 {
	if e.pets.freeCount() < 2 || e.eventNow(31) || e.eventDone(31) || e.eventNow(30) || e.eventDone(30) || e.eventNow(54) || e.eventDone(54) {
		return 0
	}
	slot, item := w.residentScriptNamedItem(e, "feather:5106")
	if item == nil {
		return 0
	}
	probe, bag := *e, *e.inv
	if item.count() == 1 {
		bag[slot] = nil
	} else {
		ticket := *item
		ticket.Pile--
		bag[slot] = &ticket
	}
	probe.inv = &bag
	probe.floor = 31706
	probe.setEventDone(31)
	_, score := w.residentAntelope(&probe)
	return score
}
