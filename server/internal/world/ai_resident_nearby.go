package world

import (
	"fmt"
	"strings"
	"time"

	"sa/server/internal/data"
)

type nearbyResidentConversation struct {
	actor     *entity
	until     time.Time
	request   *residentRequestQuote
	quoteGold int
	question  string
	reply     string
}

func (w *World) answerNearbyPlayer(player *entity, text string, hear func(*entity) bool) {
	now := w.now()
	conversation := &player.residentConversation
	// A changed subject also ends the guide thread while replies are on
	// cooldown. Keep the selected speaker, pending quote and its deadline.
	if marefiaTopic(conversation.reply) && !implicitMarefiaQuestion(text) {
		conversation.question, conversation.reply = "", ""
	}
	if player.aiActor != nil || player.fight != nil || w.aiActors == nil ||
		!w.aiActors.adaptiveTraining || strings.HasPrefix(text, "/") || now.Before(player.nextResidentReply) {
		return
	}
	greeting := strings.Contains(text, "你好") || strings.Contains(text, "在吗") || strings.Contains(text, "哈喽") ||
		strings.Contains(text, "嗨") || strings.Contains(text, "你们好") || strings.Contains(text, "嘿")
	orderInquiry := text == "约见" || text == "查询委托" || text == "取消委托" || text == "交货" || text == "领取委托"
	heroQuestion := heroGuideQuestion(text)
	petAnswer := petRebirthAnswer(text)
	travel, travelQuestion := w.publicFieldGuide(text)
	question := travelQuestion || heroQuestion || petAnswer != "" || text == "有活干吗" || orderInquiry || strings.ContainsAny(text, "？?") || strings.Contains(text, "求组") ||
		strings.Contains(text, "一起练级") || strings.Contains(text, "组队") || strings.Contains(text, "交换名片") ||
		strings.Contains(text, "帮我") || strings.Contains(text, "石币") || strings.Contains(text, "给你的钱") ||
		strings.HasSuffix(text, "吗") || strings.HasSuffix(text, "么")
	var reply *entity
	bestPriority := -1
	for _, actor := range w.floors[player.floor] {
		if actor.aiActor == nil || actor.aiActor.resident == nil || actor.busy() || actor.hidden() ||
			!player.visible[actor.id] || !hear(actor) || now.Before(actor.muteUntil) {
			continue
		}
		mentioned := strings.Contains(text, actor.name) || strings.Contains(text, strings.TrimSuffix(actor.name, "·AI"))
		followup := conversation.actor == actor && now.Before(conversation.until)
		ownsOrder := orderInquiry && actor.aiActor.commission.Player == player.char.ID
		if (!followup && !ownsOrder && now.Before(actor.aiActor.resident.nextPublicReply)) ||
			(!followup && !mentioned && !greeting && !question) {
			continue
		}
		priority := 0
		if mentioned {
			priority += 2
		}
		if followup {
			priority++
		}
		if ownsOrder {
			priority += 4
		}
		if priority > bestPriority || (priority == bestPriority && (chebyshev(player, actor) < chebyshev(player, reply) ||
			(chebyshev(player, actor) == chebyshev(player, reply) && actor.id < reply.id))) {
			reply, bestPriority = actor, priority
		}
	}
	if reply == nil {
		return
	}
	r := reply.aiActor.resident
	var previous [2]string
	var request *residentRequestQuote
	quoteGold := 0
	if conversation.actor == reply && now.Before(conversation.until) {
		request = conversation.request
		quoteGold = conversation.quoteGold
		previous = [2]string{conversation.question, conversation.reply}
	}
	*conversation = nearbyResidentConversation{actor: reply, until: now.Add(90 * time.Second), question: text, request: request, quoteGold: quoteGold}
	player.nextResidentReply = now.Add(3 * time.Second)
	r.nextPublicReply = now.Add(12 * time.Second)
	if travelQuestion {
		if travel.Title == mmStoneTitle {
			// chatLocked clips public messages to MaxChatRunes.
			if short, ok := stoneGuide(text, true); ok {
				travel = short
			}
		}
		w.replyInNearbyConversation(player, reply, travel.Text)
		return
	}
	if heroQuestion {
		w.replyInNearbyConversation(player, reply, heroGuideBranches)
		w.showHeroGuide(player, reply, colorWhite, text)
		return
	}
	if petAnswer == "" && marefiaTopic(previous[1]) && implicitMarefiaQuestion(text) {
		petAnswer = marefiaBox + marefiaRepeat
	}
	if petAnswer != "" {
		w.showPetRebirthGuide(player, reply, colorWhite, petAnswer)
		conversation.reply = petAnswer
		return
	}
	if message := w.residentCommissionReply(player, reply, conversation, text); message != "" {
		if conversation.quoteGold > 0 || conversation.request != nil {
			// Give the visitor time to approach the speaker and answer the quote.
			until := now.Add(15 * time.Second)
			if reply.aiActor.nextStep.Before(until) {
				reply.aiActor.nextStep = until
			}
			player.nextResidentReply = now.Add(400 * time.Millisecond)
		}
		w.replyInNearbyConversation(player, reply, message)
		return
	}
	var message string
	switch {
	case strings.TrimSpace(text) == "交换名片" || strings.TrimSpace(text) == "咱们交换名片吧":
		message = w.offerResidentCard(player, reply)
	case strings.Contains(text, "组队"), strings.Contains(text, "求组"), strings.Contains(text, "一起练级"):
		hp, _ := w.maxHPMP(reply)
		if r.returning || reply.party != nil || noPartyFloor(reply.floor) ||
			(reply.char.HP >= 0 && reply.char.HP*2 < hp) {
			message = "我这会儿走不开，晚点再一起吧。"
		} else {
			message = "可以，你走近点，咱们组上。"
		}
	case strings.Contains(text, "宠物"), strings.Contains(text, "战宠"):
		if slot := reply.pets.Battle; slot >= 0 && reply.pets.Pets[slot] != nil {
			message = "我现在带" + reply.pets.Pets[slot].displayName() + "出战。"
		} else {
			message = "这会儿还没带要出战的宠物。"
		}
	case strings.Contains(text, "钱"), strings.Contains(text, "石币"), strings.Contains(text, "捡到"):
		hp, _ := w.maxHPMP(reply)
		message = fmt.Sprintf("我身上有 %d 石币。", reply.char.Gold)
		if reply.char.HP >= 0 && reply.char.HP*2 < hp {
			if cost, found := w.residentHPTreatmentCost(reply); found && reply.char.Gold >= cost {
				r.returning, r.clinicVisited = true, false
				message += "我伤还没好，先拿一部分去医院。"
			} else {
				message += "还想攒点诊费，先在村子这边想办法。"
			}
		} else {
			message += "我先留些买补给，剩下再看要不要拿去周转。"
		}
	case strings.Contains(text, "练级"), strings.Contains(text, "去哪"), strings.Contains(text, "干嘛"):
		switch {
		case r.returning:
			message = "我得先回村补给，等伤养好再出去。"
		case r.trainingRoute != nil:
			message = "我正准备去" + r.trainingRoute.name + "练。"
		default:
			message = "我先在这一带练几场，看看经验怎么样。"
		}
	case greeting:
		message = "你好，" + player.name + "！"
	default:
		input := w.actorObservation(reply)
		input.Message, input.Speaker, input.Previous = text, player.name, previous
		prompt := "你是石器时代的一名普通冒险者。用一句简短口语接着附近聊天说，参考上一次对话和自己的真实状态。回复对方的问题，听不懂就有针对性地问一句。不要假称送出道具、收钱、组队或完成其他动作。只返回 JSON，reply 是台词。"
		if w.startActorChat(player, reply, input, prompt, func(result actorDecision) {
			if conversation.actor == reply && conversation.question == text && player.visible[reply.id] && !reply.busy() {
				w.replyInNearbyConversation(player, reply, w.nearbyReplyText(reply, result.Reply))
			}
		}) {
			return
		}
		message = w.nearbyReplyText(reply, "")
	}
	w.replyInNearbyConversation(player, reply, message)
}

func (w *World) nearbyReplyText(actor *entity, text string) string {
	reply := []rune(strings.TrimSpace(text))
	if len(reply) != 0 {
		return string(reply[:min(len(reply), MaxChatRunes)])
	}
	if actor.aiActor.resident.returning {
		return "我正赶回村补给。你是想找人一起练级，还是问去医院的路？"
	}
	return "我正找地方练级。你要问路线，还是想组队？"
}

func (w *World) replyInNearbyConversation(player, reply *entity, message string) {
	player.residentConversation.reply = message
	// Use the largest ordinary nearby volume so the conversation reaches the caller.
	w.chatLocked(reply.id, "near", message, colorWhite, 10)
	w.recordResidentMessage(reply, player, "公开喊话", message)
}

func (w *World) collectResidentLoot(e *entity) bool {
	r := e.aiActor.resident
	now := w.now()
	if e.busy() || e.isFollower() || now.Before(r.nextLootCheck) {
		return false
	}
	r.nextLootCheck = now.Add(3 * time.Second)
	var target *entity
	bestDist, bestValue := 0, 0
	for _, object := range w.floors[e.floor] {
		if object.ground == nil || object.ground.owner == e.char.ID {
			continue
		}
		dist := chebyshev(e, object)
		if dist > 4 {
			continue
		}
		value := w.residentLootValue(e, object)
		if value == 0 || target != nil && (dist > bestDist || dist == bestDist &&
			(value < bestValue || value == bestValue && object.id > target.id)) {
			continue
		}
		target, bestDist, bestValue = object, dist, value
	}
	if target == nil {
		return false
	}
	if bestDist > 1 {
		goal := aiWaypoint{x: target.x, y: target.y, radius: 1}
		if len(w.searchAIResidentPath(e, e.x, e.y, goal, 5)) == 0 {
			return false
		}
		w.walkAIResident(e, goal)
		r.nextLootCheck = now
		e.aiActor.goal = "拾取"
		return true
	}
	if bestDist != 0 {
		w.face(e, target)
	}
	name, gold := target.name, e.char.Gold
	w.pickOne(e, target)
	if e.char.Gold <= gold && w.floors[e.floor][target.id] != nil {
		return false
	}
	if target.kind == "gold" {
		name = fmt.Sprintf("%d 石币", e.char.Gold-gold)
		if hp, _ := w.maxHPMP(e); e.char.HP >= 0 && e.char.HP*2 < hp {
			if cost, found := w.residentHPTreatmentCost(e); found && gold < cost && e.char.Gold >= cost {
				r.returning, r.clinicVisited = true, false
			}
		}
	}
	e.aiActor.goal = "拾取"
	w.recordAIProfile(e.aiActor, "拾取", "捡起"+name)
	w.saveAIActor(e)
	return true
}

func (w *World) residentLootValue(e, object *entity) int {
	if object.kind == "gold" && e.char.Gold < maxGold(e.char.Trans) {
		return 100 + min(object.ground.gold, 100)
	}
	if object.kind == "pet" {
		pet := object.ground.pet
		if pet != nil && e.pets.free() >= 0 && !w.shinzoNeedsLastSlot(e) && !w.rescueNeedsLastSlot(e) && w.canCareForPet(e, pet) &&
			w.canAdoptGroundPet(e, object.ground) &&
			(e.pets.freeCount() >= 2 || w.residentNeedsReplacementPet(e) || w.residentPetHealPower(pet) > 0) {
			return 100
		}
		return 0
	}
	if object.kind != "item" || object.ground.item == nil || residentFullBag(e) || w.reserveAdultRiteBag(e) || w.shinzoClaimPending(e) && w.freeBagSlots(e) == 1 {
		return 0
	}
	item := object.ground.item
	def := w.itemDef(item)
	if def == nil || def.DropAtLogout || def.VanishDrop || strings.HasPrefix(def.Name, "*") ||
		def.Type == data.ItemWares {
		return 0
	}
	if w.residentPetBoxUsable(def) || w.residentPetHealingManual(def) > 0 || residentRedeemableItem(def) ||
		def.UseFunc == "ITEM_useLearnRideCode" {
		if w.countItem(e, def.ID) < 2 {
			return 110
		}
		return 0
	}
	if isBattleRecovery(def) || isEnergyRecovery(def) {
		return 90
	}
	if reserve := residentSupplyReserve(def); reserve > 0 && w.countItem(e, def.ID) >= reserve {
		// Leave room for meat, gear and quest rewards when ordinary supplies
		// are already stocked. A native buyer can justify extra stock.
		if w.freeBagSlots(e) <= 8 {
			return 0
		}
		for _, shop := range w.floors[e.aiActor.resident.circuit.marketFloor] {
			if shop.npc != nil && !shop.hidden() && ordinaryAIShop(shop) {
				if quote, ok := w.npcSellPrice(shop, def); ok && quote > 0 {
					return 10
				}
			}
		}
		return 0
	}
	if slot := residentGearSlot(e, def, w.residentItemValue); slot >= 0 &&
		w.residentItemValue(item) > w.residentItemValue(e.inv[slot]) && w.canEquip(e, item, slot) == nil {
		return 70
	}
	if def.Cost > 0 {
		return 10
	}
	return 0
}

func (w *World) offerResidentCard(player, actor *entity) string {
	if actor.book.find(player.char.ID) >= 0 && player.book.find(actor.char.ID) >= 0 {
		return "咱们已经交换过名片了。"
	}
	if player.fs&fsCard == 0 {
		return "你的交换名片开关关着。想留名片的话，打开后再来找我。"
	}
	if player.floor != actor.floor || chebyshev(player, actor) > 1 {
		return "走到我旁边，咱们交换名片。"
	}
	if actor.book.blank() < 0 || player.book.blank() < 0 {
		return "名片匣满了，腾出位置再交换吧。"
	}
	w.addAddressBook(actor, player)
	return "收好我的名片。"
}
