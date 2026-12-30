package world

import (
	"maps"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
)

// Seed only a past same-context report. Use actual route dispatch, native item
// or magic execution, stationary encounter and World XP settlement this time.
func TestResidentDailySTWOriginalTrainingStep(t *testing.T) {
	for _, arm := range []string{"no_consent", "dose", "spirit", "expired", "unaffordable", "verified_not_consent", "move_invalidates"} {
		t.Run(arm, func(t *testing.T) {
			g := *testWorldGame(t)
			g.Items = maps.Clone(g.Items)
			bd := *g.Battle
			bd.Magics = maps.Clone(bd.Magics)
			g.Battle = &bd
			const medicine, gear, heal = 1500, 62001, 62002
			g.Items[medicine] = &data.ItemDef{ID: medicine, Name: "耐久力回复药", Memo: "耐久力恢复", Type: data.ItemOther, Target: 1, CanPetMail: true, MagicID: -1, UseFunc: "ITEM_useRecovery", Argument: "体 100"}
			g.Items[gear] = &data.ItemDef{ID: gear, Type: data.ItemArmour, MagicID: heal, MagicMP: 8}
			bd.Magics[heal] = &data.Magic{Idx: heal, Name: "耐久恢复", Func: "MAGIC_Recovery", Option: "100"}
			w, _, _ := setupWithGame(t, &g)
			w.Do(func() {
				w.EnableResidentGoalSegments()
				w.Rules.EncounterRate, w.Rules.ExpRate, w.Rules.BattleGold = 1, 1, 0
				d, ok := w.playerTrainingDestination(fordeSouthTrainingRoute)
				if !ok {
					t.Fatal("missing Forde south route")
				}
				p, e := goalSegmentResident(t, w, d.floor, d.anchor.x, d.anchor.y)
				e.char.Level, e.char.Gold, e.char.Exp = 42, 0, 0
				// A local, already landed goal must not ticket, travel or buy a dose.
				if arm == "spirit" {
					e.inv[0] = &Item{ID: gear, Pile: 1}
				} else {
					e.inv[data.EquipSlots] = &Item{ID: medicine, Pile: 2}
				}
				hpMax, mpMax := w.maxHPMP(e)
				e.char.HP, e.char.MP = hpMax*68/100, mpMax
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				if !w.travelResidentNativeRoute(e, d) || e.assistTask == nil {
					t.Fatal("native local dispatch never bound the training task")
				}
				task := e.assistTask
				tr, run := task.training, p.resident.sharedAssist
				area := g.Battle.AreaAt(e.floor, e.x, e.y)
				if area == nil || !tr.dailySTWEligible || !w.residentTrainingSpotAllowed(e, area) {
					t.Fatalf("training not eligible: area=%v", area)
				}
				w.stepPlayerAssistTraining(e, task)
				if tr.next.IsZero() || tr.dailySTW != nil {
					t.Fatal("original stationary clock not armed")
				}
				sample := w.newSTWSample(e, task.residentFieldRecovery, stwOwner)
				if sample == nil {
					t.Fatal("compatible recovery sample not available")
				}
				sample.key.route, sample.key.at = d.script, assistRoutePoint{e.floor, e.x, e.y}
				due := tr.next
				now = due
				if arm != "no_consent" {
					base := stwResult{pauses: 1, battles: 1, xp: 1, items: 1, mp: 8, elapsed: 2 * time.Minute}
					until := now.Add(time.Hour)
					if arm == "expired" {
						until = now
					}
					if arm == "unaffordable" {
						base.items = 0
					}
					w.aiActors.stwReports = append(w.aiActors.stwReports, stwReport{key: sample.key, author: p.key, baseline: base, until: until, verified: arm == "verified_not_consent"})
				}
				pc, hp, mp := tr.step, e.char.HP, e.char.MP
				w.stepPlayerAssistTraining(e, task)
				s := tr.dailySTW
				if arm == "no_consent" || arm == "expired" || arm == "unaffordable" || arm == "verified_not_consent" {
					if e.inv[data.EquipSlots].count() != 2 || e.char.MP != mp || e.char.HP != hp || s != nil && s.earlyHeal {
						t.Fatalf("no authorized choice may not debit or heal: %+v", s)
					}
					return
				}
				if s == nil || !s.earlyHeal || e.fight != nil || e.char.Gold != 0 || tr.step != pc {
					t.Fatalf("did not take exactly the early field action: %+v", s)
				}
				if arm == "spirit" {
					if e.char.MP != mp-8 || s.result.mp != 8 || s.result.items != 0 {
						t.Fatalf("wrong real spirit debit: MP %d/%d, %+v", e.char.MP, mp, s.result)
					}
				} else if e.inv[data.EquipSlots].count() != 1 || s.result.items != 1 || s.result.mp != 0 {
					t.Fatalf("wrong actual dose: %+v", s.result)
				}
				if arm == "move_invalidates" {
					e.x++
					w.checkSTWTrial(e)
					if tr.dailySTW != nil || !tr.dailySTWUsed || e.assistTask != task || tr.step != pc || e.inv[data.EquipSlots].count() != 1 {
						t.Fatal("movement reused or erased the original selection")
					}
					return
				}
				now = now.Add(time.Second)
				w.stepPlayerAssistTraining(e, task)
				ft := e.fight
				if ft == nil || ft.room.practiceArea != area {
					t.Fatal("the same stationary practice did not enter wild battle")
				}
				// Freeze a winning result, not the award: the World computes and grants XP.
				ft.b.ShareExp = false
				for _, f := range ft.b.F {
					if f != nil && f.Enemy() {
						f.HP = 0
						f.KilledBy = ft.slot
					}
				}
				beforeXP := e.char.Exp
				w.endBattle(ft.room, 0)
				if s.result.xp <= 0 || s.result.battles != 1 || e.char.Exp <= beforeXP {
					t.Fatalf("no settled owner XP: %+v -> %d", s.result, e.char.Exp)
				}
				e.closeBattleScreen()
				now = now.Add(time.Second)
				w.stepPlayerAssistTraining(e, task)
				if tr.dailySTW != nil || !tr.dailySTWUsed || p.resident.sharedAssist != run || e.assistTask != task || tr.step != pc || e.char.Gold != 0 {
					t.Fatal("original task/step not handed back")
				}
				if (arm == "dose" && e.inv[data.EquipSlots].count() != 1) || (arm == "spirit" && e.char.MP != mp-8) {
					t.Fatal("ordinary handback may not repeat the early debit")
				}
				if len(w.aiActors.stwReports) != 1 || !w.aiActors.stwReports[0].verified {
					t.Fatal("a measured same-context comparison was not verified")
				}
				if !strings.Contains(p.history[len(p.history)-1].Text, "本人复验通过") || p.history[len(p.history)-1].Kind != "STW 日常原步交回" {
					t.Fatal("missing explicit handback history")
				}
			})
		})
	}
}
