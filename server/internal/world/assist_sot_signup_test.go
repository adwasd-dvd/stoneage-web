package world

import (
	"io"
	"log/slog"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/store"
)

func TestSOTTrained(t *testing.T) {
	for _, b := range []int{0, 1} {
		t.Run(strconv.Itoa(b), func(t *testing.T) { checkSOTSignupTrip(t, b, []string{"trained"}) })
	}
}

// These native starter rolls left the solo resident without field treatment
// after the D11 guard. Keep the independent random growth sample above.
func TestSOTTrainedGuard(t *testing.T) {
	for _, seed := range []uint64{6, 9, 10, 18, 36, 47} {
		t.Run(strconv.Itoa(int(seed)), func(t *testing.T) { checkSOTSignupTripAt(t, 1, []string{"trained"}, 0, seed) })
	}
}

func TestNorthCResident(t *testing.T) {
	for _, home := range []int{2006, 7407, 7119, 7203, 7305} {
		t.Run(strconv.Itoa(home), func(t *testing.T) { checkSOTSignupTripAt(t, 0, []string{"north", "northHeld"}, home) })
	}
}
func TestNorthDResident(t *testing.T) { checkSOTSignupTrip(t, 1, []string{"north"}) }
func TestSOTReturnD11(t *testing.T)   { checkSOTSignupTrip(t, 1, []string{"emergency", "home", "drift"}) }
func TestSOTDRegistration(t *testing.T) {
	checkSOTSignupTrip(t, 1, []string{"flight", "walk", "shop", "wild", "growth", "clinic", "pet-care", "hero-care"})
}
func TestSOTCRegistration(t *testing.T) {
	checkSOTSignupTrip(t, 0, []string{"flight", "walk", "wild", "growth", "reload", "katan", "sa"})
}
func checkSOTSignupTrip(t *testing.T, branch int, modes []string) {
	t.Helper()
	checkSOTSignupTripAt(t, branch, modes, 0)
}
func checkSOTSignupTripAt(t *testing.T, branch int, modes []string, home int, seeds ...uint64) {
	t.Helper()
	prizeID := [...]string{sotPrefix + "C-13", sotPrefix + "D-13"}[branch]

	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			g := testWorldGame(t)
			dir := t.TempDir()
			if strings.Contains(dir, "#") {
				t.Fatal("ambiguous SQLite path")
			}
			db, err := store.OpenSQLite(filepath.Join(dir, "signup.db"))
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
			var e *entity
			if mode == "trained" {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				w.EnableAIResidentExpeditions()
				e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1000, 33, 57)
				if len(seeds) > 0 {
					bd := w.game.Battle
					enemy := bd.Enemies[e.aiActor.starterPet]
					spec := battle.EnemySpec{Enemy: enemy, Temp: bd.Temps[enemy.TempNo], Level: 1}
					e.pets.Pets[e.pets.Battle] = petFromFighter(battle.NewEnemy(spec, battle.EnemySlot(0), bd.Skills, rand.New(rand.NewPCG(2429, seeds[0]))), e.char.ID)
				}
				pet := w.petAt(e, e.pets.Battle)
				if pet == nil {
					t.Fatal("starter")
				}
				for e.char.Level < 90 {
					if w.gainExp(e, g.Battle.NextLevelExp(e.char.Level)) != 1 {
						t.Fatal("level")
					}
				}
				for pet.Level < 90 {
					if w.petGainExp(e, pet, g.Battle.NextLevelExp(pet.Level)) != 1 {
						t.Fatal("pet level")
					}
				}
				pet.HP = w.petMaxHP(pet)
				t.Logf("native stats %d/%d/%d/%d pet %d hp=%d", e.char.Str, e.char.Tgh, e.char.Dex, e.char.Vital, pet.EnemyID, pet.HP)
			} else {
				e = arrivalHunter(t, w, arrivalTarget{floor: 1000, x: 33, y: 57})
			}
			if _, err := w.LoadAIResidentScripts(path); err != nil {
				t.Fatal(err)
			}
			if mode != "trained" {
				e.char.Level = 90
				e.char.Str, e.char.Tgh, e.char.Dex, e.char.Vital = 600, 600, 600, 600
			}
			e.char.HP, e.char.MP = w.maxHPMP(e)
			e.char.Gold = 50000
			e.setEventDone(4)
			items := []int{13061, 13041, 13042}
			if mode == "north" || mode == "northHeld" {
				items = []int{13041, 13042, 2448, 2474, 2415, abuWater}
				for _, n := range []int{2, 5, 9, 13, 38} {
					e.setEventDone(n)
				}
			} else if mode == "shop" {
				items = []int{13041, 13042}
			} else if mode != "walk" {
				items = append(items, 13070, 13070, 13072, 13062)
			}
			dragonItem := 0
			if branch == 0 && (mode == "north" || mode == "northHeld") {
				e.char.Hometown, e.char.Elder, e.char.SavePoints = 1, -1, 3
				if home != 2006 {
					for i, h := range g.Elders {
						if h.Floor == home {
							e.char.Elder = i
							break
						}
					}
				}
				if w.elderPos(e).Floor != home {
					t.Fatal("home", w.elderPos(e))
				}
				northDragonHandIn(t, w, e)
				if t.Failed() {
					return
				}
				for _, d := range dragonRewards {
					if w.hasItem(e, d.item) {
						dragonItem = d.item
					}
				}
				if dragonItem == 0 {
					t.Fatal("no dragon reward")
				}
				if mode == "northHeld" {
					items = append(items, 13061)
				}
			} else if branch == 0 {
				e.setEventDone(17)
				items = []int{13061, 13041, 13042}
				if mode == "flight" || mode == "reload" || mode == "trained" {
					items = append(items, 13072)
				} else if mode == "katan" {
					items = append(items, 13070)
				} else if mode == "sa" {
					items = append(items, 13061)
				}
			}
			if mode == "wild" {
				w.Rules.EncounterRate = 1
			}
			if mode == "growth" || mode == "clinic" || mode == "pet-care" || mode == "hero-care" {
				e.char.Str, e.char.Tgh, e.char.Dex, e.char.Vital = 140, 62, 90, 70
				e.char.HP, e.char.MP = w.maxHPMP(e)
				pet := w.petAt(e, e.pets.Battle)
				pet.Vital, pet.Str, pet.Dex = 9000, 13000, 7000
				if branch == 0 && mode == "growth" {
					// Carry a single dose for the character after the sixth guard.
					// The wounded pet must still receive free care at station nine.
					items = append(items, 1507)
				}
				if mode == "hero-care" || mode == "pet-care" {
					items = append(items, 1507, 1507)
				}
				pet.HP = w.petMaxHP(pet)
			}
			for _, id := range items {
				w.addItem(e.inv, w.newItem(g.Items[id]))
			}
			w.itemsChanged(e)
			r := e.aiActor.resident
			if mode == "flight" && branch == 1 {
				checkSOTRegistrationGuards(t, w, e)
			} else if mode == "flight" && branch == 0 {
				checkSOTCRegistration(t, w, e)
			}
			if mode == "north" || mode == "northHeld" {
				w.placeOnFloor(e, 10007, 37, 24, 0)
				r.abuVisit = abuPurchased
				if !walkAbu(t, w, e, abuToMarina) {
					t.Fatal("marina")
				}
				now = w.now()
				w.now = func() time.Time { return now }
				if branch == 1 {
					checkNorthSignupGuards(t, w, e)
				} else if mode == "north" {
					gold := e.char.Gold
					e.char.Gold = w.residentProtectedGold(e) + 1999
					if a, v := w.residentSOT(e); a.ID == sotApproachQuest || v > 0 {
						t.Fatal("insufficient reserve", a.ID, v)
					}
					e.char.Gold = gold
				}
				if a, v := w.residentSOT(e); v <= 0 || a.ID != sotApproachQuest {
					t.Fatal("no signup trip", a.ID, v)
				}
			}
			approached := false
			last := ""
			stage := 0
			if mode == "home" || mode == "drift" {
				w.addItem(e.inv, w.newItem(g.Items[2585]))
				if mode == "drift" {
					w.placeOnFloor(e, 10007, 26, 35, 0)
				} else {
					w.placeOnFloor(e, 2006, 19, 19, 0)
				}
				stage = 11
				r.defeats = 1
				if _, v := w.residentSOT(e); v > 0 {
					t.Fatal("after defeat")
				}
				r.defeats = 0
				if mode == "home" {
					saved := r.scriptExperience
					r.scriptExperience = map[string]residentScriptExperience{sotDReturnGate: {Until: now.Add(time.Hour)}}
					if _, v := w.residentSOT(e); v > 0 {
						t.Fatal("clinic loop")
					}
					r.scriptExperience = saved
				}
				if w.sotDWalkStart(e, sotDThieves) {
					t.Fatal("bypass")
				}
			}
			wins := 0
			wild := 0
			clinic, fieldCare := false, false
			freePetCare := false
			abuSpend := 0
			reloaded := map[int]bool{}
			for i := 0; i < 24000; i++ {
				now = now.Add(300 * time.Millisecond)
				e.stepTokens = StepBurst
				if branch == 0 && mode == "growth" && e.floor == 1205 {
					hp, _ := w.maxHPMP(e)
					pet := w.petAt(e, e.pets.Battle)
					if !clinic {
						t.Logf("clinic HP=%d/%d pet=%d/%d", e.char.HP, hp, pet.HP, w.petMaxHP(pet))
						if e.char.HP >= 0 && e.char.HP*10 < hp*9 || pet.HP*10 >= w.petMaxHP(pet)*9 {
							t.Fatal("expected only battle pet below bridge readiness")
						}
						clinic = true
					}
					freePetCare = pet.HP == w.petMaxHP(pet) && e.char.Gold == 50000
				}
				if e.fight != nil {
					if e.fight.room.npc == nil {
						wild++
					}
					if len(seeds) > 0 && stage == 11 && sotGuardian(e.fight.room.npc) {
						checkSOTFinisher(t, w, e)
					}
					resolveSOTFight(w, e, true)
					if e.fight != nil || r.defeats > 0 {
						t.Fatal("battle")
					}
					// Real damage varies with the starting pet. Seed additional
					// injuries only after native victory, never change the fight.
					if sotVictoryLanding(e) && stage == 11 {
						hp, _ := w.maxHPMP(e)
						wins++
						switch mode {
						case "emergency":
							if wins == 1 {
								e.char.HP = hp * 7 / 100
							}
						case "clinic":
							e.char.HP = min(e.char.HP, hp*75/100)
						case "hero-care":
							e.char.HP = min(e.char.HP, hp*60/100)
						case "pet-care":
							pet := w.petAt(e, e.pets.Battle)
							pet.HP = min(pet.HP, w.petMaxHP(pet)*60/100)
						}
					}
				}
				if a := e.assistTask; a != nil {
					if a.start.ID == clinicCareScript.ID {
						clinic = true
					}
					if a.start.ID == prizeID && e.floor == sotStops[branch][13].floor {
						// Simulate shutdown before the next resident tick, and a roster
						// pause on the same boundary. Neither may lose the claim marker.
						prize := runSOTPrize(t, w, e, mode != "flight" && mode != "shop")
						if mode == "shop" {
							w.removeAIActor(e.aiActor)
						}
						if stage != 13 || prize.enemy == 0 || !w.Flush(8*time.Second) {
							t.Fatal("prize")
						}
						nw := makeWorld()
						defer close(nw.saves)
						if err := nw.LoadAIActors(t.Context(), 1, 1); err != nil {
							t.Fatal(err)
						}
						p := nw.aiActors.profiles[aiCompanionProfiles]
						nw.startAIResident(p)
						if branch == 1 {
							checkDPrize(t, nw, p.entity, prize)
						} else {
							restored := p.entity
							if b, step := sotProgress(restored); b != 0 || step != 0 || restored.floor != 1000 || countItem(restored, 13061) != 0 || countItem(restored, prize.item) != 1 || restored.pets.Pets[prize.slot] == nil || restored.pets.Pets[prize.slot].EnemyID != prize.enemy {
								t.Fatal("C claim")
							}
						}
						if _, ok := p.resident.milestones[sotCompleted(branch)]; !ok {
							t.Fatal("missing completion on reload")
						}
						if mode == "wild" && wild == 0 {
							t.Fatal("no encounters")
						}
						for _, id := range []int{13041, 13042} {
							if countItem(p.entity, id) != 1 {
								t.Fatal("spent party feather")
							}
						}
						if (mode == "hero-care" || mode == "pet-care") && !fieldCare {
							t.Fatal("no field treatment at D11 landing")
						}

						if mode == "home" && (wins != 1 || !reloaded[11] || p.entity.char.Gold != 46000) || mode == "drift" && (wins != 0 || p.entity.char.Gold != 46000) || mode == "emergency" && (!clinic || wins != 2 || p.entity.char.Gold != 39955) {
							t.Fatal("wins", wins, clinic)
						}
						if branch == 1 && mode == "clinic" && !clinic {
							t.Fatal("clinic not exercised")
						}
						if mode == "reload" && (!reloaded[2] || !reloaded[11] || !reloaded[10402] || !reloaded[9] || !reloaded[13]) {
							t.Fatal("missing reload")
						}
						if branch == 0 {
							if (mode == "sa" || mode == "katan") && !reloaded[9] {
								t.Fatal("missed ninth detour checkpoint")
							}
							want, hotel, katan := 50000, 0, 0
							if mode == "north" {
								want -= 2000
							}
							if dragonItem != 0 && (!approached || !nw.hasItem(p.entity, dragonItem) || !nw.hasItem(p.entity, 2448) || !nw.hasItem(p.entity, 2415)) {
								t.Fatal("C lost reward")
							}
							switch mode {
							case "flight", "trained", "reload":
								want, hotel = 48000-abuSpend, 1
							case "katan":
								want, katan = 48000, 1
							}
							if p.entity.char.Gold != want || mode == "growth" && !freePetCare || countItem(p.entity, 13072) != hotel || countItem(p.entity, 13070) != katan || countItem(p.entity, 13061) != 0 {
								t.Fatalf("unexpected spend or unused flight gold=%d hotel=%d katan=%d sa=%d", p.entity.char.Gold, countItem(p.entity, 13072), countItem(p.entity, 13070), countItem(p.entity, 13061))
							}
						} else if mode == "shop" && p.entity.char.Gold != 40000 || mode == "flight" && p.entity.char.Gold != 40000 || mode == "walk" && p.entity.char.Gold != 42000 {
							t.Fatalf("unexpected remaining gold %d", p.entity.char.Gold)
						}
						if branch == 1 && mode == "north" && (!approached || p.entity.char.Gold != 40000 || !w.hasItem(p.entity, 2448) || !w.hasItem(p.entity, 2415)) {
							t.Fatal("north award", p.entity.char.Gold)
						}
						t.Logf("wild=%d", wild)
						return
					}
					if !residentPacesTask(e, a) {
						w.advanceAssistTask(e, a)
					}
				}
				// A hurt naturally trained resident may restock from the Abu
				// merchant while waiting for recovery. Audit those purchases
				// separately from the later feather order.
				before := e.char.Gold
				var bag inventory
				audit := branch == 0 && mode == "trained" && stage == 7 && e.floor == 10007
				if audit {
					bag = *e.inv
				}
				checkCare := (mode == "hero-care" || mode == "pet-care") && sotVictoryLanding(e) && w.belowEncounterHP(e, 65)
				doses := w.countItem(e, 1507)
				w.stepAIResident(e)
				if checkCare && w.countItem(e, 1507) < doses {
					if !sotVictoryLanding(e) || w.countItem(e, 1507) != doses-1 {
						t.Fatal("moved or spent extra medicine during care")
					}
					fieldCare = true
				}
				if audit && before > e.char.Gold {
					spent := before - e.char.Gold
					if !checkSOTAbuSpend(w, e, bag, spent) {
						t.Fatalf("unexplained Abu charge %d at %d,%d", spent, e.x, e.y)
					}
					abuSpend += spent
				}
				b, n := sotProgress(e)
				if b != branch || n < stage || n > stage+1 {
					t.Fatalf("stage %d -> %d", stage, n)
				}
				stage = n
				id := ""
				if a := e.assistTask; a != nil {
					id = a.start.ID
				} else if r.script != nil {
					id = r.script.entryID
				}
				landing := stage == 11 && e.floor == 10402 && e.x == 25 && e.y == 19
				key := stage
				if landing {
					key = 10402
				}
				flight := stage == 9 && e.floor == 1300 && e.x == 27 && e.y == 23 || stage == 13 && e.floor == 1000 && id == sotPrefix+"C-13"
				walk := (stage == 2 || stage == 11) && id == sotCWalks[stage] && (e.floor == 100 || landing)
				detour := stage == 9 && e.floor == 100 && (id == sotCSa || id == sotCKatan)
				walk = walk || detour
				back := mode == "home" && id == sotDReturnGate && e.floor == 10003
				if !reloaded[key] && (back || mode == "reload" && (flight || walk) || detour) {
					if back {
						if r.script == nil || w.questKnowledgeFor(e, r.script.questGuideID()) == nil {
							t.Fatal("no resident guide")
						}
					}
					if !landing && !flight {
						w.saveAIActor(e)
					}
					if !w.Flush(8 * time.Second) {
						t.Fatal("flush")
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
					p := w.aiActors.profiles[aiCompanionProfiles]
					cp := p.resident.scriptCheckpoint
					if (walk || back) && (cp == nil || cp.Program != id || cp.Floor != e.floor) {
						t.Fatalf("no station %d checkpoint", stage)
					}
					w.startAIResident(p)
					e = p.entity
					r = p.resident
					if back {
						if e == nil || !w.sotDWalkAllowed(e, id) || countItem(e, 2585) != 1 {
							t.Fatal("lost return stone")
						}
						reloaded[key] = true
						continue
					}
					if e == nil || !sotCHolds(e, stage) {
						t.Fatal("reload lost stone")
					}
					if walk {
						checkSOTCResumeGuards(t, w, e, cp, stage)
					} else if e.floor != sotStops[0][stage].floor || countItem(e, sotFlights[[2]int{0, stage}].single) != 0 {
						t.Fatal("flight was not saved")
					}
					reloaded[key] = true
					continue
				}
				if id == sotApproach {
					approached = true
				}
				if id != "" && id != last {
					t.Logf("step=%d stage=%d floor=%d at=%d,%d coins=%d %s", i, n, e.floor, e.x, e.y, e.char.Gold, id)
					last = id
					if id != sotApproach && !slices.Contains(sotCWalks[:], id) && id != sotCSa && id != sotCKatan && id != clinicCareScript.ID && !strings.HasPrefix(id, sotPrefix) && sotDWalkStep(id) == 0 && id != sotDFifth && id != sotDInside {
						break
					}
				}
			}
			t.Fatalf("stalled %d at %d %d,%d last=%s goal=%s hp=%d pet=%d ready=%t", stage, e.floor, e.x, e.y, r.lastScript, e.aiActor.goal, e.char.HP, w.petAt(e, e.pets.Battle).HP, w.sotBridgeCanPass(e))
		})
	}
}

func checkSOTRegistrationGuards(t *testing.T, w *World, e *entity) {
	t.Helper()
	r := e.aiActor.resident
	check := func(name string, want bool) {
		t.Helper()
		a, v := w.residentSOT(e)
		if (v > 0 && a.ID == sotDSignup) != want {
			t.Fatalf("%s registration %s value %g", name, a.ID, v)
		}
	}
	check("prepared", true)
	// A fully stocked bag must not bypass the native destination check.
	savedBag := *e.inv
	for range 2 {
		w.addItem(e.inv, w.newItem(w.game.Items[13061]))
	}
	check("stocked", true)
	original := w.game
	changed := *original
	changed.Items = maps.Clone(original.Items)
	feather := *original.Items[13061]
	feather.Argument = "0 1000 92 98"
	changed.Items[13061] = &feather
	w.game = &changed
	check("changed landing", false)
	w.game = original
	*e.inv = savedBag
	e.setEventDone(17)
	check("not D", false)
	e.clearEvent(17)
	saved := e.char.Gold
	e.char.Gold = w.residentProtectedGold(e) + 5*sotReturnPrice - 1
	check("cash reserve", false)
	slot := w.addItem(e.inv, w.newItem(w.game.Items[13062]))
	check("extra carried single", true)
	e.inv[slot] = nil
	e.char.Gold++
	check("exact budget", true)
	r.credit.Principal++
	check("loan", false)
	r.credit.Principal--
	e.char.Gold = saved
	w.aiActors.activeScriptTrials = 6
	check("full", false)
	w.aiActors.activeScriptTrials = 0
	w.aiActors.nextSOTSignup = w.now().Add(time.Minute)
	check("previous registration", false)
	w.aiActors.nextSOTSignup = time.Time{}
	r.lastScript, r.lastScriptUntil = sotDSignup, w.now().Add(time.Minute)
	check("retry", false)
	r.lastScript, r.lastScriptUntil = "", time.Time{}
	r.scriptCheckpoint = &scriptCheckpoint{Program: sotDMine}
	check("suspended walk", false)
	r.scriptCheckpoint = nil
	old := w.aiActors.scripts[sotDGate]
	delete(w.aiActors.scripts, sotDGate)
	check("missing guard approach", false)
	w.aiActors.scripts[sotDGate] = old
	pet := w.petAt(e, e.pets.Battle)
	hp := pet.HP
	pet.HP = 1
	check("injury", false)
	pet.HP = hp
	pets := e.pets.Pets
	for i := range e.pets.Pets {
		if e.pets.Pets[i] == nil {
			e.pets.Pets[i] = pet
		}
	}
	check("pet capacity", false)
	e.pets.Pets = pets
	bag := *e.inv
	for w.freeBagSlots(e) > 1 {
		if w.addItem(e.inv, w.newItem(w.game.Items[13041])) < 0 {
			t.Fatal("bag")
		}
	}
	check("bag", false)
	*e.inv = bag
	check("restored", true)
	w.awardResidentMilestone(e, sotDCompleted, 0)
	check("already completed", false)
	delete(r.milestones, sotDCompleted)
	check("fresh trip", true)
}

func checkSOTCRegistration(t *testing.T, w *World, e *entity) {
	t.Helper()
	check := func(name string, want bool) {
		t.Helper()
		a, v := w.residentSOT(e)
		if (v > 0 && a.ID == sotCSignup) != want {
			t.Fatalf("C %s: %s value %g", name, a.ID, v)
		}
	}
	check("ready", true)
	slot := w.sotFeather(e, sotFlights[[2]int{0, 13}])
	feather := e.inv[slot]
	e.inv[slot] = nil
	check("party ticket only", false)
	e.inv[slot] = feather
	enter := w.aiActors.scripts[sotEleventhWalk]
	delete(w.aiActors.scripts, sotEleventhWalk)
	check("well missing", false)
	w.aiActors.scripts[sotEleventhWalk] = enter
	w.awardResidentMilestone(e, sotCCompleted, 0)
	check("already claimed", false)
	delete(e.aiActor.resident.milestones, sotCCompleted)
	check("restored", true)
}

func checkSOTCResumeGuards(t *testing.T, w *World, e *entity, cp *scriptCheckpoint, stage int) {
	t.Helper()
	if !sotWalkCheckpoint(cp) || w.residentSOTCheckpointProblem(e, cp) != "" {
		t.Fatal("unusable C checkpoint")
	}
	original := *e.inv
	for slot, it := range e.inv {
		if it != nil && it.ID == 2574+stage {
			e.inv[slot] = nil
		}
	}
	if w.residentSOTCheckpointProblem(e, cp) == "" {
		t.Fatal("resumed without stone")
	}
	*e.inv = original
	if stage != 11 {
		return
	}
	if cp.Assist == nil {
		t.Fatal("missing gate cursor")
	}
	r := e.aiActor.resident
	reject := func(label string, c scriptCheckpoint) {
		t.Helper()
		r.scriptCheckpoint = &c
		if w.resumeResidentScript(e) || r.scriptCheckpoint != nil || e.assistTask != nil || r.sharedAssist != nil || !sotCHolds(e, 11) {
			t.Fatal(label)
		}
	}
	bad := *cp
	cursor := *cp.Assist
	cursor.RouteHash = "stale"
	bad.Assist = &cursor
	reject("stale route", bad)
	n := w.sotWellGate(e)
	saved := n.npc
	changed := *saved
	changed.Arg = "MONEY:10|" + saved.Arg
	n.npc = &changed
	defer func() { n.npc = saved }()
	reject("paid well", *cp)
	r.scriptCheckpoint = cp
}

func TestSOTClinicQuote(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e := arrivalHunter(t, w, arrivalTarget{floor: 1205, x: 13, y: 8})
		e.char.Level = 90
		e.setEventDone(17)
		w.addItem(e.inv, w.newItem(g.Items[2583]))
		w.itemsChanged(e)
		hp, mp := w.maxHPMP(e)
		e.char.HP, e.char.MP = hp*8/10, mp
		e.char.Gold = 5000
		n := w.sotCClinicNurse()
		if n == nil {
			t.Error("nurse")
			return
		}
		// A second healer in range must never receive the approved payment.
		other := *n
		data := *n.npc
		data.Args = []string{"10", "3", "3", "2"}
		other.npc, other.id, other.x = &data, -1505, 14
		w.floors[1205][other.id] = &other
		defer delete(w.floors[1205], other.id)
		e.aiActor.resident.credit.Principal = 4900
		if health, _ := w.sotCTreatment(e, n); health {
			t.Error("borrowed funds")
		}
		pet := w.petAt(e, e.pets.Battle)
		pet.HP = w.petMaxHP(pet) / 2
		e.char.HP = hp * 95 / 100
		if !w.stepSOTCClinic(e) || e.char.Gold != 5000 || pet.HP != w.petMaxHP(pet) || e.char.HP != hp*95/100 {
			t.Error("free pet recovery")
		}
		e.char.HP = hp * 8 / 10
		e.aiActor.resident.credit.Principal = 0
		if !w.stepSOTCClinic(e) || e.char.Gold != 4865 || e.char.HP != -1 || !sotCHolds(e, 9) {
			t.Errorf("treatment gold=%d hp=%d/%d", e.char.Gold, e.char.HP, hp)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("clinic")
	}
}

func checkSOTAbuSpend(w *World, e *entity, bag inventory, spent int) bool {
	previous := &entity{inv: &bag}
	for _, n := range w.floors[10007] {
		if n.npc == nil || n.npc.Function != "ItemShop" || n.name != "阿布之泉的卖水人" || chebyshev(e, n) > 2 {
			continue
		}
		total := 0
		for _, g := range w.buyerShopGoods(e, n) {
			if g.def != nil {
				total += max(0, countItem(e, g.def.ID)-countItem(previous, g.def.ID)) * g.price
			}
		}
		if total == spent {
			return true
		}
	}
	return false
}

func checkSOTFinisher(t *testing.T, w *World, e *entity) {
	t.Helper()
	guarded := false
	for turns := 0; turns < 100 && e.fight != nil; turns++ {
		ft := e.fight
		w.aiBattleCommands(e)
		if ft.cmd != nil && ft.cmd.Kind == battle.Guard && ft.petCmd != nil && ft.petCmd.Kind == battle.Attack {
			target := ft.petCmd.Target
			if target >= 0 && w.guardSOTFinisher(e, ft, target) {
				guarded = true
				slot := w.addItem(e.inv, w.newItem(w.game.Items[1507]))
				if slot < 0 || w.guardSOTFinisher(e, ft, target) {
					t.Fatal("has medicine")
				}
				e.inv[slot] = nil
				turn := ft.b.Turn
				ft.b.Turn = 2*len(sotBattle.foes) + 1
				if w.guardSOTFinisher(e, ft, target) {
					t.Fatal("unbounded guard")
				}
				ft.b.Turn = turn
			}
		}
		w.tryResolve(ft.room)
	}
	if !guarded || !sotVictoryLanding(e) || w.belowEncounterHP(e, 65) {
		t.Fatal("failed guard", guarded, e.floor, e.char.HP)
	}
}
