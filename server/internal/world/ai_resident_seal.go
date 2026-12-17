package world

import (
	"time"

	"sa/server/internal/proto"
)

const sealQuest = "king-seal-approach"
const sealPhrase = "地为界水为凭火为引风为信"

var sealContacts = map[int]shinzoContact{
	40:    {10, 9, "", "WarpMan", "file:king/event69_9", "5188bc9d24bae90f3d12feba9f076167bcd273ffec50014efb77cfe51c5e2ec9"},
	30620: {21, 15, "地精灵玛蕾菲雅", "WarpMan", "file:king/event69_10", "2ecbaa4389d42eee2d9e3f3782fb6dcbc2d74ef9ae51e943b56f3efd1722fcf5"},
}

func describeSealWalk(e *entity, entry *proto.AssistScript) {
	switch entry.ID {
	case sealFord, sealTunnel:
		entry.Title = "封印之间 · ① 福村直达暗语水池"
		if entry.ID == sealTunnel {
			entry.Title = "封印之间 · ① 海底通道中途续走到水池"
		}
		entry.Purpose = "仅带路，途中不买羽毛。到水池旁离队，面向水池（10,9），在附近频道说「" + sealPhrase + "」。"
		if !e.eventNow(71) && !e.eventDone(71) {
			entry.Purpose += " 首次进入前先完成成人礼、找新藏、领玛蕾菲雅和精灵王宠物转生。"
		}
	case sealEntrance:
		entry.Title = "封印之间 · ② 入口迷宫到地精灵所在层"
		entry.Purpose = "仅带路，到站后单人找地精灵（21,15）。"
		if e.eventNow(72) || e.eventDone(72) {
			entry.Purpose += " 你已进入后续剧情，留意天空之岛分支。"
		} else {
			entry.Purpose += " 确认是十年前的地震再进大厅。"
		}
	case sealDescent, sealReturn:
	default:
		return
	}
	entry.Folder = "版本任务 › 2.5 › 精灵王后传 › 封印之间"
}

func (w *World) sealApproachReady(e *entity) bool {
	switch e.floor {
	case 5000, 31301, 40, 30620, 30621, 30622, 30623, 30624, 30625, 30626, 30627, 30628:
	default:
		return false
	}
	a := e.aiActor
	r := a.resident
	if !w.aiActors.adaptiveTraining || a.owner != nil || a.commission.State == "accepted" || e.party != nil || e.bus != nil || e.busy() || e.window != nil ||
		r.returning || r.prepTrip != nil || r.afterSupply != nil || r.script != nil || r.sharedAssist != nil || e.assistTask != nil || w.now().Before(r.nextPetQuest) || w.belowEncounterHP(e, 65) ||
		!e.eventDone(4) || !e.eventDone(69) || !e.eventDone(70) || !e.eventNow(71) || e.eventDone(71) || e.eventNow(72) || e.eventDone(72) ||
		w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: sealQuest}) {
		return false
	}
	for f, c := range sealContacts {
		if w.shinzoContactAt(f, c) == nil {
			return false
		}
	}
	for _, id := range []string{sealFord, sealTunnel, sealEntrance} {
		d := w.importedAssistRoutes[id]
		if !w.residentSharedAssistProgram(d.program) {
			return false
		}
		if id == sealEntrance && (d.floor != 30620 || d.anchor.x != 34 || d.anchor.y != 20) || id != sealEntrance && (d.floor != 40 || d.anchor.x != 9 || d.anchor.y != 10) {
			return false
		}
	}
	return true
}

func (w *World) stepSealApproach(e *entity) bool {
	r := e.aiActor.resident
	if !w.now().Before(r.intent.Until) || residentSelectedBid(r.intent).Quest != sealQuest || !w.sealApproachReady(e) {
		return false
	}
	if w.advanceSealApproach(e) {
		return true
	}
	r.nextPetQuest = w.now().Add(3 * time.Minute)
	return false
}

func sealApproachRoute(e *entity) string {
	var id string
	switch e.floor {
	case 5000:
		id = sealFord
	case 31301:
		id = sealTunnel
	case 30621, 30622, 30623, 30624, 30625, 30626, 30627, 30628:
		id = sealEntrance
	}
	return id
}

func (w *World) advanceSealApproach(e *entity) bool {
	if id := sealApproachRoute(e); id != "" {
		return w.startResidentSharedAssist(e, id, w.importedAssistRoutes[id].name)
	}
	n := w.shinzoContactAt(e.floor, sealContacts[e.floor])
	if n == nil {
		return false
	}
	if chebyshev(e, n) > 1 {
		x, y := e.x, e.y
		w.walkAIResident(e, aiWaypoint{x: n.x, y: n.y, radius: 1})
		return x != e.x || y != e.y
	}
	w.face(e, n)
	if e.floor == 40 {
		w.warpmanTalk(e, n, sealPhrase)
		return e.floor == 30621
	}
	w.talkNPC(e, n)
	win := e.window
	if win == nil || win.npc != n.id || win.seq != seqNewWarpMan || win.cost != -1 || win.buttons != BtnYesNo || win.event != 4 {
		e.window = nil
		return false
	}
	w.npcWindowReply(e.id, n.id, win.seq, BtnYes, "")
	return e.floor == 30619
}

// A three-tile spawn can land across a wall in the seal maze. When the
// saved tile is a portal or occupied, allow only one legal step away.
func (w *World) resumeSealResident(p *aiActorProfile) bool {
	c := p.char
	if (c.Floor < 30611 || c.Floor > 30628) && c.Floor != 31301 && c.Floor != 40 {
		return false
	}
	if !hasFlag(c.NowEvents, 71) || hasFlag(c.EndEvents, 71) || hasFlag(c.NowEvents, 72) || hasFlag(c.EndEvents, 72) {
		return false
	}
	floor := w.game.Floors[c.Floor]
	if floor == nil || !w.game.Tiles.Walkable(floor, c.X, c.Y) || w.aiWalkable(c.Floor, c.X, c.Y) {
		return false
	}
	for _, move := range MOVE {
		x, y := c.X+move[0], c.Y+move[1]
		if w.aiWalkable(c.Floor, x, y) {
			w.placeAIActor(p, c.Floor, x, y)
			break
		}
	}
	// If all neighbors are blocked, the roster retries after nextStep.
	return true
}
