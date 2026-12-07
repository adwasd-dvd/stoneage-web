package world

import (
	"fmt"
	"time"

	"sa/server/internal/data"
)

type residentRepaymentMeeting struct {
	lender, borrower *aiActorProfile
	principal        int
	until            time.Time
}

func (meeting *residentRepaymentMeeting) clear() {
	for _, profile := range []*aiActorProfile{meeting.lender, meeting.borrower} {
		if profile.resident != nil && profile.resident.repaymentMeeting == meeting {
			profile.resident.repaymentMeeting = nil
		}
	}
}

func (w *World) residentCanRepay(e *entity) bool {
	debt := e.aiActor.resident.credit
	return debt.Principal > 0 && e.char.Gold >= w.residentCashReserve(e)+debt.Principal &&
		(debt.Purpose == "" || debt.Used || !debt.Due.IsZero() && !w.now().Before(debt.Due)) &&
		e.party == nil && !e.busy() && !residentHasFreight(e)
}

func (w *World) residentCanMeetForRepayment(e *entity) bool {
	r := e.aiActor.resident
	hp, _ := w.maxHPMP(e)
	return e.aiActor.owner == nil && !e.busy() && e.party == nil && e.bus == nil &&
		r.script == nil && r.nativeRouteID == "" && !residentHasFreight(e) &&
		(e.char.HP < 0 || e.char.HP*4 >= hp*3)
}

func (w *World) stepResidentRepayment(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if meeting := r.repaymentMeeting; meeting != nil {
		return w.continueResidentRepayment(e, meeting)
	}
	if !w.residentCanRepay(e) {
		return false
	}
	var lender *entity
	for _, p := range w.aiActors.profiles {
		if p.key == r.credit.Lender {
			lender = p.entity
			break
		}
	}
	if lender == nil || lender.aiActor.resident == nil || lender.aiActor.owner != nil {
		return false
	}
	if lender.floor == e.floor && chebyshev(e, lender) <= 2 && !lender.busy() {
		return w.exchangeResidentCredit(lender, e, 0, false)
	}
	// Active freight has its own return journey. Schedule other debts only
	// when both participants can take a short break on their home circuit.
	lr := lender.aiActor.resident
	c := r.circuit
	if r.credit.Purpose == residentFreightCreditPurpose || now.Before(r.nextRepaymentMeeting) ||
		now.Before(lr.nextRepaymentMeeting) || lr.repaymentMeeting != nil || c.villageFloor != lr.circuit.villageFloor ||
		maxGold(lender.char.Trans)-lender.char.Gold < r.credit.Principal ||
		!w.residentCanMeetForRepayment(e) || !w.residentCanMeetForRepayment(lender) {
		return false
	}
	for _, participant := range []*entity{e, lender} {
		home := w.elderPos(participant)
		if home.Floor != c.homeFloor && home.Floor != c.villageFloor ||
			noWarpFloors[participant.floor] || w.hasItemWhere(participant, func(def *data.ItemDef) bool {
			return def.DropAtLogout || def.Type == data.ItemWares
		}) {
			return false
		}
	}
	meeting := &residentRepaymentMeeting{lender: lender.aiActor, borrower: e.aiActor, principal: r.credit.Principal, until: now.Add(3 * time.Minute)}
	r.repaymentMeeting, lr.repaymentMeeting = meeting, meeting
	r.nextRepaymentMeeting, lr.nextRepaymentMeeting = now.Add(15*time.Minute), now.Add(30*time.Minute)
	w.residentTell(e, lender, fmt.Sprintf("我凑够 %d 石币了，村长家见，我把本金还你。", meeting.principal))
	w.residentTell(lender, e, "好，我回记录点后过去。")
	return w.continueResidentRepayment(e, meeting)
}

func (w *World) continueResidentRepayment(e *entity, meeting *residentRepaymentMeeting) bool {
	lender, borrower := meeting.lender.entity, meeting.borrower.entity
	if !w.now().Before(meeting.until) || lender == nil || borrower == nil ||
		meeting.borrower.resident.repaymentMeeting != meeting || meeting.lender.resident.repaymentMeeting != meeting ||
		meeting.borrower.resident.credit.Lender != meeting.lender.key ||
		meeting.borrower.resident.credit.Principal != meeting.principal ||
		!w.residentCanRepay(borrower) || !w.residentCanMeetForRepayment(lender) || !w.residentCanMeetForRepayment(borrower) {
		meeting.clear()
		return false
	}
	c, r := e.aiActor.resident.circuit, e.aiActor.resident
	if lender.floor == c.homeFloor && borrower.floor == c.homeFloor && chebyshev(lender, borrower) <= 2 {
		ok := w.exchangeResidentCredit(lender, borrower, 0, false)
		meeting.clear()
		return ok
	}
	e.aiActor.goal = "去村长家碰面还款"
	switch e.floor {
	case c.homeFloor:
		goal := c.home
		goal.radius = 1
		if goal.reached(e.x, e.y) {
			e.aiActor.nextStep = w.now().Add(2 * time.Second)
		} else {
			w.walkAIResident(e, goal)
		}
	case c.villageFloor:
		w.walkAIResident(e, c.returnHome[r.doorOffset])
	default:
		if noWarpFloors[e.floor] || !w.returnHome(e) {
			meeting.clear()
			return false
		}
		r.trainingRoute, r.path = nil, nil
		w.recordResidentTravel(e, "赴约还款，使用原生记录点回村")
	}
	return true
}
