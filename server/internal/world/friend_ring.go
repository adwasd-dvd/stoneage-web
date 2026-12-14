package world

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"sa/server/internal/data"
)

// ITEM_LoverSelectUser stores the other character on this particular ring.
// Character IDs survive renames and distinguish new owners of a reused name.
func (w *World) useFriendRing(e *entity, slot, target int, def *data.ItemDef) {
	it := *e.inv[slot]
	if it.count() != 1 || def.Uses <= 0 || def.Type != data.ItemOther {
		return
	}
	if it.Arg == "" {
		to := w.partyAt(e, target-6)
		if target == 0 || to == e {
			w.sysMsg(e, "不能选择自己使用。", colorYellow)
			return
		}
		if to == nil || to.char.ID <= 0 || w.players[int(to.char.ID)] != to || it.Uses != 0 {
			w.sysMsg(e, "请选择队伍中的其他人物。", colorYellow)
			return
		}
		it.Arg = strconv.FormatInt(to.char.ID, 10)
		it.Uses = def.Uses
		it.Name = def.Name + "(" + to.name + ")"
		e.inv[slot] = &it
		w.itemsChanged(e)
		w.sysMsg(e, "传送对象设定为"+to.name+"。", colorYellow)
		return
	}
	id, err := strconv.ParseInt(it.Arg, 10, 64)
	if target != 0 || err != nil || id <= 0 || id == e.char.ID || it.Uses <= 0 || it.Uses > def.Uses {
		w.sysMsg(e, "戒指的传送对象或次数无效。", colorYellow)
		return
	}
	if w.friendRingBlocked(e) {
		w.sysMsg(e, "你的所在位置无法传送。", colorYellow)
		return
	}
	to := w.players[int(id)]
	if to == nil || to.char.ID != id || to.floor <= 0 {
		w.sysMsg(e, "对象不在此线路或不在线上。", colorYellow)
		return
	}
	floor, x, y, dir := to.floor, to.x, to.y, e.dir
	if f := w.game.Floors[floor]; f == nil || !f.In(x, y) || w.friendRingBlocked(to) {
		w.sysMsg(e, "对象所在地方无法传送。", colorYellow)
		return
	}
	next := *e.inv
	it.Uses--
	if it.Uses == 0 {
		next[slot] = nil
	} else {
		it.Name = def.Name + "(" + to.name + ")"
		it.Memo = fmt.Sprintf("传送至目标对象所在位置，可使用次数剩余%d次。", it.Uses)
		next[slot] = &it
	}
	if e.aiActor == nil {
		items, owner := next.String(), e.char.ID
		ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		defer cancel()
		finished := make(chan error, 1)
		select {
		case w.saves <- func() { finished <- w.db.SaveItemPassage(ctx, owner, items, floor, x, y, dir) }:
			err = <-finished
		case <-ctx.Done():
			err = ctx.Err()
		}
		if err != nil {
			w.sysMsg(e, "无法保存传送位置，尚未扣除次数。", colorYellow)
			return
		}
	}
	// placeOnFloor carries a leader's party, but only the ring user travels.
	w.leaveParty(e, false)
	if it.Uses == 0 {
		w.useUp(e, slot)
	} else {
		e.inv[slot] = &it
	}
	w.placeOnFloor(e, floor, x, y, dir)
	w.itemsChanged(e)
	w.sysMsg(to, e.name+"藉由戒指传送到你身边来。", colorYellow)
	w.sysMsg(e, "藉由戒指传送到"+to.name+"身边。", colorYellow)
	if it.Uses == 0 {
		w.sysMsg(e, "道具 "+def.Name+"消失了。", colorYellow)
	}
}

func (w *World) friendRingBlocked(e *entity) bool {
	// _UNLAW_WARP_FLOOR adds setup.cf entries to checkUnlawWarpFloor.
	switch e.floor {
	case 32021, 8213, 850, 30695, 60034:
		return true
	}
	_, arena := w.warLoginExit(e.floor)
	return arena || w.pendingWarExit(e) || angelTokenWarpBlocked(e.floor)
}
