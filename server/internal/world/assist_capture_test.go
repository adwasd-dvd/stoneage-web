package world

import (
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

type assistCaptureStart struct {
	id, name    string
	floor, x, y int
}

func TestPlayerAssistCaptureFromVillage(t *testing.T) {
	testPlayerAssistCaptureStarts(t, []assistCaptureStart{
		{"capture:191", "贝鲁卡", 3300, 43, 67},
		{"capture:192", "贝鲁伊卡", 3300, 43, 67},
		{"capture:193", "格鲁西斯", 5000, 28, 34},
		{"capture:92", "扬奇洛斯", 5100, 50, 38},
		{"capture:94", "邦奇诺", 5100, 50, 38},
	}, true)
}

func TestPlayerAssistCaptureInsideNativeMap(t *testing.T) {
	testPlayerAssistCaptureStarts(t, []assistCaptureStart{
		{"capture:1095", "罗多克雷", 817, 324, 28},
		{"capture:89", "培罗多", 7025, 143, 134},
		{"capture:80", "克雷多", 7025, 143, 134},
		{"capture:768", "戈登尔顿", 7025, 143, 134},
		{"capture:812", "斑尼迪克", 60054, 45, 26},
	}, false)
}

func TestPlayerAssistGoldCaptureFromFishingVillage(t *testing.T) {
	testPlayerAssistCaptureStarts(t, []assistCaptureStart{
		{"capture:812", "斑尼迪克", fishingVillage, 65, 58},
	}, false)
}

func TestPlayerAssistGoldCaptureTeamTicket(t *testing.T) {
	testPlayerAssistCaptureTicket(t, []assistCaptureStart{{"capture:812", "斑尼迪克", fishingVillage, 65, 58}}, false, 20593)
}

func testPlayerAssistCaptureStarts(t *testing.T, starts []assistCaptureStart, village bool) {
	t.Helper()
	testPlayerAssistCaptureTicket(t, starts, village, 20148)
}

func testPlayerAssistCaptureTicket(t *testing.T, starts []assistCaptureStart, village bool, goldFlightTicket int) {
	t.Helper()
	for _, tc := range starts {
		t.Run(tc.name, func(t *testing.T) {
			w, db, game := setup(t)
			fromFlight := tc.id == "capture:812" && tc.floor == fishingVillage
			if fromFlight {
				catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
				if catalog == "" {
					t.Skip("requires the reviewed ASSA import library")
				}
				w.Do(func() {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					if _, err := w.LoadAIResidentScripts(catalog); err != nil {
						t.Error(err)
					}
				})
				if t.Failed() {
					return
				}
			}
			startX, startY := tc.x, tc.y
			if village {
				startX = -1
				for _, offset := range MOVE {
					x, y := tc.x+offset[0], tc.y+offset[1]
					if _, warp := game.WarpAt(tc.floor, x, y); !warp && game.Tiles.Walkable(game.Floors[tc.floor], x, y) {
						startX, startY = x, y
						break
					}
				}
				if startX < 0 {
					t.Fatal("no walkable tile next to the village exit")
				}
			}
			c := newChar(t, db, "catalogue-capture", tc.floor, startX, startY)
			client := &fakeClient{}
			w.Enter(c, client)
			id := int(c.ID)
			if tc.floor == ticketFloor {
				// Reconnecting leaves the forest. Start each capture with a paid visit.
				n := findNPC(t, w, "WarpMan", "kraken88_04")
				w.Do(func() {
					e := w.players[id]
					if e.floor != ticketExit {
						t.Error("relogin inside ticket area")
					}
					w.placeOnFloor(e, n.floor, n.x+1, n.y, 2)
				})
				client.take()
				bagSlot(w, id, game.Items[20646])
				enterForest(t, w, id, client, n)
			}
			mercy := (*data.Skill)(nil)
			petSlot := -1
			var materials []int
			if !village {
				petSlot = givePet(t, w, id, petEnemy(t, game, 1), 100)
				for _, skill := range game.Battle.Skills {
					if skill.Func == "PETSKILL_ShowMercy" {
						mercy = skill
						break
					}
				}
				if mercy == nil {
					t.Fatal("missing the native skill for weakening a baby without defeating it")
				}
			}
			w.Do(func() {
				e := w.players[id]
				e.char.Level, e.char.Charm, e.char.HP = 120, 100, -1
				e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 350, 100, 200, 100
				// Forward only the native encounter at the verified waypoint.
				w.Rules.EncounterRate = 0.000001

				if !village {
					e.char.Dex = 250
					if fromFlight {
						for range 2 {
							w.addItem(e.inv, w.newItem(game.Items[goldFlightTicket]))
						}
					}
					e.pets.Battle = petSlot
					pet := w.petAt(e, petSlot)
					pet.Skills[0], pet.VariableAI = mercy.ID, 10000
					spot, _, ok := w.playerCaptureDestination(tc.id)
					outside := *e
					outside.floor = fishingClinic
					if !ok || w.playerCaptureBlock(&outside, spot) == "" {
						t.Error("a route inside a native map must require being on that map")
					}
					materials = captureNeeds[spot.temp]
					if len(materials) != 0 && !strings.Contains(w.playerCaptureBlock(e, spot), "缺少原生捕捉道具") {
						t.Error("capture with native material requirements must reject an empty bag")
					}
					for _, item := range materials {
						w.addItem(e.inv, w.newItem(game.Items[item]))
					}
				}
			})
			w.AssistCatalog(id)
			list, ok := find[*proto.AssistCatalog](client.take())
			if !ok {
				t.Fatal("the server did not send a script catalogue")
			}
			found := false
			var listed proto.AssistScript
			for _, entry := range list.Scripts {
				if entry.ID == tc.id {
					listed = entry
					found = entry.Title == "捕捉 Lv.1 "+tc.name && entry.Native && entry.Category == "抓宠" && entry.Reason == ""
				}
			}
			if !found {
				w.Do(func() {
					e := w.players[id]
					t.Logf("character floor %d (%d,%d), entry %+v", e.floor, e.x, e.y, listed)
				})
				t.Fatal("the native capture should be available at the verified departure")
			}
			if !sameIntSet(listed.MaterialIDs, materials) || len(listed.Materials) != len(materials) {
				t.Fatal("the script catalog did not disclose the required capture materials")
			}
			if len(materials) > 0 {
				w.AssistTaskControl(id, proto.AssistTaskControl{ID: tc.id, Action: "start"})
				w.Do(func() {
					e := w.players[id]
					if e.assistTask != nil {
						t.Error("the assistant started a consuming capture without confirmation")
					}
					for _, item := range materials {
						if w.countItem(e, item) != 1 {
							t.Error("the unconfirmed request affected the native capture item")
						}
					}
				})
			}
			var captureTask *playerAssistTask
			var originalPets [PetSlots]*Pet
			if fromFlight {
				ticket := game.Items[goldFlightTicket].Name
				if goldFlightTicket == 20593 {
					if listed.Ticket != "" || !strings.Contains(listed.Steps[0], "团体机票") {
						t.Fatal("team ticket must be confirmed at use")
					}
					ticket += "（团体票）"
				} else if listed.Ticket != ticket {
					t.Fatal("capture catalog did not disclose the airport ticket")
				}
				checkUnconfirmedFlight := func() {
					t.Helper()
					w.Do(func() {
						w.tickPlayerAssistTasks()
						e := w.players[id]
						if e.assistTask == nil || e.assistTask.state != "paused" || e.floor != fishingVillage ||
							w.countItem(e, goldFlightTicket) != 2 || w.countItem(e, materials[0]) != 1 {
							t.Error("unconfirmed flight did not pause with both tickets and the capture material intact")
						}
						if captureTask == nil {
							captureTask = e.assistTask
						}
					})
					if !slices.ContainsFunc(client.take(), func(message proto.Message) bool {
						status, ok := message.(*proto.AssistTaskStatus)
						return ok && status.ID == tc.id && status.State == "paused" && status.Ticket == ticket+"（消耗 1 张）" && status.RouteHash != ""
					}) {
						t.Error("capture pause did not request approval for the original airport ticket")
					}
				}
				w.AssistTaskControl(id, proto.AssistTaskControl{ID: tc.id, Action: "start", ConfirmItems: materials, ConfirmTicket: goldFlightTicket == 20593})
				if goldFlightTicket == 20593 {
					// A delayed generic confirmation for an unrelated pause cannot
					// authorize the team ticket before the ticket prompt has appeared.
					w.AssistTaskControl(id, proto.AssistTaskControl{ID: tc.id, Action: "pause"})
					w.AssistTaskControl(id, proto.AssistTaskControl{ID: tc.id, Action: "resume", ConfirmTicket: true})
				}
				approval := func() proto.AssistTaskControl {
					cmd := proto.AssistTaskControl{ID: tc.id, Action: "resume", ConfirmTicket: true}
					w.Do(func() { cmd.RouteHash = captureTask.ticketPrompt })
					if cmd.RouteHash == "" {
						t.Fatal("missing prompt identity")
					}
					return cmd
				}
				checkUnconfirmedFlight()
				w.AssistTaskControl(id, proto.AssistTaskControl{ID: tc.id, Action: "resume"})
				checkUnconfirmedFlight()
				if t.Failed() {
					return
				}
				if goldFlightTicket == 20593 {
					// A single ticket arriving while the team prompt is open takes
					// priority, but neither prompt may authorize the other kind.
					single := -1
					w.Do(func() { single = w.addItem(w.players[id].inv, w.newItem(game.Items[20148])) })
					if single < 0 {
						t.Fatal("no slot for single ticket")
					}
					w.AssistTaskControl(id, approval())
					w.Do(func() {
						e := w.players[id]
						w.tickPlayerAssistTasks()
						if e.floor != fishingVillage || captureTask.state != "paused" || captureTask.ticket != game.Items[20148].Name+"（消耗 1 张）" || w.countItem(e, 20148) != 1 || w.countItem(e, 20593) != 2 {
							t.Error("team consent transferred to single ticket")
						}
						e.inv[single] = nil
					})
					oldSingle := approval()
					w.AssistTaskControl(id, oldSingle)
					checkUnconfirmedFlight()
					w.AssistTaskControl(id, oldSingle)
					checkUnconfirmedFlight()
				}
				// The last slot can disappear while the ticket prompt is open.
				spare := -1
				w.Do(func() {
					e := w.players[id]
					spare = e.pets.free()
					for i, pet := range e.pets.Pets {
						if pet == nil {
							e.pets.Pets[i] = w.petFromEnemy(game.Battle.Enemies[95])
							e.pets.Pets[i].Owner = e.char.ID
						}
					}
					originalPets = e.pets.Pets
				})
				if spare < 0 {
					t.Fatal("expected a free slot before filling the roster")
				}
				w.AssistTaskControl(id, approval())
				w.Do(func() {
					w.tickPlayerAssistTasks()
					e := w.players[id]
					if e.assistTask != captureTask || captureTask.state != "paused" || !strings.Contains(captureTask.detail, "宠物栏空位") ||
						e.floor != fishingVillage || e.pets.Pets != originalPets || w.countItem(e, goldFlightTicket) != 2 ||
						w.countItem(e, materials[0]) != 1 {
						t.Errorf("full roster must pause before travel without spending items or replacing pets: %+v", e.assistTask)
						return
					}
					e.pets.Pets[spare], originalPets[spare] = nil, nil
				})
				if t.Failed() {
					return
				}
				w.AssistTaskControl(id, proto.AssistTaskControl{ID: tc.id, Action: "resume"})
				checkUnconfirmedFlight()
				cargo := -1
				w.Do(func() {
					e := w.players[id]
					for _, def := range game.Items {
						if def != nil && def.Type == data.ItemWares {
							cargo = w.addItem(e.inv, w.newItem(def))
							break
						}
					}
				})
				if cargo < 0 {
					t.Fatal("expected native cargo")
				}
				w.AssistTaskControl(id, approval())
				w.Do(func() {
					e := w.players[id]
					w.tickPlayerAssistTasks()
					if e.floor != fishingVillage || captureTask.state != "paused" || !strings.Contains(captureTask.detail, "携带货物") || w.countItem(e, goldFlightTicket) != 2 {
						t.Error("cargo did not block ticket")
					}
					e.inv[cargo] = nil
				})
				w.AssistTaskControl(id, proto.AssistTaskControl{ID: tc.id, Action: "resume"})
				checkUnconfirmedFlight()
				w.AssistTaskControl(id, approval())
			} else {
				w.AssistTaskControl(id, proto.AssistTaskControl{ID: tc.id, Action: "start", ConfirmItems: materials})
			}
			w.Do(func() {
				e := w.players[id]
				now, clock := w.now(), w.now
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				// Start the journey with a reproducible native encounter stream.
				// Even at a very low rate, rollEncounter can draw zero.
				if fromFlight {
					w.rnd = rand.New(rand.NewPCG(812, 17))
				}
				fled := false
				for range 1500 {
					task := e.assistTask
					if task == nil || task.state != "running" || !task.capture.startedAt.IsZero() {
						break
					}
					now = now.Add(time.Second)
					if fromFlight && e.fight != nil {
						ft := e.fight
						area := ft.room.practiceArea
						flee, _ := w.playerAssistWildPolicy(e, area)
						if area == nil || !flee || ft.room.npc != nil {
							t.Errorf("unexpected battle while traveling to the trap: map=%d area=%v npc=%t", e.floor, area != nil, ft.room.npc != nil)
							return
						}
						fled = true
						ft.cmd = &battle.Command{Kind: battle.Escape, Target: -1}
						if ft.pet >= 0 && ft.b.F[ft.slot+5].Alive() {
							ft.petCmd = &battle.Command{Kind: battle.Guard, Target: -1}
						}
						w.tryResolve(ft.room)
						continue
					}
					w.tickPlayerAssistTasks()
				}
				task := e.assistTask
				area := game.Battle.AreaAt(e.floor, e.x, e.y)
				if task == nil || task.state != "running" || task.capture.startedAt.IsZero() ||
					area == nil || area.Index != task.capture.spot.area {
					t.Errorf("failed to reach the native area from the verified departure: floor=%d x=%d y=%d task=%+v", e.floor, e.x, e.y, task)
					return
				}
				if fromFlight && !fled {
					t.Error("expected a wild encounter on the way to the capture area")
				}
				if fromFlight && (task != captureTask || task.training != nil || w.countItem(e, goldFlightTicket) != 1) {
					t.Error("the capture must leave the flight stage and use exactly one native ticket")
				}
				if tc.id == "capture:192" {
					checkTigerSearchCost(t, w, e, area)
				}
				// Find a reproducible native rare spawn without replacing the enemy table.
				seedFound := false
				for seed := uint64(1); seed <= 10000 && !seedFound; seed++ {
					rng := rand.New(rand.NewPCG(seed, 17))
					for _, spec := range battle.PickEnemies(game.Battle, area, rng, w.encounterCharacter(e)) {
						if spec.Temp.TempNo == task.capture.spot.temp && spec.Level == 1 {
							w.rnd, seedFound = rand.New(rand.NewPCG(seed, 17)), true
							break
						}
					}
				}
				if !seedFound {
					t.Error("native group selection never produced the requested baby")
					return
				}
				client.take()
				now = now.Add(11 * time.Second)
				w.tickPlayerAssistTasks()
				start, sent := find[*proto.BattleStart](client.take())
				if e.fight == nil || e.fight.room.practiceArea != area || !sent || start.AssistCapture != tc.name {
					t.Error("the stationary hunt must start a native capture battle for the requested pet")
					return
				}
				for _, item := range materials {
					if w.countItem(e, item) != 1 {
						t.Error("a capture item was consumed at fight start")
					}
				}
				captureAttempts, weakenAttempts := 0, 0
				for range 80 {
					ft := e.fight
					if ft == nil {
						break
					}
					var baby, other *battle.Fighter
					for _, foe := range ft.b.F {
						if !foe.Alive() || !foe.Enemy() {
							continue
						}
						if foe.Seed.TempNo == task.capture.spot.temp && foe.Level == 1 && baby == nil {
							baby = foe
						} else {
							other = foe
						}
					}
					player := ft.b.F[ft.slot]
					if ft.pet >= 0 && ft.b.F[ft.slot+5].Alive() {
						ft.petCmd = &battle.Command{Kind: battle.Guard, Target: -1}
					}
					switch {
					case task.capture.caught:
						ft.cmd = &battle.Command{Kind: battle.Escape}
					case !village && baby != nil && mercy != nil && ft.petCmd != nil && baby.HP > 1 && battle.CaptureRate(player, baby) < 25:
						ft.cmd = &battle.Command{Kind: battle.Guard, Target: -1}
						ft.petCmd = &battle.Command{Kind: battle.Attack, Target: baby.Slot, Skill: mercy}
						weakenAttempts++
					case baby != nil && (!village || other == nil):
						ft.cmd = &battle.Command{Kind: battle.Capture, Target: baby.Slot}
						captureAttempts++
					case other != nil:
						// A second attack can retarget if the first kills its foe.
						ft.cmd = &battle.Command{Kind: battle.Attack, Target: other.Slot}
					default:
						t.Error("the generated target disappeared")
						return
					}
					w.tryResolve(ft.room)
					now = now.Add(time.Second)
				}
				caught := slices.ContainsFunc(e.pets.Pets[:], func(p *Pet) bool {
					return p != nil && p.GetLevel == 1 && p.TempNo == task.capture.spot.temp
				})
				if e.assistTask != nil || e.fight != nil || !caught {
					t.Errorf("expected native capture and completion: captures=%d weakening=%d stored=%t",
						captureAttempts, weakenAttempts, caught)
				}
				if fromFlight {
					for i, pet := range originalPets {
						if pet != nil && e.pets.Pets[i] != pet {
							t.Errorf("capture replaced the pet in slot %d", i)
						}
					}
				}
				for _, item := range materials {
					if w.countItem(e, item) != 0 {
						t.Error("native capture did not consume its required material")
					}
				}
				status, sent := find[*proto.AssistTaskStatus](client.take())
				if !sent || status.State != "done" || status.ID != tc.id {
					t.Errorf("expected a native completion receipt, got %+v", status)
				}
				now = now.Add(15 * time.Second)
				w.tickPlayerAssistTasks()
				if e.fight != nil {
					t.Error("a completed capture script must not start another encounter")
				}
			})
			if w.Panics() != 0 {
				t.Fatal("a native capture tick panicked")
			}
			if fromFlight && !t.Failed() {
				select {
				case <-w.Leave(id, client):
				case <-time.After(5 * time.Second):
					t.Fatal("native capture logout did not finish saving")
				}
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				pets := parsePets(saved.Pets)
				if saved.Floor != 60054 || !slices.ContainsFunc(pets.Pets[:], func(pet *Pet) bool {
					return pet != nil && pet.TempNo == 812 && pet.GetLevel == 1
				}) {
					t.Error("the captured level 1 pet did not survive logout")
				}
				tickets := 0
				for _, item := range parseInventory(saved.Items) {
					if item != nil && item.ID == goldFlightTicket {
						tickets += item.count()
					}
					if item != nil && slices.Contains(materials, item.ID) {
						t.Error("the consumed capture material reappeared on load")
					}
				}
				if tickets != 1 {
					t.Errorf("expected exactly one remaining native ticket in the save, got %d", tickets)
				}
			}
		})
	}
}

func TestPlayerAssistCaptureResumesAfterSearchWindow(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "catalogue-hunt-window", 200, 432, 630)
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	w.Do(func() {
		w.Rules.EncounterRate = 1
		w.players[id].char.Level, w.players[id].char.HP = 30, -1
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: "capture:191", Action: "start"})
	w.Do(func() {
		e := w.players[id]
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		w.tickPlayerAssistTasks()
		now = now.Add(playerCaptureSearchTime)
		w.tickPlayerAssistTasks()
		if e.fight != nil || e.assistTask == nil || e.assistTask.state != "paused" {
			t.Error("a hunt must pause without initiating another fight at the search limit")
		}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: "capture:191", Action: "resume"})
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if e.assistTask == nil || e.assistTask.state != "running" || e.assistTask.capture.startedAt.IsZero() || e.fight != nil {
			t.Fatal("resuming should start another search window at the existing encounter point")
		}
	})
}

func TestResidentDirectedCaptureUsesNativeMercy(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		profile.char.Level, profile.char.Charm, profile.char.Dex = 100, 100, 100
		e := w.placeAIActor(profile, 300, 511, 93)
		e.char.HP = -1
		pet := w.petAt(e, e.pets.Battle)
		if pet == nil {
			t.Error("resident fixture did not have a battle pet")
			return
		}
		for _, skill := range game.Battle.Skills {
			if skill.Func == "PETSKILL_ShowMercy" && skill.Field != 2 {
				pet.Skills[0], pet.VariableAI = skill.ID, 10000
				break
			}
		}
		pet.Level, pet.Vital, pet.Str, pet.Dex = 80, 18000, 26000, 20000
		pet.HP = w.petMaxHP(pet)

		baby := enemyFighter(w, game.Battle.Enemies[983], 1, battle.EnemySlot(0))
		w.startResidentScript(e, &activities.Script{ID: "mercy-hunt", Code: [][]string{{"delay", "10000"}}})
		run := profile.resident.script
		run.catch, run.catchLevel, run.catchNames, run.catchHP = true, 1, baby.Name, 1
		if w.residentScriptSetting(e, run, []string{"锁定战宠", strconv.Itoa(e.pets.Battle + 1)}) {
			t.Error("the directed hunt could not lock its trained battle pet")
			return
		}
		w.startBattleWith(e, []*battle.Fighter{baby}, nil, nil)
		ft := e.fight
		if ft == nil || baby.HP <= 1 {
			t.Error("native full-health encounter needed for the capture setup")
			return
		}
		expected := w.residentCaptureMercy(e, baby.Slot)
		fighter := ft.b.F[ft.slot+5]
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Guard || ft.petCmd == nil ||
			ft.petCmd.Target != baby.Slot || ft.petCmd.Skill == nil || ft.petCmd.Skill.Func != "PETSKILL_ShowMercy" {
			t.Errorf("expected guard and native mercy: supported=%t pet=%d status=%d native skill=%+v recognized=%d kind=%v target=%d",
				expected != nil, ft.pet, fighter.Status(), fighter.Skills[0], w.residentBabyTarget(e, ft.b.F[ft.slot]), ft.cmd.Kind, ft.cmd.Target)
			return
		}
		for range 12 {
			w.tryResolve(ft.room)
			if e.fight != ft {
				break
			}
			w.aiBattleCommands(e)
		}
		if !hasPetOwnedBy(e.pets, baby.Name, e.char.ID) || !baby.Captured {
			t.Errorf("the resident did not capture the weakened native baby, remaining HP=%d", baby.HP)
		}
	})
}

// Sample complete groups before the route test selects a guaranteed spawn.
// Count encounters, not individual enemies, capture attempts or walking time.
func checkTigerSearchCost(t *testing.T, w *World, e *entity, area *data.EncountArea) {
	t.Helper()
	if e.floor != 200 || area.Index != 147 {
		t.Errorf("unexpected 贝鲁伊卡 hunting area %d/%d", e.floor, area.Index)
		return
	}
	const draws = 10000
	rng := rand.New(rand.NewPCG(192, 147))
	stats := rand.New(rand.NewPCG(147, 192))
	who := w.encounterCharacter(e)
	hits, mixed, maxLevel, longest, misses := 0, 0, 0, 0, 0
	// Compare with the 12-battle ceiling in stepArrival. This is a
	// benchmark only: capture:192 is a player task, not an arrival job.
	// Exclude the incomplete tail from the non-overlapping windows.
	const budget = 12
	var seen [draws / budget]bool
	for draw := range draws {
		group := battle.PickEnemies(w.game.Battle, area, rng, who)
		if len(group) == 0 {
			t.Error("empty native encounter at the yellow tiger destination")
			return
		}
		targets := 0
		for i, spec := range group {
			if spec.Temp.TempNo != 192 || spec.Level != 1 {
				maxLevel = max(maxLevel, spec.Level)
				continue
			}
			foe := battle.NewEnemy(spec, battle.EnemySlot(i), w.game.Battle.Skills, stats)
			if foe.Name != "贝鲁伊卡" || foe.Seed == nil || !foe.Seed.Capture || !w.canCapture(e, foe) {
				t.Error("Lv.1 贝鲁伊卡 failed the native capture prerequisites")
				return
			}
			targets++
		}
		if targets == 0 {
			misses++
			longest = max(longest, misses)
			continue
		}
		if window := draw / budget; window < len(seen) {
			seen[window] = true
		}
		misses = 0
		hits++
		if targets < len(group) {
			mixed++
		}
	}
	t.Logf("native groups=%d target=%d mixed=%d misses=%d longest miss streak=%d max non-target level=%d",
		draws, hits, mixed, draws-hits, longest, maxLevel)
	withTarget := 0
	for _, found := range seen {
		if found {
			withTarget++
		}
	}
	t.Logf("budget=%d complete windows=%d with target=%d without target=%d excluded groups=%d",
		budget, len(seen), withTarget, len(seen)-withTarget, draws%budget)
	if withTarget == 0 || withTarget == len(seen) || withTarget > hits {
		t.Error("expected both successful and empty search windows within the encounter sample")
	}
	if hits == 0 || hits == draws {
		t.Error("expected both searchable Lv.1 targets and ordinary encounters")
	}
}

// Check the local resident planner at the player's hunting spot without
// the strengthened stats or guaranteed encounter used by the route test.
func TestResidentTigerHunt(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 1
		spot, target, ok := w.playerCaptureDestination("capture:192")
		if !ok || target != "贝鲁伊卡" || spot.minLevel != 18 {
			t.Errorf("unexpected tiger destination: %+v %q", spot, target)
			return
		}
		seedWildCatchStarters(w, w.aiActors.profiles[aiCompanionProfiles])
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], spot.floor, spot.x, spot.y)
		if e == nil {
			t.Error("missing resident")
			return
		}
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || area.Index != 147 {
			t.Error("expected the yellow tiger hunting area")
			return
		}
		pet := w.petAt(e, e.pets.Battle)
		if pet == nil || e.char.Level != 1 || pet.Level != 1 || e.pets.freeCount() == 0 || !w.residentAreaOffersBaby(e, *area, spot.temp) {
			t.Error("expected a new resident with a battle pet, room and a native Lv.1 target")
			return
		}
		at := aiWaypoint{x: spot.x, y: spot.y}
		_, name := w.residentBabyHuntOffer(e, 1)
		ready := w.residentCaptureAreaReady(e, *area)
		safe := w.residentCaptureTripReady(e, at)
		t.Logf("resident=%d pet=%d free=%d area=%v trip=%v offer=%q", e.char.Level, pet.Level, e.pets.freeCount(), ready, safe, name)
		if ready || safe || name != "" {
			t.Error("starter should not hunt in area 147")
		}

		// Isolate the level gate. Keep starter stats and pets unchanged:
		// this is not a naturally trained level-18 resident.
		e.char.Level = spot.minLevel
		if !w.residentCaptureAreaReady(e, *area) || w.residentCaptureTripReady(e, at) {
			t.Error("meeting the area level check alone should not make this loadout safe")
		}

		// Inject only XP and recovery at the destination. Use resident point
		// allocation and pet growth, without simulating the training trip.
		e.char.Level = 1
		w.rnd = rand.New(rand.NewPCG(192, 147))
		w.aiActors.scripts = map[string]*activities.Script{residentCaptureScript.ID: &residentCaptureScript}
		for level := 2; level <= 60; level++ {
			need := game.Battle.NextLevelExp(level - 1)
			if w.gainExp(e, need-e.char.Exp) != 1 || w.petGainExp(e, pet, need-pet.Exp) != 1 {
				t.Errorf("failed to reach level %d", level)
				return
			}
		}
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pet.HP = w.petMaxHP(pet)
		if !w.residentCaptureTripReady(e, at) || !w.residentCaptureScriptReady(e) {
			t.Error("expected a rested level-60 pair ready for area 147")
			return
		}
		var spare *Pet
		for _, p := range e.pets.Pets {
			if p != nil && p != pet {
				spare = p
				break
			}
		}
		if spare == nil || spare.Level != 1 || spare.Born == nil || spare.GetLevel != 1 || spare.EventPet {
			t.Error("expected an untrained second starter")
			return
		}
		for level := 2; level <= 6; level++ {
			if w.petGainExp(e, spare, game.Battle.NextLevelExp(level-1)-spare.Exp) != 1 {
				t.Errorf("second starter failed to reach level %d", level)
				return
			}
			if level == 5 {
				if _, offer := w.residentBabyHuntOffer(e, 1); offer != "" {
					t.Error("hunt offered before the second starter had five growth samples")
					return
				}
			}
		}
		anchor, offer := w.residentBabyHuntOffer(e, 1)
		if offer != target || anchor.x != spot.x || anchor.y != spot.y {
			t.Errorf("unexpected offer %q at %+v", offer, anchor)
			return
		}
		w.chooseResidentIntent(e)
		intent := e.aiActor.resident.intent
		if intent.Ranking == nil {
			t.Error("missing initial resident decision")
			return
		}
		selected := residentSelectedBid(intent)
		huntRank := 0
		for i, bid := range intent.Ranking {
			if bid.Goal == "pet" && bid.Script == residentCaptureScript.ID {
				huntRank = i + 1
				t.Logf("selected=%s rate=%.4f capture rank=%d rate=%.4f", selected.Goal, selected.Rate, huntRank, bid.Rate)
				break
			}
		}
		if huntRank < 2 || selected.Goal != "train" || e.aiActor.resident.script != nil {
			t.Errorf("expected training ahead of the available hunt, got %q and hunt rank %d", selected.Goal, huntRank)
			return
		}

		// Check the opportunity before a training route has been picked.
		// A new retry deadline distinguishes this from an early eligibility exit.
		r := e.aiActor.resident
		now := w.now()
		if r.nativeRouteID != "" || r.trainingRoute != nil || !now.Before(intent.Until) || now.Before(r.nextCaptureOpportunity) {
			t.Error("expected active training with no route or capture cooldown")
			return
		}
		if w.tryResidentCaptureOpportunity(e) || !r.nextCaptureOpportunity.After(now) || r.script != nil || r.intent.Goal != "train" {
			t.Errorf("expected a checked but declined hunt, goal=%q retry=%v", r.intent.Goal, r.nextCaptureOpportunity.Sub(now))
			return
		}

		// Direct start checks feasibility independently of the training choice.
		got, ok := w.startResidentCapture(e, false)
		run := e.aiActor.resident.script
		if !ok || got != target || run == nil || run.entryID != residentCaptureScript.ID || run.catchNames != target || run.catchLevel != 1 || !run.catch || run.huntAnchor != anchor {
			t.Errorf("missing Lv.1 hunt for %q (started=%v target=%q)", target, ok, got)
		}
	})
	if n := w.Panics(); n != 0 {
		t.Fatalf("resident hunt recorded %d world panics", n)
	}
}

// The three Namida training routes share this approach. Trace the resident
// path from the cave landing to the warp via the herb exchange.
// A hunt offered at the tiger anchor need not be reachable during training.
func TestResidentTigerNamidaApproach(t *testing.T) {
	routes, err := activities.NativeRoutes()
	if err != nil {
		t.Fatal(err)
	}
	w, _, game := setup(t)
	guard := findNPC(t, w, "NPCEnemy", "sb_kinzo.arg")
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.Rules.EncounterRate = 1
		spot, _, ok := w.playerCaptureDestination("capture:192")
		if !ok || spot.floor != 200 || spot.area != 147 {
			t.Error("missing yellow tiger destination")
			return
		}
		anchor := aiWaypoint{x: spot.x, y: spot.y}
		for _, route := range routes {
			if route.ID != "jaruga-namida-training" {
				continue
			}
			seedWildCatchStarters(w, w.aiActors.profiles[aiCompanionProfiles])
			e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], spot.floor, spot.x, spot.y)
			if e == nil {
				t.Error("missing resident")
				return
			}
			// Isolate mount search with a compatible appearance and one
			// starter, as in TestResidentLooksForCompatibleWildMountAndKeepsPetInBag.
			starter := w.petAt(e, e.pets.Battle)
			if starter == nil {
				t.Error("missing starter")
				return
			}
			e.char.Sprite, e.char.Level, e.char.Charm, e.char.HP = 100015, 60, 100, -1
			e.pets = &petBag{Pets: [PetSlots]*Pet{starter}, Battle: 0, Ride: -1}
			control, name := w.residentWildMountOffer(e)
			if name == "" || e.aiActor.resident.mountHunt.temp != spot.temp || !control.reached(e.x, e.y) {
				t.Errorf("missing dynamic tiger at anchor: %q, wants=%v, ride=%d, areas=%d", name, w.residentWantsBaby(e, 192, 100328), w.mountSprite(e, 100328), len(w.aiActors.training[e.floor]))
				return
			}
			landed := false
			offers, tigers, stops := 0, 0, 0
			walks, tiles, nearest := 0, 0, 10000
			probe := func() {
				if stay := w.residentCaptureStopDuration(e, anchor); stay != 0 {
					t.Errorf("unexpected tiger stop at %d,%d: %v", e.x, e.y, stay)
					return
				}
				// Probe each tile independently of the 12-second cache.
				e.aiActor.resident.mountHunt = residentMountHunt{}
				if at, name := w.residentWildMountOffer(e); name != "" {
					offers++
					if e.aiActor.resident.mountHunt.temp == spot.temp {
						tigers++
						if w.residentCaptureStopDuration(e, at) > 0 {
							stops++
						}
					}
				}
				nearest = min(nearest, max(abs(e.x-anchor.x), abs(e.y-anchor.y)))
			}
			// This geometry probe walks a cleared bridge. The reef test
			// below exercises the actual guard before crossing.
			guard.sprite = timeManHidden
			approach, shore, exit := 0, 0, 0
			for _, step := range route.Steps {
				if step.Action == activities.RouteWarp && step.To == spot.floor {
					warp, ok := game.WarpAt(step.Floor, step.At[0], step.At[1])
					if !ok {
						t.Error("missing cave exit")
						return
					}
					e.x, e.y = warp.ToX, warp.ToY
					landed = true
					probe()
					continue
				}
				if step.Floor != spot.floor {
					continue
				}
				if !landed {
					t.Error("missing cave landing")
					return
				}
				goal := nativeRouteWaypoint(step)
				var fisher *entity
				switch step.Action {
				case activities.RouteWalk:
					walks++
				case activities.RouteCollect:
					approach = tiles
					fisher = w.routeHerbFisher(step)
					if fisher == nil || !w.needsRouteHerb(e, step) {
						t.Error("missing herb exchange")
						return
					}
					goal.radius = 1
				case activities.RouteWarp:
					warp, ok := game.WarpAt(step.Floor, goal.x, goal.y)
					if !ok || step.To != 817 || warp.ToFloor != step.To || w.countItem(e, waterBreathHerb) != 1 {
						t.Error("missing supplied underwater entrance")
						return
					}
				default:
					t.Errorf("unexpected step %v", step.Action)
					return
				}
				for _, dir := range w.aiResidentPath(e, goal) {
					e.x += MOVE[dir][0]
					e.y += MOVE[dir][1]
					tiles++
					// Stepping on the warp immediately leaves the tiger map.
					if step.Action == activities.RouteWarp && goal.reached(e.x, e.y) {
						break
					}
					probe()
					if fisher != nil && residentCounter(fisher).reached(e.x, e.y) {
						break
					}
				}
				if fisher != nil {
					if !residentCounter(fisher).reached(e.x, e.y) || !w.collectResidentRouteHerb(e, route.Title, step) || w.countItem(e, waterBreathHerb) != 1 {
						t.Errorf("no herb at %d,%d", e.x, e.y)
						return
					}
					shore = tiles - approach
					probe() // Re-evaluate the same position with the herb.
				} else if !goal.reached(e.x, e.y) {
					t.Errorf("unreachable waypoint %v", step.At)
					return
				}
				if step.Action == activities.RouteWarp {
					exit = tiles - approach - shore
					break
				}
			}
			t.Logf("dynamic=%d tiger=%d stops=%d", offers, tigers, stops)
			t.Logf("walks=%d approach=%d shore=%d exit=%d nearest=%d", walks, approach, shore, exit, nearest)
			if tigers != 0 || stops != 0 {
				t.Error("unexpected dynamic tiger along Namida approach")
			}
			if walks != 29 || approach == 0 || shore == 0 || exit == 0 {
				t.Error("incomplete or diverted Namida approach")
			}
			return
		}
		t.Error("missing Namida route")
	})
	if w.Panics() != 0 {
		t.Fatal("world panic during route search")
	}
}

func prepareTigerTraining(w *World, e *entity) {
	e.char.Sprite, e.char.Level, e.char.Gold = 100015, 60, 1000
	e.inv[data.EquipSlots+1] = w.newItem(w.game.Items[2422])
	spare := w.petAt(e, 1)
	spare.Level = 50
	spare.HP = w.petMaxHP(spare)
}

// Follow the reef training cursor from the cave landing, keeping the normal
// opportunity cooldown. Suppress random battles to isolate the route itself.
func TestResidentTigerReefWalk(t *testing.T) {
	w, _, game := setup(t)
	guard := findNPC(t, w, "NPCEnemy", "sb_kinzo.arg")
	w.Do(func() {
		p, e := readyCaptureResident(t, w, true)
		spot, _, ok := w.playerCaptureDestination("capture:192")
		route := residentNativeRouteByID("jaruga-namida-reef-training")
		if !ok || spot.area != 147 || route == nil {
			t.Error("missing tiger or reef route")
			return
		}
		i := slices.IndexFunc(route.Steps, func(s activities.NativeRouteStep) bool {
			return s.Action == activities.RouteWarp && s.To == spot.floor
		})
		if i < 0 {
			t.Error("no cave exit")
			return
		}
		exit := route.Steps[i]
		warp, ok := game.WarpAt(exit.Floor, exit.At[0], exit.At[1])
		if !ok || warp.ToFloor != spot.floor {
			t.Error("incorrect cave exit")
			return
		}
		w.warpTo(e, spot.floor, warp.ToX, warp.ToY)
		prepareTigerTraining(w, e)
		pet := w.petAt(e, e.pets.Battle)
		if pet == nil {
			t.Error("missing bridge escort")
			return
		}
		pet.Level, pet.VariableAI = 45, 10000
		prepareNamidaTeam(w, e, pet)
		challenged := false
		w.Rules.EncounterRate, e.noenemy = 1, 1
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		r := p.resident
		r.intent = residentIntent{Goal: "train", Until: now.Add(4 * time.Minute)}
		w.startResidentNativeRoute(e, route, i+1)
		area := game.Battle.AreaAt(spot.floor, spot.x, spot.y)
		if area == nil || area.Index != spot.area || e.x != warp.ToX || e.y != warp.ToY {
			t.Error("missing tiger area or incorrect landing")
			return
		}
		nearest, checks := 10000, 0
		for tick := 0; tick < 2000 && e.floor == spot.floor; tick++ {
			// Dynamic offers can target the near edge, not just the fixed
			// destination. Bound the distance to every tile in the rectangle.
			dx := abs(e.x - clamp(e.x, area.X1, area.X2))
			dy := abs(e.y - clamp(e.y, area.Y1, area.Y2))
			nearest = min(nearest, max(dx, dy))
			prev := r.nextCaptureOpportunity
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = StepBurst
			w.stepAIResident(e)
			if e.fight != nil {
				if challenged || e.fight.room.npc != guard {
					t.Error("unexpected fight on way to reef")
					return
				}
				challenged = true
				for n := 0; n < 60 && e.fight != nil; n++ {
					stepNamidaTrip(w, e)
				}
				if e.fight != nil || !guard.hidden() {
					t.Error("bridge guard not defeated")
					return
				}
			}
			if r.nextCaptureOpportunity.After(prev) {
				checks++
			}
			if r.nativeRouteID != route.ID || r.nativeRouteFailures != 0 || r.nativeRouteCaptureStop || r.script != nil || e.fight != nil {
				t.Errorf("diverted step=%d at (%d,%d) checks=%d nearest=%d goal=%s", r.nativeRouteStep, e.x, e.y, checks, nearest, p.goal)
				return
			}
		}
		t.Logf("reef floor=%d step=%d checks=%d nearest=%d goal=%s", e.floor, r.nativeRouteStep, checks, nearest, p.goal)
		if nearest <= 24 {
			t.Error("entered the 24-tile detour range of the tiger area")
		}
		if e.floor != 817 || checks < 2 || !challenged {
			t.Error("incomplete reef approach")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic during reef walk")
	}
}

// Start off the ordinary Namida path, at or near the tiger anchor. Exercise the
// opportunity and handback separately from reaching this area naturally.
func TestResidentTigerRouteStop(t *testing.T) {
	t.Run("distant", func(t *testing.T) { checkTigerRouteStop(t, false, "forced") })
	t.Run("reachable", func(t *testing.T) { checkTigerRouteStop(t, true, "forced") })
	t.Run("timed", func(t *testing.T) { checkTigerRouteStop(t, true, "timed") })
	t.Run("caught", func(t *testing.T) { checkTigerRouteStop(t, true, "caught") })
	t.Run("edge", func(t *testing.T) { checkTigerRouteStop(t, true, "edge") })
	t.Run("native", func(t *testing.T) { checkTigerRouteStop(t, true, "native") })
}

// Select a reproducible encounter without charging search time to the stop.
func startTigerEncounter(t *testing.T, w *World, e *entity, area *data.EncountArea, native bool) *battle.Fighter {
	t.Helper()
	src := rand.NewPCG(192, 147)
	rng := rand.New(src)
	for draw := 1; draw <= 1000; draw++ {
		before := *src
		group := battle.PickEnemies(w.game.Battle, area, rng, w.encounterCharacter(e))
		for i, spec := range group {
			if spec.Temp.TempNo != 192 || spec.Level != 1 {
				continue
			}
			if !native {
				// Isolate handback from damage rolls in the one-HP control.
				tiger := battle.NewEnemy(spec, battle.EnemySlot(0), w.game.Battle.Skills, rng)
				tiger.HP = 1
				w.startBattleEncounter(e, []*battle.Fighter{tiger}, nil, nil, area)
				return tiger
			}
			// Replay the same draw through normal encounter creation.
			w.rnd = rand.New(&before)
			w.startBattle(e, area)
			if e.fight == nil {
				return nil
			}
			tiger := e.fight.room.b.F[battle.EnemySlot(i)]
			if tiger == nil || tiger.Seed == nil || tiger.Seed.TempNo != 192 || tiger.Level != 1 || tiger.HP != tiger.MaxHP || tiger.HP <= 1 {
				t.Errorf("unexpected native target at draw %d slot %d", draw, i)
				return nil
			}
			t.Logf("draw=%d group=%d hp=%d", draw, len(group), tiger.HP)
			return tiger
		}
	}
	return nil
}

func checkTigerRouteStop(t *testing.T, reachable bool, finish string) {
	w, _, _ := setup(t)
	w.Do(func() {
		p, e := readyCaptureResident(t, w, true)
		spot, target, ok := w.playerCaptureDestination("capture:192")
		route := residentNativeRouteByID("jaruga-namida-reef-training")
		if !ok || target != "贝鲁伊卡" || spot.area != 147 || route == nil {
			t.Error("missing tiger or training route")
			return
		}
		x0, y0 := spot.x, spot.y
		window := 75 * time.Second
		if finish == "edge" {
			// Start on walkable ground just east of area 147. The resident
			// chooses its own anchor and walks with ordinary encounters enabled.
			x0 = 361
			for y0 >= 667 && !w.aiWalkable(spot.floor, x0, y0) {
				y0--
			}
			area := w.game.Battle.AreaAt(spot.floor, x0, y0)
			if y0 < 667 || area == nil || area.Index != 148 {
				t.Error("missing walkable approach in area 148")
				return
			}
			window = 2 * time.Minute
		}
		w.warpTo(e, spot.floor, x0, y0)
		prepareTigerTraining(w, e)
		if finish == "edge" {
			w.Rules.EncounterRate = 1
			e.noenemy = 0
			if e.x != x0 || e.y != y0 || e.fight != nil {
				t.Error("unexpected edge placement")
				return
			}
		} else {
			e.noenemy = 1
		}
		r := p.resident
		r.intent = residentIntent{Goal: "train", Until: w.now().Add(4 * time.Minute)}
		i := slices.IndexFunc(route.Steps, func(s activities.NativeRouteStep) bool {
			return s.Floor == spot.floor && s.Action == activities.RouteWalk &&
				(!reachable || s.At == (activities.Point{477, 729}))
		})
		if i < 0 {
			t.Error("no training waypoint")
			return
		}
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		w.startResidentNativeRoute(e, route, i)
		at, name := w.residentBabyHuntOffer(e, 1)
		area := w.game.Battle.AreaAt(e.floor, at.x, at.y)
		if name != target || area == nil || area.Index != spot.area || (finish != "edge" && (at.x != spot.x || at.y != spot.y)) || !w.tryResidentCaptureOpportunity(e) || r.script == nil || !r.nativeRouteCaptureStop {
			t.Errorf("missing tiger stop: offer=%q at=%v ready=%v goal=%q", name, at, w.residentCaptureTripReady(e, at), p.goal)
			return
		}
		run := r.script
		if remaining := run.expires.Sub(w.now()); run.catchNames != target || run.huntAnchor != at || remaining != window {
			t.Errorf("unexpected hunt %q at %v for %v", run.catchNames, run.huntAnchor, remaining)
			return
		}
		deadline := run.expires
		var captured *Pet
		slot := e.pets.free()
		switch finish {
		case "edge":
			entered := false
			for now.Before(deadline) && r.script == run && r.nativeRouteID == route.ID && r.nativeRouteStep == i {
				local := w.game.Battle.AreaAt(e.floor, e.x, e.y)
				inside := e.floor == spot.floor && local != nil && local.Index == spot.area
				if inside && !entered {
					entered = true
					t.Logf("edge (%d,%d) entered 147 at (%d,%d) remaining=%v", x0, y0, e.x, e.y, deadline.Sub(now))
				}
				if ft := e.fight; ft != nil {
					if !inside || ft.room.pvp || ft.room.npc != nil || ft.room.onEnd != nil {
						t.Errorf("unexpected battle at (%d,%d)", e.x, e.y)
					}
					t.Logf("edge battle (%d,%d) remaining=%v", e.x, e.y, deadline.Sub(now))
					return
				}
				now = now.Add(time.Second)
				e.stepTokens = StepBurst
				w.stepAIResident(e)
			}
			t.Errorf("no wild battle during detour entered=%t goal=%s", entered, p.goal)
			return
		case "caught", "native":
			area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
			if area == nil || area.Index != 147 {
				t.Error("missing native tiger area")
				return
			}
			tiger := startTigerEncounter(t, w, e, area, finish == "native")
			if tiger == nil {
				t.Error("missing level-one tiger encounter")
				return
			}
			for turn := 0; turn < 5 && e.fight != nil; turn++ {
				now = now.Add(time.Second)
				w.aiBattleCommands(e)
				w.tryResolve(e.fight.room)
			}
			pet := w.petAt(e, slot)
			if e.fight != nil || !tiger.Captured || !run.huntCaught || run.huntAttempts == 0 || pet == nil || pet.TempNo != 192 || pet.GetLevel != 1 || pet.Owner != e.char.ID {
				t.Errorf("capture failed attempts=%d caught=%t", run.huntAttempts, run.huntCaught)
				return
			}
			captured = pet
			if r.script == run {
				now = now.Add(time.Second)
				w.stepAIResident(e)
			}
			t.Logf("attempts=%d remaining=%v goal=%s", run.huntAttempts, deadline.Sub(now), p.goal)
			if !now.Before(deadline) {
				t.Error("hunt expired")
				return
			}
		case "timed":
			for now.Before(deadline) {
				now = now.Add(time.Second)
				e.stepTokens = StepBurst
				w.stepAIResident(e)
				if e.fight != nil || run.huntCaught || now.Before(deadline) && (r.script != run || r.nativeRouteID != route.ID || r.nativeRouteStep != i) {
					t.Errorf("early handback remaining=%v goal=%s step=%d", deadline.Sub(now), p.goal, r.nativeRouteStep)
					return
				}
			}
		case "forced":
			run.expires = w.now()
			w.stepResidentScript(e)
		}
		if r.script != nil || r.nativeRouteID != route.ID || r.nativeRouteStep != i || r.intent.Goal != "train" {
			t.Error("lost route after hunt")
			return
		}
		goal := nativeRouteWaypoint(route.Steps[i])
		if reachable {
			x, y := e.x, e.y
			// The local path detours around terrain. Allow one decision per
			// tile, even when the waypoint is much closer in a straight line.
			distance := len(w.aiResidentPath(e, goal))
			if goal.reached(x, y) || distance == 0 {
				t.Error("expected a reachable waypoint outside the stop")
				return
			}
			for tick := 0; tick < distance && r.nativeRouteStep == i; tick++ {
				now = now.Add(300 * time.Millisecond)
				e.stepTokens = StepBurst
				w.stepAIResident(e)
				if r.script != nil || r.sharedAssist != nil || r.nativeRouteID != route.ID || r.nativeRouteFailures != 0 || e.floor != spot.floor {
					t.Errorf("lost resumed walk tick=%d route=%s step=%d goal=%s", tick, r.nativeRouteID, r.nativeRouteStep, p.goal)
					return
				}
			}
			if captured != nil && w.petAt(e, slot) != captured {
				t.Error("lost captured tiger during route handback")
			}
			t.Logf("walk %s step=%d path=%d from (%d,%d) toward (%d,%d) ended (%d,%d) step=%d", route.ID, i, distance, x, y, goal.x, goal.y, e.x, e.y, r.nativeRouteStep)
			if (x == e.x && y == e.y) || !goal.reached(e.x, e.y) || r.nativeRouteStep != i+1 {
				t.Errorf("did not cross the original waypoint goal=%s fight=%t path=%d", p.goal, e.fight != nil, len(r.path))
			}
			return
		}
		// The first walk on this map is far outside the hunt area.
		// Handing the cursor back should trigger a real navigation retry,
		// not count the preserved cursor as a successful walk.
		if goal.reached(e.x, e.y) || len(w.aiResidentPath(e, goal)) != 0 || r.nativeRouteFailures != 0 {
			t.Error("expected a distant checkpoint with no local path")
			return
		}
		x, y := e.x, e.y
		e.stepTokens = StepBurst
		w.stepAIResident(e)
		if r.script != nil || r.sharedAssist != nil || r.nativeRouteID != route.ID || r.nativeRouteStep != i ||
			r.nativeRouteFailures != 1 || !r.nativeRouteRetry.After(w.now()) ||
			e.floor != spot.floor || e.x != x || e.y != y {
			t.Errorf("resume (%d,%d) -> (%d,%d) route=%s step=%d want=%d goal=%s failures=%d", x, y, e.x, e.y, r.nativeRouteID, r.nativeRouteStep, i, p.goal, r.nativeRouteFailures)
			return
		}
		t.Logf("retry %s step=%d from (%d,%d) to (%d,%d)", route.ID, i, x, y, goal.x, goal.y)
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

// Start inside the earth cave at the guard's arrival tile. This checks the
// ordinary return warp, independently of choosing or entering the cave.
func TestResidentTigerEarthExit(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		p, e := readyCaptureResident(t, w, true)
		prepareTigerTraining(w, e)
		e.char.Level = 65
		e.setEventDone(4)
		e.noenemy = 1
		w.Rules.EncounterRate = 1
		w.warpTo(e, 21001, 4, 3)
		plan, ok := playerAssistPlan(playerQuestPrefix + "ruri-cave")
		if !ok {
			t.Error("missing Ruri plan")
			return
		}
		e.setEventNow(39)
		w.addItem(e.inv, w.newItem(game.Items[2698]))
		w.addItem(e.inv, w.newItem(game.Items[2699]))
		step, ok := w.nativeActivityStep(e, plan)
		if !ok || step.Blocked != "" || step.Target.Action != "walk" || step.Target.To != 21002 {
			t.Errorf("unexpected Ruri step ok=%v blocked=%q target=%+v", ok, step.Blocked, step.Target)
			return
		}

		// The quest goes deeper. Take the reverse warp as a control only.
		exit := aiWaypoint{x: 4, y: 3, exitFloor: 200}
		for i := 0; i < 4 && e.floor == 21001; i++ {
			e.stepTokens = StepBurst
			w.walkAIResidentWithWarp(e, exit, nil)
		}
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if e.floor != 200 || e.x != 359 || e.y != 671 || area == nil || area.Index != 147 {
			t.Errorf("unexpected landing %d (%d,%d)", e.floor, e.x, e.y)
			return
		}
		at, name := w.residentBabyHuntOffer(e, 1)
		stay := w.residentCaptureStopDuration(e, at)
		if name != "贝鲁伊卡" || stay != 75*time.Second {
			t.Errorf("exit offer %q at %v for %v", name, at, stay)
			return
		}
		r := p.resident
		r.intent = residentIntent{Goal: "quest", Until: w.now().Add(4 * time.Minute)}
		// A quest bypasses the opportunity check before consuming its cooldown.
		before := r.nextCaptureOpportunity
		if w.tryResidentCaptureOpportunity(e) || r.script != nil || r.sharedAssist != nil ||
			r.nativeRouteCaptureStop || !r.nextCaptureOpportunity.Equal(before) {
			t.Error("capture interrupted quest intent or consumed its cooldown")
			return
		}

		// Change only the intent. The unfinished quest still competes with
		// capture even when training allows an opportunity check.
		r.intent.Goal = "train"
		if r.nativeRouteID != "" || !w.residentCaptureScriptReady(e) {
			t.Error("expected an off-route resident ready to consider capture")
			return
		}
		ranking := w.rankResidentActions(e, w.residentDecisionState(e))
		if len(ranking) < 2 {
			t.Errorf("expected both quest and capture bids, got %d", len(ranking))
			return
		}
		if ranking[0].Quest != "ruri-cave" || ranking[1].Script != residentCaptureScript.ID {
			t.Errorf("unexpected top bids: %s/%s then %s/%s", ranking[0].Quest, ranking[0].Script, ranking[1].Quest, ranking[1].Script)
			return
		}
		// Check the current lineup separately. Ranking should stop the
		// attempt before it can try reserves or defer the hunt.
		if w.residentCaptureTripReady(e, at) || r.deferredHunt != nil {
			t.Error("expected an underpowered lineup with no deferred hunt")
			return
		}
		now := w.now()
		if w.tryResidentCaptureOpportunity(e) || !r.nextCaptureOpportunity.After(now) ||
			r.script != nil || r.sharedAssist != nil || r.nativeRouteCaptureStop || r.deferredHunt != nil {
			t.Error("expected only a capture opportunity cooldown while Ruri ranks first")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic during earth cave exit")
	}
}
