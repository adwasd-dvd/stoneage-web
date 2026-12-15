package world

import (
	"fmt"
	"strconv"

	"sa/server/internal/data"
)

const (
	ticketFloor = 7025
	ticketExit  = 7001
)

// NPC_WarpManWindowTalked checks the destination before consuming the first ticket.
func (w *World) admitWithTicket(e *entity, x, y int) bool {
	f := w.game.Floors[ticketFloor]
	if f == nil || x < 0 || y < 0 || x >= f.W || y >= f.H {
		return false
	}
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		it := e.inv[slot]
		if it == nil {
			continue
		}
		def := w.game.Items[it.ID]
		if def != nil && def.UseFunc == "ITEM_timeticket" {
			return w.useTimeTicket(e, slot, def.Argument, true)
		}
	}
	w.sysMsg(e, "请先准备专用门票才可进入。", colorYellow)
	return false
}

// ITEM_timeticketEx extends the existing deadline, including time spent in battle.
func (w *World) useTimeTicket(e *entity, slot int, arg string, entry bool) bool {
	if !entry && e.floor != ticketFloor {
		w.sysMsg(e, "这个地点不可使用。", colorYellow)
		return false
	}
	add, err := strconv.ParseInt(arg, 10, 32)
	if err != nil || add <= 0 {
		return false
	}
	now := w.now().Unix()
	if !entry && e.ticketEnd > now+20 {
		w.sysMsg(e, "时间必须剩下２０秒以内才可使用。", colorYellow)
		return false
	}
	if entry {
		w.sysMsg(e, "自动使用门票。", colorYellow)
	}
	if entry || e.ticketEnd == 0 {
		e.ticketStart, e.ticketEnd = now, now
	}
	e.ticketEnd += add
	left := e.ticketEnd - now
	desc := "还剩下"
	if left <= 0 {
		desc = "还不足"
		left = -left
	}
	w.sysMsg(e, fmt.Sprintf("时间增加%d秒，%s%d分%d秒。", add, desc, left/60, left%60), colorYellow)
	w.useUp(e, slot)
	w.itemsChanged(e)
	return true
}

func (w *World) checkTimeTicket(e *entity) {
	now := w.now().Unix()
	left := e.ticketEnd - now
	if left >= 0 {
		if left < 20 {
			w.sysMsg(e, fmt.Sprintf("时间票剩余时间%d秒。", left), colorYellow)
		}
		return
	}
	if e.fight != nil || e.watch != nil {
		w.sysMsg(e, "时间已到，将於战斗结束时离开。", colorYellow)
		return
	}
	w.sysMsg(e, "时间已到，谢谢光顾。", colorYellow)
	if e.ticketStart > 0 {
		elapsed := now - e.ticketStart
		w.sysMsg(e, fmt.Sprintf("总入场时间%d分%d秒。", elapsed/60, elapsed%60), colorYellow)
	}
	w.warpTo(e, ticketExit, 41, 6)
}
