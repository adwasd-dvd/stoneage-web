package world

// Private, opt-in evidence draft only. The frozen fixture prefix is extracted
// from the original test; its parent and all original children are unchanged.
import (
	"math"
	"math/rand/v2"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	audit615Shell    = "hero-shell"
	audit615Cave     = "hekisei-cave"
	audit615HeldGoal = "在村内准备，等待合适的练级路线"
)

type audit615Arm struct {
	held, observe      bool
	level, missing     int
	village, qualifies bool
}
type audit615Result struct {
	built                               bool
	before                              audit615State
	gate, probe                         time.Time
	wait                                time.Duration
	obs                                 quest615Observation
	startAtFirst, startBound, rankBound bool
	steps                               []audit615Step
	bad                                 string
	nextExecs                           int
	nextExecBound                       bool
}
type audit615Step struct {
	f                                                   release615Frame
	state                                               audit615State
	gate, probe                                         time.Time
	holdBefore, holdAfter, layoverBefore, layoverAfter  bool
	bouncesBefore, bouncesAfter                         int
	anyPrep, activeAssist, swap, pcSameFrame, sameFirst bool
	eventsChanged                                       bool
}
type audit615State struct {
	clock, next, paced, coolGear, intentDue, nextIntent       time.Time
	floor, x, y, gold, level, trans, hp, mp, battle, ride, pc int
	native, decisions                                         uint64
	activity, script, goal, intent                            string
	rank                                                      [13]struct {
		goal, quest, script string
		rate                float64
		seconds             int
	}
	inv                 [][6]int
	pets                [PetSlots][6]int
	eventNow, eventDone string
}

func audit615StateOf(w *World, e *entity, now time.Time) (s audit615State) {
	p, r := e.aiActor, e.aiActor.resident
	s.clock, s.next, s.paced, s.coolGear, s.intentDue, s.nextIntent = now, p.nextStep, p.pacedStep, r.nextGearSupply, r.intent.Until, r.nextIntent
	s.floor, s.x, s.y, s.gold, s.level, s.trans = e.floor, e.x, e.y, e.char.Gold, e.char.Level, e.char.Trans
	s.hp, s.mp, s.battle, s.ride, s.pc = e.char.HP, e.char.MP, e.pets.Battle, e.pets.Ride, -1
	s.native, s.decisions, s.goal, s.intent = w.aiActors.nativeSteps, w.aiActors.ruleDecisions, p.goal, r.intent.Goal
	if r.script != nil {
		s.activity, s.script, s.pc = r.script.activityID, r.script.entryID, r.script.pc
	}
	if r.intent.Ranking != nil {
		for i, b := range r.intent.Ranking {
			v := &s.rank[i]
			v.goal, v.quest, v.script, v.rate, v.seconds = b.Goal, b.Quest, b.Script, b.Rate, b.questSeconds
		}
	}
	s.inv = make([][6]int, len(e.inv))
	for i, it := range e.inv {
		if it != nil {
			s.inv[i] = [6]int{it.ID, it.Pile, it.Uses, it.Used, it.Dur, it.Crush}
		}
	}
	for i, pet := range e.pets.Pets {
		if pet != nil {
			s.pets[i] = [6]int{pet.TempNo, pet.Level, pet.LimitLevel, pet.HP, pet.VariableAI, 1}
		}
	}
	s.eventNow, s.eventDone = e.char.NowEvents, e.char.EndEvents
	return s
}

func (w *World) audit615NativeTick(now time.Time, o *quest615Observation) {
	if o != nil {
		w.quest615 = o
		defer func() { w.quest615 = nil }()
	}
	w.stepAIActors(now, true, false, false)
}

func newAudit615(t *testing.T, catalog string, tc audit615Arm) (result audit615Result) {
	const missingCave = 46
	w, _, game := setup(t)
	w.Do(func() {
		now, clock := time.Unix(1798513200, 0), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.rnd = rand.New(rand.NewPCG(615, 46))
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.EnableResidentScoreV2()
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Error(err)
			return
		}
		w.RecordAIHistory = true
		// No incidental encounters: route, NPC and script calls remain native.
		w.Rules.EncounterRate = 0
		if _, err := w.LoadAIResidentScripts(catalog); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles+1]
		for _, other := range w.aiActors.profiles {
			if other != p {
				other.suspended = true
			}
		}
		floor, x, y := spiritKingFloor, 29, 57 // native south gate, not the king's dialogue
		if tc.village {
			floor, x, y = fishingVillage, 75, 56
		}
		e := w.placeAIActor(p, floor, x, y)
		if e == nil || e.char.Trans != 0 || p.owner != nil || w.fixedResidentLeveling(e) || residentRebirthTarget(e) != 120 {
			t.Error("invalid ordinary first-life resident fixture")
			return
		}
		e.char.Level, e.char.Points, e.char.HP, e.char.Gold = tc.level, 0, -1, 15000
		e.char.Hometown, e.char.SavePoints = 1, 1<<1
		_, e.char.MP = w.maxHPMP(e)
		for _, event := range []int{4, 31, 39, 40, 42, 46} {
			if event != tc.missing {
				e.setEventDone(event)
			}
		}
		e.pets.Pets, e.pets.Battle, e.pets.Ride = [PetSlots]*Pet{}, -1, -1
		guardian := game.Battle.Enemies[1373]
		if guardian == nil || guardian.TempNo != transGuardians[0] {
			t.Error("missing native first rebirth guardian")
			return
		}
		pet := w.petFromEnemy(guardian)
		pet.Level, pet.Owner = tc.level, e.char.ID
		pet.HP = w.petMaxHP(pet)
		w.addPet(e, pet)
		r := p.resident
		if tc.village {
			// Keep optional gear shopping outside the observation window in every village arm.
			r.nextGearSupply = now.Add(time.Hour)
			ordinary := game.Battle.Enemies[95]
			if ordinary == nil {
				t.Error("missing the ordinary travel-pet fixture")
				return
			}
			travelPet := w.petFromEnemy(ordinary)
			travelPet.Level, travelPet.Owner, travelPet.VariableAI = tc.level, e.char.ID, 10000
			travelPet.HP = w.petMaxHP(travelPet)
			e.pets.Battle = w.addPet(e, travelPet)
			if block := w.residentQuestDepartureBlock(e); block != "" || !w.residentQuestRecordInVillage(e) {
				t.Errorf("unusable departure fixture: %q", block)
				return
			}
			plan, ok := playerAssistPlan(playerQuestPrefix + "hekisei-cave")
			if !ok || r.circuit.villageFloor != fishingVillage {
				t.Error("missing Hekisei plan or the resident's fishing village circuit")
				return
			}
			for _, dest := range append(append([]int{}, plan.EntryFeathers...), plan.StartFeather) {
				id := 0
				for k, def := range game.Items {
					if playerFeatherFits(e, def, dest) && (id == 0 || k < id) {
						id = k
					}
				}
				if id == 0 || w.addItem(e.inv, w.newItem(game.Items[id])) < 0 {
					t.Errorf("fixture cannot carry native feather to %d", dest)
					return
				}
			}
			door := r.circuit.returnVillage[r.doorOffset]
			if warp, ok := w.game.WarpAt(fishingOutskirts, door.x, door.y); !ok || warp.ToFloor != floor {
				t.Error("missing authentic village return warp; cannot exercise the hold")
				return
			}
			r.training.gateBounces, r.training.gateLayover = 1, true
			r.training.gateHoldState = residentGateStateOf(e)
			r.training.gateRest = aiWaypoint{x: e.x, y: e.y}
			r.training.gateRecheck = now
			if tc.held {
				r.training.gateRecheck = now.Add(30 * time.Second)
			}
			r.training.gateProbe = now.Add(30 * time.Second)
		}
		// A separate, read-only qualification observation is not an attempt.
		status, _ := w.transRequirements(e)
		why := w.characterRebirthQualification(e)
		if (status == 0) != tc.qualifies || (why == "") != tc.qualifies || tc.missing == missingCave && !strings.Contains(why, "碧青") {
			t.Errorf("unexpected qualification at fixture start: %d %q", status, why)
			return
		}
		p.nextStep, p.pacedStep, e.stepTokens = now, now, StepBurst
		start := now
		if r.intent.Ranking != nil || r.script != nil || e.assistTask != nil || r.sharedAssist != nil ||
			r.training.gateHoldState != residentGateStateOf(e) || !r.nextIntent.IsZero() && now.Before(r.nextIntent) {
			t.Error("invalid first decision: preexisting work, intent cooldown or lineup mismatch")
			return
		}
		result.built = true
		result.before = audit615StateOf(w, e, now)
		result.gate, result.probe = r.training.gateRecheck, r.training.gateProbe
		result.wait = time.Duration(12+r.index%7) * time.Second
		ids := map[*residentScriptRun]int{}
		var firstRun *residentScriptRun
		for tick := 0; tick < 16 && now.Sub(start) < 4*time.Minute; tick++ {
			before := readDispatch615Frame(w, e)
			eventNow, eventDone := e.char.NowEvents, e.char.EndEvents
			var priorFrame residentScriptFrame
			var priorDepth int
			if before.run != nil {
				priorFrame, priorDepth = before.run.residentScriptFrame, len(before.run.stack)
			}
			layoverBefore := r.training.gateLayover
			rideSlot, ride := e.pets.Ride, w.petAt(e, e.pets.Ride)
			var o *quest615Observation
			if tc.observe {
				o = &quest615Observation{actor: e, next: tick != 0}
			}
			w.audit615NativeTick(now, o)
			after := readDispatch615Frame(w, e)
			f := dispatch615Between(e, now, before, after, ids)
			if after.nativeSteps < before.nativeSteps || after.nativeSteps-before.nativeSteps > 1 || after.ruleDecisions < before.ruleDecisions || after.ruleDecisions-before.ruleDecisions > 1 {
				result.bad = "duplicate_or_reversed_native_counters"
				return
			}
			if tick == 0 && o != nil {
				firstRun = o.started
				result.startAtFirst = firstRun != nil && before.run == nil && firstRun.entryAt.Equal(now)
				result.startBound = firstRun != nil && after.run == firstRun
				result.rankBound = o.ranking != nil && after.ranking == o.ranking
				result.obs = *o
				result.obs.actor, result.obs.ranking, result.obs.started, result.obs.executed = nil, nil, nil, nil
			} else if tick > 0 && o != nil {
				if !f.outer && (o.executions != 0 || o.starts != 0) {
					result.bad = "script_observed_outside_native_slot"
					return
				}
				if f.outer {
					result.nextExecs = o.executions
					result.nextExecBound = firstRun != nil && o.executed == firstRun
				}
			}
			s := audit615Step{f: f, state: audit615StateOf(w, e, now),
				gate: after.gateDue, probe: r.training.gateProbe,
				holdBefore: before.holdMatches, holdAfter: after.holdMatches, layoverBefore: layoverBefore, layoverAfter: r.training.gateLayover, bouncesBefore: before.bounces, bouncesAfter: after.bounces,
				activeAssist:  e.assistTask != nil || after.assist != nil,
				anyPrep:       after.prep != before.prep || f.preparing,
				swap:          before.battle != after.battle || before.pet != after.pet || rideSlot != e.pets.Ride || ride != w.petAt(e, e.pets.Ride),
				eventsChanged: eventNow != e.char.NowEvents || eventDone != e.char.EndEvents,
				pcSameFrame:   f.pcAdvanced && after.run != nil && priorFrame.script != nil && after.run.script == priorFrame.script && len(after.run.stack) == priorDepth,
				// This field is for the on arm, validated by the native pointer and original instance IDs below.
				sameFirst: tick > 0 && before.run == firstRun && after.run == firstRun && firstRun != nil,
			}
			result.steps = append(result.steps, s)
			if tc.held || tick > 0 && f.outer {
				break
			}
			now = now.Add(time.Second)
			if p.nextStep.After(now) {
				now = p.nextStep
			}
		}
	})
	return result
}

func TestResidentQuestObservation615V2(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Fatal("invalid diagnostic: native catalog required")
	}
	data := os.Getenv("STONEAGE_TEST_DATA")
	if data == "" {
		data = "../../../gamedata"
	}
	if _, err := os.Stat(data); err != nil {
		t.Fatal("invalid diagnostic: original game data required")
	}
	arm := func(held, on bool) audit615Arm {
		return audit615Arm{held: held, observe: on, level: 120, missing: 46, village: true}
	}
	off := newAudit615(t, catalog, arm(false, false))
	on := newAudit615(t, catalog, arm(false, true))
	held := newAudit615(t, catalog, arm(true, true))
	// v1 control is sealed separately: no cooldown mutation or synthetic history here.
	if !t.Run("released_probe_on_off_same_native_trace", func(t *testing.T) {
		if !off.built || !on.built || len(off.steps) == 0 || off.bad != "" || on.bad != "" || off.obs != (quest615Observation{}) {
			t.Fatal("missing or invalid twins")
		}
		x, y := append([]audit615Step(nil), off.steps...), append([]audit615Step(nil), on.steps...)
		for i := range y {
			y[i].sameFirst = false
		} // observation-only pointer comparison, not a behavioral output
		if off.gate != on.gate || off.probe != on.probe || off.wait != on.wait || !reflect.DeepEqual(off.before, on.before) || !reflect.DeepEqual(x, y) {
			t.Fatal("probe twins diverged")
		}
	}) {
		return
	}
	if !t.Run("held_no_rank_no_new_run", func(t *testing.T) {
		if !held.built || held.bad != "" || len(held.steps) != 1 || held.gate != on.gate.Add(30*time.Second) || held.probe != on.probe || held.wait != on.wait || !reflect.DeepEqual(held.before, on.before) {
			t.Fatal("invalid held prestate or native deadline-only pairing")
		}
		s := held.steps[0]
		f := s.f
		if !s.state.clock.Before(held.gate) || s.gate != held.gate || s.probe != held.probe || !s.holdBefore || !s.holdAfter || !s.layoverBefore || !s.layoverAfter || s.bouncesBefore != 1 || s.bouncesAfter != s.bouncesBefore || !f.outer || f.decision || f.newRun || f.run != 0 || f.owner != "" || f.otherOwner || s.activeAssist || s.anyPrep || f.moved || f.lineupChanged || s.swap || held.obs.calls != 0 || held.obs.starts != 0 || held.obs.commits != 0 || held.obs.n != 0 || held.obs.entered || held.obs.finished || held.obs.overflow || s.state.goal != audit615HeldGoal || !s.state.next.Equal(s.state.clock.Add(held.wait)) {
			t.Fatal("missing held delay/unchanged ownership and no-action footprint")
		}
		before, after := held.before, s.state
		after.native, after.next, after.paced, after.goal = before.native, before.next, before.paced, before.goal
		if !reflect.DeepEqual(before, after) {
			t.Fatal("held action projection changed beyond native clock/counter/wait label")
		}
	}) {
		return
	}
	if !t.Run("released_first_rank_first_reject_or_native_quote", func(t *testing.T) {
		if len(on.steps) == 0 {
			t.Fatal("missing release slot")
		}
		s := on.steps[0]
		if !s.f.outer || !s.f.decision || s.f.lineupChanged || s.swap || !s.holdBefore || !s.layoverBefore || s.bouncesBefore != 1 || !on.gate.Equal(s.state.clock) || !on.rankBound {
			t.Fatal("not the original deadline-only first native decision")
		}
		audit615Rows(t, on.obs)
	}) {
		return
	}
	t.Run("released_first_selection_start_next_native_tick_separate", func(t *testing.T) { audit615Dispatch(t, on) })
}

func audit615Finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func audit615Occupant(id string) string {
	switch id {
	case "":
		return "empty"
	case audit615Shell:
		return "shell"
	case audit615Cave:
		return "cave"
	default:
		return "third"
	}
}

var audit615TravelSite = [...]string{"", "genou_gate", "fooba_feathers", "dark_cave_gate", "common_gate", "departure_gate", "trial_gate", "village_record", "hero_fare_hold", "ticket_or_cooldown", "gold", "hekisei_feather_slots", "bag_slots", "pet_slots", "ready"}

// Hard validation precedes names. Fold only the observed comparison transitions;
// no quote, qualification, ranker, script or RNG is called again.
func audit615Rows(t *testing.T, o quest615Observation) {
	t.Helper()
	if o.calls != 1 || !o.entered || !o.finished || o.overflow || o.n != len(residentActivities) || o.n > len(o.rows) || !audit615Finite(o.seedNet) || !audit615Finite(o.loopScore) || !audit615Finite(o.finalScore) {
		t.Fatal("invalid missing, duplicate, overflow or unbound first candidate capture")
	}
	id, net := o.seedID, o.seedNet
	seen := make(map[string]quest615Row, o.n)
	for i, row := range o.rows[:o.n] {
		if _, duplicate := seen[row.id]; duplicate || row.id == "" || row.id != residentActivities[i].ID {
			t.Fatal("candidate identity/order conflict")
		}
		if row.compared {
			if row.reject != "" || row.previous == row.id || row.previous != id || row.previousNet != net || !audit615Finite(row.net) || !audit615Finite(row.baseQuote) || row.baseSeconds < 0 || row.seconds < 0 || row.replaces != (row.net > net) {
				t.Fatal("comparison, incumbent or strict tie conflict")
			}
			if row.replaces {
				id, net = row.id, row.net
			}
		} else if row.reject == "" || row.replaces || row.seconds != 0 || row.baseSeconds != 0 || row.net != 0 || row.previous != "" || row.previousNet != 0 {
			t.Fatal("missing first refusal or contradictory quote fields")
		}
		if audit615RowPath(row) == "" {
			t.Fatal("inconsistent route or first rejection evidence")
		}
		seen[row.id] = row
	}
	if id != o.loopWinner || net != o.loopScore {
		t.Fatal("loop winner is not the recorded strict-comparison incumbent")
	}
	if o.questSlots < 0 || o.questSlots > 1 || o.questSlots == 0 && o.emittedQuest != "" || o.questSlots == 1 && (o.emittedQuest == "" || o.emittedQuest != o.finalChoice || !audit615Finite(o.emittedRate)) {
		t.Fatal("final task slot conflicts with emitted ranking")
	}
	shell, sok := seen[audit615Shell]
	cave, cok := seen[audit615Cave]
	if !sok || !cok {
		t.Fatal("both requested candidates must have one row")
	}
	for _, row := range []quest615Row{shell, cave} {
		target := audit615Occupant(row.id)
		t.Run(target, func(t *testing.T) {
			name := audit615RowPath(row)
			t.Run(name, func(t *testing.T) {
				if row.compared {
					t.Logf("native quote candidate=%s base=%.17g seconds=%d net=%.17g prior=%s priorNet=%.17g", row.id, row.baseQuote, row.seconds, row.net, row.previous, row.previousNet)
					t.Run("incumbent_"+audit615Occupant(row.previous), func(t *testing.T) {
						if row.previous == row.id || !audit615Finite(row.previousNet) || row.replaces != (row.net > row.previousNet) {
							t.Fatal("bid compared against an invalid incumbent")
						}
					})
				} else if row.reject == "" || row.travelExit >= uint8(len(audit615TravelSite)) {
					t.Fatal("unnamed or unbound rejection")
				}
			})
		})
	}
	name := audit615Relation(shell, cave)
	t.Run("pair_"+name, func(t *testing.T) {
		if name == "invalid" || shell.id != audit615Shell || cave.id != audit615Cave || shell.compared != (shell.reject == "") || cave.compared != (cave.reject == "") {
			t.Fatal("cannot bind the two candidate rows")
		}
	})
	t.Run("loop_"+audit615Occupant(o.loopWinner), func(t *testing.T) {
		if id != o.loopWinner || net != o.loopScore {
			t.Fatal("invalid loop incumbent")
		}
	})
	t.Run("after_specialists_"+audit615Occupant(o.finalChoice), func(t *testing.T) {
		if o.finalChoice == "" && o.finalScore > 0 {
			t.Fatal("unbound final task score")
		}
	})
	t.Run("emitted_slot_"+audit615Occupant(o.emittedQuest), func(t *testing.T) {
		if (o.questSlots == 1) != (o.emittedQuest != "") {
			t.Fatal("unbound emitted slot")
		}
	})
}

func audit615RowPath(r quest615Row) string {
	if r.travelExit >= uint8(len(audit615TravelSite)) {
		return ""
	}
	switch r.mode {
	case "":
		if r.compared || r.stepOK || r.stepBlocked || r.travelExit != 0 || r.startGap != "" {
			return ""
		}
		switch r.reject {
		case "mm-island", "mm-finish", "rebirth-plan", "genou-hold", "rescue", "party", "finished", "ledger", "script-cooldown":
			return "reject_" + strings.ReplaceAll(r.reject, "-", "_")
		}
	case "direct":
		if !r.stepOK || r.stepBlocked || r.travelExit != 0 {
			return ""
		}
		if !r.compared {
			if r.reject != "start-check" {
				return ""
			}
			switch r.startGap {
			case shortfallStart, shortfallLevelLow, shortfallLevelHigh, shortfallPet, shortfallPetLevel, shortfallPetLoyalty, shortfallPetHP, shortfallItem, shortfallGold, shortfallEvent, shortfallBag, shortfallPetSlot, shortfallGate:
				return "reject_start_check_" + string(r.startGap)
			}
		} else if r.startGap == "" || r.startGap == shortfallGold {
			return audit615CompareName(r)
		}
	case "travel":
		if r.stepOK && !r.stepBlocked || r.travelExit == 0 || r.startGap != "" {
			return ""
		}
		if r.id == audit615Shell || r.id == audit615Cave {
			if r.fareOK != (r.travelExit == 14) || r.fareGoldGap != (r.travelExit == 10) {
				return ""
			}
		}
		if !r.compared {
			if r.reject == "travel-quote" && !r.fareOK {
				return "reject_travel_" + audit615TravelSite[r.travelExit]
			}
		} else if r.fareOK || r.fareGoldGap {
			return audit615CompareName(r)
		}
	}
	return ""
}

func audit615CompareName(r quest615Row) string {
	basis := "quote"
	if r.baseSeconds == 0 {
		basis = "zero_duration_comparison"
	}
	if r.startGap == shortfallGold || r.fareGoldGap {
		basis += "_funding_needed"
	}
	outcome := "lost"
	if r.replaces {
		outcome = "replaced"
	} else if r.previous == "" {
		outcome = "no_positive_slot"
	} else if r.net == r.previousNet {
		outcome = "tie_kept_incumbent"
	}
	return basis + "_" + r.mode + "_" + outcome
}

func audit615Relation(s, c quest615Row) string {
	switch {
	case !s.compared && !c.compared:
		return "both_rejected"
	case !s.compared:
		return "shell_rejected_cave_compared"
	case !c.compared:
		return "cave_rejected_shell_compared"
	case !audit615Finite(s.net) || !audit615Finite(c.net):
		return "invalid"
	case s.net > c.net:
		return "shell_net_gt_cave"
	case s.net < c.net:
		return "cave_net_gt_shell"
	default:
		return "equal_nets_not_replacement_proof"
	}
}

func audit615Dispatch(t *testing.T, r audit615Result) {
	t.Helper()
	o, a := r.obs, r.steps[0]
	f := a.f
	if o.commits != 1 || o.selected.goal == "" || !r.rankBound || !f.decision {
		t.Fatal("missing, duplicate or unbound committed selection")
	}
	if o.selected.quest != "" {
		if o.selected.goal != "quest" || o.selected.quest != f.selected || o.selected.quest != f.liveQuest || o.selected.quest != o.emittedQuest {
			t.Fatal("commit did not preserve the observed single task slot")
		}
	} else if o.selected.goal != f.selected || o.selected.goal == "quest" {
		t.Fatal("first choice changed or has no task ID")
	}
	selected := audit615Occupant(o.selected.quest)
	if selected == "empty" {
		selected = "nonquest"
	}
	t.Run("selected_"+selected, func(t *testing.T) {
		if (selected == "nonquest") != (o.selected.quest == "") {
			t.Fatal("selection category conflict")
		}
	})
	if f.newRun != f.started || o.starts > 1 || o.starts == 0 && (f.newRun || f.started || o.startID != "" || r.startBound || r.startAtFirst) || o.starts == 1 && (!r.startAtFirst || o.startID == "" || r.startBound != (f.newRun && f.started) || r.startBound && (f.run <= 0 || f.owner != o.startID || f.activity != o.startActivity)) {
		t.Fatal("typed start / first frame conflict; weak evidence cannot certify dispatch")
	}
	same := o.startAfterCommit && o.selected.script != "" && o.startID == o.selected.script && o.startActivity == o.selected.quest
	start := "no_native_start"
	switch {
	case o.starts == 1 && !o.startAfterCommit:
		start = "start_precedes_commit_not_selected_dispatch"
	case o.starts == 1 && same && r.startBound:
		start = "selected_task_live_start"
	case o.starts == 1 && same:
		start = "selected_task_started_then_gone"
	case o.starts == 1 && r.startBound:
		start = "alternate_native_live_start_" + audit615Occupant(o.startActivity)
	case o.starts == 1:
		start = "alternate_native_started_then_gone_" + audit615Occupant(o.startActivity)
	case a.anyPrep:
		start = "preparation_not_native_start"
	case a.activeAssist || f.otherOwner:
		start = "assist_not_native_start"
	case f.moved:
		start = "unbound_move_not_native_start"
	}
	t.Run(start, func(t *testing.T) {
		if (o.starts == 1) != (r.startAtFirst && o.startID != "") {
			t.Fatal("start category conflict")
		}
	})
	var b audit615Step
	count := 0
	for i, s := range r.steps {
		if i == 0 || !s.f.outer {
			continue
		}
		count++
		b = s
	}
	if count != 1 || !b.state.clock.After(a.state.clock) || r.nextExecs > 1 {
		t.Fatal("missing or ambiguous next effective native slot")
	}
	line := "unbound_no_live_first_instance"
	if r.startBound {
		line = "first_instance_missing_or_replaced"
		if b.sameFirst {
			if b.f.run != f.run || b.f.activity != f.activity || b.f.owner != f.owner || b.f.otherOwner {
				t.Fatal("inconsistent same-instance next-slot evidence")
			}
			line = "same_instance"
		}
	}
	t.Run("next_"+line, func(t *testing.T) {
		if r.nextExecBound && r.nextExecs != 1 || r.startBound && b.sameFirst && b.f.run != f.run {
			t.Fatal("next instance/entry evidence is contradictory")
		}
		if line != "same_instance" {
			// Even if a pet changed slots, this cannot advance the first owner.
			if b.swap {
				t.Run("pet_swap_without_first_instance_proof", func(t *testing.T) {
					if b.sameFirst {
						t.Fatal("conflicting next-slot lineage")
					}
				})
			}
			return
		}
		if r.nextExecs == 1 && !r.nextExecBound {
			t.Fatal("next-slot executor does not match the surviving first instance")
		}
		stepEvidence := b.pcSameFrame || b.f.tracedWalk
		effectChanged := b.f.moved || b.eventsChanged
		bound := r.nextExecs == 1 && r.nextExecBound && !b.activeAssist
		if (stepEvidence || effectChanged) && !bound {
			t.Fatal("apparent next-slot step or effect without the unique bound native executor")
		}
		name := "no_bound_progress_no_pet_swap"
		switch {
		case stepEvidence && b.swap:
			name = "bound_progress_and_pet_swap"
		case stepEvidence:
			name = "bound_progress"
		case effectChanged && b.swap:
			name = "same_instance_effect_unattributed_and_pet_swap"
		case effectChanged:
			name = "same_instance_effect_unattributed"
		case b.swap:
			name = "pet_swap_without_bound_progress"
		}
		t.Run(name, func(t *testing.T) {
			if !b.sameFirst || b.f.run != f.run {
				t.Fatal("invalid next-slot instance")
			}
			switch name {
			case "bound_progress", "bound_progress_and_pet_swap":
				if !bound || !stepEvidence || b.swap != (name == "bound_progress_and_pet_swap") {
					t.Fatal("missing bound next-slot PC/footstep or inconsistent pet swap")
				}
			case "same_instance_effect_unattributed", "same_instance_effect_unattributed_and_pet_swap":
				if !bound || stepEvidence || !effectChanged || b.swap != (name == "same_instance_effect_unattributed_and_pet_swap") {
					t.Fatal("missing unattributed position/event effect or inconsistent pet swap")
				}
			case "pet_swap_without_bound_progress", "no_bound_progress_no_pet_swap":
				if stepEvidence || b.f.moved || b.eventsChanged || b.swap != (name == "pet_swap_without_bound_progress") {
					t.Fatal("no-progress leaf has a PC/footstep, position/event change or inconsistent pet swap")
				}
			default:
				t.Fatal("unknown same-instance next-slot classification")
			}
		})
	})
}
