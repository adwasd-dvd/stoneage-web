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
	if a.id != id && !slices.Contains(a.choices, id) || id == "" && !strings.Contains(a.hint, "停手") {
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

func TestSouthJourneyTiger(t *testing.T) {
	w, db, g := setup(t)
	gemLibrary(t, w)
	c := newChar(t, db, "tigerwalk", 3400, 60, 50)
	cl := &fakeClient{}
	w.Enter(c, cl)
	exChar(w, int(c.ID), func(e *entity) {
		equipGemTraveller(t, w, e)
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: "marlon-house"})
		if task == nil {
			t.Error(res)
			return
		}
		k := w.assistHelpPlan(e, task).QuestKnowledge
		if k == nil || !strings.Contains(k.Next, "亲自") {
			t.Error(k)
		}
	})
	w.Do(func() {
		e := &entity{floor: 3400, x: 59, y: 72, inv: &inventory{}, pets: parsePets("")}
		w.addItem(e.inv, w.newItem(g.Items[2456]))
		checkSouthNext(t, w, e, southSeven, marlonVillage)
		e.x, e.y = 58, 49
		checkSouthNext(t, w, e, southSeven, "marlon-field")
		e.floor, e.x, e.y = 200, 298, 928
		if a := w.southTiger(e); a.id != "" || !strings.Contains(a.hint, "手动捕获") {
			t.Error(a)
		}
		e.inv = &inventory{}
		e.pets.Pets[0] = &Pet{TempNo: 524, Level: 15, GetLevel: 15, HP: 1, Owner: e.char.ID}
		if a := w.southTiger(e); a.id != "marlon-return" {
			t.Error(a)
		}
		for _, n := range []int{1, 6, 7, 8, 17, 18, 19, 20, 21, 22} {
			e.setEventDone(n)
		}
		for _, n := range []int{2481, 1264} {
			w.addItem(e.inv, w.newItem(g.Items[n]))
		}
		pet := e.pets.Pets[0]
		pet.FreeName = marlonPetName
		if a := w.southTiger(e); a.id != "marlon-return" {
			t.Error(a)
		}
		original := *pet
		for name, change := range map[string]func(){
			"pet.Guard":      func() { pet.Guard = true },
			"pet.Items":      func() { pet.Items = []*Item{{ID: 1959}} },
			"pet.MailItem":   func() { pet.MailItem = &Item{ID: 1959} },
			"pet.Trans":      func() { pet.Trans = 1 },
			"pet.Fused":      func() { pet.Fused = 1 },
			"pet.GetLevel":   func() { pet.GetLevel = 1 },
			"pet.Rare":       func() { pet.Rare = 1 },
			"pet.AutoSwap":   func() { pet.AutoSwap = true },
			"e.pets.Battle":  func() { e.pets.Battle = 0 },
			"e.pets.Ride":    func() { e.pets.Ride = 0 },
			"e.pets.Standby": func() { e.pets.Standby = 1 },
			"pet.HP":         func() { pet.HP = 0 },
		} {
			*pet = original
			e.pets.Battle, e.pets.Ride, e.pets.Standby = -1, -1, 0
			change()
			for _, route := range []string{southSeven, southEight} {
				a := w.southNext(e, route)
				if a.id != "" || slices.Contains(a.choices, "marlon-return") || !strings.Contains(a.hint, "保留旧宠") {
					t.Errorf("%s %s: %+v", route, name, a)
				}
			}
		}
	})
}

func TestSouthJourneyLegacy(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e := &entity{floor: 3406, inv: &inventory{}, pets: parsePets("")}
		put := func(id int) { w.addItem(e.inv, w.newItem(g.Items[id])) }
		e.floor = 2006
		if a := w.southNext(e, southEight); a.id != "" || !strings.Contains(a.hint, "13071") {
			t.Error(a)
		}
		e.floor = 3406
		for _, event := range []int{1, 6, 7, 8, 18, 19, 20, 21, 22} {
			e.setEventDone(event)
		}
		put(2481)
		// Manuscript 38 discards the harp, but leaves the whistle.
		put(1264)
		a := w.southNext(e, southSeven)
		if a.id != "" || slices.Contains(a.choices, southHerb) || !slices.Contains(a.choices, "marlon-jan") || !slices.Contains(a.choices, dragonRewards[1].id) {
			t.Error(a)
		}
		put(2455)
		if a := w.southNext(e, southSeven); a.id != "" || !strings.Contains(a.hint, "毒蘑菇") {
			t.Error(a)
		}
		// Manuscript 35 can discard the whistle, the ranch letter and grapes.
		e.inv = &inventory{}
		put(2481)
		e.setEventDone(17)
		for _, letter := range []bool{false, true} {
			if letter {
				put(2593)
			}
			a = w.southNext(e, southEight)
			if a.id != "" || !slices.Equal(a.choices, []string{southHerb, ranchID, "marlon-jan"}) || !strings.Contains(a.hint, "停手") {
				t.Error(a)
			}
		}
	})
}
