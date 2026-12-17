package world

import (
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func northFlowerPlayer(t *testing.T, w *World, cl *fakeClient, id, clerk, home int, counter, reload func(), gold int) {
	cl.take()
	w.AssistCatalog(id)
	catalog, ok := findLast[*proto.AssistCatalog](cl.take())
	want := "四城取渔村单人羽毛，萨村票已在背包"
	if home == 2006 {
		want = "从渔村记录点步行"
	}
	if !ok || !slices.ContainsFunc(catalog.Scripts, func(a proto.AssistScript) bool {
		return a.ID == playerQuestPrefix+shellFlowerPlan && strings.Contains(a.Purpose, want)
	}) {
		t.Fatal("missing panel")
	}
	exChar(w, id, func(e *entity) {
		if p, msg := w.flowerTransfer(e); p.value <= 0 {
			t.Error("no trip", msg, e.char.Hometown, e.char.SavePoints)
		}
	})
	if t.Failed() {
		return
	}
	if home != 2006 {
		counter()
		drawAfterFirstDeposit(t, w, cl, id, clerk, 13062)
	} else {
		w.ReturnHome(id)
	}
	reload()
	if home == 2006 {
		exChar(w, id, func(e *entity) { south35Walk(w, e, fishingCircuit.leaveHome[0]) })
	} else {
		slot := -1
		exChar(w, id, func(e *entity) { slot = residentFreightFeatherItemSlot(e, 13062) })
		if slot < 0 {
			t.Fatal("missing flight")
		}
		w.ItemUse(id, slot, 0)
	}
	reload()
	cl.take()
	w.AssistCatalog(id)
	catalog, ok = findLast[*proto.AssistCatalog](cl.take())
	want = "13062，单价 2000"
	if home == 2006 {
		want = "无需渔村票"
	}
	if !ok || !slices.ContainsFunc(catalog.Scripts, func(a proto.AssistScript) bool {
		return a.ID == playerQuestPrefix+shellFlowerPlan && strings.Contains(a.Purpose, want)
	}) {
		t.Fatal("missing return option", want)
	}
	if home != 2006 {
		buyMarinaReturn(t, w, cl, id)
		reload()
		gold -= 2000
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: playerQuestPrefix + shellFlowerPlan, ConfirmItems: []int{2414}})
	exChar(w, id, func(e *entity) {
		if e.assistTask == nil {
			t.Error("missing shell task")
			return
		}
		if k := w.assistHelpPlan(e, e.assistTask).QuestKnowledge; k == nil || k.Phase != "accept" {
			t.Error("no active guide", k)
		}
	})
	confirmFlightCount(t, w, id, 1)
	reload()
	exChar(w, id, func(e *entity) {
		if e.floor != 1000 || e.char.Gold != gold || !e.eventDone(2) || w.hasItem(e, 2414) || w.hasItem(e, 13061) || !w.hasItem(e, 2448) || w.countItem(e, 2415) != 1 || len(parsePool(e.char.Pool)) != 1+boolInt(home == 2006) {
			t.Error("flower", e.floor, e.char.Gold, residentScriptItemCounts(e))
		}
	})
	if !t.Failed() {
		northAbuPlayer(t, w, cl, id, home, reload, gold)
	}
}

func TestNorth34FlowerResident(t *testing.T) {
	for _, home := range []int{2006, 7119, 7203, 7305, 7407} {
		t.Run(strconv.Itoa(home), func(t *testing.T) {
			g := testWorldGame(t)
			db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "flower.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			var w *World
			var e *entity
			load := func() {
				first := w == nil
				if !first {
					w.saveAIActor(e)
					if !w.Flush(8 * time.Second) {
						t.Fatal("save")
					}
				}
				next := New(g, db, slog.Default(), 1)
				t.Cleanup(func() { next.Flush(8 * time.Second); close(next.saves) })
				w = next
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				gemLibrary(t, w)
				w.EnableAIResidentExpeditions()
				p := w.aiActors.profiles[aiCompanionProfiles]
				if first {
					p.resident.disposition.Style = "做任务"
					w.placeAIActor(p, 1400, 68, 90)
				} else {
					w.startAIResident(p)
				}
				e = p.entity
				if e == nil {
					t.Fatal("resident")
				}
			}
			load()
			e.char.Level, e.char.Hometown, e.char.SavePoints, e.char.Elder = 60, 1, 1, -1
			if home != 2006 {
				for i, h := range g.Elders {
					if h.Floor == home {
						e.char.Elder = i
						break
					}
				}
			}
			e.char.HP, e.char.MP = w.maxHPMP(e)
			levelTripPet(t, w, e, 60)
			pet := w.petAt(e, e.pets.Battle)
			pet.VariableAI = 10000
			rexSupplies(w, e)
			for _, n := range []int{3, 4, 5, 9, 10, 11, 12, 13, 37, 38} {
				e.setEventDone(n)
			}
			for _, n := range []int{2448, 2474, 2697} {
				w.addItem(e.inv, w.newItem(g.Items[n]))
			}
			e.char.Pool = poolString([]*Item{w.newItem(g.Items[13061]), w.newItem(g.Items[13062])})
			e.char.Gold = 40000
			now := w.now()
			w.now = func() time.Time { return now }
			checkFlowerGuard(t, w, e)
			if home == 7407 {
				checkNorthWell(t, w, e)
				if t.Failed() {
					return
				}
				load()
				now = w.now()
				w.now = func() time.Time { return now }
			}
			if a := w.planFlowerDeparture(e); a.value <= 0 {
				_, msg := w.flowerTransfer(e)
				t.Error("no resident", msg, w.residentIslandQuestReady(e))
				return
			}
			selected, reloaded, observed := false, false, false

			for i := 0; i < 900 && !e.eventDone(2); i++ {
				now = now.Add(time.Second)
				e.stepTokens = StepBurst
				p := e.aiActor
				p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
				w.stepAIResident(e)
				if residentSelectedBid(p.resident.intent).Quest == flowerDeparture {
					selected = true
					if k := w.currentQuestKnowledge(e); k != nil && k.Phase == "prepare" {
						observed = true
					}
				}
				if !reloaded && w.hasItem(e, 13061) && e.floor != 2000 {
					reloaded = true
					load()
					w.now = func() time.Time { return now }
				}

			}
			p := e.aiActor
			if !observed || !reloaded || !selected || !e.eventDone(2) || w.countItem(e, 2415) != 1 || w.hasItem(e, 2414) || e.char.Gold != 40000 || len(parsePool(e.char.Pool)) != boolInt(home == 2006) {
				t.Error("result", observed, reloaded, selected, e.floor, e.x, e.y, e.char.Gold, p.goal, residentSelectedBid(p.resident.intent).Quest, residentScriptItemCounts(e))
			}
			load()
			if !e.eventDone(2) || w.countItem(e, 2415) != 1 || w.planFlowerDeparture(e).value > 0 {
				t.Error("lost flower")
			}
		})
	}
}

func checkFlowerGuard(t *testing.T, w *World, e *entity) {
	t.Helper()
	reject := func(reason string) {
		before, gold := e.char.Pool, e.char.Gold
		if w.runResidentScoredAction(e, residentBid{Goal: "quest", Quest: flowerDeparture}) || e.floor != 1400 || e.char.Pool != before || e.char.Gold != gold {
			t.Error("stale transfer", reason)
		}
	}
	pool := e.char.Pool
	e.char.Pool = poolString(parsePool(pool)[1:])
	reject("missing Samugir fare")
	e.char.Pool = pool
	for _, n := range []int{6, 23, 63} {
		e.setEventNow(n)
		reject("other use")
		e.clearEventNow(n)
	}
	e.char.Level = 80
	reject("island")
	e.char.Level = 60
	bag := *e.inv
	for _, id := range []int{2414, 2415} {
		if w.addItem(e.inv, w.newItem(w.game.Items[id])) < 0 {
			t.Error("bag")
			return
		}
		reject("already held")
		*e.inv = bag
	}
	for w.freeBagSlots(e) > 1 {
		if w.addItem(e.inv, w.newItem(w.game.Items[2448])) < 0 {
			t.Error("fill")
			return
		}
	}
	reject("need free slot")
	*e.inv = bag
}

func TestNorth34FlowerPurchase(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1000, 92, 99)
		e.char.Level, e.char.Hometown, e.char.SavePoints, e.char.Elder = 60, 1, 1, -1
		e.setEventDone(9)
		e.setEventDone(13)
		e.setEventNow(37)
		for _, id := range []int{2474, 2450, 2687} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		reserve := w.residentProtectedGold(e)
		e.char.Gold = reserve + 5999
		marina := w.newItem(g.Items[13062])
		e.char.Pool = poolString([]*Item{marina})
		if w.buyMarjuShellFare(e) {
			t.Error("spent axe reserve")
		}
		e.char.Gold++
		e.char.Hometown, e.char.SavePoints = 0, 3
		if w.buyMarjuShellFare(e) {
			t.Error("wrong record")
		}
		e.char.Hometown = 1
		slot := w.addItem(e.inv, w.newItem(g.Items[2585]))
		if slot < 0 {
			t.Error("stone")
			return
		}
		if w.buyMarjuShellFare(e) {
			t.Error("island tour")
		}
		e.inv[slot] = nil
		e.char.Pool = poolString([]*Item{marina, w.newItem(g.Items[13061])})
		if w.buyMarjuShellFare(e) {
			t.Error("duplicate stored fare")
		}
		e.char.Pool = poolString([]*Item{marina})
		if !w.buyMarjuShellFare(e) || w.buyMarjuShellFare(e) || w.countItem(e, 13061) != 1 || e.char.Gold != reserve+4000 {
			t.Error("ticket", e.char.Gold, reserve, w.shellFlowerEligibility(e))
		}
	})
}

func TestNorth34FlowerMailLanding(t *testing.T) {
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "mail.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(g, db, slog.Default(), 1)
	defer func() { w.Flush(8 * time.Second); close(w.saves) }()
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	gemLibrary(t, w)
	w.EnableAIResidentExpeditions()
	p := w.aiActors.profiles[aiCompanionProfiles]
	p.resident.disposition.Style = "做任务"
	p.resident.disposition.Risk = 0
	e := w.placeAIActor(p, 1300, 69, 51)
	e.char.Level, e.char.Hometown, e.char.SavePoints, e.char.Elder = 70, 1, 3, -1
	e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
	levelTripPet(t, w, e, 70)
	w.petAt(e, e.pets.Battle).VariableAI = 10000
	e.char.HP, e.char.MP = w.maxHPMP(e)
	for _, n := range []int{4, 9, 10, 11, 12, 13} {
		e.setEventDone(n)
	}
	for _, id := range []int{2474, 2450, 13061, 13072} {
		w.addItem(e.inv, w.newItem(g.Items[id]))
	}
	rexSupplies(w, e)
	e.char.Gold = 48000
	pool := poolString([]*Item{w.newItem(g.Items[13062])})
	e.char.Pool = pool
	w.itemsChanged(e)
	finishNorthMail(t, w, e)
	if e.floor != 1300 || !e.eventDone(38) || e.char.Gold != 46000 || e.char.Pool != pool || w.countItem(e, 13061) != 1 || !w.hasItem(e, 2697) {
		t.Error("mail landing", e.floor, e.char.Gold, residentScriptItemCounts(e))
	}
}
