package world

import (
	"cmp"
	"encoding/json"
	"strings"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// 寄放道具的店（npc_poolitemshop.c）：选单 → 寄放的清单（身上的道具，每件收 cost 石币）
// 或取回的清单（寄放中的道具）。寄放中的道具存在 characters.pool（最多 CHAR_MAXPOOLITEMHAVE 件）。
// 回传照原版：寄放是"格位 + 1"，取回是"第几件"，"0" 回选单。

// 窗口编号（CHAR_WINDOWTYPE_POOLITEMSHOP_*）
const (
	seqPoolStart     = 290
	seqPoolPool      = 291
	seqPoolDraw      = 292
	seqPoolFull      = 293
	seqPoolItemFull  = 294
	maxPoolItems     = 30  // _ADD_POOL_ITEM
	defaultPoolCost  = 200 // NPC_POOLITEMSHOP_DEFAULT_COST
	poolShopMenuText = "3\n\n            欢迎光临\n\n          ＜寄放道具＞\n          ＜取回道具＞\n\n\n          ＜  离开  ＞"
)

func parsePool(s string) []*Item {
	var list []*Item
	if s != "" {
		json.Unmarshal([]byte(s), &list)
	}
	return list
}

func poolString(list []*Item) string {
	if len(list) == 0 {
		return ""
	}
	b, _ := json.Marshal(list)
	return string(b)
}

// poolMsg 是 NPC_PoolItemShop_getMsg_noarg：参数没写时用原版的预设文字。
func poolMsg(arg, key, def string) string {
	if v, ok := data.ArgField(arg, key); ok {
		return npcText(v)
	}
	return def
}

func poolCost(arg string) int {
	if v, ok := data.ArgField(arg, "cost"); ok {
		if cost := data.Atoi(v); cost >= 0 {
			return cost
		}
	}
	return defaultPoolCost
}

// poolShopOpen 是 NPC_PoolItemShopTalked：面对面 2 格内或站在旁边，显示选单。
func (w *World) poolShopOpen(p, n *entity) {
	if !faceToFace(n, p, 2) && max(abs(n.x-p.x), abs(n.y-p.y)) > 1 {
		return
	}
	w.poolShopMenu(p, n)
}

func (w *World) poolShopMenu(p, n *entity) {
	text := poolShopMenuText
	if p.char.AccountID > 0 && p.aiActor == nil {
		text = strings.Replace(text, "＜取回道具＞\n", "＜取回道具＞\n          ＜使用仓库＞\n", 1)
	}
	w.sendWindow(p, n, "select", 0, seqPoolStart, text)
}

// poolable：登出消失、丢弃消失、不能宠物邮寄的道具不能寄放（poolflg）。
func poolable(def *data.ItemDef) bool {
	return def != nil && !def.DropAtLogout && !def.VanishDrop && def.CanPetMail
}

// CHAR_getCharPoolItemIndexElement unlocks four slots per reincarnation.
func itemPoolLimit(p *entity) int {
	return min(maxPoolItems, itemBaseSlots+itemTransSlots*max(0, p.char.Trans))
}

func (w *World) freeBagSlots(p *entity) int {
	n := 0
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if p.inv[i] == nil {
			n++
		}
	}
	return n
}

// poolList 是 printWindow_Pool（寄放）/ printWindow_Draw（取回）。
func (w *World) poolList(p, n *entity, draw bool) {
	seq := seqPoolPool
	if draw {
		seq = seqPoolDraw
	}
	w.itemStorageList(p, n, draw, parsePool(p.char.Pool), itemPoolLimit(p), seq)
}

func (w *World) itemStorageList(p, n *entity, draw bool, pool []*Item, limit, seq int) {
	arg := n.npc.Arg
	m := &proto.ShopWindow{Seq: seq, Mode: "pool", Title: n.name, Msg: poolMsg(arg, "main_msg", "欢迎"),
		Main: poolMsg(arg, "pool_main", "要寄放什麽呢"), Full: poolMsg(arg, "poolfull_msg", "超过的无法处理喔"),
		Realy: poolMsg(arg, "realy_msg", "真的要那个吗"), Stone: poolMsg(arg, "stone_msg", "钱不够喔!"),
		Rest: max(0, limit-len(pool))}
	if draw {
		m.Mode, m.Main = "draw", poolMsg(arg, "draw_main", "要领养什麽呢")
		m.Full, m.Rest = poolMsg(arg, "itemfull_msg", "项目有很多"), w.freeBagSlots(p)
		for i, it := range pool {
			def := w.game.Items[it.ID]
			if def == nil {
				continue
			}
			m.Items = append(m.Items, proto.ShopItem{Name: cmp.Or(it.Name, def.Name), Level: def.Level, Price: def.Cost, Image: def.Image,
				Info: cmp.Or(it.Memo, def.Memo), Slot: i + 1, Pile: it.count(), Fame: -1})
		}
	} else {
		cost := poolCost(arg)
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			it := p.inv[i]
			if it == nil {
				continue
			}
			def := w.game.Items[it.ID]
			if def == nil {
				continue
			}
			m.Items = append(m.Items, proto.ShopItem{Name: cmp.Or(it.Name, def.Name), Level: def.Level, Price: cost, Image: def.Image,
				Info: cmp.Or(it.Memo, def.Memo), Sealed: !poolable(def), Slot: i + 1, Pile: it.count(), Fame: -1})
		}
	}
	w.sendShop(p, n, m)
}

// poolShopReply 是 NPC_PoolItemShopWindowTalked。
func (w *World) poolShopReply(p, n *entity, win *npcWindow, sel string) {
	pool := parsePool(p.char.Pool)
	switch win.seq {
	case seqPoolStart:
		switch data.Atoi(sel) {
		case 1:
			if len(pool) < itemPoolLimit(p) {
				w.poolList(p, n, false)
			} else {
				w.sendWindow(p, n, "message", BtnOK, seqPoolFull, "\n\n    超过的无法处理喔")
			}
		case 2:
			if w.freeBagSlots(p) > 0 {
				w.poolList(p, n, true)
			} else {
				w.sendWindow(p, n, "message", BtnOK, seqPoolItemFull, "\n\n    道具不是已经满了吗")
			}
		case 3:
			if p.char.AccountID > 0 && p.aiActor == nil {
				w.itemDepotMenu(p, n)
			}
		}
	case seqPoolPool, seqPoolDraw:
		k := data.Atoi(sel)
		if k == 0 {
			w.poolShopMenu(p, n)
			return
		}
		if win.seq == seqPoolPool {
			if refusal := w.poolItem(p, n, k-1, pool); refusal != "" {
				w.sysMsg(p, refusal, colorYellow)
			}
		} else if !w.drawItem(p, k-1, pool) && w.freeBagSlots(p) == 0 {
			w.sysMsg(p, poolMsg(n.npc.Arg, "itemfull_msg", "道具不是已经满了吗"), colorYellow)
		}
		w.poolList(p, n, win.seq == seqPoolDraw)
	case seqPoolFull, seqPoolItemFull:
		w.poolShopMenu(p, n)
	case seqItemDepotMenu, seqItemDepotAdd, seqItemDepotGet:
		if p.char.AccountID > 0 && p.aiActor == nil {
			w.itemDepotReply(p, n, win, data.Atoi(sel))
		}
	}
}

// poolItem 是 NPC_PoolItemShop_PoolItem：把道具栏 slot 的道具放进寄放，收 cost 石币。
// 原版不检查身上的钱（客户端挡），这里钱不够就不收。
func (w *World) poolItem(p, n *entity, slot int, pool []*Item) string {
	if len(pool) >= itemPoolLimit(p) {
		return poolMsg(n.npc.Arg, "poolfull_msg", "超过的无法处理喔")
	}
	if slot < data.EquipSlots || slot >= data.ItemSlots || p.inv[slot] == nil ||
		!poolable(w.game.Items[p.inv[slot].ID]) {
		return "这件道具无法寄放。"
	}
	cost := poolCost(n.npc.Arg)
	if p.char.Gold < cost {
		return poolMsg(n.npc.Arg, "stone_msg", "钱不够喔!")
	}
	p.noteResidentGold("道具寄放")
	p.char.Gold -= cost
	p.char.Pool = poolString(append(pool, p.inv[slot]))
	p.inv[slot] = nil
	w.itemsChanged(p)
	return ""
}

// drawItem 是 NPC_PoolItemShop_DrawItem：取回第 k 件放进第一个空格，后面的往前补。
func (w *World) drawItem(p *entity, k int, pool []*Item) bool {
	if k < 0 || k >= len(pool) {
		return false
	}
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if p.inv[i] == nil {
			p.inv[i] = pool[k]
			p.char.Pool = poolString(append(pool[:k], pool[k+1:]...))
			w.itemsChanged(p)
			return true
		}
	}
	return false
}
