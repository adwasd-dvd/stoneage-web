package world

import (
	"crypto/sha256"
	"fmt"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const (
	radishID         = playerQuestPrefix + "eden-white-radish"
	radishTitle      = "动物园 · 借铲子挖一次白萝卜"
	gardenerShovel   = 19701
	radishTradeID    = playerQuestPrefix + "eden-radish-trade"
	radishTradeTitle = "动物园 · 找园丁换上等白萝卜"
	redRadishShop    = "柯奥产的红萝卜（12093）可到地图 1100（59,49）找特产品贩卖员购买，园内红萝卜田挖不到。"
)

const radishReturnTitle = "保留白萝卜，返回园丁身边"

func radishReturning(e *entity) bool {
	return e.assistTask != nil && e.assistTask.radishPicked
}

func (w *World) radishReturnPending(e *entity) bool {
	cp := e.assistOffer
	return (radishReturning(e) || (cp != nil && cp.Program == radishID && cp.Step == 3)) && w.hasWhiteRadish(e)
}

func radishResumeGap(e *entity) string {
	if e.floor != 7000 || e.party != nil {
		return "返程已暂停，请保留白萝卜，单人回到伊甸园（7000）后点「继续」。"
	}
	return ""
}

func (w *World) radishEntry(e *entity) proto.AssistScript {
	reason, progress := w.radishGap(e), ""
	if reason != "" {
		progress = "挖白萝卜 · 准备条件"
		if w.radishReturnPending(e) {
			progress = "已挖取 · 返程断点"
			reason = "无需重挖，请在断点栏点「继续」返回园丁身边。"
			if radishReturning(e) {
				progress, reason = "已挖取 · 正在返程", "正在返回园丁身边，请保留白萝卜。"
				if e.assistTask.state == "paused" {
					progress, reason = "已挖取 · 返程暂停", "返程已暂停，请保留白萝卜，准备好后点「继续」。"
					if gap := radishResumeGap(e); gap != "" {
						reason = gap
					}
				}
			} else if e.floor != 7000 || e.party != nil {
				reason = "请先携带白萝卜单人回到伊甸园（7000），再在断点栏点「继续」。"
			}
			return proto.AssistScript{ID: radishID, Reason: reason, Progress: progress, Title: radishTitle, Category: "任务", Folder: "版本任务 › 3.0 › 动物园任务", Native: true,
				Purpose: "保留背包中的白萝卜，移出后无法继续返程。返回园丁身边后再核对兑换条件。", Steps: []string{radishReturnTitle}}
		}
	}
	return proto.AssistScript{ID: radishID, Reason: reason, Progress: progress, Title: radishTitle, Category: "任务", Folder: "版本任务 › 3.0 › 动物园任务", Native: true,
		Purpose: "伊甸园内单人出发，先推进动物园剧情。留两格背包，已有伯特的铲子只需一格。只挖一次，品质随机。园丁兑换需要 19703，普通白萝卜（19702）不能替代。返回园丁身边后保留铲子和萝卜。" + w.sigPreparation(e),
		Steps:   []string{"缺铲子时按园丁当前位置借铲子", "到白萝卜（176,73）挖取，品质由原生任务决定", "返回园丁身边，自行决定是否对话"}}
}

func (w *World) radishTradeEntry(e *entity) proto.AssistScript {
	reason, progress := w.radishTradeGap(e), ""
	if reason != "" {
		progress = "园丁兑换 · 准备条件"
	}
	return proto.AssistScript{ID: radishTradeID, Reason: reason, Progress: progress, Title: radishTradeTitle, Category: "任务", Folder: "版本任务 › 3.0 › 动物园任务", Native: true,
		Purpose:     "从伊甸园单人出发，确认后自动寻找移动园丁，用指定红白萝卜各一根换上等白萝卜。不会处理铲子或喂食。" + redRadishShop,
		MaterialIDs: []int{19703, 12093}, Materials: []string{"白萝卜（19703）一根", "柯奥产的红萝卜（12093）一根"}}
}

// event83_2a removes every copy of each ingredient. Recheck on each step,
// including the tick that sends the keyword and answers the NPC.
func (w *World) radishTradeGap(e *entity) string {
	switch {
	case e.floor != 7000 || e.party != nil || e.bus != nil:
		return "请单人步行到伊甸园（7000）。"
	case isResident(e) && e.eventDone(83):
		return "已完成席格任务，不自动重复兑换。"
	case e.eventDone(82) || !e.eventNow(71) || !e.eventDone(81) || !e.eventNow(82) || (!e.eventNow(83) && !e.eventDone(83)):
		return "请先核对动物园委托进度。"
	}
	for id := 19704; id <= 19715; id++ {
		if w.hasItem(e, id) {
			return "已有上等白萝卜或后续任务物品，请勿重复兑换。"
		}
	}
	if w.hasItem(e, 19702) {
		if w.radishReturnPending(e) {
			return "普通白萝卜（19702）不能兑换。请保留到返程结束，再整理背包。"
		}
		return "请先移出普通白萝卜（19702），要用另一种同名白萝卜（19703）。"
	}
	if w.countItem(e, 19703) > 1 || w.countItem(e, 12093) > 1 {
		return "园丁会整批收走材料，请只带指定红白萝卜各一根。"
	}
	if w.countItem(e, 19703) != 1 {
		return "缺白萝卜（19703），可选「动物园 · 借铲子挖一次白萝卜」。"
	}
	if w.countItem(e, 12093) != 1 {
		return "还缺柯奥产的红萝卜（12093）。" + redRadishShop
	}
	// The native DelItem scans equipment too, unlike countItem.
	for _, it := range e.inv[:data.EquipSlots] {
		if it != nil && (it.ID == 19703 || it.ID == 12093) {
			return "装备栏也有同名材料，请先检查并整理。"
		}
	}
	return ""
}

// Mirrors the shovel and white radish branches of event83_2a and event83_9.
// A carried vegetable or quest reward can select an earlier dialogue branch.
func (w *World) radishGap(e *entity) string {
	switch {
	case e.floor != 7000:
		return "请先到伊甸园（地图 7000）"
	case e.party != nil:
		return "请单人进行挖萝卜任务"
	case e.eventDone(82):
		return "动物园任务已结束"
	case !e.eventNow(71) || !e.eventDone(81) || !e.eventNow(82) || (!e.eventNow(83) && !e.eventDone(83)):
		return "请先推进动物园任务，接到园丁相关委托后再来"
	}
	for id := 19702; id <= 19715; id++ {
		if w.hasItem(e, id) {
			return "已有白萝卜或后续任务物品，请先核对进度，不会自动丢弃"
		}
	}
	if w.freeBagSlots(e) < 1 {
		return "挖白萝卜需要一个背包空位"
	}
	if !w.hasItem(e, gardenerShovel) && w.freeBagSlots(e) < 2 {
		return "借铲子和挖白萝卜共需两个背包空位"
	}
	return ""
}

func reservedZooItem(e *entity, id int) bool {
	return radishQuestItem(id) || id == 12093 && e.eventNow(82) && !e.eventDone(82)
}

func radishQuestItem(id int) bool { return id >= gardenerShovel && id <= 19715 }

func (w *World) hasWhiteRadish(e *entity) bool { return w.hasItem(e, 19702) || w.hasItem(e, 19703) }

func (w *World) stepRadish(e *entity, t *playerAssistTask) {
	stop := func(reason string) { w.finishPlayerAssistTask(e, "stopped", reason) }
	trade := t.start.ID == radishTradeID
	if trade {
		if why := w.radishTradeGap(e); why != "" {
			stop(why)
			return
		}
	} else if t.radishPicked {
		if e.floor != 7000 || e.party != nil || !w.hasWhiteRadish(e) {
			stop("已挖取，位置或物品发生变化，请手动确认")
			return
		}
	} else if reason := w.radishGap(e); reason != "" {
		stop(reason)
		return
	}
	borrow := !w.hasItem(e, gardenerShovel)
	route := activities.Route{Floor: 7000, At: activities.Point{176, 73}, Action: "exchange", NPC: "add80/eden1/zoo2/event83_9"}
	keyword, detail := "", "前往菜地挖一根白萝卜"
	// Pin the reviewed argument files so a different exchange cannot be accepted.
	digest := "62437515c87db6f587391940a09b24d2d46463fa9087bb23384231f19bc4db29"
	if trade || borrow || t.radishPicked {
		route.Mobile, route.NPC = true, "add80/eden1/zoo2/event83_2a"
		keyword, detail = "铲子", "前往园丁处借伯特的铲子"
		digest = "5ea519176b071aca714ab2c904f1f8e2d06357fd8e904e3933cf340cf7855314"
	}
	if trade {
		keyword, detail = "啦啦", "寻找园丁，用红白萝卜各一根换上等白萝卜"
	}
	n := w.residentActivityNPC(route)
	if n == nil {
		stop("未找到园丁或白萝卜，请核对任务位置")
		return
	}
	route.At = activities.Point{n.x, n.y}
	if t.radishPicked {
		detail = "已挖到白萝卜，返回园丁身边"
	}
	t.sendStatus(e, "running", detail, false)
	goal := aiWaypoint{x: route.At[0], y: route.At[1], radius: 1}
	if !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, route, goal)
		return
	}
	if t.radishPicked {
		t.radishPicked = false // The arrival advice must reflect the completed return.
		w.finishPlayerAssistTask(e, "done", "已回到园丁身边，未交付白萝卜。请自行决定是否对话。"+w.sigPreparation(e))
		return
	}
	actual := fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg)))
	// The original table differs from the packaged gardener only in AcceptMsg text.
	if actual != digest && !((trade || borrow) && actual == "05b3e3d0456e09d74f2d82f50281b7917de494f9f5fb499bcd81a3df75e7fa29") {
		stop("园丁或白萝卜的任务配置有变化，请手动确认")
		return
	}
	t.answering = true
	defer func() { t.answering = false }()
	w.face(e, n)
	w.exchangeTalk(e, n, keyword)
	for range 10 {
		win := e.window
		if win == nil || win.npc != n.id {
			break
		}
		if trade || borrow {
			button := activityReply(activities.Step{Target: route, DialogueType: "exchange"}, 0, win)
			if button != 0 {
				w.npcWindowReply(e.id, n.id, win.seq, button, "")
				continue
			}
		}
		w.dismissWindow(e)
		break
	}
	if trade {
		if !w.hasItem(e, 19704) || w.hasItem(e, 19703) || w.hasItem(e, 12093) {
			stop("未确认兑换，请核对园丁对话和背包。")
			return
		}
		w.finishPlayerAssistTask(e, "done", "已换到上等白萝卜（19704）。"+w.sigPreparation(e))
		return
	}
	if borrow {
		if !w.hasItem(e, gardenerShovel) {
			stop("未借到伯特的铲子，请核对园丁对话")
		}
		return
	}
	if w.hasWhiteRadish(e) {
		t.radishPicked = true
		return
	}
	stop("没有取得白萝卜，请检查菜地和任务进度")
}

func (w *World) residentRadishReady(e *entity) bool {
	return w.residentGardenerReady(e, radishID) && w.radishGap(e) == ""
}

func (w *World) residentRadishTradeReady(e *entity) bool {
	return w.residentGardenerReady(e, radishTradeID) && e.eventNow(83) && !e.eventDone(83) && w.radishTradeGap(e) == ""
}

func (w *World) residentGardenerReady(e *entity, id string) bool {
	if e.floor != 7000 || !e.eventNow(82) {
		return false
	}
	a := e.aiActor
	r := a.resident
	return w.aiActors.adaptiveTraining && a.owner == nil && a.commission.State != "accepted" && !r.returning && r.prepTrip == nil && r.afterSupply == nil && r.script == nil && r.sharedAssist == nil && e.assistTask == nil && !e.busy() && e.window == nil &&
		!(r.lastScript == id && w.now().Before(r.lastScriptUntil)) && !w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: id})
}

// The first two exchanges in event83_1a destroy quest items before the
// feeding branches are reached. Read the bag only, never discard for a player.
func (w *World) sigPreparation(e *entity) string {
	hint := w.sigPreparationStage(e)
	if w.hasItem(e, 2414) {
		for _, id := range []int{19701, 19702, 19703, 12090, 12091, 12092, 12093} {
			if w.hasItem(e, id) {
				return "注意：带着贝壳和铲子、普通白萝卜或红萝卜中的任一件与里拉拉交谈，可能被收走任务物品。" + hint
			}
		}
	}
	return hint
}

func (w *World) sigPreparationStage(e *entity) string {
	if w.radishReturnPending(e) {
		return "先保留白萝卜，完成园丁返程后再核对任务进度。"
	}
	if w.hasItem(e, 19715) {
		if e.eventDone(82) && e.eventDone(83) && e.eventDone(81) && e.eventNow(71) {
			if !w.hasItem(e, 2414) {
				return "手上有 19715，请先准备不可思议的贝壳（2414），备好后重新打开脚本页核对其他物品。"
			}
			for _, id := range []int{19701, 19702, 19703, 12090, 12091, 12092, 12093} {
				if w.hasItem(e, id) {
					return "先别与里拉拉交谈！带着不可思议的贝壳时，若同时带铲子、普通白萝卜或红萝卜，确认后会被收走任务物品（19715）且没有奖励。请先移出冲突物品，铲子丢弃即消失。"
				}
			}
			for id := 19704; id <= 19714; id++ {
				if w.hasItem(e, id) {
					return "先别交付，其他萝卜可能和 19715 一起被收走。请先核对背包。"
				}
			}
			if w.countItem(e, 19715) != 1 {
				return "先别交付，携带多份 19715 会被整批收走。"
			}
			return "可向里拉拉说「啦啦」领取后续奖励，交付会收走 19715，换取 19719。"
		}
		return "已有后续任务物品（19715），请先核对剧情，不要再次兑换上等白萝卜。"
	}
	if e.eventDone(82) {
		return ""
	}
	if !e.eventNow(71) || !e.eventDone(81) || !e.eventNow(82) || (!e.eventNow(83) && !e.eventDone(83)) {
		return "请先接到寻找拉斯基的委托。"
	}
	id := 0
	for _, it := range e.inv {
		if it == nil || it.ID < 19702 || it.ID > sigRadish {
			continue
		}
		if id != 0 || it.Pile > 1 {
			return "有多根白萝卜，先别交付或喂食，可能同时损失多根。请先核对并保留当前进度。"
		}
		id = it.ID
	}
	if id == sigRadish {
		if e.eventDone(83) {
			return ""
		}
		return "过门用的白萝卜已备好，不必再喂里拉拉。"
	}
	if id >= 19704 {
		if w.hasItem(e, gardenerShovel) {
			return fmt.Sprintf("先别找里拉拉！保留当前白萝卜（%d）。伯特的铲子不能寄存，确认不再挖取后可手动丢弃铲子，丢弃即消失。处理后重新打开脚本页核对。", id)
		}
		for extra := 12090; extra <= 12093; extra++ {
			if w.hasItem(e, extra) {
				return "先别找里拉拉！请先把红萝卜移出背包，否则可能损失任务道具。"
			}
		}
		if !w.hasItem(e, 2414) {
			return "找里拉拉前请带上不可思议的贝壳（2414）。"
		}
		if (id == 19711 && w.countItem(e, 19716) > 1) || (id == 19713 && w.countItem(e, 19717) > 1) {
			return "先别喂食，任务材料可能整批扣除，请只带一份所需的项圈或黑色的服。"
		}
		if id == 19711 && !w.hasItem(e, 19716) {
			return "下一步先打凶悍的格尔希洛，拿到项圈（19716）再找里拉拉。"
		}
		if id == 19713 && !w.hasItem(e, 19717) {
			return "下一步先打不良少年，拿到黑色的服（19717）再找里拉拉。"
		}
		return fmt.Sprintf("当前白萝卜编号 %d。找会移动的里拉拉说「啦啦」，每次喂完重新打开脚本页查看进度，直到编号 19714。", id)
	}
	if w.countItem(e, 12093) > 1 {
		return "先别兑换！柯奥产的红萝卜（12093）会整批扣除，请只带一根。"
	}
	const exchange = "用白萝卜（19703）和柯奥产的红萝卜（12093）找园丁说「啦啦」，换上等白萝卜。"
	const risk = "换完先别喂里拉拉，请重新打开脚本页核对铲子和多余萝卜。"
	if w.hasItem(e, 19703) && w.hasItem(e, 12093) {
		return "材料已齐。" + exchange + risk
	}
	if w.hasItem(e, 19702) && !w.hasItem(e, 19703) {
		return "这根白萝卜（19702）不能换。先把它移出背包再挖，保留铲子，目标是白萝卜（19703）。不要拿去喂里拉拉。"
	}
	return exchange + risk
}
