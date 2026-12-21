package world

import (
	"crypto/rand"
	"fmt"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Only a fresh reply to this exact offer can spend anything. Rebuild it
// from live state on the reply tick. No generic resume or saved instruction
// owns the approval, even when a replacement item has the same name.
type mmOffer struct {
	prompt                 string
	npc                    *entity
	floor, slot, count, id int
	level                  int
	item                   *Item
	effect                 necklaceEffect
	alloc                  [4]int
}

func (w *World) mmAccept(e *entity, t *playerAssistTask, o mmOffer) bool {
	o.floor = e.floor
	if o.slot >= data.EquipSlots && o.slot < data.ItemSlots {
		o.item = e.inv[o.slot]
		if o.item == nil {
			w.pausePlayerAssistTask(e, "请重新核对道具")
			return false
		}
		o.id, o.count = o.item.ID, o.item.count()
	}
	if t.mm.pet != nil {
		o.alloc = t.mm.pet.Alloc
		o.level = t.mm.pet.Level
	}
	if t.mm.approved && t.mm.offer == o {
		t.mm.offer = mmOffer{}
		t.mm.approved = false
		return true
	}
	t.mm.offer = o
	t.ticketPrompt = rand.Text()
	w.pausePlayerAssistTaskFor(e, mmConsent, o.prompt)
	return false
}

func (w *World) mmFly(e *entity, t *playerAssistTask, to int) {
	var id int
	var landing, village string
	switch to {
	case 1000:
		id, landing, village = 13061, "0 1000 92 99", "萨姆吉尔村"
	case fishingVillage:
		if e.floor == fishingVillage || w.mmLeaveElderHouse(e, t) {
			return
		}
		id, landing, village = 13062, "0 2000 65 58", "渔村"
	case 3000:
		id, landing, village = 13063, "0 3000 94 97", "加加村"
	case 4000:
		id, landing, village = 13064, "0 4000 66 55", "卡鲁它那"
	case 5000:
		id, landing, village = 13065, "0 5000 45 53", "福尔德村"
	case 3400:
		id, landing, village = 13066, "0 3400 63 48", "奇喀喀"
	case 5106:
		id, landing, village = 13067, "0 5106 20 36", "达那村"
	case 1400:
		id, landing, village = 13070, "0 1400 74 104", "卡坦"
	case 3300:
		id, landing, village = 13071, "0 3300 69 51", "乌鲁力"
	default:
		w.pausePlayerAssistTask(e, "未核对单人羽毛落点，请自行转场")
		return
	}
	slot, reason := w.singleQuestFlightSlot(e, id, to, landing, village, "，或自行到达后继续")
	if reason != "" {
		w.pausePlayerAssistTask(e, reason)
		return
	}
	if slot != w.marefiaSoloFeather(e, id, landing) || noWarpFloors[e.floor] || w.questFeatherWouldDiscardItems(e) {
		w.pausePlayerAssistTask(e, "请核对传送限制和会被移除的物品，自行前往"+village+"再继续")
		return
	}
	if !w.mmAccept(e, t, mmOffer{slot: slot, prompt: fmt.Sprintf("确认消耗一张%s单人羽毛 #%d 前往%s？", village, id, village)}) {
		return
	}
	w.itemUse(e, slot, 0)
	if e.floor != to {
		w.pausePlayerAssistTask(e, "羽毛未能送达，请核对当前地图")
		return
	}
	t.mm.lastWalk = ""
	t.hasRoute, t.path = false, nil
}

func (w *World) stepMMStones(e *entity, t *playerAssistTask) {
	q, m := t.mm, t.mm.pet
	if m.Alloc == [4]int{50, 50, 50, 50} {
		w.finishPlayerAssistTask(e, "done", mmStoneProgress(m))
		return
	}
	if m.Level >= 74 {
		w.finishPlayerAssistTask(e, "stopped", mmStoneProgress(m))
		return
	}
	best, gain, held := -1, 0, false
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		it := e.inv[i]
		if it == nil || !(it.ID >= 19629 && it.ID <= 19632 || it.ID >= 19672 && it.ID <= 19687) {
			continue
		}
		held = true
		d := w.itemDef(it)
		if d == nil || d.UseFunc != "ITEM_useOtherEditBase" || d.Type != data.ItemOther || d.Field == 1 || e.char.Trans == 0 && e.char.Level < d.Level {
			continue
		}
		if n := necklaceChange(m, it).safeGain(); n > gain {
			best, gain = i, n
		}
	}
	if best >= 0 {
		it := e.inv[best]
		change := necklaceChange(m, it)
		prompt := fmt.Sprintf("给第 %d 格「%s」使用一条%s #%d？%s，净增 %d 点。", q.slot+1, m.displayName(), w.itemDef(it).Name, it.ID, change, gain)
		if !w.mmAccept(e, t, mmOffer{slot: best, prompt: prompt, effect: change}) {
			return
		}
		before := m.Alloc
		w.itemUse(e, best, q.slot+1)
		if before == m.Alloc {
			w.pausePlayerAssistTask(e, "成长点未变，请核对项链和 MM")
		} else {
			q.fed++
		}
		return
	}
	if held {
		w.pausePlayerAssistTask(e, "没有可安全使用的成长项链，请先整理。"+w.mmStoneNext(e, m))
		return
	}
	if stone := w.mmSocketMaterial(e); stone != 0 {
		if w.freeBagSlots(e) < 1 {
			w.pausePlayerAssistTask(e, "请为成长项链留一个背包空位")
			return
		}
		if e.floor != fishingVillage {
			w.mmFly(e, t, fishingVillage)
			return
		}
		n := w.shinzoContactAt(fishingVillage, shinzoGrandmaContact)
		if !w.mmAt(e, t, n.x, n.y, 1, "前往渔村祖母身边") {
			return
		}
		slot := w.mmItemSlot(e, stone)
		if slot < 0 {
			w.pausePlayerAssistTask(e, "请重新核对背包灵石")
			return
		}
		prompt := fmt.Sprintf("确认让祖母消耗一颗%s #%d 随机镶嵌？成长项链可能有减项。", w.itemDef(e.inv[slot]).Name, stone)
		if !w.mmAccept(e, t, mmOffer{slot: slot, npc: n, prompt: prompt}) {
			return
		}
		before := w.countItem(e, stone)
		w.runShinzoDialogue(e, n, activities.Step{DialogueType: "exchange", Target: activities.Route{Action: "exchange"}})
		if w.countItem(e, stone) != before-1 {
			w.pausePlayerAssistTask(e, "镶嵌未完成，请核对祖母对话")
		}
		return
	}
	if t.start.ID == mmFeedOnly {
		// Spare feathers or a valid cave do not authorize a hunt here.
		for _, s := range MarefiaStoneReferences() {
			if w.hasItem(e, s.Item) {
				w.pausePlayerAssistTask(e, "祖母未开放镶嵌。"+w.mmStoneNext(e, m))
				return
			}
		}
		hint := "背包没有灵石或成长项链。如需打石，请另选收集目标。"
		if q.fed > 0 {
			w.finishPlayerAssistTask(e, "done", fmt.Sprintf("已喂养 %d 条项链。", q.fed)+hint+mmStoneProgress(m))
		} else {
			w.pausePlayerAssistTask(e, hint)
		}
		return
	}
	id, hint := w.mmStoneHandoff(e)
	if h := mmHunts[id]; h.Item != 0 {
		w.stepMMHunt(e, t, h)
		return
	}
	// An earlier quest branch can prevent socketing despite having a
	// stone. Do not go on collecting when the next exchange is blocked.
	if e.eventDone(69) && e.eventDone(70) && w.freeBagSlots(e) >= 2 {
		var best stoneHunt
		for _, s := range MarefiaStoneReferences() {
			if w.hasItem(e, s.Item) {
				w.pausePlayerAssistTask(e, hint)
				return
			}
			h := mmHunts[s.Script]
			if !h.ready(w, e) || !h.needsGrowth(e) {
				continue
			}
			if h.Floor == e.floor || best.Floor != e.floor && w.importedAssistRoutes[h.Script].script != nil && (best.Item == 0 || m.Alloc[h.stat] < m.Alloc[best.stat]) {
				best = h
			}
		}
		if best.Item != 0 {
			w.stepMMHunt(e, t, best)
			return
		}
	}
	w.pausePlayerAssistTask(e, hint)
}

func (w *World) mmItemSlot(e *entity, id int) int {
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if it := e.inv[i]; it != nil && it.ID == id {
			return i
		}
	}
	return -1
}

// Only phases with a verified native contact enter the old event69_1..7
// dialogue. Do not treat a helper's victory or an arrival as a quest flag.
func (w *World) stepMMClaim(e *entity, t *playerAssistTask) {
	k := w.shinzoKnowledge(e, shinzoQuest)
	if k.Phase == "done" || k.Phase == "unconfirmed" || k.Phase == "adult" || k.FreeBag < k.NeedFree {
		w.pausePlayerAssistTask(e, k.summary())
		return
	}
	if (k.Phase == "accept" || k.Phase == "grandma" || k.Phase == "amulet" || k.Phase == "gate") && w.mmLeaveElderHouse(e, t) {
		return
	}
	step := activities.Step{DialogueType: "exchange", Target: activities.Route{Action: "exchange"}}
	var n *entity
	var prompt string
	var item int
	switch k.Phase {
	case "accept":
		if e.floor == fishingVillage {
			n = w.shinzoNPC(e.floor)
			step.DialogueType, step.DialogueEvent = "request", 69
		}
	case "grandma":
		if e.floor == 5000 {
			w.mmFly(e, t, fishingVillage)
			return
		}
		if e.floor == fishingVillage {
			n = w.shinzoContactAt(e.floor, shinzoGrandmaContact)
		}
	case "amulet", "gate":
		if e.floor == fishingVillage {
			w.mmFly(e, t, 5000)
			return
		}
		if e.floor == 30600 && k.Phase == "amulet" {
			n = w.shinzoNPC(e.floor)
		}
		if e.floor == 30606 && k.Phase == "gate" {
			n = w.shinzoNPC(e.floor)
			item, prompt = 19621, "确认向卡卡金宝交一枚护身符进洞？"
		}
	case "bead", "jade", "confirm":
		if e.floor == 30602 {
			n = w.shinzoNPC(e.floor)
			if k.Phase == "jade" {
				step.DialogueType, step.DialogueEvent = "request", 70
				item, prompt = 19623, "确认把黑玉交给新藏？"
			}
		}
	case "battle":
		if e.floor == 30605 {
			n = w.shinzoNPC(e.floor)
			if n == nil || !w.npcEnemyValid(n) || w.npcEnemyBusy(n) || w.belowEncounterHP(e, 65) {
				w.pausePlayerAssistTask(e, "请先检查体力和蛙王状态")
				return
			}
			step.Target.Action = "battle"
			prompt = "确认单人挑战里昂蛙王？" + w.shinzoSoloAdvice(e)
		}
	case "exchange":
		if e.floor == 30607 {
			n = w.shinzoNPC(e.floor)
			item, prompt = 19622, "确认用金珠换黑玉？"
		}
	}
	if n == nil {
		id, hint := w.shinzoHandoff(e)
		if hint == "" {
			hint = k.Next
		}
		w.mmLeg(e, t, id, hint)
		return
	}
	if !w.mmAt(e, t, n.x, n.y, 1, "前往"+n.name+"身边") {
		return
	}
	// The same elder also handles unrelated hand-ins. Even a verified
	// contact may only process the exact current event69 branch.
	if n.npc.Function == "ExChangeMan" && !w.mmQuestExchange(e, n, k.Phase) {
		w.pausePlayerAssistTask(e, "当前原生对话与找新藏进度不符，请接管核对")
		return
	}
	if prompt != "" {
		slot := -1
		if item > 0 {
			slot = w.mmItemSlot(e, item)
			if slot < 0 {
				w.pausePlayerAssistTask(e, k.Next)
				return
			}
		}
		if !w.mmAccept(e, t, mmOffer{slot: slot, npc: n, prompt: prompt}) {
			return
		}
	}
	floor := e.floor
	w.runShinzoDialogue(e, n, step)
	if k.Phase == "grandma" && e.eventDone(70) && w.hasItem(e, 19624) && hasShinzoMarefia(e) {
		w.finishPlayerAssistTask(e, "done", "已领取一代 MM 和任务项链，可选择普通或满石培养")
		return
	}
	if e.fight == nil && e.floor == floor && w.shinzoKnowledge(e, shinzoQuest).Phase == k.Phase {
		w.pausePlayerAssistTask(e, "对话后未确认进度，请接管。"+k.Next)
	}
}

func (w *World) stepMMBless(e *entity, t *playerAssistTask) {
	b := t.mm.pair
	if why := w.petBlessingAdvice(e); why != "" {
		w.pausePlayerAssistTask(e, why)
		return
	}
	if e.floor != spiritKingFloor || outsideKingRoom(e) {
		if kingGateIncomplete(e) {
			w.pausePlayerAssistTask(e, "先完成四洞，再过精灵王房间的守门人")
			return
		}
		if e.floor != spiritKingFloor {
			id := "quest:dark-cave-entry"
			if e.floor >= 32011 && e.floor <= 32020 {
				id = "quest:dark-cave-upper"
			} else if e.floor >= 32001 && e.floor <= 32010 {
				id = "quest:dark-cave-maze"
			}
			w.mmLeg(e, t, id, w.petCaveAdvice(e))
			return
		}
		n := w.shinzoContactAt(e.floor, petBlessingGate)
		if n == nil {
			w.pausePlayerAssistTask(e, "未找到原生守门人")
			return
		}
		if w.mmAt(e, t, n.x, n.y, 1, "前往精灵王房间") && !w.passRebirthGate(e, n) {
			w.pausePlayerAssistTask(e, "守门人未放行，请核对条件")
		}
		return
	}
	n := w.shinzoContactAt(e.floor, petBlessingKing)
	if n == nil || n != b.king {
		w.pausePlayerAssistTask(e, "未找到原生精灵王")
		return
	}
	if !w.mmAt(e, t, n.x, n.y, 1, "前往精灵王身边") {
		return
	}
	if !w.selectPetBlessing(e, b) {
		w.finishPlayerAssistTask(e, "stopped", "未确认转宠窗口，已停止")
		return
	}
	w.finishPlayerAssistTask(e, "done", fmt.Sprintf("已选第 %d 格战宠「%s」，请核名后亲自确认。确认将交出 MM，清除相关灵石和灵项链，战宠回到 1 级。", b.slot+1, b.name))
}

func (w *World) mmQuestExchange(e, n *entity, phase string) bool {
	_, block, event, _, ok := w.exSelect(e, n, 0)
	if !ok {
		return false
	}
	field := func(key string) string { v, _ := data.ArgField(block, key); return v }
	switch phase {
	case "accept":
		return event == 69 && field("TYPE") == "REQUEST"
	case "amulet":
		return field("GetItem") == "19621" && field("DelItem") == ""
	case "bead":
		return field("GetItem") == "19622" && field("DelItem") == ""
	case "exchange":
		return field("GetItem") == "19623" && field("DelItem") == "19622"
	case "jade":
		return event == 70 && field("DelItem") == "19623"
	case "confirm":
		return field("EndSetFlg") == "69"
	case "grandma":
		return field("GetPet") == "1479" && field("GetItem") == "19624" && field("EndSetFlg") == "70"
	}
	return false
}
