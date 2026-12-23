package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentSupplyGate(t *testing.T) {
	for _, mode := range []string{"visitor", "home", "blocked", "stale", "distant"} {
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
				if mode == "distant" {
					w.placeOnFloor(e, fishingOutskirts, residentPetTrailAnchor.x, residentPetTrailAnchor.y, 0)
					if start(home) || r.supplyGateMiss == nil {
						t.Fatal("accepted a cross-island walk beyond the path search")
					}
					seen := w.aiActors.routeSearch.generation
					for range 20 {
						*now = now.Add(100 * time.Millisecond)
						if start(home) || w.aiActors.routeSearch.generation != seen {
							t.Fatal("repeated expensive search before backoff expired")
						}
					}
					*now = now.Add(3 * time.Second)
					if start(home) || w.aiActors.routeSearch.generation == seen {
						t.Fatal("did not recheck the unchanged route after backoff")
					}
					w.placeOnFloor(e, fishingOutskirts, 633, 492, 0)
					want = 1000
				}
				order := quote()
				if order.npc.floor != want {
					t.Fatalf("shop floor %d, want %d", order.npc.floor, want)
				}
				if mode == "blocked" {
					var blockers [2]*entity
					c, _ := w.supplyCircuit(e)
					for i, door := range c.returnVillage {
						blockers[i] = &entity{id: 40000001 + i, kind: "npc", floor: fishingOutskirts, x: door.x, y: door.y}
						w.addToFloor(blockers[i])
					}
					before := len(e.aiActor.history)
					for range 20 {
						*now = now.Add(2 * time.Minute)
						if start(order) || e.assistTask != nil || r.sharedAssist != nil || len(e.aiActor.history) != before || e.char.Gold != 50000 {
							t.Fatal("blocked gate reserved the executor or created a failure")
						}
					}
					seen := w.aiActors.routeSearch.generation
					if start(order) || seen != w.aiActors.routeSearch.generation {
						t.Fatal("same blocked gate was probed again on the next tick")
					}
					w.removeFromFloor(blockers[1-r.doorOffset])
				}
				x, y := e.x, e.y
				if !start(order) {
					t.Fatal("available gate refused")
				}
				task := r.sharedAssist.task
				if r.supplyGateMiss != nil || e.x != x || e.y != y || e.floor != fishingOutskirts || task.hasRoute || mode == "blocked" && task.care.side == r.doorOffset {
					t.Fatal("stale gate, unexpected move or route before the first resident step")
				}
				runResidentSupply(t, w, e)
				if task.result().State != assistTaskCompleted || w.contractItemCount(e, item) != 1 || e.floor != want || e.char.Gold != 50000-order.gold || r.circuit != &samugirCircuit {
					t.Errorf("wrong settlement: floor=%d gold=%d result=%s", e.floor, e.char.Gold, task.detail)
				}
			})
		})
	}
}
