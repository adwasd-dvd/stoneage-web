package world

import (
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	sigReturn                    = "sig-return-for-flag"
	sigQuest                     = "eden-sig-trial"
	sigWalk                      = "s2-e1fb0e978102"
	sigMaze                      = sigWalk + "-walk828"
	sigFlag                      = 19718
	sigRadish                    = 19714
	sigHuntHint                  = "席格要求黑色的旗。请留一格背包，在辅助面板点「原地打旗」遇敌，拿旗后自动停。点「继续」仅带路，不会自动挑战。"
	sigWaiting  assistTaskReason = "sig_flag"
	sigHunting  assistTaskReason = "sig_hunting"
)

var sigGate = shinzoContact{21, 10, "少年", "WarpMan", "file:add80/eden1/zoo2/event83_17", "39b58e94cd54b3ffd17779905110cdf2328b41e11603aa601327432797d4d968"}
var sigBoss = shinzoContact{8, 7, "席格", "NPCEnemy", "file:add80/eden1/zoo2/event83_18.arg", "87eb05151cc8f10aa8c5a3926f5443ddcebaa821448a3682d9bcadacc3410cdb"}
var sigReward = shinzoContact{8, 7, "席格", "ExChangeMan", "file:add80/eden1/zoo2/event83_19", "7c20e96a1e41bd724cc71df7636d2ea9e262308ffd4b465875819e84b4475160"}

func (w *World) withSigReturn(programs []*activities.Script) []*activities.Script {
	if w.game == nil {
		return programs
	}
	for _, p := range programs {
		if p.ID != sigMaze || p.Floor != 60041 || p.Unavailable != "" {
			continue
		}
		before := len(programs)
		w.classicWalkBuilder(&programs, "伊甸地下通道 · ", "原生出口回第三层，接脚本2末段")(sigReturn, "从席格返回第三层补旗", 60044, []classicWalkPoint{{6, 7, 0}, {0, 6, 60043}, {34, 33, 0}})
		if len(programs) > before {
			programs[before].Folder = "版本任务 › 3.0 › 动物园"
		}
		break
	}
	return programs
}

func sigGateRoute(id string) bool {
	return id == sigWalk || id == sigMaze || id == sigReturn || id == sigWalk+"-2"
}

func (w *World) sigGatePast(e *entity) bool {
	return e.eventDone(83) || e.eventDone(82) || w.hasItem(e, 19715)
}

func (w *World) describeSig(e *entity, entry *proto.AssistScript) {
	if sigGateRoute(entry.ID) && w.sigGatePast(e) {
		entry.Progress = "已过席格关卡或持有后续物品"
		entry.Steps = nil
		entry.Purpose = "不必重跑席格路线。"
		if e.eventDone(83) && e.eventNow(174) {
			entry.Purpose = "请手动与少年（21,10）交谈直达 60045，不用启动此脚本。"
		}
		if hint := w.sigPreparation(e); hint != "" {
			entry.Purpose += " " + hint
		}
		return
	}
	switch entry.ID {
	case sigReturn:
		entry.Purpose = "在席格面前才发现缺旗，可返回第三层（34,33）。留一格背包，关闭自动逃跑，原地遇敌打不良少年，拿到黑色的旗后关闭原地遇敌，选「已过门，前往席格」。"
		return
	case sigWalk:
		entry.Purpose = "从伊甸地下通道出发，带咬过的白萝卜（19714），自己与少年（21,10）交谈进 60041。" + w.sigPreparation(e)
	case sigMaze:
		entry.Purpose = "已过少年关卡，从地下通道前三层（60041–60043）续走到席格。"
	default:
		return
	}
	if !w.hasItem(e, sigFlag) {
		if entry.ID == sigWalk {
			entry.Purpose += " " + sigHuntHint
		} else {
			entry.Purpose += " 请留一格背包，关闭自动逃跑，在前三层遇敌打不良少年，拿到黑色的旗后再启动。"
		}
	} else {
		entry.Purpose += " 已有黑色的旗，途中可以逃跑。"
	}
	entry.Purpose += " 到站后手动挑战席格（8,7），胜利交旗，再找席格领取拉斯基，预留一个宠物空位。"
}

func (w *World) sigEligible(e *entity) bool {
	if e.floor < 60040 || e.floor > 60045 {
		return false
	}
	a := e.aiActor
	r := a.resident
	if !w.aiActors.adaptiveTraining || a.owner != nil || a.commission.State == "accepted" || e.bus != nil || e.party != nil || e.busy() || e.window != nil ||
		r.returning || r.prepTrip != nil || r.afterSupply != nil || r.script != nil || r.sharedAssist != nil || e.assistTask != nil || w.now().Before(r.nextPetQuest) ||
		!e.eventDone(81) || !e.eventNow(71) || !e.eventNow(82) || !e.eventNow(83) || e.eventDone(83) || !w.hasItem(e, sigRadish) || e.pets.freeCount() < 1 ||
		w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: sigQuest}) {
		return false
	}
	if w.shinzoContactAt(60045, sigReward) == nil {
		return false
	}
	if e.floor == 60045 {
		return true
	}
	if w.shinzoContactAt(60044, sigBoss) == nil {
		return false
	}
	if !w.hasItem(e, sigFlag) && w.freeBagSlots(e) == 0 {
		return false
	}
	if e.floor == 60044 {
		if w.hasItem(e, sigFlag) {
			return true
		}
		back := w.importedAssistRoutes[sigReturn]
		if !w.residentSharedAssistProgram(back.program) || back.floor != 60043 || back.anchor.x != 34 || back.anchor.y != 33 {
			return false
		}
	}
	d := w.importedAssistRoutes[sigMaze]
	return w.residentSharedAssistProgram(d.program) && d.floor == 60044 && d.anchor.x == 6 && d.anchor.y == 7 && (e.floor != 60040 || w.shinzoContactAt(60040, sigGate) != nil)
}

func (w *World) sigReady(e *entity) bool {
	return w.sigEligible(e) && (e.floor == 60045 || !w.belowEncounterHP(e, 65))
}

func (w *World) stepSigTrial(e *entity) bool {
	r := e.aiActor.resident
	if !w.now().Before(r.intent.Until) || residentSelectedBid(r.intent).Quest != sigQuest || !w.sigReady(e) {
		return false
	}
	if w.advanceSigTrial(e) {
		return true
	}
	r.nextPetQuest = w.now().Add(3 * time.Minute)
	return false
}

func (w *World) advanceSigTrial(e *entity) bool {
	floor := e.floor
	var contact shinzoContact
	switch floor {
	case 60040:
		contact = sigGate
	case 60044:
		if !w.hasItem(e, sigFlag) {
			return w.startResidentSharedAssist(e, sigReturn, "从席格返回第三层补旗")
		}
		contact = sigBoss
	case 60045:
		contact = sigReward
	case 60041, 60042, 60043:
		if w.hasItem(e, sigFlag) {
			return w.startResidentSharedAssist(e, sigMaze, "带黑色的旗找席格")
		}
		if w.game.Battle == nil || w.Rules.EncounterRate <= 0 || w.encounterBlocked(e) {
			return false
		}
		area := w.game.Battle.AreaAt(floor, e.x, e.y)
		if area == nil || area.Index != 805+floor-60041 || area.ProbMax <= 0 || w.residentDownBlocked(e, area.Index) {
			return false
		}
		e.aiActor.goal = "伊甸地下通道 · 原地遇敌找黑色的旗"
		w.assistStationary(e, &e.assist.nextEncounter)
		return true
	default:
		return false
	}
	n := w.shinzoContactAt(floor, contact)
	if n == nil {
		return false
	}
	if chebyshev(e, n) > 1 {
		x, y := e.x, e.y
		w.walkAIResident(e, aiWaypoint{x: n.x, y: n.y, radius: 1})
		return x != e.x || y != e.y
	}
	if floor == 60044 && (!w.npcEnemyValid(n) || w.npcEnemyBusy(n) || !w.npcEnemyCheck(e, n.npc.Arg) || w.guardAttackRisk(e, n, n.name) != "") {
		return false
	}
	if floor == 60045 {
		_, _, event, _, ok := w.exSelect(e, n, 0)
		if !ok || event != 83 {
			return false
		}
	}
	result := e.captureResidentNPC()
	defer func() { e.window = nil; e.residentNPC = nil }()
	w.face(e, n)
	w.talkNPC(e, n)
	for range 15 {
		win := e.window
		if win == nil || win.npc != n.id || result.refused != "" {
			break
		}
		button := 0
		switch floor {
		case 60040:
			if win.seq == seqNewWarpMan && win.event == 1 && win.cost == -1 && win.buttons == BtnYesNo {
				button = BtnYes
			}
		case 60044:
			button = activityReply(activities.Step{Target: activities.Route{Action: "battle"}}, 83, win)
		case 60045:
			button = activityReply(activities.Step{DialogueType: "exchange", DialogueEvent: 83, Target: activities.Route{Action: "exchange"}}, 83, win)
		}
		if button == 0 {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, button, "")
	}
	if floor == 60040 && e.floor == 60041 && e.x == 3 && e.y == 29 || floor == 60045 && e.eventDone(83) {
		w.saveAIActor(e)
		return true
	}
	return floor == 60044 && e.fight != nil
}

// This optional encounter loop belongs to the paused task, never to the
// character's persistent hunt configuration. Resume or stop ends it.
func (w *World) controlSigHunt(e *entity, t *playerAssistTask, start bool) {
	if t == nil || t.state != "paused" || e.aiActor != nil {
		return
	}
	if start && t.reason == sigWaiting {
		t.reason = sigHunting
		t.nextEncounter = w.now().Add(10 * time.Second)
		w.tickSigHunt(e, t)
	} else if !start && t.reason == sigHunting {
		t.reason = sigWaiting
		t.sendStatus(e, "paused", sigHuntHint, true)
	}
}

func (w *World) tickSigHunt(e *entity, t *playerAssistTask) {
	var why string
	switch {
	case w.hasItem(e, sigFlag):
		t.reason = assistReasonUser
		t.sendStatus(e, "paused", "已拿到黑色的旗，已停止遇敌。点「继续」前往席格。", true)
		return
	case e.floor != 60041 || e.x != 3 || e.y != 29:
		why = "请回到地下通道入口（3,29）再打旗"
	case e.party != nil || e.bus != nil:
		why = "请先离队并下车再打旗"
	case w.freeBagSlots(e) == 0:
		why = "背包已满，请留一格放黑色的旗"
	case w.belowEncounterHP(e, 65):
		why = "请先将人物、战宠和骑宠的耐久恢复至 65% 再打旗"
	case e.stay || e.assist.hunt != "":
		why = "请先关闭其他遇敌模式"
	case w.game.Battle == nil || w.Rules.EncounterRate <= 0 || w.encounterBlocked(e):
		why = "当前无法遇敌，请检查避敌状态"
	default:
		if area := w.game.Battle.AreaAt(e.floor, e.x, e.y); area == nil || area.Index != 805 || area.ProbMax <= 0 {
			why = "此处无法打旗"
		}
	}
	if why != "" {
		t.reason = sigWaiting
		t.sendStatus(e, "paused", why, true)
		return
	}
	t.sendStatus(e, "paused", "正在原地遇敌打黑色的旗。拿旗后会停下，也可点「停止打旗」。", false)
	w.assistStationary(e, &t.nextEncounter)
}
