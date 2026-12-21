package world

import (
	"fmt"
	"slices"
	"strings"

	"sa/server/internal/activities"
)

func residentScriptItemCounts(e *entity) map[int]int {
	count := make(map[int]int)
	for _, item := range e.inv {
		if item != nil {
			count[item.ID] += item.count()
		}
	}
	return count
}

func residentScriptPetCounts(e *entity) map[string]int {
	count := make(map[string]int)
	for _, pet := range e.pets.Pets {
		if pet != nil {
			count[pet.Name]++
		}
	}
	for _, pet := range e.pets.Pool {
		if pet != nil {
			count[pet.Name]++
		}
	}
	return count
}

func (w *World) observeResidentScriptOutcome(e *entity) residentScriptExperience {
	run := e.aiActor.resident.script
	seconds := 0
	if !run.entryAt.IsZero() {
		seconds = max(1, int(w.now().Sub(run.entryAt).Seconds()))
	}
	o := residentScriptExperience{
		Seconds: seconds,
		Gold:    e.char.Gold - run.entryGold, XP: run.earnedXP,
		Levels:       run.earnedLevels,
		StoredPets:   run.storedPets,
		Deaths:       run.deaths,
		CasualtyCost: run.casualtyCost,
		Rebirths:     max(0, e.char.Trans-run.entryRebirth),
		QuestChanged: e.char.EndEvents != run.entryEvents || e.char.NowEvents != run.entryActive,
	}
	items := residentScriptItemCounts(e)
	for id, count := range items {
		if count > run.entryItems[id] {
			o.ItemIDs = append(o.ItemIDs, id)
		}
	}
	for id, count := range run.entryItems {
		if d := w.game.Items[id]; d != nil && count > items[id] {
			o.InputValue += (count - items[id]) * max(0, d.Cost)
		}
	}
	pets := residentScriptPetCounts(e)
	for name, count := range pets {
		if count > run.entryPetNames[name] {
			o.Pets = append(o.Pets, name)
		}
	}
	for name, count := range run.entryPetNames {
		o.SpentPets += max(0, count-pets[name])
	}
	o.SpentMainPet = o.SpentPets > 0 &&
		(run.entryBattlePet != nil && !slices.Contains(e.pets.Pets[:], run.entryBattlePet) && !slices.Contains(e.pets.Pool, run.entryBattlePet) ||
			run.entryMount != nil && !slices.Contains(e.pets.Pets[:], run.entryMount) && !slices.Contains(e.pets.Pool, run.entryMount))
	slices.Sort(o.ItemIDs)
	slices.Sort(o.Pets)
	o.ItemIDs = o.ItemIDs[:min(8, len(o.ItemIDs))]
	return o
}

func (w *World) residentScriptOutcomeText(o residentScriptExperience) string {
	fields := []string{fmt.Sprintf("用时 %.1f 分钟，石币 %+d", float64(o.Seconds)/60, o.Gold)}
	if o.InputValue > 0 {
		fields = append(fields, fmt.Sprintf("消耗道具目录估值 %d 石币", o.InputValue))
	}
	if o.SpentPets > 0 {
		fields = append(fields, fmt.Sprintf("宠物净减少 %d 只", o.SpentPets))
	}
	if o.StoredPets > 0 {
		fields = append(fields, fmt.Sprintf("寄放 %d 只宠物", o.StoredPets))
	}
	if o.XP > 0 || o.Levels > 0 {
		fields = append(fields, fmt.Sprintf("经验增加 %d、升 %d 级", o.XP, o.Levels))
	}
	if o.CasualtyCost > 0 {
		fields = append(fields, fmt.Sprintf("人物倒下 %d 次，战斗净扣 %d 行为分", o.Deaths, o.CasualtyCost))
	}
	if o.Rebirths > 0 {
		fields = append(fields, fmt.Sprintf("人物转生 %d 次", o.Rebirths))
	}
	if o.QuestChanged {
		fields = append(fields, "任务阶段有进展")
	}
	var items []string
	for _, id := range o.ItemIDs {
		if d := w.game.Items[id]; d != nil {
			items = append(items, d.Name)
		}
	}
	if len(items) > 0 {
		fields = append(fields, "道具净增 "+strings.Join(items, "、"))
	}
	if len(o.Pets) > 0 {
		fields = append(fields, "宠物净增 "+strings.Join(o.Pets, "、"))
	}
	return strings.Join(fields, " · ")
}

func (w *World) residentObservedScriptAdjustment(e *entity, state residentDecisionState, o residentScriptExperience) float64 {
	if o.Seconds <= 0 {
		return .6 // Legacy observations retained an outcome but did not record duration.
	}
	value := float64(o.Gold-o.InputValue) / float64(max(80, state.Reserve))
	value -= float64(o.CasualtyCost)
	value -= 3 * float64(o.SpentPets)
	if o.SpentMainPet {
		value -= 8
	}
	if o.QuestChanged {
		value += 4
	}
	value += 2 * float64(o.Levels)
	if w.game.Battle != nil && e.char.Level < MaxLevel {
		value += 25 * float64(o.XP) / float64(max(1, w.game.Battle.NextLevelExp(e.char.Level)))
	}
	if len(o.Pets) != 0 {
		value += w.residentQuestPetValue(e, o.Pets, 0, state)
	}
	for _, id := range o.ItemIDs {
		if d := w.game.Items[id]; d != nil {
			if gear, _ := w.residentRewardGearValue(e, d, state); gear > 0 {
				value += gear
			} else if state.Recovery < 4 && residentMeat(d) {
				value++
			}
		}
	}
	return min(3, max(-2, value/max(1, float64(o.Seconds)/60)))
}

func (w *World) residentKnownScriptCraft(e *entity, program *activities.Script, state residentDecisionState) (float64, string, bool) {
	var args []string
	if d, ok := w.importedAssistRoutes[program.ID]; ok && d.craft != nil && d.craft.remote != nil {
		quote, reason := w.playerCraftQuote(e, d)
		if reason != "" {
			return 0, reason, true
		}
		if quote > w.residentDiscretionaryGold(e) {
			return 0, "先保留补给钱，再准备加工预算", true
		}
		args = d.craft.args
	} else {
		for _, instruction := range program.Code {
			if len(instruction) >= 5 && instruction[0] == "craft_ready" {
				args = instruction[1:]
				break
			}
		}
		if len(args) == 0 {
			return 0, "", false
		}
		if reason := w.residentScriptCraft(e, false, args); reason != "" {
			return 0, reason, true
		}
	}
	target := w.game.Items[scriptNumber(args[0])]
	if w.hasItem(e, target.ID) {
		return 0, "已经持有这件成品，先使用或处理手上的库存", true
	}
	materials := make([]int, 0, len(args)-2)
	for _, raw := range args[2:] {
		materials = append(materials, scriptNumber(raw))
	}
	crafter := w.residentRecipeCrafter(e, strings.Split(args[1], "|"))
	slot := residentGearSlot(e, target, w.residentItemValue)
	sellOnly := slot >= 0 && w.residentEquipmentOfferValue(target) <= w.residentItemValue(e.inv[slot])
	if sellOnly {
		gear, _ := w.residentRewardGearValue(e, target, state)
		sample := e.aiActor.resident.craftExperience[residentCraftKey(target.ID, crafter.TempNo)]
		net, _ := sample.netQuote(w.craftMaterialValue(materials))
		if gear <= 0 || sample.PricedAttempts < 3 || net <= 0 {
			return 0, "装备够用，暂未实测出可出售的利润", true
		}
	}
	value, note := w.residentCraftOpportunity(e, crafter, state, target.ID, materials)
	if sellOnly {
		note = "计划出售成品 · " + note
	}
	return value, note, true
}
