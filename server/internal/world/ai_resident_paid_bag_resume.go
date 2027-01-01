package world

import (
	"fmt"
	"strings"
	"time"

	"sa/server/internal/activities"
)

// One in-process, one-use feather order on an existing interrupted step.
// Only checkout fills ticket; neither the receipt nor its bag wait authorizes
// a second purchase. Rebuilt inventories cannot prove object identity.
type residentPaidBagFlight struct {
	checkpoint *residentItemCheckpoint
	ledger     *residentWorkLedger
	life       residentExperienceLife
	key, name  string
	entry      int
	frame      residentScriptFrame
	revision   string
	cooldown   time.Time
	trial      time.Time
	origin     int
	shop       *entity
	counter    int
	itemID     int
	price      int
	strict     bool
	circuit    *aiResidentCircuit
	side       int
	ticket     *Item
	settled    bool
}

func (w *World) paidBagFlightOrder(e *entity, p *activities.Script, c *residentItemCheckpoint, line supplyLine) *residentPaidBagFlight {
	if c == nil || c.run == nil || p == nil || c.run.script != p || line.shop == nil || line.category != supplyItem || line.count != 1 || line.need != 1 || line.good.def == nil ||
		line.good.def.UseFunc != "ITEM_useWarp" || line.good.price <= 0 || !strings.HasPrefix(line.item.Name, "feather:") ||
		len(c.run.stack) != 0 || c.run.entryID != p.ID || w.contractItemCount(e, line.item) != 0 {
		return nil
	}
	r := e.aiActor.resident
	l, key := r.workLedger, "script:"+p.ID
	if l == nil || w.residentLedgerMode() != residentLedgerOn {
		return nil
	}
	now := w.now()
	b, x := l.block(key), l.find(residentTierShort, key)
	// Retained gap history is not an order for a fresh run. Pin the original
	// step only if it is live at dispatch; checkout still rechecks it.
	if b == nil || !b.blocked(now) || b.checkpoint != c || b.NeedCount != 1 || b.NeedItem != line.item || x == nil {
		return nil
	}
	if c.run.pc < 0 || c.run.pc >= len(p.Code) {
		return nil
	}
	code := p.Code[c.run.pc]
	if scriptArg(code, 0) != "useitem" || scriptArg(c.run.args(e, code[1:]), 0) != line.item.Name {
		return nil
	}
	f := &residentPaidBagFlight{checkpoint: c, ledger: l, life: residentExperienceLifeOf(e), key: key,
		name: line.item.Name, entry: x.ID, frame: c.run.residentScriptFrame, revision: residentSupplyRevision(p),
		cooldown: r.lastScriptUntil, trial: r.nextScriptTrial, origin: c.floor, shop: line.shop,
		counter: line.shop.floor, itemID: line.good.def.ID, price: line.good.price, strict: p.Requirements().FreeBag >= 3}
	if !f.current(w, e, now) {
		return nil
	}
	return f
}

func (f *residentPaidBagFlight) current(w *World, e *entity, now time.Time) bool {
	if f.settled || w.residentLedgerMode() != residentLedgerOn || !isResident(e) || e.aiActor.entity != e || e.aiActor.retiring ||
		residentExperienceLifeOf(e) != f.life || e.char.HP == 0 || e.inv == nil || e.party != nil {
		return false
	}
	r, c := e.aiActor.resident, f.checkpoint
	p := c.run.script
	if r.workLedger != f.ledger || f.ledger.fromPreviousLife(e) || c.floor != f.origin || !now.Before(c.run.expires) || c.run.residentScriptFrame != f.frame || len(c.run.stack) != 0 ||
		w.aiActors.scripts[p.ID] != p || p.Unavailable != "" || !r.canResumeScriptGap(f.key, now) || !r.lastScriptUntil.Equal(f.cooldown) || !r.nextScriptTrial.Equal(f.trial) {
		return false
	}
	x := f.ledger.find(residentTierShort, f.key)
	return x != nil && x.ID == f.entry && !residentWorkClosed(x.Status) && x.Status != residentWorkDrop &&
		residentSupplyRevision(p) == f.revision
}

// Check the quote at the physical counter; the original floor is checked
// independently by current, not by comparing it with the buyer's position.
func (f *residentPaidBagFlight) atCounter(e *entity, line *supplyLine) bool {
	return line.shop == f.shop && e.floor == f.counter && f.shop.floor == f.counter && !f.shop.hidden() &&
		residentCounter(f.shop).reached(e.x, e.y) && line.category == supplyItem && line.count == 1 && line.need == 1 &&
		line.item.Name == f.name && line.good.def != nil && line.good.def.ID == f.itemID && line.good.price == f.price
}

func (f *residentPaidBagFlight) checkout(w *World, e *entity, line *supplyLine) bool {
	if f.ticket != nil || !f.atCounter(e, line) || !f.current(w, e, w.now()) || f.price > w.residentDiscretionaryGold(e) ||
		w.contractItemCount(e, line.item) != 0 {
		return false
	}
	b := f.ledger.block(f.key)
	return b != nil && b.blocked(w.now()) && b.checkpoint == f.checkpoint && b.NeedCount == 1 && b.NeedItem.Name == f.name
}

func (f *residentPaidBagFlight) paid(w *World, e *entity, line *supplyLine, count, spent int, c *aiResidentCircuit, side int) {
	if f.ticket != nil || count != 1 || spent != f.price || !f.atCounter(e, line) || !f.current(w, e, w.now()) {
		return
	}
	_, it := w.residentScriptNamedItem(e, f.name)
	if it != nil && it.ID == f.itemID && w.contractItemCount(e, line.item) == 1 {
		f.ticket, f.circuit, f.side = it, c, side
		f.checkpoint.paidFlight = f
	}
}

func (f *residentPaidBagFlight) canResumeWithFeather(w *World, e *entity, now time.Time) bool {
	if f.ticket == nil || !f.current(w, e, now) {
		return false
	}
	_, it := w.residentScriptNamedItem(e, f.name)
	if !f.strict {
		// Legacy steps may use a matching feather from a rebuilt/replaced bag.
		// This grants no payment, model or guide evidence: those receipts still
		// verify the original unique item separately at useitem.
		return it != nil
	}
	return it == f.ticket && it.ID == f.itemID && w.contractItemCount(e, activities.ContractItem{Name: f.name}) == 1
}

func (f *residentPaidBagFlight) readyAtOrigin(w *World, e *entity, now time.Time) bool {
	return e.floor == f.origin && f.canResumeWithFeather(w, e, now)
}

func queuedPaidBagFlight(res *residentWorkResume) *residentPaidBagFlight {
	if res != nil && res.checkpoint != nil {
		if f := res.checkpoint.paidFlight; f != nil && f.entry == res.Entry && f.key == res.Key {
			return f
		}
	}
	return nil
}

// Return only through the circuit's existing pedestrian doors. The ticket
// remains in the bag, and neither this leg nor arrival is a script advance.
func (w *World) paidBagReturnDoor(e *entity, f *residentPaidBagFlight) (aiWaypoint, bool) {
	c, side := f.circuit, f.side
	if c == nil || side < 0 || side >= len(c.leaveVillage) {
		return aiWaypoint{}, false
	}
	if e.floor == c.villageFloor {
		var door aiWaypoint
		switch f.origin {
		case fishingOutskirts:
			door = c.leaveVillage[side]
		case c.homeFloor:
			door = c.returnHome[side]
		default:
			door, _ = supplyLeg(e, c, side, f.origin)
		}
		return door, door.exitFloor != 0 && door.exitFloor == f.origin
	}
	if !onCircuit(c, f.origin) && f.origin != fishingOutskirts {
		return aiWaypoint{}, false
	}
	door, why := supplyLeg(e, c, side, c.villageFloor)
	return door, why == "" && door.exitFloor == c.villageFloor
}

// A different floor is not a stale receipt while returning by legal doors.
// Interpreter entry is still restricted to the original floor.
func (f *residentPaidBagFlight) canHold(w *World, e *entity, now time.Time) bool {
	if !f.canResumeWithFeather(w, e, now) {
		return false
	}
	if e.floor == f.origin {
		return true
	}
	_, ok := w.paidBagReturnDoor(e, f)
	return ok
}

func (w *World) stepPaidBagReturn(e *entity, f *residentPaidBagFlight) bool {
	r := e.aiActor.resident
	if r.sharedAssist != nil || e.assistTask != nil || !f.canResumeWithFeather(w, e, w.now()) {
		return false
	}
	door, ok := w.paidBagReturnDoor(e, f)
	if ok {
		w.walkAIResident(e, door)
	}
	return ok
}

func (w *World) paidBagBlock(e *entity, p *activities.Script) *residentWorkBlock {
	l := e.aiActor.resident.workLedger
	if l != nil && w.residentLedgerMode() == residentLedgerOn {
		if b := l.block("script:" + p.ID); b != nil && b.paidBag != nil {
			return b
		}
	}
	return nil
}

func (w *World) paidBagReady(e *entity, p *activities.Script, b *residentWorkBlock) bool {
	return b != nil && !b.Released.IsZero() && b.paidBag.readyAtOrigin(w, e, w.now()) &&
		len(w.contractShortfalls(e, p.Requirements())) == 0
}

// Called only by the real selected skill, not ranking. The ordinary start
// check still rejects the shortage; allow this visit to *book* that failure,
// not to enter the interpreter or order anything else.
func (w *World) parkPaidBagFlight(e *entity, p *activities.Script, bid residentBid) bool {
	r := e.aiActor.resident
	selected := residentSelectedBid(r.intent)
	if p.Requirements().FreeBag <= 2 || bid.Goal != "script" || bid.Quest != "" || selected.Goal != bid.Goal || selected.Script != bid.Script || selected.Quest != "" ||
		r.sharedAssist != nil || e.assistTask != nil || w.residentGapScript(e) != p {
		return false
	}
	l, now := r.workLedger, w.now()
	res := l.Resume
	c := res.checkpoint
	if c == nil || c.paidFlight == nil || c.paidFlight.entry != res.Entry || c.paidFlight.key != res.Key {
		return false
	}
	gaps := w.contractShortfalls(e, p.Requirements())
	if len(gaps) != 1 || gaps[0].Kind != shortfallBag || !w.residentScriptReadyForPaidBagCheck(e, p, c) {
		return false
	}
	if !c.paidFlight.readyAtOrigin(w, e, now) {
		l.Resume = nil
		w.abandonPaidBagFlight(e, c.paidFlight, "补购物品或原步骤已变更", "")
		return true
	}
	if _, blocked := w.residentInterruptedPreparation(e, p); blocked == nil || blocked.Kind != shortfallBag {
		return false // A legal remedy exists: this is not the no-space case.
	}
	// The normal block would settle the queue as failed. Move only this
	// exact resume's receipt out of the queue; keep the existing clocks.
	l.Resume = nil
	if b := w.blockResidentWork(e, res.Key, residentBlockItem, gaps[0].Detail, residentWorkNeed{}); b != nil {
		b.paidBag = c.paidFlight
		w.recordAIProfile(e.aiActor, "台账", "补购已实付，缺格暂存原步骤 · "+res.Title)
	} else {
		w.abandonPaidBagFlight(e, c.paidFlight, "不能保留缺格等待", "blocked")
	}
	return true
}

func (w *World) detachPaidBagResume(f *residentPaidBagFlight) {
	if queuedPaidBagFlight(f.ledger.Resume) == f {
		f.ledger.Resume = nil
	}
}

func (w *World) abandonPaidBagFlight(e *entity, f *residentPaidBagFlight, why, miss string) {
	if f.settled {
		return
	}
	f.settled = true
	w.detachPaidBagResume(f)
	stats := &w.aiActors.workLedgerStats
	x := f.ledger.entry(f.entry)
	switch {
	case miss == "deadline" || !w.now().Before(f.checkpoint.run.expires) || !w.now().Before(f.cooldown):
		stats.ResumeMisses.Deadline++
	case miss == "blocked":
		stats.ResumeMisses.Blocked++
	case miss == "interrupted":
		stats.ResumeMisses.Interrupted++
	case miss == "superseded":
		stats.ResumeMisses.Superseded++
	case miss == "queue_full":
		stats.ResumeMisses.QueueFull++
	case x != nil && residentWorkClosed(x.Status):
		stats.ResumeMisses.Closed++
	case f.ledger.fromPreviousLife(e) || residentExperienceLifeOf(e) != f.life:
		stats.ResumeMisses.LifeEnded++
	default:
		stats.ResumeMisses.ActivityChanged++
	}
	if x != nil && !residentWorkClosed(x.Status) {
		x.Status, x.Drop = residentWorkDropped, why
	}
	stats.ResumeFailed++
	w.recordAIProfile(e.aiActor, "台账", fmt.Sprintf("放弃原步骤 · %s（%s）", f.key, why))
}

func (w *World) settleInvalidPaidBagFlight(e *entity, b *residentWorkBlock, now time.Time) {
	if f := b.paidBag; f != nil && !f.canHold(w, e, now) {
		b.paidBag = nil
		w.abandonPaidBagFlight(e, f, "补购物品、运行或条件已失效", "")
	}
}
