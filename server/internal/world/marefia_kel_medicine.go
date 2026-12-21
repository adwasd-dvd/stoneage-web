package world

import (
	"fmt"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const mmKelMedicine = playerQuestPrefix + "mm-kel-medicine"
const kelMedicineAdvice = "两轮练级可在卡鲁它那医院（18,13）或萨村医院（14,14）补约 200 体力的药，每份 50 石币。"

type kelClinic struct {
	village, x, y, backX, backY int
	shop                        activities.Route
}

func clinicAt(floor int) kelClinic {
	switch floor {
	case 4000, 4005:
		return kelClinic{4000, 100, 80, 10, 15, activities.Route{Floor: 4005, At: activities.Point{18, 13}, NPC: "genout/ss_4005_18_13", Item: 1501}}
	case 1000, 1005:
		return kelClinic{1000, 80, 66, 15, 21, activities.Route{Floor: 1005, At: activities.Point{14, 14}, NPC: "genout/ss_1005_14_14", Item: 1501}}
	}
	return kelClinic{}
}

type kelPrescription struct {
	pet                 *Pet
	village, cap, doses int
}

// Count field and combat heals in 200 HP equivalents. Stronger doses
// still occupy one action and cannot heal both partners at once.
func (w *World) kelDoses(e *entity) int {
	hp := 0
	for _, it := range e.inv[data.EquipSlots:] {
		d := w.itemDef(it)
		if isBattleRecovery(d) && d.Field != 1 && !w.reserveHaroHerb(e, d.ID) {
			hp += min(200, max(0, argNum(d.Argument, "体", 0))) * it.count()
		}
	}
	return hp / 200
}

// At Kalu the resident must fit the first camp load, the onward tickets
// and the clinic's three free slots. Consolidate safe piles before quoting
// a smaller purchase, without authorizing a single extra coin.
func (w *World) packKelClinicSupplies(e *entity) bool {
	if e.floor != 4000 || !isResident(e) || e.aiActor.entity != e || w.aiActors == nil || !w.aiActors.adaptiveTraining || !w.aiActors.expeditions ||
		e.aiActor.owner != nil || e.party != nil || e.aiActor.resident.returning || e.assistTask != nil ||
		e.inv == nil || e.pets == nil || !e.eventDone(70) || w.residentTripCommitment(e) != "" {
		return false
	}
	q, ok := w.kelOrderForTrip(e)
	if !ok || q.flight != nil || w.samugirPracticeTicket(e) >= 0 {
		return false
	}
	doses := campDoses - w.kelDoses(e)
	if doses <= 0 || w.residentDiscretionaryGold(e) < q.cost()+doses*50 {
		return false
	}
	return w.packMarefiaSupplies(e, 3+q.slots()+doses)
}

func (w *World) kelMedicine(e *entity) (proto.AssistScript, kelPrescription) {
	var none proto.AssistScript
	var q kelPrescription
	c := clinicAt(e.floor)
	if c.village == 0 || e.pets == nil || e.inv == nil || !e.eventDone(70) || !w.hasItem(e, 19624) || w.kelFlightBlocked(e) || w.groundMarefia(e) {
		return none, q
	}
	slot, m, block := journeyPet(e)
	if block != "" || !kelReturnStage(e, m) || m.EnemyID != 1479 || c.village == 4000 && m.LimitLevel != 35 {
		return none, q
	}
	if isResident(e) && (e.pets.Battle == slot || !w.residentBattlePetAvailable(e, e.pets.Battle)) {
		return none, q
	}
	for _, r := range [][4]int{{c.village, c.x, c.y, c.shop.Floor}, {c.shop.Floor, c.backX, c.backY, c.village}} {
		if g := w.game.Warps[r[0]][[2]int{r[1], r[2]}]; g.ToFloor != r[3] || g.Free != "" || g.Period != "" {
			return none, q
		}
	}
	q = kelPrescription{m, c.village, m.LimitLevel, 0}
	reserve, room := 0, 3
	if c.village == 1000 && w.jajaFeather(e) < 0 {
		return none, q
	}
	missing := w.kelMissingReturns(e, m)
	reserve, room = missing*2000, room+missing
	if m.LimitLevel == 35 && w.samugirPracticeTicket(e) < 0 {
		if c.village == 4000 {
			at := *e
			at.floor = c.village
			order, ok := w.kelOrderForTrip(&at)
			if !ok {
				return none, q
			}
			reserve, room = order.cost(), 3+order.slots()
		} else {
			reserve += 2000
			room++
		}
	}
	cash := e.char.Gold
	if isResident(e) {
		cash = w.residentDiscretionaryGold(e)
	}
	q.doses = max(0, min(campDoses-w.kelDoses(e), w.freeBagSlots(e)-room, (cash-reserve)/50))
	if q.doses > 0 {
		o := w.activityShopOffer(c.shop)
		if o.shop == nil || o.good.price != 50 || o.good.fame > 0 || o.good.def.DropAtLogout || o.good.def.Field == 1 || !isBattleRecovery(o.good.def) || argNum(o.good.def.Argument, "体", 0) != 200 {
			return none, q
		}
	} else if e.floor == c.village {
		return none, q
	}
	msg := "本次不再购药，走出医院后核对余款、空格和补给。"
	if q.doses > 0 {
		msg = fmt.Sprintf("到医院（%d,%d）补 %d 份约回复 200 体力的药，每份 50 石币。", c.shop.At[0], c.shop.At[1], q.doses)
	}
	return proto.AssistScript{ID: mmKelMedicine, Title: "MM · 柯尔克练级补药", Category: "宠物培养", Native: true, Folder: "玛蕾菲雅 › 带MM看风景脚本", Purpose: msg, GoldBudget: q.doses * 50, Steps: []string{msg}}, q
}

func (w *World) stepKelMedicine(e *entity, t *playerAssistTask) {
	stop := func() { w.finishPlayerAssistTask(e, "stopped", "请重新核对 MM、药量、医院和旅费。") }
	expected := t.kelMedicine
	if e.floor == expected.village && expected.doses == 0 {
		w.finishPlayerAssistTask(e, "done", "已回村，按进度继续。")
		return
	}
	a, q := w.kelMedicine(e)
	if a.ID == "" || q != *expected || a.GoldBudget != t.goldRemaining {
		stop()
		return
	}
	c := clinicAt(e.floor)
	if e.floor == c.village || q.doses == 0 {
		x, y, to := c.x, c.y, c.shop.Floor
		if q.doses == 0 {
			x, y, to = c.backX, c.backY, c.village
		}
		w.walkPlayerAssistRoute(e, t, activities.Route{Floor: e.floor, At: activities.Point{x, y}, To: to, Action: "walk"}, aiWaypoint{x: x, y: y, exitFloor: to})
		return
	}
	o := w.activityShopOffer(c.shop)
	if o.shop == nil {
		stop()
		return
	}
	if goal := residentCounter(o.shop); !goal.reached(e.x, e.y) {
		r := c.shop
		r.Action = "buy"
		w.walkPlayerAssistRoute(e, t, r, goal)
		return
	}
	w.face(e, o.shop)
	if !w.shopBuyUnits(e, o.shop, o.good, q.doses, 50, true) {
		stop()
		return
	}
	expected.doses = 0
	t.goldRemaining = 0
	w.itemsChanged(e)
}
