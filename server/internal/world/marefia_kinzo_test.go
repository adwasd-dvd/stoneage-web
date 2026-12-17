package world

import (
	"log/slog"
	"testing"
	"time"
)

func TestResidentMarefiaKinzo(t *testing.T) {
	for _, k := range kinzoTrips {
		t.Run(k.id, func(t *testing.T) {
			w, db, g := setup(t)
			loadSealLibrary(t, w, true)
			w.Do(func() {
				e, m := kaluTestResident(w)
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
				for i := 0; i < 2000 && m.LimitLevel == k.level; i++ {
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.tickPlayerAssistTasks()
					w.stepAIActors(now, true, false, false)
					if e.fight != nil {
						fights++
						room := e.fight.room
						if room.npc == nil || room.npc.name != kinzoBattle.name || e.fight.pet != 2 {
							t.Error("unexpected battle")
							return
						}
						for j := 0; j < 80 && e.fight != nil; j++ {
							w.aiBattleCommands(e)
							if e.fight != nil {
								w.tryResolve(room)
							}
						}
						t.Log("after fight", i, room.npc.hidden(), e.char.HP, e.pets.Pets[2].HP, p.resident.defeats)
					}
				}
				if fights != 1 || e.floor != k.floor || m.LimitLevel != k.level+5 || m.Owner != e.char.ID || e.pets.Pets[0] != m || e.pets.Battle != 2 {
					t.Error("arrival", fights, e.floor, e.x, e.y, m.LimitLevel, e.pets.Battle, p.goal)
					return
				}
				w.removeAIActor(p)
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
			if m := e.pets.Pets[0]; m == nil || m.Owner != e.char.ID || m.Level != k.level || m.LimitLevel != k.level+5 {
				t.Fatal("lost MM")
			}
		})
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
			m.LimitLevel += 5
			if step, _ := w.marefiaJourney(e); step != "" {
				t.Error("repeated trip", step)
			}
		}
	})
}
