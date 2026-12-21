package world

import (
	"fmt"
	"math/rand/v2"
	"slices"

	"sa/server/internal/data"
)

// ITEM_mergeItem mergech and the 8.5 character detail page share this order.
var materialNames = [...]string{"石", "木", "骨", "牙", "皮", "贝壳", "壳", "爪", "花", "叶", "线", "黏土", "鳞", "毒", "石化", "混乱", "酒醉", "睡眠", "回复", "复活", "水晶", "地", "水", "火", "风"}

func materialSnapshot(e *entity) []int {
	if e.magic == nil || e.magic.Material == [25]int{} {
		return nil
	}
	return slices.Clone(e.magic.Material[:])
}

// _COMPOUND_EXP credits each accepted ingredient before product selection.
// Keep these rolls separate from item selection and battle rolls.
func learnMaterial(exp *[25]int, def *data.ItemDef, roll func(int) int) {
	for _, ing := range def.Ings {
		if i := slices.Index(materialNames[:], ing.Name); i >= 0 {
			exp[i] = min(100000, exp[i]+ing.Value/(150-roll(100)))
		}
	}
}

func (w *World) learnMergeMaterials(e *entity, defs []*data.ItemDef) bool {
	if e.magic == nil {
		e.magic = parseMagic(e.char.Magic)
	}
	before := e.magic.Material
	for _, d := range defs {
		if (d.Type == data.ItemDish) != (defs[0].Type == data.ItemDish) {
			break
		}
		learnMaterial(&e.magic.Material, d, rand.IntN)
	}
	if before == e.magic.Material {
		return false
	}
	e.char.Magic = magicString(e.magic)
	return true
}

// Report the strongest matching proficiency separately from observed yields.
func (w *World) materialNote(e *entity, ids []int) string {
	if e.magic == nil {
		return ""
	}
	name, best := "", 0
	for _, id := range ids {
		if d := w.game.Items[id]; d != nil {
			for _, ing := range d.Ings {
				if i := slices.Index(materialNames[:], ing.Name); i >= 0 && e.magic.Material[i] > best {
					name, best = ing.Name, e.magic.Material[i]
				}
			}
		}
	}
	if best == 0 {
		return ""
	}
	return fmt.Sprintf("，%s鉴定熟度 %d%%", name, best/1000)
}
