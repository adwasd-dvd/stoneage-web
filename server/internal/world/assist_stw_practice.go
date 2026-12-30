package world

import (
	"fmt"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// One explicit visible recovery slider per trial. The original stwTune=1
// selects the owner. The two pet options require independent thresholds.
type stwRole string

const (
	stwOwner     stwRole = "人物"
	stwBattlePet stwRole = "战宠"
	stwRidePet   stwRole = "骑宠"
)

func (role stwRole) threshold(r *fieldRecovery) *int {
	switch role {
	case stwBattlePet:
		return &r.petHP
	case stwRidePet:
		return &r.rideHP
	default:
		return &r.healHP
	}
}

func (r fieldRecovery) canTuneSTW(role stwRole) bool {
	n := *role.threshold(&r)
	return r.stwField && n > 0 && n <= 90 && (role == stwOwner || r.separateRideHP) &&
		r.pauseBelow > 0 && (r.medicine || r.spirits)
}

func (t *stwTrial) subject() *Pet {
	switch t.key.role {
	case stwBattlePet:
		return t.pair.battle
	case stwRidePet:
		return t.pair.ride
	}
	return nil
}

// Loaded programs are immutable. Replacing a program, even under the same
// ID, starts a different comparison. Never serialize this session cache.
type stwContext struct {
	role                                              stwRole
	program                                           *activities.Script
	route                                             *activities.NativeRoute
	at                                                assistRoutePoint
	base                                              fieldRecovery
	floor, level, rebirth, maxHP, maxMP, hp, mp, pace int
	pets                                              [2]stwPet
	supplies                                          string
	daily                                             dailySTWContext
}
type stwPet struct {
	species, level, hp int
	skills             [7]int
}
type stwResult struct {
	battles, xp, pauses, items, mp, otherPauses int
	elapsed                                     time.Duration
}
type stwReport struct {
	key             stwContext
	author          string
	baseline        stwResult
	dailyOutcome    stwResult // measured daily improvement, never consent
	until           time.Time
	tried, verified bool
}
type stwTrial struct {
	key         stwContext
	pair        trainingPair
	start       time.Time
	result      stwResult
	reference   *stwReport
	mode        string
	earlyHeal   bool
	dailyHealed bool
	until       time.Time // bounded shared-task sample, zero for interpreter runs
	step        int
	battleID    int
}

func (e *entity) activeSTWTrial() *stwTrial {
	if !isResident(e) {
		return nil
	}
	if run := e.aiActor.resident.script; run != nil {
		return run.stwTrial
	}
	if task := e.assistTask; task != nil && task.training != nil {
		return task.training.dailySTW
	}
	return nil
}

// Observe actual debits. The native handler can reject a selected item.
func (w *World) useAssistMedicine(e *entity, slot int, pet *Pet) {
	it := e.inv[slot]
	n := it.count()
	w.useRecoveryField(e, e, slot, w.itemDef(it), pet)
	if t := e.activeSTWTrial(); t != nil && (e.inv[slot] == nil || it.count() < n) {
		t.result.items++
	}
}

// Preserve the order and kind of supplies available at the start. Wildcard
// selectors alone don't tell us which medicines and spells can be used.
func (w *World) stwSupplies(e *entity, r fieldRecovery) string {
	var b strings.Builder
	for slot, it := range e.inv {
		if it == nil {
			continue
		}
		if slot < data.EquipSlots {
			if r.spirits {
				m, mp := w.equipMagic(e, slot)
				if key := w.fieldSpiritKey(it, m); key != "" {
					fmt.Fprintf(&b, "s%s/%d;", key, mp)
				}
			}
		} else if r.medicine && !it.QuestReward {
			def := w.itemDef(it)
			hp, mp := fieldMedicineKey(it, def, true), fieldMedicineKey(it, def, false)
			if hp != "" || mp != "" {
				fmt.Fprintf(&b, "i%s/%s/%d;", hp, mp, it.count())
			}
		}
	}
	return b.String()
}

func (w *World) startSTWTrial(e *entity, run *residentScriptRun, r *fieldRecovery, role stwRole) {
	// Only whole, solo runs beginning with this instruction are comparable.
	if !isResident(e) || e.aiActor.key == "" || run.script == nil || run.pc != 0 || run.script.ID != run.entryID || len(run.stack) != 0 ||
		run.recovery != nil || run.battlesCompleted != 0 || run.earnedXP != 0 || e.party != nil || e.assistTask != nil || e.inv == nil || e.char.HP == 0 || run.encounterRecovery.paused {
		return
	}
	t := w.newSTWSample(e, *r, role)
	if t == nil {
		return
	}
	t.key.program = run.script
	run.stwTrial = t
	w.chooseSTWComparison(e, t, nil)
	if t.reference != nil {
		*role.threshold(r) += 5
	}
}

func (w *World) newSTWSample(e *entity, r fieldRecovery, role stwRole) *stwTrial {
	now := w.now()
	hp, mp := w.maxHPMP(e)
	key := stwContext{role: role, base: r, floor: e.floor, level: e.char.Level, rebirth: e.char.Trans, maxHP: hp, maxMP: mp, hp: e.char.HP, mp: e.char.MP,
		pace: w.residentIdleSpeed(now), supplies: w.stwSupplies(e, r)}
	// The native item handler stores full HP as -1, magic stores maxHP.
	if key.hp < 0 {
		key.hp = hp
	}
	if key.supplies == "" {
		return nil
	}
	pair := w.selectedTrainingPair(e)
	for i, p := range []*Pet{pair.battle, pair.ride} {
		if p != nil {
			if p.Away || p.HP <= 0 {
				return nil
			}
			key.pets[i] = stwPet{p.TempNo, p.Level, p.HP, p.Skills}
		}
	}
	t := &stwTrial{key: key, pair: pair, start: now, mode: "基线"}
	if role != stwOwner && (t.subject() == nil || pair.ride == pair.battle || t.subject().incubating()) {
		return nil
	}
	return t
}

func (w *World) chooseSTWComparison(e *entity, t *stwTrial, affordable func(stwResult) bool) {
	key, now := t.key, w.now()
	// At most one current report per author/context. A borrowed result never
	// counts as another independent comparison.
	var peer *stwReport
	count := 0
	for i := range w.aiActors.stwReports {
		report := &w.aiActors.stwReports[i]
		if report.key != key || !now.Before(report.until) {
			continue
		}
		if report.author == e.aiActor.key {
			if affordable != nil && (report.verified || !affordable(report.baseline)) {
				t.mode = "冷却"
				return
			}
			if report.verified {
				t.mode = "本人复用"
			} else if !report.tried && report.baseline.pauses > 0 {
				t.mode = "本人试调"
				report.tried = true // interruption cannot keep authorizing retries
			} else {
				t.mode = "冷却"
				return
			}
			ref := *report
			t.reference = &ref
			break
		}
		if key.route == nil && report.verified {
			count++
			peer = report
		}
	}
	if t.reference == nil && count >= 2 {
		ref := *peer
		t.reference, t.mode = &ref, "同伴复验"
	}
	if t.reference != nil {
		// Limit borrowing to once per cooldown, even on interruption.
		// Never allow borrowed performance to promote or erase a peer's vote.
		if t.reference.author != e.aiActor.key {
			w.aiActors.saveSTWBaseline(stwReport{key: key, author: e.aiActor.key, tried: true, until: now.Add(30 * time.Minute)}, now)
		}
	}
}

func (w *World) cancelSTWTrial(e *entity, reason string) {
	if task := e.assistTask; task != nil && task.training != nil && task.training.dailySTW != nil {
		task.training.dailySTW = nil
		w.recordAIProfile(e.aiActor, "STW 日常复验取消", reason)
		return
	}
	run := e.aiActor.resident.script
	if run == nil {
		return
	}
	if t := run.stwTrial; t != nil {
		*t.key.role.threshold(run.recovery) = *t.key.role.threshold(&t.key.base)
		run.stwTrial = nil
		w.recordAIProfile(e.aiActor, "STW 复验取消", fmt.Sprintf("%s，恢复%s线 %d%%", reason, t.key.role, *t.key.role.threshold(run.recovery)))
	}
}

func (w *World) checkSTWTrial(e *entity) {
	t := e.activeSTWTrial()
	if t == nil {
		return
	}
	for i, p := range []*Pet{t.pair.battle, t.pair.ride} {
		if p != nil && (p.Away || p.HP <= 0 || p.Level != t.key.pets[i].level || p.Skills != t.key.pets[i].skills) {
			w.cancelSTWTrial(e, "宠物状态变化")
			return
		}
	}
	shared := t.key.route != nil
	if shared && !w.dailySTWStillValid(e, e.assistTask, t) {
		w.cancelSTWTrial(e, "原练习或恢复条件已变")
		return
	}
	if e.floor != t.key.floor || e.party != nil || (!shared && e.assistTask != nil) || w.selectedTrainingPair(e) != t.pair ||
		e.char.Level != t.key.level || e.char.Trans != t.key.rebirth || e.char.HP == 0 || w.residentIdleSpeed(w.now()) != t.key.pace {
		w.cancelSTWTrial(e, "场景或阵容变化")
	}
}

func (s stwResult) improves(base stwResult) bool {
	return s.battles == base.battles && s.xp >= base.xp && s.elapsed <= base.elapsed && s.pauses < base.pauses && s.otherPauses <= base.otherPauses && s.items <= base.items && s.mp <= base.mp
}

func (w *World) finishSTWTrial(e *entity, run *residentScriptRun, useful bool) string {
	w.checkSTWTrial(e)
	t := run.stwTrial
	if t == nil {
		return ""
	}
	s := t.result
	s.elapsed, s.battles, s.xp = w.now().Sub(t.start), run.battlesCompleted, run.earnedXP
	valid := useful && run.deaths == 0 && !run.encounterRecovery.paused
	return w.reportSTWSample(e, t, s, valid, *t.key.role.threshold(run.recovery))
}

func (w *World) reportSTWSample(e *entity, t *stwTrial, s stwResult, valid bool, threshold int) string {
	now := w.now()
	valid = valid && s.battles > 0 && s.xp > 0 && s.elapsed > 0
	verdict := "未采纳"
	if valid && t.mode == "冷却" {
		verdict = "不计入复验"
	} else if valid && t.reference == nil {
		// Repeated baseline runs never clear a failed experiment's cooldown.
		w.aiActors.saveSTWBaseline(stwReport{key: t.key, author: e.aiActor.key, baseline: s, until: now.Add(30 * time.Minute)}, now)
		verdict = "原设置"
	} else if ref := t.reference; ref != nil && now.Before(ref.until) {
		better := valid && t.earlyHeal && s.improves(ref.baseline)
		for i := range w.aiActors.stwReports {
			report := &w.aiActors.stwReports[i]
			if report.key != t.key || report.author != ref.author || !report.until.Equal(ref.until) {
				continue
			}
			if report.author == e.aiActor.key {
				report.verified = better
				if t.key.route != nil {
					report.dailyOutcome = stwResult{}
					if better {
						report.dailyOutcome = s
					}
				}
				if better {
					verdict = "本人复验通过"
				}
			} else if better {
				verdict = "借用有效"
			}
			break
		}
	}
	return fmt.Sprintf(" · STW %s %s线 %d%%，%d 战经验 %d，目标暂停 %d 次，战外用药 %d、耗气 %d，%s", t.mode, t.key.role, threshold, s.battles, s.xp, s.pauses, s.items, s.mp, verdict)
}

func (a *aiActorRoster) saveSTWBaseline(next stwReport, now time.Time) {
	for i, r := range a.stwReports {
		if next.key == r.key && next.author == r.author {
			if !now.Before(r.until) {
				a.stwReports[i] = next
			}
			return
		}
	}
	const limit = 128
	if len(a.stwReports) == limit {
		a.stwReports = a.stwReports[1:]
	}
	a.stwReports = append(a.stwReports, next)
}
