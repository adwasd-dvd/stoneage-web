package world

import (
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestMarefiaQuarry(t *testing.T) {
	for _, route := range []string{mmQuarry, mmDoor} {
		t.Run(route, func(t *testing.T) {
			w, db, g := setup(t)
			loadSealLibrary(t, w, false)
			c := newChar(t, db, "mm-road", 5000, 45, 53)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			level := sceneryLevel(route)
			w.Do(func() {
				e := w.players[id]
				w.Rules.EncounterRate = 0
				e.char.Level = 80
				e.char.HP, e.char.MP = w.maxHPMP(e)
				m := w.petFromEnemy(g.Battle.Enemies[1479])
				m.bindMarefiaOwner(e.char.ID)
				m.Level, m.LimitLevel = level, level
				m.HP = w.petMaxHP(m)
				e.pets.Pets[0] = m
				w.petsChanged(e)
				if s, _ := w.marefiaJourney(e); s != "" {
					t.Error("before rite", s)
				}
				e.setEventDone(4)
				e.char.Level = 64
				if s, _ := w.marefiaJourney(e); s != "" {
					t.Error("below gate level", s)
				}
				e.char.Level = 65
				if level == 65 {
					for _, lv := range []int{65, 79} {
						e.char.Level = lv
						if s, h := w.marefiaJourney(e); s != "" || !strings.Contains(h, "80") {
							t.Errorf("lv=%d offered premature door trip %s %s", lv, s, h)
						}
					}
					e.char.Level = 80
				}
				for _, pt := range [][3]int{{5000, 35, 34}, {300, 215, 329}} {
					probe := *e
					probe.floor, probe.x, probe.y = pt[0], pt[1], pt[2]
					want := mmGateRoad
					if pt[0] == 5000 {
						want = fordTripFor(level).walk
					}
					if step, h := w.marefiaJourney(&probe); step != want {
						t.Error("gate approach", pt, step, h)
					}
				}
				if level == 65 {
					inv := *e.inv
					for w.freeBagSlots(e) > 2 {
						if w.addItem(e.inv, w.newItem(g.Items[1506])) < 0 {
							t.Error("bag setup")
							return
						}
					}
					if s, h := w.marefiaJourney(e); s != "" || !strings.Contains(h, "三个道具空位") {
						t.Error("two slots", s, h)
					}
					*e.inv = inv
				}
			})
			runStep := marefiaWalkRunner(t, w, id)
			enterMMGate(t, w, cl, id)
			relogin := func() {
				t.Helper()
				<-w.Leave(id, cl)
				flushSaves(w)
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				w.Enter(saved, cl)
			}
			for _, f := range []int{30301, 30305, 30306, 30305, 30306, 300} {
				runStep(route, f)
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
				relogin()
			}
			runStep(route, 0)
			var x, y, d, f int
			var m *Pet
			visit := func() {
				t.Helper()
				w.Do(func() {
					e := w.players[id]
					f = w.importedAssistRoutes[route].floor
					m = e.pets.Pets[0]
					if m == nil || m.Level != level || m.Owner != e.char.ID {
						t.Error("missing MM")
						return
					}
					x, y = e.x, e.y
					d, _ = walkableStep(g, g.Floors[f], x, y)
					e.dir = d
					if e.floor != f {
						t.Error("wrong stop", e.floor)
					}
				})
				if t.Failed() {
					t.FailNow()
				}
				talkAtGrowthStation(t, w, cl, id, m, level, f, x, y, d)
			}
			visit()
			relogin()
			w.Do(func() {
				e := w.players[id]
				pet := e.pets.Pets[0]
				if pet == nil || pet.LimitLevel != level+5 || level == 65 && w.countItem(e, 19688) != 3 {
					t.Error("lost scenery reward")
				}
			})
			if t.Failed() {
				t.FailNow()
			}
			// Another real conversation after reload must not grant another set of flowers.
			visit()
		})
	}
}

func enterMMGate(t *testing.T, w *World, cl *fakeClient, id int) {
	t.Helper()
	runStep := marefiaWalkRunner(t, w, id)
	// Exercise the manual gate as well as the uninterrupted route.
	w.Do(func() {
		if route, hint := w.marefiaJourney(w.players[id]); route != fordTripFor(w.players[id].pets.Pets[0].Level).walk {
			t.Error(route, hint)
		}
	})
	runStep(mmGateRoad, 0)
	var gate int
	w.Do(func() {
		e := w.players[id]
		if n := w.mmCaveGate(); n != nil && chebyshev(e, n) == 1 {
			gate = n.id
		}
	})
	if gate == 0 {
		t.Fatal("missing gate")
	}
	cl.take()
	w.Talk(id, gate)
	win, ok := find[*proto.NpcWindow](cl.take())
	if !ok || win.ID != gate || win.Buttons != BtnYes|BtnNo {
		t.Fatalf("gate window %+v", win)
	}
	w.NpcWindowReply(id, gate, win.Seq, BtnYes, "")
	w.Do(func() {
		e := w.players[id]
		if e.floor != 30301 || e.x != 23 || e.y != 37 {
			t.Error("gate exit", e.floor, e.x, e.y)
		}
	})
}
