package world

import (
	"fmt"
	"strings"
)

// Do not attach this guide to the general-purpose Ford flight.
func shinzoGuideID(id string) bool {
	switch id {
	case shinzoQuest, shinzoStart, shinzoFord, shinzoShop, shinzoGate, shinzoFirst, shinzoBoss, shinzoHelp, shinzoJade, shinzoReturn, shinzoExit, shinzoGrandma:
		return true
	}
	return false
}

// Read the live event69_1..7 stages, never the route's intended outcome.
// A helper can reach the far side of the fight without earning a black jade.
func (w *World) shinzoKnowledge(e *entity, id string) *questKnowledge {
	k := &questKnowledge{Quest: "精灵王后传 · 找新藏", Level: e.char.Level, FreeBag: w.freeBagSlots(e)}
	bead, jade := w.hasItem(e, 19622), w.hasItem(e, 19623)
	switch {
	case id == shinzoHelp:
		k.Phase, k.Next = "helper", "帮打路线只到蛙王旁，加入持金珠者的队伍。帮打不代表自己完成委托"
	case (id == shinzoReturn || id == shinzoJade || id == shinzoExit) && !bead && !jade && !e.eventNow(70) && !e.eventDone(69):
		k.Phase, k.Next = "helper-return", "帮打者可经新藏处步行出洞回福村。本人做任务须另行核对委托，不能凭帮打领取黑玉"
	case e.eventDone(70):
		k.Phase, k.Next = "done", "已完成祖母领宠步骤，补领项链不会再发一只玛蕾菲雅。"
		if hasMatureMarefia(e) {
			k.Next += w.petCaveAdvice(e)
		}
	case !e.eventDone(4):
		k.Phase, k.Next = "adult", "先完成成人礼，再到渔村找愿藏的祖父"
	case e.eventDone(69):
		switch {
		case !e.eventNow(70) || jade || bead || w.hasItem(e, 19621):
			k.Phase, k.Next = "unconfirmed", "委托与领宠进度不一致，先核对新藏对话和任务物品。"
		case e.floor != 5000 && !atFishingHub(e.floor):
			k.Phase, k.Next = "return", "已完成新藏委托，出洞后经福村回渔村找祖母，领取前预留一个宠位和一个道具格"
		case hasShinzoMarefia(e) || w.hasItem(e, 19624):
			k.Phase, k.Next = "unconfirmed", "已有一代玛蕾菲雅或项链，请核对领取进度，不要重复领取。"
		case e.pets.freeCount() == 0:
			k.Phase, k.Next = "pet-space", "领取玛蕾菲雅前先寄存宠物，留一个宠位和一个道具格，不要丢宠"
		default:
			k.Phase, k.Next, k.NeedFree = "grandma", "在渔村（49,47）找愿藏的祖母领取玛蕾菲雅和项链，保留一个宠位", 1
			if e.floor == 5000 {
				k.Next = "从福村回渔村，再" + k.Next
				if _, ticket := w.playerHeldFeather(e, fishingVillage); ticket != nil && ticket.count() == 1 && k.FreeBag == 0 {
					k.NeedFree = 0
					k.Next += "。用完这张渔村羽毛可腾出一个道具格"
				}
			}
		}
	case e.eventNow(70) && (!e.eventNow(69) || bead || jade) || bead && jade:
		k.Phase, k.Next = "unconfirmed", "请核对委托进度与金珠、黑玉，暂勿交付。"
	case !e.eventNow(69):
		k.Phase, k.Next = "accept", "到渔村（50,48）找愿藏的祖父接委托，出发前备好返程渔村羽毛"
	case e.floor < 30601 || e.floor > 30607 || e.floor == 30606:
		if w.hasItem(e, 19621) {
			k.Phase, k.Next = "gate", "每人单独找卡卡金宝（29,9），确认进洞会交出一枚护身符"
		} else {
			k.Phase, k.Next, k.NeedFree = "amulet", "从福村前往库伊家找库伊老爷爷（15,10）领护身符", 1
		}
		if jade || bead || e.eventNow(70) {
			k.Next += "，重新进洞后接续委托"
		}
		if e.floor == fishingElderHouse {
			k.Next = "先从渔村村长家步行出门，核对去福村和回渔村的羽毛后再出发。" + k.Next
		}
	case e.eventNow(70):
		k.Phase, k.Next = "confirm", "已交黑玉，再和新藏（47,23）对话一次完成委托后再出洞"
	case jade:
		k.Phase, k.Next = "jade", "带黑玉回新藏（47,23）交付，交完再对话一次"
	case bead && e.floor == 30607:
		k.Phase, k.Next = "exchange", "在战后地图找里昂蛙王（7,9），用金珠换黑玉后再返回"
	case bead:
		k.Phase, k.Next = "battle", "持金珠者带队挑战里昂蛙王（7,9），战胜后再与蛙王对话换黑玉"
	case e.floor == 30607:
		k.Phase, k.Next = "unconfirmed", "战后没有金珠或黑玉，先核对是否帮打。本人做任务需回新藏处领金珠。"
	default:
		k.Phase, k.Next, k.NeedFree = "bead", "在洞内找新藏（47,23）领金珠", 1
	}
	if e.floor == fishingElderHouse && (k.Phase == "accept" || k.Phase == "grandma") {
		k.Next = "已在渔村村长家，步行出门后再" + k.Next
	}
	switch k.Phase {
	case "accept", "amulet", "gate":
		if advice := w.shinzoDepartureAdvice(e); advice != "" {
			k.Next += "。" + advice
		}
	case "battle":
		if advice := w.shinzoSoloAdvice(e); advice != "" {
			k.Next += "。" + advice
		}
	}
	return k
}

// Quote only missing feathers at the departure village. This is advice,
// never permission to buy or to spend a resident's protected cash.
func (w *World) shinzoDepartureAdvice(e *entity) string {
	if e.floor != fishingVillage || !e.eventDone(4) || e.eventDone(69) || e.eventNow(70) || e.inv == nil || e.pets == nil {
		return ""
	}
	missing := []string{}
	total := 0
	quoted := true
	for _, dst := range []int{fishingVillage, 5000} {
		if _, held := w.playerHeldFeather(e, dst); held != nil {
			continue
		}
		name := "渔村"
		if dst == 5000 {
			name = "福村"
		}
		missing = append(missing, name)
		price := w.playerFeatherOffer(e, dst)
		if price.shop == nil {
			quoted = false
			continue
		}
		total += price.good.price
	}
	msg := "往返羽毛已备齐。"
	if len(missing) > 0 {
		msg = "还缺" + strings.Join(missing, "、") + "羽毛"
		if quoted {
			msg += fmt.Sprintf("，补齐需 %d 石币", total)
			cash := e.char.Gold
			if isResident(e) {
				cash = w.residentDiscretionaryGold(e)
			}
			if cash < total {
				msg += fmt.Sprintf("，可用石币还差 %d", total-cash)
			}
		} else {
			msg += "，本地无法报齐价格"
		}
		msg += "。"
	}
	if e.pets.freeCount() == 0 {
		msg += "宠栏已满，领宠前先寄放一只闲置宠物。"
	}
	return msg + w.shinzoSoloAdvice(e)
}

func (w *World) shinzoSoloAdvice(e *entity) string {
	if e.party != nil || e.pets == nil || w.game.Battle == nil {
		return ""
	}
	n := w.shinzoNPC(30605)
	if n == nil || !w.npcEnemyValid(n) || w.guardAttackRisk(e, n, n.name) == "" {
		return ""
	}
	return "单挑里昂蛙王风险高，建议进洞后组队，由持金珠的人带队。"
}

// A hub trip has its own command and retains the eventual quest separately.
func (t *playerAssistTask) shinzoGuide() string {
	if t.training != nil && t.training.hub != nil && t.training.hub.target == shinzoGrandma {
		return shinzoGrandma
	}
	if shinzoGuideID(t.start.ID) {
		return t.start.ID
	}
	return ""
}

// Do not infer that a player is doing the quest from a helper route.
// Only suggest an available walk. Native exchanges and fights stay manual.
func (w *World) shinzoHandoff(e *entity) (string, string) {
	if e.inv == nil || w.importedAssistRoutes[shinzoFirst].script == nil {
		return "", ""
	}
	guide := shinzoQuest
	if e.assistTask != nil && e.assistTask.shinzoGuide() != "" {
		guide = e.assistTask.shinzoGuide()
	}
	if (e.floor == 30607 || e.floor == 30605 || e.floor == 30602 && !e.eventNow(69)) && !w.hasItem(e, 19622) && !w.hasItem(e, 19623) && !e.eventNow(70) && !e.eventDone(69) && guide != shinzoHelp {
		guide = shinzoJade
	}
	k := w.shinzoKnowledge(e, guide)
	if k.FreeBag < k.NeedFree {
		return "", k.summary()
	}
	hint := k.Next
	id := ""
	switch k.Phase {
	case "accept":
		if e.floor == fishingVillage {
			id = shinzoStart
		}
	case "gate", "amulet", "bead", "confirm":
		if e.floor == fishingVillage {
			return "", "先备好渔村返程羽毛，再选交通「渔村-福村」。" + hint
		}
		id = w.shinzoApproach(e, w.hasItem(e, 19621))
		if id == shinzoExit {
			// The resident executes just the next portal. The full player
			// exit walk would pass through the house without stopping.
			door := "从后院经后门（266,287）进入库伊家。"
			if e.floor == 30606 {
				door = "先从洞口（0,6）回到后院。" + door
			}
			return "", door + hint
		}
		if e.floor == 5001 && k.Phase == "amulet" {
			id = shinzoShop
		}
		if e.floor == 30600 && k.Phase == "amulet" || e.floor == 30606 || e.floor == 30602 {
			id = ""
		}
		if e.eventNow(70) && !e.eventDone(69) && k.Phase != "confirm" {
			hint = "已交黑玉，还需再和新藏对话。" + hint
		}
	case "battle":
		if e.floor == 30602 {
			id = shinzoBoss
		}
	case "jade", "helper-return":
		switch e.floor {
		case 30607:
			id = shinzoJade
		case 30605:
			id = shinzoReturn
		case 30602:
			if k.Phase == "helper-return" {
				id = shinzoExit
			}
		}
	case "return":
		if e.floor == 30602 {
			id = shinzoExit
		}
	case "grandma":
		if e.floor == fishingVillage {
			id = shinzoGrandma
		}
	}
	if id != "" {
		d := w.importedAssistRoutes[id]
		if d.script == nil || !d.script.IncludesFloor(e.floor) {
			id = ""
		}
	}
	return id, hint
}

// The individual legs are shared. The character campaign also captures
// guardians and can rebirth the character, so never suggest it here.
func (w *World) petCaveAdvice(e *entity) string {
	if reason := w.petBlessingAdvice(e); reason != "" {
		return reason
	}
	next := ""
	if outsideKingRoom(e) || e.floor != spiritKingFloor {
		if kingGateIncomplete(e) {
			return "先完成四洞，守门人会检查通关进度。"
		}
		switch {
		case e.floor >= 32001 && e.floor <= 32010:
			next = "选「漆黑洞窟迷宫」，挑战漆黑的守护兽。"
		case e.floor >= 32011 && e.floor <= 32020:
			next = "选「漆黑洞窟深处」，单人过门，挑战帖拉所伊朵。"
		case e.floor == spiritKingFloor:
			next = "到漆黑洞窟底层后单人找守门人（31,51）。"
		default:
			next = w.petCaveDepartureHint(e)
		}
	}
	if e.floor != spiritKingFloor {
		battles := DarkCaveReferences()
		if e.floor < 32011 || e.floor > 32020 {
			next += "十层有 " + battles[0].strength()
		}
		next += "二十层有 " + battles[1].strength() + cavePreparation
	}
	return next + "主战宠符合转宠基本条件。找精灵王（31,28）本人核名确认。将交出 MM、清除对应灵石和灵项链，目标宠回到 1 级。"
}
