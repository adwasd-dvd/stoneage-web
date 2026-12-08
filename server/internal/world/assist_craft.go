package world

import (
	"fmt"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

const whiteStoneAssistID = "assa-9d2a4c311d06"
const whiteStoneShieldID = "assa-571881e552f2"
const whiteStoneBeltID = "assa-591697224e6c"

type assistCraftRecipe struct {
	args     []string
	counters map[int]activities.Point
	remote   *assistCraftExcursion
}

func (w *World) loadImportedAssistCraft(programs []*activities.Script) {
	for _, program := range programs {
		if program.Unavailable != "" || program.ID != whiteStoneAssistID && program.ID != whiteStoneShieldID && program.ID != whiteStoneBeltID {
			continue
		}
		destination, err := w.compileWhiteStoneAssist(program)
		if err != nil {
			w.log.Warn("旧脚本不能用于真人加工", "script", program.ID, "error", err)
			continue
		}
		w.importedAssistRoutes[program.ID] = destination
	}
}

func (w *World) compileWhiteStoneAssist(program *activities.Script) (residentTrainingDestination, error) {
	const workshop = 1009
	args := []string{"2111", "112|34", "11826", "11836", "11846"}
	var remote *assistCraftExcursion
	switch program.ID {
	case whiteStoneShieldID:
		args = []string{"2109", "112|34", "11806", "11846", "12006"}
		remote = &assistCraftExcursion{material: 12006, floor: 1402, counter: activities.Point{14, 13}, feather: 1400, legs: katamCraftLegs}
	case whiteStoneBeltID:
		args = []string{"2110", "112|34", "11856", "11886", "11846"}
		remote = &assistCraftExcursion{material: 11856, floor: 7309, counter: activities.Point{13, 10}, legs: fireCraftLegs}
	}
	var ready, process, featherShop bool
	start, end := -1, -1
	counters := make(map[int]activities.Point)
	for i, line := range program.Code {
		if len(line) == 0 {
			continue
		}
		switch line[0] {
		case "craft_ready":
			ready = slices.Equal(args, line[1:])
		case "craft_process":
			process = slices.Equal(args, line[1:])
		case "useitem":
			if slices.Equal(line, []string{"useitem", "feather:1000"}) {
				start = i + 1
			}
		case "label":
			if end < 0 && slices.Equal(line, []string{"label", "开始"}) {
				end = i
			}
		case "buy":
			if slices.Equal(line, []string{"buy", "feather:1000", "1"}) {
				featherShop = true
			}
			if remote != nil && program.ID == whiteStoneShieldID && slices.Equal(line, []string{"buy", "酸石", "1"}) &&
				i >= 8 && slices.Equal(program.Code[i-8], []string{"walkpos", "25", "17"}) &&
				slices.Equal(program.Code[i-3], []string{"w", "0", "0", "C"}) {
				counters[11806] = activities.Point{27, 17}
			}
			if len(line) != 5 || line[2] != "1" {
				continue
			}
			for _, raw := range args[2:] {
				id := scriptNumber(raw)
				if item := w.game.Items[id]; item != nil && item.Name == line[1] {
					if point, ok := scriptPoint(line[3:]); ok {
						counters[id] = point
					}
				}
			}
		case "review":
			process = process || remote != nil && scriptArg(line, 1) == "ll"
		}
	}
	for _, raw := range args[2:] {
		item := w.game.Items[scriptNumber(raw)]
		if item == nil || !item.CanMergeFrom || item.DropAtLogout || item.VanishDrop {
			return residentTrainingDestination{}, fmt.Errorf("本服没有可安全合成的材料 %s", raw)
		}
	}
	if remote != nil {
		delete(counters, remote.material)
		ready = w.validCraftExcursion(remote)
	}
	expectedCounters := len(args) - 2
	if remote != nil {
		expectedCounters--
	}
	if program.Floor != fishingVillage || !ready || !process || !featherShop || start < 0 || start >= end || len(counters) != expectedCounters {
		return residentTrainingDestination{}, fmt.Errorf("配方、购物路线或材料柜台与已核对的脚本不符")
	}
	var walk [][]string
	for _, line := range program.Code[start:end] {
		if len(line) > 0 {
			walk = append(walk, line)
		}
	}
	walk = append(walk, []string{"end"})
	route := &activities.NativeRoute{ID: program.ID, Title: program.Title, Purpose: "按配方采购缺少的材料，由适合的战宠加工一次", Level: 1,
		Steps: []activities.NativeRouteStep{{Floor: fishingVillage, To: samugirCircuit.villageFloor, Action: activities.RouteUseFeather,
			At: program.Anchor, Note: "使用精灵的羽毛前往萨姆吉尔村"}}}
	if remote != nil && remote.feather == 0 {
		route.WildBattles = activities.RouteEscapeWild
	}
	route, err := w.compileImportedAssistWalks(route, reviewedAssistImport{targetFloor: workshop}, walk, samugirCircuit.villageFloor, activities.Point{92, 99})
	if err != nil {
		return residentTrainingDestination{}, err
	}
	return residentTrainingDestination{name: route.Title, level: route.Level, floor: workshop, script: route,
		anchor: aiWaypoint{x: route.Destination.At[0], y: route.Destination.At[1]}, craft: &assistCraftRecipe{args: args, counters: counters, remote: remote}}, nil
}

func (w *World) playerCraftOffer(d residentTrainingDestination, material *data.ItemDef) residentSupplyPurchase {
	at, found := d.craft.counters[material.ID]
	floor := d.floor
	if remote := d.craft.remote; remote != nil && remote.material == material.ID {
		at, floor, found = remote.counter, remote.floor, true
	}
	if !found {
		return residentSupplyPurchase{}
	}
	for _, shop := range w.floors[floor] {
		if shop.x != at[0] || shop.y != at[1] || shop.npc == nil || shop.hidden() || !ordinaryAIShop(shop) {
			continue
		}
		for _, good := range w.npcShopGoods(shop) {
			if good.def.ID == material.ID && good.fame <= 0 && good.price >= 0 {
				return residentSupplyPurchase{shop, good, 1}
			}
		}
	}
	return residentSupplyPurchase{}
}

func (w *World) playerCraftQuote(e *entity, d residentTrainingDestination) (int, string) {
	if target := w.game.Items[scriptNumber(d.craft.args[0])]; target != nil && w.hasItem(e, target.ID) {
		return 0, "已持有「" + target.Name + "」"
	}
	prep, reason := w.prepareScriptCraft(e, d.craft.args)
	if reason != "" {
		return 0, reason
	}
	var price int
	freeAtWorkshop := w.freeBagSlots(e)
	for _, material := range prep.missing {
		offer := w.playerCraftOffer(d, material)
		if offer.shop == nil {
			return 0, "找不到出售「" + material.Name + "」的原生商店"
		}
		price += offer.good.price
	}
	if d.craft.remote != nil && w.craftNeedsExcursion(e, d) {
		travel, freed, blocked := w.craftExcursionQuote(e, d.craft.remote)
		if blocked != "" {
			return price, blocked
		}
		price += travel
		freeAtWorkshop += freed
	} else if destination := playerTrainingFeather(e, d); destination > 0 {
		if _, item := w.playerHeldFeather(e, destination); item != nil {
			if item.count() == 1 {
				freeAtWorkshop++
			}
		} else {
			offer := w.playerFeatherOffer(e, destination)
			if offer.shop == nil {
				return price, "请准备通往萨姆吉尔村的羽毛"
			}
			price += offer.good.price
		}
	}
	if freeAtWorkshop <= len(prep.missing) {
		return price, "加工需要预留材料格和一个成品格"
	}
	if price > e.char.Gold {
		return price, fmt.Sprintf("准备路线和材料需要 %d 石币", price)
	}
	return price, ""
}

func (w *World) stepPlayerAssistCraft(e *entity, task *playerAssistTask) {
	d := task.training.destination
	prep, reason := w.prepareScriptCraft(e, d.craft.args)
	if reason != "" {
		w.pausePlayerAssistTask(e, reason)
		return
	}
	if len(prep.missing) > 0 {
		w.buyAssistCraftSupply(e, task, w.playerCraftOffer(d, prep.missing[0]), prep.missing[0].Name)
		return
	}
	if w.now().Unix()-e.lastMerge < 1 {
		task.sendStatus(e, "running", "等待原生加工冷却", false)
		return
	}
	before := *e.inv
	if e.aiActor != nil && e.aiActor.resident != nil {
		w.tryResidentCraft(e, prep.crafter, prep.slots, prep.target.ID)
	} else {
		w.petMerge(e, prep.crafter, prep.slots)
	}
	w.finishPlayerAssistTask(e, "done", "加工一次 · "+w.scriptCraftOutcome(e, before, d.craft.args[2:]))
}

func (w *World) playerCraftDescription(recipe *assistCraftRecipe) string {
	var materials []string
	for _, id := range recipe.args[2:] {
		if item := w.game.Items[scriptNumber(id)]; item != nil {
			materials = append(materials, item.Name)
		}
	}
	return strings.Join(materials, "、")
}
