package world

import (
	"io"
	"log/slog"
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// The world receives real controls and executes real recovery, but the test
// drives each turn deterministically, with no wall-clock tick or live data.
func TestHumanTrainingRecoveryPolicyWorldTurns(t *testing.T) {
	const epoch = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa."
	const bag = data.EquipSlots
	const campaign = trainingCampaignID
	phases := []struct {
		name string
		tick func(*World, *entity)
	}{
		{"actor_recovery_before_tasks", func(w *World, _ *entity) { w.tickConfiguredFieldRecovery(); w.tickPlayerAssistTasks() }},
		{"five_second_player_clock", func(w *World, _ *entity) { w.tickPlayers() }},
		{"before_wild_encounter", func(w *World, e *entity) { w.recoverBeforeWildEncounter(e) }},
	}
	for _, phase := range phases {
		for _, flow := range []string{"default_rejected", "early_rejected", "already_paused", "running_drop", "B_applied_positive"} {
			t.Run(flow+"/"+phase.name, func(t *testing.T) {
				cl := &fakeClient{}
				med := &data.ItemDef{ID: 990031, Type: data.ItemOther, Name: "体力回复药", Memo: "恢复耐久力", UseFunc: "ITEM_useRecovery", Argument: "体30"}
				feather := &Item{ID: 13062, Pile: 1}
				e := &entity{id: 1, kind: "player", floor: 2000, x: 19, y: 21, client: cl,
					char: store.Character{ID: 1, Vital: 80, Level: 20, HP: -1, Gold: 6000},
					inv:  new(inventory), pets: &petBag{Battle: -1, Ride: -1}}
				w := &World{
					game:    &data.Game{Items: map[int]*data.ItemDef{med.ID: med}},
					players: map[int]*entity{e.id: e}, cmds: make(chan func()), saves: make(chan func(), 64),
					floors: map[int]map[int]*entity{fishingVillage: {2: {id: 2, npc: &data.NPC{Function: "TrainingTransport"}}}},
					log:    slog.New(slog.NewTextHandler(io.Discard, nil)), rnd: rand.New(rand.NewPCG(1, 1)),
					now: func() time.Time { return time.Unix(2000, 0) }, Rules: DefaultRules(),
				}
				done := make(chan struct{})
				go func() {
					defer close(done)
					for f := range w.cmds {
						f()
					}
				}()
				t.Cleanup(func() { close(w.cmds); <-done })

				a := proto.AssistConfig{StwField: true, Medicine: true, HealHP: 50, RecoveryPolicyID: epoch + "1"}
				w.ConfigureAssistFrom(e.id, cl, a)
				assertTrainingRecoveryPolicyAck(t, cl, a.RecoveryPolicyID, true)
				medicine := w.newItem(med)
				e.inv[bag], e.inv[bag+1] = medicine, feather
				maxHP, maxMP := w.maxHPMP(e)
				hp := maxHP * 40 / 100
				e.char.HP, e.char.MP = hp, maxMP
				var original *playerAssistTask
				switch flow {
				case "B_applied_positive":
					b := a
					b.RecoveryPolicyID = epoch + "3"
					w.ConfigureAssistFrom(e.id, cl, b)
					assertTrainingRecoveryPolicyAck(t, cl, b.RecoveryPolicyID, true)
				case "default_rejected", "early_rejected":
					entries := []proto.AssistScript{{ID: campaign}}
					w.issueTrainingEarlyOffers(e, entries)
					if entries[0].EarlyFieldRecoveryID == "" {
						t.Fatal("fixture must issue an early offer under A")
					}
					// C would disable medicine, but never reaches dispatch. An
					// old-policy offer must not permit either style of start.
					cmd := proto.AssistTaskControl{ID: campaign, Action: "start", RecoveryPolicyID: epoch + "2",
						ConfirmGold: true, GoldLimit: 1500, EarlyFieldRecovery: flow == "early_rejected",
						EarlyFieldRecoveryID: entries[0].EarlyFieldRecoveryID}
					w.AssistTaskControlFrom(e.id, cl, cmd)
					assertTrainingRecoveryPolicyStatus(t, cl, "stopped")
				case "already_paused", "running_drop":
					d, ok := w.playerTrainingDestination(campaign)
					if !ok || !d.campaign {
						t.Fatal("fixture must resolve native campaign")
					}
					original = &playerAssistTask{start: proto.AssistTaskControl{ID: campaign}, state: "running",
						training: &playerAssistTraining{destination: d, earlyFieldRecovery: true, budget: 1500}}
					e.assistTask = original
					if flow == "already_paused" {
						w.pausePlayerAssistUntil(e, assistReasonPlayerHP, "低体力", assistResumeCondition{charHP: 85, trainingFieldConflict: true})
					}
					cl.take()
					w.AssistRecoveryConfigDropped(e.id, cl)
					assertTrainingRecoveryPolicyStatus(t, cl, "paused")
				}

				assertTurn := func(stage string, useMedicine bool) {
					t.Helper()
					checked := false
					w.Do(func() {
						phase.tick(w, e)
						count := 0
						if it := e.inv[bag]; it != nil {
							count = it.count()
						}
						if e.char.Gold != 6000 || e.inv[bag+1] != feather || e.char.MP != maxMP || e.fight != nil || e.assistTask != original ||
							e.floor != 2000 || e.x != 19 || e.y != 21 || original != nil && (original.state != "paused" || original.training.earlyFieldRecovery || original.training.budget != 1500) {
							t.Errorf("%s: altered task, gold, feather, MP, battle or position", stage)
						}
						if useMedicine && (count != 0 || e.char.HP <= hp) || !useMedicine && (count != 1 || e.char.HP != hp) {
							t.Errorf("%s: HP %d->%d/%d, medicine 1->%d, want use=%t", stage, hp, e.char.HP, maxHP, count, useMedicine)
						}
						checked = true
					})
					if !checked || w.Panics() != 0 {
						t.Fatal("world turn did not finish normally")
					}
				}
				assertTurn("first turn", flow == "B_applied_positive")
				if original != nil {
					// B has medicine ON but changes the vitals line. On a
					// normal HP pause that change can auto-resume the task.
					// This hold is different: ACK alone must not resume it.
					b := a
					b.RecoveryPolicyID, b.HealHP, b.PauseEncounterHP = epoch+"3", 75, 60
					w.ConfigureAssistFrom(e.id, cl, b)
					assertTrainingRecoveryPolicyAck(t, cl, b.RecoveryPolicyID, true)
					assertTurn("after ACK before explicit resume", false)
					w.AssistTaskControlFrom(e.id, cl, proto.AssistTaskControl{Action: "resume", RecoveryPolicyID: b.RecoveryPolicyID})
					w.Do(func() {
						if e.assistTask != original || original.state != "running" || original.recoveryPolicyHold || original.training.earlyFieldRecovery || e.inv[bag] != medicine {
							t.Error("only matching explicit resume can release the task without early consent or spending")
						}
					})
				}
			})
		}
	}
}

// The recovery-policy fence must stop spending, not remove the player's
// previously applied encounter guard. A real enemy fixture makes an
// accidental fallthrough observable as a battle, not just a missing status.
func TestRecoveryPolicyPreservesWalkingEncounterPause(t *testing.T) {
	const epoch = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa."
	const bag = data.EquipSlots
	for _, flow := range []string{"applied", "dropped", "rejected", "unseen_edit", "legacy_dropped", "reapplied"} {
		t.Run(flow, func(t *testing.T) {
			cl := &fakeClient{}
			med := &data.ItemDef{ID: 990031, Type: data.ItemOther, Name: "体力回复药", Memo: "恢复耐久力", UseFunc: "ITEM_useRecovery", Argument: "体30"}
			e := &entity{id: 1, kind: "player", floor: 2000, x: 19, y: 21, client: cl,
				char: store.Character{ID: 1, Vital: 80, Level: 20, HP: -1, Gold: 6000},
				inv:  new(inventory), pets: &petBag{Battle: -1, Ride: -1}}
			area := &data.EncountArea{Floor: 2000, EnemyMax: 1, Groups: []int{1}, GroupProbs: []int{1}}
			w := &World{
				game: &data.Game{Items: map[int]*data.ItemDef{med.ID: med}, Battle: &data.BattleData{
					Groups:  map[int]*data.Group{1: {ID: 1, Enemies: []int{990032}, Probs: []int{1}, AppearItem: -1, HideItem: -1}},
					Enemies: map[int]*data.Enemy{990032: {ID: 990032, TempNo: 1, LvMin: 1, LvMax: 1, CreateMax: 1}},
					Temps:   map[int]*data.EnemyTemp{1: {TempNo: 1, Base: [4]int{25, 25, 25, 25}}},
				}},
				players: map[int]*entity{e.id: e}, cmds: make(chan func()), saves: make(chan func(), 64),
				floors: map[int]map[int]*entity{fishingVillage: {2: {id: 2, npc: &data.NPC{Function: "TrainingTransport"}}}},
				log:    slog.New(slog.NewTextHandler(io.Discard, nil)), rnd: rand.New(rand.NewPCG(1, 1)),
				now: func() time.Time { return time.Unix(2000, 0) }, Rules: DefaultRules(),
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				for f := range w.cmds {
					f()
				}
			}()
			t.Cleanup(func() { close(w.cmds); <-done })

			held := flow == "dropped" || flow == "rejected" || flow == "unseen_edit"
			a := proto.AssistConfig{StwField: true, HealHP: 95, Medicine: held, PauseEncounterHP: 50, ResumeEncounterHP: 80,
				RecoveryPolicyID: epoch + "1"}
			if flow == "legacy_dropped" {
				a.RecoveryPolicyID = ""
			}
			w.ConfigureAssistFrom(e.id, cl, a)
			if a.RecoveryPolicyID != "" {
				assertTrainingRecoveryPolicyAck(t, cl, a.RecoveryPolicyID, true)
			}
			switch flow {
			case "dropped", "legacy_dropped", "reapplied":
				w.AssistRecoveryConfigDropped(e.id, cl)
				if flow == "reapplied" {
					a.RecoveryPolicyID = epoch + "3"
					w.ConfigureAssistFrom(e.id, cl, a)
					assertTrainingRecoveryPolicyAck(t, cl, a.RecoveryPolicyID, true)
				}
			case "rejected":
				bad := a
				bad.PauseEncounterHP, bad.ResumeEncounterHP = 0, 0
				w.ConfigureAssistFrom(e.id, cl, bad)
				assertTrainingRecoveryPolicyAck(t, cl, bad.RecoveryPolicyID, false)
			case "unseen_edit":
				w.AssistTaskControlFrom(e.id, cl, proto.AssistTaskControl{ID: trainingCampaignID, Action: "start", RecoveryPolicyID: epoch + "2"})
				assertTrainingRecoveryPolicyStatus(t, cl, "stopped")
			}
			medicine := w.newItem(med)
			for _, step := range []struct {
				pct    int
				paused bool
			}{{40, true}, {60, true}, {80, false}} {
				ok := false
				w.Do(func() {
					maxHP, maxMP := w.maxHPMP(e)
					hp := maxHP * step.pct / 100
					e.char.HP, e.char.MP, e.inv[bag] = hp, maxMP, medicine
					w.startWildBattle(e, area, wildEncounterWalking)
					if e.fight != nil && e.fight.room.timer != nil {
						e.fight.room.timer.Stop()
					}
					_, state := e.fieldRecoveryPolicy()
					if state.paused != step.paused || (e.fight == nil) != step.paused || e.assistRecoveryPolicyHeld() != held ||
						state.paused && state.pauseTrigger != assistReasonPlayerHP {
						t.Errorf("HP %d%%: paused=%t fight=%t held=%t trigger=%q, want paused=%t fight=%t held=%t",
							step.pct, state.paused, e.fight != nil, e.assistRecoveryPolicyHeld(), state.pauseTrigger, step.paused, !step.paused, held)
					}
					if e.char.HP != hp || e.char.MP != maxMP || e.char.Gold != 6000 || e.inv[bag] != medicine || medicine.count() != 1 {
						t.Errorf("HP %d%%: encounter guard spent medicine, MP, HP, or gold", step.pct)
					}
					ok = true
				})
				if !ok || w.Panics() != 0 || t.Failed() {
					if !ok || w.Panics() != 0 {
						t.Fatal("walking encounter did not complete normally")
					}
					return // do not carry an unexpected battle into the next step
				}
			}
		})
	}
}
