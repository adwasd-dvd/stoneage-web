package world

import (
	"fmt"
	"maps"
	"os"
	"testing"
	"time"
)

func TestResidentShinzoOrdinaryPracticeLongWindow615(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" || os.Getenv("STONEAGE_TEST_DATA") == "" || os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA") == "" {
		t.Skip("requires the original, fishing expansion and script library fixtures")
	}
	runShinzoWaitWindow615(t, path, MaxLevel-1, true, true, false, false, &shinzoPracticeLong615{})
}

type shinzoPracticeLong615 struct {
	task                             *playerAssistTask
	hold                             *residentSharedAssist
	train                            *playerAssistTraining
	fight                            *fight
	spent, matched, landed, credited bool
}

func (o *shinzoPracticeLong615) bound(f shinzoWait615TraceFrame) bool {
	return o.task != nil && f.status.Bound && f.task == o.task && f.hold == o.hold && f.training == o.train
}

func (o *shinzoPracticeLong615) complete() bool {
	return o.matched && o.landed && o.credited
}

func (o *shinzoPracticeLong615) phase(t *testing.T, w *World, e *entity, start, now time.Time, phase string, tick func()) {
	if o == nil {
		tick()
		return
	}
	a := readShinzoWait615Trace(w, e)
	var offer residentSupplyPurchase
	var units int
	var landing [3]int
	if o.bound(a) && phase == "assist_task" {
		switch e.floor {
		case fishingClinic:
			if !o.spent && w.residentHasHealingSpirit(e) && trainingBottles(w, e) <= 2 {
				cash := w.residentDiscretionaryGold(e) / 4
				offer = w.energySupplyOffer(e, fishingClinic, cash, 80, 2)
				if offer.shop != nil && offer.good.price > 0 && residentCounter(offer.shop).reached(e.x, e.y) {
					free := w.freeBagSlots(e)
					units = min(max(free-16, min(4, free-3)), cash/offer.good.price)
					if units+trainingBottles(w, e) <= 2 {
						units = 0
					}
				}
			}
		case fishingVillage:
			if !o.landed && trainingTransportNearby(e, w.fishingTrainingTransport()) {
				stop, why := w.trainingCampaignPlan(e, o.train.destination)
				if why == "" && stop.floor != 0 {
					if at, ok := w.trainingTransportLanding(stop); ok && at.floor != fishingVillage {
						landing = [3]int{at.floor, at.x, at.y}
					}
				}
			}
		}
	}
	tick()
	b := readShinzoWait615Trace(w, e)
	if o.task == nil && b.status.Bound && b.task.start.ID == trainingCampaignID && b.training != nil && b.training.pairPractice &&
		b.training.destination.goals != nil && b.training.destination.goals.target[0] > e.char.Level {
		o.task, o.hold, o.train = b.task, b.hold, b.training
		t.Logf("+%s %s original own-level practice bound on floor %d", now.Sub(start), phase, b.pos[0])
	}
	if o.task == nil {
		return
	}
	if b.fares != a.fares {
		t.Errorf("+%s %s changed route feathers %v → %v after original binding", now.Sub(start), phase, a.fares, b.fares)
	}
	if !o.spent && b.gold < a.gold {
		o.spent = true
		rows, matching, offeredItem := 0, 0, 0
		if offer.shop != nil {
			offeredItem = offer.good.def.ID
		}
		for i := len(e.aiActor.history) - 1; i >= 0 && e.aiActor.history[i].Seq > a.historySeq; i-- {
			row := e.aiActor.history[i]
			if row.Kind != "石币流水" {
				continue
			}
			rows++
			if units > 0 && row.GoldDelta == -units*offer.good.price && row.GoldBalance != nil && *row.GoldBalance == b.gold &&
				row.Text == fmt.Sprintf("向%s购买%s ×%d", offer.shop.name, offer.good.def.Name, units) {
				matching++
			}
		}
		if units > 0 && o.bound(a) && o.bound(b) && a.pos[0] == fishingClinic && a.pos == b.pos && !a.prep.Stocked && b.prep.Stocked &&
			a.gold-b.gold == units*offer.good.price && a.gear == b.gear && shinzo615OnlyBought(a.bag, b.bag, offer.good.def.ID, units) && rows == 1 && matching == 1 {
			o.matched = true
			t.Logf("+%s %s first bound spend: energy stock floor=%d item=%d units=%d unit_price=%d debit=%d", now.Sub(start), phase, a.pos[0], offer.good.def.ID, units, offer.good.price, a.gold-b.gold)
		} else {
			t.Errorf("+%s %s first debit unclassified: floor=%d→%d debit=%d same_bound=%t stock=%t→%t new_rows=%d matching_rows=%d quoted_item=%d units=%d unit_price=%d bag_units=%v", now.Sub(start), phase, a.pos[0], b.pos[0], a.gold-b.gold, o.bound(a) && o.bound(b), a.prep.Stocked, b.prep.Stocked, rows, matching, offeredItem, units, offer.good.price, shinzo615BagDelta(a.bag, b.bag))
		}
	}
	if !o.landed && landing != ([3]int{}) && b.pos == landing && o.bound(b) && w.trainingCampaignAtStop(e) &&
		a.gold == b.gold && a.fares == b.fares && a.gear == b.gear && maps.Equal(a.bag, b.bag) {
		o.landed = true
		t.Logf("+%s %s same practice reached free transporter landing %v (not XP)", now.Sub(start), phase, b.pos)
	}
	if o.landed && o.bound(a) && o.bound(b) && a.fight == nil && b.fight != nil && b.fight.room != nil &&
		b.fight.room.npc == nil && len(b.fight.room.members) == 1 && b.fight.room.members[0] == e && w.trainingCampaignAtStop(e) {
		o.fight = b.fight
		t.Logf("+%s %s same practice started original solo encounter floor=%d (not XP)", now.Sub(start), phase, b.pos[0])
	}
	if !o.credited && o.fight != nil && a.fight == o.fight && b.fight == nil && o.bound(a) && o.bound(b) &&
		b.xpAt.After(a.xpAt) && b.xpAt.Equal(now) && b.battleXP > 0 && (b.level > a.level || b.exp > a.exp) {
		o.credited = true
		t.Logf("+%s %s same encounter settled own XP=%d exp=%d→%d level=%d→%d", now.Sub(start), phase, b.battleXP, a.exp, b.exp, a.level, b.level)
	}
}

func shinzo615BagDelta(a, b map[int]int) map[int]int {
	delta := make(map[int]int)
	for id, n := range b {
		if n != a[id] {
			delta[id] = n - a[id]
		}
	}
	for id, n := range a {
		if _, ok := b[id]; !ok {
			delta[id] = -n
		}
	}
	return delta
}

func shinzo615OnlyBought(a, b map[int]int, id, units int) bool {
	delta := shinzo615BagDelta(a, b)
	return len(delta) == 1 && delta[id] == units
}

func (o *shinzoPracticeLong615) finish(t *testing.T, w *World, e *entity, actor *aiActorProfile, elapsed time.Duration, fares [3]int) bool {
	f := readShinzoWait615Trace(w, e)
	if !o.complete() || e.aiActor != actor || actor.entity != e || f.fares != fares || e.char.Trans != 0 ||
		kingGateIncomplete(e) || e.eventNow(69) || e.eventDone(69) || e.eventNow(70) || e.eventDone(70) {
		t.Errorf("long window +%s: bound=%t first_spend_observed=%t matched=%t free_landing=%t solo_encounter=%t own_XP=%t floor=%d state=%q reason=%q", elapsed, o.task != nil, o.spent, o.matched, o.landed, o.fight != nil, o.credited, f.pos[0], f.status.State, f.status.Reason)
		return false
	}
	return true
}
