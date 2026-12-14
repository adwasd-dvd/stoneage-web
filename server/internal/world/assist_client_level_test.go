package world

import (
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestClientWalkLevelOnlyAfterRouteValidation(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "walk-level", 1000, 92, 99)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		w.players[int(c.ID)].char.Level = 1
		walk := activities.Script{ID: "client-walk", AutoMinLevel: 30, Code: [][]string{{"walkpos", "90", "90"}}}
		wrong := walk
		wrong.ID = "client-wrong-map"
		wrong.Floor = 999
		unsupported := walk
		unsupported.ID = "client-unsupported"
		unsupported.Code = [][]string{{"npc"}}
		w.assistPrograms = []*activities.Script{&walk, &wrong, &unsupported}
	})
	cl.take()
	w.AssistCatalog(int(c.ID))
	v, ok := find[*proto.AssistCatalog](cl.take())
	if !ok {
		t.Fatal("missing catalog")
	}
	seen := 0
	for _, s := range v.Scripts {
		switch s.ID {
		case "client-walk":
			if !s.StartAnyway || s.Reason == "" || len(s.Steps) != 1 {
				t.Errorf("missing warning or walk: %+v", s)
			}
		case "client-wrong-map", "client-unsupported":
			if s.StartAnyway || s.Reason == "" || len(s.Steps) != 0 {
				t.Errorf("unexpected override: %+v", s)
			}
		default:
			continue
		}
		seen++
	}
	if seen != 3 {
		t.Fatalf("found %d client routes", seen)
	}
}
