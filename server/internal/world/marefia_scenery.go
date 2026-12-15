package world

import (
	"fmt"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Only report explicit level-cap steps in ptalk01/06. The second generation
// can visit either of two floors at level 25. PET_Talkfunc remains authoritative.
func (w *World) marefiaScenery(template, level, here int) (floor, next int) {
	if level < 10 || level >= 79 || w.game == nil {
		return
	}
	for _, seg := range strings.Split(w.game.PetTalk[template], "OVER") {
		if !strings.Contains(seg, "EVENTRUN") {
			continue
		}
		cond, _ := data.ArgField(seg, "PET")
		if cond != fmt.Sprintf("LV=%d", level) {
			continue
		}
		dest, _ := data.ArgField(seg, "FLOOR")
		capText, _ := data.ArgField(seg, "LimitLevel")
		if f, n := data.Atoi(dest), data.Atoi(capText); f > 0 && n > level {
			floor, next = f, n
			if f == here {
				return
			}
		}
	}
	return
}

func sceneryAction(next int) string {
	// EVENTRUN7 gives three flowers before applying LimitLevel in both generations.
	prep := ""
	if next == 70 {
		prep = "先留三个道具空位接收三朵花，再"
	}
	return prep + fmt.Sprintf("由主人将 MM 放在面前，点它对话后收回，确认上限升至 %d 级。", next)
}

func sceneryLevel(id string) int {
	switch id {
	case katanSceneryID:
		return 15
	case blueSceneryID:
		return 45
	case mineSceneryID:
		return 70
	case "s2-54d367b8b318":
		return 20
	case "s2-2716f66b1dc2":
		return 25
	case "s2-71c1475a4f0b":
		return 50
	case "s2-4345f718b24f":
		return 55
	case "s2-32c89d275b5a":
		return 30
	case "s2-fd2538a07c3b":
		return 60
	case "s2-8dcb8360e7ed":
		return 65
	case "s2-43befbcd4f6b":
		return 75
	default:
		return kinzoLevel(id)
	}
}

func sceneryTitle(p *activities.Script) string {
	if sceneryLevel(p.ID) != 0 && !strings.HasPrefix(p.Title, "MM · ") {
		return "MM · " + p.Title + " · 到景点"
	}
	return p.Title
}

// A player's chain ending with a sightseeing route still hands the pet back
// to the player. Other stops and explicit training goals keep their own end.
func sceneryEndLevel(p *activities.Script) int {
	if p.Goal != nil {
		return 0
	}
	// Catalog composites may reuse the same road for another purpose
	// (e.g. the preset trip to train pets in Chinui).
	if n := len(p.Segments); n > 0 && strings.HasPrefix(p.ID, assistPlannedPrefix) {
		return sceneryLevel(p.Segments[n-1])
	}
	return sceneryLevel(p.ID)
}

func (w *World) sceneryHandoff(d residentTrainingDestination) string {
	if d.program == nil {
		return ""
	}
	if hint := w.kinzoHandoff(d.program.ID); hint != "" {
		return hint
	}
	level := sceneryEndLevel(d.program)
	if level == 0 {
		return ""
	}
	floor, next := w.marefiaScenery(transPetRebel, level, d.floor)
	if floor != d.floor || next == 0 {
		return ""
	}
	if level == 15 {
		return "一代 MM 达到 15 级上限时在此对话，二代请去奇喀喀（地图 3400）。" + sceneryAction(next)
	}
	if level == 25 {
		return "仅一代 MM 达到 25 级上限时在此对话，二代请去飞龙场（地图 5577 或 5578）。" + sceneryAction(next)
	}
	return fmt.Sprintf("MM 达到 %d 级上限时，%s", level, sceneryAction(next))
}
