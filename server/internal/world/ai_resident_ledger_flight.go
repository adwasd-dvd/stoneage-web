package world

// Subset of direct planner flights with a matching forum lead in the
// selected offer. Co-occurrence does not establish why the model chose it.
type ledgerForumFlights struct {
	Paid     uint64 `json:"paid"`
	Advanced uint64 `json:"advanced"`
	Promoted uint64 `json:"promoted"`
}

// Only the planner's direct, paid order on an interrupted run creates a
// receipt. Do not infer credit from a matching title, a forum trial, or a
// later rule-based purchase after the model chose another task.
type ledgerFlightReceipt struct {
	run            *residentScriptRun
	ledger         *residentWorkLedger
	life           residentExperienceLife
	entry          int
	work, revision string
	frame          residentScriptFrame
	origin         int
	ticket         *Item
	forum          *residentSupplyExperienceAttempt
	travel         TravelFact
}

func (w *World) noteLedgerFlight(e *entity, q residentLedgerSupplyQuote, spent int) {
	f := q.fact
	if q.run == nil || q.detour || f.TravelQuote.Source != "current-quote" ||
		f.Count != 1 || f.Have != 0 || f.Need != 1 || spent != f.Gold || spent <= 0 || f.Use != "ITEM_useWarp" {
		return
	}
	l := e.aiActor.resident.workLedger
	if l == nil || l.fromPreviousLife(e) {
		return
	}
	x := l.find(residentTierShort, f.Work)
	_, item := w.residentScriptNamedItem(e, f.Item.Name)
	if x == nil || item == nil || item.ID != f.TravelQuote.ItemID || q.run.pc != q.pc || q.run.flight != nil {
		return
	}
	q.run.flight = &ledgerFlightReceipt{
		run: q.run, ledger: l, life: residentExperienceLifeOf(e), entry: x.ID, work: f.Work,
		revision: q.revision, frame: q.run.residentScriptFrame, origin: q.originFloor,
		ticket: item, travel: f.TravelQuote,
	}
	stats := &w.aiActors.workLedgerStats.Model
	stats.FlightsPaid++
	if a := q.attempt; a != nil && a.run == q.run {
		// Keep the binding even after takeLedgerFlight consumes the receipt.
		a.ticket = item
		if a.post > 0 && f.PriorStep != "" && f.ForumCaution == "" {
			q.run.flight.forum = a
			stats.ForumFlights.Paid++
		}
	}
}

// Take once before useitem, even when the native action refuses the item.
func (w *World) takeLedgerFlight(e *entity, run *residentScriptRun, name string) *ledgerFlightReceipt {
	f := run.flight
	if f == nil {
		return nil
	}
	run.flight = nil
	r := e.aiActor.resident
	if run != f.run || r.script != run || r.workLedger != f.ledger || f.ledger.fromPreviousLife(e) || residentExperienceLifeOf(e) != f.life ||
		run.residentScriptFrame != f.frame || !w.now().Before(run.expires) || e.floor != f.origin ||
		run.entryID != run.script.ID || w.aiActors.scripts[run.entryID] != run.script || residentSupplyRevision(run.script) != f.revision {
		return nil
	}
	x := f.ledger.find(residentTierShort, f.work)
	_, ticket := w.residentScriptNamedItem(e, name)
	if x == nil || x.ID != f.entry || residentWorkClosed(x.Status) ||
		ticket == nil || ticket != f.ticket || ticket.ID != f.travel.ItemID || w.countItem(e, ticket.ID) != 1 {
		return nil
	}
	return f
}

func (w *World) confirmLedgerFlight(e *entity, run *residentScriptRun, f *ledgerFlightReceipt) {
	if f == nil || run.pc != f.frame.pc+1 || e.floor != f.travel.Destination || e.x != f.travel.LandingX || e.y != f.travel.LandingY || w.countItem(e, f.travel.ItemID) != 0 {
		return
	}
	stats := &w.aiActors.workLedgerStats.Model
	stats.FlightsAdvanced++
	if f.forum != nil {
		stats.ForumFlights.Advanced++
		if f.forum.promoted {
			stats.ForumFlights.Promoted++
		}
	}
}
