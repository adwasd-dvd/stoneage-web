package world

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestResidentMarefiaArrival(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	scripts, err := activities.LoadScripts(path)
	if err != nil {
		t.Fatal(err)
	}
	scripts = (&World{game: testWorldGame(t)}).withMineScenery(withKinzoScenery(withBlueScenery(scripts)))
	scripts = (&World{game: testWorldGame(t)}).withKatanScenery(scripts)
	scripts = withKakScenery(scripts)
	scripts = (&World{game: testWorldGame(t)}).withSamugirScenery(scripts)
	scripts = (&World{game: testWorldGame(t)}).withKelFromCamp(scripts)
	levels := map[string]int{mmKelFromCamp: 20, mmSamugir: 10, mmKakUru: 15, mmKakDodo: 15, mmKakBridge: 15, "mm-katan-15": 15, "mm-blue-45": 45, "mm-mine-70": 70, "mm-kinzo-35": 35, "mm-kinzo-40": 40}
	for id, c := range sceneryCases {
		levels[id] = c.level
	}
	for _, s := range scripts {
		level, ok := levels[s.ID]
		if !ok {
			continue
		}
		delete(levels, s.ID)
		kak := level == 15 && s.ID != katanSceneryID
		for _, mode := range []string{"direct", "shared", "offer"} {
			t.Run(s.ID+"/"+mode, func(t *testing.T) {
				w, db, _ := setup(t)
				var key string
				var owner int64
				w.Do(func() {
					e := contractTestResident(t, w, s.Floor, s.Anchor[0], s.Anchor[1])
					prepareSharedAssistResident(w, e)
					key, owner = e.aiActor.key, e.char.ID
					e.char.Level = 90
					if level == 45 || level == 65 {
						e.setEventDone(4)
					}
					e.char.HP, _ = w.maxHPMP(e)
					pet := w.petFromEnemy(w.game.Battle.Enemies[1479])
					pet.Owner, pet.Level, pet.LimitLevel = owner, level, level
					if kak || level == 65 || level == 75 {
						pet.TempNo = 401
					}
					pet.HP = w.petMaxHP(pet)
					e.pets.Pets[2] = pet
					if s.ID == katanSceneryID || level == 70 {
						bp := w.petFromEnemy(w.game.Battle.Enemies[1481])
						bp.Owner, bp.Level, bp.VariableAI = owner, 80, 10000
						bp.HP = w.petMaxHP(bp)
						e.pets.Pets[0], e.pets.Battle = bp, 0
					}
					fights := 0
					resolveGuard := func() {
						if (s.ID == katanSceneryID || level == 70) && e.fight != nil {
							fights++
							if e.fight.pet != 0 || e.aiActor.inSceneryBattle {
								t.Errorf("guard pet=%d or retained entry flag", e.fight.pet)
							}
							room := e.fight.room
							for i, f := range e.fight.b.F {
								if i >= 10 && f != nil {
									f.HP = 0
								}
							}
							w.aiBattleCommands(e)
							if e.fight != nil {
								w.tryResolve(room)
							}
						}
					}
					if _, err := w.LoadAIResidentScripts(path); err != nil {
						t.Error(err)
						return
					}
					now, clock := w.now(), w.now
					w.now = func() time.Time { return now }
					defer func() { w.now = clock }()
					w.aiActors.adaptiveTraining = true
					r := e.aiActor.resident
					if mode != "direct" {
						if mode == "offer" {
							e.char.HP, e.char.MP = w.maxHPMP(e)
							if kak {
								pet.TempNo = 718
								if w.residentScriptReady(e, w.aiActors.scripts[s.ID]) {
									t.Error("first generation selected second generation trip")
								}
								pet.TempNo = 401
							} else if level == 10 || level == 15 || level == 25 {
								pet.TempNo = 401
								if w.residentScriptReady(e, w.aiActors.scripts[s.ID]) {
									t.Error("second generation should not use this first-generation route")
								}
								pet.TempNo = 718
							}
							program, value := w.residentScriptOffer(e, w.residentDecisionState(e))
							if program == nil {
								t.Error("no offer")
								return
							}
							if program.ID != s.ID {
								t.Errorf("offered %s score %.2f, want %s", program.Title, value, s.ID)
								return
							}
							if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: program.ID}) || r.sharedAssist == nil {
								t.Error("not dispatched to shared assistant")
								return
							}
						} else if !w.startResidentSharedAssist(e, s.ID, s.Title) {
							t.Error("shared start failed")
							return
						}
						for i := 0; i < 4000 && r.sharedAssist != nil; i++ {
							now = now.Add(200 * time.Millisecond)
							e.stepTokens = StepBurst
							w.tickPlayerAssistTasks()
							resolveGuard()
							w.stepResidentSharedAssist(e)
						}
					} else {
						if msg := w.assignResidentScript(e, s.ID); r.script == nil {
							t.Error(msg)
							return
						}
						for i := 0; i < 4000 && r.script != nil; i++ {
							now = now.Add(200 * time.Millisecond)
							e.stepTokens = StepBurst
							w.stepResidentScript(e)
							resolveGuard()
						}
					}
					if (s.ID == katanSceneryID || level == 70) && fights != 1 {
						t.Errorf("guard battles=%d battle=%d ride=%d ready=%v hp=%d", fights, e.pets.Battle, e.pets.Ride, w.residentReadyForSea(e), e.char.HP)
					}
					if r.sharedAssist != nil || r.script != nil || e.floor != s.Contract.Produces.At.Floor || e.pets.Pets[2] != pet || pet.Owner != owner || e.window != nil || pet.LimitLevel != min(level+5, 79) {
						t.Errorf("arrival %d (%d,%d) cap=%d owner=%t last=%+v", e.floor, e.x, e.y, pet.LimitLevel, owner == pet.Owner, e.aiActor.history[len(e.aiActor.history)-1])
					}
					for _, o := range w.floors[e.floor] {
						if o.ground != nil && o.ground.pet == pet {
							t.Error("MM left on ground")
						}
					}
					if level == 65 && w.countItem(e, 19688) != 3 {
						t.Error("missing flowers")
					}
					kind := "脚本结束"
					if mode != "direct" {
						kind = "辅助完成"
					}
					hits := 0
					for _, h := range e.aiActor.history {
						if h.Kind == kind && strings.Contains(h.Text, s.Title) && strings.Contains(h.Text, fmt.Sprintf("上限升至 %d 级", min(level+5, 79))) {
							hits++
						}
					}
					if hits != 1 {
						t.Errorf("expected one cap result, got %d: %+v", hits, e.aiActor.history)
					}
				})
				if !w.Flush(5 * time.Second) {
					t.Fatal("flush")
				}
				raw, err := db.GetKV(t.Context(), key)
				var saved store.Character
				if err != nil || json.Unmarshal([]byte(raw), &saved) != nil {
					t.Fatal("missing saved profile")
				}
				pet := parsePets(saved.Pets).Pets[2]
				if pet == nil || pet.Owner != owner || pet.LimitLevel != min(level+5, 79) {
					t.Error("reloaded pet or cap mismatch")
				}
			})
		}
	}
	if len(levels) != 0 {
		t.Fatalf("missing %v", levels)
	}
}

func TestResidentMarefiaArrivalGuards(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e := contractTestResident(t, w, 30703, 40, 33)
		prepareSharedAssistResident(w, e)
		e.char.Level = 90
		e.char.HP, _ = w.maxHPMP(e)
		p := w.petFromEnemy(w.game.Battle.Enemies[1479])
		p.Owner, p.Level, p.LimitLevel = e.char.ID, 65, 65
		p.HP = w.petMaxHP(p)
		e.pets.Pets[2] = p
		s := &activities.Script{ID: "s2-8dcb8360e7ed"}
		w.importedAssistRoutes = map[string]residentTrainingDestination{s.ID: {program: s, floor: e.floor, anchor: aiWaypoint{x: e.x, y: e.y}}}
		check := func(name string) {
			t.Helper()
			before := e.pets.String()
			if msg, raised := w.residentSceneryArrival(e, s, 65); raised || e.pets.String() != before || w.countItem(e, 19688) != 0 || e.window != nil || e.pets.Pets[2] != p {
				t.Errorf("%s: unexpected interaction %q", name, msg)
			}
		}
		p.Owner++
		check("other owner")
		p.Owner--
		p.Away = true
		check("away")
		p.Away = false
		p.Guard = true
		check("guard")
		p.Guard = false
		p.FreeName = "*绑定"
		check("bound")
		p.FreeName = ""
		e.pets.Ride = 2
		check("mount")
		e.pets.Ride = -1
		p.Level--
		check("not capped")
		p.Level++
		e.x++
		check("off target")
		e.x--
		e.char.Level = 30
		check("pickup not permitted")
		e.char.Level = 90
		for i := data.EquipSlots; i < data.ItemSlots-2; i++ {
			e.inv[i] = &Item{ID: 1500}
		}
		check("two slots")
		e.inv[data.ItemSlots-3] = nil
		var crowd []*entity
		for range 81 {
			crowd = append(crowd, w.putGround(e.floor, e.x, e.y, "gold", "", 0, &ground{gold: 1}))
		}
		check("crowded destination")
		for _, o := range crowd {
			w.removeGround(o)
		}
		e.char.HP = 0
		check("knocked out")
		hp, _ := w.maxHPMP(e)
		e.char.HP = hp - 1
		e.inv[data.ItemSlots-1] = w.newItem(w.game.Items[1500])
		w.useRecoveryField(e, e, data.ItemSlots-1, w.game.Items[1500], nil)
		if e.char.HP != -1 || w.freeBagSlots(e) != 3 {
			t.Errorf("native full recovery: HP=%d free=%d", e.char.HP, w.freeBagSlots(e))
			return
		}
		before := e.aiActor.char.Items
		if msg, ok := w.residentSceneryArrival(e, s, 65); !ok || p.LimitLevel != 70 || w.countItem(e, 19688) != 3 {
			t.Errorf("three slots: %s", msg)
		}
		if e.aiActor.char.Items != before || e.aiActor.inSceneryTalk {
			t.Error("saved partial flower grant or held save guard")
		}
		e.inv = &inventory{}
		check("already raised")
	})
}

func TestResidentMarefiaOfferRechecksAtDispatch(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	w, _, _ := setup(t)
	w.Do(func() {
		e := contractTestResident(t, w, 30301, 23, 34)
		prepareSharedAssistResident(w, e)
		e.char.Level = 90
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.adaptiveTraining = true
		p := w.petFromEnemy(w.game.Battle.Enemies[1479])
		p.Owner, p.Level, p.LimitLevel = e.char.ID, 65, 65
		p.HP = w.petMaxHP(p)
		e.pets.Pets[2] = p
		// A busy departure village does not imply a crowded destination.
		for range 81 {
			w.putGround(e.floor, e.x, e.y, "gold", "", 0, &ground{gold: 1})
		}
		if w.petDropBlock(e, 2) == "" {
			t.Error("crowd fixture ineffective")
		}
		// A level-65 spirit does not satisfy the owner's adult gate.
		if w.residentScriptReady(e, w.aiActors.scripts[mmDoor]) {
			t.Error("door offered before adult rite")
		}
		e.setEventDone(4)
		s, _ := w.residentScriptOffer(e, w.residentDecisionState(e))
		if s == nil || s.ID != mmDoor {
			t.Error("missing initial offer")
			return
		}
		check := func(why string) {
			t.Helper()
			if w.residentScriptReady(e, s) {
				t.Errorf("%s: still ready", why)
			}
			if offer, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); offer != nil && sceneryLevel(offer.ID) != 0 {
				t.Errorf("%s: wrong offer %s", why, offer.ID)
			}
			if w.runResidentScoredAction(e, residentBid{Goal: "script", Script: s.ID}) || e.aiActor.resident.sharedAssist != nil || e.aiActor.resident.script != nil {
				t.Errorf("%s: stale dispatch", why)
			}
		}
		e.pets.Pets[2] = nil
		check("missing")
		e.pets.Pets[2] = p
		p.Level--
		check("too young")
		p.Level++
		p.LimitLevel = 70
		check("already raised")
		p.LimitLevel = 65
		p.Owner++
		check("not owned")
		p.Owner--
		e.pets.Ride = 2
		check("mounted")
		e.pets.Ride = -1
		for i := data.EquipSlots; i < data.ItemSlots-2; i++ {
			e.inv[i] = &Item{ID: 1500}
		}
		check("only two free")
		e.inv[data.ItemSlots-3] = nil
		if !w.residentScriptReady(e, s) {
			t.Error("three free slots should be enough")
		}
	})
}

func TestResidentMarefiaSamugirRetry(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	for _, mode := range []string{"direct", "shared", "blocked", "changed"} {
		t.Run(mode, func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				e := contractTestResident(t, w, 100, 365, 440)
				prepareSharedAssistResident(w, e)
				e.char.Level = 90
				e.char.HP, e.char.MP = w.maxHPMP(e)
				pet := w.petFromEnemy(g.Battle.Enemies[1479])
				pet.Owner, pet.Level, pet.LimitLevel = e.char.ID, 10, 10
				pet.HP = w.petMaxHP(pet)
				e.pets.Pets[2] = pet
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				w.aiActors.adaptiveTraining = true
				p := w.aiActors.scripts[mmSamugir]
				r := e.aiActor.resident
				if mode == "direct" {
					if msg := w.assignResidentScript(e, p.ID); r.script == nil {
						t.Error(msg)
						return
					}
				} else if !w.startResidentSharedAssist(e, p.ID, p.Title) {
					t.Error("could not start")
					return
				}
				now, clock := w.now(), w.now
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				var crowd []*entity
				attempts := 0
				for i := 0; i < 1800 && (r.sharedAssist != nil || r.script != nil); i++ {
					now = now.Add(200 * time.Millisecond)
					e.stepTokens = StepBurst
					w.tickPlayerAssistTasks()
					if e.floor == 1000 && e.x == 56 && e.y == 109 && crowd == nil {
						for _, m := range MOVE {
							crowd = append(crowd, w.putGround(e.floor, e.x+m[0], e.y+m[1], "gold", "", 0, &ground{gold: 1}))
						}
					}
					var talk *sceneryTalk
					if mode == "direct" {
						talk = &r.script.samugir
						w.stepResidentScript(e)
					} else {
						talk = &r.sharedAssist.samugir
						w.stepResidentSharedAssist(e)
					}
					if talk.tries > attempts {
						attempts = talk.tries
						if attempts == 1 {
							if len(crowd) == 0 || pet.LimitLevel != 10 || r.script == nil && r.sharedAssist == nil {
								t.Error("first blocked drop should keep pending")
								return
							}
							if mode != "blocked" {
								for _, o := range crowd {
									w.removeGround(o)
								}
							}
							if mode == "shared" {
								// The first draw chooses the injury line, the second the actual cap.
								pet.HP = 1
								for seed := uint64(1); seed < 200; seed++ {
									rng := rand.New(rand.NewPCG(seed, 2092))
									if rng.IntN(2) == 1 && rng.IntN(2) == 0 {
										w.rnd = rand.New(rand.NewPCG(seed, 2092))
										break
									}
								}
							}
							if mode == "changed" {
								replacement := *pet
								e.pets.Pets[2] = &replacement
							}
						}
					}
				}
				if attempts == 0 || r.sharedAssist != nil || r.script != nil {
					t.Error("no bounded result", attempts)
					return
				}
				success := mode == "direct" || mode == "shared"
				if (pet.LimitLevel == 15) != success || !success && e.pets.Pets[2].LimitLevel != 10 || mode == "blocked" && attempts != 6 || mode == "shared" && attempts != 3 {
					t.Error("unexpected retry", attempts, pet.LimitLevel)
				}
				hits := 0
				for _, h := range e.aiActor.history {
					if !strings.Contains(h.Text, p.Title) {
						continue
					}
					switch h.Kind {
					case "辅助完成", "辅助结束", "脚本结束":
						hits++
						if success != strings.Contains(h.Text, "上限升至 15") || !success && h.Kind == "辅助完成" {
							t.Error("wrong completion receipt", h.Kind, h.Text)
						}
					}
				}
				if hits != 1 {
					t.Error("terminal receipts", hits)
				}
			})
		})
	}
}

// Stage only the direct interpreter's last instruction. The shared
// controller covers the actual journey, battle and delayed observation.
func TestResidentMarefiaDirectCrowd(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	w, _, g := setup(t)
	w.Do(func() {
		e := contractTestResident(t, w, 100, 365, 440)
		prepareSharedAssistResident(w, e)
		e.char.Level = 90
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pet := w.petFromEnemy(g.Battle.Enemies[1479])
		pet.Owner, pet.Level, pet.LimitLevel = e.char.ID, 15, 15
		pet.HP = w.petMaxHP(pet)
		e.pets.Pets[2] = pet
		bp := w.petFromEnemy(g.Battle.Enemies[1481])
		bp.Owner, bp.Level, bp.VariableAI = e.char.ID, 80, 10000
		bp.HP = w.petMaxHP(bp)
		e.pets.Pets[0], e.pets.Battle = bp, 0
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		r := e.aiActor.resident
		if msg := w.assignResidentScript(e, mmKatanFromCamp); r.script == nil {
			t.Error(msg)
			return
		}
		w.placeOnFloor(e, 1400, 72, 107, 0)
		r.script.pc = len(r.script.script.Code)
		r.script.observedFloor = e.floor
		for range 81 {
			w.putGround(1400, 72, 107, "gold", "", 0, &ground{gold: 1})
		}
		start := w.now()
		for range sceneryCrowdLimit {
			if !w.stepResidentScript(e) {
				t.Error("released before final observation")
				return
			}
		}
		if r.script != nil || pet.LimitLevel != 15 || e.aiActor.nextStep.Before(start.Add(sceneryLastObservation)) {
			t.Error("direct timeout lost last observation")
		}
	})
}
