package world

import (
	"strings"

	"sa/server/internal/proto"
)

const formationID = playerQuestPrefix + "airline-formation"

// The three rows can send a winner back to an earlier row. Never infer
// progress from the number of battles, including after a reconnect.
func (w *World) formationGuard(e *entity) (*entity, string) {
	if !e.eventNow(81) || e.eventDone(81) || w.hasItem(e, 19698) {
		return nil, "请先确认金飞航空委托仍在进行且尚未拿信"
	}
	if e.floor != 5576 {
		return nil, "请先到金刚阵"
	}
	if e.party != nil {
		return nil, "请先离队，单人过阵"
	}
	var file string
	switch e.x {
	case 24:
		file = "event81_6f.arg"
	case 28:
		file = "event81_7f.arg"
	case 32:
		file = "event81_8f.arg"
	}
	if file == "" || e.y < 85 || e.y > 90 {
		return nil, "请站在阵内盗贼西侧一格"
	}
	for _, n := range w.floors[e.floor] {
		if n.npc == nil || n.npc.Function != "NPCEnemy" || n.x != e.x+1 || n.y != e.y || n.hidden() || !strings.Contains(strings.Join(n.npc.Args, "|"), "eden1/init/"+file) {
			continue
		}
		if !w.npcEnemyValid(n) || npcEnemyType(n.npc.Arg) < 1 || !w.npcEnemyCheck(e, n.npc.Arg) {
			return nil, "当前无法挑战这名守卫"
		}
		if w.npcEnemyBusy(n) {
			return nil, "守卫正在战斗，请稍后再试"
		}
		if e.char.MP <= 30 {
			return n, "请先补充气力到 31 以上"
		}
		if e.pets == nil || w.belowEncounterHP(e, 65) {
			return n, "请先回复人物、战宠和骑宠体力至 65%"
		}
		return n, ""
	}
	return nil, "请站在阵内盗贼西侧一格"
}

func (w *World) formationEntry(e *entity) proto.AssistScript {
	_, why := w.formationGuard(e)
	return proto.AssistScript{ID: formationID, Title: "金刚阵 · 按落点连续挑战", Folder: "版本任务 › 3.0", Category: "任务", Native: true, Reason: why,
		Purpose: "单人朝东反复挑战守卫，可能退回前排。按现有战斗设置出招，气力不足请自行补充。到老大地图即停。",
		Steps:   []string{"每战检查体力和气力", "按新位置挑战东侧盗贼，过阵即停"}}
}

func (w *World) challengeFormation(e, n *entity) bool {
	if e.busy() || e.window != nil || w.battleScreenOpen(e) {
		return false
	}
	w.face(e, n)
	if !inFront(e, n, 1) {
		return false
	}
	// The single-purpose assist already authorized the yes/no question.
	// Use the native reply checks without opening a stale client window.
	w.npcEnemyReply(e, n, &npcWindow{seq: seqNpcEnemyStart, npc: n.id}, BtnYes, "")
	return e.fight != nil
}

func (w *World) stepPlayerFormation(e *entity, t *playerAssistTask) {
	if e.floor == 5582 && e.eventNow(81) && !e.eventDone(81) && !w.hasItem(e, 19698) {
		w.finishPlayerAssistTask(e, "done", "已过金刚阵，可选带路去找 PC 团老大")
		return
	}
	n, why := w.formationGuard(e)
	if why != "" {
		w.pausePlayerAssistTask(e, why)
		return
	}
	if !w.challengeFormation(e, n) {
		w.pausePlayerAssistTask(e, "未能接战，请检查状态后再试")
		return
	}
	t.sendStatus(e, "running", "挑战金刚阵守卫，战后按落点继续", false)
}

func (w *World) stepResidentFormation(e *entity) bool {
	if e.floor != 5576 || e.busy() || e.window != nil || w.battleScreenOpen(e) {
		return false
	}
	r := e.aiActor.resident
	if r.returning || r.defeats > 0 || r.script != nil || r.scriptCheckpoint != nil || r.nativeRouteID != "" || r.trainingRoute != nil || w.residentTripCommitment(e) != "" || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: formationID}) {
		return false
	}
	n, why := w.formationGuard(e)
	if n == nil {
		return false
	}
	if why != "" {
		hp, mp := w.maxHPMP(e)
		return w.prepareResidentFieldRecovery(e, hp, e.char.HP >= 0 && e.char.HP*100 < hp*65, e.char.MP <= 30 && e.char.MP < mp, true)
	}
	if w.guardAttackRisk(e, n, n.name) != "" || !w.challengeFormation(e, n) {
		return false
	}
	e.aiActor.goal = "金飞航空 · 挑战金刚阵守卫"
	return true
}
