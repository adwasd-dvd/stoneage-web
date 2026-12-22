package world

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentMarefiaAirport(t *testing.T) {
	for _, tc := range []struct {
		start      int
		disconnect bool
		resume     bool
		full       bool
		empty      bool
	}{{start: 6000}, {start: 5000}, {start: 2006}, {start: 6000, disconnect: true}, {start: 2006, resume: true}, {start: 2006, resume: true, empty: true}, {start: 2006, resume: true, full: true}} {
		start := tc.start
		t.Run(fmt.Sprint(start, "-disconnect-", tc.disconnect, "-resume-", tc.resume, "-full-", tc.full, "-empty-", tc.empty), func(t *testing.T) {
			w, db, g := setup(t)
			loadSealLibrary(t, w, true)
			landingCash := 49000
			feather, medicine := 0, 0
			if start != 6000 && !tc.full {
				medicine = 2
				if tc.empty {
					medicine = 12
				}
				if !tc.resume {
					feather = 1
				}
				landingCash -= feather*2000 + medicine*75
			}
			w.Do(func() {
				now, clock := w.now(), w.now
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				w.rnd = rand.New(rand.NewPCG(2087, 1))
				p := w.aiActors.profiles[aiCompanionProfiles]
				for _, o := range w.aiActors.profiles {
					o.suspended = true
				}
				p.suspended = false
				w.aiActors.adaptiveTraining = true
				x, y := 40, 79
				if start == 2006 {
					x, y = 20, 16
				}
				if start == 5000 {
					x, y = 45, 53
				}
				e := w.placeAIActor(p, start, x, y)
				prepareSharedAssistResident(w, e)
				e.char.Level, e.char.Gold, e.char.Charm, e.char.Points = 90, 50000, 100, 0
				e.char.HP, e.char.MP = w.maxHPMP(e)
				for j := 0; !tc.empty && j < 10; j++ {
					w.addItem(e.inv, w.newItem(g.Items[1506]))
				}
				if start == 2006 {
					w.addItem(e.inv, w.newItem(g.Items[13065]))
				}
				e.setEventDone(4)
				e.setEventDone(69)
				e.setEventDone(70)
				w.addItem(e.inv, w.newItem(g.Items[19624]))
				e.pets = parsePets("")
				v := petFromFighter(enemyFighter(w, g.Battle.Enemies[1], 80, 10), e.char.ID)
				v.HP, v.VariableAI = w.petMaxHP(v), 10000
				e.pets.Pets[2], e.pets.Battle = v, 2
				m := w.petFromEnemy(g.Battle.Enemies[1479])
				m.bindMarefiaOwner(e.char.ID)
				m.Level, m.LimitLevel, m.VariableAI = 25, 25, 10000
				m.HP = w.petMaxHP(m)
				e.pets.Pets[0] = m
				w.publishPets(e)
				if tc.resume {
					e.noenemy = 0
					e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 90, 65, 60, 40
					e.char.HP, e.char.MP = w.maxHPMP(e)
					for range 28 {
						w.petLevelUp(m)
					}
					m.HP = w.petMaxHP(m)
					m.Level, m.LimitLevel = 29, 30
					w.Rules.ShareExp, w.Rules.EncounterRate = true, 1
					if w.importedAssistRoutes[mmPoruReturn].script == nil {
						t.Error("no return walk")
						return
					}
					id, hint := w.marefiaJourney(e)
					if id != "" || !strings.Contains(hint, "13065") || tc.empty && !strings.Contains(hint, "900 石币") {
						t.Error("missing handoff", id, hint)
					}
					if pick, leg := w.residentMarefiaLeg(e); pick != m || leg != mmAirportFeather {
						t.Error("missing return", leg)
						return
					}
				}
				if tc.resume {
					ticket := w.airportFeatherSlot(e)
					bid := residentBid{Goal: "pet", trainee: m, marefiaLeg: mmAirportFeather, practiceFeather: e.inv[ticket]}
					refuse := func(why string) {
						if w.takeResidentMarefiaLeg(e, bid) || e.floor != start || e.inv[ticket] != bid.practiceFeather {
							t.Error("spent stale feather", why)
						}
					}
					m.TempNo = transPetRebl2
					refuse("second generation")
					m.TempNo = transPetRebel
					m.Level = 30
					refuse("already capped")
					m.Level = 29
					e.char.Gold = 1000
					refuse("protected cash")
					e.char.Gold = 50000
					bag := e.inv
					e.inv = &inventory{}
					e.inv[ticket] = bid.practiceFeather
					w.addItem(e.inv, w.newItem(g.Items[19624]))
					e.char.Gold = 1899
					refuse("no recovery and cannot afford restocking plus fare")
					e.char.Gold = 50000
					route := w.importedAssistRoutes[flightStop]
					delete(w.importedAssistRoutes, flightStop)
					refuse("no recovery route")
					w.importedAssistRoutes[flightStop] = route
					e.inv = bag
					if k := w.sceneryKnowledge(e, mmAirportWalk); k == nil || k.Phase != "raised" || !strings.Contains(k.Next, "13065") || !strings.Contains(w.residentMarefiaPlan(e), "13065") {
						t.Error("missing knowledge", k)
					}
				}
				if tc.full {
					for w.freeBagSlots(e) > 0 {
						if w.addItem(e.inv, w.newItem(g.Items[1238])) < 0 {
							t.Error("pack")
							return
						}
					}
					if _, leg := w.residentMarefiaLeg(e); leg != "" {
						t.Error("full departure", leg)
					}
					if _, hint := w.marefiaJourney(e); !strings.Contains(hint, "背包") {
						t.Error("full hint", hint)
					}
				}
				plane, _ := w.mirandaPlane()
				r := p.resident
				if start == 6000 {
					checkAirportBoarding(t, w, e, plane, m)
					other := *m
					other.Level, other.LimitLevel = 30, 30
					e.pets.Pets[1] = &other
					if pet, leg := w.residentMarefiaLeg(e); pet != m || leg != mmAirportFare {
						t.Error("unrelated capped MM blocked airport", leg)
					}
					e.pets.Pets[1] = nil
				}
				if start == 2006 {
					i := w.airportFeatherSlot(e)
					if i < 0 {
						t.Error("missing feather")
						return
					}
					b := residentBid{Goal: "pet", trainee: m, marefiaLeg: mmAirportFeather, practiceFeather: e.inv[i]}
					e.inv[i] = w.newItem(g.Items[13065])
					if w.takeResidentMarefiaLeg(e, b) || e.floor != start {
						t.Error("swapped ticket")
					}
				}
				sold := false
				last := -1
				for i := 0; i < 2300 && (m.LimitLevel == 25 || tc.resume); i++ {
					if tc.resume && e.fight != nil {
						room := e.fight.room
						for j := 0; j < 80 && e.fight != nil; j++ {
							w.aiBattleCommands(e)
							if e.fight != nil {
								w.tryResolve(room)
							}
						}
					}
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if last != e.floor {
						_, leg := w.residentMarefiaLeg(e)
						t.Log(start, i, e.floor, e.x, e.y, e.char.Gold, leg, p.goal, r.intent.Goal, r.intent.Reason, e.party != nil)
						if tc.full && last == fishingCircuit.marketFloor && e.floor == fishingVillage {
							if e.char.Gold != 54350 || w.countItem(e, 1238) != residentMeatReserve || !w.hasItem(e, 13065) || !w.hasItem(e, 19624) {
								t.Error("market receipt", e.char.Gold, w.countItem(e, 1238))
							}
							sold = true
						}
						last = e.floor
					}
					w.tickBuses()
					w.tickPlayerAssistTasks()
					w.stepAIActors(now, true, false, false)
					if tc.full && e.floor == 5000 && last == fishingVillage {
						if !sold || e.char.Gold <= 50000 || w.freeBagSlots(e) < 2 || !w.hasItem(e, 19624) {
							t.Error("no sale", e.char.Gold, w.freeBagSlots(e))
						}
						landingCash = e.char.Gold - 1000
					}
					if tc.resume && e.floor == 5540 && e.pets.Battle == 0 {
						if e.char.Gold != landingCash || w.countItem(e, 1501) != medicine || m.LimitLevel != 30 || m.Level != 29 || w.hasItem(e, 13065) || max(abs(e.x-226), abs(e.y-430)) > 10 {
							t.Error("wrong return", e.char.Gold, e.x, e.y)
						}
						w.removeAIActor(p)
						return
					}
					if tc.disconnect && e.floor == 999 {
						if e.party == nil || e.party.leader() != plane || e.char.Gold != landingCash {
							t.Error("not a paid passenger")
						}
						w.removeAIActor(p)
						t.Log("offloaded", e.floor, e.x, e.y)
						return
					}
				}
				if tc.resume || tc.disconnect || w.countItem(e, 13065) != feather || w.countItem(e, 1501) != medicine || e.floor != 5542 || m.LimitLevel != 30 || e.pets.Battle != 2 || e.char.Gold != landingCash {
					t.Error("arrival", start, e.floor, e.x, e.y, m.LimitLevel, e.char.Gold, e.pets.Battle, p.goal, r.intent.Reason)
					return
				}
				w.removeAIActor(p)
			})
			if t.Failed() {
				return
			}
			flushSaves(w)
			last := New(g, db, slog.Default(), 1)
			defer close(last.saves)
			defer last.Flush(8 * time.Second)
			if err := last.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			p := last.aiActors.profiles[aiCompanionProfiles]
			e := last.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
			if tc.disconnect {
				if e.floor != fishingElderHouse || e.char.Gold != landingCash || !last.now().Before(p.resident.nativeRouteFees[mmAirportFare]) || e.pets.Pets[0] == nil || e.pets.Pets[0].LimitLevel != 25 {
					t.Error("disconnect", e.floor, e.char.Gold, p.resident.nativeRouteFees[mmAirportFare])
				}
				if _, err := last.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
					t.Fatal(err)
				}
				last.EnableAIResidentExpeditions()
				// Project a return to the station after the native logout fallback.
				last.placeOnFloor(e, 6000, 40, 79, 0)
				if _, leg := last.residentMarefiaLeg(e); leg != "" {
					t.Error("fare repeated after reload", leg)
				}
				until := p.resident.nativeRouteFees[mmAirportFare]
				last.now = func() time.Time { return until.Add(time.Second) }
				if _, leg := last.residentMarefiaLeg(e); leg != mmAirportFare {
					t.Error("no retry after hold", leg)
				}
				return
			}
			if tc.resume {
				if m := e.pets.Pets[0]; m == nil || m.Level != 29 || m.LimitLevel != 30 || m.Owner != e.char.ID || e.floor != 5540 || e.char.Gold != landingCash || !last.hasItem(e, 19624) || last.hasItem(e, 13065) {
					t.Error("lost return", e.floor, e.char.Gold)
				}
				return
			}
			if m := e.pets.Pets[0]; m == nil || m.Owner != e.char.ID || m.Level != 25 || m.LimitLevel != 30 || m.TempNo != transPetRebel || e.floor != 5542 || e.pets.Battle != 2 || !last.hasItem(e, 19624) || e.char.Gold != landingCash {
				t.Error("lost airport progress")
			}
		})
	}
}

func checkAirportBoarding(t *testing.T, w *World, e *entity, plane *entity, m *Pet) {
	t.Helper()
	r := e.aiActor.resident
	bid := residentBid{Goal: "pet", trainee: m, marefiaLeg: mmAirportFare}
	reject := func(label string) {
		t.Helper()
		gold := e.char.Gold
		if w.takeResidentMarefiaLeg(e, bid) || e.char.Gold != gold || e.party != nil || !r.nativeRouteFees[mmAirportFare].IsZero() {
			t.Error("unsafe boarding", label)
		}
	}
	m.TempNo = transPetRebl2
	reject("generation")
	m.TempNo = transPetRebel
	m.Owner++
	reject("owner")
	m.Owner--
	m.LimitLevel = 30
	reject("cap")
	m.LimitLevel = 25
	copyPet := *m
	e.pets.Pets[0] = &copyPet
	reject("swapped")
	e.pets.Pets[0] = m
	gold := e.char.Gold
	e.char.Gold = w.residentProtectedGold(e) + 999
	reject("reserve")
	e.char.Gold = gold
	r.credit.Principal = gold - 999
	reject("debt")
	r.credit.Principal = 0
	r.downGuard.noteFloorDown(5540, w.now())
	reject("recent loss")
	delete(r.downGuard.floorDowns, 5540)
	if _, leg := w.residentMarefiaLeg(e); leg != mmAirportFare {
		t.Error("missing live fare", leg)
	}
	plane.bus.stone++
	reject("fare changed")
	plane.bus.stone--
	plane.bus.mode = 1
	r.airportWaitUntil = w.now().Add(-time.Second)
	reject("wait expired")
	r.airportWaitUntil = time.Time{}
	plane.bus.mode = 0
	if i := w.addItem(e.inv, w.newItem(w.game.Items[2402])); i >= 0 {
		reject("denied item")
		e.inv[i] = nil
	} else {
		t.Error("missing denied item")
	}
}

func TestResidentMarefiaKaluDeparture(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, m := kaluTestResident(w)
		check := func(want string) {
			t.Helper()
			if _, leg := w.residentMarefiaLeg(e); leg != want {
				t.Error("leg", leg, want)
			}
		}
		check("")
		j := w.addItem(e.inv, w.newItem(g.Items[13063]))
		check(mmKaluViaJaja)
		i := w.addItem(e.inv, w.newItem(g.Items[13064]))
		check(mmKaluDirect)
		if i < 0 || j < 0 {
			t.Error("tickets")
			return
		}
		b := residentBid{Goal: "pet", trainee: m, marefiaLeg: mmKaluDirect, practiceFeather: e.inv[i]}
		e.inv[i] = w.newItem(g.Items[13064])
		if w.takeResidentMarefiaLeg(e, b) || e.floor != 5540 || e.inv[i] == nil || e.inv[j] == nil {
			t.Error("spent stale ticket")
		}
		m.TempNo = transPetRebl2
		e.setEventDone(180)
		other := *m
		other.TempNo = transPetRebel
		e.pets.Pets[1] = &other
		check("")
		e.pets.Pets[0], e.pets.Pets[1] = &other, m
		check("")
		e.pets.Pets[0], e.pets.Pets[1] = m, nil
		check("")
		m.TempNo = transPetRebel
		m.LimitLevel = 35
		check("")
		m.LimitLevel = 30
		e.char.HP = 1
		check("")
	})
}

func kaluTestResident(w *World) (*entity, *Pet) {
	g := w.game
	e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 5540, 226, 430)
	prepareSharedAssistResident(w, e)
	e.char.Level = 90
	e.char.HP, e.char.MP = w.maxHPMP(e)
	e.setEventDone(70)
	e.inv = &inventory{}
	w.addItem(e.inv, w.newItem(g.Items[19624]))
	e.pets = parsePets("")
	v := petFromFighter(enemyFighter(w, g.Battle.Enemies[1], 80, 10), e.char.ID)
	v.HP, v.VariableAI = w.petMaxHP(v), 10000
	e.pets.Pets[2], e.pets.Battle = v, 2
	m := w.petFromEnemy(g.Battle.Enemies[1479])
	m.bindMarefiaOwner(e.char.ID)
	m.Level, m.LimitLevel, m.VariableAI = 30, 30, 10000
	m.HP = w.petMaxHP(m)
	e.pets.Pets[0] = m
	return e, m
}

func TestResidentMarefiaJajaReload(t *testing.T)     { testKaluReload(t, 200) }
func TestResidentMarefiaKaluShopReload(t *testing.T) { testKaluReload(t, fishingVillage) }

func testKaluReload(t *testing.T, checkpoint int) {
	t.Helper()
	gold, ticket := 50000, 13063
	if checkpoint == fishingVillage {
		gold, ticket = 42500, 13044
	}
	hasReceipt := func(w *World, e *entity, floor int) bool {
		want := 1
		if floor == 4000 && ticket == 13044 {
			want = 0
		}
		return e.floor == floor && e.char.Gold == gold && w.countItem(e, ticket) == want && e.pets.Battle == 2 && w.hasItem(e, 19624)
	}
	w, db, g := setup(t)
	loadSealLibrary(t, w, true)
	run := func(w *World, e *entity, until int) {
		p := e.aiActor
		for _, o := range w.aiActors.profiles {
			o.suspended = o != p
		}
		clock := w.now
		defer func() { w.now = clock }()
		now := clock()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		w.aiActors.adaptiveTraining = true
		for i := 0; i < 1800; i++ {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			before, place, bag := e.char.Gold, e.floor, *e.inv
			w.tickPlayerAssistTasks()
			w.stepAIActors(now, true, false, false)
			// On wake the resident can improve its gear before boarding.
			// Account only for a separate, witnessed gear purchase, never another fare.
			if checkpoint == fishingVillage && until == 4000 && before != e.char.Gold {
				spent := before - e.char.Gold
				gear := false
				for i, it := range e.inv[:data.EquipSlots] {
					if it == nil || it == bag[i] {
						continue
					}
					for _, npc := range w.floors[place] {
						if npc.npc == nil || !ordinaryAIShop(npc) {
							continue
						}
						for _, good := range w.npcShopGoods(npc) {
							if good.price == spent && good.def.ID == it.ID {
								gear = true
								t.Log("gear receipt", place, it.ID, spent)
							}
						}
					}
				}
				if place != fishingCircuit.gearShopFloor || !gear || spent <= 0 || gold-spent < 42500-580 {
					t.Error("unexpected expense", place, e.floor, spent, gear)
				}
				gold -= spent
			}
			if until == checkpoint && e.floor == checkpoint && w.countItem(e, ticket) == 1 || until == 4000 && e.pets.Pets[0].LimitLevel == 35 {
				break
			}
		}
		if !hasReceipt(w, e, until) {
			t.Error("travel", until, e.floor, e.x, e.y, w.countItem(e, ticket), e.char.Gold, e.pets.Battle, p.goal)
		}
		w.removeAIActor(p)
	}
	w.Do(func() {
		e, _ := kaluTestResident(w)
		e.char.Gold = 50000
		if checkpoint == fishingVillage {
			// Native king/event69_7 requires both events before granting the first MM.
			e.setEventDone(4)
			e.setEventDone(69)
			e.char.Hometown, e.char.Elder = 1, -1
		} else {
			for range 2 {
				w.addItem(e.inv, w.newItem(g.Items[13063]))
			}
		}
		for range 8 {
			w.addItem(e.inv, w.newItem(g.Items[1506]))
		}
		run(w, e, checkpoint)
	})
	if t.Failed() {
		return
	}
	flushSaves(w)
	for _, floor := range []int{checkpoint, 4000} {
		last := New(g, db, slog.Default(), 1)
		defer close(last.saves)
		defer last.Flush(8 * time.Second)
		if err := last.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := last.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
			t.Fatal(err)
		}
		last.EnableAIResidentExpeditions()
		p := last.aiActors.profiles[aiCompanionProfiles]
		last.startAIResident(p)
		e := p.entity
		if e == nil || !hasReceipt(last, e, floor) {
			t.Fatal("lost progress", floor)
		}
		m := e.pets.Pets[0]
		if m == nil || m.Owner != e.char.ID || m.Level != 30 || m.LimitLevel != map[int]int{checkpoint: 30, 4000: 35}[floor] {
			t.Fatal("lost MM", floor)
		}
		if floor == checkpoint {
			run(last, e, 4000)
			if t.Failed() || !last.Flush(8*time.Second) {
				t.Fatal("Kalu flush")
			}
		}
	}
}

func TestResidentMarefiaPoruFieldCare(t *testing.T) {
	t.Run("airport packing", testResidentMarefiaAirportPacking)
	t.Run("reentry", testResidentMarefiaReentry)
	t.Run("initial Kel care", testResidentMarefiaKelCare)
	t.Run("Kalu clinic packing", testResidentMarefiaKaluPacking)
	t.Run("field meat", testResidentMarefiaPracticeMeat)
}

// Recover only an active island trainee. Carrying an MM through the
// airport or previewing a route on a copy cannot spend a field dose.
func testResidentMarefiaReentry(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, m := kaluTestResident(w)
		w.EnableAIResidentExpeditions()
		w.Rules.ShareExp, w.Rules.EncounterRate = true, 1
		m.Level = 26
		m.HP = w.petMaxHP(m) * 60 / 100
		item := w.addItem(e.inv, w.newItem(g.Items[1506]))
		if item < 0 || w.aiActors.petFirstCampaign {
			t.Error("ordinary field care setup")
			return
		}
		if slot, _ := w.resumedMMCare(e); slot >= 0 {
			t.Error("treated a reserve")
		}
		e.pets.Battle = 0
		if slot, pet := w.resumedMMCare(e); slot != item || pet != m {
			t.Error("missing island field dose", slot)
		}
		probe := *e
		if slot, _ := w.resumedMMCare(&probe); slot >= 0 {
			t.Error("treated a route preview")
		}
		w.placeOnFloor(e, 5540, 410, 622, 0)
		if slot, _ := w.resumedMMCare(e); slot >= 0 || w.countItem(e, 1506) != 1 {
			t.Error("treated a pet outside the practice site")
		}
	})
}

func testResidentMarefiaPracticeMeat(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, m := kaluTestResident(w)
		w.EnableAIResidentExpeditions()
		w.Rules.ShareExp, w.Rules.EncounterRate = true, 1
		e.pets.Battle = 0
		m.Level = 26
		e.aiActor.resident.practicePet = m
		meat := w.addItem(e.inv, w.newItem(g.Items[1732]))
		if meat < 0 || !w.residentMarefiaTrainee(e, m) {
			t.Error("invalid field ration fixture")
			return
		}
		m.HP = w.petMaxHP(m) - 10
		for range campDoses {
			if w.addItem(e.inv, w.newItem(g.Items[1506])) < 0 {
				t.Error("missing camp medicines")
				return
			}
		}
		if w.useMarefiaPracticeMeat(e, m) {
			t.Error("spent ration with ample space")
			return
		}
		for w.freeBagSlots(e) >= campDoses+2 {
			if w.addItem(e.inv, w.newItem(g.Items[1506])) < 0 {
				t.Error("missing bag pressure")
				return
			}
		}
		doses := w.countItem(e, 1506)
		e.inv[meat].QuestReward = true
		if w.useMarefiaPracticeMeat(e, m) {
			t.Error("spent a protected ration")
			return
		}
		e.inv[meat].QuestReward = false
		m.HP = w.petMaxHP(m) - 1
		if w.useMarefiaPracticeMeat(e, m) {
			t.Error("wasted a ration")
			return
		}
		m.HP = w.petMaxHP(m) - 10
		m.Level, m.LimitLevel = 40, 45
		if !fordStage(e, m) || w.useMarefiaPracticeMeat(e, m) || e.inv[meat] == nil {
			t.Error("spent a Ford ration outside ordinary care")
		}
		m.Level, m.LimitLevel = 26, 30
		before := m.HP
		if !w.useMarefiaPracticeMeat(e, m) || m.HP <= before || e.inv[meat] != nil || w.countItem(e, 1506) != doses || w.freeBagSlots(e) != campDoses+2 {
			t.Error("field meat recovery", m.HP, before, w.freeBagSlots(e))
			return
		}
		hp, _ := w.maxHPMP(e)
		e.char.HP, m.HP = hp-10, w.petMaxHP(m)
		w.addItem(e.inv, w.newItem(g.Items[1732]))
		e.toxicated = true
		if w.useMarefiaPracticeMeat(e, m) {
			t.Error("spent ration while poisoned")
			return
		}
		e.toxicated = false
		if !w.useMarefiaPracticeMeat(e, m) || (e.char.HP >= 0 && e.char.HP <= hp-10) || w.countItem(e, 1506) != doses {
			t.Error("trainer did not recover from field meat")
		}
	})
}

func testResidentMarefiaAirportPacking(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, m := kaluTestResident(w)
		w.EnableAIResidentExpeditions()
		w.placeOnFloor(e, fishingElderHouse, 20, 16, 0)
		e.char.Gold = 50000
		m.Level, m.LimitLevel = 25, 25
		m.HP = w.petMaxHP(m)
		feather := w.addItem(e.inv, w.newItem(g.Items[13065]))
		for w.freeBagSlots(e) > 1 {
			if w.addItem(e.inv, w.newItem(g.Items[1234])) < 0 {
				t.Error("cannot fill bag")
				return
			}
		}
		meat := w.countItem(e, 1234)
		if feather < 0 || w.freeBagSlots(e) != 1 || w.aiActors.petFirstCampaign {
			t.Error("invalid packing fixture")
			return
		}
		ticket := e.inv[feather]
		w.stepAIResident(e)
		if w.freeBagSlots(e) != 2 || w.countItem(e, 1234) != meat || e.inv[feather] != ticket || e.char.Gold != 50000 || e.floor != fishingElderHouse {
			t.Error("expected only one slot from packing before buying", w.freeBagSlots(e), e.aiActor.goal)
		}
	})
}

func testResidentMarefiaKelCare(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, m := kaluTestResident(w)
		w.EnableAIResidentExpeditions()
		w.Rules.ShareExp, w.Rules.EncounterRate = true, 1
		w.placeOnFloor(e, 10103, kelPracticeAnchor.x, kelPracticeAnchor.y, 0)
		m.Level, m.LimitLevel = 21, 25
		e.pets.Battle = 0
		r := e.aiActor.resident
		r.practicePet, r.previousBattlePet = m, e.pets.Pets[2]
		r.intent.Goal = "pet"
		m.HP = w.petMaxHP(m) / 3
		before := m.HP
		if w.mmPracticeCarePending(e) {
			t.Error("held an injured fighter without a dose")
		}
		slot := w.addItem(e.inv, w.newItem(g.Items[1506]))
		if slot < 0 || !w.mmPracticeCarePending(e) {
			t.Error("initial Kel practice omitted field care")
			return
		}
		probe := *e
		if w.mmPracticeCarePending(&probe) || w.prepareAIResident(&probe) || m.HP != before || e.inv[slot] == nil || e.pets.Battle != 0 {
			t.Error("preview changed island inventory or pet")
		}
		w.improveResidentBattlePet(e)
		if e.pets.Battle != 0 || !w.prepareAIResident(e) || m.HP <= before || e.inv[slot] != nil || w.mmPracticeCarePending(e) {
			t.Error("failed to treat the active trainee once", m.HP, before, e.pets.Battle)
		}
	})
}

func testResidentMarefiaKaluPacking(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, m := kaluTestResident(w)
		w.EnableAIResidentExpeditions()
		w.placeOnFloor(e, 4000, 94, 60, 0)
		m.Level, m.LimitLevel = 30, 35
		e.char.Gold = 50000
		for w.freeBagSlots(e) > 17 {
			if w.addItem(e.inv, w.newItem(g.Items[1247])) < 0 {
				t.Error("cannot fill bag")
				return
			}
		}
		meat := w.countItem(e, 1247)
		if a, q := w.kelMedicine(e); q.doses != 11 || a.GoldBudget != 550 {
			t.Error("missing initial space pressure", q.doses, a.GoldBudget)
			return
		}
		e.char.Gold = 14099
		if w.packKelClinicSupplies(e) {
			t.Error("packed an unfunded order")
			return
		}
		e.char.Gold = 50000
		probe := *e
		if w.packKelClinicSupplies(&probe) || w.freeBagSlots(e) != 17 || w.countItem(e, 1247) != meat {
			t.Error("preview changed clinic packing")
			return
		}
		if !w.packKelClinicSupplies(e) || w.freeBagSlots(e) != 18 || w.countItem(e, 1247) != meat || e.char.Gold != 50000 || w.packKelClinicSupplies(e) {
			t.Error("expected only one slot before the clinic", w.freeBagSlots(e))
			return
		}
		if a, q := w.kelMedicine(e); q.doses != 12 || a.GoldBudget != 600 || w.countItem(e, 1501) != 0 {
			t.Error("bad clinic quote after packing", q.doses, a.GoldBudget)
		}
	})
}

func TestMarefiaKelPracticeAdmission(t *testing.T) {
	for _, tc := range []struct {
		floor         int
		first, repeat bool
	}{
		{10103, true, true},
		{1200, true, false},
		{4000, false, false},
	} {
		floor := tc.floor
		e := &entity{floor: floor}
		e.char.ID = 1
		for _, cap := range []int{25, 30, 35, 40, 45} {
			for lv := 19; lv <= 45; lv++ {
				p := &Pet{TempNo: transPetRebel, Owner: e.char.ID, Level: lv, LimitLevel: cap}
				returning := (cap == 35 || cap == 40) && lv >= cap-5 && lv < cap
				first := cap == 25 && lv >= 20 && lv < 25
				if kelReturnStage(e, p) != returning || kelPracticeStage(e, p) != (tc.repeat && returning || tc.first && first) {
					t.Fatalf("Kel admission at %d/%d on %d", lv, cap, floor)
				}
				p.Away = true
				if kelPracticeStage(e, p) {
					t.Fatal("away pet allowed")
				}
				p.Away = false
				p.Owner++
				if kelPracticeStage(e, p) {
					t.Fatal("foreign pet allowed")
				}
			}
		}
	}
}
