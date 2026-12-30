package world

import (
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// Returns after a native action or wait so one scheduled turn never invokes
// several movement or interaction operations in a row.
func (w *World) executeResidentScriptLine(e *entity, run *residentScriptRun, op string, raw []string) bool {
	if op != "pause" {
		run.equipmentPause = residentScriptFrame{}
	}
	a := run.args(e, raw)
	if q := run.help; q != nil && q.choice == "walking" {
		// Bind every move to the original entrance. A relocation, different
		// landing or a newly conditional door invalidates this recovery.
		cp := q.plan.Checkpoint
		point, ok := run.walkTarget(e.floor, op, a)
		_, warp := w.game.WarpAt(e.floor, point[0], point[1])
		valid := !warp && !e.busy() && e.window == nil && e.party == nil
		if cp.TargetFloor != 0 && run.residentScriptFrame == run.retryFrame {
			landing, open := w.interpreterLanding(e, run, point)
			valid = open && q.plan.landing == landing
		}
		if !ok || !valid || q.from != (assistRoutePoint{e.floor, e.x, e.y}) ||
			run.residentScriptFrame != run.retryFrame || cp.Action != op || cp.Target != point ||
			cp.Floor != e.floor || q.ledger == nil || q.ledger != e.aiActor.resident.workLedger ||
			q.ledger.fromPreviousLife(e) || !w.residentLedgerPlannerEnabled() {
			w.finishResidentScript(e, "求助后位置或入口条件已变化，请重新核对原路线", false)
			return true
		}
	}
	fail := func(reason string) bool {
		w.retryResidentScript(e, reason, "")
		return true
	}
	native := func() bool {
		run.advance()
		run.stagnant = 0
		run.acted = true
		run.lastFloor = 0 // Do not rewind past a completed native interaction.
		return true
	}
	switch op {
	case "label":
	case "forage_budget", "sell_supply":
		return w.stepResidentForageScript(e, run, op)
	case "settle_freight":
		return w.stepResidentFreightScript(e, run)
	case "settle_jiajia_freight":
		return w.stepResidentJiajiaFreightScript(e, run)
	case "hunt_baby":
		return w.stepResidentCaptureScript(e, run)
	case "rebirth":
		n := w.residentRebirthNPC(e)
		if n == nil {
			w.finishResidentScript(e, "人物转生前置未满足，或身上带着会触发宠物转生的玛蕾菲雅", false)
			return true
		}
		done, blocked := w.stepResidentRebirth(e, n)
		if blocked != "" {
			return fail(blocked)
		}
		if done {
			w.finishResidentScript(e, "已完成精灵王的原生转生对话", true)
		}
		return true
	case "review":
		reason := fmt.Sprintf("原生动作待核对 · %s · %s", scriptArg(a, 0), scriptArg(a, 1))
		w.rememberResidentScriptOutcome(e, false)
		w.recordAIProfile(e.aiActor, "脚本待修", fmt.Sprintf("%s [%s] 第 %d 行 · 地图 %d (%d,%d) · %s",
			run.script.Title, run.script.ID, run.script.Line(run.pc), e.floor, e.x, e.y, reason))
		w.finishResidentScript(e, reason, false)
		return true
	case "craft_route":
		w.stepResidentCraftRoute(e, run)
		return true
	case "craft_ready", "craft_process":
		reason := w.residentScriptCraft(e, op == "craft_process", a)
		if reason != "" {
			w.finishResidentScript(e, reason, false)
			return true
		}
		if op == "craft_process" {
			return native()
		}
	case "deposit_pet":
		slot := w.residentDepositSlot(e, scriptArg(a, 0))
		if slot < 0 {
			if run.storedPets == 0 {
				w.finishResidentScript(e, "没有可寄放的同名闲置宠物，或仓库、预算不足", false)
				return true
			}
			break
		}
		stored, reason := w.residentPetPoolStep(e, slot)
		if reason != "" {
			return fail(reason)
		}
		if stored {
			run.storedPets++
			run.stagnant, run.retries, run.lastFloor = 0, 0, 0
			run.acted = true
		}
		return true
	case "pause":
		if run.acted && run.retries > 0 && run.equipmentPause == run.residentScriptFrame && run.retryFrame == run.residentScriptFrame && run.pc > 0 {
			// Retry the original branch, including the native bridge guard.
			// Never skip a pause just because the item is in the bag.
			line := run.script.Code[run.pc-1]
			if matched, _, ok := w.residentScriptCondition(e, run, "ifitem", line[1:]); ok && matched {
				run.retryFrame, run.retries = residentScriptFrame{}, 0
				run.pc--
				return false
			}
		}
		if run.acted {
			// A manual pause retains the frame for retries. Stop using the
			// temporary supplies policy while waiting for the intervention.
			run.releaseTemporaryRecovery()
			return fail("脚本要求在中途暂停并等待额外准备")
		}
	case "input":
		if run.vars[strings.ToLower(scriptArg(raw, 0))] == "" {
			return fail("脚本需要为角色选择任务分支或准备参数")
		}
	case "log":
		switch scriptArg(a, 0) {
		case "1", "回纪录点", "回记录点":
			if block := w.tryReturnHome(e); block != returnHomeAllowed {
				return fail(block.message())
			}
			run.returnedHome = true
			return native()
		case "0", "2", "重登", "原地":
			if w.requestResidentReentry(e) {
				return true
			}
			// Retry in place. Backtracking could repeat a paid interaction.
			// Temporary login restrictions must not start the checkpoint block window.
			blocked := run.blockedAt
			fail("当前状态不宜原地重登")
			if e.aiActor.resident.script == run {
				run.blockedAt = blocked
			}
			run.backtrack = false
			return true
		default:
			return fail("客户端断线命令未映射")
		}
	case "chname":
		if scriptArg(a, 0) != "人物" || scriptArg(a, 1) == "" {
			return fail("需要单独核对的宠物名称标记")
		}
		run.vars["@[人物名称]"] = a[1]
	case "activity":
		id := scriptArg(a, 0)
		for _, plan := range residentActivities {
			if plan.ID != id {
				continue
			}
			floor, x, y := e.floor, e.x, e.y
			if id == "five-brothers" && e.floor == 31706 && e.eventDone(31) && w.nativeActivityComplete(e, plan) && w.canDepartBrothers(e) {
				run.advance()
				return false
			}
			run.activityBlock = ""
			handled := w.pursueResidentActivity(e, id)
			// A rejected native walk returns false, unlike an unmet prerequisite.
			// Count either refusal, but never a timer wait or a successor script.
			if id == "hero-island-entry" && w.aiActors.fixedLevelingCampaign && residentCampaignProfile(e) && e.aiActor.resident.script == run {
				if run.activityBlock != "" {
					w.handleBlockedCampaignHeroEntry(e, run)
					return true
				}
				if handled {
					run.heroEntryBlock = residentActivityBlockStreak{}
				}
			}
			if handled {
				if e.floor != floor || e.x != x || e.y != y || e.fight != nil {
					run.stagnant = 0
				}
				return true
			}
			if w.now().Before(e.aiActor.resident.nextPetQuest) {
				run.stagnant = 0
				return true
			}
			if w.nativeActivityComplete(e, plan) {
				run.advance()
				return false
			}
			break
		}
		return fail("原生任务无法在当前地点或条件下接续")
	case "goto":
		if !run.jump(scriptArg(a, 0)) {
			return fail("跳转标签不存在")
		}
		return false
	case "call":
		to, ok := run.script.Jump(run.pc, scriptArg(a, 0))
		if !ok || !run.call(run.script, to) {
			return fail("子程序入口不存在或超过调用深度")
		}
		return false
	case "run":
		child := w.aiActors.scripts[scriptArg(a, 0)]
		if child != nil && child.Unavailable != "" {
			w.finishResidentScript(e, child.Unavailable, false)
			return true
		}
		if child == nil || !run.call(child, 0) {
			return fail("子脚本缺少可读版本、引用重名或超过调用深度")
		}
		return false
	case "return", "end", "exit":
		if op != "exit" && run.leaveFrame() {
			return false
		}
		run.pc = len(run.script.Code)
		return false
	case "dim":
		for _, name := range raw {
			if strings.HasPrefix(name, "-") {
				delete(run.vars, strings.ToLower(strings.TrimPrefix(name, "-")))
			} else {
				run.vars[strings.ToLower(name)] = ""
			}
		}
	case "let":
		if len(a) != 3 || !strings.HasPrefix(raw[0], "@") || strings.HasPrefix(raw[0], "@[") {
			return fail("变量赋值格式未识别")
		}
		if strings.EqualFold(a[2], "@[tick]") {
			a = append([]string(nil), a...)
			a[2] = strconv.FormatInt(w.now().UnixMilli(), 10)
		}
		if strings.HasPrefix(a[2], "@[") {
			return fail("该客户端系统变量没有原生对应项")
		}
		name := strings.ToLower(raw[0])
		value, ok := scriptArithmetic(run.vars[name], a[1], a[2])
		if !ok {
			return fail("脚本变量运算无效")
		}
		run.vars[name] = value
	case "if", "ifmap", "ifpos", "ifstone", "ifitem", "ifpet", "ifdlg", "iffight", "check":
		condition, target, ok := w.residentScriptCondition(e, run, op, a)
		if !ok {
			return fail("该条件缺少已核对的本服含义")
		}
		if condition {
			if op == "ifitem" && w.residentScriptBridge(e, run, run.pc) {
				return true
			}
			switch target {
			case "end", "return":
				if !run.leaveFrame() {
					run.pc = len(run.script.Code)
				}
			default:
				if label, ok := strings.CutPrefix(target, "call "); ok {
					to, found := run.script.Jump(run.pc, label)
					if !found || !run.call(run.script, to) {
						return fail("条件子程序无法调用")
					}
				} else if !run.jump(target) {
					return fail("条件成立，但跳转目标无效")
				}
			}
			return false
		}
		if op == "ifitem" && run.acted && run.singleEquipmentPrompt() {
			run.equipmentPause = residentScriptFrame{script: run.script, pc: run.pc + 1}
		}
	case "waitmap", "waitpos", "waitdlg", "waititem", "waitpet", "wait":
		return w.waitResidentScript(e, run, op, a)
	case "encounter", "waitbattle":
		return w.residentScriptBattleWait(e, run, op, a)
	case "walkpos", "chmap":
		if op == "walkpos" && w.jiajiaMountBridge(e, run) {
			return true
		}
		if op == "walkpos" && toothHandoff(run.script, run.pc) {
			guard := toothBattle.guard(w, e, toothBattle.point)
			if !run.toothAssigned || run.casualtyCost > 0 || !toothGuardian(guard) || !toothBattle.challenge(w, e, guard, &run.bridgeAttempted) {
				w.finishResidentScript(e, "未通过火的守护兽，请检查挑战条件和战宠状态", false)
			}
			return true
		}
		if b := sceneryBattleFor(run.script.ID); op == "walkpos" && b != nil {
			point, _ := scriptPoint(a)
			if guard := b.guard(w, e, point); guard != nil {
				if b == kinzoBattle && !run.bridgeAttempted && run.casualtyCost == 0 && w.switchKinzoAtGuard(e, guard, run.script) {
					return true
				}
				if run.casualtyCost > 0 || !b.challenge(w, e, guard, &run.bridgeAttempted) {
					w.finishResidentScript(e, b.wait, false)
				}
				return true
			}
		}
		// A restart can put a defeated guard back on an otherwise open bridge.
		if op == "walkpos" && run.resumed != nil && !run.bridgeAttempted && w.residentScriptBridge(e, run, run.pc-3) {
			return true
		}
		return w.walkResidentScript(e, run, op, a)
	case "delay":
		ms, err := strconv.Atoi(scriptArg(a, 0))
		if err != nil || ms < 0 {
			return fail("等待时长无效")
		}
		if ms > 0 {
			now := w.now()
			if run.waitPC != run.pc {
				run.waitPC, run.waitUntil = run.pc, now.Add(time.Duration(min(ms, 120000))*time.Millisecond)
			}
			run.stagnant = 0
			if now.Before(run.waitUntil) {
				if run.walk || run.fast {
					w.residentScriptPatrol(e, run)
				}
				return true
			}
		}
	case "set":
		if scriptArg(a, 0) == "召集居民" {
			purpose := scriptArg(a, 2)
			switch purpose {
			case "练级":
				purpose = "train"
			case "陪任务":
				purpose = "quest"
			}
			req, reason := w.startPartySummon(e, scriptNumber(scriptArg(a, 1)), purpose)
			if reason != "" {
				return fail(reason)
			}
			run.recruitment = req
			return native()
		}
		if w.residentScriptSetting(e, run, a) {
			return fail("尚未映射的辅助工具设置")
		}
	case "w", "talk":
		if s, ok := mmHunts[run.script.ID]; ok && !s.confirm(w, e, false) {
			return fail("灵石猎场守人已变化")
		}
		if to := mmFlightFloor(run.script.ID); to != 0 && (e.floor != 5540 || e.x != 500 || e.y != 647 || w.mmFlightBlock(e, run.script.ID) != "") {
			return fail("飞龙场入口或通行条件已变化")
		}
		return w.runResidentNPCAction(e, run, "当前位置没有唯一可交谈的原生 NPC", func() bool {
			return w.residentScriptTalk(e, op, a)
		}, native, fail)
	case "npc_keyword":
		return w.runResidentNPCAction(e, run, "当前位置没有识别这句任务暗语的原生 NPC", func() bool {
			return w.residentScriptKeyword(e, scriptArg(a, 0))
		}, native, fail)
	case "button":
		if s, ok := mmHunts[run.script.ID]; ok && !s.confirm(w, e, true) {
			return fail("灵石猎场守人窗口已变化")
		}
		label := scriptArg(a, 0)
		if to := mmFlightFloor(run.script.ID); to != 0 && !w.mmFlightConfirm(e, w.mmFlightGate(), to) {
			return fail("请核对飞龙场通行窗口")
		}
		if label == "任务日志" {
			break // Native task conditions read the real journal directly.
		}
		if run.rejectedNPCReply == run.residentScriptFrame {
			return fail(run.retryReason)
		}
		var recallBlock returnHomeBlock
		return w.runResidentNPCAction(e, run, "当前原生窗口没有相应按钮或选项", func() bool {
			if label == "记录点" || label == "返回记录点" {
				recallBlock = w.tryReturnHome(e)
				return recallBlock == returnHomeAllowed
			}
			ok := w.residentScriptButton(e, label)
			if ok && e.residentNPC.refused != "" {
				run.rejectedNPCReply = run.residentScriptFrame
			}
			return ok
		}, native, func(reason string) bool {
			if recallBlock != returnHomeAllowed {
				reason = recallBlock.message()
			}
			return fail(reason)
		})
	case "useitem":
		bag := run.paidBagResume
		if bag != nil && scriptArg(a, 0) != bag.name {
			w.finishResidentScript(e, "原步骤选中的羽毛已变更", false)
			return true
		}
		flight := w.takeLedgerFlight(e, run, scriptArg(a, 0))
		itemID, before := w.residentSupplyStepItem(e, run, scriptArg(a, 0))
		var feather activities.ContractItem
		var bagBefore int
		if bag != nil {
			feather.Name = bag.name
			bagBefore = w.contractItemCount(e, feather)
			if _, item := w.residentScriptNamedItem(e, bag.name); item != bag.ticket || bagBefore != 1 {
				// A native step can use a substitute without proving that it
				// spent the purchase credited by the model or guide.
				flight, itemID, before = nil, 0, 0
			}
		}
		use := func() bool {
			if !w.residentScriptUseItem(e, a) {
				return false
			}
			if bag != nil && (bagBefore < 1 || w.contractItemCount(e, feather) != bagBefore-1) {
				return false // require one actual use; a legacy step may keep a spare
			}
			w.settleResidentSupplyStep(e, run, itemID, before)
			native()
			w.confirmLedgerFlight(e, run, flight)
			if bag != nil {
				bag.settled = true
				w.detachPaidBagResume(bag)
				run.paidBagResume = nil
				w.clearResidentWorkBlock(e, bag.ledger, bag.key, w.now())
				w.aiActors.workLedgerStats.Resumed++
				w.recordAIProfile(e.aiActor, "台账", "实耗羽毛，接回原步骤 · "+run.script.Title)
				// The native warp saves money/pack before the interpreter advances.
				// Save again only after the receipt has been settled and PC advanced.
				w.saveProgress(e)
			}
			return true
		}
		if fordMountSource(run.entryID) != "" && run.script.ID == run.entryID && scriptArg(a, 0) == "feather:5000" {
			if !w.settleMountFlight(e, use) {
				return fail("福村羽毛无法使用")
			}
			return true
		}
		if !use() {
			if bag != nil {
				w.finishResidentScript(e, "原羽毛未能使用，放弃原步骤", false)
				return true
			}
			return fail("找不到道具，或其用途需要单独核对")
		}
		return true
	case "chpet":
		if !w.residentScriptChangePet(e, run, a) {
			return fail("宠物不存在或尚未满足出战、骑乘条件")
		}
		return native()
	case "buy", "sellitem":
		if !w.residentScriptShop(e, op, a) {
			return fail("当前没有匹配的原生商店或交易条件不足")
		}
		return native()
	case "petmail":
		if reason := w.residentScriptPetMail(e, a); reason != "" {
			return fail(reason)
		}
		return native()
	case "pickup":
		if !w.residentScriptPickup(e, scriptArg(a, 0)) {
			return fail("附近没有可拾取的指定道具")
		}
		return native()
	default:
		return fail("指令 " + op + " 需要原生动作映射")
	}
	run.advance()
	return false
}

func scriptArithmetic(old, op, value string) (string, bool) {
	if op == "=" {
		return value, true
	}
	x, ex := strconv.Atoi(old)
	y, ey := strconv.Atoi(value)
	if ex != nil || ey != nil {
		if op == "+" && len(old)+len(value) <= 240 {
			return old + value, true
		}
		return "", false
	}
	switch op {
	case "+":
		x += y
	case "-":
		x -= y
	case "*":
		x *= y
	case "/":
		if y == 0 {
			return "", false
		}
		x /= y
	default:
		return "", false
	}
	return strconv.Itoa(x), true
}

func scriptCompare(actual, op, want string) (bool, bool) {
	switch strings.ToUpper(op) {
	case "=":
		return actual == want, true
	case "!=", "<>":
		return actual != want, true
	case "LIKE":
		ok, err := path.Match(want, actual)
		return ok, err == nil
	}
	a, aErr := strconv.Atoi(actual)
	b, bErr := strconv.Atoi(want)
	if aErr != nil || bErr != nil {
		return false, false
	}
	switch op {
	case "<":
		return a < b, true
	case "<=":
		return a <= b, true
	case ">":
		return a > b, true
	case ">=":
		return a >= b, true
	}
	return false, false
}

func (w *World) residentScriptCondition(e *entity, run *residentScriptRun, op string, a []string) (bool, string, bool) {
	var actual, compare, want, target string
	switch op {
	case "ifmap", "ifpos", "ifdlg":
		if len(a) < 2 {
			return false, "", false
		}
		target = a[len(a)-1]
		switch op {
		case "ifmap":
			return e.floor == scriptNumber(a[0]), target, scriptNumber(a[0]) > 0
		case "ifpos":
			point, ok := scriptPoint(a)
			return (activities.Point{e.x, e.y} == point), target, ok && len(a) >= 3
		default:
			return scriptDialogMatches(e.window, a[0], scriptArg(a, 1)), target, len(a) == 3
		}
	case "if", "ifitem", "ifpet":
		if len(a) != 4 {
			return false, "", false
		}
		actual, compare, want, target = a[0], a[1], a[2], a[3]
		if op != "if" {
			return w.scriptInventoryCondition(e, run, op == "ifpet", false, actual, compare, want, target)
		} else if strings.HasPrefix(actual, "@") {
			return false, "", false
		}
	case "ifstone", "iffight":
		if len(a) != 3 {
			return false, "", false
		}
		compare, want, target = a[0], a[1], a[2]
		actual = strconv.Itoa(e.char.Gold)
		if op == "iffight" {
			actual = "0"
			if e.fight != nil {
				actual = strconv.Itoa(e.fight.room.turn + 1)
			}
		}
	case "check":
		if len(a) != 5 {
			return false, "", false
		}
		if a[0] == "座标" || a[0] == "坐标" {
			point, ok := scriptPoint(a[2:4])
			if !ok || (a[1] != "=" && a[1] != "!=" && a[1] != "<>") {
				return false, "", false
			}
			same := (activities.Point{e.x, e.y}) == point
			return same == (a[1] == "="), a[4], true
		}
		compare, want, target = a[2], a[3], a[4]
		switch a[0] {
		case "地图":
			if a[1] == "编号" {
				actual = strconv.Itoa(e.floor)
			} else if floor := w.game.Floors[e.floor]; floor != nil && a[1] == "名称" {
				actual = floor.Name
			}
		case "人物":
			hp, mp := w.maxHPMP(e)
			currentHP := e.char.HP
			if currentHP < 0 {
				currentHP = hp
			}
			switch strings.ToLower(a[1]) {
			case "名称":
				actual = e.name
				if label := run.vars["@[人物名称]"]; label != "" {
					actual = label
				}
			case "lv", "等级":
				actual = strconv.Itoa(e.char.Level)
			case "hp", "耐久":
				actual = strconv.Itoa(currentHP)
			case "hp%":
				actual = strconv.Itoa(100 * currentHP / max(hp, 1))
			case "mp", "气力":
				actual = strconv.Itoa(e.char.MP)
			case "mp%":
				actual = strconv.Itoa(100 * e.char.MP / max(mp, 1))
			case "石币":
				actual = strconv.Itoa(e.char.Gold)
			case "地图":
				actual = strconv.Itoa(e.floor)
			case "转生", "转身":
				actual = strconv.Itoa(e.char.Trans)
			case "exp", "经验":
				actual = strconv.Itoa(e.char.Exp)
			case "升级点数":
				actual = strconv.Itoa(e.char.Points)
			case "体力":
				actual = strconv.Itoa(e.char.Vital)
			case "腕力":
				actual = strconv.Itoa(e.char.Str)
			case "耐力":
				actual = strconv.Itoa(e.char.Tgh)
			case "速度":
				actual = strconv.Itoa(e.char.Dex)
			default:
				return false, "", false
			}
		case "道具", "宠物":
			return w.scriptInventoryCondition(e, run, a[0] == "宠物", true, a[1], compare, want, target)
		case "对话":
			return scriptDialogMatches(e.window, want, a[1]) == (compare != "!="), target, compare == "=" || compare == "!=" || strings.EqualFold(compare, "LIKE")
		case "任务":
			for _, task := range w.game.Quests {
				if ok, _ := scriptCompare(task.Name+" {"+task.State+"}", strings.ReplaceAll(compare, "!=", "="), want); ok && w.passCheck(e, task.Rule) {
					return compare != "!=", target, true
				}
			}
			return compare == "!=", target, compare == "=" || compare == "!=" || strings.EqualFold(compare, "LIKE")
		default:
			return false, "", false
		}
	}
	ok, valid := scriptCompare(actual, compare, want)
	return ok, target, valid
}

func (w *World) residentScriptInventoryValue(e *entity, pet bool, subject, want string) string {
	if subject == "空位" {
		if pet {
			return strconv.Itoa(e.pets.freeCount())
		}
		return strconv.Itoa(w.freeBagSlots(e))
	}
	// A slot answers with its item's name; a travel feather asked for by its
	// destination (feather:<floor>) answers with that reference.
	slotValue := func(item *Item) string {
		if strings.HasPrefix(want, "feather:") && scriptItemMatches(w.itemDef(item), w.itemName(item), want) {
			return want
		}
		return w.itemName(item)
	}
	if lo, hi, ok := scriptSlotRange(subject); ok && !pet {
		// A range answers with the first item in it that matches.
		for n := lo; n <= hi; n++ {
			if item, ok := scriptSlotItem(e, n); ok && item != nil && scriptItemMatches(w.itemDef(item), w.itemName(item), want) {
				return slotValue(item)
			}
		}
		return ""
	}
	if slot := scriptNumber(subject); slot > 0 {
		if pet && slot <= len(e.pets.Pets) {
			if p := e.pets.Pets[slot-1]; p != nil {
				return p.Name
			}
		} else if item, ok := scriptSlotItem(e, slot); !pet && ok && item != nil {
			return slotValue(item)
		}
		return "空位"
	}
	needle := subject
	if subject == "*" || subject == "?" {
		needle = want
	}
	count, name := w.residentScriptInventory(e, pet, needle, subject == "*")
	if subject == "*" || subject == "?" {
		return name
	}
	return strconv.Itoa(count)
}

func (w *World) residentScriptInventory(e *entity, pet bool, name string, equipment bool) (count int, matched string) {
	if pet {
		for _, p := range e.pets.Pets {
			if p != nil {
				if ok, _ := scriptCompare(p.Name, "LIKE", name); ok {
					count++
					matched = p.Name
				}
			}
		}
	} else {
		for slot, item := range e.inv {
			if item != nil && (equipment || slot >= data.EquipSlots) {
				if scriptItemMatches(w.itemDef(item), w.itemName(item), name) {
					count += item.count()
					matched = name
					if strings.ContainsAny(name, "*?") {
						matched = w.itemName(item)
					}
				}
			}
		}
	}
	return
}

// Allow only a literal equipment test whose actual jump skips exactly one
// pause. Other labels, manual prompts and dynamic operands stay untouched.
func (run *residentScriptRun) singleEquipmentPrompt() bool {
	pc := run.pc
	if run.script == nil || pc < 0 || pc >= len(run.script.Code) {
		return false
	}
	code := run.script.Code
	if _, err := scriptEquipmentPrompt(code, pc); err != nil {
		return false
	}
	line := code[pc]
	target := line[4]
	if strings.HasPrefix(line[3], "@") || strings.HasPrefix(target, "@") || strings.HasPrefix(target, "call ") || target == "end" || target == "return" {
		return false
	}
	to, found := run.script.Jump(pc, target)
	return found && to == pc+2
}
