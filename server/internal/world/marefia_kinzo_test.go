package world

import (
	"fmt"
	"log/slog"
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentMarefiaKinzo(t *testing.T) {
	for _, k := range kinzoTrips {
		for _, enemy := range []int{1479, 2547} {
			t.Run(fmt.Sprintf("%s/%d", k.id, enemy), func(t *testing.T) {
				w, db, g := setup(t)
				loadSealLibrary(t, w, true)
				w.Do(func() {
					e, m := kaluTestResident(w)
					if enemy == 2547 {
						m = w.petFromEnemy(g.Battle.Enemies[enemy])
						m.bindMarefiaOwner(e.char.ID)
						e.pets.Pets[0] = m
						e.setEventDone(180)
					}
					m.Level, m.LimitLevel = k.level, k.level
					m.HP = w.petMaxHP(m)
					p := e.aiActor
					for _, o := range w.aiActors.profiles {
						o.suspended = o != p
					}
					w.aiActors.adaptiveTraining = true
					w.placeOnFloor(e, 3000, 94, 97, 0)
					e.char.Gold = 50000
					e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 90, 65, 60, 40
					e.char.Charm = 100
					e.char.HP, e.char.MP = w.maxHPMP(e)
					for range 8 {
						w.addItem(e.inv, w.newItem(g.Items[1506]))
					}
					_, leg := w.residentMarefiaLeg(e)
					if leg != k.fullID() {
						t.Error("no safe MM offer", leg)
						return
					}
					if step, hint := w.marefiaJourney(e); step != k.fullID() {
						t.Error("Jaja", step, hint)
						return
					}
					clock := w.now
					defer func() { w.now = clock }()
					now := clock()
					w.now = func() time.Time { return now }
					fights := 0
					restarted := false
					live := w
					for i := 0; i < 2000 && m.LimitLevel == k.level; i++ {
						now = now.Add(time.Second)
						e.stepTokens = StepBurst
						live.tickPlayerAssistTasks()
						landing := enemy == 1479 && !restarted && e.floor == k.floor && p.resident.sharedAssist != nil && p.resident.sharedAssist.task.result().State == assistTaskCompleted
						if !landing {
							live.stepAIActors(now, true, false, false)
						}
						if e.fight != nil {
							fights++
							room := e.fight.room
							if room.npc == nil || room.npc.name != kinzoBattle.name || e.fight.pet != 2 {
								t.Error("unexpected battle")
								return
							}
							for j := 0; j < 80 && e.fight != nil; j++ {
								live.aiBattleCommands(e)
								if e.fight != nil {
									live.tryResolve(room)
								}
							}
							t.Log("after fight", i, room.npc.hidden(), e.char.HP, e.pets.Pets[2].HP, p.resident.defeats)
						}
						// Restart one trip on the approach and the other after the guard.
						if landing || enemy == 2547 && !restarted && e.floor == 200 && e.fight == nil && ((k.level == 35 && e.y >= 495 && e.y < 506) || (k.level == 40 && e.y >= 509)) {
							floor, x, y := e.floor, e.x, e.y
							live.removeAIActor(p)
							if !live.Flush(8 * time.Second) {
								t.Error("bridge flush")
								return
							}
							live = New(g, db, slog.Default(), 1)
							defer close(live.saves)
							defer live.Flush(8 * time.Second)
							live.now = func() time.Time { return now }
							if err := live.LoadAIActors(t.Context(), 1, 1); err != nil {
								t.Error(err)
								return
							}
							if _, err := live.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
								t.Error(err)
								return
							}
							live.EnableAIResidentExpeditions()
							live.Rules.EncounterRate = 0
							p = live.aiActors.profiles[aiCompanionProfiles]
							for _, o := range live.aiActors.profiles {
								o.suspended = o != p
							}
							live.aiActors.adaptiveTraining = true
							live.startAIResident(p)
							e = p.entity
							if e == nil || e.floor != floor || e.x != x || e.y != y || enemy == 2547 && !e.eventDone(180) {
								t.Error("lost bank", x, y)
								return
							}
							m = e.pets.Pets[0]
							if m == nil || m.EnemyID != enemy || m.LimitLevel != k.level {
								t.Error("lost traveler")
								return
							}
							restarted = true
							t.Log("restart", x, y, fights)
						}

					}
					if !restarted || fights != 1 || e.floor != k.floor || m.LimitLevel != k.level+5 || m.Owner != e.char.ID || e.pets.Pets[0] != m || e.pets.Battle != 2 {
						t.Error("arrival", fights, e.floor, e.x, e.y, m.LimitLevel, e.pets.Battle, p.goal)
						return
					}
					live.removeAIActor(p)
				})
				if t.Failed() {
					return
				}
				flushSaves(w)
				last := New(g, db, slog.Default(), 1)
				defer close(last.saves)
				defer last.Flush(8 * time.Second)
				if err := last.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				p := last.aiActors.profiles[aiCompanionProfiles]
				last.startAIResident(p)
				e := p.entity
				if e == nil || e.floor != k.floor || e.pets.Battle != 2 || !last.hasItem(e, 19624) {
					t.Fatal("lost progress")
				}
				if m := e.pets.Pets[0]; m == nil || m.EnemyID != enemy || m.Owner != e.char.ID || m.Level != k.level || m.LimitLevel != k.level+5 {
					t.Fatal("lost MM")
				}
			})
		}
	}

}
func TestMarefiaKinzoBanks(t *testing.T) {
	w, _, _ := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, m := kaluTestResident(w)
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 90, 65, 60, 40
		e.char.Charm = 100
		e.char.HP, e.char.MP = w.maxHPMP(e)
		for _, k := range kinzoTrips {
			m.Level, m.LimitLevel = k.level, k.level
			for _, at := range []struct {
				x, y int
				want string
			}{{479, 506, k.fullID()}, {479, 508, k.id}, {480, 516, k.id}} {
				w.placeOnFloor(e, 200, at.x, at.y, 0)
				if step, hint := w.marefiaJourney(e); step != at.want {
					t.Errorf("bank %d: %s %s", at.y, step, hint)
				}
				if pet, leg := w.residentMarefiaLeg(e); leg != at.want || pet != m {
					t.Error("resident bank", at.y, leg)
				}
				if at.y > 510 {
					saved := w.importedAssistRoutes[k.id]
					delete(w.importedAssistRoutes, k.id)
					if step, _ := w.marefiaJourney(e); step != "" {
						t.Error("uncompiled road", step)
					}
					w.importedAssistRoutes[k.id] = saved
					next, _, ok := w.nativeTrainingRouteStep(e, w.importedAssistRoutes[at.want], -1)
					if !ok || next.At[1] < at.y {
						t.Error("backtracking", at, next)
					}
				}
			}
			w.placeOnFloor(e, 200, 479, 506, 0)
			r := e.aiActor.resident
			r.downGuard.noteFloorDown(200, w.now())
			if _, leg := w.residentMarefiaLeg(e); leg != "" || kinzoBattle.ready(w, e) {
				t.Error("immediate retry", leg)
			}
			delete(r.downGuard.floorDowns, 200)
			hp := e.char.HP
			e.char.HP = 1
			if _, leg := w.residentMarefiaLeg(e); leg != "" || kinzoBattle.ready(w, e) {
				t.Error("unfit party", leg)
			}
			e.char.HP = hp
			v := e.pets.Pets[2]
			weak := w.petFromEnemy(w.game.Battle.Enemies[1])
			weak.Owner, weak.Level, weak.VariableAI = e.char.ID, 1, 10000
			weak.HP = w.petMaxHP(weak)
			e.pets.Pets[2] = weak
			if !w.residentReadyForDangerRetry(e) || kinzoBattle.ready(w, e) {
				t.Error("healthy fragile pet must not attempt Kinzo", weak.HP)
			}
			e.pets.Pets[2] = v
			m.LimitLevel += 5
			if step, _ := w.marefiaJourney(e); step != "" {
				t.Error("repeated trip", step)
			}
		}
	})
}

func TestResidentMarefiaKinzoFeather(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, m := kaluTestResident(w)
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 90, 65, 60, 40
		e.char.Charm = 100
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.placeOnFloor(e, 10103, 43, 43, 0)
		m.Level, m.LimitLevel = 35, 35
		m.HP = w.petMaxHP(m)
		w.addItem(e.inv, w.newItem(g.Items[13064]))
		check := func(want string) {
			t.Helper()
			if p, leg := w.residentMarefiaLeg(e); leg != want || want != "" && p != m {
				t.Error("return", leg, want)
			}
		}
		check("")
		slot := w.addItem(e.inv, w.newItem(g.Items[13063]))
		check(mmKinzoFeather)
		b := residentBid{trainee: m, marefiaLeg: mmKinzoFeather, practiceFeather: e.inv[slot]}
		state := w.residentDecisionState(e)
		state.FreeBag = 0
		e.char.Gold = 50000
		state.Spendable = 50000
		if _, ok := w.kinzoContinuity(e, b, state); !ok {
			t.Error("no credit for a freed slot")
		}
		state.ReviewShortfall = 1
		if _, ok := w.kinzoContinuity(e, b, state); ok {
			t.Error("overrode a review shortfall")
		}
		state.ReviewShortfall = 0
		state.Spendable = 0
		state.Reserve = 80
		if _, ok := w.kinzoContinuity(e, b, state); ok {
			t.Error("overrode reserve")
		}
		e.inv[slot] = w.newItem(g.Items[13063])
		if w.takeResidentMarefiaLeg(e, b) || e.floor != 10103 || w.countItem(e, 13063) != 1 {
			t.Error("stale return ticket")
		}
		other := *m
		e.pets.Pets[1] = &other
		check("")
		e.pets.Pets[1] = nil
		e.pets.Battle = 0
		check("")
		e.pets.Battle = 2
		hazard := w.addItem(e.inv, w.newItem(g.Items[2704]))
		check("")
		food := w.addItem(e.inv, w.newItem(g.Items[1506]))
		e.char.HP = e.char.HP * 4 / 5
		if w.prepareKinzoCrossing(e, m) || e.inv[food] == nil {
			t.Error("spent on unsafe trip")
		}
		e.inv[hazard] = nil
		check("")
		if !w.prepareKinzoCrossing(e, m) || e.inv[food] != nil || w.countItem(e, 13063) != 1 {
			t.Error("recover before spending")
		}
		check(mmKinzoFeather)
		d := w.importedAssistRoutes[kinzoTrips[0].fullID()]
		req := &d.program.Contract.Requires
		saved := req.Items
		// The last ticket cannot also satisfy a new requirement at the landing.
		req.Items = []activities.ContractItem{{ID: 13063, Count: 1}}
		check("")
		req.Items = saved
		if w.countItem(e, 13063) != 1 {
			t.Error("preflight spent ticket")
		}
		first := &d.script.Steps[0]
		old := first.At
		first.At[0] = -1
		check("")
		first.At = old
		check(mmKinzoFeather)
	})
}
