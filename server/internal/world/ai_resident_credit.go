package world

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	clinicLoan                   = 60
	relayLoan                    = 240
	residentFreightCreditPurpose = "货运周转"
)

type residentCredit struct {
	Lender       string
	Principal    int
	Relay        bool
	Refilled     bool
	Used         bool      `json:",omitempty"`
	Purpose      string    `json:",omitempty"`
	Due          time.Time `json:",omitzero"`
	FreightStake int       `json:",omitempty"`
}

func residentLoanRelay(p *aiActorProfile) bool {
	return strings.HasSuffix(p.key, ":light") || strings.HasSuffix(p.key, ":reed")
}

func (w *World) strandedResident(e *entity) bool {
	hp, _ := w.maxHPMP(e)
	if e.char.Level < 15 || e.char.HP <= 0 || decisionHP(e.char.HP, hp) >= residentForageMinHP || w.residentRecoverySlot(e, true, false) >= 0 {
		return false
	}
	cost, found := w.residentHPTreatmentCost(e)
	return found && e.char.Gold < cost
}

func (w *World) residentHPTreatmentCost(e *entity) (int, bool) {
	for _, n := range w.floors[e.aiActor.resident.circuit.clinicFloor] {
		if n.npc != nil && n.npc.Function == "WindowHealer" {
			return healerCost(e, n, true, false), true
		}
	}
	return 0, false
}

// Credit and return trips share the freight road, but a profitable load
// alone does not authorize pickup. Check the same offer that the station
// will see after entry, including the actual direction of a return leg.
func (w *World) travelResidentCreditRoute(e *entity, source, target *residentFreightStop) bool {
	r := e.aiActor.resident
	if r.script != nil || r.scriptCheckpoint != nil || residentHasFreight(e) || r.freightAccount.LongRoute {
		return false
	}
	switch e.floor {
	case source.circuit.villageFloor:
		if door, ok := w.freightEntrance(source); ok && w.waypointExit(e, door, source.in) {
			inside := *e
			inside.floor, inside.x, inside.y = door.ToFloor, door.ToX, door.ToY
			from, to, _ := w.residentWorkOffer(&inside, r.intent.Goal == "freight")
			if from == source && to == target {
				e.aiActor.goal = "送货"
				return w.residentFreightBetween(e, source, target, -1, true)
			}
		}
		e.aiActor.goal = "沿货运公路步行前往邻村"
		w.walkAIResident(e, source.circuit.leaveVillage[0])
	case fishingOutskirts:
		e.aiActor.goal = "沿货运公路步行前往邻村"
		w.walkResidentFreightRoad(e, target)
	default:
		return false
	}
	return true
}

func (w *World) residentCreditStep(e *entity) bool {
	p, r := e.aiActor, e.aiActor.resident
	if residentCargoSlot(e, &fishingFreight) >= 0 || residentCargoSlot(e, &samugirFreight) >= 0 {
		return false
	}
	if w.stepResidentTreatmentSale(e) {
		return true
	}
	credit := r.credit
	circuit := r.circuit
	if w.residentLocalClinicLoan(e) {
		return true
	}
	if credit.Principal == 0 && w.offerResidentCraftCredit(e) {
		return true
	}
	if w.offerResidentFreightCredit(e) {
		return true
	}
	stranded := w.strandedResident(e)
	var sponsor, borrower, unfunded, refill *entity
	fishingStranded := false
	for _, profile := range w.aiActors.profiles {
		o := profile.entity
		if o == nil || profile.resident == nil {
			continue
		}
		terms := profile.resident.credit
		if terms.Principal == 0 && o.char.Gold >= 2000 && (sponsor == nil || o.char.Gold > sponsor.char.Gold) {
			if hp, _ := w.maxHPMP(o); o.char.HP < 0 || o.char.HP*4 >= hp*3 {
				sponsor = o
			}
		}
		if o == e {
			continue
		}
		if terms.Principal == 0 && !profile.resident.fundingTreatment &&
			(!residentLoanRelay(profile) || terms.Relay) && w.strandedResident(o) {
			fishingStranded = fishingStranded || profile.resident.circuit.villageFloor == fishingVillage
			if profile.resident.circuit.villageFloor == circuit.villageFloor && (borrower == nil || (o.floor == circuit.clinicFloor && borrower.floor != circuit.clinicFloor)) {
				borrower = o
			}
		}
		if residentLoanRelay(profile) && !terms.Relay && terms.Principal == 0 && (unfunded == nil || o.floor == fishingCircuit.clinicFloor) {
			unfunded = o
		}
		if terms.Relay && !terms.Refilled && (terms.Principal == 0 || terms.Lender == p.key) &&
			o.floor == fishingCircuit.clinicFloor && o.char.Gold < clinicLoan+w.residentCashReserve(o) {
			refill = o
		}
	}
	if sponsor == e && unfunded == nil && fishingStranded {
		unfunded = refill
	}
	if sponsor == e && unfunded != nil && fishingStranded {
		if e.floor == fishingCircuit.clinicFloor {
			return w.meetResidentBorrower(e, unfunded, relayLoan, true, &fishingCircuit)
		}
		if e.floor == fishingVillage {
			w.walkAIResident(e, w.fishingResidentCircuit().enterClinic[0])
			return true
		}
		if e.floor == fishingElderHouse {
			w.walkAIResident(e, fishingCircuit.leaveHome[0])
			return true
		}
		if e.floor == samugirCircuit.homeFloor {
			w.walkAIResident(e, samugirCircuit.leaveHome[0])
			return true
		}
		if e.floor == samugirCircuit.clinicFloor {
			w.walkAIResident(e, samugirCircuit.leaveClinic[0])
			return true
		}
		if residentDungeonAt(e.floor) != nil {
			r.returning = true
			return false
		}
		return w.travelResidentCreditRoute(e, &samugirFreight, &fishingFreight)
	}
	if circuit.villageFloor == samugirCircuit.villageFloor {
		if e.floor == fishingCircuit.clinicFloor {
			w.walkAIResident(e, w.fishingResidentCircuit().leaveClinic[0])
			return true
		}
		if !r.returning && e.floor == fishingVillage {
			return w.travelResidentCreditRoute(e, &fishingFreight, &samugirFreight)
		}
	} else if !r.returning && e.floor == samugirCircuit.villageFloor && credit.Principal > 0 {
		return w.travelResidentCreditRoute(e, &samugirFreight, &fishingFreight)
	}
	if e.floor == circuit.clinicFloor && e.char.HP > 0 {
		hp, _ := w.maxHPMP(e)
		cost, found := w.residentHPTreatmentCost(e)
		if e.char.HP*2 < hp && found && e.char.Gold >= cost {
			if circuit.nurse.reached(e.x, e.y) {
				w.residentClinic(e)
			} else {
				w.walkAIResident(e, circuit.nurse)
			}
			return true
		}
	}
	if credit.Relay && !credit.Refilled && sponsor != nil && borrower != nil && e.char.Gold < clinicLoan+w.residentCashReserve(e) && e.floor == circuit.clinicFloor {
		return true
	}
	if (credit.Relay || sponsor == e) && e.char.Gold >= clinicLoan+w.residentCashReserve(e) && borrower != nil {
		if e.floor == circuit.clinicFloor {
			return w.meetResidentBorrower(e, borrower, clinicLoan, false, circuit)
		}
		if e.floor == circuit.villageFloor {
			w.walkAIResident(e, circuit.enterClinic[0])
			return true
		}
		if e.floor == circuit.homeFloor {
			w.walkAIResident(e, circuit.leaveHome[r.doorOffset])
			return true
		}
		if e.floor == fishingOutskirts {
			door := circuit.returnVillage[r.doorOffset]
			if max(abs(e.x-door.x), abs(e.y-door.y)) <= 24 {
				w.walkAIResident(e, door)
				return true
			}
		}
	}
	waitingRelay := residentLoanRelay(p) && !credit.Relay && fishingStranded
	if sponsor == nil || (!stranded && !waitingRelay) || credit.Principal > 0 {
		return false
	}
	// Meet the rescuers at the local clinic. Healers still charge the original rates.
	switch e.floor {
	case circuit.clinicFloor:
		w.residentClinic(e)
		return true
	case circuit.villageFloor:
		w.walkAIResident(e, circuit.enterClinic[r.doorOffset])
		return true
	case circuit.homeFloor:
		w.walkAIResident(e, circuit.leaveHome[r.doorOffset])
		return true
	case fishingOutskirts:
		r.returning = true
	}
	return false
}

func (w *World) residentLocalClinicLoan(lender *entity) bool {
	r, now := lender.aiActor.resident, w.now()
	if !w.aiActors.adaptiveTraining || r.returning || now.Before(r.nextClinicLoan) ||
		(lender.floor != r.circuit.villageFloor && lender.floor != r.circuit.clinicFloor) ||
		w.residentDiscretionaryGold(lender) < 10*clinicLoan {
		return false
	}
	r.nextClinicLoan = now.Add(8 * time.Second)
	var borrower *entity
	for _, other := range w.floors[lender.floor] {
		if other == lender || other.aiActor == nil || other.aiActor.resident == nil || other.busy() ||
			other.aiActor.owner != nil || other.aiActor.resident.credit.Principal > 0 || other.aiActor.resident.fundingTreatment ||
			chebyshev(lender, other) > 2 || !w.strandedResident(other) {
			continue
		}
		if borrower == nil || other.char.HP < borrower.char.HP || other.char.HP == borrower.char.HP && other.id < borrower.id {
			borrower = other
		}
	}
	if borrower == nil {
		return false
	}
	cost, _ := w.residentHPTreatmentCost(borrower)
	shortfall := cost - borrower.char.Gold
	if !w.settleResidentCredit(lender, borrower, shortfall, false, "治疗耐久", 0) {
		return false
	}
	borrower.aiActor.resident.returning, borrower.aiActor.resident.clinicVisited = true, false
	r.nextClinicLoan = now.Add(5 * time.Minute)
	return true
}

func (w *World) meetResidentBorrower(lender, borrower *entity, amount int, relay bool, circuit *aiResidentCircuit) bool {
	if borrower.floor == lender.floor && !borrower.busy() {
		if chebyshev(lender, borrower) <= 2 {
			return w.exchangeResidentCredit(lender, borrower, amount, relay)
		}
		w.walkAIResident(lender, aiWaypoint{x: borrower.x, y: borrower.y, radius: 1})
		return true
	}
	w.walkAIResident(lender, circuit.nurse)
	return true
}

func (w *World) exchangeResidentCredit(lender, borrower *entity, amount int, relay bool) bool {
	return w.settleResidentCredit(lender, borrower, amount, relay, "", 0)
}

func (w *World) offerResidentCraftCredit(borrower *entity) bool {
	r, now := borrower.aiActor.resident, w.now()
	if (borrower.floor != r.circuit.petShopFloor && borrower.floor != r.circuit.villageFloor) ||
		r.intent.Goal != "craft" || now.Before(r.nextCraftCredit) {
		return false
	}
	r.nextCraftCredit = now.Add(time.Minute)
	trainer, _, price := w.residentCraftLesson(borrower, r.circuit.petShopFloor)
	shortfall := price + 300 - borrower.char.Gold
	if trainer == nil || shortfall <= 0 || shortfall > price/2 || borrower.char.Level < 15 {
		return false
	}
	var choice *entity
	for _, peer := range w.floors[borrower.floor] {
		if peer == borrower || peer.aiActor == nil || peer.aiActor.resident == nil || peer.busy() ||
			peer.hidden() || chebyshev(peer, borrower) > 2 || w.residentDiscretionaryGold(peer) < 3*shortfall {
			continue
		}
		lender := peer.aiActor.resident
		if lender.credit.Principal == 0 && (lender.disposition.Style == "经商" || lender.familiarity(borrower.aiActor.key) >= 2) &&
			(choice == nil || peer.id < choice.id) {
			choice = peer
		}
	}
	return choice != nil && w.settleResidentCredit(choice, borrower, shortfall, false, "学习加工", 0)
}

func (w *World) offerResidentFreightCredit(borrower *entity) bool {
	r, now := borrower.aiActor.resident, w.now()
	if r.livelihood != nil && r.livelihood.Reincarnate != nil {
		return false
	}
	if borrower.char.Level < 20 || now.Before(r.nextFreightCredit) || r.script != nil ||
		r.credit.Relay || r.credit.Purpose != "" && r.credit.Purpose != "治疗耐久" {
		return false
	}
	r.nextFreightCredit = now.Add(20 * time.Second)
	source, target, backhaul := w.residentWorkRoute(borrower, false)
	if source == nil || backhaul {
		return false
	}
	clerk := w.freightClerk(source)
	if _, count := w.residentFreightOffer(borrower, clerk, target); count > 0 {
		return false
	}
	_, good, margin := w.residentFreightQuote(clerk, target)
	units := min(3, w.freeBagSlots(borrower))
	if margin <= 0 || units == 0 {
		return false
	}
	stake := units * good.price
	amount := max(0, w.residentCashReserve(borrower)-borrower.char.Gold) + stake
	if amount > 2*clinicLoan || units*margin < amount+r.credit.Principal {
		return false
	}
	var lender *entity
	for _, peer := range w.floors[borrower.floor] {
		if peer == borrower || peer.aiActor == nil || peer.aiActor.resident == nil ||
			peer.aiActor.owner != nil || peer.party != nil || peer.busy() || peer.hidden() ||
			w.residentDiscretionaryGold(peer) < 3*amount || chebyshev(peer, borrower) > 2 {
			continue
		}
		p := peer.aiActor
		// An outstanding receivable also blocks the lender's next career.
		if life := p.resident.livelihood; life != nil && life.Reincarnate != nil {
			continue
		}
		if r.credit.Principal > 0 && r.credit.Lender != p.key ||
			r.credit.Principal == 0 && p.resident.disposition.Style != "经商" && p.resident.familiarity(borrower.aiActor.key) < 2 {
			continue
		}
		if lender == nil || peer.id < lender.id {
			lender = peer
		}
	}
	return lender != nil && w.settleResidentCredit(lender, borrower, amount, false, residentFreightCreditPurpose, stake)
}

func (w *World) repayResidentFreightCredit(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	debt := r.credit
	if debt.Purpose != residentFreightCreditPurpose || !debt.Used ||
		e.char.Gold < w.residentCashReserve(e)+debt.Principal || e.party != nil || residentHasFreight(e) {
		return false
	}
	var lender *entity
	for _, profile := range w.aiActors.profiles {
		if profile.key == debt.Lender {
			lender = profile.entity
			break
		}
	}
	if lender != nil && !lender.busy() && lender.floor == e.floor && chebyshev(e, lender) <= ViewRadius {
		if chebyshev(e, lender) <= 2 {
			return w.exchangeResidentCredit(lender, e, 0, false)
		}
		goal := aiWaypoint{x: lender.x, y: lender.y, radius: 1}
		if len(w.searchAIResidentPath(e, e.x, e.y, goal, ViewRadius+4)) != 0 {
			e.aiActor.goal = "交货后去还款"
			w.walkAIResident(e, goal)
			return true
		}
	}
	c, side := r.circuit, r.doorOffset
	door := c.returnVillage[side]
	atGate := e.floor == fishingOutskirts && max(abs(e.x-door.x), abs(e.y-door.y)) <= 18
	if lender != nil {
		switch {
		case e.floor == c.homeFloor:
			if lender.floor == c.villageFloor || lender.floor == fishingOutskirts &&
				max(abs(lender.x-door.x), abs(lender.y-door.y)) <= 18 {
				e.aiActor.goal = "交货后去还款"
				w.walkAIResident(e, c.leaveHome[side])
				return true
			}
		case e.floor == c.villageFloor:
			if lender.floor == fishingOutskirts && max(abs(lender.x-door.x), abs(lender.y-door.y)) <= 18 {
				e.aiActor.goal = "交货后去还款"
				w.walkAIResident(e, c.leaveVillage[side])
				return true
			}
		case atGate:
			if lender.floor == c.villageFloor {
				e.aiActor.goal = "交货后去还款"
				w.walkAIResident(e, door)
				return true
			}
			return false
		}
	}
	home := w.elderPos(e)
	if atGate || e.floor == c.homeFloor || e.floor == c.villageFloor || e.floor == home.Floor ||
		(home.Floor != c.homeFloor && home.Floor != c.villageFloor) || now.Before(r.nextTravel) {
		return false
	}
	r.nextTravel = now.Add(30 * time.Second)
	if !w.returnHome(e) {
		return false
	}
	r.path, r.deliveryStep = nil, 0
	e.aiActor.goal = "交货后去还款"
	w.recordResidentTravel(e, "货已交清，使用记录点回村还款")
	w.saveAIActor(e)
	return true
}

func (w *World) settleResidentCredit(lender, borrower *entity, amount int, relay bool, purpose string, freightStake int) bool {
	lp, bp := lender.aiActor, borrower.aiActor
	if lp == bp || lp.resident == nil || bp.resident == nil || lender.floor != borrower.floor ||
		chebyshev(lender, borrower) > 2 || lender.busy() || borrower.busy() {
		return false
	}
	terms := bp.resident.credit
	used := terms.Used
	if amount > 0 {
		refill := relay && terms.Relay && !terms.Refilled && (terms.Principal == 0 || terms.Lender == lp.key)
		freight := purpose == residentFreightCreditPurpose && freightStake > 0
		extend := freight && !terms.Relay && terms.Lender == lp.key &&
			(terms.Purpose == "" || terms.Purpose == "治疗耐久")
		budget := w.residentDiscretionaryGold(lender)
		if lp.resident.credit.Relay {
			// Relays were funded specifically to pass on clinic loans.
			budget = lender.char.Gold - w.residentCashReserve(lender)
		}
		if (terms.Principal != 0 && !refill && !extend) || amount > budget || borrower.char.Gold+amount > maxGold(borrower.char.Trans) {
			return false
		}
		terms = residentCredit{Lender: lp.key, Principal: terms.Principal + amount, Relay: terms.Relay || relay, Refilled: terms.Refilled || refill, Used: used,
			Purpose: purpose, Due: w.now().UTC().Add(2 * time.Hour)}
		if freight {
			terms.FreightStake, terms.Used = freightStake, false
		}
	} else {
		if terms.Lender != lp.key || terms.Principal <= 0 || borrower.char.Gold < terms.Principal ||
			lender.char.Gold+terms.Principal > maxGold(lender.char.Trans) {
			return false
		}
		amount, terms = -terms.Principal, residentCredit{Relay: terms.Relay, Refilled: terms.Refilled}
	}
	lc, bc := lender.char, borrower.char
	lc.Gold, bc.Gold = lc.Gold-amount, bc.Gold+amount
	lc.Floor, lc.X, lc.Y, lc.Dir = lender.floor, lender.x, lender.y, lender.dir
	bc.Floor, bc.X, bc.Y, bc.Dir = borrower.floor, borrower.x, borrower.y, borrower.dir
	lc.Items, lc.Pets = residentSavedInventory(lender).String(), lender.pets.String()
	bc.Items, bc.Pets = residentSavedInventory(borrower).String(), borrower.pets.String()
	lenderSave, borrowerSave := w.aiActorSnapshot(lender, lc), w.aiActorSnapshot(borrower, bc)
	borrowerSave.Credit = terms
	if amount > 0 && lenderSave.Credit.Principal > 0 && lenderSave.Credit.Relay && !relay {
		lenderSave.Credit.Used = true
	}
	kind, text := "借贷", fmt.Sprintf("无息借款%d石币", amount)
	lenderPoints, borrowerPoints := 0, 0
	if relay {
		text += "，供发放诊费周转"
	}
	if amount > 0 && purpose != "" {
		text += "，用途：" + purpose
	}
	if amount < 0 {
		kind, text = "还款", fmt.Sprintf("归还本金%d石币", -amount)
		if used {
			receipt := fmt.Sprintf("还款:%d:%d:%d", lender.id, borrower.id, w.now().Unix()/3600)
			lenderPoints = lenderSave.settleContribution("经济", receipt, 4, w.now())
			if due := bp.resident.credit.Due; due.IsZero() || !w.now().After(due) {
				borrowerPoints = borrowerSave.settleContribution("经济", receipt, 2, w.now())
			}
			lenderSave.TradeMerit.Points += lenderPoints
			borrowerSave.TradeMerit.Points += borrowerPoints
			// v2 (#552): a loan repaid on time is +5 for each side.
			lenderSave.scoreSnapshot(w.now(), residentScoreEvent{Kind: scoreLoan, Points: 5, Peer: bp.key})
			if due := bp.resident.credit.Due; due.IsZero() || !w.now().After(due) {
				borrowerSave.scoreSnapshot(w.now(), residentScoreEvent{Kind: scoreLoan, Points: 5, Peer: lp.key})
			}
		}
	}
	if w.RecordAIHistory {
		lenderSave.History = appendAIMilestone(lenderSave.History, aiActorMilestone{At: w.now().Unix(), Kind: kind, Text: text, Peer: borrower.name, Points: lenderPoints, GoldDelta: -amount, GoldBalance: &lc.Gold})
		borrowerSave.History = appendAIMilestone(borrowerSave.History, aiActorMilestone{At: w.now().Unix(), Kind: kind, Text: text, Peer: lender.name, Points: borrowerPoints, GoldDelta: amount, GoldBalance: &bc.Gold})
	}
	lenderSave.settleBehaviorScore(w.now())
	borrowerSave.settleBehaviorScore(w.now())
	first, err := json.Marshal(lenderSave)
	if err != nil {
		return false
	}
	second, err := json.Marshal(borrowerSave)
	if err != nil {
		return false
	}
	done := make(chan error, 1)
	w.saves <- func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		done <- w.db.CommitResidentExchange(ctx, lp.key, string(first), bp.key, string(second))
	}
	if err := <-done; err != nil {
		w.log.Warn("保存居民借贷失败", "error", err)
		return false
	}
	lender.char, borrower.char = lc, bc
	lp.char, bp.char = lc, bc
	lp.history, bp.history = lenderSave.History, borrowerSave.History
	lp.resident.credit, bp.resident.credit = lenderSave.Credit, borrowerSave.Credit
	lp.resident.contributions, bp.resident.contributions = lenderSave.Contributions, borrowerSave.Contributions
	lp.resident.tradeMerit, bp.resident.tradeMerit = *lenderSave.TradeMerit, *borrowerSave.TradeMerit
	lp.resident.behaviorScore, bp.resident.behaviorScore = lenderSave.BehaviorScore, borrowerSave.BehaviorScore
	lp.resident.installScoreBook(lenderSave)
	bp.resident.installScoreBook(borrowerSave)
	w.sendStatus(lender)
	w.sendStatus(borrower)
	w.sysMsg(borrower, "经济："+lender.name+" · "+text, colorWhite)
	return true
}
