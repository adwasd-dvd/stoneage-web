package world

import (
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/store"
)

func TestSOTDOutdoor(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, tc := range []struct {
		id                        string
		step, f, x, y, to, tx, ty int
		pause                     bool
	}{
		{sotDFirst, 1, 1000, 33, 57, 100, 726, 500, false},
		{sotDSecond, 2, 100, 726, 500, 100, 670, 246, true},
		{sotDThird, 3, 100, 670, 246, 100, 442, 127, false},
		{sotDFourth, 4, 1000, 92, 99, 1400, 72, 107, true},
		{sotDFifth, 5, 1400, 74, 104, 100, 289, 96, false},
		{sotDMine, 6, 1000, 92, 99, 10601, 29, 40, true},
		{sotDMine, 6, 1000, 92, 99, 10601, 29, 40, false},
		{sotDSeventh, 7, 1000, 92, 99, 100, 427, 543, true},
		{sotDEighth, 8, 100, 427, 543, 11002, 27, 43, false},
		{sotDNinth, 9, 11002, 27, 43, 10912, 35, 5, true},
		{sotDTenth, 10, 10912, 35, 5, 10006, 8, 87, false},
		{sotDMarina, 10, 2000, 65, 58, 10006, 8, 87, true},
		{sotDThieves, 11, 10007, 29, 37, 10703, 57, 26, false},
		{sotDCaveFinal, 12, 10703, 57, 26, 100, 74, 490, true},
		{sotDMarinaFinal, 12, 2000, 65, 58, 100, 74, 490, false},
		{sotDSaFinal, 12, 1000, 92, 99, 100, 74, 490, true},
		{sotDPrizeReturn, 13, 100, 74, 490, 2000, 87, 116, false},
	} {
		// SQLite treats # in a file URI as a fragment. Duplicate subtest names
		// would put #01 before the random suffix in t.TempDir().
		mode := "reload"
		if tc.pause {
			mode = "pause"
		}
		t.Run(tc.id+"-"+mode, func(t *testing.T) {
			g := testWorldGame(t)
			dir := t.TempDir()
			if strings.Contains(dir, "#") {
				t.Fatal("ambiguous SQLite path")
			}
			db, err := store.OpenSQLite(filepath.Join(dir, "outdoor.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			now := time.Now()
			makeWorld := func() *World {
				w := New(g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 0
				w.rnd = rand.New(rand.NewPCG(1489, 1))
				w.updateFeatureNPCs()
				return w
			}
			w := makeWorld()
			defer close(w.saves)
			defer w.Flush(8 * time.Second)
			e := arrivalHunter(t, w, arrivalTarget{floor: tc.f, x: tc.x, y: tc.y})
			if _, err := w.LoadAIResidentScripts(path); err != nil {
				t.Fatal(err)
			}
			e.char.Level = 90
			e.char.Str, e.char.Tgh, e.char.Dex, e.char.Vital = 600, 600, 600, 600
			e.char.HP, e.char.MP = w.maxHPMP(e)
			e.char.Gold = 50000
			e.setEventDone(4)
			stone := 2574 + tc.step
			items := []int{stone, 13041, 13042}
			if tc.f == 1000 {
				items = append(items, 13061)
			}
			if tc.f == 2000 {
				items = append(items, 13062)
			}
			for _, id := range items {
				w.addItem(e.inv, w.newItem(g.Items[id]))
			}
			w.itemsChanged(e)
			phase := "departure"
			tick := func() {
				now = now.Add(300 * time.Millisecond)
				e.stepTokens = StepBurst
				if e.fight != nil {
					n := e.fight.room.npc
					if n != nil && n == w.blockingBridgeGuard(100, 472, 297) {
						if (tc.step != 2 && tc.step != 4) || !sotBridgeWin(t, w, e, true) {
							t.Fatalf("unexpected bridge %d (%d,%d)", e.floor, e.x, e.y)
						}
					} else {
						name := "wild"
						if n != nil {
							name = n.name
						}
						t.Logf("encounter %s on %d (%d,%d) active=%s", name, e.floor, e.x, e.y, e.aiActor.resident.lastScript)
						floor := e.floor
						resolveSOTFight(w, e, true)
						if e.fight != nil || e.floor != floor || e.char.HP == 0 || e.aiActor.resident.defeats > 0 || countItem(e, stone) != 1 {
							t.Fatal("encounter interrupted route")
						}
					}
				}
				if task := e.assistTask; task != nil {
					w.advanceAssistTask(e, task)
				}
				w.stepAIResident(e)
				if tc.id == sotDMine && e.aiActor.resident.lastScript != "" && e.aiActor.resident.lastScript != tc.id {
					a, v := w.residentSOT(e)
					t.Fatalf("diverted phase=%s at %d (%d,%d) script=%s flags=%s/%s offer=%s value=%f mine=%t resumed=%+v", phase, e.floor, e.x, e.y, e.aiActor.resident.lastScript, e.char.EndEvents, e.char.NowEvents, a.ID, v, w.sotMineReady(e), w.aiActors.scriptResume)
				}
			}
			active := func() bool {
				r := e.aiActor.resident
				return r.script != nil && r.script.entryID == tc.id || r.sharedAssist != nil && r.sharedAssist.id == tc.id
			}
			if tc.id == sotDThieves {
				if w.residentSOTPosition(e, &scriptCheckpoint{Floor: 10007, X: 29, Y: 40}) || !w.residentSOTPosition(e, &scriptCheckpoint{Floor: 10007, X: 29, Y: 36}) {
					t.Fatal("guard must separate positions")
				}
				w.aiActors.activeScriptTrials = 6
				for i := 0; i < 105; i++ {
					tick()
				}
				if !sotVictoryLanding(e) || active() {
					t.Fatal("left victory landing while full")
				}
				w.aiActors.activeScriptTrials = 0
			}
			steps := 0
			for i := 0; i < 2000; i++ {
				tick()
				if active() && e.floor == 100 && (tc.id != sotDSecond || e.x < 640) {
					steps++
					if steps == 4 {
						break
					}
				}
			}
			if steps < 4 {
				t.Fatalf("no outdoor start %d (%d,%d) last=%s", e.floor, e.x, e.y, e.aiActor.resident.lastScript)
			}
			p := e.aiActor
			if tc.id == sotDMine {
				checkMineCursor(t, w, e)
			}
			if tc.pause {
				w.removeAIActor(p)
			} else {
				w.saveAIActor(e)
				if !w.Flush(8 * time.Second) {
					t.Fatal("shutdown")
				}
				w = makeWorld()
				defer close(w.saves)
				defer w.Flush(8 * time.Second)
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				w.EnableAIResidentExpeditions()
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Fatal(err)
				}
				p = w.aiActors.profiles[aiCompanionProfiles]
			}
			cp := p.resident.scriptCheckpoint
			if cp == nil || cp.Program != tc.id || cp.Floor != 100 {
				t.Fatalf("checkpoint absent after pause=%t", tc.pause)
			}
			phase = "resume"
			w.startAIResident(p)
			e = p.entity
			if e == nil {
				t.Fatal("spawn")
			}
			if tc.id == sotDMine && !tc.pause {
				checkMineRejections(t, w, e, cp)
			}
			if tc.id == sotDSeventh {
				w.aiActors.activeScriptTrials = 6
				for i := 0; i < 105; i++ {
					tick()
				}
				if e.x != cp.X || e.y != cp.Y || active() {
					t.Fatal("left suspended route")
				}
				w.aiActors.activeScriptTrials = 0
			}
			for i := 0; i < 100 && !active(); i++ {
				tick()
			}
			if !active() || w.aiActors.scriptResume.Resumed != 1 {
				t.Fatalf("no resume %d %d %d resumed=%d dropped=%d last=%s", e.floor, e.x, e.y, w.aiActors.scriptResume.Resumed, w.aiActors.scriptResume.Dropped, p.resident.lastScript)
			}
			for i := 0; i < 3000 && active(); i++ {
				tick()
			}
			if active() || e.floor != tc.to || max(abs(e.x-tc.tx), abs(e.y-tc.ty)) > 1 || countItem(e, stone) != 1 || e.char.Gold != 50000 {
				t.Fatalf("finish %d %d %d stone %d gold %d", e.floor, e.x, e.y, countItem(e, stone), e.char.Gold)
			}
			for _, id := range items {
				if countItem(e, id) != 1 {
					t.Errorf("lost %d", id)
				}
			}
		})
	}
}

func checkMineCursor(t *testing.T, w *World, e *entity) {
	t.Helper()
	cp := w.residentSOTGateCheckpoint(e)
	if cp == nil || cp.Assist == nil || cp.Assist.RouteHash == "" || cp.Step < 2 {
		t.Fatal("no native cursor")
	}
}

func checkMineRejections(t *testing.T, w *World, e *entity, cp *scriptCheckpoint) {
	t.Helper()
	r := e.aiActor.resident
	reject := func(label string, change func(*scriptCheckpoint)) {
		bad := *cp
		a := *cp.Assist
		bad.Assist = &a
		change(&bad)
		r.scriptCheckpoint = &bad
		if w.resumeResidentScript(e) || r.scriptCheckpoint != nil || r.sharedAssist != nil || e.assistTask != nil || e.floor != 100 || countItem(e, 2580) != 1 || countItem(e, 13061) != 1 || e.char.Gold != 50000 {
			t.Fatal(label)
		}
	}
	reject("wrong route", func(c *scriptCheckpoint) { c.Assist.RouteHash = "changed" })
	reject("wrong step", func(c *scriptCheckpoint) { c.Step++ })
	reject("position", func(c *scriptCheckpoint) { c.X += 12 })
	reject("expired", func(c *scriptCheckpoint) { c.SavedAt = w.now().Add(-3 * time.Hour) })
	e.setEventDone(17)
	reject("C branch", func(c *scriptCheckpoint) { c.EndEvents = e.char.EndEvents })
	e.clearEvent(17)
	n := w.sotMiner(e)
	if n == nil {
		t.Fatal("missing miner")
	}
	orig := n.npc
	changed := *orig
	changed.Arg = strings.Replace(changed.Arg, "MONEY:-1", "MONEY:123", 1)
	n.npc = &changed
	defer func() { n.npc = orig }()
	reject("miner price", func(c *scriptCheckpoint) {})
	r.scriptCheckpoint = cp
}
