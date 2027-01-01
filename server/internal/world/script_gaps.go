package world

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// The shared remedy planner (#530 phase 4, #636): one function finds where a
// missing item comes from, for a resident preparing a program and for a
// player starting one from the assist panel. A resident acts on the remedy at
// once (ai_resident_script_prepare.go); a player sees every gap with where to
// get it, and when the resupply script can buy all of them, one confirmed
// order fills them before the program starts or resumes.

// remedySource is what a gap may be filled from: the gold the character may
// spend on it and the village whose shops the resupply script walks to.
// transport, when set, offers the training transport for a feather (#683).
type remedySource struct {
	budget    int
	circuit   *aiResidentCircuit
	side      int
	transport func(to int) (residentScriptRemedy, bool)
	noTrip    bool // already in another village: buy there or not at all
}

// Quote outdoor remedies in the same village the supply walk will enter.
func (w *World) residentRemedySource(e *entity) remedySource {
	r := e.aiActor.resident
	c, side := r.circuit, r.doorOffset
	if e.floor == fishingOutskirts {
		c, side = w.supplyCircuit(e)
	}
	return remedySource{budget: w.residentDiscretionaryGold(e), circuit: c, side: side}
}

// playerRemedySource is the village the player stands in or next to (the
// resupply script's own rule, supplyCircuit) and the gold on hand.
func (w *World) playerRemedySource(e *entity) remedySource {
	c, side := w.supplyCircuit(e)
	return remedySource{budget: e.char.Gold, circuit: c, side: side}
}

// itemRemedy is the shared planner's choice for a missing item (#683): of
// every way to come by it (prep_planner.go itemOptions: the storage counter,
// a shop on this map or elsewhere in the village, a trip to another
// village, the training transport for a feather), the one with the best
// time and gold trade-off the budget covers.
func (w *World) itemRemedy(e *entity, s scriptShortfall, src remedySource) (residentScriptRemedy, bool) {
	best, _, ok := choosePrep(w.itemOptions(e, s, src), src.budget)
	return best, ok
}

// carriedPetMeeting is a carried pet, other than the battle pet, that meets
// the requirement, or -1.
func (w *World) carriedPetMeeting(e *entity, want activities.ContractPet) int {
	for slot := range e.pets.Pets {
		if slot != e.pets.Battle && w.residentBattlePetAvailable(e, slot) &&
			len(w.petShortfalls(e, want, w.petAt(e, slot))) == 0 {
			return slot
		}
	}
	return -1
}

// supplyLine is the remedy as a line of the resupply script's order.
func (r residentScriptRemedy) supplyLine() supplyLine {
	if r.kind == remedySell {
		return supplyLine{category: supplySell, sellAll: r.earn > 0, shop: r.npc, count: r.count, need: r.shortfall.Need, sell: r.sell, keep: r.keep}
	}
	return supplyLine{category: supplyItem, shop: r.npc, good: r.good, count: r.count,
		item: r.shortfall.Item, need: r.shortfall.Need}
}

// contractItemName is the item as a player reads it.
func (w *World) contractItemName(item activities.ContractItem) string {
	if item.ID > 0 {
		if def := w.game.Items[item.ID]; def != nil {
			return def.Name
		}
	}
	if floor, ok := strings.CutPrefix(item.Name, "feather:"); ok {
		var n int
		if _, err := fmt.Sscan(floor, &n); err == nil {
			return "前往" + w.assistFloorName(n) + "的精灵羽毛"
		}
	}
	return strings.TrimSuffix(item.Label(), fmt.Sprintf(" ×%d", item.Need()))
}

// nonFatalShortfall marks what a program can be started without: the run
// may pause on it later, and the pause names the remedy. The rest (level,
// quest progress, gates, the pet itself, the start map, free pet slots) is
// checked by the game itself or makes the route meaningless.
func nonFatalShortfall(kind scriptShortfallKind) bool {
	switch kind {
	case shortfallItem, shortfallGold, shortfallBag, shortfallPetHP, shortfallPetLoyalty:
		return true
	}
	return false
}

// scriptGap is one shortfall as the panel shows it: what is missing and
// where to get it. buy is set when the resupply script can buy it.
type scriptGap struct {
	shortfall scriptShortfall
	remedy    string
	buy       *supplyLine
}

func (g scriptGap) view(w *World) proto.AssistGap {
	s := g.shortfall
	view := proto.AssistGap{Kind: string(s.Kind), Name: s.Detail, Need: s.Need, Have: s.Have, Remedy: g.remedy,
		Buyable: g.buy != nil, Fatal: !nonFatalShortfall(s.Kind)}
	if s.Kind == shortfallItem {
		view.Name = w.contractItemName(s.Item)
	}
	return view
}

// goalItems is what the shortfalls ask for: a bag-space remedy keeps them.
func goalItems(missing []scriptShortfall) (items []activities.ContractItem) {
	for _, s := range missing {
		if s.Kind == shortfallItem {
			items = append(items, s.Item)
		}
	}
	return items
}

// playerGaps runs each shortfall through the shared planner with the
// player's gold. Gold already given to an earlier gap's purchase is not
// offered again. order is the resupply order that fills every gap, or nil
// when one of them cannot be bought that way or the order cannot run.
func (w *World) playerGaps(e *entity, missing []scriptShortfall, pet *activities.ContractPet) (gaps []scriptGap, order []supplyLine) {
	src := w.playerRemedySource(e)
	all := len(missing) > 0
	batch := w.villagePrepOrder(e, src, missing)
	for i, s := range missing {
		gap := scriptGap{shortfall: s}
		if s.Kind == shortfallItem {
			var remedy residentScriptRemedy
			var ok bool
			if len(batch.lines) > 0 {
				remedy = batch.lines[i]
				if free := w.freeBagSlots(e); free < batch.slots {
					gap.remedy = fmt.Sprintf("请先腾出 %d 格背包空位，本次采购需要 %d 格", batch.slots-free, batch.slots)
				} else if remedy.kind == remedyBuy && batch.gold > e.char.Gold {
					gap.remedy = fmt.Sprintf("%s的「%s」有售，共 %d 石币；本次采购合计 %d 石币，%s", w.assistFloorName(remedy.npc.floor), remedy.npc.name, remedy.gold, batch.gold, w.earnHint(e, batch.gold-e.char.Gold))
				} else {
					ok = true
				}
				if !ok {
					all = false
					gaps = append(gaps, gap)
					continue
				}
			} else {
				remedy, ok = w.itemRemedy(e, s, src)
			}
			switch {
			case ok && remedy.kind == remedyBuy:
				line := remedy.supplyLine()
				gap.buy = &line
				src.budget -= line.good.price * line.count
				gap.remedy = fmt.Sprintf("到%s的「%s」购买，单价 %d 石币，共 %d 石币",
					w.assistFloorName(remedy.npc.floor), remedy.npc.name, line.good.price, line.good.price*line.count)
				if f := line.travelQuote(); f != nil {
					scope := "单人"
					if f.Group {
						scope = "全队"
					}
					gap.remedy += fmt.Sprintf("。%s羽毛 #%d，柜台（%d,%d），落点地图 %d（%d,%d）", scope, f.ItemID, f.ShopX, f.ShopY, f.Destination, f.LandingX, f.LandingY)
				}
			case ok && remedy.kind == remedyWithdraw:
				gap.remedy = fmt.Sprintf("寄放在%s的「%s」，请先取回", w.assistFloorName(remedy.npc.floor), remedy.npc.name)
			case ok && remedy.kind == remedyTrip:
				// The resupply script does not fly: the trip is guidance (#683).
				src.budget -= remedy.gold
				gap.remedy = w.tripHint(remedy)
			default:
				gap.remedy = w.itemSourceHint(e, s, src.budget)
				if _, cheapest, _ := choosePrep(w.itemOptions(e, s, src), src.budget); cheapest.kind == remedyBuy {
					// Sold within reach but beyond the gold on hand (#683).
					gap.remedy = fmt.Sprintf("%s的「%s」有售，共 %d 石币；%s", w.assistFloorName(cheapest.npc.floor),
						cheapest.npc.name, cheapest.gold, w.earnHint(e, cheapest.gold-max(0, src.budget)))
				} else if cheapest.kind == remedyTrip {
					gap.remedy = w.tripHint(cheapest) + "；" + w.earnHint(e, cheapest.gold-max(0, src.budget))
				}
			}
		} else if s.Kind == shortfallBag {
			gap.remedy = w.bagHint(e, s, src, goalItems(missing))
		} else {
			gap.remedy = w.shortfallHint(e, s, pet)
		}
		all = all && gap.buy != nil
		gaps = append(gaps, gap)
	}
	if !all {
		return gaps, nil
	}
	for _, gap := range gaps {
		order = append(order, *gap.buy)
	}
	c, side := w.supplyCircuit(e)
	if w.supplyStartBlock(e, c, side, order) != "" || len(w.contractShortfalls(e, supplyOrderContract(order).Requires)) > 0 {
		return gaps, nil
	}
	return gaps, order
}

const noShopHint = "没有商店出售，只能从任务、捕捉或打怪掉落获得"

// itemSourceHint says where an item the resupply script cannot buy from
// here comes from: the cheapest shop anywhere that sells it, or that no
// shop does.
func (w *World) itemSourceHint(e *entity, s scriptShortfall, budget int) string {
	need := s.Need - s.Have
	var shop *entity
	var price int
	if w.gapShops == nil {
		// The shop NPCs are placed with the map; index them once.
		w.gapShops = []*entity{}
		for _, floor := range slices.Sorted(maps.Keys(w.floors)) {
			for _, n := range w.floors[floor] {
				if n.npc != nil && ordinaryAIShop(n) {
					w.gapShops = append(w.gapShops, n)
				}
			}
		}
	}
	for _, n := range w.gapShops {
		if n.hidden() {
			continue
		}
		for _, good := range w.npcShopGoods(n) {
			if good.price < 0 || good.fame > e.char.Fame || !contractItemMatches(good.def, s.Item) {
				continue
			}
			if shop == nil || good.price < price || good.price == price && n.id < shop.id {
				shop, price = n, good.price
			}
		}
	}
	if shop == nil {
		if s.Item.ID == 20259 {
			for _, n := range w.floors[7300] {
				if n.npc == nil || n.hidden() || n.npc.Function != "ItemchangeMan" {
					continue
				}
				for _, block := range itemChangeBlocks(n.npc.Arg) {
					id, _ := data.ArgField(block, "CHANGEITEM")
					reward, _ := data.ArgField(block, "AddItem")
					cost, _ := data.ArgField(block, "DelGold")
					items, _ := data.ArgField(block, "DelItem")
					if id == "20259" && reward == id && cost == "1500" && items == "20287*6,20177*1" {
						return fmt.Sprintf("到%s的「%s」(%d,%d)加工，需%s ×6、%s ×1、1500 石币，任务条件请向加工师确认", w.assistFloorName(n.floor), n.name, n.x, n.y, w.itemDefName(20287), w.itemDefName(20177))
					}
				}
			}
		}
		if def := w.game.Items[s.Item.ID]; def != nil && def.UseFunc == "ITEM_WaterWordStatus" {
			// The original sells no breathing item: the Tear Sea fish drop it.
			return "没有商店出售，不用事先准备；进入后打怪会掉落，记得及时吃"
		}
		return noShopHint
	}
	hint := fmt.Sprintf("%s的「%s」有售，单价 %d 石币", w.assistFloorName(shop.floor), shop.name, price)
	switch {
	case price*need > budget:
		return hint + fmt.Sprintf("；共需 %d 石币，%s", price*need, w.earnHint(e, price*need-max(0, budget)))
	case w.freeBagSlots(e) < need:
		return hint + fmt.Sprintf("；需要先空出 %d 格背包", need)
	}
	return hint + "；不在补给脚本能走到的范围，请自行前往购买"
}

// shortfallHint is the guidance for a shortfall that is not an item.
func (w *World) shortfallHint(e *entity, s scriptShortfall, pet *activities.ContractPet) string {
	swap := ""
	if pet != nil {
		if slot := w.carriedPetMeeting(e, *pet); slot >= 0 {
			swap = "；身上的" + w.petAt(e, slot).displayName() + "符合条件，可以换上"
		}
	}
	switch s.Kind {
	case shortfallStart:
		return "走到起点地图后再开始"
	case shortfallLevelLow:
		return "人物等级不够，需要先练级"
	case shortfallLevelHigh:
		return "人物等级超过这个脚本的上限，请换用其他脚本"
	case shortfallPet:
		return "换上符合条件的出战宠物" + swap
	case shortfallPetLevel:
		return fmt.Sprintf("先把出战宠物练到 Lv.%d", s.Need) + swap
	case shortfallPetLoyalty:
		return "运行「" + charmCareScript.Title + "」提升忠诚" + swap
	case shortfallPetHP:
		return "运行「" + clinicCareScript.Title + "」或使用回复道具" + swap
	case shortfallGold:
		return w.earnHint(e, s.Need-s.Have)
	case shortfallEvent:
		return "需要先完成对应的原生任务"
	case shortfallBag:
		return fmt.Sprintf("请再腾出 %d 格背包空位", s.Need-s.Have)
	case shortfallPetSlot:
		return fmt.Sprintf("请再腾出 %d 个宠物空位，可先寄存暂时不用的宠物", s.Need-s.Have)
	}
	return "需要满足 NPC 的原生条件"
}

// entryGaps is what a panel entry is short of, from the same checks its
// start uses. fillable reports that the entry is blocked by these gaps
// alone, so filling them lets it start; program marks contract
// requirements, which a player may start without when none is fatal.
type entryGaps struct {
	missing     []scriptShortfall
	pet         *activities.ContractPet
	fillable    bool
	program     bool
	spaceAdvice bool
}

// Collect the whole departure list before shopping, including later
// legs. Only do this for the actual acceptance step, never after taking it.
func (w *World) questEntryGaps(e *entity, plan activities.Plan, step activities.Step) entryGaps {
	g := entryGaps{fillable: true}
	if step.Phase == "accept" && strings.HasPrefix(step.Lack.Name, "feather:") && !residentHasFreight(e) {
		for _, floor := range plan.EntryFeathers {
			want := caveEntryFeather(plan, step, floor)
			if have := w.contractItemCount(e, want); have < want.Need() && !slices.ContainsFunc(g.missing, func(s scriptShortfall) bool { return s.Item.Name == want.Name }) {
				g.missing = append(g.missing, itemShortfall(want, have))
			}
		}
	}
	if !slices.ContainsFunc(g.missing, func(s scriptShortfall) bool { return s.Item.Name == step.Lack.Name }) {
		g.missing = append(g.missing, itemShortfall(*step.Lack, w.contractItemCount(e, *step.Lack)))
	}
	// Hekisei needs two empty slots on acceptance. Only spending a
	// single loose feather frees a slot after all tickets fit into the bag.
	if plan.ID == "hekisei-cave" && step.Phase == "accept" && strings.HasPrefix(step.Lack.Name, "feather:") {
		need := 2
		if caveEntryFeather(plan, step, plan.StartFeather).Need() == 2 && !w.hekiseiStackedFeather(e, plan.StartFeather) {
			need--
		}
		for _, gap := range g.missing {
			need += max(0, gap.Need-gap.Have)
		}
		if free := w.freeBagSlots(e); free < need {
			g.missing = append(g.missing, scriptShortfall{Kind: shortfallBag, Reason: assistReasonBagFull, Have: free, Need: need,
				Detail: fmt.Sprintf("买羽毛并接取碧青任务共需 %d 格空位，还差 %d 格", need, need-free)})
		}
	}
	return g
}

func (w *World) miningSpaceGap(e *entity, need int) entryGaps {
	free := w.freeBagSlots(e)
	return entryGaps{missing: []scriptShortfall{{Kind: shortfallBag, Reason: assistReasonBagFull, Have: free, Need: need,
		Detail: fmt.Sprintf("采矿需留 %d 格，现有 %d 格。%s", need, free, miningSpaceGuide)}}}
}

func (w *World) playerEntryGaps(e *entity, id string) entryGaps {
	return w.entryGapsWithRequirements(e, id, playerScriptRequirements)
}

func (w *World) entryGapsWithRequirements(e *entity, id string, requirements func(*entity, *activities.Script) activities.ContractRequires) entryGaps {
	if strings.HasPrefix(id, "capture:") {
		if spot, _, ok := w.playerCaptureDestination(id); ok {
			return w.playerCaptureGaps(e, spot)
		}
	}
	if d, ok := w.playerTrainingDestination(id); ok {
		var g entryGaps
		code, base := w.playerTrainingObstruction(e, d)
		if ticket := playerTrainingTicket(e, d); ticket > 0 && !w.hasItem(e, ticket) {
			item := activities.ContractItem{ID: ticket}
			if def := w.game.Items[ticket]; def != nil {
				item.Name = def.Name
			}
			g.missing = append(g.missing, itemShortfall(item, 0))
			g.fillable = base == "缺少「"+item.Name+"」"
		}
		if d.program != nil {
			req := requirements(e, d.program)
			g.spaceAdvice = playerSpaceAdvice(e, d)
			if g.spaceAdvice && code == assistReasonBagFull {
				code, base = w.playerTrainingObstruction(e, d.withoutSpaceAdvice())
			}
			if code == assistReasonPath && req.At != nil && req.At.Floor != e.floor {
				g.missing = append(g.missing, scriptShortfall{Kind: shortfallStart, Reason: assistReasonPath, Need: req.At.Floor, Detail: "请先到起点地图「" + w.assistFloorName(req.At.Floor) + "」"})
			}
			g.missing = append(g.missing, w.contractShortfalls(e, req)...)
			g.pet, g.program = req.Pet, true
			g.fillable = g.fillable || base == ""
		}
		return g
	}
	if id == mineID && !w.hasItem(e, 2474) {
		if need, _ := w.mineRequirements(e); need > w.freeBagSlots(e) {
			return w.miningSpaceGap(e, need)
		}
	}
	if plan, ok := playerAssistPlan(id); ok {
		step, ok := w.playerActivityStep(e, plan)
		if !ok || w.nativeActivityComplete(e, plan) {
			return entryGaps{}
		}
		if miningBagShortage(step) {
			return w.miningSpaceGap(e, step.BagNeed)
		}
		if step.Lack != nil {
			return w.questEntryGaps(e, plan, step)
		}
		if step.Blocked == "" {
			// The same route check a resident makes before it starts (#660).
			if missing, blocked := w.activityStartGaps(e, plan, step, e.char.Gold); blocked == "" && len(missing) > 0 {
				return entryGaps{missing: missing, fillable: true}
			}
		}
		return entryGaps{}
	}
	if id == heroCampaignID {
		// The campaign's current quest, checked like a single quest (#660).
		var g entryGaps
		if plan, found := w.nextHeroCampaignPlan(e); found {
			step := w.playerHeroCampaignStep(e, plan)
			if miningBagShortage(step) {
				return w.miningSpaceGap(e, step.BagNeed)
			}
			if step.Lack != nil {
				s := itemShortfall(*step.Lack, w.contractItemCount(e, *step.Lack))
				g = entryGaps{missing: []scriptShortfall{s}, fillable: true}
			} else if step.Blocked == "" && step.Target.Action != "" {
				if missing, blocked := w.activityStartGaps(e, plan, step, e.char.Gold); blocked == "" && len(missing) > 0 {
					g = entryGaps{missing: missing, fillable: true}
				}
			}
		}
		// Route lookahead stops at the first interaction. Forestry needs a
		// flight after the axe exchange, even when starting much earlier.
		if !e.eventDone(56) && !w.hasItem(e, 2478) && !(e.floor == 3000 && w.hasItem(e, 2467)) {
			want := activities.ContractItem{Name: "feather:3000"}
			if _, held := w.playerHeldFeather(e, 3000); held == nil && !slices.ContainsFunc(g.missing, func(s scriptShortfall) bool { return s.Item.Name == want.Name }) {
				g.missing = append(g.missing, itemShortfall(want, 0))
				g.fillable = true
			}
		}
		return g
	}
	if id == caveCampaignID {
		if plan, found := w.nextCaveCampaignPlan(e); found {
			if step := w.playerCaveCampaignStep(e, plan); step.Lack != nil {
				return w.questEntryGaps(e, plan, step)
			}
		}
		return entryGaps{}
	}
	if p := w.aiActorsScript(id); p != nil && p.Contract != nil && careScriptKind(id) == 0 {
		// Not run by the panel: the gaps are guidance only.
		req := p.Requirements()
		return entryGaps{missing: w.contractShortfalls(e, req), pet: req.Pet}
	}
	return entryGaps{}
}

// describeEntryGaps adds the gaps, where to get each, and the fill order
// to a panel entry.
func (w *World) describeEntryGaps(e *entity, entry *proto.AssistScript) {
	// The route already verified this is a recommendation, not a hard contract gap.
	if entry.StartAnyway && len(entry.Gaps) == 1 && entry.Gaps[0].Kind == string(shortfallLevelLow) {
		return
	}
	if e.aiActor == nil && (entry.ID == playerQuestPrefix+"ruri-cave" || entry.ID == caveCampaignID) {
		if note := w.ruriTravelSpaceAdvice(e, entry.ID); note != "" {
			if entry.Progress != "" {
				entry.Progress += " · "
			}
			entry.Progress += note
		}
	}
	if entry.ID == playerQuestPrefix+"hekisei-cave" || entry.ID == playerQuestPrefix+"shinku-cave" {
		if plan, ok := playerAssistPlan(entry.ID); ok {
			if step, ok := w.playerActivityStep(e, plan); ok {
				w.describeCaveEntryFeathers(e, plan, step, entry)
			}
		}
	}
	g := w.entryGapsWithRequirements(e, entry.ID, playerCatalogRequirements)
	if len(g.missing) == 0 {
		return
	}
	gaps, order := w.playerGaps(e, g.missing, g.pet)
	entry.Gaps = make([]proto.AssistGap, 0, len(gaps))
	anyway := g.program && g.fillable
	for _, gap := range gaps {
		view := gap.view(w)
		if entry.ID == "capture:812" && gap.shortfall.Item.ID == 20148 && view.Remedy == noShopHint && w.goldCaptureTeamTicket() {
			view.Remedy = "可用单人或团体金飞航空机票，也可自行到伊甸机场后继续"
		}
		if g.program && (gap.shortfall.Kind == shortfallBag || gap.shortfall.Kind == shortfallPetSlot) {
			view.Fatal = !g.spaceAdvice
		}
		entry.Gaps = append(entry.Gaps, view)
		anyway = anyway && !view.Fatal
	}
	entry.StartAnyway = anyway
	if g.fillable && order != nil {
		entry.FillItems, entry.FillGold, entry.FillOrder = supplyConfirmItems(order), supplyOrderTotal(order), w.fillOrderText(order)
	}
}

func (w *World) fillOrderText(order []supplyLine) []string {
	text := make([]string, 0, len(order))
	for _, line := range order {
		name := line.good.def.Name
		if strings.HasPrefix(line.item.Name, "feather:") {
			name = w.contractItemName(line.item) // every feather is "精灵的羽毛"; name the destination
		}
		text = append(text, fmt.Sprintf("%s ×%d（%s的「%s」，%d 石币）", name, line.count,
			w.assistFloorName(line.shop.floor), line.shop.name, line.good.price*line.count))
	}
	return text
}

// gapFollowUp is what a fill order hands back to when it ends: a paused
// task to continue, or a start to make.
type gapFollowUp struct {
	genouFirst bool
	caveFill   *scriptCheckpoint
	help       *assistHelpRequest
	resume     *playerAssistTask
	start      *proto.AssistTaskControl
	returnTo   *assistRoutePoint
}

// A supply walk can span several checkouts. Bind the native cave and
// phase before leaving, not the supply cursor or the original quote.
func caveFillLeg(e *entity, p activities.Plan) string {
	return fmt.Sprintf("%s/%t/%t", p.ID, e.eventNow(p.Event), p.RepeatTripAfter > 0 && e.eventNow(p.RepeatTripAfter))
}

func (w *World) caveFillBlock(e *entity, a *assistTaskResume) string {
	p, ok := w.nextCaveCampaignPlan(e)
	if !ok || caveFillLeg(e, p) != a.CaveFill || !p.EntryReady(e.eventDone) {
		return "四洞进度已变化，请重新核对补票步骤"
	}
	if reason := w.caveCampaignBlock(e, p); reason != "" {
		return reason
	}
	if w.automaticWarpBlocked(e) {
		return automaticWarpAdvice
	}
	if a.Pair != nil && (a.boundPair.ride == nil || a.boundPair.battle == nil || a.boundPair != w.selectedTrainingPair(e)) {
		return "请恢复原骑宠和战宠后再继续四洞补票，或放弃断点重新选择"
	}
	return ""
}

func (w *World) caveFillOfferBlock(e *entity) string {
	if cp := e.assistOffer; cp != nil && cp.Program == caveCampaignID && cp.Assist != nil && cp.Assist.CaveFill != "" {
		return w.caveFillBlock(e, cp.Assist)
	}
	return ""
}

func (a *gapFollowUp) checkoutBlock(w *World, e *entity) string {
	if a.caveFill != nil {
		return w.caveFillBlock(e, a.caveFill.Assist)
	}
	if !a.genouFirst {
		return ""
	}
	p, ok := playerAssistPlan(playerQuestPrefix + "genou-cave")
	if !ok || e.eventNow(p.RepeatTripAfter) || !w.playerCaveCanDepart(e, p) {
		return "玄黄任务进度已变化，请重新核对卡坦羽毛"
	}
	return w.genouGateBlock(e)
}

// startGapFill runs the resupply script on the order that fills the gaps.
// The order must be the one the panel showed and the player confirmed (the
// items, counts and total), and it never spends more than that total.
func (w *World) startGapFill(e *entity, command proto.AssistTaskControl, missing []scriptShortfall, pet *activities.ContractPet, after gapFollowUp) (*playerAssistTask, string) {
	if t := after.resume; t != nil && (e.assistTask != t || t.state != "paused" || t.gap == nil || w.gapLineupChanged(e, t)) {
		return nil, "原任务或阵容已变化，请核对后再补给"
	}
	if !w.rebirthFillAllowed(e, after.resume) {
		return nil, "转生出发条件已变化，请继续原任务重新检查"
	}
	_, order := w.playerGaps(e, missing, pet)
	switch {
	case len(missing) == 0:
		return nil, "已经不缺了，请直接开始"
	case order == nil:
		return nil, "缺项不能全部由补给脚本买到：" + describeShortfalls(missing)
	case command.FillGold <= 0 || !slices.Equal(command.FillItems, supplyConfirmItems(order)) || command.FillGold != supplyOrderTotal(order):
		return nil, "补齐清单或报价已变化，请重新查看并确认"
	case e.busy() || e.isFollower() || e.window != nil:
		return nil, "请结束当前交互并回到可自由活动的地图"
	}
	c, side := w.supplyCircuit(e)
	// A shop can be off the imported route. Return to the valid village
	// start before handing control back, using the existing supply walk.
	if after.start != nil && c != nil && e.floor == c.villageFloor && len(order) > 0 {
		last := order[len(order)-1].shop
		if d, ok := w.importedAssistRoutes[after.start.ID]; ok && d.script != nil && d.script.IncludesFloor(e.floor) && last != nil && !d.script.IncludesFloor(last.floor) {
			after.returnTo = &assistRoutePoint{Floor: e.floor}
		}
	}
	if (after.resume != nil && after.resume.plan.ID == "genou-cave") ||
		(after.start != nil && (after.start.ID == playerQuestPrefix+"genou-cave" || after.start.ID == caveCampaignID)) {
		after.genouFirst = slices.ContainsFunc(missing, func(s scriptShortfall) bool {
			return s.Item.Name == "feather:1400" && s.Need == 2
		})
	}
	if (after.resume != nil && after.resume.caveCampaign || after.start != nil && after.start.ID == caveCampaignID) &&
		slices.ContainsFunc(missing, func(s scriptShortfall) bool { return strings.HasPrefix(s.Item.Name, "feather:") }) {
		if why := w.caveFillOfferBlock(e); why != "" {
			return nil, why
		}
		p, ok := w.nextCaveCampaignPlan(e)
		if !ok || after.resume != nil && after.resume.plan.ID != p.ID {
			return nil, "四洞进度已变化，请重新核对补票步骤"
		}
		if p.ID != "genou-cave" {
			index := slices.IndexFunc(caveCampaignPlans, func(child activities.Plan) bool { return child.ID == p.ID })
			cp := w.newScriptCheckpoint(e, caveCampaignID, caveCampaignTitle, index+1)
			cp.StepTitle = p.Title
			pair := w.selectedTrainingPair(e)
			cp.Assist = &assistTaskResume{Command: proto.AssistTaskControl{ID: caveCampaignID, Action: "start"},
				TrainingStep: -1, CaveFill: caveFillLeg(e, p), boundPair: pair, Pair: pair.checkpoint(e.pets)}
			after.caveFill = cp
		}
	}
	if why := after.checkoutBlock(w, e); why != "" {
		return nil, why
	}
	task := &playerAssistTask{goldRemaining: max(0, min(command.FillGold, e.char.Gold)), after: &after,
		care: &playerAssistCare{kind: careSupply, circuit: c, side: side, started: w.now(), supply: &playerAssistSupply{lines: order}}}
	if after.resume != nil {
		after.resume.help.clearPause()
	}
	e.assist.stopStationary()
	e.assistTask = task
	task.sendStatus(e, "running", "先补齐："+strings.Join(w.fillOrderText(order), "、"), true)
	return task, ""
}

// afterGapFill hands back once the fill order has ended: a paused task
// continues when its gap is filled and stays paused (naming the gap again)
// otherwise; a start is made only after a complete order.
func (w *World) afterGapFill(e *entity, after *gapFollowUp, state, reason string) {
	if task := after.resume; task != nil {
		if e.assistTask != nil || task.gap == nil {
			return
		}
		e.assistTask = task
		if why := after.checkoutBlock(w, e); why != "" {
			task.gap, task.gapView = nil, gapView{}
			task.help.clearPause()
			task.sendStatus(e, "paused", why, true)
			return
		}
		s := *task.gap
		if have := w.contractItemCount(e, s.Item); have >= s.Need {
			task.gap, task.gapView = nil, gapView{}
			task.resume = assistResumeCondition{}
			if to := after.returnTo; to != nil && *to != (assistRoutePoint{e.floor, e.x, e.y}) {
				task.reason = assistReasonPath
				task.sendStatus(e, "paused", "补给已齐，请回到原步骤的位置后继续："+reason, true)
				return
			}
			// An item arriving while the child is cancelled is not permission
			// to restart its parent. Never infer consent from inventory alone.
			if state != "done" || w.gapLineupChanged(e, task) || e.busy() || e.window != nil || e.isFollower() || w.battleScreenOpen(e) {
				task.reason = assistReasonAction
				task.sendStatus(e, "paused", "物品已齐，补给中断或阵容、交互状态有变化，请核对后手动继续", true)
				return
			}
			w.resumePlayerAssistTask(e, task, "已补齐「"+w.contractItemName(s.Item)+"」，继续")
			return
		}
		s.Have = w.contractItemCount(e, s.Item)
		note := "补给未完成"
		if state == "done" {
			note = "补给后仍不够"
		}
		w.setTaskGap(e, task, s, note+"（"+reason+"）："+s.Detail)
		task.sendStatus(e, "paused", task.detail, true)
		return
	}
	if after.start != nil && state == "done" && e.assistTask == nil {
		if after.caveFill != nil {
			if why := after.checkoutBlock(w, e); why != "" {
				e.client.Send(&proto.AssistTaskStatus{ID: after.start.ID, State: "stopped", Detail: why})
				return
			}
		}
		started, outcome := w.startAssistTask(e, *after.start)
		if started != nil && after.caveFill != nil && e.assistOffer != nil && e.assistOffer.Program == caveCampaignID {
			w.discardAssistCheckpoint(e)
		}
		if outcome.Reason == assistReasonUnknownTask {
			e.client.Send(&proto.AssistTaskStatus{ID: after.start.ID, State: "stopped", Detail: outcome.Detail})
		}
	}
}

// setTaskGap records the gap a paused task waits on, with its remedy and,
// when the resupply script can buy it, the order the pause offers.
func (w *World) setTaskGap(e *entity, task *playerAssistTask, s scriptShortfall, detail string) {
	gaps, order := w.playerGaps(e, []scriptShortfall{s}, nil)
	if e.aiActor == nil && len(order) == 1 && s.Need == 1 && s.Have == 0 {
		var facts assistHelpFacts
		w.nativeTravelKnowledge(&facts, e, order[0], s.Need, s.Have)
		gaps[0].remedy += facts.playerFeatherNote()
	}
	task.gap = &s
	task.gapView = gapView{gaps: []proto.AssistGap{gaps[0].view(w)}}
	task.gapView.gaps[0].Remedy = w.taskItemRemedy(e, task, s, gaps[0].remedy)
	if order != nil {
		task.gapView.fillItems, task.gapView.fillGold, task.gapView.fillOrder = supplyConfirmItems(order), supplyOrderTotal(order), w.fillOrderText(order)
	}
	task.detail = detail + "。" + gaps[0].remedy
}

func (w *World) taskItemRemedy(e *entity, task *playerAssistTask, s scriptShortfall, remedy string) string {
	if e.aiActor == nil && task.plan.ID == "ruri-cave" && s.Item.Name == "feather:3400" {
		id, _ := task.identity()
		if note := w.ruriTravelSpaceAdvice(e, id); note != "" {
			return remedy + "。" + note
		}
	}
	return remedy
}

type gapView struct {
	gaps      []proto.AssistGap
	fillItems []int
	fillGold  int
	fillOrder []string
}

// pausePlayerAssistForItem pauses a running task that is short of an item.
// A player's pause names the item and the remedy from the shared planner,
// and offers the fill order when the resupply script can buy it. A resident
// keeps its plain pause and its own remedy path.
func (w *World) pausePlayerAssistForItem(e *entity, item activities.ContractItem, detail string) {
	task := e.assistTask
	if task == nil || task.state != "running" {
		return
	}
	s := itemShortfall(item, w.contractItemCount(e, item))
	if e.aiActor != nil {
		if w.residentLedgerMode() == residentLedgerOn {
			task.gap = &s
			w.pausePlayerAssistTaskFor(e, assistReasonMissingItem, detail)
		} else {
			w.pausePlayerAssistTask(e, detail)
		}
		return
	}
	w.setTaskGap(e, task, s, detail)
	w.pausePlayerAssistTaskFor(e, assistReasonMissingItem, task.detail)
}

func (w *World) gapLineupChanged(e *entity, t *playerAssistTask) bool {
	return t.gapLineup != nil && *t.gapLineup != w.selectedTrainingPair(e)
}

// fillPausedGap answers the pause's fill offer: the confirmed order runs,
// and the task continues after it.
func (w *World) fillPausedGap(e *entity, task *playerAssistTask, command proto.AssistTaskControl) {
	if w.gapLineupChanged(e, task) {
		task.sendStatus(e, "paused", "补给前阵容已变化，请恢复原战宠和骑宠后再补齐", true)
		return
	}
	if reason := w.genouDepartureBlock(e, task.plan); reason != "" {
		task.gap, task.gapView = nil, gapView{}
		task.help.clearPause()
		task.sendStatus(e, "paused", reason, true)
		return
	}
	s := *task.gap
	s.Have = w.contractItemCount(e, s.Item)
	if s.Have >= s.Need {
		task.gap = nil
		w.resumePlayerAssistTask(e, task, "已不缺「"+w.contractItemName(s.Item)+"」，继续")
		return
	}
	if _, why := w.startGapFill(e, command, []scriptShortfall{s}, nil, gapFollowUp{resume: task}); why != "" {
		if !w.rebirthFillAllowed(e, task) {
			task.gap, task.gapView = nil, gapView{}
			task.help.clearPause()
			task.sendStatus(e, "paused", why, true)
			return
		}
		w.setTaskGap(e, task, s, why)
		task.sendStatus(e, "paused", task.detail, true)
	}
}

// fillThenStart answers the panel's "fill first" button for an entry.
func (w *World) fillThenStart(e *entity, command proto.AssistTaskControl) {
	g := w.playerEntryGaps(e, command.ID)
	if !g.fillable {
		e.client.Send(&proto.AssistTaskStatus{ID: command.ID, State: "stopped", Detail: "这个脚本现在不能用补给脚本补齐后开始"})
		return
	}
	start := command
	start.Action, start.FillItems, start.FillGold = "start", nil, 0
	if _, why := w.startGapFill(e, command, g.missing, g.pet, gapFollowUp{start: &start}); why != "" {
		e.client.Send(&proto.AssistTaskStatus{ID: command.ID, State: "stopped", Detail: why, PauseKind: string(assistReasonConfirmation)})
	}
}

// Free bag space (#636, #635): the same planner finds a shop that buys
// enough of the bag's junk, on this map or in the village the resupply
// script walks to. A resident sells it there through the resupply script's
// sale line (the native sell, shopSell); a player is told where and what.

// bagJunk is the item in a bag slot when it may be sold to free space: it
// has a shop value and is not a quest item (aiTradeItem), nor equipment,
// a quest reward, a travel feather, medicine, pet food, wares, an item a native route uses
// (tickets, passes) or one in keep (what an active goal needs).
func (w *World) bagJunk(e *entity, slot int, keep []activities.ContractItem) *data.ItemDef {
	def := w.aiTradeItem(e, slot)
	// This path sells the entire slot. Apply the same personal reserve
	// at quotation and checkout, including plans acquired on the way.
	if def != nil && isResident(e) && w.residentLedgerMode() == residentLedgerOn && personalMaterial(def.ID) && !w.spareMaterialForSale(e, slot, true) {
		return nil
	}
	if def == nil || e.inv[slot].QuestReward || def.Type == data.ItemWares || data.EquipSlot(def.Type) >= 0 || isBattleRecovery(def) ||
		isEnergyRecovery(def) || def.UseFunc == "ITEM_useRecovery" || residentTravelFeather(def) ||
		residentPetFoodLoyalty(def) > 0 || def.ID == 11881 || def.ID == 11841 || def.ID == 2414 || def.ID == 2415 || nativeRouteItem(def.ID) ||
		slices.ContainsFunc(keep, func(item activities.ContractItem) bool { return contractItemMatches(def, item) }) {
		return nil
	}
	return def
}

// nativeRouteItem reports an item a reviewed native route uses on the way.
func nativeRouteItem(id int) bool {
	for _, d := range residentTrainingDestinations {
		if d.script != nil && slices.ContainsFunc(d.script.Steps, func(step activities.NativeRouteStep) bool { return step.Item == id }) {
			return true
		}
	}
	return false
}

// bagJunkAt lists the junk slots the shop buys, cheapest sale first.
func (w *World) bagJunkAt(e, shop *entity, keep []activities.ContractItem) []int {
	type sale struct{ slot, price int }
	var sales []sale
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		if department(shop) {
			if !isResident(e) {
				continue
			}
			d := w.residentJunk(e, slot)
			if d == nil || slices.ContainsFunc(keep, func(k activities.ContractItem) bool { return contractItemMatches(d, k) }) {
				continue
			}
			price, ok := w.departmentJunkPrice(e, shop, slot, d)
			if ok {
				sales = append(sales, sale{slot, price * e.inv[slot].count()})
			}
			continue
		}
		def := w.bagJunk(e, slot, keep)
		if def == nil {
			continue
		}
		if price, ok := w.npcSellPrice(shop, def); ok && price >= 0 && price*e.inv[slot].count()+e.char.Gold < maxGold(e.char.Trans) {
			sales = append(sales, sale{slot, price * e.inv[slot].count()})
		}
	}
	slices.SortStableFunc(sales, func(a, b sale) int { return a.price - b.price })
	slots := make([]int, len(sales))
	for i, s := range sales {
		slots[i] = s.slot
	}
	return slots
}

// sellBagJunk sells the line's planned piles, whole, to the shop until the
// line's free bag slots are reached. A pile is sold only while it is still
// planned and still junk under the line's keep list; anything else stays.
// It returns what was sold and the gold received.
func (w *World) sellBagJunk(e *entity, line supplyLine) (sold []string, earned int) {
	gold := e.char.Gold
	for _, slot := range w.bagJunkAt(e, line.shop, line.keep) {
		if w.freeBagSlots(e) >= line.need {
			break
		}
		item := e.inv[slot]
		if !slices.Contains(line.sell, item) {
			continue
		}
		shop := line.shop
		name := w.itemDef(item).Name
		if count := item.count(); w.shopSell(e, shop, fmt.Sprintf("%d|%d", slot, count)) {
			sold = append(sold, fmt.Sprintf("%s ×%d", name, count))
		}
	}
	return sold, e.char.Gold - gold
}

// bagRemedy is the shop that buys enough junk to leave need bag slots
// free: one on this map within reach first, else one in the source's
// village; among those, the one that buys the most junk.
func (w *World) bagRemedy(e *entity, need int, src remedySource, keep []activities.ContractItem) (residentScriptRemedy, bool) {
	lacking := need - w.freeBagSlots(e)
	if lacking <= 0 {
		return residentScriptRemedy{}, false
	}
	best, bestJunk := residentScriptRemedy{}, 0
	consider := func(n *entity, reachable func() bool) {
		if n.npc == nil || n.hidden() || !ordinaryAIShop(n) && !(isResident(e) && department(n)) {
			return
		}
		junk := len(w.bagJunkAt(e, n, keep))
		if junk < lacking || junk < bestJunk || junk == bestJunk && best.npc != nil && best.npc.id < n.id || !reachable() {
			return
		}
		best, bestJunk = residentScriptRemedy{kind: remedySell, npc: n, count: lacking,
			shortfall: scriptShortfall{Kind: shortfallBag, Reason: assistReasonBagFull, Have: w.freeBagSlots(e), Need: need}}, junk
	}
	planned := func() (residentScriptRemedy, bool) {
		if best.npc == nil {
			return best, false
		}
		for _, slot := range w.bagJunkAt(e, best.npc, keep)[:lacking] {
			best.sell = append(best.sell, e.inv[slot])
		}
		best.keep = keep
		return best, true
	}
	for _, n := range w.floors[e.floor] {
		consider(n, func() bool { return w.residentScriptStartDistance(e, residentCounter(n)) >= 0 })
	}
	if best.npc != nil || src.circuit == nil {
		return planned()
	}
	c := src.circuit
	for _, floor := range []int{c.villageFloor, c.gearShopFloor, c.accessoryShopFloor, c.clinicFloor, c.petShopFloor, c.marketFloor} {
		if floor == e.floor {
			continue
		}
		if _, reason := supplyLeg(e, c, src.side, floor); reason != "" {
			continue
		}
		for _, n := range w.floors[floor] {
			consider(n, func() bool { return true })
		}
	}
	return planned()
}

// bagHint is a player's guidance for a bag-space gap: where the junk sells
// and what it is. Nothing is sold for a player.
func (w *World) bagHint(e *entity, s scriptShortfall, src remedySource, keep []activities.ContractItem) string {
	hint := w.shortfallHint(e, s, nil)
	remedy, ok := w.bagRemedy(e, s.Need, src, keep)
	if !ok {
		return hint + "，可先把暂时不用的道具存到仓库"
	}
	var names []string
	for _, item := range remedy.sell {
		names = append(names, w.itemDef(item).Name)
	}
	return hint + fmt.Sprintf("，可到%s的「%s」卖掉%s，或存到仓库", w.assistFloorName(remedy.npc.floor), remedy.npc.name, strings.Join(names, "、"))
}

// residentRouteBagNeed is the free bag space that keeps the resident off a
// land training route (#635): no native route is available now, and a
// route the resident is otherwise fit for (level, quest, battle pet; the
// checks of the route choice in ai_resident_training_route.go and
// ai_resident_travel.go) asks for more free slots than the bag has. It
// returns the slots that open every such route, or 0.
func (w *World) residentRouteBagNeed(e *entity) int {
	if _, ok := w.inspectResidentNativeTraining(e, nil); ok {
		return 0
	}
	// From the village use the same minimum viable sale as the ledger.
	// Do not increase the generic fallback just because a remote route
	// would need extra supplies.
	if w.aiActors.goalSegments && e.floor == e.aiActor.resident.circuit.villageFloor {
		if probe := w.residentDecisionProbe(e); probe != e {
			var q residentTrainingQuote
			q.fact.Free = w.freeBagSlots(e)
			if w.quoteTrainingSale(e, probe, &q) {
				return q.fact.Free + q.fact.Recoverable
			}
		}
	}
	need, free := 0, w.freeBagSlots(e)
	for _, d := range residentTrainingDestinations {
		route := d.script
		if route == nil || route.MinFreeBag <= free || route.Level > e.char.Level ||
			route.RequiredEvent != 0 && !e.eventDone(route.RequiredEvent) ||
			residentRouteNeedsPet(route) && w.residentRoutePetSlot(e, route) < 0 {
			continue
		}
		need = max(need, route.MinFreeBag)
	}
	return need
}

// startResidentBagRemedy frees bag space through the resupply script's
// sale line. It returns true while the resident is acting on it.
func (w *World) startResidentBagRemedy(e *entity, need int, why string) bool {
	remedy, ok := w.bagRemedy(e, need, w.residentRemedySource(e), nil)
	if !ok {
		return false
	}
	return w.holdResidentSupply(e, []supplyLine{remedy.supplyLine()}, why+" · "+remedy.describe(), nil, nil)
}
