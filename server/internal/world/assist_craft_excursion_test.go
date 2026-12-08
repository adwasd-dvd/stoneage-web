package world

import (
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestAssistCraftExcursionAcrossNativeMaps(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the reviewed ASSA import library")
	}
	for _, tc := range []struct {
		id       string
		target   int
		remote   int
		resident bool
	}{{whiteStoneShieldID, 2109, 1402, false}, {whiteStoneBeltID, 2110, 7309, false}, {whiteStoneShieldID, 2109, 1402, true}, {whiteStoneBeltID, 2110, 7309, true}} {
		name := tc.id + "-player"
		if tc.resident {
			name = tc.id + "-resident"
		}
		t.Run(name, func(t *testing.T) {
			w, db, game := setup(t)
			var e *entity
			if tc.resident {
				w.Do(func() {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 64, 58)
				})
			} else {
				c := newChar(t, db, "excursion-craft", fishingVillage, 64, 58)
				w.Enter(c, &fakeClient{})
				givePet(t, w, int(c.ID), petEnemy(t, game, 1), 25)
				w.Do(func() { e = w.players[int(c.ID)] })
			}
			const initialGold = 70_000
			var quote int
			var seed uint64
			w.Do(func() {
				if _, err := w.LoadAIResidentScripts(catalog); err != nil {
					t.Error(err)
					return
				}
				d, ok := w.playerTrainingDestination(tc.id)
				if !ok || d.craft == nil || d.craft.remote == nil {
					t.Error("reviewed excursion is missing from the compiled catalog")
					return
				}
				if e == nil || e.floor != fishingVillage {
					t.Error("fixture must start in the fishing village")
					return
				}
				e.char.Gold, e.char.HP, e.noenemy = initialGold, -1, 1
				pet := e.pets.Pets[0]
				pet.TempNo, pet.Skills[0] = 112, residentCraftSkill
				if tc.target == 2110 {
					w.addItem(e.inv, w.newItem(game.Items[20148]))
				}
				var reason string
				quote, reason = w.playerCraftQuote(e, d)
				if reason != "" || quote <= 7500 {
					t.Errorf("expected native travel and purchase quote, got %d %q", quote, reason)
				}
				var materials []*data.ItemDef
				for _, raw := range d.craft.args[2:] {
					materials = append(materials, game.Items[scriptNumber(raw)])
				}
				for i := uint64(1); i <= 200; i++ {
					w.rnd = rand.New(rand.NewPCG(i, i+9901))
					if w.mergeItem(&entity{}, materials, pet) == tc.target {
						seed = i
						break
					}
				}
				if seed == 0 {
					t.Error("native result was not reproducible")
				}
			})
			if t.Failed() {
				return
			}
			if tc.resident {
				w.Do(func() {
					program := w.aiActors.scripts[tc.id]
					if !residentScriptTrialReady(program) || !w.residentScriptTripReady(e, program) {
						t.Error("resident must be eligible to run the same craft route")
					}
					w.startResidentScript(e, program)
				})
			} else {
				id := e.id
				w.AssistTaskControl(id, proto.AssistTaskControl{ID: tc.id, Action: "start", ConfirmCraft: true, ConfirmTicket: true, ConfirmGold: true, GoldLimit: quote - 1})
				w.Do(func() {
					w.tickPlayerAssistTasks()
					if e.assistTask == nil || e.assistTask.state != "paused" || e.char.Gold != initialGold || e.floor != fishingVillage {
						t.Error("the entire trip needs to fit the approved amount before departure")
					}
				})
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
				w.AssistTaskControl(id, proto.AssistTaskControl{ID: tc.id, Action: "start", ConfirmCraft: true, ConfirmTicket: true, ConfirmGold: true, GoldLimit: quote})
			}
			w.Do(func() {
				clock, now := w.now, w.now()
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				reachedRemote := false
				for range 2000 {
					now = now.Add(300 * time.Millisecond)
					w.rnd = rand.New(rand.NewPCG(seed, seed+9901))
					if tc.resident {
						if e.aiActor.resident.script == nil {
							break
						}
						w.stepResidentScript(e)
					} else {
						if e.assistTask == nil || e.assistTask.state != "running" {
							break
						}
						w.tickPlayerAssistTasks()
					}
					reachedRemote = reachedRemote || e.floor == tc.remote
				}
				if !reachedRemote || e.floor != 1009 || e.char.Gold != initialGold-quote || w.countItem(e, tc.target) != 1 {
					detail := ""
					if e.assistTask != nil {
						detail = e.assistTask.detail
					} else if tc.resident {
						detail = e.aiActor.goal
						for _, row := range e.aiActor.history {
							detail += " " + row.Kind + " " + row.Text
						}
					}
					t.Errorf("excursion at map %d (%d,%d), remote=%v gold=%d expected=%d product=%d: %s", e.floor, e.x, e.y, reachedRemote, e.char.Gold, initialGold-quote, w.countItem(e, tc.target), strings.TrimSpace(detail))
				}
			})
			if w.Panics() != 0 {
				t.Error("craft expedition panicked")
			}
		})
	}
}
