package world

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// qaTrainingLedger is one sample taken on the world loop.
type qaTrainingLedger struct {
	hp, mp, maxHP, maxMP, med, bottle, gold, exp, level, floor, x, y int
	state, detail                                                    string
	early, fight                                                     bool
}

// qaTrainingChange describes what two neighbouring samples prove. It returns ""
// when nothing tracked moved, and never invents a value between the samples.
func qaTrainingChange(a, b qaTrainingLedger) string {
	if a.hp == b.hp && a.mp == b.mp && a.med == b.med && a.bottle == b.bottle && a.gold == b.gold &&
		a.state == b.state && a.early == b.early && a.fight == b.fight {
		return ""
	}
	var did []string
	units := 0
	if n := a.med - b.med; n > 0 {
		did, units = append(did, fmt.Sprintf("medicine×%d", n)), units+n
	}
	if n := a.bottle - b.bottle; n > 0 {
		did, units = append(did, fmt.Sprintf("bottle×%d", n)), units+n
	}
	// A bottle restores no HP, so HP gained beside it is a second action even
	// when the bottle hides the MP cost.
	if b.mp < a.mp || b.hp > a.hp && b.med >= a.med && b.bottle < a.bottle {
		did, units = append(did, "cast"), units+1
		if units == 1 && a.mp-b.mp != 12 { // not one 滋润 Lv2: the count is unknown
			units++
		}
	}
	action := strings.Join(did, "+")
	switch {
	case units > 1:
		action += "(同采样不可分,中间值未知)"
	case units == 0 && (a.hp != b.hp || a.mp != b.mp || a.med != b.med || a.bottle != b.bottle || a.gold != b.gold):
		action = "none(数值变化未归因)"
	case units == 0:
		action = "none"
	}
	return fmt.Sprintf("action=%s medicine=%d→%d bottle=%d→%d HP=%d→%d/%d MP=%d→%d/%d gold=%d→%d state=%q→%q early=%t→%t fight=%t→%t at=%d:%d,%d",
		action, a.med, b.med, a.bottle, b.bottle, a.hp, b.hp, b.maxHP, a.mp, b.mp, b.maxMP, a.gold, b.gold,
		a.state, b.state, a.early, b.early, a.fight, b.fight, b.floor, b.x, b.y)
}

// QA #2709/#2719. Real catalog, real start boundary, real items from the
// shipped table, real encounters and real BattleCommand settlement. Only HP/MP
// before a supply is placed by the fixture. Every executor tick is recorded, so
// a second dose, cast, fee or fight cannot hide behind the final numbers.
func TestQATrainingEarlyRecoveryTwoBattles(t *testing.T) {
	const medicineID, bottleID, necklaceID = 1500, 1510, 2518 // 体 100, 气20, 滋润 Lv2 (130 HP, 12 MP)
	const bag, cash = data.EquipSlots, 6000
	stop := trainingTransportStops[3]
	for _, tc := range []struct {
		name   string
		spirit bool // bottle then spirit; otherwise one HP medicine
		early  bool
		want   []string
	}{
		{"medicine approved", false, true, []string{"medicine"}},
		{"bottle and spirit approved", true, true, []string{"bottle", "cast"}},
		{"medicine declined", false, false, nil},
		{"bottle and spirit declined", true, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := trainingCampaignTestWorld(t)
			for _, id := range []int{medicineID, bottleID, necklaceID} {
				if g.Items[id] == nil {
					t.Fatalf("missing shipped item %d", id)
				}
			}
			c := newChar(t, db, "qa-joint", stop.floor, stop.x, stop.y)
			// Record at the fishing elder through Elder, which a logout saves.
			// Hometown is only written when a character is created.
			c.Elder, c.Level, c.Charm, c.Gold = 1, 20, 100, cash
			c.Vital, c.Str, c.Tgh, c.Dex = 80, 200, 200, 200
			id, cl := int(c.ID), &fakeClient{}
			w.Enter(c, cl)
			t.Cleanup(func() { <-w.Leave(id, cl) })

			now := time.Now()
			w.Do(func() { w.Rules.EncounterRate, w.now = 1, func() time.Time { return now } })
			t.Cleanup(func() { w.Do(func() { w.now = time.Now }) })

			// sample must run on the world loop; look wraps it for the test side.
			sample := func() (s qaTrainingLedger) {
				e := w.players[id]
				s.maxHP, s.maxMP = w.maxHPMP(e)
				s.hp, s.mp = e.char.HP, e.char.MP
				if s.hp < 0 {
					s.hp = s.maxHP
				}
				s.med, s.bottle = w.countItem(e, medicineID), w.countItem(e, bottleID)
				s.gold, s.exp, s.level = e.char.Gold, e.char.Exp, e.char.Level
				s.floor, s.x, s.y, s.fight = e.floor, e.x, e.y, e.fight != nil
				if k := e.assistTask; k != nil {
					s.state, s.detail = k.state, k.detail
					s.early = k.training != nil && k.training.earlyFieldRecovery
				}
				return
			}
			look := func() (s qaTrainingLedger) {
				w.Do(func() { s = sample() })
				return
			}
			// shown is only the log cursor. Assertions keep using prev and used, so
			// a boundary row can expose an unseen change but never absorb it.
			var shown qaTrainingLedger
			step := 0 // virtual seconds advanced by tick
			row := func(from string, s qaTrainingLedger) {
				if change := qaTrainingChange(shown, s); change != "" {
					t.Logf("QA row step=%d from=%s %s", step, from, change)
				}
				shown = s
			}
			// bound always prints, changed or not, and is never a supply by itself.
			bound := func(name string) {
				s := look()
				row("before-boundary-sample", s)
				t.Logf("QA boundary step=%d %s medicine=%d bottle=%d HP=%d/%d MP=%d/%d gold=%d state=%q early=%t fight=%t at=%d:%d,%d detail=%s",
					step, name, s.med, s.bottle, s.hp, s.maxHP, s.mp, s.maxMP, s.gold, s.state, s.early, s.fight, s.floor, s.x, s.y, s.detail)
			}
			var used []string // supplies in order, one entry per unit or cast
			// The world loop swallows panics and this world discards its log, so
			// a case only counts when it reaches this marker with no panic.
			complete := func(battles int) {
				if n := w.Panics(); n != 0 {
					t.Fatalf("the world loop swallowed %d panics", n)
				}
				if !t.Failed() {
					t.Logf("QA complete case=%q battles=%d steps=%d used=%v", tc.name, battles, step, used)
				}
			}
			// kept compares everything a player owns here with a sealed ledger.
			// Log rows alone cannot fail a loss, and prev is reset by a relog.
			kept := func(when string, want, got qaTrainingLedger) {
				if got.med != want.med || got.bottle != want.bottle || got.gold != want.gold || got.hp != want.hp || got.mp != want.mp {
					t.Fatalf("%s: medicine %d→%d bottle %d→%d gold %d→%d HP %d→%d MP %d→%d", when,
						want.med, got.med, want.bottle, got.bottle, want.gold, got.gold, want.hp, got.hp, want.mp, got.mp)
				}
				if tc.spirit && got.med != 3 {
					t.Fatalf("%s: %d banned HP medicines left, want 3", when, got.med)
				}
				t.Logf("QA kept %s medicine=%d bottle=%d gold=%d HP=%d MP=%d", when, got.med, got.bottle, got.gold, got.hp, got.mp)
			}
			// prev survives between ticks: the world loop keeps its own timer, so
			// an action it takes between two steps must still be counted.
			var prev qaTrainingLedger
			count := func(from string, after qaTrainingLedger) {
				before := prev
				for range before.med - after.med {
					used = append(used, "medicine")
				}
				for range before.bottle - after.bottle {
					used = append(used, "bottle")
				}
				if after.mp < before.mp {
					used = append(used, "cast")
					if tc.spirit && before.mp-after.mp != 12 {
						t.Errorf("cast cost %d, want 12", before.mp-after.mp)
					}
				}
				if after.gold != before.gold {
					t.Errorf("gold %d→%d outside a battle", before.gold, after.gold)
				}
				row(from, after)
				prev = after
			}
			// Three samples per step split what the world's own 300 ms timer did
			// since the last step from the two executors driven here. They run in
			// one Do, so nothing else can act between them.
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
			// place sets vitals between battles; everything else is native.
			place := func(hp, mp int) {
				bound("before-fixture-place")
				w.Do(func() {
					e := w.players[id]
					maxHP, maxMP := w.maxHPMP(e)
					e.char.HP, e.char.MP = (hp*maxHP+99)/100, (mp*maxMP+99)/100
					shown = sample() // fixture write, not a supply
				})
				prev = look()
				bound(fmt.Sprintf("after-fixture-place(HP%d%%,MP%d%%)", hp, mp))
			}
			untilFight := func() bool {
				for range 600 {
					s := tick()
					if s.fight {
						return true
					}
					if s.state != "running" {
						return false
					}
				}
				t.Error("no encounter within 600 virtual seconds")
				return false
			}
			settle := func(n int) bool {
				before := look()
				bound(fmt.Sprintf("battle-%d-start", n))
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
				var ends []*proto.BattleEnd
				for _, m := range cl.take() {
					if end, ok := m.(*proto.BattleEnd); ok {
						ends = append(ends, end)
					}
				}
				after := look()
				if len(ends) != 1 || ends[0].Result != "win" || ends[0].Exp <= 0 || after.fight {
					t.Errorf("battle %d: want one winning settlement, got %d, fighting=%t", n, len(ends), after.fight)
					return false
				}
				shown = after // the QA battle= row owns the changes made in battle
				w.BattleDone(id, ends[0].Seq)
				prev = after
				var award int
				w.Do(func() { award = w.Rules.BattleGold })
				if after.gold-before.gold != award || after.med != before.med || after.bottle != before.bottle || after.mp != before.mp {
					t.Errorf("battle %d ledger: gold %d→%d (award %d), medicine %d→%d, bottle %d→%d, MP %d→%d", n,
						before.gold, after.gold, award, before.med, after.med, before.bottle, after.bottle, before.mp, after.mp)
				}
				t.Logf("QA battle=%d exp=+%d level=%d HP=%d→%d/%d MP=%d→%d/%d medicine=%d bottle=%d gold=%d used=%v",
					n, ends[0].Exp, after.level, before.hp, after.hp, after.maxHP, before.mp, after.mp, after.maxMP, after.med, after.bottle, after.gold, used)
				bound(fmt.Sprintf("battle-%d-settled", n))
				return true
			}

			cfg := proto.AssistConfig{StwField: true, HealHP: 65, StwMP: 30, KeepMP: 25}
			w.Do(func() {
				e := w.players[id]
				for i := range 3 { // neither item stacks
					e.inv[bag+i], e.inv[bag+3+i] = w.newItem(g.Items[medicineID]), w.newItem(g.Items[bottleID])
				}
				if tc.spirit {
					e.inv[data.EquipSlot(g.Items[necklaceID].Type)] = w.newItem(g.Items[necklaceID])
					// The panel sends this for 仅重伤时用补血药 at 0%, which bans HP
					// medicine, plus one exact bottle. An empty HP choice alone would
					// mean automatic. The three HP medicines stay as sentinels.
					cfg.Spirits, cfg.LimitMedicineHP, cfg.MedicineHP = true, true, 0
					cfg.LimitedMPKey = fieldMedicineKey(e.inv[bag+3], g.Items[bottleID], false)
				} else {
					cfg.FieldHPKey = fieldMedicineKey(e.inv[bag], g.Items[medicineID], true)
				}
			})
			// effective checks the policy the server applied, not the packet. It
			// also proves the banned medicine is one the picker would choose.
			effective := func(when string) {
				var a fieldRecovery
				hpItem, mpItem := 0, 0
				w.Do(func() {
					e := w.players[id]
					a = e.assist.fieldRecovery
					if slot := w.pickRecoverySlot(e, true, false, 1, recoverySelection{a.hpKey, a.stwField}, false); slot >= 0 {
						hpItem = e.inv[slot].ID
					}
					if slot := w.pickRecoverySlot(e, false, false, 1, recoverySelection{a.mpKey, a.stwField}, a.limitMedicineHP); slot >= 0 {
						mpItem = e.inv[slot].ID
					}
				})
				t.Logf("QA effective %s stw=%t medicine=%t limit=%t medicineHP=%d petMedicineHP=%d hpKey=%q mpKey=%q spirits=%t healHP=%d stwMP=%d keepMP=%d pickableHP=%d pickableMP=%d",
					when, a.stwField, a.medicine, a.limitMedicineHP, a.medicineHP, a.petMedicineHP, a.hpKey, a.mpKey, a.spirits, a.healHP, a.stwMP, a.mp, hpItem, mpItem)
				if !a.stwField || !a.medicine || a.spirits != tc.spirit || a.limitMedicineHP != tc.spirit || a.medicineHP != 0 || a.petMedicineHP != 0 ||
					a.hpKey != cfg.FieldHPKey || a.mpKey != cfg.LimitedMPKey || (a.hpKey == "") != tc.spirit || (a.mpKey == "") == tc.spirit ||
					hpItem != medicineID || tc.spirit && mpItem != bottleID {
					t.Fatalf("%s: effective policy %+v, pickable HP item %d, MP item %d", when, a, hpItem, mpItem)
				}
			}
			w.ConfigureAssist(id, cfg)
			effective("start")
			shown = look()
			place(100, 100)
			cmd := proto.AssistTaskControl{ID: trainingCampaignID, Action: "start"}
			if tc.early {
				cmd.EarlyFieldRecovery, cmd.EarlyFieldRecoveryID = true, catalogTrainingEarlyID(t, w, id, cl, trainingCampaignID)
			}
			w.AssistTaskControl(id, cmd)
			if s := look(); s.state != "running" || s.early != tc.early {
				t.Fatalf("start: state=%s early=%t detail=%s", s.state, s.early, s.detail)
			}
			bound("command-start")

			// Battle 1 starts healthy: no supply may be used.
			if !untilFight() || !settle(1) || len(used) != 0 {
				t.Fatalf("battle 1 failed or consumed %v", used)
			}
			// Between battles: inside the 65–85 dead zone, MP below reserve+cost.
			// The second click of a double click lands on 暂停. Neither the
			// repeated pause nor a replayed start may consume, fight or restart.
			for range 2 {
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "pause"})
				bound("command-pause")
			}
			place(80, 31)
			low := prev
			w.AssistTaskControl(id, cmd)
			bound("command-start-replayed")
			for range 60 {
				tick()
			}
			if s := look(); s.state != "paused" || s.fight || len(used) != 0 || s.hp != low.hp || s.mp != low.mp || s.early != tc.early {
				t.Fatalf("double pause: %+v used=%v", s, used)
			}
			bound("paused-60-steps")
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
			count("command-resume", look()) // an action before the first step is still one entry
			bound("command-resume")

			fought := untilFight()
			if strings.Join(used, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("supplies between battles: %v, want %v", used, tc.want)
			}
			if !tc.early {
				for range 120 {
					tick()
				}
				bound("declined-after-120-steps")
				s := look()
				t.Logf("QA declined step=%d before→after medicine=%d→%d bottle=%d→%d HP=%d→%d MP=%d→%d gold=%d→%d at=%d:%d,%d→%d:%d,%d used=%v", step,
					low.med, s.med, low.bottle, s.bottle, low.hp, s.hp, low.mp, s.mp, low.gold, s.gold, low.floor, low.x, low.y, s.floor, s.x, s.y, used)
				if fought || s.state != "paused" || !strings.Contains(s.detail, "原地暂停") || len(used) != 0 || s.hp != low.hp || s.mp != low.mp ||
					s.gold != low.gold || s.floor != low.floor || s.x != low.x || s.y != low.y {
					t.Fatalf("declined consent must hold in place for free: %+v used=%v", s, used)
				}
				t.Logf("QA declined detail=%s", s.detail)
				complete(1)
				return
			}
			if s := look(); !fought || s.hp*100 < 85*s.maxHP {
				t.Fatalf("battle 2 did not start above the safety line: %+v", s)
			}
			if !settle(2) {
				return
			}
			// A healthy third round proves the consent does not keep consuming.
			place(100, 100)
			spent := len(used)
			if !untilFight() || !settle(3) || len(used) != spent {
				t.Fatalf("battle 3 failed or consumed again: %v", used)
			}

			// Relog in the dead zone with the old packet and the checkpoint.
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "pause"})
			place(80, 31)
			sealed := prev // the ledger every later step must still match
			bound("before-relog")
			kept("before-relog", sealed, look())
			<-w.Leave(id, cl)
			if !w.Flush(5 * time.Second) {
				t.Fatal("the logout save did not finish")
			}
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			cl = &fakeClient{}
			w.Enter(saved, cl)
			kept("after-login", sealed, look()) // before any setting or offer
			w.Do(func() {
				if at := w.elderPos(w.players[id]).Floor; at != fishingElderHouse {
					t.Errorf("record point after the relog is floor %d, want %d", at, fishingElderHouse)
				}
			})
			w.ConfigureAssist(id, cfg)
			kept("after-configure", sealed, look())
			effective("relog")
			offered := false
			for deadline := time.Now().Add(5 * time.Second); !offered && time.Now().Before(deadline); {
				w.Flush(time.Second)
				w.Do(func() { offered = w.players[id].assistOffer != nil })
			}
			if !offered {
				t.Fatal("no training checkpoint was offered after login")
			}
			prev = look()
			before := prev
			bound("after-relog")
			kept("after-offer", sealed, before)
			w.AssistTaskControl(id, cmd)
			bound("command-start-old-packet")
			if s := look(); s.state != "" {
				t.Fatalf("the consumed packet reopened training after login: %+v", s)
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
			if s := look(); s.state != "running" || s.early {
				t.Fatalf("checkpoint: state=%s early=%t", s.state, s.early)
			}
			bound("command-resume-checkpoint")
			kept("after-resume-checkpoint", sealed, look())
			for range 120 {
				tick()
			}
			bound("checkpoint-after-120-steps")
			if s := look(); s.state != "paused" || !strings.Contains(s.detail, "原地暂停") || s.fight || len(used) != spent || s.hp != before.hp || s.mp != before.mp || s.gold != before.gold {
				t.Fatalf("the checkpoint must hold in place without consent: %+v used=%v", s, used)
			}
			kept("checkpoint-after-120-steps", sealed, look())
			complete(3)
		})
	}
}
