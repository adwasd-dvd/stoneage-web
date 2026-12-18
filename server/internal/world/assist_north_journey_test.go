package world

import (
	"sa/server/internal/proto"
	"strings"
	"testing"
)

func checkNorthNext(t *testing.T, w *World, e *entity, group, want string) {
	t.Helper()
	for _, h := range w.northHandoffs(e, nil) {
		if h.Group == group {
			if h.Script != want {
				t.Errorf("%s at %d want %s got %s (%s)", group, e.floor, want, h.Script, h.Hint)
			}
			return
		}
	}
	t.Error("missing", group)
}

func TestNorthJourneyCatalog(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "journey", 1400, 90, 90)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	exChar(w, id, func(e *entity) { equipGemTraveller(t, w, e) })
	w.AssistCatalog(id)
	m, ok := findLast[*proto.AssistCatalog](cl.take())
	if !ok {
		t.Fatal("missing catalog")
	}
	for k, key := range map[string]string{northSix: marjuApproachID, northTen: mineID} {
		found := false
		for _, h := range m.Handoffs {
			if h.Group == k && h.Script == key {
				for _, a := range m.Scripts {
					if a.Native && a.ID == key {
						found = true
					}
				}
			}
		}
		if !found {
			t.Error(k, key, m.Handoffs)
		}
	}
	b := &AIActorBrain{}
	for _, q := range []string{"北岛六连", "北岛十连"} {
		hits := b.QueryGuide(q)
		if len(hits) != 1 || !strings.Contains(hits[0].Section, q) {
			t.Error(q, hits)
		}
	}
}

func checkNorthCounter(t *testing.T, w *World, e *entity, line string) {
	t.Helper()
	if id, hint, _ := w.northNext(e, northTen, nil); id != "" || !strings.Contains(hint, "手选「萨岛环岛 SOT-"+line+"」") {
		t.Error(id, hint)
	}
}

func TestNorthJourneyEvidence(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e := &entity{floor: 2000, x: 65, y: 58, inv: &inventory{}, pets: parsePets("")}
		for _, event := range []int{2, 3, 5, 9, 10, 11, 12, 13, 37, 38} {
			e.setEventDone(event)
		}
		for _, id := range []int{2474, 2415, 2448} {
			w.addItem(e.inv, w.newItem(g.Items[id]))
		}
		checkNorthNext(t, w, e, northSix, "")
		if id, _, alt := w.northNext(e, northTen, nil); id != sotApproach || alt != abuFromMarina {
			t.Error(id, alt)
		}
		if _, _, alt := w.northNext(e, northTen, map[int]int{abuWater: 1}); alt != "" {
			t.Error("stored water")
		}
		e.floor, e.x, e.y = 10006, 25, 50
		checkNorthNext(t, w, e, northTen, abuFromSixth)
		e.floor, e.x, e.y = 1000, 33, 57
		checkNorthCounter(t, w, e, "D")
		e.setEventDone(17)
		checkNorthCounter(t, w, e, "C")
		w.addItem(e.inv, w.newItem(g.Items[2575]))
		checkNorthNext(t, w, e, northTen, sotPrefix+"C-1")
		checkNorthNext(t, w, e, northSix, "")
		w.addItem(e.inv, w.newItem(g.Items[2576]))
		checkNorthNext(t, w, e, northTen, "")
		e = &entity{floor: 1300, inv: &inventory{}, pets: parsePets("")}
		e.setEventNow(37)
		checkNorthNext(t, w, e, northTen, "")
		w.addItem(e.inv, w.newItem(g.Items[2687]))
		checkNorthNext(t, w, e, northTen, northMail)
		e.setEventNow(13)
		checkNorthNext(t, w, e, northTen, "")
		e = &entity{floor: 1000, inv: &inventory{}, pets: parsePets("")}
		e.char.Pool = poolString([]*Item{w.newItem(g.Items[2474])})
		checkNorthNext(t, w, e, northTen, "")
		e.char.Pool = ""
		w.addItem(e.inv, w.newItem(g.Items[2477]))
		checkNorthNext(t, w, e, northTen, mineID)
		if w.mineEntry(e).GoldBudget != 0 {
			t.Error("repeat mining charge")
		}
	})
}
