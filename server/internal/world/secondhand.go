package world

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// Owner extension to scipt_plus/test2nd/c_can_mm. Do not broaden EVENT
// handling for any other shop or include stock in unlimited script catalogs.
func department(n *entity) bool {
	return n != nil && n.npc != nil && n.floor == fishingVillage && n.npc.Function == "ItemShop" && n.npc.Name == fishingDepartmentStore && n.npc.Source == "scipt_plus/test2nd/test2nd.create"
}

type usedBounds struct {
	retail, bid   int
	sold, checked bool
}

// Catalogs are static for this world. Index once, and evaluate the more
// expensive reverse quotes only for templates actually offered.
func (w *World) usedBoundsFor(d *data.ItemDef) usedBounds {
	if w.usedPrices == nil {
		w.usedPrices = make(map[int]usedBounds)
		for _, floor := range w.floors {
			for _, n := range floor {
				if n.npc == nil || n.npc.Function != "ItemShop" {
					continue
				}
				w.usedShops = append(w.usedShops, n)
				for _, g := range w.npcShopGoods(n) {
					cost := g.price
					if g.def.CanPile {
						cost /= max(1, g.def.InitialPile)
					}
					b := w.usedPrices[g.def.ID]
					if !b.sold || cost < b.retail {
						b.sold, b.retail = true, cost
						w.usedPrices[g.def.ID] = b
					}
				}
			}
		}
	}
	b := w.usedPrices[d.ID]
	if !b.checked {
		for _, n := range w.usedShops {
			if price, ok := w.npcSellPrice(n, d); ok {
				b.bid = max(b.bid, price)
			}
		}
		b.checked = true
		w.usedPrices[d.ID] = b
	}
	return b
}

func (w *World) usedAllowed(p *entity, it *Item) bool {
	d := w.itemDef(it)
	if !poolable(d) || it.QuestReward || it.AngelMissionID != 0 || d.ID == smartBean6Item || d.ID >= 19629 && d.ID <= 19632 || d.Type == data.ItemWares ||
		strings.HasPrefix(d.Name, "*") || nativeRouteItem(d.ID) || mailHandIn(d.ID) || residentReservesQuestItem(p, d.ID) ||
		rexReserved(d.ID) || garunaReserved(p, it) || ranchItem(d.ID) || radishQuestItem(d.ID) {
		return false
	}
	return true
}

func usedEquipment(d *data.ItemDef) bool {
	return data.EquipSlot(d.Type) >= 0 || data.PetEquipSlot(d.Type) >= 0
}

func usedBase(d *data.ItemDef, it *Item) int {
	cost := clamp(d.Cost, 0, maxGold(5))
	if usedEquipment(d) {
		if it.Crush >= 3 {
			return 0
		}
		if full := durStart(d); full > 0 {
			cost = cost * min(full, itemDur(d, it)) / full
		}
	}
	return cost
}

func (w *World) instanceSalePrice(p, n *entity, it *Item) (int, bool) {
	d := w.itemDef(it)
	if d == nil {
		return 0, false
	}
	price, accepted := w.npcSellPrice(n, d)
	if !department(n) {
		return price, accepted
	}
	// Preserve the four non-transferable elemental necklaces in c_can_mm
	// as human-only, destructive buyback. They can never enter used stock.
	if accepted && price >= 0 && p.aiActor == nil && d.ID >= 19629 && d.ID <= 19632 && !it.QuestReward && it.AngelMissionID == 0 {
		return price, true
	}
	if !w.usedAllowed(p, it) {
		return 0, false
	}
	if accepted {
		return price, price >= 0
	}
	// Unlisted manufactured consumables have no guaranteed cash-out.
	// Keep original bids, gear prices, and the verified raw inputs that a
	// failed merge can return but a recipe cannot manufacture as products.
	if it.Merged && !usedEquipment(d) && !usedReturnedInput(d) {
		return 0, false
	}
	divisor := 20
	if usedEquipment(d) {
		divisor = 10
	}
	price = usedBase(d, it) / divisor
	if price > 0 {
		if b := w.usedBoundsFor(d); b.sold {
			price = min(price, max(0, b.retail-1))
		}
	}
	return price, true
}

// Limit the exception to reviewed ordinary inputs; Merged alone does not
// distinguish returned ingredients from products. Require the live definition
// to remain a non-dish input that cannot also be a recipe output.
func usedReturnedInput(d *data.ItemDef) bool {
	return (d.ID == 1540 || d.ID == 1545) && d.Type == data.ItemOther && d.CanMergeFrom && !d.CanMergeTo
}

const usedLimit = 16
const usedLifetime = 72 * time.Hour

type usedLot struct {
	ID       uint64
	Item     Item
	Template string
	Image    int
	Type     int
	At       int64
	Paid     int
	Cleared  bool `json:",omitempty"`
}
type usedShelf struct {
	Serial uint64
	Lots   []usedLot
}

func (w *World) readUsedShelf() (usedShelf, string, bool) {
	if w.db == nil {
		return usedShelf{}, "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	raw, err := w.db.GetKV(ctx, store.SecondhandKey)
	var s usedShelf
	if err != nil || raw != "" && (json.Unmarshal([]byte(raw), &s) != nil || s.Serial == 0 || len(s.Lots) > usedLimit) {
		return usedShelf{}, "", false
	}
	var prev uint64
	for i := range s.Lots {
		l := &s.Lots[i]
		if l.ID <= prev || l.ID > s.Serial || l.Paid <= 0 || l.Item.Pile <= 0 {
			return usedShelf{}, "", false
		}
		prev = l.ID
		l.Item.inlayArgumentCleared = l.Cleared
	}
	now := w.now()
	s.Lots = slices.DeleteFunc(s.Lots, func(l usedLot) bool { return now.Sub(time.Unix(l.At, 0)) >= usedLifetime })
	return s, raw, true
}

func (w *World) usedAsk(p *entity, l usedLot) int {
	d := w.itemDef(&l.Item)
	if d == nil || d.Name != l.Template || d.Image != l.Image || d.Type != l.Type || !w.usedAllowed(p, &l.Item) {
		return 0
	}
	age := w.now().Sub(time.Unix(l.At, 0))
	if age >= usedLifetime {
		return 0
	}
	b := w.usedBoundsFor(d)
	// The discount never crosses the best guaranteed NPC cash-out price.
	price := max(l.Paid+1, b.bid+1, usedBase(d, &l.Item)*(35-10*int(max(0, age)/(24*time.Hour)))/100)
	if b.sold && price >= b.retail || price >= maxGold(5) {
		return 0
	}
	return price
}

func (w *World) commitUsed(p *entity, s usedShelf, before string, bag inventory, gold int, lesson usedLesson) bool {
	if p.busy() || p.inTransmigration || p.savingFollowTalk || w.saves == nil {
		return false
	}
	after, err := json.Marshal(s)
	if err != nil {
		return false
	}
	c := p.char
	c.Gold, c.Items = gold, bag.String()
	var key, profile string
	var memory []usedLesson
	if a := p.aiActor; a != nil {
		if a.resident == nil || a.entity != p || a.retiring || a.sparring || a.inSceneryTalk || a.settlingMountFlight || a.key == "" || activeWalkGear(p).item != nil {
			return false
		}
		c.Floor, c.X, c.Y, c.Dir = p.floor, p.x, p.y, p.dir
		c.Pets = p.pets.String()
		state := w.aiActorSnapshot(p, c)
		memory = learnUsed(a.resident.usedMemory, lesson)
		state.UsedMemory = memory
		raw, err := json.Marshal(state)
		if err != nil {
			return false
		}
		key, profile = a.key, string(raw)
	}
	done := make(chan error, 1)
	w.saves <- func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		done <- w.db.CommitSecondhand(ctx, c, key, profile, before, string(after))
	}
	if err := <-done; err != nil {
		w.log.Warn("大黑屋交易未提交", "error", err)
		return false
	}
	*p.inv, p.char.Gold, p.char.Items = bag, gold, c.Items
	if p.aiActor != nil {
		p.aiActor.resident.usedMemory = memory
	}
	return true
}

func (w *World) departmentSell(p, n *entity, slot, count int) bool {
	if !department(n) || n.hidden() || p.floor != n.floor || chebyshev(p, n) > 3 || slot < data.EquipSlots || slot >= len(p.inv) || p.inv[slot] == nil {
		return false
	}
	it := p.inv[slot]
	price, ok := w.instanceSalePrice(p, n, it)
	if !ok || p.char.Gold >= maxGold(p.char.Trans) || price < 0 || count < 1 || count > it.count() || price > (maxGold(p.char.Trans)-1-p.char.Gold)/count {
		return false
	}
	s, before, ok := w.readUsedShelf()
	if !ok {
		return false
	}
	d := w.itemDef(it)
	bag := *p.inv
	bag[slot] = nil
	if count < it.count() {
		left := *it
		left.Pile = it.count() - count
		bag[slot] = &left
	}
	s.Serial++
	lot := usedLot{ID: s.Serial, Item: *it, Template: d.Name, Image: d.Image, Type: d.Type, At: w.now().Unix(), Paid: price, Cleared: it.inlayArgumentCleared}
	lot.Item.Pile = count
	// Zero-value disposals and goods without a safe resale spread leave circulation.
	if price > 0 && w.usedAsk(p, lot) > 0 {
		if len(s.Lots) >= usedLimit {
			s.Lots = s.Lots[1:]
		}
		s.Lots = append(s.Lots, lot)
	}
	if !w.commitUsed(p, s, before, bag, p.char.Gold+price*count, usedLesson{d.ID, price, false, lot.At}) {
		return false
	}
	p.noteResidentGold(fmt.Sprintf("百货店回收%s ×%d", d.Name, count))
	return true
}

type usedQuote struct {
	ID    uint64
	Price int
}
type usedPage struct {
	first  int
	quotes []usedQuote
	sales  map[int]string
}

func saleSignature(it *Item, price int) string {
	raw, _ := json.Marshal(it)
	return fmt.Sprintf("%d/%t/%s", price, it.inlayArgumentCleared, raw)
}

// List and quantity views both show Name; only the focused list row shows Info.
func departmentSaleRow(row *proto.ShopItem, d *data.ItemDef, it *Item) {
	status := ""
	switch {
	case row.Sealed:
		status = "[拒收]"
	case row.Price == 0:
		status = "[无偿]"
	}
	kind := ""
	if usedInlaid(it) {
		kind += "镶"
	}
	if it.Crush > 0 {
		kind += "损"
	}
	row.Name = fmt.Sprintf("%s[格%d%s]%s", status, row.Slot-data.EquipSlots+1, kind, row.Name)
	detail := strings.TrimSpace(itemParams(d, it, 100) + " " + itemDamage(d, it))
	if row.Sealed {
		detail = "此物拒收。\n" + detail
	} else if row.Price == 0 {
		detail = "无偿回收，不返还石币。\n" + detail
	}
	row.Info = detail + "\n" + row.Info
}

func usedInlaid(it *Item) bool {
	return it.Inlay != "" || it.Magic != nil || it.InlaidDamage != nil
}

// Display only the public count; a stored destination or recipient is not
// shop copy. Uses is remaining for recording travel; Used counts spent uses
// for magic and encounter items. One-use goods need no separate counter.
func usedChargeInfo(d *data.ItemDef, it *Item) string {
	if d.Uses <= 0 {
		return ""
	}
	left := d.Uses
	switch d.UseFunc {
	case "ITEM_useWarpForNum":
		if it.Arg != "" {
			left = it.Uses
		}
	case "ITEM_LoverSelectUser":
		if it.Arg == "" {
			return fmt.Sprintf("设定对象后可用%d次", left)
		}
		left = it.Uses
		if left > d.Uses {
			return "次数无效"
		}
	case "ITEM_useMagic":
		// At zero, the next cast consumes the item instead of decrementing.
		left = max(0, left-max(0, it.Used)) + 1
	case "ITEM_useDeathcounter":
		// The last use consumes the item instead of decrementing.
		left = max(1, left-max(0, it.Used))
	default:
		return ""
	}
	return fmt.Sprintf("可用余%d次", max(0, left))
}

func (w *World) sendDepartmentPage(p, n *entity, m *proto.ShopWindow) {
	if !department(n) {
		w.sendShop(p, n, m)
		return
	}
	page := &usedPage{first: len(m.Items) + 1}
	if m.Mode == "sell" {
		m.Main = "普通物品可回收，0 石币表示无偿处理。"
		for i := range m.Items {
			row := &m.Items[i]
			it := p.inv[row.Slot]
			departmentSaleRow(row, w.itemDef(it), it)
		}
		page.sales = map[int]string{}
		for _, row := range m.Items {
			if !row.Sealed {
				page.sales[row.Slot] = saleSignature(p.inv[row.Slot], row.Price)
			}
		}
	} else if s, _, ok := w.readUsedShelf(); ok {
		for _, l := range s.Lots {
			if len(m.Items) >= maxShopItems {
				break
			}
			price := w.usedAsk(p, l)
			if price <= 0 {
				continue
			}
			d := w.itemDef(&l.Item)
			info := fmt.Sprintf("大黑屋余%d件 单价%d", l.Item.Pile, price)
			if charges := usedChargeInfo(d, &l.Item); charges != "" {
				info += "\n" + charges
			}
			info += "\n" + strings.TrimSpace(itemParams(d, &l.Item, 100)+" "+itemDamage(d, &l.Item))
			label := "[二手]"
			if usedInlaid(&l.Item) {
				label = "[精品]"
			}
			if l.Item.Crush > 0 {
				label = "[受损]"
			}
			m.Items = append(m.Items, proto.ShopItem{Name: label + d.Name, Level: d.Level, Image: d.Image, Price: price, Info: info, Fame: -1})
			page.quotes = append(page.quotes, usedQuote{l.ID, price})
		}
		if len(page.quotes) > 0 {
			m.Main = "大黑屋二手商品按件出售，售完即止。"
		}
	}
	if len(page.quotes) == 0 && m.Mode != "sell" {
		w.sendShop(p, n, m)
		return
	}
	seq := m.Seq
	m.Seq = w.nextWindowSeq()
	w.sendShop(p, n, m)
	p.window.seq, p.window.wireSeq, p.window.secondhand = seq, m.Seq, page
}

func (page *usedPage) matchesSale(w *World, p, n *entity, sel string) bool {
	a, _, _ := strings.Cut(sel, "|")
	slot := data.Atoi(a)
	if slot < data.EquipSlots || slot >= len(p.inv) || p.inv[slot] == nil {
		return false
	}
	price, ok := w.instanceSalePrice(p, n, p.inv[slot])
	return ok && page.sales[slot] == saleSignature(p.inv[slot], price)
}

// Return true for every secondhand row, including stale ones. Never fall
// through to the infinite catalog after a rejected secondhand purchase.
func (page *usedPage) buy(w *World, p, n *entity, sel string) bool {
	a, b, _ := strings.Cut(sel, "|")
	idx := data.Atoi(a) - page.first
	if idx < 0 || idx >= len(page.quotes) {
		return false
	}
	if !w.buyUsed(p, n, page.quotes[idx], data.Atoi(b)) {
		w.sysMsg(p, "二手交易未完成，请核对库存、价格、背包和余额。", colorYellow)
	}
	return true
}

func (w *World) buyUsed(p, n *entity, q usedQuote, count int) bool {
	if !department(n) || n.hidden() || p.floor != n.floor || chebyshev(p, n) > 3 || count <= 0 || q.Price <= 0 || count > p.char.Gold/q.Price {
		return false
	}
	total := count * q.Price
	if budget, limited := w.assistGoalBudget(p); limited && total > budget {
		return false
	}
	s, before, ok := w.readUsedShelf()
	if !ok {
		return false
	}
	for i, l := range s.Lots {
		if l.ID != q.ID {
			continue
		}
		if count > l.Item.Pile || w.usedAsk(p, l) != q.Price {
			return false
		}
		d := w.itemDef(&l.Item)
		bag := *p.inv
		limit := 1
		if d.CanPile {
			limit = max(1, w.inventoryPileLimit(p))
		}
		left := count
		for slot := data.EquipSlots; slot < len(bag) && left > 0; slot++ {
			if bag[slot] != nil {
				continue
			}
			item := l.Item
			item.Pile = min(left, limit)
			bag[slot] = &item
			left -= item.Pile
		}
		if left != 0 {
			return false
		}
		if count == l.Item.Pile {
			s.Lots = slices.Delete(s.Lots, i, i+1)
		} else {
			s.Lots[i].Item.Pile -= count
		}
		if !w.commitUsed(p, s, before, bag, p.char.Gold-total, usedLesson{d.ID, q.Price, true, w.now().Unix()}) {
			return false
		}
		p.noteResidentGold(fmt.Sprintf("大黑屋购入%s ×%d", d.Name, count))
		w.chargeAssistGoal(p, total)
		w.observeHumanSupplyBought(p, d, count)
		w.itemsChanged(p)
		return true
	}
	return false
}
