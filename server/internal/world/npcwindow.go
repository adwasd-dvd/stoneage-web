package world

import (
	"fmt"
	"strconv"
	"strings"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// NPC 对话窗口（原版 lssproto_WN_send / WN_recv）：服务端发一个窗口（文字、可选行、按钮），
// 玩家点选后回传按钮与选择，服务端按窗口编号（seq）继续流程。
const (
	BtnOK     = 1 << 0 // WINDOW_BUTTONTYPE_OK
	BtnCancel = 1 << 1
	BtnYes    = 1 << 2
	BtnNo     = 1 << 3
	BtnPrev   = 1 << 4
	BtnNext   = 1 << 5
	BtnYesNo  = BtnYes | BtnNo
)

// 护士窗口编号（CHAR_WINDOWTYPE_WINDOWHEALER_*）
const (
	healStart = iota + 1
	healHP
	healMP
	healAll
	healOKHP
	healOKMP
	healOKAll
)

// npcWindow 记下玩家当前打开的 NPC 窗口，回传时核对。cost、event 是传送员记的价钱（-1 免费）与 TALKEVENT 段号
// （原版 CHAR_WORKSHOPRELEVANTTRD / CHAR_WORKSHOPRELEVANT）。
type npcWindow struct {
	ridePage     int
	petTrans     *petTransOffer
	exchange     *exchangeOffer
	lesson       *cannedLesson
	invite       *warInvite
	booking      *warBooking
	angelOfferID int64
	aiOffer      *aiOffer
	aiRequest    *aiDialogueRequest
	npc, seq     int
	wireSeq      int  // unique for each bound presentation, zero for legacy windows
	closeOnly    bool // this specific NPC presentation accepts the explicit discard reply
	kind         string
	text         string
	buttons      int
	cost, event  int
	questEvent   int   // Event number associated with a native exchange offer.
	slot, pet    int   // 道具开的窗口（npc 为 0）：道具栏格位、宠物栏格位
	ids          []int // 选人的窗口（选队伍、选要加入的战斗）列出的玩家
	rescueIDs    []int // 观战选单紧跟在参战选单后面时（rescue.go JoinBattle），参战选单列出的玩家
	depotState   string
	depotPet     *Pet
	depotBag     string
}

// Windows that authorize a specific choice get a fresh sequence on every open.
// The client echoes it, so a late click cannot answer a newer offer.
func (win *npcWindow) clientSeq() int {
	if win.wireSeq != 0 {
		return win.wireSeq
	}
	return win.seq
}

func (w *World) nextWindowSeq() int {
	const firstWindowSeq = 100000000
	w.windowSeq = max(w.windowSeq+1, firstWindowSeq)
	return w.windowSeq
}

func (w *World) sendWindow(p, n *entity, kind string, buttons, seq int, text string) {
	p.window = &npcWindow{npc: n.id, seq: seq, kind: kind, buttons: buttons, text: text}
	if n.npc != nil && n.id != 0 && supportsWindowDiscard(n.npc.Function, kind, seq) {
		w.bindWindowDiscard(p.window)
	}
	noteWindowSpot(p)
	p.rememberResidentNPC(n, text)
	p.client.Send(&proto.NpcWindow{ID: n.id, Kind: kind, Buttons: buttons, Seq: p.window.clientSeq(), Text: text, CancelOnClose: p.window.closeOnly})
}

// Only audited window encodings opt in; other windows can send the same
// zero/empty tuple for business (notably the separate ID 0 trio prompt).
// Select and item/skill prompts keep their existing cancellation semantics.
func supportsWindowDiscard(function, kind string, seq int) bool {
	switch function {
	case "Dengon":
		return kind == "wideinput" && seq == seqDengon
	case "ItemShop":
		return kind == "message" && seq == seqShopLimit
	case "PetSkillShop":
		return kind == "petskillshop" && seq == seqPetSkillShop
	case "NPC_FreePetSkill":
		return kind == "petskillshop" && seq == seqFreePetSkillTeach
	case "PetShop":
		return kind == "petselect" && (seq == seqPetShopPetSelect || seq == seqPetShopPetSelect2 || seq == seqPetDepotAdd)
	case "PetFusion":
		return kind == "petfusion" && seq == seqFusionSelect
	default:
		return false
	}
}

func (w *World) bindWindowDiscard(win *npcWindow) {
	if win.npc != 0 {
		win.wireSeq, win.closeOnly = w.nextWindowSeq(), true
	}
}

// Keep this scoped to the same opt-in windows: ID 0 prompts and other native
// windows have their own cancellation/settlement paths.
func dropDiscardableWindow(p *entity) {
	if win := p.window; win != nil && win.npc != 0 && win.closeOnly {
		p.window, p.windowSeen = nil, nil
	}
}

type residentNPCResult struct {
	katan              *katanDelivery
	doctor             *entity
	npc, text, refused string
	marlon             *entity
	kuga               *kugaVisit
	handIn             *Pet // valid only during the current resident activity dialogue
}

func (p *entity) rememberResidentNPC(n *entity, text string) {
	if result := p.residentNPC; result != nil && n != nil && strings.TrimSpace(text) != "" {
		result.npc, result.text = n.name, text
	}
}

func (p *entity) refuseResidentNPC(reason string) {
	if p.residentNPC != nil {
		p.residentNPC.refused = reason
	}
}

func (p *entity) captureResidentNPC() *residentNPCResult {
	result := &residentNPCResult{}
	p.residentNPC = result
	return result
}

func (r *residentNPCResult) describe(reason string) string {
	if r.refused != "" {
		reason = r.refused
	}
	return residentNPCDialogue(reason, r.npc, r.text)
}

func residentNPCDialogue(reason, npc, dialogue string) string {
	dialogue = strings.Join(strings.Fields(npcText(dialogue)), " ")
	if dialogue == "" {
		return reason
	}
	if chars := []rune(dialogue); len(chars) > 140 {
		dialogue = string(chars[:140]) + "…"
	}
	if npc == "" {
		npc = "NPC"
	}
	return reason + "｜" + npc + "：「" + dialogue + "」"
}

// NpcWindowReply 处理窗口的回传（NPC_WindowHealerWindowTalked、NPC_WarpManWindowTalked 等）。离 NPC 超过 范围+4 格不处理。
// 这是客户端自己点的按钮：原版客户端点下去就关掉窗口（login.cpp serverWindowType0 送出 WN 后 windowTypeWN = -1）。
func (w *World) NpcWindowReply(charID, npcID, seq, button int, data string) {
	w.Do(func() { w.answerClientNpcWindow(charID, npcID, seq, button, data) })
}

func (w *World) answerClientNpcWindow(charID, npcID, seq, button int, data string) {
	if p := w.players[charID]; p != nil {
		if win := p.window; win != nil && win.wireSeq != 0 {
			if npcID != win.npc || seq != win.wireSeq {
				return
			}
			if win.npc != 0 && win.closeOnly && button == 0 && data == "" {
				dropDiscardableWindow(p)
				return // local dismissal, not a purchase, page or business cancellation
			}
			seq = win.seq
		}
	}
	w.answerNpcWindow(charID, npcID, seq, button, data)
}

// windowClosed is the NpcWindow kind that tells a client the window it shows
// was answered for it (#660).
const windowClosed = "close"

// npcWindowReply is a button the server presses for the character: an
// assist script or a resident answering the NPC. A player's client still
// shows the window, so it is told to close it, as the click would have done
// in the original client, unless the NPC answered with another window.
func (w *World) npcWindowReply(charID, npcID, seq, button int, data string) {
	clientSeq := seq
	if p := w.players[charID]; p != nil && p.window != nil {
		clientSeq = p.window.clientSeq()
	}
	w.answerNpcWindow(charID, npcID, seq, button, data)
	if p := w.players[charID]; p != nil && p.window == nil && p.aiActor == nil {
		p.client.Send(&proto.NpcWindow{ID: npcID, Seq: clientSeq, Kind: windowClosed})
	}
}

// dismissWindow drops the window an assist script has finished with and
// closes it on the player's screen.
func (w *World) dismissWindow(e *entity) {
	win := e.window
	e.window = nil
	if win != nil && e.aiActor == nil {
		e.client.Send(&proto.NpcWindow{ID: win.npc, Seq: win.clientSeq(), Kind: windowClosed})
	}
}

// noteWindowSpot remembers where the character stood when the window it has
// open was opened (original client: wnOpenX/wnOpenY in openServerWindow).
func noteWindowSpot(e *entity) {
	if e.window != nil && e.windowSeen != e.window {
		e.windowSeen, e.windowFrom = e.window, assistRoutePoint{e.floor, e.x, e.y}
	}
}

// leaveWindowBehind drops a window the character has walked away from. The
// original client closes a server window without replying once the
// character is two tiles from where it opened (login.cpp: wnCloseFlag when
// ABS(wnOpenX - nowGx) >= 2 || ABS(wnOpenY - nowGy) >= 2); the H5 client does
// the same, so the server stops waiting for that reply.
func leaveWindowBehind(e *entity, win *npcWindow) {
	if win == nil || e.window != win || e.windowSeen != win {
		return
	}
	at := e.windowFrom
	if e.floor != at.Floor || abs(e.x-at.X) >= 2 || abs(e.y-at.Y) >= 2 {
		e.window, e.windowSeen = nil, nil
	}
}

func (w *World) answerNpcWindow(charID, npcID, seq, button int, data string) {
	p := w.players[charID]
	if p != nil && p.window != nil && p.window.npc == 0 && npcID == 0 && seq == battleSelectSeq &&
		p.window.seq == watchSelectSeq && p.window.rescueIDs != nil && p.fight == nil && p.trade == nil && p.stall == nil {
		// 参战、观战两个选单一起发出时，先回哪一个都照办（rescue.go JoinBattle）
		win := p.window
		p.window = nil
		w.joinBattleReply(p, &npcWindow{npc: 0, seq: battleSelectSeq, kind: win.kind, buttons: win.buttons, ids: win.rescueIDs}, button, data)
		return
	}
	if p == nil || p.window == nil || p.window.npc != npcID || p.window.seq != seq || p.fight != nil || p.trade != nil || p.stall != nil {
		return
	}
	win := p.window
	p.window = nil
	if win.npc == 0 {
		if w.answerTrioVillageDialog(p, win, button) {
			return
		}
		w.itemWindowReply(p, win, button, data)
		return
	}
	// 文字窗口只认窗口上有的按钮（原版不检查，OK 窗口回传"是"也会照"是"处理）
	if (win.kind == "message" || win.kind == "widemessage" && win.exchange != nil || win.kind == "wideinput" || win.kind == "input") && button&^win.buttons != 0 {
		return
	}
	n := w.floors[p.floor][npcID]
	if w.trailWindowReply(p, n, win, button, data) {
		return
	}
	if w.aiWindowReply(p, n, win, button, data) {
		return
	}
	if n == nil || n.npc == nil {
		return
	}
	reach := 1
	if n.npc.Function == "WindowHealer" {
		reach = healerRange(n)
	}
	// GMSV permits replies to open item and pet storage windows after walking away.
	if n.npc.Function != "PoolItemShop" && n.npc.Function != "PetShop" && chebyshev(p, n) > reach+4 {
		return
	}
	switch n.npc.Function {
	case "Alldoman":
		w.steleReply(p, n, seq, button, data)
	case "WindowHealer":
		w.healerReply(p, n, seq, button, data)
	case "WarpMan":
		w.warpmanReply(p, n, win, button)
	case "Windowman":
		w.windowmanReply(p, n, seq, button, data)
	case "SavePoint":
		w.savePointReply(p, n, seq, button)
	case "ItemShop":
		w.shopReply(p, n, seq, button, data)
	case "PoolItemShop":
		if !p.busy() {
			w.poolShopReply(p, n, win, data)
		}
	case "Dengon":
		w.dengonReply(p, n, win, button, data)
	case "Bankman":
		w.bankmanReply(p, n, seq, button, data)
	case "Charm":
		w.charmReply(p, n, seq, button, data)
	case "LuckyMan":
		w.luckyReply(p, n, button)
	case "Duelranking":
		w.duelRankingReply(p, n, seq, button, data)
	case "Janken":
		w.jankenReply(p, n, seq, button, data)
	case "ExChangeMan":
		w.exchangeReply(p, n, win, button, data)
	case "NPCEnemy":
		w.npcEnemyReply(p, n, win, button, data)
	case "Quiz":
		w.quizReply(p, n, win, button, data)
	case "ItemchangeMan":
		w.itemChangeReply(p, n, win, button, data)
	case "TrainingTransport":
		w.trainingTransportReply(p, n, win, button, data)
	case "Riderman":
		w.ridermanReply(p, n, seq, button, data)
	case "Familyman":
		w.familymanReply(p, n, seq, button, data)
	case "FmLetter":
		w.fmLetterReply(p, n, seq, button, data)
	case "ManorSman":
		w.manorSmanReply(p, n, win, button, data)
	case "Scheduleman":
		w.schedulemanReply(p, n, win, button, data)
	case "FMWarpMan":
		w.fmWarpManReply(p, n, win, button)
	case "FMPKMan":
		w.fmPkManReply(p, n, win, button, data)
	case "FMPKCallMan":
		w.fmPkCallManReply(p, n, win, button, data)
	case "PetShop":
		if !p.busy() {
			w.petShopReply(p, n, win, button, data)
		}
	case "PetSkillShop":
		w.petSkillShopReply(p, n, data)
	case "NPC_FreePetSkill":
		w.freePetSkillShopReply(p, n, win, button, data)
	case "welfare":
		w.professionShopReply(p, n, win, button, data)
	case "Transmigration":
		w.transReply(p, n, win, button, data)
	case "PetFusion":
		if !p.busy() {
			w.petFusionReply(p, n, win, button, data)
		}
	}
}

// 护士（npc_windowhealer.c）的原版文字。
const (
	healerStartText = " 　　　哎呀！你受伤了吗？　 \n\n " +
		"　　　　　　 ＜ 耐久力回复＞　　　　　 \n" +
		" 　　　　　　＜  气力回复 ＞　　　　　 \n" +
		" 　　　　 ＜ 耐久力·气力回复 ＞　　 \n\n" +
		" 　　　　　 ＜宠物回复(免费)＞　　　　 "
	healerNoNeed = "\n\n\n\n　　　　似乎没有必要回复唷！　"
	healerFree   = "\n\n　现在的等级可以免费帮你回复唷！"
)

// healerRange 是 NPC_WindowHealerInit 的 CHAR_WORK_RANGE：参数第 4 段（没写或 0 时为 1）。
func healerRange(n *entity) int {
	if len(n.npc.Args) >= 4 {
		if r := data.Atoi(n.npc.Args[3]); r > 0 {
			return r
		}
	}
	return 1
}

// healerRates 是 NPC_WindowHealerInit：参数第 1 段是开始收费的等级，第 2、3 段是耐久力、气力每级的价钱（atof，0 时为 0.5 / 2.0；
// 原版存成 ×1000 的整数）。
func healerRates(n *entity) (level int, hp, mp float64) {
	a := n.npc.Args
	rate := func(i int, def float64) float64 {
		if i >= len(a) {
			return def
		}
		f, _ := strconv.ParseFloat(strings.TrimSpace(a[i]), 64)
		if f == 0 {
			return def
		}
		return float64(int(f*1000)) / 1000
	}
	if len(a) > 0 {
		level = data.Atoi(a[0])
	}
	return level, rate(1, 0.5), rate(2, 2.0)
}

// NPC_HealerTalked heals the caller immediately, or the whole party if called by its leader.
func (w *World) ordinaryHealerTalk(p, n *entity) {
	if chebyshev(p, n) > 2 {
		return
	}
	var text string
	arg, _, _ := strings.Cut(n.npc.Arg, "|")
	switch data.Atoi(arg) {
	case 1:
		text = "已经全部回复。请在下次的比赛中加油唷！"
	case 2:
		text = "由於你很诚实，让我帮你回复吧！"
	}
	patients := []*entity{p}
	if p.isLeader() {
		patients = p.party.slots[:]
	}
	for _, patient := range patients {
		if patient == nil {
			continue
		}
		_, mp := w.maxHPMP(patient)
		patient.char.HP, patient.char.MP = -1, mp
		w.healPets(patient)
		w.sendStatus(patient)
		w.saveProgress(patient)
		if text != "" {
			w.npcSay(patient, n, text)
		}
	}
}

// NPC_WindowHealerTalked gives each party member a personal menu if the leader speaks.
// Looking at the nurse uses healerOpen directly.
func (w *World) windowHealerTalk(p, n *entity) {
	if chebyshev(p, n) > healerRange(n) {
		return
	}
	if !p.isLeader() {
		w.healerOpen(p, n)
		return
	}
	for _, member := range p.party.slots {
		if member != nil {
			w.healerOpen(member, n)
		}
	}
}

// healerCost 是 NPC_WindowCostCheck / NPC_WindowCostCheckMp：等级 × 每级的价钱，最少 1；等级不到收费等级时免费（回传 0）。
func healerCost(p, n *entity, hp, mp bool) int {
	level, hr, mr := healerRates(n)
	if p.char.Level < level {
		return 0
	}
	cost := 0
	if hp {
		cost += max(1, int(float64(p.char.Level)*hr))
	}
	if mp {
		cost += max(1, int(float64(p.char.Level)*mr))
	}
	return cost
}

// healerOpen 是 NPC_WindowHealer_selectWindow(0)：开始的选单。
func (w *World) healerOpen(p, n *entity) {
	w.sendWindow(p, n, "select", BtnCancel, healStart, healerStartText)
}

// healerReply：选单第 2 行耐久力、第 3 行气力、第 4 行两者、第 6 行宠物（免费）；
// 确认窗显示要收的石币（等级到护士参数的收费等级以上时，NPC_WindowCostCheck），按"是"付钱回复（钱不够显示"金钱不够"），
// "否"或回复完的 OK 回到选单。回复时宠物一起回复（NPC_WindowHealerAllHeal）。
func (w *World) healerReply(p, n *entity, seq, button int, data string) {
	c := &p.char
	maxHP, maxMP := w.maxHPMP(p)
	hpFull := c.HP < 0 || c.HP >= maxHP
	mpFull := c.MP >= maxMP
	// 收费等级以下的说法 / 要收钱的说法
	price := func(cost int, free string) string {
		if cost == 0 {
			return free + healerFree
		}
		return free + fmt.Sprintf("\n\n　　　　　收您%d的STONE 。", cost)
	}
	switch seq {
	case healStart:
		if button == BtnCancel {
			if p.isFollower() {
				w.doAction(p, actHappy, true)
			}
			return
		}
		// 自己不必回复但宠物受伤时（NPC_PetHealerCheck）：先帮宠物回复
		noNeed := func(title string) string {
			if !w.petsHurt(p) {
				return title + healerNoNeed
			}
			w.healPets(p)
			return title + "\n\n　　　　      似乎没有必要回复唷！　\n\n　　　因为宠物好像也受伤了！\n                            先帮他回复吧！"
		}
		switch data {
		case "2":
			if hpFull {
				w.sendWindow(p, n, "message", BtnOK, healHP, noNeed("　　　　　　 ＜　耐久力回复　＞"))
			} else {
				w.sendWindow(p, n, "message", BtnYesNo, healHP, price(healerCost(p, n, true, false), "　　　　　　 ＜　耐久力回复　＞\n\n\n　　　　　　　是要回复耐久力没错吧！　　　 "))
			}
		case "3":
			if mpFull {
				w.sendWindow(p, n, "message", BtnOK, healMP, noNeed("　　　　　　  ＜　气力回复　＞"))
			} else {
				w.sendWindow(p, n, "message", BtnYesNo, healMP, price(healerCost(p, n, false, true), "　　　　　　  ＜ 气力回复＞\n\n　　　　　　　是要回复气力没错吧！　　　　 "))
			}
		case "4":
			if hpFull && mpFull {
				w.sendWindow(p, n, "message", BtnOK, healAll, noNeed("　　　　  ＜　耐久力气力回复　＞"))
			} else {
				w.sendWindow(p, n, "message", BtnYesNo, healAll, price(healerCost(p, n, !hpFull, !mpFull), "　　　　  ＜　耐久力气力回复　＞\n\n\n　　　　 　是要回复耐久力气力没错吧！"))
			}
		case "6": // 宠物回复（免费）
			if w.petsHurt(p) {
				w.healPets(p)
				w.sendWindow(p, n, "message", BtnOK, healOKHP, "　　　　　　　＜宠物回复＞　　　　　　\n\n\n　　　　　　　已经没问题了啦！　　　　　\n\n　　但是太勉强的话也不行唷！　　")
			} else {
				w.sendWindow(p, n, "message", BtnOK, healOKHP, "　　　　　　　＜宠物回复＞　　　　　　\n\n\n　 似乎没有必要回复宠物的样子。　\n\n　　但是太勉强的话也不行唷！　　")
			}
		}
	case healHP, healMP, healAll:
		switch button {
		case BtnYes:
			// NPC_WindowMoneyCheck：收钱（两者时只算没满的那项）
			cost := healerCost(p, n, seq != healMP && !hpFull, seq != healHP && !mpFull)
			if c.Gold < cost {
				w.sendWindow(p, n, "message", BtnOK, healOKHP, "\n\n\n\n 　　真可惜似乎所带的金钱不够唷！")
				return
			}
			text := ""
			switch seq {
			case healHP:
				c.HP = -1
				text = "\n　　　　　　＜耐久力已回复＞\n　　  ＜宠物也已回复一般状态＞\n\n\n　　　　　  这样子就没问题了！　　　　"
				seq = healOKHP
			case healMP:
				c.MP = maxMP
				text = "\n　　　　　　＜气力已回复＞\n　　 ＜宠物也已回复一般状态＞\n\n\n　　　　　 这样子就没问题了！ 　　　"
				seq = healOKMP
			default:
				c.HP, c.MP = -1, maxMP
				text = "　　　　 ＜耐久力气力已回复＞\n　　  ＜宠物也已回复一般状态＞\n\n\n　　　　这样一来就回复健康了！"
				seq = healOKAll
			}
			if cost > 0 {
				p.noteResidentGold("在" + n.name + "治疗")
				c.Gold -= cost
			}
			w.healPets(p)
			w.sendStatus(p)
			if cost > 0 {
				w.sendInventory(p)
			}
			w.saveProgress(p)
			w.sendWindow(p, n, "message", BtnOK, seq, text)
		default:
			w.healerOpen(p, n)
		}
	case healOKHP, healOKMP, healOKAll:
		if button == BtnOK {
			w.healerOpen(p, n)
		}
	}
}
