package world

import (
	"slices"
	"strings"

	"sa/server/internal/data"
)

// The seventh-floor spring is a password shop. Keep it out of the
// ordinary shop search and use the same one-bottle order as the visitor.
func (w *World) buyAbuWater(e *entity, maxMP int) bool {
	a := e.aiActor
	r := a.resident
	if e.floor != 10007 || !w.aiActors.adaptiveTraining || e.busy() || e.window != nil || e.party != nil || e.bus != nil || e.assistTask != nil ||
		a.owner != nil || a.commission.State == "accepted" || a.sparring || r.script != nil || r.sharedAssist != nil || r.returning || r.scriptCheckpoint != nil ||
		r.clinicVisited || r.afterSupply != nil || r.prepTrip != nil || r.defeats > 0 || w.residentTripCommitment(e) != "" {
		return false
	}
	const water, price = 2400, 100
	if e.char.MP < 0 || e.char.MP*2 >= maxMP || !w.residentHasHealingSpirit(e) || w.freeBagSlots(e) < 8 ||
		w.residentDiscretionaryGold(e)/8 < price || w.hasItem(e, water) || w.energyShortfall(e, maxMP-e.char.MP) <= 0 {
		return false
	}
	for _, n := range w.floors[e.floor] {
		if n.npc == nil || n.npc.Function != "ItemShop" || n.hidden() || n.x != 38 || n.y != 24 || chebyshev(e, n) > 1 ||
			!slices.Contains(n.npc.Args, "file:genout/ss_10007_38_24") {
			continue
		}
		const password = "给我力量吧神圣之水啊发出耀眼的光芒吧"
		if word, ok := data.ArgField(n.npc.Arg, "buy_msg"); !ok || word != password || !strings.Contains(n.npc.Arg, "EVENT") || strings.Contains(n.npc.Arg, "LIMITSHOP") {
			return false
		}
		goods := w.buyerShopGoods(e, n)
		if len(goods) != 1 {
			return false
		}
		g := goods[0]
		if !isEnergyRecovery(g.def) || g.def.ID != water || g.def.DropAtLogout || argNum(g.def.Argument, "气", 0) != 100 || g.price != price || g.fame > 0 {
			return false
		}
		w.face(e, n)
		w.shopTalk(e, n, password)
		if win := e.window; win == nil || win.kind != "shop" || win.npc != n.id || win.seq != seqShopBuy {
			return false
		}
		w.npcWindowReply(e.id, n.id, seqShopBuy, 0, "1|1")
		if win := e.window; win != nil && win.kind == "shop" && win.npc == n.id {
			w.dismissWindow(e)
		}
		if !w.hasItem(e, water) {
			return false
		}
		w.recordAIProfile(a, "supply", "气力不足，在阿布之泉花 100 石币买了一份阿布的水")
		w.saveAIActor(e)
		return true
	}
	return false
}
