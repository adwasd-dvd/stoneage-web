package world

import (
	"strings"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestDarkCavePublicGuide(t *testing.T) {
	checkNearbyGuide(t, "漆黑洞窟十层怎么打？", "帖拉所伊朵在哪", "漆黑洞窟20层")
	for _, q := range []string{"我能转宠吗", "我打过漆黑洞窟了吗", "帖拉所伊朵在哪抓"} {
		if _, ok := darkCaveGuide(q); ok {
			t.Error(q)
		}
	}
	w, _, g := setup(t)
	w.Do(func() {
		before, after := g.Floors[32020], g.Floors[32021]
		if before == nil || after == nil || before.Name != after.Name || !strings.Contains(before.Name, "20") {
			t.Error("recheck post-battle floor label")
		}
		for i, f := range DarkCaveReferences() {
			plan, ok := playerAssistPlan(playerQuestPrefix + []string{"dark-cave-maze", "dark-cave-upper"}[i])
			var battles []activities.Route
			for _, stage := range plan.Stage {
				if stage.Target.Action == "battle" {
					battles = append(battles, stage.Target)
				}
			}
			if !ok || len(battles) != 1 {
				t.Error("missing boss plan", f)
				continue
			}
			route := battles[0]
			n := w.residentActivityNPC(route)
			if n == nil || n.name != f.NPC || n.npc.X != f.X || n.npc.Y != f.Y || route.Floor != f.Floor || route.At[0] != f.X || route.At[1] != f.Y || route.To != f.LandingFloor || f.Floor != 32000+f.Layer {
				t.Error("boss route changed", f, n == nil)
				continue
			}
			for key, want := range map[string]int{"dieact": 1, "warpfl": f.LandingFloor, "warpx": f.LandingX, "warpy": f.LandingY} {
				if raw, ok := data.ArgField(n.npc.Arg, key); !ok || data.Atoi(raw) != want {
					t.Error(f.NPC, key, raw, want)
				}
			}
			ids := enemyNo(n.npc.Arg, 64)
			if len(ids) != len(f.Enemies) || len(w.npcEnemies(n.npc.Arg)) != len(ids) {
				t.Error("formation size", ids)
				continue
			}
			for j, a := range f.Enemies {
				en := g.Battle.Enemies[a.ID]
				if a.ID != data.Atoi(ids[j]) || en == nil || en.LvMin != a.Level || en.LvMax != a.Level {
					t.Error(f.NPC, j, a)
				}
			}
		}
	})
}
