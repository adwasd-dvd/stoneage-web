package world

import (
	"sa/server/internal/proto"
	"strings"
	"testing"
)

func checkGiiru(t *testing.T, w *World, e *entity, id string) {
	t.Helper()
	a := w.giiruNext(e)
	if a.id != id && (id == "" || a.option != id) || id == "" && !strings.Contains(a.hint, "五连到此停止") {
		t.Errorf("floor %d want %s got %+v", e.floor, id, a)
	}
}
func TestGiiruJourneyCatalog(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "giiru", 5000, 47, 32)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	exChar(w, id, func(e *entity) { equipGemTraveller(t, w, e) })
	w.AssistCatalog(id)
	m, ok := findLast[*proto.AssistCatalog](cl.take())
	if !ok {
		t.Fatal("missing catalog")
	}
	for group, key := range map[string]string{giiruGroup: compassWalk, giiruGroup + "-optional": giiruBrothers} {
		found := false
		for _, h := range m.Handoffs {
			if h.Group == group && h.Script == key {
				for _, s := range m.Scripts {
					if s.Native && s.ID == key {
						found = true
					}
				}
			}
		}
		if !found {
			t.Error("missing", group, key)
		}
	}
	b := &AIActorBrain{}
	if hits := b.QueryGuide("吉鲁岛五连"); len(hits) != 1 || !strings.Contains(hits[0].Excerpt, "五兄弟") {
		t.Error(hits)
	}
}

func TestGiiruJourneyEvidence(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		fresh := func(f int) *entity { return &entity{floor: f, inv: &inventory{}, pets: parsePets("")} }
		e := fresh(31610)
		put := func(id int) { w.addItem(e.inv, w.newItem(g.Items[id])) }
		hold := func(id int) { e.char.Pool = poolString([]*Item{w.newItem(g.Items[id])}) }
		stopped := func(msg string) {
			t.Helper()
			if a := w.giiruNext(e); a.id != "" || a.option != "" || !strings.Contains(a.hint, msg) {
				t.Errorf("want stop %s got %+v", msg, a)
			}
		}
		for gem := 2528; gem <= 2531; gem++ {
			put(gem)
		}
		if a := w.giiruNext(e); a.id != giiruBrothers || a.option != compassPrizeID {
			t.Error(a)
		}
		hold(2528)
		stopped("勾玉")
		e = fresh(5106)
		stopped("手选")
		e = fresh(31705)
		e.setEventDone(28)
		put(2517)
		checkGiiru(t, w, e, giiruBrothers)
		e.setEventNow(31)
		e.setEventNow(30)
		stopped("多个")
		e = fresh(5000)
		e.setEventNow(25)
		e.setEventDone(24)
		put(2499)
		checkGiiru(t, w, e, garunaParu)
		e.setEventNow(26)
		stopped("冲突")
		e = fresh(5000)
		e.setEventDone(24)
		put(2503)
		checkGiiru(t, w, e, garunaParu)
		hold(2414)
		stopped("贝壳")
		e = fresh(5000)
		put(2533)
		stopped("采矿证件")
		e = fresh(31803)
		e.setEventNow(27)
		put(2534)
		put(2534)
		checkGiiru(t, w, e, rexID)
		e = fresh(5000)
		hold(2527)
		stopped("已寄放")
		e = fresh(5000)
		e.setEventDone(27)
		stopped("不自动补票")
	})
}

func TestGiiruJourneyReadiness(t *testing.T) {
	w, db, _ := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "giiru-check", 31610, 25, 35)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	exChar(w, id, func(e *entity) { equipGemTraveller(t, w, e) })
	check := func(key, word string) {
		t.Helper()
		w.AssistCatalog(id)
		m, ok := findLast[*proto.AssistCatalog](cl.take())
		if !ok {
			t.Fatal("no catalog")
		}
		for _, h := range m.Handoffs {
			if h.Group == giiruGroup {
				if h.Script != key || !strings.Contains(h.Hint, word) {
					t.Errorf("want %s %s got %+v", key, word, h)
				}
				return
			}
		}
		t.Error("no journey")
	}
	check(giiruBrothers, "缺达那羽毛")
	exChar(w, id, func(e *entity) {
		w.placeOnFloor(e, 31706, 20, 5, 0)
		e.setEventDone(28)
		e.setEventDone(31)
		for i := range e.pets.Pets {
			e.pets.Pets[i] = &Pet{}
		}
	})
	check(antelopeID, "宠物空位")
	exChar(w, id, func(e *entity) {
		e.pets = parsePets("")
		e.setEventDone(54)
		w.placeOnFloor(e, 5000, 45, 53, 0)
	})
	check(garunaBon, "3000")
}

func TestGiiruJourneyTower(t *testing.T) {
	for _, leg := range []struct {
		floor, x, y int
		id          string
	}{{31601, 17, 65, giiruFirst}, {31602, 5, 52, giiruSecond}} {
		w, db, _ := setup(t)
		gemLibrary(t, w)
		c := newChar(t, db, "tower", leg.floor, leg.x, leg.y)
		cl := &fakeClient{}
		w.Enter(c, cl)
		exChar(w, int(c.ID), func(e *entity) {
			equipGemTraveller(t, w, e)
			checkGiiru(t, w, e, leg.id)
			if !walkAbu(t, w, e, leg.id) || e.floor != 31603 || e.x != 31 || e.y != 31 {
				t.Error("wrong stop", leg.id, e.floor, e.x, e.y)
			}
			checkGiiru(t, w, e, giiruGuard)
		})
	}
}
