package world

import (
	"fmt"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestHumanTrainingRecoveryPolicyStart(t *testing.T) {
	w, db, g := trainingCampaignTestWorld(t)
	stop := trainingTransportStops[3]
	const first = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.1"
	const desired = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.2"
	const bag = data.EquipSlots
	if g.Items[13062] == nil {
		t.Fatal("missing native village feather")
	}
	med := &data.ItemDef{ID: 990031, Type: data.ItemOther, Name: "体力回复药", Memo: "恢复耐久力", UseFunc: "ITEM_useRecovery", Argument: "体60"}
	w.Do(func() { g.Items[med.ID] = med })
	for i, tc := range []struct {
		name        string
		early       bool
		hp          int
		legacy      bool
		lastApplied string
		request     string
	}{
		{"legacy_early_positive", true, 80, true, "", ""},
		{"legacy_default_positive", false, 40, true, "", ""},
		{"lost_edit_early_before_error_receipt", true, 80, false, first, desired},
		{"lost_edit_default_before_error_receipt", false, 40, false, first, desired},
		{"lost_first_config", false, 40, false, "", desired},
		{"missing_after_opt_in", false, 40, false, first, ""},
		{"obsolete_after_new_edit", false, 40, false, desired, first},
		{"malformed_generation", false, 40, false, first, "fake"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newChar(t, db, fmt.Sprintf("policy-start-%d", i), stop.floor, stop.x, stop.y)
			c.Hometown, c.Elder, c.Level, c.Vital, c.Charm, c.Gold = 1, -1, 20, 80, 100, 6000
			id, cl := int(c.ID), &fakeClient{}
			w.Enter(c, cl)
			t.Cleanup(func() { <-w.Leave(id, cl) })
			var hp, mp int
			var medicine, feather *Item
			w.Do(func() {
				e := w.players[id]
				e.char.HP = -1
				maxHP, maxMP := w.maxHPMP(e)
				hp, mp = tc.hp*maxHP/100, maxMP
				e.char.HP, e.char.MP = hp, mp
				medicine, feather = w.newItem(med), w.newItem(g.Items[13062])
				e.inv[bag], e.inv[bag+1] = medicine, feather
			})
			// A has Medicine=true. C was never dispatched. Even if a new
			// catalog comes back under A, C must not inherit A's policy.
			cfg := proto.AssistConfig{StwField: true, Medicine: true, HealHP: 50, RecoveryPolicyID: tc.lastApplied}
			w.ConfigureAssistFrom(id, cl, cfg)
			cmd := proto.AssistTaskControl{ID: trainingCampaignID, Action: "start", RecoveryPolicyID: tc.request,
				EarlyFieldRecovery: tc.early, ConfirmGold: true, GoldLimit: 1500}
			if tc.early {
				cmd.EarlyFieldRecoveryID = catalogTrainingEarlyID(t, w, id, cl, cmd.ID)
			}
			cl.take()
			w.AssistTaskControlFrom(id, cl, cmd)
			checked := false
			w.Do(func() {
				e := w.players[id]
				if tc.legacy {
					task := e.assistTask
					if task == nil || task.training == nil || task.training.earlyFieldRecovery != tc.early {
						t.Error("legacy control did not reach the intended training path")
					} else {
						w.advanceAssistTask(e, task)
						if e.inv[bag] != nil || e.char.HP <= hp || e.char.MP != mp || e.char.Gold != 6000 || e.inv[bag+1] != feather {
							t.Error("positive control must use exactly the configured medicine, not charge or use the feather")
						}
					}
				} else if e.assistTask != nil || e.fight != nil || e.char.HP != hp || e.char.MP != mp || e.char.Gold != 6000 ||
					e.inv[bag] != medicine || e.inv[bag+1] != feather || (assistRoutePoint{e.floor, e.x, e.y}) != (assistRoutePoint{stop.floor, stop.x, stop.y}) {
					t.Error("stale policy changed training, HP/MP, medicine, feather, gold or position")
				}
				checked = true
			})
			if !checked || w.Panics() != 0 {
				t.Fatal("world turn did not finish normally")
			}
			if !tc.legacy {
				assertTrainingRecoveryPolicyStatus(t, cl, "stopped")
			}
		})
	}
}

func TestHumanTrainingRecoveryPolicyRuntime(t *testing.T) {
	w, db, g := trainingCampaignTestWorld(t)
	stop := trainingTransportStops[3]
	const epoch = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa."
	const bag = data.EquipSlots
	if g.Items[13062] == nil {
		t.Fatal("missing native village feather")
	}
	med := &data.ItemDef{ID: 990032, Type: data.ItemOther, Name: "体力回复药", Memo: "恢复耐久力", UseFunc: "ITEM_useRecovery", Argument: "体60"}
	c := newChar(t, db, "policy-runtime", stop.floor, stop.x, stop.y)
	c.Hometown, c.Elder, c.Level, c.Vital, c.Charm, c.Gold = 1, -1, 20, 80, 100, 6000
	id, cl := int(c.ID), &fakeClient{}
	w.Enter(c, cl)
	t.Cleanup(func() { <-w.Leave(id, cl) })
	w.Do(func() { g.Items[med.ID] = med })
	cfg := proto.AssistConfig{StwField: true, Medicine: true, HealHP: 50, RecoveryPolicyID: epoch + "1"}
	w.ConfigureAssistFrom(id, cl, cfg)
	cmd := proto.AssistTaskControl{ID: trainingCampaignID, Action: "start", ConfirmGold: true, GoldLimit: 1500,
		EarlyFieldRecovery: true, EarlyFieldRecoveryID: catalogTrainingEarlyID(t, w, id, cl, trainingCampaignID), RecoveryPolicyID: cfg.RecoveryPolicyID}
	w.AssistTaskControlFrom(id, cl, cmd)
	w.AssistRecoveryConfigDropped(id, &fakeClient{}) // delayed signal from a different connection
	var original *playerAssistTask
	w.Do(func() {
		original = w.players[id].assistTask
		if original == nil || original.state != "running" || !original.training.earlyFieldRecovery || original.start.RecoveryPolicyID != "" {
			t.Error("running task needs current explicit consent, without persisting its generation")
		}
	})
	if t.Failed() {
		return
	}
	cl.take()
	w.AssistRecoveryConfigDropped(id, cl)
	assertTrainingRecoveryPolicyStatus(t, cl, "paused")
	w.Do(func() {
		e := w.players[id]
		maxHP, maxMP := w.maxHPMP(e)
		e.char.HP, e.char.MP = maxHP*40/100, maxMP
		e.inv[bag], e.inv[bag+1] = w.newItem(med), w.newItem(g.Items[13062])
	})
	assertHeld := func(applied bool) {
		t.Helper()
		checked := false
		w.Do(func() {
			e := w.players[id]
			hp, mp, medicine, feather := e.char.HP, e.char.MP, e.inv[bag], e.inv[bag+1]
			for range 10 {
				w.tickConfiguredFieldRecovery()
				w.advanceAssistTask(e, original)
			}
			if e.assistTask != original || original.state != "paused" || original.training.earlyFieldRecovery || e.fight != nil ||
				e.char.Gold != 6000 || e.char.HP != hp || e.char.MP != mp || e.inv[bag] != medicine || e.inv[bag+1] != feather || e.floor != stop.floor ||
				e.assist.recoveryPolicy.waiting() == applied || e.assist.medicine == applied {
				t.Error("lost edit held neither the original training task nor all automatic recovery and costs")
			}
			if applied && (e.assist.healHP != 95 || e.assist.pauseBelow != 0 || e.assist.resumeAt != 0) {
				t.Error("ACK must bind the effective, normalized policy")
			}
			checked = true
		})
		if !checked || w.Panics() != 0 {
			t.Fatal("world turn did not finish normally")
		}
	}
	assertHeld(false)
	// A legacy-shaped or wrong config cannot quietly restore the old policy.
	for _, wrong := range []string{"", epoch + "1", "malformed"} {
		cl.take()
		w.ConfigureAssistFrom(id, cl, proto.AssistConfig{RecoveryPolicyID: wrong})
		assertTrainingRecoveryPolicyAck(t, cl, wrong, false)
		assertHeld(false)
	}
	cfg.Medicine, cfg.RecoveryPolicyID, cfg.HealHP, cfg.ResumeEncounterHP = false, epoch+"3", 100, 80
	cl.take()
	w.ConfigureAssistFrom(id, cl, cfg)
	assertTrainingRecoveryPolicyAck(t, cl, cfg.RecoveryPolicyID, true)
	assertHeld(true)
	cl.take()
	w.AssistTaskControlFrom(id, cl, proto.AssistTaskControl{Action: "resume", RecoveryPolicyID: epoch + "1"})
	assertTrainingRecoveryPolicyStatus(t, cl, "paused")
	assertHeld(true)
	w.AssistTaskControlFrom(id, cl, proto.AssistTaskControl{Action: "resume", RecoveryPolicyID: cfg.RecoveryPolicyID})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != original || original.state != "running" || original.training.earlyFieldRecovery || original.recoveryPolicyHold || e.inv[bag] == nil {
			t.Error("only explicit continue on the applied generation may release the task, without early consent or spending")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("unexpected world panic")
	}
}

func assertTrainingRecoveryPolicyStatus(t *testing.T, cl *fakeClient, state string) {
	t.Helper()
	for _, m := range cl.take() {
		if status, ok := m.(*proto.AssistTaskStatus); ok && status.State == state && status.PauseKind == "recovery_policy" {
			return
		}
	}
	t.Fatalf("missing explicit recovery_policy %s status", state)
}

func assertTrainingRecoveryPolicyAck(t *testing.T, cl *fakeClient, id string, applied bool) {
	t.Helper()
	for _, m := range cl.take() {
		if ack, ok := m.(*proto.AssistConfigApplied); ok && ack.RecoveryPolicyID == id && ack.Applied == applied &&
			(applied && ack.Reason == "" || !applied && ack.Reason == "recovery_policy") {
			return
		}
	}
	t.Fatalf("missing policy ACK id=%q applied=%t", id, applied)
}

func TestHumanTrainingRecoveryPolicyReconnect(t *testing.T) {
	w, db, _ := trainingCampaignTestWorld(t)
	stop := trainingTransportStops[3]
	const oldID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.1"
	const newID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.1"
	c := newChar(t, db, "policy-reconnect", stop.floor, stop.x, stop.y)
	c.Hometown, c.Elder, c.Level, c.Vital, c.Charm, c.Gold = 1, -1, 20, 80, 100, 6000
	id, old, current := int(c.ID), &fakeClient{}, &fakeClient{}
	w.Enter(c, old)
	w.ConfigureAssistFrom(id, old, proto.AssistConfig{StwField: true, HealHP: 50, Medicine: true, RecoveryPolicyID: oldID})
	assertTrainingRecoveryPolicyAck(t, old, oldID, true)
	<-w.Leave(id, old)
	w.Enter(c, current)
	t.Cleanup(func() { <-w.Leave(id, current) })
	cmd := proto.AssistTaskControl{ID: trainingCampaignID, Action: "start", RecoveryPolicyID: oldID, ConfirmGold: true, GoldLimit: 1500}
	w.AssistTaskControlFrom(id, current, cmd)
	assertTrainingRecoveryPolicyStatus(t, current, "stopped")
	w.ConfigureAssistFrom(id, current, proto.AssistConfig{StwField: true, HealHP: 50, RecoveryPolicyID: newID})
	assertTrainingRecoveryPolicyAck(t, current, newID, true)
	w.ConfigureAssistFrom(id, old, proto.AssistConfig{Medicine: true, RecoveryPolicyID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.2"})
	w.AssistRecoveryConfigDropped(id, old)
	w.AssistTaskControlFrom(id, current, cmd)
	assertTrainingRecoveryPolicyStatus(t, current, "stopped")
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != nil || !e.assist.recoveryPolicy.permits(newID) || e.assist.medicine || e.char.Gold != 6000 {
			t.Error("previous connection changed recovery, started a task or spent gold")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("unexpected world panic")
	}
}
