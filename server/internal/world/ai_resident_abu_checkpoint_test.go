package world

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAbuVisitRoadReload(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("requires catalog")
	}
	for _, tt := range []struct {
		id    string
		floor int
		mode  string
	}{
		{abuFromMarina, 100, "auto"},
		{abuFromMarina, 10003, "auto"},
		{abuFromSixth, 10006, "auto"},
		{abuFromSixth, 10007, "guide"},
		{abuToShop, 10007, "auto"},
		{abuToShop, 10007, "guide"},
		{abuToMarina, 100, "auto"},
		{abuToMarina, 10007, "guide-start"},
		{abuToShop, 10007, "replace-start"},
		{abuToMarina, 10007, "auto-start"},
		{abuRetreat, 10006, "guide"},
		{abuFromSixth, 10006, "changed"},
		{abuToShop, 10007, "moved"},
		{abuToShop, 10007, "pause"},
		{abuToShop, 10007, "guide-end"}, {abuToShop, 10007, "guide-done"},
		{abuToShop, 10007, "auto-end"}, {abuToShop, 10007, "auto-done"},
		{abuFromSixth, 10007, "auto-done"},
		{abuFromSixth, 10007, "auto-end"},
		{abuToShop, 10007, "unknown"},
		{abuToShop, 10007, "expired"},
		{abuFromMarina, 100, "stalled"},
	} {
		t.Run(tt.id+"/"+strconv.Itoa(tt.floor)+"/"+tt.mode, func(t *testing.T) {
			w, db, g := setup(t)
			gold := 5000
			auto := !strings.HasPrefix(tt.mode, "guide")
			w.Do(func() {
				e := arrivalHunter(t, w, arrivalTarget{floor: fishingVillage, x: 91, y: 90})
				w.aiActors.nextTick = w.now().Add(time.Hour)
				w.Rules.EncounterRate = 0
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				if tt.id == abuToShop || tt.id == abuToMarina {
					e.char.Level, e.char.Gold, e.char.Vital = 32, 4000, 50
					offer := w.residentSupplyAt(e, fishingCircuit.gearShopFloor, false)
					if offer.shop == nil {
						t.Error("spirit vendor")
						return
					}
					w.placeOnFloor(e, offer.shop.floor, offer.shop.x-1, offer.shop.y, 0)
					if !w.startResidentSupplyScript(e) {
						t.Error("spirit")
						return
					}
					runResidentSupply(t, w, e)

				}
				e.char.Level, e.char.Gold, e.char.MP = 90, gold, 0
				e.char.Vital = 600
				e.char.HP, _ = w.maxHPMP(e)
				d := w.importedAssistRoutes[tt.id]
				p := d.program
				w.placeOnFloor(e, p.Floor, p.Anchor[0], p.Anchor[1], 0)
				if !auto {
					if msg := w.assignResidentScript(e, tt.id); e.assistTask == nil || e.aiActor.resident.sharedAssist == nil {
						t.Error(msg)
						return
					}
				} else if !w.startAbuWalk(e, tt.id) {
					t.Error("start")
					return
				}
				task := e.assistTask
				if strings.HasSuffix(tt.mode, "-start") {
					w.saveAIActor(e)
					return
				}
				now := w.now()
				w.now = func() time.Time { return now }
				for i := 0; i < 3000 && task.state == "running"; i++ {
					now = now.Add(300 * time.Millisecond)
					e.stepTokens = StepBurst
					w.advanceAssistTask(e, task)
					if strings.HasSuffix(tt.mode, "-done") {
						if task.state != "done" {
							continue
						}
					} else if strings.HasSuffix(tt.mode, "-end") {
						if task.state != "running" || e.floor != d.floor || !d.anchor.reached(e.x, e.y) {
							continue
						}
					} else if e.floor != tt.floor || e.floor == p.Floor && e.x == p.Anchor[0] && e.y == p.Anchor[1] || task.state != "running" {
						continue
					}
					cp := w.residentSharedWalkCheckpoint(e)
					if cp == nil {
						t.Error("missing cursor", task.training.step, len(d.script.Steps), e.floor, e.x, e.y)
						return
					}
					if tt.mode == "pause" {
						e.aiActor.suspended = true
						w.releaseResidentSharedAssist(e.aiActor)
						if e.aiActor.resident.scriptCheckpoint == nil {
							t.Error("pause")
						}
					}
					w.saveAIActor(e)
					return
				}
				t.Error("no stop", e.floor, e.x, e.y, task.state)
			})
			if t.Failed() || w.Panics() != 0 || !w.Flush(8*time.Second) {
				t.Fatal("initial save")
			}
			reload := func() (*World, *entity) {
				n := New(g, db, w.log, 1)
				t.Cleanup(func() { n.Flush(8 * time.Second); close(n.saves) })
				if err := n.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				n.EnableAIResidentExpeditions()
				p := n.aiActors.profiles[aiCompanionProfiles]
				e := n.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
				if _, err := n.LoadAIResidentScripts(path); err != nil {
					t.Fatal(err)
				}
				n.Rules.EncounterRate = 0
				return n, e
			}
			n, e := reload()
			if tt.mode == "replace-start" {
				r := e.aiActor.resident
				if r.scriptCheckpoint == nil || r.scriptCheckpoint.WalkPurpose != abuSupplyWalk {
					t.Fatal("missing autonomous departure")
				}
				if msg := n.assignResidentScript(e, abuToShop); r.sharedAssist == nil || r.scriptCheckpoint != nil {
					t.Fatal("replacement", msg)
				}
				n.saveAIActor(e)
				if !n.Flush(8 * time.Second) {
					t.Fatal("replacement save")
				}
				n, e = reload()
				auto = false
			}
			r := e.aiActor.resident
			cp := r.scriptCheckpoint
			if cp == nil || cp.Program != tt.id || cp.Floor != tt.floor || cp.Assist == nil || auto != (cp.WalkPurpose == abuSupplyWalk) {
				t.Fatal("missing saved walk", cp)
			}
			stale := true
			switch tt.mode {
			case "changed":
				cp.Assist.RouteHash = "stale"
			case "moved":
				cp.X += 8
			case "unknown":
				cp.WalkPurpose = ""
			case "expired":
				cp.SavedAt = n.now().Add(-3 * time.Hour)
			case "stalled":
				cp.Interruptions = scriptCheckpointHandback
			default:
				stale = false
			}
			n.stepAIResident(e)
			if stale {
				if r.sharedAssist != nil || r.scriptCheckpoint != nil || e.fight != nil || e.char.Gold != gold || n.aiActors.scriptResume.Dropped == 0 {
					t.Fatal("stale walk", e.floor, r.abuVisit)
				}
				return
			}
			if r.sharedAssist == nil || r.sharedAssist.abuTrip != auto || e.assistTask == nil || e.assistTask.resumed != cp {
				t.Fatal("resume", e.floor, e.x, e.y, cp.Step, r.abuVisit, n.aiActors.scriptResume)
			}
			task := e.assistTask
			now := n.now()
			n.now = func() time.Time { return now }
			for i := 0; i < 3000 && task.state == "running"; i++ {
				now = now.Add(300 * time.Millisecond)
				e.stepTokens = StepBurst
				n.advanceAssistTask(e, task)
				n.stepResidentSharedAssist(e)
			}
			if task.state != "done" || e.char.Gold != gold || e.fight != nil || n.hasItem(e, abuWater) {
				t.Fatal("end", task.result(), e.floor, e.x, e.y)
			}
			want := ""
			if auto {
				switch tt.id {
				case abuFromMarina, abuFromSixth:
					want = abuGateStop
				case abuToShop:
					want = abuCounterStop
				}
			} else if tt.id == abuToShop {
				want = abuExit
			}
			if r.abuVisit != want {
				t.Fatal("authority", r.abuVisit, want)
			}
			if tt.id == abuToShop {
				_, mp := n.maxHPMP(e)
				if !n.needsAbuWater(e, mp) {
					t.Fatal("fixture must need water")
				}
				n.stepAIResident(e)
				if auto {
					if n.countItem(e, abuWater) != 1 || e.char.Gold != gold-abuPrice || r.abuVisit != abuPurchased || n.buyAbuWater(e, mp) {
						t.Fatal("payment", r.abuVisit, e.char.Gold)
					}
				} else if n.hasItem(e, abuWater) || e.char.Gold != gold {
					t.Fatal("guide spent money")
				}
			}
		})
	}
}
