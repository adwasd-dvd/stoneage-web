package world

// Private-copy diagnostic only. A nil pointer is the default. The test arms
// install their own fixed buffer for one native tick inside World.Do.
type quest615Observation struct {
	actor                                   *entity
	next                                    bool // next-slot script invocation only; not another rank trace
	ranking                                 *[13]residentBid
	commits, starts, executions, questSlots int
	selected                                quest615BidIdentity
	seedID, emittedQuest                    string
	seedNet, emittedRate                    float64
	started, executed                       *residentScriptRun
	startID, startActivity                  string
	startAfterCommit                        bool
	calls, n                                int
	entered, finished, overflow             bool
	loopWinner, finalChoice                 string
	loopScore, finalScore                   float64
	rows                                    [128]quest615Row
}

type quest615BidIdentity struct{ goal, quest, script string }

type quest615Row struct {
	targetFloor, targetX, targetY                                          int
	id, reject, mode, phase, action, previous                              string
	to, remedies, seconds, baseSeconds, cost                               int
	startGap                                                               scriptShortfallKind
	startHave, startNeed, fareHave, fareNeed                               int
	stepOK, stepBlocked, fareOK, fareGoldGap, bagSpace, compared, replaces bool
	travelExit                                                             uint8 // native return site; zero = not called
	baseQuote, net, previousNet                                            float64
}

func (o *quest615Observation) row(id string) *quest615Row {
	if o == nil {
		return nil
	}
	if o.n == len(o.rows) {
		o.overflow = true
		return nil
	}
	r := &o.rows[o.n]
	o.n++
	r.id = id
	return r
}

func (r *quest615Row) rejected(site string) {
	if r != nil {
		r.reject = site
	}
}
