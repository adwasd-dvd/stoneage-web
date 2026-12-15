package world

import (
	"slices"
	"strings"

	"sa/server/internal/activities"
)

const toothRoute = "s2-dab87e14ee2a"
const toothPrompt = "请挑战火的守护兽（16,11），胜利传送至深红八楼后点「继续」。"

var toothBattle = &sceneryBattle{
	floor: 30007, approach: activities.Point{16, 10}, point: activities.Point{16, 11},
	name: "火的守护兽", foes: []string{"1239", "1240", "1240", "1241", "1241", "1242", "1243", "1243", "1242", "1242"},
}

// This particular legacy handoff walks through a cleared guard. The native
// guardian instead warps the winner, without clearing the tile.
func toothHandoff(p *activities.Script, pc int) bool {
	if p.ID != toothRoute+"-3" || pc != 123 || len(p.Code) != 130 {
		return false
	}
	tail := [][]string{
		{"walkpos", "16", "10"}, {"walkpos", "16", "11"}, {"pause", "打过NPC后点继续"},
		{"walkpos", "16", "14"}, {"chmap", "17", "14"}, {"waitmap", "30008", "3"}, {"walkpos", "74", "75"}, {"end"},
	}
	return slices.EqualFunc(p.Code[pc-1:], tail, slices.Equal[[]string])
}

func toothGuardian(n *entity) bool {
	if n == nil || n.npc == nil || n.npc.Function != "NPCEnemy" || n.floor != 30007 || n.x != 16 || n.y != 11 || n.name != toothBattle.name {
		return false
	}
	arg := n.npc.Arg
	return strings.Contains(strings.Join(n.npc.Args, "|"), "300/sb_hba7.arg") &&
		!strings.Contains(arg, "NEWNPCENEMY") && !strings.Contains(arg, "steal:") &&
		npcArgNum(arg, "dieact") == 1 && npcArgNum(arg, "warpfl") == 30008 &&
		npcArgNum(arg, "warpx") == 79 && npcArgNum(arg, "warpy") == 77 &&
		slices.Equal(enemyNo(arg, 64), toothBattle.foes)
}

// Match the native party warp, which also carries noncombatants. Check
// both floors so a follower already on the landing tile cannot get credit.
func toothTravelers(p, n *entity) []*entity {
	if p.floor != 30007 || !toothGuardian(n) {
		return nil
	}
	travelers := []*entity{p}
	if p.isLeader() {
		for _, m := range p.party.slots[1:] {
			if m != nil && m.floor == 30007 && m.fight == nil {
				travelers = append(travelers, m)
			}
		}
	}
	return travelers
}

// Only the native win callback can consume the obsolete walk, pause and
// two exit instructions. Keep a paused player paused until they resume.
func finishToothGuard(e *entity) {
	if e.floor != 30008 || e.x != 79 || e.y != 77 {
		return
	}
	if task := e.assistTask; task != nil && (task.state == "paused" || task.state == "running") && task.training != nil {
		t := task.training
		// A paced walk can reach the approach before the task tick
		// consumes it. Never look past a pause, a warp or another floor.
		if r := t.destination.script; r != nil && t.step >= 0 {
			for i := t.step; i+4 < len(r.Steps); i++ {
				step := r.Steps[i]
				if step.Floor != 30007 || step.Action != activities.RouteWalk {
					break
				}
				if step.ToothGuard {
					t.step = i + 4
					break
				}
			}
		}
	}
	if e.aiActor != nil && e.aiActor.resident != nil {
		if run := e.aiActor.resident.script; run != nil && run.toothAssigned && run.bridgeAttempted && toothHandoff(run.script, run.pc) {
			for range 4 {
				run.advance()
			}
		}
	}
}

// Keep the five-minute budget for individual legs and unrelated composites.
func fullToothRoute(p *activities.Script) bool {
	return p.ID == toothRoute && slices.Equal(p.Segments, []string{toothRoute + "-1", toothRoute + "-2", toothRoute + "-3"})
}

func (t *playerAssistTraining) atToothGuard() bool {
	route := t.destination.script
	return route != nil && t.step >= 0 && t.step+4 < len(route.Steps) && route.Steps[t.step].ToothGuard
}
