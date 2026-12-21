package world

import (
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// MM's 65 is the pet's level cap. The second WarpMan checks the owner.
// genout/sikkoku.create and genout/wpm_300_118_171. MONEY:-1 makes the
// PayMsg a refusal, never an alternative way through.
const mmDoorAdvice = "门的洞窟需人物满 80 级并完成成人礼。单人从福村经地图 300（247,222）和（118,171）两处守门人免费通行。"
const mmDoorFree = "LV>79&ENDEV=4"

func (w *World) mmDoorKeeper() *entity {
	step := activities.NativeRouteStep{Floor: 300, At: activities.Point{118, 171}, Action: activities.RouteGate, To: 300}
	n, at, ok := w.script2GateNPC(step, []string{mmDoorFree})
	if !ok || n.name != "守门人" || at != (activities.Point{120, 171}) {
		return nil
	}
	free, _ := data.ArgField(n.npc.Arg, "FREE")
	money, _ := data.ArgField(n.npc.Arg, "MONEY")
	if free != mmDoorFree || money != "-1" {
		return nil
	}
	return n
}

func mmDoorRoute(id string) bool { return id == mmDoor || id == mmDoorFull }

func (w *World) mmDoorBlock(e *entity, id string) string {
	if !mmDoorRoute(id) || e.floor >= 30701 && e.floor <= 30703 || e.floor == 300 && e.y == 171 && e.x >= 119 && e.x <= 121 {
		return ""
	}
	if e.party != nil || !w.passCheck(e, mmDoorFree) {
		return mmDoorAdvice
	}
	if w.mmDoorKeeper() == nil {
		return "请核对门的洞窟第二处守门人和落点，暂勿使用羽毛。"
	}
	return ""
}

// The original walk skips from 117 to 119 and then requests 120, the
// native landing. Keep the source cursor intact. Only the reviewed
// sequence can request a gate, never an arbitrary same-map walk.
func mmDoorMarker(p *activities.Script, pc int) bool {
	if p == nil || !mmDoorRoute(p.ID) || pc < 1 || pc+1 >= len(p.Code) {
		return false
	}
	return slices.Equal(p.Code[pc-1], []string{"walkpos", "117", "171"}) &&
		slices.Equal(p.Code[pc], []string{"walkpos", "119", "171"}) &&
		slices.Equal(p.Code[pc+1], []string{"walkpos", "120", "171"})
}

func mmDoorWalk(d residentTrainingDestination, index int) bool {
	if d.program == nil || !mmDoorRoute(d.program.ID) || d.script == nil || index < 1 || index+1 >= len(d.script.Steps) {
		return false
	}
	for i, x := range []int{117, 119, 120} {
		s := d.script.Steps[index-1+i]
		if s.Floor != 300 || s.Action != activities.RouteWalk || s.At != (activities.Point{x, 171}) {
			return false
		}
	}
	return true
}

func (w *World) passMMDoor(e *entity) bool {
	if e.floor != 300 || e.y != 171 {
		return false
	}
	// A reloaded cursor can already be past the keeper.
	if e.x == 119 || e.x == 120 {
		return true
	}
	if e.x != 117 || e.party != nil || e.window != nil || e.busy() || !w.passCheck(e, mmDoorFree) {
		return false
	}
	keeper := w.mmDoorKeeper()
	if keeper == nil {
		return false
	}
	w.face(e, keeper)
	w.talkNPC(e, keeper)
	win := e.window
	if win == nil || win.npc != keeper.id || win.seq != seqWarpMan || win.buttons != BtnYesNo || win.cost != -1 {
		return false
	}
	w.npcWindowReply(e.id, keeper.id, win.seq, BtnYes, "")
	return e.window == nil && e.floor == 300 && e.x == 120 && e.y == 171
}
