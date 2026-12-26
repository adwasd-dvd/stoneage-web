package world

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Probe the loaded gates and the first World movement, not a retry from the
// doorway. The inside landing is itself the outward gate; only a new step
// into that tile should activate it, never a stale move from the old floor.
func TestFreightGateFirstStep(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "freightFirstStep", 2000, 91, 90)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	var now time.Time
	var gold int
	var bag string
	w.Do(func() {
		now = w.now()
		w.now = func() time.Time { return now }
		e := w.players[id]
		w.Rules.EncounterRate = 0
		e.noenemy = 1 << 30
		e.char.Gold = 1000
		(*e.inv)[data.EquipSlots] = &Item{ID: 1811}
		gold, bag = e.char.Gold, e.inv.String()
	})
	position := func(t *testing.T, want [3]int, epoch int) {
		t.Helper()
		w.Do(func() {
			e := w.players[id]
			if [3]int{e.floor, e.x, e.y} != want || e.moveEpoch != epoch {
				t.Errorf("position got floor=%d (%d,%d) epoch=%d, want %v epoch=%d", e.floor, e.x, e.y, e.moveEpoch, want, epoch)
			}
			if e.char.Gold != gold || e.inv.String() != bag {
				t.Error("moving through a gate must not alter cash or items")
			}
		})
	}
	for _, gate := range []struct {
		name     string
		from, to [3]int
	}{
		{"samugir", [3]int{1000, 63, 117}, [3]int{1011, 10, 15}},
		{"marinas", [3]int{2000, 103, 80}, [3]int{2011, 15, 21}},
		{"jaja", [3]int{3000, 105, 66}, [3]int{3011, 15, 21}},
		{"karutana", [3]int{4000, 55, 93}, [3]int{4011, 15, 21}},
	} {
		t.Run(gate.name, func(t *testing.T) {
			from, to := gate.from, gate.to
			in, ok := w.game.WarpAt(from[0], from[1], from[2])
			out, back := w.game.WarpAt(to[0], to[1], to[2])
			if !ok || in.Period != "M" || in.Free != "" || [3]int{in.ToFloor, in.ToX, in.ToY} != to ||
				!back || out.Period != "" || out.Free != "" || [3]int{out.ToFloor, out.ToX, out.ToY} != from {
				t.Fatalf("loaded gates: entrance %+v, return %+v", in, out)
			}
			f := w.game.Floors[from[0]]
			approach := -1
			var sx, sy int
			for dir, m := range MOVE {
				x, y := from[1]-m[0], from[2]-m[1]
				_, warp := w.game.WarpAt(from[0], x, y)
				if !warp && w.game.Tiles.Walkable(f, x, y) && w.game.Tiles.CanStep(f, x, y, from[1], from[2]) {
					approach, sx, sy = dir, x, y
					break
				}
			}
			if approach < 0 {
				t.Fatal("no native approach to the entrance")
			}
			for _, phase := range []struct {
				name   string
				second int64
				open   bool
			}{{"last_closed_second", 3696, false}, {"first_open_second", 3697, true},
				{"open_middle", 4000, true}, {"last_open_second", 4909, true}, {"first_closed_second", 4910, false}} {
				t.Run(phase.name, func(t *testing.T) {
					rounds := 1
					if phase.name == "open_middle_cold" {
						rounds = 10
					}
					for round := 1; round <= rounds; round++ {
						t.Run(fmt.Sprintf("step_%02d", round), func(t *testing.T) {
							start := [3]int{from[0], sx, sy}
							w.Do(func() {
								now = time.Unix(saEra+phase.second, 0)
								e := w.players[id]
								w.placeOnFloor(e, from[0], sx, sy, approach)
								e.stepTokens, e.lastStep = StepBurst, time.Time{}
								if phase.warm {
									// Separately seed the memo as if the same landing had been sent before.
									w.landingView(e, to[0], to[1], to[2])
								} else {
									delete(e.landingViews, to[0])
								}
							})
							source, ok := find[*proto.EnterFloor](client.take())
							if !ok || [3]int{source.Floor, source.X, source.Y} != start || source.MoveEpoch <= 0 {
								t.Fatalf("unsynchronized source floor: %+v", source)
							}
							epoch := source.MoveEpoch
							w.MoveFromEntry(id, sx, sy, approach, epoch)
							msgs := client.take()
							var entries, corrections, timeNotices int
							for _, m := range msgs {
								switch m := m.(type) {
								case *proto.EnterFloor:
									entries++
									if [3]int{m.Floor, m.X, m.Y} != to || m.MoveEpoch != epoch+1 || (m.Landing != nil) == phase.warm {
										t.Errorf("unexpected EnterFloor: floor=%d (%d,%d), epoch=%d, inline map=%t", m.Floor, m.X, m.Y, m.MoveEpoch, m.Landing != nil)
									}
								case *proto.PosCorrect:
									corrections++
									if m.X != from[1] || m.Y != from[2] || m.Dir != approach {
										t.Errorf("wrong gate correction: %+v", m)
									}
								case *proto.ChatMsg:
									if strings.Contains(m.Text, "入口仅在游戏内早晨开放") {
										timeNotices++
									}
								}
							}
							if !phase.open {
								if entries != 0 || corrections != 1 || timeNotices != 1 {
									t.Errorf("closed step: %d EnterFloor, %d PosCorrect, %d time notices", entries, corrections, timeNotices)
								}
								position(t, from, epoch)
								return
							}
							if entries != 1 || corrections != 0 || timeNotices != 0 {
								t.Errorf("first open step: %d EnterFloor, %d PosCorrect, %d time notices", entries, corrections, timeNotices)
							}
							position(t, to, epoch+1)
							// An obsolete source step after a real arrival is not a new indoor step.
							w.MoveFromEntry(id, sx, sy, approach, epoch)
							stale := client.take()
							if _, ok := find[*proto.EnterFloor](stale); ok {
								t.Error("stale source move changed the floor")
							}
							if _, ok := find[*proto.PosCorrect](stale); ok {
								t.Error("stale source move corrected the new position")
							}
							position(t, to, epoch+1)
							dir, ok := walkableStep(w.game, w.game.Floors[to[0]], to[1], to[2])
							if !ok {
								t.Fatal("no non-warp step away from the landing")
							}
							indoor := [3]int{to[0], to[1] + MOVE[dir][0], to[2] + MOVE[dir][1]}
							w.Do(func() { now = now.Add(time.Second) })
							w.MoveFromEntry(id, to[1], to[2], dir, epoch+1)
							ordinary := client.take()
							if _, ok := find[*proto.EnterFloor](ordinary); ok {
								t.Error("first indoor step triggered another warp")
							}
							if _, ok := find[*proto.PosCorrect](ordinary); ok {
								t.Error("first indoor step was rejected")
							}
							position(t, indoor, epoch+1)
							if phase.warm {
								// Deliberately step into the return tile after the morning window.
								// This is a real second migration, unlike the initial landing itself.
								w.Do(func() { now = time.Unix(saEra+4910, 0) })
								w.MoveFromEntry(id, indoor[1], indoor[2], (dir+4)%len(MOVE), epoch+1)
								exit := client.take()
								msg, ok := find[*proto.EnterFloor](exit)
								if !ok || [3]int{msg.Floor, msg.X, msg.Y} != from || msg.MoveEpoch != epoch+2 {
									t.Errorf("explicit return step: %+v", msg)
								}
								if _, ok := find[*proto.PosCorrect](exit); ok {
									t.Error("explicit return was rejected")
								}
								position(t, from, epoch+2)
							}
						})
					}
				})
			}
			t.Run("open_non_time_rejections", func(t *testing.T) {
				start := [3]int{from[0], sx, sy}
				w.Do(func() {
					now = time.Unix(saEra+4000, 0)
					e := w.players[id]
					w.placeOnFloor(e, from[0], sx, sy, approach)
					e.stepTokens, e.lastStep = StepBurst, time.Time{}
				})
				source, ok := find[*proto.EnterFloor](client.take())
				if !ok || source.MoveEpoch <= 1 {
					t.Fatalf("cannot form a nonzero stale epoch: %+v", source)
				}
				epoch := source.MoveEpoch
				w.MoveFromEntry(id, sx, sy, approach, epoch-1)
				if got := client.take(); len(got) != 0 {
					t.Errorf("obsolete epoch should receive no reply; got %d messages", len(got))
				}
				position(t, start, epoch)
				w.MoveFromEntry(id, from[1], from[2], approach, epoch)
				msgs := client.take()
				correction, ok := find[*proto.PosCorrect](msgs)
				if !ok || correction.X != sx || correction.Y != sy {
					t.Errorf("wrong source should correct to the approach tile: %+v", correction)
				}
				if _, ok := find[*proto.EnterFloor](msgs); ok {
					t.Error("wrong source changed floors")
				}
				if _, ok := find[*proto.ChatMsg](msgs); ok {
					t.Error("wrong source was reported as closed")
				}
				position(t, start, epoch)
			})
		})
	}
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
