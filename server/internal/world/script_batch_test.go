package world

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// A route pass certifies movement to the compiled destination, not a quest,
// capture, battle outcome or a decision by the autonomous scheduler.
type batchObservation struct {
	ID, Category                         string
	Prepared                             bool
	Panel, Trial                         bool
	Compile, Human, Resident             string
	Start, Target, HumanEnd, ResidentEnd [3]int
	Reason                               string
	PC, Resumes                          int
	HumanCost, ResidentCost              bool
	Both                                 bool
}

func batchPosition(e *entity) [3]int { return [3]int{e.floor, e.x, e.y} }

// TestScriptBatch runs the standalone imports in fresh SQLite worlds. It is
// opt-in: the input and per-ID output must stay outside the source tree.
func TestScriptBatch(t *testing.T) {
	// Translation checks need both registries, without playing each quest.
	registerOnly := os.Getenv("STONEAGE_BATCH_REGISTER_ONLY") == "1"
	library := os.Getenv("STONEAGE_BATCH_LIBRARY")
	if library == "" {
		t.Skip("set STONEAGE_BATCH_LIBRARY and STONEAGE_BATCH_RESULTS")
	}
	programs, err := activities.LoadScripts(library)
	if err != nil || len(programs) == 0 {
		t.Fatalf("load: %v, programs=%d", err, len(programs))
	}
	out, err := os.OpenFile(os.Getenv("STONEAGE_BATCH_RESULTS"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := out.Close(); err != nil {
			t.Error(err)
		}
	})
	encoder := json.NewEncoder(out)
	index := map[string]*activities.Script{}
	for _, p := range programs {
		index[p.ID] = p
	}
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	game, err := data.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA"); pack != "" {
		if err := game.ApplyFishingArea(pack); err != nil {
			t.Fatal(err)
		}
	}
	w, _, _ := setupWithGame(t, game)
	observations := map[string]*batchObservation{}
	w.Do(func() {
		contractTestResident(t, w, 2000, 61, 57)
		if _, err := w.LoadAIResidentScripts(library); err != nil {
			t.Error(err)
			return
		}
		for _, p := range programs {
			row := &batchObservation{ID: p.ID, Category: p.Category, Human: "not registered", Resident: "not attempted"}
			observations[p.ID] = row
			dest, visible := w.importedAssistRoutes[p.ID]
			row.Panel = visible
			if visible && dest.script != nil {
				to := dest.script.Destination
				row.Target = [3]int{to.Floor, to.At[0], to.At[1]}
			} else if _, err := w.compileScript2Route(p, index); err != nil {
				row.Compile = err.Error()
			}
		}
		for _, list := range w.aiActors.scriptStarts {
			for _, entry := range list {
				if row := observations[entry.program.ID]; row != nil && entry.trial {
					row.Trial = true
				}
			}
		}
	})
	if len(observations) != len(programs) {
		t.Fatal("incomplete inventory")
	}
	for _, p := range programs {
		if p.Category == activities.SegmentCategory {
			continue
		}
		row := observations[p.ID]
		t.Run(p.ID, func(t *testing.T) {
			if registerOnly {
				row.Human, row.Resident = "not attempted", "not attempted"
			} else {
				checkBatchProgram(t, game, p, library, row)
			}
			if err := encoder.Encode(row); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func checkBatchProgram(t *testing.T, game *data.Game, p *activities.Script, path string, row *batchObservation) {
	w, db, g := setupWithGame(t, game)
	// Optional second cohort: only seed explicit level and quest flags on
	// synthetic characters. The normal starts and gate checks still run.
	row.Prepared = os.Getenv("STONEAGE_BATCH_QUALIFIED") == "1"
	prepare := func(e *entity) {
		prepareSharedAssistResident(w, e)
		if row.Prepared {
			req := p.Requirements()
			e.char.Level = max(e.char.Level, req.CharLevel)
			for _, event := range req.Events {
				e.setEventDone(event)
			}
			e.char.HP, e.char.MP = w.maxHPMP(e)
		}
	}
	floor, x, y := p.Floor, p.Anchor[0], p.Anchor[1]
	if at := p.Requirements().At; at != nil {
		floor, x, y = at.Floor, at.Anchor[0], at.Anchor[1]
	}
	f := g.Floors[floor]
	if f == nil || !f.In(x, y) {
		row.Human = "no start"
		row.Resident = "no start"
		return
	}
	var ok bool
	w.Do(func() {
		for r := 0; r <= 2; r++ {
			for dy := -r; dy <= r; dy++ {
				for dx := -r; dx <= r; dx++ {
					if f.In(x+dx, y+dy) && g.Tiles.Walkable(f, x+dx, y+dy) && !npcStandsAt(w, floor, x+dx, y+dy) {
						x, y, ok = x+dx, y+dy, true
						return
					}
				}
			}
		}
	})
	if !ok {
		row.Human = "no start"
		row.Resident = "no start"
		return
	}
	row.Start = [3]int{floor, x, y}
	c := newChar(t, db, "batch", floor, x, y)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	var initialGold int
	var initialItems map[int]int
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		if _, visible := w.importedAssistRoutes[p.ID]; visible != row.Panel {
			t.Error("registration changed in isolated world")
			return
		}
		prepare(w.players[id])
		initialGold, initialItems = w.players[id].char.Gold, residentScriptItemCounts(w.players[id])
		if batchPosition(w.players[id]) != row.Start {
			t.Error("unexpected player spawn")
		}
	})
	if row.Panel {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: p.ID, Action: "start"})
	}
	w.Do(func() {
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		player := w.players[id]
		if task := player.assistTask; task != nil {

			for range 4000 {
				if player.assistTask != task || task.state != "running" {
					break
				}
				now = now.Add(500 * time.Millisecond)
				player.stepTokens = StepBurst
				w.tickPlayerAssistTasks()
			}
			row.Human = task.state
			if task.state != "done" || player.assistTask != nil {
				row.Human = fmt.Sprintf("%s: %s", task.state, task.detail)
			}

		} else if row.Panel {
			row.Human = "refused"
			// A real world tick can finish a short route between control and inspection.
			for _, m := range client.take() {
				if status, ok := m.(*proto.AssistTaskStatus); ok && status.ID == p.ID {
					if status.State == "done" {
						row.Human = "done"
					} else {
						row.Human = "refused: " + status.Detail
					}
				}
			}
		}
		row.HumanCost = player.char.Gold != initialGold || !maps.Equal(initialItems, residentScriptItemCounts(player))
		row.HumanEnd = batchPosition(player)
		w.leave(player)
		e := contractTestResident(t, w, floor, x, y)
		prepare(e)
		if batchPosition(e) != row.Start {
			t.Error("unexpected resident spawn")
		}
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.adaptiveTraining = true
		gold, items := e.char.Gold, residentScriptItemCounts(e)
		r := e.aiActor.resident
		// Script completion may be followed by an unrelated milestone (such as leveling).
		var seq int64
		if events := e.aiActor.history; len(events) > 0 {
			seq = int64(events[len(events)-1].Seq)
		}
		reply := w.assignResidentScript(e, p.ID)
		if r.script == nil {
			row.Resident = "refused: " + reply
			return
		}
		row.Resident = "step limit"
		for range 4000 {
			now = now.Add(200 * time.Millisecond)
			e.stepTokens = StepBurst
			row.PC = r.script.pc
			w.stepResidentScript(e)
			if r.script == nil {
				if r.scriptCheckpoint != nil && row.Resumes < 3 && w.resumeResidentScript(e) {
					row.Resumes++
					continue
				}
				row.Resident = "interrupted"
				for _, event := range e.aiActor.history {
					if int64(event.Seq) <= seq {
						continue
					}
					if event.Kind == "脚本暂停" {
						row.Resident = event.Kind
						row.Reason = event.Text
					}
					if event.Kind == "脚本结束" && w.aiActors.activeScriptTrials == 0 {
						row.Resident = "done"
						row.Reason = ""
					}
				}
				break
			}
		}
		row.ResidentEnd = batchPosition(e)
		row.ResidentCost = e.char.Gold != gold || !maps.Equal(items, residentScriptItemCounts(e))
		row.Both = row.Panel && row.Trial && row.Human == "done" && row.Resident == "done" && row.Target[0] > 0 && row.Start != row.Target && row.HumanEnd == row.Target && row.ResidentEnd == row.Target && !row.HumanCost && !row.ResidentCost
	})
	if w.Panics() != 0 {
		t.Fatal("isolated world panic")
	}
}
