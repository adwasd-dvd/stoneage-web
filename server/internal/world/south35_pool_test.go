package world

import (
	"strconv"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

// South Island 35 lines 4617-4747. Keep one unrelated ticket on deposit,
// and distinguish the storage counter from the separate warehouse menu.
func TestSouth35Pool(t *testing.T) {
	for _, at := range []struct{ floor, x, y, dir, nx, ny, start, sx, sy int }{
		{2009, 16, 34, 5, 17, 34, 2000, 62, 58},
		{7407, 16, 6, 3, 16, 4, 7407, 25, 6},
		{7119, 15, 8, 3, 15, 6, 7119, 19, 9},
		{7203, 6, 11, 3, 6, 9, 7203, 8, 12},
		{7305, 16, 18, 5, 17, 18, 7305, 20, 10},
	} {
		t.Run(strconv.Itoa(at.floor), func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "deposit", at.start, at.sx, at.sy)
			cl := &fakeClient{}
			id := int(c.ID)
			w.Enter(c, cl)
			var clerk int
			approach := func(e *entity) bool {
				if e.floor != at.start || e.x != at.sx || e.y != at.sy {
					t.Errorf("unexpected start %d %d,%d", e.floor, e.x, e.y)
					return false
				}
				if at.start == 2000 {
					south35Walk(w, e, aiWaypoint{x: 73, y: 103, exitFloor: 2009})
				}
				if e.floor == at.floor {
					south35Walk(w, e, aiWaypoint{x: at.x, y: at.y})
				}
				if e.floor != at.floor || e.x != at.x || e.y != at.y {
					t.Errorf("stuck %d %d,%d", e.floor, e.x, e.y)
					return false
				}
				return true
			}
			for _, i := range []int{13066, 13071, 13063} {
				if !poolable(g.Items[i]) {
					t.Errorf("cannot deposit %d", i)
				}
			}
			seed := func(e *entity) {
				e.char.Gold = 5000
				e.char.Pool = poolString([]*Item{w.newItem(g.Items[13066]), w.newItem(g.Items[13071]), w.newItem(g.Items[13063])})
			}
			check := func(w *World, e *entity) {
				pool := parsePool(e.char.Pool)
				if e.floor != 3300 || e.x != 69 || e.y != 51 || w.hasItem(e, 13071) || w.countItem(e, 13063) != 1 || e.char.Gold != 5000 || len(pool) != 1 || pool[0].ID != 13066 {
					t.Errorf("arrival %d %d,%d bag=%v pool=%d gold=%d", e.floor, e.x, e.y, residentScriptItemCounts(e), len(pool), e.char.Gold)
				}
			}
			exChar(w, id, func(e *entity) {
				if !approach(e) || !g.Tiles.Walkable(g.Floors[at.floor], at.x, at.y) {
					t.Errorf("bad counter position %d %d,%d", e.floor, e.x, e.y)
					return
				}
				for _, n := range w.floors[at.floor] {
					if n.x == at.nx && n.y == at.ny && n.npc != nil && n.npc.Function == "PoolItemShop" && !n.hidden() {
						clerk = n.id
						break
					}
				}
				e.dir = at.dir
				seed(e)
			})
			if clerk == 0 {
				t.Fatal("counter unavailable")
			}
			drawAfterFirstDeposit(t, w, cl, id, clerk, 13071, 13063)
			var slot int
			exChar(w, id, func(e *entity) { slot, _ = w.playerHeldFeather(e, 3300) })
			w.ItemUse(id, slot, 0)
			exChar(w, id, func(e *entity) { check(w, e) })
			<-w.Leave(id, cl)
			if !w.Flush(8 * time.Second) {
				t.Fatal("save")
			}
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(saved, &fakeClient{})
			walkToPermit := func(w *World, e *entity) {
				check(w, e)
				south35Walk(w, e, aiWaypoint{x: 60, y: 74})
				if e.floor != 3300 || e.x != 60 || e.y != 74 {
					t.Errorf("permit start %d %d,%d", e.floor, e.x, e.y)
				}
			}
			exChar(w, id, func(e *entity) { walkToPermit(w, e) })
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.aiActors.nextTick = w.now().Add(time.Hour)
				e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], at.start, at.sx, at.sy)
				seed(e)
				if at.start == 2000 {
					opts := w.itemOptions(e, scriptShortfall{Item: activities.ContractItem{ID: 13071}, Need: 1}, remedySource{noTrip: true})
					for _, o := range opts {
						if o.kind == remedyWithdraw && o.npc.id == clerk {
							t.Error("remote counter")
						}
					}
				}
				if !approach(e) {
					return
				}
				for _, ticket := range []int{13071, 13063} {
					p := contractProgram(e, activities.ContractRequires{Items: []activities.ContractItem{{ID: ticket, Name: g.Items[ticket].Name}}})
					remedies, blocked := w.residentScriptPreparation(e, p)
					if blocked != nil || len(remedies) != 1 || remedies[0].kind != remedyWithdraw || remedies[0].npc.id != clerk {
						t.Errorf("cannot plan withdrawal %d %+v %+v", ticket, blocked, remedies)
						return
					}
					for range 40 {
						if w.countItem(e, ticket) == 1 {
							break
						}
						if !w.prepareResidentScript(e, p, remedies[0]) {
							t.Error("withdrawal stopped")
							return
						}
						e.stepTokens = StepBurst
					}
				}
				if !w.residentScriptUseItem(e, []string{"feather:3300"}) {
					t.Error("resident flight")
					return
				}
				check(w, e)
				w.saveAIActor(e)
			})
			if w.Panics() != 0 || t.Failed() {
				t.Fatal("counter replay")
			}
			flushSaves(w)
			next := New(g, db, w.log, 1)
			defer close(next.saves)
			defer next.Flush(8 * time.Second)
			if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			a := next.aiActors.profiles[aiCompanionProfiles]
			walkToPermit(next, next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y))
		})
	}
}

func south35Walk(w *World, e *entity, goal aiWaypoint) {
	for _, dir := range w.aiResidentPath(e, goal) {
		e.stepTokens = StepBurst
		w.movePlayer(e, e.x, e.y, dir)
	}
}

// The unrelated first deposit stays in place as each selected row is removed.
func drawAfterFirstDeposit(t *testing.T, w *World, cl *fakeClient, id, clerk int, tickets ...int) {
	t.Helper()
	w.Talk(id, clerk)
	menu, ok := find[*proto.NpcWindow](cl.take())
	if !ok || menu.Seq != seqPoolStart {
		t.Fatal("no storage menu")
	}
	w.NpcWindowReply(id, clerk, menu.Seq, 0, "2")
	for _, ticket := range tickets {
		draw, ok := find[*proto.ShopWindow](cl.take())
		if !ok || draw.Mode != "draw" || len(draw.Items) < 2 ||
			draw.Items[1].Sealed || draw.Items[1].Slot != 2 || draw.Items[1].Name != w.game.Items[ticket].Name {
			t.Fatalf("missing %d in draw list", ticket)
		}
		w.NpcWindowReply(id, clerk, windowWire2799(t, w, id, clerk, seqPoolDraw, draw.Seq), 0, strconv.Itoa(draw.Items[1].Slot))
	}
	cl.take()
	w.NpcWindowReply(id, clerk, windowWire2799(t, w, id, clerk, seqPoolDraw, -1), 0, "0")
	w.NpcWindowReply(id, clerk, seqPoolStart, 0, "4")

}

// North Island 34 (376–390) and 37 (66–80) use the fishing village counter.
func TestNorthPoolDeparture(t *testing.T) {
	for _, tc := range []struct {
		name        string
		tickets     []int
		floor, x, y int
	}{
		{"34", []int{13061}, 1000, 92, 99},
		{"37", []int{13070, 13062, 13061}, 1400, 74, 104},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := setup(t)
			c := newChar(t, db, "northpool", 2009, 16, 34)
			cl := &fakeClient{}
			id := int(c.ID)
			w.Enter(c, cl)
			var clerk int
			exChar(w, id, func(e *entity) {
				e.dir = 5
				e.char.Gold = 5000
				pool := []*Item{w.newItem(g.Items[13066])}
				for _, ticket := range tc.tickets {
					if !poolable(g.Items[ticket]) {
						t.Errorf("cannot deposit %d", ticket)
					}
					pool = append(pool, w.newItem(g.Items[ticket]))
				}
				e.char.Pool = poolString(pool)
				for _, n := range w.floors[e.floor] {
					if n.x == 17 && n.y == 34 && n.npc != nil && n.npc.Function == "PoolItemShop" && !n.hidden() {
						clerk = n.id
						break
					}
				}
			})
			if clerk == 0 {
				t.Fatal("missing clerk")
			}
			drawAfterFirstDeposit(t, w, cl, id, clerk, tc.tickets...)
			var slot int
			exChar(w, id, func(e *entity) { slot, _ = w.playerHeldFeather(e, tc.floor) })
			if slot < 0 {
				t.Fatal("missing departure ticket")
			}
			w.ItemUse(id, slot, 0)
			check := func(e *entity) {
				pool := parsePool(e.char.Pool)
				if e.floor != tc.floor || e.x != tc.x || e.y != tc.y || e.char.Gold != 5000 || len(pool) != 1 || pool[0].ID != 13066 {
					t.Errorf("arrival %d %d,%d gold=%d pool=%d", e.floor, e.x, e.y, e.char.Gold, len(pool))
				}
				for i, ticket := range tc.tickets {
					want := 1
					if i == 0 {
						want = 0
					}
					if got := w.countItem(e, ticket); got != want {
						t.Errorf("ticket %d got %d want %d", ticket, got, want)
					}
				}
			}
			exChar(w, id, check)
			if w.Panics() != 0 {
				t.Fatal("panic during departure or reload")
			}
			<-w.Leave(id, cl)
			if !w.Flush(8 * time.Second) {
				t.Fatal("save")
			}
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(saved, &fakeClient{})
			exChar(w, id, check)
			if w.Panics() != 0 {
				t.Fatal("panic during departure or reload")
			}
		})
	}
}
