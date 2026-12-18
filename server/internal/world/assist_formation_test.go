package world

import (
	"log/slog"
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestAirlineFormation(t *testing.T) {
	for _, ai := range []bool{false, true} {
		w, db, g := setup(t)
		n := findNPC(t, w, "NPCEnemy", "event81_6f.arg")
		c, _ := besideNPC(t, w, db, "formation", n)
		w.Do(func() {
			e := w.players[int(c.ID)]
			if ai {
				e = contractTestResident(t, w, 5576, 24, 90)
				w.aiActors.adaptiveTraining = true
			}
			w.placeOnFloor(e, 5576, 24, 90, 5)
			e.char.Level, e.char.Str, e.char.Vital, e.char.Dex, e.char.Tgh = 130, 600, 300, 300, 300
			e.char.HP, e.char.MP = w.maxHPMP(e)
			e.pets = parsePets("")
			cmd := proto.AssistTaskControl{ID: formationID, StartAnyway: true}
			deny := func(why string) {
				if task, _ := w.startAssistTask(e, cmd); task != nil {
					t.Errorf("started despite %s", why)
					w.cancelAssistTask(e, task)
				}
				if ai && w.stepResidentFormation(e) {
					t.Errorf("resident accepted %s", why)
				}
			}
			deny("no event")
			e.setEventNow(81)
			e.setEventDone(81)
			deny("completed")
			e.clearEvent(81)
			e.setEventNow(81)
			hp := e.char.HP
			e.char.HP = 1
			deny("injured")
			e.char.HP = hp
			mp := e.char.MP
			e.char.MP = 30
			deny("low MP")
			e.char.MP = mp
			e.party = &party{}
			deny("party")
			e.party = nil
			if id, _ := w.airlineStep(e); id != formationID {
				t.Error("handoff")
			}
			for range 12 {
				w.addItem(e.inv, w.newItem(g.Items[1507]))
			}
			for range 8 {
				w.addItem(e.inv, w.newItem(g.Items[1514]))
			}
			var task *playerAssistTask
			if !ai {
				first, _ := w.startAssistTask(e, cmd)
				if first == nil || !w.cancelAssistTask(e, first) {
					t.Errorf("cannot cancel: %s", w.formationEntry(e).Reason)
					return
				}
				task, _ = w.startAssistTask(e, cmd)
				if task == nil {
					t.Error("missing task")
					return
				}
			}
			w.rnd = rand.New(rand.NewPCG(81, 8))
			wins := 0
			for i := 0; i < 400; i++ {
				e.battleScreenUntil = time.Time{}
				if ai {
					before, energy := e.char.HP, e.char.MP
					w.stepAIResident(e)
					// Native full recovery stores -1 rather than the numerical maximum.
					if e.fight == nil && (before >= 0 && (e.char.HP < 0 || e.char.HP > before) || e.char.MP > energy) {
						t.Logf("resident field care HP %d -> %d MP %d -> %d", before, e.char.HP, energy, e.char.MP)
						continue
					}
				} else {
					w.advanceAssistTask(e, task)
					if task.state == "paused" && w.belowEncounterHP(e, 65) {
						slot := w.residentRecoverySlot(e, true, false)
						if slot >= 0 {
							w.useRecoveryField(e, e, slot, w.itemDef(e.inv[slot]), nil)
							w.resumePlayerAssistTask(e, task, "已手动补给")
							continue
						}
					}
				}
				if e.fight == nil || e.fight.room.npc == nil || e.fight.room.npc.x != e.x+1 {
					n, why := w.formationGuard(e)
					if n != nil && why == "" {
						why = w.guardAttackRisk(e, n, n.name)
					}
					t.Errorf("resident=%t step=%d stopped at %d %d,%d %s HP=%d MP=%d potions=%d/%d", ai, i, e.floor, e.x, e.y, why, e.char.HP, e.char.MP, w.countItem(e, 1507), w.countItem(e, 1514))
					return
				}
				for turn := 0; turn < 50 && e.fight != nil; turn++ {
					ft := e.fight
					if ai {
						w.aiBattleCommands(e)
					} else {
						for _, foe := range ft.b.F {
							if foe.Alive() && foe.Enemy() {
								ft.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
								break
							}
						}
					}
					if e.fight != nil {
						w.resolveTurn(ft.room)
					}
				}
				if e.fight != nil {
					t.Error("unresolved battle")
					return
				}
				wins++
				if wins == 1 && ai {
					w.saveAIActor(e)
					if !w.Flush(8 * time.Second) {
						t.Error("save timed out")
						return
					}
					next := New(g, db, slog.Default(), 1)
					defer close(next.fam.saves)
					defer close(next.saves)
					defer next.Flush(8 * time.Second)
					if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					actor := next.aiActors.profiles[aiCompanionProfiles]
					back := next.placeAIActor(actor, actor.char.Floor, actor.char.X, actor.char.Y)
					if back == nil || back.floor != 5576 || back.x != e.x || back.y != e.y || !back.eventNow(81) || !next.stepResidentFormation(back) {
						t.Error("resident could not resume from saved landing")
						return
					}
				}
				if e.floor == 5582 {
					if e.x != 33 || e.y != 87 {
						t.Error("wrong exit")
					}
					e.battleScreenUntil = time.Time{}
					if ai {
						if w.stepResidentFormation(e) {
							t.Error("fought beyond formation")
						}
					} else {
						w.advanceAssistTask(e, task)
						if e.assistTask != nil {
							t.Error("running after exit")
						}
					}
					t.Logf("resident=%t arrived after %d battle wins", ai, wins)
					return
				}
				if e.floor != 5576 {
					t.Errorf("unexpected floor %d", e.floor)
					return
				}
			}
			t.Error("never reached 5582")
		})
	}
}
