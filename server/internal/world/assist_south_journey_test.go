package world

import (
	"sa/server/internal/proto"
	"slices"
	"strings"
	"testing"
)

func checkSouthNext(t *testing.T, w *World, e *entity, g, id string) {
	t.Helper()
	a := w.southNext(e, g)
	if a.id != id && !slices.Contains(a.choices, id) || id == "" && (len(a.choices) > 0 || !strings.Contains(a.hint, "停手")) {
		t.Errorf("south %s at %d want %s got %+v", g, e.floor, id, a)
	}
}
func TestSouthJourneyCatalog(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "south", 3300, 60, 74)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	exChar(w, id, func(e *entity) { equipGemTraveller(t, w, e) })
	w.AssistCatalog(id)
	m, ok := findLast[*proto.AssistCatalog](cl.take())
	if !ok {
		t.Fatal("no catalog")
	}
	for g, id := range map[string]string{southSeven: haroID, southEight: southPermit} {
		found := false
		for _, h := range m.Handoffs {
			if h.Group == g && h.Script == id {
				for _, s := range m.Scripts {
					if s.Native && s.ID == id {
						found = true
					}
				}
			}
		}
		if !found {
			t.Error("missing", g, id)
		}
	}
	b := &AIActorBrain{}
	for _, q := range []string{"南岛七连", "南岛八连"} {
		if h := b.QueryGuide(q); len(h) != 1 || !strings.Contains(h[0].Excerpt, q) {
			t.Error(q, h)
		}
	}
}

func TestSouthJourneyStart(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "jaja", 3000, 92, 97)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, int(c.ID), func(e *entity) {
		equipGemTraveller(t, w, e)
		checkSouthNext(t, w, e, southSeven, southToTam)
		if !walkAbu(t, w, e, southToTam) || e.floor != 3100 || e.eventNow(1) || e.eventDone(1) || e.char.Gold != 50000 {
			t.Error("arrival", e.floor, e.x, e.y)
		}
		checkSouthNext(t, w, e, southSeven, haroID)
	})
}

func TestSouthJourneyEvidence(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e := &entity{floor: 3100, inv: &inventory{}, pets: parsePets("")}
		hold := func(id int) { e.char.Pool = poolString([]*Item{w.newItem(g.Items[id])}) }
		stop := func(group, reason string) {
			t.Helper()
			a := w.southNext(e, group)
			if a.id != "" || len(a.choices) != 0 || !strings.Contains(a.hint, reason) {
				t.Errorf("want %s got %+v", reason, a)
			}
		}
		hold(13069)
		stop(southSeven, "寄放")
		e.char.Pool = ""
		e.setEventNow(1)
		e.setEventNow(20)
		stop(southSeven, "多个")
		e.clearEventNow(20)
		e.clearEventNow(1)
		e.setEventDone(1)
		hold(2414)
		stop(southSeven, "贝壳")
		e.char.Pool = ""
		e.setEventDone(8)
		stop(southSeven, "前置")
		e.setEventDone(7)
		e.setEventDone(6)
		checkSouthNext(t, w, e, southSeven, janID)
		e.setEventDone(18)
		e.setEventDone(19)
		for _, id := range []int{2481, 2447, 1264} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		if a := w.southNext(e, southEight); a.id != "" || len(a.choices) != 3 {
			t.Error(a)
		}
		e.setEventDone(17)
		checkSouthNext(t, w, e, southEight, ranchID)
		w.addItem(e.inv, w.newItem(g.Items[2593]))
		if a := w.southNext(e, southEight); a.id != "" || !slices.Equal(a.choices, []string{ranchID, janID}) {
			t.Error(a)
		}
		w.addItem(e.inv, w.newItem(g.Items[2589]))
		checkSouthNext(t, w, e, southEight, ranchID)
		stop(southSeven, "牧场")
	})
}
