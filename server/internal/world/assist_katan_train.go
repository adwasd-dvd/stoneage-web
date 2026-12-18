package world

import (
	"fmt"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

type fishPractice struct {
	fish  katanCatch
	pet   *Pet
	until time.Time
}

func (k katanCatch) practiceID() string { return fmt.Sprintf("quest:katan-train-%d", k.temp) }

func fishPracticeTarget(id string) *katanCatch {
	for i, k := range katanHunts {
		if k.practiceID() == id {
			return &katanHunts[i]
		}
	}
	return nil
}

func (w *World) fishPracticeEntry(e *entity, k katanCatch) proto.AssistScript {
	return proto.AssistScript{ID: k.practiceID(), Title: "卡坦捉鱼 · " + k.pet + "练到 25 级", Category: "任务", Folder: "版本任务 › 1.82", Native: true,
		Purpose: "在阿布洞窟一层原地练当前战宠，到 25 级让它休息。交宠由你确认。",
		Steps:   []string{"单人到地图 10001（40,7）附近的 72 区，手动指定战宠，备好回复药。", "每次最多练两小时，暂停期间若换宠需重选。经验加成过高可能越级时暂停，25 级后回地图 100 找卡坦核对两只鱼。"},
		Reason:  w.fishPracticeBlock(e, k)}
}

func (w *World) fishPracticeBlock(e *entity, k katanCatch) string {
	if e.aiActor != nil || !e.eventNow(35) || e.eventDone(35) || !w.currentFish(e, k) {
		return "请核对卡坦委托和背包凭证"
	}
	p := w.petAt(e, e.pets.Battle)
	if e.party != nil || e.bus != nil {
		return "请单独练宠"
	}
	if !katanProspect(p) || p.TempNo != k.temp || p.Away || p.Guard || p.CommissionID != 0 || p.Egg != nil || petMaxLevel(p) < 25 || e.pets.Battle == e.pets.Ride {
		return "请把待练的" + k.pet + "单独设为战宠"
	}
	if p.Level == 25 {
		return "已经 25 级，请休息并核对交付"
	}
	if r := w.petAt(e, e.pets.Ride); katanProspect(r) {
		return "请先让鱼类任务候选宠下骑，避免越级"
	}
	if !w.Rules.ShareExp {
		return "当前未开启经验分享"
	}
	if e.floor != 10001 || w.game.Battle == nil {
		return "请到阿布洞窟一层（40,7）附近"
	}
	a := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if a == nil || a.Index != 72 || a.ProbMax <= 0 || w.Rules.EncounterRate <= 0 || w.encounterBlocked(e) {
		return "请到阿布洞窟一层（40,7）附近并解除避敌"
	}
	raw := battle.EncounterExpCeiling(w.game.Battle, a, p.Level)
	xp := w.battlePetExperience(e, p, raw, expBattlePet)
	if xp <= 0 {
		return "当前练宠区无法获得经验"
	}
	// Normal settlement can grant several levels. Never cap or discard XP.
	need := -p.Exp
	for lv := p.Level; lv <= 25; lv++ {
		need += w.game.Battle.NextLevelExp(lv)
	}
	if xp >= need {
		return "本场可能超过 25 级，请先降低经验加成"
	}
	return ""
}

func (w *World) stepFishPractice(e *entity, t *playerAssistTask) {
	f := t.fishPractice
	p := f.pet
	if w.petAt(e, e.pets.Battle) != p {
		w.finishPlayerAssistTask(e, "stopped", "战宠已变更，重新选择练宠目标")
		return
	}
	if p.Level >= 25 {
		w.finishFishPractice(e, f)
		return
	}
	if e.busy() || e.window != nil {
		w.pausePlayerAssistTask(e, "请完成当前交互后继续")
		return
	}
	if reason := w.fishPracticeBlock(e, f.fish); reason != "" {
		w.pausePlayerAssistTask(e, reason)
		return
	}
	if !w.now().Before(f.until) {
		w.finishPlayerAssistTask(e, "stopped", "本轮练宠已满两小时，可重新启动")
		return
	}
	if w.tickFieldRecovery(e) {
		return
	}
	if w.belowEncounterHP(e, 50) {
		w.pausePlayerAssistTask(e, "体力不足，请恢复后继续练宠")
		return
	}
	t.sendStatus(e, "running", fmt.Sprintf("阿布一层 · %s %d/25 级", f.fish.pet, p.Level), false)
	w.assistStationary(e, &t.nextEncounter)
}

func (w *World) finishFishPractice(e *entity, f *fishPractice) {
	p := f.pet
	if w.petAt(e, e.pets.Battle) == p && e.pets.Battle != e.pets.Ride {
		w.requestPetState(e, e.pets.Battle, "rest")
	}
	if p.Level == 25 {
		w.finishPlayerAssistTask(e, "done", f.fish.pet+"已到 25 级，请核对两只鱼再交付")
	} else {
		w.finishPlayerAssistTask(e, "stopped", "已超过 25 级，无法交付")
	}
}
