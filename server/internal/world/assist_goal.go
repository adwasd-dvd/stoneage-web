package world

import (
	"fmt"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
)

// assistReasonGoalLimit pauses a goal segment that used its time or gold
// limit without reaching its condition. It needs a decision: a player can
// continue for another round, a resident's plan layer takes it back.
const assistReasonGoalLimit assistTaskReason = "goal_limit"

// assistGoalRun is a goal segment in progress (activities.GoalCondition).
// What the character had at the start is kept so progress counts only what
// this segment achieved.
//
// The time and gold limits count from arrival at the goal's encounter area,
// not from the start of the route before it: the route's own time and fares
// are the parts' contracts. Until arrival the time limit still bounds the
// route, so a route that never arrives pauses for a decision too. Time spent
// paused for anything but the limit itself does not count.
//
// Spending and captures are counted as they happen, not as differences in
// gold or the pet bag: income does not offset spending, and a trade, a
// withdrawal or a captured pet levelling up does not change capture progress.
type assistGoalRun struct {
	cond       activities.GoalCondition
	trainee    *Pet      // This run trains an individual, not whoever occupies the slot.
	armed      bool      // reached the encounter area; the gold limit runs
	startedAt  time.Time // when the current round of the time limit began
	pausedAt   time.Time // set while the task is paused, to leave the pause out
	startLevel int
	spent      int // gold charged in this round, gross
	caught     int // Lv.1 targets captured in the goal's encounter area
	returned   bool
}

func (w *World) newAssistGoal(e *entity, cond activities.GoalCondition) *assistGoalRun {
	g := &assistGoalRun{cond: cond, startedAt: w.now(), startLevel: e.char.Level}
	if cond.PetLevel > 0 || cond.PetBelowChar != 0 {
		g.trainee = w.petAt(e, e.pets.Battle)
	}
	return g
}

// assistGoalBudget is the gold the running goal segment may still spend, and
// whether it has a gold limit at all. Charges check it before taking gold.
func (w *World) assistGoalBudget(e *entity) (int, bool) {
	task := e.assistTask
	if task == nil || task.state != "running" || task.training == nil || task.training.goal == nil {
		return 0, false
	}
	g := task.training.goal
	if !g.armed || g.cond.Gold <= 0 {
		return 0, false
	}
	return max(0, g.cond.Gold-g.spent), true
}

// assistGoalAllows reports whether a charge fits the goal's remaining gold.
func (w *World) assistGoalAllows(e *entity, cost int) bool {
	budget, limited := w.assistGoalBudget(e)
	return !limited || cost <= budget
}

// chargeAssistGoal records gold the character paid while its goal segment
// runs at the encounter area.
func (w *World) chargeAssistGoal(e *entity, gold int) {
	if task := e.assistTask; gold > 0 && task != nil && task.state == "running" && task.training != nil &&
		task.training.goal != nil && task.training.goal.armed {
		task.training.goal.spent += gold
	}
}

// recordAssistGoalCapture counts a capture that succeeded in battle when it
// is the goal's Lv.1 target in the goal's encounter area.
func (w *World) recordAssistGoalCapture(e *entity, target *battle.Fighter) {
	task := e.assistTask
	if task == nil || task.capture != nil || task.training == nil || task.training.goal == nil || target == nil ||
		target.Seed == nil || target.Level != 1 {
		return
	}
	if _, template := task.assistCaptureTarget(e.fight); template != 0 && target.Seed.TempNo == template {
		task.training.goal.caught++
	}
}

// armAssistGoal starts the limits when the character first reaches the goal's
// encounter area.
func (w *World) armAssistGoal(e *entity, g *assistGoalRun) {
	if g != nil && !g.armed {
		g.armed, g.startedAt, g.spent, g.pausedAt = true, w.now(), 0, time.Time{}
	}
}

// pauseAssistGoal notes when a running goal segment paused.
func (w *World) pauseAssistGoal(task *playerAssistTask) {
	if t := task.training; t != nil && t.goal != nil && t.goal.pausedAt.IsZero() {
		t.goal.pausedAt = w.now()
	}
}

// resumeAssistGoal continues a paused goal segment. After its own limit a
// decision to continue starts another round of the same limits; after any
// other pause the paused time is left out of the round in progress.
func (w *World) resumeAssistGoal(e *entity, task *playerAssistTask) {
	t := task.training
	if t == nil || t.goal == nil {
		return
	}
	g := t.goal
	switch {
	case task.reason == assistReasonGoalLimit:
		g.startedAt, g.spent = w.now(), 0
	case !g.pausedAt.IsZero():
		g.startedAt = g.startedAt.Add(w.now().Sub(g.pausedAt))
	}
	g.pausedAt = time.Time{}
}

// assistGoalStartBlock is why a goal cannot be reached from here at all:
// the encounter spot never shows the capture target, or the character has
// no battle pet or pet slot the goal depends on.
func (w *World) assistGoalStartBlock(e *entity, d residentTrainingDestination, g activities.GoalCondition) (assistTaskReason, string) {
	if d.campaign || playerAssistTransport(d) {
		return assistReasonUnavailable, "这条路线的终点不是遇敌区，不能做目标段"
	}
	encounter := 0
	if d.script != nil {
		encounter = d.script.Destination.Encounter
	} else if area := w.game.Battle.AreaAt(d.floor, d.anchor.x, d.anchor.y); area != nil {
		encounter = area.Index
	}
	if c := g.Catch; c != nil {
		if !w.encounterAreaHasTemplate(d.floor, encounter, c.Template) {
			return assistReasonUnavailable, "目标遇敌区不会出现 Lv.1 " + c.Name
		}
		if e.pets.freeCount() == 0 {
			return assistReasonAction, "宠物栏已满，请先空出一格再抓宠"
		}
	}
	if (g.PetLevel > 0 || g.PetBelowChar != 0) && w.petAt(e, e.pets.Battle) == nil {
		return assistReasonPetRequired, "练宠目标需要一只出战宠物"
	}
	return "", ""
}

func (w *World) encounterAreaHasTemplate(floor, index, template int) bool {
	bd := w.game.Battle
	if bd == nil {
		return false
	}
	for k := range bd.Areas {
		area := &bd.Areas[k]
		if area.Floor != floor || area.Index != index {
			continue
		}
		for i, id := range area.Groups {
			group := bd.Groups[id]
			if group == nil || area.GroupProbs[i] <= 0 {
				continue
			}
			for j, enemyID := range group.Enemies {
				if enemy := bd.Enemies[enemyID]; enemy != nil && group.Probs[j] > 0 && enemy.TempNo == template && enemy.LvMin <= 1 {
					return true
				}
			}
		}
	}
	return false
}

// goalMet reports whether the condition holds. Every listed condition must
// hold.
func (w *World) assistGoalMet(e *entity, g *assistGoalRun) bool {
	c := g.cond
	if c.CharLevel > 0 && e.char.Level < c.CharLevel || c.Gain > 0 && e.char.Level < g.startLevel+c.Gain {
		return false
	}
	if target := c.PetTarget(e.char.Level); target > 0 {
		if pet := w.petAt(e, e.pets.Battle); pet == nil || pet != g.trainee || pet.Level < target {
			return false
		}
	}
	if c.Catch != nil && g.caught < c.Catch.Need() {
		return false
	}
	if c.Item != nil && w.contractItemCount(e, *c.Item) < c.Item.Need() {
		return false
	}
	return true
}

// assistGoalProgress is the progress line shown while the segment runs.
func (w *World) assistGoalProgress(e *entity, g *assistGoalRun) string {
	c := g.cond
	text := "目标段 · "
	switch {
	case c.Catch != nil:
		text += fmt.Sprintf("已捕获 Lv.1 %s %d/%d", c.Catch.Name, g.caught, c.Catch.Need())
	case c.PetTarget(e.char.Level) > 0:
		level := 0
		if pet := g.trainee; pet != nil {
			level = pet.Level
		}
		text += fmt.Sprintf("出战宠物 %d/%d 级", level, c.PetTarget(e.char.Level))
	case c.CharLevel > 0:
		text += fmt.Sprintf("人物 %d/%d 级", e.char.Level, c.CharLevel)
	case c.Gain > 0:
		text += fmt.Sprintf("人物 %d/%d 级", e.char.Level, g.startLevel+c.Gain)
	case c.Item != nil:
		text += fmt.Sprintf("%s %d/%d", c.Item.Label(), w.contractItemCount(e, *c.Item), c.Item.Need())
	}
	left := time.Duration(c.Minutes)*time.Minute - w.now().Sub(g.startedAt)
	return text + fmt.Sprintf(" · 剩余约 %d 分钟", max(0, int(left.Minutes())))
}

// stepAssistGoal runs before the training loop. It reports true when the
// segment finished or paused on this step.
func (w *World) stepAssistGoal(e *entity, task *playerAssistTask) bool {
	g := task.training.goal
	c := g.cond
	// The limits come first: a round that went over them pauses for a
	// decision even if the goal also holds on the same step.
	if g.armed && c.Gold > 0 && g.spent > c.Gold {
		w.pausePlayerAssistTaskFor(e, assistReasonGoalLimit, fmt.Sprintf("已花 %d 石币，超过目标段上限 %d，未达成：%s", g.spent, c.Gold, c.Describe()))
		return true
	}
	if w.now().Sub(g.startedAt) >= time.Duration(c.Minutes)*time.Minute {
		where := "未达成"
		if !g.armed {
			where = "仍未到达目标遇敌区"
		}
		w.pausePlayerAssistTaskFor(e, assistReasonGoalLimit, fmt.Sprintf("已用满 %d 分钟，%s：%s", c.Minutes, where, c.Describe()))
		return true
	}
	if w.assistGoalMet(e, g) {
		done := "目标达成：" + c.Describe()
		if c.Return && !g.returned {
			g.returned = true
			if block := w.tryReturnHome(e); block != returnHomeAllowed {
				done += " · 未能回记录点：" + block.message()
			} else {
				done += " · 已回记录点"
			}
		}
		w.finishPlayerAssistTask(e, "done", done)
		return true
	}
	if c.Catch != nil && e.pets.freeCount() == 0 {
		w.pausePlayerAssistTaskFor(e, assistReasonAction, "宠物栏已满，空出一格后继续抓宠")
		return true
	}
	if c.PetTarget(e.char.Level) > 0 && w.petAt(e, e.pets.Battle) == nil {
		w.pausePlayerAssistTaskFor(e, assistReasonPetRequired, "练宠目标需要一只出战宠物")
		return true
	}
	return false
}

// assistCaptureTarget is the Lv.1 template the running task wants caught in
// this battle, from a capture task or a goal segment.
func (task *playerAssistTask) assistCaptureTarget(ft *fight) (name string, template int) {
	if task == nil || task.state != "running" || ft == nil {
		return "", 0
	}
	if task.ranchHunt(ft) {
		for _, f := range ft.b.F {
			if ranchTarget(f) {
				return f.Name, 558
			}
		}
		return "", 0
	}
	if c := task.capture; c != nil {
		if c.spot.matchesBattle(ft) {
			return c.name, c.spot.temp
		}
		return "", 0
	}
	t := task.training
	if t == nil || t.goal == nil || t.goal.cond.Catch == nil {
		return "", 0
	}
	area := ft.room.practiceArea
	if ft.room.pvp || ft.room.npc != nil || len(ft.room.members) != 1 || area == nil || t.area == 0 || area.Index != t.area {
		return "", 0
	}
	return t.goal.cond.Catch.Name, t.goal.cond.Catch.Template
}

// residentGoalCaptureCommand captures the goal segment's target for a
// resident, whose battles the server fights.
func (w *World) residentGoalCaptureCommand(e *entity, enemy *battle.Fighter, target int) *battle.Command {
	_, template := e.assistTask.assistCaptureTarget(e.fight)
	if template == 0 || enemy.Seed == nil || enemy.Seed.TempNo != template || enemy.Level != 1 {
		return nil
	}
	return &battle.Command{Kind: battle.Capture, Target: target}
}
