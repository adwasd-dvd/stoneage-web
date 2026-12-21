package world

import (
	"fmt"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	darkChainID                     = "native-dark-rebirth"
	darkChainTitle                  = "漆黑洞穴连做 · 守护兽到精灵王"
	darkConsent    assistTaskReason = "confirm_rebirth"
)

func missingDarkGuardians(e *entity) []string {
	var missing []string
	for i, kind := range transGuardians {
		if e.char.Trans != i && e.char.Trans != len(transGuardians) {
			continue
		}
		if transFindPet(e, func(p *Pet) bool { return p.TempNo == kind }) < 0 {
			missing = append(missing, [...]string{"地", "水", "火", "风"}[i])
		}
	}
	return missing
}

func guardianSpaceHint(e *entity, need int) string {
	if extra := need - e.pets.freeCount(); extra > 0 {
		return fmt.Sprintf("请再腾出 %d 个宠物空位，可先寄存暂时不用的宠物。", extra)
	}
	return ""
}

func (w *World) darkChainEntry(e *entity) proto.AssistScript {
	entry := proto.AssistScript{ID: darkChainID, Title: darkChainTitle, Category: "转生", Native: true,
		Purpose: "四洞完成后，从四大村、福尔德村、达那村或洞内接续。守护兽由你抓，交宠转生前再次确认。",
		Steps:   []string{"四大村用福尔德羽毛，或从吉鲁岛西侧入洞", "缺守护兽时在 8 楼暂停，错过可在 12 楼补抓", "走迷宫、挑战两场首领，最终守门人前离队", "核对交付宠物，确认后与精灵王对话并回村"}}
	if slot := characterRebirthMarefiaSlot(e); slot >= 0 {
		entry.Reason = w.characterRebirthMarefiaHint(e, slot)
		return entry
	}
	if missing := missingDarkGuardians(e); len(missing) > 0 {
		entry.Purpose += fmt.Sprintf(" 本次缺%s守护兽，建议留 %d 个宠物空位（当前 %d 个）。", strings.Join(missing, "、"), len(missing), e.pets.freeCount()) + guardianSpaceHint(e, len(missing))
	}
	if e.char.Trans < transMax && w.rebirthCaveRequirement(e) == "" && e.floor != 5000 && w.playerAtCaveDeparture(e) && !noWarpFloors[e.floor] {
		entry.Purpose += " " + w.darkDepartureHint(e)
		entry.Ticket = "前往" + w.assistFloorName(5000) + "的精灵羽毛（消耗 1 张）"
	}
	return entry
}

func guardianStop(e *entity) string {
	if e.floor != 32008 && (e.floor < 32012 || e.floor > spiritKingFloor) {
		return ""
	}
	missing := missingDarkGuardians(e)
	if len(missing) == 0 || characterRebirthMarefiaSlot(e) >= 0 {
		return ""
	}
	hint := fmt.Sprintf("还缺%s守护兽，需 %d 个宠物空位（当前 %d 个）。", strings.Join(missing, "、"), len(missing), e.pets.freeCount()) + guardianSpaceHint(e, len(missing))
	if e.floor > 32012 {
		return hint + "请回漆黑 12 楼补抓或取回后继续。"
	}
	return hint + "请在本层手动遇敌抓捕，带齐后点继续。"
}

// Only consume a single approval on the tick that opens the native dialogue.
// Recheck identity as well as the text: two pets can have identical names.
func (w *World) confirmDarkRebirth(e *entity, task *playerAssistTask) bool {
	r := task.rebirth
	prompt := w.playerAssistRebirthEntry(e).Rebirth
	pets := characterRebirthPets(e)
	if prompt != "" && prompt == r.approval && slices.Equal(pets, r.pets) {
		return true
	}
	r.pets = pets
	w.pausePlayerAssistTaskFor(e, darkConsent, prompt)
	return false
}

// Danna and Forde cross different mountain passages before joining the same
// westbound trail. On Giiru, only take the eastern entrance if reachable.
func (w *World) darkDannaLeg(e *entity) (activities.Route, bool) {
	var x, y, to int
	switch e.floor {
	case 5106:
		x, y, to = 17, 49, 5100
	case 5100:
		x, y, to = 50, 38, 300
	case 300:
		goal := aiWaypoint{x: 398, y: 183, exitFloor: 30201}
		if !goal.reached(e.x, e.y) && len(w.aiResidentPath(e, goal)) == 0 {
			return activities.Route{}, false
		}
		x, y, to = 398, 183, 30201
	case 30201, 30202:
		x, y, to = 11, 2, e.floor+1
	case 30203:
		x, y, to = 50, 65, 30204
	case 30204:
		x, y, to = 13, 6, 30205
	case 30205:
		x, y, to = 10, 4, 300
	default:
		return activities.Route{}, false
	}
	return activities.Route{Floor: e.floor, At: activities.Point{x, y}, To: to, Action: "walk"}, true
}
