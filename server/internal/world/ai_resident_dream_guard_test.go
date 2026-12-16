package world

import (
	"os"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"strings"
	"testing"
	"time"
)

func TestDreamGuardPreparation(t *testing.T) {
	for _, floor := range []int{41, 42} {
		t.Run(itoa(floor), func(t *testing.T) { runTestDreamGuardPreparation(t, floor) })
	}
}
func runTestDreamGuardPreparation(t *testing.T, floor int) {
	for _, mode := range []string{"unprepared", "repeat", "no-gold", "help"} {
		t.Run(mode, func(t *testing.T) {
			model := make(residentStallModel, 2)
			w, _, _, _, now := gapPlayer(t, "guard")
			w.Do(func() {
				e := contractTestResident(t, w, floor, 33, 42)
				if mode == "help" {
					w.EnableAIResidentExpeditions()
					if path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA"); path != "" {
						if _, err := w.LoadAIResidentScripts(path); err != nil {
							t.Error(err)
							return
						}
					}
				}
				w.aiActors.adaptiveTraining = true
				w.Rules.EncounterRate = 0
				e.char.Level, e.char.Vital, e.char.Str, e.char.Dex, e.char.HP = 100, 100, 150, 60, -1
				e.char.EndEvents, e.char.NowEvents = "4", "32"
				w.giveDrops(e, []int{2603}, nil)
				r := e.aiActor.resident
				prepare := func() {
					*now = now.Add(4 * time.Minute)
					e.char.HP = -1
					w.placeOnFloor(e, floor, 33, 42, 0)
					r.returning = false
				}
				try := func() {
					for range 10 {
						*now = now.Add(time.Second)
						e.stepTokens = StepBurst
						w.pursueResidentActivity(e, "dream-deliver-1")
						if e.fight != nil || r.returning {
							return
						}
					}
				}
				if mode == "repeat" {
					e.char.Vital, e.char.Str, e.char.Dex = 300, 500, 300
					for attempt := 1; attempt <= 2; attempt++ {
						prepare()
						try()
						if e.fight == nil {
							t.Errorf("missing challenge %d", attempt)
							return
						}
						ft := e.fight
						before := w.residentTrainingLoadout(e)
						e.char.Str -= 100
						ft.b.F[ft.slot].HP = 0
						w.endBattle(ft.room, 1-ft.slot/battle.SideOffset)
						e.char.Str += 100
						if r.dreamGuard.build != before {
							t.Error("did not remember starting build")
							return
						}
						if r.dreamGuard.losses != attempt {
							t.Errorf("loss count %d", r.dreamGuard.losses)
							return
						}
					}
					prepare()
				}
				try()
				if e.fight != nil || !r.returning || r.clinicVisited || !strings.Contains(r.review, "卡卡金宝") || !e.eventNow(32) || !w.hasItem(e, 2603) || e.eventDone(32) {
					t.Errorf("failed to prepare: returning=%v review=%q", r.returning, r.review)
					return
				}
				if w.residentFixedReturnFeather(e) >= 0 {
					t.Error("unexpected feather")
					return
				}
				if mode == "no-gold" {
					e.char.Gold = 0
					if w.residentCashShortfall(e) <= 0 || w.petsHurt(e) {
						t.Error("need a healthy resident below reserve")
						return
					}
				}
				for range 400 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.travelAIResident(e)
					if e.floor == 6000 && !r.returning {
						break
					}
				}
				if r.returning || e.floor != 6000 || !w.hasItem(e, 2603) || !e.eventNow(32) {
					t.Errorf("retreat stopped at %d (%d,%d): %s", e.floor, e.x, e.y, e.aiActor.goal)
					return
				}
				if mode == "help" {
					w.Rules.EncounterRate = 100

					for range 180 {
						*now = now.Add(time.Second)
						e.stepTokens = StepBurst
						w.stepAIResident(e)
						if !w.hasItem(e, 2603) || !e.eventNow(32) || e.fight != nil {
							t.Error("lost protected delivery or challenged again")
							return
						}
						if !r.stall.exhausted {
							continue
						}
						if r.stall.lastAttempt.Sub(r.stall.firstAttempt) >= residentStallConfirm {
							w.UseAIDialogue(t.Context())
							w.UseAIActorBrain(NewAIDialogue(model, 300, "", "").NewActorBrain())
							// Same evidence just before confirmation must not dispatch.
							confirmed := r.stall
							r.stall.firstAttempt = r.stall.lastAttempt.Add(-residentStallConfirm + time.Second)
							w.reviewResidentStall(e, *now)
							if e.aiActor.planning || !r.stall.nextReview.IsZero() {
								t.Error("early help")
								return
							}
							// Completion on the same map invalidates the old report.
							r.stall = confirmed
							e.clearEventNow(32)
							w.reviewResidentStall(e, *now)
							if e.aiActor.planning || r.stall.count != 0 {
								t.Error("stale delivery request")
								return
							}
							e.setEventNow(32)
							r.stall = confirmed
							w.stepAIResident(e)
							if !e.aiActor.planning || r.stall.nextReview.IsZero() {
								t.Errorf("missing review: %+v", r.stall)
							}
							return
						}
					}
					t.Errorf("no bounded review: %+v", r.stall)
					return
				}
				// Same quest and level after returning with an improved loadout.
				prepare()
				e.char.Vital, e.char.Str, e.char.Dex = 300, 600, 300
				try()
				if e.fight == nil {
					t.Error("did not retry after improvement")
					return
				}
				for range 40 {
					w.aiBattleCommands(e)
					if e.fight != nil {
						w.resolveTurn(e.fight.room)
					}
					if e.fight == nil {
						break
					}
				}
				if e.floor != 41 || r.dreamGuard.losses != 0 {
					t.Error("guard win not registered")
					return
				}
				for range 40 {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.pursueResidentActivity(e, "dream-deliver-1")
					if e.eventDone(32) {
						break
					}
				}
				if !e.eventDone(32) || w.hasItem(e, 2603) || !w.hasItem(e, 2606) {
					t.Error("missing delivery after preparation")
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic")
			}
			if mode == "help" && !t.Failed() {
				select {
				case req := <-model:
					if !strings.Contains(req.input, "保留先见之光回记录点") {
						t.Error("model did not receive recall blocker")
					}
				case <-time.After(2 * time.Second):
					t.Error("missing model request")
				}
			}
		})
	}
}

func TestDreamRecallReply(t *testing.T) {
	for _, mode := range []string{"still-blocked", "before-review", "after-review"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _, _, now := gapPlayer(t, "guard")
			model := make(pendingDialogueModel, 1)
			var e *entity
			w.Do(func() {
				e = contractTestResident(t, w, 6000, 73, 55)
				w.EnableAIResidentExpeditions()
				w.UseAIDialogue(t.Context())
				w.UseAIActorBrain(NewAIDialogue(model, 300, "", "").NewActorBrain())
				e.setEventNow(32)
				e.inv[data.EquipSlots] = w.newItem(w.game.Items[2603])
				if !w.dreamRecallBlocked(e) {
					t.Error("expected protected delivery to block recall")
					return
				}
				w.noteResidentStall(e, residentTrainingRouteStall, residentStallAttempt{Direction: "就近练级", Result: "没有可走路线"})
				*now = now.Add(residentStallConfirm)
				w.noteResidentStall(e, residentTrainingRouteStall, residentStallAttempt{Direction: "保留先见之光回记录点", Result: "任务物品禁止回记录点"})
				s := &e.aiActor.resident.stall
				s.exhausted, s.dreamRecall = true, true
				w.reviewResidentStall(e, *now)
			})
			var call pendingDialogueCall
			select {
			case call = <-model:
			case <-time.After(2 * time.Second):
				t.Fatal("missing recall diagnosis request")
			}
			var bag inventory
			var gold, xp, x, y int
			w.Do(func() {
				if mode != "still-blocked" {
					e.inv[data.EquipSlots] = nil
					if _, block := w.checkReturnHome(e); block != returnHomeAllowed {
						t.Error("recall still blocked")
					}
				}
				bag, gold, xp, x, y = *e.inv, e.char.Gold, e.char.Exp, e.x, e.y
				if mode == "after-review" {
					w.reviewResidentStall(e, *now)
				}
			})
			call.reply <- `{"goal":"explore","reason":"试新的练级路线"}`
			waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
			w.Do(func() {
				r := e.aiActor.resident
				if e.floor != 6000 || e.x != x || e.y != y || e.char.Exp != xp || e.char.Gold != gold || *e.inv != bag || e.assistTask != nil {
					t.Error("reply moved the resident, consumed resources or started assistance")
				}
				if mode == "still-blocked" {
					if w.aiActors.acceptedModelDecisions != 1 || r.intent.Goal != "explore" || !r.alternateSpot {
						t.Error("valid advice was not applied")
					}
				} else if w.aiActors.acceptedModelDecisions != 0 || r.intent.Goal == "explore" || r.alternateSpot {
					t.Errorf("stale advice applied: accepted=%d goal=%q alternate=%v", w.aiActors.acceptedModelDecisions, r.intent.Goal, r.alternateSpot)
				}
			})
		})
	}
}
