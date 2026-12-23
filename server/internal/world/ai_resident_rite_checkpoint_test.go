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

func TestResidentRiteSupplyCheckpoint(t *testing.T) {
	for _, mode := range []string{"resume", "party", "defeat", "casualty", "blocked", "completed", "expired", "edited", "unhealed"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, bid := riteCheckpointResident(t, w)
				p, r := e.aiActor, e.aiActor.resident
				if !w.runResidentScoredAction(e, bid) || r.script == nil || e.x == 114 && e.y == 663 {
					t.Fatal("fixture must start walking the native approach")
				}
				run := r.script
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
				cp := r.scriptCheckpoint
				switch mode {
				case "party", "defeat", "casualty", "blocked":
					if cp != nil || w.aiActors.scriptResume.Suspended != 0 {
						t.Fatal("unsafe interruption saved a checkpoint")
					}
					return
				}
				if cp == nil || cp.Program != bid.Script || w.resumeResidentScript(e) || r.scriptCheckpoint != cp {
					t.Fatal("returning should keep the original walk without starting it")
				}
				w.placeOnFloor(e, r.circuit.homeFloor, r.circuit.home.x, r.circuit.home.y, 0)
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
				}
				if mode != "resume" {
					if w.resumeResidentScript(e) || r.scriptCheckpoint != nil || w.aiActors.scriptResume.Dropped != 1 {
						t.Fatal("stale or unsafe checkpoint must be handed back")
					}
					return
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
					*now = now.Add(time.Second)
					e.stepTokens = 2
					w.stepAIResident(e)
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
				if !e.eventDone(4) || w.exBagEntries(e, 2418) != 1 || r.script != nil || r.scriptCheckpoint != nil ||
					w.aiActors.activeScriptTrials != 0 || w.aiActors.scriptResume != (residentScriptResumeStats{Suspended: 1, Resumed: 1}) {
					t.Fatalf("expected one resumed rite and one reward: floor=%d goal=%q stats=%+v", e.floor, p.goal, w.aiActors.scriptResume)
				}
			})
		})
	}
}
