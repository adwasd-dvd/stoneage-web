package world

import (
	"fmt"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const (
	sealHuntQuest = "king-seal-armour"
	sealStone     = 19645
	sealArmour    = 1292
)

var sealClimbs = [...]string{"seal-water", "seal-fire", "seal-wind"}
var sealMarina = shinzoContact{19, 17, "海精灵玛丽娜丝", "ExChangeMan", "file:king/event69_11", "320c9c9b2606be92a12546b3f991c7f2397a6b4c6204bab487a7e88726e5e7e9"}
var sealKing = shinzoContact{19, 20, "黑暗精灵王", "NPCEnemy", "file:king/event69_13.arg", "e747e4a736c37196b3e64ba4af4796ecf59ad3617cc118e91d4475cfc6551ce7"}

func sealArmourSlot(e *entity) int {
	for i, it := range e.inv {
		if it != nil && it.ID == sealArmour {
			return i
		}
	}
	return -1
}

// Holding the four-colour stone changes the eligible encounter groups.
func (w *World) sealMissing(e *entity) (int, string) {
	base := 19633
	if w.hasItem(e, sealStone) {
		base += 4
	}
	first := 0
	var missing []string
	for i := 0; i < 4; i++ {
		if w.hasItem(e, base+i) {
			continue
		}
		if first == 0 {
			first = 30611 + i
		}
		name := fmt.Sprintf("材料（%d）", base+i)
		if def := w.game.Items[base+i]; def != nil {
			name = def.Name
		}
		missing = append(missing, fmt.Sprintf("%d层%s", i+1, name))
	}
	return first, strings.Join(missing, "、")
}

func (w *World) describeSealArmour(e *entity, entry *proto.AssistScript) {
	switch entry.ID {
	case sealDescent, sealReturn, sealClimbs[0], sealClimbs[1], sealClimbs[2]:
	default:
		return
	}
	entry.Folder = "版本任务 › 2.5 › 精灵王后传 › 封印之间"
	entry.Purpose += " " + w.sealMaterialHint(e)
}

func (w *World) sealMaterialHint(e *entity) string {
	slot := sealArmourSlot(e)
	var hint string
	switch {
	case slot >= 0 && !sealStoryActive(e):
		hint = "已有灵力护铠，但剧情进度不符，先别挑战。请核对成人礼、找新藏、领玛蕾菲雅与精灵王宠物转生，避免战胜后错过天空之岛。"
	case slot >= data.EquipSlots:
		hint = "护铠还在背包，先穿上再挑战黑暗精灵王（19,20）。"
	case slot >= 0:
		hint = "已穿灵力护铠，可在大厅挑战黑暗精灵王（19,20）。"
	case e.eventDone(123):
		hint = "已领过灵力护铠，请先找回并穿上。"
	default:
		floor, missing := w.sealMissing(e)
		if floor != 0 {
			hint = "还缺" + missing + "。备足回复药，给每种缺少的材料各留一格。到对应层原地遇敌，集齐后返回大厅。"
		} else if w.hasItem(e, sealStone) {
			hint = "带四色原石和四颗宝石找海精灵玛丽娜丝（19,17）换灵力护铠。挑战前请确认剧情进度和穿戴状态。"
		} else {
			hint = "找海精灵玛丽娜丝（19,17）换四色原石，带着它再下四层打宝石。"
		}
	}
	return hint
}

func sealStoryActive(e *entity) bool {
	return e.eventDone(4) && e.eventDone(69) && e.eventDone(70) && e.eventNow(71) && !e.eventDone(71) && !e.eventNow(72) && !e.eventDone(72)
}

func (w *World) sealHuntReady(e *entity) bool {
	return w.sealHuntEligible(e) && !w.belowEncounterHP(e, 65)
}

func (w *World) sealHuntEligible(e *entity) bool {
	if e.floor < 30611 || e.floor > 30619 {
		return false
	}
	a := e.aiActor
	r := a.resident
	if !w.aiActors.adaptiveTraining || a.owner != nil || a.commission.State == "accepted" || e.party != nil || e.bus != nil || e.busy() || e.window != nil ||
		r.returning || r.prepTrip != nil || r.afterSupply != nil || r.script != nil || r.sharedAssist != nil || e.assistTask != nil || w.now().Before(r.nextPetQuest) ||
		!sealStoryActive(e) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: sealHuntQuest}) {
		return false
	}
	if sealArmourSlot(e) < 0 {
		if e.eventDone(123) {
			return false
		}
		// The last drop may fill the bag. The native exchange checks space
		// after consuming the ingredients, so still let the resident return.
		if w.freeBagSlots(e) == 0 {
			if target, _ := w.sealMissing(e); target != 0 {
				return false
			}
		}
	}
	return w.shinzoContactAt(30619, sealMarina) != nil && w.shinzoContactAt(30619, sealKing) != nil
}

func (w *World) stepSealHunt(e *entity) bool {
	r := e.aiActor.resident
	if !w.now().Before(r.intent.Until) || residentSelectedBid(r.intent).Quest != sealHuntQuest || !w.sealHuntReady(e) {
		return false
	}
	if w.advanceSealHunt(e) {
		return true
	}
	r.nextPetQuest = w.now().Add(3 * time.Minute)
	return false
}

func (w *World) advanceSealHunt(e *entity) bool {
	slot := sealArmourSlot(e)
	target := 0
	if slot < 0 {
		target, _ = w.sealMissing(e)
	}
	if e.floor == target {
		if w.game.Battle == nil || w.Rules.EncounterRate <= 0 || w.encounterBlocked(e) {
			return false
		}
		area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || area.Index != 678+target-30611 || area.ProbMax <= 0 || w.residentDownBlocked(e, area.Index) {
			return false
		}
		e.aiActor.goal = fmt.Sprintf("封印之间 · %d层原地收集", target-30610)
		w.assistStationary(e, &e.assist.nextEncounter)
		return true
	}
	if e.floor != 30619 || target != 0 {
		id := w.sealMaterialRoute(e, target)
		d := w.importedAssistRoutes[id]
		if !w.residentSharedAssistProgram(d.program) {
			return false
		}
		return w.startResidentSharedAssist(e, id, d.name)
	}
	contact := sealMarina
	if slot >= 0 {
		contact = sealKing
	}
	n := w.shinzoContactAt(30619, contact)
	if n == nil {
		return false
	}
	if chebyshev(e, n) > 1 {
		x, y := e.x, e.y
		w.walkAIResident(e, aiWaypoint{x: n.x, y: n.y, radius: 1})
		return x != e.x || y != e.y
	}
	step := activities.Step{DialogueType: "exchange", Target: activities.Route{Action: "exchange"}}
	reward := sealStone
	if slot >= 0 {
		if !w.npcEnemyValid(n) || w.npcEnemyBusy(n) {
			return false
		}
		// Equip beside the king and start the fight in this same action.
		// Routine equipment scoring may restore a stronger coat next tick.
		if slot >= data.EquipSlots {
			def := w.game.Items[sealArmour]
			if def == nil || w.canEquip(e, e.inv[slot], w.autoEquipSlot(e, def)) != nil {
				return false
			}
			w.ItemMoveLocked(e, slot)
			if i := sealArmourSlot(e); i < 0 || i >= data.EquipSlots {
				return false
			}
			w.saveAIActor(e)
		}
		if w.belowEncounterHP(e, 65) || w.guardAttackRisk(e, n, n.name) != "" {
			return false
		}
		step.Target.Action = "battle"
	} else {
		if w.hasItem(e, sealStone) {
			reward = sealArmour
		}
		_, block, _, _, ok := w.exSelect(e, n, 0)
		item, _ := data.ArgField(block, "GetItem")
		if !ok || item != fmt.Sprint(reward) {
			return false
		}
	}
	result := e.captureResidentNPC()
	defer func() { e.window = nil; e.residentNPC = nil }()
	w.face(e, n)
	w.talkNPC(e, n)
	for range 12 {
		win := e.window
		if win == nil || win.npc != n.id || result.refused != "" {
			break
		}
		button := activityReply(step, 71, win)
		if button == 0 {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, button, "")
	}
	if slot >= 0 {
		return e.fight != nil
	}
	if !w.hasItem(e, reward) {
		return false
	}
	w.saveAIActor(e)
	return true
}

// sealMaterialRoute is called only between material floors or the hall.
// Descent stops on floor one, so a second climb may still be needed.
func (w *World) sealMaterialRoute(e *entity, target int) string {
	id := sealReturn
	if target != 0 {
		if e.floor > target {
			if e.floor == 30619 || w.importedAssistRoutes[sealDescent].script != nil && w.importedAssistRoutes[sealDescent].script.IncludesFloor(e.floor) {
				id = sealDescent
			}
		} else {
			id = sealClimbs[target-30612]
		}
	}
	return id
}
