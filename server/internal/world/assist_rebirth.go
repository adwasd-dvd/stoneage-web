package world

import (
	"fmt"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

type playerAssistRebirth struct {
	from int
	pets []*Pet
}

func (w *World) characterRebirthQualification(e *entity) string {
	if e.char.Trans >= transMax {
		return "已达到原生转生上限"
	}
	if e.char.Level < transMinLevel {
		return fmt.Sprintf("人物转生需要达到 %d 级", transMinLevel)
	}
	var missing []string
	names := map[int]string{39: "琉璃洞窟", 40: "深红洞窟", 42: "玄黄洞窟", 46: "碧青洞窟"}
	for _, event := range transNeedEvents {
		if !e.eventDone(event) {
			missing = append(missing, names[event])
		}
	}
	if len(missing) > 0 {
		return "请先完成：" + strings.Join(missing, "、")
	}
	if transVillage(e) < 0 {
		return "请先取得原生村庄记录点"
	}
	if status, detail := w.transRequirements(e); status != e.char.Trans {
		if detail == "" {
			detail = "请准备本次所需的守护兽和原生转生资格"
		}
		return detail
	}
	for _, pet := range e.pets.Pets {
		// The native conversation can branch to pet rebirth or remove an
		// over-levelled Marefia. Only start the character conversation.
		if pet != nil && pet.Level >= 79 && (pet.TempNo == transPetRebel || pet.TempNo == transPetRebl2) {
			return "请先将 79 级或以上的玛蕾菲雅寄放，再进行人物转生"
		}
	}
	return ""
}

func (w *World) characterRebirthReadiness(e *entity) (*entity, string) {
	if reason := w.characterRebirthQualification(e); reason != "" {
		return nil, reason
	}
	if e.floor != spiritKingFloor {
		return nil, "请先进入精灵王所在房间"
	}
	// The native boss victory lands south of the final gate. Its dialogue
	// moves the character to the other side on the same floor.
	if e.y > 51 {
		for _, npc := range w.floors[e.floor] {
			if npc.x == 31 && npc.y == 51 && npc.npc != nil && npc.npc.Function == "WarpMan" && !npc.hidden() {
				return npc, ""
			}
		}
		return nil, "找不到精灵王房间的原生守门人"
	}
	for _, npc := range w.floors[e.floor] {
		if npc.npc != nil && npc.npc.Function == "Transmigration" && !npc.hidden() {
			return npc, ""
		}
	}
	return nil, "找不到本服原生精灵王"
}

func (w *World) passRebirthGate(e, gate *entity) bool {
	w.talkNPC(e, gate)
	win := e.window
	if win == nil || win.npc != gate.id || win.seq != seqWarpMan || win.buttons&BtnYes == 0 || win.cost != -1 {
		return false
	}
	w.npcWindowReply(e.id, gate.id, win.seq, BtnYes, "")
	return e.floor == spiritKingFloor && e.x == 32 && e.y == 47
}

func characterRebirthPets(e *entity) []*Pet {
	var pets []*Pet
	for _, slot := range transPetSlots(e, e.char.Trans) {
		if slot >= 0 {
			pets = append(pets, e.pets.Pets[slot])
		}
	}
	return pets
}

// Select the next shared activity from the actual map after a restart,
// a boss reward, or a manual move.
func (w *World) playerRebirthApproach(e *entity) (activities.Plan, activities.Step, string) {
	var id string
	switch {
	case e.floor == 300:
		id = "dark-cave-entry"
	case e.floor >= 32001 && e.floor <= 32010:
		id = "dark-cave-maze"
	case e.floor >= 32011 && e.floor <= 32020:
		id = "dark-cave-upper"
	default:
		return activities.Plan{}, activities.Step{}, "请先到吉鲁岛西侧的漆黑洞窟入口附近"
	}
	plan, _ := playerAssistPlan(playerQuestPrefix + id)
	step, ok := w.playerActivityStep(e, plan)
	if !ok {
		return plan, step, "当前位置无法接上漆黑洞窟路线"
	}
	return plan, step, step.Blocked
}

func (w *World) playerAssistRebirthEntry(e *entity) proto.AssistScript {
	reason := w.characterRebirthQualification(e)
	if reason == "" {
		if e.floor == spiritKingFloor {
			_, reason = w.characterRebirthReadiness(e)
		} else {
			_, _, reason = w.playerRebirthApproach(e)
		}
	}
	if reason == "" && e.char.Points > 0 {
		reason = "请先分配剩余的属性点"
	}
	entry := proto.AssistScript{ID: residentRebirthScript.ID, Title: residentRebirthScript.Title, Category: "转生", Native: true, Reason: reason,
		Purpose: "核对四大洞和本次转生资格，与精灵王完成原生转生，返回出生村",
		Steps:   []string{"核对四大洞、守护兽和剩余属性点", "通过漆黑洞窟与两场首领战", "走到精灵王身边完成原生转生对话", "回到出生村"}}
	if reason == "" {
		var names []string
		for _, slot := range transPetSlots(e, e.char.Trans) {
			pet := e.pets.Pets[slot]
			names = append(names, fmt.Sprintf("%s Lv.%d（宠物栏第 %d 格）", pet.displayName(), pet.Level, slot+1))
		}
		entry.Rebirth = fmt.Sprintf("进行人物第 %d 转会交出「%s」，角色回到 1 级。", e.char.Trans+1, strings.Join(names, "、"))
		if e.char.Trans+1 == transMax {
			entry.Rebirth += "原生流程还会收走背包中的全部魔界之门碎片。"
		}
		entry.Rebirth += "确认本次人物转生？"
	}
	return entry
}

func (w *World) stepPlayerAssistRebirth(e *entity, task *playerAssistTask) {
	rebirth := task.rebirth
	if e.char.Trans != rebirth.from || !slices.Equal(characterRebirthPets(e), rebirth.pets) {
		w.finishPlayerAssistTask(e, "stopped", "本次转生的等级或交付宠物已变更，请重新确认")
		return
	}
	if reason := w.characterRebirthQualification(e); reason != "" {
		w.pausePlayerAssistTask(e, reason)
		return
	}
	if e.char.Points > 0 {
		w.pausePlayerAssistTask(e, "请先分配剩余的属性点")
		return
	}
	if e.floor != spiritKingFloor {
		plan, step, reason := w.playerRebirthApproach(e)
		if reason != "" {
			w.pausePlayerAssistTask(e, reason)
			return
		}
		if task.plan.ID != plan.ID {
			task.plan = plan
			task.hasRoute, task.path = false, nil
		}
		w.stepPlayerNativeActivity(e, task, step)
		return
	}
	npc, reason := w.characterRebirthReadiness(e)
	if reason != "" {
		w.pausePlayerAssistTask(e, reason)
		return
	}
	goal := aiWaypoint{x: npc.x, y: npc.y, radius: 1}
	if !goal.reached(e.x, e.y) {
		task.sendStatus(e, "running", "前往"+npc.name+"身边", false)
		w.walkPlayerAssistRoute(e, task, activities.Route{Floor: e.floor, At: activities.Point{npc.x, npc.y}, Action: "rebirth"}, goal)
		return
	}
	task.answering = true
	defer func() { task.answering = false }()
	if npc.npc.Function == "WarpMan" {
		if !w.passRebirthGate(e, npc) {
			w.pausePlayerAssistTask(e, "守门人未放行，请核对组队状态和通行条件")
		}
		return
	}
	if !w.runCharacterRebirthDialogue(e, npc) {
		w.finishPlayerAssistTask(e, "stopped", "精灵王未完成本次人物转生，请重新核对资格")
		return
	}
	w.finishPlayerAssistTask(e, "done", fmt.Sprintf("已完成人物第 %d 转 · 等级 %d", e.char.Trans, e.char.Level))
}
