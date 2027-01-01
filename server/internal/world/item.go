package world

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Item 是一件道具的实例。能力值在产生时从道具定义的 [最小, 最大] 里随机取（ITEM_getRandomValue）。
type Item struct {
	ID   int                `json:"id"`
	Mods [data.ModCount]int `json:"m"`
	// Resist stores the item's rolled poison, paralysis, sleep, stone, drunk and confusion modifiers.
	Resist *[6]int `json:"resist,omitempty"`
	// InlaidDamage records the fixed damage and protection totals after socketing.
	InlaidDamage *[2]int `json:"inlaidDamage,omitempty"`
	Pile         int     `json:"n,omitempty"` // 堆叠数（0 视为 1）
	// 有次数的飞行道具（ITEM_useWarpForNum）改写过的参数与剩下的次数（ITEM_ARGUMENT / ITEM_DAMAGEBREAK）；空的用道具定义的
	Arg  string `json:"arg,omitempty"`
	Uses int    `json:"uses,omitempty"`
	// Used 是有次数的施法道具（ITEM_useMagic）用过几次
	Used int `json:"used,omitempty"`
	// Dur 是目前的耐久（ITEM_DAMAGECRUSHE，0 是还没算过 = 产生时的值），Crush 是损坏等级（ITEM_CRUSHLEVEL：0 完好 1 受损 2 毁坏 3 不堪使用）
	Dur   int `json:"dur,omitempty"`
	Crush int `json:"crush,omitempty"`
	// Merged 是加工 / 料理做出来的（ITEM_MERGEFLG，魔术笔只能改这种）；Name 是改过的名字（ITEM_SECRETNAME）
	Merged      bool   `json:"merged,omitempty"`
	Name        string `json:"name,omitempty"`
	QuestReward bool   `json:"questReward,omitempty"`
	// 镶过宝石的精工装备（PETSKILL_ITEM_inslay）：已镶的代码（ITEM_INLAYCODE）、改写的说明（ITEM_EFFECTSTRING）、
	// 宝石带来的咒术（ITEM_MAGICID / MAGICUSEMP：编号、MP）
	Inlay string  `json:"inlay,omitempty"`
	Memo  string  `json:"memo,omitempty"`
	Magic *[2]int `json:"magic,omitempty"`
	// Preserve the assignment on items saved while the summon server is rolled back.
	AngelMissionID int64 `json:"angelMissionId,omitempty"`

	// GMSV omits an empty ITEM_ARGUMENT from saves, so a reload restores the template argument.
	inlayArgumentCleared bool
}

func (it *Item) count() int { return max(1, it.Pile) }

func (it *Item) argument(def *data.ItemDef) string {
	if it.Arg != "" || it.inlayArgumentCleared {
		return it.Arg
	}
	return def.Argument
}

// inventory 是 9 个装备位 + 45 格道具栏（_NEW_ITEM_ 三页），下标见 data.Slot*。
type inventory [data.ItemSlots]*Item

func parseInventory(s string) *inventory {
	inv := &inventory{}
	if s == "" {
		return inv
	}
	var list []*Item
	if err := json.Unmarshal([]byte(s), &list); err != nil {
		return inv
	}
	copy(inv[:], list)
	return inv
}

func (inv *inventory) String() string {
	b, _ := json.Marshal(inv[:])
	return string(b)
}

// newItem 是 ITEM_makeItem：各项能力在最小、最大值之间随机。
func (w *World) newItem(def *data.ItemDef) *Item {
	it := &Item{ID: def.ID, Pile: 1, Dur: durStart(def)}
	if def.CanPile {
		it.Pile = max(1, def.InitialPile)
	}
	for i, r := range def.Mods {
		it.Mods[i] = r[0]
		if r[1] > r[0] {
			it.Mods[i] += w.rnd.IntN(r[1] - r[0] + 1)
		}
	}
	if def.Resist != [6][2]int{} {
		var resist [6]int
		for i, bounds := range def.Resist {
			resist[i] = bounds[0]
			if bounds[1] > bounds[0] {
				resist[i] += w.rnd.IntN(bounds[1] - bounds[0] + 1)
			}
		}
		it.Resist = &resist
	}
	return it
}

// itemStatusResist uses the midpoint of the table range for old items that
// predate saved resistance rolls. Fixed values are recovered exactly.
func itemStatusResist(it *Item, def *data.ItemDef) [6]int {
	if it.Resist != nil {
		return *it.Resist
	}
	var resist [6]int
	for i, bounds := range def.Resist {
		resist[i] = (bounds[0] + bounds[1]) / 2
	}
	return resist
}

func itemPhysicalDamage(it *Item, def *data.ItemDef) [2]int {
	if it.InlaidDamage != nil {
		return *it.InlaidDamage
	}
	return [2]int{def.OtherDamage, def.OtherDefense}
}

// addItem adds a new inventory entry in the first free slot.
func (w *World) addItem(inv *inventory, it *Item) int {
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if inv[i] == nil {
			inv[i] = it
			return i
		}
	}
	return -1
}

// dualWeaponScale follows ITEM_equipEffect's physical rank calculation.
func dualWeaponScale(e *entity) int {
	if e.char.Profession == professionFighter {
		for _, skill := range learnedProfessionSkills(e) {
			if skill.ID == 43 {
				return 20 + 3*battle.ProfessionAttackRank(skill.Proficiency)
			}
		}
	}
	return 0
}

func offhandWeapon(slot int, def *data.ItemDef) bool {
	return slot == data.SlotShield && def != nil && data.EquipSlot(def.Type) == data.SlotArm
}

// playerEquipSlot follows ITEM_getEquipPlace for a weapon moved out of the bag.
func (w *World) playerEquipSlot(e *entity, def *data.ItemDef) int {
	slot := data.EquipSlot(def.Type)
	if slot == data.SlotArm && def.Type != data.ItemBow && e.inv[data.SlotShield] == nil {
		if held := w.itemDef(e.inv[data.SlotArm]); held != nil && held.Type != data.ItemBow && dualWeaponScale(e) > 0 {
			return data.SlotShield
		}
	}
	return slot
}

// autoEquipSlot follows CHAR_ItemUse. Explicit moves still use canEquip
// against the requested slot, including its same-type restriction.
func (w *World) autoEquipSlot(e *entity, def *data.ItemDef) int {
	slot := w.playerEquipSlot(e, def)
	if slot != data.SlotDeco1 {
		return slot
	}
	first, second := w.itemDef(e.inv[slot]), w.itemDef(e.inv[data.SlotDeco2])
	switch {
	case first != nil && first.Type == def.Type:
		return slot
	case second != nil && second.Type == def.Type:
		return data.SlotDeco2
	case first != nil && second == nil:
		return data.SlotDeco2
	default:
		return slot
	}
}

type equipmentCombatBonuses struct {
	hit, parry, attachPile, sequence int
	magic                            battle.EquippedMagic
	resist                           [6]int
	physical                         battle.PhysicalEquipment
}

// equipMods 是 ITEM_equipEffect：所有装备的能力加总。参数里写了"攻""防""敏""体""气""运""魅""回"的，那一项是百分比。
// items 是装备着的那几格（角色的装备位或宠物身上的道具），base 是不含装备时的攻、防、敏、HP、MP（用于百分比）。
func (w *World) equipMods(items []*Item, base [5]int, profession int, pet bool, offhandScale int) (mods [data.ModCount]int, attrib [4]int, combat equipmentCombatBonuses) {
	keys := []string{"攻", "防", "敏", "体", "气", "运", "魅", "回"}
	for slot, it := range items {
		if it == nil {
			continue
		}
		def := w.game.Items[it.ID]
		if def == nil || def.NeedProfession > 0 && def.NeedProfession != profession {
			continue
		}
		offhand := !pet && offhandWeapon(slot, def)
		if offhand && offhandScale == 0 {
			continue
		}
		arg := it.argument(def)
		for i := range mods {
			v := it.Mods[i]
			if offhand {
				v = v * offhandScale / 100
			} else if i < len(base) && strings.Contains(arg, keys[i]) {
				v = base[i] * v / 100
			}
			mods[i] += v
		}
		if offhand {
			combat.hit += def.HitBonus * offhandScale / 100
			combat.parry += def.Parry * offhandScale / 100
			combat.attachPile += def.AttachPile * offhandScale / 100
			combat.sequence += def.Sequence * offhandScale / 100
		} else if pet || slot != data.SlotShield || def.Type == data.ItemWShield {
			combat.hit += def.HitBonus
			combat.parry += def.Parry
			combat.attachPile += def.AttachPile
			combat.sequence += def.Sequence
		}
		scale := 100
		if offhand {
			scale = offhandScale
		}
		physical := itemPhysicalDamage(it, def)
		combat.physical.OtherDamage += physical[0] * scale / 100
		combat.physical.OtherDefense += physical[1] * scale / 100
		combat.physical.NeglectGuard += def.NeglectGuard * scale / 100
		for i, value := range itemStatusResist(it, def) {
			if offhand {
				value = value * offhandScale / 100
			}
			combat.resist[i] += value
		}
		if !pet {
			combat.addMagic(it, def)
		}
		if def.Attrib >= 1 && def.Attrib <= 4 {
			attrib[def.Attrib-1] += def.AttribValue
		}
	}
	combat.parry = min(1000, max(0, combat.parry))
	combat.sequence = min(100, max(0, combat.sequence)) // ITEM_equipEffect: ITEM_MODIFYSEQUENCE 0..100
	combat.physical.OtherDamage = max(-100, min(100, combat.physical.OtherDamage))
	combat.physical.OtherDefense = max(-100, min(100, combat.physical.OtherDefense))
	return
}

func (combat *equipmentCombatBonuses) addMagic(it *Item, def *data.ItemDef) {
	if def.AttachFunc != "ITEM_MagicEquitWear" && def.AttachFunc != "ITEM_P_MagicEquitWear" && def.AttachFunc != "ITEM_MagicResist" {
		return
	}
	arg := it.argument(def)
	amount := func(key string) int {
		raw, _ := data.ArgField(arg, key)
		value := data.Atoi(raw)
		if value < -100 || value > 100 {
			return 0
		}
		return value
	}
	switch def.AttachFunc {
	case "ITEM_MagicEquitWear":
		for i, key := range [...]string{"EA", "WA", "FI", "WI"} {
			combat.magic.SpiritResist[i] += amount(key)
		}
		combat.magic.Dodge += amount("QU")
	case "ITEM_P_MagicEquitWear":
		for i, key := range [...]string{"FR", "TR", "IR"} {
			combat.magic.ProfessionSuit[i] += amount(key)
		}
	case "ITEM_MagicResist":
		arg = strings.TrimSpace(arg)
		for _, protection := range [...]struct {
			name  string
			bonus *int
		}{
			{"虚弱", &combat.magic.Weakness},
			{"魔障", &combat.magic.Barrier},
			{"沉默", &combat.magic.Silence},
			{"落马", &combat.magic.Dismount},
		} {
			if value, ok := strings.CutPrefix(arg, protection.name); ok {
				*protection.bonus = data.Atoi(strings.TrimLeft(value, " :："))
				return
			}
		}
		for _, entry := range []struct {
			element int
			names   []string
		}{
			{battle.ProfessionFire, []string{"抗火", "火抗"}},
			{battle.ProfessionThunder, []string{"抗雷", "雷抗", "抗电", "电抗"}},
			{battle.ProfessionIce, []string{"抗冰", "冰抗"}},
		} {
			for _, name := range entry.names {
				if value, ok := strings.CutPrefix(arg, name); ok {
					combat.magic.ProfessionResist[entry.element] = data.Atoi(strings.TrimLeft(value, " :："))
					return
				}
			}
		}
	}
}

// equipSprite 是 CHAR_getNewImagenumberFromEquip（char_data.c CHAR_eqimagetbl）：每个形象的每种颜色有 5 张连续的图，
// 依次是空手（拳套）、斧、棍、枪、弓；显示的形象 = 基本形象 + 武器种类（0..4），其他武器（回力镖、投掷类）用基本形象。
// equipSprite 是现在的形象：骑着宠物时是骑乘形象（ride.go），否则是拿着武器的形象。
func (w *World) equipSprite(e *entity) int {
	if s := e.passengerSprite(); s > 0 {
		// An explicit ride command can still set a mount while aboard, as in GMSV.
		if ride := w.rideSprite(e); ride > 0 {
			return ride
		}
		return s
	}
	if e.char.Pig > 0 {
		return pigSprite // 乌力化中（_CHAR_complianceParameter 保留乌力的形象）
	}
	if e.metamo != nil {
		return e.metamo.sprite // 变身中（_CHAR_complianceParameter 保留变身的形象）
	}
	if s := w.rideSprite(e); s > 0 {
		return s
	}
	return w.weaponSprite(e)
}

// weaponSprite 是 CHAR_getNewImagenumberFromEquip：人物原形象 + 武器种类。
func (w *World) weaponSprite(e *entity) int {
	base := e.char.Sprite
	if base < 100000 || base >= 100000+20*12 { // 只有玩家形象（SPR_001em 起的 48 组）有持武器的图
		return base
	}
	cat := data.ItemFist
	if wp := w.weapon(e); wp != nil {
		cat = wp.Type
	}
	if cat < 0 || cat > data.ItemBow {
		return base
	}
	return base + cat
}

// weapon 回传装备的武器（没有时 nil）。
func (w *World) weapon(e *entity) *data.ItemDef {
	if d := w.itemDef(e.inv[data.SlotArm]); d != nil && (d.NeedProfession <= 0 || d.NeedProfession == e.char.Profession) {
		return d
	}
	return nil
}

// The whole bag can be cloned during unrelated trades. Track the item
// definition rather than object identity, and turn off when it leaves.
func (w *World) checkMicrophone(e *entity) {
	if e.microphone != 0 && !w.hasItem(e, e.microphone) {
		e.microphone = 0
	}
}

// #131 automated disposal is narrower than a manual drop. Keep gear,
// custom goods, consumables other than meat, and quest/program stock.
func (w *World) stwDiscardable(it *Item, d *data.ItemDef) bool {
	if d == nil || it.QuestReward || it.AngelMissionID != 0 || it.Name != "" || it.Inlay != "" ||
		it.Merged || it.Magic != nil || d.DropAtLogout || d.VanishDrop || d.BlocksWalk ||
		strings.HasPrefix(d.Name, "*") || !d.CanPetMail {
		return false
	}
	meat := d.Image >= 24000 && d.Image <= 24044 && strings.Contains(d.Name, "肉")
	if !(meat && (d.UseFunc == "" || d.UseFunc == "ITEM_useRecovery") || d.Type == data.ItemOther && d.UseFunc == "") {
		return false
	}
	return !ranchItem(d.ID) && !radishQuestItem(d.ID) && !deliveryQuestItem(d.ID) && !mouseQuestItem(d.ID) &&
		(w.aiActors == nil || !w.residentProtectedItem(d))
}

func (w *World) sendInventory(e *entity) {
	w.checkMicrophone(e)
	msg := &proto.Inventory{Gold: e.char.Gold, Items: []proto.InvItem{}, DropCounts: append([]int(nil), e.dropCounts...)}
	pileLimit := -1
	for i, it := range e.inv {
		if it == nil {
			continue
		}
		def := w.game.Items[it.ID]
		if def == nil {
			continue
		}
		x := invItem(i, it, def)
		if e.aiActor == nil {
			x.Guard = it.dropGuard()
			if i >= data.EquipSlots {
				x.Instance = necklaceID(it)
				if w.stwDiscardable(it, def) {
					x.Flags |= 256
				}
			}
			// Owner-only hints on the existing inventory message. ItemMove
			// and ItemUse still recheck the live items before acting.
			if i >= data.EquipSlots && def.CanPile {
				if pileLimit < 0 {
					pileLimit = w.inventoryPileLimit(e)
				}
				if it.count() < pileLimit {
					x.Flags |= 64
				}
			}
			if i >= data.EquipSlots && w.Rules.PetFusion && residentFusionNutrient(def) {
				x.Flags |= 128
			}
			if def.UseFunc == "ITEM_useOtherEditBase" && i >= data.EquipSlots {
				mods := necklaceMods(it)
				x.Necklace = mods[:]
				x.NecklaceID = necklaceID(it)
			}
		}
		if i >= data.EquipSlots {
			x.Equip = w.autoEquipSlot(e, def)
			x.FieldHPKey = fieldMedicineKey(it, def, true)
			x.FieldMPKey = fieldMedicineKey(it, def, false)
		} else if offhandWeapon(i, def) {
			x.Equip = i
		}
		if offhandWeapon(x.Equip, def) {
			x.Params = itemParams(def, it, dualWeaponScale(e))
		}
		// 装备着的道具带的咒术（CHAR_makeStatusString 的 "J"：精灵窗口列出的内容）
		if m, mp := w.equipMagic(e, i); m != nil {
			x.FieldSpiritKey = w.fieldSpiritKey(it, m)
			x.Magic, x.MagicMemo, x.MagicMp, x.MagicField, x.MagicTarget, x.MagicDead, x.MagicFunc, x.MagicOption = m.Name, m.Comment, mp, m.Field, m.Target, m.Dead, m.Func, m.Option
		}
		msg.Items = append(msg.Items, x)
	}
	e.client.Send(msg)
	w.refreshQuests(e) // 用道具记进度的任务（JOT 的检查证明石）跟着道具栏变
}

// invItem 是 ITEM_makeItemStatusString 的内容（道具栏与宠物身上的道具共用）。
// flags 是原版的 flg：1 能宠物邮寄、2 能加工（CANMERGEFROM）、4 料理、8 金属、16 宝石、32 耐久不满（能修复）；
// alch 是精炼用的素材名（只有一种成分时是那一种，否则"杂"）；merged 是加工出来的（名字画黄色）。
func invItem(slot int, it *Item, def *data.ItemDef) proto.InvItem {
	x := proto.InvItem{Slot: slot, ID: it.ID, Name: def.Name, Image: def.Image, Memo: def.Memo,
		Level: def.Level, Pile: it.count(), Type: def.Type, Field: def.Field, Target: def.Target,
		Usable: def.UseFunc != "" && (def.Type == data.ItemOther || def.Type == data.ItemDish), Equip: data.EquipSlot(def.Type),
		Params: itemParams(def, it, 100), Damage: itemDamage(def, it), Merged: it.Merged, Alch: "杂", Jigsaw: jigsawArg(it, def)}
	if def.UseFunc == "ITEM_LoverSelectUser" && it.Arg != "" {
		x.Target = 0
	}
	if def.Field != 2 && (def.UseFunc == "ITEM_useRessurect" || def.UseFunc == "ITEM_ResAndDef") {
		x.BattleRecovery = "revive"
	}
	if def.UseFunc == "ITEM_useRecovery" && def.Field != 2 {
		x.BattleRecovery, x.BattleRecoveryAmount = battle.ItemRecovery(def.Argument)
	}
	if it.Name != "" {
		x.Name = it.Name
	}
	if it.Memo != "" {
		x.Memo = it.Memo
	}
	if def.UseFunc == "ITEM_Gold" {
		x.Memo = "超额作废，满额时仍消耗一件。" + x.Memo
	}
	if def.UseFunc == "ITEM_useEffectTohelos" && def.Argument == "-80|100" {
		x.Memo = "战斗自用会消耗整格，遇敌率修正为零。"
	}
	for _, f := range []struct {
		on  bool
		bit int
	}{{def.CanPetMail, 1}, {def.CanMergeFrom, 2}, {def.Type == data.ItemDish, 4}, {def.Type == data.ItemMetal, 8},
		{def.Type == data.ItemJewel, 16}, {def.Durability > 0 && itemDur(def, it) != def.Durability, 32}} {
		if f.on {
			x.Flags |= f.bit
		}
	}
	if len(def.Ings) == 1 {
		x.Alch = def.Ings[0].Name
	}
	return x
}

// itemParams 是 ITEM_makeItemStatusString 里（原版注释掉的）paramshow：这件道具实际的能力值。
// 道具产生时各项在 [最小, 最大] 之间随机，说明文字（effectstring）写的是固定值，这里列出真正的数值；
// 参数写了"攻""防"等字的那一项是百分比（ITEM_equipEffect），加上 %。没有任何加减的道具回传空字串。
func itemParams(def *data.ItemDef, it *Item, scale int) string {
	names := [data.ModCount]string{"攻", "防", "敏", "体", "气", "运", "魅", "回避", "必杀"}
	keys := []string{"攻", "防", "敏", "体", "气", "运", "魅", "回"}
	arg := it.argument(def)
	var parts []string
	for i, v := range it.Mods {
		v = v * scale / 100
		if v == 0 {
			continue
		}
		s := fmt.Sprintf("%s%+d", names[i], v)
		if scale == 100 && i < len(keys) && strings.Contains(arg, keys[i]) {
			s += "%"
		}
		parts = append(parts, s)
	}
	if scale > 0 && def.Attrib >= 1 && def.Attrib <= 4 && def.AttribValue != 0 {
		parts = append(parts, fmt.Sprintf("%s%+d", []string{"地", "水", "火", "风"}[def.Attrib-1], def.AttribValue/10))
	}
	return strings.Join(parts, " ")
}

// itemDamage 是 _ADD_SHOW_ITEMDAMAGE 的耐久度文字：没有耐久的"不会损坏"，否则是剩下的百分比。
// itemDamage 是 _ADD_SHOW_ITEMDAMAGE 的耐久度显示（item.c）：(目前/1000)×100/(最大/1000) 的百分比，最大耐久小于 1 的"不会损坏"。
func itemDamage(def *data.ItemDef, it *Item) string {
	if def.Durability < 1 {
		return "不会损坏"
	}
	max := def.Durability / 1000
	if max < 1 {
		return "100%"
	}
	return fmt.Sprintf("%d%%", itemDur(def, it)/1000*100/max)
}

// durStart 是道具产生时的耐久（ITEM_makeItem：damagecrushe，没写时用最大值）。
func durStart(def *data.ItemDef) int {
	if def.DurInit > 0 {
		return min(def.DurInit, max(def.Durability, def.DurInit))
	}
	return def.Durability
}

// itemDur 是目前的耐久（旧存档没有记的当作产生时的值）。
func itemDur(def *data.ItemDef, it *Item) int {
	if it.Dur <= 0 {
		return durStart(def)
	}
	return it.Dur
}

// itemsChanged：道具或装备变了，存档并通知（装备会影响能力值）。
func (w *World) itemsChanged(e *entity) {
	w.syncItems(e, false)
}

// Charm changes also affect the loyalty shown for every carried pet.
func (w *World) syncItems(e *entity, charmChanged bool) {
	w.publishItems(e, charmChanged)
	w.saveProgress(e)
}

func (w *World) publishItems(e *entity, charmChanged bool) {
	e.char.Items = e.inv.String()
	w.checkMetamo(e) // 脱下衣服就变回来
	w.updateSprite(e)
	w.sendInventory(e)
	if charmChanged && e.pets != nil {
		w.sendPets(e)
	} else if e.pets != nil && w.game.Ride != nil {
		for _, pet := range e.pets.Pets {
			if pet != nil {
				if _, sprite := w.game.Ride.EquipmentRide(e.char.Sprite, w.petSprite(pet)); sprite > 0 {
					w.sendPets(e)
					break
				}
			}
		}
	}
	w.sendStatus(e)
}

// updateSprite：形象变了就告诉看得到的人（CHAR_sendCToArroundCharacter）。
func (w *World) updateSprite(e *entity) {
	if s := w.equipSprite(e); s != e.sprite {
		e.sprite = s
		for _, o := range w.floors[e.floor] {
			if o.client != nil && (o == e || o.visible[e.id]) {
				o.client.Send(&proto.ObjSprite{ID: e.id, Sprite: s})
			}
		}
	}
}

func (w *World) itemMsg(e *entity, text string) {
	e.client.Send(&proto.ChatMsg{Channel: "near", From: "", Text: text, Color: 0})
}

// canEquip 检查道具能不能放到某个装备位（ITEM_getEquipPlace + 等级限制）。
func (w *World) canEquip(e *entity, it *Item, slot int) error {
	def := w.game.Items[it.ID]
	if def == nil {
		return fmt.Errorf("不明的道具")
	}
	if it.ID == angelTokenID {
		m, ok := w.assignedAngelToken(e, it)
		if !ok || m.AngelID != e.char.ID {
			return fmt.Errorf("这并不是属于你的信物，无法装备")
		}
	}
	place := w.playerEquipSlot(e, def)
	if place < 0 {
		return fmt.Errorf("这个道具不能装备")
	}
	if e.metamo != nil && (def.Type == data.ItemBow || def.Type == data.ItemBoundThrow || def.Type == data.ItemBreakThrow || def.Type == data.ItemBoomerang) {
		return fmt.Errorf("变身无法使用远距离武器！")
	}
	if place != slot && !(place == data.SlotDeco1 && slot == data.SlotDeco2) {
		return fmt.Errorf("不能装备在那里")
	}
	// char_item.c CANNOTEQUIP2：两个饰品位不能装同一种类（ITEM_TYPE 相同）的饰品
	if place == data.SlotDeco1 {
		other := data.SlotDeco2
		if slot == data.SlotDeco2 {
			other = data.SlotDeco1
		}
		if o := w.itemDef(e.inv[other]); o != nil && o.Type == def.Type && e.inv[other] != it {
			return fmt.Errorf("无法同时装备两个相同类型的物品")
		}
	}
	if e.char.Trans == 0 && def.Level > e.char.Level {
		return fmt.Errorf("等级不够，无法装备")
	}
	// CHAR_EquipItem（_ITEMSET4_TXT）：装备需要的职业、腕力、敏捷和转生次数。
	if def.NeedProfession != 0 && def.NeedProfession != e.char.Profession {
		return fmt.Errorf("职业不符，无法装备")
	}
	if e.char.Str*100 < def.NeedStr || e.char.Dex*100 < def.NeedDex || e.char.Trans < def.NeedTrans {
		return fmt.Errorf("能力不够，无法装备")
	}
	// The reference _TRUMP_EQUIPMENT build permits a bow in the main hand
	// without removing an existing offhand item. Keep the legacy check for other characters.
	if def.Type == data.ItemBow && e.inv[data.SlotShield] != nil && dualWeaponScale(e) == 0 {
		return fmt.Errorf("装备盾牌时不能使用弓")
	}
	return nil
}

// unequipProfession 是 _CHAR_PROFESSION 上线时的修正（char.c）：与人物职业不合的装备拿下放进道具栏（道具栏满了就留在身上，但没有效果）。
func (w *World) unequipProfession(e *entity) {
	for i := 0; i < data.EquipSlots; i++ {
		d := w.itemDef(e.inv[i])
		if d != nil && (d.NeedProfession > 0 && d.NeedProfession != e.char.Profession ||
			offhandWeapon(i, d) && dualWeaponScale(e) == 0) {
			it := e.inv[i]
			e.inv[i] = nil
			if w.addItem(e.inv, it) < 0 {
				e.inv[i] = it
			}
		}

	}
	e.char.Items = e.inv.String()
}

// inventoryPileLimit is CHAR_getMyMaxPilenum. The equipment bonus is summed
// before the retained common profession skill is applied.
func (w *World) inventoryPileLimit(e *entity) int {
	trans := e.char.Trans
	limit := 3 + trans + 2*(trans/5) + w.stats(e).AttachPile
	for _, skill := range learnedProfessionSkills(e) {
		if skill.ID == 65 {
			switch e.char.Profession {
			case professionFighter, professionWizard:
				limit += 2
			case professionHunter:
				limit += 6
			}
			break
		}
	}
	return max(0, limit)
}

// mergePile moves as many units as fit between matching stackable bag items.
// The caller checks the item definition and sends the inventory update.
func (inv *inventory) mergePile(from, to, limit int) bool {
	it, other := inv[from], inv[to]
	if it.count() >= limit || other.count() >= limit {
		return false
	}
	n := min(limit-other.count(), it.count())
	other.Pile = other.count() + n
	it.Pile = it.count() - n
	if it.Pile <= 0 {
		inv[from] = nil
	}
	return true
}

// Observe a committed merge with its pre-merge identities (the source may
// already have left the bag). The native mutation and its result are unchanged.
func (e *entity) mergeBagPile(from, to, limit int) bool {
	src, dst := e.inv[from], e.inv[to]
	if !e.inv.mergePile(from, to, limit) {
		return false
	}
	e.noteResidentBagPileMerge(src, dst)
	return true
}

// ItemMove 移动道具：道具栏之间交换或叠加；拖到装备位就是装备，从装备位拖回道具栏就是卸下。
// to 为 -1 时自动处理：道具栏里的装备品装上去，装备位上的卸到第一个空格。
func (w *World) ItemMove(charID, from, to int) {
	w.CheckedItemMove(charID, from, to, "")
}

func (w *World) CheckedItemMove(charID, from, to int, guard string) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil || e.busy() || from < 0 || from >= data.ItemSlots || to < -1 || to >= data.ItemSlots || from == to {
			return
		}
		inv := e.inv
		it := inv[from]
		base, extra, checked := strings.Cut(guard, ":")
		if it == nil || (guard != "" && it.dropGuard() != base) {
			return
		}
		if checked {
			// Automatic stacking must never fall through to a swap. Both
			// items must still be identical apart from the two known counts.
			if from < data.EquipSlots || to < data.EquipSlots || e.assistTask != nil {
				return
			}
			other, def := inv[to], w.itemDef(it)
			if other == nil || def == nil || !def.CanPile || other.dropGuard() != base ||
				extra != fmt.Sprintf("stack:%d:%d", it.count(), other.count()) {
				return
			}
			if e.mergeBagPile(from, to, w.inventoryPileLimit(e)) {
				w.itemsChanged(e)
			}
			return
		}
		if to == -1 {
			if from < data.EquipSlots {
				to = -1
				for i := data.EquipSlots; i < data.ItemSlots; i++ {
					if inv[i] == nil {
						to = i
						break
					}
				}
				if to < 0 {
					w.itemMsg(e, "道具栏已满。")
					return
				}
			} else {
				def := w.game.Items[it.ID]
				if def == nil {
					return
				}
				to = w.autoEquipSlot(e, def)
				if to < 0 {
					return
				}
			}
		}
		other := inv[to]
		if from < data.EquipSlots && to < data.EquipSlots {
			if other == nil {
				w.itemMsg(e, "无法移动该项物品。")
			} else {
				w.itemMsg(e, "无法交换此两项物品。")
			}
			w.sendInventory(e)
			return
		}
		if to < data.EquipSlots {
			if err := w.canEquip(e, it, to); err != nil {
				w.itemMsg(e, err.Error())
				return
			}
		}
		if from < data.EquipSlots && other != nil {
			if err := w.canEquip(e, other, from); err != nil {
				w.itemMsg(e, err.Error())
				return
			}
		}
		// In the manual bag move, unlike a checked stack, differing provenance
		// falls through to the existing whole-slot exchange.
		if other != nil && other.ID == it.ID && from >= data.EquipSlots && to >= data.EquipSlots &&
			it.Merged == other.Merged && it.QuestReward == other.QuestReward && it.AngelMissionID == other.AngelMissionID {
			if def := w.game.Items[it.ID]; def != nil && def.CanPile {
				limit := w.inventoryPileLimit(e)
				if e.mergeBagPile(from, to, limit) {
					w.itemsChanged(e)
					return
				}
			}
		}
		inv[from], inv[to] = other, it
		switch { // attachfunc / detachfunc
		case to < data.EquipSlots && from >= data.EquipSlots:
			w.equipChanged(e, other, it)
		case from < data.EquipSlots && to >= data.EquipSlots:
			w.equipChanged(e, it, other)
		}
		w.itemsChanged(e)
	})
}

// recovery 解析回复道具的参数（ITEM_useRecovery_Field）："体N" 回 HP RAND(N×0.9, N×1.1)，"气N" 回 MP，"魅N" 加魅力，"全" 全回复。
func (w *World) recovery(arg string) (hp, mp, charm int, full bool) {
	if strings.Contains(arg, "全") {
		return 10000000, 100, 0, true
	}
	roll := func(key string) int {
		i := strings.Index(arg, key)
		if i < 0 {
			return 0
		}
		s := arg[i+len(key):]
		end := 0
		for end < len(s) && s[end] >= '0' && s[end] <= '9' {
			end++
		}
		n, err := strconv.Atoi(s[:end])
		if err != nil {
			return 1
		}
		lo, hi := int(float64(n)*0.9), int(float64(n)*1.1)
		return lo + w.rnd.IntN(max(1, hi-lo+1))
	}
	return roll("体"), roll("气"), roll("魅"), false
}

// ItemMoveLocked 是在世界协程内的自动装备（给 ItemUse 双击装备品用）。
func (w *World) ItemMoveLocked(e *entity, from int) {
	it := e.inv[from]
	def := w.game.Items[it.ID]
	to := w.autoEquipSlot(e, def)
	if err := w.canEquip(e, it, to); err != nil {
		w.itemMsg(e, err.Error())
		return
	}
	off := e.inv[to]
	e.inv[from], e.inv[to] = off, it
	w.equipChanged(e, off, it)
	w.itemsChanged(e)
}

// NewcomerBeanItem is 新手豆 (EXP +1000% for 1000 h). Issue #531 gives one to
// every newly created human character; it is never sold.
const NewcomerBeanItem = 26143

// StarterItems is the saved item bag of a newly created human character.
// The gift is written into the character's row at creation, so it is granted
// exactly once per character and later logins never add another. AI residents
// are built elsewhere and do not receive it. It does not touch World state,
// so the session goroutine can call it.
func (w *World) StarterItems() string {
	def := w.game.Items[NewcomerBeanItem]
	if def == nil {
		return ""
	}
	inv := &inventory{}
	// 新手豆没有随机属性，直接按道具表建立，不用 World 的随机数。
	it := &Item{ID: def.ID, Pile: 1, Dur: durStart(def)}
	if def.CanPile {
		it.Pile = max(1, def.InitialPile)
	}
	for i, r := range def.Mods {
		it.Mods[i] = r[0]
	}
	inv[data.EquipSlots] = it
	return inv.String()
}

// A stack loses one unit per drop. Check its remaining count separately
// so the same guard covers the other properties throughout a batch.
func (it *Item) dropGuard() string {
	copy := *it
	copy.Pile = 0
	b, err := json.Marshal(copy)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(b)
	return fmt.Sprintf("%x", digest[:16])
}
