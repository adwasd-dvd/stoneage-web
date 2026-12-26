package world

import (
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestResidentFreightDoorInterruptedOrder2735(t *testing.T) {
	game := testWorldGame(t)
	for _, mode := range []string{"sqlite_reload_at_closed_door", "cancel_at_closed_door", "trade_rejects_open_door", "open_door_no_path_expires"} {
		t.Run(mode, func(t *testing.T) {
			now := time.Unix(saEra+3600, 0)
			opening := time.Unix(saEra+3697, 0)
			path := filepath.Join(t.TempDir(), "freight.db")
			open := func() *World {
				t.Helper()
				db, err := store.OpenSQLite(path)
				if err != nil {
					t.Fatal(err)
				}
				return New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
			}
			w := open()
			closeWorld := func() {
				t.Helper()
				closed := w
				w = nil
				flushed := closed.Flush(5 * time.Second)
				close(closed.saves)
				if err := closed.db.Close(); err != nil || !flushed {
					t.Fatalf("fixture: closing save queue / SQLite: flushed=%v err=%v", flushed, err)
				}
			}
			defer func() {
				if w != nil {
					closeWorld()
				}
			}()
			e := freightDoorResident2735(t, w, &now)
			if e == nil {
				return
			}
			r := e.aiActor.resident
			source, destination := &samugirFreight, &fishingFreight
			from, sourceOK := w.freightEntrance(source)
			door, doorOK := w.freightEntrance(destination)
			clerk := w.freightClerk(source)
			counter := w.freightClerk(destination)
			_, good, margin := w.residentFreightQuote(clerk, destination)
			if !sourceOK || !doorOK || door.Period != "M" || counter == nil || margin <= 0 || good.price <= 0 {
				t.Fatal("fixture: missing native freight door or quote")
			}
			feather := residentFreightFeatherID(destination, false)
			if def := game.Items[feather]; def == nil || w.addItem(e.inv, w.newItem(def)) < 0 {
				t.Fatal("fixture: missing held return feather")
			}
			r.freightAccount.ShuttleLegs = 1
			w.placeOnFloor(e, from.ToFloor, from.ToX, from.ToY, 0)
			cash := e.char.Gold
			if !checkFreightDoorLegs2735(t, "before pickup payment", r.freightAccount.ShuttleLegs, 1) {
				return
			}
			for i := 0; i < 150 && !residentHasFreight(e); i++ {
				now = now.Add(200 * time.Millisecond)
				e.stepTokens = StepBurst
				w.residentFreightTrade(e, source, destination, -1)
			}
			if !checkFreightDoorLegs2735(t, "after pickup payment", r.freightAccount.ShuttleLegs, 1) {
				return
			}
			order := r.freightAccount // freeze the value, not the live field
			if order.Cargo != destination.cargo || order.Units <= 0 || order.Deposit != order.Units*good.price || order.Started == 0 {
				t.Fatalf("fixture: not a paid native order: %+v", order)
			}
			id, key := e.char.ID, e.aiActor.key
			assertPaid := func(stage string) {
				t.Helper()
				if !checkFreightDoorLegs2735(t, stage, r.freightAccount.ShuttleLegs, 1) {
					t.FailNow()
				}
				if e.char.ID != id || e.aiActor.key != key || r.freightAccount != order || w.countItem(e, order.Cargo) != order.Units ||
					w.countItem(e, feather) != 1 || e.char.Gold != cash-order.Deposit {
					t.Fatalf("%s: original shipment changed: order=%+v want=%+v gold=%d cargo=%d feathers=%d", stage, r.freightAccount, order, e.char.Gold, w.countItem(e, order.Cargo), w.countItem(e, feather))
				}
				assertFreightDoorReceipts2735(t, e, 1, 0, 0)
			}
			// The road is outside these cases. Move no inventory or receipt by
			// hand, just stage the same carrier on the destination's approach.
			w.placeOnFloor(e, destination.circuit.villageFloor, 104, 81, 0)
			atClosedTile := mode == "sqlite_reload_at_closed_door" || mode == "cancel_at_closed_door"
			if atClosedTile {
				if !stepOntoClosedFreightDoor2735(t, w, e, destination) {
					return
				}
			} else {
				now = opening
				if route := w.aiResidentPath(e, destination.in); len(route) != 1 || w.warpClosedReason(door) != "" {
					t.Fatalf("fixture: baseline must have a legal open first step, route=%v", route)
				}
			}
			x, y := e.x, e.y
			assertOutside := func(stage string) {
				t.Helper()
				if e.floor != destination.circuit.villageFloor || e.x != x || e.y != y {
					t.Fatalf("%s: changed authoritative position: %d (%d,%d)", stage, e.floor, e.x, e.y)
				}
				assertPaid(stage)
			}
			w.startResidentScript(e, &residentFreightScript)
			run := r.script
			if run == nil {
				t.Fatal("fixture: script not started")
			}
			pc := run.pc
			tickScript := func() {
				e.stepTokens = StepBurst
				w.stepResidentScript(e)
			}
			assertRun := func(stage string) {
				t.Helper()
				if r.script != run || run.pc != pc || run.freightResult != nil {
					t.Fatalf("%s: unsettled freight advanced or replaced its step: pc=%d want=%d", stage, run.pc, pc)
				}
				assertOutside(stage)
			}
			assertPaused := func(reason string) {
				t.Helper()
				if r.script != nil || run.pc != pc || run.freightResult != nil || w.aiActors.activeScriptTrials != 0 {
					t.Fatalf("%s: old freight run advanced or still occupies a script slot", reason)
				}
				var pauses int
				for _, event := range e.aiActor.history {
					if event.Kind == "脚本暂停" && strings.Contains(event.Text, reason) {
						pauses++
					}
				}
				if pauses != 1 {
					t.Fatalf("expected one script stop for %q, got %d", reason, pauses)
				}
				assertOutside(reason)
			}
			if atClosedTile {
				tickScript()
				assertRun("wait on closed entrance")
				if run.stagnant != 0 || w.residentTripCommitment(e) != "freight" || w.residentEscapeSafe(e) || w.requestResidentReentry(e) || r.escape.pending != nil {
					t.Fatal("closed wait must not consume the route budget or use unsafe autonomous relog with cargo")
				}
			}
			switch mode {
			case "sqlite_reload_at_closed_door":
				// Persist the occupied door, then close the actual DB. The old
				// script is session-only; delivery must recover via the paid order.
				w.saveAIActor(e)
				closeWorld()
				w = open()
				w.now = func() time.Time { return now }
				if !loadFreightDoorResidents2735(t, w) {
					return
				}
				p := w.aiActors.profiles[aiCompanionProfiles]
				r = p.resident
				if !checkFreightDoorLegs2735(t, "SQLite readback before placement", r.freightAccount.ShuttleLegs, 1) {
					return
				}
				if p.char.ID != id || p.key != key || p.char.Floor != destination.circuit.villageFloor || p.char.X != x || p.char.Y != y || r.freightAccount != order || r.script != nil || r.scriptCheckpoint != nil {
					t.Fatalf("SQLite restore did not recover the original position and receipt before placement: %+v", r.freightAccount)
				}
				e = w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
				if e == nil {
					t.Fatal("fixture: cannot place restored carrier")
				}
				e.noenemy = 1
				assertOutside("SQLite restore")
				if !w.residentDeliveryStep(e) {
					t.Fatal("restored shipment not waiting at the closed entrance")
				}
				assertOutside("wait after restore")
				now = opening
			case "cancel_at_closed_door":
				// Existing cancellation branch: return for supplies ends the
				// script, not the transaction. The return itself is out of scope.
				r.returning = true
				tickScript()
				assertPaused("先处理补给或队伍活动")
				for range 3 {
					tickScript()
				}
				assertPaused("先处理补给或队伍活动")
				r.returning = false
				now = opening
			case "trade_rejects_open_door":
				// An occupied trade state reaches the native movement rejection,
				// not a fabricated lost or late client acknowledgement.
				client := &fakeClient{}
				sink := e.client
				e.client, e.trade = client, &trade{}
				tickScript()
				e.client, e.trade = sink, nil
				msgs := client.take()
				correction, corrected := find[*proto.PosCorrect](msgs)
				_, entered := find[*proto.EnterFloor](msgs)
				if !corrected || entered || correction.X != x || correction.Y != y || w.warpClosedReason(door) != "" || run.stagnant == 0 {
					t.Fatalf("expected non-time native reject at (%d,%d): correction=%+v entered=%v stagnant=%d", x, y, correction, entered, run.stagnant)
				}
				assertRun("native move rejected during trade")
			case "open_door_no_path_expires":
				def := game.Items[2844]
				if def == nil || !def.BlocksWalk {
					t.Fatal("fixture: missing native blocking ground item")
				}
				var blockers []*entity
				for _, offset := range MOVE {
					bx, by := x+offset[0], y+offset[1]
					if game.Tiles.Walkable(game.Floors[e.floor], bx, by) {
						blockers = append(blockers, w.putGround(e.floor, bx, by, "item", def.Name, def.ID, &ground{item: w.newItem(def)}))
					}
				}
				if route := w.aiResidentPath(e, destination.in); len(route) != 0 {
					t.Fatalf("fixture: open door still reachable: %v", route)
				}
				// The walls persist in this fixture (no World.Run/ground aging).
				// Follow the normal no-path 5s backoff to the original deadline.
				deadline := run.expires
				for i := 0; now.Before(deadline); i++ {
					if i >= 245 || w.warpClosedReason(door) != "" {
						t.Fatal("fixture: deadline must be bounded inside opening")
					}
					tickScript()
					assertRun("open entrance, no traversable step")
					if e.aiActor.nextStep != now.Add(5*time.Second) || run.stagnant == 0 {
						t.Fatal("true no-path must back off, not reset as a scheduled wait")
					}
					now = e.aiActor.nextStep
				}
				tickScript()
				assertPaused("本次脚本时段结束")
				for _, blocker := range blockers {
					w.removeGround(blocker)
				}
			}
			t.Logf("handoff=%s outside=%d (%d,%d) previousPC=%d sameRun=%v maxRunAge=%s gold=%d deposit=%d cargo=%d units=%d", mode, e.floor, e.x, e.y, pc, r.script == run, run.expires.Sub(run.entryAt), e.char.Gold, order.Deposit, order.Cargo, order.Units)
			resume := func() {
				if r.script == run {
					tickScript()
					return
				}
				if r.script != nil {
					t.Fatal("unexpected new freight script")
				}
				e.stepTokens = StepBurst
				if !w.residentDeliveryStep(e) {
					t.Fatal("paid shipment did not resume at native delivery step")
				}
			}
			if atClosedTile {
				resume()
				if e.floor != destination.circuit.villageFloor || destination.in.reached(e.x, e.y) {
					t.Fatalf("recovery must take one legal step off occupied door: %d (%d,%d)", e.floor, e.x, e.y)
				}
				assertPaid("off occupied door")
			}
			resume()
			if e.floor != door.ToFloor || e.x != door.ToX || e.y != door.ToY || (mode == "trade_rejects_open_door" && (r.script != run || run.pc != pc)) {
				t.Fatalf("recoverable entrance did not reach the expected landing and original delivery step: %d (%d,%d)", e.floor, e.x, e.y)
			}
			assertPaid("confirmed landing")
			for i := 0; i < 150 && residentHasFreight(e); i++ {
				now = now.Add(250 * time.Millisecond)
				resume()
				if e.floor != door.ToFloor {
					t.Fatal("left the station before settling the original order")
				}
				if residentHasFreight(e) {
					assertPaid("walking to original order counter")
				}
			}
			if !residentHasFreight(e) && !checkFreightDoorLegs2735(t, "immediately after clearing cargo", r.freightAccount.ShuttleLegs, 0) {
				return
			}
			net := order.Units * margin
			for range 3 {
				tickScript() // no late execution of the old run
			}
			if !residentCounter(counter).reached(e.x, e.y) || residentHasFreight(e) || r.freightAccount.Cargo != 0 || r.script != nil ||
				e.char.Gold != cash+net || w.countItem(e, feather) != 1 || (mode == "trade_rejects_open_door" && (run.freightResult == nil || *run.freightResult != net)) {
				t.Fatalf("settlement: cash=%d want=%d floor=%d (%d,%d) residual=%+v", e.char.Gold, cash+net, e.floor, e.x, e.y, r.freightAccount)
			}
			checkFreightDoorLegs2735(t, "after settlement and late ticks", r.freightAccount.ShuttleLegs, 0)
			assertFreightDoorReceipts2735(t, e, 1, 1, 1)
			t.Logf("%s: one native settlement at %d (%d,%d), cargo=%d units=%d deposit=%d net=%+d heldFeather=1", mode, e.floor, e.x, e.y, order.Cargo, order.Units, order.Deposit, net)
		})
	}
}
