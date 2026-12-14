package world

import (
	"slices"
	"strconv"

	"sa/server/internal/activities"
)

const mineSceneryID = "mm-mine-70"
const mineOutsideID = "s2-cef88f7328b6"

// Never extend the original in place: its saved cursor ends outside the mine.
// Some map tables have multiple exits at 444,494. Follow the one the server
// actually loaded, then validate all exits and the original sightseeing point.
func (w *World) withMineScenery(programs []*activities.Script) []*activities.Script {
	var road *activities.Script
	for _, p := range programs {
		if p.ID == mineSceneryID || slices.Contains(p.Aliases, mineSceneryID) {
			return programs
		}
		if p.ID == mineOutsideID {
			road = p
		}
	}
	if w.game == nil || road == nil || road.Unavailable != "" || road.Floor != 5000 || road.Contract == nil ||
		road.Contract.Produces.At == nil || road.Contract.Produces.At.Floor != 300 ||
		road.Contract.Produces.At.Anchor != (activities.Point{444, 495}) || len(road.Code) == 0 || scriptArg(road.Code[len(road.Code)-1], 0) != "end" {
		return programs
	}
	entry, ok := w.game.WarpAt(300, 444, 494)
	if !ok || entry.Free != "" || (entry.ToFloor != 31205 && entry.ToFloor != 31201) {
		return programs
	}
	p := *road
	p.ID, p.Aliases, p.SourceLines = mineSceneryID, nil, nil
	p.Title = "MM · 70级（福村到没落矿坑一层） · 到景点"
	p.Purpose = "从福村出发，经矿坑入口到一层景点。"
	p.Code = slices.Clone(road.Code[:len(road.Code)-1])
	exit := func(x, y, to int) {
		p.Code = append(p.Code, []string{"chmap", strconv.Itoa(x), strconv.Itoa(y)}, []string{"waitmap", strconv.Itoa(to), "3"})
	}
	exit(444, 494, entry.ToFloor)
	if entry.ToFloor == 31205 {
		p.Purpose = "从福村进矿坑五层，逐层走回一层景点。四层遇到走失的格鲁西斯时需挑战，打赢后继续。"
		exit(0, 14, 31204)
		p.Code = append(p.Code, []string{"walkpos", "45", "27"}, []string{"walkpos", "44", "27"})
		exit(10, 3, 31203)
		exit(44, 43, 31202)
		exit(36, 5, 31201)
	}
	p.Code = append(p.Code, []string{"walkpos", "23", "40"}, []string{"end"})
	c := *road.Contract
	c.Status, c.Evidence = activities.ContractPending, "带MM看风景 70 级，按现服固定出口接续。"
	c.Produces.At = &activities.ContractPlace{Floor: 31201, Anchor: activities.Point{23, 40}}
	p.Contract = &c
	route, err := w.compileScript2Route(&p, nil)
	if err != nil || route.Destination.Floor != 31201 || route.Destination.At != c.Produces.At.Anchor {
		return programs
	}
	return append(programs, &p)
}

const minePrompt = "与走失的格鲁西斯（44，27）对话并挑战。打赢后点继续。"
const mineWait = "格鲁西斯仍在挡路，请检查战宠和补给后再进矿坑。"

func (w *World) mineGuard(e *entity, point activities.Point) *entity {
	if e.floor != 31204 || point != (activities.Point{44, 27}) {
		return nil
	}
	for _, n := range w.floors[e.floor] {
		if n.x == 44 && n.y == 27 && !n.hidden() && n.npc != nil && n.npc.Function == "NPCEnemy" && n.name == "走失的格鲁西斯" {
			return n
		}
	}
	return nil
}

// The guard is a compulsory battle along this branch. Check the active
// battle pet, not the capped MM in the passenger slot.
func (w *World) mineBattleReady(e *entity) bool {
	foe := w.game.Battle.Enemies[1003]
	return foe != nil && e.char.Level >= foe.LvMax && w.residentReadyForDangerRetry(e)
}

// Never advance the walk until native victory actually clears the tile.
func (w *World) tryMineChallenge(e, guard *entity, attempted *bool) bool {
	if *attempted || e.x != 45 || e.y != 27 || e.aiActor == nil || e.aiActor.resident == nil || e.aiActor.owner != nil || e.party != nil || e.busy() || e.window != nil || !w.mineBattleReady(e) || npcArgNum(guard.npc.Arg, "enemyno") != 1003 || npcArgNum(guard.npc.Arg, "dieact") != 0 {
		return false
	}
	*attempted = true
	w.face(e, guard)
	w.npcEnemyTalk(e, guard)
	if win := e.window; win != nil && win.npc == guard.id && win.seq == seqNpcEnemyStart {
		e.window = nil
		w.npcEnemyReply(e, guard, win, BtnYes, "")
	}
	return e.fight != nil
}
