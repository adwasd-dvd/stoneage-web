package world

import (
	"strconv"
	"strings"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// NPC 参数里与宠物有关的条件与动作（npc_exchangeman.c NPC_PetLvCheck / NPC_PetLvCheckType2 / NPC_EventAddPet / NPC_EventDelPet，
// npc_eventaction.c ActionCheckMyPet）。宠物都按模板编号（CHAR_PETID）认。
// 任务交换的条件写成 "PET<等级-模板编号[*只数]"，含 "EV" 的只认任务给的宠物（CHAR_ENDEVENT 为 1），否则只认其他宠物；
// 段里写了 Pet_Name 时还要宠物的名字（CHAR_getUseName）与参数的 Pet_Name 相同。
// 原版 GetEgg 要 _NPC_FUSION（没开），pet_skill（任务里教宠物技能）数据里没有用到，都没做。

// exPetCond 是解开的宠物条件。
type exPetCond struct {
	temp, count, level, flg int
	event                   bool
}

// parseExPet 解开 "PET<20-1234*2"：比较符照原版的顺序找 "<"、">"、"="（"!=" 也当作 "="）。
func parseExPet(c string) exPetCond {
	head, tail, _ := strings.Cut(c, "-")
	pc := exPetCond{count: 1, event: strings.Contains(c, "EV")}
	if id, n, ok := strings.Cut(tail, "*"); ok {
		pc.temp, pc.count = data.Atoi(id), data.Atoi(n)
	} else {
		pc.temp = data.Atoi(tail)
	}
	switch {
	case strings.Contains(c, "<"):
		_, v, _ := strings.Cut(head, "<")
		pc.flg, pc.level = exLess, data.Atoi(v)
	case strings.Contains(c, ">"):
		_, v, _ := strings.Cut(head, ">")
		pc.flg, pc.level = exGreater, data.Atoi(v)
	case strings.Contains(c, "="):
		_, v, _ := strings.Cut(head, "=")
		pc.flg, pc.level = exEq, data.Atoi(v)
	}
	return pc
}

// match 是 NPC_PetLvCheckType2：这只宠物符不符合（模板、是不是任务宠物、等级、名字）。
func (pc exPetCond) match(p *Pet, name string, needName bool) bool {
	return p != nil && p.TempNo == pc.temp && p.EventPet == pc.event && exCmp(pc.level, p.Level, pc.flg) &&
		(!needName || p.displayName() == name)
}

// exPetName 是段里的 Pet_Name（原版看到段里有这个关键字就要求名字对上，名字取 NPC 参数里第一个 Pet_Name）。
func exPetName(n *entity, b string) (string, bool) {
	if _, ok := data.ArgField(b, "Pet_Name"); !ok {
		return "", false
	}
	name, _ := data.ArgField(n.npc.Arg, "Pet_Name")
	return name, true
}

// exPetCheck 是 NPC_PetLvCheck：符合条件的宠物要有那么多只。
func exPetCheck(p *entity, c, name string, needName bool) bool {
	pc := parseExPet(c)
	n := 0
	for _, pet := range p.pets.Pets {
		if pc.match(pet, name, needName) {
			n++
		}
	}
	return n >= pc.count
}

// exPetSlots computes the hand-in without changing the party. Later conditions
// skip pets already selected by earlier ones, just as sequential removal does.
func exPetSlots(p, n *entity, b, spec, group string) ([]int, bool) {
	works := strings.Split(spec, ",")
	if strings.Contains(spec, "EVDEL") {
		works = strings.Split(group, "&")
	}
	name, needName := exPetName(n, b)
	for _, c := range works {
		if strings.Contains(c, "PET") && !exPetCheck(p, c, name, needName) {
			return nil, false
		}
	}
	var slots []int
	var selected [PetSlots]bool
	for _, c := range works {
		if !strings.Contains(c, "PET") {
			continue
		}
		pc := parseExPet(c)
		limit := -1
		if strings.Contains(c, "*") {
			limit = pc.count
		}
		for i := 0; i < PetSlots && limit != 0; i++ {
			if pet := p.pets.Pets[i]; !selected[i] && pc.match(pet, name, needName) {
				slots = append(slots, i)
				selected[i] = true
				limit--
			}
		}
	}
	return slots, true
}

// exDelPets 是 NPC_AcceptDel / NPC_EventAdd 的 DelPet：先确认每一项都有（NPC_PetLvCheck），再交出。
// 写了 "*只数" 的交出那么多只，没写的把符合的全部交出。EVDEL 按成立的那组 EVENT 里的 PET 条件。回传 false 表示交换不成立。
func (w *World) exDelPets(p, n *entity, b, spec, group string) bool {
	slots, ok := exPetSlots(p, n, b, spec, group)
	if !ok || p.fight != nil {
		return false
	}
	for _, i := range slots {
		w.giveUpPet(p, i)
	}
	if len(slots) > 0 {
		w.petsChanged(p)
	}
	return true
}

// giveUpPet 是 NPC_EventDelPet：交出第 i 格的宠物（骑着的先下来，出战的改为没有）。
func (w *World) giveUpPet(p *entity, i int) {
	pet := p.pets.Pets[i]
	if p.pets.Ride == i {
		w.dismount(p)
	}
	w.removePet(p, i)
	w.sysMsg(p, "交出"+pet.Name+"。", colorWhite)
}

// eventPetReturns selects the pets an NPC can collect with DelPet. Unlike
// ExChangeMan, the WarpMan condition matches ordinary and quest pets alike.
func eventPetReturns(p *entity, spec string) ([]int, bool) {
	if p.fight != nil {
		return nil, false
	}
	var slots []int
	var selected [PetSlots]bool
	for _, term := range strings.Split(spec, ",") {
		pc := parseExPet(term)
		if pc.temp <= 0 || pc.count <= 0 {
			return nil, false
		}
		if strings.Contains(term, "!=") {
			pc.flg = exNe
		}
		exact := strings.Contains(term, "*")
		count := 0
		for slot, pet := range p.pets.Pets {
			if selected[slot] || pet == nil || pet.Away || pet.TempNo != pc.temp || !exCmp(pc.level, pet.Level, pc.flg) {
				continue
			}
			slots = append(slots, slot)
			selected[slot] = true
			count++
			if exact && count == pc.count {
				break
			}
		}
		if exact && count < pc.count {
			return nil, false
		}
	}
	return slots, true
}

// exGetPet 是 NPC_EventAddPet：宠物栏满了回 false（原版显示 PetFullMsg）；参数是敌人编号，有 "," 时随机一种；
// 接下委托（mode 0）给的是任务宠物（CHAR_ENDEVENT = 1），交换（mode 1）给的是一般宠物。
func (w *World) exGetPet(p *entity, spec string, mode int) bool {
	return w.exGetPetFrom(p, nil, "", spec, mode)
}
func (w *World) exGetPetFrom(p, n *entity, b, spec string, mode int) bool {
	if p.pets.free() < 0 {
		return false
	}
	pet := w.exDrawPet(spec)
	if pet == nil {
		return false
	}
	bindResidentKuga(p, n, pet, b)
	w.exReceivePet(p, pet, mode == 0)
	w.petsChanged(p)
	return true
}

// Validate the actual draw before surrendering any pets. Never reroll a
// missing definition or treat a malformed token as enemy zero.
func (w *World) exDrawPet(spec string) *Pet {
	ids := strings.Split(spec, ",")
	// ler7.arg uses GetPet:2515*1. NPC_EventAddPet takes one pet
	// from the leading enemy number, even with that quantity suffix.
	token := strings.TrimSpace(ids[w.rnd.IntN(len(ids))])
	id, err := strconv.Atoi(strings.TrimSuffix(token, "*1"))
	if err != nil {
		return nil
	}
	en := w.game.Battle.Enemies[id]
	if en == nil || w.game.Battle.Temps[en.TempNo] == nil || en.LvMin < 0 || en.LvMax < en.LvMin {
		return nil
	}
	return w.petFromEnemy(en)
}

func (w *World) exReceivePet(p *entity, pet *Pet, event bool) {
	pet.bindMarefiaOwner(p.char.ID)
	pet.EventPet = event
	w.addPet(p, pet)
	w.recordResidentPetAcquisition(p, pet, "NPC 领宠", "领取 "+pet.Name)
	w.sysMsg(p, "拿到"+pet.Name+"。", colorWhite)
}

// NPC_AcceptDel removes the selected pets before filling the first free
// slot. A full roster can therefore still trade a pet for another one.
func (w *World) exAcceptPets(p, n *entity, st exState, b, group string) bool {
	var slots []int
	if spec, del := data.ArgField(b, "DelPet"); del {
		var ok bool
		slots, ok = exPetSlots(p, n, b, spec, group)
		if !ok || p.fight != nil {
			return false
		}
	}
	var reward *Pet
	if spec, get := data.ArgField(b, "GetPet"); get {
		if len(slots) == 0 && p.pets.free() < 0 {
			w.exMsgDisp(p, n, exPetFull, st)
			return false
		}
		reward = w.exDrawPet(spec)
		if reward == nil {
			const msg = "本次奖励宠物资料无效，未进行交换。"
			p.refuseResidentNPC(msg)
			w.sysMsg(p, msg, colorYellow)
			return false
		}
	}
	for _, slot := range slots {
		w.giveUpPet(p, slot)
	}
	if reward != nil {
		// NPC_EventAddPet records the recipient. Limit this to the verified
		// fish reward and the three verified hero recruitments.
		if reward.EnemyID == 93 && reward.TempNo == 171 && n != nil && n == w.katanCollector() {
			reward.Owner = p.char.ID
		}
		bindPrincess(p, n, reward, b)
		bindHeroRecruit(p, n, reward, b)
		bindResidentKuga(p, n, reward, b)
		w.exReceivePet(p, reward, false)
	}
	if reward != nil || len(slots) > 0 {
		w.publishPets(p)
	}
	return true
}

// petFromEnemy 是 ENEMY_createPetFromEnemyIndex：等级在敌人的等级范围里随机，成长照 ENEMY_createEnemy，HP 补满，
// 经验是那一级的起点（CHAR_setMaxExpFromLevel）。没有捕获者，谁都能改名。
func (w *World) petFromEnemy(en *data.Enemy) *Pet {
	lv := en.LvMin + w.rnd.IntN(en.LvMax-en.LvMin+1)
	f := battle.NewEnemy(battle.EnemySpec{Enemy: en, Temp: w.game.Battle.Temps[en.TempNo], Level: lv}, battle.EnemySlot(0), w.game.Battle.Skills, w.rnd)
	pet := petFromFighter(f, 0)
	pet.GetLevel = 0
	pet.HP = w.petMaxHP(pet)
	if lv < len(w.game.Battle.LevelExp) {
		pet.Exp = w.game.Battle.LevelExp[lv]
	}
	return pet
}

// petCheck 是 ActionCheckMyPet（传送员、战斗 NPC 等的 "PET<等级-模板编号"）：第一只这个模板的宠物的等级拿来比。
func (w *World) petCheck(p *entity, level, flg, temp int) bool {
	if temp <= 0 {
		return false
	}
	for _, pet := range p.pets.Pets {
		if pet != nil && pet.TempNo == temp {
			return compare(level, pet.Level, flg)
		}
	}
	return false
}
