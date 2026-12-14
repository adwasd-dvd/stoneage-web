package world

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestMarefiaSceneryPlan(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "mm-plan", 3000, 92, 96)
	e := &entity{char: c, pets: &petBag{Battle: -1, Ride: -1}}
	for _, template := range []int{718, 401} {
		floors := []int{1000, 1400, 1200, 5542, 4000, 20301, 3300, 21201, 20105, 6000, 31901, 30703, 31201, 40}
		if template == 401 {
			floors[0], floors[1], floors[3] = 3000, 3400, 5577
		}
		for i, f := range floors {
			lv := 10 + i*5
			p := &Pet{TempNo: template, Level: lv, LimitLevel: lv}
			e.pets.Pets[0] = p
			e.floor = 0
			plan := w.residentMarefiaPlan(e)
			if !strings.Contains(plan, fmt.Sprintf("地图 %d，", f)) || !strings.Contains(plan, fmt.Sprintf("上限升至 %d", min(lv+5, 79))) {
				t.Fatalf("%d %d: %s", template, lv, plan)
			}
			e.floor = f
			if !strings.Contains(w.residentMarefiaPlan(e), "已到站") {
				t.Fatal("missing arrival")
			}
			if template == 401 && lv == 25 {
				e.floor = 5578
				if !strings.Contains(w.residentMarefiaPlan(e), "已到站") {
					t.Fatal("missing alternate floor")
				}
			}
			p.Level--
			if strings.Contains(w.residentMarefiaPlan(e), "已到站") {
				t.Fatal("too early")
			}
			p.Away = true
			if w.residentMarefiaPlan(e) != "" {
				t.Fatal("away")
			}
		}
	}
	e.pets.Pets[0] = &Pet{TempNo: 718, Level: 79, LimitLevel: 79}
	if !strings.Contains(w.residentMarefiaPlan(e), "暂留 79 级 MM") {
		t.Fatal("lost exchange policy")
	}
}
func TestMarefiaSceneryCatalog(t *testing.T) {
	library := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if library == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "scenery", 3000, 92, 96)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(library); err != nil {
			t.Error(err)
		}
	})
	w.AssistCatalog(int(c.ID))
	cat, ok := find[*proto.AssistCatalog](cl.take())
	if !ok {
		t.Fatal("missing catalog")
	}
	want := map[string]int{"s2-32c89d275b5a": 35, "s2-43befbcd4f6b": 79, "s2-fd2538a07c3b": 65, "s2-8dcb8360e7ed": 70}
	for _, s := range cat.Scripts {
		n, ok := want[s.ID]
		if !ok {
			if strings.Contains(s.Purpose, "上限升至") {
				t.Errorf("unexpected %s", s.ID)
			}
			continue
		}
		delete(want, s.ID)
		if !strings.Contains(s.Purpose, fmt.Sprintf("上限升至 %d", n)) || !strings.Contains(s.Purpose, "收回") {
			t.Errorf("%s %s", s.ID, s.Purpose)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing %v", want)
	}
}

func TestMarefiaSceneryRoutes(t *testing.T) {
	library := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if library == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	checkSharedRoutes(t, library, map[string]int{"s2-32c89d275b5a": 4000, "s2-43befbcd4f6b": 40, "s2-fd2538a07c3b": 31901, "s2-8dcb8360e7ed": 30703}, false, 200*time.Millisecond)
}

func TestMarefiaSceneryAlternate(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "alt-mm", 3000, 92, 96)
	cl := &fakeClient{}
	w.Enter(c, cl)
	for _, f := range []int{5577, 5578} {
		p := enemyPet(t, w, 1479, 25, c.ID)
		p.TempNo, p.LimitLevel = 401, 25
		if win, _ := petTalkTo(t, w, g, cl, int(c.ID), p, c.ID, f); win == nil || p.LimitLevel != 30 {
			t.Errorf("no cap raise on %d", f)
		}
	}
}
