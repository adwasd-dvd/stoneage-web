package world

import (
	"fmt"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// Only the already-selected local encounter segment is eligible, not the
// paid sea approach. The shared executor remains the sole owner of the task.
const dailySTWSampleLimit = 3 * time.Minute

func (w *World) dailySTWReady(e *entity, task *playerAssistTask) bool {
	if !isResident(e) || e.aiActor.owner != nil || e.party != nil || e.bus != nil || e.toxicated ||
		e.inv == nil || e.pets == nil || e.char.HP == 0 || e.window != nil || e.assistRecoveryPolicyHeld() ||
		e.assist.fieldRecovery != (fieldRecovery{}) || task == nil || task != e.assistTask ||
		task.state != "running" || task.training == nil || !task.training.dailySTWEligible {
		return false
	}
	r := e.aiActor.resident
	if r.script != nil || r.returning || r.sharedAssist == nil || r.sharedAssist.closed ||
		r.sharedAssist.entity != e || r.sharedAssist.task != task {
		return false
	}
	t := task.training
	d := t.destination
	return d.script != nil && d.script.ID == fordeSouthTrainingRoute && !d.campaign && !playerAssistTransport(d) &&
		len(d.script.Steps) == 1 && d.script.Steps[0].Action == activities.RouteWalk && d.script.Steps[0].Floor == d.floor &&
		e.floor == d.floor && t.area == d.script.Destination.Encounter &&
		t.goal != nil && t.goal.armed && t.goal.spent == 0 && task.residentFieldRecovery.pauseBelow > 0
}

func (w *World) dailySTWStillValid(e *entity, task *playerAssistTask, s *stwTrial) bool {
	if !w.dailySTWReady(e, task) {
		return false
	}
	t, now := task.training, w.now()
	return (assistRoutePoint{e.floor, e.x, e.y}) == s.key.at && t.step == s.step &&
		t.destination.script == s.key.route && task.residentFieldRecovery == s.key.base &&
		now.Before(s.until) && (s.reference == nil || now.Before(s.reference.until))
}

// Check the ordinary native selection before ever authorizing earlier use.
// Do not opportunistically substitute a different item or use a quest dose.
func (w *World) dailySTWCost(e *entity, policy fieldRecovery, maxHP int) (items, mp int, ok bool) {
	slot := w.assistHealingSlot(e, policy, nil, maxHP, e.char.HP)
	if slot < 0 {
		return 0, 0, false
	}
	if slot < data.EquipSlots {
		magic, mp := w.equipMagic(e, slot)
		return 0, mp, recoverySpirit(magic) && magic.Field != 1 && data.Atoi(strings.Fields(magic.Option + " 0")[0]) > 0 && mp >= 0
	}
	it := e.inv[slot]
	d := w.itemDef(it)
	if d == nil || it.QuestReward || d.DropAtLogout || d.VanishDrop || d.Field == 1 ||
		(e.char.Trans == 0 && e.char.Level < d.Level) || d.Target != 1 ||
		(d.Type != data.ItemOther && d.Type != data.ItemDish) || !(d.ID >= 1500 && d.ID <= 1507 || residentMeat(d)) || !w.stwFieldMedicine(it, d, true) {
		return 0, 0, false
	}
	kind, n := battle.ItemRecovery(d.Argument)
	return 1, 0, kind == "hp" && n > 0
}

// Run just before the native stationary encounter, after normal recovery has
// had its turn. Returning true only defers the encounter for the native dose
// or cast: it never rewinds the route, replaces the task, or moves a threshold.
func (w *World) stepDailySTW(e *entity, task *playerAssistTask, area *data.EncountArea) bool {
	t := task.training
	if !t.dailySTWEligible {
		return false
	}
	if t.dailySTW != nil {
		if !w.dailySTWStillValid(e, task, t.dailySTW) {
			w.cancelSTWTrial(e, "原练习或恢复条件已变")
			return false
		}
		w.checkSTWTrial(e)
		if s := t.dailySTW; s != nil && s.result.battles == 1 && !e.busy() && !w.battleScreenOpen(e) {
			s.result.elapsed = w.now().Sub(s.start)
			threshold := s.key.base.healHP
			if s.reference != nil {
				threshold += 5
			}
			w.recordAIProfile(e.aiActor, "STW 日常原步交回", fordeSouthTrainingRoute+" · "+w.reportSTWSample(e, s, s.result, !task.encounterRecovery.paused, threshold))
			t.dailySTW = nil
		}
		return false
	}
	if t.dailySTWUsed || t.next.IsZero() || w.now().Before(t.next) || !w.dailySTWReady(e, task) || e.aiActor.key == "" || e.busy() || w.battleScreenOpen(e) ||
		w.encounterBlocked(e) || e.hasAngelEncounterProtection() || e.eqRand > 0 || w.Rules.EncounterRate <= 0 || task.encounterRecovery.paused ||
		!w.residentTrainingSpotAllowed(e, area) {
		return false
	}
	policy := task.residentFieldRecovery
	maxHP, _ := w.maxHPMP(e)
	// Keep the existing non-STW MP reserve, manual limits, and native slot
	// selection. Only one owner-HP decision in the five-point band differs.
	if policy.healHP <= 0 || policy.healHP > 90 || e.char.HP*100 <= policy.healHP*maxHP ||
		!policy.needsHP(e.char.HP, maxHP, policy.healHP+5) {
		return false
	}
	items, mp, ok := w.dailySTWCost(e, policy, maxHP)
	if !ok {
		return false
	}
	s := w.newSTWSample(e, policy, stwOwner)
	if s == nil {
		return false
	}
	s.key.route, s.key.at = t.destination.script, assistRoutePoint{e.floor, e.x, e.y}
	s.step, s.until = t.step, w.now().Add(dailySTWSampleLimit)
	t.dailySTWUsed = true
	// The resident explicitly chooses one trial from an applicable past
	// comparison, not from the user's wire consent or a persistent setting.
	// Both debits must fit the comparable baseline; historical verification
	// does not grant permission for another daily early use.
	w.chooseSTWComparison(e, s, func(base stwResult) bool { return items <= base.items && mp <= base.mp })
	if s.mode == "冷却" {
		return false
	}
	t.dailySTW = s
	if s.reference == nil {
		return false // normal baseline: no earlier care
	}
	if !w.allowStwRecovery(e, nil, 0, e.char.HP) {
		w.cancelSTWTrial(e, "相同耐久仍在防重窗口")
		return false
	}
	hp, beforeMP := e.char.HP, e.char.MP
	var spirit *data.Magic
	if slot := w.assistHealingSlot(e, policy, nil, maxHP, hp); slot >= 0 && slot < data.EquipSlots {
		spirit, _ = w.equipMagic(e, slot)
	}
	w.recordAIProfile(e.aiActor, "STW 日常本人一次选择", fmt.Sprintf("%s · %s · 原步 %d", fordeSouthTrainingRoute, s.mode, s.step))
	w.assistHealTarget(e, policy, nil, 0, maxHP, hp)
	if !s.earlyHeal {
		w.cancelSTWTrial(e, "原生恢复未改善耐久")
	} else if spirit != nil {
		w.recordResidentSpiritUse(e, spirit, beforeMP-e.char.MP, "日常 STW 试调")
	}
	return true
}

// Settlement proves the actual win and owner XP, not a command or an
// estimated award. The next safe stationary tick marks handback.
func (w *World) recordDailySTWBattle(e *entity, ft *fight, outcome string, xp int) {
	task := e.assistTask
	if task == nil || task.training == nil || task.training.dailySTW == nil {
		return
	}
	w.checkSTWTrial(e)
	s := task.training.dailySTW
	if s == nil {
		return
	}
	room := ft.room
	if s.battleID == 0 || room.no != s.battleID || s.result.battles != 0 || outcome != "win" || room.pvp || room.npc != nil || room.charaLost || ft.b.DuelPointBattle ||
		room.onEnd != nil || len(room.members) != 1 || room.members[0] != e || room.practiceArea == nil ||
		room.practiceArea.Floor != e.floor || room.practiceArea.Index != task.training.area || xp <= 0 {
		w.cancelSTWTrial(e, "缺少同一原步的单人野战经验")
		return
	}
	s.result.battles, s.result.xp = 1, xp
}
