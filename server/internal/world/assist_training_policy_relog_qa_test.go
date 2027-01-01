package world

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// qaResumeProbe reads the task in the same world turn that answers a command.
type qaResumeProbe struct {
	*fakeClient
	seen func(*proto.AssistTaskStatus) // on the world loop, before any later tick
}

func (c *qaResumeProbe) Send(m proto.Message) {
	if s, ok := m.(*proto.AssistTaskStatus); ok {
		c.seen(s)
	}
	c.fakeClient.Send(m)
}

// QA #2709/#2728. A running campaign that negotiated RecoveryPolicyID is
// interrupted by a relog. The old generation and the old consent must each be
// refused for their own reason without losing the stored checkpoint, and an
// applied new generation must continue that same checkpoint without early
// supplies. Real supplies under consent before and after it prove that the 120
// free steps are not free merely because nothing could be used.
// A campaign has no native route step (its cursor stays -1), so a restart from
// scratch looks the same. The paused task is therefore given a fixture cursor.
// TestQATrainingEarlyRecoveryTwoBattles keeps covering clients without an ID.
func TestQATrainingRecoveryPolicyRelogCheckpoint(t *testing.T) {
	const medicineID, bottleID, necklaceID = 1500, 1510, 2518 // 体 100, 气20, 滋润 Lv2 (130 HP, 12 MP)
	const bag, cash = data.EquipSlots, 6000
	const oldEpoch, newEpoch = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb."
	stop := trainingTransportStops[3]
	for _, tc := range []struct {
		name   string
		spirit bool // bottle then spirit; otherwise one HP medicine
		want   []string
	}{
		{"policy medicine", false, []string{"medicine"}},
		{"policy bottle and spirit", true, []string{"bottle", "cast"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := trainingCampaignTestWorld(t)
			for _, id := range []int{medicineID, bottleID, necklaceID} {
				if g.Items[id] == nil {
					t.Fatalf("missing shipped item %d", id)
				}
			}
			c := newChar(t, db, "qa-policy-relog", stop.floor, stop.x, stop.y)
			// Record at the fishing elder through Elder, which a logout saves.
			// Hometown is only written when a character is created.
			c.Elder, c.Level, c.Charm, c.Gold = 1, 20, 100, cash
			c.Vital, c.Str, c.Tgh, c.Dex = 80, 200, 200, 200
			id, cl := int(c.ID), &fakeClient{}
			var conn Client = cl // the identity the world knows; cl collects its messages
			w.Enter(c, cl)
			t.Cleanup(func() { <-w.Leave(id, conn) })

			now := time.Now()
			w.Do(func() { w.Rules.EncounterRate, w.now = 1, func() time.Time { return now } })
			t.Cleanup(func() { w.Do(func() { w.now = time.Now }) })

			// sample must run on the world loop.
			sample := func() (s qaTrainingLedger) {
				e := w.players[id]
				s.maxHP, s.maxMP = w.maxHPMP(e)
				s.hp, s.mp = e.char.HP, e.char.MP
				if s.hp < 0 {
					s.hp = s.maxHP
				}
				s.med, s.bottle = w.countItem(e, medicineID), w.countItem(e, bottleID)
				s.gold, s.floor, s.x, s.y, s.fight = e.char.Gold, e.floor, e.x, e.y, e.fight != nil
				if k := e.assistTask; k != nil {
					s.state, s.detail = k.state, k.detail
					s.early = k.training != nil && k.training.earlyFieldRecovery
				}
				return
			}
			var prev qaTrainingLedger
			var used []string // one entry per unit or cast, in order
			step := 0         // virtual seconds advanced by tick
			// Without consent every sample must equal the sealed ledger, so a
			// change that is undone before the next stage still fails.
			var sealed qaTrainingLedger
			watch, samples := "", 0
			count := func(from string, s qaTrainingLedger) {
				if watch != "" {
					samples++
					want := sealed
					want.state, want.detail, want.early = s.state, s.detail, false
					if s != want {
						t.Fatalf("%s: first difference at step %d/%s (sample %d): %+v, want %+v", watch, (samples+2)/3, from, samples, s, want)
					}
				}
				for range prev.med - s.med {
					used = append(used, "medicine")
				}
				for range prev.bottle - s.bottle {
					used = append(used, "bottle")
				}
				if s.mp < prev.mp {
					used = append(used, "cast")
					if tc.spirit && prev.mp-s.mp != 12 {
						t.Errorf("cast cost %d, want 12", prev.mp-s.mp)
					}
				}
				if s.gold != prev.gold {
					t.Errorf("gold %d→%d outside a battle", prev.gold, s.gold)
				}
				if change := qaTrainingChange(prev, s); change != "" {
					t.Logf("QA policy-row step=%d from=%s %s", step, from, change)
				}
				prev = s
			}
			look := func(from string) qaTrainingLedger {
				var s qaTrainingLedger
				w.Do(func() { s = sample() })
				count(from, s)
				return s
			}
			// The world's own 300 ms timer also runs, so it is sampled apart
			// from the two executors driven here inside one world turn.
			tick := func() qaTrainingLedger {
				var timer, care, task qaTrainingLedger
				w.Do(func() {
					timer = sample()
					now = now.Add(time.Second)
					w.players[id].stepTokens = 2
					w.tickConfiguredFieldRecovery()
					care = sample()
					w.tickPlayerAssistTasks()
					task = sample()
				})
				count("world-timer", timer)
				step++
				count("field-recovery", care)
				count("assist-task", task)
				return task
			}
			// free runs n steps without consent and accounts for all 3n samples.
			free := func(when string, n int) {
				t.Helper()
				watch, samples = when, 0
				for range n {
					tick()
				}
				watch = ""
				if samples != 3*n {
					t.Fatalf("%s: %d samples, want %d", when, samples, 3*n)
				}
				t.Logf("QA policy-samples %s steps=%d samples=%d", when, n, samples)
			}
			// place is only called without a running task: at 80% nothing else
			// may supply, so the fixture write cannot hide a real one.
			place := func() {
				look("before-fixture-place")
				w.Do(func() {
					e := w.players[id]
					maxHP, maxMP := w.maxHPMP(e)
					e.char.HP, e.char.MP = (80*maxHP+99)/100, (31*maxMP+99)/100
					prev = sample()
				})
			}
			// supplied runs until one encounter and wins it; the supplies on
			// the way must be exactly the consented ones.
			supplied := func(battle int) {
				t.Helper()
				from := len(used)
				s := prev
				for range 600 {
					if s = tick(); s.fight || s.state != "running" {
						break
					}
				}
				if got := used[from:]; !s.fight || strings.Join(got, ",") != strings.Join(tc.want, ",") || s.hp*100 < 85*s.maxHP {
					t.Fatalf("battle %d: supplies %v, want %v, at %+v", battle, got, tc.want, s)
				}
				cl.take()
				for range 60 {
					target := -1
					w.Do(func() {
						e := w.players[id]
						if e.fight == nil {
							return
						}
						for slot, f := range e.fight.b.F {
							if slot/10 != e.fight.slot/10 && f != nil && f.Alive() {
								target = slot
								break
							}
						}
					})
					if target < 0 {
						break
					}
					w.BattleCommand(id, "attack", target, 0)
				}
				end, ok := find[*proto.BattleEnd](cl.take())
				var after qaTrainingLedger
				award := 0
				w.Do(func() { after, award = sample(), w.Rules.BattleGold })
				if !ok || end.Result != "win" || after.fight || after.med != s.med || after.bottle != s.bottle || after.mp != s.mp || after.gold != s.gold+award {
					t.Fatalf("battle %d: end=%+v ledger %+v → %+v award %d", battle, end, s, after, award)
				}
				prev = after // the battle owns its own HP and gold
				w.BattleDone(id, end.Seq)
				t.Logf("QA policy-battle=%d step=%d HP=%d→%d/%d MP=%d medicine=%d bottle=%d gold=%d used=%v",
					battle, step, s.hp, after.hp, after.maxHP, after.mp, after.med, after.bottle, after.gold, used)
			}

			cfg := proto.AssistConfig{StwField: true, HealHP: 65, StwMP: 30, KeepMP: 25}
			w.Do(func() {
				e := w.players[id]
				for i := range 3 { // neither item stacks
					e.inv[bag+i], e.inv[bag+3+i] = w.newItem(g.Items[medicineID]), w.newItem(g.Items[bottleID])
				}
				if tc.spirit {
					// HP medicine is banned at 0%, as in the two-battle test.
					e.inv[data.EquipSlot(g.Items[necklaceID].Type)] = w.newItem(g.Items[necklaceID])
					cfg.Spirits, cfg.LimitMedicineHP, cfg.MedicineHP = true, true, 0
					cfg.LimitedMPKey = fieldMedicineKey(e.inv[bag+3], g.Items[bottleID], false)
				} else {
					cfg.FieldHPKey = fieldMedicineKey(e.inv[bag], g.Items[medicineID], true)
				}
				prev = sample()
			})
			// configure sends one setting and requires exactly one receipt for
			// that ID with the wanted outcome.
			// After the relog the applied selections must equal the first ones.
			var policy fieldRecovery
			relogged := false
			configure := func(policyID string, applied bool) {
				t.Helper()
				cl.take()
				cfg.RecoveryPolicyID = policyID
				w.ConfigureAssistFrom(id, conn, cfg)
				receipts := 0
				for _, m := range cl.take() {
					if a, ok := m.(*proto.AssistConfigApplied); ok {
						receipts++
						if a.RecoveryPolicyID != policyID || a.Applied != applied || !applied && a.Reason != string(assistReasonRecoveryPolicy) {
							t.Fatalf("receipt for %s: %+v, want applied=%t", policyID, a, applied)
						}
					}
				}
				current, effective := "", fieldRecovery{}
				w.Do(func() {
					a := &w.players[id].assist
					current, effective = a.recoveryPolicy.applied, a.fieldRecovery
				})
				if relogged && effective != policy {
					t.Fatalf("setting %s: effective policy %+v, want %+v", policyID, effective, policy)
				}
				if receipts != 1 || (current == policyID) != applied {
					t.Fatalf("setting %s: %d receipts, applied generation %q, want applied=%t", policyID, receipts, current, applied)
				}
				t.Logf("QA policy-config id=%s applied=%t", policyID, applied)
			}
			start := func(policyID string) proto.AssistTaskControl {
				return proto.AssistTaskControl{ID: trainingCampaignID, Action: "start", RecoveryPolicyID: policyID,
					EarlyFieldRecovery: true, EarlyFieldRecoveryID: catalogTrainingEarlyID(t, w, id, cl, trainingCampaignID)}
			}

			// Before the relog the new generation really runs with consent.
			configure(oldEpoch+"1", true)
			place()
			packet := start(oldEpoch + "1")
			w.AssistTaskControlFrom(id, conn, packet)
			supplied(1)
			w.AssistTaskControlFrom(id, conn, proto.AssistTaskControl{Action: "pause"})
			place()
			spent := len(used)
			sealed = prev
			if sealed.state != "paused" || !sealed.early {
				t.Fatalf("before relog: %+v", sealed)
			}
			const routeStep = 3 // no campaign start or tick at a stop produces this
			native := 0
			w.Do(func() {
				e := w.players[id]
				policy, native = e.assist.fieldRecovery, e.assistTask.training.step
				e.assistTask.training.step = routeStep
			})
			if native != -1 {
				t.Fatalf("a campaign at its stop has native cursor %d, want -1", native)
			}

			// kept compares everything a player owns, and the place, with the
			// ledger sealed before the relog.
			kept := func(when string) {
				t.Helper()
				s := look(when)
				if s.med != sealed.med || s.bottle != sealed.bottle || s.gold != sealed.gold || s.hp != sealed.hp || s.mp != sealed.mp ||
					s.floor != sealed.floor || s.x != sealed.x || s.y != sealed.y || s.fight || len(used) != spent {
					t.Fatalf("%s: %+v, sealed %+v, used %v", when, s, sealed, used[spent:])
				}
				t.Logf("QA policy-kept %s medicine=%d bottle=%d gold=%d HP=%d MP=%d at=%d:%d,%d state=%q", when,
					s.med, s.bottle, s.gold, s.hp, s.mp, s.floor, s.x, s.y, s.state)
			}
			stored := func() string {
				t.Helper()
				if !w.Flush(5 * time.Second) {
					t.Fatal("pending saves did not finish")
				}
				raw, err := db.GetKV(t.Context(), assistCheckpointKey(id))
				if err != nil {
					t.Fatal(err)
				}
				return raw
			}

			old, oldConn := cl, conn
			<-w.Leave(id, oldConn)
			if !w.Flush(5 * time.Second) {
				t.Fatal("the logout save did not finish")
			}
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			cl, relogged = &fakeClient{}, true
			resumedAt, answers := -2, 0
			var resumedText string
			conn = &qaResumeProbe{cl, func(s *proto.AssistTaskStatus) {
				if e := w.players[id]; s.State == "running" && s.Detail != "" && s.Detail == resumedText && e.assistTask != nil && e.assistTask.training != nil {
					resumedAt, answers = e.assistTask.training.step, answers+1
				}
			}}
			w.Enter(saved, conn)
			prev = sealed // a loss in the relog itself must reach the ledger
			prev.state, prev.early = "", false
			var offer *scriptCheckpoint
			for deadline := time.Now().Add(5 * time.Second); offer == nil && time.Now().Before(deadline); {
				w.Flush(time.Second)
				w.Do(func() { offer = w.players[id].assistOffer })
			}
			raw := stored()
			if offer == nil || offer.Assist == nil || raw == "" || offer.Program != trainingCampaignID || offer.Assist.Command.ID != trainingCampaignID ||
				offer.Assist.TrainingStep != routeStep || offer.Assist.Command.RecoveryPolicyID != "" || offer.Assist.Command.EarlyFieldRecovery || offer.Assist.Command.EarlyFieldRecoveryID != "" {
				t.Fatalf("offered checkpoint %+v, stored %q, want step %d without generation or consent", offer, raw, routeStep)
			}
			// Freeze the values, not the pointer, and parse the stored text
			// apart from the offer that the world keeps in memory.
			text := func(cp *scriptCheckpoint) string {
				b, err := json.Marshal(cp)
				if err != nil {
					t.Error(err)
				}
				return string(b)
			}
			var disk, frozen scriptCheckpoint
			var frozenAssist assistTaskResume
			if err := json.Unmarshal([]byte(raw), &disk); err != nil {
				t.Fatal(err)
			}
			frozenText := text(&disk)
			w.Do(func() { frozen, frozenAssist = *offer, *offer.Assist })
			unchanged := func() bool { // on the world loop
				return text(offer) == frozenText && *offer == frozen && reflect.DeepEqual(*offer.Assist, frozenAssist)
			}
			same := false
			w.Do(func() { same = unchanged() })
			if !same || disk.Assist == nil || disk.Assist.TrainingStep != routeStep || disk.Step != routeStep+1 {
				t.Fatalf("offered checkpoint %s, stored %s, want cursor %d", text(offer), raw, routeStep)
			}
			w.Do(func() { resumedText = fmt.Sprintf("从断点第 %d 步继续", disk.Step) })
			t.Logf("QA policy-cursor native=%d saved=%d shown=%d", native, disk.Assist.TrainingStep, disk.Step)
			w.Do(func() {
				if at := w.elderPos(w.players[id]).Floor; at != fishingElderHouse {
					t.Errorf("record point after the relog is floor %d, want %d", at, fishingElderHouse)
				}
			})
			kept("after-login")

			// intact proves that nothing answered, replaced or ran the offer.
			intact := func(when string) {
				t.Helper()
				same := false
				w.Do(func() {
					e := w.players[id]
					same = e.assistOffer == offer && e.assistTask == nil && unchanged()
				})
				if !same || stored() != raw {
					t.Fatalf("%s: the checkpoint changed or a task started", when)
				}
				kept(when)
			}
			refused := func(when string, cmd proto.AssistTaskControl, state string, reason assistTaskReason) {
				t.Helper()
				cl.take()
				w.AssistTaskControlFrom(id, conn, cmd)
				replies := 0
				for _, m := range cl.take() {
					if s, ok := m.(*proto.AssistTaskStatus); ok {
						replies++
						if s.State != state || s.PauseKind != string(reason) || s.ID != trainingCampaignID {
							t.Fatalf("%s: %+v, want %s/%s", when, s, state, reason)
						}
					}
				}
				if replies != 1 {
					t.Fatalf("%s: %d replies, want one refusal", when, replies)
				}
				t.Logf("QA policy-refused %s state=%s reason=%s", when, state, reason)
				intact(when)
			}
			resume := func(policyID string) proto.AssistTaskControl {
				return proto.AssistTaskControl{Action: "resume_checkpoint", RecoveryPolicyID: policyID}
			}
			idle := func(when string) {
				t.Helper()
				free(when, 20)
				intact(when)
			}

			// The new connection has applied nothing yet.
			refused("old-id-before-config", resume(oldEpoch+"1"), "checkpoint", assistReasonRecoveryPolicy)
			refused("no-id-before-config", resume(""), "checkpoint", assistReasonRecoveryPolicy)
			refused("old-start-before-config", packet, "stopped", assistReasonRecoveryPolicy)
			idle("idle-before-config")

			configure(newEpoch+"1", true)
			refused("old-id-after-config", resume(oldEpoch+"1"), "checkpoint", assistReasonRecoveryPolicy)
			refused("old-start-after-config", packet, "stopped", assistReasonRecoveryPolicy)
			// A current generation must not cover for the old consent.
			replay := packet
			replay.RecoveryPolicyID = newEpoch + "1"
			refused("new-id-old-consent", replay, "stopped", assistReasonConfirmation)

			// The closed connection can neither configure nor resume.
			late := cfg
			late.RecoveryPolicyID, late.HealHP = oldEpoch+"2", 95
			cl.take()
			old.take()
			w.ConfigureAssistFrom(id, oldConn, late)
			w.AssistRecoveryConfigDropped(id, oldConn)
			w.AssistTaskControlFrom(id, oldConn, resume(newEpoch+"1"))
			intact("old-connection")
			w.Do(func() {
				e := w.players[id]
				if !e.assist.recoveryPolicy.permits(newEpoch+"1") || e.assist.fieldRecovery != policy {
					t.Error("the closed connection changed the applied setting")
				}
			})
			if _, answered := find[*proto.AssistTaskStatus](cl.take()); answered || len(old.take()) != 0 || t.Failed() {
				t.Fatal("the closed connection was answered")
			}

			// Edit 2 never arrived. Only a new, acknowledged edit recovers.
			refused("lost-edit", resume(newEpoch+"2"), "checkpoint", assistReasonRecoveryPolicy)
			refused("previous-id-after-lost-edit", resume(newEpoch+"1"), "checkpoint", assistReasonRecoveryPolicy)
			configure(newEpoch+"1", false)
			idle("idle-after-lost-edit")
			configure(newEpoch+"3", true)
			idle("idle-after-reapply") // applying a setting never continues by itself

			// Continue the same checkpoint. An old consent on this packet must
			// not count. The reply is read first, because the world's own timer
			// may already pause the task before the next sample.
			cmd := resume(newEpoch + "3")
			cmd.EarlyFieldRecovery, cmd.EarlyFieldRecoveryID = true, packet.EarlyFieldRecoveryID
			cl.take()
			w.AssistTaskControlFrom(id, conn, cmd)
			continued := false
			for _, m := range cl.take() {
				if s, ok := m.(*proto.AssistTaskStatus); ok && s.State == "running" && s.ID == trainingCampaignID &&
					s.Detail == resumedText {
					continued = true
				}
			}
			var task *playerAssistTask
			// The probe read the cursor with that answer, before the executor
			// could advance it or look for a nearer step.
			if answers != 1 || resumedAt != frozenAssist.TrainingStep {
				t.Fatalf("continued %d times at cursor %d, want once at the saved %d", answers, resumedAt, frozenAssist.TrainingStep)
			}
			w.Do(func() {
				e := w.players[id]
				task = e.assistTask
				if !continued || task == nil || task.resumed != offer || !unchanged() || task.start.ID != trainingCampaignID || task.training == nil ||
					!task.training.destination.campaign || task.training.earlyFieldRecovery || task.start.RecoveryPolicyID != "" || e.assistOffer != nil {
					t.Errorf("the applied setting did not continue the original checkpoint: continued=%t task=%+v", continued, task)
				}
				if e.assist.fieldRecovery != policy {
					t.Errorf("effective policy %+v, want %+v", e.assist.fieldRecovery, policy)
				}
			})
			if t.Failed() {
				return
			}
			if left := stored(); left != "" {
				t.Fatalf("the answered checkpoint is still stored: %s", left)
			}
			kept("after-resume-checkpoint")
			free("resumed-without-consent", 120)
			kept("resumed-after-120-steps")
			w.Do(func() {
				if now := w.players[id].assistTask; now != task || task.training.step != frozenAssist.TrainingStep {
					t.Errorf("after 120 steps: same task=%t cursor=%d, want %d", now == task, task.training.step, frozenAssist.TrainingStep)
				}
			})
			if prev.state != "paused" || prev.early || !strings.Contains(prev.detail, "原地暂停") || t.Failed() {
				t.Fatalf("continuing must not renew consent: %+v", prev)
			}

			// Same bag, HP and MP: a fresh consent does use the supplies.
			w.AssistTaskControlFrom(id, conn, proto.AssistTaskControl{Action: "stop"})
			kept("after-stop")
			w.AssistTaskControlFrom(id, conn, start(newEpoch+"3"))
			supplied(2)

			if n := w.Panics(); n != 0 {
				t.Fatalf("the world loop swallowed %d panics", n)
			}
			if !t.Failed() {
				t.Logf("QA policy-complete case=%q battles=2 steps=%d used=%v", tc.name, step, used)
			}
		})
	}
}
