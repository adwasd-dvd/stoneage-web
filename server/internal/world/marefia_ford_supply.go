package world

import (
	"fmt"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const mmFordSupply = playerQuestPrefix + "mm-ford-supply"
const mmFordSupplyTitle = "MM · 福村出航补给"
const mmFordSupplyAdvice = "首次经过福村可在商店（5001，25,12）花 2000 石币备一枚福村单人羽毛。医院（5005，14,7）有每份 75 石币的体力药。另留 1000 石币机票钱。"

// A live order is tied to one pet. After a disconnect only the inventory
// survives: a new order quotes the outstanding goods and needs fresh consent.
type mmFordOrder struct {
	stored                             bool
	pet                                *Pet
	cap, level, feather, doses, energy int
}

func fordStockCap(cap int) bool { return cap == 45 || cap == 50 || cap == 55 || cap == 60 }

func (q mmFordOrder) total() int { return q.feather*2000 + q.doses*75 + q.energy*375 }

// Repeat each item in purchase order so equal totals cannot authorize
// different goods or quantities. Keep the existing shopping-list wire format.
func (q mmFordOrder) items() []int {
	var ids []int
	for range q.feather {
		ids = append(ids, 13065)
	}
	for range q.energy {
		ids = append(ids, 1512)
	}
	for range q.doses {
		ids = append(ids, 1501)
	}
	return ids
}

func (q mmFordOrder) description() string {
	if fordStockCap(q.cap) {
		hint := ""
		if q.stored {
			hint = fordStoredAdvice
		}
		if q.cap == 50 {
			hint += qinuiStockAdvice
		}
		if q.cap == 60 {
			hint += "练满后要用一枚福村返程票。"
		}
		if q.cap == 55 {
			hint += "保留福村返程票。"
		}
		return hint + fmt.Sprintf("练级前准备下次用的福村羽毛 ×%d，体力药 ×%d，气力药 ×%d，共 %d 石币。", q.feather, q.doses, q.energy, q.total())
	}
	if q.total() == 0 {
		return "从店内返回福村，再继续前往奇努伊。"
	}
	return fmt.Sprintf("福村单人羽毛 ×%d，约回复 200 体力的药 ×%d，共 %d 石币。另留 1000 石币机票钱。可跳过补给，手选福村到乘机点。", q.feather, q.doses, q.total())
}

func (w *World) mmFordGoods(id int) residentSupplyPurchase {
	route := activities.Route{Floor: 5001, At: activities.Point{25, 12}, NPC: "genout/ss_5001_25_12", Item: 13065}
	if id == 1501 || id == 1512 {
		route = activities.Route{Floor: 5005, At: activities.Point{14, 7}, NPC: "genout/ss_5005_14_7", Item: id}
	}
	o := w.activityShopOffer(route)
	if o.shop == nil || o.good.fame > 0 {
		return residentSupplyPurchase{}
	}
	d := o.good.def
	if id == 1512 && (o.good.price != 375 || !isEnergyRecovery(d) || argNum(d.Argument, "气", 0) != 60) || d.DropAtLogout || d.Field == 1 || id == 13065 && (o.good.price != 2000 || d.UseFunc != "ITEM_useWarp" || d.Argument != "0 5000 45 53") || id == 1501 && (o.good.price != 75 || !isBattleRecovery(d) || argNum(d.Argument, "体", 0) != 200) {
		return residentSupplyPurchase{}
	}
	return o
}

// Count up to two uses, ignoring merged or quest-only lookalikes. The
// flight projection consumes a single use on a copy, including stacked items.
func (w *World) fordTicketGap(e *entity) int {
	i := w.exactMarefiaFeather(e, 13065, "0 5000 45 53")
	if i < 0 {
		return 2
	}
	at := afterPracticeFlight(e, i, 5000, 45, 53)
	if w.exactMarefiaFeather(&at, 13065, "0 5000 45 53") < 0 {
		return 1
	}
	return 0
}

// A customer standing on the Ford warp tile blocks that tile for flying.
// Check the item itself here. Flight still checks the destination at use.
func (w *World) fordStockTicket(e *entity, cap int) bool {
	if cap == 60 {
		return w.mmCaveGate() != nil
	}
	if cap == 55 {
		return w.exactMarefiaFeather(e, 13065, "0 5000 45 53") >= 0
	}
	return fordTripFor(cap).ticket(w, e) >= 0
}

func (w *World) mmFordQuote(e *entity) (mmFordOrder, bool) {
	var q mmFordOrder
	if e.floor != 5000 && e.floor != 5001 && e.floor != 5005 || e.pets == nil || e.inv == nil || e.party != nil || !e.eventDone(70) || !w.hasItem(e, 19624) || w.automaticWarpBlocked(e) || residentHasFreight(e) || antelopeReserved(e, 13065) {
		return q, false
	}
	slot, m, block := journeyPet(e)
	if block == "" && fordStage(e, m) && fordStockCap(m.LimitLevel) && m.EnemyID == 1479 && w.fordStockTicket(e, m.LimitLevel) && fordTripFor(m.LimitLevel).allowed(e) && !w.groundMarefia(e) {
		q.pet, q.cap, q.level = m, m.LimitLevel, m.Level
		room := max(0, w.freeBagSlots(e)-3)
		if (q.cap == 50 || q.cap == 60) && w.aiActors != nil && w.aiActors.petFirstCampaign && residentCampaignProfile(e) {
			// Reserve room for the next crossing even when optional doses would not fit.
			room = max(0, w.freeBagSlots(e)-1)
		} else if q.cap == 60 {
			room = max(0, w.freeBagSlots(e)-5)
		}
		cash := e.char.Gold
		if isResident(e) {
			cash = w.residentDiscretionaryGold(e)
		}
		q.stored = w.storedFordFeather(e)
		need := 0
		if q.cap == 50 {
			need = w.fordTicketGap(e)
			q.stored = need > 0 && w.poolItemCount(e, activities.ContractItem{ID: 13065}) > 0
		}
		if (q.cap == 45 || q.cap == 60) && room > 0 && !w.hasItem(e, 13065) && !q.stored && cash >= 2000 {
			q.feather = 1
			room--
			cash -= 2000
		}
		if q.cap == 60 && q.feather == 0 && w.exactMarefiaFeather(e, 13065, "0 5000 45 53") < 0 {
			return q, false
		}
		// The next two paid legs both leave from a village without a
		// Ford vendor. Reserve the two single tickets before optional doses.
		reserve := q.cap == 50 && !q.stored && w.aiActors != nil && w.aiActors.petFirstCampaign && residentCampaignProfile(e)
		if reserve && need > 0 && room >= need && cash >= 2000*need+450 {
			q.feather = need
			room -= need
			cash -= 2000 * need
		}
		if room > 0 && w.residentRecoverySlot(e, false, false) < 0 && cash >= 375 {
			q.energy = 1
			if q.cap == 60 {
				q.energy = min(3, room, cash/375)
			}
			room -= q.energy
			cash -= 375 * q.energy
		}
		q.doses = max(0, min(room, fordDoseTarget(m)-w.kelDoses(e), cash/75))
		// The Qinui round trip needs two Ford tickets. Only reserve the second
		// when the forest medicine order already fits and storage has none.
		if q.cap == 50 && !q.stored && !reserve {
			q.feather = min(need, room-q.doses, (cash-q.doses*75)/2000)
		}
		if q.feather > 0 && w.mmFordGoods(13065).shop == nil || q.energy > 0 && w.mmFordGoods(1512).shop == nil || q.doses > 0 && w.mmFordGoods(1501).shop == nil {
			return q, false
		}
		return q, true
	}
	if block != "" || m == nil || m.EnemyID != 1479 || m.TempNo != transPetRebel || !(m.Level == 25 && m.LimitLevel == 25 && w.sceneryPetAvailable(e, slot, 25) || poruRaised(e, m)) {
		return q, false
	}
	n, _ := w.mirandaPlane()
	onward := mmAirportWalk
	if m.LimitLevel == 30 {
		onward = mmPoruReturn
	}
	if w.mirandaBoardingBlock(e, n) != "" || w.importedAssistRoutes[flightStop].script == nil || w.importedAssistRoutes[onward].script == nil {
		return q, false
	}
	q.pet, q.cap, q.level = m, m.LimitLevel, m.Level
	// Leave room for drops and the onward ticket. Use the existing camp
	// dose target, counting usable medicine and food already in the bag.
	room := max(0, w.freeBagSlots(e)-2)
	if q.cap == 25 && room > 0 && !w.hasItem(e, 13065) {
		q.feather = 1
		room--
	}
	q.doses = min(room, max(0, campDoses-w.gemDoses(e)))
	cash := e.char.Gold
	if isResident(e) {
		cash = w.residentDiscretionaryGold(e)
	}
	if cash < 1000+q.total() || q.feather > 0 && w.mmFordGoods(13065).shop == nil || q.doses > 0 && w.mmFordGoods(1501).shop == nil {
		return q, false
	}
	return q, true
}

func (w *World) mmFordSupplyEntry(e *entity) (proto.AssistScript, mmFordOrder) {
	q, ok := w.mmFordQuote(e)
	if !ok || q.total() == 0 && e.floor == 5000 {
		return proto.AssistScript{}, mmFordOrder{}
	}
	if fordStockCap(q.cap) {
		return proto.AssistScript{ID: mmFordSupply, Native: true, Title: "MM · 练级前福村补给", Category: "宠物培养", Folder: "玛蕾菲雅 › 带MM看风景脚本", Purpose: q.description(), MaterialIDs: q.items(), GoldBudget: q.total(), Steps: []string{"购买练级前补给", "回福村继续练级"}}, q
	}
	return proto.AssistScript{ID: mmFordSupply, Native: true, Title: mmFordSupplyTitle, Category: "宠物培养", Folder: "玛蕾菲雅 › 带MM看风景脚本", Purpose: q.description(), MaterialIDs: q.items(), GoldBudget: q.total(), Steps: []string{"核对库存和机票钱", "按缺口在福村购买", "返回福村继续乘机"}}, q
}

func (w *World) stepMMFordSupply(e *entity, t *playerAssistTask) {
	q := t.mmFord
	stop := func() {
		w.finishPlayerAssistTask(e, "stopped", "请重新核对 MM、背包、机票和补给费用。")
	}
	if live, ok := w.mmFordQuote(e); !ok || live != *q || t.goldRemaining != q.total() {
		stop()
		return
	}
	door := func(x, y, to int) {
		g := w.game.Warps[e.floor][[2]int{x, y}]
		if g.ToFloor != to || g.Period != "" || g.Free != "" {
			stop()
			return
		}
		r := activities.Route{Floor: e.floor, At: activities.Point{x, y}, To: to, Action: "walk"}
		w.walkPlayerAssistRoute(e, t, r, aiWaypoint{x: x, y: y, exitFloor: to})
	}
	if e.floor == 5000 {
		switch {
		case q.feather > 0:
			door(52, 30, 5001)
		case q.doses > 0 || q.energy > 0:
			door(48, 47, 5005)
		default:
			if fordStockCap(q.cap) {
				w.finishPlayerAssistTask(e, "done", "已回福村，按进度继续练级。")
				return
			}
			w.finishPlayerAssistTask(e, "done", "已回福村，可继续走到奇努伊乘机点。")
		}
		return
	}
	id, count := 13065, &q.feather
	if e.floor == 5005 {
		id, count = 1501, &q.doses
		if q.energy > 0 {
			id, count = 1512, &q.energy
		}
	}
	if *count == 0 {
		door(10, 15, 5000)
		return
	}
	o := w.mmFordGoods(id)
	if o.shop == nil {
		stop()
		return
	}
	goal := residentCounter(o.shop)
	if !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, activities.Route{Floor: e.floor, At: activities.Point{o.shop.x, o.shop.y}, Action: "buy"}, goal)
		return
	}
	w.face(e, o.shop)
	if !w.shopBuyUnits(e, o.shop, o.good, *count, o.good.price, true) {
		stop()
		return
	}
	spent := *count * o.good.price
	t.goldRemaining -= spent
	*count = 0
	w.itemsChanged(e)
	t.sendStatus(e, "running", fmt.Sprintf("已支付 %d 石币，返回福村。", spent), true)
}

func (w *World) residentMMFordSupply(e *entity) *Pet {
	r := e.aiActor.resident
	if r.lastScript == mmFordSupply && w.now().Before(r.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "script", Script: mmFordSupply}) {
		return nil
	}
	a, q := w.mmFordSupplyEntry(e)
	if a.ID == "" {
		return nil
	}
	hp, mp := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*4 < hp*3 || e.char.MP >= 0 && e.char.MP*2 < mp {
		return nil
	}
	if fordStockCap(q.cap) {
		slot, _, _ := journeyPet(e)
		// Match residentFordLeg when a reload leaves MM in the battle slot.
		if e.pets.Battle == slot && (q.cap == 45 || w.fordVeteran(e, q.pet) == nil) {
			return nil
		}
		if !w.residentBattlePetAvailable(e, e.pets.Battle) || !w.marefiaRouteReady(e, mmFordWalk, 5000, 30104) {
			return nil
		}
		if e.floor == 5000 {
			door := aiWaypoint{x: 48, y: 47, exitFloor: 5005}
			if q.feather > 0 {
				door = aiWaypoint{x: 52, y: 30, exitFloor: 5001}
			}
			if !w.residentPathReaches(e, door, 32) {
				return nil
			}
		}
		return q.pet
	}
	if w.now().Before(r.nativeRouteFees[mmAirportFare]) || !w.marefiaRouteReady(e, flightStop, 5000, 6000) {
		return nil
	}
	if q.cap == 25 {
		if !w.marefiaRouteReady(e, mmAirportWalk, 5543, 5542) {
			return nil
		}
	} else {
		slot, _, _ := journeyPet(e)
		if e.pets.Battle == slot || !w.residentBattlePetAvailable(e, e.pets.Battle) || !w.marefiaRouteReady(e, mmPoruReturn, 5543, 5540) {
			return nil
		}
		at := *e
		at.floor, at.x, at.y = 5540, poruPracticeAnchor.x, poruPracticeAnchor.y
		if w.residentPetPracticeOffer(&at) != slot {
			return nil
		}
	}
	return q.pet
}

const fordStoredAdvice = "福村单人羽毛（13065）已寄放，请按行程取票，不重复购买。"

func (w *World) storedFordFeather(e *entity) bool {
	return !w.hasItem(e, 13065) && w.poolItemCount(e, activities.ContractItem{ID: 13065}) > 0
}

// The 30104 replay exhausted twelve doses at level 43. Budget four
// single-target heals per remaining level, with room for the last fight.
const fordDosesPerLevel = 4

func fordDoseTarget(m *Pet) int { return fordDosesPerLevel * (m.LimitLevel - m.Level) }

const qinuiStockAdvice = "森林洞窟之后去奇努伊需两枚福村单人羽毛（13065），先留足本程药费和空格再备票。"

// The next trip needs two Ford tickets in addition to the forest rations.
// Merge plain drops before quoting. The live shop order retains its own
// slot, cash and storage checks and still prioritizes medicine.
func (w *World) packForestTickets(e *entity) bool {
	if e.floor != 5000 || w.aiActors == nil || !w.aiActors.petFirstCampaign || !residentCampaignProfile(e) || !w.aiActors.adaptiveTraining || !isResident(e) || e.pets == nil || e.inv == nil ||
		e.aiActor.owner != nil || e.party != nil || e.busy() || e.assistTask != nil ||
		!e.eventDone(70) || !w.hasItem(e, 19624) || w.residentTripCommitment(e) != "" {
		return false
	}
	_, m, why := journeyPet(e)
	if why != "" || !fordStage(e, m) || m.LimitLevel != 50 || w.jajaFeather(e) < 0 {
		return false
	}
	q, ok := w.mmFordQuote(e)
	gap := w.fordTicketGap(e)
	if !ok || q.stored || q.feather == gap {
		return false
	}
	doses := max(0, fordDoseTarget(m)-w.kelDoses(e))
	if cost := 2000*gap + 375*q.energy + 75*doses; cost > w.residentDiscretionaryGold(e) {
		return false
	}
	return w.packMarefiaSupplies(e, 3+doses+q.energy+gap)
}

// Only for the private inventory produced by afterPracticeFlight. No
// purchase, location change or credit is ever applied to the traveller.
func (w *World) projectFordRestock(landing *entity, q mmFordOrder, m *Pet) bool {
	if landing.floor != 5000 || q.pet != m || m == nil || m.LimitLevel != 60 || q.cap != 60 || q.level != m.Level ||
		q.feather != 1 || q.stored || q.total() > w.residentDiscretionaryGold(landing) || w.campaignFordSlot(landing) >= 0 || w.storedFordFeather(landing) || residentReservesQuestItem(landing, 13065) || w.freeBagSlots(landing) <= len(q.items()) {
		return false
	}
	for _, id := range q.items() {
		if w.addItem(landing.inv, &Item{ID: id, Pile: 1}) < 0 {
			return false
		}
	}
	landing.char.Gold -= q.total()
	return w.campaignFordSlot(landing) >= 0
}
