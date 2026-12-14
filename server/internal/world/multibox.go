package world

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"sa/server/internal/data"
)

// ITEM_GetMultiItem. Resolve the complete reward list before altering the
// bag. Do not interpret unknown tokens (including *id) as item zero.
func (w *World) multiBoxRewards(arg string) ([]*data.ItemDef, bool) {
	return w.boxRewards(arg, 10, true)
}

// Random gifts have a separate cap and no starred marker. Repeated IDs
// are separate chances and must stay in the original order.
func (w *World) boxRewards(arg string, limit int, allowMarker bool) ([]*data.ItemDef, bool) {
	fields := strings.Split(arg, "|")
	n, err := strconv.Atoi(fields[0])
	if err != nil || n <= 0 {
		return nil, false
	}
	n = min(n, limit)
	if len(fields) <= n {
		return nil, false
	}
	ids := fields[1 : n+1]
	// #829: the shipped packs count a starred duplicate as a field,
	// but only the unstarred entries are rewards (including repeats).
	if marker, ok := strings.CutPrefix(ids[0], "*"); ok && allowMarker {
		ids = ids[1:]
		if !slices.Contains(ids, marker) {
			return nil, false
		}
	}
	rewards := make([]*data.ItemDef, 0, len(ids))
	for _, field := range ids {
		id, err := strconv.ParseUint(field, 10, 31)
		if err != nil || id == 0 {
			return nil, false
		}
		d := w.game.Items[int(id)]
		if d == nil {
			return nil, false
		}
		rewards = append(rewards, d)
	}
	return rewards, true
}

func (w *World) useMultiBox(e *entity, slot int, def *data.ItemDef) {
	rewards, ok := w.multiBoxRewards(def.Argument)
	if !ok {
		w.sysMsg(e, "礼包内容无法确认，未消耗。", colorYellow)
		return
	}
	box := e.inv[slot]
	free := w.freeBagSlots(e)
	if box.count() == 1 {
		free++
	}
	if free < len(rewards) {
		w.sysMsg(e, fmt.Sprintf("盒子里有%d件物品，你的物品栏位不足。", len(rewards)), colorYellow)
		return
	}
	// Stage one deletion and one new slot per reward, including duplicates.
	next := *e.inv
	if box.count() == 1 {
		next[slot] = nil
	} else {
		rest := *box
		rest.Pile = box.count() - 1
		next[slot] = &rest
	}
	names := make([]string, 0, len(rewards))
	for _, reward := range rewards {
		if w.addItem(&next, w.newItem(reward)) < 0 {
			return
		}
		names = append(names, reward.Name)
	}
	*e.inv = next
	w.itemsChanged(e)
	w.sysMsg(e, "获得物品:|"+strings.Join(names, "|")+"|", colorYellow)
}
