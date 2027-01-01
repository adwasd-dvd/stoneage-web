package world

// Count each request with a matching forum lead once. Later stages
// require that specific offer, even if the request had other choices.
// Co-occurrence does not establish why the model chose it.
type ledgerForumFlights struct {
	Requests   uint64 `json:"requests"`
	Replies    uint64 `json:"replies"`
	Dispatched uint64 `json:"dispatched"`
	Paid       uint64 `json:"paid"`
	Advanced   uint64 `json:"advanced"`
	Promoted   uint64 `json:"promoted"`
}

// A resident repeating their own successful step is not an independent
// witness. Track the offer through ticket use without a promotion stage.
type ledgerPersonalFlights struct {
	Requests   uint64 `json:"requests"`
	Replies    uint64 `json:"replies"`
	Dispatched uint64 `json:"dispatched"`
	Paid       uint64 `json:"paid"`
	Advanced   uint64 `json:"advanced"`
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
	personal       bool
	travel         TravelFact
}

func (q *residentLedgerSupplyQuote) directFlight() bool {
	f := &q.fact
	return q.run != nil && !q.detour && f.TravelQuote.Source == "current-quote" &&
		f.Count == 1 && f.Have == 0 && f.Need == 1 && f.Gold > 0 && f.Use == "ITEM_useWarp"
}

func (q *residentLedgerSupplyQuote) forumFlight() bool {
	a := q.attempt
	return a != nil && a.run == q.run && a.post > 0 && q.fact.PriorStep != "" && q.fact.ForumCaution == "" && q.directFlight()
}

func (q *residentLedgerSupplyQuote) personalFlight() bool {
	a := q.attempt
	return a != nil && a.run == q.run && a.source == "personal" && q.fact.PersonalStep != "" &&
		q.fact.ForumCaution == "" && q.memory.purchased && q.memory.progressed &&
		q.memory.paid == q.fact.Gold && q.directFlight()
}

func (w *World) noteLedgerFlight(e *entity, q residentLedgerSupplyQuote, spent int) {
	f := q.fact
	if !q.directFlight() || spent != f.Gold {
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
	w.traceLedgerFlight(e, "checkout", spent)
	if a := q.attempt; a != nil && a.run == q.run {
		// Keep the binding even after takeLedgerFlight consumes the receipt.
		a.ticket = item
		if q.forumFlight() {
			q.run.flight.forum = a
			stats.ForumFlights.Paid++
		} else if q.personalFlight() {
			q.run.flight.personal = true
			stats.PersonalFlights.Paid++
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
	w.traceLedgerFlight(e, "advance", 0)
	if f.personal {
		stats.PersonalFlights.Advanced++
	}
	if f.forum != nil {
		stats.ForumFlights.Advanced++
		if f.forum.promoted {
			stats.ForumFlights.Promoted++
		}
	}
}
