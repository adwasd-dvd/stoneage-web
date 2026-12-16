package world

import (
	"slices"
	"strings"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestPlayerRouteLevelAdvice(t *testing.T) {
	for _, native := range []bool{true, false} {
		w, client, id, p, _ := gapPlayer(t, "level-route")
		script, level := p.ID, 60
		w.Do(func() {
			e := w.players[id]
			if native {
				script, level = "abu-sixth-floor-training", 28
				w.Rules.EncounterRate = 1
				e.char.Level, e.char.HP = 20, -1
			} else {
				p.AutoMinLevel = level
				delete(w.importedAssistRoutes, p.ID)
				w.loadScript2AssistRoutes(w.assistPrograms)
			}
		})
		entry := gapEntry(t, w, client, id, script)
		if !entry.StartAnyway || len(entry.Gaps) != 1 || entry.Gaps[0].Fatal || entry.Gaps[0].Kind != "level_low" || entry.Gaps[0].Need != level {
			t.Fatalf("%s missing advisory: %+v", script, entry)
		}
		command := proto.AssistTaskControl{ID: script, Action: "start"}
		w.AssistTaskControl(id, command)
		w.Do(func() {
			if w.players[id].assistTask != nil {
				t.Error("missing confirmation")
			}
		})
		command.StartAnyway = true
		w.AssistTaskControl(id, command)
		w.Do(func() {
			w.tickPlayerAssistTasks()
			e := w.players[id]
			if e.assistTask == nil || e.assistTask.state != "running" {
				t.Errorf("%s did not continue after confirmation", script)
			}
			d, _ := w.playerTrainingDestination(script)
			if d.level != level || w.playerTrainingBlock(e, d) == "" {
				t.Error("confirmation changed shared route")
			}
		})
	}
}

func TestPlayerRouteLevelRechecksHardRequirements(t *testing.T) {
	w, client, id, p, _ := gapPlayer(t, "level-hard")
	w.Do(func() {
		p.AutoMinLevel = 60
		delete(w.importedAssistRoutes, p.ID)
		w.loadScript2AssistRoutes(w.assistPrograms)
	})
	for _, req := range []activities.ContractRequires{{CharLevel: 40}, {MaxLevel: 29}, {Items: []activities.ContractItem{villageFeather}}} {
		w.Do(func() { p.Contract.Requires = req })
		if gapEntry(t, w, client, id, p.ID).StartAnyway {
			t.Errorf("offered override for %+v", req)
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: p.ID, Action: "start", StartAnyway: true})
		w.Do(func() {
			if w.players[id].assistTask != nil {
				t.Errorf("bypassed %+v", req)
			}
		})
	}
}

func TestPlayerMaterialGateLevel(t *testing.T) {
	w, client, id, p, _ := gapPlayer(t, "material-gate")
	w.Do(func() {
		w.players[id].char.Level = 30
		p.Category = "素材"
		p.AutoMinLevel = 70
		p.Contract.Requires = activities.ContractRequires{At: p.Contract.Requires.At, CharLevel: 65, Events: []int{4}, Gates: []string{"守人：LV>64&ENDEV=4"}}
		delete(w.importedAssistRoutes, p.ID)
		w.loadScript2AssistRoutes(w.assistPrograms)
	})
	checkContract := func(entry proto.AssistScript) {
		t.Helper()
		if !slices.Contains(entry.Needs, "人物等级 ≥ 65") || slices.Contains(entry.Needs, "人物等级 ≥ 70") || strings.Contains(strings.Join(entry.Missing, " "), "需要 70") {
			t.Fatalf("incorrect contract: needs=%v missing=%v", entry.Needs, entry.Missing)
		}
	}
	check := func(want string) {
		t.Helper()
		entry := gapEntry(t, w, client, id, p.ID)
		checkContract(entry)
		for _, gap := range entry.Gaps {
			if gap.Kind == "level_low" && gap.Need != 65 {
				t.Fatalf("incorrect hard level gap: %+v", gap)
			}
		}
		if entry.Reason != want || entry.StartAnyway {
			t.Fatalf("reason=%q override=%v", entry.Reason, entry.StartAnyway)
		}
	}
	check("此路线要求人物达到 65 级，当前 30 级，还需完成成人礼")
	w.Do(func() { w.players[id].char.Level = 65 })
	check("此路线要求先完成成人礼")
	w.Do(func() { w.players[id].char.Level = 30; w.players[id].setEventDone(4) })
	check("此路线要求人物达到 65 级，当前 30 级")
	w.Do(func() { w.players[id].char.Level = 65 })
	entry := gapEntry(t, w, client, id, p.ID)
	checkContract(entry)
	if !entry.StartAnyway || len(entry.Gaps) != 1 || entry.Gaps[0].Need != 70 || entry.Gaps[0].Fatal || entry.Reason != "建议 70 级后使用" {
		t.Fatalf("lost level advice: %+v", entry)
	}
	w.Do(func() {
		from, to := p.Contract.Produces.At, p.Contract.Requires.At
		back := &activities.Script{ID: "s2-material-back", Title: "回程", Category: "交通", Floor: from.Floor, Anchor: from.Anchor,
			Entries:  []activities.ScriptEntry{{Floor: from.Floor, Anchor: from.Anchor}},
			Code:     [][]string{{"waitmap", itoa(from.Floor), "3"}, {"walkpos", itoa(from.Anchor[0]), itoa(from.Anchor[1])}, {"walkpos", itoa(to.Anchor[0]), itoa(to.Anchor[1])}, {"end"}},
			Contract: &activities.ScriptContract{Status: activities.ContractPending, Requires: activities.ContractRequires{At: from}, Produces: activities.ContractProduces{At: to}}}
		w.assistPrograms = append(w.assistPrograms, back)
	})
	for _, parts := range [][]string{{p.ID}, {p.ID, "s2-material-back"}} {
		plan := w.PreviewAssistScriptPlan(id, "", parts)
		if plan.Gap != "" || plan.Preview.Reason != "连做要求人物达到 70 级，当前 65 级" || !slices.Contains(plan.Preview.Needs, "人物等级 ≥ 70") {
			t.Fatalf("plan=%+v", plan)
		}
		w.Do(func() {
			task, result := w.startAssistScriptPlan(w.players[id], parts, true, nil, 0)
			if task != nil || result.Detail != plan.Preview.Reason {
				t.Errorf("unexpected plan start: %+v", result)
			}
		})
	}
	// The same contract without the native executor cannot accept an override.
	w.Do(func() { delete(w.importedAssistRoutes, p.ID) })
	raw := gapEntry(t, w, client, id, p.ID)
	if raw.Native || raw.StartAnyway || raw.Reason != "需要达到 70 级" || !slices.Contains(raw.Needs, "人物等级 ≥ 70") ||
		!strings.Contains(strings.Join(raw.Missing, " "), "需要 70") || len(raw.Gaps) != 1 || raw.Gaps[0].Need != 70 {
		t.Fatalf("inconsistent non-native contract: %+v", raw)
	}
}

func TestPlayerMaterialGateAtMinimum(t *testing.T) {
	w, client, id, p, _ := gapPlayer(t, "material-min")
	w.Do(func() {
		w.players[id].char.Level = 70
		p.Category = "素材"
		p.Contract.Requires = activities.ContractRequires{At: p.Contract.Requires.At, CharLevel: 70, Events: []int{4}, Gates: []string{"守人：LV>69&ENDEV=4"}}
		delete(w.importedAssistRoutes, p.ID)
		w.loadScript2AssistRoutes(w.assistPrograms)
	})
	entry := gapEntry(t, w, client, id, p.ID)
	if entry.Reason != "此路线要求先完成成人礼" || entry.StartAnyway {
		t.Fatalf("unexpected entry: %+v", entry)
	}
}
