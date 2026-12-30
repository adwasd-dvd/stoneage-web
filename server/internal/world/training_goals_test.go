package world

import (
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestCustomTrainingSelection(t *testing.T) {
	e := &entity{pets: &petBag{Ride: -1, Battle: -1}}
	e.char.Level = 48
	a, b := &Pet{Level: 7}, &Pet{Level: 9}
	e.pets.Pets[1], e.pets.Pets[3] = a, b
	g := trainingGoals{target: [1 + PetSlots]int{55, 0, 15, 0, 20, 0}}
	g.pets[1], g.pets[3] = a, b
	check := func(want, slot int) {
		t.Helper()
		if level, selected := g.next(e); level != want || selected != slot {
			t.Errorf("level %d slot %d, want %d/%d", level, selected, want, slot)
		}
	}
	check(7, 1)
	a.Level = 10
	check(9, 3)
	a.Level, b.Level = 15, 20
	check(48, -1)
	e.char.Level = 55
	check(MaxLevel, -1)
	e.pets.Pets[1] = &Pet{Level: 15}
	if g.check(new(World), e) == "" {
		t.Error("accepted a replacement in the same slot")
	}
}

func TestCustomTrainingPoints(t *testing.T) {
	w, e := new(World), new(entity)
	e.char.Level, e.char.Points = 48, 7
	cmd := proto.AssistTaskControl{TrainGoals: []int{55, 0, 0, 0, 0, 0}}
	g, why := w.bindTrainingGoals(e, cmd)
	if why != "" || g.allocate(e) {
		t.Fatal("manual points", why)
	}
	cmd.TrainStats = []int{1, 2, 0, 1}
	g, why = w.bindTrainingGoals(e, cmd)
	if why != "" {
		t.Fatal(why)
	}
	e.char.Points += 8
	g.pending = 8
	if !g.allocate(e) || e.char.Points != 7 || g.spent != [4]int{2, 4, 0, 2} || g.allocate(e) {
		t.Fatal("spent reserved points or incorrect ratio", e.char.Points, g.spent)
	}
	cmd.TrainSaved = 6
	if _, why := w.bindTrainingGoals(e, cmd); why == "" {
		t.Fatal("accepted stale consent")
	}
	cmd.TrainSaved, cmd.TrainStats = 7, []int{0, 0, 0, 1}
	e.char.Profession, e.char.Dex = professionFighter, 199
	g, why = w.bindTrainingGoals(e, cmd)
	if why != "" || !g.allocate(e) || e.char.Dex != 200 || e.char.Points != 6 {
		t.Fatal("profession cap", why)
	}
	for _, goals := range [][]int{{}, {1}, {47, 0, 0, 0, 0, 0}, {141, 0, 0, 0, 0, 0}, {0, 10, 0, 0, 0, 0}} {
		if _, why := w.bindTrainingGoals(e, proto.AssistTaskControl{TrainGoals: goals}); why == "" {
			t.Error("invalid goals", goals)
		}
	}
}

func TestCustomTrainingUnmounted(t *testing.T) {
	w, db, _ := trainingCampaignTestWorld(t)
	h := data.Hometowns[1]
	c := newChar(t, db, "unmounted", h.Floor, h.X, h.Y)
	c.Hometown, c.Elder, c.Level, c.Charm, c.Sprite = 1, -1, 34, 100, 100080
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		e.pets = &petBag{Ride: -1, Battle: -1}
		pair := drawTrainingPair(t, w, e)
		if pair.battle == nil || !w.requestPetRide(e, -1) || !w.requestPetState(e, 1, "rest") {
			t.Error("missing resting pet")
			return
		}
		cmd := proto.AssistTaskControl{ID: trainingCampaignID, Action: "start", TrainGoals: []int{0, 0, 8, 0, 0, 0}}
		task, result := w.startAssistTask(e, cmd)
		if task == nil {
			t.Error(result.Detail)
			return
		}
		w.stepPlayerAssistTraining(e, task)
		if e.pets.Ride != -1 || e.pets.Battle != 1 || !e.trainingPets() {
			t.Error("did not select single pet", task.detail)
		}
		replacement := *pair.battle
		e.pets.Pets[1] = &replacement
		w.stepPlayerAssistTraining(e, task)
		if task.state != "paused" || !e.trainingPets() {
			t.Error("did not protect original pet during pause")
		}
		e.assistTask = &playerAssistTask{state: "running", after: &gapFollowUp{resume: task}}
		if !e.trainingPets() {
			t.Error("lost selected pet during temporary supply task")
		}
		e.assistTask = task
	})
}

func TestCustomTrainingDeparture(t *testing.T) {
	for _, floor := range []int{fishingVillage, fishingElderHouse} {
		t.Run(strconv.Itoa(floor), func(t *testing.T) {
			w, db, _ := trainingCampaignTestWorld(t)
			h := data.Hometowns[1]
			x, y := h.X, h.Y
			if floor == fishingVillage {
				x, y = 65, 58
			}
			c := newChar(t, db, "practice", floor, x, y)
			c.Hometown, c.Elder, c.Level = 1, -1, 34
			c.Vital, c.Str, c.Tgh, c.Dex = 100, 100, 100, 100
			w.Enter(c, &fakeClient{})
			w.Do(func() {
				e := w.players[int(c.ID)]
				e.noenemy = 1
				if e.floor != floor {
					t.Error("incorrect start", e.floor)
					return
				}
				cmd := proto.AssistTaskControl{ID: trainingCampaignID, Action: "start", TrainGoals: []int{38, 0, 0, 0, 0, 0}}
				task, result := w.startAssistTask(e, cmd)
				if task == nil {
					t.Error(result.Detail)
					return
				}
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				for i := 0; i < 800 && task.state == "running" && task.training.area == 0; i++ {
					now = now.Add(time.Second)
					w.tickPlayerAssistTasks()
				}
				if task.training.area != 337 || e.floor != 31401 {
					t.Error("unexpected arrival", e.floor, task.training.area, task.detail)
				}
			})
		})
	}
}

func TestCustomTrainingClinic(t *testing.T) {
	for _, home := range []int{0, 1} {
		t.Run(strconv.Itoa(home), func(t *testing.T) {
			w, db, _ := trainingCampaignTestWorld(t)
			h := data.Hometowns[1]
			c := newChar(t, db, "custom-clinic", h.Floor, h.X, h.Y)
			c.Hometown, c.Elder, c.Level, c.Gold = home, -1, 34, 20000
			c.Vital, c.Str, c.Tgh, c.Dex = 100, 100, 100, 100
			w.Enter(c, &fakeClient{})
			w.Do(func() {
				e := w.players[int(c.ID)]
				e.noenemy = 10000
				e.char.HP, e.char.MP = w.maxHPMP(e)
				record := w.elderPos(e)
				cmd := proto.AssistTaskControl{ID: trainingCampaignID, Action: "start", ConfirmGold: true, GoldLimit: trainingClinicLimit}
				if home == 0 {
					// The legacy campaign preflights on its first step.
					old, result := w.startAssistTask(e, cmd)
					if old == nil {
						t.Error(result.Detail)
						return
					}
					w.tickPlayerAssistTasks()
					if old.state != "paused" || !strings.Contains(old.detail, "记录点") || e.floor != h.Floor || !w.cancelAssistTask(e, old) {
						t.Error("legacy record check", old.state, old.detail, e.floor)
						return
					}
				}
				cmd.TrainGoals = []int{38, 0, 0, 0, 0, 0}
				task, res := w.startAssistTask(e, cmd)
				if task == nil {
					t.Error(res.Detail)
					return
				}
				g := task.training.destination.goals
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				hurt := false
				for range 1300 {
					now = now.Add(time.Second)
					w.tickPlayerAssistTasks()
					if task.state != "running" {
						break
					}
					if e.floor == 31401 && task.training.area == 337 {
						if !hurt {
							e.char.HP /= 2
							hurt = true
						} else if task.training.visits > 0 {
							break
						}
					}
				}
				if !hurt || e.char.Hometown != home || e.char.Elder != -1 || w.elderPos(e).Floor != record.Floor || g == nil || task.training.destination.goals != g {
					t.Error("lost goal or changed record", home, e.floor, task.detail)
					return
				}
				if home == 0 {
					if task.state != "paused" || e.floor != 31401 || !strings.Contains(task.detail, "记录点") || e.char.Gold != 20000 {
						t.Error("unsafe recall", e.floor, task.state, task.detail, e.char.Gold)
					}
				} else if task.state != "running" || e.floor != 31401 || task.training.visits != 1 || task.training.budget != trainingClinicLimit-(20000-e.char.Gold) || e.char.Gold >= 20000 {
					t.Error("did not resume after clinic", e.floor, task.state, task.detail, task.training.visits, e.char.Gold, task.training.budget)
				}
			})
		})
	}
}

func TestCustomTrainingResidentDispatch(t *testing.T) {
	w, _, _ := trainingCampaignTestWorld(t)
	w.Do(func() {
		e := contractTestResident(t, w, fishingVillage, 65, 58)
		prepareSharedAssistResident(w, e)
		// Below the backup recruitment and doctor quest thresholds.
		e.char.Level = 9
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.char.Hometown, e.char.Elder, e.char.Charm, e.char.Gold = 1, -1, 100, 20000
		e.pets = &petBag{Ride: -1, Battle: -1}
		p := w.residentLevelOnePet(w.game.Battle.Enemies[1479], e.char.ID)
		e.pets.Pets[1] = p
		pets, _ := w.residentPracticeGoals(e)
		if pets[1] != p {
			t.Error("missing practice candidate", p.GetLevel, w.petLoyalty(e, p))
			return
		}
		ranked := w.rankResidentActions(e, w.residentDecisionState(e))
		var bid residentBid
		for _, option := range ranked {
			if option.Goal == "pet" && option.Script == trainingCampaignID {
				bid = option
				break
			}
		}
		if bid.practiceGoals != pets {
			t.Error("missing practice bid", ranked[0].Goal, ranked[0].Quest, ranked[0].Rate, ranked[0].Reason)
			return
		}
		other := *p
		e.pets.Pets[1] = &other
		if w.runResidentScoredAction(e, bid) {
			t.Error("stale bid accepted")
			return
		}
		e.pets.Pets[1] = p
		if !w.runResidentScoredAction(e, bid) || e.assistTask == nil || !e.trainingPets() || !e.assistTask.training.pairPractice {
			t.Error("resident dispatch failed")
		}
	})
}

// A shared self-selected training task must not spend its first ready
// departure on equipment. Without usable recovery the original kit still owns
// the first step. The ready branch must continue until the same task settles XP.
func TestResidentCustomTrainingKitDeparture615(t *testing.T) {
	for _, tc := range []struct {
		name     string
		recovery bool
		wantGear bool
		escapes  int
		visits   int
		wins     int
	}{
		{name: "needs_kit", wantGear: true},
		{name: "ready_resumes_original_training", recovery: true},
		{name: "after_escape", recovery: true, wantGear: true, escapes: 1},
		{name: "after_clinic_without_win", recovery: true, wantGear: true, visits: 1},
		{name: "after_first_win", recovery: true, wantGear: true, wins: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, game := trainingCampaignTestWorld(t)
			completed := false
			w.Do(func() {
				npc := w.fishingTrainingTransport()
				if npc == nil {
					t.Error("fixture: no native training transport")
					return
				}
				// Start every arm from the same nearby tile, outside the
				// transport booth. Verify the route on the loaded overlay.
				x, y := npc.x-2, npc.y
				floor := game.Floors[fishingVillage]
				if floor == nil || !floor.In(x, y) || !game.Tiles.Walkable(floor, x, y) || npcStandsAt(w, fishingVillage, x, y) {
					t.Errorf("fixture: common departure tile is not available at (%d,%d)", x, y)
					return
				}
				// Do not use a helper that can call Fatal in the world goroutine.
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Errorf("fixture: load resident: %v", err)
					return
				}
				w.aiActors.nextTick = w.now().Add(time.Hour)
				w.aiActors.scripts = map[string]*activities.Script{}
				w.RecordAIHistory = true
				e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, x, y)
				if e == nil || e.x != x || e.y != y || !trainingTransportNearby(e, npc) {
					t.Errorf("fixture: resident not at the common tile near transport (%d,%d)", x, y)
					return
				}
				prepareSharedAssistResident(w, e)
				if !tc.wantGear {
					e.noenemy = 0 // This arm must enter and settle a native encounter.
				}
				e.char.Level = 9
				e.char.Hometown, e.char.Elder, e.char.Charm, e.char.Gold = 1, -1, 100, 50000
				// Synthetic combat strength isolates the routing/kit branch from defeat.
				e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 100, 100, 100, 100
				e.char.HP, e.char.MP = w.maxHPMP(e)
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				w.rnd = rand.New(rand.NewPCG(615, 1))
				p := w.residentLevelOnePet(game.Battle.Enemies[1479], e.char.ID)
				e.pets = &petBag{Ride: -1, Battle: 1}
				e.pets.Pets[1] = p
				if def := game.Items[13062]; def != nil {
					w.addItem(e.inv, w.newItem(def)) // original spare, not the outbound fare
				}
				if tc.recovery {
					// Seed a native field medicine, not recovery credits or a completed shopping step.
					var chosen *data.ItemDef
					for _, def := range game.Items {
						if def.UseFunc == "ITEM_useRecovery" && def.Field != 1 && !def.DropAtLogout &&
							argNum(def.Argument, "体", 0) >= 10 && (chosen == nil || def.ID < chosen.ID) {
							chosen = def
						}
					}
					if chosen == nil || w.addItem(e.inv, w.newItem(chosen)) < 0 {
						t.Error("fixture: no native field medicine")
						return
					}
				}
				pets, _ := w.residentPracticeGoals(e)
				bid := residentBid{Goal: "pet", Script: trainingCampaignID, practiceGoals: pets}
				if pets[1] != p || !w.runResidentScoredAction(e, bid) {
					t.Error("fixture: ordinary shared practice did not start")
					return
				}
				task := e.assistTask
				if task == nil || task.training == nil {
					t.Error("fixture: ordinary shared practice did not bind a training task")
					return
				}
				train := task.training
				goals := train.destination.goals
				// Isolate each completed outcome at the village boundary. These
				// counters do not simulate the prior battle or treatment itself.
				train.session.escapes, train.visits, train.wins = tc.escapes, tc.visits, tc.wins
				stop, why := w.trainingCampaignPlan(e, train.destination)
				c := w.fishingResidentCircuit()
				door, ok := game.WarpAt(fishingVillage, c.enterGearShop.x, c.enterGearShop.y)
				if !ok || door.ToFloor != c.gearShopFloor || len(w.aiResidentPath(e, c.enterGearShop)) == 0 {
					t.Errorf("fixture: loaded map has no route to equipment door from (%d,%d) to (%d,%d)", e.x, e.y, c.enterGearShop.x, c.enterGearShop.y)
					return
				}
				if why != "" || stop.floor == fishingVillage || stop.floor == 0 || goals == nil ||
					!trainingTransportNearby(e, npc) || w.trainingTransportTeamBlock(e, stop) != "" ||
					w.residentCanFieldRecover(e) != tc.recovery || w.belowEncounterHP(e, 85) ||
					w.marefiaSoloFeather(e, 13062, "0 2000 65 58") < 0 || w.residentSupplyAt(e, c.gearShopFloor, false).shop == nil {
					t.Error("fixture: must distinguish the kit decision from an inadmissible stop or absent shop", why)
					return
				}
				gold, bag, cursor, targets := e.char.Gold, e.inv.String(), train.step, goals.target
				w.advanceAssistTask(e, task)
				if e.assistTask != task || task.state != "running" || task.training != train || train.destination.goals != goals ||
					goals.target != targets || goals.pets[1] != p || train.step != cursor || e.char.Gold != gold || e.inv.String() != bag {
					t.Errorf("kit/departure replaced the original training, advanced its cursor, or changed assets: sameTask=%t state=%q reason=%q detail=%q sameTraining=%t sameGoals=%t sameTargets=%t samePet=%t cursor=%d→%d gold=%d→%d sameBag=%t floor=%d",
						e.assistTask == task, task.state, task.reason, task.result().Detail, task.training == train, train.destination.goals == goals,
						goals.target == targets, goals.pets[1] == p, cursor, train.step, gold, e.char.Gold, e.inv.String() == bag, e.floor)
					return
				}
				if tc.wantGear {
					if (e.floor != fishingVillage || task.goal != c.enterGearShop) && e.floor != c.gearShopFloor {
						t.Errorf("training skipped the original kit route: recovery=%t escapes=%d visits=%d wins=%d floor=%d", tc.recovery, tc.escapes, tc.visits, tc.wins, e.floor)
						return
					}
					completed = true
					return
				}
				if e.floor != stop.floor || e.x != stop.x || e.y != stop.y {
					t.Error("ready training did not use its native free landing; a shop walk is not progress")
					return
				}
				if w.encounterBlocked(e) {
					t.Errorf("fixture: native encounter blocked after landing: floor=%d noenemy=%d", e.floor, e.noenemy)
					return
				}
				// Do not call the battle or award code directly. The original shared
				// executor must bind the area and start an eligible native encounter.
				var entered bool
				for range 119 {
					now = now.Add(time.Second)
					if e.assistTask != task || task.training != train || train.destination.goals != goals || goals.target != targets ||
						goals.pets[1] != p || task.state != "running" || train.session.fees != 0 {
						t.Error("training lost its original task, goals, pet, or no-fee status before a win")
						return
					}
					w.advanceAssistTask(e, task)
					if ft := e.fight; ft != nil {
						if ft.room.practiceArea != w.trainingTransportArea(stop) || train.area != stop.encounter || ft.pet != 1 {
							t.Error("battle did not bind the original training area and pet")
							return
						}
						entered = true
						w.aiBattleCommands(e)
						w.tryResolve(ft.room)
					}
					if train.wins > 0 && train.session.xp[0] > 0 {
						if e.assistTask != task || task.training != train || train.destination.goals != goals || train.session.fees != 0 ||
							w.marefiaSoloFeather(e, 13062, "0 2000 65 58") < 0 {
							t.Error("the settled win spent the return ticket or changed the original task")
							return
						}
						completed = true
						return
					}
				}
				t.Errorf("no positive settled character XP on the same task: entered=%t wins=%d xp=%d", entered, train.wins, train.session.xp[0])
			})
			if panics := w.Panics(); !completed || panics != 0 {
				t.Fatalf("training kit case missed its success exit: completed=%t World panics=%d", completed, panics)
			}
		})
	}
}

// Seed both pets one point before their first level. Real encounter settlement
// must advance each pet and the next non-combat tick must choose the other.
func TestCustomTrainingBattleRotation(t *testing.T) {
	w, db, game := trainingCampaignTestWorld(t)
	c := newChar(t, db, "custom-rotation", 100, 145, 632)
	c.Hometown, c.Elder, c.Level, c.Charm = 1, -1, 1, 100
	c.Vital, c.Str, c.Tgh, c.Dex = 100, 100, 100, 100
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.pets = &petBag{Ride: -1, Battle: -1}
		for i := range 2 {
			p := w.residentLevelOnePet(game.Battle.Enemies[1479], e.char.ID)
			p.Exp = game.Battle.NextLevelExp(1) - 1
			e.pets.Pets[i] = p
		}
		e.noenemy = 0
		task, result := w.startAssistTask(e, proto.AssistTaskControl{Action: "start", ID: trainingCampaignID, TrainGoals: []int{0, 2, 2, 0, 0, 0}})
		if task == nil {
			t.Error(result.Detail)
			return
		}
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		var fought [2]bool
		for range 400 {
			if task.state != "running" {
				break
			}
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
			if ft := e.fight; ft != nil {
				w.tickPlayerAssistTasks()
				if task.state != "running" || ft.pet < 0 || ft.pet > 1 || ft.pet != e.pets.Battle {
					t.Error("unexpected combat lineup", ft.pet, task.detail)
					return
				}
				fought[ft.pet] = true
				for _, enemy := range ft.b.F {
					if enemy != nil && enemy.Enemy() && enemy.Alive() {
						ft.cmd = &battle.Command{Kind: battle.Attack, Target: enemy.Slot}
						ft.petCmd = &battle.Command{Kind: battle.Attack, Target: enemy.Slot}
						w.tryResolve(ft.room)
						break
					}
				}
			}
		}
		if !fought[0] || !fought[1] || task.state != "done" || e.pets.Pets[0].Level < 2 || e.pets.Pets[1].Level < 2 {
			t.Error("rotation incomplete", task.state, task.detail, fought, e.pets.Pets[0].Level, e.pets.Pets[1].Level)
		}
	})
}
