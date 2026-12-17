package world

import (
	"sa/server/internal/proto"
	"strconv"
	"testing"
	"time"
)

func northFlowerPlayer(t *testing.T, w *World, cl *fakeClient, id, clerk, home int, counter, reload func(), gold int) {
	exChar(w, id, func(e *entity) {
		if p, msg := w.flowerTransfer(e); p.value <= 0 {
			t.Error("no trip", msg, e.char.Hometown, e.char.SavePoints)
		}
	})
	if t.Failed() {
		return
	}
	counter()
	drawAfterFirstDeposit(t, w, cl, id, clerk, 13061)
	if home != 2006 {
		drawAfterFirstDeposit(t, w, cl, id, clerk, 13062)
	}
	reload()
	if home == 2006 {
		exChar(w, id, func(e *entity) { south35Walk(w, e, aiWaypoint{x: 10, y: 26, exitFloor: 2000}) })
	} else {
		slot := -1
		exChar(w, id, func(e *entity) { slot = residentFreightFeatherItemSlot(e, 13062) })
		if slot < 0 {
			t.Fatal("missing flight")
		}
		w.ItemUse(id, slot, 0)
	}
	reload()
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: playerQuestPrefix + shellFlowerPlan, ConfirmItems: []int{2414}})
	confirmFlightCount(t, w, id, 1)
	reload()
	exChar(w, id, func(e *entity) {
		if e.floor != 1000 || e.char.Gold != gold || !e.eventDone(2) || w.hasItem(e, 2414) || w.hasItem(e, 13061) || !w.hasItem(e, 2448) || w.countItem(e, 2415) != 1 || len(parsePool(e.char.Pool)) != 1+boolInt(home == 2006) {
			t.Error("flower", e.floor, e.char.Gold, residentScriptItemCounts(e))
		}
	})
}
func TestNorth34FlowerResident(t *testing.T) {
	for _, home := range []int{2006, 7119, 7203, 7305, 7407} {
		t.Run(strconv.Itoa(home), func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				gemLibrary(t, w)
				w.EnableAIResidentExpeditions()
				p := w.aiActors.profiles[aiCompanionProfiles]
				p.resident.disposition.Style = "做任务"
				e := w.placeAIActor(p, 1400, 68, 90)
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
				if a := w.planFlowerDeparture(e); a.value <= 0 {
					_, msg := w.flowerTransfer(e)
					t.Error("no resident", msg, w.residentIslandQuestReady(e))
					return
				}
				selected := false
				last := ""
				for i := 0; i < 900 && !e.eventDone(2); i++ {
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
					w.stepAIResident(e)
					seen := strconv.Itoa(e.floor) + " " + p.goal + " " + residentSelectedBid(p.resident.intent).Quest
					if seen != last && i < 230 {
						t.Log(i, seen, e.x, e.y, w.hasItem(e, 13061), w.hasItem(e, 13062), w.shellFlowerBlock(e))
						last = seen
					}
					selected = selected || residentSelectedBid(p.resident.intent).Quest == flowerDeparture
				}
				if !selected || !e.eventDone(2) || w.countItem(e, 2415) != 1 || w.hasItem(e, 2414) || e.char.Gold != 40000 || len(parsePool(e.char.Pool)) != boolInt(home == 2006) {
					t.Error("result", selected, e.floor, e.x, e.y, e.char.Gold, p.goal, residentSelectedBid(p.resident.intent).Quest, residentScriptItemCounts(e))
				}
			})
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
