package world

import (
	"maps"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestScript2ManualGateJourney(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		path = "../activities/imports/script2-pilot.json"
	}
	for _, id := range []string{"s2-36b04297da5e", "s2-864e072cc5ae", "s2-e1fb0e978102", "s2-e8f37b3259e2"} {
		t.Run(id, func(t *testing.T) {
			w, client, pid, _, now := gapPlayer(t, "manual-gate")
			g := script2Handoffs[id]
			var account int64
			var gold, cursor int
			drive := func(e *entity, task *playerAssistTask) {
				for range 3500 {
					if task.state != "running" {
						break
					}
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.tickPlayerAssistTasks()
				}
			}
			checkPaused := func(e *entity, task *playerAssistTask) bool {
				drive(e, task)
				if task.training.step != cursor || task.state != "paused" || !strings.Contains(task.detail, g.name) ||
					e.floor != g.floor || (activities.Point{e.x, e.y}) != g.from || e.window != nil || e.char.Gold != gold {
					t.Errorf("premature resume: step %d, %d %d,%d %s %s", task.training.step, e.floor, e.x, e.y, task.state, task.detail)
					return false
				}
				return true
			}
			w.Do(func() {
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				d := w.importedAssistRoutes[id]
				if d.program == nil || !routeNeedsPlayer(d.script) {
					byID := map[string]*activities.Script{}
					for _, p := range w.assistPrograms {
						byID[p.ID] = p
					}
					if p := byID[id]; p != nil {
						_, err := w.compileScript2Route(p, byID)
						t.Log(err)
					}
					t.Error("missing player handoff")
					return
				}
				if w.residentSharedAssistProgram(d.program) {
					t.Error("manual handoff offered as unattended route")
					return
				}
				e := w.players[pid]
				origin := d.program.Requirements().At
				w.placeOnFloor(e, origin.Floor, origin.Anchor[0], origin.Anchor[1], 0)
				e.char.Level, e.char.HP = 135, -1
				w.Rules.EncounterRate = 1
				for _, event := range []int{4, 69, 70, 71, 81, 88, 89} {
					e.setEventDone(event)
				}
				for _, event := range []int{72, 71, 82, 83} {
					e.setEventNow(event)
				}
				w.giveDrops(e, []int{2422, 2414, 19714}, nil)
				// A positive reply alone can leave the player where they are
				// or send them to a different map. Do not present it as ready.
				checkGate := func(missing bool) {
					chain := w.contractChain(e, d.program)
					if len(chain) != 3 || chain[1].ID != id+"-2" || (chain[1].State == chainMissing) != missing {
						t.Errorf("panel gate missing=%v: %+v", missing, chain)
					}
				}
				switch id {
				case "s2-36b04297da5e":
					e.char.Level = 120
					checkGate(true)
					if code, _ := w.script2StartBlock(e, d, false); code == "" {
						t.Error("shell alone allowed a non-warping reply")
					}
					e.char.Level = 135
				case "s2-e1fb0e978102":
					e.clearEventNow(83)
					e.setEventDone(83)
					e.setEventNow(174)
					checkGate(true)
					if code, _ := w.script2StartBlock(e, d, false); code == "" {
						t.Error("wrong destination 60045 allowed")
					}
					e.clearEvent(83)
					e.setEventNow(83)
					e.clearEventNow(174)
				}
				checkGate(false)
				gold = e.char.Gold
				task, why := w.startAssistTask(e, proto.AssistTaskControl{ID: id})
				if task == nil {
					t.Errorf("start refused: %+v", why)
					return
				}
				drive(e, task)
				if task.state != "paused" || !strings.Contains(task.detail, g.name) || e.floor != g.floor || (activities.Point{e.x, e.y}) != g.from || e.window != nil || e.char.Gold != gold {
					t.Errorf("before handoff: %d %d,%d %s %s", e.floor, e.x, e.y, task.state, task.detail)
					return
				}
				cursor = task.training.step
				cp := w.assistTaskCheckpoint(e, task)
				if cp == nil || cp.Assist == nil || cp.Assist.RouteHash == "" || cp.Assist.TrainingStep != cursor {
					t.Error("manual handoff checkpoint missing")
					return
				}
				w.resumePlayerAssistTask(e, task, "继续")
				if !checkPaused(e, task) {
					return
				}
				account = e.char.AccountID
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("failed to reach manual gate")
			}
			relogin := func(client *fakeClient) *fakeClient {
				t.Helper()
				<-w.Leave(pid, client)
				w.Flush(5 * time.Second)
				row, err := w.db.GetCharacter(t.Context(), account, int64(pid))
				if err != nil {
					t.Fatal(err)
				}
				again := &fakeClient{}
				w.Enter(row, again)
				offer := waitAssistCheckpointOffer(t, w, again)
				if offer == nil || offer.State != "checkpoint" || offer.ID != id {
					t.Fatalf("missing gate checkpoint after login: %+v", offer)
				}
				return again
			}
			visitGate := func(replies []int) {
				e := w.players[pid]
				e.noenemy = 1 << 30
				cp := e.assistOffer
				if e.assistTask != nil || cp == nil || cp.Assist == nil || cp.Assist.TrainingStep != cursor || e.floor != g.floor || (activities.Point{e.x, e.y}) != g.from || e.char.Gold != gold || e.window != nil {
					t.Error("login changed the manual gate or resumed without confirmation")
					return
				}
				w.resumeAssistCheckpoint(e)
				task := e.assistTask
				if task == nil || !task.training.strictOrder || task.training.step != cursor {
					t.Error("checkpoint did not restore before crossing")
					return
				}
				if !checkPaused(e, task) {
					return
				}
				w.resumePlayerAssistTask(e, task, "继续")
				if !checkPaused(e, task) {
					return
				}
				var npc *entity
				for _, n := range w.floors[e.floor] {
					if n.npc != nil && n.name == g.name && chebyshev(e, n) == 1 {
						npc = n
						break
					}
				}
				if npc == nil {
					t.Error("no gate")
					return
				}
				for i, reply := range replies {
					w.face(e, npc)
					w.talkNPC(e, npc)
					win := e.window
					if win == nil || win.npc != npc.id || win.buttons&(BtnNo|BtnYes) != BtnNo|BtnYes || win.cost > 0 {
						t.Errorf("expected free gate prompt for reply %d: %+v", reply, win)
						return
					}
					if reply == 0 { // Disconnect with the native prompt still open.
						return
					}
					w.npcWindowReply(e.id, npc.id, win.seq, reply, "")
					if reply == BtnNo {
						if !checkPaused(e, task) {
							return
						}
						w.resumePlayerAssistTask(e, task, "继续")
						if !checkPaused(e, task) || i == len(replies)-1 {
							return
						}
					}
				}
				if e.floor != g.to || (activities.Point{e.x, e.y}) != g.landing {
					t.Errorf("native gate: %d %d,%d window=%+v", e.floor, e.x, e.y, e.window)
					return
				}
			}
			// Leave first without answering, then after declining. Both
			// logins must restore the same checkpoint without an open window.
			for _, replies := range [][]int{{0}, {BtnNo}, {BtnNo, BtnYes}} {
				client = relogin(client)
				w.Do(func() { visitGate(replies) })
				if t.Failed() || w.Panics() != 0 {
					t.Fatalf("manual gate visit failed (replies=%v)", replies)
				}
			}
			if id == sigWalk {
				client = relogin(client)
				w.Do(func() {
					e := w.players[pid]
					w.resumeAssistCheckpoint(e)
					task := e.assistTask
					if task == nil {
						t.Error("missing gate task")
						return
					}
					drive(e, task)
					if task.reason != sigWaiting {
						t.Error("expected flag prompt")
						return
					}
					w.placeOnFloor(e, 60041, 6, 30, 0)
				})
				if t.Failed() {
					t.FailNow()
				}
				client = relogin(client)
				w.Do(func() {
					e := w.players[pid]
					if e.x != 6 || e.y != 30 || e.assistOffer == nil || e.assistOffer.Assist.TrainingStep != cursor {
						t.Error("lost gate cursor after walking away")
						return
					}
					w.resumeAssistCheckpoint(e)
					task := e.assistTask
					if task == nil {
						t.Error("missing task away from landing")
						return
					}
					drive(e, task)
					if task.state != "paused" || task.training.step != cursor || !strings.Contains(task.detail, "3,29") {
						t.Errorf("walked past flag stop: %+v", task.result())
						return
					}
					w.placeOnFloor(e, 60041, 3, 29, 0)
				})
				if t.Failed() {
					t.FailNow()
				}
			}
			relogin(client)
			w.Do(func() {
				e := w.players[pid]
				e.noenemy = 1 << 30
				d := w.importedAssistRoutes[id]
				cp := e.assistOffer
				if e.assistTask != nil || cp == nil || cp.Assist == nil || cp.Assist.TrainingStep != cursor ||
					e.floor != g.to || (activities.Point{e.x, e.y}) != g.landing || e.char.Gold != gold || e.window != nil {
					t.Error("login changed the landing or resumed without confirmation")
					return
				}
				w.resumeAssistCheckpoint(e)
				task := e.assistTask
				if task == nil || !task.training.strictOrder || task.training.step != cursor {
					t.Error("checkpoint did not restore at landing")
					return
				}

				drive(e, task)
				if id == sigWalk {
					if task.state != "paused" || task.training.step != cursor+1 || e.floor != 60041 || !strings.Contains(task.detail, "黑色的旗") {
						t.Errorf("missing flag stop: %+v", task.result())
						return
					}
					e.noenemy = 0
					e.char.HP, e.char.MP = w.maxHPMP(e)
					w.controlSigHunt(e, task, true)
					if task.reason != sigHunting {
						t.Errorf("hunt rejected: %+v", task.result())
						return
					}
					if cp := w.assistTaskCheckpoint(e, task); cp == nil || cp.Assist == nil || cp.Assist.TrainingStep != cursor || cp.Step != cursor+1 {
						t.Error("hunt checkpoint lost the landing")
						return
					}
					w.controlSigHunt(e, task, false)
					if task.reason != sigWaiting {
						t.Error("stop did not retain flag prompt")
						return
					}
					w.controlSigHunt(e, task, true)
					w.giveDrops(e, []int{sigFlag}, nil)
					w.tickPlayerAssistTasks()
					if task.reason != assistReasonUser || task.state != "paused" || task.training.step != cursor+1 {
						t.Errorf("hunt not stopped: %+v", task.result())
						return
					}
					e.noenemy = 1 << 30
					w.resumePlayerAssistTask(e, task, "继续")
					drive(e, task)
				}
				if task.state != "done" || e.floor != d.floor || !d.anchor.reached(e.x, e.y) || e.char.Gold != gold {
					t.Errorf("after handoff: %d %d,%d %s %s", e.floor, e.x, e.y, task.state, task.detail)
					return
				}
				t.Logf("arrived %d %d,%d", e.floor, e.x, e.y)
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}

func TestSigTrialLaterCatalog(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		path = "../activities/imports/script2-pilot.json"
	}
	w, client, pid, _, _ := gapPlayer(t, "sig-catalog")
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		d := w.importedAssistRoutes[sigWalk]
		if d.program == nil || len(d.program.Segments) != 3 || d.program.Contract == nil {
			t.Error("missing Sig composite")
			return
		}
		e := w.players[pid]
		e.setEventNow(71)
		e.setEventDone(81)
		e.setEventNow(82)
		e.setEventDone(83)
		e.setEventNow(174)
		w.giveDrops(e, []int{19714, 19701, 2414}, nil)
		w.placeOnFloor(e, 60040, 17, 16, 0)
	})
	for stage := range 4 {
		w.AssistCatalogRequest(pid, 77)
		w.Do(func() {})
		seen := map[string]bool{}
		for _, m := range client.take() {
			catalog, ok := m.(*proto.AssistCatalog)
			if !ok || catalog.CheckSeq != 77 {
				continue
			}
			for _, entry := range catalog.Scripts {
				if entry.ID != sigWalk && entry.ID != "s2-e1fb0e978102-2" && entry.ID != sigMaze && entry.ID != sigReturn {
					continue
				}
				seen[entry.ID] = true
				if entry.Contract != "" || len(entry.FillItems)+len(entry.Needs)+len(entry.Consumes)+len(entry.Produces) != 0 || entry.FillGold != 0 {
					t.Errorf("stale contract: %+v", entry)
				}
				if entry.Progress == "" || entry.Reason == "" || entry.StartAnyway || len(entry.Gaps)+len(entry.Maps)+len(entry.Steps)+len(entry.Chain)+len(entry.Missing) != 0 || !strings.Contains(entry.Purpose, "60045") || !strings.Contains(entry.Purpose, "收走") || strings.Contains(entry.Purpose, "继续") || strings.Contains(entry.Purpose, "已备好") || (stage == 2 && (strings.Contains(entry.Purpose, "啦啦") || !strings.Contains(entry.Purpose, "没有奖励"))) || (stage == 3 && (!strings.Contains(entry.Purpose, "啦啦") || !strings.Contains(entry.Purpose, "19719"))) {
					t.Errorf("stage %d obsolete gate or unsafe hint: %+v", stage, entry)
				}
			}
		}
		if !seen[sigWalk] || !seen["s2-e1fb0e978102-2"] {
			t.Fatal("missing Sig catalog row")
		}
		w.Do(func() {
			e := w.players[pid]
			e.setEventDone(82)
			if stage == 2 {
				w.takeItems(e, []itemNeed{{ID: 19701, N: 1}}, false)
			}
			if stage == 1 {
				w.takeItems(e, []itemNeed{{ID: 19714, N: 1}}, false)
				w.giveDrops(e, []int{19715}, nil)
			}
		})
	}
}

func TestScript2DragonCaveStairScope(t *testing.T) {
	w, _, id, _, now := gapPlayer(t, "stair-scope")
	w.Do(func() {
		e := w.players[id]
		g := *w.game
		g.Warps = maps.Clone(g.Warps)
		g.Warps[151] = maps.Clone(g.Warps[151])
		w.game = &g
		for _, row := range []struct {
			y               int
			target, landing activities.Point
		}{
			{28, activities.Point{24, 18}, activities.Point{23, 19}},
			{24, activities.Point{15, 25}, activities.Point{17, 24}},
		} {
			pos := [2]int{30, row.y}
			warp, ok := w.game.WarpAt(151, pos[0], pos[1])
			if !ok {
				t.Error("missing native stair")
				return
			}
			steps := []activities.NativeRouteStep{
				{Floor: 151, At: activities.Point{31, row.y}, Action: activities.RouteWalk},
				{Floor: 151, At: row.target, Action: activities.RouteWalk},
			}
			program := &activities.Script{ID: "s2-36b04297da5e"}
			d := residentTrainingDestination{program: program, script: &activities.NativeRoute{Steps: steps}}
			for _, mode := range []string{"wrong program", "nearby target", "wrong approach", "wrong map", "conditional", "moved landing", "native"} {
				task := &playerAssistTask{state: "running", training: &playerAssistTraining{strictOrder: true, destination: d, step: 1}}
				e.assistTask = task
				w.placeOnFloor(e, 151, 31, row.y, 0)
				*now = now.Add(time.Second)
				e.stepTokens = StepBurst
				e.noenemy = 1 << 30
				next := steps[1]
				check := warp
				switch mode {
				case "wrong program":
					program.ID += "-other"
				case "nearby target":
					next.At[1]++
				case "wrong approach":
					steps[0].At[0]++
				case "wrong map":
					next.Floor++
				case "conditional":
					check.Free = "conditional"
				case "moved landing":
					check.ToX++
				}
				w.game.Warps[151][pos] = check
				handled := w.stepDragonCaveStairs(e, task, next)
				w.game.Warps[151][pos] = warp
				program.ID = "s2-36b04297da5e"
				steps[0].At[0] = 31
				if task.training.step != 1 || e.floor != 151 {
					t.Errorf("%s consumed original walk", mode)
				}
				at := activities.Point{e.x, e.y}
				switch mode {
				case "native":
					if !handled || task.state != "running" || at != row.landing {
						t.Errorf("y=%d native stair: %s %v", row.y, task.state, at)
					}
				case "conditional", "moved landing":
					if !handled || task.state != "paused" || task.reason != assistReasonPath || at != steps[0].At {
						t.Errorf("%s should pause before stairs", mode)
					}
				default:
					if handled || task.state != "running" || at != steps[0].At {
						t.Errorf("%s matched unrelated route", mode)
					}
				}
			}
		}
	})
}
