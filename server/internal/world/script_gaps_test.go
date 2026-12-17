package world

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// gapPlayer is a fishing-village player with an empty bag and gold, and
// an imported walk-only program that requires the given items.
func gapPlayer(t *testing.T, name string, items ...activities.ContractItem) (*World, *fakeClient, int, *activities.Script, *time.Time) {
	t.Helper()
	w, db, game := setup(t)
	c := newChar(t, db, name, fishingVillage, 91, 90)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	now := new(time.Time)
	var program *activities.Script
	w.Do(func() {
		*now = w.now()
		w.now = func() time.Time { return *now }
		player := w.players[id]
		player.char.Level, player.char.Gold = 30, 100000
		player.inv = &inventory{}
		player.noenemy = 1 << 30
		f := game.Floors[player.floor]
		var to activities.Point
		for d := 2; d <= 8 && to == (activities.Point{}); d++ {
			for _, p := range []activities.Point{{player.x + d, player.y}, {player.x - d, player.y}, {player.x, player.y + d}, {player.x, player.y - d}} {
				if _, warp := game.WarpAt(player.floor, p[0], p[1]); !warp && game.Tiles.Walkable(f, p[0], p[1]) &&
					len(w.searchAIResidentPath(player, player.x, player.y, aiWaypoint{x: p[0], y: p[1]}, 20)) > 0 {
					to = p
					break
				}
			}
		}
		at := activities.Point{player.x, player.y}
		program = &activities.Script{ID: "s2-gap-test", Title: "缺项测试", Category: "交通", Floor: player.floor,
			Anchor: at, Entries: []activities.ScriptEntry{{Floor: player.floor, Anchor: at}},
			Code: [][]string{{"waitmap", itoa(player.floor), "3"}, {"walkpos", itoa(at[0]), itoa(at[1])},
				{"set", "自动逃跑", "1"}, {"walkpos", itoa(to[0]), itoa(to[1])}, {"end"}},
			Contract: &activities.ScriptContract{Status: activities.ContractPending, Requires: activities.ContractRequires{
				At: &activities.ContractPlace{Floor: player.floor, Anchor: at}, Items: items},
				Produces: activities.ContractProduces{At: &activities.ContractPlace{Floor: player.floor, Anchor: to}}}}
		w.importedAssistRoutes = map[string]residentTrainingDestination{}
		w.assistPrograms = []*activities.Script{program}
		w.loadScript2AssistRoutes(w.assistPrograms)
		if _, ok := w.importedAssistRoutes[program.ID]; !ok {
			t.Fatal("the test program must open to the panel")
		}
	})
	return w, client, id, program, now
}

func gapEntry(t *testing.T, w *World, client *fakeClient, id int, scriptID string) proto.AssistScript {
	t.Helper()
	client.take()
	w.AssistCatalog(id)
	catalog, ok := find[*proto.AssistCatalog](client.take())
	if !ok {
		t.Fatal("no catalog")
	}
	i := slices.IndexFunc(catalog.Scripts, func(s proto.AssistScript) bool { return s.ID == scriptID })
	if i < 0 {
		t.Fatalf("%s missing from the catalog", scriptID)
	}
	return catalog.Scripts[i]
}

var villageFeather = activities.ContractItem{Name: fmt.Sprintf("feather:%d", fishingVillage)}

// An item no ordinary shop sells: the panel lists it with how many are
// needed and held, says where it comes from, and offers no fill order.
func TestPanelListsGapsWithWhereToGetThem(t *testing.T) {
	w, client, id, program, _ := gapPlayer(t, "gap-list", villageFeather)
	unsold := 0
	w.Do(func() {
		e := w.players[id]
		for _, item := range []int{2422, 2609, 2704, 2517} {
			if def := w.game.Items[item]; def != nil && w.itemSourceHint(e, itemShortfall(activities.ContractItem{ID: item}, 0), 1<<30) ==
				"没有商店出售，只能从任务、捕捉或打怪掉落获得" {
				unsold = item
				break
			}
		}
		program.Contract.Requires.Items = append(program.Contract.Requires.Items, activities.ContractItem{ID: unsold, Count: 2})
	})
	if unsold == 0 {
		t.Skip("no unsold quest item in this data set")
	}
	entry := gapEntry(t, w, client, id, program.ID)
	if len(entry.Gaps) != 2 || entry.Reason == "" || len(entry.FillItems) != 0 || entry.FillGold != 0 {
		t.Fatalf("both gaps listed, no fill order while one cannot be bought: %+v", entry)
	}
	feather, quest := entry.Gaps[0], entry.Gaps[1]
	if feather.Kind != "item" || feather.Need != 1 || feather.Have != 0 || !feather.Buyable || feather.Fatal ||
		!strings.Contains(feather.Name, "精灵羽毛") || !strings.Contains(feather.Remedy, "单价") || !strings.Contains(feather.Remedy, "石币") {
		t.Errorf("the village feather names a shop, a map and a price: %+v", feather)
	}
	w.Do(func() {
		if quest.Name != w.game.Items[unsold].Name || quest.Need != 2 || quest.Have != 0 || quest.Buyable ||
			quest.Remedy != "没有商店出售，只能从任务、捕捉或打怪掉落获得" {
			t.Errorf("an unsold item says where it comes from: %+v", quest)
		}
	})
	if !entry.StartAnyway {
		t.Error("missing items are not fatal: the player may start anyway")
	}
	// Starting anyway is refused unless asked for, and allowed when asked.
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start"})
	if status, ok := find[*proto.AssistTaskStatus](client.take()); !ok || status.State != "stopped" {
		t.Fatalf("a plain start is refused while items are missing: %+v", status)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start", StartAnyway: true})
	w.Do(func() {
		if w.players[id].assistTask == nil {
			t.Error("start anyway must start a program whose gaps are not fatal")
		}
	})
}

// A level requirement is fatal: no start anyway, no fill order.
func TestPanelFatalGapCannotStartAnyway(t *testing.T) {
	w, client, id, program, _ := gapPlayer(t, "gap-fatal", villageFeather)
	w.Do(func() { program.Contract.Requires.CharLevel = 99 })
	entry := gapEntry(t, w, client, id, program.ID)
	if entry.StartAnyway || len(entry.FillItems) != 0 {
		t.Fatalf("a level gap blocks the start: %+v", entry)
	}
	i := slices.IndexFunc(entry.Gaps, func(g proto.AssistGap) bool { return g.Kind == string(shortfallLevelLow) })
	if i < 0 || !entry.Gaps[i].Fatal || entry.Gaps[i].Remedy == "" {
		t.Errorf("the level gap is fatal and says what to do: %+v", entry.Gaps)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start", StartAnyway: true})
	w.Do(func() {
		if w.players[id].assistTask != nil {
			t.Error("start anyway must not pass a fatal gap")
		}
	})
}

func TestPanelRejectsFillAfterGapCloses(t *testing.T) {
	w, client, id, program, _ := gapPlayer(t, "gap-stale", villageFeather)
	entry := gapEntry(t, w, client, id, program.ID)
	if len(entry.FillItems) != 1 || entry.FillGold <= 0 {
		t.Fatalf("expected a feather quote: %+v", entry)
	}
	// The player obtained the quoted feather before confirming the order.
	w.Do(func() {
		e := w.players[id]
		e.inv[data.EquipSlots] = w.newItem(w.game.Items[entry.FillItems[0]])
		if w.contractItemCount(e, villageFeather) != 1 {
			t.Error("the quoted item did not satisfy the contract")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "fill", FillItems: entry.FillItems, FillGold: entry.FillGold})
	status, ok := find[*proto.AssistTaskStatus](client.take())
	if !ok || status.State != "stopped" || !strings.Contains(status.Detail, "已经不缺") {
		t.Errorf("expected a closed gap notice: %+v", status)
	}
	w.Do(func() {
		e := w.players[id]
		if held := w.contractItemCount(e, villageFeather); held != 1 || e.char.Gold != 100000 || e.assistTask != nil {
			t.Errorf("stale confirmation: feathers=%d gold=%d task=%+v", held, e.char.Gold, e.assistTask)
		}
	})
}

func TestPanelRejectsFillAfterGapShrinks(t *testing.T) {
	pair := villageFeather
	pair.Count = 2
	w, client, id, program, _ := gapPlayer(t, "gap-partial", pair)
	entry := gapEntry(t, w, client, id, program.ID)
	if len(entry.FillItems) != 2 || entry.FillGold <= 0 {
		t.Fatalf("expected a two-feather quote: %+v", entry)
	}
	w.Do(func() {
		w.players[id].inv[data.EquipSlots] = w.newItem(w.game.Items[entry.FillItems[0]])
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "fill", FillItems: entry.FillItems, FillGold: entry.FillGold})
	status, ok := find[*proto.AssistTaskStatus](client.take())
	if !ok || status.State != "stopped" || !strings.Contains(status.Detail, "重新查看并确认") {
		t.Errorf("expected a new confirmation request: %+v", status)
	}
	w.Do(func() {
		e := w.players[id]
		if held := w.contractItemCount(e, villageFeather); held != 1 || e.char.Gold != 100000 || e.assistTask != nil {
			t.Errorf("stale confirmation: feathers=%d gold=%d task=%+v", held, e.char.Gold, e.assistTask)
		}
	})
	fresh := gapEntry(t, w, client, id, program.ID)
	if !slices.Equal(fresh.FillItems, entry.FillItems[1:]) || fresh.FillGold*2 != entry.FillGold {
		t.Errorf("expected a quote for the remaining feather: %+v", fresh)
	}
}

// Fill first, then start: the confirmed order runs through the resupply
// script, spends exactly the confirmed total, and then the program starts.
func TestPanelFillsGapsThenStarts(t *testing.T) {
	w, client, id, program, now := gapPlayer(t, "gap-fill", villageFeather)
	entry := gapEntry(t, w, client, id, program.ID)
	if len(entry.Gaps) != 1 || !entry.Gaps[0].Buyable || len(entry.FillItems) != 1 || entry.FillGold <= 0 || len(entry.FillOrder) != 1 {
		t.Fatalf("a buyable gap offers a fill order: %+v", entry)
	}
	// The panel confirms exact item IDs and an exact total, even if the
	// player offers more gold or substitutes a single different item.
	for _, bad := range []proto.AssistTaskControl{
		{ID: program.ID, Action: "fill"},
		{ID: program.ID, Action: "fill", FillItems: entry.FillItems, FillGold: entry.FillGold - 1},
		{ID: program.ID, Action: "fill", FillItems: entry.FillItems, FillGold: entry.FillGold + 1},
		{ID: program.ID, Action: "fill", FillItems: []int{entry.FillItems[0] + 1}, FillGold: entry.FillGold},
		{ID: program.ID, Action: "fill", FillItems: []int{entry.FillItems[0], entry.FillItems[0]}, FillGold: entry.FillGold},
	} {
		w.AssistTaskControl(id, bad)
		status, ok := find[*proto.AssistTaskStatus](client.take())
		w.Do(func() {
			e := w.players[id]
			held := w.contractItemCount(e, villageFeather)
			if !ok || status.State != "stopped" || !strings.Contains(status.Detail, "重新查看并确认") ||
				e.assistTask != nil || e.char.Gold != 100000 || held != 0 {
				t.Errorf("invalid fill %+v: status=%+v task=%+v gold=%d feathers=%d", bad, status, e.assistTask, e.char.Gold, held)
			}
		})
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "fill", FillItems: entry.FillItems, FillGold: entry.FillGold})
	w.Do(func() {
		e := w.players[id]
		task := e.assistTask
		if task == nil || task.care == nil || task.care.kind != careSupply || task.goldRemaining != entry.FillGold || task.after == nil {
			t.Fatalf("the fill order must run the resupply script within the confirmed gold: %+v", task)
		}
		for range 600 {
			if e.assistTask == nil || e.assistTask.care == nil {
				break
			}
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if spent := 100000 - e.char.Gold; spent != entry.FillGold {
			t.Errorf("spent %d, confirmed %d", spent, entry.FillGold)
		}
		if w.contractItemCount(e, villageFeather) != 1 {
			t.Error("the feather should be held after the fill")
		}
		if e.assistTask == nil || e.assistTask.training == nil || e.assistTask.training.destination.program != program {
			t.Fatalf("the program must start after the fill: %+v", e.assistTask)
		}
	})
}

// A running task short of an item pauses with the gap and its remedy, and
// the pause's fill order buys it and continues the same task.
func TestPausedTaskFillsGapAndContinues(t *testing.T) {
	w, client, id, program, now := gapPlayer(t, "gap-pause")
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start"})
	var original *playerAssistTask
	w.Do(func() {
		e := w.players[id]
		original = e.assistTask
		if original == nil {
			t.Error("program did not start")
			return
		}
		client.take()
		w.pausePlayerAssistForItem(e, villageFeather, "缺少回村羽毛")
	})
	status, ok := find[*proto.AssistTaskStatus](client.take())
	if !ok || status.State != "paused" || status.PauseKind != string(assistReasonMissingItem) || len(status.Gaps) != 1 ||
		!strings.HasPrefix(status.Detail, "缺少回村羽毛。") || !strings.Contains(status.Detail, "单价") ||
		len(status.FillItems) != 1 || status.FillGold <= 0 {
		t.Fatalf("the pause names the gap, the remedy and the fill order: %+v", status)
	}
	// Change only one part of the confirmation at a time.
	const otherFeather = 13061 // F1000, also 2000 gold
	if status.FillItems[0] != 13062 || status.FillGold != 2000 {
		t.Fatalf("expected a different destination at the same price: %+v", status)
	}
	for _, command := range []proto.AssistTaskControl{
		{Action: "fill", FillItems: status.FillItems, FillGold: status.FillGold + 1},
		{Action: "fill", FillItems: []int{otherFeather}, FillGold: status.FillGold},
	} {
		w.AssistTaskControl(id, command)
		w.Do(func() {
			e := w.players[id]
			if e.assistTask != original || original.state != "paused" || original.gap == nil ||
				e.char.Gold != 100000 || w.hasItem(e, otherFeather) || w.contractItemCount(e, villageFeather) != 0 {
				t.Errorf("invalid confirmation changed task or assets: %v for %d", command.FillItems, command.FillGold)
			}
		})
		again, ok := find[*proto.AssistTaskStatus](client.take())
		if !ok || again.State != "paused" || !strings.Contains(again.Detail, "已变化") ||
			!slices.Equal(again.FillItems, status.FillItems) || again.FillGold != status.FillGold {
			t.Fatalf("expected rejection with original quote: %+v", again)
		}
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "fill", FillItems: status.FillItems, FillGold: status.FillGold})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask == original || e.assistTask == nil || e.assistTask.care == nil {
			t.Errorf("the fill order runs while the task waits: %+v", e.assistTask)
			return
		}
		for range 600 {
			if e.assistTask == original {
				break
			}
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if e.assistTask != original || original.state != "running" || original.gap != nil {
			t.Errorf("the original task continues after the fill: %+v", e.assistTask)
			return
		}
		if spent := 100000 - e.char.Gold; spent != status.FillGold || w.contractItemCount(e, villageFeather) != 1 {
			t.Errorf("spent %d of %d confirmed; feather held %d", spent, status.FillGold, w.contractItemCount(e, villageFeather))
		}
	})
}

func TestPausedTaskRechecksGapBeforeBuying(t *testing.T) {
	w, client, id, program, _ := gapPlayer(t, "gap-recheck")
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start"})
	pair := villageFeather
	pair.Count = 2
	var original *playerAssistTask
	w.Do(func() {
		e := w.players[id]
		original = e.assistTask
		client.take()
		w.pausePlayerAssistForItem(e, pair, "缺少回村羽毛")
	})
	quote, ok := find[*proto.AssistTaskStatus](client.take())
	if !ok || quote.State != "paused" || len(quote.FillItems) != 2 || quote.FillGold <= 0 {
		t.Fatalf("expected a paused two-feather quote: %+v", quote)
	}

	// Obtain one feather independently before confirming each successive quote.
	for held := 1; held <= 2; held++ {
		w.Do(func() {
			w.players[id].inv[data.EquipSlots+held-1] = w.newItem(w.game.Items[quote.FillItems[0]])
		})
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "fill", FillItems: quote.FillItems, FillGold: quote.FillGold})
		var sameTask bool
		var gold, feathers int
		w.Do(func() {
			e := w.players[id]
			sameTask = e.assistTask == original
			gold, feathers = e.char.Gold, w.contractItemCount(e, pair)
		})
		if !sameTask || gold != 100000 || feathers != held {
			t.Fatalf("stale quote with %d held: same task=%t gold=%d feathers=%d", held, sameTask, gold, feathers)
		}
		status, ok := find[*proto.AssistTaskStatus](client.take())
		if !ok {
			t.Fatalf("no updated status with %d held", held)
		}
		if held == 1 {
			if status.State != "paused" || !slices.Equal(status.FillItems, quote.FillItems[1:]) || status.FillGold*2 != quote.FillGold {
				t.Fatalf("expected a quote for just the remaining feather: %+v", status)
			}
			quote = status
		} else if status.State != "running" || len(status.Gaps) != 0 || len(status.FillItems) != 0 || status.FillGold != 0 {
			t.Fatalf("expected the original task to resume without a fill offer: %+v", status)
		}
	}
}

// Stopping the fill order hands back the paused task, still naming the gap.
func TestStoppedFillKeepsTaskPaused(t *testing.T) {
	w, client, id, program, _ := gapPlayer(t, "gap-stop")
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start"})
	var original *playerAssistTask
	w.Do(func() {
		e := w.players[id]
		original = e.assistTask
		client.take()
		w.pausePlayerAssistForItem(e, villageFeather, "缺少回村羽毛")
	})
	status, _ := find[*proto.AssistTaskStatus](client.take())
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "fill", FillItems: status.FillItems, FillGold: status.FillGold})
	w.Do(func() {
		if e := w.players[id]; e.assistTask == original || e.assistTask == nil {
			t.Fatal("the fill order should be running")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != original || original.state != "paused" || original.gap == nil ||
			!strings.Contains(original.detail, "补给未完成") || e.char.Gold != 100000 {
			t.Fatalf("a stopped fill keeps the task paused on its gap: task=%+v detail=%q", e.assistTask, original.detail)
		}
	})
}

// A resident short of an item keeps its plain pause; its own remedy path
// calls the same planner (itemRemedy) as the panel.
func TestResidentAndPanelShareTheItemPlanner(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.Gold = 40, 100000
		c := p.resident.circuit
		e := w.placeAIActor(p, c.homeFloor, c.home.x, c.home.y)
		e.inv = &inventory{}
		want := activities.ContractItem{Name: fmt.Sprintf("feather:%d", c.villageFloor)}
		program := &activities.Script{ID: "test-shared-planner", Title: "共享规划",
			Contract: &activities.ScriptContract{Status: activities.ContractPending,
				Requires: activities.ContractRequires{Items: []activities.ContractItem{want}}}}
		remedies, blocked := w.residentScriptPreparation(e, program)
		if blocked != nil || len(remedies) != 1 {
			t.Fatalf("resident preparation: %+v %+v", remedies, blocked)
		}
		shared, ok := w.itemRemedy(e, itemShortfall(want, 0), w.residentRemedySource(e))
		if !ok || shared.kind != remedies[0].kind || shared.npc != remedies[0].npc || shared.good != remedies[0].good || shared.count != remedies[0].count {
			t.Errorf("the resident remedy is the shared planner's: %+v vs %+v", remedies[0], shared)
		}
		// A resident's task keeps the plain pause, without a fill offer.
		e.assistTask = &playerAssistTask{state: "running"}
		w.pausePlayerAssistForItem(e, want, "缺少羽毛")
		if e.assistTask.state != "paused" || e.assistTask.gap != nil || e.assistTask.detail != "缺少羽毛" ||
			e.assistTask.reason != assistReasonAction {
			t.Errorf("resident pause changed: %+v", e.assistTask)
		}
		e.assistTask = nil
	})
}

func TestStepLackPausesWithGap(t *testing.T) {
	w, client, id, program, _ := gapPlayer(t, "gap-step")
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		client.take()
		w.stepPlayerNativeActivity(e, e.assistTask, activities.Step{Blocked: "请先准备前往渔村的精灵羽毛", Lack: &villageFeather})
		if task := e.assistTask; task.state != "paused" || task.gap == nil || task.reason != assistReasonMissingItem {
			t.Errorf("a step blocked on an item pauses on the gap: %+v", task)
		}
	})
}

// bagFullResident is a fishing-village resident with every bag slot holding
// one piece of the same sellable junk, at the level of a land route that
// needs free bag slots.
func bagFullResident(t *testing.T, w *World) (*aiActorProfile, *entity, *activities.NativeRoute, int) {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	w.RecordAIHistory = true
	var route *activities.NativeRoute
	for _, d := range residentTrainingDestinations {
		if s := d.script; s != nil && s.MinFreeBag > 0 && s.RequiredEvent == 0 && !residentRouteNeedsPet(s) &&
			(route == nil || s.Level < route.Level) {
			route = s
		}
	}
	if route == nil {
		t.Skip("no land route asks for free bag slots in this data set")
	}
	p := w.aiActors.profiles[aiCompanionProfiles]
	p.char.Level, p.char.Gold = max(route.Level, 20), 100000
	c := p.resident.circuit
	e := w.placeAIActor(p, c.homeFloor, c.home.x, c.home.y)
	e.inv = &inventory{}
	junk := 0
	for _, id := range append([]int{1568}, slices.Sorted(maps.Keys(w.game.Items))...) {
		if junk != 0 {
			break
		}
		if def := w.game.Items[id]; def == nil {
			continue
		}
		e.inv[data.EquipSlots] = w.newItem(w.game.Items[id])
		if w.bagJunk(e, data.EquipSlots, nil) == nil {
			continue
		}
		for _, floor := range []int{c.marketFloor, c.gearShopFloor, c.petShopFloor, c.accessoryShopFloor, c.villageFloor} {
			for _, n := range w.floors[floor] {
				if n.npc != nil && ordinaryAIShop(n) && len(w.bagJunkAt(e, n, nil)) > 0 {
					junk = id
				}
			}
		}
	}
	if junk == 0 {
		t.Skip("no junk a village shop buys")
	}
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		e.inv[slot] = w.newItem(w.game.Items[junk])
	}
	return p, e, route, junk
}

// #635: a full bag keeps every land route out. The wait ladder's bag
// remedy sells junk through the resupply script, and the route's bag
// requirement is met afterwards.
func TestResidentFullBagSellsJunkForLandRoute(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e, route, _ := bagFullResident(t, w)
		if w.freeBagSlots(e) != 0 {
			t.Fatal("the bag should be full")
		}
		need := w.residentRouteBagNeed(e)
		if need < route.MinFreeBag {
			t.Fatalf("the route's bag requirement should be the blocker: need=%d route=%d", need, route.MinFreeBag)
		}
		gold := e.char.Gold
		if !w.startResidentBagRemedy(e, need, "测试") || p.resident.sharedAssist == nil || p.resident.sharedAssist.care != careSupply {
			t.Fatal("the bag remedy must run the shared resupply script")
		}
		runResidentSupply(t, w, e)
		if free := w.freeBagSlots(e); free < need || free < route.MinFreeBag {
			t.Fatalf("free bag slots %d, route needs %d", free, route.MinFreeBag)
		}
		if e.char.Gold < gold {
			t.Error("selling junk must not spend gold")
		}
		if w.residentRouteBagNeed(e) != 0 {
			t.Error("bag space no longer blocks any route")
		}
		found := false
		for _, h := range p.history {
			found = found || h.Kind == "补给" && strings.Contains(h.Text, "腾出背包")
		}
		if !found {
			t.Error("the sale belongs in the resident's history")
		}
	})
}

// The wait ladder calls the bag remedy when bag space alone keeps the
// resident off the land routes.
func TestResidentWaitLadderTriesBagRemedy(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e, _, _ := bagFullResident(t, w)
		i := slices.IndexFunc(residentWaitRemedies, func(r residentWaitRemedyKind) bool { return r.name == "卖杂物腾出背包" })
		if i < 0 {
			t.Fatal("no bag remedy on the wait ladder")
		}
		c := &p.resident.waitCap
		*c = residentWaitCap{reason: "测试等待", since: w.now()}
		applied, acted := residentWaitRemedies[i].try(w, e, c, w.now())
		if !applied || !acted || p.resident.sharedAssist == nil {
			t.Fatalf("the bag remedy should start the sale: applied=%v acted=%v", applied, acted)
		}
	})
}

// A program that needs free bag slots is prepared by the same sale.
func TestResidentPreparesBagSpaceForProgram(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		_, e, _, _ := bagFullResident(t, w)
		program := &activities.Script{ID: "test-needs-bag", Title: "需要背包空位的程序",
			Contract: &activities.ScriptContract{Status: activities.ContractPending,
				Requires: activities.ContractRequires{FreeBag: 2}}}
		remedies, blocked := w.residentScriptPreparation(e, program)
		if blocked != nil || len(remedies) != 1 || remedies[0].kind != remedySell || remedies[0].count != 2 {
			t.Fatalf("a bag gap is prepared by selling junk: %+v %+v", remedies, blocked)
		}
	})
}

// A player short of bag space is told how many slots, where the junk sells
// and what it is; nothing is sold and no fill order is offered.
func TestPanelBagGapIsGuidanceOnly(t *testing.T) {
	w, client, id, program, _ := gapPlayer(t, "gap-bag")
	w.Do(func() {
		e := w.players[id]
		program.Contract.Requires.FreeBag = 2
		for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
			e.inv[slot] = &Item{ID: 1}
		}
	})
	entry := gapEntry(t, w, client, id, program.ID)
	i := slices.IndexFunc(entry.Gaps, func(g proto.AssistGap) bool { return g.Kind == string(shortfallBag) })
	if i < 0 {
		t.Fatalf("no bag gap: %+v", entry.Gaps)
	}
	gap := entry.Gaps[i]
	if gap.Name != "背包空位不足：需要 2 格，现有 0 格" || gap.Buyable || gap.Fatal || gap.Remedy == "" || len(entry.FillItems) != 0 {
		t.Errorf("bag gap: %+v fill=%v", gap, entry.FillItems)
	}
}

// bagSaleShop is the shop a bag remedy for one slot would sell at.
func bagSaleShop(t *testing.T, w *World, e *entity) *entity {
	t.Helper()
	remedy, ok := w.bagRemedy(e, w.freeBagSlots(e)+1, w.residentRemedySource(e), nil)
	if !ok {
		t.Fatal("no shop buys the junk")
	}
	return remedy.npc
}

// A goal item the shop would buy for less than the junk is kept: the plan
// leaves it out, and the sale sells only what was planned (#639 review).
func TestBagRemedyKeepsCheaperGoalItem(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		_, e, _, junk := bagFullResident(t, w)
		shop := bagSaleShop(t, w, e)
		junkPrice, _ := w.npcSellPrice(shop, w.game.Items[junk])
		goal := 0
		for _, id := range slices.Sorted(maps.Keys(w.game.Items)) {
			e.inv[data.EquipSlots] = w.newItem(w.game.Items[id])
			price, ok := w.npcSellPrice(shop, w.game.Items[id])
			if id != junk && ok && price >= 0 && price < junkPrice && w.bagJunk(e, data.EquipSlots, nil) != nil &&
				e.inv[data.EquipSlots].count() == 1 {
				goal = id
				break
			}
		}
		if goal == 0 {
			t.Skip("no item the shop buys for less than the junk")
		}
		program := &activities.Script{ID: "test-keeps-goal", Title: "保留目标道具的程序",
			Contract: &activities.ScriptContract{Status: activities.ContractPending,
				Requires: activities.ContractRequires{FreeBag: 1, Items: []activities.ContractItem{{ID: goal}}}}}
		remedies, blocked := w.residentScriptPreparation(e, program)
		if blocked != nil || len(remedies) != 1 || remedies[0].kind != remedySell {
			t.Fatalf("a bag gap is prepared by selling junk: %+v %+v", remedies, blocked)
		}
		if slices.ContainsFunc(remedies[0].sell, func(item *Item) bool { return item.ID == goal }) {
			t.Fatal("the plan must not sell the goal's item")
		}
		if !w.prepareResidentScript(e, program, remedies[0]) {
			t.Fatal("the sale should start")
		}
		runResidentSupply(t, w, e)
		if w.exBagEntries(e, goal) != 1 || w.freeBagSlots(e) < 1 {
			t.Errorf("goal item kept=%d free=%d", w.exBagEntries(e, goal), w.freeBagSlots(e))
		}
	})
}

// A sale that frees fewer slots than the line needs does not complete,
// and the program waiting on it does not go on (#639 review).
func TestBagSaleShortOfSlotsStopsTheProgram(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e, _, junk := bagFullResident(t, w)
		program := &activities.Script{ID: "test-short-bag", Title: "需要三格背包的程序",
			Contract: &activities.ScriptContract{Status: activities.ContractPending,
				Requires: activities.ContractRequires{FreeBag: 3}}}
		remedies, blocked := w.residentScriptPreparation(e, program)
		if blocked != nil || len(remedies) != 1 || len(remedies[0].sell) != 3 {
			t.Fatalf("three piles planned for sale: %+v %+v", remedies, blocked)
		}
		if !w.prepareResidentScript(e, program, remedies[0]) {
			t.Fatal("the sale should start")
		}
		// Two planned piles are replaced before the sale: same item, but not
		// the planned piles, so they are not sold.
		replaced := 0
		for slot := data.EquipSlots; slot < data.ItemSlots && replaced < 2; slot++ {
			if slices.Contains(remedies[0].sell, e.inv[slot]) {
				e.inv[slot] = w.newItem(w.game.Items[junk])
				replaced++
			}
		}
		start := w.now()
		runResidentSupply(t, w, e)
		if free := w.freeBagSlots(e); free != 1 {
			t.Errorf("only the one planned pile left is sold: free=%d", free)
		}
		r := p.resident
		stopped := false
		for _, h := range p.history {
			stopped = stopped || h.Kind == "脚本未完成" && strings.Contains(h.Text, "背包空位仍不足：需要 3 格，现有 1 格")
		}
		if !stopped {
			t.Error("a sale short of the slots must not complete")
		}
		if !r.nextScriptTrial.After(start) {
			t.Error("the program waits after the failed preparation")
		}
		if remedies, _ := w.residentScriptPreparation(e, program); len(remedies) == 0 {
			t.Error("the bag gap is still open, so the program cannot start")
		}
	})
}

func TestPanelPartialSpaceHints(t *testing.T) {
	w, client, id, program, _ := gapPlayer(t, "partial-space")
	w.Do(func() {
		e := w.players[id]
		req := &program.Contract.Requires
		req.FreeBag, req.FreePetSlots = 3, 2
		for i := data.EquipSlots; i < data.ItemSlots-1; i++ {
			e.inv[i] = &Item{ID: 2517}
		}
		for i := 0; i < len(e.pets.Pets)-1; i++ {
			e.pets.Pets[i] = &Pet{TempNo: 94}
		}
	})
	entry := gapEntry(t, w, client, id, program.ID)
	for _, tc := range []struct {
		kind scriptShortfallKind
		need int
		hint string
	}{
		{shortfallBag, 3, "再腾出 2 格背包"},
		{shortfallPetSlot, 2, "再腾出 1 个宠物空位"},
	} {
		i := slices.IndexFunc(entry.Gaps, func(g proto.AssistGap) bool { return g.Kind == string(tc.kind) })
		if i < 0 {
			t.Errorf("missing %s", tc.kind)
			continue
		}
		g := entry.Gaps[i]
		if g.Need != tc.need || g.Have != 1 || !strings.Contains(g.Remedy, tc.hint) || g.Buyable || g.Fatal {
			t.Errorf("wrong advice %+v", g)
		}
	}
	if !entry.StartAnyway || len(entry.FillItems) != 0 {
		t.Error("travel must remain optional without an automatic order")
	}
}

func TestDarkChainPartialSpaceHints(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "partial-guardian", 32012, 12, 12)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Trans = 4
		e.pets.Pets[0] = &Pet{TempNo: 693}
		for i := 1; i < len(e.pets.Pets)-1; i++ {
			e.pets.Pets[i] = &Pet{TempNo: 94}
		}
		for _, text := range []string{w.darkChainEntry(e).Purpose, guardianStop(e)} {
			if !strings.Contains(text, "水、火、风") || !strings.Contains(text, "再腾出 2 个宠物空位") {
				t.Error(text)
			}
		}
		e.pets.Pets[1], e.pets.Pets[2] = nil, nil
		for _, text := range []string{w.darkChainEntry(e).Purpose, guardianStop(e)} {
			if strings.Contains(text, "再腾出") || !strings.Contains(text, "水、火、风") {
				t.Error(text)
			}
		}
	})
}

// A single confirmation must cover both the village merchant and the clinic.
func TestVillageSplitCheckout(t *testing.T) {
	w, client, id, program, now := gapPlayer(t, "split-fill", activities.ContractItem{Name: "feather:1000"})
	var price int
	w.Do(func() {
		e := w.players[id]
		offer := w.energySupplyOffer(e, fishingCircuit.clinicFloor, 10000, 10, 0)
		if offer.shop == nil {
			t.Error("missing village clinic offer")
			return
		}
		price = 7500 + 2*offer.good.price
		req := &program.Contract.Requires
		req.Items = append(req.Items, activities.ContractItem{ID: offer.good.def.ID, Count: 2})
	})
	if t.Failed() {
		return
	}
	entry := gapEntry(t, w, client, id, program.ID)
	if entry.FillGold != price || len(entry.FillItems) != 3 || len(entry.FillOrder) != 2 {
		t.Fatalf("expected two offers: %v %v", entry.Gaps, entry.FillOrder)
	}
	cmd := proto.AssistTaskControl{ID: program.ID, Action: "fill", FillItems: entry.FillItems, FillGold: entry.FillGold}
	bad := cmd
	bad.FillItems = cmd.FillItems[:2]
	w.AssistTaskControl(id, bad)
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != nil || e.char.Gold != 100000 || len(w.contractShortfalls(e, program.Contract.Requires)) != 2 {
			t.Error("partial approval changed the order or inventory")
		}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, cmd)
	w.Do(func() {
		e := w.players[id]
		task := e.assistTask
		if task == nil || task.care == nil || task.care.supply == nil || task.after == nil || e.char.Gold != 100000 {
			t.Errorf("missing confirmed supply: %v", entry.FillOrder)
			return
		}
		lines := task.care.supply.lines
		if len(lines) != 2 || lines[0].shop == nil || lines[1].shop == nil || lines[0].shop.floor != fishingVillage || lines[1].shop.floor != fishingCircuit.clinicFloor {
			t.Errorf("expected distinct stores: %v", entry.FillOrder)
			return
		}
		for range 900 {
			if e.assistTask != task {
				break
			}
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if e.assistTask == nil || e.assistTask.state != "running" || e.assistTask.training == nil || e.assistTask.training.destination.program != program {
			t.Errorf("no handoff after %v at %d: %s %s", entry.FillOrder, e.floor, task.state, task.detail)
		}
		if e.floor != fishingVillage || (activities.Point{e.x, e.y}) == program.Anchor {
			t.Errorf("new route must take over on village re-entry, got %d (%d,%d)", e.floor, e.x, e.y)
		}
		route := e.assistTask
		if route != nil && route.training != nil {
			for range 200 {
				if e.assistTask != route || route.state != "running" {
					break
				}
				*now = now.Add(time.Second)
				e.stepTokens = StepBurst
				w.tickPlayerAssistTasks()
			}
			target := program.Contract.Produces.At
			if route.state != "done" || e.floor != target.Floor || (activities.Point{e.x, e.y}) != target.Anchor {
				t.Errorf("after checkout expected final destination %v, got %d (%d,%d) %s %s", target.Anchor, e.floor, e.x, e.y, route.state, route.detail)
			}
		}
		check := func(e *entity, spent int) {
			if spent != entry.FillGold {
				t.Errorf("paid %d, confirmed %d", spent, entry.FillGold)
			}
			for _, item := range program.Contract.Requires.Items {
				if got := w.contractItemCount(e, item); got != max(1, item.Count) {
					t.Errorf("%s item %v got %d", e.char.Name, item, got)
				}
			}
		}
		check(e, 100000-e.char.Gold)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.Gold = 30, 100000
		r := w.placeAIActor(p, fishingVillage, 91, 90)
		r.inv = &inventory{}
		remedies, gap := w.residentScriptPreparation(r, program)
		if gap != nil || len(remedies) != 2 || remedies[0].npc != lines[0].shop || remedies[1].npc != lines[1].shop || !w.prepareResidentScriptRemedies(r, program, remedies) {
			t.Errorf("resident order: %d gap %+v", len(remedies), gap)
			return
		}
		runResidentSupply(t, w, r)
		check(r, 100000-r.char.Gold)
	})
}

func TestPausedTaskRuriFill(t *testing.T) {
	for _, campaign := range []bool{false, true} {
		w, cl, id, _, now := gapPlayer(t, "ruri-refill")
		p, _ := playerAssistPlan(playerQuestPrefix + "ruri-cave")
		original := &playerAssistTask{plan: p, caveCampaign: campaign, state: "running"}
		w.Do(func() {
			e := w.players[id]
			e.char.Level = 100
			e.setEventDone(4)
			e.setEventDone(42)
			for i := data.EquipSlots + 1; i < data.ItemSlots; i++ {
				e.inv[i] = w.newItem(w.game.Items[1568])
			}
			e.assistTask = original
			cl.take()
			step, _ := w.playerActivityStep(e, p)
			if campaign {
				step = w.playerCaveCampaignStep(e, p)
			}
			w.stepPlayerNativeActivity(e, original, step)
		})
		status, ok := find[*proto.AssistTaskStatus](cl.take())
		if !ok || status.State != "paused" || len(status.Gaps) != 1 || len(status.FillItems) != 1 || status.FillGold <= 0 {
			t.Fatalf("pause %+v", status)
		}
		if !strings.Contains(status.Gaps[0].Remedy, "琉璃脚本为领取项链和日记需预留 2 格背包空位，当前 1 格") {
			t.Errorf("campaign=%t gaps %+v", campaign, status.Gaps)
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "fill", FillItems: status.FillItems, FillGold: status.FillGold})
		w.Do(func() {
			e := w.players[id]
			for range 600 {
				if e.assistTask == original {
					break
				}
				*now = now.Add(time.Second)
				e.stepTokens = StepBurst
				w.tickPlayerAssistTasks()
			}
			_, ticket := w.playerHeldFeather(e, p.StartFeather)
			if e.assistTask != original || original.state != "running" || original.gap != nil || original.plan.ID != p.ID || original.caveCampaign != campaign || e.char.Gold != 100000-status.FillGold || ticket == nil {
				t.Errorf("resume campaign=%t state=%s detail=%s gold=%d", campaign, original.state, original.detail, e.char.Gold)
			}
		})
	}
}
