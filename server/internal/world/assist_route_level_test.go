package world

import (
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
