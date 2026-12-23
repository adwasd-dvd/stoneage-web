package world

import (
	"fmt"

	"sa/server/internal/proto"
)

// Manuscripts 34 and 37 share errands but not their order. Never use the
// first pet's nickname as a cursor. Asking for advice must be read-only.
const (
	northSix      = "north-37"
	northTen      = "north-34"
	northMail     = playerQuestPrefix + marjuPlan
	northAxe      = playerQuestPrefix + yamPlan
	northFlower   = playerQuestPrefix + shellFlowerPlan
	northSixGuide = "北岛六连依次做马祖送信、贝壳换花、梦德三村、矿证、亚姆送斧、萨顿秘药。梦德领奖后可先回萨村寄放。"
	northTenGuide = "北岛十连从矿证、梦德、萨顿、马祖到亚姆，再经迷幻洞窟、贝壳换花、阿布买水去萨岛环岛。双子草和水均可跳过。" + sotBranchHint
)

func (w *World) northHandoffs(e *entity, entries []proto.AssistScript) []proto.AssistHandoff {
	if e.inv == nil {
		return nil
	}
	held := map[int]int{}
	for _, it := range parsePool(e.char.Pool) {
		if it != nil {
			held[it.ID] += it.count()
		}
	}
	out := make([]proto.AssistHandoff, 0, 3)
	for _, group := range []string{northSix, northTen} {
		id, hint, optional := w.northNext(e, group, held)
		for _, a := range entries {
			if id != "" && a.ID == id && a.Native {
				if a.Reason != "" {
					hint += " " + a.Reason
				} else if a.GoldBudget > 0 {
					hint += fmt.Sprintf(" 本段预算 %d 石币，先核对余票和报价。", a.GoldBudget)
				}
				break
			}
		}
		out = append(out, proto.AssistHandoff{Group: group, Script: id, Hint: hint})
		if optional != "" {
			out = append(out, proto.AssistHandoff{Group: group + "-optional", Script: optional})
		}
	}
	return out
}

func (w *World) northNext(e *entity, group string, stored map[int]int) (string, string, string) {
	stop := func(msg string) (string, string, string) { return "", msg, "" }
	next := func(id, msg string) (string, string, string) { return id, msg, "" }
	if e.assistTask != nil && (e.assistTask.state == "running" || e.assistTask.state == "paused") {
		return stop("已有脚本运行中，结束后再核对进度。")
	}
	if e.assistOffer != nil {
		return stop("已有断点，请先核对恢复选项和本次费用。")
	}
	if _, n := jotProgress(e); n != 0 {
		return stop("请先处理南岛检查石，保留贝壳。")
	}
	b, station := sotProgress(e)
	for id := 2575; id <= 2587; id++ {
		if stored[id] > 0 {
			return stop("寄放店还有萨岛检查石，请先核对，勿重复报名。")
		}
	}
	if station < 0 {
		return stop("检查石重复，请先整理。")
	}
	for _, item := range []int{2687, 2414, 2416, 2423, 2419, 2420, 2428, 2429, 2430, 2431, 2474} {
		if w.countItem(e, item)+stored[item] > 1 {
			return stop(fmt.Sprintf("物品 %d 重复，请先核对背包与寄放记录。", item))
		}
	}
	if e.eventDone(9) && (!e.eventDone(10) || !e.eventDone(11) || !e.eventDone(12)) ||
		e.eventDone(38) && !e.eventDone(37) || e.eventDone(5) && !e.eventDone(3) {
		return stop("领奖记录与前置事件不符，请核对原委托。")
	}
	if e.eventNow(37) && !e.eventDone(37) && !w.hasItem(e, 2687) || e.eventNow(3) && !e.eventDone(3) && !w.hasItem(e, 2416) || e.eventNow(5) && !e.eventDone(5) && !w.hasItem(e, 2423) || e.eventNow(2) && !e.eventDone(2) && !w.hasItem(e, 2414) {
		return stop("已接委托但缺交付物，请核对寄放店和原任务，勿重复领取。")
	}
	if e.eventDone(2) && (!w.hasItem(e, 2415) && stored[2415] == 0 || w.hasItem(e, 2414)) {
		return stop("送花有两个方向，请核对仙尼亚的花和贝壳，勿重置委托。")
	}
	if e.eventDone(38) && w.hasItem(e, 2687) || e.eventDone(5) && (w.hasItem(e, 2416) || w.hasItem(e, 2423)) || e.eventDone(9) && (w.hasItem(e, 2419) || w.hasItem(e, 2420)) {
		return stop("已领奖但仍有交付物，请先核对。")
	}
	// Multiple open requests do not identify which one the player meant.
	active := ""
	for _, stage := range []struct {
		id   string
		open bool
	}{
		{northMail, !e.eventDone(38) && (e.eventNow(37) || e.eventDone(37) || e.eventNow(38))},
		{northFlower, !e.eventDone(2) && e.eventNow(2)},
		{mengID, !e.eventDone(9) && (e.eventNow(9) || e.eventNow(10) || e.eventNow(11) || e.eventDone(10) || e.eventDone(11) || e.eventDone(12))},
		{northAxe, !e.eventDone(5) && (e.eventNow(3) || e.eventDone(3) || e.eventNow(5))},
		{sadonID, !e.eventDone(13) && e.eventNow(13)},
	} {
		if stage.open {
			if active != "" || station > 0 {
				return stop("有多个进行中的委托，请先手选原分段。")
			}
			active = stage.id
		}
	}
	if active != "" {
		return next(active, "先继续已接取的委托。")
	}
	if station > 0 {
		if group == northSix {
			return stop("六连不接环岛，请单独核对萨岛检查石。")
		}
		a := w.sotEntry(e)
		if b == 1 && station == 11 && e.floor == fishingVillage && w.sotEleventhWalkOffer(e).ID == sotReturnGateQuest {
			return next(sotDReturnGate, "保留检查石，步行重返查罕关前，手动挑战后继续。")
		}
		return next(a.ID, a.Progress+"。已有检查石，无需重新报名。")
	}
	var order []string
	if group == northSix {
		order = []string{northMail, northFlower, mengID, mineID, northAxe, sadonID}
	} else {
		order = []string{mineID, mengID, sadonID, northMail, northAxe, northFlower}
	}
	for _, id := range order {
		switch id {
		case mineID:
			if w.hasItem(e, 2474) {
				continue
			}
			if stored[2474] > 0 || stored[2477] > 0 && !w.hasItem(e, 2477) {
				return stop("寄放店有鉴定书或采石权利书，请先核对，勿重买。")
			}
			if group == northSix && e.floor == 1200 {
				return next(samugirStoreID, "梦德已领奖，先回萨村。寄放物品需逐件确认。")
			}
			if e.floor == 1009 {
				return stop("核对寄放物和余票，出店到萨村再继续采矿。")
			}
			if e.floor == 2009 || e.floor == 2006 || e.floor == 7407 || e.floor == 7119 || e.floor == 7203 || e.floor == 7305 {
				return stop("先从寄放店核对萨村单人羽毛 13061，抵达萨村后继续采矿。")
			}
			return next(mineID, "从萨村采矿换鉴定书，已有权利书请保留。"+miningSpaceGuide)
		case mengID:
			if !e.eventDone(9) {
				return next(mengID, "梦德三村，按保护石和各村领奖记录续做。")
			}
		case sadonID:
			if !e.eventDone(13) {
				if group == northSix && e.floor == 1400 && e.eventDone(5) {
					return next(yamTripID, "送斧已完成，带改良斧和矿证回萨村。")
				}
				return next(sadonID, "从柯奥或萨村接萨顿委托，留足背包空间。")
			}
		case northMail:
			if e.eventDone(38) {
				continue
			}
			if e.floor == 1300 {
				if _, it := w.playerHeldFeather(e, 1300); it != nil {
					return next(northMail, "马祖送信，核对萨村和霍特尔往返票。")
				}
			}
			if e.floor == 2009 && group == northSix {
				return stop("核对寄放票，取卡坦、渔村和萨村羽毛，先去卡坦。")
			}
			return next(marjuApproachID, "马祖送信前先备票。请先核对寄放余票。")
		case northAxe:
			if e.eventDone(5) {
				continue
			}
			if e.floor == 1400 && w.hasItem(e, 13070) && w.hasItem(e, 13072) {
				return next(northAxe, "已备卡坦和霍特尔单人票，确认送斧。")
			}
			return next(yamTripID, "先到卡坦备齐送斧用票，已有票不必重买。")
		case northFlower:
			if e.eventDone(2) {
				continue
			}
			if group == northTen {
				if e.floor == 10408 {
					return next(wellReturnID, w.wellHint(e))
				}
				if e.floor >= 10402 && e.floor < 10408 {
					return next(wellRouteID, "已在迷幻洞窟内，带路至商人处。可跳过购买。")
				}
				if e.floor == 1400 && !w.hasItem(e, 11950) && stored[11950] == 0 {
					return northFlower, "可直接回渔村换花，也可先去迷幻洞窟。双子草按需手动购买。", wellRouteID
				}
			}
			if !e.eventNow(2) && (w.hasItem(e, 2414) || stored[2414] > 0 || w.hasItem(e, 2415) || stored[2415] > 0) {
				return stop("已有贝壳或花但未确认委托方向，请先核对用途。")
			}
			return next(northFlower, "从渔村找弥生，贝壳另有用途，交出前请确认。")
		}
	}
	if group == northSix {
		return stop("六连已完成，不再接环岛。")
	}
	if nearSOT(e, sotStops[b][13], 1) {
		return stop("当前在领奖处且已无检查石，请核对奖励。不会自动重新报名。")
	}
	line := []string{"C", "D"}[b]
	msg := "三龙记录对应萨岛 " + line + " 线。请先核对是否已领奖，勿重复报名。"
	switch e.floor {
	case 10006:
		return next(abuFromSixth, "可从六层（25,50）去查罕关前。若跳过买水，回渔村再继续。")
	case 10007:
		if e.y >= 40 {
			return stop("请手动挑战查罕，胜利后再继续。")
		}
		if e.x == 37 && e.y == 24 || w.hasItem(e, abuWater) || stored[abuWater] > 0 {
			return next(abuToMarina, "阿布的水每瓶 100 石币，可跳过购买。步行回渔村。")
		}
		return next(abuToShop, "到卖水人旁停下，可手动购买或跳过。")
	case 2000:
		if !w.hasItem(e, abuWater) && stored[abuWater] == 0 {
			return sotApproach, msg + "在（65,58）出发，可先选阿布带路。", abuFromMarina
		}
		return next(sotApproach, msg+"已有阿布的水，在（65,58）出发。")
	case 1000:
		if nearSOT(e, sotStops[b][0], 1) {
			return stop(msg + "没有检查石，无法区分首次报名与已领奖。确认未领奖后手选「萨岛环岛 SOT-" + line + "」。")
		}
	}
	return stop(msg + "若要继续，请回渔村（65,58），或前往萨村柜台（33,56）。")
}

// A live choice by the resident takes precedence over manuscript order.
// Explain it only when the same step is supported by current evidence.
func (w *World) residentNorthKnowledge(e *entity) *questKnowledge {
	r := e.aiActor.resident
	if r.script != nil || r.sharedAssist != nil || e.assistTask != nil || r.intent.Goal != "quest" || !w.now().Before(r.intent.Until) {
		return nil
	}
	id := residentSelectedBid(r.intent).Quest
	var title string
	switch id {
	case marjuPlan, yamPlan, shellFlowerPlan:
		id = playerQuestPrefix + id
		p, ok := playerAssistPlan(id)
		if !ok {
			return nil
		}
		title = p.Title
	case marjuApproachID, mengID, sadonID, samugirStoreID:
	case mineID:
		title = "矿证"
	case yamTripID:
		title = "亚姆送斧往返"
	default:
		return nil
	}
	for _, h := range w.northHandoffs(e, nil) {
		if h.Script != id {
			continue
		}
		if k := w.questKnowledgeFor(e, id); k != nil {
			return k
		}
		if title != "" {
			return &questKnowledge{Quest: title, Phase: "prepare", Next: h.Hint, Level: e.char.Level, FreeBag: w.freeBagSlots(e)}
		}
	}
	return nil
}
