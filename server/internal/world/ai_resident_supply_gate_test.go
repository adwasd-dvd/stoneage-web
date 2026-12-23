package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentSupplyGate(t *testing.T) {
	for _, mode := range []string{"visitor", "home", "blocked", "stale"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, _ := waitCapResident(t, w, false)
				r := e.aiActor.resident
				r.circuit = &samugirCircuit
				e.inv = &inventory{}
				e.char.Gold, e.noenemy = 50000, 1
				w.placeOnFloor(e, fishingOutskirts, 633, 492, 0)
				item := activities.ContractItem{Name: "feather:3300"}
				quote := func() residentScriptRemedy {
					order, ok := w.itemRemedy(e, itemShortfall(item, 0), w.residentRemedySource(e))
					if !ok || order.kind != remedyBuy || order.gold != 7500 {
						t.Fatalf("missing native ticket quote: %v", ok)
					}
					return order
				}
				home := quote()
				if home.npc.floor != 1000 {
					t.Fatal("home quote")
				}
				want := 1000
				if mode != "home" {
					w.placeOnFloor(e, fishingOutskirts, 116, 662, 0)
					want = fishingVillage
				}
				start := func(order residentScriptRemedy) bool {
					return w.holdResidentSupply(e, []supplyLine{order.supplyLine()}, "补给", nil, func(*World, *entity, string) { t.Error("unexpected failed run") })
				}
				if mode == "stale" && start(home) {
					t.Fatal("dispatched a stale cross-island order")
				}
				order := quote()
				if order.npc.floor != want {
					t.Fatalf("shop floor %d, want %d", order.npc.floor, want)
				}
				if mode == "blocked" {
					var blockers [2]*entity
					for i, door := range fishingCircuit.returnVillage {
						blockers[i] = &entity{id: 40000001 + i, kind: "npc", floor: fishingOutskirts, x: door.x, y: door.y}
						w.addToFloor(blockers[i])
					}
					before := len(e.aiActor.history)
					for range 20 {
						if start(order) || e.assistTask != nil || r.sharedAssist != nil || len(e.aiActor.history) != before || e.char.Gold != 50000 {
							t.Fatal("blocked gate reserved the executor or created a failure")
						}
						*now = now.Add(2 * time.Minute)
					}
					w.removeFromFloor(blockers[1-r.doorOffset])
				}
				if !start(order) {
					t.Fatal("available gate refused")
				}
				task := r.sharedAssist.task
				runResidentSupply(t, w, e)
				if task.result().State != assistTaskCompleted || w.contractItemCount(e, item) != 1 || e.floor != want || e.char.Gold != 50000-order.gold || r.circuit != &samugirCircuit {
					t.Errorf("wrong settlement: floor=%d gold=%d result=%s", e.floor, e.char.Gold, task.detail)
				}
			})
		})
	}
}
