package world

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

const (
	seqItemDepotMenu = 311
	seqItemDepotAdd  = 312
	seqItemDepotGet  = 313
	itemDepotSlots   = 50 // CHAR_MAXDEPOTITEMHAVE in the reference build (_ATTESTAION_ID=1).
)

func (w *World) itemDepotMenu(p, n *entity) {
	w.sendWindow(p, n, "select", BtnCancel, seqItemDepotMenu,
		"3\n\n          使用道具仓库\n\n          ＜存放道具＞\n          ＜取回道具＞")
}

func (w *World) loadItemDepot(p *entity) (string, []*Item, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	raw, err := w.db.GetItemDepot(ctx, p.char.AccountID)
	if err != nil || raw == "" {
		return raw, nil, err
	}
	var items []*Item
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return "", nil, err
	}
	if len(items) > itemDepotSlots || slices.Contains(items, nil) {
		return "", nil, errors.New("道具仓库资料无效")
	}
	return raw, items, nil
}

func (w *World) itemDepotReply(p, n *entity, win *npcWindow, sel int) {
	if sel == 0 {
		if win.seq == seqItemDepotMenu {
			w.poolShopMenu(p, n)
		} else {
			w.itemDepotMenu(p, n)
		}
		return
	}
	raw, items, err := w.loadItemDepot(p)
	if err != nil {
		w.log.Warn("读取道具仓库失败", "error", err)
		w.sysMsg(p, "道具仓库资料读取失败！", colorYellow)
		w.itemDepotMenu(p, n)
		return
	}
	if win.seq == seqItemDepotMenu {
		switch sel {
		case 1:
			if len(items) == itemDepotSlots {
				w.sysMsg(p, "仓库已满！", colorYellow)
				w.itemDepotMenu(p, n)
				return
			}
			w.itemStorageList(p, n, false, items, itemDepotSlots, seqItemDepotAdd)
		case 2:
			if w.freeBagSlots(p) == 0 {
				w.sysMsg(p, "身上道具栏位已满！", colorYellow)
				w.itemDepotMenu(p, n)
				return
			}
			w.itemStorageList(p, n, true, items, itemDepotSlots, seqItemDepotGet)
		default:
			return
		}
		p.window.depotState = raw
		if sel == 1 {
			p.window.depotBag = p.inv.String()
		}
		return
	}

	if win.depotState != raw || win.seq == seqItemDepotAdd && win.depotBag != p.inv.String() {
		w.sysMsg(p, "道具或仓库已变更，请重新选择。", colorYellow)
		w.itemDepotMenu(p, n)
		return
	}
	bag, gold := *p.inv, p.char.Gold
	idx := sel - 1
	if win.seq == seqItemDepotAdd {
		cost := poolCost(n.npc.Arg)
		switch {
		case len(items) == itemDepotSlots:
			w.sysMsg(p, "仓库已满！", colorYellow)
		case idx < data.EquipSlots || idx >= len(bag) || bag[idx] == nil || !poolable(w.game.Items[bag[idx].ID]):
			w.sysMsg(p, "这件道具无法存入公共仓库。", colorYellow)
		case gold < cost:
			w.sysMsg(p, poolMsg(n.npc.Arg, "stone_msg", "钱不够喔!"), colorYellow)
		default:
			items = append(items, bag[idx])
			bag[idx] = nil
			w.commitItemDepot(p, bag, gold-cost, raw, items)
		}
	} else if idx >= 0 && idx < len(items) && w.game.Items[items[idx].ID] != nil {
		if slot := slices.Index(bag[data.EquipSlots:], nil); slot >= 0 {
			bag[data.EquipSlots+slot] = items[idx]
			w.commitItemDepot(p, bag, gold, raw, slices.Delete(items, idx, idx+1))
		} else {
			w.sysMsg(p, "身上道具栏位已满！", colorYellow)
		}
	} else {
		w.sysMsg(p, "取出道具失败，请稍后再试！", colorYellow)
	}
	w.itemDepotMenu(p, n)
}

func (w *World) commitItemDepot(p *entity, bag inventory, gold int, before string, items []*Item) {
	after, err := json.Marshal(items)
	if err != nil {
		w.sysMsg(p, "道具仓库资料存档失败！", colorYellow)
		return
	}
	c := p.char
	c.Gold, c.Items = gold, bag.String()
	finished := make(chan error, 1)
	w.saves <- func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		finished <- w.db.CommitItemDepot(ctx, c, before, string(after))
	}
	if err := <-finished; err != nil {
		if errors.Is(err, store.ErrExists) {
			w.sysMsg(p, "道具仓库已变更，请重新选择。", colorYellow)
			return
		}
		w.log.Warn("保存道具仓库失败", "error", err)
		w.sysMsg(p, "道具仓库资料存档失败！", colorYellow)
		return
	}
	*p.inv, p.char.Gold, p.char.Items = bag, c.Gold, c.Items
	w.sendInventory(p)
}
