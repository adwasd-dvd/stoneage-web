package world

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

type heroMineOrigin struct {
	floor, x, y int
	floors      []int
}

func TestHeroMineReturn(t *testing.T) {
	for _, start := range []heroMineOrigin{
		{2006, 20, 16, []int{2006, 2000, 100, 10601}},
		{2009, 16, 34, []int{2009, 2000, 100, 10601}},
		{2000, 65, 58, []int{2000, 100, 10601}},
		{100, 114, 662, []int{100, 10601}},
		{1006, 15, 22, []int{1006, 1000, 100, 10601}},
		{1000, 92, 99, []int{1000, 100, 10601}},
		{100, 637, 492, []int{100, 10601}},
	} {
		for _, resident := range []bool{false, true} {
			for _, held := range []bool{false, true} {
				t.Run(fmt.Sprintf("%d-%d/resident=%t/held=%t", start.floor, start.x, resident, held), func(t *testing.T) {
					checkHeroMineReturn(t, start, resident, held, "")
				})
			}
		}
	}
}

const heroMineClinicFee = 50 // HP only at level 100 in either village.

func TestHeroMineInterruptedReturn(t *testing.T) {
	for _, tc := range []struct {
		stop  string
		start heroMineOrigin
	}{
		{"win", heroMineOrigin{100, 114, 662, []int{100, 10601}}},
		{"escape", heroMineOrigin{100, 637, 492, []int{100, 10601}}},
		// Change villages so following the old road cannot satisfy the test.
		{"clinic", heroMineOrigin{100, 114, 662, []int{100, 1005, 1000, 100, 10601}}},
		{"clinic", heroMineOrigin{100, 637, 492, []int{100, 2005, 2000, 100, 10601}}},
	} {
		for _, resident := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s-from-%d/resident=%t", tc.stop, tc.start.x, resident), func(t *testing.T) {
				checkHeroMineReturn(t, tc.start, resident, true, tc.stop)
			})
		}
	}
}

func checkHeroMineReturn(t *testing.T, start heroMineOrigin, resident, held bool, stop string) {
	w, db, g := setup(t)
	var playerID int
	if !resident {
		c := newChar(t, db, "hero-mine-return", start.floor, start.x, start.y)
		w.Enter(c, &fakeClient{})
		playerID = int(c.ID)
	}
	w.Do(func() {
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		e := w.players[playerID]
		if resident {
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Error(err)
				return
			}
			w.EnableAIResidentExpeditions()
			e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], start.floor, start.x, start.y)
		}
		if e == nil || e.floor != start.floor || e.x != start.x || e.y != start.y {
			t.Error("test character did not start on the requested tile")
			return
		}
		e.char.Level, e.char.Charm, e.char.Gold = 100, 100, 10000
		e.char.HP, _ = w.maxHPMP(e)
		e.setEventDone(63)
		e.setEventDone(65)
		e.setEventDone(66)
		e.setEventNow(64)
		e.setEventNow(55)
		for _, id := range []int{2414, 18553, 2471, 2471} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		ruu := w.petFromEnemy(g.Battle.Enemies[1483])
		ruu.HeroRecruit, ruu.Owner = 55, e.char.ID
		w.addPet(e, ruu)
		pets := e.pets.Pets
		cost := 1000
		if held {
			w.addItem(e.inv, w.newItem(g.Items[2477]))
			cost = 0
		}
		// Starting the resident script executes its first step synchronously.
		// Record the spawn before that step and check each subsequent landing.
		visited := []int{e.floor}
		if resident {
			if !w.startResidentActivityScript(e, &residentHeroWaterStoneScript, heroWaterStonePlan) {
				t.Error("resident could not start")
				return
			}
		} else {
			task, result := w.startAssistTask(e, proto.AssistTaskControl{
				ID: playerQuestPrefix + heroWaterStonePlan, ConfirmPet: true,
				ConfirmItems: []int{2471, 2474}, ConfirmGold: !held, GoldLimit: cost,
			})
			if task == nil || task.state != "running" {
				t.Errorf("assist could not start: %s", result.Detail)
				return
			}
		}
		fromFishing := start.floor >= 2000 || start.x == 114
		road, samugir := false, false
		pending, joined, atGate := stop != "", false, false
		// Both interruption points are between waypoints, before the road markers below.
		stopX := 612
		if fromFishing {
			stopX = 196
		}
		questIntact := func() bool {
			return e.char.Gold == 10000-cost && w.countItem(e, 2477) == 1 && w.countItem(e, 2471) == 2 &&
				w.countItem(e, 18553) == 1 && w.countItem(e, 2414) == 1 && !w.hasItem(e, 2474) &&
				e.pets.Pets == pets && slices.Contains(e.pets.Pets[:], ruu) && ruu.HeroRecruit == 55 &&
				ruu.Owner == e.char.ID && ruu.TempNo == 720 && ruu.EnemyID == 1483 &&
				e.eventNow(55) && e.eventNow(64) && e.eventDone(63) && e.eventDone(65) && e.eventDone(66)
		}
		for range 1500 {
			if stop != "" && !questIntact() {
				t.Errorf("quest changed at %d (%d,%d): gold=%d rights=%d ore=%d", e.floor, e.x, e.y, e.char.Gold, w.countItem(e, 2477), w.countItem(e, 2471))
				return
			}
			if pending && e.floor == 100 && e.x == stopX {
				pending = false
				if stop == "clinic" {
					c := &samugirCircuit
					if !fromFishing {
						c = w.fishingResidentCircuit()
					}
					if !resumeHeroMineAfterClinic(t, w, e, c, &now) {
						return
					}
					fromFishing = !fromFishing
					cost = heroMineClinicFee
				} else if !resumeHeroMineAfterBattle(t, w, e, &now, stop == "escape") {
					return
				}
				continue
			}
			if visited[len(visited)-1] != e.floor {
				visited = append(visited, e.floor)
				if e.floor == 100 {
					if fromFishing && (e.x != 114 || e.y != 662) || !fromFishing && (e.x != 637 || e.y != 492) {
						t.Errorf("unexpected village landing (%d,%d)", e.x, e.y)
						return
					}
				}
			}
			if e.floor == 10601 {
				break
			}
			if e.floor == 100 && e.x == 284 && e.y == 563 {
				road = true
			}
			if e.floor == 100 && max(abs(e.x-596), abs(e.y-561)) <= 2 {
				samugir = true
			}
			if stop != "" && !pending && e.floor == 100 {
				if e.x == start.x && e.y == start.y {
					t.Error("returned to the original departure instead of resuming")
					return
				}
				joined = joined || (road || samugir) && max(abs(e.x-427), abs(e.y-372)) <= 2
				atGate = max(abs(e.x-412), abs(e.y-339)) <= 2
			}
			now = now.Add(time.Second)
			if resident {
				if e.aiActor.resident.script == nil {
					break
				}
				if !now.Before(e.aiActor.nextStep) {
					w.stepResidentScript(e)
				}
			} else {
				if e.assistTask == nil || e.assistTask.state != "running" {
					break
				}
				w.tickPlayerAssistTasks()
			}
		}
		if stop != "" && (pending || !joined || !atGate) {
			t.Errorf("interrupted=%t joined=%t last outdoor tile near gate=%t", !pending, joined, atGate)
		}
		if !slices.Equal(visited, start.floors) || e.x != 28 || e.y != 49 || road != fromFishing || samugir == fromFishing {
			detail := ""
			if resident {
				detail = e.aiActor.goal
			} else if e.assistTask != nil {
				detail = e.assistTask.detail
			}
			t.Errorf("route %v at (%d,%d), fishing road=%t Samugir road=%t: %s", visited, e.x, e.y, road, samugir, detail)
		}
		if e.char.Gold != 10000-cost || w.countItem(e, 2477) != 1 || w.countItem(e, 2471) != 2 ||
			w.countItem(e, 18553) != 1 || w.countItem(e, 2414) != 1 || e.pets.Pets != pets ||
			!e.eventNow(55) || !e.eventNow(64) || !e.eventDone(66) {
			t.Errorf("unexpected quest change: gold=%d rights=%d ore=%d", e.char.Gold, w.countItem(e, 2477), w.countItem(e, 2471))
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

// Control the outcome, but let normal battle settlement and the player's
// BattleDone receipt release the walk. Neither may move the character.
func resumeHeroMineAfterBattle(t *testing.T, w *World, e *entity, now *time.Time, escape bool) bool {
	t.Helper()
	x, y := e.x, e.y
	foe := &battle.Fighter{Slot: battle.EnemySlot(0), HP: 1000, MaxHP: 1000}
	w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
	f := e.fight
	if f == nil {
		t.Error("missing battle")
		return false
	}
	*now = now.Add(3 * time.Second)
	if e.aiActor == nil {
		w.tickPlayerAssistTasks()
	}
	if e.fight != f || e.floor != 100 || e.x != x || e.y != y {
		t.Error("walk advanced during battle")
		return false
	}
	win := f.slot / battle.SideOffset
	if escape {
		f.b.F[f.slot].Escaped = true
		win = -1
	} else {
		foe.HP = 0
	}
	w.endBattle(f.room, win)
	if e.aiActor == nil {
		if !w.battleScreenOpen(e) {
			t.Error("missing battle screen")
			return false
		}
		*now = now.Add(time.Second)
		w.tickPlayerAssistTasks()
		w.battleDone(e, e.battleScreenSeq)
	}
	if e.fight != nil || w.battleScreenOpen(e) || e.floor != 100 || e.x != x || e.y != y {
		t.Errorf("settlement moved or held the walker at %d (%d,%d)", e.floor, e.x, e.y)
		return false
	}
	return true
}

func resumeHeroMineAfterClinic(t *testing.T, w *World, e *entity, c *aiResidentCircuit, now *time.Time) bool {
	t.Helper()
	if e.aiActor != nil {
		if e.aiActor.resident.script == nil {
			t.Error("script lost before treatment")
			return false
		}
		w.finishResidentScript(e, "诊疗", false)
	} else {
		w.pausePlayerAssistTaskFor(e, assistReasonPlayerHP, "诊疗")
		if e.assistTask == nil || e.assistTask.state != "paused" {
			t.Error("assist did not pause")
			return false
		}
	}
	// Stage only the detour to the nurse. Walk back out through the native exits.
	n := w.careNurse(c)
	if n == nil {
		t.Error("no nurse")
		return false
	}
	for dy := 2; dy >= -2 && e.floor != c.clinicFloor; dy-- {
		for _, dx := range []int{0, 1, -1, 2, -2} {
			if max(abs(dx), abs(dy)) <= healerRange(n) && w.aiWalkable(n.floor, n.x+dx, n.y+dy) {
				w.placeOnFloor(e, n.floor, n.x+dx, n.y+dy, 0)
				break
			}
		}
	}
	if e.floor != c.clinicFloor {
		t.Error("no walkable tile in treatment range")
		return false
	}
	hp, mp := w.maxHPMP(e)
	e.char.HP, e.char.MP = hp/2, mp
	if fee := w.playerClinicTreatment(e, n, heroMineClinicFee); fee != heroMineClinicFee || e.char.HP != -1 || e.char.Gold != 10000-heroMineClinicFee {
		t.Errorf("clinic %d: fee=%d HP=%d gold=%d", c.clinicFloor, fee, e.char.HP, e.char.Gold)
		return false
	}
	*now = now.Add(time.Minute)
	if e.aiActor != nil {
		if !w.startResidentActivityScript(e, &residentHeroWaterStoneScript, heroWaterStonePlan) {
			t.Error("resident could not restart after treatment")
			return false
		}
	} else {
		w.resumePlayerAssistTask(e, e.assistTask, "继续")
	}
	return true
}

// A map number alone cannot distinguish a distant corner of Sainas from
// either approach. Nor does a WarpMan with the same floor prove the landing.
func TestHeroMineReturnGuards(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "mine-guard", 100, 411, 338)
	w.Enter(c, &fakeClient{})
	plan := activityPlanByID(t, heroWaterStonePlan)
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 100
		e.setEventNow(64)
		e.setEventNow(55)
		e.setEventDone(65)
		e.setEventDone(66)
		gate := w.mineGate()
		if gate == nil {
			t.Error("missing mine gate")
			return
		}
		for _, held := range []bool{false, true} {
			if held {
				w.addItem(e.inv, w.newItem(g.Items[2477]))
			}
			step, ok := w.nativeActivityStep(e, plan)
			if !ok || step.Blocked != "" || held && step.Target.To != 10601 || !held && step.Target.Item != 2477 {
				t.Errorf("missing positive control held=%t", held)
				return
			}
			probe := *e
			probe.x, probe.y = 100, 100
			if _, ok := w.nativeActivityStep(&probe, plan); ok {
				t.Errorf("unrelated Sainas start admitted, held=%t", held)
			}
			probe = *e
			probe.party = &party{}
			probe.party.slots[0] = &probe
			if _, ok := w.nativeActivityStep(&probe, plan); ok {
				t.Errorf("party admitted, held=%t", held)
			}
			original := gate.npc
			other := *original
			other.Arg = strings.Replace(other.Arg, "10601,28,49", "10601,29,49", 1)
			gate.npc = &other
			_, admitted := w.nativeActivityStep(e, plan)
			gate.npc = original
			if admitted {
				t.Errorf("changed landing admitted, held=%t", held)
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
