package world

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func loadStitchedPilot(t *testing.T, w *World) []*activities.Script {
	t.Helper()
	programs, err := activities.LoadScripts("../activities/imports/script2-pilot.json")
	if err != nil {
		t.Fatal(err)
	}
	programs = w.stitchAssistScripts(programs)
	w.assistPrograms = programs
	w.importedAssistRoutes = map[string]residentTrainingDestination{}
	w.loadScript2AssistRoutes(programs)
	return programs
}

// The shipped stitched scripts chain on the server's own maps: each part
// starts on the map where the one before ends, and the walk between them
// exists. Walk-only chains open to the panel; one with NPC dialogue does not.
func TestStitchedScriptsChainOnServerMaps(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "stitch-maps", 1000, 92, 99)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		programs := loadStitchedPilot(t, w)
		byID := map[string]*activities.Script{}
		for _, p := range programs {
			byID[p.ID] = p
		}
		specs, _ := activities.StitchSpecs()
		walker := w.players[int(c.ID)]
		for _, spec := range specs {
			s := byID[spec.ID]
			if s == nil || s.Category != activities.StitchedCategory || residentScriptTrialReady(s) {
				t.Errorf("%s: stitched script missing, or offered to residents' automatic choice", spec.ID)
				continue
			}
			for i := 1; i < len(s.Segments); i++ {
				end := byID[s.Segments[i-1]].Contract.Produces.At
				start := byID[s.Segments[i]].Requirements().At
				floor := walker.floor
				walker.floor = end.Floor
				path := w.findAIResidentPath(walker, end.Anchor[0], end.Anchor[1], aiWaypoint{x: start.Anchor[0], y: start.Anchor[1]}, 400, false)
				walker.floor = floor
				if end.Anchor != start.Anchor && len(path) == 0 {
					t.Errorf("%s: no walk on map %d from %v to the next part at %v", spec.ID, end.Floor, end.Anchor, start.Anchor)
				}
			}
		}
		for id, open := range map[string]bool{
			"stitch-danna-qinuyi-pet55":     true,
			"stitch-water-city-yanggesi":    true,
			"stitch-eden-water-dragon-cave": false,
		} {
			if _, ok := w.importedAssistRoutes[id]; ok != open {
				t.Errorf("%s: panel runnable %v, want %v", id, ok, open)
			}
		}
	})
}

// The panel shows a stitched script's contract and its chain: each part
// with its route and whether it is ready, supplied by an earlier part, or
// still missing something.
func TestAssistPanelShowsStitchedChainAndContract(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "stitch-panel", 5106, 16, 16)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() { loadStitchedPilot(t, w) })
	client.take()
	w.AssistCatalog(id)
	catalog, ok := find[*proto.AssistCatalog](client.take())
	if !ok {
		t.Fatal("no catalog")
	}
	entry := func(id string) proto.AssistScript {
		i := slices.IndexFunc(catalog.Scripts, func(s proto.AssistScript) bool { return s.ID == id })
		if i < 0 {
			t.Fatalf("%s missing from the catalog", id)
		}
		return catalog.Scripts[i]
	}
	pet := entry("stitch-danna-qinuyi-pet55")
	if pet.Category != activities.StitchedCategory || pet.Contract != "契约待确认" || !pet.Native {
		t.Errorf("stitched entry must be a runnable pending composite: %+v", pet)
	}
	if !slices.ContainsFunc(pet.Needs, func(s string) bool { return strings.HasPrefix(s, "起点：") }) ||
		!slices.ContainsFunc(pet.Produces, func(s string) bool { return strings.HasPrefix(s, "到达：") }) ||
		!slices.ContainsFunc(pet.Consumes, func(s string) bool { return strings.Contains(s, "分钟") }) {
		t.Errorf("contract sections missing: needs %v consumes %v produces %v", pet.Needs, pet.Consumes, pet.Produces)
	}
	if len(pet.Chain) != 2 || pet.Chain[0].State != chainReady || pet.Chain[1].State != chainSupplied ||
		!strings.Contains(pet.Chain[0].Route, "→") || pet.Chain[1].Title != "55级（福村--奇努伊）" {
		t.Errorf("unexpected chain: %+v", pet.Chain)
	}
	cave := entry("stitch-eden-water-dragon-cave")
	if !strings.Contains(cave.Reason, "居民可以运行") || len(cave.Chain) != 2 || len(cave.Needs) == 0 {
		t.Errorf("a resident-only stitched script must still show its chain and why: %+v", cave)
	}
}

// A part that needs what an earlier part produces is supplied by the chain;
// what nothing in the chain produces stays missing and is named.
func TestStitchedChainMarksSuppliedAndMissingParts(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "stitch-chain", 1000, 92, 99)
	w.Enter(c, &fakeClient{})
	pass := game.Items[2422]
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 20
		place := func(floor int) *activities.ContractPlace {
			return &activities.ContractPlace{Floor: floor, Anchor: activities.Point{1, 1}}
		}
		item := activities.ContractItem{ID: pass.ID, Name: pass.Name}
		first := &activities.Script{ID: "p1", Title: "取得通行证", Code: [][]string{{"end"}}, Contract: &activities.ScriptContract{
			Status: activities.ContractConfirmed, Requires: activities.ContractRequires{At: place(1000)},
			Produces: activities.ContractProduces{At: place(1000), Items: []activities.ContractItem{item}}}}
		second := &activities.Script{ID: "p2", Title: "过关", Code: [][]string{{"end"}}, Contract: &activities.ScriptContract{
			Status: activities.ContractConfirmed, Requires: activities.ContractRequires{At: place(1000), Items: []activities.ContractItem{item}},
			Produces: activities.ContractProduces{At: place(1200)}}}
		third := &activities.Script{ID: "p3", Title: "高级区", Code: [][]string{{"end"}}, Contract: &activities.ScriptContract{
			Status: activities.ContractConfirmed, Requires: activities.ContractRequires{At: place(1200), CharLevel: 60},
			Produces: activities.ContractProduces{At: place(1300), XP: true}}}
		parts := []*activities.Script{first, second, third}
		big, err := activities.Stitch(activities.StitchSpec{ID: "big", Title: "练到 60 级以后", Parts: []string{"p1", "p2", "p3"}},
			map[string]*activities.Script{"p1": first, "p2": second, "p3": third})
		if err != nil {
			t.Fatal(err)
		}
		w.assistPrograms = append(parts, big)
		var entry proto.AssistScript
		w.describeScriptContract(e, big, &entry)
		states := []string{}
		for _, s := range entry.Chain {
			states = append(states, s.State)
		}
		if !slices.Equal(states, []string{chainReady, chainSupplied, chainMissing}) {
			t.Fatalf("chain states %v: %+v", states, entry.Chain)
		}
		if !strings.Contains(entry.Chain[1].Detail, pass.Name) || !strings.Contains(entry.Chain[2].Detail, "60") {
			t.Errorf("chain details must name the supplied item and the missing level: %+v", entry.Chain)
		}
		if slices.ContainsFunc(entry.Needs, func(s string) bool { return strings.Contains(s, pass.Name) }) ||
			!slices.Contains(entry.Produces, "经验（按实测）") || len(entry.Missing) != 1 {
			t.Errorf("combined contract: needs %v produces %v missing %v", entry.Needs, entry.Produces, entry.Missing)
		}
	})
}

// A walk-only stitched script starts from the panel and runs through its
// parts in the shared executor: the first part's walk brings the player to
// the second part's start map.
func TestAssistPanelRunsStitchedScriptAcrossParts(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "stitch-run", 5106, 16, 16)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		loadStitchedPilot(t, w)
		w.players[id].noenemy = 1 << 30
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: "stitch-danna-qinuyi-pet55", Action: "start"})
	w.Do(func() {
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		player := w.players[id]
		if player.assistTask == nil {
			t.Fatalf("stitched script did not start: %+v", client.take())
		}
		seen := map[int]bool{player.floor: true}
		for range 3000 {
			if player.assistTask == nil || seen[6000] {
				break
			}
			now = now.Add(500 * time.Millisecond)
			player.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			seen[player.floor] = true
		}
		if !seen[5000] || !seen[6000] {
			var state assistTaskResult
			if player.assistTask != nil {
				state = player.assistTask.result()
			}
			t.Errorf("run did not pass through both parts: maps %v, now %d(%d,%d), task %+v", seen, player.floor, player.x, player.y, state)
		}
	})
}

// The chain counts items along the run, as CombineContracts does (#596):
// an earlier part must produce enough, what an earlier part consumes is no
// longer there, and an item numbered in one part and named in another is one
// count. Each case goes through the panel entry the catalog sends.
func TestStitchedChainCountsItemQuantities(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "stitch-ledger", 1000, 92, 99)
	w.Enter(c, &fakeClient{})
	pass := game.Items[2422]
	byID := func(n int) activities.ContractItem { return activities.ContractItem{ID: pass.ID, Count: n} }
	byName := func(n int) activities.ContractItem { return activities.ContractItem{Name: pass.Name, Count: n} }
	both := func(n int) activities.ContractItem {
		return activities.ContractItem{ID: pass.ID, Name: pass.Name, Count: n}
	}
	type part struct{ needs, consumes, produces []activities.ContractItem }
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 20
		chain := func(t *testing.T, parts ...part) proto.AssistScript {
			t.Helper()
			byKey := map[string]*activities.Script{}
			var ids []string
			for i, p := range parts {
				id := fmt.Sprintf("q%d", i+1)
				place := &activities.ContractPlace{Floor: 1000, Anchor: activities.Point{1, 1}}
				byKey[id] = &activities.Script{ID: id, Title: id, Code: [][]string{{"end"}}, Contract: &activities.ScriptContract{
					Status:   activities.ContractConfirmed,
					Requires: activities.ContractRequires{At: place, Items: p.needs},
					Consumes: activities.ContractConsumes{Items: p.consumes},
					Produces: activities.ContractProduces{At: place, Items: p.produces}}}
				ids = append(ids, id)
			}
			big, err := activities.Stitch(activities.StitchSpec{ID: "ledger", Title: "ledger", Parts: ids}, byKey)
			if err != nil {
				t.Fatal(err)
			}
			w.assistPrograms = []*activities.Script{big}
			for _, id := range ids {
				w.assistPrograms = append(w.assistPrograms, byKey[id])
			}
			var entry proto.AssistScript
			w.describeScriptContract(e, big, &entry)
			return entry
		}
		states := func(entry proto.AssistScript) []string {
			var out []string
			for _, s := range entry.Chain {
				out = append(out, s.State)
			}
			return out
		}
		t.Run("partial supply", func(t *testing.T) {
			entry := chain(t, part{produces: []activities.ContractItem{both(1)}}, part{needs: []activities.ContractItem{both(2)}})
			if got := states(entry); !slices.Equal(got, []string{chainReady, chainMissing}) ||
				!strings.Contains(entry.Chain[1].Detail, "有 1，需要 2，还差 1") {
				t.Errorf("states %v: %+v", got, entry.Chain)
			}
			if len(entry.Missing) != 1 {
				t.Errorf("combined contract must miss the same item: %v", entry.Missing)
			}
		})
		t.Run("produced then consumed", func(t *testing.T) {
			entry := chain(t, part{produces: []activities.ContractItem{both(1)}},
				part{needs: []activities.ContractItem{both(1)}, consumes: []activities.ContractItem{both(1)}},
				part{needs: []activities.ContractItem{both(1)}})
			if got := states(entry); !slices.Equal(got, []string{chainReady, chainSupplied, chainMissing}) ||
				!strings.Contains(entry.Chain[2].Detail, "有 0，需要 1，还差 1") {
				t.Errorf("states %v: %+v", got, entry.Chain)
			}
			if len(entry.Missing) != 1 {
				t.Errorf("combined contract must miss the same item: %v", entry.Missing)
			}
		})
		t.Run("numbered then named", func(t *testing.T) {
			entry := chain(t, part{produces: []activities.ContractItem{byID(1)}},
				part{needs: []activities.ContractItem{byName(1)}}, part{needs: []activities.ContractItem{both(1)}})
			if got := states(entry); !slices.Equal(got, []string{chainReady, chainSupplied, chainSupplied}) ||
				!strings.Contains(entry.Chain[1].Detail, pass.Name) {
				t.Errorf("states %v: %+v", got, entry.Chain)
			}
			if len(entry.Missing) != 0 {
				t.Errorf("combined contract must need nothing: %v", entry.Missing)
			}
		})
		t.Run("enough", func(t *testing.T) {
			entry := chain(t, part{produces: []activities.ContractItem{both(3)}},
				part{needs: []activities.ContractItem{byName(1)}, consumes: []activities.ContractItem{byName(1)}},
				part{needs: []activities.ContractItem{byID(2)}})
			if got := states(entry); !slices.Equal(got, []string{chainReady, chainSupplied, chainSupplied}) {
				t.Errorf("states %v: %+v", got, entry.Chain)
			}
			if len(entry.Missing) != 0 {
				t.Errorf("combined contract must need nothing: %v", entry.Missing)
			}
		})
	})
}
