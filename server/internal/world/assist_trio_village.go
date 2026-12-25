package world

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func (d residentTrainingDestination) trioVillageTrip() bool {
	return d.campaign && d.trio && d.stage == 0
}

func trioVillageAt(floor int) int {
	for _, h := range data.Hometowns {
		if floor == h.Floor || floor == h.Floor-6 {
			return h.Floor - 6
		}
	}
	return 0
}

func (w *World) trioFishingRecord(e *entity) bool {
	floor := w.elderPos(e).Floor
	return floor == fishingVillage || floor == fishingElderHouse
}

type trioVillageMode uint8

const (
	trioVillageUndecided trioVillageMode = iota
	trioVillageRegister
	trioVillageKeep
)

type trioVillageAction uint8

const (
	trioChoose trioVillageAction = iota
	trioRegister
	trioFly
)

type trioVillageRun struct {
	mode               trioVillageMode
	prompt             *trioVillagePrompt // never checkpoint a prompt or a payment grant
	spent              int
	residentAuthorised bool
	residentCap        int
}

type trioVillagePrompt struct {
	win        *npcWindow
	until      time.Time
	at, record data.Hometown
	elder      int
	action     trioVillageAction
	item       *Item
	offer      residentSupplyPurchase
	needs      []itemNeed
}

func (w *World) trioVillageDialog(e *entity, task *playerAssistTask, prompt trioVillagePrompt, text string) {
	if e.window != nil {
		w.pausePlayerAssistTaskFor(e, assistReasonAction, "请先关闭当前窗口，再继续核对渔村准备")
		return
	}
	win := &npcWindow{seq: w.nextWindowSeq(), kind: "widemessage", buttons: BtnYesNo, text: text}
	prompt.win, prompt.until = win, w.now().Add(2*time.Minute)
	prompt.at, prompt.record, prompt.elder = data.Hometown{Floor: e.floor, X: e.x, Y: e.y}, w.elderPos(e), e.char.Elder
	task.training.village.prompt, e.window = &prompt, win
	noteWindowSpot(e)
	task.sendStatus(e, "running", "练级已暂停推进，等待本次渔村准备确认", true)
	e.client.Send(&proto.NpcWindow{ID: 0, Kind: win.kind, Seq: win.seq, Buttons: win.buttons, Text: text, CancelOnClose: true})
}

func (w *World) clearTrioVillagePrompt(e *entity, task *playerAssistTask) {
	if task.training == nil {
		return
	}
	if p := task.training.village.prompt; p != nil {
		if e.window == p.win {
			w.dismissWindow(e)
		}
		task.training.village.prompt = nil
	}
}

// A pending trio confirmation exclusively waits; it cannot fall through to
// the generic busy pause (which deliberately revokes every trio prompt).
// A missing or foreign window revokes the prompt without closing that window.
func (w *World) waitTrioVillagePrompt(e *entity, task *playerAssistTask) bool {
	if task.training == nil || task.training.village.prompt == nil {
		return false
	}
	p := task.training.village.prompt
	if p.win != e.window || !w.now().Before(p.until) {
		w.pausePlayerAssistTaskFor(e, assistReasonConfirmation, "渔村准备确认已关闭或过期，未执行，请重新核对")
	} else if !w.trioVillagePromptValid(e, task, p) {
		w.pausePlayerAssistTaskFor(e, assistReasonConfirmation, "位置、记录、阵容或交互状态已变化，本次确认失效")
	}
	return true
}

func (w *World) trioVillagePromptValid(e *entity, task *playerAssistTask, p *trioVillagePrompt) bool {
	return e.assistTask == task && task.state == "running" && w.now().Before(p.until) &&
		p.at == (data.Hometown{Floor: e.floor, X: e.x, Y: e.y}) && p.elder == e.char.Elder &&
		p.record == w.elderPos(e) && !e.busy() && !w.battleScreenOpen(e) && e.party == nil && task.training.pair == w.selectedTrainingPair(e)
}

func (w *World) answerTrioVillageDialog(e *entity, win *npcWindow, button int) bool {
	task := e.assistTask
	if task == nil || task.training == nil {
		return false
	}
	run := &task.training.village
	p := run.prompt
	if p == nil || p.win != win {
		return false
	}
	run.prompt = nil
	if task.state != "running" {
		return true
	}
	if !w.trioVillagePromptValid(e, task, p) {
		w.pausePlayerAssistTaskFor(e, assistReasonConfirmation, "位置、记录、阵容或时限已变化，本次确认失效")
		return true
	}
	if p.action == trioChoose && (button == BtnYes || button == BtnNo) {
		run.mode = trioVillageRegister
		if button == BtnNo {
			run.mode = trioVillageKeep
		}
		return true // Choosing a strategy cannot buy, use, hand in or modify anything.
	}
	if button != BtnYes {
		if p.action == trioRegister {
			run.mode = trioVillageUndecided
		}
		w.pausePlayerAssistTaskFor(e, assistReasonConfirmation, "未授权本次消耗，未扣除道具或石币")
		return true
	}
	switch p.action {
	case trioRegister:
		w.commitTrioVillageRecord(e, p.needs)
	case trioFly:
		w.commitTrioVillageFlight(e, task, *p)
	}
	return true
}

func (w *World) trioRecordMaterials(e *entity) (*entity, []itemNeed, bool) {
	n, id := w.residentRecordPointTotem(fishingVillage)
	if n == nil || n.floor != fishingVillage || w.game.Elders[id].Floor != fishingVillage {
		return nil, nil, false
	}
	if savePointFlag(e, id) {
		return n, nil, true
	}
	needs, ok := w.savePointItems(e, n.npc.Arg)
	for _, need := range needs {
		left := need.N
		// Check the exact items takeItems will consume, in its bag order.
		for slot := data.EquipSlots; slot < data.ItemSlots && left > 0; slot++ {
			if it := e.inv[slot]; it != nil && it.ID == need.ID {
				if it.QuestReward || it.Merged || it.Name != "" || isResident(e) && w.protectedPersonalMaterial(e, slot) || w.itemDef(it) == nil || w.itemDef(it).DropAtLogout {
					return n, nil, false
				}
				left -= it.count()
			}
		}
	}
	return n, needs, ok
}

func (w *World) trioMaterialQuote(needs []itemNeed) string {
	if len(needs) == 0 {
		return "无需交物"
	}
	var out []string
	for _, need := range needs {
		name := fmt.Sprintf("道具 #%d", need.ID)
		if def := w.game.Items[need.ID]; def != nil {
			name = def.Name
		}
		out = append(out, fmt.Sprintf("%s ×%d", name, need.N))
	}
	return strings.Join(out, "、")
}

func (w *World) commitTrioVillageRecord(e *entity, want []itemNeed) {
	n, needs, ready := w.trioRecordMaterials(e)
	if !ready || e.floor != fishingVillage || !residentCounter(n).reached(e.x, e.y) || !slices.Equal(want, needs) {
		w.pausePlayerAssistTaskFor(e, assistReasonConfirmation, "图腾或可交道具已变化，请重新核对")
		return
	}
	// A previously registered totem changes the record on TALK, not reply.
	// Both are native actions, and both happen only after the task's consent.
	w.talkNPC(e, n)
	if win := e.window; win != nil && win.npc == n.id && win.seq == seqSavePoint && win.buttons == BtnYesNo {
		w.npcWindowReply(e.id, n.id, win.seq, BtnYes, "")
	}
	if !w.trioFishingRecord(e) {
		w.pausePlayerAssistTaskFor(e, assistReasonNPC, "图腾未设好渔村记录点，请手动核对")
		return
	}
	if e.window != nil && e.window.npc == n.id && e.window.seq == seqSavePoint {
		w.dismissWindow(e)
	}
}

func (w *World) trioFeatherFits(e *entity, def *data.ItemDef) bool {
	if !playerFeatherFits(e, def, fishingVillage) || def.DropAtLogout {
		return false
	}
	f := strings.Fields(def.Argument)
	floor := w.game.Floors[fishingVillage]
	return floor != nil && len(f) == 4 && (f[0] == "0" || f[0] == "1") && w.game.Tiles.Walkable(floor, data.Atoi(f[2]), data.Atoi(f[3]))
}

func (w *World) trioFeatherHeld(e *entity) (int, *Item) {
	group := -1
	for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
		it := e.inv[slot]
		if it == nil || it.QuestReward || it.Merged || it.Name != "" || it.Arg != "" || isResident(e) && w.protectedPersonalMaterial(e, slot) {
			continue
		}
		if def := w.itemDef(it); w.trioFeatherFits(e, def) {
			if strings.Fields(def.Argument)[0] == "0" {
				return slot, it
			}
			if group < 0 {
				group = slot
			}
		}
	}
	// The three other villages normally sell the group version for
	// Marina (#2563). Native ITEM_useWarp also accepts it when solo;
	// choosing the group item does not permit the task to move a party.
	if group >= 0 {
		return group, e.inv[group]
	}
	return -1, nil
}

func (w *World) trioFeatherOffer(e *entity, floor int) residentSupplyPurchase {
	if floor == 0 || floor == fishingVillage {
		return residentSupplyPurchase{}
	}
	return w.featherOffer(e, floor, "feather:2000", maxGold(e.char.Trans), func(good shopGood) bool {
		return good.fame <= 0 && w.trioFeatherFits(e, good.def)
	})
}

// A deliberate fresh autonomous training bid grants a local task policy;
// neither the clinic checkbox nor a restored command carries this policy.
// Each leg still requotes the native fare under the remaining trip cap.
func (w *World) authoriseResidentTrioVillage(e *entity, task *playerAssistTask) {
	run := &task.training.village
	run.residentAuthorised = true
	run.residentCap = w.residentDiscretionaryGold(e)
}

// The travel grant belongs only to this actor's current live training task.
// Neither a saved start command nor its clinic balance is a travel grant.
func (w *World) residentTrioVillageAuthorised(e *entity, task *playerAssistTask) bool {
	if !isResident(e) || e.aiActor.owner != nil || task == nil || task.training == nil ||
		task.state != "running" || e.assistTask != task || w.players[e.id] != e || !task.training.destination.trioVillageTrip() {
		return false
	}
	run := e.aiActor.resident.sharedAssist
	return run != nil && !run.closed && run.entity == e && run.task == task && task.training.village.residentAuthorised
}

func (w *World) trioTravelBudget(e *entity, task *playerAssistTask) int {
	if !isResident(e) {
		return e.char.Gold // the fresh quote is the exact per-leg cap, not the clinic authorisation
	}
	if !w.residentTrioVillageAuthorised(e, task) {
		return 0
	}
	run := &task.training.village
	return min(w.residentDiscretionaryGold(e), max(0, run.residentCap-run.spent))
}

func (w *World) trioFlightBlocked(e *entity) bool {
	return e.party != nil || e.busy() || noWarpFloors[e.floor] || w.automaticWarpBlocked(e)
}

func (w *World) commitTrioVillageFlight(e *entity, task *playerAssistTask, p trioVillagePrompt) {
	if isResident(e) && !w.residentTrioVillageAuthorised(e, task) {
		w.pausePlayerAssistTaskFor(e, assistReasonConfirmation, "居民没有本次出行授权")
		return
	}
	if w.trioFlightBlocked(e) || trioVillageAt(e.floor) == fishingVillage {
		_, block := w.checkReturnHome(e)
		w.pausePlayerAssistTaskFor(e, assistReasonAction, w.trioVillageUnsafeFlightDetail(e, block))
		return
	}
	slot, held := w.trioFeatherHeld(e)
	if p.item != held {
		w.pausePlayerAssistTaskFor(e, assistReasonConfirmation, "背包中的羽毛已变化，请重新确认")
		return
	}
	if held == nil {
		q := w.trioFeatherOffer(e, e.floor)
		if p.offer != q || q.shop == nil || !residentCounter(q.shop).reached(e.x, e.y) || q.good.price > w.trioTravelBudget(e, task) || w.freeBagSlots(e) == 0 {
			w.pausePlayerAssistTaskFor(e, assistReasonBudget, "羽毛报价、距离、余额或空位已变化，本次未购买")
			return
		}
		w.face(e, q.shop)
		if !w.shopBuyUnits(e, q.shop, q.good, 1, q.good.price, true) {
			w.pausePlayerAssistTaskFor(e, assistReasonBudget, "未能买到羽毛，请核对余额和空位")
			return
		}
		task.training.village.spent += q.good.price
		w.itemsChanged(e)
		slot, held = w.trioFeatherHeld(e)
	}
	if held != nil {
		w.useWarp(e, slot, w.itemDef(held))
	}
	if e.floor != fishingVillage {
		w.pausePlayerAssistTaskFor(e, assistReasonPath, "未到渔村：请核对已买或已持有的羽毛，再继续，不会自动重买")
		return
	}
	task.sendStatus(e, "running", fmt.Sprintf("已到渔村 · 本任务羽毛实付 %d 石币", task.training.village.spent), true)
}

func (w *World) trioVillageWalk(e *entity, task *playerAssistTask, goal aiWaypoint) {
	w.walkPlayerAssistRoute(e, task, activities.Route{Floor: e.floor, At: activities.Point{goal.x, goal.y}, To: goal.exitFloor, Action: "walk"}, goal)
}

func (w *World) trioVillageChoice(e *entity, task *playerAssistTask) {
	resident := isResident(e)
	if resident && !w.residentTrioVillageAuthorised(e, task) {
		w.pausePlayerAssistTaskFor(e, assistReasonConfirmation, "居民同练未授权改记录或羽毛出行")
		return
	}
	_, needs, ready := w.trioRecordMaterials(e)
	if resident {
		mode := trioVillageKeep
		if ready && w.residentRecordPointShortfall(e, fishingVillage) == nil {
			mode = trioVillageRegister
		}
		task.training.village.mode = mode
		return
	}
	registration := "首次需一份图腾认可的乌力斯坦的肉，当前未找到可安全交付的材料"
	if ready {
		registration = w.trioMaterialQuote(needs)
	}
	cost := "原村无可用羽毛报价，可能需要自行返渔村"
	if q := w.trioFeatherOffer(e, trioVillageAt(w.elderPos(e).Floor)); q.shop != nil {
		cost = fmt.Sprintf("原村单次羽毛报价 %d 石币，无现成票时可能反复支出；每次另行确认", q.good.price)
	}
	journey := "当前不需去程票"
	if v := trioVillageAt(e.floor); v != fishingVillage && v != 0 {
		if _, held := w.trioFeatherHeld(e); held != nil {
			journey = "去程可另确认使用现有羽毛"
		} else if q := w.trioFeatherOffer(e, v); q.shop != nil {
			journey = fmt.Sprintf("去程另确认 %d 石币", q.good.price)
		} else {
			journey = "出发村无可用去程报价"
		}
	}
	w.trioVillageDialog(e, task, trioVillagePrompt{action: trioChoose}, fmt.Sprintf("当前记录地图 %d。改到渔村后，回记录点会回渔村。登记：%s。%s。\n确定：到渔村后再确认登记。\n取消：保留原记录（%s）。\n选方案不扣款。", w.elderPos(e).Floor, registration, journey, cost))
}

// Keep the native recall blocker visible only when the alternate flight
// cannot proceed. Ordinary protected items can still travel on a valid ticket.
func trioVillageFlightDetail(block returnHomeBlock, detail string) string {
	if reason := block.message(); reason != "" {
		return reason + " " + detail
	}
	return detail
}

func (w *World) trioVillageUnsafeFlightDetail(e *entity, block returnHomeBlock) string {
	detail := "当前不能安全使用羽毛，本次未消费；请检查通路、队伍和道具"
	if w.hasItem(e, 2609) || w.hasItem(e, 2704) {
		detail = "携带麦克风，使用羽毛会丢失该道具；本次未消费，请处理后继续"
	}
	return trioVillageFlightDetail(block, detail)
}

func (w *World) trioVillageFlight(e *entity, task *playerAssistTask, block returnHomeBlock) {
	resident := isResident(e)
	if resident && (!w.residentTrioVillageAuthorised(e, task) || task.training.village.mode == trioVillageUndecided && !w.trioFishingRecord(e)) {
		w.pausePlayerAssistTaskFor(e, assistReasonConfirmation, trioVillageFlightDetail(block, "居民没有本次出行授权"))
		return
	}
	if w.trioFlightBlocked(e) {
		w.pausePlayerAssistTaskFor(e, assistReasonAction, w.trioVillageUnsafeFlightDetail(e, block))
		return
	}
	_, held := w.trioFeatherHeld(e)
	p := trioVillagePrompt{action: trioFly, item: held}
	text := ""
	if held != nil {
		def := w.itemDef(held)
		text = fmt.Sprintf("使用现有的%s单人前往渔村，本次不花石币？", def.Name)
	}
	if held == nil {
		p.offer = w.trioFeatherOffer(e, e.floor)
		q := p.offer
		if q.shop == nil || q.good.price > w.trioTravelBudget(e, task) || w.freeBagSlots(e) == 0 {
			w.pausePlayerAssistTaskFor(e, assistReasonBudget, trioVillageFlightDetail(block, "没有可用的渔村羽毛，或石币、空位、旅费预算不足；请备票或自行回渔村"))
			return
		}
		if goal := residentCounter(q.shop); !goal.reached(e.x, e.y) {
			w.trioVillageWalk(e, task, goal)
			return
		}
		text = fmt.Sprintf("本次仅授权向%s购买一张%s并单人飞往渔村，花费 %d 石币；不使用诊费额度，不授权下一趟。继续？", q.shop.name, q.good.def.Name, q.good.price)
	}
	if resident {
		w.commitTrioVillageFlight(e, task, p)
		return
	}
	w.trioVillageDialog(e, task, p, text)
}

// This prerequisite owns only its own movement/confirmations. The original
// training task (including clinic state, area and original pets) stays alive.
func (w *World) stepTrioVillage(e *entity, task *playerAssistTask) bool {
	run := &task.training.village
	if w.waitTrioVillagePrompt(e, task) {
		return true
	}
	v := trioVillageAt(e.floor)
	if v == 0 || w.trioFishingRecord(e) && v == fishingVillage {
		return false
	}
	block := returnHomeAllowed
	if w.trioFishingRecord(e) && v != fishingVillage {
		_, block = w.checkReturnHome(e)
		if block == returnHomeAllowed {
			w.tryReturnHome(e)
			return true
		}
	}
	if v != e.floor {
		if door, ok := w.trainingDoor(e.floor, v); ok {
			w.trioVillageWalk(e, task, aiWaypoint{x: door.X, y: door.Y, exitFloor: v})
		} else {
			w.pausePlayerAssistTaskFor(e, assistReasonPath, "未找到村长家出口，请手动出门后继续")
		}
		return true
	}
	if !w.trioFishingRecord(e) && run.mode == trioVillageUndecided {
		w.trioVillageChoice(e, task)
		return true
	}
	if v != fishingVillage {
		if !w.trioFishingRecord(e) && run.mode == trioVillageRegister {
			if _, _, ready := w.trioRecordMaterials(e); !ready {
				run.mode = trioVillageUndecided
				w.pausePlayerAssistTaskFor(e, assistReasonMissingItem, "缺少可安全交付的乌力斯坦的肉，未购票；备齐后继续，或另选保留原记录")
				return true
			}
		}
		w.trioVillageFlight(e, task, block)
		return true
	}
	if run.mode != trioVillageRegister {
		return false
	}
	n, needs, ready := w.trioRecordMaterials(e)
	if !ready {
		run.mode = trioVillageUndecided
		w.pausePlayerAssistTaskFor(e, assistReasonMissingItem, "缺少图腾认可且可安全交付的乌力斯坦的肉，未交物；补齐后继续，或另选保留原记录")
		return true
	}
	if isResident(e) {
		if !w.residentTrioVillageAuthorised(e, task) {
			w.pausePlayerAssistTaskFor(e, assistReasonConfirmation, "居民当前任务未授权登记")
			return true
		}
		_, _, short := w.stepResidentRecordPoint(e, fishingVillage, "人物与双宠同练前置")
		if short != nil {
			w.pausePlayerAssistTaskFor(e, short.Reason, short.Detail)
		}
		return true
	}
	// SavePoint talks along a facing line within two tiles. The one-tile
	// ring is blocked on the original fishing village map.
	if goal := residentCounter(n); !goal.reached(e.x, e.y) {
		w.trioVillageWalk(e, task, goal)
		return true
	}
	w.trioVillageDialog(e, task, trioVillagePrompt{action: trioRegister, needs: needs}, fmt.Sprintf("把地图 %d 的回城记录改到渔村图腾？本次%s，不会消耗诊费。", w.elderPos(e).Floor, w.trioMaterialQuote(needs)))
	return true
}

func (w *World) returnTrioVillage(e *entity, task *playerAssistTask) {
	if e.party != nil {
		w.pausePlayerAssistTaskFor(e, assistReasonUnavailable, "请先离队再回渔村")
		return
	}
	if task.training.village.prompt != nil {
		w.stepTrioVillage(e, task)
		return
	}
	h, block := w.checkReturnHome(e)
	if !w.trioFishingRecord(e) && task.training.village.mode == trioVillageUndecided {
		w.trioVillageChoice(e, task)
		return
	}
	if block == returnHomeAllowed && trioVillageAt(h.Floor) != 0 {
		w.tryReturnHome(e)
		return
	}
	// Either the record cannot be recalled safely or its map isn't served
	// by these four vendors. Don't strand the party there. A held single
	// feather may still work, subject to its normal protection and consent.
	w.trioVillageFlight(e, task, block)
}
