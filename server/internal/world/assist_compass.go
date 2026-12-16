package world

import (
	"crypto/sha256"
	"fmt"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const compassPrizeID = playerQuestPrefix + "compass-prize"
const compassWalk = "s2-163beb2c0536-walk874"

var compassPrizes = [...]int{51, 52, 71, 148, 171, 241, 271, 375, 11424, 1125, 684, 11433, 11443, 11454, 11463, 11475}

func compassGem(id int) bool { return id >= 2528 && id <= 2531 }

func (w *World) singleCompassGem(e *entity, id int) bool {
	for _, it := range e.inv[:data.EquipSlots] {
		if it != nil && it.ID == id {
			return false
		}
	}
	return w.countItem(e, id) == 1
}

// The ninth floor only checks possession. The optional exchange must never
// inherit consent from the earlier gates, which consume the same item IDs.
func (w *World) compassPrizeEntry(e *entity) proto.AssistScript {
	a := proto.AssistScript{ID: compassPrizeID, Title: "方位之祀 · 十楼石像兑奖", Folder: "版本任务 › 1.82", Category: "任务", Native: true, Purpose: "可保留勾玉。确认后向石像交地、水、火、风勾玉各一枚，随机获得一件物品。", Steps: []string{"向十楼石像交四种勾玉，领取随机奖励"}}
	switch {
	case e.floor != 31610:
		a.Reason = "请先到方位之祀十楼"
	case e.party != nil:
		a.Reason = "请单人兑奖"
	case w.freeBagSlots(e) < 1:
		a.Reason = "请为奖励留一个道具空位"
	}
	for id := 2528; id <= 2531; id++ {
		d := w.game.Items[id]
		if d == nil {
			a.Reason = "缺少勾玉资料"
			return a
		}
		a.MaterialIDs = append(a.MaterialIDs, id)
		a.Materials = append(a.Materials, d.Name+" 1 枚")
		if a.Reason == "" && !w.singleCompassGem(e, id) {
			a.Reason = "请在背包中只带四种勾玉各一枚"
		}
	}
	return a
}

func (w *World) stepCompassPrize(e *entity, t *playerAssistTask) {
	a := w.compassPrizeEntry(e)
	if a.Reason != "" || !sameIntSet(t.start.ConfirmItems, a.MaterialIDs) {
		w.finishPlayerAssistTask(e, "stopped", "兑奖条件已改变，请重新核对四种勾玉")
		return
	}
	r := activities.Route{Floor: 31610, At: activities.Point{25, 24}, Action: "exchange", NPC: "giiru/event/nev1_5"}
	n := w.residentActivityNPC(r)
	if n == nil || fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != "2e0544b7b7f6ae0215d1c21838d7acbb293453f9a9110934e8133e7986ffa00b" {
		w.finishPlayerAssistTask(e, "stopped", "石像兑奖资料有变化，请手动核对")
		return
	}
	goal := residentCounter(n)
	if !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, r, goal)
		return
	}
	before := map[int]int{}
	for _, id := range compassPrizes {
		if w.game.Items[id] == nil {
			w.finishPlayerAssistTask(e, "stopped", "缺少石像奖品资料")
			return
		}
		before[id] = w.countItem(e, id)
	}
	t.answering = true
	result := e.captureResidentNPC()
	defer func() { t.answering = false; e.residentNPC = nil }()
	w.runAssistDialogue(e, t, activities.Step{Target: r, DialogueEvent: -1, DialogueType: "exchange"}, n, result)
	if e.window != nil && e.window.npc == n.id {
		w.dismissWindow(e)
	}
	for _, id := range a.MaterialIDs {
		if w.hasItem(e, id) {
			w.finishPlayerAssistTask(e, "stopped", result.describe("石像未收齐四种勾玉"))
			return
		}
	}
	for _, id := range compassPrizes {
		if w.countItem(e, id) == before[id]+1 {
			w.finishPlayerAssistTask(e, "done", "石像兑奖获得"+w.game.Items[id].Name)
			return
		}
	}
	w.finishPlayerAssistTask(e, "stopped", "未核实石像奖励，请检查背包")
}

// Treat the approach and the final trade as different choices. Once in the
// tower, the native guardian and summit activities take over.
func (w *World) residentCompass(e *entity) (proto.AssistScript, float64) {
	if e.floor != 5000 && e.floor != 31610 || !w.residentIslandQuestReady(e) || e.party != nil {
		return proto.AssistScript{}, 0
	}
	a := proto.AssistScript{ID: compassWalk, Title: "方位之祀 · 备齐补给，去三楼挑战守护者"}
	value := 4.5
	if e.floor == 5000 {
		if _, ok := w.importedAssistRoutes[compassWalk]; !ok || e.char.Level < 90 || max(abs(e.x-47), abs(e.y-32)) > 12 || w.freeBagSlots(e) < 5 {
			return proto.AssistScript{}, 0
		}
		pet := w.petAt(e, e.pets.Battle)
		if pet == nil || pet.Level < 80 || pet.HP <= 0 {
			return proto.AssistScript{}, 0
		}
		doses := 0
		for slot, it := range e.inv {
			if it != nil && compassGem(it.ID) {
				return proto.AssistScript{}, 0
			}
			if slot >= data.EquipSlots {
				if d := w.itemDef(it); isBattleRecovery(d) && d.Field != 1 && !w.reserveHaroHerb(e, d.ID) && argNum(d.Argument, "体", 1) >= 100 {
					doses += it.count()
				}
			}
		}
		if doses < 4 {
			return proto.AssistScript{}, 0
		}
	} else {
		a = w.compassPrizeEntry(e)
		if a.Reason != "" {
			return proto.AssistScript{}, 0
		}
		// Give priority to trading when the prize pool can add to our inventory.
		value = w.compassRewardValue(e)
		a.Title += " · 奖池中有尚未持有的物品"
	}
	r := e.aiActor.resident
	if r.lastScript == a.ID && w.now().Before(r.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: a.ID}) {
		return proto.AssistScript{}, 0
	}
	return a, value
}

func (w *World) compassRewardValue(e *entity) float64 {
	missing := 0
	for _, id := range compassPrizes {
		if !w.hasItem(e, id) {
			missing++
		}
	}
	return 6 * float64(missing) / float64(len(compassPrizes))
}
