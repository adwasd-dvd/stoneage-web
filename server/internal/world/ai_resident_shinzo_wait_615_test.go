package world

import (
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
)

// #615 A / #2570: pairing readiness and monopolizing the resident's turn
// are different questions. Five village arms; the extra World inside
// both_ready is an independent boss-entry regression, not a skipped journey.
func TestResidentShinzoWaitYieldsForOwnLevel615(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" || os.Getenv("STONEAGE_TEST_DATA") == "" || os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA") == "" {
		t.Skip("requires the original, fishing expansion and script library fixtures")
	}
	for _, tc := range []struct {
		name                string
		level               int
		peerCaves, ordinary bool
	}{
		{"underlevel_peer_missing_cave", MaxLevel - 1, false, false},
		{"underlevel_peer_four_caves_done", MaxLevel - 1, true, false},
		{"maxlevel_peer_missing_cave", MaxLevel, false, false},
		{"both_ready", MaxLevel, true, false},
		{"ordinary_four_caves_done", MaxLevel - 1, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runShinzoWait615(t, path, tc.level, tc.peerCaves, tc.ordinary, false)
			if tc.name == "both_ready" {
				t.Run("native_two_person_frog_entry", func(t *testing.T) {
					runShinzoWait615(t, path, MaxLevel, true, false, true)
				})
			}
		})
	}
}

func runShinzoWait615(t *testing.T, path string, level int, peerCaves, ordinary, bossEntry bool) {
	t.Helper()
	w, _, g := trainingCampaignTestWorld(t)
	w.Do(func() {
		clock := w.now
		start := clock()
		now := start
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Error(err)
			return
		}
		for _, p := range w.aiActors.profiles {
			p.suspended = true
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		w.EnableMMTrainingCampaign()
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.rnd = rand.New(rand.NewPCG(6152570, 1))
		if len(w.aiActors.profiles) < aiCompanionProfiles+3 || w.aiActors.pilot != nil || !w.aiActors.petFirstCampaign || !w.aiActors.fixedLevelingCampaign || w.Rules.EncounterRate <= 0 {
			t.Error("fixture: native scheduler, both campaign switches and real encounters required")
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		if ordinary {
			p = w.aiActors.profiles[aiCompanionProfiles+1]
		}
		q := w.aiActors.profiles[aiCompanionProfiles+2]
		floor, x, y, ox, oy := fishingVillage, 61, 56, 66, 82
		if bossEntry {
			floor, x, y, ox, oy = 30605, 7, 10, 7, 10 // same native checkpoint as MMShinzoRetry
		}
		if mapFloor := w.game.Floors[floor]; mapFloor == nil || !w.game.Tiles.Walkable(mapFloor, x, y) || !w.game.Tiles.Walkable(mapFloor, ox, oy) {
			t.Error("fixture: missing the frozen village or boss cells")
			return
		}
		e, o := w.placeAIActor(p, floor, x, y), w.placeAIActor(q, floor, ox, oy)
		if e == nil || o == nil || e == o || e.aiActor != p || o.aiActor != q || p.entity != e || q.entity != o ||
			residentCampaignProfile(e) == ordinary || !residentCampaignProfile(o) {
			t.Error("fixture: wrong or missing resident identities")
			return
		}
		if g.Battle == nil || g.Battle.Enemies[1] == nil || g.Battle.Temps[g.Battle.Enemies[1].TempNo] == nil {
			t.Error("fixture: missing native starter definition")
			return
		}
		for _, m := range []*entity{e, o} {
			m.char.Level, m.char.Trans, m.char.Points, m.char.Exp = MaxLevel, 0, 0, 0
			m.char.Charm, m.char.Gold = 100, 50000
			// Same native starter, carried bag and health; no training/quest
			// intent, route, task handle, receipt, cooldown or party is seeded.
			m.char.Vital, m.char.Str, m.char.Tgh, m.char.Dex = 100, 100, 100, 100
			if bossEntry {
				// Build for surviving the opening turn, not winning solo.
				// The native risk precondition below still has to reject solo.
				m.char.Vital, m.char.Str, m.char.Tgh, m.char.Dex = 200, 10, 200, 20
			}
			m.inv = &inventory{}
			m.pets = parsePets("")
			pet := w.petFromEnemy(g.Battle.Enemies[1])
			pet.Owner = m.char.ID
			m.pets.Pets[0], m.pets.Battle = pet, 0
			m.char.HP, m.char.MP = w.maxHPMP(m)
			m.setEventDone(4)
			for _, event := range transNeedEvents {
				if m != o || peerCaves || event != 46 {
					m.setEventDone(event)
				}
			}
			if bossEntry {
				if g.Items[19622] == nil || w.addItem(m.inv, w.newItem(g.Items[19622])) < 0 {
					t.Error("fixture: missing the native bead")
					return
				}
				// Isolate the frog entry from original-pet binding in this trial.
				// These starters are not bound MM trainees or blessing recipients.
				m.aiActor.mmCareOnly = true
				m.setEventNow(69)
			}
		}
		e.char.Level = level
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if kingGateIncomplete(e) || kingGateIncomplete(o) == peerCaves || !o.eventDone(39) || !o.eventDone(40) || !o.eventDone(42) || o.eventDone(46) != peerCaves ||
			e.party != nil || o.party != nil || e.busy() || o.busy() || w.belowEncounterHP(e, 75) || w.belowEncounterHP(o, 75) || shinzoWait615PetNeedsFood(w, e) || shinzoWait615PetNeedsFood(w, o) || e.eventNow(69) != bossEntry || o.eventNow(69) != bossEntry || e.eventDone(70) || o.eventDone(70) {
			t.Error("fixture: wrong native events, independent availability or health")
			return
		}
		if !bossEntry && w.fishingTrainingTransport() == nil {
			t.Error("fixture: missing native training transport; do not interpret no progress")
			return
		}
		wantSelf, wantPeer := !ordinary && level == MaxLevel, peerCaves
		if w.shinzoParticipant(e) != wantSelf || w.shinzoParticipant(o) != wantPeer || (w.shinzoPartner(e) == o) != (wantSelf && wantPeer) {
			t.Error("fixture: own and peer eligibility changed; not a wait-policy sample")
			return
		}
		// Release the second resident at the following normal decision slot,
		// not for the entire window. First dispatch is uniquely attributable.
		p.suspended, p.nextStep = false, start
		q.suspended, q.nextStep = false, start.Add(residentStepGap)
		const peerWait = "等同伴完成四洞"
		if p.goal == peerWait {
			t.Error("fixture: stale peer wait before the first resident decision")
			return
		}
		pulse := func() (waits bool, actorFrame shinzoWait615Frame, trainingAdvance bool) {
			w.tickAIActors()
			// Attribute the wait to this dispatch, before another executor runs.
			waits, actorFrame = p.goal == peerWait, readShinzoWait615(w, e)
			w.tickConfiguredFieldRecovery()
			trainBefore := readShinzoTraining615(w, e)
			w.tickPlayerAssistTasks()
			trainingAdvance = trainBefore.advancedTo(readShinzoTraining615(w, e))
			w.tickHumanStayEncounters()
			return
		}
		before := readShinzoWait615(w, e)
		peerBefore := readShinzoWait615(w, o)
		if now.Before(w.aiActors.nextTick) {
			t.Error("fixture: initial clock missed the native scheduler slot")
			return
		}
		steps := w.aiActors.nativeSteps
		if bossEntry {
			boss := w.shinzoNPC(floor)
			if boss == nil || !w.npcEnemyValid(boss) || w.guardAttackRisk(e, boss, boss.name) == "" ||
				w.partyCandidate(o, e) != e || w.shinzoLeg(e) != shinzoBoss || !w.residentSharedAssistProgram(w.importedAssistRoutes[shinzoBoss].program) {
				t.Error("fixture: missing route, risky native boss or independently eligible pair")
				return
			}
			pulse()
			if w.aiActors.nativeSteps != steps+1 || e.fight == nil || o.fight == nil || e.fight.room == nil || e.fight.room != o.fight.room || e.fight.room.npc != boss ||
				len(e.fight.room.members) != 2 || e.fight.room.members[0] != e || e.fight.room.members[1] != o || e.party == nil || o.party != e.party {
				t.Error("native first decision did not start the same real two-person frog fight")
				return
			}
			room, party := e.fight.room, e.party
			me, other := e.fight, o.fight
			meSlot, otherSlot := me.slot, other.slot
			turn := room.turn
			uncharged := func() bool {
				return before.noRouteCharge(w, e) && peerBefore.noRouteCharge(w, o) &&
					w.countItem(e, 19622) == 1 && w.countItem(o, 19622) == 1
			}
			stillPaired := func() bool {
				return p.entity == e && q.entity == o && e.aiActor == p && o.aiActor == q &&
					e.party == party && o.party == party && party.leader() == e && party.slots[1] == o &&
					e.fight == me && o.fight == other && me.room == room && other.room == room &&
					me.b == room.b && other.b == room.b && me.slot == meSlot && other.slot == otherSlot && meSlot != otherSlot &&
					room.npc == boss && len(room.members) == 2 && room.members[0] == e && room.members[1] == o
			}
			if !stillPaired() || !uncharged() {
				t.Error("pair entry changed resident/party/fight binding, gold, fares or beads")
				return
			}
			// The next pacing tick may precede a real battle tick. Visit the
			// native scheduler slots in order; require the original room to
			// resolve its next turn, not just the clock or scheduler to move.
			battleDue := w.aiActors.nextBattleTick
			if !battleDue.After(start) || battleDue.After(start.Add(2*time.Minute)) {
				t.Error("fixture: no bounded next native battle tick")
				return
			}
			for {
				next := w.aiActors.nextTick
				if !next.After(now) || next.After(battleDue) {
					t.Error("fixture: could not reach the reserved battle tick through native slots")
					return
				}
				now = next
				pulse()
				if e.fight == nil && o.fight == nil {
					t.Error("both fights cleared: no independently bound settlement; not continued co-battle")
					return
				}
				if !stillPaired() || !uncharged() || w.aiActors.nativeSteps != steps+1 {
					t.Error("subsequent native tick split/restarted the pair, dispatched a solo step or changed gold, fares or beads")
					return
				}
				if now.Equal(battleDue) {
					if !w.aiActors.nextBattleTick.After(now) || room.turn != turn+1 {
						t.Error("original two-person frog room did not resolve exactly one subsequent native turn")
					}
					break
				}
				if room.turn != turn || w.aiActors.nextBattleTick != battleDue {
					t.Error("unexpected early frog turn or changed battle deadline before its native tick")
					return
				}
			}
			return
		}

		waits, actorFrame, trainingAdvance := pulse()
		if w.aiActors.nativeSteps != steps+1 || !p.nextStep.After(start) || q.nextStep.Before(start.Add(residentStepGap)) {
			t.Error("fixture: first observation was not the focal resident's uniquely due natural decision")
			return
		}
		first := readShinzoWait615(w, e)
		if wantSelf {
			if !wantPeer && (!waits || actorFrame != before || first != before || e.party != nil) {
				t.Error("eligible self, peer missing 46: expected the first wait to be real and side-effect free")
			}
			if wantPeer && (waits || e.party != nil || first.fares != before.fares || e.eventDone(69) || e.eventNow(70)) {
				t.Error("fully eligible village pair waited for caves, bypassed preparation or consumed a fare on first decision")
			}
			return // One decision only; this does not bless waiting forever.
		}
		if waits {
			t.Errorf("first effective decision: ineligible resident entered the peer wait (peer caves complete=%t, ordinary=%t)", peerCaves, ordinary)
			// Separate observation: neither an endpoint change nor later XP
			// cancels the scheduling error. Continue and test progress anyway.
			if actorFrame != before || first != before {
				t.Errorf("first peer wait also changed the observed frame (native_changed=%t, full_pulse_changed=%t)", actorFrame != before, first != before)
			} else {
				t.Log("first peer wait consumed the decision with no observed frame effect")
			}
		}
		// A changed goal, partner lookup, movement alone or a fight handle
		// cannot pass. Require a real credited settlement or bound preparation.
		previous := before
		for until := start.Add(2 * time.Minute); ; {
			after := readShinzoWait615(w, e)
			if e.aiActor != p || p.entity != e || e.char.Trans != 0 || kingGateIncomplete(e) || !e.eventDone(4) ||
				e.eventNow(69) || e.eventDone(69) || e.eventNow(70) || e.eventDone(70) ||
				w.hasItem(e, 19621) || w.hasItem(e, 19622) || w.hasItem(e, 19623) || e.party != nil && e.party == o.party {
				t.Error("eligibility bypass or lost original resident/cave progression")
				return
			}
			if after.fares != before.fares {
				t.Error("used or bought a Shinzo-route feather instead of a free progress witness")
				return
			}
			if after.xpAt.After(before.xpAt) && !after.xpAt.Before(start) && after.battleXP > 0 && (after.exp > before.exp || after.level > before.level) {
				t.Logf("character XP settlement: %+d, level %d to %d", after.battleXP, before.level, after.level)
				return
			}
			if trainingAdvance && previous.pos != after.pos {
				t.Log("same assist training step completed (not XP)")
				return
			}
			if shinzoWait615NativeProgress(w, e, now, previous, after) {
				t.Log("native training route or free landing advanced (not XP)")
				return
			}
			if next := w.aiActors.nextTick; next.After(now) && !next.After(until) {
				previous, now = after, next
				_, _, trainingAdvance = pulse()
				continue
			}
			t.Errorf("no credited XP or bound training preparation within the fixed window (first wait=%t, final level=%d exp=%d gold_delta=%d)", waits, after.level, after.exp, after.gold-before.gold)
			return
		}
	})
	if w.Panics() != 0 {
		t.Fatal("native scheduler case did not complete without World panics")
	}
}

type shinzoWait615Frame struct {
	pos, fares                  [3]int
	level, exp, gold, battleXP  int
	end, active, bag            string
	xpAt                        time.Time
	fight                       *fight
	party                       *party
	assist                      *residentSharedAssist
	route                       *residentDungeonRoute
	assistTask                  *playerAssistTask
	training                    *playerAssistTraining
	assistStep, routeCursor     int
	routePath                   *aiWaypoint
	routeAt, routeNext, routeTo aiWaypoint
}

func readShinzoWait615(w *World, e *entity) shinzoWait615Frame {
	r := e.aiActor.resident
	f := shinzoWait615Frame{
		pos: [3]int{e.floor, e.x, e.y}, fares: [3]int{w.countItem(e, 13062), w.countItem(e, 13065), w.countItem(e, 13045)},
		level: e.char.Level, exp: e.char.Exp, gold: e.char.Gold, end: e.char.EndEvents, active: e.char.NowEvents,
		bag: e.inv.String(), xpAt: r.lastXPAt, battleXP: r.lastBattleXP, fight: e.fight, party: e.party,
		assist: r.sharedAssist, route: r.trainingRoute, routeCursor: r.trainingRouteStep,
	}
	f.assistTask = e.assistTask
	if f.assistTask != nil {
		f.training = f.assistTask.training
		if f.training != nil {
			f.assistStep = f.training.step
		}
	}
	if path := r.trainingWaypoints; f.route != nil && f.routeCursor >= 0 && f.routeCursor < len(path) {
		f.routePath, f.routeAt = &path[0], path[f.routeCursor]
		if f.routeCursor+1 < len(path) {
			f.routeNext = path[f.routeCursor+1]
		}
		f.routeTo = r.destination
	}
	return f
}

func shinzoWait615PetNeedsFood(w *World, e *entity) bool {
	p, _ := w.residentPetNeedingFood(e)
	return p != nil
}

func (f shinzoWait615Frame) noRouteCharge(w *World, e *entity) bool {
	return e.char.Gold == f.gold && readShinzoWait615(w, e).fares == f.fares
}

// Treat handles as identities only. Purpose, segment, cursor and expected
// effect are copied before execution; no prior-frame value is reread through
// a task or training pointer after a tick.
type shinzoTraining615Frame struct {
	hold                      *residentSharedAssist
	task                      *playerAssistTask
	training                  *playerAssistTraining
	goal                      *assistGoalRun
	route                     *activities.NativeRoute
	id, hash                  string
	floor, step, segment, end int
	anchor                    aiWaypoint
	pos, landing              [3]int
	walk                      aiWaypoint
	walkStep, warpStep        bool
}

func readShinzoTraining615(w *World, e *entity) shinzoTraining615Frame {
	hold, task := e.aiActor.resident.sharedAssist, e.assistTask
	if hold == nil || hold.closed || hold.entity != e || task == nil || hold.task != task || task.state != "running" || task.kind != assistKindTraining || task.training == nil {
		return shinzoTraining615Frame{}
	}
	t := task.training
	d := t.destination
	// Only a strict cursor is an unambiguous witness here. The non-strict
	// executor may pick a nearer cursor before its action; leave it unproved.
	if d.craft != nil || d.script == nil || playerAssistTransport(d) || !t.strictOrder ||
		t.goal != nil && (t.goal.cond.Catch != nil || t.goal.cond.Item != nil) {
		return shinzoTraining615Frame{}
	}
	area := w.game.Battle.AreaAt(d.floor, d.anchor.x, d.anchor.y)
	if area == nil || area.ProbMax <= 0 || area.Index != d.script.Destination.Encounter {
		return shinzoTraining615Frame{}
	}
	f := shinzoTraining615Frame{hold: hold, task: task, training: t, goal: t.goal, route: d.script,
		id: task.start.ID, hash: assistPlanRouteHash(d), floor: d.floor, anchor: d.anchor,
		step: t.step, pos: [3]int{e.floor, e.x, e.y}, end: len(d.script.Steps)}
	if len(t.chain) != 0 {
		f.segment = -1
		for i, part := range t.chain {
			if f.step < part.endStep {
				f.segment, f.end = i, part.endStep
				break
			}
		}
	}
	if f.step < 0 || f.step >= f.end || f.step >= len(d.script.Steps) {
		return f // endpoint may still attest the cursor, not supply a next action
	}
	step := assistWalkTarget(d.script.Steps[f.step])
	if step.Floor != e.floor {
		return f
	}
	switch step.Action {
	case activities.RouteWalk:
		f.walk = nativeRouteWaypoint(step)
		f.walkStep = !f.walk.reached(e.x, e.y)
	case activities.RouteWarp:
		warp, ok := w.game.WarpAt(step.Floor, step.At[0], step.At[1])
		if ok && warp.Free == "" && warp.ToFloor == step.To {
			f.warpStep, f.landing = true, [3]int{warp.ToFloor, warp.ToX, warp.ToY}
		}
	}
	return f
}

func (f shinzoTraining615Frame) advancedTo(next shinzoTraining615Frame) bool {
	if f.task == nil || f.hash == "" || f.id == "" || f.hold != next.hold || f.task != next.task || f.training != next.training || f.goal != next.goal ||
		f.route != next.route || f.id != next.id || f.hash != next.hash || f.floor != next.floor || f.anchor != next.anchor ||
		f.segment != next.segment || f.end != next.end || f.step < 0 || next.step != f.step+1 || f.pos == next.pos {
		return false
	}
	return f.walkStep && next.pos[0] == f.pos[0] && f.walk.reached(next.pos[1], next.pos[2]) || f.warpStep && next.pos == f.landing
}

func shinzoWait615NativeProgress(w *World, e *entity, now time.Time, from, to shinzoWait615Frame) bool {
	if from.pos == to.pos {
		return false
	}
	// A native dungeon approach advances from an already reached route
	// point to the next target. Do not credit a recovery skip or re-anchor.
	if from.route != nil && from.route == to.route && from.routePath != nil && from.routePath == to.routePath &&
		to.routeCursor == from.routeCursor+1 && from.routeAt.exitFloor == 0 && from.routeAt.reached(from.pos[1], from.pos[2]) &&
		from.routeNext == to.routeAt && to.routeTo == to.routeAt && from.assistTask == nil && to.assistTask == nil {
		return true
	}
	ride := e.aiActor.resident.trainingRide
	r := ride.stops[ride.last]
	// Creditable preparation, not experience: a free native ride actually
	// landed at its recorded stop, in a still-admissible encounter region.
	if r == nil || !r.at.Equal(now) || r.floor != to.pos[0] || from.pos[0] != fishingVillage || to.pos[0] == fishingVillage ||
		from.gold != to.gold || from.fares != to.fares {
		return false
	}
	for _, stop := range trainingTransportStops {
		if stop.name != ride.last {
			continue
		}
		landing, ok := w.trainingTransportLanding(stop)
		return ok && to.pos == [3]int{landing.floor, landing.x, landing.y} && w.residentTrainingSpotAllowed(e, w.trainingTransportArea(landing))
	}
	return false
}
