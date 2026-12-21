package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
)

func TestRebirthMilestoneRouteChoice(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "king-choice")
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Points, e.char.Trans = 140, 0, 0
		e.pets = &petBag{Battle: -1, Ride: -1}
		e.setEventDone(4)
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		if entry := w.playerCaveCampaignEntry(e); !strings.Contains(entry.Progress, darkChainTitle) || entry.Reason == "" {
			t.Errorf("finished caves should suggest the next script without restarting: %+v", entry)
		}
		w.placeOnFloor(e, 32008, 10, 10, 0)
		if !strings.Contains(guardianStop(e), "地守护兽") {
			t.Error("missing first guardian capture stop")
		}
		e.pets.Pets[0] = &Pet{TempNo: 693, Level: 1, Owner: e.char.ID}
		if guardianStop(e) != "" || residentMissingRebirthGuardian(e) != 0 {
			t.Error("player and resident must recognize the same guardian")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("incomplete rebirth checks")
	}
}

func TestRebirthMilestoneWestGate(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "first-gate", 300, 117, 171)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level, e.char.Gold = 80, 10000
		check := func(block bool) activities.Step {
			t.Helper()
			step, ok := w.playerRebirthTravel(e)
			if !ok || step.Target.Action != "gate" || step.Target.At != (activities.Point{118, 171}) || step.Target.To != 300 ||
				(block && !strings.Contains(step.Blocked, "人物转生")) || (!block && step.Blocked != "") {
				t.Errorf("west gate expected block=%t, got %+v", block, step)
			}
			return step
		}
		check(true)
		e.setEventDone(4)
		e.char.Level = 79
		check(true)
		e.char.Level = 80
		e.party = &party{slots: [partyMax]*entity{e}}
		check(true)
		e.party = nil
		step := check(false)
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		plan, approach, reason := w.playerRebirthApproach(e)
		if plan.ID != "rebirth-travel" || reason != "" || approach.Blocked != "" ||
			approach.Target.Action != "gate" || approach.Target.At != step.Target.At || approach.Target.To != 300 {
			t.Errorf("character approach bypassed the free gate: plan=%s step=%+v reason=%s", plan.ID, approach, reason)
		}
		if activityReply(step, 0, &npcWindow{seq: seqWarpMan, buttons: BtnYesNo, cost: 1}) != 0 {
			t.Error("paid gate must never be accepted")
		}
		keeper := w.mmDoorKeeper()
		if keeper == nil {
			t.Error("missing native keeper")
			return
		}
		w.runAssistDialogue(e, &playerAssistTask{}, step, keeper, &residentNPCResult{})
		if e.floor != 300 || e.x != 120 || e.y != 171 || e.char.Gold != 10000 {
			t.Error("failed free native gate")
			return
		}
		next, ok := w.playerRebirthTravel(e)
		if !ok || next.Target.Action != "walk" || next.Target.To != 30701 || next.Blocked != "" {
			t.Errorf("did not resume after crossing: %+v", next)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("incomplete gate checks")
	}
}

func TestRebirthMilestoneReservation(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableFixedResidentLevelingCampaign()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.key = "ai-player:v1:1:reef"
		e := w.placeAIActor(p, 32008, 12, 12)
		e.inv = &inventory{}
		e.pets = &petBag{Battle: -1, Ride: -1}
		e.char.Level, e.char.Trans, e.char.Charm, e.char.HP = MaxLevel, 0, 75, -1
		e.char.Vital, e.char.Dex = 160, 160
		for i := range 3 {
			pet := w.petFromEnemy(g.Battle.Enemies[1481])
			pet.Level, pet.VariableAI = 100, 10000
			pet.HP = w.petMaxHP(pet)
			e.pets.Pets[i] = pet
		}
		e.pets.Battle = 0
		e.setEventDone(4)
		if !w.reserveMilestonePetSlot(e) {
			t.Error("must leave room before the cave rewards arrive")
		}
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		if !w.reserveMilestonePetSlot(e) {
			t.Error("expected reservation with every prerequisite")
		}
		e.clearEvent(4)
		if w.reserveMilestonePetSlot(e) {
			t.Error("before rite")
		}
		e.setEventDone(4)
		for level := 80; level < MaxLevel; level++ {
			e.char.Level = level
			if w.reserveMilestonePetSlot(e) {
				t.Errorf("blocked leveling at %d", level)
			}
		}
		e.char.Level = MaxLevel
		spare := e.pets.Pets[2]
		e.pets.Pets[2] = nil
		if w.reserveMilestonePetSlot(e) {
			t.Error("more than two slots free")
		}
		e.pets.Pets[2] = spare
		p.resident.script = &residentScriptRun{catch: true}
		if w.reserveMilestonePetSlot(e) {
			t.Error("directed catch blocked")
		}
		p.resident.script = nil
		e.char.Trans = 1
		if w.reserveMilestonePetSlot(e) {
			t.Error("later rebirth")
		}
		e.char.Trans = 0
		if !w.reserveMilestonePetSlot(e) {
			t.Error("missing first guardian reservation")
			return
		}
		for _, id := range g.Battle.Groups[754].Enemies {
			if d := g.Battle.Enemies[id]; d != nil && d.TempNo == 693 {
				f := enemyFighter(w, d, d.LvMin, battle.EnemySlot(0))
				f.HP = 1
				w.startBattleEncounter(e, []*battle.Fighter{f}, nil, nil, g.Battle.AreaAt(32008, 12, 12))
				ft := e.fight
				p.goal = guardianHuntGoal
				ft.b.F[ft.slot+5].Loyalty = 70
				ft.cmd, ft.petCmd = nil, nil
				w.aiBattleCommands(e)
				if ft.cmd == nil || ft.cmd.Kind != battle.Capture || ft.cmd.Target != f.Slot {
					t.Errorf("guardian capture blocked: %+v", ft.cmd)
				}
				return
			}
		}
		t.Error("missing native guardian")
	})
	if w.Panics() != 0 {
		t.Fatal("incomplete reservation checks")
	}
}
