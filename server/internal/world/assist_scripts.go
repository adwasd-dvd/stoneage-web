package world

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

// Script outputs are search hints only. Never include them in the items
// the player authorizes a quest to spend.
func (w *World) addAssistProduct(entry *proto.AssistScript, id int) {
	if id <= 0 {
		return
	}
	def := w.game.Items[id]
	if def == nil || def.Name == "" || slices.ContainsFunc(entry.Products, func(p proto.AssistProduct) bool { return p.ID == id }) {
		return
	}
	entry.Products = append(entry.Products, proto.AssistProduct{ID: id, Name: def.Name})
}

// Keep search metadata out of plan previews, which are compared on confirmation.
func (w *World) addCatalogContractProducts(entry *proto.AssistScript, script *activities.Script) {
	if entry.Contract == "" || script.Contract == nil {
		return
	}
	for _, item := range script.Contract.Produces.Items {
		w.addAssistProduct(entry, item.ID)
	}
}

// Native scripts without an activity plan. Only index fixed hand-in rewards,
// not a random draw or a possible intermediate drop.
var fixedCatalogProducts = map[string]int{
	mineID: 2474, cedarID: 2481, gemsID: 2765, radishTradeID: 19704, haroID: 2427, goayaMailID: 1206,
	janID: 2489, sadonID: 2450, rexID: 2527, garunaBon: 2506, garunaParu: 2506,
}

func (w *World) AssistCatalog(charID int) {
	w.AssistCatalogRequest(charID, 0)
}

func (w *World) AssistCatalogRequest(charID, checkSeq int) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil {
			return
		}
		entries := []proto.AssistScript{w.playerAssistRebirthEntry(e), w.darkChainEntry(e)}
		entries = append(entries, w.mmGoalEntries(e)...)
		jot, _ := w.jotEntry(e)
		bon, _ := w.oreEntry(e, garunaBon)
		paru, _ := w.oreEntry(e, garunaParu)
		gems, _ := w.gemEntry(e)
		sadon, phase := w.sadonEntry(e)
		if sadon.Reason == "" {
			k := w.sadonKnowledge(e, sadon, phase)
			if k.Phase == "unconfirmed" {
				sadon.Purpose += " " + k.Next
			} else {
				sadon.Purpose += " 当前步骤为" + k.Next + "。"
			}
		}
		rex, _ := w.rexEntry(e)
		jan, _ := w.janEntry(e)
		mail, _ := w.goayaMailEntry(e)
		herb, _ := w.haroEntry(e)
		entries = append(entries, jot, w.sotEntry(e), w.radishEntry(e), w.radishTradeEntry(e), herb, mail, gems, w.cedarEntry(e), w.mineEntry(e), w.yamTripEntry(e), w.samugirStoreCatalog(e), w.marjuApproachEntry(e), w.mengCatalogEntry(e), w.dreamCatalog(e), w.antelopeCatalog(e), w.compassPrizeEntry(e), w.formationEntry(e), sadon, rex, jan, bon, paru, w.ranchEntry(e))
		if a, _ := w.blueEntry(e); a.ID != "" {
			entries = append(entries, a)
		}
		if a, _ := w.kelMedicine(e); a.ID != "" {
			entries = append(entries, a)
		}
		if a, _ := w.kelEntry(e); a.ID != "" {
			entries = append(entries, a)
		}
		if a, _ := w.kaluEntry(e); a.ID != "" {
			entries = append(entries, a)
		}
		if a, _ := w.mmFordSupplyEntry(e); a.ID != "" {
			entries = append(entries, a)
		}
		for i := range entries {
			w.addAssistProduct(&entries[i], fixedCatalogProducts[entries[i].ID])
		}
		for i := range dragonRewards {
			a, _ := w.dragonEntry(e, &dragonRewards[i])
			w.addAssistProduct(&a, dragonRewards[i].item)
			entries = append(entries, a)
		}
		if e.floor == 20807 && e.eventDone(17) {
			entries = append(entries, w.dragonReturnEntry(e))
		}
		if leg := w.sotCHotelOnlyEntry(e); leg.ID != "" {
			entries = append(entries, leg)
		}
		if buy := w.sotReturnEntry(e); buy.ID != "" {
			// The shop has already verified this exact return ticket. Keep
			// its ID in the catalog only, separate from payment consent.
			_, next := sotProgress(e)
			w.addAssistProduct(&buy, sotShop(next, e.floor).item)
			entries = append(entries, buy)
		}
		entries = append(entries, w.playerCaveCampaignEntry(e), w.playerHeroCampaignEntry(e))
		entries = append(entries, w.playerCareEntry(e, careClinic), w.playerCareEntry(e, careCharm), w.playerSupplyEntry(e))
		if w.experienceLearningEnabled() {
			for _, script := range w.experienceScripts {
				entries = append(entries, w.experienceScriptEntry(e, script))
			}
		}
		for _, journey := range w.learnedJourneys {
			if journey.Practice == nil {
				entries = append(entries, w.playerJourneyEntry(e, journey))
			}
		}
		if e.aiActor == nil && !e.eventDone(35) {
			entries = append(entries, w.katanVisitEntry(e))
		}
		if w.hasFishToTrain(e) {
			entries = append(entries, w.fishAbuEntry(e, false))
			if e.floor == 200 {
				entries = append(entries, w.fishAbuEntry(e, true))
			}
		}
		entries = w.appendKatanHunts(entries, e)
		if _, _, ok := w.playerCaptureDestination(doctorKatanSpot.assistID()); ok {
			entries = append(entries, w.doctorHuntEntry(e))
		}
		for _, spot := range babyHuntSpots {
			if available, name, ok := w.playerCaptureDestination(spot.assistID()); ok {
				entries = append(entries, w.playerCaptureEntry(e, available, name))
			}
		}
		if fromUli(e.floor) {
			flight := proto.AssistScript{ID: playerQuestPrefix + marlonFlightID, Title: marlonFlight.Title, Category: "任务", Folder: "版本任务 › 1.82", Native: true, Purpose: marlonFlight.Stage[0].Title}
			w.describeAssistQuestStep(e, marlonFlight, &flight)
			entries = append(entries, flight)
		}
		for _, plan := range residentActivities {
			if plan.ID == kugaVisitID {
				continue
			}
			entry := proto.AssistScript{ID: playerQuestPrefix + plan.ID, Title: plan.Title, Category: "任务",
				Purpose: "按角色实际进度执行原生任务", Native: true, ConfirmPet: playerAssistNeedsPetConfirmation(e, plan)}
			if script := princessScript(plan.ID); script != nil {
				entry.Folder = "版本任务 › 4.0"
				entry.Purpose = script.Purpose
			}
			if lovePlan(plan.ID) {
				entry.Folder = "版本任务 › 3.0"
				entry.Purpose = lovePurpose
			}
			if plan.ID == krakenPlan {
				entry.Folder = "版本任务 › 3.0"
				entry.Purpose = residentKrakenScript.Purpose
			}
			if plan.ID == kugaPlan {
				entry.Folder = "版本任务 › 3.0"
				entry.Purpose = residentKugaScript.Purpose
			}
			if plan.ID == saltPlan {
				entry.Folder = "版本任务 › 3.0"
				entry.Purpose = residentSaltScript.Purpose
			}
			if plan.ID == shellFlowerPlan {
				entry.Folder = "版本任务 › 1.82"
				entry.Purpose = residentShellFlowerScript.Purpose
			}
			if plan.ID == foobaPlan {
				entry.Folder = "版本任务 › 1.82"
				entry.Purpose = residentFoobaScript.Purpose
			}
			if plan.ID == foobaFatherPlan {
				entry.Folder = "版本任务 › 1.82"
				entry.Purpose = residentFoobaFatherScript.Purpose
			}
			if plan.ID == marjuPlan {
				entry.Folder = "版本任务 › 1.82"
				entry.Purpose = residentMarjuScript.Purpose
			}
			if plan.ID == yamPlan {
				entry.Folder = "版本任务 › 1.82"
				entry.Purpose = residentYamScript.Purpose
			}
			if plan.ID == mousePlan {
				entry.Folder = "版本任务 › 6.0"
				entry.Purpose = residentMouseScript.Purpose
			}
			w.addAssistProduct(&entry, plan.Reward.Item)
			w.addAssistProduct(&entry, plan.CompletionItem)
			entry.MaterialIDs = w.playerAssistSpendItems(e, plan)
			for _, itemID := range entry.MaterialIDs {
				if item := w.game.Items[itemID]; item != nil {
					name := item.Name
					if plan.ID == foobaPlan {
						name += "（至少十根，会收走全部同种骨头）"
					}
					entry.Materials = append(entry.Materials, name)
				} else {
					entry.Materials = append(entry.Materials, fmt.Sprintf("道具 %d", itemID))
				}
			}
			entry.GoldBudget = w.playerAssistQuestGoldQuote(e, plan)
			if plan.ID == marjuPlan && e.floor == 1300 && w.marjuShellFare(e) {
				entry.GoldBudget = sotReturnPrice
			}
			if plan.ID == heroWaterStonePlan {
				entry.Purpose = "按原生任务进度执行。采矿时优先留出背包空间收集任务矿石。" + miningSpaceGuide
			}
			entry.Steps = playerAssistPlanDisplaySteps(plan)
			if lovePlan(plan.ID) {
				slices.Reverse(entry.Steps)
			}
			w.describeAssistQuestStep(e, plan, &entry)
			if plan.ID == marjuPlan && entry.GoldBudget == sotReturnPrice && w.north34StoredFare(e) {
				entry.Purpose += " 可选在萨村落地时花 2000 石币补一张换花用的萨村单人羽毛。"
			}
			if plan.ID == shellFlowerPlan {
				if e.floor == 2000 && w.northFlowerReady(e) && w.hasItem(e, 13061) {
					entry.Purpose += " " + w.abuReturnHint(e)
				}
				if hint := w.northFlowerHint(e); hint != "" {
					entry.Purpose += " " + hint
				}
			}
			entries = append(entries, entry)
		}
		var byID map[string]*activities.Script
		for _, script := range w.assistPrograms {
			ref := script.ID
			if ref == residentRebirthScript.ID {
				continue
			}
			if route, ok := w.importedAssistRoutes[ref]; ok {
				entry := w.playerTrainingEntry(e, route)
				if ref == "s2-77647c455111" {
					entry.Title = "伊甸园 · 旧路线到（146,142）"
					entry.Purpose = "仅带路，园丁会移动。挖白萝卜请选「动物园 · 借铲子挖一次白萝卜」。"
				}
				if entry.Folder == "" {
					entry.Folder = script.Folder
				}
				entry.Maps = w.playerScriptMapNames(script)
				w.addCatalogContractProducts(&entry, script)
				entries = append(entries, entry)
				continue
			}
			if len(script.Code) == 1 && len(script.Code[0]) == 2 && script.Code[0][0] == "activity" {
				if _, ok := playerAssistPlan(playerQuestPrefix + script.Code[0][1]); ok {
					continue
				}
			}
			entry := proto.AssistScript{ID: ref, Folder: script.Folder, Title: script.Title, Category: script.Category, Purpose: script.Purpose}
			entry.Maps = w.playerScriptMapNames(script)
			entry.Steps, entry.Reason = w.playerScriptSteps(e, script)
			// A compiled client route has no server start command. Offer the
			// level warning only after all other entry and command checks.
			if script.Contract == nil && len(entry.Steps) > 0 && e.char.Level < script.AutoMinLevel {
				entry.Reason = fmt.Sprintf("建议达到 %d 级，当前 %d 级", script.AutoMinLevel, e.char.Level)
				entry.StartAnyway = true
			}
			if script.Contract != nil {
				// Not yet runnable by the panel (NPC dialogue): still show the
				// contract check the residents use, and why the panel does
				// not run it.
				w.describeScriptContract(e, script, &entry)
				if script.Composite() {
					if byID == nil {
						byID = make(map[string]*activities.Script, len(w.assistPrograms))
						for _, p := range w.assistPrograms {
							byID[p.ID] = p
						}
					}
					if _, err := w.compileScript2Route(script, byID); err != nil {
						entry.Reason = "真人面板暂不运行（" + err.Error() + "），居民可以运行"
					}
				}
			}
			w.addCatalogContractProducts(&entry, script)
			entries = append(entries, entry)
		}
		native := w.fishingTrainingTransport() != nil
		if native {
			for _, d := range trainingDestinations() {
				entries = append(entries, w.playerTrainingEntry(e, d))
			}
		}
		for _, destination := range residentTrainingDestinations {
			if !native || !duplicateTrainingPoint(destination) {
				entries = append(entries, w.playerTrainingEntry(e, destination))
			}
		}
		for i := range entries {
			// A post-Sig entry is guidance only. Do not regenerate the old
			// route's preflight, material offers or chain on the outgoing panel.
			if id := entries[i].ID; sigGateRoute(id) && w.sigGatePast(e) {
				old := entries[i]
				entries[i] = proto.AssistScript{ID: id, Title: "伊甸地下通道 · 席格后续进度", Folder: old.Folder, Category: old.Category, Native: old.Native, Reason: "此段已过，请按后续剧情提示操作"}
				w.describeSig(e, &entries[i])
				continue
			}
			w.describeEntryGaps(e, &entries[i])
			w.describeAssistHub(e, &entries[i])
			entry := &entries[i]
			switch entry.ID {
			case "quest:adult-rite":
				entry.Purpose = rebirthGuide[0].Text
			case caveCampaignID:
				entry.Purpose += "。" + rebirthGuide[1].Text
			case darkChainID:
				entry.Reason = w.darkDepartureReason(e)
				entry.StartAnyway = entry.Reason != "" && e.char.Trans < transMax
				if e.char.Trans >= transMax-1 {
					entry.Purpose = "80 级并完成四洞后，从吉鲁岛西侧或漆黑洞内接续，连做包含精灵王对话。" + w.rebirthDeliveryNote(e)
					entry.Steps[1] = "核对二转长老宠、任务进度与碎片"
				} else {
					entry.Purpose += " " + rebirthGuide[2].Text + w.rebirthDeliveryNote(e)
				}
			case residentRebirthScript.ID:
				entry.Purpose += "。从吉鲁岛西侧或洞内接续。" + w.rebirthDeliveryNote(e)
				if e.char.Trans < transMax-1 {
					entry.Purpose += "缺守护兽可改选「漆黑洞穴连做」。"
				} else {
					entry.Steps[0] = "核对四洞、二转长老宠、碎片和剩余属性点"
				}
			}
		}
		slices.SortFunc(entries, func(a, b proto.AssistScript) int {
			if (a.Reason == "") != (b.Reason == "") {
				if a.Reason == "" {
					return -1
				}
				return 1
			}
			if a.Category != b.Category {
				return strings.Compare(a.Category, b.Category)
			}
			return strings.Compare(a.Title, b.Title)
		})
		handoffs := append(w.assistHandoffs(e), w.northHandoffs(e, entries)...)
		handoffs = append(handoffs, w.giiruHandoffs(e, entries)...)
		handoffs = append(handoffs, w.southHandoffs(e, entries)...)
		e.client.Send(&proto.AssistCatalog{CheckSeq: checkSeq, Scripts: entries, Handoffs: handoffs})
	})
}

func (w *World) describeAssistQuestStep(e *entity, plan activities.Plan, entry *proto.AssistScript) {
	step, ok := w.playerActivityStep(e, plan)
	if ok && plan.ID == heroFireStonePlan && entry.GoldBudget > 0 && e.floor != 2000 && e.floor != 6000 {
		entry.Ticket = "前往" + w.assistFloorName(2000) + "的精灵羽毛（消耗 1 张）"
	} else if ok && plan.ID == heroFourStonesPlan && entry.GoldBudget > 0 {
		entry.Ticket = "前往" + w.assistFloorName(1000) + "的精灵羽毛（消耗 1 张）"
	} else if ok && step.Target.Action == "feather" && !deliveryPlan(plan.ID) && !(step.PlanID == "forestry-permit" && step.Target.To == 3300) {
		// Deliveries request consent at the flight itself, bound to a single prompt.
		entry.Ticket = "前往" + w.assistFloorName(step.Target.To) + "的精灵羽毛（消耗 1 张）"
	} else if ok && (step.Target.Action == caveDepartureFeather ||
		plan.RepeatTripAfter > 0 && w.playerCaveCanDepart(e, plan)) {
		entry.Ticket = "前往" + w.assistFloorName(plan.StartFeather) + "的精灵羽毛"
	}
	deliveryStarted := plan.ID == marjuPlan && (e.eventNow(37) || e.eventDone(37)) ||
		plan.ID == yamPlan && (e.eventNow(3) || e.eventDone(3))
	if (deliveryStarted || plan.Event > 0 && e.eventNow(plan.Event)) && !w.nativeActivityComplete(e, plan) {
		// A quest the character has taken stays on the panel even while it
		// cannot continue from here (#660).
		entry.Progress = "已接下任务，进度保存在角色身上"
	}
	switch {
	case plan.ID == shellFlowerPlan && e.eventDone(2) && !w.hasItem(e, 2415):
		entry.Reason = w.flowerRecoveryHint(e)
	case plan.ID == kugaPlan && w.nativeActivityComplete(e, plan):
		entry.Reason = "带路已结束。" + w.kugaAfterEigior(e)
	case w.nativeActivityComplete(e, plan):
		entry.Reason = "这个角色已经完成任务"
	case questApproachOnly(e, plan):
		p := w.questWalkPreview(e, plan)
		entry.Reason, entry.StartAnyway = p.reason, p.ready
	case !ok:
		entry.Reason = w.playerAssistUnavailable(e, plan)
		entry.StartAnyway = plan.ID == "dream-light" || strings.HasPrefix(plan.ID, "dream-deliver-")
	case step.Blocked != "":
		entry.Reason = step.Blocked
		entry.StartAnyway = plan.ID == "dream-light" && step.BagNeed > 0
	default:
		entry.Purpose = step.Task
		if plan.ID == shellFlowerPlan {
			entry.Purpose += "。交出贝壳后需重新取得才能进入英雄岛。"
		}
		if _, blocked := w.activityStartGaps(e, plan, step, e.char.Gold); blocked != "" {
			entry.Reason = blocked // the route ahead cannot be continued (#660)
		}
	}
	if plan.ID == foobaPlan && !w.nativeActivityComplete(e, plan) {
		entry.Purpose = w.foobaProgress(e) + "。" + entry.Purpose
	}
}

func playerAssistPlanDisplaySteps(plan activities.Plan) []string {
	return playerAssistPlanDisplayStepsNested(plan, map[string]bool{})
}

func playerAssistPlanDisplayStepsNested(plan activities.Plan, ancestors map[string]bool) []string {
	if ancestors[plan.ID] {
		return nil
	}
	ancestors[plan.ID] = true
	defer delete(ancestors, plan.ID)
	var steps []string
	for _, stage := range plan.Stage {
		if stage.Title != "" && !slices.Contains(steps, stage.Title) {
			steps = append(steps, stage.Title)
		}
		if stage.Subplan == "" {
			continue
		}
		child, ok := playerAssistPlan(playerQuestPrefix + stage.Subplan)
		if !ok {
			continue
		}
		for _, childStep := range playerAssistPlanDisplayStepsNested(child, ancestors) {
			childStep = "  ↳ " + childStep
			if !slices.Contains(steps, childStep) {
				steps = append(steps, childStep)
			}
		}
	}
	return steps
}

// playerScriptMapNames indexes maps even when the client cannot run a program
// from its current location and therefore receives no executable steps.
func (w *World) playerScriptMapNames(script *activities.Script) []string {
	var names []string
	add := func(floor int) {
		if floor <= 0 {
			return
		}
		name := w.assistFloorName(floor)
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	add(script.Floor)
	for _, entry := range script.Entries {
		add(entry.Floor)
	}
	for _, command := range script.Code {
		if len(command) >= 2 && command[0] == "waitmap" {
			floor, _ := strconv.Atoi(command[1])
			add(floor)
		}
	}
	return names
}

func (w *World) playerScriptSteps(e *entity, script *activities.Script) ([]string, string) {
	if script.Unavailable != "" {
		return nil, script.Unavailable
	}
	if script.StartFeather != 0 || script.StartItem != "" {
		return nil, "该脚本的启程道具流程暂只供居民使用"
	}
	if script.Contract != nil && e.char.Level < script.AutoMinLevel {
		return nil, fmt.Sprintf("需要达到 %d 级", script.AutoMinLevel)
	}
	for _, id := range script.RequiredItems {
		if !w.hasItem(e, id) {
			if item := w.game.Items[id]; item != nil {
				return nil, "缺少道具：" + item.Name
			}
			return nil, "缺少脚本要求的道具"
		}
	}
	hasEntry := len(script.Entries) == 0 && (script.Floor <= 0 || script.Floor == e.floor)
	for _, entry := range script.Entries {
		hasEntry = hasEntry || entry.Floor == e.floor
	}
	if !hasEntry {
		return nil, "请先到脚本的起始地图"
	}
	var steps []string
	for _, command := range script.Code {
		if len(command) == 0 || command[0] == "label" {
			continue
		}
		if !publicAssistCommand(command) {
			return nil, "此脚本包含尚未开放给真人的任务或交互指令"
		}
		steps = append(steps, strings.Join(command, " "))
	}
	if len(steps) == 0 || len(steps) > 50 {
		return nil, "该脚本尚未开放给真人"
	}
	return steps, ""
}

func publicAssistCommand(command []string) bool {
	var count, max int
	switch command[0] {
	case "walkpos", "chmap", "waitpos":
		count, max = 2, 4095
	case "waitmap":
		count, max = 1, 65535
	case "encounter":
		count, max = 1, 100
	case "waitbattle", "end":
		return len(command) == 1
	default:
		return false
	}
	if len(command) != count+1 {
		return false
	}
	for _, arg := range command[1:] {
		n, err := strconv.Atoi(arg)
		if err != nil || n < 0 || n > max || command[0] == "encounter" && n == 0 {
			return false
		}
	}
	return true
}
