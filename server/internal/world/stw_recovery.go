package world

import (
	"strings"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// Owner-only inventory hints. Possession and native effects are still sent
// separately. Neither flag authorizes a use or changes the #131 drop flag.
const (
	stwRecoveryStockFlag = 512
	stwMeatSelectionFlag = 1024
)

// stwRecoveryAmount describes the native effect, not permission to spend the
// item. 0 means no recovery; -1 is full recovery in the requested context.
func stwRecoveryAmount(d *data.ItemDef, combat, health bool) int {
	if d == nil || d.UseFunc != "ITEM_useRecovery" || d.Field < 0 || d.Field > 2 {
		return 0
	}
	key, kind := "气", "mp"
	if health {
		key, kind = "体", "hp"
	}
	if combat {
		if d.Field == 2 {
			return 0
		}
		got, n := battle.ItemRecovery(d.Argument)
		if got != kind || n <= 0 && !(health && n == -1) {
			return 0
		}
		if !health && n == 1 {
			return -1
		}
		return n
	}
	if d.Field == 1 {
		return 0
	}
	if stwSpecialFieldRecovery(d.Argument) {
		return 0
	}
	if strings.Contains(d.Argument, "全") {
		return -1
	}
	if strings.Contains(d.Argument, key) {
		return max(0, argNum(d.Argument, key, 1))
	}
	return 0
}

// These handlers run before the field recovery branch, and are not
// ordinary rations even if a pack also happens to include a recovery token.
func stwSpecialFieldRecovery(arg string) bool {
	for _, special := range [...]string{"解猪", "LVUPUP", "UPUPLV", "PROPERTY", "GETEXP"} {
		if strings.Contains(arg, special) {
			return true
		}
	}
	return false
}

func stwMeatKind(d *data.ItemDef) bool {
	if d == nil || d.Type != data.ItemDish || !strings.Contains(d.Name, "肉") {
		return false
	}
	// Native meat icon family, or a genuine one-ingredient meat recipe. The
	// latter covers 12891 (24490) without calling all dishes or that icon meat.
	return d.Image >= 24000 && d.Image <= 24044 || d.CanMergeTo && len(d.Ings) == 1 &&
		d.Ings[0].Name == "肉" && d.Ings[0].Value > 0
}

// Only an explicit 1375 choice can use the wider meat recipe family. A real
// meat ingredient, not the display name, memo or icon, identifies mixed dishes.
func stwMeatRecipe(d *data.ItemDef) bool {
	if d == nil || d.Type != data.ItemDish || !d.CanMergeTo {
		return false
	}
	for _, ing := range d.Ings {
		if ing.Name == "肉" && ing.Value > 0 {
			return true
		}
	}
	return false
}

func stwBattleRevive(d *data.ItemDef) bool {
	return d != nil && (d.Field == 0 || d.Field == 1) && d.Target == 101 &&
		(d.UseFunc == "ITEM_useRessurect" || d.UseFunc == "ITEM_ResAndDef")
}

// Shared exclusions only. These checks grant neither automatic recovery nor
// eligibility for a 1375 choice by themselves.
func stwOrdinaryRecoveryInstance(it *Item, d *data.ItemDef) bool {
	return stwRecoveryInstance(it, d) && !d.VanishDrop
}

func stwRecoveryInstance(it *Item, d *data.ItemDef) bool {
	return it != nil && d != nil && it.ID == d.ID && !stwSpecialFieldRecovery(d.Argument) && it.Pile >= 0 && !it.QuestReward && it.AngelMissionID == 0 &&
		it.Name == "" && it.Arg == "" && it.Inlay == "" && it.Magic == nil && it.InlaidDamage == nil &&
		!it.inlayArgumentCleared && it.Uses == 0 && it.Used == 0 && it.Crush == 0 &&
		d.Name != "" && !strings.HasPrefix(d.Name, "*") && !strings.Contains(d.Name, "蛋糕") && !strings.Contains(d.Name, "巧克力") &&
		!d.DropAtLogout && !d.BlocksWalk &&
		!ranchItem(d.ID) && !radishQuestItem(d.ID) && !deliveryQuestItem(d.ID) && !mouseQuestItem(d.ID)
}

// stwRecoveryStock keeps the same automatic supply classes; mixed recipes
// added to 1375 are not added here. It is not a merchant/warehouse rule.
func stwRecoveryStock(it *Item, d *data.ItemDef) bool {
	if !stwOrdinaryRecoveryInstance(it, d) || (d.Type != data.ItemOther || it.Merged) && !stwMeatKind(d) {
		return false
	}
	return stwRecoveryAmount(d, false, true) != 0 || stwRecoveryAmount(d, false, false) != 0 ||
		stwRecoveryAmount(d, true, true) != 0 || stwRecoveryAmount(d, true, false) != 0 || stwBattleRevive(d)
}

func stwRecoveryLevel(e *entity, d *data.ItemDef) bool {
	return e != nil && d != nil && (e.char.Trans > 0 || e.char.Level >= d.Level)
}

func stwRecoveryUsable(e *entity, it *Item, d *data.ItemDef, combat, health bool) bool {
	return stwRecoveryLevel(e, d) && stwRecoveryStock(it, d) && stwRecoveryAmount(d, combat, health) != 0 &&
		(d.Target == 0 || d.Target == 1 || combat && d.Target == 2)
}

// Only the human STW battle-HP lane restores the old selector's scope. The
// original memo match is a compatibility *limit*: it cannot grant a use
// without the native HP effect, targeting mode and an ordinary live instance.
// Do not feed these dishes into field/AI recovery or into the item pool.
func (w *World) stwHumanBattleHP(e *entity, it *Item, d *data.ItemDef) bool {
	if !stwRecoveryInstance(it, d) || !stwRecoveryLevel(e, d) || it.Memo != "" ||
		(d.Type != data.ItemDish && (d.Type != data.ItemOther || it.Merged)) ||
		d.Target < 0 || d.Target > 2 || stwRecoveryAmount(d, true, true) == 0 ||
		strings.Contains(d.Name, "阿布的水") || w.stwHumanBattleHPReserved(e, d.ID) {
		return false
	}
	// Haro's herb has a known current-use guard. Keep all other existing
	// destroy-on-drop protections until their use can be safely separated.
	if d.VanishDrop && d.ID != 2401 {
		return false
	}
	switch d.ID {
	case 2187: // Authentic 3000 HP effect, not an old automatic choice.
		return false
	case 12888, 12896, 12897: // Explicitly retained short-memo ration recipes.
		return stwMeatKind(d)
	}
	return strings.Contains(d.Memo, "耐久力")
}

func (w *World) stwHumanBattleHPReserved(e *entity, id int) bool {
	// Check the current hand-in state, not a global list of recipes mentioned
	// by NPCs. Protect the first required portion too, even if the player has
	// not yet gathered every ingredient for that hand-in.
	switch id {
	case 2401:
		return w.reserveHaroHerb(e, id)
	case 2456: // Capture bait has a gameplay use independent of an event flag.
		return true
	case 12849: // asamugiru Event 63, or the live M_1000 exchange ticket.
		return e.eventNow(63) && !w.hasItem(e, 18542) || w.hasItem(e, 20025)
	case 12580:
		return w.hasItem(e, 20111)
	case 12831:
		return w.hasItem(e, 20114)
	case 12874, 12875, 12876, 12877, 12878, 12879:
		return w.hasItem(e, 20023)
	case 12884:
		return w.hasItem(e, 20055)
	}
	return false
}

func (w *World) stwHumanRecoveryHint(e *entity, it *Item, d *data.ItemDef) bool {
	if stwRecoveryAmount(d, true, true) != 0 {
		return w.stwHumanBattleHP(e, it, d)
	}
	return stwRecoveryStock(it, d) && !w.reserveHaroHerb(e, d.ID)
}

func (w *World) stwSelectableMeat(it *Item, d *data.ItemDef) bool {
	return stwOrdinaryRecoveryInstance(it, d) && (stwMeatKind(d) || stwMeatRecipe(d)) && (d.Target == 0 || d.Target == 1) &&
		stwRecoveryAmount(d, false, true) != 0 && (w.aiActors == nil || !w.residentProtectedItem(d))
}

// Bind the live STW choice to the native item targeting mode, then check
// the actual target without asking native target selection to find another.
func stwBattleDoseTarget(e *entity, d *data.ItemDef, target int) bool {
	if e == nil || e.fight == nil || d == nil {
		return false
	}
	ft := e.fight
	switch d.Target {
	case 0:
		if target != ft.slot {
			return false
		}
	case 1, 101:
		if target < 0 || target >= battle.Slots {
			return false
		}
	case 2:
		if target != 20+ft.slot/battle.SideOffset {
			return false
		}
	default:
		return false
	}
	return ft.b.CanSTWRecoveryTarget(ft.slot, target, d.UseFunc, d.Argument)
}

func (w *World) validSTWBattleDose(e *entity, slot, target int, guard string) bool {
	return w.validBattleDose(e, slot, guard) && stwBattleDoseTarget(e, w.itemDef(e.inv[slot]), target)
}
