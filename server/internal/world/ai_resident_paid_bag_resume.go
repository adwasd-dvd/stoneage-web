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
	ticket     *Item
	settled    bool
}

func (w *World) paidBagFlightOrder(e *entity, p *activities.Script, c *residentItemCheckpoint, line supplyLine) *residentPaidBagFlight {
	if c == nil || p == nil || p.Requirements().FreeBag <= 2 || line.category != supplyItem || line.count != 1 || line.need != 1 || line.good.def == nil ||
		line.good.def.UseFunc != "ITEM_useWarp" || line.good.price <= 0 || !strings.HasPrefix(line.item.Name, "feather:") ||
		!c.valid(e, p, w.now()) || len(c.run.stack) != 0 || c.run.entryID != p.ID || w.contractItemCount(e, line.item) != 0 {
		return nil
	}
	r := e.aiActor.resident
	l, key := r.workLedger, "script:"+p.ID
	if l == nil || l.fromPreviousLife(e) || !r.canResumeScriptGap(key, w.now()) || w.aiActors.scripts[p.ID] != p {
		return nil
	}
	b, x := l.block(key), l.find(residentTierShort, key)
	if b == nil || b.checkpoint != c || b.NeedCount != 1 || b.NeedItem.Name != line.item.Name || x == nil || residentWorkClosed(x.Status) {
		return nil
	}
	if c.run.pc < 0 || c.run.pc >= len(p.Code) {
		return nil
	}
	code := p.Code[c.run.pc]
	if scriptArg(code, 0) != "useitem" || scriptArg(c.run.args(e, code[1:]), 0) != line.item.Name {
		return nil
	}
	return &residentPaidBagFlight{checkpoint: c, ledger: l, life: residentExperienceLifeOf(e), key: key,
		name: line.item.Name, entry: x.ID, frame: c.run.residentScriptFrame, revision: residentSupplyRevision(p),
		cooldown: r.lastScriptUntil, trial: r.nextScriptTrial}
}

func (f *residentPaidBagFlight) current(w *World, e *entity, now time.Time) bool {
	if f.settled || w.residentLedgerMode() != residentLedgerOn || !isResident(e) || e.aiActor.entity != e || e.aiActor.retiring ||
		residentExperienceLifeOf(e) != f.life || e.char.HP == 0 || e.inv == nil || e.party != nil {
		return false
	}
	r, c := e.aiActor.resident, f.checkpoint
	p := c.run.script
	if r.workLedger != f.ledger || f.ledger.fromPreviousLife(e) || !c.valid(e, p, now) || c.run.residentScriptFrame != f.frame || len(c.run.stack) != 0 ||
		w.aiActors.scripts[p.ID] != p || p.Unavailable != "" || !r.canResumeScriptGap(f.key, now) || !r.lastScriptUntil.Equal(f.cooldown) || !r.nextScriptTrial.Equal(f.trial) {
		return false
	}
	x := f.ledger.find(residentTierShort, f.key)
	return x != nil && x.ID == f.entry && !residentWorkClosed(x.Status) && x.Status != residentWorkDrop &&
		residentSupplyRevision(p) == f.revision
}

func (f *residentPaidBagFlight) checkout(w *World, e *entity, line *supplyLine) bool {
	if f.ticket != nil || !f.current(w, e, w.now()) || line.good.price > w.residentDiscretionaryGold(e) ||
		w.contractItemCount(e, line.item) != 0 {
		return false
	}
	b := f.ledger.block(f.key)
	return b != nil && b.blocked(w.now()) && b.checkpoint == f.checkpoint && b.NeedCount == 1 && b.NeedItem.Name == f.name
}

func (f *residentPaidBagFlight) paid(w *World, e *entity, line *supplyLine, count, spent int) {
	if f.ticket != nil || count != 1 || spent <= 0 || spent != line.good.price || !f.current(w, e, w.now()) {
		return
	}
	_, it := w.residentScriptNamedItem(e, f.name)
	if it != nil && it.ID == line.good.def.ID && w.contractItemCount(e, line.item) == 1 {
		f.ticket = it
		f.checkpoint.paidFlight = f
	}
}

func (f *residentPaidBagFlight) holdsTicket(w *World, e *entity, now time.Time) bool {
	if f.ticket == nil || !f.current(w, e, now) {
		return false
	}
	_, it := w.residentScriptNamedItem(e, f.name)
	return it == f.ticket && w.contractItemCount(e, activities.ContractItem{Name: f.name}) == 1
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
	return b != nil && !b.Released.IsZero() && b.paidBag.holdsTicket(w, e, w.now()) &&
		len(w.contractShortfalls(e, p.Requirements())) == 0
}

// Called only by the real selected skill, not ranking. The ordinary start
// check still rejects the shortage; allow this visit to *book* that failure,
// not to enter the interpreter or order anything else.
func (w *World) parkPaidBagFlight(e *entity, p *activities.Script, bid residentBid) bool {
	r := e.aiActor.resident
	selected := residentSelectedBid(r.intent)
	if bid.Goal != "script" || bid.Quest != "" || selected.Goal != bid.Goal || selected.Script != bid.Script || selected.Quest != "" ||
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
	if !c.paidFlight.holdsTicket(w, e, now) {
		l.Resume = nil
		w.abandonPaidBagFlight(e, c.paidFlight, "补购物品或原步骤已变更")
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
	}
	return true
}

func (w *World) abandonPaidBagFlight(e *entity, f *residentPaidBagFlight, why string) {
	if f.settled {
		return
	}
	f.settled = true
	if x := f.ledger.entry(f.entry); x != nil && !residentWorkClosed(x.Status) {
		x.Status, x.Drop = residentWorkDropped, why
	}
	w.aiActors.workLedgerStats.ResumeFailed++
	w.recordAIProfile(e.aiActor, "台账", fmt.Sprintf("放弃原步骤 · %s（%s）", f.key, why))
}

func (w *World) settleInvalidPaidBagFlight(e *entity, b *residentWorkBlock, now time.Time) {
	if f := b.paidBag; f != nil && !f.holdsTicket(w, e, now) {
		b.paidBag = nil
		w.abandonPaidBagFlight(e, f, "补购物品、运行或条件已失效")
	}
}
