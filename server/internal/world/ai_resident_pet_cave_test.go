package world

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestResidentPetCaveJourney(t *testing.T) {
	for _, gap := range []time.Duration{aiTickGap, time.Second} {
		t.Run(gap.String(), func(t *testing.T) { testResidentPetCave(t, gap) })
	}
}
func testResidentPetCave(t *testing.T, gap time.Duration) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	en := petEnemy(t, g, 2)
	w.Do(func() {
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.suspended = false
		if gap == time.Second {
			p.key = "ai-player:v1:1:reef"
			w.EnableFixedResidentLevelingCampaign()
		}
		e := w.placeAIActor(p, 300, 157, 209)
		e.char.Level, e.char.Points = 80, 0
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.inv = &inventory{}
		e.pets = parsePets("")
		pet, m := w.petFromEnemy(en), w.petFromEnemy(g.Battle.Enemies[1479])
		pet.Owner, pet.Level = e.char.ID, 100
		pet.HP, pet.VariableAI = w.petMaxHP(pet), 10000
		m.Owner, m.Level, m.LimitLevel = e.char.ID, 79, 79
		e.pets.Pets[2], e.pets.Pets[1], e.pets.Battle = pet, m, 2
		for _, f := range []int{4, 69, 70, 39, 40, 42, 46} {
			e.setEventDone(f)
		}
		if w.characterRebirthQualification(e) == "" || w.residentBlessingCandidate(e, nil) == nil || !strings.Contains(w.shinzoKnowledge(e, shinzoQuest).Next, "入洞") {
			t.Error("unexpected prerequisites", w.characterRebirthQualification(e), w.petBlessingAdvice(e))
			return
		}
		if gap == time.Second && (!residentCampaignProfile(e) || !w.residentSeeksRebirthGuardian(e) || w.residentQuestTravelPet(e) < 0) {
			t.Error("missing competing character campaign")
			return
		}
		east := *e
		east.x, east.y = 527, 148
		if w.canReachPetCaveEntrance(&east) || strings.Contains(w.petCaveAdvice(&east), "选「漆黑洞窟入洞」") {
			t.Error("claimed disconnected east field")
		}
		if w.pursueResidentActivity(e, "dark-cave-entry") {
			t.Error("unbound walk")
		}
		entry, _ := playerAssistPlan(playerQuestPrefix + "dark-cave-entry")
		check := func(why string) {
			if st, ok := w.residentActivityStep(e, entry); ok && st.Blocked == "" {
				t.Errorf("allowed %s", why)
			}
		}
		e.clearEvent(42)
		check("missing cave")
		e.setEventDone(42)
		e.char.Level = 79
		check("level")
		e.char.Level = 80
		m.Owner++
		check("borrowed MM")
		m.Owner--
		e.pets.Pets[1] = nil
		check("missing MM")
		e.pets.Pets[1] = m
		if k := w.questKnowledgeFor(e, entry.ID); k == nil || k.Dark != nil || !strings.Contains(k.Next, entry.Title) {
			t.Error("wrong cave guide", k)
		}
		if k := w.questKnowledgeFor(e, darkChainID); k == nil || k.Dark == nil {
			t.Error("lost character guide")
		}
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		fights := 0
		last := 0
		changed, resumed, grace := false, false, false
		prev := ""

		for i := 0; i < 12000 && !e.eventNow(71); i++ {
			activity := ""
			if r := p.resident.script; r != nil {
				activity = r.activityID
				if r.activityGrace {
					grace = true
				}
				if gap == time.Second && !resumed && e.floor == 32006 && r.cavePets != nil {
					w.removeAIActor(p)
					raw, err := json.Marshal(p.resident.scriptCheckpoint)
					var cp scriptCheckpoint
					if err != nil || json.Unmarshal(raw, &cp) != nil || cp.Resident == nil || cp.Resident.CavePair == "" {
						t.Error("missing cave checkpoint")
						return
					}
					p.resident.scriptCheckpoint = &cp
					e = w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
					if e == nil || e.pets.Pets[2] == pet {
						t.Error("failed to rebuild roster")
						return
					}
					pet, m = e.pets.Pets[2], e.pets.Pets[1]
					m.Str++
					if why, _ := w.residentCheckpointProblem(e, &cp); !strings.Contains(why, "已变化") {
						t.Error("accepted changed MM", why)
					}
					m.Str--
					pet.Dex++
					if why, _ := w.residentCheckpointProblem(e, &cp); !strings.Contains(why, "已变化") {
						t.Error("accepted changed target", why)
					}
					pet.Dex--
					if why, wait := w.residentCheckpointProblem(e, &cp); why != "" || wait {
						t.Error("cannot resume", why, wait)
						return
					}
					resumed = true
				}
				if !changed && r.cavePets != nil && e.floor == 32002 {
					plan, _ := playerAssistPlan(playerQuestPrefix + activity)
					if step, ok := w.residentActivityStep(e, plan); !ok || step.Blocked != "" {
						t.Error("missing ongoing route", step.Blocked)
						return
					}
					copyPet := *pet
					e.pets.Pets[2] = &copyPet
					if step, ok := w.residentActivityStep(e, plan); ok && step.Blocked == "" {
						t.Error("allowed switched target")
					}
					e.pets.Pets[2] = pet
					e.pets.Pets[1] = nil
					if step, ok := w.residentActivityStep(e, plan); ok && step.Blocked == "" {
						t.Error("allowed missing MM")
					}
					e.pets.Pets[1] = m
					changed = true
				}
			}
			if activity != prev {
				t.Log(i, "script", activity, e.floor, e.x, e.y, p.goal)
				prev = activity
			}
			if last != e.floor {
				last = e.floor
				t.Log(i, last, e.x, e.y, p.goal)
			}
			if e.fight != nil {
				if e.floor != 32010 && e.floor != 32020 {
					t.Errorf("unexpected fight %d", e.floor)
					return
				}
				fights++
				room := e.fight.room
				for j, f := range e.fight.b.F {
					if j >= 10 && f != nil {
						f.HP = 0
					}
				}
				w.aiBattleCommands(e)
				if e.fight != nil {
					w.tryResolve(room)
				}
			}
			e.stepTokens = StepBurst
			now = now.Add(gap)
			w.stepAIActors(now, true, false, false)
			if e.floor != 300 && (e.floor < 32001 || e.floor > 32021) {
				break
			}
		}
		if gap == time.Second && (!resumed || !grace || w.aiActors.scriptResume.Resumed == 0) {
			t.Errorf("missing checkpoint or grace %v %v %+v", resumed, grace, w.aiActors.scriptResume)
		}
		if !changed || fights != 2 || !e.eventNow(71) || e.pets.Pets[1] != nil || e.pets.Pets[2] != pet || pet.Trans != 1 || pet.Level != 1 || e.char.Trans != 0 {
			t.Errorf("stalled %d (%d,%d) fights=%d goal=%q quest=%q script=%v battle=%d ride=%d advice=%s", e.floor, e.x, e.y, fights, p.goal, residentSelectedBid(p.resident.intent).Quest, p.resident.script != nil, e.pets.Battle, e.pets.Ride, w.petBlessingAdvice(e))
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

// Use the player's separate route buttons, never the character confirmation.
// As in the shared route tests, resolve each real boss encounter as a win.
func TestPlayerPetCaveJourney(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "pet-cave", 300, 157, 209)
	c.Level = 80
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	en := petEnemy(t, g, 2)
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 0
		e.pets = parsePets("")
		pet, m := w.petFromEnemy(en), w.petFromEnemy(g.Battle.Enemies[1479])
		pet.Owner, pet.Level = e.char.ID, 100
		m.Owner, m.Level = e.char.ID, 79
		e.pets.Pets[2], e.pets.Pets[1], e.pets.Battle = pet, m, 2
		for _, f := range []int{4, 69, 70, 39, 40, 42, 46} {
			e.setEventDone(f)
		}
	})
	for _, leg := range []struct {
		id            string
		boss, landing int
	}{{"dark-cave-entry", 0, 32001}, {"dark-cave-maze", 32010, 32011}, {"dark-cave-upper", 32020, 32021}} {
		key := playerQuestPrefix + leg.id
		w.Do(func() {
			e := w.players[id]
			plan, ok := playerAssistPlan(key)
			k := w.questKnowledgeFor(e, key)
			if !ok || k == nil || !strings.Contains(k.Next, plan.Title) || w.playerAssistRebirthEntry(e).Reason == "" {
				t.Errorf("wrong guide %s %+v", key, k)
			}
		})
		if t.Failed() {
			return
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: key, Action: "start"})
		w.Do(func() {
			e := w.players[id]
			now, clock := w.now(), w.now
			defer func() { w.now = clock }()
			w.now = func() time.Time { return now }
			for range 3600 {
				if e.fight != nil || e.assistTask == nil || e.assistTask.state != "running" {
					break
				}
				now = now.Add(time.Second)
				w.tickPlayerAssistTasks()
			}
			if leg.boss > 0 && (e.floor != leg.boss || e.fight == nil) {
				t.Errorf("%s stopped before boss %d at %d", key, leg.boss, e.floor)
			}
		})
		if t.Failed() {
			return
		}
		if leg.boss > 0 {
			cl.take()
			npcEnemyWin(t, w, id, cl)
		}
		w.Do(func() {
			e := w.players[id]
			if task := e.assistTask; task != nil {
				clock := w.now
				defer func() { w.now = clock }()
				w.now = func() time.Time { return task.retryAt.Add(time.Second) }
				w.tickPlayerAssistTasks()
			}
			if e.floor != leg.landing || e.assistTask != nil || e.char.Trans != 0 || e.eventNow(71) || e.pets.Pets[1] == nil || e.pets.Pets[2].Trans != 0 {
				t.Errorf("unexpected landing %s at %d", key, e.floor)
			}
		})
		if t.Failed() {
			return
		}
	}
}
