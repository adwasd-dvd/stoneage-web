package world

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func miningSpaceFixture(e *entity) {
	e.char.Level, e.char.Gold = 80, 10_000
	e.setEventNow(64)
	e.setEventNow(55)
	e.setEventDone(65)
	e.setEventDone(66)
}

func TestMiningSpaceKnowledge(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		floor, ore, free, need int
		book                   bool
	}{
		{"full", 10603, 0, 0, 5, true},
		{"one free", 10603, 0, 1, 5, true},
		{"approach", 100, 2, 2, 3, true},
		{"last ore", 10603, 4, 1, 1, true},
		{"ready", 10603, 0, 5, 5, true},
		{"before purchase", 100, 0, 5, 6, false},
		{"partial before purchase", 100, 2, 4, 4, false},
		{"appraise", 10605, 5, 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "ore-space", tc.floor, 41, 24)
			w.Enter(c, &fakeClient{})
			w.Do(func() {
				e := w.players[int(c.ID)]
				w.placeOnFloor(e, tc.floor, 41, 24, 0)
				if tc.floor == 100 {
					w.placeOnFloor(e, 100, 411, 337, 0)
				}
				miningSpaceFixture(e)
				if tc.book {
					w.addItem(e.inv, w.newItem(g.Items[2477]))
				}
				for range tc.ore {
					w.addItem(e.inv, w.newItem(g.Items[2471]))
				}
				var extras []int
				for w.freeBagSlots(e) > tc.free {
					slot := w.addItem(e.inv, w.newItem(g.Items[2469]))
					if slot < 0 {
						t.Error("cannot fill bag")
						return
					}
					extras = append(extras, slot)
				}
				p, _ := playerAssistPlan("quest:hero-water-stone")
				step, ok := w.playerActivityStep(e, p)
				short := tc.free < tc.need
				if !ok || step.BagNeed != tc.need || miningBagShortage(step) != short || (step.Blocked != "") != short {
					t.Errorf("wrong stage ok=%v need=%d task=%s block=%s", ok, step.BagNeed, step.Task, step.Blocked)
					return
				}
				task := &playerAssistTask{plan: p, state: "running"}
				for _, a := range []*playerAssistTask{task, {mine: &mineRun{book: tc.book, ore: tc.ore}}} {
					k := w.assistHelpPlan(e, a).QuestKnowledge
					if k == nil || k.NeedFree != tc.need || k.FreeBag != tc.free {
						t.Errorf("help=%+v", k)
					}
				}
				if !short {
					return
				}
				for _, id := range []string{mineID, "quest:hero-water-stone"} {
					gaps := w.playerEntryGaps(e, id).missing
					if len(gaps) != 1 || gaps[0].Kind != shortfallBag || gaps[0].Have != tc.free || gaps[0].Need != tc.need {
						t.Errorf("wrong gaps %s %+v", id, gaps)
					}
				}
				e.assistTask = task
				w.stepPlayerNativeActivity(e, task, step)
				before := w.assistHelpPlan(e, task)
				if task.state != "paused" || task.reason != assistReasonBagFull || task.resume.bag != tc.need {
					t.Error("missing auto-resume condition")
					return
				}
				for _, slot := range extras[:tc.need-tc.free] {
					if w.assistResumeMet(e, task.resume) {
						t.Error("early resume")
					}
					e.inv[slot] = nil
				}
				if before.matches(w.assistHelpPlan(e, task)) {
					t.Error("stale reply accepted")
				}
				w.advanceAssistTask(e, task)
				if e.assistTask != task || task.state != "running" || e.char.Gold != 10_000 || w.countItem(e, 2471) != tc.ore {
					t.Errorf("resume changed task, ore or gold: %s", task.state)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}

func TestMiningSpaceResidentRecovery(t *testing.T) {
	t.Run("only supplies", func(t *testing.T) { testMiningSpaceRecovery(t, false) })
	t.Run("starter experience gift", func(t *testing.T) { testMiningSpaceRecovery(t, true) })
}

func testMiningSpaceRecovery(t *testing.T, withGift bool) {
	w, _, g := setup(t)
	var e *entity
	var run *residentScriptRun
	var m scriptHelpModel
	var now time.Time
	var meat, gift int
	tick := func() {
		w.stepAIResident(e)
		w.observeResidentWorkLedger(e)
		l := e.aiActor.resident.workLedger
		if w.aiActors.activeScriptTrials != 1 || l == nil || l.current.Key != "quest:"+heroWaterStonePlan || l.Resume != nil || w.aiActors.workLedgerStats.Resumed != 0 {
			t.Errorf("lost original work key or incorrect ledger resume, same run=%v returning=%v active=%d", e.aiActor.resident.script == run, e.aiActor.resident.returning, w.aiActors.activeScriptTrials)
		}
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		now = w.now()
		w.now = func() time.Time { return now }
		w.EnableAIResidentExpeditions()
		w.EnableResidentPacing()
		w.aiActors.workLedger = residentLedgerOn
		w.aiActors.nextTick = now.Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		e = w.placeAIActor(p, 100, 411, 337)
		miningSpaceFixture(e)
		e.char.HP, _ = w.maxHPMP(e)
		// The regular scheduler can also consume a starter experience
		// boost on the purchase tick. Account for that slot separately.
		if withGift {
			for _, it := range e.inv {
				if it != nil {
					if power, _ := residentExperienceItem(w.itemDef(it)); power > 0 {
						gift = it.ID
						break
					}
				}
			}
			if gift == 0 || w.countItem(e, gift) != 1 {
				t.Error("missing single starter boost")
				return
			}
		} else {
			e.inv = &inventory{}
		}
		for w.freeBagSlots(e) > 0 {
			if w.addItem(e.inv, w.newItem(g.Items[1234])) < 0 {
				t.Error("cannot fill bag")
				return
			}
		}
		meat = w.countItem(e, 1234)
		m = useTestScriptHelp(w, t.Context())
		w.startResidentScript(e, &residentHeroWaterStoneScript)
		run = p.resident.script
		help, ok := w.interpreterPlan(e, run)
		if !ok || help.QuestKnowledge == nil || help.QuestKnowledge.NeedFree != 6 {
			t.Errorf("interpreter help %+v", help.QuestKnowledge)
			return
		}
		tick()
		if p.resident.review == "" || w.hasItem(e, 2477) || w.freeBagSlots(e) != 0 {
			t.Errorf("missing block %s free=%d returning=%v active=%d", p.goal, w.freeBagSlots(e), p.resident.returning, w.aiActors.activeScriptTrials)
			return
		}
		now = now.Add(time.Second)
		tick()
	})
	if t.Failed() {
		return
	}
	select {
	case raw := <-m.input:
		var o actorObservation
		if err := json.Unmarshal([]byte(raw), &o); err != nil || o.QuestKnowledge == nil || o.QuestKnowledge.FreeBag != 0 || o.QuestKnowledge.NeedFree != 6 || !strings.Contains(o.QuestKnowledge.Next, "5 格") {
			t.Fatalf("wrong automatic diagnosis %v %+v", err, o.QuestKnowledge)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no automatic request")
	}
	m.reply <- `{"diagnosis":"先整理背包，为矿石和权利书留空位","goal":"explore"}`
	waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
	w.Do(func() {
		p := e.aiActor
		now = now.Add(time.Minute)
		tick()
		if p.resident.script != run || run.pc != 0 || w.freeBagSlots(e) != 6 || e.char.Gold != 10000 || w.countItem(e, 1234) != meat || w.aiActors.activityReviews.Advanced != 0 {
			t.Errorf("unsafe preparation goal=%s free=%d gold=%d stats=%+v", p.goal, w.freeBagSlots(e), e.char.Gold, w.aiActors.activityReviews)
			return
		}
		now = now.Add(time.Second)
		tick()
		plan, _ := playerAssistPlan("quest:hero-water-stone")
		next, ok := w.residentActivityStep(e, plan)
		wantFree := 5
		if withGift {
			if e.addExp.secs <= 0 || w.countItem(e, gift) != 0 {
				t.Error("starter boost not consumed")
			}
			wantFree++
		}
		if !ok || next.Target.Action != "gate" || next.BagNeed != 5 || next.Blocked != "" || p.resident.script != run || run.pc != 0 || w.freeBagSlots(e) != wantFree || w.countItem(e, 2477) != 1 || e.char.Gold != 9000 || w.countItem(e, 1234) != meat {
			t.Errorf("original step did not execute goal=%s free=%d gold=%d next=%s need=%d", p.goal, w.freeBagSlots(e), e.char.Gold, next.Target.Action, next.BagNeed)
		}
		if got := w.aiActors.activityReviews; got != (ActivityReviewStats{Requested: 1, Diagnosed: 1, Accepted: 1, Advanced: 1}) {
			t.Errorf("review %+v", got)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

// A full bag at the mining stage must reach both the planner and the
// public help board. Neither is permission to discard quest materials.
func TestMiningSpaceBlockedAtMine(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		es, now := bbsResidents(t, w, 1, true)
		w.EnableAIResidentExpeditions()
		e := es[0]
		w.placeOnFloor(e, 10603, 41, 24, 0)
		miningSpaceFixture(e)
		w.addItem(e.inv, w.newItem(g.Items[2477]))
		for w.freeBagSlots(e) > 0 {
			it := w.newItem(g.Items[1234])
			it.QuestReward = true
			if w.addItem(e.inv, it) < 0 {
				t.Error("cannot fill bag")
				return
			}
		}
		run := w.newResidentScriptRun(e, &residentHeroWaterStoneScript, time.Hour)
		e.aiActor.resident.script = run
		bag := *e.inv
		for range 2 {
			w.stepResidentScript(e)
			*now = now.Add(time.Minute)
		}
		posts := w.aiActors.bbs.posts
		if len(posts) != 1 || posts[0].Event == nil || posts[0].Event.QuestHelp == nil {
			t.Error("missing public bag request")
			return
		}
		h := posts[0].Event.QuestHelp
		if h.Reason != "bag" || h.Need != 5 || h.Resolved || h.Quest != heroWaterStonePlan {
			t.Errorf("wrong public help %+v", h)
		}
		help, ok := w.interpreterPlan(e, run)
		if !ok || help.QuestKnowledge == nil || help.QuestKnowledge.NeedFree != 5 || help.QuestKnowledge.FreeBag != 0 {
			t.Errorf("plan %+v", help.QuestKnowledge)
		}
		if *e.inv != bag || e.aiActor.resident.script != run || run.pc != 0 || e.fight != nil || e.char.Gold != 10000 || w.aiActors.activityReviews.Advanced != 0 {
			t.Error("unsafe progress")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
