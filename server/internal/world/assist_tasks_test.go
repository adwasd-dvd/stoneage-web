package world

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestPlayerActivityConfirmsNativeRouteFeatherBeforeUse(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "assist-route-feather", 1000, 40, 40)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	var itemID, startFloor int
	var firstErr string
	w.Do(func() {
		e := w.players[id]
		startFloor = e.floor
		for id, def := range game.Items {
			if playerFeatherFits(e, def, 2000) {
				itemID = id
				w.addItem(e.inv, w.newItem(def))
				break
			}
		}
		if itemID == 0 {
			firstErr = "no native feather to Samugil in game data"
			return
		}
		e.assistTask = &playerAssistTask{plan: activities.Plan{ID: "hero-shell", Title: "不可思议的贝壳"}}
		step := activities.Step{Task: "前往萨姆吉尔", Target: activities.Route{Floor: e.floor, To: 2000, Action: "feather"}}
		w.stepPlayerNativeActivity(e, e.assistTask, step)
		if e.assistTask.state != "paused" || w.exBagEntries(e, itemID) != 1 {
			firstErr = fmt.Sprintf("unconfirmed route feather state=%q detail=%q floor=%d itemEntries=%d", e.assistTask.state, e.assistTask.detail, e.floor, w.exBagEntries(e, itemID))
		}
	})
	if firstErr != "" {
		t.Fatal(firstErr)
	}
	checkPausedWithoutUse := func() {
		t.Helper()
		if !slices.ContainsFunc(client.take(), func(message proto.Message) bool {
			status, ok := message.(*proto.AssistTaskStatus)
			return ok && status.State == "paused" && status.Ticket == "前往"+w.assistFloorName(2000)+"的精灵羽毛（消耗 1 张）"
		}) {
			t.Error("the pause must advertise the specific native feather")
		}
		exChar(w, id, func(e *entity) {
			if e.floor != startFloor || w.exBagEntries(e, itemID) != 1 {
				t.Error("the unconfirmed departure used the feather")
			}
		})
	}
	checkPausedWithoutUse()
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	exChar(w, id, func(e *entity) {
		step := activities.Step{Task: "前往萨姆吉尔", Target: activities.Route{Floor: e.floor, To: 2000, Action: "feather"}}
		w.stepPlayerNativeActivity(e, e.assistTask, step)
	})
	checkPausedWithoutUse()
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume", ConfirmTicket: true})
	var secondErr string
	w.Do(func() {
		e := w.players[id]
		step := activities.Step{Task: "前往萨姆吉尔", Target: activities.Route{Floor: e.floor, To: 2000, Action: "feather"}}
		w.stepPlayerNativeActivity(e, e.assistTask, step)
		if e.floor != 2000 || w.exBagEntries(e, itemID) != 0 {
			secondErr = fmt.Sprintf("confirmed route feather did not follow the native warp: floor=%d remaining=%d", e.floor, w.exBagEntries(e, itemID))
		}
	})
	if secondErr != "" {
		t.Fatal(secondErr)
	}
	client.take()
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "pause"})
	status, ok := find[*proto.AssistTaskStatus](client.take())
	if !ok || status.State != "paused" || status.Ticket != "" {
		t.Errorf("an ordinary pause must clear the completed feather request: %+v", status)
	}
}

func TestPlayerHeroStoneRequiresExplicitMaterialConfirmation(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "assist-hero-material-consent", 5532, 30, 14)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	client.take()

	w.AssistCatalog(id)
	catalog, ok := find[*proto.AssistCatalog](client.take())
	if !ok {
		t.Fatal("missing the native assist catalog")
	}
	entry := slices.IndexFunc(catalog.Scripts, func(script proto.AssistScript) bool { return script.ID == "quest:hero-water-stone" })
	if entry < 0 {
		t.Fatal("missing Hero Water Stone script")
	}
	script := catalog.Scripts[entry]
	item := game.Items[2474]
	if !script.Native || !slices.Contains(script.MaterialIDs, 2474) || item == nil ||
		!slices.Contains(script.Materials, item.Name) {
		t.Fatalf("catalog must show the exact native material and its name: %+v", script)
	}

	w.AssistTaskControl(id, proto.AssistTaskControl{ID: "quest:hero-water-stone", Action: "start", ConfirmPet: true})
	status, ok := find[*proto.AssistTaskStatus](client.take())
	if !ok || status.State != "stopped" || !strings.Contains(status.Detail, "材料") {
		t.Fatalf("the server must reject starting without material consent: %+v, ok=%v", status, ok)
	}

	w.AssistTaskControl(id, proto.AssistTaskControl{ID: "quest:hero-water-stone", Action: "start", ConfirmPet: true, ConfirmItems: []int{2471, 2474, 2474}})
	status, ok = find[*proto.AssistTaskStatus](client.take())
	if !ok || status.State != "stopped" || !strings.Contains(status.Detail, "材料") {
		t.Fatalf("duplicate IDs must not satisfy exact material consent: %+v, ok=%v", status, ok)
	}

	w.AssistTaskControl(id, proto.AssistTaskControl{ID: "quest:hero-water-stone", Action: "start", ConfirmPet: true, ConfirmItems: []int{2471, 2474}})
	status, ok = find[*proto.AssistTaskStatus](client.take())
	if !ok || status.State != "running" {
		t.Fatalf("the explicit matching consent should start the task: %+v, ok=%v", status, ok)
	}
}

func TestHeroIslandEntryTargetsOriginalFreeWarpMan(t *testing.T) {
	w, _, game := setup(t)
	var found bool
	var scriptRegistered bool
	var loadErr error
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 3, 0); err != nil {
			loadErr = err
			return
		}
		library := filepath.Join(t.TempDir(), "scripts.json")
		if err := os.WriteFile(library, []byte(`{"Version":1,"Programs":[]}`), 0o600); err != nil {
			loadErr = err
			return
		}
		if _, err := w.LoadAIResidentScripts(library); err != nil {
			loadErr = err
			return
		}
		program := w.aiActors.activityScripts["hero-island-entry"]
		scriptRegistered = program != nil
		npc := w.residentActivityNPC(activities.Route{
			Floor: 1000, At: activities.Point{71, 48}, To: 500, Action: "gate",
		})
		found = npc != nil && npc.npc.Function == "WarpMan" && npc.floor == 1000 && npc.x == 71 && npc.y == 48
		if !found || program == nil {
			return
		}
		resident := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1000, 70, 48)
		resident.char.Level, resident.char.HP = 80, -1
		w.addItem(resident.inv, w.newItem(game.Items[2414]))
		started := w.startResidentActivityScript(resident, program, "hero-island-entry")
		found = started && resident.floor == 500 && w.hasItem(resident, 2414)
	})
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	if !scriptRegistered {
		t.Fatal("the native Hero Island activity must be available to AI residents")
	}
	if !found {
		t.Fatal("the resident entry script must use the original free WarpMan at Samugil (71,48) and preserve the shell")
	}
}

func TestPlayerCompletesHeroShellAndHeroIslandEntry(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "assist-hero-shell-island", 2000, 54, 92)
	c.Level, c.Hometown = 80, 1
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Hometown, e.char.HP = 80, 1, -1
		w.Rules.EncounterRate = 0
		w.placeOnFloor(e, 2000, 54, 92, 0)
	})
	w.AssistCatalog(id)
	catalog, ok := find[*proto.AssistCatalog](client.take())
	if !ok || !slices.ContainsFunc(catalog.Scripts, func(script proto.AssistScript) bool {
		return script.ID == "quest:hero-shell" && script.Native && script.Reason == ""
	}) {
		t.Fatal("a qualified character with this birth-village branch must be offered the shell quest")
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: "quest:hero-shell", Action: "start"})
	var shellErr string
	w.Do(func() {
		e := w.players[id]
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 300 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.tickPlayerAssistTasks()
		}
		if !w.hasItem(e, 2414) || !e.eventNow(2) || e.assistTask != nil {
			shellPlan, _ := playerAssistPlan("quest:hero-shell")
			step, _ := w.playerActivityStep(e, shellPlan)
			npc := w.residentActivityNPC(step.Target)
			npcChoice := "missing"
			if npc != nil {
				_, _, _, _, selected := w.exSelect(e, npc, 0)
				npcChoice = fmt.Sprintf("selected=%v hometown=%d savepoints=%d level=%d done2=%v", selected, e.char.Hometown, e.char.SavePoints, e.char.Level, e.eventDone(2))
			}
			window := "<nil>"
			if e.window != nil {
				window = fmt.Sprintf("seq=%d event=%d buttons=%d text=%q", e.window.seq, e.window.questEvent, e.window.buttons, e.window.text)
			}
			shellErr = fmt.Sprintf("native shell quest did not complete: floor=%d event2=%v shell=%v task=%+v next=%+v window=%s npc=%s", e.floor, e.eventNow(2), w.hasItem(e, 2414), e.assistTask, step, window, npcChoice)
		}
	})
	if shellErr != "" {
		t.Fatal(shellErr)
	}
	var featherErr string
	w.Do(func() {
		e := w.players[id]
		for _, def := range game.Items {
			if playerFeatherFits(e, def, 1000) {
				w.addItem(e.inv, w.newItem(def))
				return
			}
		}
		featherErr = "no native feather to Samugil in game data"
	})
	if featherErr != "" {
		t.Fatal(featherErr)
	}
	w.AssistCatalog(id)
	catalog, ok = find[*proto.AssistCatalog](client.take())
	if !ok || !slices.ContainsFunc(catalog.Scripts, func(script proto.AssistScript) bool {
		return script.ID == "quest:hero-island-entry" && script.Native && script.Reason == "" && script.Ticket != ""
	}) {
		t.Fatal("the shell holder must be offered the entry with its route feather shown")
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: "quest:hero-island-entry", Action: "start", ConfirmTicket: true})
	var entryErr string
	w.Do(func() {
		e := w.players[id]
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 500 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.tickPlayerAssistTasks()
		}
		if e.floor != 500 || e.assistTask != nil || w.exBagEntries(e, 2414) != 1 {
			entryErr = fmt.Sprintf("native entrance did not complete with shell preserved: floor=%d task=%+v shell=%d", e.floor, e.assistTask, w.exBagEntries(e, 2414))
		}
	})
	if entryErr != "" {
		t.Fatal(entryErr)
	}
}

func TestPlayerAndResidentShareNativeGuardApproach(t *testing.T) {
	w, db, _ := setup(t)
	char := newChar(t, db, "assist-shared-guard", 100, 260, 204)
	w.Enter(char, &fakeClient{})
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		human := w.players[int(char.ID)]
		human.char.Level = 75
		human.setEventDone(4)
		human.setEventNow(41)
		profile := w.aiActors.profiles[aiCompanionProfiles]
		resident := w.placeAIActor(profile, 100, 260, 204)
		resident.char.Level = 75
		resident.setEventDone(4)
		resident.setEventNow(41)
		plan, ok := playerAssistPlan("quest:genou-cave")
		if !ok {
			t.Fatal("missing native Genou task")
		}
		for _, sample := range []struct {
			x, y   int
			action string
		}{{260, 204, "exchange"}, {343, 356, "battle"}} {
			w.placeOnFloor(human, 100, sample.x, sample.y, 0)
			w.placeOnFloor(resident, 100, sample.x, sample.y, 0)
			playerStep, playerOK := w.nativeActivityStep(human, plan)
			residentStep, residentOK := w.residentActivityStep(resident, plan)
			if !playerOK || !residentOK || playerStep.Blocked != "" ||
				playerStep.Target.Action != sample.action || !reflect.DeepEqual(playerStep, residentStep) {
				t.Fatalf("expected the same native %s step at (%d,%d): player=%+v resident=%+v",
					sample.action, sample.x, sample.y, playerStep, residentStep)
			}
		}
	})
}

func TestPlayerAssistRunsNativeAdultRite(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "assist-adult-rite", 100, 509, 592)
	c.Level = 40
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		w.Rules.EncounterRate = 0
		w.players[id].char.Level = 40
	})
	w.AssistCatalog(id)
	var offered bool
	for _, packet := range client.take() {
		if list, ok := packet.(*proto.AssistCatalog); ok {
			for _, row := range list.Scripts {
				if row.ID == "quest:adult-rite" {
					offered = row.Native && row.Reason == ""
				}
			}
		}
	}
	if !offered {
		t.Fatal("the native adult rite must be runnable from the player's approach")
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: "quest:adult-rite", Action: "start"})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "pause"})
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if e.assistTask == nil || e.assistTask.state != "paused" || e.x != 509 || e.y != 592 {
			t.Fatal("paused task moved")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	w.Do(func() {
		e := w.players[id]
		now := w.now()
		w.now = func() time.Time { return now }
		for range 2400 {
			if task := e.assistTask; task == nil || task.state != "running" {
				break
			}
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		if !e.eventDone(4) || w.exBagEntries(e, 2418) != 1 || w.exBagEntries(e, 2417) != 0 || e.assistTask != nil {
			var state, detail string
			if e.assistTask != nil {
				state, detail = e.assistTask.state, e.assistTask.detail
			}
			t.Errorf("adult rite did not complete: floor=%d (%d,%d) active=%v done=%v %s %s", e.floor, e.x, e.y, e.eventNow(4), e.eventDone(4), state, detail)
		}
	})
}

func TestPlayerAssistRunsNativeGoaya(t *testing.T) {
	w, db, game := setup(t)
	const floor, exitX, exitY = 4000, 101, 96
	startX, startY := -1, -1
	for _, offset := range MOVE {
		x, y := exitX+offset[0], exitY+offset[1]
		if _, warp := game.WarpAt(floor, x, y); !warp && game.Tiles.Walkable(game.Floors[floor], x, y) {
			startX, startY = x, y
			break
		}
	}
	if startX < 0 {
		t.Fatal("no walkable starting tile next to the Goaya village exit")
	}
	c := newChar(t, db, "assist-goaya", floor, startX, startY)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		w.Rules.EncounterRate = 0
		w.players[id].char.Level = 12
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: "quest:goaya", Action: "start", ConfirmItems: []int{2414}})
	w.Do(func() {
		e := w.players[id]
		now := w.now()
		w.now = func() time.Time { return now }
		for range 4000 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		if !e.eventDone(6) || e.pets.freeCount() > PetSlots-1 || e.assistTask != nil {
			var detail string
			if e.assistTask != nil {
				detail = e.assistTask.detail
			}
			t.Errorf("goaya did not complete: floor=%d (%d,%d) active=%v done=%v free pets=%d %s", e.floor, e.x, e.y, e.eventNow(6), e.eventDone(6), e.pets.freeCount(), detail)
		}
	})
}

func TestDarkCaveEntryShared(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "dark-cave-entry", 300, 157, 209)
	c.Level = 80
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 300, 157, 209, 0)
		w.Rules.EncounterRate = 0
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: "quest:dark-cave-entry", Action: "start"})
	w.Do(func() {
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		e := w.players[id]
		for range 500 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		if e.floor != 32001 || e.assistTask != nil {
			t.Errorf("player stopped at %d (%d,%d), task %+v", e.floor, e.x, e.y, e.assistTask)
		}
	})
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		library := filepath.Join(t.TempDir(), "scripts.json")
		if err := os.WriteFile(library, []byte(`{"Version":1,"Programs":[]}`), 0o600); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(library); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 300, 157, 209)
		e.char.Level, e.char.HP = 80, -1
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		w.addPet(e, w.petFromEnemy(game.Battle.Enemies[1373]))
		program := w.aiActors.activityScripts["dark-cave-entry"]
		if program == nil || !w.startResidentActivityScript(e, program, "dark-cave-entry") {
			t.Error("resident could not start the shared activity")
			return
		}
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 500 {
			if p.resident.script == nil {
				break
			}
			now = now.Add(time.Second)
			w.stepResidentScript(e)
		}
		if e.floor != 32001 || p.resident.script != nil {
			t.Errorf("resident stopped at %d (%d,%d), goal %q", e.floor, e.x, e.y, p.goal)
		}
	})
}

func TestPlayerAssistRunsNativeTitanDocumentAndRuuRecruitment(t *testing.T) {
	w, db, game := setup(t)
	// The separate shared-route replay covers the two same-floor valley warps.
	c := newChar(t, db, "assist-titan-documents", 500, 208, 309)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	var failure string
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 80
		e.setEventDone(63)
		plan, ok := playerAssistPlan("quest:hero-water-stone")
		if !ok {
			failure = "missing the shared native Titan activity"
			return
		}
		task := &playerAssistTask{plan: plan, state: "running"}
		e.assistTask = task
		runNext := func(want string) bool {
			step, available := w.nativeActivityStep(e, plan)
			if available && step.Task == want && step.Target.Action == "walk" && step.Target.To > 0 && step.Target.NPC == "" {
				// Complete the native map warp from the map route before resolving
				// the destination NPC, as a player would after walking to the tile.
				warp, exists := game.WarpAt(step.Target.Floor, step.Target.At[0], step.Target.At[1])
				if !exists || warp.ToFloor != step.Target.To {
					failure = fmt.Sprintf("missing native route warp %+v", step.Target)
					return false
				}
				w.placeOnFloor(e, warp.ToFloor, warp.ToX, warp.ToY, e.dir)
				step, available = w.nativeActivityStep(e, plan)
			}
			if available && step.Task == want && step.Target.Action == "gate" {
				guard := w.residentActivityNPC(step.Target)
				if guard == nil {
					failure = "missing the native Titan gate"
					return false
				}
				w.placeOnFloor(e, guard.floor, guard.x-1, guard.y, e.dir)
				w.answerPlayerAssistNPC(e, task, step, guard)
				if e.floor != 5532 || !w.hasItem(e, 18553) {
					failure = "the native Titan gate did not accept and preserve the dispatch pass"
					return false
				}
				step, available = w.nativeActivityStep(e, plan)
			}
			if !available || step.Task != want {
				failure = fmt.Sprintf("expected native step %q, got %+v, available=%v events=%q/%q documents=%d/%d pass=%d", want, step, available,
					e.char.NowEvents, e.char.EndEvents, w.exBagEntries(e, 18551), w.exBagEntries(e, 18552), w.exBagEntries(e, 18553))
				return false
			}
			npc := w.residentActivityNPC(step.Target)
			if npc == nil {
				for i := range game.NPCs[step.Target.Floor] {
					definition := &game.NPCs[step.Target.Floor][i]
					if !slices.Contains(definition.Args, "file:"+step.Target.NPC) {
						continue
					}
					npc = &entity{id: 2_000_000 + step.Target.Floor*100 + i, kind: "npc", name: definition.Name,
						sprite: definition.Sprite, floor: step.Target.Floor, x: step.Target.At[0], y: step.Target.At[1], dir: definition.Dir, npc: definition}
					w.addToFloor(npc)
					break
				}
			}
			if npc == nil {
				failure = "missing native NPC " + step.Target.NPC
				return false
			}
			w.placeOnFloor(e, npc.floor, npc.x+1, npc.y, e.dir)
			w.answerPlayerAssistNPC(e, task, step, npc)
			if task.state != "running" {
				failure = fmt.Sprintf("native NPC step %q paused: %s", want, task.detail)
				return false
			}
			return true
		}
		for _, title := range []string{
			"向玛丽娜丝接下寻找四颗圣石的委托",
			"向泰坦队员接回收遗失公文委托",
			"从萨姆吉尔队员处找回第一份公文",
			"从萨姆吉尔队员处找回第二份公文",
			"把两份公文交还泰坦队员领取部队通行证",
			"向泰坦队长报告并接下训练鲁乌的任务",
			"从小队长处领取鲁乌",
		} {
			if !runNext(title) {
				return
			}
		}
		if !e.eventDone(63) || !e.eventNow(64) || !e.eventDone(65) || !e.eventDone(66) || !e.eventNow(55) || w.exBagEntries(e, 18551) != 0 ||
			w.exBagEntries(e, 18552) != 0 || w.exBagEntries(e, 18553) != 1 ||
			!slices.ContainsFunc(e.pets.Pets[:], func(pet *Pet) bool { return pet != nil && pet.EnemyID == 1483 && pet.TempNo == 720 }) {
			failure = fmt.Sprintf("native document and Ruu steps did not apply original rewards: events=%s/%s, documents=%d/%d, pass=%d", e.char.NowEvents, e.char.EndEvents,
				w.exBagEntries(e, 18551), w.exBagEntries(e, 18552), w.exBagEntries(e, 18553))
			return
		}
		if next, ok := w.nativeActivityStep(e, plan); !ok || next.Task != "从矿坑柜台购买超特级采石权利书" || next.Target.To != 500 {
			failure = fmt.Sprintf("the shared activity did not continue to the mining rights shop: %+v, available=%v", next, ok)
			return
		}
	})
	if failure != "" {
		t.Fatal(failure)
	}
}

func TestPlayerAssistExchangesFiveMineOresForNativeCertificate(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "assist-mine-certificate", 10605, 41, 36)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	var failure string
	w.Do(func() {
		e := w.players[id]
		// The focused fixture does not ship the mine map binary, so place the
		// test character directly on the native mine floor.
		w.placeOnFloor(e, 10605, 41, 36, e.dir)
		e.char.Level = 80
		e.setEventNow(64)
		e.setEventNow(55)
		e.setEventDone(65)
		e.setEventDone(66)
		for range 5 {
			w.addItem(e.inv, w.newItem(game.Items[2471]))
		}
		ruu := w.petFromEnemy(game.Battle.Enemies[1483])
		ruu.Level = 1
		w.addPet(e, ruu)
		plan, ok := playerAssistPlan("quest:hero-water-stone")
		if !ok {
			failure = "missing shared native activity"
			return
		}
		step, available := w.nativeActivityStep(e, plan)
		if !available || step.Task != "在矿坑鉴定家处兑换采石鉴定书" || w.countItem(e, 2471) != 5 {
			failure = fmt.Sprintf("five physical ore units should select the native appraiser: %+v, available=%v, ore=%d", step, available, w.countItem(e, 2471))
			return
		}
		npc := w.residentActivityNPC(step.Target)
		if npc == nil {
			dataDir := os.Getenv("STONEAGE_TEST_DATA")
			if dataDir == "" {
				dataDir = "../../../gamedata"
			}
			definitions, err := data.LoadNPCs(filepath.Join(dataDir, "npc"))
			if err != nil {
				failure = "load native mine appraiser: " + err.Error()
				return
			}
			for index := range definitions {
				definition := &definitions[index]
				if definition.Floor != step.Target.Floor {
					continue
				}
				if !slices.Contains(definition.Args, "file:"+step.Target.NPC) {
					continue
				}
				npc = &entity{id: 2_000_000 + step.Target.Floor*100 + index, kind: "npc", name: definition.Name,
					sprite: definition.Sprite, floor: step.Target.Floor, x: step.Target.At[0], y: step.Target.At[1], dir: definition.Dir, npc: definition}
				w.addToFloor(npc)
				break
			}
			if npc == nil {
				failure = fmt.Sprintf("missing original mine appraiser NPC definition: %+v", step.Target)
				return
			}
		}
		task := &playerAssistTask{plan: plan, state: "running"}
		e.assistTask = task
		w.placeOnFloor(e, npc.floor, npc.x+1, npc.y, e.dir)
		w.answerPlayerAssistNPC(e, task, step, npc)
		if w.countItem(e, 2471) != 0 || w.countItem(e, 2474) != 1 || !e.eventNow(55) {
			failure = fmt.Sprintf("native exchange must consume five ores and award one certificate: ore=%d certificate=%d events=%s/%s", w.countItem(e, 2471), w.countItem(e, 2474), e.char.NowEvents, e.char.EndEvents)
			return
		}
		next, available := w.nativeActivityStep(e, plan)
		if !available || next.Task != "去萨姆吉尔美容师处提高鲁乌的忠诚" || next.Target.To != 10604 {
			failure = fmt.Sprintf("certificate pickup should resume with Ruu's missing care: %+v, available=%v", next, available)
			return
		}
		e.char.Charm = 100
		next, available = w.nativeActivityStep(e, plan)
		if !available || next.Task != "让鲁乌在萨姆吉尔村外出战练到 4 级" || next.Target.To != 10604 {
			failure = fmt.Sprintf("ready Ruu should resume shared training: %+v, available=%v", next, available)
		}
	})
	if failure != "" {
		t.Fatal(failure)
	}
}

func TestPlayerAssistRebirthGuide(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "guide-panel", fishingVillage, 101, 81)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	elder := enemyPet(t, w, petEnemy(t, w.game, 2).ID, 100, c.ID)
	for _, trans := range []int{0, 5} {
		w.Do(func() {
			e := w.players[id]
			e.char.Trans = trans
			e.char.Level = 79
			if trans == 5 {
				e.char.Level = 100
				e.char.SavePoints = 1
				for _, ev := range transNeedEvents {
					e.setEventDone(ev)
				}

				elder.Trans = 2
				w.addPet(e, elder)
				for i := range 15 {
					e.inv[data.EquipSlots+i] = w.newItem(w.game.Items[transShard])
				}
				if reason := w.rebirthRequirements(e, true); !strings.Contains(reason, "寻找失踪的孙女") {
					t.Error(reason)
				}
				for _, ev := range []int{63, 136, 175} {
					e.setEventDone(ev)
				}
				if reason := w.rebirthRequirements(e, true); !strings.Contains(reason, "雷尔下段") {
					t.Error(reason)
				}
			}
		})
		w.AssistCatalog(id)
		want := map[string]string{"quest:adult-rite": "15 格", caveCampaignID: "完成成人礼", darkChainID: "12 楼", residentRebirthScript.ID: "全部魔界之门碎片"}
		if trans == 5 {
			want[darkChainID] = "二转长老宠在宠物栏第 1 格"
		}
		for _, packet := range client.take() {
			if list, ok := packet.(*proto.AssistCatalog); ok {
				for _, row := range list.Scripts {
					if trans == 0 && row.ID == darkChainID && (!strings.Contains(row.Reason, "80") || !row.StartAnyway) {
						t.Error(row)
					}
					if trans == 5 && row.ID == darkChainID && (!strings.Contains(row.Reason, "雷尔下段") || !row.StartAnyway) {
						t.Error(row)
					}
					if trans == 5 && (row.ID == darkChainID || row.ID == residentRebirthScript.ID) && strings.Contains(row.Reason+row.Purpose+strings.Join(row.Steps, ""), "守护兽") {
						t.Error(row)
					}
					if match, ok := want[row.ID]; ok && strings.Contains(row.Purpose, match) {
						delete(want, row.ID)
					}
					if row.ID == darkChainID && strings.Contains(row.Purpose, "六转准备") != (trans == 5) {
						t.Error(row.Purpose)
					}
					if trans == 5 && (row.ID == darkChainID || row.ID == residentRebirthScript.ID) &&
						(!strings.Contains(row.Purpose, "待完成 雷尔下段") || strings.Contains(row.Purpose, "雷尔上段") || !strings.Contains(row.Purpose, "15/15") || !strings.Contains(row.Purpose, shardWarning)) {
						t.Error(row.Purpose)
					}
				}
			}
		}
		if len(want) > 0 {
			t.Fatal(want)
		}
	}
	w.Do(func() {
		e := w.players[id]
		e.setEventDone(176)
		e.char.Points = 1
		if reason := w.darkDepartureReason(e); !strings.Contains(reason, "属性点") {
			t.Error(reason)
		}
		e.char.Trans = 0
		e.char.Points = 0
		if reason := w.rebirthPauseReason(e, true); reason != "" {
			t.Error(reason)
		}
		e.inv[data.EquipSlots] = w.newItem(w.game.Items[13065])
		e.inv[data.ItemSlots-1] = w.newItem(w.game.Items[fishingFreight.cargo])
		if reason := w.darkDepartureReason(e); reason != freightFeatherAdvice {
			t.Error(reason)
		}

	})

}
