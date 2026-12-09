package world

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

// script2ReplayResult is one program of an isolated pilot replay.
type script2ReplayResult struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Resident  string  `json:"resident"`
	Level     int     `json:"level"`
	Passed    bool    `json:"passed"`
	Outcome   string  `json:"outcome"`
	Line      int     `json:"line"`
	Step      string  `json:"step,omitempty"`
	Floor     int     `json:"floor"`
	At        [2]int  `json:"at"`
	Minutes   float64 `json:"minutes"`
	GoldDelta int     `json:"gold_delta"`
	Attempts  int     `json:"attempts"`
}

// TestScript2PilotReplay runs imported script-pack-2 programs through the
// shared resident script runner on a copy of a saved world. It is skipped
// unless STONEAGE_SCRIPT2_PILOT_DB names a database copy that may be written
// to, STONEAGE_SCRIPT2_PILOT_LIBRARY a native script library and
// STONEAGE_SCRIPT2_PILOT_OUT the result file (one JSON line per program).
// Wild encounters are switched off so the replay checks routes, warps and
// NPC windows; game time runs on a fake clock.
func TestScript2PilotReplay(t *testing.T) {
	dbPath, library, out := os.Getenv("STONEAGE_SCRIPT2_PILOT_DB"), os.Getenv("STONEAGE_SCRIPT2_PILOT_LIBRARY"), os.Getenv("STONEAGE_SCRIPT2_PILOT_OUT")
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if dbPath == "" || library == "" || out == "" || base == "" || pack == "" {
		t.Skip("set STONEAGE_SCRIPT2_PILOT_DB, _LIBRARY, _OUT and the game data")
	}
	game, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := game.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	defer func() { cancel(); <-done }()
	programs, err := activities.LoadScripts(library)
	if err != nil {
		t.Fatal(err)
	}
	var results []script2ReplayResult
	w.Do(func() {
		if err := w.LoadUnifiedAIActors(ctx, 1, 16); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(library); err != nil {
			t.Error(err)
			return
		}
		var residents []*aiActorProfile
		for _, p := range w.aiActors.profiles {
			if p.resident != nil && p.entity == nil && p.char.ID != 0 {
				residents = append(residents, p)
			}
		}
		if len(residents) == 0 {
			t.Error("the saved world has no resident to run the programs")
			return
		}
		// Strongest residents first: gates on the way often check level and quests.
		slices.SortStableFunc(residents, func(a, b *aiActorProfile) int { return b.char.Level - a.char.Level })
		now := w.now()
		w.now = func() time.Time { return now }
		w.RecordAIHistory = true
		attempt := func(p *aiActorProfile, script *activities.Script) script2ReplayResult {
			result := script2ReplayResult{ID: script.ID, Title: script.Title, Resident: p.char.Name, Level: p.char.Level}
			defer func() { now = now.Add(10 * time.Minute) }() // Let pacing and trial cool-downs lapse.
			e := w.placeAIActor(p, script.Floor, script.Anchor[0], script.Anchor[1])
			if e == nil {
				result.Outcome = "无法把居民放到入口"
				return result
			}
			defer w.removeAIActor(p)
			e.noenemy = math.MaxInt32
			p.resident.returning = false // The saved errand is not part of the program under test.
			hp, mp := w.maxHPMP(e)
			e.char.HP, e.char.MP = hp, mp
			start, gold := now, e.char.Gold
			w.startResidentScript(e, script)
			p.resident.script.expires = now.Add(3 * time.Hour)
			for steps := 0; steps < 60000 && p.resident.script != nil; steps++ {
				run := p.resident.script
				result.Line = run.script.Line(run.pc)
				if run.pc >= 0 && run.pc < len(run.script.Code) {
					result.Step = strings.Join(run.script.Code[run.pc], " ")
				}
				now = now.Add(250 * time.Millisecond)
				result.Floor, result.At = e.floor, [2]int{e.x, e.y}
				w.stepResidentScript(e)
			}
			if p.resident.script != nil {
				w.finishResidentScript(e, "重放超时", false)
			}
			for _, m := range p.history {
				if m.At >= start.Unix() && (m.Kind == "脚本结束" || m.Kind == "脚本暂停" || m.Kind == "脚本卡关") {
					result.Outcome = m.Kind + "：" + m.Text
					result.Passed = m.Kind == "脚本结束"
				}
			}
			if result.Passed {
				result.Floor, result.At, result.Step = e.floor, [2]int{e.x, e.y}, ""
			}
			result.Minutes = math.Round(now.Sub(start).Minutes()*10) / 10
			result.GoldDelta = e.char.Gold - gold
			return result
		}
		for _, program := range programs {
			script := w.aiActors.scripts[program.ID]
			var first script2ReplayResult
			for i, p := range residents[:min(3, len(residents))] {
				result := attempt(p, script)
				result.Attempts = i + 1
				if i == 0 {
					first = result
				}
				if result.Passed {
					first = result
					break
				}
				// Only a gate refusing this resident is worth another resident.
				if !strings.Contains(result.Outcome, "不满足") {
					break
				}
				first.Attempts = i + 1
			}
			results = append(results, first)
		}
	})
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	passed := 0
	for _, r := range results {
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
		if r.Passed {
			passed++
		}
	}
	t.Logf("%d of %d programs reached their end", passed, len(results))
}
