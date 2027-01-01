package world

import (
	"fmt"

	"sa/server/internal/data"
)

// Test-only bridge for qa_live_drop_2708_test.go (package world_test).
// It places items and schedules one fight. It never answers a drop request.

type QALiveState2708 struct {
	Pile, Other, Receipt, Ground int
	Instance                     string
	Fight, Trade, Look, Stall    bool
}

// QALiveSpot2708 finds two neighbouring tiles of one ordinary wild area.
func QALiveSpot2708(g *data.Game) (x, y, dir int, ok bool) {
	f, a := g.Floors[100], g.Battle.AreaAt(100, 650, 450)
	if f == nil || a == nil {
		return
	}
	for y = a.Y1 + 2; y <= a.Y2-2; y++ {
		for x = a.X1 + 2; x <= a.X2-2; x++ {
			for dir = 0; dir < 8; dir++ {
				nx, ny := x+MOVE[dir][0], y+MOVE[dir][1]
				_, warp := g.WarpAt(100, nx, ny)
				_, here := g.WarpAt(100, x, y)
				if g.Tiles.Walkable(f, x, y) && g.Tiles.CanStep(f, x, y, nx, ny) && !warp && !here &&
					g.Battle.AreaAt(100, x, y) == a && g.Battle.AreaAt(100, nx, ny) == a {
					return x, y, dir, true
				}
			}
		}
	}
	return
}

// QALiveGive2708 puts a stack in the first bag cell and a separate one beside it.
func QALiveGive2708(w *World, id, item, pile int) (err error) {
	w.Do(func() {
		e, def := w.players[id], w.game.Items[item]
		if e == nil || def == nil {
			err = fmt.Errorf("NO_EVIDENCE: player or item missing")
			return
		}
		for i := range 2 {
			it := w.newItem(def)
			it.Pile = pile
			if !w.stwDiscardable(it, def) {
				err = fmt.Errorf("NO_EVIDENCE: item %d is not eligible for the STW channel", item)
				return
			}
			e.inv[data.EquipSlots+i] = it
		}
		w.itemsChanged(e)
	})
	return
}

func QALiveFill2708(w *World, id int) {
	w.Do(func() {
		e := w.players[id]
		for _, m := range MOVE {
			if w.tileFree(e.floor, e.x+m[0], e.y+m[1], "item", "gold") {
				w.putGround(e.floor, e.x+m[0], e.y+m[1], "gold", "1 Stone", 24050, &ground{gold: 1})
			}
		}
	})
}

// QALiveHold2708 parks the world goroutine, so the three client frames can be
// written back to back while the order behind them is fixed. queued counts the
// commands that sessions have handed over and that have not run yet.
func QALiveHold2708(w *World) (queued func() int, release func()) {
	in, gate := make(chan struct{}), make(chan struct{})
	w.cmds <- func() { // not through Do: nothing may drain the inbox here
		close(in)
		<-gate
		select {
		case <-w.wake:
		default:
		}
	}
	<-in
	return func() int { return len(w.cmds) }, func() { close(gate) }
}

// QALiveFight2708 schedules a real fight for id. after=false queues it as the
// next command. after=true lets it run inside the next Do, once its own command
// has returned and before its caller (the session) may read another frame.
// duel=true starts it from the neighbour, the only way into a fight at an own stall.
func QALiveFight2708(w *World, id, by int, duel, after bool) {
	f := func() {
		e, o := w.players[id], w.players[by]
		if !duel {
			w.tryHumanStayEncounter(e)
		} else if w.duelEnabled(o, e) {
			w.startDuel(o, e)
		}
	}
	if !after {
		w.cmds <- func() { w.safe(f) }
		return
	}
	w.inboxMu.Lock()
	w.inbox = append(w.inbox, f)
	w.inboxMu.Unlock()
}

func QALiveView2708(w *World, id, item int) (v QALiveState2708) {
	w.Do(func() {
		e := w.players[id]
		if e == nil {
			return
		}
		const s = data.EquipSlots
		if it := e.inv[s]; it != nil {
			v.Pile, v.Instance = it.count(), necklaceID(it)
		}
		if it := e.inv[s+1]; it != nil {
			v.Other = it.count()
		}
		if len(e.dropCounts) > s {
			v.Receipt = e.dropCounts[s]
		}
		for _, o := range w.floors[e.floor] {
			if o.kind == "item" && o.ground != nil && o.ground.item != nil && o.ground.item.ID == item && o.ground.owner == e.char.ID {
				v.Ground++
			}
		}
		v.Fight, v.Trade, v.Look, v.Stall = e.fight != nil, e.trade != nil, e.buying != nil, e.stall != nil
	})
	return
}
