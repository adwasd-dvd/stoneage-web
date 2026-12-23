package world

import (
	"crypto/sha256"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const hekiseiQuestID = playerQuestPrefix + "hekisei-cave"

// The hub is a separate one-way trip. Its confirmation never authorizes
// buying the quest feathers or starting the original quest after arrival.
type assistHubQuote struct {
	target, leg       string
	item, shop, price int
}

const shinkuQuestID = playerQuestPrefix + "shinku-cave"

func (w *World) hubLeg(e *entity, id string) string {
	if id == caveCampaignID {
		next, ok := w.nextCaveCampaignPlan(e)
		if !ok {
			return ""
		}
		return playerQuestPrefix + next.ID
	}
	return id
}

// Both floors end a return trip. Street walks and NPC interactions still
// require their actual map, and a record point elsewhere is not this hub.
func atFishingHub(floor int) bool {
	return floor == fishingVillage || floor == fishingElderHouse
}

func (w *World) caveHubEligible(e *entity, id, leg string) bool {
	if atFishingHub(e.floor) || e.party != nil || e.aiActor != nil {
		return false
	}
	plan, ok := playerAssistPlan(leg)
	if !ok || !e.eventDone(4) || !slices.ContainsFunc(caveCampaignPlans, func(c activities.Plan) bool { return c.ID == plan.ID }) {
		return false
	}
	// Genou's first trip (41) is progress even before event 42 starts.
	if plan.RepeatTripAfter > 0 && (e.eventNow(plan.RepeatTripAfter) || e.eventDone(plan.RepeatTripAfter)) {
		return false
	}
	if e.eventNow(plan.Event) || w.nativeActivityComplete(e, plan) || e.char.Level < plan.Level || !plan.EntryReady(e.eventDone) {
		return false
	}
	if id == caveCampaignID {
		for _, child := range caveCampaignPlans {
			if !w.nativeActivityComplete(e, child) && e.char.Level < child.Level {
				return false
			}
		}
	}
	return true
}

func (w *World) needsCaveHub(e *entity, id string) bool {
	leg := w.hubLeg(e, id)
	if !w.caveHubEligible(e, id, leg) {
		return false
	}
	plan, _ := playerAssistPlan(leg)
	// Offer a return only off route or when local supplies cannot cover the departure.
	step, ok := w.playerActivityStep(e, plan)
	if id == caveCampaignID {
		if !ok && w.playerCaveCampaignStep(e, plan).Blocked == "" {
			return false
		}
	}
	if !ok {
		return true
	}
	if step.Target.Action != caveDepartureFeather || step.Lack == nil {
		return false
	}
	g := w.questEntryGaps(e, plan, step)
	_, order := w.playerGaps(e, g.missing, g.pet)
	return len(order) == 0
}

func (w *World) needsAssistHub(e *entity, id string) bool {
	if id == mmSocketWalk {
		return w.mmPlayerReturn(e)
	}
	if id == shinzoGrandma {
		return e.aiActor == nil && e.party == nil && e.floor == 5000 && e.eventDone(69) && e.eventNow(70) && !e.eventDone(70) && w.importedAssistRoutes[id].script != nil
	}
	return w.needsCaveHub(e, id)
}

func (w *World) describeAssistHub(e *entity, entry *proto.AssistScript) {
	if entry.Reason == "" || !w.needsAssistHub(e, entry.ID) {
		return
	}
	preview, _, _, gap := w.assistHubPreview(e, entry.ID)
	if gap != "" {
		entry.Reason += " · " + gap
		return
	}
	entry.Gaps = append(entry.Gaps, proto.AssistGap{Kind: "return_hub", Name: preview.Title, Remedy: preview.Purpose})
}

func (w *World) assistHubRequest(e *entity, req proto.AssistPlanReq, previous *proto.AssistScript, reply *proto.AssistPlanResult) {
	if len(req.Parts) != 1 {
		reply.Gap = "请选择一项目标"
		return
	}
	id := req.Parts[0]
	reply.Parts = req.Parts
	reply.Preview.ID = req.PlanID
	if !w.needsAssistHub(e, id) {
		reply.Gap = "当前位置或任务进度不需要回渔村，请重新查看目标"
		return
	}
	preview, d, quote, gap := w.assistHubPreview(e, id)
	if gap != "" {
		reply.Gap = gap
		return
	}
	if req.Action == "hub" {
		reply.Preview = preview
		e.pendingPlan = &preview
		return
	}
	if previous == nil || req.PlanID != preview.ID || !reflect.DeepEqual(*previous, preview) {
		reply.Gap = "回村方式、位置或报价已变化，请重新预览"
		return
	}
	reply.Preview = preview
	cmd := proto.AssistTaskControl{ID: preview.ID, ConfirmTicket: quote.item != 0, ConfirmGold: quote.shop != 0, GoldLimit: quote.price}
	task, result := w.startAssistTaskDestination(e, cmd, nil, &d)
	if task == nil {
		reply.Gap = result.Detail
		return
	}
	task.training.hub = &quote
	// One-shot consent cannot be replayed on a later login.
	task.start.ID = ""
	reply.Started = true
}

// Select exactly the same fare for quotation, validation and use. The
// first ticket to Marina may be a party feather or a protected quest item.
func (w *World) routeFeather(e *entity, target string, destination int) (int, *Item) {
	if target != mmSocketWalk {
		return w.playerHeldFeather(e, destination)
	}
	if destination == fishingVillage {
		if slot := w.marefiaSoloFeather(e, 13062, "0 2000 65 58"); slot >= 0 {
			return slot, e.inv[slot]
		}
	}
	return -1, nil
}

func (w *World) assistHubPreview(e *entity, id string) (preview proto.AssistScript, d residentTrainingDestination, q assistHubQuote, gap string) {
	q.target, q.leg = id, w.hubLeg(e, id)
	if plan, ok := playerAssistPlan(q.leg); ok {
		preview.Title = "先回渔村准备" + plan.Title
	}
	preview.Native = true
	preview.Category = "交通"
	preview.Purpose = "只回渔村，到站后重新核对羽毛和任务进度，由你确认是否继续"
	if id == shinzoGrandma {
		preview.Title = "回渔村找愿藏的祖母"
		preview.Purpose = "只回渔村。到站后选⑧找祖母，留一个宠位和一个道具格。"
	}
	if id == mmSocketWalk {
		preview.Title = "带灵石回渔村找祖母"
		preview.Purpose = "仅回渔村。落地再选 MM · 按进度继续，镶嵌须手动确认。"
	}
	_, held := w.routeFeather(e, id, fishingVillage)
	if id == mmSocketWalk && held == nil {
		gap = "请先备渔村单人羽毛 #13062，或自行回渔村"
		return
	}
	def := w.itemDef(held)
	if residentHasFreight(e) || w.automaticWarpBlocked(e) {
		gap = "请先处理货物或会被传送移除的任务道具"
	} else if noWarpFloors[e.floor] {
		gap = "此处禁止使用羽毛"
	} else if def == nil {
		offer := w.playerFeatherOffer(e, fishingVillage)
		switch {
		case offer.shop == nil:
			gap = "这里没有出售渔村羽毛的商店"
		case w.freeBagSlots(e) == 0:
			gap = "购买渔村羽毛需要一格背包空位"
		case e.char.Gold < offer.good.price:
			gap = fmt.Sprintf("购买渔村羽毛需要 %d 石币", offer.good.price)
		default:
			goal := residentCounter(offer.shop)
			if !goal.reached(e.x, e.y) && len(w.findAIResidentPath(e, e.x, e.y, goal, 400, false)) == 0 {
				gap = "从这里走不到出售渔村羽毛的商店"
			} else {
				def = offer.good.def
				q.shop, q.price = offer.shop.id, offer.good.price
				preview.GoldBudget = q.price
				preview.Steps = append(preview.Steps, fmt.Sprintf("到%s「%s」购买渔村羽毛 1 张，共 %d 石币", w.assistFloorName(e.floor), offer.shop.name, q.price))
			}
		}
	}
	if gap != "" && id == mmSocketWalk {
		return
	}
	if gap != "" {
		d = w.freeFishingRoute(e)
		if d.script == nil {
			gap += "，也没有可用的免费交通脚本，请自行到渔村（地图 2000）或渔村村长家"
			return
		}
		gap = ""
		preview.Steps = []string{"使用免费交通脚本「" + d.name + "」，沿原生出口步行到渔村"}
	} else {
		q.item = def.ID
		args := strings.Fields(def.Argument)
		at := activities.Point{scriptNumber(args[2]), scriptNumber(args[3])}
		if f := w.game.Floors[fishingVillage]; f == nil || !f.In(at[0], at[1]) {
			gap = "无法核实渔村羽毛落点"
			return
		}
		preview.Ticket = "渔村羽毛（消耗 1 张）"
		preview.Steps = append(preview.Steps, "使用背包里的渔村羽毛 1 张")
		d = residentTrainingDestination{floor: fishingVillage, anchor: aiWaypoint{x: at[0], y: at[1]},
			script: &activities.NativeRoute{Destination: activities.RouteDestination{Floor: fishingVillage, At: at},
				Steps: []activities.NativeRouteStep{{Floor: e.floor, To: fishingVillage, Action: activities.RouteUseFeather, Note: "准备渔村羽毛"}}}}
	}
	preview.Steps = append(preview.Steps, preview.Purpose)
	digest := sha256.Sum256([]byte(fmt.Sprintf("%v:%s", q, assistPlanRouteHash(d))))
	preview.ID = fmt.Sprintf("hub-%x", digest[:12])
	route := *d.script
	route.ID, route.Title = preview.ID, preview.Title
	d.script, d.name = &route, preview.Title
	return
}

func (w *World) freeFishingRoute(e *entity) (best residentTrainingDestination) {
	for _, d := range w.importedAssistRoutes {
		r, p := d.script, d.program
		if d.floor != fishingVillage || !playerAssistTransport(d) || d.craft != nil || p == nil || p.Category != "交通" || p.Goal != nil || p.Contract == nil || p.Unavailable != "" ||
			r.TravelBudget != 0 || len(r.Steps) == 0 || r.Steps[0].Floor != e.floor || p.Contract.Consumes.Gold != 0 || len(p.Contract.Consumes.Items) > 0 {
			continue
		}
		if slices.ContainsFunc(r.Steps, func(step activities.NativeRouteStep) bool {
			return step.Action != activities.RouteWalk && step.Action != activities.RouteWarp
		}) {
			continue
		}
		if w.playerTrainingBlock(e, d) != "" || len(w.contractShortfalls(e, p.Requirements())) != 0 {
			continue
		}
		goal := nativeRouteWaypoint(r.Steps[0])
		if !goal.reached(e.x, e.y) && len(w.findAIResidentPath(e, e.x, e.y, goal, 400, false)) == 0 {
			continue
		}
		if best.script == nil || len(r.Steps) < len(best.script.Steps) || len(r.Steps) == len(best.script.Steps) && r.ID < best.script.ID {
			best = d
		}
	}
	return
}

// Check again on each tick, especially between walking to the shop, buying
// and flying. Never substitute another feather or move newly joined players.
func (w *World) checkAssistHub(e *entity, t *playerAssistTraining) bool {
	if atFishingHub(e.floor) {
		detail := "已到渔村，请核对原目标并重新确认后续步骤"
		if e.floor == fishingElderHouse {
			detail = "已到渔村村长家，请核对原目标。需要去村内时请步行出门，再确认后续步骤"
		}
		w.finishPlayerAssistTask(e, "done", detail)
		return true
	}
	q := t.hub
	safe := w.hubLeg(e, q.target) == q.leg && e.party == nil
	// Intermediate maps on a free route may have different shops.
	if safe && q.item == 0 && q.target != shinzoGrandma {
		safe = w.caveHubEligible(e, q.target, q.leg)
	}
	if safe && q.item != 0 {
		safe = !residentHasFreight(e) && !w.automaticWarpBlocked(e) && !noWarpFloors[e.floor] && e.floor == t.destination.script.Steps[0].Floor
		if slot, item := w.routeFeather(e, q.target, fishingVillage); item != nil {
			safe = safe && item.ID == q.item && (q.shop == 0 || t.boughtFeather)
			// A newly bought return ticket may occupy the last slot. Only
			// project its consumption for the cave check, never for warp safety.
			if safe && t.boughtFeather && q.leg == hekiseiQuestID && item.count() == 1 && w.freeBagSlots(e) == 0 {
				probe, bag := *e, *e.inv
				bag[slot] = nil
				probe.inv = &bag
				safe = w.needsAssistHub(&probe, q.target)
			} else {
				safe = safe && w.needsAssistHub(e, q.target)
			}
		} else {
			offer := w.playerFeatherOffer(e, fishingVillage)
			safe = safe && w.needsAssistHub(e, q.target) && q.shop != 0 && !t.boughtFeather && offer.shop != nil && offer.shop.id == q.shop && offer.good.def.ID == q.item && offer.good.price == q.price
		}
	}
	if !safe {
		w.finishPlayerAssistTask(e, "stopped", "回村条件或羽毛报价已变化，请重新确认")
		return true
	}
	return false
}
