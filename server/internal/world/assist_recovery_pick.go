package world

import (
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"

	"sa/server/internal/data"
)

// A choice follows the kind of supply, not its current bag position. Keep
// variants with different descriptions or effects separate after restocking.
func recoveryKey(id int, name, memo, effect string) string {
	sum := sha256.Sum256([]byte(name + "\x00" + memo + "\x00" + effect))
	return fmt.Sprintf("%d:%x", id, sum[:12])
}

func fieldMedicineKey(it *Item, def *data.ItemDef, hp bool) string {
	if it == nil || def == nil || def.UseFunc != "ITEM_useRecovery" || def.Field == 1 {
		return ""
	}
	resource := "气"
	if hp {
		resource = "体"
	}
	if !strings.Contains(def.Argument, "全") && (!strings.Contains(def.Argument, resource) || argNum(def.Argument, resource, 1) <= 0) {
		return ""
	}
	name, memo := def.Name, def.Memo
	if it.Name != "" {
		name = it.Name
	}
	if it.Memo != "" {
		memo = it.Memo
	}
	return recoveryKey(it.ID, name, memo, def.Argument)
}

func (w *World) fieldSpiritKey(it *Item, m *data.Magic) string {
	if it == nil || !recoverySpirit(m) || m.Field == 1 || argNum(" "+m.Option, " ", 0) <= 0 {
		return ""
	}
	// A family bonus changes the charged MP, not the selected equipment.
	cost := w.itemDef(it).MagicMP
	if it.Magic != nil {
		cost = it.Magic[1]
	}
	return recoveryKey(it.ID, m.Name, m.Comment, fmt.Sprintf("%d/%d/%s/%s", m.ID, cost, m.Func, m.Option))
}

// Resident scripts can append three choices after the mount threshold:
// exact HP item, MP item, equipped magic. "*" means automatic. A name
// may include "#description" and an optional numeric "itemID@" prefix.
// Reject ambiguous variants before enabling.
func (w *World) bindRecoveryChoices(e *entity, r *fieldRecovery, choices []string) bool {
	if len(choices) != 3 || e.inv == nil {
		return false
	}
	for i, dst := range []*string{&r.hpKey, &r.mpKey, &r.spiritKey} {
		if choices[i] == "*" {
			continue
		}
		name, memo, hasMemo := strings.Cut(choices[i], "#")
		id := 0
		if prefix, suffix, found := strings.Cut(name, "@"); found {
			parsed, err := strconv.Atoi(prefix)
			if err != nil || parsed <= 0 {
				return false
			}
			id, name = parsed, suffix
		}
		if name == "" {
			return false
		}
		for slot, it := range e.inv {
			if it == nil || id != 0 && it.ID != id {
				continue
			}
			var key string
			if i == 2 {
				m, _ := w.equipMagic(e, slot)
				if m == nil || m.Name != name || hasMemo && m.Comment != memo {
					continue
				}
				key = w.fieldSpiritKey(it, m)
			} else {
				if slot < data.EquipSlots {
					continue
				}
				def := w.itemDef(it)
				if def == nil || w.itemName(it) != name {
					continue
				}
				desc := it.Memo
				if desc == "" {
					desc = def.Memo
				}
				if hasMemo && desc != memo {
					continue
				}
				key = fieldMedicineKey(it, def, i == 0)
			}
			if key == "" {
				continue
			}
			if *dst != "" && *dst != key {
				return false
			}
			*dst = key
		}
		if *dst == "" {
			return false
		}
	}
	return true
}
