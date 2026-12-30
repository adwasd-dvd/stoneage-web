package world

import (
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Travel can return true from ordinary training instead of shared dispatch.
func dispatchDailySTWTraining(t *testing.T, w *World, p *aiActorProfile, e *entity, d residentTrainingDestination) *playerAssistTask {
	t.Helper()
	if w.aiActors == nil || !w.aiActors.goalSegments {
		t.Error("goal segment flag did not take effect after roster load")
		return nil
	}
	dispatched := w.travelResidentNativeRoute(e, d)
	task, run := e.assistTask, p.resident.sharedAssist
	if !dispatched {
		t.Error("native route dispatch returned false")
	}
	bound := task != nil && run != nil && run.entity == e && run.task == task && !run.closed && run.id == d.script.ID
	if !bound {
		t.Error("native route dispatch did not bind the same shared task")
	}
	if !dispatched || !bound {
		return nil
	}
	tr := task.training
	if tr == nil || tr.destination.script != d.script || !tr.dailySTWEligible || tr.goal == nil || tr.goal.armed || !tr.next.IsZero() || tr.step != -1 {
		t.Error("original native route did not bind with its original cursor and unarmed clocks")
		return nil
	}
	return task
}

func dailySTWClockReady(t *testing.T, w *World, e *entity, task *playerAssistTask, start time.Time, pc int) bool {
	t.Helper()
	tr := task.training
	if tr.next.IsZero() || !tr.next.After(start) || tr.dailySTW != nil || !tr.goal.armed || !tr.goal.startedAt.Equal(start) || tr.step != pc {
		t.Error("original stationary encounter and goal clocks did not arm without advancing the route")
		return false
	}
	if !w.dailySTWReady(e, task) {
		t.Error("resident on the clocked original local tail is not eligible to sample")
		return false
	}
	return true
}

// Seed only a past same-context report. Use actual route dispatch, native item
// or magic execution, stationary encounter and World XP settlement this time.
func TestResidentDailySTWOriginalTrainingStep(t *testing.T) {
	for _, arm := range []string{"no_consent", "dose", "spirit", "expired", "unaffordable", "verified_not_consent", "move_invalidates",
		"same_floor_wrong_encounter", "unresolved_approach_step", "non_walk_tail"} {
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
			check := func() bool {
				w.Rules.EncounterRate, w.Rules.ExpRate, w.Rules.BattleGold = 1, 1, 0
				d, ok := w.playerTrainingDestination(fordeSouthTrainingRoute)
				if !ok || d.script == nil {
					t.Error("missing Forde south route")
					return false
				}
				p, e := goalSegmentResident(t, w, d.floor, d.anchor.x, d.anchor.y)
				if len(w.aiActors.stwReports) != 0 {
					t.Error("unexpected warm report before dispatch")
					return false
				}
				w.EnableResidentGoalSegments()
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
				task := dispatchDailySTWTraining(t, w, p, e, d)
				if task == nil {
					return false
				}
				tr, run := task.training, p.resident.sharedAssist
				area := g.Battle.AreaAt(e.floor, e.x, e.y)
				if area == nil || area.Index != d.script.Destination.Encounter || !tr.dailySTWEligible || !w.residentTrainingSpotAllowed(e, area) {
					t.Errorf("training not eligible: area=%v", area)
					return false
				}
				initialPC := tr.step
				w.stepPlayerAssistTraining(e, task)
				if !dailySTWClockReady(t, w, e, task, now, initialPC) {
					return false
				}
				// Perturb one condition after real arrival and clock start, keeping
				// the original area argument to exercise the hook's own validation.
				switch arm {
				case "same_floor_wrong_encounter":
					const x, y = 356, 178 // native Danna encounter on the same floor
					wrong := g.Battle.AreaAt(e.floor, x, y)
					if wrong == nil || wrong.Index != 478 {
						t.Error("missing same-floor Danna wrong-zone fixture")
						return false
					}
					w.placeOnFloor(e, e.floor, x, y, e.dir)
				case "unresolved_approach_step":
					tr.step = 1 // the original paid gate is still the cursor
				case "non_walk_tail":
					broken := *tr.destination.script
					broken.Steps = slices.Clone(broken.Steps)
					broken.Steps[len(broken.Steps)-1].Action = activities.RouteGate
					tr.destination.script = &broken // never mutate the public catalog
				}
				sample := w.newDailySTWSample(e, task)
				if sample == nil {
					t.Error("compatible recovery sample not available")
					return false
				}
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
				switch arm {
				case "same_floor_wrong_encounter", "unresolved_approach_step", "non_walk_tail":
					deferred := w.stepDailySTW(e, task, area)
					if w.dailySTWReady(e, task) || deferred || tr.dailySTW != nil || tr.dailySTWUsed || w.aiActors.stwReports[0].tried ||
						e.inv[data.EquipSlots].count() != 2 || e.char.HP != hp || e.char.MP != mp || e.char.Gold != 0 || e.fight != nil ||
						e.assistTask != task || p.resident.sharedAssist != run || tr.step != pc {
						t.Error("non-local practice sampled, consumed an early attempt or changed the original task")
						return false
					}
					return true
				}
				w.stepPlayerAssistTraining(e, task)
				s := tr.dailySTW
				if arm == "no_consent" || arm == "expired" || arm == "unaffordable" || arm == "verified_not_consent" {
					if e.inv[data.EquipSlots].count() != 2 || e.char.MP != mp || e.char.HP != hp || s != nil && s.earlyHeal {
						t.Errorf("no authorized choice may not debit or heal: %+v", s)
						return false
					}
					return true
				}
				if s == nil || !s.earlyHeal || e.fight != nil || e.char.Gold != 0 || tr.step != pc {
					t.Errorf("did not take exactly the early field action: %+v", s)
					return false
				}
				if arm == "spirit" {
					if e.char.MP != mp-8 || s.result.mp != 8 || s.result.items != 0 {
						t.Errorf("wrong real spirit debit: MP %d/%d, %+v", e.char.MP, mp, s.result)
						return false
					}
				} else if e.inv[data.EquipSlots].count() != 1 || s.result.items != 1 || s.result.mp != 0 {
					t.Errorf("wrong actual dose: %+v", s.result)
					return false
				}
				if arm == "move_invalidates" {
					e.x++
					w.checkSTWTrial(e)
					if tr.dailySTW != nil || !tr.dailySTWUsed || e.assistTask != task || tr.step != pc || e.inv[data.EquipSlots].count() != 1 {
						t.Error("movement reused or erased the original selection")
						return false
					}
					return true
				}
				now = now.Add(time.Second)
				w.stepPlayerAssistTraining(e, task)
				ft := e.fight
				if ft == nil || ft.room.practiceArea != area {
					t.Error("the same stationary practice did not enter wild battle")
					return false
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
					t.Errorf("no settled owner XP: %+v -> %d", s.result, e.char.Exp)
					return false
				}
				e.closeBattleScreen()
				now = now.Add(time.Second)
				w.stepPlayerAssistTraining(e, task)
				if tr.dailySTW != nil || !tr.dailySTWUsed || p.resident.sharedAssist != run || e.assistTask != task || tr.step != pc || e.char.Gold != 0 {
					t.Error("original task/step not handed back")
					return false
				}
				if (arm == "dose" && e.inv[data.EquipSlots].count() != 1) || (arm == "spirit" && e.char.MP != mp-8) {
					t.Error("ordinary handback may not repeat the early debit")
					return false
				}
				if len(w.aiActors.stwReports) != 1 || !w.aiActors.stwReports[0].verified {
					t.Error("a measured same-context comparison was not verified")
					return false
				}
				if !strings.Contains(p.history[len(p.history)-1].Text, "本人复验通过") || p.history[len(p.history)-1].Kind != "STW 日常原步交回" {
					t.Error("missing explicit handback history")
					return false
				}
				return true
			}
			complete := false
			w.Do(func() { complete = check() })
			if !complete || w.Panics() != 0 {
				t.Fatalf("World callback did not reach its expected endpoint: complete=%t panics=%d", complete, w.Panics())
			}
		})
	}
}

// Start without preloaded history. Control battlefield damage and the winning
// seat with the same encounter seed; recovery, XP and continuation run through
// World. Apply negative controls only after a verified report actually exists.
func TestResidentDailySTWObservedRecoveryThenReuse(t *testing.T) {
	for _, arm := range []string{"read_and_choose_again", "hide_only_report", "supplies_worsened", "verified_report_item_cap_insufficient"} {
		t.Run(arm, func(t *testing.T) {
			g := *testWorldGame(t)
			g.Items = maps.Clone(g.Items)
			const medicine = 1500
			g.Items[medicine] = &data.ItemDef{ID: medicine, Name: "耐久力回复药", Memo: "耐久力恢复", Type: data.ItemOther, Target: 1, MagicID: -1, UseFunc: "ITEM_useRecovery", Argument: "体 1000"}
			w, _, _ := setupWithGame(t, &g)
			complete := false
			w.Do(func() {
				complete = func() bool {
					w.Rules.EncounterRate, w.Rules.ExpRate, w.Rules.BattleGold = 1, 1, 0
					d, ok := w.playerTrainingDestination(fordeSouthTrainingRoute)
					if !ok || d.script == nil {
						t.Error("missing original Forde route")
						return false
					}
					p, e := goalSegmentResident(t, w, d.floor, d.anchor.x, d.anchor.y)
					if len(w.aiActors.stwReports) != 0 {
						t.Error("unexpected warm report before dispatch")
						return false
					}
					w.EnableResidentGoalSegments()
					defer func() {
						if ft := e.fight; ft != nil && ft.room.timer != nil {
							ft.room.timer.Stop()
						}
					}()
					e.char.Level, e.char.Exp, e.char.Gold, e.char.Vital = 42, 0, 0, 25
					hpMax, mpMax := w.maxHPMP(e)
					pct := func(n int) int { return hpMax * n / 100 }
					e.char.HP, e.char.MP = pct(68), mpMax
					e.inv[data.EquipSlots] = &Item{ID: medicine, Pile: 3}
					doses := func() int {
						if it := e.inv[data.EquipSlots]; it != nil && it.ID == medicine {
							return it.count()
						}
						return 0
					}
					history := func(kind string) int {
						n := 0
						for _, entry := range p.history {
							if entry.Kind == kind {
								n++
							}
						}
						return n
					}
					clock, rng, now := w.now, w.rnd, w.now()
					w.now = func() time.Time { return now }
					defer func() { w.now, w.rnd = clock, rng }()
					decide := func(task *playerAssistTask) {
						w.rnd = rand.New(rand.NewPCG(1941, 1))
						w.stepPlayerAssistTraining(e, task)
					}
					win := func(damage int) int {
						ft := e.fight
						if ft == nil || ft.room.practiceArea == nil || ft.room.practiceArea.Index != d.script.Destination.Encounter {
							return 0
						}
						owner := ft.b.F[ft.slot]
						owner.HP -= damage
						ft.b.ShareExp = false
						for _, f := range ft.b.F {
							if f != nil && f.Enemy() {
								f.HP, f.KilledBy = 0, ft.slot
							}
						}
						before := e.char.Exp
						w.endBattle(ft.room, 0)
						e.closeBattleScreen()
						return e.char.Exp - before
					}
					task := dispatchDailySTWTraining(t, w, p, e, d)
					if task == nil {
						return false
					}
					tr, run := task.training, p.resident.sharedAssist
					pc := tr.step
					decide(task)
					if !dailySTWClockReady(t, w, e, task, now, pc) {
						return false
					}
					now = tr.next
					decide(task)
					base := tr.dailySTW
					if base == nil || base.reference != nil || tr.dailySTWUsed || doses() != 3 || e.fight == nil {
						t.Error("cold decision was not normal stationary play without debit")
						return false
					}
					baseXP := win(pct(34))
					now = now.Add(time.Second)
					decide(task)
					if baseXP <= 0 || base.result.xp != baseXP || base.result.pauses != 1 || doses() != 2 {
						t.Errorf("ordinary battle did not cause native pause and one dose: xp=%d result=%+v stock=%d", baseXP, base.result, doses())
						return false
					}
					now = now.Add(time.Second)
					decide(task)
					if tr.dailySTW != nil || tr.dailySTWUsed || len(w.aiActors.stwReports) != 1 || w.aiActors.stwReports[0].baseline != base.result {
						t.Error("normal recovery did not publish a real baseline, or consumed the early attempt")
						return false
					}
					// Another native encounter brings the same resident back into
					// the action band without poking field HP, PC or wait timers.
					now = tr.next
					decide(task)
					if win(hpMax-pct(68)+1) <= 0 || doses() != 2 {
						t.Error("ordinary encounter did not return to the comparable band")
						return false
					}
					now = tr.next
					decide(task)
					trial := tr.dailySTW
					if trial == nil || trial.reference == nil || !trial.earlyHeal || !tr.dailySTWUsed || doses() != 1 || e.fight != nil || tr.step != pc {
						t.Error("same task did not choose exactly one affordable early dose")
						return false
					}
					now = now.Add(time.Second)
					decide(task)
					trialXP := win(pct(34))
					now = now.Add(time.Second)
					decide(task)
					if trialXP <= 0 || trial.result.xp != trialXP || trial.result.items != 1 || trial.result.mp != 0 || trial.result.pauses != 0 || !trial.result.improves(base.result) ||
						tr.dailySTW != nil || !tr.dailySTWUsed || e.assistTask != task || p.resident.sharedAssist != run || tr.step != pc ||
						doses() != 1 || e.char.MP != mpMax || e.char.Gold != 0 || len(w.aiActors.stwReports) != 1 || !w.aiActors.stwReports[0].verified {
						t.Errorf("comparison did not yield measured improvement and original-step handback: base=%+v trial=%+v", base.result, trial.result)
						return false
					}
					// Even a freshly verified report must not spend twice on this
					// same task when another eligible encounter comes around.
					now = tr.next
					decide(task)
					if doses() != 1 || tr.dailySTW != nil || e.fight == nil || win(0) <= 0 || tr.step != pc {
						t.Error("verified result replaced native play or caused another dose on the same task")
						return false
					}
					// Separate next-task decision. Simulate interruption of the
					// old task via the existing path hold, then honor its real retry.
					w.pausePlayerAssistTaskFor(e, assistReasonPath, "测试：原步交回后的路线中断")
					if w.stepResidentSharedAssist(e) || e.assistTask != nil || p.resident.sharedAssist != nil || w.residentGoalSegmentsReady(e, d.script.ID) {
						t.Error("previous task did not actually hand back under the existing retry guard")
						return false
					}
					now = now.Add(residentGoalRetry)
					if !now.Before(w.aiActors.stwReports[0].until) {
						t.Error("original report expired before the distinct task")
						return false
					}
					next := dispatchDailySTWTraining(t, w, p, e, d)
					if next == nil || next == task {
						t.Error("no distinct normal task before the original report expiry")
						return false
					}
					decide(next)
					if !dailySTWClockReady(t, w, e, next, now, pc) {
						return false
					}
					now = next.training.next
					if arm == "hide_only_report" {
						w.aiActors.stwReports = nil
					} else if arm == "supplies_worsened" {
						e.inv[data.EquipSlots] = nil
					}
					before := doses()
					reads := history("STW 日常读取本人报告")
					choices := history("STW 日常本人一次选择")
					if arm == "verified_report_item_cap_insufficient" {
						candidate := w.newDailySTWSample(e, next)
						if candidate == nil || before != 1 {
							t.Error("missing current same-context native dose")
							return false
						}
						report := w.dailySTWReportFor(e, candidate)
						method := candidate.key.daily.method
						if report == nil || !report.verified || !report.dailyOutcome.improves(report.baseline) || method.doses != 1 || !method.affordable(report.dailyOutcome) {
							t.Error("missing real verified and initially affordable report")
							return false
						}
						// The real report measures the dose and keys on the method.
						// Inject just the item cap after verification, not cold history.
						hp, mp, gold := e.char.HP, e.char.MP, e.char.Gold
						currentRun := p.resident.sharedAssist
						original := *report
						defer func() { *report = original }()
						report.dailyOutcome.items = 0
						if !report.dailyOutcome.improves(report.baseline) || method.affordable(report.dailyOutcome) || !method.affordable(report.baseline) {
							t.Error("fixture did not isolate the verified item budget")
							return false
						}
						decide(next)
						if history("STW 日常读取本人报告") != reads+1 || history("STW 日常本人一次选择") != choices ||
							next.training.dailySTWUsed || next.training.dailySTW != nil || doses() != before || e.char.HP != hp || e.char.MP != mp || e.char.Gold != gold ||
							e.assistTask != next || p.resident.sharedAssist != currentRun || next.training.step != pc || e.fight == nil {
							t.Error("reading an insufficient verified budget caused a selection, debit or lost original step")
							return false
						}
						return win(0) > 0 && doses() == before && next.training.step == pc && e.assistTask == next
					}
					decide(next)
					if arm != "read_and_choose_again" {
						if doses() != before || next.training.dailySTWUsed || e.fight == nil ||
							history("STW 日常本人一次选择") != choices || history("STW 日常读取本人报告") != reads {
							t.Error("hidden/unaffordable evidence must leave the original action and stock unchanged")
							return false
						}
						ordinary := next.training.dailySTW
						xp := win(pct(34))
						now = now.Add(time.Second)
						decide(next)
						if arm == "supplies_worsened" {
							return xp > 0 && ordinary == nil && doses() == 0 && next.state == "paused" &&
								next.reason == assistReasonPlayerHP && next.training.step == pc && e.assistTask == next
						}
						now = now.Add(time.Second)
						decide(next)
						return ordinary != nil && ordinary.reference == nil && xp == baseXP && xp > 0 && ordinary.result.xp == xp &&
							ordinary.result.pauses == 1 && ordinary.result.items == 1 && doses() == before-1 &&
							next.training.dailySTW == nil && next.training.step == pc && e.assistTask == next
					}
					picked := next.training.dailySTW
					if picked == nil || picked.mode != "本人报告参考" || !picked.earlyHeal || doses() != before-1 || e.fight != nil ||
						history("STW 日常读取本人报告") != reads+1 || history("STW 日常本人一次选择") != choices+1 {
						t.Error("verified report was not read and reconsidered independently on the next task")
						return false
					}
					now = now.Add(time.Second)
					decide(next)
					xp := win(pct(34))
					now = now.Add(time.Second)
					decide(next)
					return xp > 0 && picked.result.xp == xp && picked.result.improves(base.result) &&
						next.training.dailySTW == nil && next.training.step == pc && e.assistTask == next && doses() == before-1
				}()
			})
			if !complete || w.Panics() != 0 {
				t.Fatalf("natural chain incomplete: complete=%t panics=%d", complete, w.Panics())
			}
		})
	}
}
