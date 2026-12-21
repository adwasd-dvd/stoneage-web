package world

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

// Independent destinations and stages from the original scenery routes.
var sceneryCases = map[string]struct{ level, next, floor int }{
	"s2-54d367b8b318": {20, 25, 1200},
	"s2-2716f66b1dc2": {25, 30, 5542},
	"s2-32c89d275b5a": {30, 35, 4000},
	"s2-71c1475a4f0b": {50, 55, 20105},
	"s2-4345f718b24f": {55, 60, 6000},
	"s2-fd2538a07c3b": {60, 65, 31901},
	"s2-8dcb8360e7ed": {65, 70, 30703},
	"s2-43befbcd4f6b": {75, 79, 40},
}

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
			if strings.Contains(plan, "三个道具空位") != (lv == 65) {
				t.Errorf("wrong bag advice: %s", plan)
			}
			if !strings.Contains(plan, fmt.Sprintf("地图 %d，", f)) || !strings.Contains(plan, fmt.Sprintf("上限升至 %d", min(lv+5, 79))) {
				t.Fatalf("%d %d: %s", template, lv, plan)
			}
			e.floor = f
			if !strings.Contains(w.residentMarefiaPlan(e), "已到站") {
				t.Fatal("missing arrival")
			}
			if template == 401 && lv == 25 {
				e.floor = 5578
				if plan := w.residentMarefiaPlan(e); !strings.Contains(plan, "已到站") || !strings.Contains(plan, "再对话") {
					t.Fatal("missing alternate floor or retry hint")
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
			return
		}
		for _, tc := range []struct {
			id    string
			level int
			gates []string
		}{
			{mmQuarryFull, 65, []string{"守门人：LV>64&ENDEV=4"}},
			{mmDoorFull, 80, []string{"守门人：LV>64&ENDEV=4", "守门人（118,171）：LV>79&ENDEV=4"}},
		} {
			p := w.importedAssistRoutes[tc.id].program
			if p == nil || p.Contract == nil {
				t.Errorf("%s missing full route contract", tc.id)
				continue
			}
			r := p.Contract.Requires
			if r.CharLevel != tc.level || !slices.Equal(r.Gates, tc.gates) || !slices.Contains(r.Events, 4) {
				t.Errorf("%s level=%d gates=%v events=%v", tc.id, r.CharLevel, r.Gates, r.Events)
			}
		}
	})
	w.AssistCatalog(int(c.ID))
	cat, ok := find[*proto.AssistCatalog](cl.take())
	if !ok {
		t.Fatal("missing catalog")
	}
	want := map[string]int{mmKelFromCamp: 25, mmKatanFromCamp: 20, mmSamugir: 15, mmKakUru: 20, mmKakDodo: 20, mmKakBridge: 20, mmReferral: 30, mmRescue: 30, "mm-katan-15": 20, "mm-blue-45": 50, "mm-mine-70": 75, "mm-kinzo-35": 40, "mm-kinzo-40": 45}
	for _, k := range kinzoTrips {
		want[k.fullID()] = k.level + 5
	}

	want[mmQuarryFull], want[mmDoorFull] = 65, 70
	for id, c := range sceneryCases {
		want[id] = c.next
	}
	for _, s := range cat.Scripts {
		n, ok := want[s.ID]
		if !ok {
			if strings.Contains(s.Purpose, "上限升至") {
				t.Errorf("unexpected %s", s.ID)
			}
			continue
		}
		delete(want, s.ID)
		if !strings.Contains(s.Title, "MM") || s.Folder != "玛蕾菲雅 › 带MM看风景脚本" || strings.Contains(s.Purpose, "练级或捕捉") {
			t.Errorf("unclear panel: %s %s %s", s.Title, s.Folder, s.Purpose)
		}
		if n == 30 && (!strings.Contains(s.Purpose, "一代") || !strings.Contains(s.Purpose, "二代")) {
			t.Errorf("ambiguous airport: %s", s.Purpose)
		}
		if strings.Contains(s.Purpose, "三个道具空位") != (n == 70) {
			t.Errorf("wrong bag advice: %s", s.Purpose)
		}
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
	floors := map[string]int{mmKelFromCamp: 1200, mmSamugir: 1000, mmKakUru: 3400, mmKakDodo: 3400, mmKakBridge: 3400, "mm-mine-70": 31201, "s2-cef88f7328b6": 300}

	floors[mmQuarryFull], floors[mmDoorFull] = 31901, 30703
	for id, c := range sceneryCases {
		floors[id] = c.floor
	}
	checkSharedRoutes(t, library, floors, false, 200*time.Millisecond)
}

func TestMarefiaSceneryAlternate(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "alt-mm", 3000, 92, 96)
	cl := &fakeClient{}
	w.Enter(c, cl)
	// EVENTRUN23 and EVENTRUN25 both match on 5578. Exercise both choices
	// with fixed RNG inputs, without changing their order or probabilities.
	for _, floor := range []int{5577, 5578} {
		results := map[int]bool{}
		for seed := uint64(0); seed < 16; seed++ {
			p := enemyPet(t, w, 1479, 25, c.ID)
			p.TempNo, p.LimitLevel = 401, 25
			w.Do(func() { w.rnd = rand.New(rand.NewPCG(1076, seed)) })
			win, _ := petTalkTo(t, w, g, cl, int(c.ID), p, c.ID, floor)
			if win == nil {
				t.Fatalf("no dialogue on %d", floor)
			}
			results[p.LimitLevel] = true
		}
		if !results[30] || results[25] != (floor == 5578) {
			t.Errorf("%d caps: %v", floor, results)
		}
	}
}

func TestMarefiaKelJoin(t *testing.T) {
	library := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if library == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	programs, err := activities.LoadScripts(library)
	if err != nil {
		t.Fatal(err)
	}
	w := &World{game: testWorldGame(t)}
	for _, p := range programs {
		if p.ID != mmKelVillage {
			continue
		}
		source := []*activities.Script{p}
		got := w.withKelFromCamp(source)
		if len(got) != 3 || got[1].ID != mmKelFromCamp || got[1].Floor != 100 || got[1].Anchor != (activities.Point{365, 440}) || got[1].Contract.Requires.WildLevel != p.Contract.Requires.WildLevel || p.Floor != 1000 || p.Anchor != (activities.Point{93, 101}) {
			t.Fatal("missing independent camp entry")
		}
		if p2 := got[2]; p2.ID != mmKelReturn || p2.Floor != 1000 || p2.Anchor != p.Anchor || p2.Contract.Requires.WildLevel != p.Contract.Requires.WildLevel || p2.Contract.Produces.At.Floor != 10103 || p2.Contract.Produces.At.Anchor != (activities.Point{43, 43}) {
			t.Fatal("wrong cave approach")
		}
		if len(w.withKelFromCamp(got)) != 3 {
			t.Fatal("duplicate camp entry")
		}
		p.Contract.Requires.Events = []int{70}
		if len(w.withKelFromCamp(source)) != 1 {
			t.Fatal("bypassed new quest requirement")
		}
		p.Contract.Requires.Events = nil
		for i, line := range p.Code {
			if len(line) == 3 && line[0] == "walkpos" && line[1] == "358" && line[2] == "461" {
				p.Code[i] = []string{"walkpos", "357", "461"}
				if len(w.withKelFromCamp(source)) != 1 {
					t.Fatal("used obsolete join")
				}
				return
			}
		}
		t.Fatal("no join on original walk")
	}
	t.Fatal("no village route")
}
