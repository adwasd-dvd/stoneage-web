package world

import (
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"
)

// Only the starting state is injected. Neither the ranker nor a script is
// called from the fixture; both must be reached through stepAIActors.
func TestResidentRebirthDispatch615(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the native activity catalog used by the isolated world")
	}
	const missingCave = 46
	for _, tc := range []struct {
		name                     string
		level, missing           int
		village, held, qualifies bool
	}{
		{"hekisei_wait_held", 120, missingCave, true, true, false},
		{"hekisei_wait_released", 120, missingCave, true, false, false},
		{"hekisei_below_personal_plan", 119, missingCave, true, false, false},
		{"king_gate_missing_hekisei", 120, missingCave, false, false, false},
		{"king_gate_below_native_minimum", 79, 0, false, false, false},
		{"king_gate_eligible", 120, 0, false, false, true},
		{"king_gate_five_of_six_missing_brothers", 120, 31, false, false, true},
		{"king_gate_eligible_below_personal_plan", 119, 0, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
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
				t.Logf("initial level=%d target=%d quests=%d native=%d refusal=%q", tc.level, residentRebirthTarget(e), residentLedgerQuestsDone(e), status, why)
				if (status == 0) != tc.qualifies || (why == "") != tc.qualifies || tc.missing == missingCave && !strings.Contains(why, "碧青") {
					t.Errorf("unexpected qualification at fixture start: %d %q", status, why)
					return
				}
				p.nextStep, p.pacedStep, e.stepTokens = now, now, StepBurst
				start := now
				var sawKingStart, logNext bool
				observeRelease := tc.name == "hekisei_wait_released"
				observeHold := tc.name == "hekisei_wait_held"
				release := release615Trace{firstDecision: -1, dispatched: -1, next: -1}
				runIDs := map[*residentScriptRun]int{}
				if observeRelease || observeHold {
					if r.intent.Ranking != nil || r.script != nil || e.assistTask != nil || r.sharedAssist != nil ||
						r.training.gateHoldState != residentGateStateOf(e) || !r.nextIntent.IsZero() && now.Before(r.nextIntent) {
						t.Error("invalid first decision: preexisting work, intent cooldown or lineup mismatch")
						return
					}
				}
				for tick := 0; tick < 160 && now.Sub(start) < 4*time.Minute; tick++ {
					beforeRank, priorRun := r.intent.Ranking, r.script
					beforeFloor, beforeX, beforeY, beforeGold := e.floor, e.x, e.y, e.char.Gold
					beforeSteps, beforeCount := w.aiActors.nativeSteps, e.char.Trans
					beforeNow46, beforeDone46 := e.eventNow(46), e.eventDone(46)
					watch := observeRelease || observeHold && tick == 0
					var before dispatch615WorldFrame
					if watch {
						before = readDispatch615Frame(w, e)
					}
					w.stepAIActors(now, true, false, false)
					if watch {
						after := readDispatch615Frame(w, e)
						frame := dispatch615Between(e, now, before, after, runIDs)
						if tick == 0 || frame.decision || frame.newRun || frame.otherOwner || before.battle != after.battle || release.dispatched >= 0 && release.next < 0 {
							t.Logf("evidence tick=%d outer=%t decision=%t intent=%q new_run=%t start=%t owner=%q next_effect=%t/%t/%t slot=%d→%d hold_match=%t→%t bounces=%d→%d due=%t trans=%d→%d",
								tick, frame.outer, frame.decision, frame.selected, frame.newRun, frame.started, frame.owner,
								frame.pcAdvanced, frame.tracedWalk, frame.eventAdvanced, before.battle, after.battle, before.holdMatches, after.holdMatches,
								before.bounces, after.bounces, !now.Before(before.gateDue), before.trans, after.trans)
						}
						if tick == 0 && observeHold {
							// A hold-specific footprint with the native rest delay, intact bounce and no task ownership.
							if !now.Before(before.gateDue) && before.bounces > 0 {
								t.Error("held arm entered at or after the gate deadline")
							}
							if !frame.outer || frame.decision || before.ranking != after.ranking || frame.owner != "" ||
								!after.holdMatches || frame.lineupChanged || before.bounces != after.bounces ||
								before.pos != after.pos || !p.nextStep.Equal(now.Add(time.Duration(12+r.index%7)*time.Second)) {
								t.Error("held_first_step_not_distinct: expected unchanged lineup/position and the native layover delay, before ranking; see first frame")
							}
						}
						if observeRelease {
							if tick == 0 && (now.Before(before.gateDue) || !before.holdMatches) {
								t.Error("invalid deadline-only release fixture: not due or lineup already mismatched")
							}
							release.observe(tick, frame)
						}
					}
					bid := residentSelectedBid(r.intent)
					picked, active, pc := bid.Quest+"/"+bid.Script, "", -1
					hekiseiCandidate, kingCandidate := false, false
					if ranking := r.intent.Ranking; ranking != nil {
						for _, b := range ranking {
							hekiseiCandidate = hekiseiCandidate || b.Quest == "hekisei-cave" || b.Script == residentHekiseiScript.ID
							kingCandidate = kingCandidate || b.Script == residentRebirthScript.ID
						}
					}
					if r.script != nil {
						active, pc = r.script.entryID+"/"+r.script.activityID, r.script.pc
						sawKingStart = sawKingStart || r.script.entryID == residentRebirthScript.ID
					}
					ranked := beforeRank != r.intent.Ranking
					changed := ranked || priorRun != r.script || e.char.Trans != beforeCount || beforeNow46 != e.eventNow(46) || beforeDone46 != e.eventDone(46)
					if tick < 2 || changed || logNext {
						t.Logf("tick=%d elapsed=%s outer=%d waiting=%t rank=%t candidates_46_king=%t/%t picked=%q active=%q pc=%d goal=%q moved=%t gold_change=%d event46=%t/%t trans=%d",
							tick, now.Sub(start), w.aiActors.nativeSteps-beforeSteps, trainingWaitStatus(e, now) != nil && r.training.gateLayover, ranked, hekiseiCandidate, kingCandidate, picked, active, pc, p.goal,
							e.floor != beforeFloor || e.x != beforeX || e.y != beforeY, e.char.Gold-beforeGold, e.eventNow(46), e.eventDone(46), e.char.Trans)
					}
					logNext = changed
					if tick == 0 && tc.held && (w.aiActors.nativeSteps == beforeSteps || ranked || r.script != nil || p.goal != "在村内准备，等待合适的练级路线") {
						t.Error("expected the authentic village hold to consume the first step before ranking")
					}
					if !tc.qualifies && (kingCandidate || sawKingStart || e.char.Trans != 0) {
						t.Error("ineligible resident offered or executed character rebirth")
						return
					}
					if e.char.Trans > 0 || tc.village && tick >= 15 && (!observeRelease || release.dispatched < 0 || release.next >= 0 || tick >= 31) {
						break
					}
					now = now.Add(time.Second)
					if p.nextStep.After(now) {
						now = p.nextStep
					}
				}
				if observeRelease {
					if result := release.result(); result != "verified" {
						t.Errorf("release/%s: first_decision=%d selected=%q dispatch=%d next=%d first_outer=%t changed_lineup_before_decision=%t owner=%q; do not infer a winner from rank or waiting text",
							result, release.firstDecision, release.selected, release.dispatched, release.next, release.firstOuter, release.changedLineup, release.owner)
					}
				}
				if tc.qualifies && tc.level >= 120 && (!sawKingStart || e.char.Trans != 1) {
					t.Errorf("eligible at the king's gate but did not start and settle natively: started=%t trans=%d", sawKingStart, e.char.Trans)
				}
			})
		})
	}
}

// This adapter only samples existing state; in particular it does not call
// residentGateHeld (which can clear bounce/script state or stop a script).
type dispatch615WorldFrame struct {
	nativeSteps, ruleDecisions uint64
	battle, petLevel, petCap   int
	bounces, trans             int
	pet                        *Pet
	holdMatches                bool
	gateDue                    time.Time
	pos                        assistRoutePoint
	eventNow, eventDone        bool
	ranking                    *[13]residentBid
	run                        *residentScriptRun
	assist                     *residentSharedAssist
	prep                       *residentActivityReturn
	pc, traceLen, seq          int
	traceTail                  assistRouteMove
}

func readDispatch615Frame(w *World, e *entity) dispatch615WorldFrame {
	p, r := e.aiActor, e.aiActor.resident
	gate := residentGateStateOf(e)
	f := dispatch615WorldFrame{
		nativeSteps: w.aiActors.nativeSteps, ruleDecisions: w.aiActors.ruleDecisions,
		battle: gate.battle, petLevel: gate.petLevel, petCap: gate.petLimit, pet: w.petAt(e, gate.battle), bounces: r.training.gateBounces, trans: e.char.Trans,
		holdMatches: r.training.gateHoldState == gate, gateDue: r.training.gateRecheck,
		pos: assistRoutePoint{e.floor, e.x, e.y}, eventNow: e.eventNow(46), eventDone: e.eventDone(46),
		ranking: r.intent.Ranking, run: r.script, assist: r.sharedAssist,
	}
	if r.prepTrip != nil {
		f.prep = r.prepTrip.after
	}
	if f.run != nil {
		f.pc, f.traceLen = f.run.pc, len(f.run.assistTrace)
		if f.traceLen > 0 {
			f.traceTail = f.run.assistTrace[f.traceLen-1]
		}
	}
	if len(p.history) != 0 {
		f.seq = p.history[len(p.history)-1].Seq
	}
	return f
}

func dispatch615Between(e *entity, now time.Time, before, after dispatch615WorldFrame, ids map[*residentScriptRun]int) release615Frame {
	p, r := e.aiActor, e.aiActor.resident
	f := release615Frame{
		outer:         after.nativeSteps == before.nativeSteps+1,
		decision:      after.ruleDecisions > before.ruleDecisions && after.ranking != nil && before.ranking != after.ranking,
		lineupChanged: before.battle != after.battle || before.pet != after.pet || before.petLevel != after.petLevel || before.petCap != after.petCap,
		moved:         before.pos != after.pos,
	}
	selected := residentSelectedBid(r.intent)
	f.liveQuest = selected.Quest
	if f.decision {
		f.selected = selected.Goal
		if selected.Quest != "" {
			f.selected = selected.Quest
		}
	}
	if run := after.run; run != nil {
		if ids[run] == 0 {
			ids[run] = len(ids) + 1
		}
		f.run, f.activity, f.owner = ids[run], run.activityID, run.entryID
		f.newRun = run != before.run && run.entryAt.Equal(now)
		// A typed new run and the matching, newly appended start record must agree.
		if f.newRun && run.script != nil {
			if program := run.script; program.ID == run.entryID {
				title := program.Title
				if program.Purpose != "" {
					title += " · " + program.Purpose
				}
				for _, h := range p.history {
					if h.Seq > before.seq && h.At == now.Unix() && h.Kind == "脚本开始" && h.Text == title {
						f.started = true
					}
				}
			}
		}
		if run == before.run && before.assist == nil && after.assist == nil && e.assistTask == nil {
			f.pcAdvanced = after.pc > before.pc
			f.tracedWalk = f.moved && after.traceLen > 0 && (before.traceLen != after.traceLen || before.traceTail != after.traceTail) &&
				after.traceTail.From == before.pos && after.traceTail.To == after.pos
			f.eventAdvanced = !before.eventNow && after.eventNow || !before.eventDone && after.eventDone
		}
	}
	if run := after.assist; run != nil && run != before.assist && run.entity == e && run.task != nil && e.assistTask == run.task {
		f.otherOwner, f.owner = true, "assist:"+run.id
		if next := run.afterSupply; next != nil && next.entity == e && next.id == "hekisei-cave" {
			f.preparing = true
		}
	}
	if after.prep != nil && after.prep != before.prep && after.prep.entity == e && after.prep.id == "hekisei-cave" {
		f.preparing = true
	}
	return f
}

// BEGIN release615 trace (standalone synthetic tests use this exact section).
type release615Frame struct {
	outer, decision, lineupChanged       bool
	selected, liveQuest, activity, owner string
	run                                  int
	newRun, started, otherOwner          bool
	preparing, moved                     bool
	pcAdvanced, tracedWalk               bool
	eventAdvanced                        bool
}

type release615Trace struct {
	firstDecision, dispatched, next  int
	outer, firstOuter, changedLineup bool
	selected, owner, failure         string
	selectedTarget, sawUnboundAction bool
	run                              int
}

func (s *release615Trace) observe(tick int, f release615Frame) {
	if tick == 0 {
		s.firstOuter = f.outer
	}
	if s.firstDecision < 0 {
		s.changedLineup = s.changedLineup || f.lineupChanged
	}
	if !f.outer || s.next >= 0 || s.failure != "" {
		return
	}
	s.outer = true
	if f.decision {
		if s.firstDecision < 0 {
			s.firstDecision, s.selected = tick, f.selected
		}
		s.selectedTarget = f.selected == "hekisei-cave"
	}
	if s.dispatched >= 0 {
		s.next = tick
		if f.run != s.run || f.activity != "hekisei-cave" || f.otherOwner {
			s.failure = "original_run_missing_or_replaced"
		} else if !(f.pcAdvanced || f.tracedWalk || f.eventAdvanced) {
			s.failure = "next_native_slot_without_bound_progress"
		}
		return
	}
	if f.preparing {
		s.owner, s.failure = f.owner, "bound_preparation_not_cave_dispatch"
		return
	}
	if f.newRun && f.started {
		s.owner = f.owner
		if f.activity != "hekisei-cave" || f.otherOwner {
			s.failure = "alternate_owner_dispatched"
		} else if !s.selectedTarget || f.liveQuest != "hekisei-cave" {
			s.failure = "cave_dispatched_without_observed_selection"
		} else {
			s.run, s.dispatched = f.run, tick
		}
	} else if f.otherOwner {
		s.owner, s.failure = f.owner, "alternate_owner_dispatched"
	} else if f.moved || f.newRun {
		s.sawUnboundAction = true
	}
}

func (s *release615Trace) result() string {
	switch {
	case s.failure != "":
		return s.failure
	case !s.outer:
		return "no_native_slot"
	case !s.firstOuter:
		return "first_ready_slot_not_observed"
	case s.changedLineup:
		return "lineup_changed_before_or_during_first_decision"
	case s.firstDecision < 0 && s.sawUnboundAction:
		return "unattributed_action_before_decision"
	case s.firstDecision < 0:
		return "native_slot_without_effective_decision"
	case s.firstDecision > 0 && s.dispatched >= 0:
		return "decision_not_on_first_ready_slot"
	case s.dispatched < 0 && s.sawUnboundAction:
		return "intent_but_only_unattributed_action"
	case s.dispatched < 0:
		return "intent_without_dispatch"
	case s.next < 0:
		return "no_next_native_slot"
	default:
		return "verified"
	}
}

func TestResidentReleaseEvidence615(t *testing.T) {
	idle := make([]release615Frame, 16)
	pick := release615Frame{outer: true, decision: true, selected: "hekisei-cave"}
	intentOnly := make([]release615Frame, 16)
	intentOnly[0] = pick
	for i := 1; i < len(intentOnly); i++ {
		intentOnly[i].outer = true
	}
	start := release615Frame{outer: true, run: 1, activity: "hekisei-cave", owner: "native-hekisei-cave", started: true, newRun: true, liveQuest: "hekisei-cave"}
	for _, tt := range []struct {
		name, want string
		frames     []release615Frame
	}{
		{"zero_action_16", "no_native_slot", idle},
		{"already_entered_but_not_ranked", "native_slot_without_effective_decision", []release615Frame{{outer: true}}},
		{"intent_only_16", "intent_without_dispatch", intentOnly},
		{"only_move_no_bound_dispatch", "intent_but_only_unattributed_action", []release615Frame{pick, {outer: true, moved: true}}},
		{"lineup_changed_same_first_tick", "lineup_changed_before_or_during_first_decision", []release615Frame{{outer: true, decision: true, selected: "hekisei-cave", lineupChanged: true}}},
		{"other_script", "alternate_owner_dispatched", []release615Frame{pick, {outer: true, newRun: true, started: true, run: 2, activity: "yam", owner: "native-yam"}}},
		{"bound_supply_is_not_start", "bound_preparation_not_cave_dispatch", []release615Frame{pick, {outer: true, otherOwner: true, preparing: true}}},
		{"selection_replaced_before_start", "cave_dispatched_without_observed_selection", []release615Frame{pick, {outer: true, decision: true, selected: "yam"}, start}},
		{"start_without_selection", "cave_dispatched_without_observed_selection", []release615Frame{start}},
		{"later_ranking_does_not_prove_first_ready_slot", "decision_not_on_first_ready_slot", []release615Frame{{outer: true}, pick, start, {outer: true, run: 1, activity: "hekisei-cave", pcAdvanced: true}}},
		{"no_next_native_slot", "no_next_native_slot", []release615Frame{pick, start, {}}},
		{"replacement_same_activity", "original_run_missing_or_replaced", []release615Frame{pick, start, {outer: true, run: 2, activity: "hekisei-cave", eventAdvanced: true}}},
		{"no_progress_even_if_moves", "next_native_slot_without_bound_progress", []release615Frame{pick, start, {outer: true, run: 1, activity: "hekisei-cave", moved: true}}},
		{"next_slot_cannot_be_backfilled_by_later_movement", "next_native_slot_without_bound_progress", []release615Frame{pick, start, {outer: true, run: 1, activity: "hekisei-cave"}, {outer: true, run: 1, activity: "hekisei-cave", tracedWalk: true}}},
		{"same_run_next_effective_slot", "verified", []release615Frame{pick, start, {}, {outer: true, run: 1, activity: "hekisei-cave", eventAdvanced: true}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := release615Trace{firstDecision: -1, dispatched: -1, next: -1}
			for i, f := range tt.frames {
				got.observe(i, f)
			}
			if result := got.result(); result != tt.want {
				t.Fatalf("got %s, want %s (trace %+v)", result, tt.want, got)
			}
		})
	}
}

// END release615 trace.
