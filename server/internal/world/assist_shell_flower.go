package world

import "sa/server/internal/activities"

const shellFlowerPlan = "shell-flower"

var residentShellFlowerScript = activities.Script{
	ID: "native-shell-flower", Title: "弥生的委托 · 贝壳换花", Category: "任务",
	Purpose: "在玛丽娜丝村找弥生，单人带一张萨姆吉尔羽毛去找日美子。交出一枚不可思议的贝壳领取仙尼亚的花，会完成送花事件。入英雄岛等任务仍要用贝壳，请按需选择。",
	Code:    [][]string{{"activity", shellFlowerPlan}},
}

// Event 2 also covers the reverse journey. The item alone is not evidence
// of a request from Yayoi: several other NPCs give the same shell.
func (w *World) shellFlowerBlock(e *entity) string {
	if reason := w.shellFlowerEligibility(e); reason != "" {
		return reason
	}
	if isResident(e) && !w.hasItem(e, 2414) && !w.hasItem(e, 13061) {
		return "备好单人萨姆吉尔羽毛后再接送花委托"
	}
	return ""
}
func (w *World) shellFlowerEligibility(e *entity) string {
	if _, next := jotProgress(e); next != 0 {
		return "请先完成南岛环岛，途中交贝壳会改变答题路线"
	}
	if w.hasItem(e, 2415) {
		return "已有仙尼亚的花，请保留现有花并核对委托方向"
	}
	if w.hasItem(e, 2414) && !e.eventNow(2) {
		return "现有贝壳未关联弥生的委托，请先核对其他任务用途"
	}
	if e.eventNow(2) && !w.hasItem(e, 2414) {
		return "委托已接但贝壳不在背包。请先取回贝壳，或手动向委托人确认是否放弃后再重接。"
	}
	if !w.hasItem(e, 2414) && !savePointFlag(e, 1) && !savePointFlag(e, 2) {
		return "请先在玛丽娜丝或加加登记记录点，再向弥生领取贝壳"
	}
	if e.aiActor != nil {
		// Preserve travel and other hand-ins even when this offer wins a new bid.
		// Black Uli still requires a shell for training trips after event 64.
		island := e.char.Level >= 80 || e.eventNow(63) || e.eventDone(63) || e.eventNow(64) || !canRecoverShellWithFlower(e)
		// Both collecting the reply (event07_2) and handing it in
		// (event07_1) require the shell, even between events 7 and 8.
		goaya := e.eventNow(6) || e.eventNow(7) || e.eventNow(8) || (e.eventDone(7) && !e.eventDone(8))
		ore := e.eventNow(23) || e.eventNow(24) || e.eventNow(25) || e.eventNow(26) || w.hasItem(e, 2503) || w.hasItem(e, 2504)
		if island || goaya || ore || e.eventNow(140) || w.hasItem(e, 19715) {
			return "保留贝壳供入岛或其他委托使用"
		}
	}
	return ""
}

// Event 2 can end with either reward. Hero island checks the shell itself,
// including on return trips after the rescue and after the four stones.
func (w *World) residentQuestFinished(e *entity, plan activities.Plan) bool {
	if plan.ID == foobaPlan && w.hasItem(e, 1264) {
		return true
	}
	if plan.ID == "hero-shell" || plan.ID == kugaPlan || plan.ID == krakenPlan || plan.ID == princessRing || plan.ID == princessTraining {
		return w.nativeActivityComplete(e, plan)
	}
	return e.eventDone(plan.Event)
}

func (w *World) flowerRecoveryHint(e *entity) string {
	if _, next := jotProgress(e); next != 0 {
		return "请先完成南岛环岛，重置委托会改变答题路线"
	}
	if w.hasItem(e, 2414) {
		return "委托已结束，背包有贝壳，可能已完成反向送花。请保留贝壳，先核对入岛用途。"
	}
	if !savePointFlag(e, 1) && !savePointFlag(e, 2) {
		return "委托已结束。若花已遗失，请先登记玛丽娜丝或加加记录点，再找萨姆吉尔的日美子。"
	}
	return "委托已结束。若花已遗失，请到萨姆吉尔（57,124）找日美子，手动确认重置后再找弥生。"
}

// Only Yayoi can reset event 2 while the flower is still held.
// Her reset needs SP 0/3 and her next request needs SP 1/2.
func canRecoverShellWithFlower(e *entity) bool {
	return (savePointFlag(e, 0) || savePointFlag(e, 3)) && (savePointFlag(e, 1) || savePointFlag(e, 2))
}

func (w *World) heroShellRecoveryBlock(e *entity) string {
	if _, next := jotProgress(e); next != 0 {
		return "请先完成南岛环岛，重置委托会改变答题路线"
	}
	if w.hasItem(e, 2415) && !canRecoverShellWithFlower(e) {
		return "保留现有花需两组记录点（萨姆吉尔或卡鲁它那、玛丽娜丝或加加），登记后再找弥生恢复贝壳委托"
	}
	return ""
}

// North 37 buys the next Samugir ticket on the first landing (lines
// 307–316). Marina's 2000-stone ticket goes to Marina, not Samugir.
// Manuscript 34 stores its Marina fare before the letter trip. Check the
// actual stored row and do not buy another Samugir fare if one is stored.
func (w *World) north34StoredFare(e *entity) bool {
	if !e.eventDone(9) || !e.eventDone(13) || !w.hasItem(e, 2474) || !w.hasItem(e, 2450) || e.eventDone(5) {
		return false
	}
	switch w.elderPos(e).Floor {
	case 2006, 7119, 7203, 7305, 7407:
	default:
		return false
	}
	if _, next := sotProgress(e); next != 0 {
		return false
	}
	// Keep enough to buy both legs of the intervening axe trip.
	if isResident(e) && w.residentDiscretionaryGold(e) < 3*sotReturnPrice {
		return false
	}
	pool := parsePool(e.char.Pool)
	if poolString(pool) != e.char.Pool {
		return false
	}
	marina := false
	for _, it := range pool {
		if it == nil {
			continue
		}
		if it.ID == 13061 {
			return false
		}
		if it.ID == 13062 && it.count() == 1 && plainPoolItem(it, w.itemDef(it)) {
			marina = true
		}
	}
	return marina
}

func (w *World) marjuShellFare(e *entity) bool {
	if e.party != nil || e.char.Gold < sotReturnPrice || (!w.hasItem(e, 13062) && !w.north34StoredFare(e)) || e.eventDone(2) || e.eventNow(2) || e.eventDone(37) || e.eventDone(38) || w.hasItem(e, 2414) {
		return false
	}
	if isResident(e) && w.residentDiscretionaryGold(e) < sotReturnPrice {
		return false
	}
	switch e.floor {
	case 1300:
		if w.countItem(e, 13061) != 1 {
			return false
		}
	case 1000:
		if !e.eventNow(37) || !w.hasItem(e, 2687) || w.hasItem(e, 13061) || w.freeBagSlots(e) < 1 {
			return false
		}
	default:
		return false
	}
	return w.shellFlowerEligibility(e) == "" && w.sotReplacement(e, sotShop(9, 1000)).shop != nil
}

func (w *World) buyMarjuShellFare(e *entity) bool {
	if e.floor != 1000 || !w.marjuShellFare(e) {
		return false
	}
	offer := w.sotReplacement(e, sotShop(9, 1000))
	return offer.shop != nil && residentCounter(offer.shop).reached(e.x, e.y) && w.buyActivityShopItem(e, offer)
}
