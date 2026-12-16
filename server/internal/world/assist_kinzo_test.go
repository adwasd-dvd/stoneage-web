package world

import (
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestKinzoSceneryLegs(t *testing.T) {
	library := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if library == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	checkSharedRoutes(t, library, map[string]int{
		"s2-55fcabfba6d3":       200,
		"s2-c51875862d9a":       200,
		"s2-e61e5ff2e4b8-w2134": 20301,
		"s2-b6523c8aa9d5-w1615": 3300,
	}, false, 200*time.Millisecond)
}

func TestKinzoChallenge(t *testing.T) {
	for _, win := range []bool{true, false} {
		w, db, _ := setup(t)
		n := findNPC(t, w, "NPCEnemy", "sb_kinzo.arg")
		c, cl := besideNPC(t, w, db, "kinzo", n)
		id := int(c.ID)
		w.Do(func() { e := w.players[id]; w.placeOnFloor(e, 200, 479, 506, 2); w.face(e, n) })
		cl.take()
		talkYes(t, w, id, cl, n)
		if win {
			npcEnemyWin(t, w, id, cl)
			w.Move(id, 479, 506, 7)
			w.Move(id, 479, 507, 7)
			w.Do(func() {
				e := w.players[id]
				if e.floor != 200 || e.x != 479 || e.y != 508 {
					t.Errorf("could not cross after win: %d (%d,%d)", e.floor, e.x, e.y)
				}
			})
		} else {
			w.Do(func() { e := w.players[id]; e.fight.b.F[0].HP = 0; w.tryResolve(e.fight.room) })
			if end, ok := find[*proto.BattleEnd](cl.take()); !ok || end.Result != "lose" {
				t.Fatal("expected defeat")
			}
		}
		if n.hidden() != win {
			t.Fatalf("guard hidden after win=%v: %v", win, n.hidden())
		}
	}
}

func TestKinzoManualHandoff(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	w, db, _ := setup(t)
	c := newChar(t, db, "north", 200, 479, 506)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e := w.players[int(c.ID)]
		for _, trip := range kinzoTrips {
			d := w.importedAssistRoutes[trip.id]
			if d.program == nil || w.importedAssistRoutes[trip.road].program.Category != "交通" {
				t.Error("missing original or MM route")
				continue
			}
			hint := w.sceneryHandoff(w.importedAssistRoutes[trip.north])
			if !strings.Contains(hint, "打赢") || !strings.Contains(hint, d.program.Title) {
				t.Error(hint)
			}
			for _, force := range []bool{false, true} {
				if code, _ := w.script2StartBlock(e, d, force); code != assistReasonPath {
					t.Error("north bank bypass")
				}
			}
			if gap := validateAssistPlanScript(trip.id, nil, nil, 0); gap != kinzoStart {
				t.Error("unsafe chain")
			}
		}
	})
}
