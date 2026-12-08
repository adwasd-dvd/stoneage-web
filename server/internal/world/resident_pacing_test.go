package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestResidentBattleOutcomesMeasureSettledWildParticipation(t *testing.T) {
	pacing := &residentPacing{}
	resident := &entity{aiActor: &aiActorProfile{resident: &aiResident{}}}
	room := &battleRoom{practiceArea: &data.EncountArea{}, residentTeamSize: 1}
	pacing.recordBattle(resident, room, &proto.BattleEnd{
		Result: "win", Exp: 40, LevelUp: 1,
		Pets: []proto.PetResult{{Slot: 0, Exp: 50, LevelUp: 2}, {Slot: 1, Exp: 60, LevelUp: 1},
			{Slot: 3, Exp: 10}},
	}, 1)
	room.residentTeamSize = 2
	pacing.recordBattle(resident, room, &proto.BattleEnd{Result: "lose"}, -1)
	room.residentTeamHasPlayer = true
	pacing.recordBattle(resident, room, &proto.BattleEnd{Result: "escape"}, -1)
	pacing.recordBattle(&entity{}, room, &proto.BattleEnd{Result: "win"}, -1)
	room.practiceArea = nil
	pacing.recordBattle(resident, room, &proto.BattleEnd{Result: "win"}, -1)
	want := residentBattleOutcomes{
		Solo: residentBattleTotals{Wins: 1, PlayerXP: 40, PlayerLevels: 1, PetLevels: 3,
			BattlePetLevels: 2, BattlePetXP: 60, MountPetLevels: 1, MountPetXP: 60},
		ResidentTeam: residentBattleTotals{Losses: 1},
		PlayerTeam:   residentBattleTotals{Escapes: 1},
	}
	if pacing.battles != want {
		t.Errorf("got %+v, want %+v", pacing.battles, want)
	}
}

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
	} else if status.WalkSpeed != 3 || status.ResidentWalkSpeed != 1 || status.BattleSpeed != 3 {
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
