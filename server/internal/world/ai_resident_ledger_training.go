package world

import (
	"slices"
	"time"

	"sa/server/internal/data"
)

const (
	ledgerSellJunk = "action/training/sell-junk"
	ledgerRaisePet = "action/training/practice-pet"
)

// An offer carries destination evidence, not necessarily a recommendation.
// Replies precede revalidation. A dispatch can earn only its own milestone.
type ledgerForumTrainingStats struct {
	Sale     ledgerTrainingStages `json:"sale"`
	Practice ledgerTrainingStages `json:"practice"`
}

type ledgerTrainingStages struct {
	Offers     uint64 `json:"offers"`
	Replies    uint64 `json:"replies"`
	Dispatched uint64 `json:"dispatched"`
	Progressed uint64 `json:"progressed"` // quoted route started or original pet leveled
}

func (s *ledgerForumTrainingStats) stages(q *residentTrainingQuote) *ledgerTrainingStages {
	if q == nil || q.fact.Forum == "" {
		return nil
	}
	switch q.fact.Option {
	case ledgerSellJunk:
		return &s.Sale
	case ledgerRaisePet:
		return &s.Practice
	}
	return nil
}

// Only the public fact reaches the model. The executor retains the identity
// of the blocked episode, native destination and pet for reply validation.
type residentTrainingFact struct {
	Forum       string `json:"destinationForumEvidence,omitempty"`
	Option      string `json:"option,omitempty"`
	Route       string `json:"route,omitempty"`
	Free        int    `json:"freeBagSlots"`
	Recoverable int    `json:"recoverableSlots,omitempty"`
	PetTarget   int    `json:"petTargetLevel,omitempty"`
	Reason      string `json:"reason,omitempty"`
}
type residentTrainingQuote struct {
	forumPost  int
	fact       residentTrainingFact
	key, route string
	since, at  time.Time
	pet        *Pet
	practice   residentAbuPractice
	shop       *entity
	items      [data.ItemSlots]*Item
	revenue    int
}
type residentTrainingReceipt struct {
	quote residentTrainingQuote
	until time.Time
	sold  bool
	task  *playerAssistTask
}

func (w *World) ledgerTrainingQuote(e *entity, l *residentWorkLedger, best residentBid, state residentDecisionState) *residentTrainingQuote {
	r := e.aiActor.resident
	if !w.residentLedgerPlannerEnabled() || !w.residentLedgerPlanReady(e, l) || !residentLedgerPlanSafe(best, state) ||
		state.Gold < state.Reserve+state.Debt || state.ReviewShortfall > 0 || e.party != nil || residentHasFreight(e) ||
		w.Rules.EncounterRate <= 0 || w.game.Battle == nil || r.abuPracticeTarget != 0 || r.supportAssembly != nil ||
		r.training.gateTransport.floor != 0 || r.training.abuTrial != nil || w.fixedResidentReadyForRebirth(e) {
		return nil
	}
	if prior := l.planner.training; prior != nil {
		if w.now().Before(prior.until) {
			return nil
		}
		l.planner.training = nil
	}
	var diagnostic *residentTrainingQuote
	for _, b := range l.Blocked {
		if b.Reason != residentBlockNoSpot && b.Reason != residentBlockPetWeak || !b.blocked(w.now()) || w.residentWorkGapClosed(e, &b) {
			continue
		}
		q := &residentTrainingQuote{key: b.Key, since: b.Since, at: b.At}
		f := &q.fact
		f.Free = w.freeBagSlots(e)
		if b.Reason == residentBlockNoSpot && e.floor == r.circuit.villageFloor {
			probe := w.residentDecisionProbe(e)
			if probe != e && r.canStartSupply(w.now()) && w.quoteTrainingSale(e, probe, q) {
				return q
			}
		}

		plan, reason := w.inspectResidentAbuPetPractice(e, false)
		if plan.target > 0 && !plan.forSeaLoyalty {
			q.practice, q.pet = plan, w.petAt(e, e.pets.Battle)
			f.Option, f.PetTarget = ledgerRaisePet, plan.target
			if plan.nextRoute != nil {
				f.Route = plan.nextRoute.Title
				w.trainingCrossChecks(e, q, plan.nextRoute)
			}
			return q
		}
		if reason != "" {
			f.Reason = reason
			diagnostic = q
		}
	}
	return diagnostic
}

func (w *World) applyLedgerTraining(e *entity, l *residentWorkLedger, offered *residentTrainingQuote, best residentBid, state residentDecisionState) bool {
	stats := &w.aiActors.workLedgerStats.Model
	fresh := w.ledgerTrainingQuote(e, l, best, state)
	if fresh == nil || *fresh != *offered || fresh.fact.Option == "" {
		stats.StaleAfterCallback.TrainingQuote++
		stats.Stale++
		return false
	}
	r := e.aiActor.resident
	description := "回店腾出练级所需空位"
	if fresh.fact.Option == ledgerSellJunk {
		if !w.startResidentBagRemedy(e, fresh.fact.Free+fresh.fact.Recoverable, "台账规划 · 腾出练级空位") {
			stats.DispatchFailed++
			return false
		}
	} else {
		w.commitResidentAbuPractice(e, fresh.practice)
		description = "按安全路线补练出战宠"
		if !fresh.practice.recovery && fresh.practice.nextRoute == nil {
			r.abuPracticeInvestment = true
		}
		r.training.gateLayover = false
		r.stall = residentStall{}
	}
	l.planner.training = &residentTrainingReceipt{quote: *fresh, task: e.assistTask, until: w.now().Add(residentLedgerResumeWindow)}
	stats.TrainingPreparations++
	if stages := stats.ForumTraining.stages(fresh); stages != nil {
		stages.Dispatched++
	}
	stats.recordDispatch("training")
	w.recordAIProfile(e.aiActor, "台账", "规划准备："+description)
	return true
}

// Preparation is not resolution. Credit at most one observed milestone,
// never a queued intention, an unrelated sale or another pet's level.
func (w *World) ledgerTrainingReceipt(e *entity, option string) *residentTrainingReceipt {
	l := e.aiActor.resident.workLedger
	if l == nil || l.planner.training == nil {
		return nil
	}
	x := l.planner.training
	if !w.residentLedgerPlannerEnabled() || l.fromPreviousLife(e) || !w.now().Before(x.until) {
		l.planner.training = nil
		return nil
	}
	if x.quote.fact.Option != option {
		return nil
	}
	return x
}

func (w *World) noteLedgerTrainingRoute(e *entity, id string) {
	x := w.ledgerTrainingReceipt(e, ledgerSellJunk)
	if x == nil {
		return
	}
	e.aiActor.resident.workLedger.planner.training = nil
	if x.sold && id == x.quote.route && w.freeBagSlots(e) > x.quote.fact.Free {
		stats := &w.aiActors.workLedgerStats.Model
		stats.TrainingRouteStarts++
		if stages := stats.ForumTraining.stages(&x.quote); stages != nil {
			stages.Progressed++
		}
		w.recordAIProfile(e.aiActor, "台账", "售杂物后开始练级路线："+x.quote.fact.Route)
	}
}
func (w *World) noteLedgerTrainingPet(e *entity, slot, area int) {
	x := w.ledgerTrainingReceipt(e, ledgerRaisePet)
	r := e.aiActor.resident
	if x == nil || x.quote.pet != w.petAt(e, slot) || x.quote.pet != r.abuPracticePet ||
		x.quote.practice.area != area || x.quote.practice.floor != e.floor || r.abuPracticeTarget != x.quote.practice.target {
		return
	}
	r.workLedger.planner.training = nil
	stats := &w.aiActors.workLedgerStats.Model
	stats.TrainingPetLevels++
	if stages := stats.ForumTraining.stages(&x.quote); stages != nil {
		stages.Progressed++
	}
	w.recordAIProfile(e.aiActor, "台账", "补练中原出战宠在目标遇敌区升级")
}

// Check the smallest sale that opens an actual route at the village exit.
// Simulate only the piles the shared supply script would sell, including
// their cumulative gold cap, without changing inventory or moving the actor.
func (w *World) quoteTrainingSale(e, probe *entity, q *residentTrainingQuote) bool {
	if _, ok := w.inspectResidentNativeTraining(probe, nil); ok {
		return false
	}
	var needs []int
	for _, d := range residentTrainingDestinations {
		if d.script == nil {
			continue
		}
		if need := w.residentTrainingDepartureSlots(probe, d); need > q.fact.Free {
			needs = append(needs, need)
		}
	}
	slices.Sort(needs)
	for _, need := range slices.Compact(needs) {
		remedy, ok := w.bagRemedy(e, need, w.residentRemedySource(e), nil)
		if !ok {
			break
		}
		bag, gold, ok := w.previewTrainingSale(e, remedy.npc, *probe.inv, remedy.sell)
		if !ok {
			return false
		}
		after := *probe
		after.inv, after.char.Gold = &bag, gold
		if d, ok := w.inspectResidentNativeTraining(&after, nil); ok {
			q.fact.Option, q.fact.Route, q.route = ledgerSellJunk, d.script.Title, d.script.ID
			q.fact.Recoverable = len(remedy.sell)
			w.trainingCrossChecks(e, q, d.script)
			q.shop, q.revenue = remedy.npc, after.char.Gold-e.char.Gold
			copy(q.items[:], remedy.sell)
			return true
		}
	}
	return false
}

// Project whole-pile checkout on a value copy, using the same instance quote
// as checkout. A declined bid is not a zero-price disposal.
func (w *World) previewTrainingSale(e, shop *entity, bag inventory, items []*Item) (inventory, int, bool) {
	gold, ceiling := e.char.Gold, maxGold(e.char.Trans)
	for _, item := range items {
		slot := slices.Index(bag[:], item)
		if item == nil || slot < data.EquipSlots {
			return inventory{}, 0, false
		}
		price, ok := w.instanceSalePrice(e, shop, item)
		if !ok || price < 0 || gold >= ceiling || price > (ceiling-1-gold)/item.count() {
			return inventory{}, 0, false
		}
		gold += price * item.count()
		bag[slot] = nil
	}
	return bag, gold, true
}

// A replacement commitment, even for the same pet in the same tick, no
// longer belongs to the previous model decision.
func (r *aiResident) clearLedgerPetPractice() {
	r.abuPracticeInvestment = false
	if l := r.workLedger; l != nil && l.planner.training != nil && l.planner.training.quote.fact.Option == ledgerRaisePet {
		l.planner.training = nil
	}
}
