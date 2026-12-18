package world

import (
	"slices"

	"sa/server/internal/activities"
)

const krakenPlan = "kraken-rescue"
const buckSource = "scipt_plus/new_shuiguai/yuanzhang"

var residentKrakenScript = activities.Script{
	ID: "native-kraken-rescue", Title: "小水怪 · 战后找副园长巴克", Category: "任务",
	Purpose: "91 级起，完成金飞，在第二条路线打败巴克后留一个宠位。领到小水怪即停，交宠前请核对宠位。",
	Code:    [][]string{{"activity", krakenPlan}},
}

func krakenEligible(p *entity) bool {
	return p.kind == "player" && p.char.Level > 90 && p.eventDone(81) && p.eventNow(88) && !p.eventNow(89) && !p.eventDone(89)
}

func krakenKeeper(n *entity) bool {
	if n.npc == nil || n.npc.Floor != 60212 || n.npc.X != 7 || n.npc.Y != 11 {
		return false
	}
	return n.npc.Function == "WarpMan" && slices.Contains(n.npc.Args, "file:add80/eden2/kraken/kraken88_08") ||
		n.npc.Function == "ExChangeMan" && slices.Contains(n.npc.Args, "file:"+buckSource)
}

// The keeper can leave for the holding map after a grant. Reuse that
// same entity for the next eligible visitor, including one already waiting.
func (w *World) returnKrakenKeeper() {
	for _, n := range w.floors[100] {
		if n.x == 0 && n.y == 0 && krakenKeeper(n) {
			w.exMoveNpc(n, 60212, 7, 11)
			return
		}
	}
}
