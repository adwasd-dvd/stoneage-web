package world

import (
	"testing"
	"time"
)

func TestResidentYamGuardHandback(t *testing.T) {
	for _, kind := range []string{"planner", "executor", "walk", "return", "expired", "moved", "retiring", "cancel", "missing-guard"} {
		t.Run(kind, func(t *testing.T) {
			host, db, g := setup(t)
			w := New(g, db, host.log, 1)
			defer close(w.saves)
			defer w.Flush(8 * time.Second)
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			gemLibrary(t, w)
			w.EnableAIResidentExpeditions()
			p := w.aiActors.profiles[aiCompanionProfiles]
			e := w.placeAIActor(p, 100, 472, 298)
			equipGemTraveller(t, w, e)
			removeAntelopeFeather(e)
			for _, event := range []int{4, 9, 10, 11, 12, 38} {
				e.setEventDone(event)
			}
			w.addItem(e.inv, w.newItem(g.Items[2474]))
			now := w.now()
			w.now = func() time.Time { return now }
			if _, score := w.residentYamTrip(e); score != 0 {
				t.Fatal("unrelated island walk")
			}
			if !w.startResidentSharedAssist(e, yamTripID, "亚姆") {
				t.Fatal(w.yamTripEntry(e).Reason)
			}
			n := w.mineNPC(e, 472, 297, mengNPCs[[3]int{100, 472, 297}])
			if n == nil {
				t.Fatal("guard")
			}
			w.waitForAssistGuard(e, n)
			task := e.assistTask
			if !w.stepResidentSharedAssist(e) {
				t.Fatal("early handback")
			}
			now = now.Add(31 * time.Second)
			switch kind {
			case "executor":
				w.advanceAssistTask(e, task)
			case "moved":
				e.x++
				w.markTileArrival(e)
			case "retiring":
				p.retiring = true
			case "missing-guard":
				delete(w.floors[100], n.id)
				w.advanceAssistTask(e, task)
			case "cancel":
				w.cancelResidentSharedAssist(e, p.resident.sharedAssist, "取消")
			}
			if kind != "cancel" && w.stepResidentSharedAssist(e) {
				t.Fatal("wait renewed")
			}
			if e.assistTask != nil || p.resident.sharedAssist != nil || e.char.Gold != 50000 {
				t.Fatal("held or charged")
			}
			walk := kind == "walk" || kind == "return" || kind == "expired"
			if !walk && kind != "executor" && kind != "planner" {
				if residentYamRoad(e) != nil {
					t.Fatal("invalid stop retained")
				}
				return
			}
			if residentYamRoad(e) == nil || w.aiActorSnapshot(e, e.char).YamRoad == nil {
				t.Fatal("guard timeout lost stop")
			}
			if walk {
				e.x++
				w.markTileArrival(e)
				if residentYamRoad(e) != nil || w.aiActorSnapshot(e, e.char).YamRoad != nil {
					t.Fatal("stale stop after walking")
				}
				if kind == "return" {
					e.floor = 1000
					w.markTileArrival(e)
					e.floor = 100
					w.markTileArrival(e)
				}
			}
			if _, score := w.residentYamTrip(e); score != 0 {
				t.Fatal("bypassed cooldown")
			}
			now = now.Add(21 * time.Minute)
			if kind == "expired" || kind == "return" {
				if kind == "expired" {
					now = now.Add(time.Hour)
				}
				if _, score := w.residentYamTrip(e); score != 0 {
					t.Fatal("stale attempt")
				}
				return
			}
			e.char.Gold = 0
			if _, score := w.residentYamTrip(e); score != 0 {
				t.Fatal("stale fare authorization")
			}
			e.char.Gold = 50000
			if _, score := w.residentYamTrip(e); score == 0 {
				t.Fatal("no route after cooldown")
			}
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(p.resident.intent)
			if bid.Quest != yamTripID || !w.runResidentScoredAction(e, bid) {
				t.Fatalf("did not reselect Yam: %s", bid.Quest)
			}
			if kind == "planner" || kind == "walk" {
				runGemTest(t, w, e, 0)
				if e.floor != 1400 || e.char.Gold != 46000 || residentYamRoad(e) != nil {
					t.Fatalf("finish floor=%d gold=%d", e.floor, e.char.Gold)
				}
				return
			}
			w.cancelResidentSharedAssist(e, p.resident.sharedAssist, "取消")
			if residentYamRoad(e) != nil {
				t.Fatal("stop survived cancellation")
			}
		})
	}
}
