package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

func riteCheckpointResident(t *testing.T, w *World) (*entity, *time.Time, residentBid) {
	t.Helper()
	e, now, program := ledgerResident(t, w, "on")
	program.Code = [][]string{{"activity", "adult-rite"}}
	program.Title, program.Category = "成人礼", "任务"
	w.aiActors.activityScripts = map[string]*activities.Script{"adult-rite": program}
	w.Rules.EncounterRate = 0
	w.placeOnFloor(e, fishingOutskirts, 114, 663, 0)
	e.char.Level, e.char.Gold, e.stepTokens = 60, 5000, 2
	e.inv = &inventory{}
	_, e.char.MP = w.maxHPMP(e)
	r := e.aiActor.resident
	r.nextGearSupply, r.nextEnergySupply = now.Add(time.Hour), now.Add(time.Hour)
	if pet := w.petAt(e, e.pets.Battle); pet != nil {
		pet.HP = w.petMaxHP(pet)
	}
	return e, now, residentBid{Goal: "quest", Quest: "adult-rite", Script: program.ID}
}

func TestResidentRiteFallbackDuringMarketReturn(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, bid := riteCheckpointResident(t, w)
		r := e.aiActor.resident
		r.intent = residentIntent{Goal: "market", MarketReturn: true, Until: now.Add(time.Minute)}
		r.returning = true
		if w.runResidentFallback(e, bid) || r.script != nil || r.scriptCheckpoint != nil ||
			len(historyKinds(e, "脚本开始")) != 0 || len(historyKinds(e, "脚本暂停")) != 0 {
			t.Fatal("the return must not manufacture a zero-duration quest and pause")
		}
		r.returning = false
		if !w.runResidentFallback(e, bid) || r.script == nil || len(historyKinds(e, "脚本开始")) != 1 {
			t.Fatal("the same ready bid should run once after the return")
		}
	})
}

func startRiteWalk(t *testing.T, w *World, e *entity, bid residentBid) *residentScriptRun {
	t.Helper()
	w.observeResidentWorkLedger(e)
	if !w.runResidentScoredAction(e, bid) || e.aiActor.resident.script == nil || e.x == 114 && e.y == 663 {
		t.Fatal("fixture must start walking the native approach")
	}
	w.observeResidentWorkLedger(e)
	return e.aiActor.resident.script
}

func TestResidentRiteCheckpointExclusions(t *testing.T) {
	for _, mode := range []string{"party", "defeat", "casualty", "blocked", "completed", "expired", "edited", "unhealed", "rebirth", "defeat on return"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, bid := riteCheckpointResident(t, w)
				r := e.aiActor.resident
				run := startRiteWalk(t, w, e, bid)
				*now = now.Add(time.Second)
				r.returning = true
				switch mode {
				case "party":
					e.party = &party{slots: [partyMax]*entity{e}}
				case "defeat":
					run.deaths = 1
				case "casualty":
					run.casualtyCost = 1
				case "blocked":
					run.blockedAt = *now
				}
				w.stepResidentScript(e)
				if r.script != nil || w.aiActors.activeScriptTrials != 0 {
					t.Fatal("the return must release the interpreter slot")
				}
				switch mode {
				case "party", "defeat", "casualty", "blocked":
					if r.scriptCheckpoint != nil || w.aiActors.scriptResume.Suspended != 0 {
						t.Fatal("unsafe interruption saved a checkpoint")
					}
					return
				}
				r.returning = false
				switch mode {
				case "completed":
					e.setEventDone(4)
				case "expired":
					*now = now.Add(residentCheckpointMaxAge + time.Second)
				case "edited":
					run.script.Code[0][1] = "ruri-cave"
				case "unhealed":
					e.char.HP = 1
				case "rebirth":
					e.char.Trans++
				case "defeat on return":
					r.returning, r.defeats = true, 1
				}
				if w.resumeResidentScript(e) || r.scriptCheckpoint != nil || w.aiActors.scriptResume.Dropped != 1 {
					t.Fatal("stale or unsafe checkpoint must be handed back")
				}
			})
		})
	}
}

func TestResidentRiteSupplyCheckpoint(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, bid := riteCheckpointResident(t, w)
		p, r := e.aiActor, e.aiActor.resident
		run := startRiteWalk(t, w, e, bid)
		// Bind a synthetic planner receipt, then let the ordinary field-care
		// decision, paid clinic and return home run without teleporting.
		w.EnableResidentLedgerModel()
		r.workLedger.planner.script = run
		hp, _ := w.maxHPMP(e)
		e.char.HP = hp / 3
		tick := func() {
			*now = now.Add(time.Second)
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = 2
			w.stepAIResident(e)
			w.observeResidentWorkLedger(e)
		}
		for range 10 {
			tick()
			if r.script == nil {
				break
			}
		}
		cp := r.scriptCheckpoint
		if !r.returning || cp == nil || cp.Program != bid.Script || w.aiActors.activeScriptTrials != 0 {
			t.Fatalf("the wounded resident should yield and keep the walk: floor=%d goal=%q", e.floor, p.goal)
		}
		stats := &w.aiActors.workLedgerStats
		if r.workLedger.planner.script != nil || stats.Model.ScriptOutcomes.SupplyPause != 1 {
			t.Fatal("the original planner receipt should close as one supply pause")
		}
		for range 600 {
			if !r.returning {
				break
			}
			tick()
			if r.script != nil || r.scriptCheckpoint != cp {
				t.Fatal("the clinic or home trip lost or replayed the rite")
			}
		}
		if r.returning || e.floor != r.circuit.homeFloor || len(historyKinds(e, "治疗")) == 0 || e.char.Gold >= run.entryGold {
			t.Fatalf("expected a paid clinic visit and rest at home: floor=%d goal=%q", e.floor, p.goal)
		}
		w.aiActors.activeScriptTrials = 6
		if w.resumeResidentScript(e) || w.runResidentScoredAction(e, bid) || r.scriptCheckpoint != cp {
			t.Fatal("a full roster must not bypass validation with a direct walk")
		}
		w.aiActors.activeScriptTrials = 0
		if w.runResidentScoredAction(e, bid) || r.scriptCheckpoint != cp {
			t.Fatal("a fresh dispatch displaced the pending walk")
		}
		for range 100 {
			tick()
			if r.script != nil {
				break
			}
		}
		if r.script == nil || r.script.resumed != cp || !r.script.entryAt.Equal(run.entryAt) || w.aiActors.activeScriptTrials != 1 {
			t.Fatalf("scheduler did not resume the original rite: floor=%d goal=%q", e.floor, p.goal)
		}
		for range 4800 {
			if r.script == nil {
				break
			}
			*now = now.Add(200 * time.Millisecond)
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = 2
			w.stepResidentScript(e)
		}
		if stats.Resumed != 1 || stats.ResumeQuests.Tracked != 1 || stats.ResumeQuests.Completed != 1 {
			t.Fatalf("expected one handback and native completion: resumed=%d proof=%+v", stats.Resumed, stats.ResumeQuests)
		}
		if !e.eventDone(4) || w.exBagEntries(e, 2418) != 1 || r.script != nil || r.scriptCheckpoint != nil ||
			w.aiActors.activeScriptTrials != 0 || w.aiActors.scriptResume != (residentScriptResumeStats{Suspended: 1, Resumed: 1}) {
			t.Fatalf("expected one resumed rite and one reward: floor=%d goal=%q stats=%+v", e.floor, p.goal, w.aiActors.scriptResume)
		}
	})
}
