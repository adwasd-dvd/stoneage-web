package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentFreightDoorPickup2735(t *testing.T) {
	for _, mode := range []string{"adjacent_open", "closed_tile", "returned_tile"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				now := time.Unix(saEra+3696, 0)
				e := freightDoorResident2735(t, w, &now)
				if e == nil {
					return
				}
				source, destination := &fishingFreight, &samugirFreight
				door, ok := w.freightEntrance(source)
				if !ok || door.Period != "M" || w.warpClosedReason(door) == "" {
					t.Error("fixture: expected the closed native morning entrance")
					return
				}
				switch mode {
				case "closed_tile":
					if !stepOntoClosedFreightDoor2735(t, w, e, source) {
						return
					}
				case "returned_tile":
					// Seed only the starting room; use the native exit for the return.
					w.placeOnFloor(e, door.ToFloor, door.ToX, door.ToY, 0)
					for range 2 {
						e.stepTokens = StepBurst
						w.leaveResidentFreight(e, source)
					}
					if e.floor != source.circuit.villageFloor || !source.in.reached(e.x, e.y) {
						t.Errorf("exit did not put resident back on the entrance: %d (%d,%d)", e.floor, e.x, e.y)
						return
					}
				case "adjacent_open":
					now = time.Unix(saEra+3800, 0)
				}
				// Isolate the door from the separate, legitimate pre-pickup
				// feather-planning phase (covered by the shuttle tests).
				for _, stop := range []*residentFreightStop{source, destination} {
					def := w.game.Items[residentFreightFeatherID(stop, false)]
					if def == nil || w.addItem(e.inv, w.newItem(def)) < 0 {
						t.Error("fixture: cannot prepare the already-owned shuttle feathers")
						return
					}
				}
				e.aiActor.resident.freightAccount.ShuttleLegs = 1
				if !w.residentFreightScriptReady(e) {
					t.Error("fixture: the village script must be eligible before opening/at its control start")
					return
				}
				w.startResidentScript(e, &residentFreightScript)
				r := e.aiActor.resident
				run, cash := r.script, e.char.Gold
				clerk := w.freightClerk(source)
				_, good, margin := w.residentFreightQuote(clerk, destination)
				_, units := w.residentFreightOffer(e, clerk, destination)
				if clerk == nil || margin <= 0 || units <= 0 {
					t.Error("fixture: no purchasable native cargo")
					return
				}
				step := func() { e.stepTokens = StepBurst; w.stepResidentScript(e) }
				if mode != "adjacent_open" {
					step()
					if r.script != run || run.retries != 0 || run.stagnant != 0 || e.floor != source.circuit.villageFloor ||
						!source.in.reached(e.x, e.y) || e.char.Gold != cash || residentHasFreight(e) {
						t.Errorf("closed waiting first diverged: floor=%d (%d,%d) cash=%d goal=%s", e.floor, e.x, e.y, e.char.Gold, e.aiActor.goal)
						return
					}
					now = time.Unix(saEra+3697, 0)
					step()
					if e.floor != source.circuit.villageFloor || source.in.reached(e.x, e.y) || e.char.Gold != cash {
						t.Errorf("opening first step should leave the occupied entrance, not warp or pay: %d (%d,%d) cash=%d", e.floor, e.x, e.y, e.char.Gold)
						return
					}
				}
				step()
				if r.script != run || e.floor != door.ToFloor || e.x != door.ToX || e.y != door.ToY || e.char.Gold != cash || residentHasFreight(e) {
					t.Errorf("first open entry did not land stably without paying: %d (%d,%d) cash=%d goal=%s", e.floor, e.x, e.y, e.char.Gold, e.aiActor.goal)
					return
				}
				if !checkFreightDoorLegs2735(t, "before pickup payment", r.freightAccount.ShuttleLegs, 1) {
					return
				}
				for i := 0; i < 150 && !residentHasFreight(e); i++ {
					now = now.Add(250 * time.Millisecond)
					step()
					if !checkFreightDoorLegs2735(t, "pickup step (including deposit)", r.freightAccount.ShuttleLegs, 1) {
						return
					}
					if r.script != run || e.floor != door.ToFloor {
						t.Errorf("lost the same pickup on the way to the counter: floor=%d goal=%s", e.floor, e.aiActor.goal)
						return
					}
				}
				a := r.freightAccount
				if !residentCounter(clerk).reached(e.x, e.y) || a.Started == 0 || a.Cargo != destination.cargo || a.Units != units || a.Deposit != units*good.price ||
					a.Revenue != 0 || a.Travel != 0 || e.char.Gold != cash-a.Deposit || w.countItem(e, a.Cargo) != units ||
					w.countItem(e, residentFreightFeatherID(source, false)) != 1 || w.countItem(e, residentFreightFeatherID(destination, false)) != 1 {
					t.Errorf("no exact native purchase at the counter: pos=(%d,%d) account=%+v cash=%d", e.x, e.y, a, e.char.Gold)
				}
				assertFreightDoorReceipts2735(t, e, 1, 0, 0)
				if !t.Failed() {
					t.Logf("pickup floor=%d counter=(%d,%d) cargo=%d units=%d deposit=%d cashDelta=%+d feathers=unchanged", e.floor, e.x, e.y, a.Cargo, units, a.Deposit, e.char.Gold-cash)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}

func TestResidentFreightDoorSettlement2735(t *testing.T) {
	for _, tc := range []struct {
		name     string
		script   *activities.Script
		wantLegs int // before settlement
	}{
		{"ordinary", nil, 0},
		{"village_held_feather", &residentFreightScript, 1},
		{"jiajia_restock", &residentJiajiaFreightScript, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				now := time.Unix(saEra+3600, 0)
				e := freightDoorResident2735(t, w, &now)
				if e == nil {
					return
				}
				r := e.aiActor.resident
				source, destination := &samugirFreight, &fishingFreight
				if tc.script == &residentJiajiaFreightScript {
					source, destination = &jiajiaShuttleAway, &jiajiaShuttleHome
					r.freightAccount.LongRoute, r.freightAccount.ShuttleLegs, r.freightAccount.LongRouteUnits = true, 1, 2
				} else if tc.script != nil {
					r.freightAccount.ShuttleLegs = 1
				}
				feather := residentFreightFeatherID(destination, false)
				held, cost := 0, 0
				if tc.script == &residentFreightScript {
					held = 1
					if def := w.game.Items[feather]; def == nil || w.addItem(e.inv, w.newItem(def)) < 0 {
						t.Error("fixture: cannot seed the pre-owned return feather")
						return
					}
				}
				if tc.script == &residentJiajiaFreightScript {
					good, ok := w.residentFreightFeatherGood(destination.circuit.villageFloor, feather)
					if !ok || good.price <= 0 {
						t.Error("fixture: no listed price at the native feather store")
						return
					}
					held, cost = 1, good.price
				}
				door, ok := w.freightEntrance(destination)
				clerk := w.freightClerk(destination)
				from, sourceOK := w.freightEntrance(source)
				if !ok || door.Period != "M" || !sourceOK || clerk == nil || w.freightClerk(source) == nil {
					t.Error("fixture: missing native entrances or counters")
					return
				}
				_, good, margin := w.residentFreightQuote(w.freightClerk(source), destination)
				if margin <= 0 || good.price <= 0 {
					t.Error("fixture: no native cargo quote")
					return
				}
				// Buy a real paid order at the source. The inter-village trip is not
				// under test: stage the same resident, bag and ledger at the destination.
				w.placeOnFloor(e, from.ToFloor, from.ToX, from.ToY, 0)
				cash := e.char.Gold
				if !checkFreightDoorLegs2735(t, "before pickup payment", r.freightAccount.ShuttleLegs, tc.wantLegs) {
					return
				}
				for i := 0; i < 150 && !residentHasFreight(e); i++ {
					now = now.Add(200 * time.Millisecond)
					e.stepTokens = StepBurst
					if !w.residentFreightTrade(e, source, destination, -1) {
						break
					}
				}
				if !checkFreightDoorLegs2735(t, "after pickup payment", r.freightAccount.ShuttleLegs, tc.wantLegs) {
					return
				}
				order := r.freightAccount
				if order.Started == 0 || order.Cargo != destination.cargo || order.Units <= 0 || order.Deposit != cash-e.char.Gold ||
					order.Deposit != order.Units*good.price || w.countItem(e, order.Cargo) != order.Units || order.Revenue != 0 || order.Travel != 0 {
					t.Errorf("fixture: cannot create the paid order at source: %+v cash=%d", order, e.char.Gold)
					return
				}
				w.placeOnFloor(e, destination.circuit.villageFloor, 104, 81, 0)
				if !stepOntoClosedFreightDoor2735(t, w, e, destination) {
					return
				}
				if tc.script != nil {
					w.startResidentScript(e, tc.script)
				}
				run := r.script
				step := func() {
					e.stepTokens = StepBurst
					if tc.script == nil {
						w.residentDeliveryStep(e)
					} else {
						w.stepResidentScript(e)
					}
				}
				for i := 0; i < 275; i++ {
					now = now.Add(200 * time.Millisecond) // fixed upper bound before 3697
					step()
					if r.script != run || e.floor != destination.circuit.villageFloor || r.freightAccount != order || w.countItem(e, order.Cargo) != order.Units {
						t.Errorf("closed phase lost the order: tick=%d floor=%d account=%+v goal=%s", i, e.floor, r.freightAccount, e.aiActor.goal)
						return
					}
				}
				_, near := w.nearFreightDoor(e, destination)
				if !near || (cost == 0 && !destination.in.reached(e.x, e.y)) || w.countItem(e, feather) != held || e.char.Gold != cash-order.Deposit-cost {
					t.Errorf("closed phase changed cash/feathers or failed to return from restock: near=%v (%d,%d) cash=%d feathers=%d", near, e.x, e.y, e.char.Gold, w.countItem(e, feather))
					return
				}
				now = time.Unix(saEra+3697, 0)
				if destination.in.reached(e.x, e.y) {
					step()
					if e.floor != destination.circuit.villageFloor || destination.in.reached(e.x, e.y) {
						t.Errorf("expected one legal step off the occupied door, got %d (%d,%d)", e.floor, e.x, e.y)
						return
					}
					if !checkFreightDoorLegs2735(t, "off occupied door before settlement", r.freightAccount.ShuttleLegs, tc.wantLegs) {
						return
					}
				}
				step()
				if e.floor != door.ToFloor || e.x != door.ToX || e.y != door.ToY || r.freightAccount != order || e.char.Gold != cash-order.Deposit-cost {
					t.Errorf("entry did not preserve paid order: %d (%d,%d) account=%+v cash=%d", e.floor, e.x, e.y, r.freightAccount, e.char.Gold)
					return
				}
				for i := 0; i < 150 && residentHasFreight(e); i++ {
					now = now.Add(250 * time.Millisecond)
					step()
					if e.floor != door.ToFloor || (residentHasFreight(e) && (r.script != run || r.freightAccount != order)) {
						t.Errorf("lost order between entry and counter: floor=%d account=%+v goal=%s", e.floor, r.freightAccount, e.aiActor.goal)
						return
					}
				}
				if !residentHasFreight(e) {
					// Check the sale tick before a later script tick can reset the route.
					if !checkFreightDoorLegs2735(t, "immediately after clearing cargo", r.freightAccount.ShuttleLegs, 0) {
						return
					}
					if tc.script != nil {
						step() // Jiajia consumes the settlement result on the next script tick.
					}
				}
				checkFreightDoorLegs2735(t, "after settlement", r.freightAccount.ShuttleLegs, 0)
				net := order.Units * margin
				if !residentCounter(clerk).reached(e.x, e.y) || residentHasFreight(e) || r.freightAccount.Cargo != 0 || r.script != nil ||
					e.char.Gold != cash+net-cost || w.countItem(e, feather) != held || (run != nil && (run.freightResult == nil || *run.freightResult != net)) {
					t.Errorf("counter settlement mismatch: cash=%d want=%d order=%+v remaining=%+v feathers=%d", e.char.Gold, cash+net-cost, order, r.freightAccount, w.countItem(e, feather))
				}
				assertFreightDoorReceipts2735(t, e, 1, 1, 1)
				if !t.Failed() {
					t.Logf("settlement floor=%d counter=(%d,%d) cargo=%d units=%d deposit=%d revenue=%d featherCost=%d cashDelta=%+d cargoRemaining=0 receipts=1/1/1",
						e.floor, e.x, e.y, order.Cargo, order.Units, order.Deposit, order.Deposit+net, cost, e.char.Gold-cash)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}

func freightDoorResident2735(t *testing.T, w *World, now *time.Time) *entity {
	t.Helper()
	if !loadFreightDoorResidents2735(t, w) {
		return nil
	}
	w.now = func() time.Time { return *now }
	p := w.aiActors.profiles[aiCompanionProfiles]
	p.resident.circuit = &fishingCircuit
	e := w.placeAIActor(p, fishingVillage, 104, 81)
	e.char.Level, e.char.Gold, e.char.HP, e.noenemy = 25, 5000, -1, 1
	e.inv = &inventory{}
	return e
}

func loadFreightDoorResidents2735(t *testing.T, w *World) bool {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Error(err)
		return false
	}
	w.EnableAIResidentExpeditions()
	w.EnableResidentPacing()
	w.RecordAIHistory = true
	w.aiActors.scripts = map[string]*activities.Script{
		residentFreightScript.ID:       &residentFreightScript,
		residentJiajiaFreightScript.ID: &residentJiajiaFreightScript,
	}
	return true
}

func stepOntoClosedFreightDoor2735(t *testing.T, w *World, e *entity, stop *residentFreightStop) bool {
	t.Helper()
	warp, openable := w.freightEntrance(stop)
	if !openable || w.warpClosedReason(warp) == "" {
		t.Error("fixture: expected a closed freight door")
		return false
	}
	for dir, move := range MOVE {
		if e.x+move[0] == stop.in.x && e.y+move[1] == stop.in.y {
			e.stepTokens = StepBurst
			w.movePlayer(e, e.x, e.y, dir)
			if e.floor == stop.circuit.villageFloor && stop.in.reached(e.x, e.y) {
				return true
			}
			break
		}
	}
	t.Errorf("closed step should occupy the entrance, got %d (%d,%d)", e.floor, e.x, e.y)
	return false
}

func checkFreightDoorLegs2735(t *testing.T, stage string, got, want int) bool {
	t.Helper()
	if got != want {
		t.Errorf("%s: shuttle legs got %d, want %d", stage, got, want)
		return false
	}
	return true
}

func assertFreightDoorReceipts2735(t *testing.T, e *entity, pickups, drops, settlements int) {
	t.Helper()
	var got [3]int
	for _, event := range e.aiActor.history {
		switch event.Kind {
		case "揽货":
			got[0]++
		case "交货":
			got[1]++
		case "货运结算":
			got[2]++
		}
	}
	if want := [3]int{pickups, drops, settlements}; got != want {
		t.Errorf("receipts pickup/delivery/settlement: got %v want %v", got, want)
	}
}
