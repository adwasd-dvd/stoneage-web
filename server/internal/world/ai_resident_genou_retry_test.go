package world

import (
	"encoding/json"
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestResidentGenouRetry2703(t *testing.T) {
	t.Run("expiry_clears_protection_not_same_build_and_reload_keeps_scope", func(t *testing.T) {
		w, _, _ := setup(t)
		w.Do(func() {
			e, clock, _ := ledgerResident(t, w, "on")
			r := e.aiActor.resident
			start := *clock
			plan := activityPlanByID(t, genouQuestID)
			var guard *entity
			for _, stage := range plan.Stage {
				if stage.Target.Floor == 11208 && stage.Target.Action == "battle" {
					guard = w.residentActivityGuard(stage.Target, true)
					break
				}
			}
			if genouRetryGuard(guard) != 11208 {
				t.Fatal("real guard data missing")
			}
			before := w.residentTrainingLoadout(e)
			ft := &fight{room: &battleRoom{npc: guard, members: []*entity{e}}, initialTrainingLoadout: &before}
			w.noteGenouGuardOutcome(e, ft, "escape")
			if len(r.genouGuardLosses) != 0 {
				t.Fatal("escape is not a recorded defeat")
			}
			w.noteGenouGuardOutcome(e, ft, "lose")
			cash, bag := e.char.Gold, e.inv.String()
			raw, err := json.Marshal(aiActorSave{GenouGuardLosses: validGenouLosses(r.genouGuardLosses, e.char.ID, start)})
			if err != nil {
				t.Fatal(err)
			}
			saved := aiActorSave{}
			if err := json.Unmarshal(raw, &saved); err != nil {
				t.Fatal(err)
			}
			if len(saved.GenouGuardLosses) != 1 || len(validGenouLosses(saved.GenouGuardLosses, e.char.ID+1, start)) != 0 {
				t.Fatal("negative evidence must survive same life only")
			}
			r.genouGuardLosses = validGenouLosses(saved.GenouGuardLosses, e.char.ID, start)
			for _, sec := range []int{1499, 1500, 1501} {
				*clock = start.Add(time.Duration(sec) * time.Second)
				if why := w.genouPaidRetryBlock(e); why == "" {
					t.Fatalf("same formation admitted after %d seconds", sec)
				}
				if w.genouResumeCooling(e, residentBid{Quest: genouQuestID}, *clock) != (sec < 1500) {
					t.Fatalf("wrong protection boundary at %d", sec)
				}
			}
			// Change identity without improving derived combat stats; do not
			// conflate same pet/slot/level with the actual opening build.
			slot := e.pets.Battle
			oldPet := w.petAt(e, slot)
			if oldPet == nil {
				t.Fatal("fixture requires a selected battle pet")
			}
			other := *oldPet
			other.FreeName = "new-name-same-power"
			e.pets.Pets[slot] = &other
			if w.genouPaidRetryBlock(e) == "" {
				t.Fatal("identity alone unlocked payment")
			}
			e.pets.Pets[slot] = oldPet
			if w.genouPaidRetryBlock(e) == "" {
				t.Fatal("putting the original pet back unlocked payment")
			}
			*clock = start.Add(residentScriptFailMemory)
			if w.genouPaidRetryBlock(e) != "" || len(validGenouLosses(saved.GenouGuardLosses, e.char.ID, *clock)) != 0 || cash != e.char.Gold || bag != e.inv.String() {
				t.Fatal("expired evidence changed assets or still blocked the new decision")
			}
		})
	})

	t.Run("learned_tactic_requires_a_real_safe_extra_knockout", func(t *testing.T) {
		skill := &data.Skill{ID: 541, Field: 1, Func: "PETSKILL_WildViolentAttack", Option: "攻%+100 防%-35 回避30", Target: data.MagicTargetOtherWithoutMyself}
		b := battle.New(rand.New(rand.NewPCG(3, 9)))
		owner := &battle.Fighter{Player: true, Slot: 0, Quick: 150, Atk: 85, Def: 80, HP: 600, MaxHP: 600, Weapon: -1}
		pet := &battle.Fighter{Pet: true, Slot: 5, Quick: 155, Atk: 140, Def: 90, HP: 500, MaxHP: 500, Weapon: -1, Loyalty: 100}
		foe := &battle.Fighter{Slot: 15, Quick: 10, Atk: 20, Def: 75, Weapon: -1}
		for _, f := range []*battle.Fighter{owner, pet, foe, {Slot: 16, Atk: 22, HP: 200, MaxHP: 200}} {
			b.Add(f)
		}
		ft := &fight{b: b}
		stance := pet.EstimatePhysicalStance(skill)
		normal := b.EstimateNormalHit(owner, foe) + b.EstimateNormalHit(pet, foe)
		withSkill := b.EstimateNormalHit(owner, foe) + b.EstimateNormalHit(&stance, foe)/10*7
		foe.HP, foe.MaxHP = normal+1, normal+1
		if withSkill < foe.HP {
			t.Fatal("fixture had no genuine damage margin")
		}
		if genouFinishingSkill(ft, pet, foe.Slot) != nil {
			t.Fatal("unlearned tactic used")
		}
		pet.Skills[0] = skill
		if genouFinishingSkill(ft, pet, foe.Slot) != skill {
			t.Fatal("the faster safe knockout was ignored")
		}
		foe.HP = normal
		if genouFinishingSkill(ft, pet, foe.Slot) != nil {
			t.Fatal("overkill counted as improvement")
		}
		foe.HP = normal + 1
		pet.Loyalty = 69
		if genouFinishingSkill(ft, pet, foe.Slot) != nil {
			t.Fatal("unreliable tactic accepted")
		}
	})

	t.Run("protected_resume_keeps_attempt_step_and_deadline_untouched", func(t *testing.T) {
		w, _, _ := setup(t)
		w.Do(func() {
			e, clock, _ := ledgerResident(t, w, "on")
			r := e.aiActor.resident
			program := &activities.Script{ID: "2703-genou", Category: "任务", Title: "玄黄洞窟", Code: [][]string{{"activity", genouQuestID}}}
			w.aiActors.activityScripts = map[string]*activities.Script{genouQuestID: program}
			w.aiActors.scripts[program.ID] = program
			bid := residentBid{Goal: "quest", Quest: genouQuestID, Script: program.ID}
			l := w.ensureResidentWorkLedger(e)
			res := &residentWorkResume{Bid: bid, Key: residentBidWorkKey(bid), Deadline: clock.Add(time.Hour), Tries: 1}
			l.Resume = res
			until := clock.Add(time.Duration(1500) * time.Second)
			r.nativeRouteFees = map[string]time.Time{genouDeathHoldKey: until}
			cp := w.newScriptCheckpoint(e, program.ID, program.Title, 7)
			cp.Resident = &residentScriptResume{ActivityID: genouQuestID, EntryRebirth: e.char.Trans,
				GenouStep: &genouStepCheckpoint{Life: e.char.ID, Stage: 2, Flags: genouStepFlags(e)}, Frames: []scriptCheckpointFrame{{Script: program.ID, PC: 0}}}
			r.scriptCheckpoint = cp
			cash, inv, deadline := e.char.Gold, e.inv.String(), res.Deadline
			*clock = until.Add(-time.Second)
			if why, wait := w.residentCheckpointProblem(e, cp); why != "" || !wait {
				t.Fatalf("the original checkpoint should wait, got %q wait=%t", why, wait)
			}
			w.applyResidentWorkResume(e, l, *clock)
			if l.Resume != res || r.scriptCheckpoint != cp || cp.Step != 7 || res.Tries != 1 || !res.NextTry.IsZero() ||
				!res.Deadline.Equal(deadline) || cash != e.char.Gold || inv != e.inv.String() || w.residentWorkResumePending(e) {
				t.Fatal("protection changed the checkpoint, attempts, deadline, or holdings")
			}
			cp.Resident.GenouStep.Life++
			if why, wait := w.residentCheckpointProblem(e, cp); why == "" || wait {
				t.Fatal("other-life checkpoint must be recognized as stale even during protection")
			}
		})
	})
}
