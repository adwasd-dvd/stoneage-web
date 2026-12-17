package world

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func prepareSealGuide(e *entity) {
	e.char.Level = 100
	for _, id := range []int{4, 69, 70} {
		e.setEventDone(id)
	}
	e.setEventNow(71)
}

func TestSealGuide(t *testing.T) {
	w, db, g := setup(t)
	loadSealLibrary(t, w, false)
	c := newChar(t, db, "sealhint", 30611, 25, 22)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	check := func(script, text string) {
		t.Helper()
		cl.take()
		w.AssistCatalog(id)
		cat, ok := find[*proto.AssistCatalog](cl.take())
		if !ok {
			t.Fatal("catalog missing")
		}
		for _, h := range cat.Handoffs {
			if h.Group == "seal" {
				if h.Script != script || !strings.Contains(h.Hint, text) {
					t.Fatalf("expected %s %s, got %+v", script, text, h)
				}
				return
			}
		}
		t.Fatal("no seal hint")
	}
	check("", "前置")
	w.Do(func() { prepareSealGuide(w.players[id]) })
	check("", "先在本层收集")
	for i, next := range []string{sealClimbs[0], sealClimbs[1], sealClimbs[2], sealReturn} {
		giveItem(w, id, 19633+i)
		check(next, []string{"2层水原石", "3层火原石", "4层风原石", "换四色原石"}[i])
	}
	giveItem(w, id, sealStone)
	check("", "1层地之宝石")
	w.Do(func() {
		e := w.players[id]
		e.inv = &inventory{}
		verify := func(f int, want, phase string) {
			old := e.floor
			e.floor = f
			got, k := w.sealGuide(e)
			e.floor = old
			if got != want || k.Phase != phase {
				t.Errorf("at %d got %s %+v want %s %s", f, got, k, want, phase)
			}
		}
		verify(5000, sealFord, "route")
		verify(31301, sealTunnel, "route")
		verify(40, "", "pool")
		verify(30621, sealEntrance, "route")
		verify(30620, "", "gate")
		verify(30619, sealDescent, "route")
		for w.freeBagSlots(e) > 0 {
			if w.addItem(e.inv, w.newItem(g.Items[2187])) < 0 {
				t.Error("fill")
				return
			}
		}
		verify(30611, "", "space")
		for i := 0; i < 4; i++ {
			e.inv[len(e.inv)-1-i] = w.newItem(g.Items[19633+i])
		}
		verify(30611, sealReturn, "route")
		verify(30619, "", "exchange")
		e.inv = &inventory{}
		e.setEventDone(123)
		verify(30619, "", "recover")
		w.addItem(e.inv, w.newItem(g.Items[sealArmour]))
		verify(30619, "", "armour")
		e.setEventNow(72)
		verify(30619, "", "later")
		verify(30691, "", "feather")
		verify(30620, "", "gate")
		verify(30621, sealEntrance, "route")
		verify(40, "", "pool")
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestSealResidentHelp(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprint(changed), func(t *testing.T) {
			w, _, g := setup(t)
			loadSealLibrary(t, w, true)
			var e *entity
			var task *playerAssistTask
			var m scriptHelpModel
			var now time.Time
			w.Do(func() {
				w.aiActors.nextTick = w.now().Add(time.Hour)
				p := w.aiActors.profiles[aiCompanionProfiles]
				p.suspended = false
				e = w.placeAIActor(p, 30611, 25, 22)
				prepareSharedAssistResident(w, e)
				prepareSealGuide(e)
				w.addItem(e.inv, w.newItem(g.Items[19633]))
				now = w.now()
				w.now = func() time.Time { return now }
				w.aiActors.workLedger = residentLedgerOn
				w.EnableResidentLedgerModel()
				p.resident.workLedger = &residentWorkLedger{Life: e.char.ID}
				m = useTestScriptHelp(w, t.Context())
				if !w.advanceSealHunt(e) || e.assistTask == nil || e.assistTask.start.ID != sealClimbs[0] {
					t.Error("missing water route")
					return
				}
				task = e.assistTask
				e.stepTokens = 1
				w.advanceAssistTask(e, task)
				w.pausePlayerAssistTaskFor(e, assistReasonPath, "private")
				if !w.stepResidentSharedAssist(e) || task.help.request == nil {
					t.Errorf("no request %s %s", task.state, task.reason)
				}
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("setup")
			}
			f := nextScriptHelpFacts(t, m)
			k := f.QuestKnowledge
			if k == nil || k.Phase != "route" || !strings.Contains(k.Next, "2层水原石") || strings.Contains(k.Next, "private") || !f.PathReachableNow || f.PathRecheck != sealTransferRecheck {
				t.Fatalf("facts %+v path=%v recheck=%q", k, f.PathReachableNow, f.PathRecheck)
			}
			w.Do(func() {
				plan := w.assistHelpPlan(e, task)
				if plan.prompt() != verifiedExitPrompt || plan.landing != (assistRoutePoint{30611, 8, 4}) {
					t.Error("missing verified same-floor exit")
				}
				probe := *task
				training := *task.training
				route := *training.destination.script
				route.Steps = slices.Clone(route.Steps)
				training.destination.script = &route
				probe.training = &training
				if !plan.matches(w.assistHelpPlan(e, &probe)) {
					t.Error("identical checkpoint rejected")
				}
				route.Steps[1].To++
				changedPlan := w.assistHelpPlan(e, &probe)
				if changedPlan.prompt() != assistHelpPrompt || changedPlan.PathRecheck == sealTransferRecheck || plan.matches(changedPlan) {
					t.Error("stale stairs accepted")
				}
			})
			if changed {
				w.Do(func() { w.addItem(e.inv, w.newItem(g.Items[19634])) })
			}
			m.reply <- `{"goal":"retry"}`
			waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
			w.Do(func() {
				if changed {
					if task.state != "paused" || w.aiActors.scriptHelp.Resident.Executed != 0 {
						t.Error("retried stale route")
					}
					if next, _ := w.sealGuide(e); next != sealClimbs[1] {
						t.Error("expected fire route", next)
					}
					return
				}
				for i := 0; i < 120 && task.state == "running" && e.floor != 30612; i++ {
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.advanceAssistTask(e, task)
				}
				if e.floor != 30612 || w.aiActors.scriptHelp.Resident.Executed != 1 {
					t.Errorf("no progress %d %s %s", e.floor, task.state, task.reason)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}

func TestSealPlayerTransferHelp(t *testing.T) {
	w, db, g := setup(t)
	loadSealLibrary(t, w, false)
	c := newChar(t, db, "sealtransfer", 30611, 25, 22)
	client := &fakeClient{}
	w.Enter(c, client)
	w.Do(func() {
		e := w.players[int(c.ID)]
		prepareSealGuide(e)
		w.addItem(e.inv, w.newItem(g.Items[19633]))
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: sealClimbs[0]})
		if task == nil {
			t.Errorf("start: %+v", res)
			return
		}
		e.stepTokens = 1
		w.advanceAssistTask(e, task)
		w.pausePlayerAssistTaskFor(e, assistReasonPath, "blocked")
		for _, choice := range []string{"keep", "check", "retry"} {
			client.take()
			q := &assistHelpRequest{plan: w.assistHelpPlan(e, task), deadline: w.now().Add(assistHelpDeadline)}
			task.help.request = q
			w.settleAssistHelp(e, task, q, choice, false)
			reply, ok := find[*proto.AssistHelpStatus](client.take())
			if !ok || !strings.Contains(reply.Detail, sealTransferRecheck) || (reply.PreviewID != "") != (choice == "retry") || task.state != "paused" {
				t.Errorf("%s: %+v", choice, reply)
				return
			}
			if choice == "retry" {
				route := *task.training.destination.script
				route.Steps = slices.Clone(route.Steps)
				route.Steps[1].At[0]++
				task.training.destination.script = &route
				if w.applyAssistHelp(e, task, q) || task.state != "paused" {
					t.Error("accepted changed stairs on confirmation")
				}
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
