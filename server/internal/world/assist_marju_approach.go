package world

import "sa/server/internal/proto"

const marjuApproachID = playerQuestPrefix + "marju-approach"

// North 37, lines 80–296. Only the Hottar ticket is needed for the
// return from the maze. A later Katan purchase belongs to the Meng trip.
func (w *World) marjuApproachEntry(e *entity) proto.AssistScript {
	a := proto.AssistScript{ID: marjuApproachID, Title: "卡坦步行到霍特尔 · 马祖送信备票", Native: true, Category: "任务", Folder: "版本任务 › 1.82", Purpose: "50 级起单人带萨村羽毛，从卡坦步行到霍特尔。两地羽毛单人、全体均可。已有霍特尔羽毛留 1 格，缺票留 2 格，确认后花 2000 石币向巫女买一张。到马祖身边后选择水田家送信。", Steps: []string{"卡坦南门到霍特尔", "备齐霍特尔羽毛", "到马祖身边"}}
	plan, ok := playerAssistPlan(playerQuestPrefix + marjuPlan)
	_, sa := w.playerHeldFeather(e, 1000)
	_, hot := w.playerHeldFeather(e, 1300)
	switch {
	case w.north34Counter(e):
		a.Title = "萨顿交件后 · 马祖送信备票"
		a.Progress = "萨顿已交件"
		a.Reason = w.north34MailHint(e)
		a.Purpose = a.Reason
	case e.floor != 1400 && e.floor != 1300 && e.floor != 1302 && !(e.floor == 100 && e.x >= 245 && e.x <= 630 && e.y >= 150 && e.y <= 220):
		a.Reason = "请从卡坦村出发"
	case e.char.Level < 50 || e.party != nil || e.bus != nil:
		a.Reason = "请达到 50 级后单人出发"
	case e.eventNow(37) || e.eventDone(37) || e.eventDone(38) || w.hasItem(e, 2687) || w.hasItem(e, 2697):
		a.Reason = "请核对水田家送信进度"
	case sa == nil:
		a.Reason = "请先备好萨村羽毛，单人或全体均可"
	case residentHasFreight(e) || w.automaticWarpBlocked(e):
		a.Reason = automaticWarpAdvice
	case !ok || len(plan.Stage) == 0 || w.residentActivityNPC(plan.Stage[0].Target) == nil:
		a.Reason = "请核对马祖"
	case (e.floor == 1400 || e.floor == 100) && !w.sotCDetourReady(sotCKatan):
		a.Reason = "请核对卡坦到霍特尔的道路"
	case (hot == nil || e.floor == 1302) && !w.sotCHotelDoors():
		a.Reason = "请核对霍特尔商店出入口"
	case w.freeBagSlots(e) < 1+boolInt(hot == nil):
		a.Reason = "请给羽毛和邮寄物留足背包空间"
	case hot == nil:
		a.GoldBudget = sotReturnPrice
		if e.char.Gold < sotReturnPrice || isResident(e) && w.residentDiscretionaryGold(e) < sotReturnPrice {
			a.Reason = "补买霍特尔羽毛需要 2000 石币"
		} else if w.sotReplacement(e, sotShop(9, 1302)).shop == nil {
			a.Reason = "请核对霍特尔巫女的羽毛和售价"
		}
	}
	if (e.floor == 1300 || e.floor == 1302) && w.north34Mail(e) {
		a.Progress = "已到霍特尔"
		a.Title = "霍特尔 · 马祖送信备票"
		a.Purpose = "在霍特尔备齐返程羽毛后前往马祖身边，再选水田家送信。"
	}
	return a
}

func (w *World) north34MailHint(e *entity) string {
	if e.char.Level < 50 || e.party != nil || e.bus != nil {
		return "请达到 50 级后单人出发"
	}
	if residentHasFreight(e) || w.automaticWarpBlocked(e) {
		return automaticWarpAdvice
	}
	if e.floor == 2009 && w.hasItem(e, 13070) && w.hasItem(e, 13061) && w.hasItem(e, 13062) {
		return "可用卡坦单人票飞到卡坦，再步行到霍特尔。保留萨村、渔村票。也可备霍特尔单人票直飞，缺返程票需另补 2000 石币。"
	}
	if !w.hasItem(e, 13072) || !w.hasItem(e, 13061) {
		before := ""
		if e.floor == 1112 {
			before = "先回记录点，"
		}
		return before + "在寄放店备霍特尔和萨村单人羽毛各一张。可寄放渔村、柯奥余票，每件 50 石币。缺票请先补齐。"
	}
	return "使用霍特尔单人羽毛直飞，保留萨村票。到村后选马祖送信备票，缺返程票留两格并备 2000 石币。"
}

func (w *World) stepMarjuApproach(e *entity, t *playerAssistTask) {
	a := w.marjuApproachEntry(e)
	if a.Reason != "" {
		w.finishPlayerAssistTask(e, "stopped", a.Reason)
		return
	}
	if a.GoldBudget > t.goldRemaining {
		w.finishPlayerAssistTask(e, "stopped", "羽毛已变动，请重新确认")
		return
	}
	switch {
	case e.floor == 1400 || e.floor == 100:
		t.sendStatus(e, "running", a.Steps[0], false)
		w.mineWalk(e, t, 1400, append(katanToHottar(), classicWalkPoint{613, 195, 0}, classicWalkPoint{622, 194, 1300}))
	case a.GoldBudget > 0:
		t.sendStatus(e, "running", a.Steps[1], false)
		if e.floor == 1300 {
			w.sotHotelShopDoor(e, t, 33, 42, 1302)
			return
		}
		spec := sotShop(9, 1302)
		if !spec.goal.reached(e.x, e.y) {
			w.sotHotelShopDoor(e, t, spec.goal.x, spec.goal.y, 0)
			return
		}
		offer := w.sotReplacement(e, spec)
		t.goldRemaining = 0
		if offer.shop == nil || !w.buyActivityShopItem(e, offer) || !w.hasItem(e, 13072) {
			w.finishPlayerAssistTask(e, "stopped", "没有买到霍特尔羽毛")
		}
	case e.floor == 1302:
		w.sotHotelShopDoor(e, t, 15, 21, 1300)
	case e.x != 69 || e.y != 51:
		t.sendStatus(e, "running", a.Steps[2], false)
		w.sotHotelShopDoor(e, t, 69, 51, 0)
	default:
		w.finishPlayerAssistTask(e, "done", "已到马祖身边，可选择水田家送信")
	}
}

// North 37 stops at Marju. Ticket eligibility comes from the same live
// check as the walk. The guide never carries approval to buy a ticket.
func (w *World) marjuApproachKnowledge(e *entity) *questKnowledge {
	a := w.marjuApproachEntry(e)
	_, hot := w.playerHeldFeather(e, 1300)
	k := &questKnowledge{Quest: a.Title, Phase: "prepare", Level: e.char.Level, RequiredLevel: 50, FreeBag: w.freeBagSlots(e), NeedFree: 1 + boolInt(hot == nil)}
	switch {
	case a.Reason != "":
		k.Next = a.Reason
	case e.floor == 1400 || e.floor == 100:
		k.Phase = "walk"
		k.Next = "从卡坦南门步行到霍特尔"
		if hot == nil {
			k.Next += "，缺霍特尔羽毛，补票需确认 2000 石币"
		} else {
			k.Next += "，已有霍特尔羽毛，无需购买"
		}
	case hot == nil:
		k.Phase = "ticket"
		k.Next = "到霍特尔商店找巫女，确认后花 2000 石币买一张霍特尔羽毛"
	case e.floor == 1302:
		k.Phase, k.Next = "exit", "已有霍特尔羽毛，从商店出口回村找马祖，无需购买"
	default:
		k.Phase, k.Next = "arrival", "到霍特尔村马祖身边（69,51）后再选水田家送信"
	}
	return k
}
