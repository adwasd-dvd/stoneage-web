package world

import (
	"math"
	"strconv"
	"strings"

	"sa/server/internal/data"
)

// ITEM_useEffectTohelos writes the current leader's work fields, not the
// party or the save. The shipped -80|100 is clamped to zero by item_event.c.
type tohelosEffect struct{ rate, steps int }

func (w *World) useTohelos(e *entity, slot int, def *data.ItemDef) bool {
	if def == nil || def.UseFunc != "ITEM_useEffectTohelos" {
		return false
	}
	a, b, ok := strings.Cut(def.Argument, "|")
	rate, err1 := strconv.ParseInt(a, 10, 32)
	steps, err2 := strconv.ParseInt(b, 10, 32)
	if !ok || err1 != nil || err2 != nil {
		w.sysMsg(e, "道具参数错误，未消耗。", colorYellow)
		return false
	}
	owner := e
	if e.isFollower() {
		owner = e.party.leader()
	}
	owner.tohelos = tohelosEffect{max(0, int(rate)), max(0, int(steps))}
	e.inv[slot] = nil // C removes the entire source slot.
	e.char.Items = e.inv.String()
	w.sendInventory(e)
	w.saveProgress(e)
	note := ""
	if rate <= 0 || steps <= 1 {
		note = "遇敌率修正为零。"
	}
	w.sysMsg(e, "抓到了"+def.Name+"。"+note, colorWhite)
	if owner != e {
		w.sysMsg(owner, e.name+" 抓到了 "+def.Name+"。"+note, colorWhite)
	}
	return true
}

func (w *World) stepTohelos(e *entity) {
	if e.tohelos.steps <= 0 {
		return
	}
	e.tohelos.steps--
	if e.tohelos.steps == 0 {
		e.tohelos = tohelosEffect{}
		w.sysMsg(e, "道具的效力已到。", colorWhite)
	}
}

// ENCOUNT_getEncountPercentMin/Max adjust the bounds before clamping CEP.
func (t tohelosEffect) bound(base int) int {
	if t.steps <= 0 {
		return base
	}
	return int(min(100., max(0., math.Ceil(float64(base)*((100+float64(t.rate))/100)))))
}
