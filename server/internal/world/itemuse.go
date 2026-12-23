package world

import (
	"encoding/json"
	"fmt"
	"hash/maphash"
	"math"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// 在地图上使用道具（lssproto_ID_recv → CHAR_ItemUse → 道具的 usefunc，item_event.c）。target 0 是自己、1..5 是第几只宠物
// （Callfromcli_Util_getTargetCharaindex；6..10 为队伍栏位）。道具种类不是"其他"（16）与"料理"（20）的当作装备品（双击装上）。
// 原版服务端不查道具的 FIELD / TARGET，只有客户端挡；只能在战斗中用的道具（附加 / 解除状态、捕获之果、咒、光镜守、复活）在地图上什么也不做。
//
//	ITEM_useRecovery     体（HP）/ 气（MP，只对人）/ 魅（魅力，只对人）/ 忠（忠诚度，只对宠物）/ 全；对象可以是自己或宠物
//	ITEM_useSkillCanned  技能罐头：对宠物用，选一个技能栏学会参数里的技能（整个道具用掉）
//	ITEM_Addexp          智慧之果："增130分60" = 学习经验的能力 +130%、60 分钟（同样的百分比累加时间，上限 172800 分钟）
//	ITEM_useWarp         "种类 楼层 x y" 传送
//	ITEM_useWarpForNum   有次数的飞行道具：飞到记录的地点，并把现在的位置记成下一次的地点（只在几个城镇能记）
//	ITEM_Constitution    "VI:1|ST:10"：把体腕耐敏的点数换回可分配的点数
//	ITEM_metamo          变身镜：变成自己的宠物 N 秒（对自己用是变回来）
// 其余没做的 usefunc 回"什麽也没有发生。"（原版 Lua RunItemUseEvent 失败时的讯息）。

// A slot number can outlive both the item and the student displayed by the client.
type cannedLesson struct {
	manual  *Item
	student *Pet
	skills  [petSkillMax]int
}

func cannedWindow(e *entity, slot, pet int) *npcWindow {
	student := e.pets.Pets[pet]
	return &npcWindow{kind: "petskillslot", slot: slot, pet: pet, lesson: &cannedLesson{manual: e.inv[slot], student: student, skills: student.Skills}}
}

const cannedUnavailable = "该宠物技能暂不可用，道具未消耗。"

func (w *World) cannedSkill(def *data.ItemDef) *data.Skill {
	if def == nil || def.UseFunc != "ITEM_useSkillCanned" || w.game.Battle == nil {
		return nil
	}
	id, err := strconv.Atoi(strings.TrimSpace(def.Argument))
	if err != nil {
		return nil
	}
	sk := w.game.Battle.Skills[id]
	if sk == nil || battle.UnregisteredSkill(sk.Func) {
		return nil
	}
	if sk.Func == "PETSKILL_Combined" {
		// Refuse to overwrite a learned skill when every draw would do nothing.
		for _, entry := range sk.CombinedMagicPool() {
			if w.game.Battle.Magics[data.Atoi(entry)] != nil {
				return sk
			}
		}
		return nil
	}
	return sk
}

// argNum 是 sscanf(strstr(arg, key) + 一个字, "%d")：key 后面的整数（前面的空白可以跳过），找不到 key 或没有数字时 def。
func argNum(arg, key string, def int) int {
	i := strings.Index(arg, key)
	if i < 0 {
		return def
	}
	s := strings.TrimLeft(arg[i+len(key):], " \t")
	end := 0
	for end < len(s) && (s[end] >= '0' && s[end] <= '9' || end == 0 && s[end] == '-') {
		end++
	}
	v, err := strconv.Atoi(s[:end])
	if err != nil {
		return def
	}
	return v
}

// useUp 用掉道具栏 slot 的一个（CHAR_DelItem：堆叠的减一）。
func (w *World) useUp(e *entity, slot int) {
	if it := e.inv[slot]; it != nil {
		if it.Pile = it.count() - 1; it.Pile <= 0 {
			e.inv[slot] = nil
		}
		w.observeHumanSupplyUsed(e, w.game.Items[it.ID], 1)
	}
}

// ItemUse 在地图上使用道具栏 slot 的道具，对象见文件开头。
func (w *World) ItemUse(charID, slot, target int) {
	w.CheckedItemUse(charID, slot, target, "")
}

func (w *World) CheckedItemUse(charID, slot, target int, guard string) {
	w.Do(func() {
		e := w.players[charID]
		if guard != "" {
			if e == nil || e.inv == nil || slot < 0 || slot >= data.ItemSlots || e.inv[slot] == nil {
				return
			}
			it := e.inv[slot]
			base, extra, checked := strings.Cut(guard, ":")
			if base != it.dropGuard() {
				return
			}
			if checked && strings.HasPrefix(extra, "egg:") {
				p := w.petAt(e, target-1)
				if e.assistTask != nil || !p.incubating() || !residentFusionNutrient(w.itemDef(it)) ||
					extra != fmt.Sprintf("egg:%d:%d:%s", it.count(), p.Egg.Feeds, necklaceTargetGuard(target-1, p)) {
					return
				}
			} else if checked && strings.HasPrefix(extra, "meat:") {
				def := w.itemDef(it)
				maxHP, _ := w.maxHPMP(e)
				if e.aiActor != nil || slot < data.EquipSlots || target != 0 || e.assistTask != nil ||
					e.char.HP <= 0 || e.char.HP >= maxHP || extra != fmt.Sprintf("meat:%s:%d", necklaceID(it), it.count()) ||
					!w.stwDiscardable(it, def) || def.Image < 24000 || def.Image > 24044 ||
					!strings.Contains(def.Name, "肉") || !strings.Contains(invItem(slot, it, def).Memo, "耐久力") ||
					fieldMedicineKey(it, def, true) == "" {
					return
				}
			} else if checked && strings.HasPrefix(extra, "mp:") {
				// Old clients sent only the free-slot threshold.
				freeText, instance, bound := strings.Cut(strings.TrimPrefix(extra, "mp:"), ":")
				if bound && instance != necklaceID(it) {
					return
				}
				threshold, err := strconv.Atoi(freeText)
				_, maxMP := w.maxHPMP(e)
				if err != nil || threshold < 1 || threshold > data.BagSlots || target != 0 ||
					e.assistTask != nil || it.count() != 1 || e.char.MP >= maxMP || e.char.HP == 0 ||
					fieldMedicineKey(it, w.itemDef(it), false) == "" {
					return
				}
				free := 0
				for _, item := range e.inv[data.EquipSlots:] {
					if item == nil {
						free++
					}
				}
				if free >= threshold {
					return
				}
			} else if checked && !w.validNecklaceTarget(e, it, target, extra) {
				w.sysMsg(e, "项链或目标已变化，请重新选择。", colorYellow)
				return
			}
		}
		w.applyFieldItem(e, slot, target, true)
	})
}

// itemUse 是 ItemUse 在世界循环里的本体；居民喂宠物蛋（#584）也走这里，规则和玩家一样。
func (w *World) itemUse(e *entity, slot, target int) {
	w.applyFieldItem(e, slot, target, false)
}

// Only an explicit field command may trigger ITEM_useWarp's destructive
// side effect. Scripted item use and direct route calls share the guard.
func (w *World) applyFieldItem(e *entity, slot, target int, manual bool) {
	if e == nil || e.busy() || slot < data.EquipSlots || slot >= data.ItemSlots || e.inv[slot] == nil {
		return
	}
	def := w.game.Items[e.inv[slot].ID]
	if def == nil {
		return
	}
	if def.UseFunc == "ITEM_LoverSelectUser" {
		w.useFriendRing(e, slot, target, def)
		return
	}
	if def.UseFunc == "ITEM_AngelToken" || def.UseFunc == "ITEM_HeroToken" {
		if target == 0 {
			w.useAngelMissionToken(e, e.inv[slot])
		}
		return
	}
	if def.UseFunc == "ITEM_useLearnRideCode" {
		if target == 0 {
			w.learnRideItem(e, slot, def)
		}
		return
	}
	if def.Type != data.ItemOther && def.Type != data.ItemDish {
		if data.EquipSlot(def.Type) >= 0 {
			w.ItemMoveLocked(e, slot) // 装备品：双击就装上（CHAR_moveEquipItem）
		}
		return
	}
	if def.UseFunc == "ITEM_Jigsaw" && def.Image >= jigsawBigBoard && def.Image <= jigsawLastPiece {
		w.jigsaw(e, target, slot) // lssproto_ID_recv：拼图的 toindex 是底板的格位，不换成对象
		return
	}
	var pet *Pet
	who := e // 用在哪个玩家身上（6..10 是队伍的第几格，Callfromcli_Util_getTargetCharaindex）
	switch {
	case target == 0:
	case target >= 1 && target <= PetSlots:
		if pet = e.pets.Pets[target-1]; pet == nil {
			return
		}
	case target >= 6 && target < 6+partyMax:
		if who = w.partyAt(e, target-6); who == nil || who.fight != nil || def.UseFunc != "ITEM_useRecovery" {
			return
		}
	default:
		return
	}
	if action := def.UseAction; action != nil && *action >= 0 && *action < actCount && pet == nil {
		w.doAction(who, *action, true)
	}
	switch def.UseFunc {
	case "ITEM_GetMultiItem":
		if target == 0 && def.Field != 1 {
			w.useMultiBox(e, slot, def)
		}
	case "ITEM_MapEffect":
		// ITEM_MapEffect → CHAR_CHAT_DEBUG_effect sends EF(8, animation)
		// to the current floor once. No effect is stored for later arrivals.
		if target != 0 || def.Field == 1 {
			return
		}
		animation, err := strconv.Atoi(strings.TrimSpace(def.Argument))
		if err != nil || (animation != 101877 && animation != 101878 && animation != 101883) {
			// Only these three animations have verified H5 atlas entries.
			w.itemMsg(e, "无法播放该地图特效。")
			return
		}
		msg := &proto.MapEffect{Floor: e.floor, Effect: 8, Animation: animation}
		for _, p := range w.players {
			if p.floor == e.floor {
				p.client.Send(msg)
			}
		}
		w.useUp(e, slot)
		w.itemsChanged(e)
	case "ITEM_useOtherEditBase":
		w.useMarefiaNecklace(e, slot, pet)
	case "ITEM_useFusionEditBase":
		w.useFusionFeed(e, slot, def, target-1, pet)
	case "ITEM_useRecovery":
		w.useRecoveryField(e, who, slot, def, pet)
	case "ITEM_useSkillCanned":
		if pet == nil {
			w.sysMsg(e, "道具 "+def.Name+"仅限宠物使用。", colorYellow)
			return
		}
		if pet.Away {
			w.sysMsg(e, "这只宠物目前无法学习技能。", colorYellow)
			return
		}
		if w.cannedSkill(def) == nil {
			w.sysMsg(e, cannedUnavailable, colorYellow)
			return
		}
		e.window = cannedWindow(e, slot, target-1)
		e.window.seq = w.nextWindowSeq()
		e.client.Send(&proto.NpcWindow{Kind: e.window.kind, Seq: e.window.seq, Text: strconv.Itoa(target - 1)})
	case "ITEM_AddPRSkillPercent":
		w.useProfessionPercent(e, slot, def.Argument)
	case "ITEM_timeticket":
		w.useTimeTicket(e, slot, def.Argument, false)
	case "ITEM_useMic":
		mode := "ON"
		w.checkMicrophone(e)
		if e.microphone != 0 {
			e.microphone = 0
			mode = "OFF"
		} else {
			e.microphone = def.ID
		}
		w.sysMsg(e, "将麦克风设定为"+mode+"。", colorWhite)
	case "ITEM_AddPRSkillPoint":
		w.useProfessionPoints(e, slot, def.Argument)
	case "ITEM_Addexp":
		w.useAddExp(e, slot, def, pet)
	case "ITEM_useWarp":
		if manual {
			w.applyWarpItem(e, slot, def)
		} else {
			w.useWarp(e, slot, def)
		}
	case "ITEM_petFollow":
		if pet != nil { // 对自己用：原版找不到那只宠物，什么都不做
			w.usePetFollow(e, def, target-1)
		}
	case "ITEM_useWarpForNum":
		if manual {
			w.applyRecordingWarp(e, slot, def)
		} else {
			w.useWarpForNum(e, slot, def)
		}
	case "ITEM_ChikulaStone":
		if w.activateChikulaStone(e, def.Argument) {
			w.useUp(e, slot)
			w.itemsChanged(e)
		}
	case "ITEM_Constitution":
		w.useConstitution(e, slot, def)
	case "ITEM_metamo":
		if !w.canStartMetamo(e) {
			return
		}
		if e.char.Pig > 0 {
			w.sysMsg(e, "无法变身，乌力化中不能变身！", colorYellow)
			return
		}
		if w.metamo(e, pet, argNum(" "+def.Argument, " ", 0)) {
			w.useUp(e, slot)
			w.itemsChanged(e)
		}
	case "ITEM_MysteriousGift", "ITEM_Refresh", "ITEM_Luck", "ITEM_Gold", "ITEM_AddFame", "ITEM_useSkup", "ITEM_useNoenemy",
		"ITEM_useEncounter", "ITEM_useDeathcounter", "ITEM_useMaxRedSocks", "ITEM_useMaxRedSocksNew", "ITEM_changePetOwner",
		"ITEM_useRenameItem", "ITEM_WaterWordStatus", "ITEM_randEnemyEquipOne":
		w.useItem2(e, slot, def, pet)
	case "ITEM_useStatusChange", "ITEM_useStatusRecovery", "ITEM_useCaptureUp", "ITEM_useMRecovery",
		"ITEM_useImprecate", "ITEM_useRessurect", "ITEM_useFieldChange", "ITEM_firecracker", "ITEM_ResAndDef", "ITEM_useMagic":
		// 地图上的分支是空的：不说话、不用掉
	default:
		w.sysMsg(e, "什麽也没有发生。", colorWhite)
	}
}

// Decode the complete save before updating it. The battle reader truncates
// excess slots, and struct decoding silently accepts duplicate JSON fields.
func professionSkillsForUpdate(raw string) ([]learnedProfessionSkill, bool) {
	if !json.Valid([]byte(raw)) {
		return nil, false
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	if start, _ := dec.Token(); start != json.Delim('[') {
		return nil, false
	}
	skills := []learnedProfessionSkill{}
	for dec.More() {
		if start, _ := dec.Token(); start != json.Delim('{') || len(skills) == maxProfessionSkills {
			return nil, false
		}
		var id, level *int
		for dec.More() {
			key, _ := dec.Token()
			var value *int
			if dec.Decode(&value) != nil || value == nil {
				return nil, false
			}
			switch {
			case key == "ID" && id == nil:
				id = value
			case key == "Proficiency" && level == nil:
				level = value
			default:
				return nil, false
			}
		}
		if _, err := dec.Token(); err != nil || id == nil || *id <= 0 || level == nil || *level < 0 || *level > 10000 {
			return nil, false
		}
		skills = append(skills, learnedProfessionSkill{ID: *id, Proficiency: *level})
	}
	return skills, true
}

// ITEM_AddPRSkillPercent consumes the item even with no skills or all at cap.
func (w *World) useProfessionPercent(e *entity, slot int, arg string) {
	c := &e.char
	percent, err := strconv.Atoi(strings.TrimSpace(arg))
	if c.Profession < professionFighter || c.Profession > professionHunter || !e.eventDone(legacyProfessionSkillsEvent) || err != nil || percent <= 0 || percent > 100 {
		return
	}
	if raw := c.ProfessionSkills; raw != "" {
		skills, ok := professionSkillsForUpdate(raw)
		if !ok {
			return
		}
		for i := range skills {
			skills[i].Proficiency = min(10000, skills[i].Proficiency+percent*100)
		}
		buf, _ := json.Marshal(skills)
		c.ProfessionSkills = string(buf)
	}
	w.useUp(e, slot)
	w.itemsChanged(e)
	w.sysMsg(e, fmt.Sprintf("所有职业技能熟练度上升%d％。", percent), colorYellow)
}

// ITEM_AddPRSkillPoint credits the user, independent of toindex.
func (w *World) useProfessionPoints(e *entity, slot int, arg string) {
	points, err := strconv.Atoi(strings.TrimSpace(arg))
	if e.char.Profession == 0 || !e.eventDone(legacyProfessionSkillsEvent) || err != nil || points <= 0 || e.char.ProfessionPoints > math.MaxInt-points {
		return
	}
	e.char.ProfessionPoints += points
	w.useUp(e, slot)
	w.itemsChanged(e)
	w.sysMsg(e, fmt.Sprintf("增加%d点职业技能点数。", points), colorYellow)
}

// useRecoveryField 是 ITEM_useRecovery_Field：各关键字独立判定（体 / 气 / 魅 / 忠 / 全），数值 RAND(0.9n, 1.1n)，没写数字时 1。
// 一样都用不上（例如对宠物用"气"）时不用掉；否则就算实际没有变化也用掉。
func (w *World) useRecoveryField(e, who *entity, slot int, def *data.ItemDef, pet *Pet) {
	arg := def.Argument
	if strings.Contains(arg, "解猪") { // _ITEM_UNBECOMEPIG：解除乌力化，不是乌力时不用掉
		if e.char.Pig > 0 {
			e.char.Pig = -1
			w.updateSprite(e)
			w.sysMsg(e, "乌力化失效了。", colorWhite)
			w.useUp(e, slot)
			w.itemsChanged(e)
		}
		return
	}
	if w.usePetSealItem(e, pet, slot, arg) {
		return
	}
	if strings.Contains(arg, "PROPERTY") {
		if pet == nil {
			w.useAttributeDrink(e, who, slot, arg)
		}
		return
	}
	if strings.Contains(arg, "GETEXP") {
		w.usePetExperienceStone(e, pet, slot, arg)
		return
	}
	roll := func(key string) int {
		n := argNum(arg, key, 1)
		lo, hi := float64(n)*0.9, float64(n)*1.1
		return int(lo + float64(int((hi-lo+1)*w.rnd.Float64())))
	}
	all := strings.Contains(arg, "全")
	var hp, mp, charm, ai int
	hpOn, mpOn := all || strings.Contains(arg, "体"), (all || strings.Contains(arg, "气")) && pet == nil
	charmOn, aiOn := strings.Contains(arg, "魅") && pet == nil, strings.Contains(arg, "忠") && pet != nil
	if !hpOn && !mpOn && !charmOn && !aiOn {
		return
	}
	switch {
	case all:
		hp, mp = 10000000, 100
	default:
		if hpOn {
			hp = roll("体")
		}
		if mpOn {
			mp = roll("气")
		}
	}
	if charmOn {
		charm = roll("魅")
	}
	if aiOn {
		ai = roll("忠") * 100
	}
	if pet == nil && who.toxicated {
		w.sysMsg(who, battle.ToxicationRecoveryMessage, colorYellow)
		return
	}
	name := who.char.Name
	var dHP, dMP, dCharm, dAI int
	if pet != nil {
		name = pet.displayName()
		max := w.petMaxHP(pet)
		old := pet.HP
		pet.HP = clamp(pet.HP+hp, 1, max)
		dHP = pet.HP - old
		if aiOn {
			before := w.petLoyalty(e, pet)
			pet.addVariableAI(ai)
			dAI = w.petLoyalty(e, pet) - before
		}
	} else {
		c := &who.char
		maxHP, maxMP := w.maxHPMP(who)
		cur := c.HP
		if cur < 0 {
			cur = maxHP
		}
		n := clamp(cur+hp, 1, maxHP)
		dHP = n - cur
		c.HP = n
		if n >= maxHP {
			c.HP = -1
		}
		m := clamp(c.MP+mp, 1, maxMP)
		dMP, c.MP = m-c.MP, m
		ch := clamp(c.Charm+charm, 0, 100)
		dCharm, c.Charm = ch-c.Charm, ch
	}
	say := func(on bool, d int, up, down string) {
		if !on {
			return
		}
		if d >= 0 {
			w.sysMsg(e, fmt.Sprintf(up, name, d), colorWhite)
		} else {
			w.sysMsg(e, fmt.Sprintf(down, name, -d), colorWhite)
		}
	}
	say(hpOn, dHP, "%s的耐久力回复%d", "%s的耐久力减低%d")
	say(mpOn, dMP, "%s的气力回复%d", "%s的气力减低%d")
	say(charmOn, dCharm, "%s的魅力上升%d", "%s的魅力下降%d")
	say(aiOn, dAI, "%s的忠诚度上升%d", "%s的忠诚度下降%d")
	if e.aiActor != nil && e.aiActor.resident != nil && who == e && w.game.Battle != nil {
		w.recordResidentTrainingSupply(e, def, 1, w.game.Battle.AreaAt(e.floor, e.x, e.y))
	}
	w.useUp(e, slot)
	w.itemsChanged(e)
	if pet != nil {
		w.petsChanged(e)
	}
	if who != e {
		w.sendStatus(who)
		w.saveProgress(who)
	}
}

// The field version of ITEM_PROPERTY rotates one point from a pure element
// and spends the item even when the user's elements are already mixed.
func (w *World) useAttributeDrink(e, who *entity, slot int, arg string) {
	c := &who.char
	elements := [...]*int{&c.Earth, &c.Water, &c.Fire, &c.Wind}
	for _, direction := range [...]struct {
		flag   string
		offset int
	}{{"+", 1}, {"-", 3}} {
		if !strings.Contains(arg, direction.flag) {
			continue
		}
		for i, points := range elements {
			if *points == 10 {
				*points--
				*elements[(i+direction.offset)%len(elements)]++
				break
			}
		}
	}

	w.useUp(e, slot)
	w.itemsChanged(e)
	if who != e {
		w.sendStatus(who)
		w.saveProgress(who)
	}
}

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }

// itemWindowReply 处理道具开的窗口（NPC 编号 0）。目前只有技能罐头选技能栏（ITEM_usePetSkillCanned_WindowResult）。
func (w *World) itemWindowReply(e *entity, win *npcWindow, button int, data_ string) {
	switch win.seq {
	case rideQuerySeq:
		if button&win.buttons != 0 {
			switch button {
			case BtnPrev:
				w.showRideQuery(e, win.ridePage-1)
			case BtnNext:
				w.showRideQuery(e, win.ridePage+1)
			}
		}
		return
	case fiveBrothersRewardSeq, fiveBrothersConfirmSeq:
		w.answerFiveBrothersReward(e, win, button, data_)
		return
	case angelAskSeq:
		w.answerAngelOffer(e, win.angelOfferID, button)
		return
	case partyLeaderSeq:
		w.answerPartyLeader(e, win, button, data_)
		return
	case partySelectSeq:
		w.partySelectReply(e, win, button, data_)
		return
	case cardSelectSeq:
		w.cardSelectReply(e, win, button, data_)
		return
	case duelSelectSeq:
		w.duelSelectReply(e, win, button, data_)
		return
	case battleSelectSeq:
		w.joinBattleReply(e, win, button, data_)
		return
	case watchSelectSeq:
		w.watchSelectReply(e, win, button, data_)
		return
	case callComeSeq:
		w.warComeReply(e, win, button)
		return
	}
	if w.fmWindowReply(e, win, button, data_) {
		return
	}
	if win.seq >= renameSelectSeq && win.seq <= renameErrorSeq {
		w.renameReply(e, win, button, data_)
		return
	}
	if win.kind != "petskillslot" || win.lesson == nil || button != 0 || e.busy() {
		return
	}
	n, err := strconv.Atoi(data_)
	if err != nil || n < 0 || n >= petSkillMax {
		return
	}
	lesson := win.lesson
	it, pet := e.inv[win.slot], e.pets.Pets[win.pet]
	if it == nil || it != lesson.manual || pet == nil || pet != lesson.student || pet.Away || n >= pet.Slot || pet.Skills[n] != lesson.skills[n] {
		w.sysMsg(e, "道具、宠物或技能栏已变化，请重新选择。", colorYellow)
		return
	}
	def := w.game.Items[it.ID]
	sk := w.cannedSkill(def)
	if sk == nil {
		w.sysMsg(e, cannedUnavailable, colorYellow)
		return
	}
	pet.Skills[n] = sk.ID
	e.inv[win.slot] = nil // 整个道具消失
	w.sysMsg(e, fmt.Sprintf("宠物%s学习%s，道具 %s消失了。", pet.displayName(), sk.Name, def.Name), colorYellow)
	w.feedChanged(e)
}

// ---------------- 智慧之果 ----------------

// addExp 是提升学习经验的能力（CHAR_WORKITEM_ADDEXP / ADDEXPTIME），存在 characters.addexp。
type addExp struct{ power, secs int }

func parseAddExp(s string) addExp {
	p, t, _ := strings.Cut(s, ",")
	return addExp{data.Atoi(p), data.Atoi(t)}
}

func (a addExp) String() string {
	if a.secs <= 0 {
		return ""
	}
	return fmt.Sprintf("%d,%d", a.power, a.secs)
}

// boost 是 BATTLE_GetExp 的 FreeModeExp：经验 + 经验 × 百分比 / 100（宠物用主人的）。
func (a addExp) boost(exp int) int {
	if a.secs <= 0 || a.power == 0 {
		return exp
	}
	return exp + exp*a.power/100
}

// useAddExp 是 ITEM_Addexp（_FIX_ADD_EXP）：只能对自己或自己的宠物；同样的百分比时把剩下的时间加上去。
// _PET_ADD_EXP 未开时宠物仍累计道具时间和检查上限，但不计时、不从存档恢复，也不增加经验。
func (w *World) useAddExp(e *entity, slot int, def *data.ItemDef, pet *Pet) bool {
	power, minutes := argNum(def.Argument, "增", 0), argNum(def.Argument, "分", -1)
	if minutes < 0 {
		return false
	}
	name, effect := e.char.Name, &e.addExp
	if pet != nil {
		name, effect = pet.displayName(), &pet.fruitEffect
	}
	if power == effect.power {
		minutes += effect.secs / 60
	}
	if minutes >= 172800 {
		w.sysMsg(e, "智慧之果累计时间及效果已达上限。", colorYellow)
		return false
	}
	*effect = addExp{power, minutes * 60}
	if pet == nil {
		e.char.AddExp = e.addExp.String()
	}
	w.useUp(e, slot)
	w.sysMsg(e, fmt.Sprintf("%s学习经验的能力提升了%d％，时效剩余%d分钟。", name, power, minutes), colorYellow)
	w.itemsChanged(e)
	return true
}

// tickAddExp 是 CONNECT_SysEvent_Loop 的那一段（每 300 秒）：时间减 300，用完时说"消失了"，整点前后提醒剩几小时。
func (w *World) tickAddExp(e *entity) {
	a := &e.addExp
	if a.secs <= 0 {
		return
	}
	if a.secs -= 300; a.secs <= 0 {
		*a = addExp{}
		w.sysMsg(e, "提升学习经验的能力消失了!", colorYellow)
	} else if a.secs%3600 < 300 && a.secs >= 3600 {
		w.sysMsg(e, fmt.Sprintf("提升学习经验的能力剩大约 %d 小时。", a.secs/3600), colorYellow)
	}
	e.char.AddExp = a.String()
	w.saveProgress(e)
}

// ---------------- 传送 ----------------

// noWarpFloors 是 ITEM_WarpForAny 里不能用传送道具的楼层。
var noWarpFloors = map[int]bool{117: true, 8513: true, 17003: true, 17005: true}

// warpForAny follows ITEM_WarpForAny. The team's leader must use a group feather.
func (w *World) warpForAny(e *entity, floor, x, y int, carryParty bool) bool {
	if e.fight != nil || e.watch != nil {
		return false
	}
	if noWarpFloors[e.floor] {
		w.sysMsg(e, "此处无法使用。", colorYellow)
		return false
	}
	f := w.game.Floors[floor]
	if f == nil || !f.In(x, y) {
		return false
	}
	if e.isFollower() {
		w.sysMsg(e, "队员无法使用。", colorYellow)
		return false
	}
	if e.party != nil && !carryParty {
		w.sysMsg(e, "只能单人使用。", colorYellow)
		return false
	}

	members := []*entity{e}
	if e.party != nil {
		for _, member := range e.party.slots[1:] {
			if member != nil && member.fight == nil {
				members = append(members, member)
			}
		}
	}
	// The item has its own party warp so each member keeps their facing,
	// receives the inventory update and persists both the position and items.
	wasWarping := w.partyWarping
	w.partyWarping = true
	defer func() { w.partyWarping = wasWarping }()
	for _, member := range members {
		if e.party != nil {
			w.sysMsg(member, "全体瞬间飞行……", colorWhite)
		}
		removed := false
		for slot, item := range member.inv {
			if item != nil && (item.ID == 2609 || item.ID == 2704) {
				member.inv[slot] = nil
				removed = true
			}
		}
		w.placeOnFloor(member, floor, x, y, member.dir)
		if removed {
			w.itemsChanged(member)
		}
		w.save(member)
	}
	return true
}

// Internal flights must protect microphones and respect ItemWares for
// everyone who would move. Dedicated courier boxes are a separate type.
func (w *World) automaticWarpBlocked(e *entity) bool {
	if w.residentTrainingFeatherHazard(e) {
		return true
	}
	if e.party != nil {
		for _, member := range e.party.slots[1:] {
			if member != nil && member.fight == nil && w.residentTrainingFeatherHazard(member) {
				return true
			}
		}
	}
	return false
}
func (w *World) useWarpForNum(e *entity, slot int, def *data.ItemDef) {
	if !w.automaticWarpBlocked(e) {
		w.applyRecordingWarp(e, slot, def)
	}
}
func (w *World) useWarp(e *entity, slot int, def *data.ItemDef) {
	if w.automaticWarpBlocked(e) {
		return
	}
	w.applyWarpItem(e, slot, def)
}

// CHAR_CheckInItemForWares(charaindex, 0) scans the user only.
// A manual group flight does not inspect the passengers' cargo.
func (w *World) rejectWarpWares(e *entity) bool {
	if !w.hasItemWhere(e, func(d *data.ItemDef) bool { return d.Type == data.ItemWares }) {
		return false
	}
	w.sysMsg(e, "携带货物无法使用。", colorYellow)
	return true
}

func (w *World) applyWarpItem(e *entity, slot int, def *data.ItemDef) {
	if w.rejectWarpWares(e) {
		return
	}
	p := strings.Fields(def.Argument)
	if len(p) < 4 {
		return
	}
	group := data.Atoi(p[0]) != 0
	if w.warpForAny(e, data.Atoi(p[1]), data.Atoi(p[2]), data.Atoi(p[3]), group) {
		w.useUp(e, slot)
		w.itemsChanged(e)
	}
}

// warpRecordFloors 是 ITEM_useWarpForNum 能记录地点的楼层与名字。
var warpRecordFloors = map[int]string{100: "萨伊那斯", 200: "加鲁卡", 300: "吉鲁岛", 400: "沙姆岛", 700: "伊甸园区", 701: "伊甸大陆西方",
	702: "尼克斯城区", 703: "伊甸大陆南方", 704: "亚伊欧城区", 705: "伊甸大陆东方", 707: "伊甸大陆北方", 708: "塔耳塔城区"}

// useWarpForNum 是 ITEM_useWarpForNum：次数（道具的 damagebreak）减一；用完时道具消失，否则在能记录的楼层把现在的位置记成下一次的地点；
// 然后飞到原来记录的地点（次数在传送前就扣了，飞不成也一样）。
func (w *World) applyRecordingWarp(e *entity, slot int, def *data.ItemDef) {
	it := e.inv[slot]
	arg, uses := def.Argument, def.Uses
	if it.Arg != "" {
		arg, uses = it.Arg, it.Uses
	}
	// ITEM_useWarpForNum parses the stored destination before the
	// cargo check, then decrements charges only if the check passed.
	var flag, floor, x, y int
	if n, _ := fmt.Sscanf(arg, "%d %d %d %d", &flag, &floor, &x, &y); n != 4 || w.rejectWarpWares(e) {
		return
	}
	if uses--; uses <= 0 {
		w.useUp(e, slot)
	} else {
		name, ok := warpRecordFloors[e.floor]
		if !ok {
			w.sysMsg(e, "此处无法使用。", colorYellow)
			return
		}
		it.Arg, it.Uses = fmt.Sprintf("%d %d %d %d", flag, e.floor, e.x, e.y), uses
		w.sysMsg(e, fmt.Sprintf("飞行纪录点(%s,%d,%d)", name, e.x, e.y), colorYellow)
	}
	w.itemsChanged(e)
	w.warpForAny(e, floor, x, y, flag != 0)
}

// ---------------- 体质 ----------------

// useConstitution 是 ITEM_Constitution：参数 "VI:1|ST:10"（体 / 腕 / 耐 / 敏，1..100 点）把基本点数换回可分配的点数；
// 某一项不够时说"物品无效。"并停下（之前换过的照样算、道具不用掉）。都做完后不论有没有换都用掉。
func (w *World) useConstitution(e *entity, slot int, def *data.ItemDef) {
	c := &e.char
	stats := map[string]*int{"VI": &c.Vital, "ST": &c.Str, "TG": &c.Tgh, "DE": &c.Dex}
	changed := false
	for _, seg := range strings.Split(def.Argument, "|") {
		k, v, ok := strings.Cut(seg, ":")
		stat := stats[strings.ToUpper(strings.TrimSpace(k))]
		n := data.Atoi(v)
		if !ok || stat == nil || n <= 0 || n > 100 {
			continue
		}
		if *stat < n || c.Vital+c.Str+c.Tgh+c.Dex-n <= 0 {
			w.sysMsg(e, "物品无效。", colorYellow)
			w.itemsChanged(e)
			return
		}
		*stat -= n
		c.Points += n
		changed = true
	}
	if changed {
		w.sysMsg(e, "你的身体感到变化。", colorYellow)
	} else {
		w.sysMsg(e, "物品无效。", colorYellow)
	}
	if maxHP, _ := w.maxHPMP(e); c.HP > maxHP {
		c.HP = -1
	}
	w.useUp(e, slot)
	w.itemsChanged(e)
}

// ---------------- 变身 ----------------

// metamoState 是变身（CHAR_WORKITEMMETAMO）：变成的形象、到期的时间、变身时身上的衣服（脱下衣服就变回来，CHAR_sendItemDetachEvent）。
type metamoState struct {
	sprite int
	until  time.Time
	body   *Item
}

// Check voluntary item and spell use, never the forced reset at rebirth.
func (w *World) canStartMetamo(e *entity) bool {
	if e.pets.Ride >= 0 {
		w.sysMsg(e, "无法变身，骑乘中不能变身！", colorYellow)
		return false
	}
	if e.isPassenger() {
		w.sysMsg(e, "无法变身，搭乘中不能变身！", colorYellow)
		return false
	}
	return true
}

// metamo 是 ITEM_metamo / MAGIC_Metamo：变成自己的宠物 secs 秒，pet 为 nil 是变回自己。回传是否成立（成立才用掉道具 / 扣 MP）。
func (w *World) metamo(e *entity, pet *Pet, secs int) bool {
	if wp := w.weapon(e); wp != nil && (wp.Type == data.ItemBow || wp.Type == data.ItemBoundThrow ||
		wp.Type == data.ItemBreakThrow || wp.Type == data.ItemBoomerang) {
		w.sysMsg(e, "使用远距离武器无法变身！", colorYellow)
		return false
	}
	if pet == nil {
		e.metamo = nil
		w.sysMsg(e, "变回自己！", colorYellow)
	} else {
		e.metamo = &metamoState{sprite: w.petSprite(pet), until: w.now().Add(time.Duration(secs) * time.Second), body: e.inv[data.SlotBody]}
		w.sysMsg(e, "变身成"+pet.Name+"！", colorYellow)
	}
	w.updateSprite(e)
	return true
}

// checkMetamo：时间到了（CONNECT_SysEvent_Loop："变身失效了。"）或脱下了衣服（"变身失效了！"）就变回来。
func (w *World) checkMetamo(e *entity) {
	m := e.metamo
	if m == nil {
		return
	}
	switch {
	case e.inv[data.SlotBody] != m.body:
		e.metamo = nil
		w.sysMsg(e, "变身失效了！", colorWhite)
	case !w.now().Before(m.until):
		e.metamo = nil
		w.sysMsg(e, "变身失效了。", colorWhite)
	default:
		return
	}
	w.updateSprite(e)
}

// tickPlayers 每 5 秒（世界的时钟）：变身到期、原地遇敌；每 10 / 60 秒乌力化的时间；每分钟驱魔；每 300 秒智慧之果。
func (w *World) tickPlayers() {
	w.ticks++
	for _, e := range w.players {
		if e.fight == nil {
			w.checkMetamo(e)
			if w.ticks%6 == 0 {
				w.tickChikulaStone(e)
			}
		}
		if w.ticks%2 == 0 {
			if e.floor == ticketFloor {
				w.checkTimeTicket(e)
			}
			w.tickPig(e, false)
			w.tickToxication(e)
		}
		if w.ticks%12 == 0 {
			w.tickPig(e, true)
			w.tickWater(e)
			if e.noenemy > 0 {
				if e.noenemy--; e.noenemy == 0 {
					w.sysMsg(e, "守护消失了。", colorWhite)
				}
			}
		}
		if w.ticks%60 == 0 {
			w.tickAddExp(e)
		}
		if w.ticks%12 == 0 && w.Rules.PetFusion {
			w.tickEggs(e) // PET_CheckIncubateLoop：每分钟
		}
		if e.stay && e.fight == nil && w.game.Battle != nil {
			if e.aiActor != nil {
				if a := w.game.Battle.AreaAt(e.floor, e.x, e.y); a != nil {
					w.startWildBattle(e, a, wildEncounterGem)
					continue
				}
			}
		}
		if recovered := w.tickAssistRecovery(e); !recovered && !e.stay && e.assist.hunt == "stationary" {
			w.assistStationary(e, &e.assist.nextEncounter)
		}
	}
}

// H5 appends stack size and a snapshot of the selected pet to the usual
// item guard. Old clients still send a bare guard or no guard.
var necklaceSeed = maphash.MakeSeed()

func necklaceID(it *Item) string {
	return strconv.FormatUint(maphash.Comparable(necklaceSeed, it), 16)
}

func necklaceTargetGuard(slot int, p *Pet) string {
	key := struct {
		Pet                   *Pet
		Slot, Template, Level int
		Alloc                 [4]int
		Name                  string
	}{p, slot, p.TempNo, p.Level, p.Alloc, p.FreeName}
	return strconv.FormatUint(maphash.Comparable(necklaceSeed, key), 16)
}

func (w *World) validNecklaceTarget(e *entity, it *Item, target int, extra string) bool {
	def := w.itemDef(it)
	if def == nil || def.UseFunc != "ITEM_useOtherEditBase" || target < 0 || target > PetSlots {
		return false
	}
	token := "self"
	if target > 0 {
		pet := e.pets.Pets[target-1]
		if pet == nil {
			return false
		}
		token = necklaceTargetGuard(target-1, pet)
	}
	return extra == necklaceID(it)+":"+strconv.Itoa(it.count())+":"+token
}

func petIsMarefia(p *Pet) bool {
	return p != nil && (p.TempNo == transPetRebel || p.TempNo == transPetRebl2)
}

func necklaceMods(it *Item) [4]int {
	return [4]int{it.Mods[data.ModHP], it.Mods[data.ModAtk], it.Mods[data.ModDef], it.Mods[data.ModQuick]}
}

// ITEM_useOtherEditBase (item_event.c). The original consumes the necklace
// even if the selected character is ineligible or the growth is capped.
func (w *World) useMarefiaNecklace(e *entity, slot int, pet *Pet) {
	if !petIsMarefia(pet) || pet.Level >= 74 {
		w.useUp(e, slot)
		w.itemsChanged(e)
		return
	}
	mods := e.inv[slot].Mods
	w.sysMsg(e, "给我的吗？好美丽的项链喔！〈能力起了变化〉", colorWhite)
	for _, stat := range []struct {
		index, mod int
		name       string
	}{
		{1, data.ModAtk, "腕力成长率"},
		{2, data.ModDef, "耐久力成长率"},
		{3, data.ModQuick, "速度成长率"},
		{0, data.ModHP, "体力成长率"},
	} {
		change := mods[stat.mod]
		value := pet.Alloc[stat.index] + change
		pet.Alloc[stat.index] = max(0, min(50, value))
		var message string
		switch {
		case value > 50:
			message = "已经达到最高了。"
		case value < 0:
			message = "已经为零了。"
		case change > 2:
			message = "大幅提高。"
		case change > 0:
			message = "略为提高。"
		case change < 0:
			message = "略为减少。"
		default:
			continue
		}
		w.sysMsg(e, stat.name+" "+message, colorWhite)
	}
	w.useUp(e, slot)
	w.feedChanged(e)
}
