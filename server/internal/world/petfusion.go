package world

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"sa/server/internal/data"
	"sa/server/internal/petfusion"
)

// 宠物融合（#584）：融合 NPC（npc/npc_petfusion.c）、营养剂喂蛋（item/item_event.c ITEM_useFusionEditBase）、
// 在线时每分钟的检查（char/enemy.c PET_CheckIncubate）与孵化（EVOLUTION_createPetFromEnemyIndex）。
// 数值都在 petfusion 包；这里只接世界状态。设定 rules.petFusion 关着时 NPC 不出现、营养剂没有作用。

// 融合 NPC 的窗口编号（WINDOW_TALKSTART / WINDOW_TALKSELECT）
const (
	seqFusionStart = iota + 1
	seqFusionSelect
)

// featureOn 是 .create 的 feature= 对应的设定；不认得的一律当关着。
func (w *World) featureOn(name string) bool {
	switch name {
	case "petFusion":
		return w.Rules.PetFusion
	}
	return false
}

// updateFeatureNPCs 按设定显示或藏起有 feature= 的 NPC（开机时与世界开始跑时各做一次）。
func (w *World) updateFeatureNPCs() {
	for _, n := range w.featureNPCs {
		s := n.npc.Sprite
		if !w.featureOn(n.npc.Feature) {
			s = timeManHidden
		}
		w.setNPCSprite(n, s)
	}
}

// petFusionTalk 是 NPC_PetFusionManTalked + NPC_PetFusion_selectWindow(WINDOW_START)。
func (w *World) petFusionTalk(p, n *entity) {
	if !w.Rules.PetFusion {
		return
	}
	if p.party != nil { // Action_PartyCheck
		w.npcSay(p, n, "请一个一个来！")
		return
	}
	msg, ok := data.ArgField(n.npc.Arg, "StartMsg")
	if !ok {
		return
	}
	w.sendWindow(p, n, "message", BtnYesNo, seqFusionStart, npcText(msg))
}

// petFusionReply 是 NPC_PetFusionManWindowTalked。选宠物的窗口（WINDOWS_MESSAGETYPE_PETFUSION）回传 "主宠|副宠1|副宠2"（1 起的格位，副宠2 可以不选）。
func (w *World) petFusionReply(p, n *entity, win *npcWindow, button int, sel string) {
	if !w.Rules.PetFusion || button != BtnYes {
		return
	}
	switch win.seq {
	case seqFusionStart:
		if p.party != nil {
			w.npcSay(p, n, "请一个一个来！")
			return
		}
		if free, ok := data.ArgField(n.npc.Arg, "FREE"); ok && !w.passCheck(p, free) {
			return
		}
		msg, ok := data.ArgField(n.npc.Arg, "SelectMsg")
		if !ok {
			return
		}
		w.sendWindow(p, n, "petfusion", BtnYesNo, seqFusionSelect, npcText(msg))
	case seqFusionSelect:
		if p.party != nil {
			w.npcSay(p, n, "请一个一个来！")
			return
		}
		if msg := w.doPetFusion(p, n, sel); msg != "" {
			w.sysMsg(p, msg, colorYellow)
		}
	}
}

// parseFusionSlots 读 "主宠|副宠1|副宠2"（1..5），回传 0 起的格位：至少主宠与副宠1，副宠2 没选（空、0、-1）就不算。
func parseFusionSlots(sel string) ([]int, bool) {
	parts := strings.Split(sel, "|")
	if len(parts) < 2 {
		return nil, false
	}
	var slots []int
	for i, s := range parts[:min(3, len(parts))] {
		v, err := strconv.Atoi(strings.TrimSpace(s))
		switch {
		case err == nil && v >= 1 && v <= PetSlots:
			slots = append(slots, v-1)
		case i == 2 && (err != nil || v <= 0):
			// 没选副宠2
		default:
			return nil, false
		}
	}
	return slots, true
}

// fusionParent 把宠物栏的一只换成 petfusion 的资格资料。
func (w *World) fusionParent(e *entity, slot int) petfusion.Parent {
	pet := e.pets.Pets[slot]
	code := -1
	if t := w.game.Battle.Temps[pet.TempNo]; t != nil {
		code = t.FusionCode
	}
	return petfusion.Parent{Slot: slot, TempNo: pet.TempNo, Code: code, Level: pet.Level, Trans: pet.Trans,
		Alloc: pet.Alloc, Attr: pet.Attr, Skills: pet.Skills, Riding: e.pets.Ride == slot, Egg: pet.Egg != nil, Fused: pet.Fused > 0,
		Guard: pet.Guard, Quest: pet.EventPet, Away: pet.Away,
		Equipped: slices.ContainsFunc(pet.Items, func(it *Item) bool { return it != nil })}
}

// fusionEnemy 是 NPC_getPetArrayForNo / EVOLUTION_createPetFromEnemyIndex 找的敌人：模板是 tempNo 的第一个（编号最小的）。
func (w *World) fusionEnemy(tempNo int) *data.Enemy {
	var found *data.Enemy
	for _, en := range w.game.Battle.Enemies {
		if en.TempNo == tempNo && (found == nil || en.ID < found.ID) {
			found = en
		}
	}
	return found
}

// doPetFusion 是 NPC_DoPetFusion：全部检查做完才动宠物栏，失败回传要说的话。
// 原版先收走父母再生蛋，生蛋失败时父母就没了（npc_petfusion.c:224-238）；这里先把蛋做好，再一次换掉。
func (w *World) doPetFusion(p, n *entity, sel string) string {
	slots, ok := parseFusionSlots(sel)
	if !ok {
		return petfusion.MsgFailed
	}
	parents := make([]petfusion.Parent, 0, len(slots))
	for _, s := range slots {
		pet := p.pets.Pets[s]
		switch {
		case pet == nil:
			return petfusion.MsgFailed
		case pet.CommissionID != 0:
			return "委托出售中的宠物不能融合。"
		}
		parents = append(parents, w.fusionParent(p, s))
	}
	plan, msg := petfusion.Prepare(parents[0], parents[1:])
	if msg != "" {
		return msg
	}
	eggID, _ := data.ArgField(n.npc.Arg, "ADDEGGID")
	eggEnemy, result, resultEnemy := w.game.Battle.Enemies[data.Atoi(eggID)], w.game.Battle.Temps[plan.Result], w.fusionEnemy(plan.Result)
	if eggEnemy == nil || w.game.Battle.Temps[eggEnemy.TempNo] == nil || result == nil || resultEnemy == nil {
		return petfusion.MsgFailed
	}
	egg := w.newFusionEgg(p, eggEnemy, result, plan)
	for _, s := range slots {
		w.removePet(p, s)
	}
	w.addPet(p, egg) // 至少空出两格，一定放得下
	w.sysMsg(p, "拿到"+egg.Name+"。", colorYellow)
	w.petsChanged(p)
	w.log.Info("宠物融合", "char", p.name, "parents", len(slots), "result", plan.Result)
	w.noteResidentFusionEvent(p, fusionEventEgg)
	return ""
}

// levelExp 是升到 level 级要的累积经验（petFromEnemy 同样的取法）。
func (w *World) levelExp(level int) int {
	if level >= 0 && level < len(w.game.Battle.LevelExp) {
		return w.game.Battle.LevelExp[level]
	}
	return 0
}

// newFusionEgg 是 PETFUSION_AddEgg + PETFUSION_SetNewEgg：宠物蛋（ADDEGGID 的敌人）、1 级、技能栏 7、二转；
// 成长是融合算出来的，能力按产物的模板算。
func (w *World) newFusionEgg(e *entity, eggEnemy *data.Enemy, result *data.EnemyTemp, plan petfusion.Plan) *Pet {
	egg := w.petFromEnemy(eggEnemy)
	vals := petfusion.NewEgg(w.rnd, plan)
	s := petfusion.Stats(1, result.InitNum, result.LvUpPoint, petfusion.AddPoints(w.rnd, vals.Alloc))
	egg.Level, egg.Exp = 1, w.levelExp(1)
	egg.Alloc, egg.Rank, egg.Skills, egg.Slot = vals.Alloc, vals.Rank, vals.Skills, petfusion.EggSlot
	egg.Vital, egg.Str, egg.Tgh, egg.Dex = s[0], s[1], s[2], s[3]
	egg.Born = &[4]int{s[0], s[1], s[2], s[3]}
	egg.Owner, egg.Trans, egg.Fused = e.char.ID, petfusion.FusedTrans, 1
	egg.Egg = &PetEgg{Target: result.TempNo, Feeds: petfusion.FeedTimes, Last: w.now().Unix()}
	egg.HP = w.petMaxHP(egg)
	return egg
}

// incubating 是还在孵的蛋。
func (p *Pet) incubating() bool { return p != nil && p.Egg != nil && p.Egg.Feeds > 0 }

// resetEggTimer 是 CHAR_ResetPetEggFusionTime（上线）与 NPC_PetDel3（从宠物店领回）：喂食计时从现在重新算，离线与寄放的时间不算。
func (w *World) resetEggTimer(p *Pet) {
	if p.incubating() {
		p.Egg.Last = w.now().Unix()
	}
}

// digestMinutes 是 ITEM_useFusionEditBase 的“消化药”：参数以“消”开头，后面是提早的分钟数（原版取 "|" 后的第 2 段）。
func digestMinutes(arg string) (int, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(arg), "消")
	if !ok {
		return 0, false
	}
	return data.Atoi(strings.TrimLeft(rest, "| ")), true
}

// useFusionFeed 是 ITEM_useFusionEditBase：一小时喂一次，营养值照道具的加值累加，喂满 40 次孵化。
// 原版对不是蛋的宠物说“？？？”并收走道具；这里不收。
func (w *World) useFusionFeed(e *entity, slot int, def *data.ItemDef, petSlot int, pet *Pet) {
	switch {
	case !w.Rules.PetFusion:
		w.sysMsg(e, "？？？", colorYellow)
		return
	case pet == nil:
		w.sysMsg(e, "物品仅限宠物使用。", colorYellow)
		return
	case !pet.incubating() || pet.Away:
		w.sysMsg(e, "这个道具只能喂给宠物蛋。", colorYellow)
		return
	}
	now := w.now().Unix()
	if minutes, ok := digestMinutes(def.Argument); ok {
		pet.Egg.Last -= int64(minutes) * 60
		w.useUp(e, slot)
		w.sysMsg(e, fmt.Sprintf("加快宠物蛋的消化速度 %d 分钟。", minutes), colorYellow)
		if wait := petfusion.FeedWait(pet.Egg.Last, now); wait <= 0 {
			w.sysMsg(e, fmt.Sprintf("宠物蛋已经可以喂食了，超过喂食时间%d分%d秒。", -wait/60, -wait%60), colorYellow)
		}
		w.feedChanged(e)
		return
	}
	if wait := petfusion.FeedWait(pet.Egg.Last, now); wait > 0 {
		w.sysMsg(e, fmt.Sprintf("宠物蛋需过%d分%d秒才可喂食。", wait/60, wait%60), colorYellow)
		return
	}
	if pet.Egg.Feeds == 1 && (w.fusionEnemy(pet.Egg.Target) == nil || w.game.Battle.Temps[pet.Egg.Target] == nil) {
		w.sysMsg(e, "宠物孵化发生错误。", colorYellow) // 原版这时蛋已经喂完却孵不出来；这里不喂，留着蛋
		return
	}
	it := e.inv[slot]
	add := [4]int{it.Mods[data.ModHP], it.Mods[data.ModAtk], it.Mods[data.ModDef], it.Mods[data.ModQuick]}
	nutrient, msgs := petfusion.Nourish(pet.Egg.Nutrient, add)
	pet.Egg.Nutrient = nutrient
	for _, m := range msgs {
		w.sysMsg(e, m, colorYellow)
	}
	pet.Egg.Feeds--
	pet.Egg.Last = now
	w.useUp(e, slot)
	w.noteResidentFusionEvent(e, fusionEventFeed)
	if pet.Egg.Feeds <= 0 {
		w.hatchEgg(e, petSlot)
	} else {
		w.sysMsg(e, fmt.Sprintf("蛋〈%s〉还要喂食 %d 次。", pet.displayName(), pet.Egg.Feeds), colorYellow)
	}
	w.feedChanged(e)
}

// feedChanged：喂食同时改了道具栏与宠物栏。两份都先序列化，再排存档：itemsChanged 排的第一笔存档
// 可能在 petsChanged 之前就被写进去，不能是“营养剂扣了、蛋没变”的状态。
func (w *World) feedChanged(e *entity) {
	e.char.Pets = e.pets.String()
	w.itemsChanged(e)
	w.petsChanged(e)
}

// hatchEgg 是 EVOLUTION_createPetFromEnemyIndex：营养值换成成长，技能照蛋的（再滤一次），产物的模板与等级，二转、不能再融合。
// 孵出来的宠物放回蛋原来的格子。
func (w *World) hatchEgg(e *entity, slot int) {
	egg := e.pets.Pets[slot]
	en := w.fusionEnemy(egg.Egg.Target)
	t := w.game.Battle.Temps[egg.Egg.Target]
	if en == nil || t == nil {
		return
	}
	pet := w.petFromEnemy(en)
	base := petfusion.HatchAlloc(egg.Alloc, egg.Egg.Nutrient)
	s := petfusion.Stats(pet.Level, t.InitNum, t.LvUpPoint, petfusion.AddPoints(w.rnd, base))
	pet.Alloc = base
	pet.Vital, pet.Str, pet.Tgh, pet.Dex = s[0], s[1], s[2], s[3]
	pet.Born = &[4]int{s[0], s[1], s[2], s[3]}
	pet.Skills = petfusion.FilterSkills(egg.Skills)
	pet.Owner, pet.Trans, pet.Fused = e.char.ID, petfusion.FusedTrans, 1
	pet.HP = w.petMaxHP(pet)
	e.pets.Pets[slot] = pet
	w.sysMsg(e, fmt.Sprintf("蛋〈%s〉孵化成〈%s〉。", egg.displayName(), pet.Name), colorYellow)
	w.log.Info("宠物蛋孵化", "char", e.name, "result", t.TempNo)
	w.noteResidentFusionEvent(e, fusionEventHatch)
}

// tickEggs 是 PET_CheckIncubate（_USER_CHARLOOPS）：主人在线、蛋在宠物栏时每分钟检查一次。
func (w *World) tickEggs(e *entity) {
	now := w.now().Unix()
	changed := false
	for _, pet := range e.pets.Pets {
		if !pet.incubating() || pet.Away {
			continue
		}
		before := petfusion.IncubatingEgg{Last: pet.Egg.Last, Feeds: pet.Egg.Feeds, Alloc: pet.Alloc}
		after, ev := petfusion.Incubate(before, now)
		pet.Egg.Last, pet.Egg.Feeds, pet.Alloc = after.Last, after.Feeds, after.Alloc
		changed = changed || after != before
		switch ev {
		case petfusion.IncubateNeglect:
			w.sysMsg(e, fmt.Sprintf("蛋〈%s〉的品质变差了。", pet.displayName()), colorYellow)
			w.noteResidentFusionEvent(e, fusionEventPenalty)
		case petfusion.IncubateFeedable:
			w.sysMsg(e, fmt.Sprintf("蛋〈%s〉呈现可喂食状态。", pet.displayName()), colorYellow)
		}
	}
	if changed {
		w.petsChanged(e)
	}
}
