package world

import (
	"slices"
	"strings"
	"time"

	"sa/server/internal/data"
)

const residentBagWaitTimeout = "等待 waititem 超时"

// residentBagProof is an isolated observation, not a fare authorization or
// a ledger entry. The experiment has no live provider and cannot be enabled
// by configuration, script, ordinary dispatch, or checkpoint restoration.
type residentBagProof struct {
	known, paid bool
	until       time.Time
	revision    uint64
	ticket      *Item // original instance supplied by the same-process observer; nil for proven free
	claimed     bool  // one arm per observation, including a failed handoff
}

type residentBagRecovery struct {
	parent       *scriptCheckpoint // a private, in-memory binding; never a save slot
	frame        residentScriptFrame
	stack        []residentScriptFrame
	deadline     time.Time
	actor        *entity
	life         int64
	trans        int
	pets         petBag
	work, goal   string
	selection    [3]string
	intentUntil  time.Time
	ledger       *residentWorkLedger
	proof        *residentBagProof
	original     residentBagProof
	ticketAtArm  Item // zero when the original was missing or ambiguous at arm
	from, to     int
	parked, used bool
	merged       bool   // native bag write; independent of whether the script resumed
	result       string // original-step outcome, never proof of a bag write

	ticketWitnessLost bool // sticky for this binding; does not alter the observation
}

// Only the isolated World fixture opts in. Arm one exact read-only line on
// an already running resident, with one named pair of ordinary bag slots.
func (w *World) armResidentBagRecovery(e *entity, proof *residentBagProof, from, to int) *residentBagRecovery {
	r := e.aiActor.resident
	run := r.script
	if proof == nil || proof.claimed || run == nil || run.bagRecovery != nil || !residentWaitOneBagSlot(run) ||
		from < data.EquipSlots || from >= data.ItemSlots || to < data.EquipSlots || to >= data.ItemSlots || from == to ||
		e.pets == nil || r.scriptCheckpoint != nil || run.activityID != "" || run.travelQuest != "" {
		return nil
	}
	parent := w.residentScriptCheckpoint(e, run, false)
	work := w.residentCurrentWork(e).Key
	if parent == nil || work == "" {
		return nil
	}
	proof.claimed = true
	g := &residentBagRecovery{parent: parent, frame: run.residentScriptFrame, stack: slices.Clone(run.stack),
		deadline: run.expires, actor: e, life: e.char.ID, trans: e.char.Trans, pets: *e.pets,
		work: work, goal: r.intent.Goal, selection: residentBagSelection(r.intent), intentUntil: r.intent.Until, ledger: r.workLedger,
		proof: proof, original: *proof, from: from, to: to}
	if proof.known && proof.paid && residentBagHasOriginalTicket(e.inv, proof.ticket) {
		g.ticketAtArm = *proof.ticket
	}
	run.bagRecovery = g
	return g
}

// A template ID can establish ambiguity, never identity. Require exactly one
// matching instance, even if an extra copy is in an unexpected slot, and
// require the original itself to be in the ordinary bag (not a fixed slot).
func residentBagHasOriginalTicket(inv *inventory, ticket *Item) bool {
	if inv == nil || ticket == nil || ticket.ID <= 0 || ticket.count() != 1 {
		return false
	}
	found := false
	for slot, it := range inv {
		if it == nil || it.ID != ticket.ID {
			continue
		}
		if found || it != ticket || slot < data.EquipSlots {
			return false
		}
		found = true
	}
	return found
}

// Observe only a successful native merge involving the exact bound object.
func (e *entity) noteResidentBagPileMerge(src, dst *Item) {
	e.invalidateResidentBagTicket(src, dst)
}

// A committed drop of the whole object or a committed pile merge breaks the
// bound ticket's provenance. Matching the old value later cannot restore it.
// The binding can already be live before the script parks.
func (e *entity) invalidateResidentBagTicket(items ...*Item) {
	if e.aiActor == nil || e.aiActor.resident == nil || e.aiActor.resident.script == nil {
		return
	}
	g := e.aiActor.resident.script.bagRecovery
	if g == nil || g.actor != e || g.used || g.ticketAtArm.ID <= 0 {
		return
	}
	for _, it := range items {
		if it == g.original.ticket {
			g.ticketWitnessLost = true
			return
		}
	}
}

func (g *residentBagRecovery) paymentKnown(inv *inventory) bool {
	if !g.original.known || *g.proof != g.original {
		return false
	}
	ticket := g.original.ticket
	if !g.original.paid {
		return ticket == nil // explicit free evidence, not inferred from a missing ticket
	}
	return !g.ticketWitnessLost && g.ticketAtArm.ID > 0 && residentBagHasOriginalTicket(inv, ticket) && *ticket == g.ticketAtArm
}

func residentBagSelection(r residentIntent) [3]string {
	bid := residentSelectedBid(r)
	return [3]string{bid.Goal, bid.Script, bid.Quest}
}

func residentWaitOneBagSlot(run *residentScriptRun) bool {
	return run.script != nil && run.pc >= 0 && run.pc < len(run.script.Code) &&
		slices.Equal(run.script.Code[run.pc], []string{"waititem", "空位", "1", "1"})
}

func (w *World) parkResidentBagRecovery(e *entity, run *residentScriptRun, reason string) bool {
	g := run.bagRecovery
	if g == nil || g.used || g.parked || run.retries != residentScriptRetries ||
		reason != residentBagWaitTimeout || run.residentScriptFrame != g.frame || !residentWaitOneBagSlot(run) || w.freeBagSlots(e) != 0 {
		return false
	}
	// Keep the original trial and its live stack as the sole executor. No
	// helper script, ordinary pause/resume, new trial, save or spend occurs.
	g.parked = true
	return true
}

func (g *residentBagRecovery) problem(w *World, e *entity, run *residentScriptRun) string {
	r, now := e.aiActor.resident, w.now()
	switch {
	case !g.paymentKnown(e.inv) || run.flight != nil || run.shinkuFlight != nil ||
		r.intent.heroDeparture != nil || r.intent.heroReload != nil || r.intent.genou != nil || r.intent.genouReload != nil:
		return "unresolved_payment"
	case !now.Before(g.deadline) || !now.Before(g.original.until) ||
		(!g.intentUntil.IsZero() && !now.Before(g.intentUntil)) || !run.expires.Equal(g.deadline):
		return "expired"
	case g.actor != e || w.players[e.id] != e || r.script != run || e.char.ID != g.life || e.char.Trans != g.trans ||
		r.scriptCheckpoint != nil || e.inv == nil || e.pets == nil || e.pets.Pets != g.pets.Pets ||
		e.pets.Battle != g.pets.Battle || e.pets.Ride != g.pets.Ride || e.window != nil || e.follow != nil || e.bus != nil ||
		e.floor != g.parent.Floor || e.x != g.parent.X || e.y != g.parent.Y || g.parent.questChanged(e) ||
		r.workLedger != g.ledger || w.residentCurrentWork(e).Key != g.work || r.intent.Goal != g.goal ||
		residentBagSelection(r.intent) != g.selection ||
		!r.intent.Until.Equal(g.intentUntil) || run.entryID != g.parent.Program || !residentScriptCheckpointable(run) || run.help != nil ||
		run.residentScriptFrame != g.frame || !slices.Equal(run.stack, g.stack) || !residentWaitOneBagSlot(run):
		return "changed_parent"
	}
	for _, frame := range append(slices.Clip(g.stack), g.frame) {
		if w.aiActors.scripts[frame.script.ID] != frame.script {
			return "changed_parent"
		}
	}
	if why, wait := w.residentCheckpointProblem(e, g.parent); why != "" || wait {
		return "changed_parent"
	}
	return ""
}

// Merge one complete pair or do nothing. No split, swap, sale, discard or
// partial move; the native primitive is only used after checking the inputs.
// A native write still needs to be published if a postcondition fails.
func (g *residentBagRecovery) mergeOne(w *World, e *entity) (wrote, freed bool) {
	inv := e.inv
	src, dst := inv[g.from], inv[g.to]
	if src == nil || dst == nil || src == dst || src.ID != dst.ID ||
		*src != (Item{ID: src.ID, Pile: src.Pile}) || *dst != (Item{ID: dst.ID, Pile: dst.Pile}) {
		return false, false
	}
	def, limit := w.itemDef(src), w.inventoryPileLimit(e)
	// Use the existing ledger-on egg ingredient classification. This narrow
	// active-script recovery must preserve those materials in separate slots.
	if def == nil || eggIngredientID(src.ID) && w.residentLedgerMode() == residentLedgerOn ||
		!def.CanPile || def.DropAtLogout || def.VanishDrop || def.UseFunc != "" || def.UseAction != nil ||
		(def.Type != data.ItemDish && def.Type != data.ItemOther) || strings.HasPrefix(def.Name, "*") || w.residentProtectedItem(def) ||
		src.count() >= limit || dst.count() > limit-src.count() {
		return false, false
	}
	total := src.count() + dst.count()
	wrote = e.mergeBagPile(g.from, g.to, limit)
	return wrote, wrote && inv[g.from] == nil && inv[g.to] == dst && dst.count() == total
}

// Only the parked phase can dispatch the remedy. Even on success this tick
// stops just after the original read-only instruction, before any next op.
func (w *World) stepResidentBagRecovery(e *entity, run *residentScriptRun) bool {
	g := run.bagRecovery
	if g == nil || !g.parked || g.used {
		return false
	}
	g.parked, g.used = false, true
	stop := func(reason string) bool {
		g.result = reason
		note := ""
		if g.merged {
			note = " · 已合堆"
		}
		w.finishResidentScriptWithNote(e, "一次补救未能接回原步 · "+reason, false, note)
		return false
	}
	if why := g.problem(w, e, run); why != "" {
		return stop(why)
	}
	switch w.freeBagSlots(e) {
	case 0:
		var freed bool
		g.merged, freed = g.mergeOne(w, e)
		if g.merged {
			// Publish the actual bag before any stop or return. This is not
			// syncItems: it must not introduce a save or touch the pause slot.
			w.publishItems(e, false)
		}
		if !freed || w.freeBagSlots(e) != 1 {
			return stop("no_actual_space")
		}
	case 1:
		// Something else freed precisely the one slot the original
		// waititem asks for. Recheck and let the original instruction read it.
	default:
		return stop("no_actual_space")
	}
	if why := g.problem(w, e, run); why != "" {
		return stop(why)
	}
	// Exactly the already-validated waititem, not the rest of the script.
	line := run.script.Code[run.pc]
	if w.executeResidentScriptLine(e, run, line[0], line[1:]) || run.pc != g.frame.pc+1 {
		return stop("original_step_not_crossed")
	}
	run.retry, run.blockedAt = time.Time{}, time.Time{}
	run.backtrack, run.retryReason = false, ""
	g.result = "crossed_original_step"
	return true
}
