package world

import (
	"slices"
	"strconv"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const kugaVisitID = "kuga-visit"
const kugaPrice = 100000

var residentKugaVisitScript = activities.Script{
	ID: "native-kuga-visit", Title: "小小战士大大志向 · 古瓜后续交接", Category: "任务",
	Purpose: "到场后按古瓜进度办理本次交接，雅修收十万石币，最后按装备需求选枪或铠。",
	Code:    [][]string{{"activity", kugaVisitID}},
}

var kugaVisitPlan = activities.Plan{ID: kugaVisitID, Title: residentKugaVisitScript.Title, Event: 105, Level: 101, Solo: true, RunMinutes: 10, Reward: activities.Reward{Unlock: "完成古瓜的下一次交接"}}

func murueiSource(floor int) string {
	switch floor {
	case 810, 850:
		return "eden2/fight/fight-muruei"
	case 830:
		return "add80/eden2/fight/fight-muruei"
	}
	return ""
}

// Only a real NPC grant can establish provenance. Older pets stay manual.
func bindResidentKuga(e, n *entity, p *Pet, b string) {
	if !isResident(e) || n == nil || n.npc == nil {
		return
	}
	ev, _ := data.ArgField(b, "EventNo")
	if ev == "103" && n.floor == 7129 && slices.Contains(n.npc.Args, "file:add80/eden2/fight/fight-hans") && p.EnemyID == 1816 && p.TempNo == 913 ||
		ev == "100" && murueiSource(n.floor) != "" && slices.Contains(n.npc.Args, "file:"+murueiSource(n.floor)) && p.EnemyID == 1818 && p.TempNo == 914 {
		p.KugaRecipient = e.char.ID
	}
}

func residentKugaPet(e *entity, event bool) *Pet {
	var found *Pet
	temp, enemy, lv := 913, 1816, 1
	if event {
		temp, enemy, lv = 914, 1818, 100
	}
	for i, p := range e.pets.Pets {
		if p == nil || p.TempNo != temp {
			continue
		}
		if found != nil || p.KugaRecipient == 0 || p.KugaRecipient != e.char.ID || p.Owner != 0 && p.Owner != e.char.ID ||
			p.EnemyID != enemy || p.EventPet != event || p.Level != lv || p.FreeName != "" || p.HP <= 0 || p.Away || p.Guard || p.CommissionID != 0 ||
			p.MailItem != nil || len(p.Items) != 0 || p.AutoSwap || p.Trans != 0 || p.Fused != 0 || p.incubating() ||
			e.pets.Battle == i || e.pets.Ride == i || e.pets.Standby&(1<<i) != 0 {
			return nil
		}
		found = p
	}
	return found
}

type kugaVisit struct {
	event   int
	npc     string
	at      activities.Point
	floor   int
	request bool
	item    int
}

func (w *World) kugaPrize(e *entity) int {
	best, score := 0, 0
	for _, id := range []int{20149, 20150} {
		d := w.game.Items[id]
		if d == nil || w.hasItem(e, id) {
			continue
		}
		slot := residentGearSlot(e, d, w.residentItemValue)
		if slot < 0 || w.canEquip(e, &Item{ID: id}, slot) != nil {
			continue
		}
		gain := w.residentEquipmentOfferValue(d) - w.residentItemValue(e.inv[slot])
		if best == 0 || gain > score {
			best, score = id, gain
		}
	}
	return best
}

// Each visit ends after one NPC. Arrival at a different map is not assumed.
func (w *World) kugaVisitAt(e *entity) (kugaVisit, bool) {
	if !isResident(e) || e.char.Level < 101 || e.party != nil || e.pets == nil || e.inv == nil || !e.eventDone(98) || !e.eventDone(103) || e.eventDone(105) {
		return kugaVisit{}, false
	}
	var v kugaVisit
	switch {
	case e.eventDone(104):
		if e.floor != 7129 {
			return v, false
		}
		switch w.kugaPrize(e) {
		case 20149:
			v = kugaVisit{-1, "add80/eden2/fight/fight-carf", activities.Point{35, 21}, 7129, false, 20149}
		case 20150:
			v = kugaVisit{-1, "add80/eden2/fight/fight-hans", activities.Point{34, 16}, 7129, false, 20150}
		}
	case e.eventDone(102):
		v = kugaVisit{104, "add80/eden2/fight/fight-engua", activities.Point{12, 11}, 7133, false, 20169}
	case e.eventDone(101):
		v = kugaVisit{102, "add80/eden2/fight/fight-hans", activities.Point{34, 16}, 7129, false, 0}
	case e.eventNow(101):
		v = kugaVisit{101, "add80/eden2/fight/fight-engua", activities.Point{12, 11}, 7133, false, 20168}
	case e.eventDone(100):
		v = kugaVisit{101, "add80/eden2/fight/fight-eigior", activities.Point{155, 147}, 7000, true, 0}
	case e.eventNow(100):
		v = kugaVisit{100, "eden2/fight/fight-authu", activities.Point{18, 45}, 2009, false, 20167}
	case e.eventDone(99):
		if source := murueiSource(e.floor); source != "" {
			v = kugaVisit{100, source, activities.Point{23, 14}, e.floor, true, 0}
		}
	case e.eventNow(99):
		v = kugaVisit{99, "eden2/fight/fight-osma", activities.Point{24, 13}, 3008, false, 0}
	}
	return v, v.floor != 0 && v.floor == e.floor
}

func (v kugaVisit) route() activities.Route {
	return activities.Route{Action: "exchange", NPC: v.npc, Floor: v.floor, At: v.at}
}

func (w *World) kugaVisitStep(e *entity) (activities.Step, bool) {
	v, ok := w.kugaVisitAt(e)
	if !ok {
		return activities.Step{}, false
	}
	s := activities.Step{PlanID: kugaVisitID, Plan: kugaVisitPlan.Title, Task: w.kugaAfterEigior(e), Phase: "submit", DialogueEvent: v.event, DialogueType: "exchange", Target: v.route()}
	if v.request {
		s.DialogueType = "request"
	}
	switch {
	case v.item != 0 && (w.game.Items[v.item] == nil || w.hasItem(e, v.item) || w.freeBagSlots(e) < 1):
		s.Blocked = "核对奖励物品和背包空位"
	case v.event == 99 && residentKugaPet(e, false) == nil:
		s.Blocked = "普通古瓜来源或状态待确认"
	case v.event == 100 && v.request:
		if e.pets.freeCount() < 1 || !w.kugaRewardReady(e) {
			s.Blocked = "核对任务古瓜和宠物空位"
		}
	case v.event >= 100 && v.event <= 102 && residentKugaPet(e, true) == nil:
		s.Blocked = "任务古瓜来源或状态待确认"
	case v.event == 101 && v.request && !w.hasItem(e, 20167):
		s.Blocked = "缺少尼斯特产"
	case v.event == 102 && !w.singleHeroMaterial(e, 20168):
		s.Blocked = "需要只带一件千年枪铠"
	}
	return s, true
}

func (w *World) kugaRewardReady(e *entity) bool {
	if w.game.Battle == nil {
		return false
	}
	en := w.game.Battle.Enemies[1818]
	if en == nil || en.TempNo != 914 || en.LvMin != 100 || en.LvMax != 100 || w.game.Battle.Temps[914] == nil {
		return false
	}
	for _, p := range e.pets.Pets {
		if p != nil && p.TempNo == 914 {
			return false
		}
	}
	return true
}

// Recheck the selected native offer at confirmation and settlement. Only
// this transaction may surrender the named event pet or charge the fare.
func (w *World) validKugaVisit(e, n *entity, o *exchangeOffer, expected kugaVisit) bool {
	v, ok := w.kugaVisitAt(e)
	if !ok || v != expected || w.residentActivityNPC(v.route()) != n {
		return false
	}
	s, ok := w.kugaVisitStep(e)
	if !ok || s.Blocked != "" {
		return false
	}
	k, b, ev, g, ok := w.exSelect(e, n, 0)
	if !ok || ev != v.event || k != o.block || g != o.group {
		return false
	}
	field := func(key string) string { x, _ := data.ArgField(b, key); return x }
	kind, grant, item, cost := "ACCEPT", "", "", ""
	if v.request {
		kind = "REQUEST"
	}
	if v.item != 0 {
		item = strconv.Itoa(v.item)
	}
	if v.event == 100 && v.request {
		grant = "1818"
	}
	if v.item == 20167 {
		cost = strconv.Itoa(kugaPrice)
		if w.residentDiscretionaryGold(e) < kugaPrice {
			return false
		}
	}
	if field("TYPE") != kind || field("GetItem") != item || field("GetPet") != grant || field("DelStone") != cost {
		return false
	}
	if v.event != 99 && v.event != 102 {
		return o.preview == "" && field("DelPet") == "" && field("DelItem") == ""
	}
	pet := residentKugaPet(e, v.event == 102)
	if pet == nil || pet != e.residentNPC.handIn || o.preview == "" {
		return false
	}
	if v.event == 99 && (field("DelPet") != "PET>0-913*1" || field("DelItem") != "") {
		return false
	}
	if v.event == 102 && (field("DelPet") != "EVPET>0-914" || field("DelItem") != "20168") {
		return false
	}
	count := 0
	for _, p := range o.pets {
		if p != nil {
			if p != pet {
				return false
			}
			count++
		}
	}
	return count == 1
}
