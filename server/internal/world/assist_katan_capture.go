package world

import (
	"fmt"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Keep the two original walks independent. Starting a hunt requires a fresh
// decision at the destination and never grants permission to surrender a pet.
func (k katanCatch) spot() babyHuntSpot {
	return babyHuntSpot{floor: k.floor, x: k.x, y: k.y, temp: k.temp, area: k.area}
}

var katanHunts = func() []katanCatch {
	var hunts []katanCatch
	for _, second := range []bool{false, true} {
		for _, route := range []string{airlineFishSam, airlineFishQika} {
			if k, ok := katanSite(route, second); ok {
				hunts = append(hunts, k)
			}
		}
	}
	return hunts
}()

func (s babyHuntSpot) fishTarget() *katanCatch {
	for i, k := range katanHunts {
		if s == k.spot() {
			return &katanHunts[i]
		}
	}
	return nil
}

func (w *World) appendKatanHunts(entries []proto.AssistScript, e *entity) []proto.AssistScript {
	if e.aiActor != nil || !e.eventNow(35) || e.eventDone(35) {
		return entries
	}
	atSite := false
	for _, candidate := range katanHunts {
		if candidate.at(e) {
			atSite = true
			break
		}
	}
	for _, k := range katanHunts {
		if !w.currentFish(e, k) {
			continue
		}
		for _, p := range e.pets.Pets {
			if katanProspect(p) && p.TempNo == k.temp && p.Level < 25 {
				entries = append(entries, w.fishPracticeEntry(e, k))
				break
			}
		}
		if !k.at(e) {
			if !atSite && w.fishCandidateBlock(e, k) == "" && (e.floor != 200 || k.floor == 200) {
				entries = append(entries, w.fishSiteEntry(e, k))
			}
			continue
		}
		id := k.spot().assistID()
		if _, _, ok := w.playerCaptureDestination(id); !ok {
			continue
		}
		entries = append(entries, proto.AssistScript{ID: id, Title: fmt.Sprintf("卡坦捉鱼 · 捕捉 %d–%d 级%s", k.low, k.high, k.pet), Native: true, Category: "抓宠", Folder: "版本任务 › 1.82", Purpose: "原地遇敌，捕获一只后停止。自行练到恰好 25 级，交宠前核对格位。", Reason: w.playerCaptureBlock(e, k.spot()), Steps: []string{"单独行动，留一格宠位。建议带会手下留情的战宠。", "本轮最多寻找一小时，可随时暂停。交宠需本人确认。"}})
	}
	return entries
}

func (w *World) currentFish(e *entity, k katanCatch) bool {
	route := airlineFishSam
	if k.floor == 200 {
		route = airlineFishQika
	}
	wanted, ok := katanSite(route, w.exItemCheck(e, 2607, exEq))
	return ok && wanted == k
}

func (w *World) fishCandidateBlock(e *entity, k katanCatch) string {
	if e.aiActor != nil || !e.eventNow(35) || e.eventDone(35) || !w.currentFish(e, k) {
		return "请核对卡坦委托和背包捕获证明，刷新目录"
	}
	seen := false
	for i, it := range e.inv {
		if it != nil && it.ID == 2607 {
			if i < data.EquipSlots || seen || it.count() != 1 {
				return "请先核对装备或重复的捕获证明"
			}
			seen = true
		}
	}
	for _, p := range e.pets.Pets {
		if katanProspect(p) && p.TempNo == k.temp {
			return "已携带" + k.pet + "，请先核对等级和格位"
		}
	}
	for _, p := range e.pets.Pool {
		if katanProspect(p) && p.TempNo == k.temp {
			return "寄放中已有" + k.pet + "，请先核对"
		}
	}
	if e.char.Level+5 < k.low && !w.pickAllPets(e) {
		return "人物等级不足以捕捉" + k.pet
	}
	return ""
}

func (w *World) fishHuntBlock(e *entity, k katanCatch) string {
	if why := w.fishCandidateBlock(e, k); why != "" {
		return why
	}
	if !k.at(e) {
		return fmt.Sprintf("请先到地图%d（%d,%d）", k.floor, k.x, k.y)
	}
	a := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if w.Rules.EncounterRate <= 0 || w.encounterBlocked(e) || a == nil || a.Index != k.area || !w.residentAreaOffersLevel(e, *a, k.temp, false, k.low) {
		return "请解除避敌并核对捉鱼遇敌区"
	}
	return ""
}

func (w *World) lockFishCapture(e *entity, c *playerAssistCapture, k katanCatch, cmd *battle.Command) {
	ft := e.fight
	if !c.caught && c.spot.matchesBattle(ft) && cmd.Target >= 0 && cmd.Target < len(ft.b.F) && w.fishHuntBlock(e, k) == "" {
		f := ft.b.F[cmd.Target]
		if k.matches(f) && f.Alive() && f.Enemy() && w.offerCapture(e, ft.b.F[ft.slot], f) {
			cmd.CaptureOnly = f
			return
		}
	}
	*cmd = battle.Command{Kind: battle.Guard, Target: -1}
}
