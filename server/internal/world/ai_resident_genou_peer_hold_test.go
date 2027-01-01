package world

import (
	"encoding/json"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
)

// A lost run never leaves a checkpoint (#657), so a defeat and a resumable
// original step can only meet the other way round: the resident loses, its
// native hold runs out, it sets off again on tickets it still holds, and the
// roster pauses that second, healthy run. If a peer's win is read only then,
// #2792 prolongs the hold #2793 resumes behind, while the checkpoint ages.
//
// The battles, the forum answer, the adoption, the hold and the checkpoint all
// come from production code. Placement, the healing between trips, one spare
// ticket and reaching the advised levels are fixtures. No scheduler is run:
// step calls advice and then resume, in the order stepAIResident does.
type genouPeerHold713 struct {
	t       *testing.T
	w       *World
	now     *time.Time
	floor   int
	guard   *entity
	key     string
	plan    activities.Plan
	program *activities.Script
	x, y    int // the ticket counter
}

func newGenouPeerHold713(t *testing.T, w *World, floor, residents int, forum bool) (*genouPeerHold713, []*entity) {
	t.Helper()
	es, now := bbsResidents(t, w, residents, forum)
	w.EnableAIResidentExpeditions()
	if err := w.EnableResidentWorkLedger("on"); err != nil {
		t.Fatal(err)
	}
	w.RecordAIHistory, w.Rules.EncounterRate, w.Rules.BattleGold = true, 0, 0
	c := &genouPeerHold713{t: t, w: w, now: now, floor: floor, plan: activityPlanByID(t, genouQuestID)}
	c.program = &activities.Script{ID: "713-genou-peer-hold", Title: c.plan.Title, Category: "任务", Code: [][]string{{"activity", genouQuestID}}}
	w.aiActors.scripts = map[string]*activities.Script{c.program.ID: c.program}
	w.aiActors.activityScripts = map[string]*activities.Script{genouQuestID: c.program}
	for _, stage := range c.plan.Stage {
		if stage.Target.Floor == floor && stage.Target.Action == "battle" {
			c.guard = w.residentActivityGuard(stage.Target, true)
			break
		}
	}
	if genouRetryGuard(c.guard) != floor {
		t.Fatal("fixture requires the native guard")
	}
	if c.key = w.residentGuardKey(c.guard); c.key == "" {
		t.Fatal("the native guard has no advice key")
	}
	for _, e := range es {
		r := e.aiActor.resident
		r.circuit = w.fishingResidentCircuit()
		e.char.Hometown, e.char.Elder, e.char.Gold = 1, -1, 100000
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 45, 85, 160, 110
		e.setEventDone(4)
		e.inv = &inventory{}
		pet := w.petAt(e, e.pets.Battle)
		if pet == nil {
			t.Fatal("fixture requires a selected battle pet")
		}
		for slot := range e.pets.Pets {
			if slot != e.pets.Battle {
				e.pets.Pets[slot] = nil
			}
		}
		e.pets.Ride = -1
		pet.VariableAI, pet.Items = 10000, nil
		pet.Vital, pet.Str, pet.Tgh, pet.Dex = 18000, 9000, 12000, 11500
		for i := range pet.Skills {
			pet.Skills[i] = -1
		}
		c.levels(e, 104)
	}
	e := es[0]
	w.placeOnFloor(e, fishingVillage, 91, 90, 0)
	offer := w.residentFeatherOffer(e, e.floor, "feather:1400", e.char.Gold)
	if offer.shop == nil || offer.good.price != 7500 {
		t.Fatal("fixture requires the actual counter and fare")
	}
	goal := residentCounter(offer.shop)
	c.x, c.y = e.x, e.y
	for _, dir := range w.aiResidentPath(e, goal) {
		c.x += MOVE[dir][0]
		c.y += MOVE[dir][1]
	}
	if !goal.reached(c.x, c.y) {
		t.Fatal("fixture could not reach the counter")
	}
	return c, es
}

func (c *genouPeerHold713) levels(e *entity, level int) {
	e.char.Level = level
	for _, pet := range e.pets.Pets {
		if pet != nil {
			pet.Level = level
		}
	}
	e.char.HP, e.char.MP = c.w.maxHPMP(e)
	c.w.healPets(e)
}

func (c *genouPeerHold713) tickets(e *entity) int {
	return c.w.residentQuestFeatherCount(e, "feather:1400")
}

func (c *genouPeerHold713) hold(e *entity) time.Time {
	return e.aiActor.resident.nativeRouteFees[genouDeathHoldKey]
}

// rest puts a resident back at the counter as fit as it first left.
func (c *genouPeerHold713) rest(e *entity) {
	c.t.Helper()
	r := e.aiActor.resident
	c.w.placeOnFloor(e, fishingVillage, c.x, c.y, 0)
	e.char.HP, e.char.MP = c.w.maxHPMP(e)
	c.w.healPets(e)
	r.returning, r.nextPetQuest = false, time.Time{}
	c.w.improveResidentBattlePet(e)
	if c.w.petAt(e, e.pets.Battle) == nil {
		c.t.Fatal("the recovered pet was not selected again")
	}
}

// lose pays for two real tickets, flies on one and loses to the ten native
// enemies. It returns the recorded defeat; one ticket is left.
func (c *genouPeerHold713) lose(e *entity) genouGuardLoss {
	c.t.Helper()
	w, r := c.w, e.aiActor.resident
	c.rest(e)
	cash := e.char.Gold
	for range 2 {
		if c.tickets(e) < 2 && buyGenouSavedFare2703(c.t, w, e, false) == 0 {
			c.t.Fatal("the counter refused a first, unblocked fare")
		}
	}
	if c.tickets(e) != 2 || cash-e.char.Gold != 15000 {
		c.t.Fatalf("two fares: %d tickets for %d", c.tickets(e), cash-e.char.Gold)
	}
	w.startResidentScript(e, c.program)
	loss := settleGenouSavedFare2703(c.t, w, e, c.floor, e.char.Gold)
	if r.script == nil || r.script.deaths == 0 || w.suspendResidentScript(e, "真实战败不应存档") || r.scriptCheckpoint != nil {
		c.t.Fatal("a run that lost its battle must not leave a checkpoint")
	}
	w.stepResidentScript(e) // the ordinary death exit
	if r.script != nil || r.scriptCheckpoint != nil || !c.hold(e).Equal(c.now.Add(residentScriptDeathHold)) {
		c.t.Fatal("the lost run must end and leave only the native hold")
	}
	c.rest(e)
	return loss
}

// win is a peer's own solo victory. It answers whatever question is open.
func (c *genouPeerHold713) win(e *entity) {
	c.t.Helper()
	w := c.w
	w.placeOnFloor(e, c.floor, c.guard.x, c.guard.y, 0)
	w.startBattleEncounter(e, w.npcEnemies(c.guard.npc.Arg), c.guard, func(string, []*entity) {}, nil)
	ft := e.fight
	if ft == nil || ft.pet < 0 {
		c.t.Fatal("the peer has no solo battle with its pet")
	}
	for _, foe := range ft.b.F[battle.SideOffset:] {
		if foe != nil {
			foe.HP = 0
		}
	}
	w.endBattle(ft.room, 0)
	note := e.aiActor.resident.guardNotes[c.key]
	if e.fight != nil || !note.WonAt.Equal(*c.now) || note.WonLevel != 120 || note.WonPet != 120 {
		c.t.Fatalf("the peer's victory was not recorded at its levels: %+v", note)
	}
	w.placeOnFloor(e, fishingOutskirts, 119, 663, 0) // out of the reader's way
}

// inCave stands e where the native step is to fight this very guardian.
func (c *genouPeerHold713) inCave(e *entity) genouStepCheckpoint {
	c.t.Helper()
	for radius := 1; radius <= 8; radius++ {
		for dy := -radius; dy <= radius; dy++ {
			for dx := -radius; dx <= radius; dx++ {
				x, y := c.guard.x+dx, c.guard.y+dy
				if max(abs(dx), abs(dy)) != radius || !c.w.aiWalkable(c.floor, x, y) {
					continue
				}
				c.w.placeOnFloor(e, c.floor, x, y, 0)
				step, ok := c.w.residentActivityStep(e, c.plan)
				if ok && step.Blocked == "" && step.Target.Action == "battle" && step.Target.Floor == c.floor {
					return genouCheckpointStep(e, c.plan, step)
				}
			}
		}
	}
	c.t.Fatal("no tile near the guardian has the original battle as its step")
	return genouStepCheckpoint{}
}

func (c *genouPeerHold713) saved(e *entity) aiActorSave {
	c.t.Helper()
	raw, err := json.Marshal(c.w.aiActorSnapshot(e, e.char))
	if err != nil {
		c.t.Fatal(err)
	}
	var out aiActorSave
	if err := json.Unmarshal(raw, &out); err != nil {
		c.t.Fatal(err)
	}
	return out
}

// TestResidentGenouPeerHoldKeepsOriginalStep713 separates three clocks: the
// native hold from the defeat, the peer's advice from its thread, and the
// checkpoint's two hours from SavedAt. unmet_advice is the acceptance case:
// a step that only waited for a peer's advice must not be thrown away.
func TestResidentGenouPeerHoldKeepsOriginalStep713(t *testing.T) {
	for _, floor := range []struct {
		name string
		id   int
	}{{"floor_11208", 11208}, {"floor_11214", 11214}} {
		for _, arm := range []string{"no_forum", "unanswered", "unmet_advice", "advice_met", "old_thread_ends"} {
			t.Run(floor.name+"/"+arm, func(t *testing.T) {
				w, _, _ := setup(t)
				completed := false
				w.Do(func() {
					checkGenouPeerHold713(t, w, floor.id, arm)
					completed = true
				})
				if !completed || w.Panics() != 0 {
					t.Fatalf("case ran to its end: %v, world panics: %d", completed, w.Panics())
				}
			})
		}
	}
}

// genouPaused713 is a resident whose healthy second trip has just been paused
// in front of the guardian that beat it.
type genouPaused713 struct {
	*genouPeerHold713
	e, reader         *entity // reader is a third resident with its own losses
	r                 *aiResident
	loss              genouGuardLoss
	native, threadEnd time.Time
	cash              int
	stamp             genouStepCheckpoint
	cp                *scriptCheckpoint
}

// No t.Helper here or in the check functions: a failure must name its own line.
func pauseGenouPeerHold713(t *testing.T, w *World, floor int, arm string) *genouPaused713 {
	answered := arm != "no_forum" && arm != "unanswered"
	c, es := newGenouPeerHold713(t, w, floor, 3, arm != "no_forum")
	e, peer, earlier := es[0], es[1], es[2]
	r := e.aiActor.resident
	threadEnd := time.Time{}
	if arm == "old_thread_ends" {
		// Somebody else asked five hours ago. That thread has one hour left.
		c.lose(earlier)
		w.placeOnFloor(earlier, fishingOutskirts, 120, 663, 0)
		threadEnd = c.now.Add(residentGuardAdviceLife)
		*c.now = c.now.Add(5 * time.Hour)
	}

	loss := c.lose(e)
	native := c.hold(e)
	if arm != "old_thread_ends" {
		threadEnd = loss.At.Add(residentGuardAdviceLife)
	}
	if forum := arm != "no_forum"; forum != (r.guardNotes[c.key].LostAt.Equal(loss.At)) {
		t.Fatalf("forum=%v but the shared record is %+v", forum, r.guardNotes[c.key])
	}
	for c.now.Before(native) {
		*c.now = c.now.Add(time.Minute)
		w.stepResidentGuardAdvice(e)
	}
	if !c.now.Equal(native) || !c.hold(e).Equal(native) {
		t.Fatalf("nobody answered, yet the native hold moved from %v to %v", native, c.hold(e))
	}

	// The spare ticket stands for one from another source: with the same
	// build #2793 refuses a new fare, but never a trip on held tickets.
	offer := w.residentFeatherOffer(e, e.floor, "feather:1400", e.char.Gold)
	if offer.good.def == nil {
		t.Fatal("no native ticket")
	}
	w.addItem(e.inv, w.newItem(offer.good.def))
	bid := residentBid{Goal: "quest", Quest: genouQuestID, Script: c.program.ID}
	if c.tickets(e) != 2 || w.genouResumeCooling(e, bid, *c.now) || w.genouResumeFareBlocked(e, bid) {
		t.Fatal("two held tickets must admit the second trip once the native hold is over")
	}
	cash := e.char.Gold
	w.startResidentScript(e, c.program)
	if !w.residentScriptUseItem(e, []string{"feather:1400"}) || e.floor != c.plan.StartFeather || c.tickets(e) != 1 || e.char.Gold != cash {
		t.Fatal("the second departure must use one held ticket and no money")
	}
	stamp := c.inCave(e)
	*c.now = c.now.Add(time.Minute)
	if answered {
		c.levels(peer, 120)
		c.win(peer)
	}
	w.stepResidentGuardAdvice(e)
	if r.guardNotes[c.key].Advice != nil || !c.hold(e).Equal(native) {
		t.Fatal("a live run of this quest must be left alone")
	}
	*c.now = c.now.Add(time.Minute)
	if !w.suspendResidentScript(e, "居民下线") {
		t.Fatal("the healthy second run must be resumable")
	}
	cp := r.scriptCheckpoint
	if cp == nil || r.script != nil || !cp.SavedAt.Equal(*c.now) || cp.Resident == nil || cp.Resident.GenouStep == nil ||
		*cp.Resident.GenouStep != stamp || len(cp.Resident.Frames) != 1 || cp.Resident.Frames[0].Script != c.program.ID {
		t.Fatal("the pause did not keep the original native step")
	}
	return &genouPaused713{genouPeerHold713: c, e: e, reader: earlier, r: r, loss: loss, native: native, threadEnd: threadEnd, cash: cash, stamp: stamp, cp: cp}
}

func checkGenouPeerHold713(t *testing.T, w *World, floor int, arm string) {
	p := pauseGenouPeerHold713(t, w, floor, arm)
	answered := arm == "unmet_advice" || arm == "advice_met" || arm == "old_thread_ends"
	c, e, r, loss, native, threadEnd, cash, stamp, cp := p.genouPeerHold713, p.e, p.r, p.loss, p.native, p.threadEnd, p.cash, p.stamp, p.cp
	frame := cp.Resident.Frames[0]
	bag, before := e.inv.String(), w.aiActors.scriptResume
	same := func(when string) {
		t.Helper()
		if e.char.Gold != cash || c.tickets(e) != 1 || e.inv.String() != bag || r.genouGuardLosses[floor] != loss {
			t.Fatalf("%s: waiting changed money %d→%d, tickets %d or the defeat", when, cash, e.char.Gold, c.tickets(e))
		}
	}
	// held reports a wait in any state it finds: a step that went on early
	// has no checkpoint left either, so callers must not ask for one first.
	held := func(when string) bool {
		t.Helper()
		stats := w.aiActors.scriptResume
		if r.scriptCheckpoint == cp && r.script == nil && c.now.Before(c.hold(e)) &&
			stats.Resumed == before.Resumed && stats.Dropped == before.Dropped {
			return true
		}
		t.Errorf("%s: the step must wait behind a live hold: checkpoint kept %v, running %v, hold=%v, counters %+v→%+v",
			when, r.scriptCheckpoint == cp, r.script != nil, c.hold(e), before, stats)
		return false
	}
	waiting := func(when string) {
		t.Helper()
		if !held(when) {
			t.FailNow()
		}
		same(when)
	}
	resumed := func(when string) {
		t.Helper()
		if run := r.script; run == nil || run.resumed != cp || r.scriptCheckpoint != nil || run.entryID != c.program.ID || run.pc != frame.PC ||
			w.aiActors.scriptResume.Resumed != before.Resumed+1 || w.aiActors.scriptResume.Dropped != before.Dropped {
			t.Fatalf("%s: the original step did not continue: checkpoint left %v, running %v, hold=%v, counters %+v→%+v",
				when, r.scriptCheckpoint != nil, run != nil, c.hold(e), before, w.aiActors.scriptResume)
		}
		step, ok := w.residentActivityStep(e, c.plan)
		if !ok || genouCheckpointStep(e, c.plan, step) != stamp {
			t.Fatalf("%s: a different native step continued: %+v", when, step)
		}
		same(when)
	}
	step := func() {
		w.stepResidentGuardAdvice(e)
		w.resumeResidentScript(e)
	}
	walk := func(until time.Time) {
		for r.scriptCheckpoint == cp && c.now.Before(until) {
			*c.now = c.now.Add(min(time.Minute, until.Sub(*c.now)))
			step()
		}
	}

	if !answered {
		// The age limit by itself, with no hold in the way: two hours exactly
		// is still valid. These reads change nothing.
		at := *c.now
		for _, sec := range []int{7199, 7200, 7201} {
			*c.now = cp.SavedAt.Add(time.Duration(sec) * time.Second)
			why, wait := w.residentCheckpointProblem(e, cp)
			if wait || (why != "") != (sec > 7200) {
				t.Fatalf("no hold, +%ds: problem=%q wait=%v", sec, why, wait)
			}
		}
		*c.now = at
		step()
		resumed("no answer to wait for")
		if !c.hold(e).Equal(native) {
			t.Fatal("no answer may prolong the hold")
		}
		return
	}

	step()
	waiting("first step after the pause")
	advice := r.guardNotes[c.key].Advice
	if advice == nil || advice.Level != 120 || advice.PetLevel != 120 || !advice.Until.Equal(threadEnd) {
		t.Fatalf("the peer's win was not adopted to its thread's end: %+v", advice)
	}
	save := c.saved(e)
	if save.ScriptCheckpoint == nil || !save.ScriptCheckpoint.SavedAt.Equal(cp.SavedAt) || save.ScriptCheckpoint.Resident == nil ||
		save.ScriptCheckpoint.Resident.GenouStep == nil || *save.ScriptCheckpoint.Resident.GenouStep != stamp ||
		!save.GenouGuardLosses[floor].At.Equal(loss.At) || !save.GuardNotes[c.key].LostAt.Equal(loss.At) ||
		save.GuardNotes[c.key].Advice == nil || !save.NativeRouteFees[genouDeathHoldKey].Equal(c.hold(e)) {
		t.Fatal("the save must show the step, the defeat, the advice and the hold together")
	}

	switch arm {
	case "advice_met":
		walk(cp.SavedAt.Add(30 * time.Minute))
		waiting("half an hour short of the levels")
		c.levels(e, 120)
		end := c.hold(e)
		if end.After(c.now.Add(residentGuardHoldStep)) {
			t.Fatalf("a hold step reaches past ten minutes: %v", end)
		}
		walk(cp.SavedAt.Add(2 * time.Hour))
		if !c.hold(e).Equal(end) || c.now.Before(end) || !c.now.Before(end.Add(time.Minute)) {
			t.Fatalf("met advice held on: hold %v→%v, now %v", end, c.hold(e), *c.now)
		}
		resumed("levels reached")

	case "old_thread_ends":
		if !threadEnd.Before(cp.SavedAt.Add(2 * time.Hour)) {
			t.Fatal("fixture: the old thread must end within the checkpoint's life")
		}
		walk(threadEnd.Add(-time.Second))
		waiting("one second before the old thread ends")
		walk(cp.SavedAt.Add(2 * time.Hour))
		if !c.hold(e).Equal(threadEnd) || c.now.Before(threadEnd) || !c.now.Before(threadEnd.Add(time.Minute)) {
			t.Fatalf("an expired answer held on: thread end %v, hold %v, now %v", threadEnd, c.hold(e), *c.now)
		}
		resumed("old thread over")

	case "unmet_advice":
		for _, sec := range []int{7199, 7200} {
			walk(cp.SavedAt.Add(time.Duration(sec) * time.Second))
			waiting((time.Duration(sec) * time.Second).String())
		}
		t.Logf("floor %d: lost %v, saved +%v, hold now ends +%v after the defeat; loss skill=%d tacticSpent=%v tacticFarePaid=%v, 541 projected=%v",
			floor, loss.At, cp.SavedAt.Sub(loss.At), c.hold(e).Sub(loss.At), loss.Skill, loss.TacticSpent, loss.TacticFarePaid,
			w.genouImprovedSkillRetry(e, floor, loss.Skill))
		*c.now = cp.SavedAt.Add(7201 * time.Second)
		step()
		same("+7201s")
		if r.scriptCheckpoint != cp && (r.script == nil || r.script.resumed != cp) {
			t.Errorf("first deviation at +7201s: the peer's advice (hold until +%v after the defeat) outlived the checkpoint and the original step was dropped (counters %+v→%+v, saved checkpoint left: %v)",
				c.hold(e).Sub(loss.At), before, w.aiActors.scriptResume, c.saved(e).ScriptCheckpoint != nil)
		}
		// Asked whatever became of the checkpoint: dropped and resumed too
		// early must both be red here, not skip the rest of the case.
		if held("+7201s") {
			// The wait was real all along, so the step outlasts it and goes
			// on once, on the first tick after the protection.
			walk(threadEnd.Add(-time.Second))
			waiting("one second before the protection ends")
			if !c.hold(e).Equal(threadEnd) {
				t.Fatalf("the protection must end with its thread at %v, not %v", threadEnd, c.hold(e))
			}
			*c.now = threadEnd
			step()
			resumed("the protection just ended")
			run := r.script
			*c.now = threadEnd.Add(time.Minute)
			step()
			if r.script != run {
				t.Fatal("one minute later another run took over the resumed step")
			}
			resumed("one minute later")
			c.moves(e)
			if e.char.Gold != cash || c.tickets(e) != 1 {
				t.Fatalf("going on paid again: money %d→%d, tickets %d", cash, e.char.Gold, c.tickets(e))
			}
		}
		// Where the protection really stops, whatever became of the step.
		for r.script == nil && c.now.Before(c.hold(e)) && !c.now.After(loss.At.Add(residentGuardAdviceLife)) {
			*c.now = c.now.Add(time.Minute)
			w.stepResidentGuardAdvice(e)
		}
		if r.script == nil && (!c.hold(e).Equal(threadEnd) || c.now.Before(threadEnd)) {
			t.Errorf("unmet advice must stop with its thread at %v, stopped at %v", threadEnd, c.hold(e))
		}
		same("after the protection")
	}
}

// moves runs the resumed script until it really acts on its native step.
func (c *genouPeerHold713) moves(e *entity) {
	c.t.Helper()
	r, x, y := e.aiActor.resident, e.x, e.y
	run := r.script
	for range 30 {
		c.w.stepResidentScript(e)
		if e.fight != nil && e.fight.room.npc == c.guard || r.script == run && e.floor == c.floor && (e.x != x || e.y != y) {
			return
		}
		if r.script != run {
			c.t.Fatalf("the resumed run ended before it acted: %+v", e.aiActor.history[max(0, len(e.aiActor.history)-3):])
		}
		*c.now = c.now.Add(time.Second)
	}
	c.t.Fatalf("the resumed run neither walked nor fought: at %d,%d, goal %q, retry %q", e.x, e.y, e.aiActor.goal, run.retryReason)
}

func (p *genouPaused713) step() {
	p.w.stepResidentGuardAdvice(p.e)
	p.w.resumeResidentScript(p.e)
}

// at walks the clock to sec after the pause, one minute at a time.
func (p *genouPaused713) at(cp *scriptCheckpoint, sec int) {
	until := cp.SavedAt.Add(time.Duration(sec) * time.Second)
	for r := p.r; r.scriptCheckpoint == cp && p.now.Before(until); p.step() {
		*p.now = p.now.Add(min(time.Minute, until.Sub(*p.now)))
	}
}

// still checks that cp is kept, or dropped exactly once, and nothing was paid.
func (p *genouPaused713) still(when string, cp *scriptCheckpoint, kept bool, dropped uint64) {
	p.t.Helper()
	if stats := p.w.aiActors.scriptResume; p.r.script != nil || kept != (p.r.scriptCheckpoint == cp) || !kept && p.r.scriptCheckpoint != nil || stats.Dropped != dropped {
		p.t.Fatalf("%s: want kept %v and %d dropped, got checkpoint %v, running %v, hold %v, counters %+v", when, kept, dropped,
			p.r.scriptCheckpoint == cp, p.r.script != nil, p.hold(p.e), stats)
	}
	if p.e.char.Gold != p.cash || p.tickets(p.e) != 1 || p.r.genouGuardLosses[p.floor] != p.loss {
		p.t.Fatalf("%s: waiting changed money %d→%d, tickets %d or the defeat", when, p.cash, p.e.char.Gold, p.tickets(p.e))
	}
}

// relog takes the resident off the roster and brings it back sec after the
// pause. The entity is rebuilt; the profile and its checkpoint are not. This is
// not a restart: nothing is read back from the save.
func (p *genouPaused713) relog(sec int) {
	p.t.Helper()
	profile, old := p.e.aiActor, p.e
	profile.suspended = true
	p.w.removeAIActor(profile)
	profile.suspended = false
	*p.now = p.cp.SavedAt.Add(time.Duration(sec) * time.Second)
	p.e = p.w.placeAIActor(profile, p.cp.Floor, p.cp.X, p.cp.Y)
	if p.e == nil || p.e == old || p.e.aiActor.resident != p.r || p.r.scriptCheckpoint != p.cp {
		p.t.Fatal("fixture: a relog must rebuild the entity around the same checkpoint")
	}
}

// TestResidentGenouPeerHoldCountsOnlyRealProtection713 holds the other side of
// unmet_advice: only time the hold was really live is taken off the age. The
// clock logic does not depend on the guardian, so one floor is enough.
func TestResidentGenouPeerHoldCountsOnlyRealProtection713(t *testing.T) {
	for _, arm := range []string{"relog_7200", "relog_8160", "relog_8161", "relog_8400", "never_guarded", "slots_full", "quest_changed", "withdrawn", "gate_layover", "save_unchanged"} {
		t.Run(arm, func(t *testing.T) {
			w, _, _ := setup(t)
			completed := false
			w.Do(func() {
				checkGenouRealProtection713(t, w, arm)
				completed = true
			})
			if !completed || w.Panics() != 0 {
				t.Fatalf("case ran to its end: %v, world panics: %d", completed, w.Panics())
			}
		})
	}
}

func checkGenouRealProtection713(t *testing.T, w *World, arm string) {
	prior := "unmet_advice"
	if arm == "never_guarded" {
		prior = "unanswered"
	}
	p := pauseGenouPeerHold713(t, w, 11208, prior)
	cp, r, dropped := p.cp, p.r, w.aiActors.scriptResume.Dropped
	end := int(p.threadEnd.Sub(cp.SavedAt) / time.Second)
	if prior == "unmet_advice" {
		p.step()
		if !p.hold(p.e).Equal(cp.SavedAt.Add(residentGuardHoldStep)) {
			t.Fatalf("fixture: the peer's advice must start a ten-minute hold, got %v", p.hold(p.e))
		}
	}

	switch arm {
	case "relog_7200", "relog_8160", "relog_8161", "relog_8400":
		// Off the roster at +360s, just after the hold moved to +960s.
		p.at(cp, 360)
		if !p.hold(p.e).Equal(cp.SavedAt.Add(960 * time.Second)) {
			t.Fatalf("fixture: the hold must reach +960s, got %v", p.hold(p.e).Sub(cp.SavedAt))
		}
		back := map[string]int{"relog_7200": 7200, "relog_8160": 8160, "relog_8161": 8161, "relog_8400": 8400}[arm]
		p.relog(back)
		p.step()
		// The gap runs from +960s to the return: 7200 seconds are allowed.
		kept := back-960 <= 7200
		if !kept {
			dropped++
		}
		p.still("back on the roster", cp, kept, dropped)
		if arm != "relog_7200" {
			return
		}
		p.at(cp, end-1)
		p.still("one second before the protection ends", cp, true, dropped)
		p.at(cp, end)
		if run := r.script; run == nil || run.resumed != cp || r.scriptCheckpoint != nil || w.aiActors.scriptResume.Dropped != dropped {
			t.Fatalf("a gap of 6240s must still continue the step: counters %+v", w.aiActors.scriptResume)
		}
		// The next pause is another checkpoint and inherits no protection.
		if !w.suspendResidentScript(p.e, "居民下线") {
			t.Fatal("the resumed run must be resumable again")
		}
		next := r.scriptCheckpoint
		if next == cp || next.guarded != (checkpointGuard{}) {
			t.Fatalf("a new checkpoint inherited protection: %+v", next.guarded)
		}
		w.aiActors.activeScriptTrials = 6
		p.at(next, 7200)
		p.still("new checkpoint, two hours", next, true, dropped)
		p.at(next, 7201)
		p.still("new checkpoint, past two hours", next, false, dropped+1)

	case "never_guarded":
		w.aiActors.activeScriptTrials = 6 // valid, but no slot to continue in
		p.at(cp, 7200)
		p.still("no protection, two hours", cp, true, dropped)
		p.at(cp, 7201)
		p.still("no protection, past two hours", cp, false, dropped+1)

	case "slots_full":
		w.aiActors.activeScriptTrials = 6
		p.at(cp, end)
		p.still("protection over, no slot", cp, true, dropped)
		if !p.hold(p.e).Equal(p.threadEnd) {
			t.Fatalf("the protection must end with its thread, got %v", p.hold(p.e))
		}
		// Overlapping renewals counted twice would keep it past this.
		p.at(cp, end+7200)
		p.still("two unprotected hours", cp, true, dropped)
		p.at(cp, end+7201)
		p.still("past two unprotected hours", cp, false, dropped+1)

	case "quest_changed":
		p.at(cp, 7201)
		p.still("protected", cp, true, dropped)
		p.e.setEventNow(p.plan.RepeatTripAfter)
		if genouStepFlags(p.e) == p.stamp.Flags || !p.now.Before(p.hold(p.e)) {
			t.Fatal("fixture: the quest flags must change behind a live hold")
		}
		p.step()
		p.still("quest flags changed", cp, false, dropped+1)

	case "withdrawn":
		p.at(cp, 3600)
		p.still("protected", cp, true, dropped)
		if !p.hold(p.e).After(cp.SavedAt.Add(3660 * time.Second)) {
			t.Fatal("fixture: the hold must reach past the next step")
		}
		w.aiActors.activeScriptTrials = 6
		p.levels(p.e, 120) // no reason to prolong it again
		// Made up by the test: no production event found so far removes a
		// live hold. It says nothing about a late first look (#713).
		delete(r.nativeRouteFees, genouDeathHoldKey)
		p.at(cp, 3600+7200)
		p.still("two hours after the withdrawal", cp, true, dropped)
		p.at(cp, 3600+7201)
		p.still("past two hours after the withdrawal", cp, false, dropped+1)

	case "gate_layover":
		// A resident held inside the village gate also waits for its
		// checkpoint. Protection must not lengthen that stay.
		p.at(cp, 7201)
		w.placeOnFloor(p.e, fishingVillage, p.x, p.y, 0)
		trial := &r.training
		trial.gateBounces, trial.gateRecheck, trial.gateHoldState = 1, p.now.Add(90*time.Second), residentGateStateOf(p.e)
		if !w.residentGateHeld(p.e) {
			t.Fatal("fixture requires a held village gate")
		}
		if !w.stepResidentGateHold(p.e) || p.e.floor != fishingVillage || p.e.x != p.x || p.e.y != p.y {
			t.Fatal("the held gate must wait in place for the protected step")
		}
		p.still("held at the gate", cp, true, dropped)
		*p.now = p.now.Add(90 * time.Second)
		if w.stepResidentGateHold(p.e) {
			t.Fatal("the protected step kept the resident in the village past the gate's own recheck")
		}
		p.still("gate released", cp, true, dropped)

	case "save_unchanged":
		p.at(cp, 7201)
		p.still("protected", cp, true, dropped)
		if cp.guarded == (checkpointGuard{}) {
			t.Fatal("fixture: the protection must be on record")
		}
		bare := *cp
		bare.guarded = checkpointGuard{}
		with, err := json.Marshal(cp)
		if err != nil {
			t.Fatal(err)
		}
		without, err := json.Marshal(&bare)
		if err != nil || string(with) != string(without) {
			t.Fatalf("the protection record leaked into the save: %v", err)
		}
		// Known limit: a restart forgets it and the step ages from SavedAt.
		loaded := p.saved(p.e).ScriptCheckpoint
		if loaded == nil || !loaded.SavedAt.Equal(cp.SavedAt) || loaded.guarded != (checkpointGuard{}) {
			t.Fatal("the save must keep the step without the protection record")
		}
		if why, wait := w.residentCheckpointProblem(p.e, loaded); why != "断点已超过两小时" || wait {
			t.Fatalf("a reloaded checkpoint must age as before: %q wait=%v", why, wait)
		}

	default:
		t.Fatalf("unknown arm %q", arm)
	}
}

// TestResidentGenouPeerHoldFirstSeenLate713 first looks at the checkpoint long
// after its hold ran out at +4200s. The clock jumps there: nothing steps in
// between, so nothing settles the span early. The wait up to +4200s was real
// whether the entry is still in the table, was swept with other expired ones,
// or its advice was refuted while the hold was live.
//
// No arm removes a live hold. That a hold really withdrawn at +3600s would be
// kept too long when first seen this late is a known, separate counterexample.
func TestResidentGenouPeerHoldFirstSeenLate713(t *testing.T) {
	for _, arm := range []struct {
		name, how string
		sec       int
		kept      bool
	}{
		{"natural_11400", "natural", 11400, true},
		{"natural_11401", "natural", 11401, false},
		{"cleaned_11400", "cleaned", 11400, true},
		{"cleaned_11401", "cleaned", 11401, false},
		{"refuted_10801", "refuted", 10801, true},
		{"refuted_11400", "refuted", 11400, true},
		{"refuted_11401", "refuted", 11401, false},
	} {
		t.Run(arm.name, func(t *testing.T) {
			w, _, _ := setup(t)
			completed := false
			w.Do(func() {
				checkGenouFirstSeenLate713(t, w, arm.how, arm.sec, arm.kept)
				completed = true
			})
			if !completed || w.Panics() != 0 {
				t.Fatalf("case ran to its end: %v, world panics: %d", completed, w.Panics())
			}
		})
	}
}

func checkGenouFirstSeenLate713(t *testing.T, w *World, how string, sec int, kept bool) {
	p := pauseGenouPeerHold713(t, w, 11208, "unmet_advice")
	cp, r, e := p.cp, p.r, p.e
	savedAt, frame, bag, before := cp.SavedAt, cp.Resident.Frames[0], e.inv.String(), w.aiActors.scriptResume
	end := savedAt.Add(4200 * time.Second)
	p.step()
	if how == "refuted" {
		// Early enough for the reader's own hold to be over by +3600s.
		p.at(cp, 1800)
		p.readerAdopts()
	}
	p.at(cp, 3600)
	p.still("protected", cp, true, before.Dropped)
	if !p.now.Equal(savedAt.Add(3600*time.Second)) || !p.hold(e).Equal(end) || cp.guarded.past != 0 || !cp.guarded.until.Equal(end) {
		t.Fatalf("fixture: at +3600s one unbroken hold must end at +4200s: now +%v, hold +%v, %+v", p.now.Sub(savedAt), p.hold(e).Sub(savedAt), cp.guarded)
	}

	switch how {
	case "natural", "cleaned":
		p.levels(e, 120) // no reason to prolong it again
	case "refuted":
		p.readerRefutes()
	default:
		t.Fatalf("unknown arm %q", how)
	}
	record := cp.guarded
	left := end // what the table should still say at the first look
	if how == "cleaned" {
		// The bookkeeping another fare leaves behind. No fare is paid here.
		*p.now = end
		_, other := r.nativeRouteFees[fordeFeather]
		if old, ok := r.nativeRouteFees[genouDeathHoldKey]; !ok || !old.Equal(end) || other {
			t.Fatalf("fixture: only the expired hold may be there: %v", r.nativeRouteFees)
		}
		w.rememberResidentRouteFee(e, fordeFeather)
		if _, ok := r.nativeRouteFees[genouDeathHoldKey]; ok || !r.nativeRouteFees[fordeFeather].Equal(end.Add(residentPaidRouteRetryDelay)) {
			t.Fatalf("another entry must be written and the expired hold swept: %v", r.nativeRouteFees)
		}
		left = time.Time{}
	}
	same := func(when string) {
		t.Helper()
		if e.inv.String() != bag || e.char.Gold != p.cash || p.tickets(e) != 1 || r.genouGuardLosses[p.floor] != p.loss {
			t.Fatalf("%s: waiting changed the bag, money %d→%d, tickets %d or the defeat", when, p.cash, e.char.Gold, p.tickets(e))
		}
		if !p.hold(e).Equal(left) || !cp.SavedAt.Equal(savedAt) || *cp.Resident.GenouStep != p.stamp || cp.Resident.Frames[0] != frame {
			t.Fatalf("%s: the hold %v (want %v) or the saved step changed", when, p.hold(e), left)
		}
	}

	// The first look, with no free slot: kept or dropped by age alone.
	slots := w.aiActors.activeScriptTrials
	w.aiActors.activeScriptTrials = 6
	*p.now = savedAt.Add(time.Duration(sec) * time.Second)
	if slots >= 6 || r.scriptCheckpoint != cp || cp.guarded != record || !p.now.Before(p.threadEnd) {
		t.Fatalf("fixture: nothing may look at the step before +%ds, and its thread must still be live", sec)
	}
	p.step()
	dropped := before.Dropped
	if !kept {
		dropped++
	}
	p.still("first look", cp, kept, dropped)
	if got := w.aiActors.scriptResume.Resumed; got != before.Resumed {
		t.Fatalf("first look: resumed %d→%d without a free slot", before.Resumed, got)
	}
	same("first look")

	// The same instant with a slot: one resume, or none ever again.
	w.aiActors.activeScriptTrials = slots
	p.step()
	run := r.script
	p.step()
	if !kept {
		p.still("a slot after the drop", cp, false, dropped)
		if got := w.aiActors.scriptResume.Resumed; got != before.Resumed || w.aiActors.activeScriptTrials != slots {
			t.Fatalf("a dropped step came back: resumed %d→%d", before.Resumed, got)
		}
		same("a slot after the drop")
		return
	}
	if stats := w.aiActors.scriptResume; run == nil || r.script != run || run.resumed != cp || r.scriptCheckpoint != nil ||
		run.entryID != p.program.ID || run.pc != frame.PC || w.aiActors.activeScriptTrials != slots+1 ||
		stats.Resumed != before.Resumed+1 || stats.Dropped != dropped {
		t.Fatalf("the original step must continue exactly once: running %v, checkpoint left %v, counters %+v→%+v", run != nil, r.scriptCheckpoint != nil, before, stats)
	}
	if step, ok := w.residentActivityStep(e, p.plan); !ok || genouCheckpointStep(e, p.plan, step) != p.stamp {
		t.Fatalf("a different native step continued: %+v", step)
	}
	same("resumed")
}

// readerAdopts lets a third resident lose to the same guardian and take up the
// same answer as the paused one.
func (p *genouPaused713) readerAdopts() {
	p.t.Helper()
	p.lose(p.reader)
	p.w.stepResidentGuardAdvice(p.reader)
	mine, theirs := p.r.guardNotes[p.key].Advice, p.reader.aiActor.resident.guardNotes[p.key].Advice
	if mine == nil || theirs == nil || theirs.Post != mine.Post || theirs.Witness != mine.Witness || theirs.Won != mine.Won {
		p.t.Fatalf("fixture: both must have adopted one win from one thread: %+v, %+v", mine, theirs)
	}
}

// readerRefutes has the third resident lose again at the advised levels. The
// fight is opened and settled by production code, which writes the feedback;
// its result is set by the fixture. The thread is live before and after, so
// what makes the advice unusable is the failure and not the thread's age.
func (p *genouPaused713) readerRefutes() {
	p.t.Helper()
	w, e, reader := p.w, p.e, p.reader
	advice, ok := w.residentGuardAdvice(e, genouQuestID)
	if !ok {
		p.t.Fatal("the advice must be usable right before the feedback")
	}
	thread := func() *ResidentBBSPost {
		return w.guardHelpPost(p.key, func(post *ResidentBBSPost) bool { return post.ID == advice.Post })
	}
	post := thread()
	if post == nil || !advice.from(post.Event.QuestHelp) || !post.Event.QuestHelp.usableWin(w.now()) ||
		post.Event.QuestHelp.Worked != 0 || post.Event.QuestHelp.Failed != 0 {
		p.t.Fatalf("fixture: a live thread must carry the adopted, unreported win: %+v", post)
	}
	if p.now.Before(p.hold(reader)) {
		p.t.Fatalf("fixture: the reader may not retry before %v", p.hold(reader))
	}
	level, hold, record := e.char.Level, p.hold(e), p.cp.guarded

	p.levels(reader, 120)
	w.placeOnFloor(reader, p.floor, p.guard.x, p.guard.y, 0)
	w.startBattleEncounter(reader, w.npcEnemies(p.guard.npc.Arg), p.guard, func(string, []*entity) {}, nil)
	ft := reader.fight
	if ft == nil || ft.pet < 0 || !ft.b.F[ft.slot+5].Alive() || ft.b.F[ft.slot+5].Level != 120 {
		p.t.Fatal("the reader has no solo battle at the advised levels")
	}
	ft.b.F[ft.slot].HP, ft.b.F[ft.slot+5].HP = 0, 0
	w.endBattle(ft.room, 1)
	if reader.fight != nil || reader.aiActor.resident.guardNotes[p.key].Advice != nil {
		p.t.Fatal("the reader's defeat did not settle its adoption")
	}

	if thread() != post || !advice.from(post.Event.QuestHelp) {
		p.t.Fatal("the same live thread must still carry the same win")
	}
	h := post.Event.QuestHelp
	if h.Failed != 1 || h.Worked != 0 || h.usableWin(w.now()) {
		p.t.Fatalf("one failure must refute the win: worked %d, failed %d", h.Worked, h.Failed)
	}
	if _, ok := w.residentGuardAdvice(e, genouQuestID); ok {
		p.t.Fatal("refuted advice is still offered")
	}
	if e.char.Level != level || !w.guardAdviceUnmet(e, p.r.guardNotes[p.key], advice) {
		p.t.Fatal("the paused resident must still be short of the advised levels")
	}
	if !p.hold(e).Equal(hold) || p.cp.guarded != record || !w.genouResumeCooling(e, residentBid{Quest: genouQuestID}, *p.now) {
		p.t.Fatalf("the refutation must leave the live hold alone: %v→%v", hold, p.hold(e))
	}
}
