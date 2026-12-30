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

func checkGenouPeerHold713(t *testing.T, w *World, floor int, arm string) {
	t.Helper()
	answered := arm == "unmet_advice" || arm == "advice_met" || arm == "old_thread_ends"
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
	frame := cp.Resident.Frames[0]
	bag, before := e.inv.String(), w.aiActors.scriptResume
	same := func(when string) {
		t.Helper()
		if e.char.Gold != cash || c.tickets(e) != 1 || e.inv.String() != bag || r.genouGuardLosses[floor] != loss {
			t.Fatalf("%s: waiting changed money %d→%d, tickets %d or the defeat", when, cash, e.char.Gold, c.tickets(e))
		}
	}
	waiting := func(when string) {
		t.Helper()
		if r.scriptCheckpoint != cp || r.script != nil || !c.now.Before(c.hold(e)) {
			t.Fatalf("%s: the step must wait behind a live hold, hold=%v", when, c.hold(e))
		}
		same(when)
	}
	resumed := func(when string) {
		t.Helper()
		if run := r.script; run == nil || run.resumed != cp || r.scriptCheckpoint != nil || run.entryID != c.program.ID || run.pc != frame.PC ||
			w.aiActors.scriptResume.Resumed != before.Resumed+1 || w.aiActors.scriptResume.Dropped != before.Dropped {
			t.Fatalf("%s: the original step did not continue: %+v", when, w.aiActors.scriptResume)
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
			t.Errorf("first deviation at +7201s: the peer's advice (hold until +%v after the defeat) outlived the checkpoint and the original step was dropped (dropped %d→%d, saved checkpoint left: %v)",
				c.hold(e).Sub(loss.At), before.Dropped, w.aiActors.scriptResume.Dropped, c.saved(e).ScriptCheckpoint != nil)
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
