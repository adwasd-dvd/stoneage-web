package world

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"sa/server/internal/battle"
)

func TestResidentRestDoesNotScaleWithRosterIndex(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		now := w.now()
		w.now = func() time.Time { return now }
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableResidentPacing()
		if delay := w.residentRestDelay(63); delay > 10*time.Second || delay < 3*time.Second {
			t.Errorf("shared world rest deadline: %v", delay)
		}
		w.residentPace.resumeAt, w.residentPace.hostLimit = w.now(), ResidentMaxIdleSpeed
		if delay := w.residentRestDelay(63); delay > 3*time.Second || delay < 500*time.Millisecond {
			t.Errorf("empty world rest deadline: %v", delay)
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.resident.index, p.resident.returning = 63, true
		circuit := p.resident.circuit
		e := w.placeAIActor(p, circuit.homeFloor, circuit.home.x, circuit.home.y)
		exp := e.char.Exp
		w.stepAIActors(now, false, true, false)
		if p.resident.returning || p.goal != "rest" || p.nextStep.Sub(now) > 3*time.Second {
			t.Errorf("resident did not enter a bounded rest: %q, %v", p.goal, p.nextStep.Sub(now))
			return
		}
		now = now.Add(3 * time.Second)
		for range 20 {
			if e.floor != circuit.homeFloor {
				break
			}
			w.stepAIActors(now, false, true, false)
		}
		if e.floor != circuit.villageFloor || e.char.Exp != exp || p.resident.lastMoved.IsZero() {
			t.Errorf("expected native walk to village without experience gain, got floor %d exp %d", e.floor, e.char.Exp)
		}
	})
}

func TestEmptyBatchAdvancesResidentPartyBattle(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableResidentPacing()
		p, q := w.aiActors.profiles[aiCompanionProfiles], w.aiActors.profiles[aiCompanionProfiles+1]
		leader := w.placeAIActor(p, fishingElderHouse, 20, 16)
		member := w.placeAIActor(q, fishingElderHouse, 21, 16)
		w.attachCompanion(leader, q)
		enemy := game.Battle.Enemies[1]
		foe := battle.NewEnemy(battle.EnemySpec{Enemy: enemy, Temp: game.Battle.Temps[enemy.TempNo], Level: 1},
			battle.EnemySlot(0), game.Battle.Skills, w.rnd)
		foe.HP, foe.MaxHP = 10000, 10000
		w.startBattleWith(leader, []*battle.Fighter{foe}, nil, nil)
		if leader.fight == nil || member.fight == nil || member.fight.room != leader.fight.room {
			t.Error("residents did not start a battle together")
			return
		}
		room := leader.fight.room
		defer func() {
			if room.timer != nil {
				room.timer.Stop()
			}
		}()
		q.owner = &entity{}
		w.stepAIActors(w.now(), true, true, false)
		if room.turn != 0 {
			t.Error("a resident assigned to a human triggered fast battle resolution")
		}
		q.owner = leader
		for range 4 {
			w.stepAIActors(w.now(), true, true, false)
		}
		if room.turn != 4 || w.residentPace.battleRounds != 4 {
			t.Errorf("expected four native resident team rounds, got turn %d and count %d", room.turn, w.residentPace.battleRounds)
		}
	})
}

func TestResidentPacingSharesWorldWithJoiningHumans(t *testing.T) {
	w, db, _ := setup(t)
	first := newChar(t, db, "humanone", fishingVillage, 60, 60)
	second := newChar(t, db, "humantwo", fishingVillage, 60, 60)
	clients := []*fakeClient{{}, {}}
	now := time.Now()
	w.Do(func() {
		w.now = func() time.Time { return now }
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableResidentPacing()
		w.Rules.WalkSpeed, w.Rules.BattleSpeed = 3, 3
		if w.clientStepMs() != 87 || w.battleSpeedPct() != 300 {
			t.Error("player transport should send the 3x walking and battle settings")
		}
		w.tickAIActors()
	})
	if status := w.ResidentStatus(ResidentMaxIdleSpeed); status.Speed != 1 || status.Humans != 0 || len(status.Residents) == 0 {
		t.Fatalf("expected startup grace period with live residents, got %+v", status)
	} else if status.WalkSpeed != 3 || status.ResidentWalkSpeed != 1 || status.BattleSpeed != 3 || status.ExpRate != 1 {
		t.Fatalf("live game speed should be reported separately from resident pacing: %+v", status)
	}
	w.Do(func() {
		now = now.Add(residentIdleDelay)
		e := w.aiActors.profiles[aiCompanionProfiles].entity
		w.placeOnFloor(e, fishingElderHouse, 20, 16, 0)
		e.stepTokens, e.lastStep = 0, now
		e.aiActor.nextStep = now
		waiting := w.aiActors.profiles[aiCompanionProfiles+1]
		waiting.nextStep = now.Add(6 * time.Second)
		w.runResidentBatch(t.Context())
		if e.x == 20 && e.y == 16 {
			t.Error("resident did not take a native step with a batch movement token")
		}
		if !waiting.nextStep.Equal(now.Add(6 * time.Second)) {
			t.Error("the batch bypassed an explicit resident wait")
		}
	})
	if status := w.ResidentStatus(ResidentMaxIdleSpeed); status.Mode != "idle-batch" || status.AcceleratedTicks < 2 || status.Moves == 0 {
		t.Fatalf("AI did not accelerate in the empty world: %+v", status)
	}
	w.Enter(first, clients[0])
	w.Enter(second, clients[1])
	w.Do(func() {
		if w.aiActors.nextTick != now.Add(baseWalkStep) || w.aiActors.nextBattleTick.Sub(now) != 266666666*time.Nanosecond {
			t.Error("the first human must establish separate 1x walking and 3x battle deadlines")
		}
		ticks := w.residentPace.acceleratedTicks
		w.runResidentBatch(t.Context())
		if w.residentPace.acceleratedTicks != ticks {
			t.Error("fast slots ran with humans present")
		}
		e := w.aiActors.profiles[aiCompanionProfiles].entity
		e.stepTokens, e.lastStep = 0, now.Add(-50*time.Millisecond)
		if w.takeStepToken(e) {
			t.Error("a resident kept its accelerated step budget after a human joined")
		}
		now = now.Add(baseWalkStep)
		w.placeOnFloor(e, fishingElderHouse, 20, 16, 0)
		e.stepTokens = StepBurst
		e.aiActor.nextStep = now
		w.tickAIActors()
		if e.x == 20 && e.y == 16 {
			t.Error("resident did not take a native step out of the house")
		}
		if got := e.aiActor.nextStep.Sub(now); got != baseWalkStep {
			t.Errorf("moving resident next step is after %s, want base interval %s", got, baseWalkStep)
		}
		x, y := e.x, e.y
		now = now.Add(time.Duration(w.clientStepMs()) * time.Millisecond)
		w.tickAIActors()
		if e.x != x || e.y != y {
			t.Error("the resident took a second step at the faster player interval")
		}
		if w.aiActors.nextBattleTick.Sub(now) != 266666666*time.Nanosecond {
			t.Error("the faster battle scheduler failed to advance during the resident's walking cooldown")
		}
	})
	status := w.ResidentStatus(4)
	if status.ResidentWalkSpeed != 1 || status.BattleSpeed != 3 || status.Humans != 2 {
		t.Fatalf("expected independent walking and battle speeds with two players, got %+v", status)
	}
	if len(status.HumanPlayers) != 2 || !slices.ContainsFunc(status.HumanPlayers, func(p HumanPlayerStatus) bool {
		return p.Name == first.Name && p.Level == first.Level && p.Map != ""
	}) {
		t.Fatalf("expected the two human characters in the live list, got %+v", status.HumanPlayers)
	}
	w.Leave(int(first.ID), clients[0])
	w.Do(func() { now = now.Add(2 * residentIdleDelay) })
	if status := w.ResidentStatus(4); status.ResidentWalkSpeed != 1 || status.Mode != "shared" || status.Humans != 1 ||
		len(status.HumanPlayers) != 1 || status.HumanPlayers[0].Name != second.Name {
		t.Fatalf("the world accelerated with a player present: %+v", status)
	}
	w.Leave(int(second.ID), clients[1])
	w.Do(func() { now = now.Add(residentIdleDelay - time.Second) })
	if status := w.ResidentStatus(4); status.Speed != 1 || status.Humans != 0 || len(status.HumanPlayers) != 0 {
		t.Fatalf("disconnect grace period was skipped: %+v", status)
	}
	w.Do(func() { now = now.Add(time.Second) })
	if status := w.ResidentStatus(2); status.HostLimit != 2 || status.Mode != "idle-batch" {
		t.Fatalf("empty-world speed ignored CPU limit: %+v", status)
	}
}

func TestResidentTrainingWaitReportsChecksAndDeadline(t *testing.T) {
	now := time.Unix(200, 0)
	resident := &aiResident{}
	actor := &entity{aiActor: &aiActorProfile{resident: resident}}
	if trainingWaitStatus(actor, now) != nil {
		t.Fatal("resident is not waiting")
	}
	resident.training.gateLayover = true
	resident.training.gateRecheck = now.Add(45 * time.Second)
	resident.stall.lastAttempt = now
	resident.stall.key.Kind = "没有安全可达的训练路线"
	resident.stall.attempts[0] = residentStallAttempt{Direction: "查看练级入口", Result: "当前战宠条件不足"}
	resident.stall.count = 1
	wait := trainingWaitStatus(actor, now)
	if wait == nil || wait.Reason != resident.stall.key.Kind ||
		wait.RecheckAt != resident.training.gateRecheck.Unix() ||
		len(wait.Checks) != 1 || wait.Checks[0] != resident.stall.attempts[0] {
		t.Fatalf("unexpected training wait: %+v", wait)
	}
	resident.training.gateBounces = residentGateBounceMaxShift
	resident.training.gateRecheck = now.Add(12 * time.Minute)
	resident.training.gateProbe = now.Add(residentGateRecheck)
	if next := trainingWaitStatus(actor, now); next == nil || next.RecheckAt != resident.training.gateProbe.Unix() {
		t.Errorf("wanted next route check, not the end of the gate hold: %+v", next)
	}
	resident.training.gateLayover = false
	actor.char.Exp++
	if trainingWaitStatus(actor, now) != nil {
		t.Fatal("experience progress should clear the displayed stall")
	}
}

// Admission uses synthetic profiles and no live entities. Run on the test
// goroutine so World.safe cannot hide a panic or intercept a failed check.
func withAdmissionRoster(check func(*World)) {
	check(&World{
		aiActors: &aiActorRoster{},
		now:      time.Now,
		rnd:      rand.New(rand.NewPCG(1, 1)),
		Rules:    DefaultRules(),
	})
}

func TestPriorityResidentsKeepAdmissionUnderHostLimit(t *testing.T) {
	withAdmissionRoster(func(w *World) {
		for range 19 {
			w.aiActors.profiles = append(w.aiActors.profiles, &aiActorProfile{resident: &aiResident{}})
		}
		selected := &aiActorProfile{key: "selected", resident: &aiResident{}}
		w.aiActors.profiles = append(w.aiActors.profiles, selected)
		w.EnableResidentPacing(selected.key)

		total, paused := w.adjustResidentAdmission()
		if total != 20 || total-paused != 16 || selected.suspended {
			t.Errorf("priority admission: total=%d paused=%d selected suspended=%v", total, paused, selected.suspended)
		}

		selected.suspended = true
		_, paused = w.adjustResidentAdmission()
		if total-paused != 16 || selected.suspended {
			t.Errorf("priority readmission: paused=%d selected suspended=%v", paused, selected.suspended)
		}

		// Keep every slot occupied while the selected resident waits.
		for _, actor := range w.aiActors.profiles {
			if actor.suspended {
				actor.suspended = false
				break
			}
		}
		selected.suspended = true
		_, paused = w.adjustResidentAdmission()
		if total-paused != 16 || selected.suspended {
			t.Errorf("full roster did not restore priority: paused=%d selected suspended=%v", paused, selected.suspended)
		}
	})
}

// A host limit that flickers around a load threshold must not log residents
// out and back in every few seconds (#635).
func TestResidentAdmissionIgnoresFlickeringHostLimit(t *testing.T) {
	withAdmissionRoster(func(w *World) {
		now, restore := freezeClock(w)
		defer restore()
		for range 64 {
			w.aiActors.profiles = append(w.aiActors.profiles, &aiActorProfile{resident: &aiResident{}})
		}
		w.EnableResidentPacing()
		p := w.residentPace
		sample := func(hostLimit int) int {
			*now = now.Add(2 * time.Second)
			p.hostLimit = hostLimit
			total, paused := w.adjustResidentAdmission()
			return total - paused
		}
		if active := sample(16); active != 48 {
			t.Fatalf("initial admission: active=%d, want 48", active)
		}
		for i := range 200 {
			limit := 16
			if i%5 < 2 {
				limit = 4
			}
			if active := sample(limit); active != 48 {
				t.Fatalf("sample %d: flickering host limit changed the roster to %d", i, active)
			}
		}

		// Sustained pressure lowers the roster four at a time.
		for range residentAdmissionShrinkSamples - 1 {
			if active := sample(4); active != 48 {
				t.Fatalf("roster shrank before sustained pressure: %d", active)
			}
		}
		if active := sample(4); active != 44 {
			t.Fatalf("sustained pressure: active=%d, want 44", active)
		}
		for range residentAdmissionShrinkSamples {
			sample(4)
		}
		if p.admissionLimit != 40 {
			t.Fatalf("second step: limit=%d, want 40", p.admissionLimit)
		}

		// Headroom right after a shrink does not readmit at once.
		for range 20 {
			if active := sample(16); active != 40 {
				t.Fatalf("readmitted during cooldown: active=%d", active)
			}
		}
		*now = now.Add(residentAdmissionGrowCooldown)
		for range residentAdmissionGrowSamples {
			sample(16)
		}
		if p.admissionLimit != 44 {
			t.Fatalf("after cooldown: limit=%d, want 44", p.admissionLimit)
		}
	})
}

// Real emergencies still shrink the roster fast (#635 review).
func TestResidentAdmissionShrinksFastInEmergencies(t *testing.T) {
	withAdmissionRoster(func(w *World) {
		now, restore := freezeClock(w)
		defer restore()
		for range 64 {
			w.aiActors.profiles = append(w.aiActors.profiles, &aiActorProfile{resident: &aiResident{}})
		}
		w.EnableResidentPacing()
		p := w.residentPace
		sample := func(hostLimit int, memory bool) int {
			*now = now.Add(2 * time.Second)
			p.hostLimit, p.memoryPressure = hostLimit, memory
			total, paused := w.adjustResidentAdmission()
			return total - paused
		}
		reset := func(hostLimit, want int) {
			for _, actor := range w.aiActors.profiles {
				actor.suspended = false
			}
			p.admissionLimit = 0
			if active := sample(hostLimit, false); active != want {
				t.Fatalf("reset: active=%d, want %d", active, want)
			}
		}

		// A single lowest-tier sample is a blip; a sustained one is not.
		reset(16, 48)
		if active := sample(1, false); active != 48 {
			t.Fatalf("one lowest-tier sample shrank the roster to %d", active)
		}
		sample(16, false)
		for range residentAdmissionEmergencySamples - 1 {
			sample(1, false)
		}
		if active := sample(1, false); active != 16 {
			t.Fatalf("sustained lowest tier: active=%d, want 16", active)
		}

		// Low memory shrinks on the first sample, even at a middle tier.
		reset(16, 48)
		if active := sample(4, true); active != 32 {
			t.Fatalf("memory pressure: active=%d, want 32", active)
		}
		reset(16, 48)
		if active := sample(1, true); active != 16 {
			t.Fatalf("memory pressure at lowest tier: active=%d, want 16", active)
		}

		// A sustained fall of two tiers goes straight to the target.
		reset(ResidentMaxIdleSpeed, 64)
		for range residentAdmissionEmergencySamples - 1 {
			if active := sample(4, false); active != 64 {
				t.Fatalf("two-tier fall shrank before it was sustained: %d", active)
			}
		}
		if active := sample(4, false); active != 32 {
			t.Fatalf("sustained two-tier fall: active=%d, want 32", active)
		}

		// A one-tier fall is still the debounced soft path.
		reset(ResidentMaxIdleSpeed, 64)
		for range residentAdmissionShrinkSamples - 1 {
			if active := sample(16, false); active != 64 {
				t.Fatalf("one-tier fall shrank early: %d", active)
			}
		}
		if active := sample(16, false); active != 60 {
			t.Fatalf("sustained one-tier fall: active=%d, want 60", active)
		}
	})
}
