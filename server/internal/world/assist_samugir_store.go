package world

import (
	"fmt"
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const samugirStoreID = playerQuestPrefix + "samugir-store"

func (w *World) samugirClerk() *entity {
	for _, n := range w.floors[1009] {
		if n.x == 14 && n.y == 13 && n.npc != nil && n.npc.Function == "PoolItemShop" && n.npc.Source == "genout/shop_m.create" && !n.hidden() && poolCost(n.npc.Arg) == villageItemCost {
			return n
		}
	}
	return nil
}

// The outbound road and the bridge road meet outside the same cave.
// Reverse the island checkpoints, not the one-way warp endpoints.
func (w *World) samugirReturnRoad(f int) (activities.Route, bool) {
	if f == 100 {
		road := w.gemRoad("meng-samugir")
		if len(road) < 2 {
			return activities.Route{}, false
		}
		r := road[1].route
		slices.Reverse(r.Checkpoints)
		r.At, r.To = activities.Point{638, 492}, 1000
		wp := w.game.Warps[100][[2]int(r.At)]
		return r, wp.ToFloor == 1000 && wp.Free == "" && wp.Period == ""
	}
	if f != 1200 && (f < 10101 || f > 10103) {
		return activities.Route{}, false
	}
	for _, leg := range w.gemRoad("meng-bridge") {
		if leg.route.Floor == f && leg.route.To != 0 {
			return leg.route, true
		}
	}
	return activities.Route{}, false
}

func (w *World) samugirStoreEntry(e *entity) proto.AssistScript {
	a := proto.AssistScript{ID: samugirStoreID, Title: "梦德领奖后 · 回萨村寄放", Native: true, Category: "任务", Folder: "版本任务 › 1.82", Purpose: "单人从柯尔克村出发，有萨村单人羽毛时确认使用一张，否则步行。保留团票。到柜台后请自行逐件寄放，先核对报价。出店可另选超特级矿证书。", Steps: []string{"回萨村", "到寄放柜台"}}
	switch {
	case !e.eventDone(9) || !e.eventDone(10) || !e.eventDone(11) || !e.eventDone(12):
		a.Reason = "请先完成梦德三村领奖"
	case e.party != nil || e.bus != nil:
		a.Reason = "请单人出发"
	case w.samugirClerk() == nil:
		a.Reason = "请核对萨村寄放柜台和费用"
	case e.floor == 1000 || e.floor == 1009:
	case e.floor == 1200 && w.hasItem(e, 13061):
		a.MaterialIDs = []int{13061}
		a.Materials = []string{"行至萨姆吉尔村（单人）"}
		if residentHasFreight(e) || w.automaticWarpBlocked(e) || !playerFeatherFits(e, w.game.Items[13061], 1000) {
			a.Reason = automaticWarpAdvice
		} else {
			a.Reason = w.protectPlayerQuestFeather(e, activities.Step{Target: activities.Route{Action: "feather", To: 1000}}).Blocked
		}
	default:
		if _, ok := w.samugirReturnRoad(e.floor); !ok || e.floor == 100 && (e.x < 305 || e.x > 645 || e.y < 415 || e.y > 505) {
			a.Reason = "请从柯尔克村或萨村出发"
		}
	}
	return a
}

func (w *World) stepSamugirStore(e *entity, t *playerAssistTask) {
	stop := func(msg string) { w.finishPlayerAssistTask(e, "stopped", msg) }
	a := w.samugirStoreEntry(e)
	if a.Reason != "" {
		stop(a.Reason)
		return
	}
	if _, s := e.fieldRecoveryPolicy(); s.paused {
		stop("请先恢复体力")
		return
	}
	if e.floor == 1200 && !slices.Equal(a.MaterialIDs, t.start.ConfirmItems) {
		stop("羽毛变化，请重新确认")
		return
	}
	slot := -1
	if isResident(e) {
		var ok bool
		slot, ok = w.residentStoreSlot(e)
		if !ok {
			stop("采矿准备条件变化")
			return
		}
	}
	if len(a.MaterialIDs) > 0 {
		slot := residentFreightFeatherItemSlot(e, 13061)
		if slot < 0 {
			stop("请核对单人羽毛")
			return
		}
		t.start.ConfirmItems = nil
		w.useWarp(e, slot, w.itemDef(e.inv[slot]))
		if e.floor != 1000 {
			stop("无法返回萨村")
		}
		return
	}
	if e.floor != 1000 && e.floor != 1009 {
		r, ok := w.samugirReturnRoad(e.floor)
		if !ok {
			stop("请核对返村路线")
			return
		}
		t.sendStatus(e, "running", a.Steps[0], false)
		w.walkPlayerAssistRoute(e, t, r, aiWaypoint{x: r.At[0], y: r.At[1], exitFloor: r.To})
		return
	}
	t.sendStatus(e, "running", a.Steps[1], false)
	if isResident(e) {
		if slot < 0 {
			if e.floor == 1009 {
				w.mineWalk(e, t, 1009, []classicWalkPoint{{10, 25, 1000}})
				return
			}
			w.finishPlayerAssistTask(e, "done", "已回萨村，背包空间充足")
			return
		}
	}
	if e.floor != 1009 || e.x != 14 || e.y != 14 {
		w.mineWalk(e, t, 1000, []classicWalkPoint{{106, 91, 1009}, {13, 25, 0}, {13, 15, 0}, {14, 14, 0}})
		return
	}
	clerk := w.samugirClerk()
	w.face(e, clerk)
	if !isResident(e) {
		w.finishPlayerAssistTask(e, "done", "请与面前的柜台对话，逐件确认寄放")
		return
	}
	if msg := w.poolItem(e, clerk, slot, parsePool(e.char.Pool)); msg != "" {
		stop(msg)
	}
}

// Only clear the exact shortfall. Never choose by name, overwrite an
// unfamiliar save, or put away an equipment upgrade.
func (w *World) residentStoreSlot(e *entity) (int, bool) {
	need, budget := w.samugirMineGap(e)
	if w.hasItem(e, 2474) || w.countItem(e, 2471) >= 8 || w.residentDiscretionaryGold(e) < budget+max(0, need)*villageItemCost {
		return -1, false
	}
	if need <= 0 {
		return -1, true
	}
	pool := parsePool(e.char.Pool)
	if poolString(pool) != e.char.Pool || len(pool)+need > itemPoolLimit(e) {
		return -1, false
	}
	first := -1
	for _, id := range []int{2421, 1052, 1357, 2688, 2689, 2690} {
		slot := residentFreightFeatherItemSlot(e, id)
		if slot < 0 || w.countItem(e, id) != 1 {
			continue
		}
		it := e.inv[slot]
		def := w.itemDef(it)
		if !plainPoolItem(it, def) {
			continue
		}
		if target := residentGearSlot(e, def, w.residentItemValue); target >= 0 && (!it.QuestReward || e.inv[target] == nil || w.residentItemValue(e.inv[target]) <= w.residentItemValue(it)) {
			continue
		}
		if first < 0 {
			first = slot
		}
		need--
		if need == 0 {
			return first, true
		}
	}
	return -1, false
}

func (w *World) residentSamugirStore(e *entity) (proto.AssistScript, float64) {
	none := proto.AssistScript{}
	if e.floor != 1200 && e.floor != 1009 && e.floor != 1000 && e.floor != 100 && (e.floor < 10101 || e.floor > 10103) {
		return none, 0
	}
	if residentHasFreight(e) || !e.eventDone(12) || !e.eventDone(38) || !e.eventDone(4) || !w.residentIslandQuestReady(e) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: samugirStoreID}) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: mineID}) {
		return none, 0
	}
	if _, next := sotProgress(e); next != 0 {
		return none, 0
	}
	r := e.aiActor.resident
	if (r.lastScript == mineID || r.lastScript == samugirStoreID) && w.now().Before(r.lastScriptUntil) {
		return none, 0
	}
	slot, ok := w.residentStoreSlot(e)
	if !ok || slot < 0 && e.floor == 1000 {
		return none, 0
	}
	a := w.samugirStoreEntry(e)
	if a.Reason != "" {
		return none, 0
	}
	// Preview the real mine job with the bag and cash the resident
	// would have after the flight and deposits. Never mutate live items.
	probe := *e
	bag := *e.inv
	probe.inv = &bag
	probe.floor, probe.x, probe.y = 1000, 92, 99
	if len(a.MaterialIDs) > 0 {
		k := residentFreightFeatherItemSlot(e, 13061)
		if k < 0 {
			return none, 0
		}
		previewFeatherUse(&bag, k)
	}
	for slot >= 0 {
		bag[slot] = nil
		probe.char.Gold -= villageItemCost
		slot, ok = w.residentStoreSlot(&probe)
		if !ok {
			return none, 0
		}
	}
	mine, value := w.residentMine(&probe)
	if value <= 0 || !w.mineDepartureReady(&probe, mine.GoldBudget) {
		return none, 0
	}
	return a, value
}

// A single ticket frees space only when the last unit leaves its stack.
func (w *World) samugirMineGap(e *entity) (int, int) {
	slots, budget := w.mineRequirements(e)
	need := slots - w.freeBagSlots(e)
	if k := residentFreightFeatherItemSlot(e, 13061); e.floor == 1200 && k >= 0 && e.inv[k].count() == 1 {
		need--
	}

	return max(0, need), budget
}

func (w *World) samugirStoreCatalog(e *entity) proto.AssistScript {
	a := w.samugirStoreEntry(e)
	if a.Reason == "" {
		a.Purpose = w.samugirStoreKnowledge(e, a).Next
	}
	return a
}

func (w *World) samugirStoreKnowledge(e *entity, a proto.AssistScript) *questKnowledge {
	k := &questKnowledge{Quest: a.Title, Phase: "prepare", FreeBag: w.freeBagSlots(e), Level: e.char.Level, Next: a.Reason}
	if a.Reason != "" {
		return k
	}
	k.Storage = w.ordinaryItemStorage(e, w.samugirClerk())
	if k.Storage == nil {
		k.Next = "请核对寄放资料和柜台。"
		return k
	}
	switch {
	case e.floor == 1009 && e.x == 14 && e.y == 14:
		k.Phase, k.Next = "counter", "已到萨村寄放柜台。"
	case e.floor == 1009 || e.floor == 1000:
		k.Phase, k.Next = "store", "前往萨村寄放柜台。"
	case len(a.MaterialIDs) > 0:
		k.Phase, k.Next = "flight", "返萨村用一张单人羽毛，保留团票。"
		if !isResident(e) {
			k.Next = "确认后" + k.Next
		}
	default:
		k.Phase, k.Next = "walk", "步行回萨村，保留团票。"
	}
	if !isResident(e) {
		k.Next += fmt.Sprintf("普通寄放剩 %d 格，每件 %d 石币。", k.Storage.Free, k.Storage.Gold)
		switch {
		case k.Storage.Free == 0:
			k.Next += "寄放已满，请先取回。"
		case !k.Storage.Affordable:
			k.Next += "石币不足。"
		default:
			k.Next += "到柜台自行逐件确认寄放。"
		}
	}
	if w.hasItem(e, 2474) || w.countItem(e, 2471) >= 8 {
		if isResident(e) {
			k.Phase, k.Next = "prepare", "已有鉴定书或达到多证档，停止返村寄放。"
		} else {
			k.Next += "请先核对已有鉴定书或多证进度。"
		}
		return k
	}
	need, budget := w.samugirMineGap(e)
	if isResident(e) {
		slot, ok := w.residentStoreSlot(e)
		if !ok {
			k.Phase, k.Next = "prepare", "先核对可寄奖励、仓库容量和可用石币，暂不寄放。"
		} else if slot >= 0 {
			k.Next += fmt.Sprintf("只补采矿缺口，下一件寄放「%s」，每件 %d 石币。", w.itemDef(e.inv[slot]).Name, k.Storage.Gold)
		} else if e.floor == 1009 || e.floor == 1000 {
			k.Phase, k.Next = "ready", "无需再寄放，在萨村店外重新选择采矿。"
		}
	}
	if need > 0 {
		k.Next += fmt.Sprintf("若接超特级矿证书，还需腾 %d 格，逐件寄放预计 %d 石币。", need, need*villageItemCost)
	} else if k.Phase != "ready" {
		k.Next += "采矿空位已够。"
	}
	if budget > 0 {
		k.Next += fmt.Sprintf("购买采石权利书另留 %d 石币。", budget)
	}
	return k
}

func plainPoolItem(it *Item, def *data.ItemDef) bool {
	return poolable(def) && it.Name == "" && !it.Merged && it.Inlay == "" && it.Magic == nil && it.Memo == "" &&
		it.InlaidDamage == nil && it.AngelMissionID == 0 && it.Arg == "" && it.Used == 0 && it.Uses == 0 && it.Crush == 0
}
