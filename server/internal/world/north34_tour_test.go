package world

import (
	"testing"
	"time"
)

func north34SpringAndTour(t *testing.T, w *World, e *entity, line string, reload func() (*World, *entity)) {
	t.Helper()
	if e.aiActor.resident.abuVisit != abuFromMarina || w.freeBagSlots(e) < 8 {
		_, mp := w.maxHPMP(e)
		t.Fatal("no offer", e.floor, e.x, e.y, "free", w.freeBagSlots(e), "mp", e.char.MP, mp, "need", w.needsAbuWater(e, mp), "ready", w.residentSupplyWalkReady(e), sotBattle.ready(w, e), "returning", e.aiActor.resident.returning, "doses", w.countItem(e, 1507))
	}
	now := w.now()
	w.now = func() time.Time { return now }
	for i := 0; i < 100 && !(e.floor == 2000 && e.x == 65 && e.y == 58); i++ {
		now = now.Add(time.Second)
		e.stepTokens = StepBurst
		w.stepAIResident(e)
	}
	if !walkAbu(t, w, e, abuFromMarina) {
		t.Fatal("approach", e.floor, e.aiActor.resident.abuVisit)
	}
	w, e = reload()
	w.stepAIResident(e)
	if e.fight == nil || !sotGuardian(e.fight.room.npc) {
		t.Fatal("guard")
	}
	resolveSOTFight(w, e, true)
	if !sotVictoryLanding(e) || !walkAbu(t, w, e, abuToShop) {
		t.Fatal("counter")
	}
	gold := e.char.Gold
	w.stepAIResident(e)
	w, e = reload()
	if w.countItem(e, abuWater) != 1 || e.char.Gold != gold-abuPrice || e.aiActor.resident.abuVisit != abuPurchased {
		t.Fatal("purchase", gold, e.char.Gold)
	}
	before := e.char.MP
	if !walkAbu(t, w, e, abuToMarina) || e.floor != 2000 || e.char.Gold != gold-abuPrice || w.hasItem(e, abuWater) || e.char.MP <= before {
		t.Fatal("return", e.floor, e.char.MP, before)
	}
	a, v := w.residentSOT(e)
	if a.ID != sotApproachQuest || v <= 0 {
		t.Fatal("no approach", w.sotApproachBlock(e, false), w.residentIslandQuestReady(e), w.sotBridgeCanPass(e), sotBattle.ready(w, e))
	}
	branch := boolInt(line == "D")
	stage := 0
	now = w.now()
	w.now = func() time.Time { return now }
	for i := 0; i < 24000; i++ {
		now = now.Add(300 * time.Millisecond)
		e.stepTokens = StepBurst
		if e.fight != nil {
			resolveSOTFight(w, e, true)
			if e.fight != nil || e.aiActor.resident.defeats > 0 {
				t.Fatal("battle", stage)
			}
		}
		if task := e.assistTask; task != nil {
			if task.start.ID == sotPrefix+line+"-13" && e.floor == sotStops[branch][13].floor {
				prize := finishSOTPrize(t, w, e)
				if stage != 13 || prize.enemy == 0 {
					t.Fatal("prize")
				}
				w, e = reload()
				if branch == 1 {
					checkDPrize(t, w, e, prize)
				} else if b, n := sotProgress(e); b != 0 || n != 0 || e.floor != 1000 || countItem(e, prize.item) != 1 || e.pets.Pets[prize.slot] == nil || e.pets.Pets[prize.slot].EnemyID != prize.enemy {
					t.Fatal("lost C prize")
				}
				if _, ok := e.aiActor.resident.milestones[sotCompleted(branch)]; !ok || !w.hasItem(e, 2448) || !w.hasItem(e, 2415) {
					t.Fatal("lost progress")
				}
				want := 38850 - 8000*branch
				if e.char.Gold != want {
					t.Fatal("remaining gold", e.char.Gold, want)
				}
				t.Log("award", prize, e.char.Gold)
				return
			}
			if !residentPacesTask(e, task) {
				w.advanceAssistTask(e, task)
			}
		}
		w.stepAIResident(e)
		b, n := sotProgress(e)
		if b != branch || n < stage || n > stage+1 {
			t.Fatal("stage", stage, n, b)
		}
		if stage != n {
			t.Log("step", n, e.floor, e.char.Gold)
		}
		stage = n
	}
	t.Fatal("tour stalled", stage, e.floor, e.x, e.y, e.char.Gold, e.aiActor.goal, residentScriptItemCounts(e))
}

func TestSOTGuardMedicine(t *testing.T) {
	for _, line := range []string{"C", "D"} {
		t.Run(line, func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				e := arrivalHunter(t, w, arrivalTarget{floor: 10007, x: 29, y: 40})
				p := w.petAt(e, e.pets.Battle)
				p.HP = w.petMaxHP(p) * 89 / 100
				stone := 2585
				if line == "C" {
					e.setEventDone(17)
					stone = 2580
				}
				w.addItem(e.inv, w.newItem(g.Items[1507]))
				before, hp := w.countItem(e, 1507), p.HP
				reject := func(label string) {
					if w.prepareSOTGuard(e) || p.HP != hp || w.countItem(e, 1507) != before {
						t.Error(label)
					}
				}
				reject("no stone")
				w.addItem(e.inv, w.newItem(g.Items[stone]))
				e.aiActor.resident.defeats = 1
				reject("lost battle")
				e.aiActor.resident.defeats = 0
				e.x++
				reject("away from guard")
				e.x--
				e.char.Level = 1
				reject("underlevel")
				e.char.Level = 100
				slot := w.addItem(e.inv, w.newItem(g.Items[stone]))
				if slot < 0 {
					t.Error("no space")
					return
				}
				reject("duplicate stone")
				e.inv[slot] = nil
				if !w.prepareSOTGuard(e) || p.HP <= hp || w.countItem(e, 1507) != before-1 || !w.sotChallengeReady(e) || w.prepareSOTGuard(e) || e.fight != nil || w.countItem(e, stone) != 1 {
					t.Error("guard preparation", p.HP, hp, w.sotEntry(e).Reason)
				}
			})
			if w.Panics() != 0 {
				t.Error("panic")
			}
		})
	}
}
