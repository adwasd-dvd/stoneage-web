package world

import (
	"fmt"
	"sa/server/internal/proto"
	"strings"
	"testing"
	"time"
)

func TestJOTPublicGuide(t *testing.T) {
	checkNearbyGuide(t, "南岛环岛怎么报名", "南岛环岛要多少钱", "南岛环岛2561", "南岛环岛在哪领奖")
	facts := JOTReferences()
	if len(facts) != 28 {
		t.Fatal(len(facts))
	}
	var brain AIActorBrain
	for i, f := range facts {
		n, b := i%14, i/14
		if f.FlowerDone != (b == 1) || f.Line != []string{"A", "B"}[b] || f.Step != n || f.FullRouteReturnBefore != (n == 13 || b == 0 && (n == 4 || n == 5 || n == 11) || b == 1 && n == 12) {
			t.Fatal(f)
		}
		if n == 0 {
			if f.Stone != 0 || f.Floor != 3000 || f.X != 85 || f.Y != 93 {
				t.Fatal(f)
			}
			continue
		}
		hits := brain.QueryGuide(fmt.Sprintf("#%d", f.Stone))
		if f.Stone != 2551+n || len(hits) != 1 || !strings.Contains(hits[0].Excerpt, fmt.Sprintf("%s线地图%d（%d,%d）", f.Line, f.Floor, f.X, f.Y)) || !strings.Contains(hits[0].Excerpt, jotBranchHint) || len([]rune(hits[0].Excerpt)) > MaxChatRunes {
			t.Fatal(f, hits)
		}
	}
	for _, q := range []string{"#2551", "#2565", "南岛环岛25610", "我有2561吗", "南岛环岛我走哪条线", "南岛环岛2561答案"} {
		if _, ok := jotGuide(q); ok {
			t.Error(q)
		}
	}
}

func TestJOTDuplicateGuide(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "duplicate", 3000, 85, 94)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		for _, id := range []int{2552, 2564} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		k := w.questKnowledgeFor(e, jotA)
		if k == nil || k.JOT != nil || k.Phase != "unconfirmed" || !strings.Contains(k.Next, "重复") {
			t.Errorf("%+v", k)
		}
	})
}

func TestJOTResidentHelp(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprint(changed), func(t *testing.T) {
			w, _, g := setup(t)
			var e *entity
			var task *playerAssistTask
			var m scriptHelpModel
			var now time.Time
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				w.aiActors.nextTick = w.now().Add(time.Hour)
				p := w.aiActors.profiles[aiCompanionProfiles]
				e = w.placeAIActor(p, 3000, 85, 94)
				prepareSharedAssistResident(w, e)
				e.char.Level, e.char.Gold = 95, 50000
				w.addItem(e.inv, w.newItem(g.Items[2552]))
				for range 5 {
					w.addItem(e.inv, w.newItem(g.Items[13063]))
				}
				now = w.now()
				w.now = func() time.Time { return now }
				w.aiActors.workLedger = residentLedgerOn
				w.EnableResidentLedgerModel()
				p.resident.workLedger = &residentWorkLedger{Life: e.char.ID}
				m = useTestScriptHelp(w, t.Context())
				a, _ := w.jotEntry(e)
				if a.ID != jotA || !w.startResidentSharedGoal(e, proto.AssistTaskControl{ID: a.ID, ConfirmItems: a.MaterialIDs}, a.Title, nil) {
					t.Errorf("start %+v", a)
					return
				}
				task = e.assistTask
				e.stepTokens = 1
				w.advanceAssistTask(e, task)
				w.pausePlayerAssistTaskFor(e, assistReasonPath, "private")
				if !w.stepResidentSharedAssist(e) || task.help.request == nil {
					t.Errorf("no request %v %v", task.state, task.reason)
				}
			})
			if t.Failed() {
				return
			}
			f := nextScriptHelpFacts(t, m)
			k := f.QuestKnowledge
			if k == nil || k.JOT == nil || *k.JOT != jotFact(0, 1) || !f.PathReachableNow {
				t.Fatalf("facts %+v path=%v", k, f.PathReachableNow)
			}
			if changed {
				w.Do(func() { e.setEventDone(2) })
			}
			m.reply <- `{"goal":"retry"}`
			waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
			w.Do(func() {
				if changed {
					if task.state != "paused" || !w.hasItem(e, 2552) || w.hasItem(e, 2553) || w.aiActors.scriptHelp.Resident.Executed != 0 {
						t.Error("stale route retried")
					}
					return
				}
				for i := 0; i < 80 && task.state == "running" && !w.hasItem(e, 2553); i++ {
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.advanceAssistTask(e, task)
				}
				if !w.hasItem(e, 2553) || w.hasItem(e, 2552) || w.aiActors.scriptHelp.Resident.Executed != 1 {
					t.Errorf("no progress %v %v %d,%d", task.state, task.reason, e.x, e.y)
				}
			})
		})
	}
}
